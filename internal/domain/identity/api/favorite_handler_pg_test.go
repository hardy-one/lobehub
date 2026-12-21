package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func TestFavoriteHandlerPGPersonalWorkspaceIdempotencyAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "other_1")
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "other_1", "member", false)

	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	svc := app.NewFavoriteService(testDB, app.WithFavoriteClock(clock.Now))
	personal := startFavoriteClient(t, svc, testActor(t, "owner_1", ""))
	workspace := startFavoriteClient(t, svc, testActor(t, "owner_1", "ws_1"))
	other := startFavoriteClient(t, svc, testActor(t, "other_1", ""))

	longTitle := strings.Repeat("a", 600)
	added, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
		Type:     identityv1.FavoriteType_FAVORITE_TYPE_AGENT,
		TargetId: "agent_1",
		Path:     "/agent/agent_1",
		Title:    "  " + longTitle + "  ",
		Icon:     sptr("🤖"),
	}))
	if err != nil {
		t.Fatalf("AddFavorite: %v", err)
	}
	fav := added.Msg.GetFavorite()
	if fav == nil || fav.GetId() == "" || fav.GetUserId() != "owner_1" || fav.WorkspaceId != nil ||
		fav.GetType() != identityv1.FavoriteType_FAVORITE_TYPE_AGENT ||
		fav.GetTargetId() != "agent_1" || fav.GetPath() != "/agent/agent_1" ||
		fav.GetTitle() != strings.Repeat("a", 512) || fav.GetIcon() != "🤖" ||
		fav.GetSortOrder() != 0 || !fav.GetCreatedAt().AsTime().Equal(clock.Now()) ||
		!fav.GetUpdatedAt().AsTime().Equal(clock.Now()) ||
		!fav.GetAccessedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("added favorite = %+v", fav)
	}

	// Re-adding the same target refreshes in place (idempotent) and preserves
	// id, sort_order and created_at.
	clock.Advance(time.Minute)
	refreshedResp, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
		Type:     identityv1.FavoriteType_FAVORITE_TYPE_AGENT,
		TargetId: "agent_1",
		Path:     "/agent/agent_1/updated",
		Title:    "Updated Agent",
	}))
	if err != nil {
		t.Fatalf("AddFavorite refresh: %v", err)
	}
	refreshed := refreshedResp.Msg.GetFavorite()
	if refreshed.GetId() != fav.GetId() || refreshed.GetSortOrder() != fav.GetSortOrder() ||
		!refreshed.GetCreatedAt().AsTime().Equal(fav.GetCreatedAt().AsTime()) ||
		!refreshed.GetUpdatedAt().AsTime().Equal(clock.Now()) ||
		refreshed.GetPath() != "/agent/agent_1/updated" || refreshed.GetTitle() != "Updated Agent" ||
		refreshed.Icon != nil {
		t.Fatalf("refreshed favorite = %+v", refreshed)
	}

	clock.Advance(time.Minute)
	secondResp, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
		Type:     identityv1.FavoriteType_FAVORITE_TYPE_TOPIC,
		TargetId: "topic_1",
		Path:     "/topic/topic_1",
		Title:    "Topic One",
	}))
	if err != nil {
		t.Fatalf("AddFavorite second: %v", err)
	}
	second := secondResp.Msg.GetFavorite()
	if second.GetSortOrder() != -1 {
		t.Fatalf("second sortOrder = %d, want -1", second.GetSortOrder())
	}

	list, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{}))
	if err != nil || len(list.Msg.GetItems()) != 2 || list.Msg.GetTotalCount() != 2 {
		t.Fatalf("ListFavorites = %+v, %v", list, err)
	}
	items := list.Msg.GetItems()
	if items[0].GetId() != second.GetId() || items[1].GetId() != fav.GetId() {
		t.Fatalf("ListFavorites order = [%s, %s]", items[0].GetId(), items[1].GetId())
	}
	agentType := identityv1.FavoriteType_FAVORITE_TYPE_AGENT
	filtered, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{
		Type: &agentType, Limit: i32ptr(1), Offset: i32ptr(0),
	}))
	if err != nil || filtered.Msg.GetTotalCount() != 1 || len(filtered.Msg.GetItems()) != 1 ||
		filtered.Msg.GetItems()[0].GetId() != fav.GetId() {
		t.Fatalf("ListFavorites filtered = %+v, %v", filtered, err)
	}
	page, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{
		Limit: i32ptr(1), Offset: i32ptr(1),
	}))
	if err != nil || page.Msg.GetTotalCount() != 2 || len(page.Msg.GetItems()) != 1 ||
		page.Msg.GetItems()[0].GetId() != fav.GetId() {
		t.Fatalf("ListFavorites page = %+v, %v", page, err)
	}

	check, err := personal.CheckFavorite(ctx, connect.NewRequest(&identityv1.CheckFavoriteRequest{
		Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "agent_1",
	}))
	if err != nil || !check.Msg.GetExists() || check.Msg.GetFavorite().GetId() != fav.GetId() {
		t.Fatalf("CheckFavorite existing = %+v, %v", check, err)
	}
	missing, err := personal.CheckFavorite(ctx, connect.NewRequest(&identityv1.CheckFavoriteRequest{
		Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "missing",
	}))
	if err != nil || missing.Msg.GetExists() || missing.Msg.Favorite != nil {
		t.Fatalf("CheckFavorite missing = %+v, %v", missing, err)
	}
	countAll, err := personal.CountFavorites(ctx, connect.NewRequest(&identityv1.CountFavoritesRequest{}))
	if err != nil || countAll.Msg.GetCount() != 2 {
		t.Fatalf("CountFavorites all = %+v, %v", countAll, err)
	}
	countAgent, err := personal.CountFavorites(ctx, connect.NewRequest(&identityv1.CountFavoritesRequest{Type: &agentType}))
	if err != nil || countAgent.Msg.GetCount() != 1 {
		t.Fatalf("CountFavorites agent = %+v, %v", countAgent, err)
	}

	// Cross-user isolation: other_1 cannot see, check, count or remove owner_1's rows.
	otherList, err := other.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{}))
	if err != nil || len(otherList.Msg.GetItems()) != 0 || otherList.Msg.GetTotalCount() != 0 {
		t.Fatalf("other ListFavorites = %+v, %v", otherList, err)
	}
	otherRemove, err := other.RemoveFavorite(ctx, connect.NewRequest(&identityv1.RemoveFavoriteRequest{Id: fav.GetId()}))
	if err != nil || otherRemove.Msg.GetDeleted() {
		t.Fatalf("other RemoveFavorite = %+v, %v", otherRemove, err)
	}

	// Workspace sidebar is separate from personal for the same user/target.
	wsAdded, err := workspace.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
		Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "agent_1",
		Path: "/agent/agent_1", Title: "Workspace Favorite",
	}))
	if err != nil {
		t.Fatalf("workspace AddFavorite: %v", err)
	}
	wsFav := wsAdded.Msg.GetFavorite()
	if wsFav.GetId() == fav.GetId() || wsFav.WorkspaceId == nil || wsFav.GetWorkspaceId() != "ws_1" {
		t.Fatalf("workspace favorite = %+v", wsFav)
	}
	if wsList, err := workspace.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{})); err != nil ||
		wsList.Msg.GetTotalCount() != 1 || wsList.Msg.GetItems()[0].GetId() != wsFav.GetId() {
		t.Fatalf("workspace ListFavorites = %+v, %v", wsList, err)
	}
	if pList, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{})); err != nil ||
		pList.Msg.GetTotalCount() != 2 {
		t.Fatalf("personal ListFavorites after workspace add = %+v, %v", pList, err)
	}

	// Removal is idempotent and scoped to the caller's sidebar.
	removedByTarget, err := personal.RemoveFavoriteByTarget(ctx, connect.NewRequest(&identityv1.RemoveFavoriteByTargetRequest{
		Type: identityv1.FavoriteType_FAVORITE_TYPE_TOPIC, TargetId: "topic_1",
	}))
	if err != nil || !removedByTarget.Msg.GetDeleted() {
		t.Fatalf("RemoveFavoriteByTarget = %+v, %v", removedByTarget, err)
	}
	removedByTargetAgain, err := personal.RemoveFavoriteByTarget(ctx, connect.NewRequest(&identityv1.RemoveFavoriteByTargetRequest{
		Type: identityv1.FavoriteType_FAVORITE_TYPE_TOPIC, TargetId: "topic_1",
	}))
	if err != nil || removedByTargetAgain.Msg.GetDeleted() {
		t.Fatalf("repeat RemoveFavoriteByTarget = %+v, %v", removedByTargetAgain, err)
	}
	removedByID, err := personal.RemoveFavorite(ctx, connect.NewRequest(&identityv1.RemoveFavoriteRequest{Id: fav.GetId()}))
	if err != nil || !removedByID.Msg.GetDeleted() {
		t.Fatalf("RemoveFavorite = %+v, %v", removedByID, err)
	}
	removedAgain, err := personal.RemoveFavorite(ctx, connect.NewRequest(&identityv1.RemoveFavoriteRequest{Id: fav.GetId()}))
	if err != nil || removedAgain.Msg.GetDeleted() {
		t.Fatalf("repeat RemoveFavorite = %+v, %v", removedAgain, err)
	}
	if finalCount, err := personal.CountFavorites(ctx, connect.NewRequest(&identityv1.CountFavoritesRequest{})); err != nil ||
		finalCount.Msg.GetCount() != 0 {
		t.Fatalf("personal final count = %+v, %v", finalCount, err)
	}
	// Workspace row survived personal removals.
	if wsCount, err := workspace.CountFavorites(ctx, connect.NewRequest(&identityv1.CountFavoritesRequest{})); err != nil ||
		wsCount.Msg.GetCount() != 1 {
		t.Fatalf("workspace final count = %+v, %v", wsCount, err)
	}
}

func TestFavoriteHandlerPGValidationMembershipAndLimit(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "outsider_1")
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)

	ctx := sessionTestContext(t)
	svc := app.NewFavoriteService(testDB)
	personal := startFavoriteClient(t, svc, testActor(t, "owner_1", ""))
	outsiderWs := startFavoriteClient(t, svc, testActor(t, "outsider_1", "ws_1"))

	if _, err := outsiderWs.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{})); err == nil {
		t.Fatal("non-member workspace ListFavorites succeeded")
	} else {
		connectErr := requireCode(t, err, connect.CodePermissionDenied)
		if connectErr.Message() != "workspace membership required" {
			t.Fatalf("non-member message = %q", connectErr.Message())
		}
	}

	validationCases := []struct {
		name string
		call func() error
	}{
		{"unspecified type", func() error {
			_, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
				TargetId: "a", Path: "/a", Title: "A",
			}))
			return err
		}},
		{"relative path", func() error {
			_, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
				Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "a", Path: "agent/a", Title: "A",
			}))
			return err
		}},
		{"protocol-relative path", func() error {
			_, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
				Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "a", Path: "//evil.example/a", Title: "A",
			}))
			return err
		}},
		{"blank title", func() error {
			_, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
				Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "a", Path: "/a", Title: "   ",
			}))
			return err
		}},
		{"missing target", func() error {
			_, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
				Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, Path: "/a", Title: "A",
			}))
			return err
		}},
		{"invalid remove uuid", func() error {
			_, err := personal.RemoveFavorite(ctx, connect.NewRequest(&identityv1.RemoveFavoriteRequest{Id: "not-a-uuid"}))
			return err
		}},
		{"list limit zero", func() error {
			_, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{Limit: i32ptr(0)}))
			return err
		}},
		{"list limit over cap", func() error {
			_, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{Limit: i32ptr(1001)}))
			return err
		}},
		{"list negative offset", func() error {
			_, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{Offset: i32ptr(-1)}))
			return err
		}},
		{"list unspecified type", func() error {
			unspecified := identityv1.FavoriteType_FAVORITE_TYPE_UNSPECIFIED
			_, err := personal.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{Type: &unspecified}))
			return err
		}},
		{"check unspecified type", func() error {
			_, err := personal.CheckFavorite(ctx, connect.NewRequest(&identityv1.CheckFavoriteRequest{TargetId: "a"}))
			return err
		}},
		{"remove by target unspecified type", func() error {
			_, err := personal.RemoveFavoriteByTarget(ctx, connect.NewRequest(&identityv1.RemoveFavoriteByTargetRequest{TargetId: "a"}))
			return err
		}},
	}
	for _, tc := range validationCases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}

	// Filling the sidebar to the limit makes adding a new target reject with
	// the baseline message, while refreshing an existing target still works.
	execSQL(t, `INSERT INTO user_favorites
		(user_id, type, target_id, path, title, sort_order)
		SELECT 'owner_1', 'agent', 'agent_' || g, '/agent/' || g, 'Agent ' || g, g
		FROM generate_series(1, 1000) AS g`)
	_, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
		Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "agent_new",
		Path: "/agent/new", Title: "New",
	}))
	connectErr := requireCode(t, err, connect.CodeInvalidArgument)
	if connectErr.Message() != "A sidebar holds at most 1000 favorites" {
		t.Fatalf("limit message = %q", connectErr.Message())
	}
	refresh, err := personal.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
		Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "agent_1",
		Path: "/agent/1/updated", Title: "Updated",
	}))
	if err != nil || refresh.Msg.GetFavorite().GetPath() != "/agent/1/updated" {
		t.Fatalf("refresh at limit = %+v, %v", refresh, err)
	}
}
