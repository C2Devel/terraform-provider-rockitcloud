package paas

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go/service/ec2"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
)

// kafkaMinDataVolumeSize is the minimum Kafka data volume size (GiB) accepted by K2 Cloud.
// The platform lowered it from 64 to 8 GiB on 2026-05-27 (K2 Cloud changelog, May 2026, "Fixes").
const kafkaMinDataVolumeSize = 8

type kafkaServiceConfig struct {
	isKafka                             bool
	highAvailability                    bool
	hasCoordinatorBlock                 bool
	hasCoordinatorRole                  bool
	hasDataVolume                       bool
	dataVolumeSize                      int
	dataVolumeType                      string
	hasCoordinatorDataVolume            bool
	coordinatorDataVolumeSize           int
	coordinatorDataVolumeType           string
	skipDataVolumeValidation            bool
	skipCoordinatorDataVolumeValidation bool
}

// validateKafkaServiceConfiguration enforces Kafka CreateService rules from K2 Cloud:
// https://docs.k2.cloud/en/api/paas/actions/CreateService.html
//
// - additionalRoles: only "coordinator"; cannot be used together with coordinator (schema ConflictsWith).
// - coordinator: required when serviceType is kafka, highAvailability is true, and additionalRoles is not set.
//
// Non-HA Kafka on K2 Cloud uses additional_roles = ["coordinator"] to combine broker and coordinator;
// a dedicated coordinator block without additional_roles is rejected by the platform for single-node clusters.
func validateKafkaServiceConfiguration(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	// ClickHouse also uses additional_roles and coordinator, but with its own rules.
	if _, ok := d.GetOk(services.ClickHouse.ServiceType()); ok {
		return validateClickHouseServiceConfiguration(d)
	}

	config := kafkaServiceConfig{
		skipDataVolumeValidation: !d.NewValueKnown("data_volume.0.size") ||
			(d.Id() != "" && !d.HasChange("data_volume.0.size") && !d.HasChange("data_volume.0.type")),
		skipCoordinatorDataVolumeValidation: !d.NewValueKnown("coordinator.0.data_volume_size") ||
			(d.Id() != "" && !d.HasChange("coordinator.0.data_volume_size") && !d.HasChange("coordinator.0.data_volume_type")),
	}

	if _, ok := d.GetOk(services.Kafka.ServiceType()); ok {
		config.isKafka = true
	}

	// Default schema value is false; GetOk is false when the attribute is false or unset.
	if v, ok := d.GetOk("high_availability"); ok {
		config.highAvailability = v.(bool)
	}

	if v, ok := d.GetOk("data_volume"); ok {
		if list, ok := v.([]interface{}); ok && len(list) > 0 && list[0] != nil {
			config.hasDataVolume = true
			volumeMap := list[0].(map[string]interface{})
			config.dataVolumeSize = volumeMap["size"].(int)
			if d.NewValueKnown("data_volume.0.type") {
				config.dataVolumeType, _ = volumeMap["type"].(string)
			}
		}
	}

	if v, ok := d.GetOk("coordinator"); ok {
		if list, ok := v.([]interface{}); ok && len(list) > 0 && list[0] != nil {
			config.hasCoordinatorBlock = true

			coordinatorMap := list[0].(map[string]interface{})
			if d.NewValueKnown("coordinator.0.data_volume_type") {
				config.coordinatorDataVolumeType, _ = coordinatorMap["data_volume_type"].(string)
			}
			if size, ok := coordinatorMap["data_volume_size"].(int); ok && size > 0 {
				config.hasCoordinatorDataVolume = true
				config.coordinatorDataVolumeSize = size
			}
		}
	}

	if v, ok := d.GetOk("additional_roles"); ok {
		for _, r := range v.([]interface{}) {
			if s, ok := r.(string); ok && s == "coordinator" {
				config.hasCoordinatorRole = true
				break
			}
		}
	}

	return validateKafkaServiceConfig(config)
}

func validateKafkaServiceConfig(config kafkaServiceConfig) error {
	if !config.isKafka {
		if config.hasCoordinatorRole {
			return fmt.Errorf("additional_roles is supported only for kafka services")
		}
		if config.hasCoordinatorBlock {
			return fmt.Errorf("coordinator is supported only for kafka services")
		}
		return nil
	}

	if config.hasDataVolume && !config.skipDataVolumeValidation {
		if err := validateKafkaDataVolume("data_volume.size", config.dataVolumeType, config.dataVolumeSize); err != nil {
			return err
		}
	}

	if config.hasCoordinatorBlock && !config.skipCoordinatorDataVolumeValidation {
		if !config.hasCoordinatorDataVolume {
			return fmt.Errorf("kafka coordinator.data_volume_size must be set to at least %d GiB", kafkaMinDataVolumeSize)
		}
		if err := validateKafkaDataVolume("coordinator.data_volume_size", config.coordinatorDataVolumeType, config.coordinatorDataVolumeSize); err != nil {
			return err
		}
	}

	if config.highAvailability {
		if config.hasCoordinatorRole || config.hasCoordinatorBlock {
			return nil
		}
		return fmt.Errorf(
			"kafka with high_availability = true requires a \"coordinator\" block or additional_roles = [\"coordinator\"] " +
				"(CreateService: coordinator is required when highAvailability is true and additionalRoles is not set; " +
				"see https://docs.k2.cloud/en/api/paas/actions/CreateService.html)",
		)
	}

	if config.hasCoordinatorRole {
		return nil
	}
	if config.hasCoordinatorBlock {
		return fmt.Errorf(
			"kafka with high_availability = false requires additional_roles = [\"coordinator\"]; " +
				"a dedicated \"coordinator\" block is not supported for non-HA Kafka on K2 Cloud",
		)
	}
	return fmt.Errorf(
		"kafka with high_availability = false requires additional_roles = [\"coordinator\"]",
	)
}

func validateKafkaDataVolume(field, volumeType string, size int) error {
	minimum, increment := kafkaMinDataVolumeSize, 1
	switch volumeType {
	case ec2.VolumeTypeSt2:
		minimum, increment = 32, 8
	case ec2.VolumeTypeGp2, ec2.VolumeTypeIo2:
		increment = 8
	case "st3":
		minimum = 20
	}

	if size < minimum {
		if volumeType != "" {
			return fmt.Errorf("kafka %s must be at least %d GiB for volume type %s", field, minimum, volumeType)
		}
		return fmt.Errorf("kafka %s must be at least %d GiB", field, minimum)
	}
	if size%increment != 0 {
		return fmt.Errorf("kafka %s must be a multiple of %d GiB for volume type %s", field, increment, volumeType)
	}
	return nil
}

type kafkaAuthenticationConfig struct {
	isNewService      bool
	enablingTLSOnHA   bool
	tls               bool
	external          bool
	sasl              bool
	authz             bool
	superUser         string
	superUserPassword bool
}

// validateKafkaAuthenticationConfiguration enforces the dependencies between the Kafka
// authentication parameters that the cloud checks in CreateService and PatchServiceParameters
// (paas_v4_4), and forces replacement when TLS is disabled: the cloud does not disable TLS
// on an existing service. TLS can be enabled on an existing single-node service only.
func validateKafkaAuthenticationConfiguration(d *schema.ResourceDiff) error {
	if _, ok := d.GetOk(services.Kafka.ServiceType()); !ok {
		return nil
	}

	prefix := services.Kafka.ServiceType() + ".0."
	for _, k := range []string{"tls", "external", "sasl", "authz", "super_user"} {
		// The parameters are Computed, so a parameter that is not set in the configuration
		// is unknown in the plan of a new service and is not sent to the cloud (false or empty).
		// A parameter set to a value that is not known yet is not validated.
		if !d.NewValueKnown(prefix+k) && !kafkaParameterUnsetInConfig(d, k) {
			return nil
		}
	}

	config := kafkaAuthenticationConfig{
		isNewService: d.Id() == "",
	}
	if d.Id() != "" && d.HasChange(prefix+"tls") {
		highAvailability, _ := d.Get("high_availability").(bool)
		o, n := d.GetChange(prefix + "tls")
		config.enablingTLSOnHA = highAvailability && !o.(bool) && n.(bool)
	}
	config.tls, _ = d.Get(prefix + "tls").(bool)
	config.external, _ = d.Get(prefix + "external").(bool)
	config.sasl, _ = d.Get(prefix + "sasl").(bool)
	config.authz, _ = d.Get(prefix + "authz").(bool)
	config.superUser, _ = d.Get(prefix + "super_user").(string)
	// Only the presence of the password matters, and a generated password is unknown in the plan.
	passwordKey := prefix + services.KafkaParameterSuperUserPassword
	if password, _ := d.Get(passwordKey).(string); password != "" || !d.NewValueKnown(passwordKey) {
		config.superUserPassword = true
	}

	if err := validateKafkaAuthenticationConfig(config); err != nil {
		return err
	}

	// The cloud does not change passwords of Kafka users and does not delete the super user,
	// so the password of the managed super user is changed together with its name.
	if d.Id() != "" && d.HasChange(passwordKey) && !d.HasChange(prefix+"super_user") {
		if o, _ := d.GetChange(passwordKey); o.(string) != "" {
			return fmt.Errorf(
				"kafka super_user_password cannot be changed for the existing super user, because the cloud does not change " +
					"passwords of Kafka users: to rotate the password, set super_user to a new user name together with the new password, " +
					"and the provider creates the new user, switches super_user to it and deletes the previous one",
			)
		}
	}

	if d.Id() != "" && d.HasChange(prefix+"tls") {
		if o, n := d.GetChange(prefix + "tls"); o.(bool) && !n.(bool) {
			return d.ForceNew(prefix + "tls")
		}
	}

	return nil
}

// kafkaParameterUnsetInConfig reports whether the kafka block parameter is absent in the configuration.
// Without the raw configuration (it is not available in some SDK code paths) the parameter is
// considered absent.
func kafkaParameterUnsetInConfig(d *schema.ResourceDiff, key string) bool {
	rawConfig := d.GetRawConfig()
	if rawConfig.IsNull() {
		return true
	}
	if !rawConfig.IsKnown() || !rawConfig.Type().HasAttribute(services.ServiceTypeKafka) {
		return false
	}
	rawKafka := rawConfig.GetAttr(services.ServiceTypeKafka)
	if rawKafka.IsNull() || !rawKafka.IsKnown() || rawKafka.LengthInt() == 0 {
		return false
	}
	rawParameters := rawKafka.Index(cty.NumberIntVal(0))
	if rawParameters.IsNull() || !rawParameters.IsKnown() || !rawParameters.Type().HasAttribute(key) {
		return false
	}
	return rawParameters.GetAttr(key).IsNull()
}

func validateKafkaAuthenticationConfig(config kafkaAuthenticationConfig) error {
	if config.external && !config.tls {
		return fmt.Errorf("kafka external = true requires tls = true")
	}
	if config.sasl && !config.external {
		return fmt.Errorf("kafka sasl = true requires external = true")
	}
	if config.enablingTLSOnHA {
		return fmt.Errorf("kafka tls cannot be enabled on an existing service with high_availability = true: " +
			"the cloud enables TLS of a high availability service only on creation")
	}
	// The cloud also requires mtls = true, which is its default value when TLS is enabled.
	if config.authz && !config.sasl {
		return fmt.Errorf("kafka authz = true requires sasl = true")
	}
	if config.authz && config.superUser == "" {
		return fmt.Errorf("kafka authz = true requires super_user")
	}
	if config.superUserPassword && config.superUser == "" {
		return fmt.Errorf("kafka super_user_password requires super_user")
	}
	if config.isNewService && config.superUser != "" && !config.superUserPassword {
		return fmt.Errorf(
			"kafka super_user must name an existing Kafka user: when creating a service, " +
				"set super_user_password so that the provider creates the super user",
		)
	}
	return nil
}
