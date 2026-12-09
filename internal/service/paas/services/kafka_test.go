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

	got := Kafka.expandServiceParameters(map[string]interface{}{
		"version":        "3.7.0",
		"tls":            true,
		"external":       true,
		"sasl":           true,
		"authz":          true,
		"mtls":           true,
		"sasl_mechanism": "SCRAM-SHA-512",
		"super_user":     "svc_admin",
	})
	want := ServiceParameters{
		"version":       "3.7.0",
		"tls":           true,
		"external":      true,
		"sasl":          true,
		"authz":         true,
		"saslMechanism": "SCRAM-SHA-512",
		"superUser":     "svc_admin",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected kafka parameters.\n got: %#v\nwant: %#v", got, want)
	}
}

// Disabled flags and empty values are omitted: environments before paas_v4_4 do not know them.
func TestKafkaExpandServiceParameters_AuthenticationDisabledOmitted(t *testing.T) {
	t.Parallel()

	got := Kafka.expandServiceParameters(map[string]interface{}{
		"version":        "3.7.0",
		"tls":            false,
		"external":       false,
		"sasl":           false,
		"authz":          false,
		"mtls":           false,
		"sasl_mechanism": "",
		"super_user":     "",
	})
	want := ServiceParameters{"version": "3.7.0"}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected kafka parameters.\n got: %#v\nwant: %#v", got, want)
	}
}

func TestKafkaFlattenServiceParameters_Authentication(t *testing.T) {
	t.Parallel()

	got := Kafka.flattenServiceParameters(ServiceParameters{
		"version":       "3.7.0",
		"tls":           true,
		"mtls":          true,
		"external":      true,
		"sasl":          true,
		"authz":         false,
		"saslMechanism": "SCRAM-SHA-512",
		"superUser":     "svc_admin",
		"runtime":       map[string]interface{}{"listeners": "INTERNAL://0.0.0.0:9092"},
	})
	want := map[string]interface{}{
		"version":        "3.7.0",
		"tls":            true,
		"mtls":           true,
		"external":       true,
		"sasl":           true,
		"authz":          false,
		"sasl_mechanism": "SCRAM-SHA-512",
		"super_user":     "svc_admin",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected kafka state.\n got: %#v\nwant: %#v", got, want)
	}
}
