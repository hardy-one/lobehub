package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentShareHandlerPersonalLifecycleAndAccess(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertRawAgent(t, "agt_api_share_a", "alice", nil, "public", "same-slug", false)
	insertRawAgent(t, "agt_api_share_b", "bob", nil, "public", "same-slug", false)

	clock := time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startResourceServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startResourceServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	dave := startResourceServer(t, pgtest.DB, testActor(t, "dave", ""), opts...)

	created, err := alice.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{
		AgentId: "agt_api_share_a",
	}))
	if err != nil {
		t.Fatalf("CreateAgentShare: %v", err)
	}
	share := created.Msg.GetShare()
	if !created.Msg.GetCreated() || share.GetId() == "" || share.GetAgentId() != "agt_api_share_a" ||
		share.GetVisibility() != "private" || share.GetUserViewCount() != 0 ||
		share.GetCreatedAt().AsTime().Unix() != clock.Unix() ||
		share.GetShareConfig().AsMap()["seedDefaultGrants"] != true ||
		share.GetShareConfig().AsMap()["maxMessagesPerVisitor"] != float64(100) ||
		share.GetShareConfig().AsMap()["monthlySpendLimit"] != float64(10) ||
		share.GetShareConfig().AsMap()["maxFileStorage"] != float64(512*1024*1024) ||
		share.GetShareConfig().AsMap()["tipsEnabled"] != true ||
		share.GetShareConfig().AsMap()["slug"] != "same-slug" {
		t.Fatalf("created share = %#v", share)
	}
	shareID := share.GetId()

	again, err := alice.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{
		AgentId: "agt_api_share_a", Visibility: strPtr("link"),
	}))
	if err != nil || again.Msg.GetCreated() || again.Msg.GetShare().GetId() != shareID ||
		again.Msg.GetShare().GetVisibility() != "private" {
		t.Fatalf("idempotent create = %#v err=%v", again, err)
	}
	bobShareResp, err := bob.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{
		AgentId: "agt_api_share_b", Visibility: strPtr("card"),
	}))
	if err != nil || !bobShareResp.Msg.GetCreated() || bobShareResp.Msg.GetShare().GetVisibility() != "card" {
		t.Fatalf("bob create = %#v err=%v", bobShareResp, err)
	}
	if _, ok := bobShareResp.Msg.GetShare().GetShareConfig().AsMap()["slug"]; ok {
		t.Fatalf("bob share seeded taken slug: %#v", bobShareResp.Msg.GetShare().GetShareConfig().AsMap())
	}
	// Get by share id / agent id and cross-scope isolation.
	if got, err := alice.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{ShareId: strPtr(shareID)})); err != nil || got.Msg.GetShare().GetId() != shareID {
		t.Fatalf("Get by share_id = %#v err=%v", got, err)
	}
	if got, err := alice.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{AgentId: strPtr("agt_api_share_a")})); err != nil || got.Msg.GetShare().GetId() != shareID {
		t.Fatalf("Get by agent_id = %#v err=%v", got, err)
	}
	_, err = alice.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = bob.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{ShareId: strPtr(shareID)}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId: strPtr(shareID), Visibility: strPtr("link"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{AgentId: "agt_api_share_a"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{AgentId: "agt_missing"}))
	requireCode(t, err, connect.CodeNotFound)

	// Update visibility + config merge (slug key ignored) and validation.
	clock = clock.Add(time.Minute)
	updated, err := alice.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId:    strPtr(shareID),
		Visibility: strPtr("link"),
		ShareConfigPatch: mustStruct(t, map[string]any{
			"maxMessagesPerVisitor": 20,
			"slug":                  "smuggled",
		}),
	}))
	if err != nil {
		t.Fatalf("UpdateAgentShare: %v", err)
	}
	upShare := updated.Msg.GetShare()
	if upShare.GetVisibility() != "link" ||
		upShare.GetShareConfig().AsMap()["maxMessagesPerVisitor"] != float64(20) ||
		upShare.GetShareConfig().AsMap()["slug"] != "same-slug" ||
		upShare.GetShareConfig().AsMap()["monthlySpendLimit"] != float64(10) ||
		upShare.GetUpdatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("updated share = %#v", upShare)
	}
	_, err = alice.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{ShareId: strPtr(shareID)}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId: strPtr(shareID), Visibility: strPtr("bogus"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId: shareIDString(shareID), ShareConfigPatch: mustStruct(t, map[string]any{"maxMessagesPerVisitor": -1}),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Slug validation, uniqueness and clearing.
	slugSet, err := alice.shares.UpdateAgentShareSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentShareSlugRequest{
		ShareId: strPtr(shareID),
		Slug:    &agentv1.ResourceNullableString{Value: strPtr("my-share")},
	}))
	if err != nil || slugSet.Msg.GetShare().GetShareConfig().AsMap()["slug"] != "my-share" {
		t.Fatalf("UpdateAgentShareSlug = %#v err=%v", slugSet, err)
	}
	for _, bad := range []string{"Bad", "admin", "ab"} {
		_, err = alice.shares.UpdateAgentShareSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentShareSlugRequest{
			ShareId: strPtr(shareID),
			Slug:    &agentv1.ResourceNullableString{Value: strPtr(bad)},
		}))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	// Use bob's actual share id for slug conflict test.
	bobShareID := bobShareResp.Msg.GetShare().GetId()
	_, err = bob.shares.UpdateAgentShareSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentShareSlugRequest{
		ShareId: strPtr(bobShareID),
		Slug:    &agentv1.ResourceNullableString{Value: strPtr("my-share")},
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = alice.shares.UpdateAgentShareSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentShareSlugRequest{
		ShareId: strPtr(shareID),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	// Keep slug for slug-based access checks; clear later.

	// Grants and revoke lifecycle.
	grantResp, err := alice.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(shareID), UserIds: []string{"bob", "carol"},
	}))
	if err != nil || len(grantResp.Msg.GetGranted()) != 2 || grantResp.Msg.GetShareId() != shareID {
		t.Fatalf("GrantAgentShare = %#v err=%v", grantResp, err)
	}
	repeatGrant, err := alice.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(shareID), UserIds: []string{"bob"},
	}))
	if err != nil || len(repeatGrant.Msg.GetGranted()) != 0 {
		t.Fatalf("repeat grant = %#v err=%v", repeatGrant, err)
	}
	_, err = alice.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(shareID),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(shareID), UserIds: []string{"ghost"},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(shareID), UserIds: []string{"bob"},
	}))
	requireCode(t, err, connect.CodeNotFound)
	listGrants, err := alice.shares.ListAgentShareGrants(ctx, connect.NewRequest(&agentv1.ListAgentShareGrantsRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil || listGrants.Msg.GetTotal() != 2 || len(listGrants.Msg.GetItems()) != 2 {
		t.Fatalf("ListAgentShareGrants = %#v err=%v", listGrants, err)
	}
	for _, item := range listGrants.Msg.GetItems() {
		if item.GetSource().AsMap()["type"] != "direct" || item.GetSource().AsMap()["grantedBy"] != "alice" ||
			item.GetRevokedAt() != nil {
			t.Fatalf("grant item = %#v", item)
		}
	}
	_, err = bob.shares.ListAgentShareGrants(ctx, connect.NewRequest(&agentv1.ListAgentShareGrantsRequest{
		ShareId: strPtr(shareID),
	}))
	requireCode(t, err, connect.CodeNotFound)
	revoked, err := alice.shares.RevokeAgentShareGrant(ctx, connect.NewRequest(&agentv1.RevokeAgentShareGrantRequest{
		ShareId: strPtr(shareID), UserId: "bob",
	}))
	if err != nil || !revoked.Msg.GetRevoked() || revoked.Msg.GetUserId() != "bob" {
		t.Fatalf("RevokeAgentShareGrant = %#v err=%v", revoked, err)
	}
	revokedAgain, err := alice.shares.RevokeAgentShareGrant(ctx, connect.NewRequest(&agentv1.RevokeAgentShareGrantRequest{
		ShareId: strPtr(shareID), UserId: "bob",
	}))
	if err != nil || revokedAgain.Msg.GetRevoked() {
		t.Fatalf("repeat revoke = %#v err=%v", revokedAgain, err)
	}
	_, err = alice.shares.RevokeAgentShareGrant(ctx, connect.NewRequest(&agentv1.RevokeAgentShareGrantRequest{
		ShareId: strPtr(shareID),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	allGrants, err := alice.shares.ListAgentShareGrants(ctx, connect.NewRequest(&agentv1.ListAgentShareGrantsRequest{
		ShareId: strPtr(shareID), IncludeRevoked: true,
	}))
	if err != nil || allGrants.Msg.GetTotal() != 2 || len(allGrants.Msg.GetItems()) != 2 {
		t.Fatalf("all grants = %#v err=%v", allGrants, err)
	}
	foundRevoked := false
	for _, item := range allGrants.Msg.GetItems() {
		if item.GetUserId() == "bob" && item.GetRevokedAt() != nil {
			foundRevoked = true
		}
	}
	if !foundRevoked {
		t.Fatalf("revoked grant missing revoked_at: %#v", allGrants.Msg.GetItems())
	}
	regrant, err := alice.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(shareID), UserIds: []string{"bob"},
	}))
	if err != nil || len(regrant.Msg.GetGranted()) != 1 || regrant.Msg.GetGranted()[0] != "bob" {
		t.Fatalf("regrant = %#v err=%v", regrant, err)
	}

	// Access decisions: owner, link, card grant/deny, private hidden, slug lookup.
	checkOwner, err := alice.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil || !checkOwner.Msg.GetAllowed() || checkOwner.Msg.GetReason() != "owner" || checkOwner.Msg.GetShare().GetId() != shareID {
		t.Fatalf("owner access = %#v err=%v", checkOwner, err)
	}
	checkLink, err := dave.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		SlugOrId: strPtr("my-share"),
	}))
	if err != nil || !checkLink.Msg.GetAllowed() || checkLink.Msg.GetReason() != "link" {
		t.Fatalf("link access = %#v err=%v", checkLink, err)
	}
	_, err = dave.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = dave.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		SlugOrId: strPtr("missing-slug"),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Switch to card visibility.
	_, err = alice.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId: strPtr(shareID), Visibility: strPtr("card"),
	}))
	if err != nil {
		t.Fatalf("set card visibility: %v", err)
	}
	cardGranted, err := bob.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil || !cardGranted.Msg.GetAllowed() || cardGranted.Msg.GetReason() != "card_grant" {
		t.Fatalf("card grantee access = %#v err=%v", cardGranted, err)
	}
	cardDenied, err := dave.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil || cardDenied.Msg.GetAllowed() || cardDenied.Msg.GetReason() != "card_denied" ||
		cardDenied.Msg.GetShare() != nil {
		t.Fatalf("card non-grantee access = %#v err=%v", cardDenied, err)
	}
	_, err = alice.shares.RevokeAgentShareGrant(ctx, connect.NewRequest(&agentv1.RevokeAgentShareGrantRequest{
		ShareId: strPtr(shareID), UserId: "bob",
	}))
	if err != nil {
		t.Fatalf("revoke bob again: %v", err)
	}
	afterRevoke, err := bob.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil || afterRevoke.Msg.GetAllowed() || afterRevoke.Msg.GetReason() != "card_denied" {
		t.Fatalf("revoked grantee access = %#v err=%v", afterRevoke, err)
	}

	// Switch to private: hidden from non-owners, owner still allowed.
	_, err = alice.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId: strPtr(shareID), Visibility: strPtr("private"),
	}))
	if err != nil {
		t.Fatalf("set private: %v", err)
	}
	_, err = bob.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(shareID),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil {
		t.Fatalf("owner private access: %v", err)
	}
	// Clear slug and ensure slug lookup stops resolving.
	cleared, err := alice.shares.UpdateAgentShareSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentShareSlugRequest{
		ShareId: strPtr(shareID),
		Slug:    &agentv1.ResourceNullableString{},
	}))
	if err != nil {
		t.Fatalf("clear slug: %v", err)
	}
	if _, ok := cleared.Msg.GetShare().GetShareConfig().AsMap()["slug"]; ok {
		t.Fatalf("slug not cleared: %#v", cleared.Msg.GetShare().GetShareConfig().AsMap())
	}
	_, err = alice.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		SlugOrId: strPtr("my-share"),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Delete share, cascade grants, and trashed agent access hiding.
	_, err = alice.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(shareID), UserIds: []string{"carol"},
	}))
	if err != nil {
		t.Fatalf("grant carol before delete: %v", err)
	}
	deleted, err := alice.shares.DeleteAgentShare(ctx, connect.NewRequest(&agentv1.DeleteAgentShareRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil || !deleted.Msg.GetDeleted() || deleted.Msg.GetShareId() != shareID {
		t.Fatalf("DeleteAgentShare = %#v err=%v", deleted, err)
	}
	if count := countRowsAPI(t, `SELECT count(*) FROM agent_share_grants WHERE share_id = $1::uuid`, shareID); count != 0 {
		t.Fatalf("cascade grants = %d", count)
	}
	_, err = alice.shares.DeleteAgentShare(ctx, connect.NewRequest(&agentv1.DeleteAgentShareRequest{
		ShareId: strPtr(shareID),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{ShareId: strPtr(shareID)}))
	requireCode(t, err, connect.CodeNotFound)
	execSQL(t, `UPDATE agents SET is_deleted = true WHERE id = $1`, "agt_api_share_b")
	_, err = bob.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(bobShareID),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{ShareId: strPtr(bobShareID)}))
	requireCode(t, err, connect.CodeNotFound)
}

func shareIDString(value string) *string { return &value }

func TestAgentShareHandlerWorkspacePermissions(t *testing.T) {
	resetDatabase(t)
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertUser(t, "eve")
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertWorkspaceMember(t, wsOne, "dave", "admin")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertRawAgent(t, "agt_api_ws_share_a", "alice", strPtr(wsOne), "public", "ws-alice-share", false)
	insertRawAgent(t, "agt_api_ws_share_b", "bob", strPtr(wsOne), "public", "ws-bob-share", false)
	insertRawAgent(t, "agt_api_ws_share2", "alice", strPtr(wsTwo), "public", "ws2-share", false)

	clock := time.Date(2026, 12, 21, 19, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startResourceServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startResourceServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startResourceServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startResourceServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	eve := startResourceServer(t, pgtest.DB, testActor(t, "eve", wsOne), opts...)
	aliceWS2 := startResourceServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	created, err := alice.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{
		AgentId: "agt_api_ws_share_a",
	}))
	if err != nil || created.Msg.GetShare().GetShareConfig().AsMap()["slug"] != "ws-alice-share" {
		t.Fatalf("ws create share = %#v err=%v", created, err)
	}
	shareID := created.Msg.GetShare().GetId()
	// Workspace admin may manage, members can read, viewers cannot write.
	if got, err := bob.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{AgentId: strPtr("agt_api_ws_share_a")})); err != nil || got.Msg.GetShare().GetId() != shareID {
		t.Fatalf("member read share = %#v err=%v", got, err)
	}
	_, err = bob.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId: strPtr(shareID), Visibility: strPtr("link"),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(shareID), UserIds: []string{"bob"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.shares.DeleteAgentShare(ctx, connect.NewRequest(&agentv1.DeleteAgentShareRequest{
		ShareId: strPtr(shareID),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	adminUpdated, err := dave.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId: strPtr(shareID), Visibility: strPtr("link"),
	}))
	if err != nil || adminUpdated.Msg.GetShare().GetVisibility() != "link" {
		t.Fatalf("admin update share = %#v err=%v", adminUpdated, err)
	}
	_, err = carol.shares.UpdateAgentShare(ctx, connect.NewRequest(&agentv1.UpdateAgentShareRequest{
		ShareId: strPtr(shareID), Visibility: strPtr("private"),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carol.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{
		AgentId: "agt_api_ws_share_b",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = eve.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{ShareId: strPtr(shareID)}))
	requireCode(t, err, connect.CodePermissionDenied)
	// Bob owns his own workspace agent and can share it.
	bobShare, err := bob.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{
		AgentId: "agt_api_ws_share_b",
	}))
	if err != nil || !bobShare.Msg.GetCreated() || bobShare.Msg.GetShare().GetShareConfig().AsMap()["slug"] != "ws-bob-share" {
		t.Fatalf("bob own share = %#v err=%v", bobShare, err)
	}
	if _, err := bob.shares.GrantAgentShare(ctx, connect.NewRequest(&agentv1.GrantAgentShareRequest{
		ShareId: strPtr(bobShare.Msg.GetShare().GetId()), UserIds: []string{"alice"},
	})); err != nil {
		t.Fatalf("bob grant = %v", err)
	}
	// Cross-workspace share is not visible.
	_, err = aliceWS2.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{ShareId: strPtr(shareID)}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS2.shares.GetAgentShare(ctx, connect.NewRequest(&agentv1.GetAgentShareRequest{AgentId: strPtr("agt_api_ws_share_a")}))
	requireCode(t, err, connect.CodeNotFound)
	// Non-member user cannot grant even if share resolved publicly? mutation requires scope.
	if _, err := aliceWS2.shares.CreateAgentShare(ctx, connect.NewRequest(&agentv1.CreateAgentShareRequest{
		AgentId: "agt_api_ws_share2",
	})); err != nil {
		t.Fatalf("ws2 own share = %v", err)
	}
	_, err = eve.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil {
		t.Fatalf("link access for member should work: %v", err)
	}
	// Watcher: share access decision works across workspaces for link shares.
	guestServer := startResourceServer(t, pgtest.DB, testActor(t, "eve", ""), opts...)
	guest, err := guestServer.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		ShareId: strPtr(shareID),
	}))
	if err != nil || !guest.Msg.GetAllowed() || guest.Msg.GetReason() != "link" {
		t.Fatalf("personal guest link access = %#v err=%v", guest, err)
	}
}

func TestAgentShareHandlerAuthAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	missing := startResourceServer(t, pgtest.DB, nil)
	_, err := missing.shares.ListAgentShareGrants(ctx, connect.NewRequest(&agentv1.ListAgentShareGrantsRequest{}))
	connectErr := requireCode(t, err, connect.CodeUnauthenticated)
	if connectErr.Message() != "authentication required" {
		t.Fatalf("message = %q", connectErr.Message())
	}
	anonymous := startResourceServer(t, pgtest.DB, testAnonymousActor(t))
	_, err = anonymous.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		SlugOrId: strPtr("x"),
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	nilDB := startResourceServer(t, nil, testActor(t, "alice", ""))
	_, err = nilDB.shares.CheckAgentShareAccess(ctx, connect.NewRequest(&agentv1.CheckAgentShareAccessRequest{
		SlugOrId: strPtr("x"),
	}))
	requireGenericInternal(t, err)
}
