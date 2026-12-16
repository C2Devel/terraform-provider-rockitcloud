package paas

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/paas"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
)

// Only CreateUser grants ownership. Either ID can be empty for an external
// administrator. The target survives a timeout even when no user was created.
type kafkaRotation struct {
	managed  string
	retiring string
	target   string
	sourceID string // Verification only. Never grants ownership.
	first    bool   // No previous administrator, distinct from an unknown source ID.
}

type kafkaRotationPhase int

const (
	kafkaIdle kafkaRotationPhase = iota
	kafkaSwitching
	kafkaCleaning
)

func (r kafkaRotation) phase() kafkaRotationPhase {
	switch {
	case r.target != "":
		return kafkaSwitching
	case r.retiring != "":
		return kafkaCleaning
	default:
		return kafkaIdle
	}
}

func readKafkaRotation(d *schema.ResourceData) kafkaRotation {
	return kafkaRotation{
		managed:  d.Get(kafkaManagedSuperUserIDKey).(string),
		retiring: d.Get(kafkaPendingDeleteIDKey).(string),
		target:   d.Get(kafkaRotationTargetKey).(string),
		sourceID: d.Get(kafkaRotationSourceIDKey).(string),
		first:    d.Get(kafkaFirstAdminPendingKey).(bool),
	}
}

func (r kafkaRotation) flatten(params map[string]interface{}) {
	params[services.KafkaManagedSuperUserID] = r.managed
	params[services.KafkaPendingDeleteID] = r.retiring
	params[services.KafkaRotationTarget] = r.target
	params[services.KafkaRotationSourceID] = r.sourceID
	params[services.KafkaFirstAdminPending] = r.first
	params[services.KafkaRotationPending] = r.phase() == kafkaSwitching
}

func (r kafkaRotation) save(d *schema.ResourceData) error {
	// If the last owned ID disappeared, a failed switch between external
	// users leaves no owned account to recover or delete.
	if r.managed == "" && r.retiring == "" {
		r = kafkaRotation{}
	}
	params := copyKafkaParameters(d)
	r.flatten(params)
	return d.Set(services.ServiceTypeKafka, []interface{}{params})
}

// Use one ListUsers snapshot for both IDs. No password is needed to verify
// ownership, including on rollback and cleanup after a failed DELETE.
func kafkaRotationUsers(ctx context.Context, conn *paas.PaaS, id string) (map[string]string, error) {
	out, err := conn.ListUsersWithContext(ctx, &paas.ListUsersInput{ServiceId: aws.String(id)})
	if err != nil {
		return nil, fmt.Errorf("checking Kafka administrators: %w", err)
	}
	if out == nil {
		return nil, fmt.Errorf("checking Kafka administrators: empty user list response")
	}
	users := make(map[string]string)
	for _, u := range out.Users {
		if u != nil && aws.StringValue(u.Id) != "" && aws.StringValue(u.Name) != "" {
			users[*u.Id] = *u.Name
		}
	}
	return users, nil
}

// A successful PUT alone cannot advance the state. Refresh and Apply must
// observe the same READY service and, for an owned target, the same user ID.
func (r kafkaRotation) observe(active string, users map[string]string) kafkaRotation {
	if r.phase() == kafkaSwitching && active == r.target && (r.managed == "" || users[r.managed] == active) {
		r.target, r.sourceID, r.first = "", "", false
	}
	return r
}

// Decide the next transition without performing any API writes. A nonempty
// retiring ID is actionable only in kafkaCleaning. To roll back, exchange the
// two roles and confirm the original account before deleting the replacement.
func (r kafkaRotation) next(active, desired string, users map[string]string) (kafkaRotation, error) {
	r = r.observe(active, users)
	if r.retiring != "" && desired != "" && users[r.retiring] == desired {
		return kafkaRotation{managed: r.retiring, retiring: r.managed, target: desired}.observe(active, users), nil
	}
	switch r.phase() {
	case kafkaSwitching:
		if r.managed != "" && users[r.managed] != "" {
			if desired != r.target || users[r.managed] != r.target {
				return r, fmt.Errorf("Kafka administrator rotation to %q is incomplete: finish that rotation with terraform apply before choosing another super_user", r.target)
			}
			return r, nil
		}
		// No replacement owned by Terraform remains. Cancel the unconfirmed
		// switch and retain the original account, even after a manual switch.
		r = kafkaRotation{managed: r.retiring}
	case kafkaCleaning:
		// Defer cleanup until the requested external user has taken over.
		if desired != "" && active != desired && users[r.managed] == "" {
			return kafkaRotation{retiring: r.retiring, target: desired}, nil
		}
		if active != "" && users[r.retiring] == active {
			// A manual rollback made the old administrator active again.
			// Only resume the known replacement while both IDs still exist.
			if desired == "" || users[r.managed] != desired {
				return r, fmt.Errorf("Kafka administrator %s is still active: finish the previous rotation or roll back before changing it", active)
			}
			r.target = desired
		}
		return r, nil
	}
	if users[r.managed] == "" {
		r.managed = ""
	}
	if desired == active || desired == "" || users[r.managed] == desired {
		return r, nil
	}
	return kafkaRotation{retiring: r.managed, target: desired}, nil
}

// A failed first CREATE has no previous administrator to verify. Only
// allow reverting to an empty configuration while authorization is off.
func (r kafkaRotation) canRollbackFirstCreate(svc *paas.Service, desired string, users map[string]string) bool {
	if len(svc.Parameters) == 0 {
		return false
	}
	active := svc.Parameters["superUser"]
	// Kafka upgraded from paas_v4_3 can omit authz. Only an absent key
	// inherits the backend default; reject null and malformed values.
	authz, hasAuthz := svc.Parameters["authz"]
	return r.first && r.phase() == kafkaSwitching && r.managed != "" && r.retiring == "" && r.sourceID == "" &&
		desired == "" && (active == nil || active == "") && (!hasAuthz || authz == false) &&
		(users[r.managed] == "" || users[r.managed] == r.target)
}

// In ERROR only the original, still active account can authorize rollback.
// A failed CREATE can hide the replacement from ListUsers.
func (r kafkaRotation) canRollbackFailedCreate(active, desired string, users map[string]string) bool {
	if r.phase() != kafkaSwitching || r.managed == "" || active == "" || active == r.target || desired == "" {
		return false
	}
	return users[r.sourceID] == active && (desired == active || users[r.retiring] == desired) &&
		(users[r.managed] == "" || users[r.managed] == r.target)
}

func prepareKafkaSuperUserRotation(ctx context.Context, conn *paas.PaaS, d *schema.ResourceData, id string) (map[string]string, error) {
	if d.IsNewResource() {
		return nil, nil
	}
	r := readKafkaRotation(d)
	if r.managed == "" && r.retiring == "" || r.phase() == kafkaIdle && !d.HasChange(kafkaSuperUserKey) {
		return nil, nil
	}
	old, desired := d.GetChange(kafkaSuperUserKey)
	// One apply may finish a previous deletion and start the next switch.
	// Re-read the service after cleanup before planning that switch.
	for {
		svc, err := findServiceByID(ctx, conn, id)
		if err != nil {
			return nil, err
		}
		users, err := kafkaRotationUsers(ctx, conn, id)
		if err != nil {
			return nil, err
		}
		active, _ := svc.Parameters["superUser"].(string)
		status := aws.StringValue(svc.Status)
		if (status == ServiceStatusError || status == ServiceStatusReady) && r.canRollbackFirstCreate(svc, desired.(string), users) {
			// ERROR can hide the user. READY with no matching ID means
			// deletion already completed, possibly after a waiter timed out.
			if status == ServiceStatusError || users[r.managed] != "" {
				if err := deleteKafkaUserByID(ctx, conn, id, r.managed, d.Timeout(schema.TimeoutUpdate)); err != nil {
					return nil, err
				}
			}
			return nil, (kafkaRotation{}).save(d)
		}
		if status == ServiceStatusReady {
			if active != old && active != desired {
				return nil, fmt.Errorf("Kafka administrator changed to %q outside Terraform: refresh the service before rotating it", active)
			}
			r, err = r.next(active, desired.(string), users)
			if err != nil {
				return nil, err
			}
			// With authz disabled the backend accepts a nonexistent superUser.
			// Reject a typo before PUT, then verify again before DELETE.
			if r.phase() == kafkaSwitching && !kafkaSuperUserPasswordSet(d) && kafkaUserIDByName(users, r.target) == "" {
				// The SDK otherwise persists the rejected name and drops the old password.
				previousBlock, _ := d.GetChange("kafka")
				if err := d.Set("kafka", previousBlock); err != nil {
					return nil, err
				}
				return nil, fmt.Errorf("Kafka administrator %q does not exist", r.target)
			}
			if err := r.save(d); err != nil || r.phase() != kafkaCleaning {
				return users, err
			}
		} else if status == ServiceStatusError && r.canRollbackFailedCreate(active, desired.(string), users) {
			// Keep the switching state until DELETE succeeds so rollback is retryable.
			r = kafkaRotation{managed: r.retiring, retiring: r.managed}
		} else if status != ServiceStatusError || r.phase() != kafkaCleaning || users[r.retiring] != "" {
			return nil, fmt.Errorf("Kafka administrator rotation is incomplete: service %s must be READY before retrying", id)
		}
		if err := cleanupKafkaRotation(ctx, conn, d, svc, r, users); err != nil {
			return nil, err
		}
		if active == desired {
			return nil, nil
		}
		r.retiring = ""
	}
}

func finishKafkaSuperUserRotation(ctx context.Context, conn *paas.PaaS, d *schema.ResourceData, id string, svc *paas.Service) error {
	r := readKafkaRotation(d)
	// A switch between external users has no ownership state to persist.
	// Still verify the PUT result without requesting access to ListUsers.
	if r.phase() != kafkaSwitching && d.HasChange(kafkaSuperUserKey) {
		r.target, _ = d.Get(kafkaSuperUserKey).(string)
	}
	if r.phase() != kafkaSwitching {
		return nil
	}
	if svc == nil || aws.StringValue(svc.Id) != id || aws.StringValue(svc.Status) != ServiceStatusReady {
		return fmt.Errorf("cannot verify Kafka administrator for PaaS Service (%s)", id)
	}
	var users map[string]string
	if r.managed != "" || r.retiring != "" {
		var err error
		users, err = kafkaRotationUsers(ctx, conn, id)
		if err != nil {
			return err
		}
	}
	active, _ := svc.Parameters["superUser"].(string)
	r = r.observe(active, users)
	if r.phase() == kafkaSwitching {
		return fmt.Errorf("PaaS Service (%s) has not switched to Kafka administrator %s", id, r.target)
	}
	if err := r.save(d); err != nil {
		return err
	}
	return cleanupKafkaRotation(ctx, conn, d, svc, r, users)
}

func cleanupKafkaRotation(ctx context.Context, conn *paas.PaaS, d *schema.ResourceData, svc *paas.Service, r kafkaRotation, users map[string]string) error {
	if r.phase() != kafkaCleaning {
		return nil
	}
	active, _ := svc.Parameters["superUser"].(string)
	if r.retiring == r.managed || (active != "" && users[r.retiring] == active) {
		return fmt.Errorf("cannot safely delete Kafka administrator (%s)", r.retiring)
	}
	// A failed asynchronous DELETE drops the user from ListUsers. PaaS
	// accepts a retry by ID in ERROR only after verifying the active user.
	retry := aws.StringValue(svc.Status) == ServiceStatusError
	if active == "" || kafkaUserIDByName(users, active) == "" {
		return fmt.Errorf("cannot verify active Kafka administrator %q", active)
	}
	if retry || users[r.retiring] != "" {
		if err := deleteKafkaUserByID(ctx, conn, d.Id(), r.retiring, d.Timeout(schema.TimeoutUpdate)); err != nil {
			return err
		}
	}
	r.retiring = ""
	return r.save(d)
}

func kafkaUserIDByName(users map[string]string, name string) string {
	for id, listed := range users {
		if listed == name {
			return id
		}
	}
	return ""
}
