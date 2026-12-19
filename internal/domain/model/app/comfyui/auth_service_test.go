package comfyui

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestAuthServiceNoneAndUnknownTypes(t *testing.T) {
	for _, authType := range []AuthType{"", AuthTypeNone, AuthType("unexpected")} {
		service, err := NewAuthService(AuthOptions{AuthType: authType})
		if err != nil {
			t.Fatalf("NewAuthService(%q) error = %v", authType, err)
		}
		if service.GetCredentials() != nil {
			t.Errorf("authType %q credentials = %#v, want nil", authType, service.GetCredentials())
		}
		if service.GetAuthHeaders() != nil {
			t.Errorf("authType %q headers = %#v, want nil", authType, service.GetAuthHeaders())
		}
		if got := service.MergeHeaders(map[string]string{"Accept": "application/json"}); got["Accept"] != "application/json" || len(got) != 1 {
			t.Errorf("authType %q MergeHeaders = %#v", authType, got)
		}
	}
}

func TestAuthServiceBasic(t *testing.T) {
	service, err := NewAuthService(AuthOptions{
		AuthType: AuthTypeBasic,
		Username: "testuser",
		Password: "testpass",
	})
	if err != nil {
		t.Fatalf("NewAuthService error = %v", err)
	}
	credentials := service.GetCredentials()
	if credentials == nil || credentials.Type != CredentialTypeBasic {
		t.Fatalf("credentials = %#v, want basic", credentials)
	}
	if credentials.Username != "testuser" || credentials.Password != "testpass" {
		t.Errorf("credentials = %#v, want testuser/testpass", credentials)
	}
	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("testuser:testpass"))
	if BasicAuthHeader("testuser", "testpass") != expectedAuth {
		t.Errorf("BasicAuthHeader = %q, want %q", BasicAuthHeader("testuser", "testpass"), expectedAuth)
	}
	headers := service.GetAuthHeaders()
	if headers["Authorization"] != expectedAuth {
		t.Errorf("Authorization = %q, want %q", headers["Authorization"], expectedAuth)
	}

	merged := service.MergeHeaders(map[string]string{
		"content-type":  "application/json",
		"authorization": "Bearer attacker",
	})
	if len(merged) != 2 {
		t.Fatalf("merged headers = %#v, want 2 entries", merged)
	}
	if merged["Authorization"] != expectedAuth {
		t.Errorf("merged Authorization = %q, want configured auth", merged["Authorization"])
	}
	if merged["content-type"] != "application/json" {
		t.Errorf("merged content-type = %q", merged["content-type"])
	}

	httpHeaders := http.Header{}
	httpHeaders.Set("authorization", "Bearer attacker")
	httpHeaders.Set("X-Trace", "1")
	service.ApplyToHTTPHeader(httpHeaders)
	if httpHeaders.Get("Authorization") != expectedAuth {
		t.Errorf("ApplyToHTTPHeader Authorization = %q", httpHeaders.Get("Authorization"))
	}
	if httpHeaders.Get("X-Trace") != "1" {
		t.Errorf("ApplyToHTTPHeader removed unrelated header")
	}
}

func TestAuthServiceBearer(t *testing.T) {
	service, err := NewAuthService(AuthOptions{
		AuthType: AuthTypeBearer,
		APIKey:   "test-api-key",
	})
	if err != nil {
		t.Fatalf("NewAuthService error = %v", err)
	}
	credentials := service.GetCredentials()
	if credentials == nil || credentials.Type != CredentialTypeBearerToken || credentials.Token != "test-api-key" {
		t.Fatalf("credentials = %#v", credentials)
	}
	if got := service.GetAuthHeaders()["Authorization"]; got != "Bearer test-api-key" {
		t.Errorf("Authorization = %q", got)
	}
}

func TestAuthServiceCustomCopiesHeaders(t *testing.T) {
	source := map[string]string{"X-API-Key": "custom-key", "X-Client": "test"}
	service, err := NewAuthService(AuthOptions{
		AuthType:      AuthTypeCustom,
		CustomHeaders: source,
	})
	if err != nil {
		t.Fatalf("NewAuthService error = %v", err)
	}
	source["X-API-Key"] = "mutated"

	credentials := service.GetCredentials()
	if credentials.Type != CredentialTypeCustom || credentials.Headers["X-API-Key"] != "custom-key" {
		t.Fatalf("credentials = %#v", credentials)
	}
	headers := service.GetAuthHeaders()
	if headers["X-API-Key"] != "custom-key" || headers["X-Client"] != "test" {
		t.Errorf("headers = %#v", headers)
	}
	headers["X-API-Key"] = "caller-mutated"
	if got := service.GetAuthHeaders()["X-API-Key"]; got != "custom-key" {
		t.Errorf("internal headers mutated: %q", got)
	}
}

func TestAuthServiceValidationErrors(t *testing.T) {
	tests := []struct {
		name       string
		options    AuthOptions
		wantReason string
	}{
		{
			name:       "basic missing username",
			options:    AuthOptions{AuthType: AuthTypeBasic, Password: "s3cr3t-password"},
			wantReason: ServicesReasonInvalidArgs,
		},
		{
			name:       "basic missing password",
			options:    AuthOptions{AuthType: AuthTypeBasic, Username: "user"},
			wantReason: ServicesReasonInvalidArgs,
		},
		{
			name:       "bearer missing api key",
			options:    AuthOptions{AuthType: AuthTypeBearer},
			wantReason: ServicesReasonInvalidAuth,
		},
		{
			name:       "custom missing headers",
			options:    AuthOptions{AuthType: AuthTypeCustom},
			wantReason: ServicesReasonInvalidArgs,
		},
		{
			name:       "custom empty headers",
			options:    AuthOptions{AuthType: AuthTypeCustom, CustomHeaders: map[string]string{}},
			wantReason: ServicesReasonInvalidArgs,
		},
		{
			name: "custom header injection",
			options: AuthOptions{
				AuthType:      AuthTypeCustom,
				CustomHeaders: map[string]string{"X-Key": "value\r\nInjected: 1"},
			},
			wantReason: ServicesReasonInvalidArgs,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewAuthService(test.options)
			if err == nil {
				t.Fatal("expected error")
			}
			servicesErr, ok := AsServicesError(err)
			if !ok {
				t.Fatalf("error = %T %v, want *ServicesError", err, err)
			}
			if servicesErr.Reason != test.wantReason {
				t.Errorf("reason = %q, want %q", servicesErr.Reason, test.wantReason)
			}
			if strings.Contains(err.Error(), "s3cr3t-password") {
				t.Errorf("error leaked password: %v", err)
			}
		})
	}
}

func TestAuthServiceRedactsSecrets(t *testing.T) {
	service, err := NewAuthService(AuthOptions{
		AuthType: AuthTypeBearer,
		APIKey:   "sk-super-secret-token",
	})
	if err != nil {
		t.Fatalf("NewAuthService error = %v", err)
	}
	redacted := service.RedactText("Authorization: Bearer sk-super-secret-token")
	if strings.Contains(redacted, "sk-super-secret-token") {
		t.Errorf("RedactText leaked secret: %q", redacted)
	}
	if !strings.Contains(redacted, "[REDACTED]") {
		t.Errorf("RedactText = %q, want [REDACTED]", redacted)
	}
	rendered := fmt.Sprintf("%s %#v %s %#v", service, service, service.GetCredentials(), service.GetCredentials())
	if strings.Contains(rendered, "sk-super-secret-token") {
		t.Errorf("String/GoString leaked secret: %q", rendered)
	}
}

func TestAuthServiceBasicErrorDoesNotLeakPassword(t *testing.T) {
	_, err := NewAuthService(AuthOptions{
		AuthType: AuthTypeBasic,
		Password: "hidden-password-value",
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
	if strings.Contains(err.Error(), "hidden-password-value") {
		t.Fatalf("error leaked password: %v", err)
	}
	var servicesErr *ServicesError
	if !errors.As(err, &servicesErr) {
		t.Fatalf("error = %T, want *ServicesError", err)
	}
}
