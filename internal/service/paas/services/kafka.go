package services

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// kafkaVersionAllowed lists supported Kafka versions per K2 Cloud PaaS:
// https://docs.k2.cloud/en/api/paas/parameters/kafka.html
var kafkaVersionAllowed = []string{"3.6.1", "3.7.0"}

// kafkaSASLMechanismAllowed lists the SASL mechanisms of PaaS Kafka (paas_v4_4); SCRAM-SHA-512 is the default.
var kafkaSASLMechanismAllowed = []string{"SCRAM-SHA-256", "SCRAM-SHA-512"}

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

func (s kafkaManager) serviceParametersSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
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
			ValidateFunc: validation.StringIsNotEmpty,
		},
		KafkaParameterSuperUserPassword: {
			Type:         schema.TypeString,
			Optional:     true,
			Sensitive:    true,
			ValidateFunc: validation.StringIsNotEmpty,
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
