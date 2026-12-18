package app_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func accessLevelPtr(level identity.AccessLevel) *identity.AccessLevel {
	return &level
}

func TestSetGeneralAccessUpsertsAndPreservesMemberGrants(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{"user_owner", "user_admin", "member_a"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_admin", "admin", false)
	insertWorkspaceMember(t, "ws_1", "member_a", "member", false)
	insertAgent(t, "agent_1", "user_owner", nullString("ws_1"), "public", "", false, false)
	insertResourcePermission(t, "ws_1", "agent", "agent_1", "edit", nullString("member_a"))

	ownerActor := resolveActor(t, svc, "user_owner", "ws_1")
	general, err := svc.SetGeneralAccess(ctx, ownerActor, app.SetGeneralAccessInput{
		ResourceType: identity.ResourceAgent,
		ResourceID:   "agent_1",
		AccessLevel:  accessLevelPtr(identity.AccessView),
	})
	if err != nil {
		t.Fatalf("SetGeneralAccess: %v", err)
	}
	if general.AccessLevel != identity.AccessView || !general.CanManage ||
		general.CreatorID != "user_owner" || general.Visibility != "public" {
		t.Fatalf("general = %+v", general)
	}

	first, ok := loadGrant(t, "ws_1", "agent", "agent_1", sql.NullString{})
	if !ok {
		t.Fatal("general access row not written")
	}
	if first.AccessLevel != "view" || !first.CreatedBy.Valid || first.CreatedBy.String != "user_owner" {
		t.Fatalf("general row = %+v", first)
	}
	memberGrant, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString("member_a"))
	if !ok || memberGrant.AccessLevel != "edit" {
		t.Fatalf("member grant = %+v ok=%v, want untouched edit", memberGrant, ok)
	}

	// Second write by a workspace admin updates the general row in place.
	time.Sleep(5 * time.Millisecond)
	adminActor := resolveActor(t, svc, "user_admin", "ws_1")
	general, err = svc.SetGeneralAccess(ctx, adminActor, app.SetGeneralAccessInput{
		ResourceType: identity.ResourceAgent,
		ResourceID:   "agent_1",
		AccessLevel:  accessLevelPtr(identity.AccessUse),
	})
	if err != nil {
		t.Fatalf("second SetGeneralAccess: %v", err)
	}
	if general.AccessLevel != identity.AccessUse || general.CreatorID != "user_owner" {
		t.Fatalf("second general = %+v", general)
	}
	second, _ := loadGrant(t, "ws_1", "agent", "agent_1", sql.NullString{})
	if second.ID != first.ID {
		t.Fatalf("general row id changed: %s -> %s", first.ID, second.ID)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("general created_at changed: %v -> %v", first.CreatedAt, second.CreatedAt)
	}
	if second.AccessLevel != "use" {
		t.Fatalf("general access_level = %q, want use", second.AccessLevel)
	}
	if !second.CreatedBy.Valid || second.CreatedBy.String != "user_admin" {
		t.Fatalf("general created_by = %+v, want user_admin", second.CreatedBy)
	}
	if !second.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("general updated_at did not advance: %v -> %v", first.UpdatedAt, second.UpdatedAt)
	}
	// General upsert never touches the member-level grant.
	afterMember, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString("member_a"))
	if !ok || afterMember.AccessLevel != "edit" || afterMember.ID != memberGrant.ID {
		t.Fatalf("member grant after general upsert = %+v ok=%v", afterMember, ok)
	}
	if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 2 {
		t.Fatalf("grant count = %d, want 2 (general + member)", got)
	}
}

func TestSetGeneralAccessValidationAndLegacyRoles(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{"user_owner", "member_plain"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_plain", "member", false)
	ws1 := nullString("ws_1")
	insertAgent(t, "agent_1", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_legacy", "user_owner", ws1, "public", "", false, false)
	insertAgentGroup(t, "group_legacy", "user_owner", ws1, "public", false)
	insertDocument(t, "doc_legacy", "user_owner", ws1, "public", false)
	insertKnowledgeBase(t, "kb_legacy", "user_owner", ws1, "public", false)

	actor := resolveActor(t, svc, "user_owner", "ws_1")
	plainActor := resolveActor(t, svc, "member_plain", "ws_1")

	t.Run("accessLevel and role both missing", func(t *testing.T) {
		_, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "accessLevel is required" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})

	t.Run("unknown legacy role rejected even with accessLevel", func(t *testing.T) {
		_, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  accessLevelPtr(identity.AccessEdit),
			LegacyRole:   "ownerish",
		})
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})

	t.Run("invalid level enum rejected", func(t *testing.T) {
		_, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  accessLevelPtr(identity.AccessLevel("bogus")),
		})
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})

	t.Run("type-incompatible levels rejected", func(t *testing.T) {
		_, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
			ResourceType: identity.ResourceKnowledgeBase,
			ResourceID:   "kb_legacy",
			AccessLevel:  accessLevelPtr(identity.AccessView),
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "view access is not supported for knowledgeBase" {
			t.Fatalf("message = %q", appErr.Message())
		}

		_, err = svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
			ResourceType: identity.ResourceDocument,
			ResourceID:   "doc_legacy",
			AccessLevel:  accessLevelPtr(identity.AccessUse),
		})
		appErr = requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "use access is not supported for document" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})

	t.Run("non-manager gets forbidden with setGeneralAccess message", func(t *testing.T) {
		_, err := svc.SetGeneralAccess(ctx, plainActor, app.SetGeneralAccessInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  accessLevelPtr(identity.AccessView),
		})
		appErr := requireErrorKind(t, err, app.ErrorKindForbidden)
		if appErr.Message() != "Only the creator or a workspace owner can change general access" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})

	t.Run("legacy roles map through legacy viewer map", func(t *testing.T) {
		cases := []struct {
			name         string
			resourceType identity.ResourceType
			resourceID   string
			role         string
			accessLevel  *identity.AccessLevel
			wantAccess   identity.AccessLevel
		}{
			{"agent viewer", identity.ResourceAgent, "agent_legacy", "viewer", nil, identity.AccessUse},
			{"agent editor", identity.ResourceAgent, "agent_legacy", "editor", nil, identity.AccessEdit},
			{"agentGroup viewer", identity.ResourceAgentGroup, "group_legacy", "viewer", nil, identity.AccessUse},
			{"document viewer", identity.ResourceDocument, "doc_legacy", "viewer", nil, identity.AccessView},
			{"knowledgeBase viewer", identity.ResourceKnowledgeBase, "kb_legacy", "viewer", nil, identity.AccessUse},
			{"accessLevel wins over legacy role", identity.ResourceAgent, "agent_legacy", "viewer", accessLevelPtr(identity.AccessEdit), identity.AccessEdit},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				general, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
					ResourceType: tc.resourceType,
					ResourceID:   tc.resourceID,
					AccessLevel:  tc.accessLevel,
					LegacyRole:   tc.role,
				})
				if err != nil {
					t.Fatalf("SetGeneralAccess: %v", err)
				}
				if general.AccessLevel != tc.wantAccess {
					t.Fatalf("result level = %q, want %q", general.AccessLevel, tc.wantAccess)
				}
				row, ok := loadGrant(t, "ws_1", string(tc.resourceType), tc.resourceID, sql.NullString{})
				if !ok || row.AccessLevel != string(tc.wantAccess) {
					t.Fatalf("stored general row = %+v ok=%v, want %q", row, ok, tc.wantAccess)
				}
			})
		}
	})
}

func TestSetGeneralAccessPrivateResourceStoresLevel(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{"user_owner", "member_plain"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_plain", "member", false)
	insertAgent(t, "agent_private", "user_owner", nullString("ws_1"), "private", "", false, false)

	ownerActor := resolveActor(t, svc, "user_owner", "ws_1")
	plainActor := resolveActor(t, svc, "member_plain", "ws_1")

	general, err := svc.SetGeneralAccess(ctx, ownerActor, app.SetGeneralAccessInput{
		ResourceType: identity.ResourceAgent,
		ResourceID:   "agent_private",
		AccessLevel:  accessLevelPtr(identity.AccessView),
	})
	if err != nil {
		t.Fatalf("SetGeneralAccess private: %v", err)
	}
	if general.Visibility != "private" || general.AccessLevel != identity.AccessView || !general.CanManage {
		t.Fatalf("general = %+v, want private visibility preserved", general)
	}
	row, ok := loadGrant(t, "ws_1", "agent", "agent_private", sql.NullString{})
	if !ok || row.AccessLevel != "view" {
		t.Fatalf("private resource general row = %+v ok=%v", row, ok)
	}

	// Other members still cannot see or mutate the private resource.
	_, err = svc.SetGeneralAccess(ctx, plainActor, app.SetGeneralAccessInput{
		ResourceType: identity.ResourceAgent,
		ResourceID:   "agent_private",
		AccessLevel:  accessLevelPtr(identity.AccessEdit),
	})
	requireErrorKind(t, err, app.ErrorKindNotFound)
	_, err = svc.GetGeneralAccess(ctx, plainActor, identity.ResourceAgent, "agent_private")
	requireErrorKind(t, err, app.ErrorKindNotFound)

	// The creator reads back the stored level with private visibility.
	got, err := svc.GetGeneralAccess(ctx, ownerActor, identity.ResourceAgent, "agent_private")
	if err != nil {
		t.Fatalf("GetGeneralAccess private: %v", err)
	}
	if got.AccessLevel != identity.AccessView || got.Visibility != "private" || got.CreatorID != "user_owner" || !got.CanManage {
		t.Fatalf("get private = %+v", got)
	}
}

func TestSetGeneralAccessAgentGroupCascade(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{"user_owner", "user_other"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspace(t, "ws_2", "user_other")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_2", "user_other", "owner", false)

	ws1 := nullString("ws_1")
	ws2 := nullString("ws_2")
	insertAgentGroup(t, "group_1", "user_owner", ws1, "public", false)
	// Group-owned virtual agents (supervisor + member) are cascaded.
	insertAgent(t, "agent_sup", "user_owner", ws1, "public", "", true, false)
	insertAgent(t, "agent_member", "user_owner", ws1, "public", "", true, false)
	// Standalone linked agent is NOT virtual and keeps its own ACL.
	insertAgent(t, "agent_standalone", "user_owner", ws1, "public", "", false, false)
	// Trashed virtual agent is excluded.
	insertAgent(t, "agent_deleted", "user_owner", ws1, "public", "", true, true)
	// Virtual agent linked through another workspace is excluded.
	insertAgent(t, "agent_other_ws", "user_other", ws2, "public", "", true, false)

	insertChatGroupAgent(t, "group_1", "agent_sup", "user_owner", "ws_1")
	insertChatGroupAgent(t, "group_1", "agent_member", "user_owner", "ws_1")
	insertChatGroupAgent(t, "group_1", "agent_standalone", "user_owner", "ws_1")
	insertChatGroupAgent(t, "group_1", "agent_deleted", "user_owner", "ws_1")
	insertChatGroupAgent(t, "group_1", "agent_other_ws", "user_other", "ws_2")

	// Existing grants that must survive the cascade.
	insertResourcePermission(t, "ws_1", "agent", "agent_standalone", "view", sql.NullString{})
	insertResourcePermission(t, "ws_1", "agent", "agent_sup", "edit", nullString("user_owner"))

	actor := resolveActor(t, svc, "user_owner", "ws_1")
	general, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
		ResourceType: identity.ResourceAgentGroup,
		ResourceID:   "group_1",
		AccessLevel:  accessLevelPtr(identity.AccessUse),
	})
	if err != nil {
		t.Fatalf("SetGeneralAccess group: %v", err)
	}
	if general.AccessLevel != identity.AccessUse || !general.CanManage || general.CreatorID != "user_owner" {
		t.Fatalf("general = %+v", general)
	}

	groupRow, ok := loadGrant(t, "ws_1", "agentGroup", "group_1", sql.NullString{})
	if !ok || groupRow.AccessLevel != "use" {
		t.Fatalf("group general row = %+v ok=%v", groupRow, ok)
	}
	for _, agentID := range []string{"agent_sup", "agent_member"} {
		row, ok := loadGrant(t, "ws_1", "agent", agentID, sql.NullString{})
		if !ok {
			t.Fatalf("cascaded general row missing for %s", agentID)
		}
		if row.AccessLevel != "use" {
			t.Fatalf("%s general access_level = %q, want use", agentID, row.AccessLevel)
		}
		if !row.CreatedBy.Valid || row.CreatedBy.String != "user_owner" {
			t.Fatalf("%s created_by = %+v, want user_owner", agentID, row.CreatedBy)
		}
	}
	standaloneRow, ok := loadGrant(t, "ws_1", "agent", "agent_standalone", sql.NullString{})
	if !ok || standaloneRow.AccessLevel != "view" {
		t.Fatalf("standalone general row = %+v ok=%v, want existing view untouched", standaloneRow, ok)
	}
	if _, ok := loadGrant(t, "ws_1", "agent", "agent_deleted", sql.NullString{}); ok {
		t.Fatal("trashed virtual agent was cascaded")
	}
	if _, ok := loadGrant(t, "ws_2", "agent", "agent_other_ws", sql.NullString{}); ok {
		t.Fatal("virtual agent from another workspace was cascaded")
	}
	// Member-level grant on a cascaded agent stays untouched (general row added
	// alongside it, member grant unchanged).
	memberGrant, ok := loadGrant(t, "ws_1", "agent", "agent_sup", nullString("user_owner"))
	if !ok || memberGrant.AccessLevel != "edit" {
		t.Fatalf("member grant on agent_sup = %+v ok=%v, want edit", memberGrant, ok)
	}

	// Later group change updates the same cascaded rows.
	time.Sleep(5 * time.Millisecond)
	if _, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
		ResourceType: identity.ResourceAgentGroup,
		ResourceID:   "group_1",
		AccessLevel:  accessLevelPtr(identity.AccessEdit),
	}); err != nil {
		t.Fatalf("second group set: %v", err)
	}
	for _, agentID := range []string{"agent_sup", "agent_member"} {
		row, _ := loadGrant(t, "ws_1", "agent", agentID, sql.NullString{})
		if row.AccessLevel != "edit" {
			t.Fatalf("%s level after second cascade = %q, want edit", agentID, row.AccessLevel)
		}
	}
}

func TestGetGeneralAccessFallbacksAndCanManage(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{"user_owner", "user_admin", "user_member", "user_plain", "user_collab"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_admin", "admin", false)
	insertWorkspaceMember(t, "ws_1", "user_member", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_plain", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_collab", "member", false)

	ws1 := nullString("ws_1")
	insertAgent(t, "agent_default", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_explicit", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_builtin", "user_member", ws1, "public", "agent-builder", true, false)
	insertDocument(t, "doc_default", "user_owner", ws1, "public", false)
	insertAgentGroup(t, "group_default", "user_owner", ws1, "public", false)
	insertKnowledgeBase(t, "kb_default", "user_owner", ws1, "public", false)
	insertResourcePermission(t, "ws_1", "agent", "agent_explicit", "view", sql.NullString{})
	insertResourcePermission(t, "ws_1", "agent", "agent_default", "edit", nullString("user_collab"))

	ownerActor := resolveActor(t, svc, "user_owner", "ws_1")
	adminActor := resolveActor(t, svc, "user_admin", "ws_1")
	memberActor := resolveActor(t, svc, "user_member", "ws_1")
	plainActor := resolveActor(t, svc, "user_plain", "ws_1")
	collabActor := resolveActor(t, svc, "user_collab", "ws_1")

	t.Run("missing row falls back to type default edit", func(t *testing.T) {
		cases := []struct {
			resourceType  identity.ResourceType
			resourceID    string
			wantCanManage bool
		}{
			{identity.ResourceAgent, "agent_default", false},
			{identity.ResourceDocument, "doc_default", false},
			{identity.ResourceAgentGroup, "group_default", false},
			{identity.ResourceKnowledgeBase, "kb_default", false},
		}
		for _, tc := range cases {
			got, err := svc.GetGeneralAccess(ctx, memberActor, tc.resourceType, tc.resourceID)
			if err != nil {
				t.Fatalf("GetGeneralAccess %s: %v", tc.resourceType, err)
			}
			if got.AccessLevel != identity.AccessEdit {
				t.Fatalf("%s fallback = %q, want edit", tc.resourceType, got.AccessLevel)
			}
			if got.Visibility != "public" || got.CreatorID != "user_owner" || got.CanManage != tc.wantCanManage {
				t.Fatalf("%s general = %+v", tc.resourceType, got)
			}
		}
	})

	t.Run("explicit row wins over fallback", func(t *testing.T) {
		got, err := svc.GetGeneralAccess(ctx, ownerActor, identity.ResourceAgent, "agent_explicit")
		if err != nil {
			t.Fatalf("GetGeneralAccess explicit: %v", err)
		}
		if got.AccessLevel != identity.AccessView || !got.CanManage {
			t.Fatalf("explicit general = %+v", got)
		}
	})

	t.Run("collaborative builtin fallback and canManage stays author/admin", func(t *testing.T) {
		gotMember, err := svc.GetGeneralAccess(ctx, plainActor, identity.ResourceAgent, "agent_builtin")
		if err != nil {
			t.Fatalf("GetGeneralAccess builtin as member: %v", err)
		}
		if gotMember.AccessLevel != identity.AccessEdit || gotMember.CanManage {
			t.Fatalf("builtin as member = %+v, want edit + canManage false", gotMember)
		}
		gotCreator, err := svc.GetGeneralAccess(ctx, memberActor, identity.ResourceAgent, "agent_builtin")
		if err != nil {
			t.Fatalf("GetGeneralAccess builtin as creator: %v", err)
		}
		if !gotCreator.CanManage || gotCreator.CreatorID != "user_member" {
			t.Fatalf("builtin as creator = %+v, want canManage true creator member", gotCreator)
		}
		// An explicit row overrides the builtin implicit fallback.
		if _, err := svc.SetGeneralAccess(ctx, memberActor, app.SetGeneralAccessInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_builtin",
			AccessLevel:  accessLevelPtr(identity.AccessUse),
		}); err != nil {
			t.Fatalf("set builtin explicit: %v", err)
		}
		gotExplicit, err := svc.GetGeneralAccess(ctx, memberActor, identity.ResourceAgent, "agent_builtin")
		if err != nil {
			t.Fatalf("get builtin explicit: %v", err)
		}
		if gotExplicit.AccessLevel != identity.AccessUse {
			t.Fatalf("builtin explicit = %+v, want use", gotExplicit)
		}
	})

	t.Run("canManage follows workspace role and resource type", func(t *testing.T) {
		gotAdminAgent, err := svc.GetGeneralAccess(ctx, adminActor, identity.ResourceAgent, "agent_default")
		if err != nil {
			t.Fatalf("admin agent: %v", err)
		}
		if !gotAdminAgent.CanManage {
			t.Fatalf("admin should manage agent: %+v", gotAdminAgent)
		}
		gotAdminDoc, err := svc.GetGeneralAccess(ctx, adminActor, identity.ResourceDocument, "doc_default")
		if err != nil {
			t.Fatalf("admin document: %v", err)
		}
		if gotAdminDoc.CanManage {
			// Admin only holds document:update:owner, not :all.
			t.Fatalf("admin must not manage another member's document: %+v", gotAdminDoc)
		}
		gotOwnerDoc, err := svc.GetGeneralAccess(ctx, ownerActor, identity.ResourceDocument, "doc_default")
		if err != nil {
			t.Fatalf("owner document: %v", err)
		}
		if !gotOwnerDoc.CanManage {
			t.Fatalf("workspace owner should manage document: %+v", gotOwnerDoc)
		}
		gotCollab, err := svc.GetGeneralAccess(ctx, collabActor, identity.ResourceAgent, "agent_default")
		if err != nil {
			t.Fatalf("collab agent: %v", err)
		}
		if gotCollab.CanManage {
			t.Fatalf("collaborator grant must not grant manage: %+v", gotCollab)
		}
	})

	t.Run("visibility NULL maps to public", func(t *testing.T) {
		execSQL(t, `ALTER TABLE agents ALTER COLUMN visibility DROP NOT NULL`)
		defer func() {
			execSQL(t, `UPDATE agents SET visibility = 'public' WHERE visibility IS NULL`)
			execSQL(t, `ALTER TABLE agents ALTER COLUMN visibility SET NOT NULL`)
		}()
		insertAgent(t, "agent_null_visibility", "user_owner", ws1, "public", "", false, false)
		execSQL(t, `UPDATE agents SET visibility = NULL WHERE id = 'agent_null_visibility'`)
		got, err := svc.GetGeneralAccess(ctx, ownerActor, identity.ResourceAgent, "agent_null_visibility")
		if err != nil {
			t.Fatalf("GetGeneralAccess null visibility: %v", err)
		}
		if got.Visibility != "public" {
			t.Fatalf("visibility = %q, want public", got.Visibility)
		}
	})
}
