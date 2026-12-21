package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestTrashStoreWorkspaceVisibilitySidesAndManagerRBAC(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMemberRole(t, "ws1", "alice", "owner")
	insertWorkspaceMemberRole(t, "ws1", "bob", "member")
	ws := ptr("ws1")
	at := time.Date(2026, 9, 2, 8, 0, 0, 0, time.UTC)
	execSQL(t, `INSERT INTO agents (id, slug, title, user_id, workspace_id, visibility)
		VALUES ('agt_priv', 'agt_priv', 'Private agent', 'bob', 'ws1', 'private')`)
	insertTopicRow(t, topicFixture{
		ID: "tpc_public", UserID: "bob", WorkspaceID: ws, Visibility: ptr("public"),
		Title: ptr("Public topic"), Favorite: boolPtr(false), CreatedAt: at,
	})
	insertTopicRow(t, topicFixture{
		ID: "tpc_under_private", UserID: "bob", WorkspaceID: ws, Visibility: ptr("public"),
		Title: ptr("Under private agent"), Favorite: boolPtr(false), CreatedAt: at,
	})
	execSQL(t, `UPDATE topics SET agent_id = 'agt_priv' WHERE id = 'tpc_under_private'`)

	bob := store.NewTrashStore(testDB, store.TrashStoreOptions{
		UserID: "bob", WorkspaceID: ws, WorkspaceRole: "member",
		Clock: func() time.Time { return at },
	})
	ctx := context.Background()
	items, err := bob.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_public"},
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_under_private"},
	})
	if err != nil || len(items) != 2 {
		t.Fatalf("bob TrashResources = %#v, %v", items, err)
	}
	itemsByResource := map[string]*store.TrashItemRecord{}
	for _, item := range items {
		itemsByResource[item.ResourceID] = item
	}
	if private, ok := itemsByResource["tpc_under_private"].Meta["private"].(bool); !ok || !private {
		t.Fatalf("private snapshot = %#v", itemsByResource["tpc_under_private"].Meta)
	}
	if private, ok := itemsByResource["tpc_public"].Meta["private"].(bool); !ok || private {
		t.Fatalf("public snapshot = %#v", itemsByResource["tpc_public"].Meta)
	}
	// Flipping the still-live parent after trashing does not move the root.
	execSQL(t, `UPDATE agents SET visibility = 'public' WHERE id = 'agt_priv'`)

	publicList, err := bob.List(ctx, store.TrashListParams{Visibility: core.TrashVisibilityPublic})
	if err != nil || publicList.Total != 1 || publicList.Items[0].ResourceID != "tpc_public" {
		t.Fatalf("bob public list = %#v, %v", publicList, err)
	}
	privateList, err := bob.List(ctx, store.TrashListParams{Visibility: core.TrashVisibilityPrivate})
	if err != nil || privateList.Total != 1 || privateList.Items[0].ResourceID != "tpc_under_private" {
		t.Fatalf("bob private list = %#v, %v", privateList, err)
	}
	ownList, err := bob.List(ctx, store.TrashListParams{})
	if err != nil || ownList.Total != 2 {
		t.Fatalf("bob own list = %#v, %v", ownList, err)
	}
	publicCounts, err := bob.CountByType(ctx, nil, core.TrashVisibilityPublic)
	if err != nil || publicCounts[core.TrashResourceTypeTopic] != 1 {
		t.Fatalf("bob public count = %#v, %v", publicCounts, err)
	}
	privateIDs, err := bob.FindPrivateRootIDs(ctx, []string{
		itemsByResource["tpc_public"].ID, itemsByResource["tpc_under_private"].ID,
	})
	if err != nil || len(privateIDs) != 1 || !privateIDs[itemsByResource["tpc_under_private"].ID] {
		t.Fatalf("FindPrivateRootIDs = %#v, %v", privateIDs, err)
	}

	alice := store.NewTrashStore(testDB, store.TrashStoreOptions{
		UserID: "alice", WorkspaceID: ws, WorkspaceRole: "owner",
		Clock: func() time.Time { return at },
	})
	if got, err := alice.List(ctx, store.TrashListParams{Visibility: core.TrashVisibilityPublic}); err != nil || got.Total != 1 {
		t.Fatalf("alice public list = %#v, %v", got, err)
	}
	if got, err := alice.List(ctx, store.TrashListParams{Visibility: core.TrashVisibilityPrivate}); err != nil || got.Total != 0 {
		t.Fatalf("alice private list = %#v, %v", got, err)
	}
	// Owner restores another member's public root.
	if _, err := alice.Restore(ctx, []string{itemsByResource["tpc_public"].ID}); err != nil {
		t.Fatalf("owner restore public root: %v", err)
	}
	// Owner cannot touch another member's private root.
	if _, err := alice.Restore(ctx, []string{itemsByResource["tpc_under_private"].ID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("owner restore private root = %v, want ErrTrashItemNotFound", err)
	}
	// A non-manager cannot purge another member's public root; owner can.
	insertTopicRow(t, topicFixture{
		ID: "tpc_public_2", UserID: "alice", WorkspaceID: ws, Visibility: ptr("public"),
		Title: ptr("Public topic 2"), Favorite: boolPtr(false), CreatedAt: at,
	})
	second, err := alice.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_public_2"},
	})
	if err != nil || len(second) != 1 {
		t.Fatalf("bob re-register public = %#v, %v", second, err)
	}
	if _, err := bob.Purge(ctx, []string{second[0].ID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("member purge other-member root = %v, want ErrTrashItemNotFound", err)
	}
	if _, err := alice.Purge(ctx, []string{second[0].ID}); err != nil {
		t.Fatalf("owner purge public root: %v", err)
	}
	// Empty public side requires a workspace manager.
	if _, err := bob.Empty(ctx, store.EmptyTrashParams{Visibility: core.TrashVisibilityPublic}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member empty public = %v, want ErrPermissionDenied", err)
	}
	// Bob restores his private root; owner can then empty remaining public roots (none).
	if _, err := bob.Restore(ctx, []string{itemsByResource["tpc_under_private"].ID}); err != nil {
		t.Fatalf("bob restore private root: %v", err)
	}
}
