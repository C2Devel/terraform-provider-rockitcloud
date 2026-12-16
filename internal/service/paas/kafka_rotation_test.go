package paas

import (
	"maps"
	"testing"

	"github.com/aws/aws-sdk-go/service/paas"
)

func TestKafkaRotationTransitions(t *testing.T) {
	users := map[string]string{"idA": "A", "idB": "B", "idC": "C"}
	a := kafkaRotation{managed: "idA"}
	toB := kafkaRotation{managed: "idB", retiring: "idA", target: "B"}
	external := kafkaRotation{retiring: "idA", target: "B"}
	cleanup := kafkaRotation{managed: "idB", retiring: "idA"}
	for _, tc := range []struct {
		name            string
		from            kafkaRotation
		active, desired string
		want            kafkaRotation
		blocked         bool
	}{
		{"unchanged", a, "A", "A", a, false},
		{"manual change", a, "B", "B", a, false},
		{"restore managed", a, "B", "A", a, false},
		{"manual then rotate", a, "B", "C", kafkaRotation{retiring: "idA", target: "C"}, false},
		{"switch", a, "A", "B", external, false},
		{"retry external", external, "A", "B", external, false},
		{"cancel external", external, "A", "A", a, false},
		{"cancel after manual", external, "C", "C", a, false},
		{"confirmed external", external, "B", "B", kafkaRotation{retiring: "idA"}, false},
		{"retry created", toB, "A", "B", toB, false},
		{"rollback before switch", toB, "A", "A", kafkaRotation{managed: "idA", retiring: "idB"}, false},
		{"confirm", toB, "B", "B", cleanup, false},
		{"block third", toB, "A", "C", toB, true},
		{"block external takeover", toB, "C", "C", toB, true},
		{"finish previous cleanup first", cleanup, "B", "C", cleanup, false},
		{"resume after manual rollback", cleanup, "A", "B", toB, false},
		{"resume external switch", kafkaRotation{retiring: "idA"}, "A", "B", external, false},
		{"never delete active", cleanup, "A", "C", cleanup, true},
		{"rollback after switch", cleanup, "B", "A", kafkaRotation{managed: "idA", retiring: "idB", target: "A"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.from.next(tc.active, tc.desired, users)
			if (err != nil) != tc.blocked || got != tc.want {
				t.Fatalf("got %+v (%v), want %+v", got, err, tc.want)
			}
		})
	}
	if got := toB.observe("B", map[string]string{"idA": "A", "new": "B"}); got != toB {
		t.Fatal("same name with a different ID confirmed a switch")
	}
}

// Cross the possible owned IDs, observed administrators and intents. A
// decision before a successful DELETE cannot drop a live ID or adopt an
// external one. Include re-created names by varying the visible IDs.
func TestKafkaRotationOwnershipInvariants(t *testing.T) {
	names := []string{"A", "B", "C"}
	for mask := 0; mask < 8; mask++ {
		users := map[string]string{}
		for i, name := range names {
			id := "id" + name
			if mask&(1<<i) != 0 {
				id = "replacement" + name
			}
			users[id] = name
		}
		for _, managed := range []string{"", "idA", "idB"} {
			for _, retiring := range []string{"", "idA", "idB"} {
				if managed != "" && managed == retiring {
					continue
				}
				for _, target := range []string{"", "A", "B", "C"} {
					if target != "" && managed != "" && managed != "id"+target {
						continue
					}
					before := kafkaRotation{managed: managed, retiring: retiring, target: target}
					for _, active := range names {
						for _, desired := range names {
							after, err := before.next(active, desired, users)
							if err != nil && before != after {
								t.Fatalf("rejected transition changed state: %+v -> %+v", before, after)
							}
							if err != nil {
								continue
							}
							for id, name := range users {
								owned := id == managed || id == retiring
								if owned != (id == after.managed || id == after.retiring) {
									t.Fatalf("ownership changed for %s, active=%s desired=%s: %+v -> %+v", id, active, desired, before, after)
								}
								if after.phase() == kafkaCleaning && id == after.retiring && (name == active || name == desired) {
									t.Fatalf("unsafe cleanup of %s, active=%s desired=%s: %+v -> %+v", id, active, desired, before, after)
								}
							}
						}
					}
				}
			}
		}
	}
}

// With an existing target, retries must never transfer ownership.
func TestKafkaRotationExistingTarget(t *testing.T) {
	for _, tc := range []struct {
		name                                               string
		manual, addPassword, withPassword, timeout, cancel bool
	}{
		{name: "password only then rotate", manual: true, addPassword: true, withPassword: true},
		{name: "repeated denial after manual switch", manual: true, withPassword: true},
		{name: "cancel after manual switch", manual: true, withPassword: true, cancel: true},
		{name: "cancel without password", cancel: true},
		{name: "delayed confirmation", timeout: true},
		{name: "delayed confirmation with password", timeout: true, withPassword: true},
		{name: "delayed confirmation after manual switch", manual: true, timeout: true},
		{name: "retry without password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &kafkaSuperUserAPI{users: map[string]string{"old": "first", "external": "other", "third": "third-pass"}}
			s := newKafkaRotationTest(t, api, testKafkaAuth("old", "first"), kafkaRotation{managed: "paas-user-old"})
			if tc.manual {
				api.parameters["superUser"] = "external"
				s.auth = testKafkaAuth("external", "")
			}
			s.refresh()
			if tc.addPassword {
				s.auth["super_user_password"] = "other"
				s.apply("")
				s.refresh()
				s.checkSettled("paas-user-old")
				api.checkWrites(t)
			}
			s.auth = testKafkaAuth("third", "")
			if tc.withPassword {
				s.auth["super_user_password"] = "third-pass"
			}
			api.denySwitch = true
			s.apply("AccessDenied")
			s.refresh()
			if !tc.timeout {
				s.apply("AccessDenied")
				s.refresh()
				api.checkWrites(t, "PUT /parameters", "PUT /parameters")
			} else {
				api.checkWrites(t, "PUT /parameters")
			}
			if s.state.Attributes[kafkaRotationTargetKey] != "third" || s.state.Attributes[kafkaPendingDeleteIDKey] != "paas-user-old" {
				t.Fatal("lost target or retiring ID before switch confirmation")
			}
			api.events = nil
			api.denySwitch = false
			if tc.timeout {
				api.parameters["superUser"] = "third"
				s.refresh()
			}
			if tc.cancel {
				s.auth = testKafkaAuth("old", "first")
				if tc.manual {
					s.auth = testKafkaAuth("external", "")
				}
			}
			s.apply("")
			s.refresh()
			if tc.cancel {
				api.checkWrites(t)
				s.checkSettled("paas-user-old")
			} else {
				if tc.timeout {
					api.checkWrites(t, "DELETE /users/paas-user-old")
				} else {
					api.checkWrites(t, "PUT /parameters", "DELETE /users/paas-user-old")
				}
				s.checkSettled("")
			}
			if api.users["external"] != "other" || api.users["third"] != "third-pass" {
				t.Fatal("external account modified")
			}
		})
	}
}

func TestKafkaExternalRotationRejectedBeforeCreate(t *testing.T) {
	for _, stage := range []string{"list", "create", "password-list", "password-describe"} {
		t.Run(stage, func(t *testing.T) {
			api := &kafkaSuperUserAPI{
				users:    map[string]string{"external": "other"},
				denyList: stage == "list" || stage == "password-list", denyDescribe: stage == "password-describe", denyCreate: stage == "create",
			}
			s := newKafkaRotationTest(t, api, testKafkaAuth("external", ""), kafkaRotation{})
			s.auth = testKafkaAuth("third", "third-pass")
			if stage == "password-list" || stage == "password-describe" {
				s.auth["super_user"] = "external"
			}
			s.apply("AccessDenied")
			s.auth = testKafkaAuth("external", "")
			api.events = nil
			s.refresh()
			s.checkSettled("")
			api.checkNoUserAccess(t)
		})
	}
}

func TestKafkaExternalRotationRequiresConfirmation(t *testing.T) {
	api := &kafkaSuperUserAPI{users: map[string]string{"old": "old-pass", "svc_admin": "admin-pass"}, denyList: true, staleSwitch: true}
	s := newKafkaRotationTest(t, api, testKafkaAuth("old", ""), kafkaRotation{})
	s.auth["super_user"] = "svc_admin"
	s.apply("has not switched")
	s.refresh()
	a := s.state.Attributes
	if a[kafkaManagedSuperUserIDKey] != "" || a[kafkaPendingDeleteIDKey] != "" || a[kafkaRotationPendingKey] == "true" {
		t.Fatal("unexpected external rotation state")
	}
	api.staleSwitch = false
	s.apply("")
	s.refresh()
	s.checkSettled("")
	api.checkNoUserAccess(t)
}

func TestKafkaRemoveSuperUserPassword(t *testing.T) {
	for _, tc := range []struct{ name, managed string }{
		{"imported", ""},
		{"managed", "paas-user-external"},
		{"manual switch", "paas-user-old"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &kafkaSuperUserAPI{users: map[string]string{"old": "first", "external": "other"}}
			s := newKafkaRotationTest(t, api, testKafkaAuth("external", ""), kafkaRotation{managed: tc.managed})
			for _, password := range []string{"other", ""} {
				s.auth = testKafkaAuth("external", password)
				api.denyList = password == ""
				s.apply("")
				s.refresh()
				if s.state.Attributes[kafkaSuperUserPasswordKey] != password {
					t.Fatal("unexpected credentials after refresh")
				}
				s.checkSettled(tc.managed)
			}
			api.checkWrites(t)
		})
	}
}

func TestKafkaRotationSafety(t *testing.T) {
	for _, scenario := range []string{"typo", "missing after switch", "manual switch", "restore deleted", "rollback", "rollback hidden", "rollback denied", "wrong original ID", "missing original ID"} {
		t.Run(scenario, func(t *testing.T) {
			auth := testKafkaAuth("old", "")
			auth["authz"] = false
			api := &kafkaSuperUserAPI{users: map[string]string{"old": "first"}}
			rotation := kafkaRotation{managed: "paas-user-old"}
			wantErr := ""
			switch scenario {
			case "manual switch", "missing after switch":
				auth["super_user"] = "external"
				if scenario == "missing after switch" {
					rotation = kafkaRotation{retiring: "paas-user-old"}
					wantErr = "cannot verify active"
				} else {
					wantErr = "still manages"
				}
			case "restore deleted":
				delete(api.users, "old")
			case "typo":
				auth["super_user_password"] = "first"
				wantErr = "does not exist"
			default:
				api.failed = true
				rotation = kafkaRotation{managed: "paas-user-new", retiring: "paas-user-old", target: "new", sourceID: "paas-user-old"}
				if scenario != "rollback hidden" {
					api.users["new"] = "second"
				}
				if scenario == "rollback denied" {
					api.denyDelete = true
					wantErr = "AccessDenied"
				}
				if scenario == "wrong original ID" {
					api.replacementID = "another"
					wantErr = "must be READY"
				}
				if scenario == "missing original ID" {
					rotation.sourceID = ""
					wantErr = "must be READY"
				}
			}

			s := newKafkaRotationTest(t, api, auth, rotation)
			switch scenario {
			case "typo":
				delete(s.auth, "super_user_password")
				s.auth["super_user"] = "typo"
			case "manual switch", "restore deleted":
				s.auth["super_user_password"] = "first"
			}
			s.apply(wantErr)
			switch scenario {
			case "rollback", "rollback hidden", "rollback denied":
				api.checkWrites(t, "DELETE /users/paas-user-new")
			case "restore deleted":
				api.checkWrites(t, "POST /users")
			default:
				api.checkWrites(t)
			}
			if api.users["old"] != "first" {
				t.Fatal("lost original user")
			}
			a := s.state.Attributes
			if scenario == "typo" && (a[kafkaSuperUserKey] != "old" || a[kafkaSuperUserPasswordKey] != "first") {
				t.Fatal("rejected administrator overwrote the previous credentials")
			}
			if wantErr == "" {
				rotation = kafkaRotation{managed: "paas-user-old"}
			}
			if a[kafkaManagedSuperUserIDKey] != rotation.managed || a[kafkaPendingDeleteIDKey] != rotation.retiring || a[kafkaRotationTargetKey] != rotation.target {
				t.Fatal("unexpected ownership after apply")
			}
		})
	}
}

func TestKafkaRollbackFailedCreateFromExternal(t *testing.T) {
	for _, tc := range []struct {
		name, managed, desired       string
		hidden, denyDelete, replaced bool
	}{
		{name: "external", desired: "old"},
		{name: "external hidden retry", desired: "old", hidden: true, denyDelete: true},
		{name: "manual switch", managed: "paas-user-other", desired: "old"},
		{name: "manual switch hidden", managed: "paas-user-other", desired: "old", hidden: true},
		{name: "return to managed", managed: "paas-user-other", desired: "other"},
		{name: "external ID changed", desired: "old", replaced: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &kafkaSuperUserAPI{users: map[string]string{"old": "first", "other": "other"}, failCreate: true}
			s := newKafkaRotationTest(t, api, testKafkaAuth("old", ""), kafkaRotation{managed: tc.managed})
			s.auth = testKafkaAuth("svc_admin", "second")
			s.apply("ERROR")
			if !api.failed || s.state.Attributes[kafkaManagedSuperUserIDKey] != "paas-user-svc_admin" {
				t.Fatal("expected failed create with managed ID")
			}
			if tc.hidden {
				delete(api.users, "svc_admin")
			}
			if tc.replaced {
				api.replacementID = "another-id"
			}
			s.auth = testKafkaAuth(tc.desired, "")
			api.failCreate = false
			s.refresh()
			api.events = nil
			if tc.replaced {
				s.apply("must be READY")
				api.checkWrites(t)
				return
			}
			const remove = "DELETE /users/paas-user-svc_admin"
			if tc.denyDelete {
				s.retryDeniedRollback(api, remove)
			}
			s.apply("")
			if tc.desired == "other" {
				api.checkWrites(t, remove, "PUT /parameters")
			} else {
				api.checkWrites(t, remove)
			}
			if api.failed || api.parameters["superUser"] != tc.desired || !maps.Equal(api.users, map[string]string{"old": "first", "other": "other"}) {
				t.Fatal("rollback changed original accounts or left service in ERROR")
			}
			s.checkSettled(tc.managed)
		})
	}
}

func (s *kafkaRotationTest) retryDeniedRollback(api *kafkaSuperUserAPI, remove string) {
	s.t.Helper()
	api.denyDelete = true
	s.apply("AccessDenied")
	api.checkWrites(s.t, remove)
	if s.state.Attributes[kafkaRotationPendingKey] != "true" {
		s.t.Fatal("lost rollback on rejected delete")
	}
	api.denyDelete = false
	api.events = nil
	s.refresh()
}

func TestKafkaRollbackFailedFirstAdministrator(t *testing.T) {
	for _, scenario := range []string{"visible", "missing authz", "hidden", "retry", "rejected switch", "already deleted", "different user", "still requested", "unknown source"} {
		t.Run(scenario, func(t *testing.T) {
			auth := testKafkaAuth("", "")
			if scenario == "unknown source" {
				auth["super_user"] = "missing"
			}
			api := &kafkaSuperUserAPI{
				users: map[string]string{"other": "keep"}, parameters: testKafkaAPIParameters(""),
				failCreate: scenario != "rejected switch", denySwitch: scenario == "rejected switch",
			}
			if scenario == "missing authz" {
				delete(api.parameters, "authz")
			}
			s := newKafkaRotationTest(t, api, auth, kafkaRotation{})
			s.auth["super_user"], s.auth["super_user_password"] = "first", "secret"
			if api.denySwitch {
				s.apply("AccessDenied")
			} else {
				s.apply("ERROR")
			}
			if (!api.failed && !api.denySwitch) || s.state.Attributes[kafkaManagedSuperUserIDKey] != "paas-user-first" {
				t.Fatal("expected failed create with managed ID")
			}
			if scenario != "still requested" {
				s.auth = testKafkaAuth("", "")
			}
			switch scenario {
			case "already deleted", "hidden":
				// Only READY confirms a deletion that completed after the waiter stopped.
				api.failed = scenario == "hidden"
				delete(api.users, "first")
			case "different user":
				s.auth["super_user"] = "other"
			}
			api.failCreate = false
			s.refresh()
			if s.state.Attributes[kafkaSuperUserKey] != "" {
				t.Fatal("expected no active administrator")
			}
			api.events = nil
			const remove = "DELETE /users/paas-user-first"
			switch scenario {
			case "still requested", "different user", "unknown source":
				s.apply("must be READY")
				api.checkWrites(t)
				return
			case "already deleted":
				s.apply("")
				api.checkWrites(t)
			default:
				if scenario == "retry" {
					s.retryDeniedRollback(api, remove)
				}
				s.apply("")
				api.checkWrites(t, remove)
			}
			if api.failed || !maps.Equal(api.users, map[string]string{"other": "keep"}) {
				t.Fatal("unexpected users or status after rollback")
			}
			s.checkSettled("")
		})
	}
}

func TestKafkaFirstAdministratorRollbackRejectsUnsafeAuthz(t *testing.T) {
	r := kafkaRotation{first: true, managed: "id-first", target: "first"}
	for _, params := range []map[string]interface{}{
		nil, {}, {"authz": true}, {"authz": nil}, {"authz": "false"}, {"authz": 0},
	} {
		svc := &paas.Service{Parameters: params}
		if r.canRollbackFirstCreate(svc, "", map[string]string{"id-first": "first"}) {
			t.Errorf("unexpected rollback with parameters %#v", params)
		}
	}
}
