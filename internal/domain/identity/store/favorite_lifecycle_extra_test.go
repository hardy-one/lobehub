package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestFavoriteStoreReorderAndUpdate(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	insertUser(t, "user_2")

	start := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	current := start
	clock := func() time.Time { return current }
	personal := store.NewFavoriteStore(testDB, store.FavoriteStoreOptions{
		UserID: "user_1", Clock: clock,
	})
	other := store.NewFavoriteStore(testDB, store.FavoriteStoreOptions{
		UserID: "user_2", Clock: clock,
	})

	add := func(target string) *store.FavoriteRecord {
		t.Helper()
		rec, err := personal.Add(ctx, store.AddFavoriteParams{
			Type: "agent", TargetID: target, Path: "/agent/" + target, Title: target,
			Icon: ptrString("icon-" + target),
		})
		if err != nil {
			t.Fatalf("Add %s: %v", target, err)
		}
		current = current.Add(time.Second)
		return rec
	}
	first := add("a")
	second := add("b")
	third := add("c")

	// Partial reorder: omitted favorites stay in front, listed ids follow in
	// the requested order, and ids outside the sidebar are ignored.
	current = current.Add(time.Second)
	if err := personal.Reorder(ctx, []string{first.ID, "00000000-0000-0000-0000-000000000000", third.ID}); err != nil {
		t.Fatalf("Reorder: %v", err)
	}
	items, total, err := personal.List(ctx, store.FavoriteListOptions{})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("List after reorder = %+v, total %d, %v", items, total, err)
	}
	if items[0].ID != second.ID || items[1].ID != first.ID || items[2].ID != third.ID {
		t.Fatalf("reordered ids = [%s, %s, %s], want [second, first, third]",
			items[0].ID, items[1].ID, items[2].ID)
	}
	// Reorder does not bump updated_at (baseline reorder only rewrites sort_order).
	if !items[1].UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("reorder bumped updated_at: %v -> %v", first.UpdatedAt, items[1].UpdatedAt)
	}

	// Update partial fields, clear nullable icon, keep sort_order/created_at.
	current = current.Add(time.Minute)
	updated, err := personal.Update(ctx, store.FavoriteUpdateParams{
		ID:    first.ID,
		Title: store.SetOptional("Agent A Updated"),
		Path:  store.SetOptional("/agent/a/new"),
		Icon:  store.ClearOptional[*string](),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title != "Agent A Updated" || updated.Path != "/agent/a/new" ||
		updated.Icon != nil || updated.SortOrder != items[1].SortOrder ||
		!updated.CreatedAt.Equal(first.CreatedAt) || !updated.UpdatedAt.Equal(current) {
		t.Fatalf("updated favorite = %+v", updated)
	}

	// Update set icon after clear.
	current = current.Add(time.Minute)
	icon := "new-icon"
	updated, err = personal.Update(ctx, store.FavoriteUpdateParams{
		ID:   first.ID,
		Icon: store.SetOptional(&icon),
	})
	if err != nil || updated.Icon == nil || *updated.Icon != "new-icon" || updated.Title != "Agent A Updated" {
		t.Fatalf("Update icon = %+v, %v", updated, err)
	}

	// Cross-user / missing updates are NotFound and never mutate the row.
	if _, err := other.Update(ctx, store.FavoriteUpdateParams{
		ID:    first.ID,
		Title: store.SetOptional("hijack"),
	}); !errors.Is(err, store.ErrDataNotFound) {
		t.Fatalf("cross-user Update error = %v, want ErrDataNotFound", err)
	}
	if _, err := personal.Update(ctx, store.FavoriteUpdateParams{
		ID:    "00000000-0000-0000-0000-000000000000",
		Title: store.SetOptional("ghost"),
	}); !errors.Is(err, store.ErrDataNotFound) {
		t.Fatalf("missing Update error = %v, want ErrDataNotFound", err)
	}
	if _, err := personal.Update(ctx, store.FavoriteUpdateParams{ID: first.ID}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("empty Update error = %v, want ErrDataInvalidArgument", err)
	}
	if _, err := personal.Update(ctx, store.FavoriteUpdateParams{
		ID:    first.ID,
		Title: store.SetOptional(""),
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("blank title Update error = %v, want ErrDataInvalidArgument", err)
	}
	if err := personal.Reorder(ctx, []string{"not-a-uuid"}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid Reorder id error = %v, want ErrDataInvalidArgument", err)
	}
}
