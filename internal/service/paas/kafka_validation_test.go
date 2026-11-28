package paas

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestValidateKafkaServiceConfig(t *testing.T) {
	testCases := []struct {
		name      string
		config    kafkaServiceConfig
		expectErr bool
	}{
		{
			name:   "non-kafka without kafka-only fields is allowed",
			config: kafkaServiceConfig{},
		},
		{
			name: "non-kafka rejects additional roles",
			config: kafkaServiceConfig{
				hasCoordinatorRole: true,
			},
			expectErr: true,
		},
		{
			name: "non-kafka rejects coordinator block",
			config: kafkaServiceConfig{
				hasCoordinatorBlock: true,
			},
			expectErr: true,
		},
		{
			name: "kafka rejects too-small service data volume",
			config: kafkaServiceConfig{
				isKafka:            true,
				hasDataVolume:      true,
				dataVolumeSize:     7,
				hasCoordinatorRole: true,
			},
			expectErr: true,
		},
		{
			name: "kafka rejects missing coordinator data volume size",
			config: kafkaServiceConfig{
				isKafka:             true,
				highAvailability:    true,
				hasCoordinatorBlock: true,
			},
			expectErr: true,
		},
		{
			name: "kafka rejects too-small coordinator data volume",
			config: kafkaServiceConfig{
				isKafka:                   true,
				highAvailability:          true,
				hasCoordinatorBlock:       true,
				hasCoordinatorDataVolume:  true,
				coordinatorDataVolumeSize: 7,
			},
			expectErr: true,
		},
		{
			name: "ha kafka accepts dedicated coordinator",
			config: kafkaServiceConfig{
				isKafka:                   true,
				highAvailability:          true,
				hasDataVolume:             true,
				dataVolumeSize:            64,
				hasCoordinatorBlock:       true,
				hasCoordinatorDataVolume:  true,
				coordinatorDataVolumeSize: 64,
			},
		},
		{
			name: "kafka accepts minimum service data volume",
			config: kafkaServiceConfig{
				isKafka:            true,
				hasDataVolume:      true,
				dataVolumeSize:     8,
				hasCoordinatorRole: true,
			},
		},
		{
			name: "ha kafka accepts minimum coordinator data volume",
			config: kafkaServiceConfig{
				isKafka:                   true,
				highAvailability:          true,
				hasDataVolume:             true,
				dataVolumeSize:            8,
				hasCoordinatorBlock:       true,
				hasCoordinatorDataVolume:  true,
				coordinatorDataVolumeSize: 8,
			},
		},
		{
			name: "ha kafka accepts combined coordinator role",
			config: kafkaServiceConfig{
				isKafka:            true,
				highAvailability:   true,
				hasDataVolume:      true,
				dataVolumeSize:     64,
				hasCoordinatorRole: true,
			},
		},
		{
			name: "ha kafka requires coordinator placement",
			config: kafkaServiceConfig{
				isKafka:          true,
				highAvailability: true,
				hasDataVolume:    true,
				dataVolumeSize:   64,
			},
			expectErr: true,
		},
		{
			name: "non-ha kafka requires combined coordinator role",
			config: kafkaServiceConfig{
				isKafka:        true,
				hasDataVolume:  true,
				dataVolumeSize: 64,
			},
			expectErr: true,
		},
		{
			name: "non-ha kafka accepts combined coordinator role",
			config: kafkaServiceConfig{
				isKafka:            true,
				hasDataVolume:      true,
				dataVolumeSize:     64,
				hasCoordinatorRole: true,
			},
		},
		{
			name: "non-ha kafka rejects dedicated coordinator block",
			config: kafkaServiceConfig{
				isKafka:                   true,
				hasDataVolume:             true,
				dataVolumeSize:            64,
				hasCoordinatorBlock:       true,
				hasCoordinatorDataVolume:  true,
				coordinatorDataVolumeSize: 64,
			},
			expectErr: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := validateKafkaServiceConfig(testCase.config)

			if testCase.expectErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("expected no error, got %s", err)
			}
		})
	}
}

func TestKafkaDataVolumePlanValidation(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name, volumeType, errorText string
		size                        int
	}{
		{name: "unknown type below Kafka minimum", volumeType: testUnknownConfigValue, size: 7, errorText: "must be at least 8 GiB"},
		{name: "unknown type at Kafka minimum", volumeType: testUnknownConfigValue, size: 8},
		{name: "gp2 minimum", volumeType: "gp2", size: 8},
		{name: "gp2 below minimum", volumeType: "gp2", size: 7, errorText: "must be at least 8 GiB for volume type gp2"},
		{name: "gp2 increment", volumeType: "gp2", size: 9, errorText: "must be a multiple of 8 GiB for volume type gp2"},
		{name: "io2 minimum", volumeType: "io2", size: 8},
		{name: "io2 below minimum", volumeType: "io2", size: 7, errorText: "must be at least 8 GiB for volume type io2"},
		{name: "io2 increment", volumeType: "io2", size: 9, errorText: "must be a multiple of 8 GiB for volume type io2"},
		{name: "st2 below minimum", volumeType: "st2", size: 8, errorText: "must be at least 32 GiB for volume type st2"},
		{name: "st2 minimum", volumeType: "st2", size: 32},
		{name: "st2 increment", volumeType: "st2", size: 33, errorText: "must be a multiple of 8 GiB for volume type st2"},
		{name: "st3 below minimum", volumeType: "st3", size: 19, errorText: "must be at least 20 GiB for volume type st3"},
		{name: "st3 minimum", volumeType: "st3", size: 20},
		{name: "st3 increment", volumeType: "st3", size: 21},
		{name: "existing size", volumeType: "st2", size: 64},
	} {
		for _, coordinator := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/coordinator=%t", testCase.name, coordinator), func(t *testing.T) {
				resource := ResourceService()
				config := kafkaVolumePlanConfig(testCase.volumeType, testCase.size, coordinator)
				_, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(config), nil)
				if testCase.errorText == "" {
					if err != nil {
						t.Fatal(err)
					}
					return
				}
				field := "data_volume.size"
				if coordinator {
					field = "coordinator.data_volume_size"
				}
				want := "kafka " + field + " " + testCase.errorText
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("expected %q, got %v", want, err)
				}
			})
		}
	}

	for _, size := range []int{8, 32} {
		t.Run(fmt.Sprintf("default type/size=%d", size), func(t *testing.T) {
			resource := ResourceService()
			config := kafkaVolumePlanConfig("st2", size, false)
			delete(config["data_volume"].([]interface{})[0].(map[string]interface{}), "type")
			_, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(config), nil)
			if size == 8 {
				if err == nil || !strings.Contains(err.Error(), "at least 32 GiB for volume type st2") {
					t.Fatalf("expected default st2 size validation, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKafkaCoordinatorVolumeReplacementValidation(t *testing.T) {
	t.Parallel()

	for _, size := range []int{8, 64} {
		t.Run(fmt.Sprintf("size=%d", size), func(t *testing.T) {
			resource := ResourceService()
			initial := schema.TestResourceDataRaw(t, resource.Schema, kafkaVolumePlanConfig("st2", 64, true))
			initial.SetId("fm-cluster-12345678")
			diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(kafkaVolumePlanConfig("st2", size, true)), nil)
			if size == 8 {
				if err == nil || !strings.Contains(err.Error(), "kafka coordinator.data_volume_size must be at least 32 GiB for volume type st2") {
					t.Fatalf("expected validation to reject invalid replacement, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff != nil && diff.RequiresNew() {
				t.Fatalf("unchanged volume must not require replacement: %#v", diff)
			}
		})
	}
}

func TestKafkaDataVolumeValidationOnSizeChange(t *testing.T) {
	t.Parallel()

	for _, coordinator := range []bool{false, true} {
		for _, testCase := range []struct {
			name               string
			size               int
			changeInstanceType bool
			expectErr          bool
		}{
			{name: "unchanged size", size: 9},
			{name: "unrelated update", size: 9, changeInstanceType: true},
			{name: "valid size change", size: 16},
			{name: "invalid size change", size: 17, expectErr: true},
		} {
			t.Run(fmt.Sprintf("%s/coordinator=%t", testCase.name, coordinator), func(t *testing.T) {
				resource := ResourceService()
				initial := schema.TestResourceDataRaw(t, resource.Schema, kafkaVolumePlanConfig("gp2", 9, coordinator))
				initial.SetId("fm-cluster-12345678")
				config := kafkaVolumePlanConfig("gp2", testCase.size, coordinator)
				if testCase.changeInstanceType {
					config["instance_type"] = "m5.xlarge"
				}
				diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(config), nil)
				if testCase.expectErr {
					field := "data_volume.size"
					if coordinator {
						field = "coordinator.data_volume_size"
					}
					want := "kafka " + field + " must be a multiple of 8 GiB for volume type gp2"
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Fatalf("expected %q, got %v", want, err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if diff != nil && diff.RequiresNew() != (coordinator && testCase.size != 9) {
					t.Fatalf("unexpected replacement: %#v", diff)
				}
			})
		}
	}
}

func TestKafkaDataVolumeValidationOnTypeChange(t *testing.T) {
	t.Parallel()

	for _, coordinator := range []bool{false, true} {
		for _, testCase := range []struct {
			name, volumeType, errorText string
			size                        int
		}{
			{name: "invalid st2", volumeType: "st2", size: 16, errorText: "must be at least 32 GiB for volume type st2"},
			{name: "invalid st3", volumeType: "st3", size: 16, errorText: "must be at least 20 GiB for volume type st3"},
			{name: "valid st2", volumeType: "st2", size: 32},
		} {
			t.Run(fmt.Sprintf("%s/coordinator=%t", testCase.name, coordinator), func(t *testing.T) {
				resource := ResourceService()
				initial := schema.TestResourceDataRaw(t, resource.Schema, kafkaVolumePlanConfig("gp2", testCase.size, coordinator))
				initial.SetId("fm-cluster-12345678")
				diff, err := resource.Diff(
					context.Background(),
					initial.State(),
					terraform.NewResourceConfigRaw(kafkaVolumePlanConfig(testCase.volumeType, testCase.size, coordinator)),
					nil,
				)
				if testCase.errorText != "" {
					field := "data_volume.size"
					if coordinator {
						field = "coordinator.data_volume_size"
					}
					want := "kafka " + field + " " + testCase.errorText
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Fatalf("expected %q, got %v", want, err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if diff == nil || !diff.RequiresNew() {
					t.Fatalf("volume type change must require replacement: %#v", diff)
				}
			})
		}
	}
}

func TestKafkaHAGp2DataVolumes16GiB(t *testing.T) {
	t.Parallel()

	config := kafkaVolumePlanConfig("gp2", 16, true)
	config["data_volume"] = []interface{}{map[string]interface{}{"type": "gp2", "size": 16}}
	if _, err := ResourceService().Diff(context.Background(), nil, terraform.NewResourceConfigRaw(config), nil); err != nil {
		t.Fatal(err)
	}
}

func kafkaVolumePlanConfig(volumeType string, size int, coordinator bool) map[string]interface{} {
	config := map[string]interface{}{
		"name": "kafka-volume-plan", "instance_type": "m5.large",
		"security_group_ids": []interface{}{"sg-12345678"},
		"subnet_ids":         []interface{}{"subnet-12345678"},
		"root_volume":        []interface{}{map[string]interface{}{"type": "gp2", "size": 32}},
		"data_volume":        []interface{}{map[string]interface{}{"type": volumeType, "size": size, "iops": 100}},
		"kafka":              []interface{}{map[string]interface{}{"version": "3.6.1"}},
	}
	if coordinator {
		config["high_availability"] = true
		config["data_volume"] = []interface{}{map[string]interface{}{"type": "gp2", "size": 64}}
		config["coordinator"] = []interface{}{map[string]interface{}{
			"instance_type": "m5.large", "root_volume_type": "gp2", "root_volume_size": 32,
			"data_volume_type": volumeType, "data_volume_size": size, "data_volume_iops": 100,
		}}
	} else {
		config["additional_roles"] = []interface{}{"coordinator"}
	}
	return config
}
