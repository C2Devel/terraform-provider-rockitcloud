package paas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-provider-aws/internal/service/paas/services"
)

const (
	testKafkaUserServiceID = "fm-cluster-87654321"
	testKafkaUserID        = "paas-user-87654321"

	testKafkaUserResourceID = testKafkaUserServiceID + "/" + testKafkaUserID
	testKafkaUserPath       = "/services/" + testKafkaUserServiceID
)

func TestKafkaUserParseResourceID(t *testing.T) {
	t.Parallel()
	serviceID, userID, err := KafkaUserParseResourceID(testKafkaUserResourceID)
	if err != nil || serviceID != testKafkaUserServiceID || userID != testKafkaUserID || KafkaUserCreateResourceID(serviceID, userID) != testKafkaUserResourceID {
		t.Fatalf("unexpected resource ID: %q, %q, %v", serviceID, userID, err)
	}
	for _, id := range []string{testKafkaUserID, "/" + testKafkaUserID, testKafkaUserServiceID + "/", testKafkaUserResourceID + "/extra"} {
		if _, _, err := KafkaUserParseResourceID(id); err == nil {
			t.Errorf("accepted invalid ID %q", id)
		}
	}
}

func TestValidateKafkaUserName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		valid bool
		names []string
	}{
		{true, []string{"svc_app", "svc-app.reader_1", strings.Repeat("a", 64), "kafka", "kafka-reader", "kafka-0x"}},
		{false, []string{"", strings.Repeat("a", 65), "bad name", "User:app", "ANONYMOUS", "kafka-0", "kafka-12.internal", "приложение", "svc_app\nother_user_123"}},
	} {
		for _, name := range tc.names {
			if _, errs := services.ValidateKafkaUserName(name, "name"); (len(errs) == 0) != tc.valid {
				t.Errorf("ValidateKafkaUserName(%q): valid=%t, errors=%v", name, tc.valid, errs)
			}
		}
	}
}

func testKafkaUserConfig(password string) map[string]interface{} {
	return map[string]interface{}{"service_id": testKafkaUserServiceID, "name": "svc_app", "password": password}
}

func testKafkaUserClient(t *testing.T, logger *recordingSDKLogger, serviceType string, handle func(*http.Request) *http.Response) interface{} {
	t.Helper()
	conn := testPaaSClientWithDebugBodyLogging(logger, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet && r.URL.Path == testKafkaUserPath {
			return jsonResponse(r, testKafkaUserServiceResponse(serviceType, "READY")), nil
		}
		if handle != nil {
			if resp := handle(r); resp != nil {
				return resp, nil
			}
		}
		t.Errorf("unexpected PaaS request: %s %s", r.Method, r.URL.Path)
		return testPaaSErrorResponse(r, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
	}))
	return testPaaSClientMeta(conn)
}

func testKafkaUserServiceResponse(serviceType, status string) string {
	return `{"service":{"id":"` + testKafkaUserServiceID + `","serviceType":"` + serviceType + `","status":"` + status + `"}}`
}

// Capturing the process-wide provider logger requires a serial test.
func TestResourceKafkaUserCreate(t *testing.T) {
	const password = "kafka-user-create-secret"
	for _, tc := range []struct {
		name     string
		attempts int
	}{{"ready", 1}, {"retry busy service", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			var providerLogs bytes.Buffer
			original := log.Writer()
			log.SetOutput(&providerLogs)
			defer log.SetOutput(original)
			logger := &recordingSDKLogger{}
			attempts := 0
			meta := testKafkaUserClient(t, logger, "kafka", func(r *http.Request) *http.Response {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == testKafkaUserPath+"/users":
					var body testKafkaCreateUserRequest
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if body.User.Name != "svc_app" || body.User.Parameters["password"] != password || len(body.User.Parameters) != 1 {
						t.Error("unexpected CreateUser payload")
					}
					attempts++
					if attempts < tc.attempts {
						return testPaaSErrorResponse(r, http.StatusBadRequest, OperationNotAllowedCode, "Operation is not allowed: another task is in progress")
					}
					return jsonResponse(r, `{"user":{"id":"`+testKafkaUserID+`","name":"svc_app"}}`)
				case r.Method == http.MethodGet && r.URL.Path == testKafkaUserPath+"/users":
					return jsonResponse(r, `{"users":[{"id":"`+testKafkaUserID+`","name":"svc_app"}]}`)
				case r.Method == http.MethodGet && r.URL.Path == testKafkaUserPath+"/users/"+testKafkaUserID:
					return jsonResponse(r, `{"user":{"id":"`+testKafkaUserID+`","name":"svc_app","parameters":{"password":"`+password+`"}}}`)
				default:
					return nil
				}
			})
			data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig(password))
			data.MarkNewResource()
			if diags := resourceKafkaUserCreate(context.Background(), data, meta); diags.HasError() {
				t.Fatal(diags)
			}
			if attempts != tc.attempts {
				t.Fatalf("CreateUser attempts = %d, want %d", attempts, tc.attempts)
			}
			if data.Id() != testKafkaUserResourceID || data.Get("user_id") != testKafkaUserID || data.Get("password") != password {
				t.Fatalf("unexpected created user: ID=%q, user_id=%v", data.Id(), data.Get("user_id"))
			}
			if strings.Contains(providerLogs.String(), password) || strings.Contains(logger.String(), password) {
				t.Fatal("user password was written to provider or SDK HTTP debug logs")
			}
		})
	}
}

func TestKafkaUserRejectsUnrelatedService(t *testing.T) {
	t.Parallel()
	r := ResourceKafkaUser()
	meta := testKafkaUserClient(t, &recordingSDKLogger{}, "pgsql", nil)
	for name, op := range map[string]func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics{
		"create": r.CreateContext, "read": r.ReadContext, "delete": r.DeleteContext,
	} {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, r.Schema, testKafkaUserConfig("kafka-test-secret"))
			if name == "create" {
				d.MarkNewResource()
			} else {
				d.SetId(testKafkaUserResourceID)
			}
			diags := op(context.Background(), d, meta)
			if !diags.HasError() || !strings.Contains(diags[0].Summary, "pgsql") || !strings.Contains(diags[0].Summary, `supports only "kafka" services`) {
				t.Fatalf("expected type check, got %v", diags)
			}
		})
	}
}

func TestResourceKafkaUserReplacement(t *testing.T) {
	t.Parallel()
	r := ResourceKafkaUser()
	initial := schema.TestResourceDataRaw(t, r.Schema, testKafkaUserConfig("kafka-old-secret"))
	initial.SetId(testKafkaUserResourceID)
	for key, value := range map[string]string{"password": "kafka-new-secret", "name": "svc_other"} {
		cfg := testKafkaUserConfig("kafka-old-secret")
		cfg[key] = value
		diff, err := r.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil || !diff.RequiresNew() {
			t.Errorf("changing %s must replace the user: %v", key, err)
		}
	}
}

func TestResourceKafkaUserReadRemovesMissingUser(t *testing.T) {
	t.Parallel()
	meta := testKafkaUserClient(t, &recordingSDKLogger{}, "kafka", func(r *http.Request) *http.Response {
		if r.Method == http.MethodGet && r.URL.Path == testKafkaUserPath+"/users" {
			return jsonResponse(r, `{"users":[{"id":"paas-user-other","name":"other"}]}`)
		}
		return nil
	})
	data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig("kafka-test-secret"))
	data.SetId(testKafkaUserResourceID)
	if diags := resourceKafkaUserRead(context.Background(), data, meta); diags.HasError() || data.Id() != "" {
		t.Fatalf("missing user retained ID %q: %v", data.Id(), diags)
	}
}

func TestResourceKafkaUserDelete(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code             string
		status           int
		message, wantErr string
	}{
		{ResourceDoesNotExistCode, http.StatusNotFound, "user not found", ""},
		{ServiceNotFoundCode, http.StatusNotFound, "service not found", ""},
		{"UserNotFound", http.StatusNotFound, "user not found", ""},
		// A protected administrator and a busy service share the same error code. Only the latter is retryable.
		{OperationNotAllowedCode, http.StatusBadRequest, "Operation is not allowed: choose another Kafka ACL administrator before deleting svc_app", "ACL administrator"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			attempts := 0
			meta := testKafkaUserClient(t, &recordingSDKLogger{}, "kafka", func(r *http.Request) *http.Response {
				if r.Method != http.MethodDelete || r.URL.Path != testKafkaUserPath+"/users/"+testKafkaUserID {
					return nil
				}
				attempts++
				if attempts > 1 {
					return nil
				}
				return testPaaSErrorResponse(r, tc.status, tc.code, tc.message)
			})
			data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig("kafka-test-secret"))
			data.SetId(testKafkaUserResourceID)
			diags := resourceKafkaUserDelete(context.Background(), data, meta)
			if attempts != 1 || diags.HasError() != (tc.wantErr != "") || tc.wantErr != "" && !strings.Contains(diags[0].Summary, tc.wantErr) {
				t.Fatalf("DeleteUser attempts=%d, expected error containing %q, got %v", attempts, tc.wantErr, diags)
			}
		})
	}
}

func TestKafkaPasswords(t *testing.T) {
	user, service := ResourceKafkaUser(), ResourceService()
	for _, password := range []string{"", "secret,", "secret[", "secret]", "secret=", "secret ", "secret\x00", "secret\x7f", "secret\n", "secret\u0085", "secret\u2028", "secret\u2029", "a b!+"} {
		valid := password == "a b!+"
		for _, diags := range []diag.Diagnostics{
			user.Validate(terraform.NewResourceConfigRaw(testKafkaUserConfig(password))),
			service.Validate(terraform.NewResourceConfigRaw(testKafkaAuthenticationConfig(map[string]interface{}{"super_user": "svc_admin", "super_user_password": password}))),
		} {
			if diags.HasError() == valid || strings.Contains(fmt.Sprint(diags), "secret") {
				t.Errorf("unexpected password validation or leaked value: %v", diags)
			}
		}
	}
}

func TestKafkaUserRetryAfterAsyncCreateAndDeleteFailure(t *testing.T) {
	ctx := context.Background()
	path := testKafkaUserPath
	created := false
	deletes := 0
	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "GET" && r.URL.Path == path:
			status := "READY"
			if created && deletes < 2 {
				status = "ERROR"
			}
			return jsonResponse(r, testKafkaUserServiceResponse("kafka", status)), nil
		case r.Method == "POST" && r.URL.Path == path+"/users":
			created = true
			return jsonResponse(r, `{"user":{"id":"`+testKafkaUserID+`"}}`), nil
		case r.Method == "GET" && r.URL.Path == path+"/users":
			return jsonResponse(r, `{"users":[]}`), nil
		case r.Method == "DELETE" && r.URL.Path == path+"/users/"+testKafkaUserID:
			deletes++
			return jsonResponse(r, `{"return":true}`), nil
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			return testPaaSErrorResponse(r, 400, "UnexpectedRequest", "unexpected request"), nil
		}
	}))
	resource := ResourceKafkaUser()
	meta := testPaaSClientMeta(conn)
	diff, err := resource.Diff(ctx, nil, terraform.NewResourceConfigRaw(testKafkaUserConfig("secret")), meta)
	if err != nil {
		t.Fatal(err)
	}
	state, diags := resource.Apply(ctx, nil, diff, meta)
	id := testKafkaUserResourceID
	if !diags.HasError() || !created || state == nil || state.ID != id {
		t.Fatalf("expected a failed create with an assigned ID: %v", diags)
	}
	state, diags = resource.RefreshWithoutUpgrade(ctx, state, meta)
	if diags.HasError() || state == nil || state.ID != id || state.Attributes["user_id"] != testKafkaUserID {
		t.Fatalf("refresh lost user after failed create: %v", diags)
	}
	destroy := &terraform.InstanceDiff{Destroy: true}
	state, diags = resource.Apply(ctx, state, destroy, meta)
	if !diags.HasError() || deletes != 1 || state == nil {
		t.Fatalf("expected failed deletion: %v", diags)
	}
	state, diags = resource.RefreshWithoutUpgrade(ctx, state, meta)
	if diags.HasError() || state == nil || state.ID != id {
		t.Fatalf("refresh lost user: %v", diags)
	}
	state, diags = resource.Apply(ctx, state, destroy, meta)
	if diags.HasError() || state != nil || deletes != 2 {
		t.Fatalf("expected successful retry: %v", diags)
	}
}
