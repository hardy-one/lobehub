package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestLoadResourceMetadataFourTypes(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	now := time.Now().UTC()

	insertUser(t, "user_owner")
	insertUser(t, "user_member")
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_member", "member", false)

	ws1 := nullString("ws_1")
	insertAgent(t, "agent_active", "user_owner", ws1, "private", "agent-builder", true, false)
	insertAgent(t, "agent_deleted", "user_owner", ws1, "public", "", false, true)
	insertAgentGroup(t, "group_active", "user_owner", ws1, "owner", false)
	insertAgentGroup(t, "group_deleted", "user_owner", ws1, "public", true)
	insertDocument(t, "doc_active", "user_owner", ws1, "public", false)
	insertDocument(t, "doc_deleted", "user_owner", ws1, "public", true)
	insertKnowledgeBase(t, "kb_active", "user_owner", ws1, "private", false)
	insertKnowledgeBase(t, "kb_deleted", "user_owner", ws1, "public", true)
	insertAgent(t, "agent_personal", "user_owner", sql.NullString{}, "public", "", false, false)

	loader := store.NewLoader(testDB, store.WithClock(func() time.Time { return now }))

	cases := []struct {
		name        string
		resourceTyp identity.ResourceType
		resourceID  string
		want        identity.ResourceMeta
	}{
		{
			name:        "agent",
			resourceTyp: identity.ResourceAgent,
			resourceID:  "agent_active",
			want: identity.ResourceMeta{
				Type: identity.ResourceAgent, ID: "agent_active", OwnerID: "user_owner",
				WorkspaceID: "ws_1", Visibility: identity.VisibilityPrivate,
				Slug: "agent-builder", Virtual: true,
			},
		},
		{
			name:        "agentGroup maps to chat_groups",
			resourceTyp: identity.ResourceAgentGroup,
			resourceID:  "group_active",
			want: identity.ResourceMeta{
				Type: identity.ResourceAgentGroup, ID: "group_active", OwnerID: "user_owner",
				WorkspaceID: "ws_1", Visibility: identity.VisibilityOwner,
			},
		},
		{
			name:        "document",
			resourceTyp: identity.ResourceDocument,
			resourceID:  "doc_active",
			want: identity.ResourceMeta{
				Type: identity.ResourceDocument, ID: "doc_active", OwnerID: "user_owner",
				WorkspaceID: "ws_1", Visibility: identity.VisibilityPublic,
			},
		},
		{
			name:        "knowledgeBase",
			resourceTyp: identity.ResourceKnowledgeBase,
			resourceID:  "kb_active",
			want: identity.ResourceMeta{
				Type: identity.ResourceKnowledgeBase, ID: "kb_active", OwnerID: "user_owner",
				WorkspaceID: "ws_1", Visibility: identity.VisibilityPrivate,
			},
		},
		{
			name:        "personal agent has empty workspace",
			resourceTyp: identity.ResourceAgent,
			resourceID:  "agent_personal",
			want: identity.ResourceMeta{
				Type: identity.ResourceAgent, ID: "agent_personal", OwnerID: "user_owner",
				Visibility: identity.VisibilityPublic,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
				ActorUserID:  "user_member",
				WorkspaceID:  "ws_1",
				ResourceType: tc.resourceTyp,
				ResourceID:   tc.resourceID,
				Action:       identity.ActionView,
			})
			if err != nil {
				t.Fatalf("LoadPermissionContext: %v", err)
			}
			if req.Resource != tc.want {
				t.Fatalf("Resource = %#v, want %#v", req.Resource, tc.want)
			}
			if req.Resource.Deleted {
				t.Fatalf("active resource reported Deleted=true")
			}
		})
	}

	deletedCases := []struct {
		resourceType identity.ResourceType
		resourceID   string
	}{
		{identity.ResourceAgent, "agent_deleted"},
		{identity.ResourceAgentGroup, "group_deleted"},
		{identity.ResourceDocument, "doc_deleted"},
		{identity.ResourceKnowledgeBase, "kb_deleted"},
	}
	for _, tc := range deletedCases {
		t.Run("deleted_"+string(tc.resourceType), func(t *testing.T) {
			req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
				ActorUserID:  "user_member",
				WorkspaceID:  "ws_1",
				ResourceType: tc.resourceType,
				ResourceID:   tc.resourceID,
				Action:       identity.ActionView,
			})
			if err != nil {
				t.Fatalf("LoadPermissionContext: %v", err)
			}
			if !req.Resource.Deleted {
				t.Fatalf("Resource.Deleted = false, want true for trashed row")
			}
			decision := identity.EvaluatePermission(req)
			if decision.Allowed || decision.Reason != identity.ReasonDenyResourceDeleted {
				t.Fatalf("decision = %#v, want deny_resource_deleted", decision)
			}
		})
	}

	missingTypes := []identity.ResourceType{
		identity.ResourceAgent,
		identity.ResourceAgentGroup,
		identity.ResourceDocument,
		identity.ResourceKnowledgeBase,
	}
	for _, resourceType := range missingTypes {
		t.Run("missing_"+string(resourceType), func(t *testing.T) {
			_, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
				ActorUserID:  "user_member",
				WorkspaceID:  "ws_1",
				ResourceType: resourceType,
				ResourceID:   "missing_id",
				Action:       identity.ActionView,
			})
			if !errors.Is(err, store.ErrResourceNotFound) {
				t.Fatalf("error = %v, want ErrResourceNotFound", err)
			}
			var notFound *store.ResourceNotFoundError
			if !errors.As(err, &notFound) {
				t.Fatalf("error type = %T, want *ResourceNotFoundError", err)
			}
			if notFound.ResourceType != resourceType || notFound.ResourceID != "missing_id" {
				t.Fatalf("ResourceNotFoundError = %#v", notFound)
			}
		})
	}
}

func TestLoadRequestValidationAndTypedErrors(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)

	if _, err := store.LoadPermissionContext(ctx, nil, store.LoadRequest{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}

	loader := store.NewLoader(testDB)
	if _, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
		ResourceType: "unknown",
		ResourceID:   "x",
	}); !errors.Is(err, store.ErrUnsupportedResourceType) {
		t.Fatalf("unsupported type error = %v, want ErrUnsupportedResourceType", err)
	}
	if _, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
		ResourceType: identity.ResourceAgent,
		ResourceID:   "   ",
	}); !errors.Is(err, store.ErrInvalidLoadRequest) {
		t.Fatalf("empty resource ID error = %v, want ErrInvalidLoadRequest", err)
	}

	insertUser(t, "user_owner")
	insertWorkspace(t, "ws_1", "user_owner")
	insertAgent(t, "agent_1", "user_owner", nullString("ws_1"), "public", "", false, false)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := loader.LoadPermissionContext(canceled, store.LoadRequest{
		ActorUserID:  "user_owner",
		WorkspaceID:  "ws_1",
		ResourceType: identity.ResourceAgent,
		ResourceID:   "agent_1",
		Action:       identity.ActionView,
	})
	if err == nil {
		t.Fatalf("expected database error for canceled context")
	}
	if errors.Is(err, store.ErrResourceNotFound) {
		t.Fatalf("database error %v was misclassified as ErrResourceNotFound", err)
	}
}
