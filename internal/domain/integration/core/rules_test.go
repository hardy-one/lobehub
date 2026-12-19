package core

import (
	"errors"
	"strings"
	"testing"
)

func TestDeviceValidation(t *testing.T) {
	t.Run("device id", func(t *testing.T) {
		if err := ValidateDeviceID("dev-1"); err != nil {
			t.Fatalf("valid id rejected: %v", err)
		}
		for _, bad := range []string{"", "   ", strings.Repeat("x", MaxDeviceIDLength+1)} {
			if err := ValidateDeviceID(bad); err == nil {
				t.Fatalf("expected %q to be rejected", bad)
			}
		}
	})
	t.Run("identity source", func(t *testing.T) {
		for _, ok := range []string{DeviceIdentitySourceMachineID, DeviceIdentitySourceFallback} {
			if err := ValidateClientIdentitySource(ok); err != nil {
				t.Fatalf("%s rejected: %v", ok, err)
			}
		}
		for _, bad := range []string{"", ManagedCloudDeviceIdentitySource, "other"} {
			if err := ValidateClientIdentitySource(bad); err == nil {
				t.Fatalf("expected %q to be rejected", bad)
			}
		}
	})
	t.Run("metadata limits", func(t *testing.T) {
		ok := map[string]string{}
		for i := 0; i < MaxDeviceMetadataKeys; i++ {
			ok[string(rune('a'+i))] = "value"
		}
		if err := ValidateDeviceMetadata(ok); err != nil {
			t.Fatalf("valid metadata rejected: %v", err)
		}
		ok["extra"] = "value"
		if err := ValidateDeviceMetadata(ok); err == nil {
			t.Fatal("expected too many keys rejected")
		}
		if err := ValidateDeviceMetadata(map[string]string{strings.Repeat("k", 65): "v"}); err == nil {
			t.Fatal("expected long key rejected")
		}
		if err := ValidateDeviceMetadata(map[string]string{"k": strings.Repeat("v", 201)}); err == nil {
			t.Fatal("expected long value rejected")
		}
	})
	t.Run("working dirs", func(t *testing.T) {
		if err := ValidateWorkingDirs([]any{map[string]any{"path": "/work"}}); err != nil {
			t.Fatalf("valid working dirs rejected: %v", err)
		}
		for _, bad := range []any{
			"not-an-array",
			[]any{"not-an-object"},
			[]any{map[string]any{"path": ""}},
		} {
			if err := ValidateWorkingDirs(bad); err == nil {
				t.Fatalf("expected %#v to be rejected", bad)
			}
		}
	})
}

func TestWorkspaceDeviceRules(t *testing.T) {
	cases := []struct {
		name       string
		role       string
		actor      string
		enroller   string
		visibility string
		edit       bool
		operate    bool
	}{
		{"owner edits any", "owner", "owner1", "member1", "private", true, true},
		{"enroller edits own", "member", "alice", "alice", "private", true, true},
		{"other member public edit denied but operate allowed", "member", "bob", "alice", "public", false, true},
		{"other member private denied", "member", "bob", "alice", "private", false, false},
		{"admin edits public", "admin", "carol", "alice", "public", true, true},
		{"admin cannot edit private", "admin", "carol", "alice", "private", false, false},
		{"viewer cannot operate public", "viewer", "dave", "alice", "public", false, false},
		{"viewer own enrollment operates", "viewer", "alice", "alice", "private", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanEditWorkspaceDevice(tc.role, tc.actor, tc.enroller, tc.visibility); got != tc.edit {
				t.Fatalf("CanEditWorkspaceDevice = %v, want %v", got, tc.edit)
			}
			if got := CanOperateWorkspaceDevice(tc.role, tc.actor, tc.enroller, tc.visibility); got != tc.operate {
				t.Fatalf("CanOperateWorkspaceDevice = %v, want %v", got, tc.operate)
			}
		})
	}
	if !CanWriteWorkspace(WorkspaceRoleMember) || CanWriteWorkspace(WorkspaceRoleViewer) || CanWriteWorkspace("") {
		t.Fatal("CanWriteWorkspace matrix mismatch")
	}
	if CanGrantExecTo(WorkspaceRoleViewer) || !CanGrantExecTo(WorkspaceRoleMember) {
		t.Fatal("CanGrantExecTo matrix mismatch")
	}
}

func TestConnectorRules(t *testing.T) {
	if err := ValidateConnectorMCPURL("https://mcp.example.com/sse"); err != nil {
		t.Fatalf("valid URL rejected: %v", err)
	}
	for _, bad := range []string{"", "ftp://example.com", "https://", "not a url"} {
		if err := ValidateConnectorMCPURL(bad); err == nil {
			t.Fatalf("expected URL %q rejected", bad)
		}
	}
	sanitized := SanitizeConnectorOIDCConfig(map[string]any{
		"clientId":     "cid",
		"clientSecret": "shh",
		"issuer":       "https://issuer",
	})
	if _, ok := sanitized["clientSecret"]; ok {
		t.Fatal("clientSecret leaked through sanitize")
	}
	if sanitized["clientId"] != "cid" {
		t.Fatal("non-secret field dropped")
	}

	if !CanMaintainConnector("member", "bob", "alice", ConnectorVisibilityPublic) {
		t.Fatal("default all_members policy should let member co-maintain a shared connector")
	}
	if CanMaintainConnector("viewer", "dave", "alice", ConnectorVisibilityPublic) {
		t.Fatal("viewer must not maintain shared connector")
	}
	if CanMaintainConnector("admin", "carol", "alice", ConnectorVisibilityPrivate) {
		t.Fatal("admin must not maintain another member's private connector")
	}
	if !CanMaintainConnector("owner", "owner1", "alice", ConnectorVisibilityPrivate) {
		t.Fatal("owner must maintain any connector")
	}
	if !CanManageConnectorCredentials("owner", "owner1", "alice") ||
		!CanManageConnectorCredentials("member", "alice", "alice") ||
		CanManageConnectorCredentials("admin", "carol", "alice") {
		t.Fatal("credentials policy mismatch")
	}
	if CanChangeConnectorVisibility("member", "bob", "alice", ConnectorVisibilityPrivate) {
		t.Fatal("non-creator must not change visibility")
	}
	if !CanChangeConnectorVisibility("member", "alice", "alice", ConnectorVisibilityPublic) {
		t.Fatal("creator member must be able to publish")
	}
}

func TestWebhookRules(t *testing.T) {
	if got := DefaultWebhookStatus(WebhookKindGeneric); got != WebhookStatusActive {
		t.Fatalf("generic default = %q", got)
	}
	if got := DefaultWebhookStatus(WebhookKindMCPEvents); got != WebhookStatusPending {
		t.Fatalf("mcp_events default = %q", got)
	}
	if IsVisibleWebhookStatus(WebhookStatusPending) || IsVisibleWebhookStatus(WebhookStatusDeleting) {
		t.Fatal("pending/deleting must be hidden by default")
	}
	for _, visible := range []string{WebhookStatusActive, WebhookStatusError, WebhookStatusTerminated, WebhookStatusPaused} {
		if !IsVisibleWebhookStatus(visible) {
			t.Fatalf("%s should be visible", visible)
		}
	}
	if !CanManageInboundWebhook("admin", "carol", "alice") || !CanManageInboundWebhook("member", "alice", "alice") {
		t.Fatal("manage policy mismatch")
	}
	if CanManageInboundWebhook("member", "bob", "alice") {
		t.Fatal("non-creator member must not manage webhook")
	}
	if !CanConfigureInboundWebhook("alice", "alice") || CanConfigureInboundWebhook("owner1", "alice") {
		t.Fatal("configure policy must be creator-only")
	}
	if err := ValidateWebhookSecret(strings.Repeat("a", MaxWebhookSecretLength+1)); err == nil {
		t.Fatal("oversized secret accepted")
	}
	var verr *ValidationError
	if err := ValidateDeviceID(""); !errors.As(err, &verr) {
		t.Fatalf("expected ValidationError, got %T", err)
	}
}
