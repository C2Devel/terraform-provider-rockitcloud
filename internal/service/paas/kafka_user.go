package paas

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/aws/aws-sdk-go/service/paas"
	"github.com/hashicorp/aws-sdk-go-base/v2/awsv1shim/v2/tfawserr"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
)

// Kafka user names accepted by the cloud: 1-64 characters [a-zA-Z0-9._-], except ANONYMOUS
// and names of the cluster nodes (kafka-<N> and kafka-<N>.<...>).
var (
	kafkaUserNameRegexp         = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	kafkaUserReservedNameRegexp = regexp.MustCompile(`^kafka-[0-9]+(\.|$)`)
)

func validateKafkaUserName(v interface{}, k string) (warnings []string, errors []error) {
	name, ok := v.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %q to be string", k)}
	}

	switch {
	case !kafkaUserNameRegexp.MatchString(name):
		errors = append(errors, fmt.Errorf("%q must be 1-64 characters long and contain only letters, digits, '.', '_' and '-', got %q", k, name))
	case name == "ANONYMOUS":
		errors = append(errors, fmt.Errorf("%q must not be ANONYMOUS", k))
	case kafkaUserReservedNameRegexp.MatchString(name):
		errors = append(errors, fmt.Errorf("%q must not match the names of the cluster nodes (kafka-<N>), got %q", k, name))
	}

	return warnings, errors
}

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
				ValidateFunc: validateKafkaUserName,
			},
			// The cloud does not change the password of an existing Kafka user
			// (ModifyUser returns InvalidParameterValue), so a new password replaces the user.
			"password": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				Sensitive:    true,
				ValidateFunc: validation.StringIsNotEmpty,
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

func resourceKafkaUserCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	conn := meta.(*conns.AWSClient).PaaSConn
	serviceID := d.Get("service_id").(string)
	name := d.Get("name").(string)

	service, err := findServiceByID(ctx, conn, serviceID)

	if err != nil {
		return diag.Errorf("error reading PaaS Service (%s): %s", serviceID, err)
	}

	if serviceType := aws.StringValue(service.ServiceType); serviceType != services.ServiceTypeKafka {
		return diag.Errorf("PaaS Service (%s) has type %q, aws_paas_kafka_user supports only %q services",
			serviceID, serviceType, services.ServiceTypeKafka)
	}

	input := &paas.CreateUserInput{
		ServiceId: aws.String(serviceID),
		User: &paas.UserCreateRequest{
			Name: aws.String(name),
			Parameters: map[string]interface{}{
				"password": d.Get("password").(string),
			},
		},
	}

	lockPaaSService(serviceID)
	defer unlockPaaSService(serviceID)

	log.Printf("[DEBUG] Creating PaaS Kafka User (%s) in Service (%s)", name, serviceID)
	outputRaw, err := tfresource.RetryWhenContext(ctx, d.Timeout(schema.TimeoutCreate), func() (interface{}, error) {
		return conn.CreateUserWithContext(ctx, input, request.WithLogLevel(aws.LogOff))
	}, kafkaUserRetryable)

	if err != nil {
		return diag.Errorf("error creating PaaS Kafka User (%s) in Service (%s): %s", name, serviceID, err)
	}

	output := outputRaw.(*paas.CreateUserOutput)
	if output == nil || output.User == nil || aws.StringValue(output.User.Id) == "" {
		return diag.Errorf("error creating PaaS Kafka User (%s) in Service (%s): API returned no user ID", name, serviceID)
	}
	d.SetId(KafkaUserCreateResourceID(serviceID, aws.StringValue(output.User.Id)))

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

	user, err := findServiceUserByID(ctx, conn, serviceID, id)

	if !d.IsNewResource() && tfresource.NotFound(err) {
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

	input := &paas.DeleteUserInput{
		ServiceId: aws.String(serviceID),
		UserId:    aws.String(id),
	}

	lockPaaSService(serviceID)
	defer unlockPaaSService(serviceID)

	log.Printf("[DEBUG] Deleting PaaS Kafka User (%s)", d.Id())
	_, err = tfresource.RetryWhenContext(ctx, d.Timeout(schema.TimeoutDelete), func() (interface{}, error) {
		return conn.DeleteUserWithContext(ctx, input)
	}, kafkaUserRetryable)

	if tfawserr.ErrCodeEquals(err, ServiceNotFoundCode, ResourceDoesNotExistCode) {
		log.Printf("[WARN] PaaS Kafka User (%s) not found, removing from state", d.Id())
		return nil
	}

	if err != nil {
		return diag.Errorf("error deleting PaaS Kafka User (%s): %s", d.Id(), err)
	}

	if _, err := waitServiceUpdated(ctx, conn, serviceID, d.Timeout(schema.TimeoutDelete)); err != nil {
		return diag.Errorf("error waiting for PaaS Service (%s) to update: %s", serviceID, err)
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
