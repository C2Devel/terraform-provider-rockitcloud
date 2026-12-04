package paas

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go/service/paas"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kmsg"
)

func TestKafkaACLResourceID(t *testing.T) {
	t.Parallel()

	acl := kafkaACL{
		ServiceID: "fm-cluster-12345678", ResourceType: "group", ResourceName: "app/consumers",
		PatternType: "prefixed", Principal: "User:svc_app", Host: "*", Operation: "read", PermissionType: "allow",
	}

	id := acl.ID()
	if want := "fm-cluster-12345678/group/prefixed/User:svc_app/*/read/allow/app/consumers"; id != want {
		t.Fatalf("ID = %q, want %q", id, want)
	}

	parsed, err := KafkaACLParseResourceID(id)
	if err != nil {
		t.Fatal(err)
	}
	if parsed != acl {
		t.Fatalf("parsed ID = %#v, want %#v", parsed, acl)
	}

	for _, invalid := range []string{
		"fm-cluster-12345678",
		"fm-cluster-12345678/topic/literal/User:svc_app/*/read/allow",
		"fm-cluster-12345678/topic/literal/User:svc_app/*/read/allow/",
		"/topic/literal/User:svc_app/*/read/allow/orders",
	} {
		if _, err := KafkaACLParseResourceID(invalid); err == nil {
			t.Errorf("expected error for ID %q", invalid)
		}
	}
}

func TestValidateKafkaACLPrincipal(t *testing.T) {
	t.Parallel()

	for principal, expectErr := range map[string]bool{
		"User:svc_app":   false,
		"User:*":         false,
		"svc_app":        true,
		"User:":          true,
		"Group:svc_app":  true,
		"User:bad name":  true,
		"User:ANONYMOUS": true,
	} {
		_, errs := validateKafkaACLPrincipal(principal, "principal")
		if gotErr := len(errs) > 0; gotErr != expectErr {
			t.Errorf("validateKafkaACLPrincipal(%q): got errors %v, want error = %t", principal, errs, expectErr)
		}
	}
}

func TestKafkaACLBuilderAndMatch(t *testing.T) {
	t.Parallel()

	acl := kafkaACL{
		ServiceID: "fm-cluster-12345678", ResourceType: "topic", ResourceName: "orders.",
		PatternType: "prefixed", Principal: "User:svc_app", Host: "*", Operation: "write", PermissionType: "allow",
	}
	b, err := acl.builder()
	if err != nil {
		t.Fatal(err)
	}
	if err := b.ValidateCreate(); err != nil {
		t.Fatalf("builder is not valid for create: %s", err)
	}
	if err := b.ValidateFilter(); err != nil {
		t.Fatalf("builder is not valid as a filter: %s", err)
	}

	described := kadm.DescribedACL{
		Principal: "User:svc_app", Host: "*", Type: kmsg.ACLResourceTypeTopic, Name: "orders.",
		Pattern: kadm.ACLPatternPrefixed, Operation: kadm.OpWrite, Permission: kmsg.ACLPermissionTypeAllow,
	}
	if !acl.matches(described) {
		t.Fatal("the ACL must match its description")
	}

	for name, change := range map[string]func(*kadm.DescribedACL){
		"principal":  func(d *kadm.DescribedACL) { d.Principal = "User:other" },
		"host":       func(d *kadm.DescribedACL) { d.Host = "10.0.0.1" },
		"type":       func(d *kadm.DescribedACL) { d.Type = kmsg.ACLResourceTypeGroup },
		"name":       func(d *kadm.DescribedACL) { d.Name = "orders" },
		"pattern":    func(d *kadm.DescribedACL) { d.Pattern = kadm.ACLPatternLiteral },
		"operation":  func(d *kadm.DescribedACL) { d.Operation = kadm.OpRead },
		"permission": func(d *kadm.DescribedACL) { d.Permission = kmsg.ACLPermissionTypeDeny },
	} {
		other := described
		change(&other)
		if acl.matches(other) {
			t.Errorf("the ACL must not match a description with another %s", name)
		}
	}

	for name, invalid := range map[string]kafkaACL{
		"resource type": {ResourceType: "user", PatternType: "literal", PermissionType: "allow", Operation: "read"},
		"pattern type":  {ResourceType: "topic", PatternType: "match", PermissionType: "allow", Operation: "read"},
		"permission":    {ResourceType: "topic", PatternType: "literal", PermissionType: "any", Operation: "read"},
		"operation":     {ResourceType: "topic", PatternType: "literal", PermissionType: "allow", Operation: "any"},
	} {
		if _, err := invalid.builder(); err == nil {
			t.Errorf("expected error for an invalid %s", name)
		}
	}

	cluster := kafkaACL{ResourceType: "cluster", ResourceName: "kafka-cluster", PatternType: "literal",
		Principal: "User:svc_app", Host: "*", Operation: "describe", PermissionType: "deny"}
	if b, err := cluster.builder(); err != nil || b.ValidateCreate() != nil {
		t.Fatalf("cluster ACL builder: %v", err)
	}
}

func TestKafkaACLPlanValidation(t *testing.T) {
	t.Parallel()

	resource := ResourceKafkaACL()
	config := map[string]interface{}{
		"service_id": "fm-cluster-12345678", "resource_type": "cluster", "resource_name": "orders",
		"principal": "User:svc_app", "operation": "describe",
	}

	_, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(config), nil)
	if err == nil || !strings.Contains(err.Error(), `resource_name must be "kafka-cluster"`) {
		t.Fatalf("expected cluster resource name validation, got %v", err)
	}

	config["resource_name"] = "kafka-cluster"
	if _, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(config), nil); err != nil {
		t.Fatal(err)
	}
}

func TestResolveKafkaAdminConnection(t *testing.T) {
	t.Parallel()

	// testConn returns a fake PaaS API for the service and counts the requests.
	testConn := func(t *testing.T, serviceID, serviceJSON string, requests *int32) *paas.PaaS {
		servicePath := "/services/" + serviceID
		return testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
			atomic.AddInt32(requests, 1)
			switch {
			case request.Method == http.MethodGet && request.URL.Path == servicePath:
				return jsonResponse(request, serviceJSON), nil
			case request.Method == http.MethodGet && request.URL.Path == servicePath+"/users":
				return jsonResponse(request, `{"users":[{"id":"paas-user-1","name":"svc_admin"}]}`), nil
			case request.Method == http.MethodGet && request.URL.Path == servicePath+"/users/paas-user-1":
				return jsonResponse(request, `{"user":{"id":"paas-user-1","name":"svc_admin","parameters":{"password":"kafka-admin-secret"}}}`), nil
			default:
				t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
				return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
			}
		}))
	}

	service := func(serviceID, serviceType, endpoints, parameters string) string {
		return `{"service":{"id":"` + serviceID + `","serviceType":"` + serviceType + `","status":"READY",` +
			`"endpoints":` + endpoints + `,"parameters":` + parameters + `}}`
	}
	const (
		saslEndpoints = `[{"name":"Apache Kafka","addresses":["10.0.0.1:9092"]},` +
			`{"name":"Apache Kafka (SASL_SSL)","addresses":["10.0.0.1:9094","10.0.0.2:9094"]}]`
		saslParameters = `{"sasl":true,"authz":true,"saslMechanism":"SCRAM-SHA-512","superUser":"svc_admin"}`
	)

	t.Run("defaults from the service", func(t *testing.T) {
		const serviceID = "fm-cluster-acl00001"
		defer kafkaAdminConnections.Delete(serviceID)

		var requests int32
		conn := testConn(t, serviceID, service(serviceID, "kafka", saslEndpoints, saslParameters), &requests)
		for i := 0; i < 3; i++ {
			connection, err := resolveKafkaAdminConnection(context.Background(), conn, "ru-msk", serviceID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(connection.BootstrapServers, ",") != "10.0.0.1:9094,10.0.0.2:9094" {
				t.Errorf("bootstrap servers = %v, want the SASL_SSL endpoint", connection.BootstrapServers)
			}
			if connection.Username != "svc_admin" || connection.Password != "kafka-admin-secret" {
				t.Errorf("credentials = %q/%q, want the super user", connection.Username, connection.Password)
			}
			if !connection.TLS || connection.CACertificate != kafkaPaaSCACertificates["ru-msk"] || connection.SASLMechanism != "SCRAM-SHA-512" {
				t.Errorf("unexpected connection settings: %#v", connection)
			}
		}
		// DescribeService, ListUsers and DescribeUser are sent for the first ACL of the service only.
		if requests != 3 {
			t.Errorf("PaaS requests = %d, want 3", requests)
		}
	})

	t.Run("override", func(t *testing.T) {
		const serviceID = "fm-cluster-acl00002"
		defer kafkaAdminConnections.Delete(serviceID)

		var requests int32
		conn := testConn(t, serviceID, service(serviceID, "kafka", saslEndpoints, saslParameters), &requests)
		connection, err := resolveKafkaAdminConnection(context.Background(), conn, "ru-msk", serviceID, map[string]interface{}{
			"bootstrap_servers": []interface{}{"kafka-proxy.example:32400"},
			"tls":               false,
			"username":          "svc_other",
			"password":          "kafka-other-secret",
		})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(connection.BootstrapServers, ",") != "kafka-proxy.example:32400" || connection.TLS ||
			connection.Username != "svc_other" || connection.Password != "kafka-other-secret" {
			t.Errorf("override was not applied: %#v", connection)
		}
		// The super user is not read when the credentials are overridden.
		if requests != 1 {
			t.Errorf("PaaS requests = %d, want only DescribeService", requests)
		}
		if _, ok := kafkaAdminConnections.Load(serviceID); ok {
			t.Error("settings resolved with an override must not be cached")
		}
	})

	for name, tc := range map[string]struct {
		serviceID, serviceType, endpoints, parameters, region, errorText string
	}{
		"no SASL endpoint": {
			serviceID: "fm-cluster-acl00003", serviceType: "kafka", region: "ru-msk",
			endpoints: `[{"name":"Apache Kafka","addresses":["10.0.0.1:9092"]}]`, parameters: saslParameters,
			errorText: "has no SASL_SSL endpoint",
		},
		"no super user": {
			serviceID: "fm-cluster-acl00004", serviceType: "kafka", region: "ru-msk",
			endpoints: saslEndpoints, parameters: `{"sasl":true}`,
			errorText: "has no super_user",
		},
		"unknown region CA": {
			serviceID: "fm-cluster-acl00005", serviceType: "kafka", region: "ru-spb",
			endpoints: saslEndpoints, parameters: saslParameters,
			errorText: "set kafka_connection.ca_cert",
		},
		"not Kafka": {
			serviceID: "fm-cluster-acl00006", serviceType: "pgsql", region: "ru-msk",
			endpoints: `[]`, parameters: `{}`,
			errorText: `supported only for "kafka" services`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			defer kafkaAdminConnections.Delete(tc.serviceID)

			var requests int32
			conn := testConn(t, tc.serviceID, service(tc.serviceID, tc.serviceType, tc.endpoints, tc.parameters), &requests)
			_, err := resolveKafkaAdminConnection(context.Background(), conn, tc.region, tc.serviceID, nil)
			if err == nil || !strings.Contains(err.Error(), tc.errorText) {
				t.Fatalf("expected %q, got %v", tc.errorText, err)
			}
		})
	}
}

func TestNewKafkaAdminClientErrors(t *testing.T) {
	t.Parallel()

	connection := kafkaAdminConnection{
		BootstrapServers: []string{"10.0.0.1:9094"}, TLS: true, CACertificate: "not a certificate",
		SASLMechanism: "SCRAM-SHA-512", Username: "svc_admin", Password: "kafka-admin-secret",
	}
	if _, err := newKafkaAdminClient(&connection); err == nil || !strings.Contains(err.Error(), "CA certificate") {
		t.Fatalf("expected CA certificate error, got %v", err)
	}

	connection.CACertificate = kafkaPaaSCACertificates["ru-msk"]
	connection.SASLMechanism = "PLAIN"
	if _, err := newKafkaAdminClient(&connection); err == nil || !strings.Contains(err.Error(), "unsupported Kafka SASL mechanism") {
		t.Fatalf("expected SASL mechanism error, got %v", err)
	}

	connection.SASLMechanism = "SCRAM-SHA-256"
	client, err := newKafkaAdminClient(&connection)
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
}
