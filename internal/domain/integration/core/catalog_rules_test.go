package core

import (
	"strings"
	"testing"
)

func TestPluginCatalogRules(t *testing.T) {
	if err := ValidatePluginIdentifier("subject"); err != nil {
		t.Fatalf("valid identifier rejected: %v", err)
	}
	if err := ValidatePluginIdentifier("  "); err == nil {
		t.Fatal("blank identifier accepted")
	}
	for _, value := range []string{PluginTypePlugin, PluginTypeCustomPlugin} {
		if err := ValidatePluginType(value); err != nil {
			t.Fatalf("valid type %q rejected: %v", value, err)
		}
	}
	if err := ValidatePluginType("mcp"); err == nil {
		t.Fatal("invalid plugin type accepted")
	}
	if err := ValidateOptionalPluginSource(nil); err != nil {
		t.Fatalf("nil source rejected: %v", err)
	}
	if err := ValidateOptionalPluginSource(strPtr(strings.Repeat("a", MaxPluginSourceLength))); err != nil {
		t.Fatalf("max source rejected: %v", err)
	}
	if err := ValidateOptionalPluginSource(strPtr(strings.Repeat("a", MaxPluginSourceLength+1))); err == nil {
		t.Fatal("overlong source accepted")
	}

	limit, offset, err := ValidateListPagination(0, 0)
	if err != nil || limit != DefaultCatalogListLimit || offset != 0 {
		t.Fatalf("default pagination = %d/%d, %v", limit, offset, err)
	}
	limit, offset, err = ValidateListPagination(MaxCatalogListLimit, 5)
	if err != nil || limit != MaxCatalogListLimit || offset != 5 {
		t.Fatalf("max pagination = %d/%d, %v", limit, offset, err)
	}
	for _, pair := range [][2]int{{-1, 0}, {MaxCatalogListLimit + 1, 0}, {1, -1}} {
		if _, _, err := ValidateListPagination(pair[0], pair[1]); err == nil {
			t.Fatalf("invalid pagination %v accepted", pair)
		}
	}

	if !PluginEnabled(nil) || !PluginEnabled(map[string]any{}) ||
		!PluginEnabled(map[string]any{"enabled": "yes"}) ||
		!PluginEnabled(map[string]any{"enabled": true}) ||
		PluginEnabled(map[string]any{"enabled": false}) {
		t.Fatal("PluginEnabled did not match settings.enabled semantics")
	}
	settings := SetPluginEnabled(map[string]any{"mode": "auto", "enabled": true}, false)
	if settings["enabled"] != false || settings["mode"] != "auto" {
		t.Fatalf("SetPluginEnabled = %#v", settings)
	}

	merged := MergeServerComposioParams(
		map[string]any{"keep": "client", "composio": map[string]any{"redirectUrl": "evil"}},
		map[string]any{"composio": map[string]any{"redirectUrl": "stored", "linkedByUserId": "alice"}},
	)
	composio, _ := merged["composio"].(map[string]any)
	if merged["keep"] != "client" || composio["redirectUrl"] != "stored" ||
		composio["linkedByUserId"] != "alice" {
		t.Fatalf("MergeServerComposioParams = %#v", merged)
	}
	preservedOnly := MergeServerComposioParams(nil, map[string]any{
		"composio": map[string]any{"redirectUrl": "stored"},
	})
	if preservedOnly["composio"] == nil {
		t.Fatalf("nil client params dropped stored composio: %#v", preservedOnly)
	}
	if cleared := MergeServerComposioParams(nil, map[string]any{"other": "x"}); cleared != nil {
		t.Fatalf("cleared params = %#v, want nil", cleared)
	}
	droppedClient := MergeServerComposioParams(map[string]any{
		"composio": map[string]any{"redirectUrl": "client"},
	}, nil)
	if _, exists := droppedClient["composio"]; exists {
		t.Fatalf("client composio block accepted: %#v", droppedClient)
	}

	params := map[string]any{
		"keep": "yes",
		"composio": map[string]any{
			"linkedByUserId":     "alice",
			"redirectUrl":        "https://connect.example/redirect",
			"connectedAccountId": "acct",
		},
	}
	own := SanitizePluginCustomParams(params, "alice", "ws_one")
	ownComposio := own["composio"].(map[string]any)
	if ownComposio["redirectUrl"] == nil {
		t.Fatalf("own redirect stripped: %#v", own)
	}
	foreign := SanitizePluginCustomParams(params, "bob", "ws_one")
	foreignComposio := foreign["composio"].(map[string]any)
	if _, exists := foreignComposio["redirectUrl"]; exists {
		t.Fatalf("foreign redirect leaked: %#v", foreign)
	}
	if foreignComposio["linkedByUserId"] != "alice" || foreignComposio["connectedAccountId"] != "acct" ||
		foreign["keep"] != "yes" {
		t.Fatalf("foreign sanitize removed non-secret fields: %#v", foreign)
	}
	if sanitized := SanitizePluginCustomParams(params, "bob", ""); sanitized["composio"].(map[string]any)["redirectUrl"] == nil {
		t.Fatal("personal scope sanitized composio params")
	}
	if original := params["composio"].(map[string]any)["redirectUrl"]; original != "https://connect.example/redirect" {
		t.Fatal("SanitizePluginCustomParams mutated input")
	}

	if !CanManageInstalledPlugin("", "alice", "alice") ||
		CanManageInstalledPlugin("", "bob", "alice") {
		t.Fatal("personal installed plugin manageability wrong")
	}
	if !CanManageInstalledPlugin(WorkspaceRoleOwner, "owner", "alice") ||
		CanManageInstalledPlugin(WorkspaceRoleMember, "bob", "alice") ||
		CanManageInstalledPlugin(WorkspaceRoleAdmin, "admin", "alice") ||
		!CanManageInstalledPlugin(WorkspaceRoleMember, "alice", "alice") {
		t.Fatal("workspace installed plugin manageability wrong")
	}
}

func TestSkillCatalogRules(t *testing.T) {
	for _, name := range []string{"review", "bom-v2", "a1-b2"} {
		if err := ValidateAgentSkillName(name); err != nil {
			t.Fatalf("valid agent skill name %q rejected: %v", name, err)
		}
	}
	for _, name := range []string{"", "Upper", "bad--name", "-leading", "trailing-", "with space",
		strings.Repeat("a", MaxAgentSkillNameLength+1)} {
		if err := ValidateAgentSkillName(name); err == nil {
			t.Fatalf("invalid agent skill name %q accepted", name)
		}
	}
	if err := ValidateAgentSkillName(strings.Repeat("a", MaxAgentSkillNameLength)); err != nil {
		t.Fatalf("max length agent skill name rejected: %v", err)
	}
	if err := ValidateLibrarySkillName(" Review PR "); err != nil {
		t.Fatalf("library skill name rejected: %v", err)
	}
	if err := ValidateLibrarySkillName(" "); err == nil {
		t.Fatal("blank library skill name accepted")
	}
	if err := ValidateSkillDescription("description"); err != nil {
		t.Fatalf("description rejected: %v", err)
	}
	if err := ValidateSkillDescription(" "); err == nil {
		t.Fatal("blank description accepted")
	}
	if err := ValidateSkillIdentifier("user.review"); err != nil {
		t.Fatalf("identifier rejected: %v", err)
	}
	if err := ValidateSkillIdentifier(" "); err == nil {
		t.Fatal("blank identifier accepted")
	}
	for _, source := range []string{SkillSourceBuiltin, SkillSourceMarket, SkillSourceUser} {
		if err := ValidateSkillSource(source); err != nil {
			t.Fatalf("source %q rejected: %v", source, err)
		}
	}
	if err := ValidateSkillSource("remote"); err == nil {
		t.Fatal("invalid source accepted")
	}
	for _, visibility := range []string{SkillVisibilityPrivate, SkillVisibilityPublic} {
		if err := ValidateSkillVisibility(visibility); err != nil {
			t.Fatalf("visibility %q rejected: %v", visibility, err)
		}
	}
	if err := ValidateSkillVisibility("owner"); err == nil {
		t.Fatal("invalid visibility accepted")
	}
	for _, policy := range []string{SkillVersionPolicyLatest, SkillVersionPolicyPinned} {
		if err := ValidateSkillVersionPolicy(policy); err != nil {
			t.Fatalf("policy %q rejected: %v", policy, err)
		}
	}
	if err := ValidateSkillVersionPolicy("follow"); err == nil {
		t.Fatal("invalid version policy accepted")
	}
	if !CanManageSkillRow("", "alice", "alice") || CanManageSkillRow("", "bob", "alice") {
		t.Fatal("personal skill manageability wrong")
	}
	if !CanManageSkillRow(WorkspaceRoleOwner, "owner", "alice") ||
		CanManageSkillRow(WorkspaceRoleMember, "bob", "alice") ||
		CanManageSkillRow(WorkspaceRoleAdmin, "admin", "alice") ||
		!CanManageSkillRow(WorkspaceRoleMember, "alice", "alice") {
		t.Fatal("workspace skill manageability wrong")
	}
	if got := BuildAgentSkillIdentifier(" review "); got != AgentSkillIdentifierPrefix+"review" {
		t.Fatalf("BuildAgentSkillIdentifier = %q", got)
	}
}
