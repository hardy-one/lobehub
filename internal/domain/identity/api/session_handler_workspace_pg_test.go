package api_test

import (
	"testing"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
)

func TestSessionHandlerPGWorkspaceIsolation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "member", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "owner")
	insertWorkspace(t, "ws2", "outsider")
	insertWorkspaceMember(t, "ws1", "owner", "owner", false)
	insertWorkspaceMember(t, "ws1", "member", "member", false)

	ctx := sessionTestContext(t)
	ownerWS := startSessionServer(t, testDB, testActor(t, "owner", "ws1"))
	memberWS := startSessionServer(t, testDB, testActor(t, "member", "ws1"))
	outsiderWS := startSessionServer(t, testDB, testActor(t, "outsider", "ws2"))
	ownerPersonal := startSessionServer(t, testDB, testActor(t, "owner", ""))

	// Workspace creation records workspace_id; personal session records NULL.
	createWorkspaceResp, err := ownerWS.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:      sptr("ssn_ws1"),
		Slug:    sptr("shared"),
		Type:    identityv1.SessionType_SESSION_TYPE_AGENT,
		Session: &identityv1.SessionCreateFields{Title: sptr("Workspace session")},
		Config:  &identityv1.AgentCreateConfig{Title: sptr("Workspace agent"), Tags: []string{}},
	}))
	if err != nil {
		t.Fatalf("create workspace session: %v", err)
	}
	if createWorkspaceResp.Msg.GetSession().GetWorkspaceId() != "ws1" ||
		createWorkspaceResp.Msg.GetSession().GetUserId() != "owner" {
		t.Fatalf("workspace session = %+v", createWorkspaceResp.Msg.GetSession())
	}
	if _, err := ownerPersonal.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:      sptr("ssn_personal"),
		Slug:    sptr("shared"),
		Type:    identityv1.SessionType_SESSION_TYPE_GROUP,
		Session: &identityv1.SessionCreateFields{Title: sptr("Personal session")},
	})); err != nil {
		t.Fatalf("create personal session: %v", err)
	}
	if _, err := outsiderWS.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:   sptr("ssn_ws2"),
		Slug: sptr("other-ws"),
		Type: identityv1.SessionType_SESSION_TYPE_AGENT,
	})); err != nil {
		t.Fatalf("create ws2 session: %v", err)
	}

	// Another member sees the workspace session; personal and cross-workspace
	// scopes are isolated.
	memberDetail, err := memberWS.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_ws1"}))
	if err != nil || memberDetail.Msg.GetDetail().GetSession().GetId() != "ssn_ws1" {
		t.Fatalf("member GetSession = %+v err=%v", memberDetail, err)
	}
	memberList, err := memberWS.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{}))
	if err != nil || len(memberList.Msg.GetItems()) != 1 ||
		memberList.Msg.GetItems()[0].GetSession().GetId() != "ssn_ws1" {
		t.Fatalf("member ListSessions = %+v err=%v", memberList, err)
	}
	if _, err := memberWS.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
		Id:    "ssn_ws1",
		Value: &identityv1.UpdateSessionValue{Title: &identityv1.NullableString{Value: sptr("Member rename")}},
	})); err != nil {
		t.Fatalf("member workspace update: %v", err)
	}

	requireCode(t, func() error {
		_, err := outsiderWS.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_ws1"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := ownerPersonal.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_ws1"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := ownerWS.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_personal"}))
		return err
	}(), connect.CodeNotFound)
	ownerWSDetail, err := ownerWS.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_ws1"}))
	if err != nil || ownerWSDetail.Msg.GetDetail().GetSession().GetTitle() != "Member rename" {
		t.Fatalf("workspace detail after member update = %+v err=%v", ownerWSDetail, err)
	}

	outsiderList, err := outsiderWS.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{}))
	if err != nil || len(outsiderList.Msg.GetItems()) != 1 ||
		outsiderList.Msg.GetItems()[0].GetSession().GetId() != "ssn_ws2" {
		t.Fatalf("outsider list = %+v err=%v", outsiderList, err)
	}
	requireCode(t, func() error {
		_, err := outsiderWS.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
			Id:    "ssn_ws1",
			Value: &identityv1.UpdateSessionValue{Title: &identityv1.NullableString{Value: sptr("hijack")}},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsiderWS.client.DeleteSession(ctx, connect.NewRequest(&identityv1.DeleteSessionRequest{Id: "ssn_ws1"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsiderWS.client.DeleteSession(ctx, connect.NewRequest(&identityv1.DeleteSessionRequest{Id: "ssn_personal"}))
		return err
	}(), connect.CodeNotFound)

	// Request headers claiming another user/workspace cannot override actor
	// scope.
	forgedClient := identityv1connect.NewIdentityServiceClient(ownerWS.h2c, ownerWS.url, withRequestHeaders(map[string]string{
		"X-User-Id":      "outsider",
		"X-Workspace-Id": "ws2",
	}))
	forgedDetail, err := forgedClient.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_ws1"}))
	if err != nil || forgedDetail.Msg.GetDetail().GetSession().GetUserId() != "owner" ||
		forgedDetail.Msg.GetDetail().GetSession().GetWorkspaceId() != "ws1" {
		t.Fatalf("forged header detail = %+v err=%v", forgedDetail, err)
	}
	_, err = forgedClient.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_ws2"}))
	requireCode(t, err, connect.CodeNotFound)

	// DeleteAll only clears the actor's workspace scope.
	deleteAllResp, err := ownerWS.client.DeleteAllSessions(ctx, connect.NewRequest(&identityv1.DeleteAllSessionsRequest{}))
	if err != nil {
		t.Fatalf("workspace DeleteAllSessions: %v", err)
	}
	if deleteAllResp.Msg.GetDeleted() != 1 {
		t.Fatalf("workspace DeleteAllSessions deleted = %d, want 1", deleteAllResp.Msg.GetDeleted())
	}
	if got := countSessionRows(t, `SELECT count(*) FROM sessions WHERE workspace_id = 'ws1'`); got != 0 {
		t.Fatalf("workspace sessions survived DeleteAll: %d", got)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM agents WHERE workspace_id = 'ws1'`); got != 0 {
		t.Fatalf("workspace agents survived DeleteAll: %d", got)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM sessions WHERE id = 'ssn_personal'`); got != 1 {
		t.Fatalf("personal session removed by workspace DeleteAll")
	}
	if got := countSessionRows(t, `SELECT count(*) FROM sessions WHERE id = 'ssn_ws2'`); got != 1 {
		t.Fatalf("other workspace session removed by workspace DeleteAll")
	}
}
