package services

import (
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// kafkaVersionAllowed lists supported Kafka versions per K2 Cloud PaaS:
// https://docs.k2.cloud/en/api/paas/parameters/kafka.html
var kafkaVersionAllowed = []string{"3.6.1", "3.7.0"}

// kafkaSASLMechanismAllowed lists the SASL mechanisms of PaaS Kafka (paas_v4_4); SCRAM-SHA-512 is the default.
var kafkaSASLMechanismAllowed = []string{"SCRAM-SHA-256", "SCRAM-SHA-512"}

// Kafka user names accepted by the cloud: 1-64 characters [a-zA-Z0-9._-], except ANONYMOUS
// and names of the cluster nodes (kafka-<N> and kafka-<N>.<...>).
var (
	kafkaUserNameRegexp         = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	kafkaUserReservedNameRegexp = regexp.MustCompile(`^kafka-[0-9]+(\.|$)`)
)

func ValidateKafkaUserName(v interface{}, k string) (warnings []string, errors []error) {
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

// kafka-configs.sh parses unescaped values and strips trailing spaces.
var invalidKafkaPassword = regexp.MustCompile(`[,\[\]=\x00-\x1f\x7f\x{0085}\x{2028}\x{2029}]| $`)

func ValidateKafkaPassword(value interface{}, key string) ([]string, []error) {
	password, _ := value.(string)
	if password == "" || invalidKafkaPassword.MatchString(password) {
		return nil, []error{fmt.Errorf("%s must be nonempty, cannot contain commas, brackets, = or control characters, and cannot end with a space", key)}
	}
	return nil, nil
}

type kafkaManager struct {
	service
}

var Kafka = kafkaManager{
	service{
		name:               ServiceTypeKafka,
		class:              []string{ServiceClassMessageBroker},
		defaultClass:       ServiceClassMessageBroker,
		allowArbitrator:    false,
		allowBackup:        false,
		dataVolumeRequired: true,
		usersEnabled:       false,
		databasesEnabled:   false,
		loggingEnabled:     true,
		monitoringEnabled:  true,
		// super_user must name an existing Kafka user, so authz and super_user are set after
		// the service and its super user are created.
		deferredParameters: []string{kafkaParameterAuthz, kafkaParameterSuperUser},
	},
}

// Kafka authentication parameters (paas_v4_4 and later).
//
// The service-level flags are Optional and Computed: a value that is not set in the configuration
// keeps the value of the service, so services where these settings were changed outside of Terraform
// do not get an unexpected diff. Dependencies between the flags are validated in CustomizeDiff
// (validateKafkaAuthenticationConfig).
const (
	kafkaParameterTLS           = "tls"
	kafkaParameterMTLS          = "mtls"
	kafkaParameterExternal      = "external"
	kafkaParameterSASL          = "sasl"
	kafkaParameterAuthz         = "authz"
	kafkaParameterSASLMechanism = "sasl_mechanism"
	kafkaParameterSuperUser     = "super_user"
	// KafkaParameterSuperUserPassword is not a service parameter: when it is set, the provider
	// manages the user named super_user itself (creates it before setting super_user and keeps
	// its password), so authz can be enabled in the same apply that creates the service.
	KafkaParameterSuperUserPassword = "super_user_password"

	kafkaAPIParameterSASLMechanism = "saslMechanism"
	kafkaAPIParameterSuperUser     = "superUser"
)

// Only aws_paas_service tracks ownership and unfinished administrator changes.
const (
	KafkaFirstAdminPending  = "first_super_user_pending"
	KafkaRotationSourceID   = "super_user_rotation_source_id"
	KafkaRotationTarget     = "super_user_rotation_target"
	KafkaRotationPending    = "super_user_rotation_pending"
	KafkaPendingDeleteID    = "pending_super_user_deletion_id"
	KafkaManagedSuperUserID = "managed_super_user_id"
)

func (s kafkaManager) serviceParametersSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		KafkaFirstAdminPending:  {Type: schema.TypeBool, Computed: true},
		KafkaRotationSourceID:   {Type: schema.TypeString, Computed: true},
		KafkaRotationTarget:     {Type: schema.TypeString, Computed: true},
		KafkaRotationPending:    {Type: schema.TypeBool, Computed: true},
		KafkaPendingDeleteID:    {Type: schema.TypeString, Computed: true},
		KafkaManagedSuperUserID: {Type: schema.TypeString, Computed: true},
		kafkaParameterAuthz: {
			Type:     schema.TypeBool,
			Optional: true,
			Computed: true,
		},
		kafkaParameterExternal: {
			Type:     schema.TypeBool,
			Optional: true,
			Computed: true,
		},
		kafkaParameterMTLS: {
			Type:     schema.TypeBool,
			Computed: true,
		},
		// Kafka options accept mixed scalar values.
		//lintignore:S006
		"options": {
			Type:     schema.TypeMap,
			Optional: true,
		},
		kafkaParameterSASL: {
			Type:     schema.TypeBool,
			Optional: true,
			Computed: true,
		},
		// The cloud rejects changing the SASL mechanism of an existing service.
		kafkaParameterSASLMechanism: {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ForceNew:     true,
			ValidateFunc: validation.StringInSlice(kafkaSASLMechanismAllowed, false),
		},
		kafkaParameterSuperUser: {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ValidateFunc: ValidateKafkaUserName,
		},
		KafkaParameterSuperUserPassword: {
			Type:         schema.TypeString,
			Optional:     true,
			Sensitive:    true,
			ValidateFunc: ValidateKafkaPassword,
		},
		// TLS can be enabled on an existing single-node service, but not on a high availability one,
		// and cannot be disabled: disabling forces replacement (see CustomizeDiff).
		kafkaParameterTLS: {
			Type:     schema.TypeBool,
			Optional: true,
			Computed: true,
		},
		"version": {
			Type:     schema.TypeString,
			Required: true,
			ForceNew: true,
			ValidateFunc: validation.StringInSlice(
				kafkaVersionAllowed,
				false,
			),
		},
	}
}

func (s kafkaManager) serviceParametersDataSourceSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		kafkaParameterAuthz: {
			Type:     schema.TypeBool,
			Computed: true,
		},
		kafkaParameterExternal: {
			Type:     schema.TypeBool,
			Computed: true,
		},
		kafkaParameterMTLS: {
			Type:     schema.TypeBool,
			Computed: true,
		},
		// Kafka options accept mixed scalar values.
		//lintignore:S006
		"options": {
			Type:     schema.TypeMap,
			Computed: true,
		},
		kafkaParameterSASL: {
			Type:     schema.TypeBool,
			Computed: true,
		},
		kafkaParameterSASLMechanism: {
			Type:     schema.TypeString,
			Computed: true,
		},
		kafkaParameterSuperUser: {
			Type:     schema.TypeString,
			Computed: true,
		},
		kafkaParameterTLS: {
			Type:     schema.TypeBool,
			Computed: true,
		},
		"version": {
			Type:     schema.TypeString,
			Computed: true,
		},
	}
}

func (s kafkaManager) expandServiceParameters(tfMap map[string]interface{}) ServiceParameters {
	if tfMap == nil {
		return nil
	}

	serviceParameters := ServiceParameters{}

	if v, ok := tfMap["options"].(map[string]interface{}); ok && len(v) > 0 {
		serviceParameters["options"] = v
	}

	if v, ok := tfMap["version"].(string); ok {
		serviceParameters["version"] = v
	}

	// Flags are passed only when enabled: environments before paas_v4_4 do not know them, and
	// ModifyServiceParameters resets an omitted flag to false. Because the flags are Computed,
	// tfMap holds the current values of the service when they are not set in the configuration,
	// so a parameters update does not disable authentication enabled outside of Terraform.
	for _, k := range []string{kafkaParameterTLS, kafkaParameterExternal, kafkaParameterSASL, kafkaParameterAuthz} {
		if v, ok := tfMap[k].(bool); ok && v {
			serviceParameters[k] = true
		}
	}

	if v, ok := tfMap[kafkaParameterSASLMechanism].(string); ok && v != "" {
		serviceParameters[kafkaAPIParameterSASLMechanism] = v
	}

	if v, ok := tfMap[kafkaParameterSuperUser].(string); ok && v != "" {
		serviceParameters[kafkaAPIParameterSuperUser] = v
	}

	return serviceParameters
}

func (s kafkaManager) flattenServiceParameters(serviceParameters ServiceParameters) map[string]interface{} {
	if serviceParameters == nil {
		return map[string]interface{}{}
	}

	tfMap := map[string]interface{}{}

	if v, ok := serviceParameters["options"].(map[string]interface{}); ok {
		tfMap["options"] = v
	}

	if v, ok := serviceParameters["version"].(string); ok {
		tfMap["version"] = v
	}

	for _, k := range []string{kafkaParameterTLS, kafkaParameterMTLS, kafkaParameterExternal, kafkaParameterSASL, kafkaParameterAuthz} {
		if v, ok := serviceParameters[k].(bool); ok {
			tfMap[k] = v
		}
	}

	if v, ok := serviceParameters[kafkaAPIParameterSASLMechanism].(string); ok {
		tfMap[kafkaParameterSASLMechanism] = v
	}

	if v, ok := serviceParameters[kafkaAPIParameterSuperUser].(string); ok {
		tfMap[kafkaParameterSuperUser] = v
	}

	return tfMap
}
