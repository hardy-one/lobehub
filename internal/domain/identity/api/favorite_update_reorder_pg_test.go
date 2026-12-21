package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func TestFavoriteHandlerPGReorderAndUpdate(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "other_1")

	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC))
	svc := app.NewFavoriteService(testDB, app.WithFavoriteClock(clock.Now))
	personal := startFavoriteClient(t, svc, testActor(t, "owner_1", ""))
	other := startFavoriteClient(t, svc, testActor(t, "other_1", ""))

	add := func(target string) *identityv1.Favorite {
		t.Helper()
		resp, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
			Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: target,
			Path: "/agent/" + target, Title: target, Icon: sptr("icon-" + target),
		}))
		if err != nil {
			t.Fatalf("AddFavorite %s: %v", target, err)
		}
		clock.Advance(time.Second)
		return resp.Msg.GetFavorite()
	}
	first := add("a")
	second := add("b")
	third := add("c")

	clock.Advance(time.Second)
	if _, err := personal.ReorderFavorites(ctx, connect.NewRequest(&identityv1.ReorderFavoritesRequest{
		Ids: []string{first.GetId(), third.GetId()},
	})); err != nil {
		t.Fatalf("ReorderFavorites: %v", err)
	}
	list, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{}))
	if err != nil || len(list.Msg.GetItems()) != 3 {
		t.Fatalf("ListFavorites after reorder = %+v, %v", list, err)
	}
	items := list.Msg.GetItems()
	if items[0].GetId() != second.GetId() || items[1].GetId() != first.GetId() ||
		items[2].GetId() != third.GetId() {
		t.Fatalf("reordered ids = [%s, %s, %s]",
			items[0].GetId(), items[1].GetId(), items[2].GetId())
	}

	// Cross-user reorder is a no-op on owner_1's sidebar.
	if _, err := other.ReorderFavorites(ctx, connect.NewRequest(&identityv1.ReorderFavoritesRequest{
		Ids: []string{first.GetId()},
	})); err != nil {
		t.Fatalf("other ReorderFavorites: %v", err)
	}
	ownerList, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{}))
	if err != nil || ownerList.Msg.GetItems()[1].GetId() != first.GetId() {
		t.Fatalf("owner ListFavorites mutated by other reorder = %+v, %v", ownerList, err)
	}

	// Update title/path and clear icon.
	clock.Advance(time.Minute)
	updated, err := personal.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
		Id: first.GetId(),
		Value: &identityv1.UpdateFavoriteValue{
			Title: sptr("Agent A Updated"),
			Path:  sptr("/agent/a/new"),
			Icon:  &identityv1.FavoriteStringPatch{},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateFavorite: %v", err)
	}
	fav := updated.Msg.GetFavorite()
	if fav.GetTitle() != "Agent A Updated" || fav.GetPath() != "/agent/a/new" ||
		fav.Icon != nil || fav.GetSortOrder() != int32(1) ||
		!fav.GetCreatedAt().AsTime().Equal(first.GetCreatedAt().AsTime()) ||
		!fav.GetUpdatedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("updated favorite = %+v", fav)
	}

	// Set icon back and ensure title/path stay untouched.
	clock.Advance(time.Minute)
	icon := "new-icon"
	updated, err = personal.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
		Id: first.GetId(),
		Value: &identityv1.UpdateFavoriteValue{
			Icon: &identityv1.FavoriteStringPatch{Value: &icon},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateFavorite icon: %v", err)
	}
	fav = updated.Msg.GetFavorite()
	if fav.GetIcon() != "new-icon" || fav.GetTitle() != "Agent A Updated" || fav.GetPath() != "/agent/a/new" {
		t.Fatalf("updated favorite icon = %+v", fav)
	}

	// Cross-user / missing update NotFound; validation InvalidArgument.
	_, err = other.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
		Id:    first.GetId(),
		Value: &identityv1.UpdateFavoriteValue{Title: sptr("hijack")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = personal.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
		Id:    "00000000-0000-0000-0000-000000000000",
		Value: &identityv1.UpdateFavoriteValue{Title: sptr("ghost")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	for name, call := range map[string]func() error{
		"missing value": func() error {
			_, err := personal.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{Id: first.GetId()}))
			return err
		},
		"empty value": func() error {
			_, err := personal.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
				Id: first.GetId(), Value: &identityv1.UpdateFavoriteValue{},
			}))
			return err
		},
		"invalid uuid": func() error {
			_, err := personal.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
				Id: "not-a-uuid", Value: &identityv1.UpdateFavoriteValue{Title: sptr("x")},
			}))
			return err
		},
		"bad path": func() error {
			_, err := personal.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
				Id: first.GetId(), Value: &identityv1.UpdateFavoriteValue{Path: sptr("//evil")},
			}))
			return err
		},
		"blank title": func() error {
			_, err := personal.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
				Id: first.GetId(), Value: &identityv1.UpdateFavoriteValue{Title: sptr("  ")},
			}))
			return err
		},
		"reorder invalid uuid": func() error {
			_, err := personal.ReorderFavorites(ctx, connect.NewRequest(&identityv1.ReorderFavoritesRequest{
				Ids: []string{"not-a-uuid"},
			}))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			requireCode(t, call(), connect.CodeInvalidArgument)
		})
	}
}
