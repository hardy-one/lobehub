package core

import (
	"reflect"
	"testing"
	"time"
)

func TestResourceTypeAccessLevelsAndDefaults(t *testing.T) {
	cases := []struct {
		resourceType ResourceType
		levels       []AccessLevel
		defaultLevel AccessLevel
		viewerLevel  AccessLevel
	}{
		{ResourceAgent, []AccessLevel{AccessView, AccessUse, AccessEdit}, AccessEdit, AccessUse},
		{ResourceAgentGroup, []AccessLevel{AccessView, AccessUse, AccessEdit}, AccessEdit, AccessUse},
		{ResourceDocument, []AccessLevel{AccessView, AccessEdit}, AccessEdit, AccessView},
		{ResourceKnowledgeBase, []AccessLevel{AccessUse, AccessEdit}, AccessEdit, AccessUse},
	}

	for _, tc := range cases {
		t.Run(string(tc.resourceType), func(t *testing.T) {
			if !tc.resourceType.IsValid() {
				t.Fatalf("expected %q to be valid", tc.resourceType)
			}
			if got := AccessLevelsFor(tc.resourceType); !reflect.DeepEqual(got, tc.levels) {
				t.Fatalf("levels = %v, want %v", got, tc.levels)
			}
			gotDefault, ok := DefaultAccessLevel(tc.resourceType)
			if !ok || gotDefault != tc.defaultLevel {
				t.Fatalf("default = %q(%v), want %q", gotDefault, ok, tc.defaultLevel)
			}
			gotViewer, ok := LegacyViewerAccessLevel(tc.resourceType)
			if !ok || gotViewer != tc.viewerLevel {
				t.Fatalf("legacy viewer = %q(%v), want %q", gotViewer, ok, tc.viewerLevel)
			}
			for _, level := range []AccessLevel{AccessView, AccessUse, AccessEdit} {
				want := false
				for _, allowed := range tc.levels {
					if allowed == level {
						want = true
					}
				}
				if got := IsAccessLevelAllowed(tc.resourceType, level); got != want {
					t.Fatalf("IsAccessLevelAllowed(%q, %q) = %v, want %v", tc.resourceType, level, got, want)
				}
			}
			if _, ok := DefaultAccessLevel(ResourceType("unknown")); ok {
				t.Fatal("unknown type must not have a default level")
			}
			if _, ok := LegacyViewerAccessLevel(ResourceType("unknown")); ok {
				t.Fatal("unknown type must not have a legacy viewer level")
			}
			if got := AccessLevelsFor(ResourceType("unknown")); got != nil {
				t.Fatalf("unknown type levels = %v, want nil", got)
			}
		})
	}

	// Returned slices must not alias internal tables.
	levels := AccessLevelsFor(ResourceAgent)
	levels[0] = AccessEdit
	if AccessLevelsFor(ResourceAgent)[0] != AccessView {
		t.Fatal("AccessLevelsFor returned an aliasing slice")
	}
}

func TestAccessLevelRankAndValidity(t *testing.T) {
	ranks := map[AccessLevel]int{AccessView: 0, AccessUse: 1, AccessEdit: 2}
	for level, want := range ranks {
		if !level.IsValid() {
			t.Fatalf("level %q should be valid", level)
		}
		got, ok := AccessLevelRank(level)
		if !ok || got != want {
			t.Fatalf("rank(%q) = %d(%v), want %d", level, got, ok, want)
		}
	}
	if AccessLevel("owner").IsValid() {
		t.Fatal("unknown access level must be invalid")
	}
	if _, ok := AccessLevelRank(AccessLevel("owner")); ok {
		t.Fatal("unknown access level must not have a rank")
	}
}

func TestNormalizeWorkspaceRole(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		primary  bool
		expected WorkspaceRole
	}{
		{"primary legacy owner", "owner", true, WorkspaceRoleOwner},
		{"non-primary legacy owner becomes admin", "owner", false, WorkspaceRoleAdmin},
		{"primary workspace owner", "workspace_owner", true, WorkspaceRoleOwner},
		{"non-primary workspace owner becomes admin", "workspace_owner", false, WorkspaceRoleAdmin},
		{"legacy admin", "admin", false, WorkspaceRoleAdmin},
		{"workspace admin", "workspace_admin", false, WorkspaceRoleAdmin},
		{"legacy member", "member", false, WorkspaceRoleMember},
		{"workspace member", "workspace_member", false, WorkspaceRoleMember},
		{"legacy viewer", "viewer", false, WorkspaceRoleViewer},
		{"workspace viewer", "workspace_viewer", false, WorkspaceRoleViewer},
		{"unknown", "super_admin", true, WorkspaceRoleNone},
		{"empty", "", false, WorkspaceRoleNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeWorkspaceRole(tc.raw, tc.primary); got != tc.expected {
				t.Fatalf("NormalizeWorkspaceRole(%q, %v) = %q, want %q", tc.raw, tc.primary, got, tc.expected)
			}
		})
	}
}

func TestWorkspaceRolePermissionMatrix(t *testing.T) {
	has := func(role WorkspaceRole, code string) bool {
		for _, c := range WorkspaceRolePermissionCodes(role) {
			if c == code {
				return true
			}
		}
		return false
	}

	// Baseline role differences that drive the permission evaluator.
	wantOwner := []string{
		"workspace:read:all",
		"workspace:delete:all",
		"workspace:billing_manage:all",
		"workspace_member:update_role:all",
		"agent:read:all", "agent:update:all", "agent:delete:all", "agent:create:all",
		"document:read:all", "document:update:all", "document:delete:all",
		"knowledge_base:read:all", "knowledge_base:update:all", "knowledge_base:delete:all",
		"ai_model:invoke:all", "api_key:delete:all",
	}
	for _, code := range wantOwner {
		if !has(WorkspaceRoleOwner, code) {
			t.Errorf("owner missing %q", code)
		}
	}

	wantAdmin := []string{
		"workspace:read:all",
		"workspace:settings_update:all",
		"workspace_member:invite:all",
		"agent:read:all", "agent:update:all", "agent:delete:owner", "agent:create:owner",
		"document:read:all", "document:update:owner", "document:delete:owner",
		"document_comment:delete:all",
		"knowledge_base:read:all", "knowledge_base:update:all", "knowledge_base:delete:owner",
		"ai_model:invoke:all",
	}
	for _, code := range wantAdmin {
		if !has(WorkspaceRoleAdmin, code) {
			t.Errorf("admin missing %q", code)
		}
	}
	for _, code := range []string{"workspace:delete:all", "workspace:billing_manage:all", "agent:delete:all", "document:update:all", "knowledge_base:delete:all"} {
		if has(WorkspaceRoleAdmin, code) {
			t.Errorf("admin must not hold %q", code)
		}
	}

	wantMember := []string{
		"workspace:read:all",
		"workspace_member:read:all",
		"agent:read:all", "agent:create:owner", "agent:update:owner", "agent:delete:owner",
		"document:read:all", "document:update:owner", "document:delete:owner",
		"knowledge_base:read:all", "knowledge_base:update:owner", "knowledge_base:delete:owner",
		"ai_model:read:all", "ai_model:invoke:all", "ai_provider:read:all",
		"api_key:read:owner",
	}
	for _, code := range wantMember {
		if !has(WorkspaceRoleMember, code) {
			t.Errorf("member missing %q", code)
		}
	}
	for _, code := range []string{"workspace_member:invite:all", "agent:update:all", "document:update:all", "knowledge_base:update:all", "ai_model:create:all"} {
		if has(WorkspaceRoleMember, code) {
			t.Errorf("member must not hold %q", code)
		}
	}

	wantViewer := []string{
		"workspace:read:all", "workspace_member:read:all",
		"agent:read:all", "document:read:all", "knowledge_base:read:all", "ai_model:read:all",
	}
	for _, code := range wantViewer {
		if !has(WorkspaceRoleViewer, code) {
			t.Errorf("viewer missing %q", code)
		}
	}
	for _, code := range []string{"agent:update:owner", "agent:delete:owner", "document:update:owner", "knowledge_base:update:owner", "ai_model:invoke:all"} {
		if has(WorkspaceRoleViewer, code) {
			t.Errorf("viewer must not hold %q", code)
		}
	}

	if got := WorkspaceRolePermissionCodes(WorkspaceRoleNone); got != nil {
		t.Fatalf("unknown role codes = %v, want nil", got)
	}
	if got := WorkspaceRolePermissionCodes(WorkspaceRole("workspace_admin_x")); got != nil {
		t.Fatalf("unknown role should have no matrix codes, got %v", got)
	}

	// Returned slice must not alias internal matrix.
	codes := WorkspaceRolePermissionCodes(WorkspaceRoleMember)
	original := codes[0]
	codes[0] = "tampered"
	if WorkspaceRolePermissionCodes(WorkspaceRoleMember)[0] != original {
		t.Fatal("WorkspaceRolePermissionCodes returned an aliasing slice")
	}
}

func TestResolveWorkspacePermissionCodes(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)
	equal := now

	contains := func(codes []string, target string) bool {
		for _, code := range codes {
			if code == target {
				return true
			}
		}
		return false
	}

	t.Run("member plus active global grant", func(t *testing.T) {
		codes := ResolveWorkspacePermissionCodes("member", false, []PermissionGrant{
			{Code: "agent:delete:all", RoleActive: true, PermissionActive: true},
			{Code: "contract:expired", RoleActive: true, PermissionActive: true, ExpiresAt: &past},
			{Code: "contract:equal", RoleActive: true, PermissionActive: true, ExpiresAt: &equal},
			{Code: "contract:future", RoleActive: true, PermissionActive: true, ExpiresAt: &future},
			{Code: "contract:inactive-role", RoleActive: false, PermissionActive: true},
			{Code: "contract:inactive-permission", RoleActive: true, PermissionActive: false},
		}, now)

		if !contains(codes, "agent:update:owner") {
			t.Fatal("member role codes missing agent:update:owner")
		}
		if !contains(codes, "agent:delete:all") {
			t.Fatal("active global grant missing")
		}
		if !contains(codes, "contract:future") {
			t.Fatal("future-expiring grant missing")
		}
		for _, code := range []string{"contract:expired", "contract:equal", "contract:inactive-role", "contract:inactive-permission"} {
			if contains(codes, code) {
				t.Errorf("inactive/expired grant %q must be excluded", code)
			}
		}
	})

	t.Run("non-primary owner expands as admin", func(t *testing.T) {
		nonPrimary := ResolveWorkspacePermissionCodes("owner", false, nil, now)
		primary := ResolveWorkspacePermissionCodes("owner", true, nil, now)
		if !contains(nonPrimary, "agent:update:all") {
			t.Fatal("non-primary owner must inherit admin agent:update:all")
		}
		if contains(nonPrimary, "workspace:delete:all") || contains(nonPrimary, "agent:delete:all") {
			t.Fatal("non-primary owner must not hold owner-only codes")
		}
		if !contains(primary, "workspace:delete:all") || !contains(primary, "agent:delete:all") {
			t.Fatal("primary owner must hold owner-only codes")
		}
	})

	t.Run("unknown role only keeps active global grants", func(t *testing.T) {
		codes := ResolveWorkspacePermissionCodes("super_admin", false, []PermissionGrant{
			{Code: "agent:update:all", RoleActive: true, PermissionActive: true},
		}, now)
		if len(codes) != 1 || codes[0] != "agent:update:all" {
			t.Fatalf("codes = %v, want only global grant", codes)
		}
	})

	t.Run("dedupes overlapping codes", func(t *testing.T) {
		codes := ResolveWorkspacePermissionCodes("viewer", false, []PermissionGrant{
			{Code: "agent:read:all", RoleActive: true, PermissionActive: true},
		}, now)
		count := 0
		for _, code := range codes {
			if code == "agent:read:all" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("duplicate code count = %d, want 1", count)
		}
	})
}

func TestResourceMetaHelpers(t *testing.T) {
	cases := []struct {
		name     string
		meta     ResourceMeta
		personal bool
		builtin  bool
	}{
		{"collaborative inbox", ResourceMeta{Type: ResourceAgent, WorkspaceID: "ws", Slug: "inbox", Virtual: true}, false, true},
		{"collaborative builder", ResourceMeta{Type: ResourceAgent, WorkspaceID: "ws", Slug: "agent-builder", Virtual: true}, false, true},
		{"collaborative group builder", ResourceMeta{Type: ResourceAgent, WorkspaceID: "ws", Slug: "group-agent-builder", Virtual: true}, false, true},
		{"collaborative page agent", ResourceMeta{Type: ResourceAgent, WorkspaceID: "ws", Slug: "page-agent", Virtual: true}, false, true},
		{"internal builtin excluded", ResourceMeta{Type: ResourceAgent, WorkspaceID: "ws", Slug: "nightly-review", Virtual: true}, false, false},
		{"slug without virtual excluded", ResourceMeta{Type: ResourceAgent, WorkspaceID: "ws", Slug: "inbox", Virtual: false}, false, false},
		{"personal builtin excluded", ResourceMeta{Type: ResourceAgent, WorkspaceID: "", Slug: "inbox", Virtual: true}, true, false},
		{"agentGroup never builtin", ResourceMeta{Type: ResourceAgentGroup, WorkspaceID: "ws", Slug: "inbox", Virtual: true}, false, false},
		{"ordinary agent", ResourceMeta{Type: ResourceAgent, WorkspaceID: "ws", Slug: "religious-having-instrument", Virtual: true}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.meta.IsPersonal(); got != tc.personal {
				t.Fatalf("IsPersonal = %v, want %v", got, tc.personal)
			}
			if got := tc.meta.IsCollaborativeBuiltinAgent(); got != tc.builtin {
				t.Fatalf("IsCollaborativeBuiltinAgent = %v, want %v", got, tc.builtin)
			}
		})
	}
}

func TestRBACActionMapping(t *testing.T) {
	cases := []struct {
		resourceType ResourceType
		action       Action
		want         string
	}{
		{ResourceAgent, ActionView, PermissionAgentRead},
		{ResourceAgent, ActionUse, PermissionAIModelInvoke},
		{ResourceAgent, ActionEdit, PermissionAgentUpdate},
		{ResourceAgent, ActionManage, PermissionAgentUpdate},
		{ResourceAgent, ActionDelete, PermissionAgentDelete},
		{ResourceAgent, ActionTransfer, PermissionAgentUpdate},
		{ResourceAgent, ActionChangeVisibility, PermissionAgentUpdate},
		{ResourceAgentGroup, ActionView, PermissionAgentRead},
		{ResourceAgentGroup, ActionEdit, PermissionAgentUpdate},
		{ResourceDocument, ActionView, PermissionDocumentRead},
		{ResourceDocument, ActionDelete, PermissionDocumentDelete},
		{ResourceKnowledgeBase, ActionView, PermissionKnowledgeRead},
		{ResourceKnowledgeBase, ActionUse, PermissionAIModelInvoke},
		{ResourceKnowledgeBase, ActionEdit, PermissionKnowledgeUpdate},
	}
	for _, tc := range cases {
		got, ok := RBACActionFor(tc.resourceType, tc.action)
		if !ok || got != tc.want {
			t.Errorf("RBACActionFor(%q, %q) = %q(%v), want %q", tc.resourceType, tc.action, got, ok, tc.want)
		}
	}
	if _, ok := RBACActionFor(ResourceType("unknown"), ActionView); ok {
		t.Fatal("unknown resource type must not map an action")
	}
	if _, ok := RBACActionFor(ResourceAgent, Action("frobnicate")); ok {
		t.Fatal("unknown action must not map")
	}
	if got := ScopedPermissionCode(PermissionAgentRead, "all"); got != "agent:read:all" {
		t.Fatalf("ScopedPermissionCode = %q", got)
	}
}
