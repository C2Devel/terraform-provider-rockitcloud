package paas

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/hashicorp/terraform-provider-aws/internal/conns"
	"github.com/hashicorp/terraform-provider-aws/internal/tfresource"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kmsg"
)

const (
	kafkaACLResourceTypeTopic           = "topic"
	kafkaACLResourceTypeGroup           = "group"
	kafkaACLResourceTypeCluster         = "cluster"
	kafkaACLResourceTypeTransactionalID = "transactional_id"

	// kafkaACLClusterResourceName is the only resource name of the cluster resource type.
	kafkaACLClusterResourceName = "kafka-cluster"

	kafkaACLPatternTypeLiteral  = "literal"
	kafkaACLPatternTypePrefixed = "prefixed"

	kafkaACLPermissionTypeAllow = "allow"
	kafkaACLPermissionTypeDeny  = "deny"

	kafkaACLResourceIDSeparator = "/"
	kafkaACLResourceIDParts     = 8
)

var kafkaACLOperations = map[string]kadm.ACLOperation{
	"all":              kadm.OpAll,
	"alter":            kadm.OpAlter,
	"alter_configs":    kadm.OpAlterConfigs,
	"cluster_action":   kadm.OpClusterAction,
	"create":           kadm.OpCreate,
	"delete":           kadm.OpDelete,
	"describe":         kadm.OpDescribe,
	"describe_configs": kadm.OpDescribeConfigs,
	"idempotent_write": kadm.OpIdempotentWrite,
	"read":             kadm.OpRead,
	"write":            kadm.OpWrite,
}

func kafkaACLOperationValues() []string {
	values := make([]string, 0, len(kafkaACLOperations))
	for k := range kafkaACLOperations {
		values = append(values, k)
	}
	return values
}

// kafkaACL is one ACL binding of a Kafka service.
type kafkaACL struct {
	ServiceID      string
	ResourceType   string
	ResourceName   string
	PatternType    string
	Principal      string
	Host           string
	Operation      string
	PermissionType string
}

func ResourceKafkaACL() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceKafkaACLCreate,
		ReadContext:   resourceKafkaACLRead,
		// Only kafka_connection can be changed in place.
		UpdateContext: resourceKafkaACLRead,
		DeleteContext: resourceKafkaACLDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourceKafkaACLImport,
		},

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(5 * time.Minute),
			Delete: schema.DefaultTimeout(5 * time.Minute),
		},

		CustomizeDiff: validateKafkaACLConfiguration,

		Schema: map[string]*schema.Schema{
			"kafka_connection": kafkaAdminConnectionSchema(),
			"host": {
				Type:         schema.TypeString,
				Optional:     true,
				ForceNew:     true,
				Default:      "*",
				ValidateFunc: validation.StringIsNotEmpty,
			},
			"operation": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.StringInSlice(kafkaACLOperationValues(), false),
			},
			"pattern_type": {
				Type:         schema.TypeString,
				Optional:     true,
				ForceNew:     true,
				Default:      kafkaACLPatternTypeLiteral,
				ValidateFunc: validation.StringInSlice([]string{kafkaACLPatternTypeLiteral, kafkaACLPatternTypePrefixed}, false),
			},
			"permission_type": {
				Type:         schema.TypeString,
				Optional:     true,
				ForceNew:     true,
				Default:      kafkaACLPermissionTypeAllow,
				ValidateFunc: validation.StringInSlice([]string{kafkaACLPermissionTypeAllow, kafkaACLPermissionTypeDeny}, false),
			},
			"principal": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validateKafkaACLPrincipal,
			},
			"resource_name": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.StringIsNotEmpty,
			},
			"resource_type": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
				ValidateFunc: validation.StringInSlice([]string{
					kafkaACLResourceTypeTopic,
					kafkaACLResourceTypeGroup,
					kafkaACLResourceTypeCluster,
					kafkaACLResourceTypeTransactionalID,
				}, false),
			},
			"service_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
		},
	}
}

func validateKafkaACLPrincipal(v interface{}, k string) (warnings []string, errors []error) {
	principal, ok := v.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %q to be string", k)}
	}

	name, found := strings.CutPrefix(principal, "User:")
	if !found || name == "" {
		return nil, []error{fmt.Errorf("%q must be in the format User:<name>, got %q", k, principal)}
	}

	if name != "*" {
		if _, errs := validateKafkaUserName(name, k); len(errs) > 0 {
			return nil, errs
		}
	}

	return nil, nil
}

func validateKafkaACLConfiguration(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if !d.NewValueKnown("resource_type") || !d.NewValueKnown("resource_name") {
		return nil
	}

	if d.Get("resource_type").(string) == kafkaACLResourceTypeCluster && d.Get("resource_name").(string) != kafkaACLClusterResourceName {
		return fmt.Errorf("resource_name must be %q for resource_type = %q", kafkaACLClusterResourceName, kafkaACLResourceTypeCluster)
	}

	return nil
}

func kafkaACLFromResourceData(d *schema.ResourceData) kafkaACL {
	return kafkaACL{
		ServiceID:      d.Get("service_id").(string),
		ResourceType:   d.Get("resource_type").(string),
		ResourceName:   d.Get("resource_name").(string),
		PatternType:    d.Get("pattern_type").(string),
		Principal:      d.Get("principal").(string),
		Host:           d.Get("host").(string),
		Operation:      d.Get("operation").(string),
		PermissionType: d.Get("permission_type").(string),
	}
}

// builder returns an ACL builder that matches exactly this ACL, for creating, describing and deleting it.
func (acl kafkaACL) builder() (*kadm.ACLBuilder, error) {
	b := kadm.NewACLs()

	switch acl.ResourceType {
	case kafkaACLResourceTypeTopic:
		b.Topics(acl.ResourceName)
	case kafkaACLResourceTypeGroup:
		b.Groups(acl.ResourceName)
	case kafkaACLResourceTypeCluster:
		b.Clusters()
	case kafkaACLResourceTypeTransactionalID:
		b.TransactionalIDs(acl.ResourceName)
	default:
		return nil, fmt.Errorf("unsupported Kafka ACL resource type %q", acl.ResourceType)
	}

	switch acl.PatternType {
	case kafkaACLPatternTypeLiteral:
		b.ResourcePatternType(kadm.ACLPatternLiteral)
	case kafkaACLPatternTypePrefixed:
		b.ResourcePatternType(kadm.ACLPatternPrefixed)
	default:
		return nil, fmt.Errorf("unsupported Kafka ACL pattern type %q", acl.PatternType)
	}

	switch acl.PermissionType {
	case kafkaACLPermissionTypeAllow:
		b.Allow(acl.Principal).AllowHosts(acl.Host)
	case kafkaACLPermissionTypeDeny:
		b.Deny(acl.Principal).DenyHosts(acl.Host)
	default:
		return nil, fmt.Errorf("unsupported Kafka ACL permission type %q", acl.PermissionType)
	}

	operation, ok := kafkaACLOperations[acl.Operation]
	if !ok {
		return nil, fmt.Errorf("unsupported Kafka ACL operation %q", acl.Operation)
	}
	b.Operations(operation)

	return b, nil
}

// matches reports whether the described ACL is exactly this ACL.
func (acl kafkaACL) matches(described kadm.DescribedACL) bool {
	resourceTypes := map[string]kmsg.ACLResourceType{
		kafkaACLResourceTypeTopic:           kmsg.ACLResourceTypeTopic,
		kafkaACLResourceTypeGroup:           kmsg.ACLResourceTypeGroup,
		kafkaACLResourceTypeCluster:         kmsg.ACLResourceTypeCluster,
		kafkaACLResourceTypeTransactionalID: kmsg.ACLResourceTypeTransactionalId,
	}
	patternTypes := map[string]kadm.ACLPattern{
		kafkaACLPatternTypeLiteral:  kadm.ACLPatternLiteral,
		kafkaACLPatternTypePrefixed: kadm.ACLPatternPrefixed,
	}
	permissionTypes := map[string]kmsg.ACLPermissionType{
		kafkaACLPermissionTypeAllow: kmsg.ACLPermissionTypeAllow,
		kafkaACLPermissionTypeDeny:  kmsg.ACLPermissionTypeDeny,
	}

	return described.Type == resourceTypes[acl.ResourceType] &&
		described.Name == acl.ResourceName &&
		described.Pattern == patternTypes[acl.PatternType] &&
		described.Principal == acl.Principal &&
		described.Host == acl.Host &&
		described.Operation == kafkaACLOperations[acl.Operation] &&
		described.Permission == permissionTypes[acl.PermissionType]
}

func (acl kafkaACL) ID() string {
	return strings.Join([]string{
		acl.ServiceID, acl.ResourceType, acl.PatternType, acl.Principal, acl.Host, acl.Operation, acl.PermissionType, acl.ResourceName,
	}, kafkaACLResourceIDSeparator)
}

// KafkaACLParseResourceID parses the ID of aws_paas_kafka_acl. The resource name is the last part,
// because group and transactional ID names can contain the separator.
func KafkaACLParseResourceID(id string) (kafkaACL, error) {
	parts := strings.SplitN(id, kafkaACLResourceIDSeparator, kafkaACLResourceIDParts)

	if len(parts) == kafkaACLResourceIDParts {
		ok := true
		for _, part := range parts {
			ok = ok && part != ""
		}
		if ok {
			return kafkaACL{
				ServiceID:      parts[0],
				ResourceType:   parts[1],
				PatternType:    parts[2],
				Principal:      parts[3],
				Host:           parts[4],
				Operation:      parts[5],
				PermissionType: parts[6],
				ResourceName:   parts[7],
			}, nil
		}
	}

	return kafkaACL{}, fmt.Errorf("unexpected format for ID (%[1]s), expected "+
		"service-id%[2]sresource-type%[2]spattern-type%[2]sprincipal%[2]shost%[2]soperation%[2]spermission-type%[2]sresource-name",
		id, kafkaACLResourceIDSeparator)
}

func kafkaACLConnectionOverride(d *schema.ResourceData) map[string]interface{} {
	if v, ok := d.Get("kafka_connection").([]interface{}); ok && len(v) > 0 && v[0] != nil {
		return v[0].(map[string]interface{})
	}
	return nil
}

func kafkaACLAdminClient(ctx context.Context, d *schema.ResourceData, meta interface{}, serviceID string) (*kadm.Client, error) {
	client := meta.(*conns.AWSClient)

	connection, err := resolveKafkaAdminConnection(ctx, client.PaaSConn, client.Region, serviceID, kafkaACLConnectionOverride(d))
	if err != nil {
		return nil, err
	}

	return newKafkaAdminClient(connection)
}

func resourceKafkaACLCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	acl := kafkaACLFromResourceData(d)

	b, err := acl.builder()
	if err != nil {
		return diag.FromErr(err)
	}

	admin, err := kafkaACLAdminClient(ctx, d, meta, acl.ServiceID)
	if err != nil {
		return diag.Errorf("error creating PaaS Kafka ACL (%s): %s", acl.ID(), err)
	}
	defer admin.Close()

	ctx, cancel := context.WithTimeout(ctx, d.Timeout(schema.TimeoutCreate))
	defer cancel()

	log.Printf("[DEBUG] Creating PaaS Kafka ACL (%s)", acl.ID())
	results, err := admin.CreateACLs(ctx, b)
	if err == nil {
		for _, result := range results {
			if result.Err != nil {
				err = result.Err
				break
			}
		}
	}

	if err != nil {
		return diag.Errorf("error creating PaaS Kafka ACL (%s): %s", acl.ID(), err)
	}

	d.SetId(acl.ID())

	return resourceKafkaACLRead(ctx, d, meta)
}

func resourceKafkaACLRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	acl, err := KafkaACLParseResourceID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	b, err := acl.builder()
	if err != nil {
		return diag.FromErr(err)
	}

	admin, err := kafkaACLAdminClient(ctx, d, meta, acl.ServiceID)

	if !d.IsNewResource() && tfresource.NotFound(err) {
		log.Printf("[WARN] PaaS Service (%s) of Kafka ACL (%s) not found, removing from state", acl.ServiceID, d.Id())
		d.SetId("")
		return nil
	}

	if err != nil {
		return diag.Errorf("error reading PaaS Kafka ACL (%s): %s", d.Id(), err)
	}
	defer admin.Close()

	results, err := admin.DescribeACLs(ctx, b)
	if err == nil {
		for _, result := range results {
			if result.Err != nil {
				err = result.Err
				break
			}
		}
	}

	if err != nil {
		return diag.Errorf("error reading PaaS Kafka ACL (%s): %s", d.Id(), err)
	}

	found := false
	for _, result := range results {
		for _, described := range result.Described {
			found = found || acl.matches(described)
		}
	}

	if !found {
		if d.IsNewResource() {
			return diag.Errorf("error reading PaaS Kafka ACL (%s): not found after creation", d.Id())
		}
		log.Printf("[WARN] PaaS Kafka ACL (%s) not found, removing from state", d.Id())
		d.SetId("")
		return nil
	}

	d.Set("service_id", acl.ServiceID)
	d.Set("resource_type", acl.ResourceType)
	d.Set("resource_name", acl.ResourceName)
	d.Set("pattern_type", acl.PatternType)
	d.Set("principal", acl.Principal)
	d.Set("host", acl.Host)
	d.Set("operation", acl.Operation)
	d.Set("permission_type", acl.PermissionType)

	return nil
}

func resourceKafkaACLDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	acl, err := KafkaACLParseResourceID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	b, err := acl.builder()
	if err != nil {
		return diag.FromErr(err)
	}

	admin, err := kafkaACLAdminClient(ctx, d, meta, acl.ServiceID)

	if tfresource.NotFound(err) {
		log.Printf("[WARN] PaaS Service (%s) of Kafka ACL (%s) not found, removing from state", acl.ServiceID, d.Id())
		return nil
	}

	if err != nil {
		return diag.Errorf("error deleting PaaS Kafka ACL (%s): %s", d.Id(), err)
	}
	defer admin.Close()

	ctx, cancel := context.WithTimeout(ctx, d.Timeout(schema.TimeoutDelete))
	defer cancel()

	log.Printf("[DEBUG] Deleting PaaS Kafka ACL (%s)", d.Id())
	results, err := admin.DeleteACLs(ctx, b)
	if err == nil {
		for _, result := range results {
			if result.Err != nil {
				err = result.Err
				break
			}
		}
	}

	if err != nil {
		return diag.Errorf("error deleting PaaS Kafka ACL (%s): %s", d.Id(), err)
	}

	return nil
}

func resourceKafkaACLImport(ctx context.Context, d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	if _, err := KafkaACLParseResourceID(d.Id()); err != nil {
		return nil, err
	}

	return []*schema.ResourceData{d}, nil
}
