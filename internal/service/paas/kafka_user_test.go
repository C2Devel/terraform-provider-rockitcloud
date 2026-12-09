package paas

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const (
	testKafkaUserServiceID = "fm-cluster-87654321"
	testKafkaUserID        = "paas-user-87654321"
)

func TestKafkaUserParseResourceID(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		id, serviceID, userID string
		expectErr             bool
	}{
		{id: "fm-cluster-87654321/paas-user-87654321", serviceID: "fm-cluster-87654321", userID: "paas-user-87654321"},
		{id: "paas-user-87654321", expectErr: true},
		{id: "/paas-user-87654321", expectErr: true},
		{id: "fm-cluster-87654321/", expectErr: true},
		{id: "fm-cluster-87654321/paas-user-87654321/extra", expectErr: true},
	} {
		t.Run(testCase.id, func(t *testing.T) {
			serviceID, userID, err := KafkaUserParseResourceID(testCase.id)
			if testCase.expectErr {
				if err == nil {
					t.Fatalf("expected error for ID %q", testCase.id)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for ID %q: %s", testCase.id, err)
			}
			if serviceID != testCase.serviceID || userID != testCase.userID {
				t.Fatalf("got %q, %q, want %q, %q", serviceID, userID, testCase.serviceID, testCase.userID)
			}
			if id := KafkaUserCreateResourceID(serviceID, userID); id != testCase.id {
				t.Fatalf("CreateResourceID = %q, want %q", id, testCase.id)
			}
		})
	}
}

func TestValidateKafkaUserName(t *testing.T) {
	t.Parallel()

	for name, expectErr := range map[string]bool{
		"svc_app":                 false,
		"svc-app.reader_1":        false,
		strings.Repeat("a", 64):   false,
		"kafka":                   false,
		"kafka-reader":            false,
		"kafka-0x":                false,
		"":                        true,
		strings.Repeat("a", 65):   true,
		"bad name":                true,
		"User:app":                true,
		"ANONYMOUS":               true,
		"kafka-0":                 true,
		"kafka-12.internal":       true,
		"приложение":              true,
		"svc_app\nother_user_123": true,
	} {
		_, errs := validateKafkaUserName(name, "name")
		if gotErr := len(errs) > 0; gotErr != expectErr {
			t.Errorf("validateKafkaUserName(%q): got errors %v, want error = %t", name, errs, expectErr)
		}
	}
}

// Capturing the process-wide provider logger requires a serial test.
func TestResourceKafkaUserCreate(t *testing.T) {
	var providerLogs bytes.Buffer
	originalLogOutput := log.Writer()
	log.SetOutput(&providerLogs)
	defer log.SetOutput(originalLogOutput)

	const password = "kafka-user-create-secret"
	sdkLogger := &recordingSDKLogger{}
	created := false

	conn := testPaaSClientWithDebugBodyLogging(sdkLogger, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaUserServiceID:
			return jsonResponse(request, testKafkaUserServiceResponse("kafka")), nil
		case request.Method == http.MethodPost && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users":
			var body struct {
				User struct {
					Name       string                 `json:"name"`
					Parameters map[string]interface{} `json:"parameters"`
				} `json:"user"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.User.Name != "svc_app" || body.User.Parameters["password"] != password || len(body.User.Parameters) != 1 {
				t.Errorf("unexpected CreateUser request: %#v", body)
			}
			created = true
			return jsonResponse(request, `{"user":{"id":"`+testKafkaUserID+`","name":"svc_app"}}`), nil
		case request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users":
			return jsonResponse(request, `{"users":[{"id":"`+testKafkaUserID+`","name":"svc_app"}]}`), nil
		case request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users/"+testKafkaUserID:
			return jsonResponse(request, testKafkaUserResponse(password)), nil
		default:
			t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
			return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
		}
	}))

	data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig(password))
	data.MarkNewResource()

	if diags := resourceKafkaUserCreate(context.Background(), data, testPaaSClientMeta(conn)); diags.HasError() {
		t.Fatalf("creating user: %#v", diags)
	}
	if !created {
		t.Fatal("CreateUser was not called")
	}
	if want := testKafkaUserServiceID + "/" + testKafkaUserID; data.Id() != want {
		t.Fatalf("ID = %q, want %q", data.Id(), want)
	}
	if data.Get("user_id") != testKafkaUserID || data.Get("password") != password {
		t.Fatalf("user attributes were not read: user_id=%v", data.Get("user_id"))
	}
	if strings.Contains(providerLogs.String(), password) || strings.Contains(sdkLogger.String(), password) {
		t.Fatal("user password was written to provider or SDK HTTP debug logs")
	}
}

func TestResourceKafkaUserCreateRejectsOtherServiceTypes(t *testing.T) {
	t.Parallel()

	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaUserServiceID {
			return jsonResponse(request, testKafkaUserServiceResponse("pgsql")), nil
		}
		t.Errorf("no user requests must be sent for a non-Kafka service: %s %s", request.Method, request.URL.Path)
		return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
	}))

	data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig("kafka-test-secret"))
	data.MarkNewResource()

	diags := resourceKafkaUserCreate(context.Background(), data, testPaaSClientMeta(conn))
	if !diags.HasError() || !strings.Contains(diags[0].Summary, `supports only "kafka" services`) {
		t.Fatalf("expected service type error, got %#v", diags)
	}
}

func TestResourceKafkaUserCreateRetriesWhenServiceIsBusy(t *testing.T) {
	t.Parallel()

	attempts := 0
	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaUserServiceID:
			return jsonResponse(request, testKafkaUserServiceResponse("kafka")), nil
		case request.Method == http.MethodPost && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users":
			attempts++
			if attempts == 1 {
				return testPaaSErrorResponse(request, http.StatusBadRequest, OperationNotAllowedCode,
					"Operation is not allowed: another task is in progress"), nil
			}
			return jsonResponse(request, `{"user":{"id":"`+testKafkaUserID+`","name":"svc_app"}}`), nil
		case request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users":
			return jsonResponse(request, `{"users":[{"id":"`+testKafkaUserID+`","name":"svc_app"}]}`), nil
		case request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users/"+testKafkaUserID:
			return jsonResponse(request, testKafkaUserResponse("kafka-test-secret")), nil
		default:
			t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
			return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
		}
	}))

	data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig("kafka-test-secret"))
	data.MarkNewResource()

	if diags := resourceKafkaUserCreate(context.Background(), data, testPaaSClientMeta(conn)); diags.HasError() {
		t.Fatalf("creating user: %#v", diags)
	}
	if attempts != 2 {
		t.Fatalf("CreateUser attempts = %d, want 2", attempts)
	}
}

// The cloud does not change passwords of Kafka users, so a new password replaces the user.
func TestResourceKafkaUserPasswordChangeRequiresReplacement(t *testing.T) {
	t.Parallel()

	resource := ResourceKafkaUser()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaUserConfig("kafka-old-secret"))
	initial.SetId(testKafkaUserServiceID + "/" + testKafkaUserID)

	diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(testKafkaUserConfig("kafka-new-secret")), nil)
	if err != nil || diff == nil || !diff.RequiresNew() {
		t.Fatalf("changing the password must replace the user: %v", err)
	}
}

func TestResourceKafkaUserNameChangeRequiresReplacement(t *testing.T) {
	t.Parallel()

	resource := ResourceKafkaUser()
	initial := schema.TestResourceDataRaw(t, resource.Schema, testKafkaUserConfig("kafka-test-secret"))
	initial.SetId(testKafkaUserServiceID + "/" + testKafkaUserID)

	config := testKafkaUserConfig("kafka-test-secret")
	config["name"] = "svc_other"
	diff, err := resource.Diff(context.Background(), initial.State(), terraform.NewResourceConfigRaw(config), nil)
	if err != nil || diff == nil || !diff.RequiresNew() {
		t.Fatalf("renaming the user must replace it: %v", err)
	}
}

func TestResourceKafkaUserReadRemovesMissingUser(t *testing.T) {
	t.Parallel()

	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodGet && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users" {
			return jsonResponse(request, `{"users":[{"id":"paas-user-other","name":"other"}]}`), nil
		}
		t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
		return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
	}))

	data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig("kafka-test-secret"))
	data.SetId(testKafkaUserServiceID + "/" + testKafkaUserID)

	if diags := resourceKafkaUserRead(context.Background(), data, testPaaSClientMeta(conn)); diags.HasError() {
		t.Fatalf("reading user: %#v", diags)
	}
	if data.Id() != "" {
		t.Fatalf("a user missing in the service must be removed from state, ID = %q", data.Id())
	}
}

func TestResourceKafkaUserDeleteIgnoresMissingUser(t *testing.T) {
	t.Parallel()

	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodDelete && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users/"+testKafkaUserID {
			return testPaaSErrorResponse(request, http.StatusNotFound, ResourceDoesNotExistCode, "user not found"), nil
		}
		t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
		return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
	}))

	data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig("kafka-test-secret"))
	data.SetId(testKafkaUserServiceID + "/" + testKafkaUserID)

	if diags := resourceKafkaUserDelete(context.Background(), data, testPaaSClientMeta(conn)); diags.HasError() {
		t.Fatalf("deleting a missing user must succeed: %#v", diags)
	}
}

// The cloud rejects deleting the super user with OperationNotAllowed, the same code as for a busy
// service. The error must be returned at once instead of being retried until the timeout.
func TestResourceKafkaUserDeleteSuperUserIsNotRetried(t *testing.T) {
	t.Parallel()

	attempts := 0
	conn := testPaaSClientWithDebugBodyLogging(&recordingSDKLogger{}, roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodDelete && request.URL.Path == "/services/"+testKafkaUserServiceID+"/users/"+testKafkaUserID {
			attempts++
			if attempts > 1 {
				t.Error("deleting the super user must not be retried")
				return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected retry"), nil
			}
			return testPaaSErrorResponse(request, http.StatusBadRequest, OperationNotAllowedCode,
				"Operation is not allowed: choose another Kafka ACL administrator before deleting svc_app"), nil
		}
		t.Errorf("unexpected PaaS request: %s %s", request.Method, request.URL.Path)
		return testPaaSErrorResponse(request, http.StatusBadRequest, "UnexpectedRequest", "unexpected request"), nil
	}))

	data := schema.TestResourceDataRaw(t, ResourceKafkaUser().Schema, testKafkaUserConfig("kafka-test-secret"))
	data.SetId(testKafkaUserServiceID + "/" + testKafkaUserID)

	diags := resourceKafkaUserDelete(context.Background(), data, testPaaSClientMeta(conn))
	if !diags.HasError() || !strings.Contains(diags[0].Summary, "ACL administrator") {
		t.Fatalf("expected super user deletion error, got %#v", diags)
	}
	if attempts != 1 {
		t.Fatalf("DeleteUser attempts = %d, want 1", attempts)
	}
}

func testKafkaUserConfig(password string) map[string]interface{} {
	return map[string]interface{}{
		"service_id": testKafkaUserServiceID,
		"name":       "svc_app",
		"password":   password,
	}
}

func testKafkaUserServiceResponse(serviceType string) string {
	return `{"service":{"id":"` + testKafkaUserServiceID + `","serviceType":"` + serviceType + `","status":"READY"}}`
}

func testKafkaUserResponse(password string) string {
	return `{"user":{"id":"` + testKafkaUserID + `","name":"svc_app","parameters":{"password":"` + password + `"}}}`
}
