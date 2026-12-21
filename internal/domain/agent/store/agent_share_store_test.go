package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func TestAgentShareStoreCreateConfigAndSlug(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_share_a", "alice", nil, "public", "same-slug", false)
	insertRawAgent(t, "agt_share_b", "bob", nil, "public", "same-slug", false)
	insertRawAgent(t, "agt_share_reserved", "alice", nil, "public", "share", false)

	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	alice := store.NewAgentShareStore(pgtest.DB, store.AgentShareStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	bob := store.NewAgentShareStore(pgtest.DB, store.AgentShareStoreOptions{
		UserID: "bob", Clock: func() time.Time { return clock },
	})
	ctx := context.Background()

	share, created, err := alice.CreateShare(ctx, "agt_share_a", "private")
	if err != nil || !created {
		t.Fatalf("CreateShare = %#v created=%v err=%v", share, created, err)
	}
	if share.ID == "" || share.AgentID != "agt_share_a" || share.Visibility != "private" ||
		share.UserViewCount != 0 || !share.CreatedAt.Equal(clock) || !share.AccessedAt.Equal(clock) ||
		!share.UpdatedAt.Equal(clock) {
		t.Fatalf("created share = %#v", share)
	}
	if share.ShareConfig["seedDefaultGrants"] != true ||
		share.ShareConfig["maxMessagesPerVisitor"] != float64(100) ||
		share.ShareConfig["monthlySpendLimit"] != float64(10) ||
		share.ShareConfig["maxFileStorage"] != float64(512*1024*1024) ||
		share.ShareConfig["tipsEnabled"] != true ||
		share.ShareConfig["deviceAccess"] != "none" ||
		share.ShareConfig["slug"] != "same-slug" {
		t.Fatalf("default config = %#v", share.ShareConfig)
	}

	// Idempotent create returns existing untouched, even when a new visibility is requested.
	again, created, err := alice.CreateShare(ctx, "agt_share_a", "link")
	if err != nil || created || again.ID != share.ID || again.Visibility != "private" {
		t.Fatalf("repeat CreateShare = %#v created=%v err=%v", again, created, err)
	}

	// Global share slug uniqueness: bob's agent has the same slug as alice's share.
	bobShare, created, err := bob.CreateShare(ctx, "agt_share_b", "private")
	if err != nil || !created {
		t.Fatalf("bob CreateShare = %#v created=%v err=%v", bobShare, created, err)
	}
	if _, ok := bobShare.ShareConfig["slug"]; ok {
		t.Fatalf("bob share should not have seeded a taken slug: %#v", bobShare.ShareConfig)
	}
	if _, err := bob.SetShareSlug(ctx, bobShare.ID, strPtr("same-slug")); !errors.Is(err, store.ErrShareSlugConflict) {
		t.Fatalf("taken slug err = %v", err)
	}

	// Reserved agent slug is not seeded; create still succeeds with defaults.
	reserved, created, err := alice.CreateShare(ctx, "agt_share_reserved", "")
	if err != nil || !created || reserved.Visibility != "private" {
		t.Fatalf("reserved share = %#v created=%v err=%v", reserved, created, err)
	}
	if _, ok := reserved.ShareConfig["slug"]; ok {
		t.Fatalf("reserved slug seeded: %#v", reserved.ShareConfig)
	}

	// Visibility and config patch merge; slug key in config patch is ignored.
	clock = clock.Add(time.Minute)
	updated, err := alice.SetShareVisibility(ctx, share.ID, "link")
	if err != nil || updated.Visibility != "link" || !updated.UpdatedAt.Equal(clock) {
		t.Fatalf("SetShareVisibility = %#v err=%v", updated, err)
	}
	updated, err = alice.UpdateShareConfig(ctx, share.ID, map[string]any{
		"maxMessagesPerVisitor": float64(20),
		"slug":                  "smuggled",
	})
	if err != nil || updated.ShareConfig["maxMessagesPerVisitor"] != float64(20) ||
		updated.ShareConfig["slug"] != "same-slug" ||
		updated.ShareConfig["maxFileStorage"] != float64(512*1024*1024) {
		t.Fatalf("UpdateShareConfig = %#v err=%v", updated, err)
	}
	if _, err := alice.SetShareVisibility(ctx, share.ID, "bogus"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility err = %v", err)
	}
	if _, err := alice.SetShareSlug(ctx, share.ID, strPtr("Invalid")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid slug err = %v", err)
	}
	if _, err := alice.SetShareSlug(ctx, share.ID, strPtr("admin")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("reserved slug err = %v", err)
	}
	updated, err = alice.SetShareSlug(ctx, share.ID, strPtr("my-cool-share"))
	if err != nil || updated.ShareConfig["slug"] != "my-cool-share" {
		t.Fatalf("SetShareSlug = %#v err=%v", updated, err)
	}
	cleared, err := alice.SetShareSlug(ctx, share.ID, nil)
	if err != nil {
		t.Fatalf("clear slug err = %v", err)
	}
	if _, ok := cleared.ShareConfig["slug"]; ok {
		t.Fatalf("slug not cleared: %#v", cleared.ShareConfig)
	}

	// Scoped reads/mutations reject cross-user access.
	if _, err := bob.GetShareByID(ctx, share.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetShareByID err = %v", err)
	}
	if _, err := bob.GetShareByAgentID(ctx, "agt_share_a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetShareByAgentID err = %v", err)
	}
	if _, err := bob.UpdateShareConfig(ctx, share.ID, map[string]any{"tipsEnabled": false}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob UpdateShareConfig err = %v", err)
	}
	if _, err := bob.SetShareVisibility(ctx, share.ID, "private"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob SetShareVisibility err = %v", err)
	}
	if _, err := bob.SetShareSlug(ctx, share.ID, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob SetShareSlug err = %v", err)
	}
	if ok, err := bob.DeleteShare(ctx, share.ID); err != nil || ok {
		t.Fatalf("bob DeleteShare = %v, %v", ok, err)
	}
	if got, err := alice.GetShareByID(ctx, share.ID); err != nil || got.ID != share.ID {
		t.Fatalf("alice GetShareByID = %#v, %v", got, err)
	}

	// Access resolution ignores caller scope, lowercases slug lookup, hides trashed agents.
	viewer := store.NewAgentShareStore(pgtest.DB, store.AgentShareStoreOptions{UserID: "viewer"})
	accessRec, err := viewer.GetShareForAccessByID(ctx, share.ID)
	if err != nil || accessRec.Share.ID != share.ID || accessRec.AgentUserID != "alice" ||
		accessRec.AgentWorkspaceID != nil {
		t.Fatalf("GetShareForAccessByID = %#v err=%v", accessRec, err)
	}
	if _, err := alice.SetShareSlug(ctx, share.ID, strPtr("lookup-slug")); err != nil {
		t.Fatalf("set lookup slug: %v", err)
	}
	bySlug, err := viewer.GetShareForAccessBySlugOrID(ctx, "LOOKUP-SLUG")
	if err != nil || bySlug.Share.ID != share.ID {
		t.Fatalf("GetShareForAccessBySlugOrID slug = %#v err=%v", bySlug, err)
	}
	byID, err := viewer.GetShareForAccessBySlugOrID(ctx, share.ID)
	if err != nil || byID.Share.ID != share.ID {
		t.Fatalf("GetShareForAccessBySlugOrID uuid = %#v err=%v", byID, err)
	}
	if _, err := viewer.GetShareForAccessBySlugOrID(ctx, "missing-slug"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing slug err = %v", err)
	}
	execSQL(t, `UPDATE agents SET is_deleted = true WHERE id = $1`, "agt_share_a")
	if _, err := viewer.GetShareForAccessByID(ctx, share.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("trashed agent access err = %v", err)
	}
}

func TestAgentShareStoreGrantsAndDeleteCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertRawAgent(t, "agt_grant", "alice", nil, "public", "grant-agent", false)

	clock := time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC)
	alice := store.NewAgentShareStore(pgtest.DB, store.AgentShareStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	bob := store.NewAgentShareStore(pgtest.DB, store.AgentShareStoreOptions{
		UserID: "bob", Clock: func() time.Time { return clock },
	})
	ctx := context.Background()
	share, _, err := alice.CreateShare(ctx, "agt_grant", "card")
	if err != nil {
		t.Fatalf("create share: %v", err)
	}
	// Revoke unknown grant is a no-op.
	if revoked, err := alice.RevokeGrant(ctx, share.ID, "bob"); err != nil || revoked {
		t.Fatalf("revoke unknown = %v, %v", revoked, err)
	}
	// Grant does not allow cross-scope share access.
	if _, err := bob.GrantDirect(ctx, share.ID, []string{"bob"}, "bob"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob grant err = %v", err)
	}
	if _, err := alice.GrantDirect(ctx, share.ID, nil, "alice"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty grant err = %v", err)
	}
	if _, err := alice.GrantDirect(ctx, share.ID, []string{"ghost"}, "alice"); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("ghost grant err = %v", err)
	}

	granted, err := alice.GrantDirect(ctx, share.ID, []string{"bob", "carol", "bob"}, "alice")
	if err != nil || len(granted) != 2 || granted[0] != "bob" || granted[1] != "carol" {
		t.Fatalf("GrantDirect = %#v err=%v", granted, err)
	}
	if live, err := alice.HasLiveGrant(ctx, share.ID, "bob"); err != nil || !live {
		t.Fatalf("HasLiveGrant bob = %v, %v", live, err)
	}
	if live, err := alice.HasLiveGrant(ctx, share.ID, "ghost-user"); err != nil || live {
		t.Fatalf("HasLiveGrant ghost = %v, %v", live, err)
	}
	if items, total, err := alice.ListGrants(ctx, share.ID, false, 0, 0); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("ListGrants = %#v total %d err=%v", items, total, err)
	}
	// Live grant idempotency keeps source/count.
	if again, err := alice.GrantDirect(ctx, share.ID, []string{"bob"}, "carol"); err != nil || len(again) != 0 {
		t.Fatalf("repeat grant = %#v err=%v", again, err)
	}
	if items, total, err := alice.ListGrants(ctx, share.ID, false, 0, 0); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("ListGrants after repeat total=%d len=%d err=%v", total, len(items), err)
	}
	if source := items0Source(t, alice, share.ID); source["type"] != "direct" || source["grantedBy"] != "alice" {
		t.Fatalf("grant source = %#v", source)
	}
	// Pagination/filters.
	if items, total, err := alice.ListGrants(ctx, share.ID, false, 1, 1); err != nil || total != 2 || len(items) != 1 {
		t.Fatalf("ListGrants page total=%d len=%d err=%v", total, len(items), err)
	}
	if items, total, err := bob.ListGrants(ctx, share.ID, false, 0, 0); !errors.Is(err, store.ErrNotFound) || total != 0 || len(items) != 0 {
		t.Fatalf("bob ListGrants = %#v total %d err=%v", items, total, err)
	}

	// Revoke keeps the row, restores on re-grant, and can list revoked rows.
	clock = clock.Add(time.Minute)
	if revoked, err := alice.RevokeGrant(ctx, share.ID, "bob"); err != nil || !revoked {
		t.Fatalf("RevokeGrant bob = %v, %v", revoked, err)
	}
	if revoked, err := alice.RevokeGrant(ctx, share.ID, "bob"); err != nil || revoked {
		t.Fatalf("second RevokeGrant bob = %v, %v", revoked, err)
	}
	if live, err := alice.HasLiveGrant(ctx, share.ID, "bob"); err != nil || live {
		t.Fatalf("HasLiveGrant after revoke = %v, %v", live, err)
	}
	if items, total, err := alice.ListGrants(ctx, share.ID, false, 0, 0); err != nil || total != 1 || len(items) != 1 || items[0].UserID != "carol" {
		t.Fatalf("live grants after revoke = %#v total %d err=%v", items, total, err)
	}
	if items, total, err := alice.ListGrants(ctx, share.ID, true, 0, 0); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("all grants after revoke = %#v total %d err=%v", items, total, err)
	} else {
		var foundRevoked bool
		for _, item := range items {
			if item.UserID == "bob" {
				foundRevoked = item.RevokedAt != nil && item.RevokedAt.Equal(clock)
			}
		}
		if !foundRevoked {
			t.Fatalf("revoked bob row missing revoked_at: %#v", items)
		}
	}
	restored, err := alice.GrantDirect(ctx, share.ID, []string{"bob"}, "alice")
	if err != nil || len(restored) != 1 || restored[0] != "bob" {
		t.Fatalf("restore grant = %#v err=%v", restored, err)
	}
	if live, err := alice.HasLiveGrant(ctx, share.ID, "bob"); err != nil || !live {
		t.Fatalf("HasLiveGrant after restore = %v, %v", live, err)
	}
	if items, total, err := alice.ListGrants(ctx, share.ID, true, 0, 0); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("grants after restore total=%d err=%v", total, err)
	}
	// Workspace scope rejects cross-workspace share resolution.
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertRawAgent(t, "agt_ws_share", "alice", strPtr(wsOne), "public", "ws-share", false)
	aliceWS := store.NewAgentShareStore(pgtest.DB, store.AgentShareStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: func() time.Time { return clock },
	})
	wsShare, created, err := aliceWS.CreateShare(ctx, "agt_ws_share", "private")
	if err != nil || !created {
		t.Fatalf("ws create share = %#v %v %v", wsShare, created, err)
	}
	aliceWS2 := store.NewAgentShareStore(pgtest.DB, store.AgentShareStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: func() time.Time { return clock },
	})
	if _, err := aliceWS2.GetShareByAgentID(ctx, "agt_ws_share"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ws2 get share err = %v", err)
	}
	if _, err := aliceWS2.UpdateShareConfig(ctx, wsShare.ID, map[string]any{"tipsEnabled": false}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ws2 update share err = %v", err)
	}

	// Delete share cascades grants.
	if deleted, err := alice.DeleteShare(ctx, share.ID); err != nil || !deleted {
		t.Fatalf("DeleteShare = %v, %v", deleted, err)
	}
	if deleted, err := alice.DeleteShare(ctx, share.ID); err != nil || deleted {
		t.Fatalf("second DeleteShare = %v, %v", deleted, err)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_share_grants WHERE share_id = $1::uuid`, share.ID); count != 0 {
		t.Fatalf("cascade grant count = %d", count)
	}
	if _, err := alice.GetShareByID(ctx, share.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetShareByID deleted err = %v", err)
	}
}

func items0Source(t *testing.T, s *store.AgentShareStore, shareID string) map[string]any {
	t.Helper()
	items, _, err := s.ListGrants(context.Background(), shareID, false, 0, 0)
	if err != nil || len(items) == 0 {
		t.Fatalf("list grants: %#v %v", items, err)
	}
	for _, item := range items {
		if item.UserID == "bob" {
			return item.Source
		}
	}
	t.Fatalf("bob grant missing: %#v", items)
	return nil
}
