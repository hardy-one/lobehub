package app

import (
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestAPIKeyScopeCatalogAndNormalization(t *testing.T) {
	for _, scope := range []string{
		"*", "agent:read", "agent:write", "agent:credential:write", "agent:transfer",
		"eval:read", "eval:write", "chat:read", "chat:write",
		"model:invoke", "model:read", "model:write", "file:read", "file:write",
		"knowledge:read", "knowledge:write", "generation:read", "generation:write",
		"project:read", "project:write", "widget:read", "widget:write", "widget:publish",
		"dashboard:read", "dashboard:write", "artifact:publish",
		"document:read", "document:write", "mcp:read", "mcp:write", "tool:invoke",
		"oauth_app:read", "oauth_app:write", "trash:read", "trash:write",
		"share:read", "share:write", "usage:read", "workspace:read", "workspace:write",
		"user:read", "user:write", "run:read", "run:write",
		"device:read", "device:operate", "bot:read", "bot:write",
	} {
		if !IsValidAPIKeyScope(scope) {
			t.Fatalf("catalog scope missing: %q", scope)
		}
	}
	for _, scope := range []string{"", "billing:read", "api_key:create", "acceptance:write", "device:exec"} {
		if IsValidAPIKeyScope(scope) {
			t.Fatalf("non-issuable scope accepted: %q", scope)
		}
	}
	if !IsExplicitAPIKeyScope("device:operate") || IsExplicitAPIKeyScope("file:read") {
		t.Fatal("explicit scope catalog mismatch")
	}

	if got, err := NormalizeAPIKeyScopes(nil); err != nil || got != nil {
		t.Fatalf("empty scopes = %v, %v", got, err)
	}
	if _, err := NormalizeAPIKeyScopes([]string{"unknown:scope"}); err == nil {
		t.Fatal("expected unknown scope rejection")
	}
	got, err := NormalizeAPIKeyScopes([]string{"chat:read", "device:operate"})
	if err != nil || len(got) != 2 || got[0] != "chat:read" || got[1] != "device:operate" {
		t.Fatalf("restricted scopes normalized = %v, %v", got, err)
	}
	got, err = NormalizeAPIKeyScopes([]string{"*", "chat:read", "device:operate"})
	if err != nil || len(got) != 2 || got[0] != "*" || got[1] != "device:operate" {
		t.Fatalf("full access normalization = %v, %v", got, err)
	}
	if !IsFullAccessAPIKeyScopes(nil) || !IsFullAccessAPIKeyScopes([]string{"*"}) {
		t.Fatal("nil and ['*'] must be full access")
	}
	if IsFullAccessAPIKeyScopes([]string{}) || IsFullAccessAPIKeyScopes([]string{"file:read"}) {
		t.Fatal("empty/restricted scopes must not be full access")
	}
}

func TestAPIKeyActorAuthorizationAndIssuerRestriction(t *testing.T) {
	if err := (&APIKeyService{}).authorizeActor(APIKeyActor{}); err == nil {
		t.Fatal("empty actor must be unauthenticated")
	}
	session := APIKeyActor{UserID: "u1", PrincipalType: kernel.PrincipalBrowserSession}
	if err := (&APIKeyService{}).authorizeActor(session); err != nil {
		t.Fatalf("session actor rejected: %v", err)
	}
	restricted := APIKeyActor{
		UserID: "u1", PrincipalType: kernel.PrincipalAPIKey, APIKeyScopes: []string{"file:read"},
	}
	if err := (&APIKeyService{}).authorizeActor(restricted); err == nil {
		t.Fatal("restricted API key actor must be forbidden")
	} else if kind, _ := ErrorKindOf(err); kind != ErrorKindForbidden {
		t.Fatalf("kind = %q", kind)
	}
	full := APIKeyActor{UserID: "u1", PrincipalType: kernel.PrincipalAPIKey}
	if err := (&APIKeyService{}).authorizeActor(full); err != nil {
		t.Fatalf("full-access API key actor rejected: %v", err)
	}
	if err := checkExplicitScopesBeyondIssuer(full, []string{"*", "device:operate"}); err == nil {
		t.Fatal("full-access API key must not grant device:operate it does not hold")
	} else if kind, _ := ErrorKindOf(err); kind != ErrorKindForbidden {
		t.Fatalf("kind = %q", kind)
	}
	holder := APIKeyActor{
		UserID: "u1", PrincipalType: kernel.PrincipalAPIKey, APIKeyScopes: []string{"*", "device:operate"},
	}
	if err := checkExplicitScopesBeyondIssuer(holder, []string{"*", "device:operate"}); err != nil {
		t.Fatalf("explicit scope holder rejected: %v", err)
	}
	if err := checkExplicitScopesBeyondIssuer(session, []string{"device:operate"}); err != nil {
		t.Fatalf("session caller may grant explicit scopes: %v", err)
	}
}

func TestInboxAgentConfig(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{`{"heterogeneousProvider":{"type":"openclaw","delivery":"inbox"}}`, true},
		{`{"heterogeneousProvider":{"type":"hermes","delivery":"inbox"}}`, true},
		{`{"heterogeneousProvider":{"type":"external","delivery":"inbox"}}`, true},
		{`{"heterogeneousProvider":{"type":"openclaw","delivery":"webhook"}}`, false},
		{`{"heterogeneousProvider":{"type":"claude-code","delivery":"inbox"}}`, false},
		{`{}`, false},
		{`not-json`, false},
		{``, false},
	}
	for _, tc := range cases {
		if got := isInboxAgentConfig([]byte(tc.raw)); got != tc.want {
			t.Fatalf("isInboxAgentConfig(%s) = %v, want %v", tc.raw, got, tc.want)
		}
	}
	// guard against accidental error-sentinel regression
	if !errors.Is(badRequest("x"), badRequest("y")) && badRequest("x").Kind() != ErrorKindBadRequest {
		t.Fatal("badRequest kind mismatch")
	}
}
