package core

import (
	"strings"
	"testing"
)

func TestAgentSlugAndVisibilityRules(t *testing.T) {
	for _, slug := range []string{"abc", "a-b", "agent-123", "x1-y2-z3"} {
		if err := ValidateAgentSlug(slug); err != nil {
			t.Fatalf("ValidateAgentSlug(%q) = %v", slug, err)
		}
	}
	for _, slug := range []string{"", "Bad", "has space", "-lead", "trail-", "double--hyphen", "under_score", "platform:demo", "a" + strings.Repeat("b", 100)} {
		if err := ValidateAgentSlug(slug); err == nil {
			t.Fatalf("ValidateAgentSlug(%q) accepted", slug)
		}
	}
	if got := NormalizeAgentSlug("  Mixed-Case  "); got != "mixed-case" {
		t.Fatalf("NormalizeAgentSlug = %q", got)
	}
	if err := ValidateCreateAgentSlug(strings.Repeat("x", 101)); err == nil {
		t.Fatalf("overlong create slug accepted")
	}
	if err := ValidateAgentID(" "); err == nil {
		t.Fatalf("blank agent id accepted")
	}

	if !IsBuiltinAgentSlug("inbox") || !IsReservedAgentSlug("agent-builder") || IsBuiltinAgentSlug("custom") {
		t.Fatal("builtin slug detection mismatch")
	}
	if !IsPlatformAgentSlug("platform:demo") || IsPlatformAgentSlug("platform:") || IsPlatformAgentSlug("plain") {
		t.Fatal("platform slug detection mismatch")
	}
	if !IsInboxSlug("inbox") || IsInboxSlug("other") {
		t.Fatal("inbox slug detection mismatch")
	}

	if err := ValidateAgentVisibility("private"); err != nil {
		t.Fatalf("private visibility rejected: %v", err)
	}
	if err := ValidateAgentVisibility("public"); err != nil {
		t.Fatalf("public visibility rejected: %v", err)
	}
	if err := ValidateAgentVisibility("owner"); err == nil {
		t.Fatal("legacy owner accepted as new visibility")
	}

	if err := ValidateAgentTitle(ptr(strings.Repeat("x", 255))); err != nil {
		t.Fatalf("255-rune title rejected: %v", err)
	}
	if err := ValidateAgentTitle(ptr(strings.Repeat("x", 256))); err == nil {
		t.Fatal("256-rune title accepted")
	}
	// Rune count, not byte count, is the varchar limit.
	if err := ValidateAgentDescription(ptr(strings.Repeat("测", 1000))); err != nil {
		t.Fatalf("1000-rune CJK description rejected: %v", err)
	}
	if err := ValidateAgentDescription(ptr(strings.Repeat("测", 1001))); err == nil {
		t.Fatal("1001-rune CJK description accepted")
	}
	if err := ValidateAgentName(ptr(strings.Repeat("x", 256))); err == nil {
		t.Fatal("overlong name accepted")
	}
	if err := ValidateAgentTitle(nil); err != nil {
		t.Fatalf("nil title rejected: %v", err)
	}
}

func TestAgentWorkspaceRuleHelpers(t *testing.T) {
	defaults := ApplyWorkspaceAgencyDefaults(map[string]any{"topicSharePolicy": "owner", "custom": true})
	for _, key := range []string{"executionTargetSelectionPolicy", "modelSelectionPolicy", "topicSharePolicy"} {
		if key == "topicSharePolicy" {
			if defaults[key] != "owner" {
				t.Fatalf("existing key overwritten: %#v", defaults)
			}
			continue
		}
		if defaults[key] != "member" {
			t.Fatalf("default %s = %#v", key, defaults[key])
		}
	}
	if defaults["custom"] != true {
		t.Fatalf("custom key lost: %#v", defaults)
	}
	emptyDefaults := ApplyWorkspaceAgencyDefaults(nil)
	if len(emptyDefaults) != 3 {
		t.Fatalf("nil defaults = %#v", emptyDefaults)
	}

	for _, role := range []string{"owner", "admin", "member", "viewer"} {
		if !IsActiveWorkspaceRole(role) {
			t.Fatalf("active role %q rejected", role)
		}
	}
	if IsActiveWorkspaceRole("ghost") || CanWriteWorkspace("ghost") {
		t.Fatal("unknown role accepted")
	}
	if !CanWriteWorkspace("owner") || !CanWriteWorkspace("admin") || !CanWriteWorkspace("member") || CanWriteWorkspace("viewer") {
		t.Fatal("CanWriteWorkspace mismatch")
	}
	if !CanEditAgent("", "alice", "alice") {
		t.Fatal("creator personal edit denied")
	}
	if CanEditAgent("", "alice", "bob") {
		t.Fatal("non-creator personal edit allowed")
	}
	if !CanEditAgent("owner", "owner1", "bob") || !CanEditAgent("admin", "admin1", "bob") {
		t.Fatal("workspace owner/admin edit denied")
	}
	if CanEditAgent("member", "bob", "alice") || CanEditAgent("viewer", "dave", "alice") {
		t.Fatal("plain member/viewer edit allowed")
	}
	if !CanDeleteAgent("owner", "owner1", "bob") || CanDeleteAgent("member", "bob", "alice") {
		t.Fatal("CanDeleteAgent mismatch")
	}
	if !CanChangeAgentVisibility("alice", "alice") || CanChangeAgentVisibility("bob", "alice") {
		t.Fatal("CanChangeAgentVisibility mismatch")
	}
	if IsTrashed(boolPtr(true)) != true || IsTrashed(boolPtr(false)) || IsTrashed(nil) {
		t.Fatal("IsTrashed mismatch")
	}
}

func TestAgentAccountRules(t *testing.T) {
	for _, kind := range []string{"mail", "wallet", "service"} {
		if !IsAgentAccountKind(kind) || !IsPersistedAgentAccountKind(kind) {
			t.Fatalf("kind %q rejected", kind)
		}
		if err := ValidateCreateAgentAccountKind(kind); err != nil {
			t.Fatalf("create kind %q rejected: %v", kind, err)
		}
	}
	if IsAgentAccountKind("phone") || !IsPersistedAgentAccountKind("phone") {
		t.Fatal("phone kind persisted/supported mismatch")
	}
	if err := ValidateCreateAgentAccountKind("phone"); err == nil {
		t.Fatal("retired phone kind accepted on create")
	}
	if err := ValidateCreateAgentAccountKind("unknown"); err == nil {
		t.Fatal("unknown kind accepted on create")
	}
	if !IsValidAgentAccountStatus("provisioning") || !IsValidAgentAccountStatus("revoked") ||
		IsValidAgentAccountStatus("gone") {
		t.Fatal("account status validation mismatch")
	}
	if !IsLiveAgentAccountStatus("active") || !IsLiveAgentAccountStatus("provisioning") ||
		IsLiveAgentAccountStatus("suspended") || IsLiveAgentAccountStatus("revoked") {
		t.Fatal("live status mismatch")
	}
	if DefaultAgentAccountStatus != "active" {
		t.Fatalf("default account status = %q", DefaultAgentAccountStatus)
	}
	if err := ValidateAgentAccountID(" "); err == nil {
		t.Fatal("blank account id accepted")
	}
	if err := ValidateAgentAccountProvider(" "); err == nil {
		t.Fatal("blank provider accepted")
	}
	if err := ValidateAgentAccountIdentifier(" "); err == nil {
		t.Fatal("blank identifier accepted")
	}
	if err := ValidateAgentAccountDisplayName(nil); err != nil {
		t.Fatalf("nil display name rejected: %v", err)
	}
	if err := ValidateAgentAccountDisplayName(ptr("")); err == nil {
		t.Fatal("empty display name accepted")
	}
	if err := ValidateAgentAccountDisplayName(ptr("Work")); err != nil {
		t.Fatalf("display name rejected: %v", err)
	}
	if err := ValidateCredentialRecord(nil); err == nil {
		t.Fatal("nil credentials accepted")
	}
	if err := ValidateCredentialRecord(map[string]string{}); err == nil {
		t.Fatal("empty credentials accepted")
	}
	if err := ValidateCredentialRecord(map[string]string{" ": "v"}); err == nil {
		t.Fatal("blank credential key accepted")
	}
	if err := ValidateCredentialRecord(map[string]string{"token": ""}); err != nil {
		t.Fatalf("valid credentials rejected: %v", err)
	}
	if err := ValidateCredentialHint(nil); err != nil {
		t.Fatalf("nil hint rejected: %v", err)
	}
	if err := ValidateCredentialHint(map[string]string{"masked": "x", "username": "u", "expiresAt": "e"}); err != nil {
		t.Fatalf("known hint fields rejected: %v", err)
	}
	if err := ValidateCredentialHint(map[string]string{"rotatedAt": "x"}); err == nil {
		t.Fatal("caller rotatedAt hint field accepted")
	}
	if err := ValidateAccountSettingsObject(nil); err != nil {
		t.Fatalf("settings object rejected: %v", err)
	}
}

func ptr(value string) *string { return &value }
func boolPtr(value bool) *bool { return &value }
