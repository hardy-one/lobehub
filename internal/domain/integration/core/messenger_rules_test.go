package core

import (
	"strings"
	"testing"
)

func TestBotAndMessengerValidationRules(t *testing.T) {
	if err := ValidateAgentBotProviderFields("agt_1", "discord", "app-1"); err != nil {
		t.Fatalf("valid agent provider rejected: %v", err)
	}
	for _, tc := range []struct {
		name, agent, platform, app string
	}{
		{"missing agent", "", "discord", "app"},
		{"long platform", "agt_1", strings.Repeat("p", MaxPlatformLength+1), "app"},
		{"long app", "agt_1", "discord", strings.Repeat("a", MaxApplicationIDLength+1)},
	} {
		if err := ValidateAgentBotProviderFields(tc.agent, tc.platform, tc.app); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
	}
	if err := ValidateSystemBotProviderFields("slack", strPtr("app"), strPtr("webhook")); err != nil {
		t.Fatalf("valid system provider rejected: %v", err)
	}
	if err := ValidateSystemBotProviderFields("slack", nil, strPtr(strings.Repeat("m", MaxConnectionModeLength+1))); err == nil {
		t.Fatal("oversized connection mode accepted")
	}
	if err := ValidateMessengerInstallationFields("slack", "team-1", "app-1", nil); err != nil {
		t.Fatalf("valid installation rejected: %v", err)
	}
	if err := ValidateMessengerInstallationFields("slack", "", "app-1", nil); err == nil {
		t.Fatal("empty installation tenant accepted")
	}
	if err := ValidateMessengerAccountLinkFields("telegram", "", "tg-user", nil); err != nil {
		t.Fatalf("global-bot link rejected: %v", err)
	}
	if err := ValidateMessengerAccountLinkFields("telegram", "", "tg-user", strPtr("app-1")); err != nil {
		t.Fatalf("link with application id rejected: %v", err)
	}
	if err := ValidateMessengerAccountLinkFields("telegram", strings.Repeat("t", MaxTenantIDLength+1), "tg-user", nil); err == nil {
		t.Fatal("oversized tenant accepted")
	}
	if err := ValidateInboxDeliverFields("agt_1", "mail", "source", "sender@example.com"); err != nil {
		t.Fatalf("valid inbox delivery rejected: %v", err)
	}
	for _, tc := range []struct {
		name, agent, sourceType, sourceID, sender string
	}{
		{"agent", "", "mail", "source", "sender"},
		{"source type", "agt_1", "", "source", "sender"},
		{"source id", "agt_1", "mail", "", "sender"},
		{"sender", "agt_1", "mail", "source", ""},
	} {
		if err := ValidateInboxDeliverFields(tc.agent, tc.sourceType, tc.sourceID, tc.sender); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
	}
}

func TestInboxListLimitDefaultsAndBounds(t *testing.T) {
	if limit, err := ValidateInboxListLimit(0); err != nil || limit != DefaultInboxListLimit {
		t.Fatalf("default limit = %d, %v", limit, err)
	}
	if limit, err := ValidateInboxListLimit(MaxInboxListLimit); err != nil || limit != MaxInboxListLimit {
		t.Fatalf("max limit = %d, %v", limit, err)
	}
	for _, bad := range []int{-1, MaxInboxListLimit + 1} {
		if _, err := ValidateInboxListLimit(bad); err == nil {
			t.Fatalf("limit %d accepted", bad)
		}
	}
}

func TestBotProviderAndMessengerAccessRules(t *testing.T) {
	if !CanManageAgentBotProvider("", "alice", "alice") ||
		CanManageAgentBotProvider("", "bob", "alice") {
		t.Fatal("personal provider management mismatch")
	}
	if !CanManageAgentBotProvider(WorkspaceRoleOwner, "owner", "alice") {
		t.Fatal("workspace owner must manage every provider")
	}
	if !CanManageAgentBotProvider(WorkspaceRoleMember, "alice", "alice") {
		t.Fatal("creator member must manage their provider")
	}
	if CanManageAgentBotProvider(WorkspaceRoleMember, "bob", "alice") ||
		CanManageAgentBotProvider(WorkspaceRoleAdmin, "admin", "alice") ||
		CanManageAgentBotProvider(WorkspaceRoleViewer, "alice", "alice") {
		t.Fatal("non-creator, admin or viewer managed a provider")
	}
	if !CanManageMessengerInstallation("alice", "alice") ||
		CanManageMessengerInstallation("bob", "alice") ||
		CanManageMessengerInstallation("", "") {
		t.Fatal("installation management mismatch")
	}
	personal := CanUseAgent("alice", nil, "alice", nil, "private")
	privateForeign := CanUseAgent("bob", nil, "alice", nil, "private")
	publicWorkspace := CanUseAgent("bob", strPtr("ws_1"), "alice", strPtr("ws_1"), "public")
	privateWorkspace := CanUseAgent("bob", strPtr("ws_1"), "alice", strPtr("ws_1"), "private")
	ownedPrivateWorkspace := CanUseAgent("alice", strPtr("ws_1"), "alice", strPtr("ws_1"), "private")
	otherWorkspace := CanUseAgent("bob", strPtr("ws_2"), "alice", strPtr("ws_1"), "public")
	if !personal || privateForeign || !publicWorkspace || privateWorkspace ||
		!ownedPrivateWorkspace || otherWorkspace {
		t.Fatal("agent usability matrix mismatch")
	}
}

func strPtr(value string) *string { return &value }
