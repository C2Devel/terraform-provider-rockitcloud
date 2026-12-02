package paas

import (
	"context"
	"fmt"
	"log"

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
	kafkaSuperUserKey         = services.ServiceTypeKafka + ".0.super_user"
	kafkaSuperUserPasswordKey = services.ServiceTypeKafka + ".0." + services.KafkaParameterSuperUserPassword
)

// kafkaSuperUserManaged reports whether the super user of the Kafka service is managed by the service.
func kafkaSuperUserManaged(d *schema.ResourceData) bool {
	password, _ := d.Get(kafkaSuperUserPasswordKey).(string)
	return password != ""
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
		if d.HasChange(services.ServiceTypeKafka + ".0." + key) {
			return false
		}
	}

	return true
}

// findKafkaUserByName returns the user of the service with the given name, including its parameters.
func findKafkaUserByName(ctx context.Context, conn *paas.PaaS, serviceID, name string) (*paas.UserResponse, error) {
	output, err := conn.ListUsersWithContext(ctx, &paas.ListUsersInput{ServiceId: aws.String(serviceID)})

	if err != nil {
		return nil, err
	}

	if output != nil {
		for _, user := range output.Users {
			if user == nil || aws.StringValue(user.Name) != name {
				continue
			}

			// The user is already found, so it is described without listing the users again.
			input := &paas.DescribeUserInput{ServiceId: aws.String(serviceID), UserId: user.Id}
			described, err := conn.DescribeUserWithContext(ctx, input, request.WithLogLevel(aws.LogOff))

			if err != nil {
				return nil, err
			}

			if described == nil || described.User == nil {
				return nil, tfresource.NewEmptyResultError(input)
			}

			return described.User, nil
		}
	}

	return nil, tfresource.NewEmptyResultError(name)
}

// ensureKafkaSuperUser creates the managed super user if it does not exist.
func ensureKafkaSuperUser(ctx context.Context, conn *paas.PaaS, d *schema.ResourceData, serviceID string) error {
	if !kafkaSuperUserManaged(d) {
		return nil
	}
	if !d.IsNewResource() && !d.HasChange(kafkaSuperUserKey) && !d.HasChange(kafkaSuperUserPasswordKey) {
		return nil
	}

	name, _ := d.Get(kafkaSuperUserKey).(string)
	password, _ := d.Get(kafkaSuperUserPasswordKey).(string)
	timeout := d.Timeout(schema.TimeoutUpdate)

	user, err := findKafkaUserByName(ctx, conn, serviceID, name)

	if err != nil && !tfresource.NotFound(err) {
		return fmt.Errorf("reading Kafka super user (%s): %w", name, err)
	}

	lockPaaSService(serviceID)
	defer unlockPaaSService(serviceID)

	if user == nil {
		input := &paas.CreateUserInput{
			ServiceId: aws.String(serviceID),
			User: &paas.UserCreateRequest{
				Name:       aws.String(name),
				Parameters: map[string]interface{}{"password": password},
			},
		}

		log.Printf("[DEBUG] Creating PaaS Kafka super user (%s) in Service (%s)", name, serviceID)
		if _, err := tfresource.RetryWhenContext(ctx, timeout, func() (interface{}, error) {
			return conn.CreateUserWithContext(ctx, input, request.WithLogLevel(aws.LogOff))
		}, kafkaUserRetryable); err != nil {
			return fmt.Errorf("creating Kafka super user (%s): %w", name, err)
		}
	} else {
		// The cloud does not change the password of an existing Kafka user.
		if current, _ := user.Parameters["password"].(string); current != password {
			return fmt.Errorf("Kafka user %s already exists with another password, and the cloud does not change passwords "+
				"of Kafka users: set super_user_password to the current password of the user, or set super_user to a new user name", name)
		}
		return nil
	}

	if _, err := waitServiceUpdated(ctx, conn, serviceID, timeout); err != nil {
		return fmt.Errorf("waiting for PaaS Service (%s) to update: %w", serviceID, err)
	}

	return nil
}

// deleteReplacedKafkaSuperUser deletes the previous managed super user after super_user
// has been switched to another user.
func deleteReplacedKafkaSuperUser(ctx context.Context, conn *paas.PaaS, d *schema.ResourceData, serviceID string) error {
	if d.IsNewResource() || !d.HasChange(kafkaSuperUserKey) {
		return nil
	}

	oldName, newName := d.GetChange(kafkaSuperUserKey)
	oldPassword, _ := d.GetChange(kafkaSuperUserPasswordKey)
	if oldName.(string) == "" || oldName.(string) == newName.(string) || oldPassword.(string) == "" {
		return nil
	}

	name := oldName.(string)
	user, err := findKafkaUserByName(ctx, conn, serviceID, name)

	if tfresource.NotFound(err) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("reading previous Kafka super user (%s): %w", name, err)
	}

	lockPaaSService(serviceID)
	defer unlockPaaSService(serviceID)

	timeout := d.Timeout(schema.TimeoutUpdate)
	log.Printf("[DEBUG] Deleting previous PaaS Kafka super user (%s) in Service (%s)", name, serviceID)
	if _, err := tfresource.RetryWhenContext(ctx, timeout, func() (interface{}, error) {
		return conn.DeleteUserWithContext(ctx, &paas.DeleteUserInput{ServiceId: aws.String(serviceID), UserId: user.Id})
	}, kafkaUserRetryable); err != nil {
		return fmt.Errorf("deleting previous Kafka super user (%s): %w", name, err)
	}

	if _, err := waitServiceUpdated(ctx, conn, serviceID, timeout); err != nil {
		return fmt.Errorf("waiting for PaaS Service (%s) to update: %w", serviceID, err)
	}

	return nil
}

// setKafkaSuperUserPassword reads the password of the managed super user into the kafka block,
// so a password changed outside of Terraform is detected. The cloud does not return
// super_user_password with the service parameters.
func setKafkaSuperUserPassword(ctx context.Context, conn *paas.PaaS, d *schema.ResourceData, serviceID string, parametersMap map[string]interface{}) error {
	if !kafkaSuperUserManaged(d) {
		return nil
	}

	name, _ := parametersMap["super_user"].(string)
	if name == "" {
		name, _ = d.Get(kafkaSuperUserKey).(string)
	}

	user, err := findKafkaUserByName(ctx, conn, serviceID, name)

	if tfresource.NotFound(err) {
		// The user was deleted outside of Terraform: an empty password makes the next apply create it.
		parametersMap[services.KafkaParameterSuperUserPassword] = ""
		return nil
	}

	if err != nil {
		return fmt.Errorf("reading Kafka super user (%s): %w", name, err)
	}

	password, _ := user.Parameters["password"].(string)
	parametersMap[services.KafkaParameterSuperUserPassword] = password

	return nil
}
