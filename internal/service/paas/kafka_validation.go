package paas

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go/service/ec2"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
)

// kafkaMinDataVolumeSize is the minimum Kafka data volume size (GiB) accepted by K2 Cloud.
// The platform lowered it from 64 to 8 GiB on 2026-05-27 (K2 Cloud changelog, May 2026, "Fixes").
const kafkaMinDataVolumeSize = 8

func kafkaSupportsSASL(environment string, parameters map[string]interface{}) bool {
	var major, minor int
	if _, err := fmt.Sscanf(environment, "paas_v%d_%d", &major, &minor); err == nil {
		return major > 4 || major == 4 && minor >= 4
	}
	_, present := parameters["sasl"].(bool)
	return present
}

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
	unknown           map[string]bool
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
func validateKafkaAuthenticationConfiguration(d *schema.ResourceDiff, resource *schema.Resource) error {
	if _, ok := d.GetOk(services.Kafka.ServiceType()); !ok {
		return nil
	}

	// A pending cleanup or rollback can require an update even when the
	// configured administrator is already active. Recompute the service
	// status after the retry without clearing ownership in the plan.
	retrySwitch := d.Get(kafkaRotationPendingKey) == true &&
		(d.Get("status") == ServiceStatusError || d.Get(kafkaFirstAdminPendingKey) == true)
	if d.Id() != "" && (retrySwitch || d.Get(kafkaPendingDeleteIDKey) != "") {
		if err := d.SetNewComputed("status"); err != nil {
			return err
		}
	}

	// Mark dynamic replacements before checking dependencies. An unknown
	// password or administrator must not hide a known TLS downgrade.
	const tlsKey = kafkaBlockPrefix + "tls"
	disableTLS := false
	if d.Id() != "" && d.NewValueKnown(tlsKey) && d.HasChange(tlsKey) {
		oldTLS, newTLS := d.GetChange(tlsKey)
		disableTLS = oldTLS == true && newTLS == false
		if disableTLS {
			if err := d.ForceNew(tlsKey); err != nil {
				return err
			}
		}
	}
	replacing := d.Id() != "" && (disableTLS || kafkaServiceRequiresReplacement(d, resource))
	// Legacy diffs have no raw configuration to distinguish omitted values
	// from prior state. The SDK validates the replacement again without state.
	if replacing && d.GetRawConfig().IsNull() {
		return nil
	}
	config := kafkaAuthenticationConfig{
		isNewService: d.Id() == "" || replacing,
		unknown:      make(map[string]bool),
	}
	if !config.isNewService && d.NewValueKnown(tlsKey) && d.HasChange(tlsKey) {
		highAvailability, _ := d.Get("high_availability").(bool)
		o, n := d.GetChange(tlsKey)
		config.enablingTLSOnHA = highAvailability && !o.(bool) && n.(bool)
	}
	// The first replacement diff can inherit Optional+Computed settings
	// from the old cluster. Validate only the configured values on create.
	value := func(key string) interface{} {
		// Defer only dependencies that use an explicitly unknown value.
		if !d.NewValueKnown(kafkaBlockPrefix+key) && !kafkaParameterUnsetInConfig(d, key) {
			config.unknown[key] = true
			return nil
		}
		if replacing && kafkaParameterUnsetInConfig(d, key) {
			return nil
		}
		return d.Get(kafkaBlockPrefix + key)
	}
	config.tls, _ = value("tls").(bool)
	config.external, _ = value("external").(bool)
	config.sasl, _ = value("sasl").(bool)
	config.authz, _ = value("authz").(bool)
	config.superUser, _ = value("super_user").(string)
	// Only the presence of the password matters, and a generated password is unknown in the plan.
	passwordKnown := d.NewValueKnown(kafkaSuperUserPasswordKey)
	if password, _ := d.Get(kafkaSuperUserPasswordKey).(string); password != "" || !passwordKnown {
		config.superUserPassword = true
	}

	if err := validateKafkaAuthenticationConfig(config); err != nil {
		return err
	}

	// On first enabling TLS, the cloud defaults mTLS to true.
	if config.authz && !config.isNewService && !config.unknown["tls"] && !d.HasChange(tlsKey) {
		if mtls, ok := d.GetOkExists(kafkaBlockPrefix + "mtls"); ok && mtls == false {
			return fmt.Errorf("kafka authz = true requires mtls = true")
		}
	}

	// The cloud does not change passwords of Kafka users and does not delete the super user,
	// so the password of the managed super user is changed together with its name.
	// Removing the argument only stops credential verification.
	// A deferred password may resolve to the current value at apply.
	if passwordKnown && config.superUserPassword && !config.isNewService && !config.unknown["super_user"] &&
		d.HasChange(kafkaSuperUserPasswordKey) && !d.HasChange(kafkaSuperUserKey) {
		if o, _ := d.GetChange(kafkaSuperUserPasswordKey); o.(string) != "" {
			return fmt.Errorf(
				"kafka super_user_password cannot be changed for the existing super user, because the cloud does not change " +
					"passwords of Kafka users: to rotate the password, set super_user to a new user name together with the new password, " +
					"and the provider creates the new user, switches super_user to it and deletes the previous one",
			)
		}
	}

	return nil
}

// CustomizeDiff runs before the SDK clears the old ID for a replacement.
// Check the changed attributes against the service schema, including nested
// ForceNew fields such as kafka.0.sasl_mechanism.
func kafkaServiceRequiresReplacement(d *schema.ResourceDiff, root *schema.Resource) bool {
	for _, key := range d.GetChangedKeysPrefix("") {
		known := d.NewValueKnown(key)
		if known && !d.HasChange(key) {
			continue
		}
		path := key
		resource := root
		for resource != nil {
			field, rest, _ := strings.Cut(key, ".")
			attr := resource.Schema[field]
			if attr == nil {
				break
			}
			// ForceNew on the service block applies to its presence, not
			// to updates of fields such as kafka.0.tls inside that block.
			resource, _ = attr.Elem.(*schema.Resource)
			if resource == nil || rest == "#" {
				// Optional+Computed fields can be unknown even when omitted.
				if attr.ForceNew && (known || !attr.Computed || kafkaConfigHasValue(d.GetRawConfig(), path)) {
					return true
				}
				break
			}
			_, key, _ = strings.Cut(rest, ".")
		}
	}
	return false
}

func kafkaParameterUnsetInConfig(d *schema.ResourceDiff, key string) bool {
	return !kafkaConfigHasValue(d.GetRawConfig(), kafkaBlockPrefix+key)
}

// Follow SDK attribute paths through the raw configuration. An expression
// whose value is unknown until apply is present, unlike an omitted (null) field.
func kafkaConfigHasValue(value cty.Value, path string) bool {
	for _, part := range strings.Split(path, ".") {
		if value.IsNull() {
			return false
		}
		if !value.IsKnown() {
			// An entirely unknown set does not establish a cardinality
			// change. A known set with unknown elements does.
			return !(part == "#" && value.Type().IsSetType())
		}
		switch typ := value.Type(); {
		case typ.IsObjectType() && typ.HasAttribute(part):
			value = value.GetAttr(part)
		case typ.IsSetType():
			return part == "#"
		case typ.IsListType() || typ.IsTupleType():
			if part == "#" {
				return true
			}
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= value.LengthInt() {
				return false
			}
			value = value.Index(cty.NumberIntVal(int64(i)))
		default:
			return false
		}
	}
	return !value.IsNull()
}

func validateKafkaAuthenticationConfig(config kafkaAuthenticationConfig) error {
	if config.external && !config.tls && !config.unknown["tls"] {
		return fmt.Errorf("kafka external = true requires tls = true")
	}
	if config.sasl && !config.external && !config.unknown["external"] {
		return fmt.Errorf("kafka sasl = true requires external = true")
	}
	if config.enablingTLSOnHA {
		return fmt.Errorf("kafka tls cannot be enabled on an existing service with high_availability = true: " +
			"the cloud enables TLS of a high availability service only on creation")
	}
	// The cloud also requires mtls = true, which is its default value when TLS is enabled.
	if config.authz && !config.sasl && !config.unknown["sasl"] {
		return fmt.Errorf("kafka authz = true requires sasl = true")
	}
	// A computed intermediate flag cannot satisfy contradictory endpoints
	// of the authz -> sasl -> external -> tls dependency chain.
	if config.authz && !config.external && !config.unknown["external"] {
		return fmt.Errorf("kafka authz = true requires external = true")
	}
	if (config.sasl || config.authz) && !config.tls && !config.unknown["tls"] {
		return fmt.Errorf("kafka sasl or authz enabled requires tls = true")
	}
	if config.authz && config.superUser == "" && !config.unknown["super_user"] {
		return fmt.Errorf("kafka authz = true requires super_user")
	}
	if config.superUserPassword && config.superUser == "" && !config.unknown["super_user"] {
		return fmt.Errorf("kafka super_user_password requires super_user")
	}
	if config.isNewService && (config.authz || config.superUser != "") && !config.superUserPassword {
		return fmt.Errorf(
			"kafka super_user must name an existing Kafka user: when creating a service, " +
				"set super_user_password so that the provider creates the super user",
		)
	}
	return nil
}
