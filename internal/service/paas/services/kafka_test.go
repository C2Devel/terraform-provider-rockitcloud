package services

import (
	"reflect"
	"testing"
)

func TestKafkaExpandServiceParameters_OptionsPreserveTypes(t *testing.T) {
	t.Parallel()

	in := map[string]interface{}{
		"version": "3.7.0",
		"options": map[string]interface{}{
			"autoCreateTopicsEnable": true,
			"logRetentionHours":      168,
			"compressionType":        "zstd",
		},
	}

	got := Kafka.expandServiceParameters(in)
	want := ServiceParameters{
		"version": "3.7.0",
		"options": map[string]interface{}{
			"autoCreateTopicsEnable": true,
			"logRetentionHours":      168,
			"compressionType":        "zstd",
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected kafka parameters.\n got: %#v\nwant: %#v", got, want)
	}
}

func TestKafkaExpandServiceParameters_Authentication(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		config map[string]interface{}
		want   ServiceParameters
	}{
		{"enabled", map[string]interface{}{
			"version": "3.7.0", "tls": true, "mtls": true, "external": true, "sasl": true, "authz": true,
			"sasl_mechanism": "SCRAM-SHA-512", "super_user": "svc_admin",
			KafkaManagedSuperUserID: "idB", KafkaPendingDeleteID: "idA", KafkaRotationTarget: "svc_admin",
			KafkaRotationPending: true, KafkaFirstAdminPending: false, KafkaRotationSourceID: "idA",
		}, ServiceParameters{
			"version": "3.7.0", "tls": true, "external": true, "sasl": true, "authz": true,
			"saslMechanism": "SCRAM-SHA-512", "superUser": "svc_admin",
		}},
		// Environments before paas_v4_4 do not recognize authentication parameters.
		{"disabled", map[string]interface{}{
			"version": "3.7.0", "tls": false, "mtls": false, "external": false, "sasl": false, "authz": false,
			"sasl_mechanism": "", "super_user": "",
		}, ServiceParameters{"version": "3.7.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Kafka.expandServiceParameters(tc.config); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got parameters %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestKafkaFlattenServiceParameters_Authentication(t *testing.T) {
	t.Parallel()
	got := Kafka.flattenServiceParameters(ServiceParameters{
		"version": "3.7.0", "tls": true, "mtls": true, "external": true, "sasl": true, "authz": false,
		"saslMechanism": "SCRAM-SHA-512", "superUser": "svc_admin",
		"runtime": map[string]interface{}{"listeners": "INTERNAL://0.0.0.0:9092"},
	})
	want := map[string]interface{}{
		"version": "3.7.0", "tls": true, "mtls": true, "external": true, "sasl": true, "authz": false,
		"sasl_mechanism": "SCRAM-SHA-512", "super_user": "svc_admin",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got state %#v, want %#v", got, want)
	}
}
