package paas

import (
	"context"
	"fmt"
	"maps"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/aws/aws-sdk-go/service/paas"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
)

// The Kafka super user (the ACL administrator, parameter superUser) must name an existing user
// of the service. When kafka.super_user_password is set, aws_paas_service manages this user
// itself: it creates the user before setting super_user, so authorization can be enabled in the
// same apply that creates the service, and the user is deleted together with the service.
// The cloud does not change passwords of Kafka users and does not delete the super user, so the
// password is rotated by switching super_user to a new user: the provider creates it, sets
// super_user and deletes the previous user. Other Kafka users are managed by aws_paas_kafka_user.

const (
	kafkaBlockPrefix           = services.ServiceTypeKafka + ".0."
	kafkaFirstAdminPendingKey  = kafkaBlockPrefix + services.KafkaFirstAdminPending
	kafkaRotationSourceIDKey   = kafkaBlockPrefix + services.KafkaRotationSourceID
	kafkaRotationTargetKey     = kafkaBlockPrefix + services.KafkaRotationTarget
	kafkaRotationPendingKey    = kafkaBlockPrefix + services.KafkaRotationPending
	kafkaPendingDeleteIDKey    = kafkaBlockPrefix + services.KafkaPendingDeleteID
	kafkaManagedSuperUserIDKey = kafkaBlockPrefix + services.KafkaManagedSuperUserID
	kafkaSuperUserKey          = kafkaBlockPrefix + "super_user"
	kafkaSuperUserPasswordKey  = kafkaBlockPrefix + services.KafkaParameterSuperUserPassword
)

// A configured password requests credential verification, not ownership.
func kafkaSuperUserPasswordSet(d *schema.ResourceData) bool {
	password, _ := d.Get(kafkaSuperUserPasswordKey).(string)
	return password != ""
}

// Mutating the SDK's cached map would turn a cleanup into a parameters PUT.
func copyKafkaParameters(d *schema.ResourceData) map[string]interface{} {
	block := d.Get(services.ServiceTypeKafka).([]interface{})
	return maps.Clone(block[0].(map[string]interface{}))
}

// The SDK persists planned values even on failed updates. Never let a
// rejected first password turn refresh into a privileged user read.
func discardUnverifiedKafkaPassword(d *schema.ResourceData) error {
	previous, _ := d.GetChange(kafkaSuperUserPasswordKey)
	if previous != "" || !kafkaSuperUserPasswordSet(d) {
		return nil
	}
	params := copyKafkaParameters(d)
	params[services.KafkaParameterSuperUserPassword] = ""
	return d.Set(services.ServiceTypeKafka, []interface{}{params})
}

// kafkaOnlySuperUserPasswordChanged reports whether super_user_password is the only changed
// argument of the kafka block, so the service parameters need not be modified.
func kafkaOnlySuperUserPasswordChanged(d *schema.ResourceData) bool {
	if !d.HasChange(kafkaSuperUserPasswordKey) {
		return false
	}

	block, _ := d.Get(services.ServiceTypeKafka).([]interface{})
	if len(block) == 0 || block[0] == nil {
		return false
	}

	for key := range block[0].(map[string]interface{}) {
		if key == services.KafkaParameterSuperUserPassword {
			continue
		}
		if d.HasChange(kafkaBlockPrefix + key) {
			return false
		}
	}

	return true
}

func findKafkaUserByName(ctx context.Context, conn *paas.PaaS, serviceID, name string, users map[string]string) (*paas.UserResponse, error) {
	id := kafkaUserIDByName(users, name)
	if id == "" {
		return nil, tfresource.NewEmptyResultError(name)
	}
	input := &paas.DescribeUserInput{ServiceId: aws.String(serviceID), UserId: aws.String(id)}
	described, err := conn.DescribeUserWithContext(ctx, input, request.WithLogLevel(aws.LogOff))
	if err != nil {
		return nil, err
	}
	if described == nil || described.User == nil {
		return nil, tfresource.NewEmptyResultError(input)
	}
	return described.User, nil
}

// ensureKafkaSuperUser creates the managed super user if it does not exist.
func ensureKafkaSuperUser(ctx context.Context, conn *paas.PaaS, d *schema.ResourceData, serviceID string, users map[string]string) error {
	if !kafkaSuperUserPasswordSet(d) {
		return nil
	}
	if !d.IsNewResource() && !d.HasChange(kafkaSuperUserKey) && !d.HasChange(kafkaSuperUserPasswordKey) {
		return nil
	}

	name, _ := d.Get(kafkaSuperUserKey).(string)
	password, _ := d.Get(kafkaSuperUserPasswordKey).(string)
	timeout := d.Timeout(schema.TimeoutUpdate)

	if users == nil {
		var err error
		users, err = kafkaRotationUsers(ctx, conn, serviceID)
		if err != nil {
			return err
		}
	}
	user, err := findKafkaUserByName(ctx, conn, serviceID, name, users)
	if err != nil && !tfresource.NotFound(err) {
		return fmt.Errorf("reading Kafka super user (%s): %w", name, err)
	}

	if user != nil {
		// Matching credentials neither establish nor revoke ownership.
		if current, _ := user.Parameters["password"].(string); current != password {
			return fmt.Errorf("Kafka user %s already exists with another password, and the cloud does not change passwords "+
				"of Kafka users: set super_user_password to the current password of the user, or set super_user to a new user name", name)
		}
		return nil
	}

	rotation := readKafkaRotation(d)
	// A password-only change after a manual switch must not orphan
	// the previous managed account. A deleted ID can be replaced.
	if previous := users[rotation.managed]; previous != "" {
		return fmt.Errorf("cannot create Kafka administrator %q while Terraform still manages %q: restore super_user to %q before rotating", name, previous, previous)
	}
	lockPaaSService(serviceID)
	defer unlockPaaSService(serviceID)

	// A failed wait can still leave an account to reuse or roll back.
	rotation.managed, err = createKafkaUser(ctx, conn, serviceID, name, password, timeout)
	if err != nil {
		return err
	}
	if !d.IsNewResource() && d.HasChange(kafkaSuperUserKey) {
		rotation.target = name
		// The active administrator may be external even if we still
		// own a different user. Capture its identity without adopting it.
		previous, _ := d.GetChange(kafkaSuperUserKey)
		rotation.first = previous == "" && rotation.retiring == ""
		rotation.sourceID = kafkaUserIDByName(users, previous.(string))
	}
	if err := rotation.save(d); err != nil {
		return err
	}
	if _, err := waitServiceUpdated(ctx, conn, serviceID, timeout); err != nil {
		return fmt.Errorf("waiting for PaaS Service (%s) to update: %w", serviceID, err)
	}

	return nil
}

// A refresh can verify both the rotation and the password with one ListUsers.
func refreshKafkaSuperUser(ctx context.Context, conn *paas.PaaS, d *schema.ResourceData, service *paas.Service, parametersMap map[string]interface{}) error {
	// The service data source has no rotation state.
	if d.Get(kafkaRotationPendingKey) == nil {
		return nil
	}
	r := readKafkaRotation(d)
	name, _ := parametersMap["super_user"].(string)
	verifySwitch := r.phase() == kafkaSwitching && aws.StringValue(service.Status) == ServiceStatusReady
	// Never read the password of an administrator selected outside Terraform.
	readPassword := kafkaSuperUserPasswordSet(d) && name != "" && name == d.Get(kafkaSuperUserKey)
	var users map[string]string
	if verifySwitch || readPassword {
		var err error
		users, err = kafkaRotationUsers(ctx, conn, d.Id())
		if err != nil {
			return err
		}
	}
	if verifySwitch {
		r = r.observe(name, users)
	}
	r.flatten(parametersMap)
	if !readPassword {
		return nil
	}
	user, err := findKafkaUserByName(ctx, conn, d.Id(), name, users)
	if tfresource.NotFound(err) {
		// The user was deleted outside of Terraform: an empty password makes the next apply create it.
		parametersMap[services.KafkaParameterSuperUserPassword] = ""
		return nil
	}

	if err != nil {
		return fmt.Errorf("reading Kafka super user (%s): %w", name, err)
	}

	// A rejected apply can leave an unverified password in state. Never
	// replace it with an external user's actual secret on refresh.
	password, _ := user.Parameters["password"].(string)
	if (r.managed == "" || r.managed != aws.StringValue(user.Id)) && password != d.Get(kafkaSuperUserPasswordKey) {
		parametersMap[services.KafkaParameterSuperUserPassword] = ""
		return nil
	}
	parametersMap[services.KafkaParameterSuperUserPassword] = password

	return nil
}
