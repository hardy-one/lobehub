package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func ptrString(value string) *string { return &value }

func TestFavoriteStorePersonalWorkspaceScopeAndIdempotency(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	insertUser(t, "user_2")
	insertWorkspace(t, "ws_1", "user_1")
	insertWorkspace(t, "ws_2", "user_2")
	insertWorkspaceMember(t, "ws_1", "user_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_2", "member", false)

	start := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	current := start
	clock := func() time.Time { return current }
	personal1 := store.NewFavoriteStore(testDB, store.FavoriteStoreOptions{
		UserID: "user_1", Clock: clock,
	})
	ws1 := store.NewFavoriteStore(testDB, store.FavoriteStoreOptions{
		UserID: "user_1", WorkspaceID: ptrString("ws_1"), Clock: clock,
	})
	ws1User2 := store.NewFavoriteStore(testDB, store.FavoriteStoreOptions{
		UserID: "user_2", WorkspaceID: ptrString("ws_1"), Clock: clock,
	})
	personal2 := store.NewFavoriteStore(testDB, store.FavoriteStoreOptions{
		UserID: "user_2", Clock: clock,
	})

	first, err := personal1.Add(ctx, store.AddFavoriteParams{
		Type: "agent", TargetID: "agent_1", Path: "/agent/agent_1", Title: "Agent One",
		Icon: ptrString("🤖"),
	})
	if err != nil {
		t.Fatalf("Add first: %v", err)
	}
	if first.ID == "" || first.UserID != "user_1" || first.WorkspaceID != nil ||
		first.Type != "agent" || first.TargetID != "agent_1" ||
		first.Path != "/agent/agent_1" || first.Title != "Agent One" ||
		first.Icon == nil || *first.Icon != "🤖" || first.SortOrder != 0 ||
		!first.CreatedAt.Equal(start) || !first.AccessedAt.Equal(start) || !first.UpdatedAt.Equal(start) {
		t.Fatalf("first favorite = %+v", first)
	}

	current = current.Add(time.Minute)
	second, err := personal1.Add(ctx, store.AddFavoriteParams{
		Type: "topic", TargetID: "topic_1", Path: "/topic/topic_1", Title: "Topic One",
	})
	if err != nil {
		t.Fatalf("Add second: %v", err)
	}
	if second.SortOrder != -1 || second.Icon != nil || !second.CreatedAt.Equal(current) {
		t.Fatalf("second favorite = %+v", second)
	}

	// Re-adding the same target refreshes the snapshot in place and keeps its
	// id/sort_order/created_at (idempotent upsert).
	current = current.Add(time.Minute)
	refreshed, err := personal1.Add(ctx, store.AddFavoriteParams{
		Type: "agent", TargetID: "agent_1", Path: "/agent/agent_1/new", Title: "Agent One Updated",
		Icon: ptrString("🧠"),
	})
	if err != nil {
		t.Fatalf("Add refreshed: %v", err)
	}
	if refreshed.ID != first.ID || refreshed.SortOrder != first.SortOrder ||
		!refreshed.CreatedAt.Equal(first.CreatedAt) || !refreshed.UpdatedAt.Equal(current) ||
		refreshed.Path != "/agent/agent_1/new" || refreshed.Title != "Agent One Updated" ||
		refreshed.Icon == nil || *refreshed.Icon != "🧠" {
		t.Fatalf("refreshed favorite = %+v (first %+v)", refreshed, first)
	}

	items, total, err := personal1.List(ctx, store.FavoriteListOptions{})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("List = %+v, total %d, %v", items, total, err)
	}
	if items[0].ID != second.ID || items[1].ID != first.ID {
		t.Fatalf("List order = [%s, %s], want [second, first]", items[0].ID, items[1].ID)
	}
	agentType := "agent"
	filtered, filteredTotal, err := personal1.List(ctx, store.FavoriteListOptions{Type: &agentType})
	if err != nil || filteredTotal != 1 || len(filtered) != 1 || filtered[0].ID != first.ID {
		t.Fatalf("List type=agent = %+v, total %d, %v", filtered, filteredTotal, err)
	}
	page, pageTotal, err := personal1.List(ctx, store.FavoriteListOptions{Limit: 1, Offset: 1})
	if err != nil || pageTotal != 2 || len(page) != 1 || page[0].ID != first.ID {
		t.Fatalf("List page = %+v, total %d, %v", page, pageTotal, err)
	}

	checked, err := personal1.Check(ctx, "agent", "agent_1")
	if err != nil || checked == nil || checked.ID != first.ID {
		t.Fatalf("Check existing = %+v, %v", checked, err)
	}
	missing, err := personal1.Check(ctx, "agent", "missing")
	if err != nil || missing != nil {
		t.Fatalf("Check missing = %+v, %v", missing, err)
	}
	count, err := personal1.Count(ctx, nil)
	if err != nil || count != 2 {
		t.Fatalf("Count all = %d, %v", count, err)
	}
	agentCount, err := personal1.Count(ctx, &agentType)
	if err != nil || agentCount != 1 {
		t.Fatalf("Count agent = %d, %v", agentCount, err)
	}

	// Workspace and personal sidebars are separate even for the same user and
	// target; other users in the same workspace never see each other's rows.
	wsRow, err := ws1.Add(ctx, store.AddFavoriteParams{
		Type: "agent", TargetID: "agent_1", Path: "/agent/agent_1", Title: "Workspace Agent",
	})
	if err != nil || wsRow.ID == first.ID || wsRow.WorkspaceID == nil || *wsRow.WorkspaceID != "ws_1" {
		t.Fatalf("workspace Add = %+v, %v", wsRow, err)
	}
	wsRefreshed, err := ws1.Add(ctx, store.AddFavoriteParams{
		Type: "agent", TargetID: "agent_1", Path: "/agent/agent_1/ws", Title: "Workspace Agent Updated",
	})
	if err != nil || wsRefreshed.ID != wsRow.ID || wsRefreshed.SortOrder != wsRow.SortOrder {
		t.Fatalf("workspace idempotent Add = %+v, %v", wsRefreshed, err)
	}
	otherWsRow, err := ws1User2.Add(ctx, store.AddFavoriteParams{
		Type: "agent", TargetID: "agent_1", Path: "/agent/agent_1", Title: "Other Member",
	})
	if err != nil || otherWsRow.ID == wsRow.ID || otherWsRow.UserID != "user_2" {
		t.Fatalf("other member Add = %+v, %v", otherWsRow, err)
	}

	// Removing by id/target is scoped and idempotent.
	if deleted, err := personal2.Remove(ctx, first.ID); err != nil || deleted {
		t.Fatalf("cross-user Remove = %v, %v", deleted, err)
	}
	if deleted, err := personal1.RemoveByTarget(ctx, "topic", "topic_1"); err != nil || !deleted {
		t.Fatalf("RemoveByTarget = %v, %v", deleted, err)
	}
	if deleted, err := personal1.RemoveByTarget(ctx, "topic", "topic_1"); err != nil || deleted {
		t.Fatalf("repeat RemoveByTarget = %v, %v", deleted, err)
	}
	if deleted, err := personal1.Remove(ctx, second.ID); err != nil || deleted {
		t.Fatalf("Remove already removed = %v, %v", deleted, err)
	}
	if deleted, err := personal1.Remove(ctx, first.ID); err != nil || !deleted {
		t.Fatalf("Remove first = %v, %v", deleted, err)
	}
	if count, err := personal1.Count(ctx, nil); err != nil || count != 0 {
		t.Fatalf("Count after remove = %d, %v", count, err)
	}
	// The workspace row survived all personal removals.
	if wsCount, err := ws1.Count(ctx, nil); err != nil || wsCount != 1 {
		t.Fatalf("workspace Count = %d, %v", wsCount, err)
	}

	// Deleting the workspace cascades only its favorites.
	execSQL(t, `DELETE FROM workspaces WHERE id = 'ws_1'`)
	if count := favoriteRowCount(t, "ws_1"); count != 0 {
		t.Fatalf("workspace favorites after cascade = %d, want 0", count)
	}
}

func favoriteRowCount(t *testing.T, workspaceID string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM user_favorites WHERE workspace_id = $1`, workspaceID).Scan(&count); err != nil {
		t.Fatalf("count favorites: %v", err)
	}
	return count
}

func TestFavoriteStoreLimitAndValidation(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "user_1")

	// Fill the sidebar with exactly FAVORITE_LIMIT rows.
	execSQL(t, `INSERT INTO user_favorites
		(user_id, type, target_id, path, title, sort_order)
		SELECT 'user_1', 'agent', 'agent_' || g, '/agent/' || g, 'Agent ' || g, g
		FROM generate_series(1, 1000) AS g`)

	store1 := store.NewFavoriteStore(testDB, store.FavoriteStoreOptions{UserID: "user_1"})
	if _, err := store1.Add(ctx, store.AddFavoriteParams{
		Type: "agent", TargetID: "agent_new", Path: "/agent/new", Title: "New",
	}); !errors.Is(err, store.ErrFavoriteLimitReached) {
		t.Fatalf("Add beyond limit error = %v, want ErrFavoriteLimitReached", err)
	}
	// Refreshing an existing favorite never grows the list.
	refreshed, err := store1.Add(ctx, store.AddFavoriteParams{
		Type: "agent", TargetID: "agent_1", Path: "/agent/1/updated", Title: "Updated",
	})
	if err != nil || refreshed.TargetID != "agent_1" || refreshed.Path != "/agent/1/updated" {
		t.Fatalf("refresh at limit = %+v, %v", refreshed, err)
	}
	if count, err := store1.Count(ctx, nil); err != nil || count != 1000 {
		t.Fatalf("Count at limit = %d, %v", count, err)
	}

	if _, err := store1.Add(ctx, store.AddFavoriteParams{
		Type: "bogus", TargetID: "x", Path: "/x", Title: "x",
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid type error = %v", err)
	}
	if _, err := store1.Remove(ctx, "not-a-uuid"); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid uuid error = %v", err)
	}
	if _, total, err := store1.List(ctx, store.FavoriteListOptions{Limit: 1001}); !errors.Is(err, store.ErrDataInvalidArgument) || total != 0 {
		t.Fatalf("invalid limit error = %v", err)
	}
	if _, _, err := store1.List(ctx, store.FavoriteListOptions{Offset: -1}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("negative offset error = %v", err)
	}

	var nilStore *store.FavoriteStore
	if _, err := nilStore.Add(ctx, store.AddFavoriteParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store error = %v", err)
	}
	emptyUser := store.NewFavoriteStore(testDB, store.FavoriteStoreOptions{})
	if _, err := emptyUser.Count(ctx, nil); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("empty user error = %v", err)
	}
}
