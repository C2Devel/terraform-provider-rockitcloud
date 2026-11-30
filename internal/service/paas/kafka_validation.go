package paas

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go/service/ec2"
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
