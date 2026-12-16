package paas

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
)

const testKafkaAuthenticationServiceID = "fm-cluster-11223344"

func testKafkaAuth(name, password string) map[string]interface{} {
	auth := map[string]interface{}{
		"tls": true, "external": true, "sasl": true, "sasl_mechanism": "SCRAM-SHA-512", "authz": name != "",
	}
	if name != "" {
		auth["super_user"] = name
	}
	if password != "" {
		auth["super_user_password"] = password
	}
	return auth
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
		"data_volume":        []interface{}{map[string]interface{}{"type": "gp2", "size": 64}},
		"additional_roles":   []interface{}{"coordinator"},
		"kafka":              []interface{}{parameters},
	}
}

func testKafkaData(t *testing.T, r *schema.Resource, auth map[string]interface{}) *schema.ResourceData {
	t.Helper()
	d := schema.TestResourceDataRaw(t, r.Schema, testKafkaAuthenticationConfig(auth))
	d.SetId(testKafkaAuthenticationServiceID)
	return d
}

func testKafkaSetMTLS(t *testing.T, data *schema.ResourceData, enabled bool) {
	t.Helper()
	block := data.Get("kafka").([]interface{})
	block[0].(map[string]interface{})["mtls"] = enabled
	if err := data.Set("kafka", block); err != nil {
		t.Fatal(err)
	}
}

// Keep the SDK state returned by Apply even on failure. Each test decides
// when to refresh, retry with the same configuration, or roll back.
type kafkaRotationTest struct {
	t        *testing.T
	resource *schema.Resource
	meta     interface{}
	state    *terraform.InstanceState
	auth     map[string]interface{}
}

func newKafkaRotationTest(t *testing.T, api *kafkaSuperUserAPI, auth map[string]interface{}, rotation kafkaRotation) *kafkaRotationTest {
	t.Helper()
	if api.parameters == nil {
		name, _ := auth["super_user"].(string)
		api.parameters = testKafkaAPIParameters(name)
		api.parameters["authz"] = auth["authz"]
	}
	r := ResourceService()
	d := testKafkaData(t, r, auth)
	testKafkaSetMTLS(t, d, true)
	if rotation != (kafkaRotation{}) {
		if err := rotation.save(d); err != nil {
			t.Fatal(err)
		}
	}
	return &kafkaRotationTest{t: t, resource: r, meta: api.client(t), state: d.State(), auth: auth}
}

func (s *kafkaRotationTest) plan() *terraform.InstanceDiff {
	s.t.Helper()
	cfg := terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(s.auth))
	diff, err := s.resource.SimpleDiff(context.Background(), s.state, cfg, s.meta)
	if err != nil || diff.RequiresNew() {
		s.t.Fatalf("expected in-place plan, replacement=%t, err=%v", diff.RequiresNew(), err)
	}
	return diff
}

func (s *kafkaRotationTest) apply(wantErr string) {
	s.t.Helper()
	diff := s.plan()
	if diff.Empty() {
		s.t.Fatal("expected a non-empty plan")
	}
	next, diags := s.resource.Apply(context.Background(), s.state, diff, s.meta)
	if diags.HasError() != (wantErr != "") || wantErr != "" && !strings.Contains(diags[0].Summary, wantErr) {
		s.t.Fatalf("apply: want error %q, got %v", wantErr, diags)
	}
	s.state = next
}

func (s *kafkaRotationTest) refresh() {
	s.t.Helper()
	next, diags := s.resource.RefreshWithoutUpgrade(context.Background(), s.state, s.meta)
	if diags.HasError() || next == nil {
		s.t.Fatalf("refresh: %v", diags)
	}
	s.state = next
}

func (s *kafkaRotationTest) checkSettled(managedID string) {
	s.t.Helper()
	a := s.state.Attributes
	if a[kafkaManagedSuperUserIDKey] != managedID || a[kafkaPendingDeleteIDKey] != "" ||
		a[kafkaRotationTargetKey] != "" || a[kafkaRotationPendingKey] == "true" || a[kafkaFirstAdminPendingKey] == "true" {
		s.t.Fatalf("unexpected rotation state: managed=%q retiring=%q target=%q pending=%s first=%s",
			a[kafkaManagedSuperUserIDKey], a[kafkaPendingDeleteIDKey], a[kafkaRotationTargetKey], a[kafkaRotationPendingKey], a[kafkaFirstAdminPendingKey])
	}
	if !s.plan().Empty() {
		s.t.Fatal("unexpected changes after rotation")
	}
}

type kafkaSuperUserAPI struct {
	users         map[string]string
	events        []string
	parameters    map[string]interface{}
	denyList      bool
	denyDescribe  bool
	denyCreate    bool
	failCreate    bool
	denySwitch    bool
	staleSwitch   bool
	denyDelete    bool
	failDelete    bool
	failed        bool
	replacementID string
}

func (api *kafkaSuperUserAPI) checkWrites(t *testing.T, want ...string) {
	t.Helper()
	var writes []string
	for _, event := range api.events {
		if !strings.HasPrefix(event, "GET ") {
			writes = append(writes, event)
		}
	}
	if !slices.Equal(writes, want) {
		t.Fatalf("got writes %v, want %v", writes, want)
	}
}

func (api *kafkaSuperUserAPI) checkNoUserAccess(t *testing.T) {
	t.Helper()
	for _, event := range api.events {
		if strings.Contains(event, "/users") {
			t.Fatalf("unexpected user access: %s", event)
		}
	}
}

func testKafkaService() map[string]interface{} {
	return map[string]interface{}{
		"id": testKafkaAuthenticationServiceID, "name": "kafka-auth-test", "serviceType": services.ServiceTypeKafka,
		"serviceClass": "message_broker", "status": "READY", "instanceType": "c5.2large",
		"rootVolumeType": "gp2", "rootVolumeSize": 32, "dataVolumeType": "gp2", "dataVolumeSize": 64,
		"nodes":          map[string]interface{}{"main": map[string]interface{}{"role": "node,coordinator"}},
		"securityGroups": []map[string]string{{"id": "sg-12345678"}},
		"subnetIds":      []string{"subnet-12345678"},
	}
}

func testKafkaAPIParameters(name string) map[string]interface{} {
	params := map[string]interface{}{
		"version": "3.7.0", "tls": true, "mtls": true, "external": true, "sasl": true,
		"saslMechanism": "SCRAM-SHA-512", "authz": name != "",
	}
	if name != "" {
		params["superUser"] = name
	}
	return params
}

func (api *kafkaSuperUserAPI) serviceResponse(t *testing.T) string {
	t.Helper()
	svc := testKafkaService()
	svc["parameters"] = api.parameters
	if api.failed {
		svc["status"] = "ERROR"
	}
	return testKafkaJSON(t, map[string]interface{}{"service": svc})
}

func testKafkaJSON(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type testKafkaCreateUserRequest struct {
	User struct {
		Name       string
		Parameters map[string]interface{}
	}
}

func (api *kafkaSuperUserAPI) client(t *testing.T) interface{} {
	t.Helper()
	if api.users == nil {
		api.users = map[string]string{}
	}
	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		path, ok := strings.CutPrefix(r.URL.Path, "/services/"+testKafkaAuthenticationServiceID)
		if !ok {
			t.Fatalf("unexpected service: %s", r.URL.Path)
		}
		event := r.Method + " " + path
		api.events = append(api.events, event)
		switch {
		case event == "GET /users":
			if api.denyList {
				return testPaaSErrorResponse(r, http.StatusForbidden, "AccessDenied", "list denied"), nil
			}
			var list []map[string]string
			for name := range api.users {
				id := "paas-user-" + name
				if name == "old" && api.replacementID != "" {
					id = api.replacementID
				}
				list = append(list, map[string]string{"id": id, "name": name})
			}
			return jsonResponse(r, testKafkaJSON(t, map[string]interface{}{"users": list})), nil
		case strings.HasPrefix(event, "GET /users/paas-user-"):
			if api.denyDescribe {
				return testPaaSErrorResponse(r, http.StatusForbidden, "AccessDenied", "describe denied"), nil
			}
			name := strings.TrimPrefix(path, "/users/paas-user-")
			return jsonResponse(r, testKafkaJSON(t, map[string]interface{}{"user": map[string]interface{}{
				"id": "paas-user-" + name, "name": name, "parameters": map[string]string{"password": api.users[name]},
			}})), nil
		case event == "POST /users":
			var body testKafkaCreateUserRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if api.denyCreate {
				return testPaaSErrorResponse(r, http.StatusForbidden, "AccessDenied", "creation denied"), nil
			}
			api.failed = api.failCreate
			api.users[body.User.Name], _ = body.User.Parameters["password"].(string)
			return jsonResponse(r, `{"user":{"id":"paas-user-`+body.User.Name+`","name":"`+body.User.Name+`"}}`), nil
		case strings.HasPrefix(event, "DELETE /users/paas-user-"):
			if api.denyDelete {
				return testPaaSErrorResponse(r, http.StatusForbidden, "AccessDenied", "deletion denied"), nil
			}
			api.failed = api.failDelete
			delete(api.users, strings.TrimPrefix(path, "/users/paas-user-"))
			return jsonResponse(r, `{"return":true}`), nil
		case event == "PUT /parameters":
			var body struct{ Parameters map[string]interface{} }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if api.denySwitch {
				return testPaaSErrorResponse(r, http.StatusForbidden, "AccessDenied", "switch denied"), nil
			}
			if !api.staleSwitch {
				api.parameters = body.Parameters
			}
			return jsonResponse(r, api.serviceResponse(t)), nil
		case r.Method == http.MethodGet && path == "":
			return jsonResponse(r, api.serviceResponse(t)), nil
		default:
			t.Errorf("unexpected PaaS request: %s", event)
			return testPaaSErrorResponse(r, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
		}
	}))
	return testPaaSClientMeta(conn)
}

// A manual switch must neither expose the external password nor lose the managed user.
func TestKafkaSuperUserExternalChange(t *testing.T) {
	api := &kafkaSuperUserAPI{users: map[string]string{"svc_admin": "managed", "external": "other"}}
	s := newKafkaRotationTest(t, api, testKafkaAuth("svc_admin", "managed"), kafkaRotation{managed: "paas-user-svc_admin"})
	api.parameters["superUser"] = "external"
	s.refresh()
	api.checkNoUserAccess(t)
	if s.state.Attributes[kafkaSuperUserPasswordKey] != "" {
		t.Fatal("external password must not be imported")
	}
	s.apply("")
	api.checkWrites(t, "PUT /parameters")
	s.checkSettled("paas-user-svc_admin")
}

func TestKafkaPreserveUnownedSuperUser(t *testing.T) {
	for _, id := range []string{"", "paas-user-replaced"} {
		api := &kafkaSuperUserAPI{users: map[string]string{"external": "other"}}
		s := newKafkaRotationTest(t, api, testKafkaAuth("external", "other"), kafkaRotation{managed: id})
		s.auth = testKafkaAuth("svc_admin", "managed")
		api.denyCreate = true
		s.apply("creation denied")
		s.refresh()
		if s.state.Attributes[kafkaRotationPendingKey] == "true" || s.state.Attributes[kafkaManagedSuperUserIDKey] != "" {
			t.Fatal("rejected create left a pending switch without an owned user")
		}
		api.denyCreate = false
		api.events = nil
		s.apply("")
		api.checkWrites(t, "POST /users", "PUT /parameters")
		s.checkSettled("paas-user-svc_admin")
	}
}

func TestKafkaRejectedExternalPassword(t *testing.T) {
	api := &kafkaSuperUserAPI{users: map[string]string{"old": "external-pass"}}
	s := newKafkaRotationTest(t, api, testKafkaAuth("old", ""), kafkaRotation{})
	s.auth["super_user_password"] = "wrong"
	s.apply("already exists with another password")
	if !slices.Equal(api.events, []string{"GET /users", "GET /users/paas-user-old"}) {
		t.Fatalf("unexpected requests for rejected password: %v", api.events)
	}
	s.refresh()
	if s.state.Attributes[kafkaSuperUserPasswordKey] != "" {
		t.Fatal("refresh retained an external password after rejected update")
	}
	delete(s.auth, "super_user_password")
	s.checkSettled("")
}

func TestKafkaSuperUserDeletionRetry(t *testing.T) {
	for _, tc := range []struct{ denySwitch, replaced bool }{{}, {replaced: true}, {denySwitch: true}} {
		t.Run(fmt.Sprintf("denySwitch=%t/replaced=%t", tc.denySwitch, tc.replaced), func(t *testing.T) {
			api := &kafkaSuperUserAPI{users: map[string]string{"old": "test-secret"}, denySwitch: tc.denySwitch, denyDelete: !tc.denySwitch}
			s := newKafkaRotationTest(t, api, testKafkaAuth("old", "test-secret"), kafkaRotation{managed: "paas-user-old"})
			s.auth["super_user"] = "svc_admin"
			s.apply("AccessDenied")
			if s.state.Attributes[kafkaPendingDeleteIDKey] != "paas-user-old" || s.state.Attributes[kafkaManagedSuperUserIDKey] != "paas-user-svc_admin" {
				t.Fatal("failed rotation lost user IDs")
			}
			s.refresh()
			if status := s.plan().Attributes["status"]; status == nil || !status.NewComputed {
				t.Fatal("missing cleanup plan")
			}

			// A successful PUT alone is insufficient if READY still reports the old user.
			api.denySwitch = false
			api.staleSwitch = tc.denySwitch
			if tc.denySwitch {
				s.apply("has not switched")
				api.checkWrites(t, "POST /users", "PUT /parameters", "PUT /parameters")
				if api.users["old"] == "" {
					t.Fatal("deleted active administrator before switch")
				}
			} else {
				s.apply("AccessDenied")
			}
			if s.state.Attributes[kafkaPendingDeleteIDKey] != "paas-user-old" {
				t.Fatal("second failure lost the pending ID")
			}
			if tc.denySwitch {
				s.refresh()
			}
			api.staleSwitch, api.denyDelete = false, false
			api.events = nil
			if tc.replaced {
				api.replacementID = "paas-user-replacement"
				api.users["old"] = "another-secret"
			}
			s.apply("")
			switch {
			case tc.replaced:
				api.checkWrites(t)
				if api.users["old"] != "another-secret" {
					t.Fatal("replaced user was modified")
				}
			case tc.denySwitch:
				api.checkWrites(t, "PUT /parameters", "DELETE /users/paas-user-old")
			default:
				api.checkWrites(t, "DELETE /users/paas-user-old")
			}
			s.checkSettled("paas-user-svc_admin")
		})
	}
}

func TestKafkaSuperUserRotationRecovery(t *testing.T) {
	for _, failure := range []string{"switch", "switch-no-password", "delete", "delete-no-password", "async-delete", "async-create", "async-create-no-password"} {
		t.Run(failure, func(t *testing.T) {
			api := &kafkaSuperUserAPI{
				users:      map[string]string{"old": "first"},
				denySwitch: strings.HasPrefix(failure, "switch"), denyDelete: strings.HasPrefix(failure, "delete"),
				failDelete: failure == "async-delete", failCreate: strings.HasPrefix(failure, "async-create"),
			}
			s := newKafkaRotationTest(t, api, testKafkaAuth("old", "first"), kafkaRotation{managed: "paas-user-old"})
			s.auth = testKafkaAuth("svc_admin", "second")
			if api.failCreate || api.failDelete {
				s.apply("ERROR")
			} else {
				s.apply("AccessDenied")
			}
			if s.state.Attributes[kafkaPendingDeleteIDKey] != "paas-user-old" {
				t.Fatal("expected pending deletion")
			}
			s.refresh()

			passwordless := strings.HasSuffix(failure, "-no-password")
			active, password := "old", "first"
			want := []string{"DELETE /users/paas-user-svc_admin"}
			if api.failDelete {
				if !api.failed || len(api.users) != 1 {
					t.Fatal("expected ERROR after accepted deletion")
				}
				active, password = "svc_admin", "second"
				want = []string{"DELETE /users/paas-user-old"}
			} else {
				s.auth = testKafkaAuth(active, password)
				if passwordless {
					delete(s.auth, "super_user_password")
				}
				if api.denyDelete {
					want = append([]string{"PUT /parameters"}, want...)
				}
			}
			api.denySwitch, api.denyDelete, api.failDelete, api.failCreate = false, false, false, false
			api.events = nil
			s.apply("")
			api.checkWrites(t, want...)
			if api.failed || !maps.Equal(api.users, map[string]string{active: password}) {
				t.Fatal("rotation did not converge")
			}
			s.checkSettled("paas-user-" + active)
			if passwordless {
				s.refresh()
				s.auth = testKafkaAuth("third", "third-pass")
				s.apply("")
				if !maps.Equal(api.users, map[string]string{"third": "third-pass"}) {
					t.Fatal("original user left after passwordless rollback")
				}
				s.checkSettled("paas-user-third")
			}
		})
	}
}

func TestKafkaManualAdministratorChangeAllowsOptions(t *testing.T) {
	external := func() *kafkaSuperUserAPI {
		return &kafkaSuperUserAPI{users: map[string]string{"old": "first", "external": "other"}, parameters: testKafkaAPIParameters("external")}
	}
	api := external()
	s := newKafkaRotationTest(t, api, testKafkaAuth("old", "first"), kafkaRotation{managed: "paas-user-old"})
	s.auth = testKafkaAuth("external", "")
	s.refresh()
	s.checkSettled("paas-user-old")
	s.auth["options"] = map[string]interface{}{"logRetentionHours": 24}
	s.apply("")
	api.checkWrites(t, "PUT /parameters")
	if s.state.Attributes[kafkaManagedSuperUserIDKey] != "paas-user-old" || s.state.Attributes[kafkaRotationPendingKey] == "true" || len(api.users) != 2 || api.parameters["superUser"] != "external" {
		t.Fatal("manual change lost ownership or modified users")
	}

	s.refresh()
	s.checkSettled("paas-user-old")
	snapshot := maps.Clone(api.parameters)
	for _, failure := range []string{"none", "create", "switch", "delete"} {
		t.Run(failure, func(t *testing.T) {
			api := external()
			api.denyCreate, api.denySwitch, api.denyDelete = failure == "create", failure == "switch", failure == "delete"
			api.parameters = maps.Clone(snapshot)
			retry := kafkaRotationTest{t: t, resource: s.resource, meta: api.client(t), state: s.state.DeepCopy(), auth: testKafkaAuth("third", "third-pass")}
			retry.auth["options"] = s.auth["options"]
			if failure != "none" {
				retry.apply("AccessDenied")
				if retry.state.Attributes[kafkaPendingDeleteIDKey] != "paas-user-old" || api.users["old"] != "first" || api.users["external"] != "other" {
					t.Fatalf("lost previous administrator on failed %s", failure)
				}
				api.denyCreate, api.denySwitch, api.denyDelete = false, false, false
				api.events = nil
				retry.refresh()
			}
			retry.apply("")
			retry.refresh()
			if failure == "create" {
				api.checkWrites(t, "POST /users", "PUT /parameters", "DELETE /users/paas-user-old")
			}
			if !maps.Equal(api.users, map[string]string{"external": "other", "third": "third-pass"}) || api.parameters["superUser"] != "third" {
				t.Fatal("rotation after manual switch did not preserve exactly the external and new users")
			}
			retry.checkSettled("paas-user-third")
		})
	}
}

func TestKafkaInterruptedRotationRejectsThirdUser(t *testing.T) {
	for _, scenario := range []string{"managed", "external", "manual-switch", "external-rollback"} {
		t.Run(scenario, func(t *testing.T) {
			managed := scenario == "managed" || scenario == "external-rollback"
			auth := testKafkaAuth("old", "")
			pending := ""
			if managed {
				auth["super_user_password"] = "first"
				pending = "paas-user-old"
			}
			api := &kafkaSuperUserAPI{users: map[string]string{"old": "first"}, denySwitch: true}
			s := newKafkaRotationTest(t, api, auth, kafkaRotation{managed: pending})
			s.auth = testKafkaAuth("svc_admin", "second")
			s.apply("AccessDenied")
			s.refresh()
			api.denySwitch = false
			api.events = nil
			checkBlocked := func(reason string) {
				t.Helper()
				s.apply(reason)
				api.checkWrites(t)
				a := s.state.Attributes
				if a[kafkaRotationPendingKey] != "true" || a[kafkaManagedSuperUserIDKey] != "paas-user-svc_admin" || a[kafkaPendingDeleteIDKey] != pending {
					t.Fatal("lost rotation IDs")
				}
				s.refresh()
			}
			if !managed {
				s.auth = testKafkaAuth("old", "")
				s.auth["options"] = map[string]interface{}{"logRetentionHours": 24}
				checkBlocked("rotation to")
				s.auth = testKafkaAuth("old", "first")
				checkBlocked("rotation to")
			}
			s.auth = testKafkaAuth("third", "third-pass")
			checkBlocked("rotation to")
			if managed {
				// An operator selected another account during the failed switch.
				api.users["external"] = "external-pass"
				api.parameters["superUser"] = "external"
				s.refresh()
				checkBlocked("rotation to")
				if scenario == "external-rollback" {
					s.auth = testKafkaAuth("old", "first")
					s.apply("")
					if !maps.Equal(api.users, map[string]string{"old": "first", "external": "external-pass"}) || api.parameters["superUser"] != "old" {
						t.Fatal("failed rollback after external switch")
					}
					s.checkSettled(pending)
					return
				}
				delete(api.users, "external")
			}
			// ERROR must not trigger deletion of the previous user or creation of a third one.
			api.failed = true
			api.parameters["superUser"] = "svc_admin"
			s.refresh()
			checkBlocked("must be READY")
			api.failed = false
			api.parameters["superUser"] = "old"
			s.refresh()
			if scenario == "manual-switch" {
				api.parameters["superUser"] = "svc_admin"
				s.refresh()
				if s.state.Attributes[kafkaSuperUserPasswordKey] != "" || s.state.Attributes[kafkaRotationPendingKey] != "false" {
					t.Fatal("unexpected state after manual switch")
				}
			} else {
				s.auth = testKafkaAuth("svc_admin", "second")
				s.apply("")
			}
			s.auth = testKafkaAuth("third", "third-pass")
			s.apply("")
			want := map[string]string{"third": "third-pass"}
			if !managed {
				want["old"] = "first"
			}
			if !maps.Equal(api.users, want) {
				t.Fatal("unexpected users after recovery")
			}
			s.checkSettled("paas-user-third")
		})
	}
}
