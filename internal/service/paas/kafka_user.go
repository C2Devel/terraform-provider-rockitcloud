package paas

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/aws/aws-sdk-go/service/paas"
	"github.com/hashicorp/aws-sdk-go-base/v2/awsv1shim/v2/tfawserr"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
)

func ResourceKafkaUser() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceKafkaUserCreate,
		ReadContext:   resourceKafkaUserRead,
		DeleteContext: resourceKafkaUserDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		// Each operation switches the service to UPDATING for one to two minutes,
		// and operations on the same service are serialized.
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(30 * time.Minute),
			Delete: schema.DefaultTimeout(30 * time.Minute),
		},

		Schema: map[string]*schema.Schema{
			"name": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: services.ValidateKafkaUserName,
			},
			// The cloud does not change the password of an existing Kafka user
			// (ModifyUser returns InvalidParameterValue), so a new password replaces the user.
			"password": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				Sensitive:    true,
				ValidateFunc: services.ValidateKafkaPassword,
			},
			"service_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"user_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
	}
}

const kafkaUserNotFoundCode = "UserNotFound"

func findKafkaUserService(ctx context.Context, conn *paas.PaaS, serviceID string) (*paas.Service, error) {
	service, err := findServiceByID(ctx, conn, serviceID)
	if err != nil {
		return nil, fmt.Errorf("reading PaaS Service (%s): %w", serviceID, err)
	}
	if serviceType := aws.StringValue(service.ServiceType); serviceType != services.ServiceTypeKafka {
		return nil, fmt.Errorf("PaaS Service (%s) has type %q, aws_paas_kafka_user supports only %q services", serviceID, serviceType, services.ServiceTypeKafka)
	}
	return service, nil
}

func resourceKafkaUserCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	conn := meta.(*conns.AWSClient).PaaSConn
	serviceID := d.Get("service_id").(string)
	name := d.Get("name").(string)

	if _, err := findKafkaUserService(ctx, conn, serviceID); err != nil {
		return diag.FromErr(err)
	}

	lockPaaSService(serviceID)
	defer unlockPaaSService(serviceID)

	userID, err := createKafkaUser(ctx, conn, serviceID, name, d.Get("password").(string), d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}
	d.SetId(KafkaUserCreateResourceID(serviceID, userID))
	// A failed asynchronous create can hide the user from ListUsers.
	// Keep the confirmed ID for deletion even if the first Read never runs.
	if err := d.Set("user_id", userID); err != nil {
		return diag.FromErr(err)
	}

	if _, err := waitServiceUpdated(ctx, conn, serviceID, d.Timeout(schema.TimeoutCreate)); err != nil {
		return diag.Errorf("error waiting for PaaS Service (%s) to update: %s", serviceID, err)
	}

	return resourceKafkaUserRead(ctx, d, meta)
}

func resourceKafkaUserRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	conn := meta.(*conns.AWSClient).PaaSConn

	serviceID, id, err := KafkaUserParseResourceID(d.Id())

	if err != nil {
		return diag.FromErr(err)
	}

	service, err := findKafkaUserService(ctx, conn, serviceID)
	if err != nil {
		if !d.IsNewResource() && tfresource.NotFound(err) {
			d.SetId("")
			return nil
		}
		return diag.FromErr(err)
	}
	user, err := findServiceUserByID(ctx, conn, serviceID, id)

	if !d.IsNewResource() && tfresource.NotFound(err) {
		// ListUsers drops the user before the broker update finishes. Keep a
		// confirmed ID for a retry if the asynchronous deletion failed.
		if d.Get("user_id") == id && aws.StringValue(service.Status) != ServiceStatusReady {
			return nil
		}
		log.Printf("[WARN] PaaS Kafka User (%s) not found, removing from state", d.Id())
		d.SetId("")
		return nil
	}

	if err != nil {
		return diag.Errorf("error reading PaaS Kafka User (%s): %s", d.Id(), err)
	}

	d.Set("name", user.Name)
	d.Set("service_id", serviceID)
	d.Set("user_id", user.Id)

	// DescribeUser returns the password in plain text, so changes made outside of
	// Terraform are detected and the password is restored on import.
	if v, ok := user.Parameters["password"].(string); ok && v != "" {
		d.Set("password", v)
	}

	return nil
}

func resourceKafkaUserDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	conn := meta.(*conns.AWSClient).PaaSConn

	serviceID, id, err := KafkaUserParseResourceID(d.Id())

	if err != nil {
		return diag.FromErr(err)
	}

	if _, err := findKafkaUserService(ctx, conn, serviceID); err != nil {
		if tfresource.NotFound(err) {
			return nil
		}
		return diag.FromErr(err)
	}
	err = deleteKafkaUserByID(ctx, conn, serviceID, id, d.Timeout(schema.TimeoutDelete))
	if tfawserr.ErrCodeEquals(err, ServiceNotFoundCode) {
		return nil
	}
	return diag.FromErr(err)
}

// The caller holds the service lock and must persist the new ID before waiting.
func createKafkaUser(ctx context.Context, conn *paas.PaaS, serviceID, name, password string, timeout time.Duration) (string, error) {
	input := &paas.CreateUserInput{
		ServiceId: aws.String(serviceID),
		User: &paas.UserCreateRequest{
			Name:       aws.String(name),
			Parameters: map[string]interface{}{"password": password},
		},
	}

	log.Printf("[DEBUG] Creating PaaS Kafka User (%s) in Service (%s)", name, serviceID)
	output, err := tfresource.RetryWhenContext(ctx, timeout, func() (interface{}, error) {
		return conn.CreateUserWithContext(ctx, input, request.WithLogLevel(aws.LogOff))
	}, kafkaUserRetryable)
	if err != nil {
		return "", fmt.Errorf("creating PaaS Kafka User (%s) in Service (%s): %w", name, serviceID, err)
	}

	created, _ := output.(*paas.CreateUserOutput)
	if created == nil || created.User == nil || aws.StringValue(created.User.Id) == "" {
		return "", fmt.Errorf("creating PaaS Kafka User (%s) in Service (%s): API returned no user ID", name, serviceID)
	}
	return aws.StringValue(created.User.Id), nil
}

func deleteKafkaUserByID(ctx context.Context, conn *paas.PaaS, serviceID, id string, timeout time.Duration) error {
	lockPaaSService(serviceID)
	defer unlockPaaSService(serviceID)

	input := &paas.DeleteUserInput{ServiceId: aws.String(serviceID), UserId: aws.String(id)}
	log.Printf("[DEBUG] Deleting PaaS Kafka User (%s) in Service (%s)", id, serviceID)
	_, err := tfresource.RetryWhenContext(ctx, timeout, func() (interface{}, error) {
		return conn.DeleteUserWithContext(ctx, input)
	}, kafkaUserRetryable)
	if tfawserr.ErrCodeEquals(err, ResourceDoesNotExistCode, kafkaUserNotFoundCode) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("deleting PaaS Kafka User (%s) in Service (%s): %w", id, serviceID, err)
	}
	if _, err := waitServiceUpdated(ctx, conn, serviceID, timeout); err != nil {
		return fmt.Errorf("waiting for PaaS Service (%s) to update: %w", serviceID, err)
	}
	return nil
}

// kafkaUserRetryable retries user operations while the service is busy with another task.
// The cloud returns OperationNotAllowed both for a busy service and for deleting the user
// set as super_user of the service ("choose another Kafka ACL administrator"); the latter
// is returned at once instead of being retried until the timeout.
func kafkaUserRetryable(err error) (bool, error) {
	if tfawserr.ErrCodeEquals(err, OperationNotAllowedCode) && !tfawserr.ErrMessageContains(err, OperationNotAllowedCode, kafkaSuperUserDeleteMessage) {
		return true, err
	}

	return false, err
}

const kafkaSuperUserDeleteMessage = "ACL administrator"

const kafkaUserResourceIDSeparator = "/"

func KafkaUserCreateResourceID(serviceID, userID string) string {
	parts := []string{serviceID, userID}
	id := strings.Join(parts, kafkaUserResourceIDSeparator)

	return id
}

func KafkaUserParseResourceID(id string) (string, string, error) {
	parts := strings.Split(id, kafkaUserResourceIDSeparator)

	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return parts[0], parts[1], nil
	}

	return "", "", fmt.Errorf("unexpected format for ID (%[1]s), expected service-id%[2]suser-id", id, kafkaUserResourceIDSeparator)
}
