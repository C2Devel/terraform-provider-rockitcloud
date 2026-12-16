package paas

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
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
		{name: "unknown admin without password on create", config: kafkaAuthenticationConfig{isNewService: true, tls: true, external: true, sasl: true, authz: true, unknown: map[string]bool{"super_user": true}}, errorText: "set super_user_password"},
		{name: "super user without password on create", config: kafkaAuthenticationConfig{isNewService: true, superUser: "svc_admin"}, errorText: "set super_user_password"},
		{name: "super user password without super user", config: kafkaAuthenticationConfig{superUserPassword: true}, errorText: "super_user_password requires super_user"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			err := validateKafkaAuthenticationConfig(testCase.config)

			if (err != nil) != (testCase.errorText != "") || err != nil && !strings.Contains(err.Error(), testCase.errorText) {
				t.Fatalf("expected %q, got %v", testCase.errorText, err)
			}
		})
	}
}

func TestKafkaAuthenticationPlanValidation(t *testing.T) {
	t.Parallel()
	r := ResourceService()
	sasl := map[string]interface{}{"tls": true, "external": true, "sasl": true}
	admin := map[string]interface{}{"tls": true, "external": true, "sasl": true, "authz": true, "super_user": "svc_admin"}
	for _, tc := range []struct {
		name    string
		auth    map[string]interface{}
		wantErr string
	}{
		{"SASL", sasl, ""},
		{"managed admin", testKafkaAuth("svc_admin", "kafka-admin-secret"), ""},
		{"missing password", admin, "set super_user_password"},
		{"SASL without external", map[string]interface{}{"sasl": true}, "sasl = true requires external = true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(tc.auth)), nil)
			if (err != nil) != (tc.wantErr != "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestKafkaAuthenticationUpdate(t *testing.T) {
	t.Parallel()
	r := ResourceService()
	for _, tc := range []struct {
		name          string
		before, after map[string]interface{}
		replace       bool
	}{
		{"enable TLS", nil, map[string]interface{}{"tls": true}, false},
		{"enable SASL", nil, map[string]interface{}{"tls": true, "external": true, "sasl": true}, false},
		{"enable authz", nil, map[string]interface{}{"tls": true, "external": true, "sasl": true, "authz": true, "super_user": "svc_admin"}, false},
		{"disable TLS", map[string]interface{}{"tls": true}, map[string]interface{}{"tls": false}, true},
		{"change SASL mechanism",
			map[string]interface{}{"tls": true, "external": true, "sasl": true, "sasl_mechanism": "SCRAM-SHA-512"},
			map[string]interface{}{"tls": true, "external": true, "sasl": true, "sasl_mechanism": "SCRAM-SHA-256"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testKafkaData(t, r, tc.before)
			diff, err := r.Diff(context.Background(), d.State(), terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(tc.after)), nil)
			if err != nil || diff.Empty() || diff.RequiresNew() != tc.replace {
				t.Fatalf("expected change with replacement=%t, got %v, %v", tc.replace, diff, err)
			}
		})
	}
}

func TestKafkaRotationStateOnlyForKafka(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		resource *schema.Resource
		config   map[string]interface{}
	}{
		{"aws_paas_pgsql", ResourcePostgreSQLService(), testPostgreSQLServiceConfig(map[string]interface{}{"version": "16"})},
		{"aws_paas_service.pgsql", ResourceService(), testPostgreSQLServiceConfig(map[string]interface{}{"version": "16"})},
		{"aws_paas_service.mysql", ResourceService(), testMySQLServiceConfig(map[string]interface{}{})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.config["security_group_ids"] = []interface{}{"sg-12345678"}
			diff, err := tc.resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(tc.config), nil)
			if err != nil {
				t.Fatal(err)
			}
			for key := range diff.Attributes {
				if strings.HasPrefix(key, "kafka_") || strings.HasPrefix(key, "kafka.0.") {
					t.Errorf("unexpected Kafka attribute in create plan: %s", key)
				}
			}
		})
	}
}

// A PUT resets omitted parameters, so changing only options must preserve all authentication flags.
func TestResourceServiceKafkaOptionsUpdateKeepsAuthentication(t *testing.T) {
	t.Parallel()
	api := &kafkaSuperUserAPI{}
	s := newKafkaRotationTest(t, api, testKafkaAuth("svc_admin", ""), kafkaRotation{})
	s.auth = nil
	if diff := s.plan(); !diff.Empty() {
		for k := range diff.Attributes {
			if strings.HasPrefix(k, "kafka.") {
				t.Fatalf("unset authentication parameter produced a diff: %s", k)
			}
		}
	}
	s.auth = map[string]interface{}{"options": map[string]interface{}{"logRetentionHours": 24}}
	s.apply("")
	api.checkWrites(t, "PUT /parameters")
	want := map[string]interface{}{
		"version": "3.7.0", "logging": false, "monitoring": false,
		"options": map[string]interface{}{"logRetentionHours": "24"},
		"tls":     true, "mtls": true, "external": true, "sasl": true, "authz": true,
		"superUser": "svc_admin", "saslMechanism": "SCRAM-SHA-512",
	}
	if !reflect.DeepEqual(api.parameters, want) {
		t.Fatalf("got parameters %#v, want %#v", api.parameters, want)
	}
	s.refresh()
	s.checkSettled("")
}

func TestKafkaDisabledMTLS(t *testing.T) {
	t.Parallel()
	r := ResourceService()
	d := testKafkaData(t, r, map[string]interface{}{"tls": true, "external": true, "sasl": true})
	testKafkaSetMTLS(t, d, false)
	cfg := testKafkaAuthenticationConfig(map[string]interface{}{"authz": true, "super_user": "svc_admin"})
	if _, err := r.Diff(context.Background(), d.State(), terraform.NewResourceConfigRaw(cfg), nil); err == nil || !strings.Contains(err.Error(), "requires mtls") {
		t.Fatalf("expected mtls dependency, got %v", err)
	}
	api := &kafkaSuperUserAPI{}
	s := kafkaRotationTest{t: t, resource: r, state: d.State(), meta: api.client(t)}
	s.auth = map[string]interface{}{"options": map[string]interface{}{"logRetentionHours": 24}}
	s.apply("")
	api.checkWrites(t, "PUT /parameters")
	if api.parameters["mtls"] != false {
		t.Fatalf("expected explicit mtls=false, got %v", api.parameters)
	}
	s.refresh()
	if a := s.state.Attributes; a["kafka.0.mtls"] != "false" || a["kafka.0.authz"] != "false" || a[kafkaSuperUserKey] != "" {
		t.Fatal("refresh changed the listener settings or introduced an administrator")
	}
	s.checkSettled("")
}

// The first administrator is created after CreateService but before enabling authz.
func TestResourceServiceKafkaCreateManagedSuperUser(t *testing.T) {
	t.Parallel()
	resource := ResourceService()
	cfg := testKafkaAuthenticationConfig(testKafkaAuth("svc_admin", "kafka-admin-secret"))
	diff, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := schema.InternalMap(resource.Schema).Data(nil, diff)
	if err != nil {
		t.Fatal(err)
	}
	data.SetId(testKafkaAuthenticationServiceID)
	data.MarkNewResource()
	api := &kafkaSuperUserAPI{}
	if diags := resourceServiceUpdate(context.Background(), data, api.client(t)); diags.HasError() {
		t.Fatal(diags)
	}
	api.checkWrites(t, "POST /users", "PUT /parameters")
	parameters := api.parameters
	if parameters["authz"] != true || parameters["superUser"] != "svc_admin" || parameters["sasl"] != true {
		t.Fatalf("authz and super_user must be set after creation: %#v", parameters)
	}
	if _, ok := parameters["super_user_password"]; ok {
		t.Fatalf("super_user_password must not be sent as a service parameter: %#v", parameters)
	}
	if got := data.Get(kafkaManagedSuperUserIDKey); got != "paas-user-svc_admin" {
		t.Fatalf("missing managed user ID: %v", got)
	}
	if got := data.Get(kafkaSuperUserPasswordKey); got != "kafka-admin-secret" {
		t.Fatalf("super_user_password = %q, want the password read from the user", got)
	}
}

func TestResourceServiceKafkaSuperUserPasswordChange(t *testing.T) {
	t.Parallel()
	resource := ResourceService()
	initial := testKafkaData(t, resource, testKafkaAuth("svc_admin", "kafka-old-secret"))
	testKafkaSetMTLS(t, initial, true)
	for _, tc := range []struct {
		name, user, password string
		reject               bool
	}{
		{"deferred password", "svc_admin", testUnknownConfigValue, false},
		{"same password", "svc_admin", "kafka-old-secret", false},
		{"different password", "svc_admin", "kafka-admin-secret", true},
		{"rotate administrator", "svc_admin2", "kafka-admin-secret", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(testKafkaAuth(tc.user, tc.password)))
			diff, err := resource.SimpleDiff(context.Background(), initial.State(), cfg, nil)
			if tc.reject {
				if err == nil || !strings.Contains(err.Error(), "set super_user to a new user name") {
					t.Fatalf("expected super user password validation, got %v", err)
				}
				return
			}
			if err != nil || diff.RequiresNew() {
				t.Fatalf("unexpected replacement or validation failure: %v", err)
			}
			if tc.password == testUnknownConfigValue {
				if change := diff.Attributes[kafkaSuperUserPasswordKey]; change == nil || !change.NewComputed {
					t.Fatal("expected password to remain unknown until apply")
				}
			}
		})
	}
}

func TestResourceServiceKafkaSuperUserRename(t *testing.T) {
	t.Parallel()
	api := &kafkaSuperUserAPI{users: map[string]string{"svc_old_admin": "kafka-admin-secret"}}
	s := newKafkaRotationTest(t, api, testKafkaAuth("svc_old_admin", "kafka-admin-secret"), kafkaRotation{managed: "paas-user-svc_old_admin"})
	s.auth["super_user"] = "svc_admin"
	s.apply("")
	api.checkWrites(t, "POST /users", "PUT /parameters", "DELETE /users/paas-user-svc_old_admin")
	// One list before creation, one after the switch, one on the final read.
	lists := 0
	for _, event := range api.events {
		if event == "GET /users" {
			lists++
		}
	}
	if lists != 3 {
		t.Errorf("expected 3 ListUsers calls, got %v", api.events)
	}
	if api.parameters["superUser"] != "svc_admin" {
		t.Fatal("super_user must be switched to the new user")
	}
}

func TestDataSourceServiceKafkaAuthentication(t *testing.T) {
	t.Parallel()
	api := &kafkaSuperUserAPI{parameters: testKafkaAPIParameters("svc_admin")}
	data := schema.TestResourceDataRaw(t, DataSourceService().Schema, nil)
	data.SetId(testKafkaAuthenticationServiceID)
	if diags := readService(context.Background(), data, api.client(t)); diags.HasError() {
		t.Fatal(diags)
	}
	api.checkNoUserAccess(t)
	api.checkWrites(t)
	for key, want := range map[string]interface{}{
		"kafka.0.tls": true, "kafka.0.mtls": true, "kafka.0.external": true, "kafka.0.sasl": true, "kafka.0.authz": true,
		"kafka.0.sasl_mechanism": "SCRAM-SHA-512", "kafka.0.super_user": "svc_admin",
	} {
		if got := data.Get(key); got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
}

// An existing high availability cluster cannot enable TLS in place.
func TestKafkaAuthenticationEnablingTLSOnHighAvailability(t *testing.T) {
	t.Parallel()
	r := ResourceService()
	before := testKafkaAuthenticationConfig(nil)
	after := testKafkaAuthenticationConfig(map[string]interface{}{"tls": true})
	for _, cfg := range []map[string]interface{}{before, after} {
		cfg["high_availability"], cfg["instance_qty"] = true, 3
	}
	initial := schema.TestResourceDataRaw(t, r.Schema, before)
	initial.SetId(testKafkaAuthenticationServiceID)
	_, err := r.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(after), nil)
	if err == nil || !strings.Contains(err.Error(), "tls cannot be enabled on an existing service with high_availability = true") {
		t.Fatalf("expected TLS validation for a high availability service, got %v", err)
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

func TestKafkaComputedDependencyChain(t *testing.T) {
	r := ResourceService()
	// Each of the four dependent flags can be false, true or unknown.
	for mask := 0; mask < 81; mask++ {
		auth := map[string]interface{}{"super_user": "svc_app", "super_user_password": "test-secret"}
		block := map[string]cty.Value{"super_user": cty.StringVal("svc_app"), "super_user_password": cty.StringVal("test-secret")}
		disabled, invalid := false, false
		n := mask
		for _, key := range []string{"tls", "external", "sasl", "authz"} {
			switch n % 3 {
			case 0:
				auth[key] = false
				block[key] = cty.False
				disabled = true
			case 1:
				auth[key] = true
				block[key] = cty.True
				invalid = invalid || disabled
			case 2:
				auth[key] = testUnknownConfigValue
				block[key] = cty.UnknownVal(cty.Bool)
			}
			n /= 3
		}
		state := &terraform.InstanceState{RawConfig: cty.ObjectVal(map[string]cty.Value{"kafka": cty.ListVal([]cty.Value{cty.ObjectVal(block)})})}
		_, err := r.SimpleDiff(context.Background(), state, terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(auth)), nil)
		if (err != nil) != invalid {
			t.Errorf("combination %d, want rejected=%t, got %v", mask, invalid, err)
		}
	}
}

func TestKafkaTLSDisableWithAdministrator(t *testing.T) {
	resource := ResourceService()
	initial := testKafkaData(t, resource, map[string]interface{}{"tls": true, "external": true, "sasl": true, "authz": true, "super_user": "svc_admin", "super_user_password": "first"})
	for _, auth := range []map[string]interface{}{{"tls": false}, {"tls": false, "external": false, "sasl": false, "authz": false}, {"tls": false, "external": true}} {
		cfg := testKafkaAuthenticationConfig(auth)
		raw := map[string]cty.Value{}
		for k, v := range auth {
			raw[k] = cty.BoolVal(v.(bool))
		}
		state := initial.State()
		state.RawConfig = cty.ObjectVal(map[string]cty.Value{"kafka": cty.ListVal([]cty.Value{cty.ObjectVal(raw)})})
		diff, err := resource.SimpleDiff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil)
		if auth["external"] == true {
			if err == nil || !strings.Contains(err.Error(), "requires tls") {
				t.Fatalf("expected TLS dependency: %v", err)
			}
		} else if err != nil || !diff.RequiresNew() {
			t.Fatalf("expected replacement on TLS disable: %v", err)
		}
	}
}

func TestKafkaUnknownAdministratorValidatesKnownDependencies(t *testing.T) {
	resource := ResourceService()
	for _, replace := range []bool{false, true} {
		for _, tls := range []bool{false, true} {
			t.Run(fmt.Sprintf("replace=%t/tls=%t", replace, tls), func(t *testing.T) {
				state := &terraform.InstanceState{}
				if replace {
					initial := testKafkaData(t, resource, map[string]interface{}{"tls": true})
					state = initial.State()
				}
				cfg := testKafkaAuthenticationConfig(map[string]interface{}{"tls": tls, "external": true, "super_user": testUnknownConfigValue, "super_user_password": "test-secret"})
				if replace && tls {
					cfg["name"] = "new-kafka"
				}
				state.RawConfig = cty.ObjectVal(map[string]cty.Value{"kafka": cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{
					"tls": cty.BoolVal(tls), "external": cty.True, "super_user": cty.UnknownVal(cty.String), "super_user_password": cty.StringVal("test-secret"),
				})})})
				diff, err := resource.SimpleDiff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil)
				if !tls && (err == nil || !strings.Contains(err.Error(), "external = true requires tls = true")) {
					t.Fatalf("expected TLS dependency: %v", err)
				}
				if tls && (err != nil || (replace && !diff.RequiresNew())) {
					t.Fatalf("unexpected plan for valid configuration: %v", err)
				}
			})
		}
	}
}

func TestKafkaSubnetSetPresence(t *testing.T) {
	for _, tc := range []struct {
		value   cty.Value
		present bool
	}{
		{cty.SetVal([]cty.Value{cty.UnknownVal(cty.String)}), true},
		{cty.UnknownVal(cty.Set(cty.String)), false},
		{cty.NullVal(cty.Set(cty.String)), false},
	} {
		raw := cty.ObjectVal(map[string]cty.Value{"subnet_ids": tc.value})
		if kafkaConfigHasValue(raw, "subnet_ids.#") != tc.present {
			t.Fatalf("incorrect set presence for %v", tc.value)
		}
	}
}

func TestKafkaHAComputedReplacement(t *testing.T) {
	resource := ResourceService()
	cfg := testKafkaAuthenticationConfig(nil)
	cfg["high_availability"], cfg["instance_qty"] = true, 3
	initial := schema.TestResourceDataRaw(t, resource.Schema, cfg)
	initial.SetId(testKafkaAuthenticationServiceID)
	for _, key := range []string{"instance_qty", "sasl_mechanism", "subnet_ids", "omitted"} {
		t.Run(key, func(t *testing.T) {
			auth := map[string]interface{}{"tls": true}
			raw := map[string]cty.Value{"instance_qty": cty.NullVal(cty.Number)}
			block := map[string]cty.Value{"tls": cty.True, "sasl_mechanism": cty.NullVal(cty.String)}
			if key == "sasl_mechanism" {
				auth[key] = testUnknownConfigValue
				block[key] = cty.UnknownVal(cty.String)
			}
			cfg := testKafkaAuthenticationConfig(auth)
			cfg["high_availability"] = true
			if key == "subnet_ids" {
				cfg[key] = []interface{}{testUnknownConfigValue}
				raw[key] = cty.SetVal([]cty.Value{cty.UnknownVal(cty.String)})
			}
			if key == "instance_qty" {
				cfg[key] = testUnknownConfigValue
				raw[key] = cty.UnknownVal(cty.Number)
			}
			raw["kafka"] = cty.ListVal([]cty.Value{cty.ObjectVal(block)})
			state := initial.State()
			state.RawConfig = cty.ObjectVal(raw)
			diff, err := resource.SimpleDiff(context.Background(), state, terraform.NewResourceConfigRaw(cfg), nil)
			if key == "omitted" {
				if err == nil || !strings.Contains(err.Error(), "high_availability") {
					t.Fatalf("expected HA rejection: %v", err)
				}
			} else if err != nil || !diff.RequiresNew() {
				t.Fatalf("expected replacement: %v", err)
			}
		})
	}
}

func TestKafkaReplacementWithExternalAdministrator(t *testing.T) {
	resource := ResourceService()
	initial := testKafkaData(t, resource, map[string]interface{}{"tls": true, "external": true, "sasl": true, "authz": true, "super_user": "external"})
	cfg := testKafkaAuthenticationConfig(nil)
	cfg["name"] = "new-service"
	diff, err := resource.SimpleDiff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(cfg), nil)
	if err != nil || !diff.RequiresNew() {
		t.Fatalf("expected replacement without inherited administrator: %v", err)
	}
	cfg["kafka"] = []interface{}{map[string]interface{}{"version": "3.7.0", "super_user": "external"}}
	if _, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(cfg), nil); err == nil || !strings.Contains(err.Error(), "set super_user_password") {
		t.Fatalf("expected password requirement: %v", err)
	}
}

func TestKafkaHAReplacementWithTLS(t *testing.T) {
	r := ResourceService()
	for _, tc := range []struct {
		name, field, value string
	}{
		{"enable HA", "", ""},
		{"unknown SSH key", "ssh_key_name", testUnknownConfigValue},
		{"rename", "name", "new-ha"},
		{"unknown name", "name", testUnknownConfigValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := testKafkaAuthenticationConfig(nil)
			after := testKafkaAuthenticationConfig(map[string]interface{}{"tls": true})
			after["high_availability"], after["instance_qty"] = true, 3
			if tc.field != "" {
				before["high_availability"], before["instance_qty"] = true, 3
				after[tc.field] = tc.value
			}
			d := schema.TestResourceDataRaw(t, r.Schema, before)
			d.SetId(testKafkaAuthenticationServiceID)
			diff, err := r.SimpleDiff(context.Background(), d.State(), terraform.NewResourceConfigRaw(after), nil)
			if err != nil || !diff.RequiresNew() {
				t.Fatalf("expected HA replacement with TLS, got %v", err)
			}
		})
	}
}

func TestKafkaReplacementIgnoresPreviousAuthentication(t *testing.T) {
	resource := ResourceService()
	for _, mtls := range []bool{false, true} {
		auth := map[string]interface{}{"tls": true, "external": true, "sasl": true, "super_user": "svc_admin", "super_user_password": "original"}
		initial := testKafkaData(t, resource, auth)
		testKafkaSetMTLS(t, initial, mtls)
		auth["authz"] = true
		if mtls {
			auth["super_user_password"] = "changed"
		}
		cfg := testKafkaAuthenticationConfig(auth)
		cfg["name"] = "new-service"
		diff, err := resource.SimpleDiff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil || !diff.RequiresNew() {
			t.Fatalf("expected replacement with mtls=%t, got %v", mtls, err)
		}
	}
}

func TestKafkaSuperUserNameValidation(t *testing.T) {
	resource := ResourceService()
	for _, name := range []string{"ANONYMOUS", "kafka-1", "kafka-1.internal", "svc_admin"} {
		cfg := testKafkaAuthenticationConfig(map[string]interface{}{"super_user": name, "super_user_password": "test-secret"})
		diags := resource.Validate(terraform.NewResourceConfigRaw(cfg))
		if diags.HasError() != (name != "svc_admin") {
			t.Errorf("validation of %q: %v", name, diags)
		}
	}
}

func TestKafkaUpgradedSASLMechanism(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ env, mechanism, want string }{
		{"paas_v4_3", "", ""},
		{"paas_v4_4", "", "SCRAM-SHA-512"},
		{"paas_v4_10", "", "SCRAM-SHA-512"},
		{"paas_v4_4", "SCRAM-SHA-256", "SCRAM-SHA-256"},
	} {
		t.Run(tc.env+tc.mechanism, func(t *testing.T) {
			r := ResourceService()
			auth := map[string]interface{}{}
			d := testKafkaData(t, r, auth)
			service := testKafkaService()
			service["environmentVersion"] = tc.env
			params := map[string]interface{}{"version": "3.7.0"}
			if tc.mechanism != "" {
				params["saslMechanism"] = tc.mechanism
			}
			service["parameters"] = params

			response := testKafkaJSON(t, map[string]interface{}{"service": service})
			conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return jsonResponse(req, response), nil
			}))
			state, diags := r.RefreshWithoutUpgrade(ctx, d.State(), testPaaSClientMeta(conn))
			if diags.HasError() {
				t.Fatal(diags)
			}
			if got := state.Attributes["kafka.0.sasl_mechanism"]; got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if tc.want == "" {
				return
			}
			auth["sasl_mechanism"] = "SCRAM-SHA-512"
			diff, err := r.SimpleDiff(ctx, state, terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(auth)), nil)
			if err != nil || diff.RequiresNew() != (tc.want != "SCRAM-SHA-512") {
				t.Fatalf("unexpected replacement plan: %v, %v", diff, err)
			}
		})
	}
}
