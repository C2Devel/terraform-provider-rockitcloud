package paas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
)

func TestValidateKafkaAuthenticationConfig(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name      string
		config    kafkaAuthenticationConfig
		errorText string
	}{
		{name: "nothing enabled", config: kafkaAuthenticationConfig{isNewService: true}},
		{name: "tls only", config: kafkaAuthenticationConfig{isNewService: true, tls: true}},
		{name: "sasl on create", config: kafkaAuthenticationConfig{isNewService: true, tls: true, external: true, sasl: true}},
		{name: "external without tls", config: kafkaAuthenticationConfig{external: true}, errorText: "external = true requires tls = true"},
		{name: "sasl without external", config: kafkaAuthenticationConfig{tls: true, sasl: true}, errorText: "sasl = true requires external = true"},
		{name: "authz without super user", config: kafkaAuthenticationConfig{tls: true, external: true, sasl: true, authz: true}, errorText: "authz = true requires super_user"},
		{name: "authz with existing user", config: kafkaAuthenticationConfig{tls: true, external: true, sasl: true, authz: true, superUser: "svc_admin"}},
		{name: "authz without sasl", config: kafkaAuthenticationConfig{tls: true, external: true, authz: true, superUser: "svc_admin"}, errorText: "authz = true requires sasl = true"},
		{name: "enabling tls on HA", config: kafkaAuthenticationConfig{enablingTLSOnHA: true, tls: true}, errorText: "high_availability = true"},
		{name: "authz with managed super user on create", config: kafkaAuthenticationConfig{isNewService: true, tls: true, external: true, sasl: true, authz: true, superUser: "svc_admin", superUserPassword: true}},
		{name: "authz without super user password on create", config: kafkaAuthenticationConfig{isNewService: true, tls: true, external: true, sasl: true, authz: true, superUser: "svc_admin"}, errorText: "set super_user_password"},
		{name: "super user without password on create", config: kafkaAuthenticationConfig{isNewService: true, superUser: "svc_admin"}, errorText: "set super_user_password"},
		{name: "super user password without super user", config: kafkaAuthenticationConfig{superUserPassword: true}, errorText: "super_user_password requires super_user"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			err := validateKafkaAuthenticationConfig(testCase.config)
			if testCase.errorText == "" {
				if err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), testCase.errorText) {
				t.Fatalf("expected %q, got %v", testCase.errorText, err)
			}
		})
	}
}

func TestKafkaAuthenticationPlanValidation(t *testing.T) {
	t.Parallel()

	resource := ResourceService()

	// Creating a service with SASL and authorization is allowed when the provider manages the super user.
	for name, parameters := range map[string]map[string]interface{}{
		"sasl": {"tls": true, "external": true, "sasl": true},
		"authz": {
			"tls": true, "external": true, "sasl": true, "authz": true,
			"super_user": "svc_admin", "super_user_password": "kafka-admin-secret",
		},
	} {
		if _, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(parameters)), nil); err != nil {
			t.Fatalf("creating a Kafka service with %s: %s", name, err)
		}
	}

	_, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "authz": true, "super_user": "svc_admin",
	})), nil)
	if err == nil || !strings.Contains(err.Error(), "set super_user_password") {
		t.Fatalf("expected super user validation on create, got %v", err)
	}

	_, err = resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(map[string]interface{}{
		"sasl": true,
	})), nil)
	if err == nil || !strings.Contains(err.Error(), "sasl = true requires external = true") {
		t.Fatalf("expected sasl dependency validation, got %v", err)
	}
}

func TestKafkaAuthenticationUpdateInPlace(t *testing.T) {
	t.Parallel()

	resource := ResourceService()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaAuthenticationConfig(nil))
	initial.SetId(testKafkaAuthenticationServiceID)

	for name, parameters := range map[string]map[string]interface{}{
		"enable tls":  {"tls": true},
		"enable sasl": {"tls": true, "external": true, "sasl": true},
		"enable authz": {
			"tls": true, "external": true, "sasl": true, "authz": true, "super_user": "svc_admin",
		},
	} {
		diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(parameters)), nil)
		if err != nil {
			t.Fatalf("%s: %s", name, err)
		}
		if diff == nil || diff.Empty() {
			t.Fatalf("%s: empty diff", name)
		}
		if diff.RequiresNew() {
			t.Fatalf("%s must not require replacement: %#v", name, diff.Attributes)
		}
	}
}

func TestKafkaAuthenticationDisablingTLSRequiresReplacement(t *testing.T) {
	t.Parallel()

	resource := ResourceService()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaAuthenticationConfig(map[string]interface{}{"tls": true}))
	initial.SetId(testKafkaAuthenticationServiceID)

	diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(map[string]interface{}{"tls": false})), nil)
	if err != nil {
		t.Fatal(err)
	}
	if diff == nil || !diff.RequiresNew() {
		t.Fatalf("disabling TLS must require replacement: %#v", diff)
	}
}

// Settings that are not in the configuration keep the values of the service, so services where
// authentication was enabled outside of Terraform get no diff.
func TestKafkaAuthenticationUnsetKeepsServiceValues(t *testing.T) {
	t.Parallel()

	resource := ResourceService()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaAuthenticationConfig(map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "authz": true, "super_user": "svc_admin", "sasl_mechanism": "SCRAM-SHA-512",
	}))
	initial.SetId(testKafkaAuthenticationServiceID)

	diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if diff != nil {
		for key, attrDiff := range diff.Attributes {
			if strings.HasPrefix(key, services.ServiceTypeKafka+".") {
				t.Fatalf("unset authentication parameter produced a diff: %s: %#v", key, attrDiff)
			}
		}
	}
}

func TestKafkaSASLMechanismChangeRequiresReplacement(t *testing.T) {
	t.Parallel()

	resource := ResourceService()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaAuthenticationConfig(map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "sasl_mechanism": "SCRAM-SHA-512",
	}))
	initial.SetId(testKafkaAuthenticationServiceID)

	diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "sasl_mechanism": "SCRAM-SHA-256",
	})), nil)
	if err != nil {
		t.Fatal(err)
	}
	if diff == nil || !diff.RequiresNew() {
		t.Fatalf("changing the SASL mechanism must require replacement: %#v", diff)
	}
}

// ModifyServiceParameters resets omitted parameters, so a change of options must send
// the authentication parameters of the service as well.
func TestResourceServiceKafkaOptionsUpdateKeepsAuthentication(t *testing.T) {
	t.Parallel()

	resource := ResourceService()
	authentication := map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "authz": true, "super_user": "svc_admin", "sasl_mechanism": "SCRAM-SHA-512",
	}
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaAuthenticationConfig(authentication))
	initial.SetId(testKafkaAuthenticationServiceID)

	// Only options are set in the configuration, the authentication parameters come from the state.
	diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(map[string]interface{}{
		"options": map[string]interface{}{"logRetentionHours": 24},
	})), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := schema.InternalMap(resource.Schema).Data(initial.State(), diff)
	if err != nil {
		t.Fatal(err)
	}

	var parameters map[string]interface{}
	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodPut && request.URL.Path == "/services/"+testKafkaAuthenticationServiceID+"/parameters" {
			var body struct {
				Parameters map[string]interface{} `json:"parameters"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			parameters = body.Parameters
		}
		return jsonResponse(request, testKafkaAuthenticationServiceResponse(t)), nil
	}))

	if diags := resourceServiceUpdate(context.Background(), data, testPaaSClientMeta(conn)); diags.HasError() {
		t.Fatalf("updating Kafka service: %#v", diags)
	}

	want := map[string]interface{}{
		"version": "3.7.0", "logging": false, "monitoring": false,
		"options": map[string]interface{}{"logRetentionHours": "24"},
		"tls":     true, "external": true, "sasl": true, "authz": true,
		"superUser": "svc_admin", "saslMechanism": "SCRAM-SHA-512",
	}
	if !reflect.DeepEqual(parameters, want) {
		t.Fatalf("unexpected ModifyServiceParameters parameters:\n got: %#v\nwant: %#v", parameters, want)
	}
}

func testKafkaAuthenticationConfig(kafkaParameters map[string]interface{}) map[string]interface{} {
	parameters := map[string]interface{}{"version": "3.7.0"}
	for k, v := range kafkaParameters {
		parameters[k] = v
	}

	return map[string]interface{}{
		"name": "kafka-auth-test", "instance_type": "c5.2large",
		"security_group_ids": []interface{}{"sg-12345678"},
		"subnet_ids":         []interface{}{"subnet-12345678"},
		"root_volume":        []interface{}{map[string]interface{}{"type": "gp2", "size": 32}},
		"data_volume":        []interface{}{map[string]interface{}{"type": "gp2", "size": 16}},
		"additional_roles":   []interface{}{"coordinator"},
		"kafka":              []interface{}{parameters},
	}
}

func testKafkaAuthenticationServiceResponse(t *testing.T) string {
	t.Helper()

	body, err := json.Marshal(map[string]interface{}{"service": map[string]interface{}{
		"id": testKafkaAuthenticationServiceID, "name": "kafka-auth-test", "serviceType": services.ServiceTypeKafka,
		"serviceClass": "message_broker", "status": "READY", "instanceType": "c5.2large",
		"rootVolumeType": "gp2", "rootVolumeSize": 32, "dataVolumeType": "gp2", "dataVolumeSize": 16,
		"subnetIds": []string{"subnet-12345678"},
		"parameters": map[string]interface{}{
			"version": "3.7.0", "tls": true, "mtls": true, "external": true, "sasl": true, "authz": true,
			"saslMechanism": "SCRAM-SHA-512", "superUser": "svc_admin",
		},
	}})
	if err != nil {
		t.Fatalf("encoding Kafka HTTP response fixture: %s", err)
	}
	return string(body)
}

const testKafkaAuthenticationServiceID = "fm-cluster-11223344"

// After CreateService, the provider creates the managed super user and only then sets authz and super_user.
func TestResourceServiceKafkaCreateManagedSuperUser(t *testing.T) {
	t.Parallel()

	resource := ResourceService()
	diff, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "authz": true,
		"super_user": "svc_admin", "super_user_password": "kafka-admin-secret",
	})), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := schema.InternalMap(resource.Schema).Data(nil, diff)
	if err != nil {
		t.Fatal(err)
	}
	data.SetId(testKafkaAuthenticationServiceID)
	data.MarkNewResource()

	events, parameters := testKafkaSuperUserRequests(t, resource, data, nil)

	servicePath := "/services/" + testKafkaAuthenticationServiceID
	wantOrder := []string{"POST " + servicePath + "/users", "PUT " + servicePath + "/parameters"}
	if got := testKafkaFilterEvents(events, "POST", "PUT", "DELETE"); !reflect.DeepEqual(got, wantOrder) {
		t.Fatalf("unexpected modifying requests: got %#v want %#v", got, wantOrder)
	}
	if parameters["authz"] != true || parameters["superUser"] != "svc_admin" || parameters["sasl"] != true {
		t.Fatalf("authz and super_user must be set after creation: %#v", parameters)
	}
	if _, ok := parameters["super_user_password"]; ok {
		t.Fatalf("super_user_password must not be sent as a service parameter: %#v", parameters)
	}
	if got := data.Get(kafkaSuperUserPasswordKey); got != "kafka-admin-secret" {
		t.Fatalf("super_user_password = %q, want the password read from the user", got)
	}
}

// The cloud does not change passwords of Kafka users, so the password of the managed
// super user can be changed only together with its name.
func TestResourceServiceKafkaSuperUserPasswordChange(t *testing.T) {
	t.Parallel()

	authentication := map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "authz": true, "sasl_mechanism": "SCRAM-SHA-512",
		"super_user": "svc_admin", "super_user_password": "kafka-old-secret",
	}
	resource := ResourceService()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaAuthenticationConfig(authentication))
	initial.SetId(testKafkaAuthenticationServiceID)

	authentication["super_user_password"] = "kafka-admin-secret"
	_, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(authentication)), nil)
	if err == nil || !strings.Contains(err.Error(), "set super_user to a new user name") {
		t.Fatalf("expected super user password validation, got %v", err)
	}

	authentication["super_user"] = "svc_admin2"
	if _, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(authentication)), nil); err != nil {
		t.Fatalf("changing the password together with the name must be allowed: %s", err)
	}
}

// When super_user_password is added for an existing user, the password must match: the cloud does not change it.
func TestResourceServiceKafkaExistingSuperUserWithAnotherPassword(t *testing.T) {
	t.Parallel()

	authentication := map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "authz": true, "sasl_mechanism": "SCRAM-SHA-512", "super_user": "svc_admin",
	}
	resource := ResourceService()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaAuthenticationConfig(authentication))
	initial.SetId(testKafkaAuthenticationServiceID)

	authentication["super_user_password"] = "kafka-admin-secret"
	diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(authentication)), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := schema.InternalMap(resource.Schema).Data(initial.State(), diff)
	if err != nil {
		t.Fatal(err)
	}

	servicePath := "/services/" + testKafkaAuthenticationServiceID
	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == servicePath+"/users":
			return jsonResponse(request, `{"users":[{"id":"paas-user-svc_admin","name":"svc_admin"}]}`), nil
		case request.Method == http.MethodGet && request.URL.Path == servicePath+"/users/paas-user-svc_admin":
			return jsonResponse(request, `{"user":{"id":"paas-user-svc_admin","name":"svc_admin","parameters":{"password":"kafka-other-secret"}}}`), nil
		default:
			t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
			return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
		}
	}))

	diags := resourceServiceUpdate(context.Background(), data, testPaaSClientMeta(conn))
	if !diags.HasError() || !strings.Contains(diags[0].Summary, "already exists with another password") {
		t.Fatalf("expected existing user password error, got %#v", diags)
	}
}

func TestResourceServiceKafkaSuperUserRename(t *testing.T) {
	t.Parallel()

	authentication := map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "authz": true, "sasl_mechanism": "SCRAM-SHA-512",
		"super_user": "svc_old_admin", "super_user_password": "kafka-admin-secret",
	}
	resource := ResourceService()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaAuthenticationConfig(authentication))
	initial.SetId(testKafkaAuthenticationServiceID)

	authentication["super_user"] = "svc_admin"
	diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(authentication)), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := schema.InternalMap(resource.Schema).Data(initial.State(), diff)
	if err != nil {
		t.Fatal(err)
	}

	events, parameters := testKafkaSuperUserRequests(t, resource, data, map[string]string{"svc_old_admin": "kafka-admin-secret"})

	servicePath := "/services/" + testKafkaAuthenticationServiceID
	wantOrder := []string{
		"POST " + servicePath + "/users",
		"PUT " + servicePath + "/parameters",
		"DELETE " + servicePath + "/users/paas-user-svc_old_admin",
	}
	if got := testKafkaFilterEvents(events, "POST", "PUT", "DELETE"); !reflect.DeepEqual(got, wantOrder) {
		t.Fatalf("unexpected modifying requests: got %#v want %#v", got, wantOrder)
	}
	if parameters["superUser"] != "svc_admin" {
		t.Fatalf("super_user must be switched to the new user: %#v", parameters)
	}
}

// testKafkaSuperUserRequests runs resourceServiceUpdate against a fake PaaS API with the given
// users (name => password) and returns the requests and the parameters of ModifyServiceParameters.
func testKafkaSuperUserRequests(t *testing.T, resource *schema.Resource, data *schema.ResourceData, users map[string]string) ([]string, map[string]interface{}) {
	t.Helper()

	if users == nil {
		users = map[string]string{}
	}
	servicePath := "/services/" + testKafkaAuthenticationServiceID
	var events []string
	var parameters map[string]interface{}

	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		events = append(events, request.Method+" "+request.URL.Path)
		switch {
		case request.Method == http.MethodGet && request.URL.Path == servicePath+"/users":
			var list []map[string]string
			for name := range users {
				list = append(list, map[string]string{"id": "paas-user-" + name, "name": name})
			}
			body, _ := json.Marshal(map[string]interface{}{"users": list})
			return jsonResponse(request, string(body)), nil
		case request.Method == http.MethodGet && strings.HasPrefix(request.URL.Path, servicePath+"/users/paas-user-"):
			name := strings.TrimPrefix(request.URL.Path, servicePath+"/users/paas-user-")
			body, _ := json.Marshal(map[string]interface{}{"user": map[string]interface{}{
				"id": "paas-user-" + name, "name": name, "parameters": map[string]interface{}{"password": users[name]},
			}})
			return jsonResponse(request, string(body)), nil
		case request.Method == http.MethodPost && request.URL.Path == servicePath+"/users":
			var body struct {
				User struct {
					Name       string                 `json:"name"`
					Parameters map[string]interface{} `json:"parameters"`
				} `json:"user"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			users[body.User.Name], _ = body.User.Parameters["password"].(string)
			return jsonResponse(request, `{"user":{"id":"paas-user-`+body.User.Name+`","name":"`+body.User.Name+`"}}`), nil
		case request.Method == http.MethodPut && strings.HasPrefix(request.URL.Path, servicePath+"/users/paas-user-"):
			name := strings.TrimPrefix(request.URL.Path, servicePath+"/users/paas-user-")
			var body struct {
				User struct {
					Parameters map[string]interface{} `json:"parameters"`
				} `json:"user"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			users[name], _ = body.User.Parameters["password"].(string)
			return jsonResponse(request, `{}`), nil
		case request.Method == http.MethodDelete && strings.HasPrefix(request.URL.Path, servicePath+"/users/paas-user-"):
			delete(users, strings.TrimPrefix(request.URL.Path, servicePath+"/users/paas-user-"))
			return jsonResponse(request, `{"return":true}`), nil
		case request.Method == http.MethodPut && request.URL.Path == servicePath+"/parameters":
			var body struct {
				Parameters map[string]interface{} `json:"parameters"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			parameters = body.Parameters
			return jsonResponse(request, testKafkaAuthenticationServiceResponse(t)), nil
		case request.Method == http.MethodGet && request.URL.Path == servicePath:
			return jsonResponse(request, testKafkaAuthenticationServiceResponse(t)), nil
		default:
			t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
			return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
		}
	}))

	if diags := resourceServiceUpdate(context.Background(), data, testPaaSClientMeta(conn)); diags.HasError() {
		t.Fatalf("updating Kafka service: %#v", diags)
	}

	return events, parameters
}

func testKafkaFilterEvents(events []string, methods ...string) []string {
	var filtered []string
	for _, event := range events {
		for _, method := range methods {
			if strings.HasPrefix(event, method+" ") {
				filtered = append(filtered, event)
				break
			}
		}
	}
	return filtered
}

// The data source shares the read function, but has no super_user_password: the users are not read.
func TestDataSourceServiceKafkaAuthentication(t *testing.T) {
	t.Parallel()

	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaAuthenticationServiceID {
			return jsonResponse(request, testKafkaAuthenticationServiceResponse(t)), nil
		}
		t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
		return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
	}))

	data := schema.TestResourceDataRaw(t, DataSourceService().Schema, nil)
	data.SetId(testKafkaAuthenticationServiceID)

	if diags := readService(context.Background(), data, testPaaSClientMeta(conn)); diags.HasError() {
		t.Fatalf("reading Kafka service: %#v", diags)
	}
	for key, want := range map[string]interface{}{
		"kafka.0.tls": true, "kafka.0.mtls": true, "kafka.0.external": true, "kafka.0.sasl": true, "kafka.0.authz": true,
		"kafka.0.sasl_mechanism": "SCRAM-SHA-512", "kafka.0.super_user": "svc_admin",
	} {
		if got := data.Get(key); got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
}

// The cloud enables TLS of a high availability service only on creation.
func TestKafkaAuthenticationEnablingTLSOnHighAvailability(t *testing.T) {
	t.Parallel()

	resource := ResourceService()
	for _, highAvailability := range []bool{false, true} {
		config := testKafkaAuthenticationConfig(nil)
		config["high_availability"] = highAvailability
		if highAvailability {
			delete(config, "additional_roles")
			config["instance_qty"] = 3
			config["additional_roles"] = []interface{}{"coordinator"}
		}
		initial := schema.TestResourceDataRaw(t, resource.Schema, config)
		initial.SetId(testKafkaAuthenticationServiceID)

		updated := testKafkaAuthenticationConfig(map[string]interface{}{"tls": true})
		for k, v := range config {
			if k != "kafka" {
				updated[k] = v
			}
		}
		_, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(updated), nil)
		if highAvailability {
			if err == nil || !strings.Contains(err.Error(), "tls cannot be enabled on an existing service with high_availability = true") {
				t.Fatalf("expected TLS validation for a high availability service, got %v", err)
			}
		} else if err != nil {
			t.Fatalf("enabling TLS on a single-node service: %s", err)
		}
	}
}

func TestKafkaSASLMechanismValidation(t *testing.T) {
	t.Parallel()

	resource := ResourceService()
	for mechanism, valid := range map[string]bool{"SCRAM-SHA-512": true, "SCRAM-SHA-256": true, "PLAIN": false} {
		diags := resource.Validate(terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(map[string]interface{}{
			"tls": true, "external": true, "sasl": true, "sasl_mechanism": mechanism,
		})))
		if valid && diags.HasError() {
			t.Errorf("%s must be accepted: %#v", mechanism, diags)
		}
		if !valid && (!diags.HasError() || !strings.Contains(fmt.Sprintf("%v", diags), "sasl_mechanism")) {
			t.Errorf("%s must be rejected, got %#v", mechanism, diags)
		}
	}
}
