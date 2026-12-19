package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
)

func countSessionRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(sessionTestContext(t), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query failed: %v\nquery: %s", err, query)
	}
	return count
}

func insertSessionTopic(t *testing.T, id, sessionID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO topics (id, session_id, user_id) VALUES ($1, $2, $3)`, id, sessionID, userID)
}

func insertSessionMessage(t *testing.T, id, sessionID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO messages (id, role, user_id, session_id) VALUES ($1, 'user', $2, $3)`,
		id, userID, sessionID)
}

func TestSessionHandlerPGSessionLifecyclePersonalScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "u1")
	insertUser(t, "u2")
	ctx := sessionTestContext(t)
	server1 := startSessionServer(t, testDB, testActor(t, "u1", ""))
	server2 := startSessionServer(t, testDB, testActor(t, "u2", ""))

	// A folder linked to the first session.
	privateVisibility := identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE
	groupResp, err := server1.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name:       "Folder A",
		Sort:       i32ptr(5),
		Visibility: &privateVisibility,
	}))
	if err != nil {
		t.Fatalf("CreateSessionGroup: %v", err)
	}
	group := groupResp.Msg.GetGroup()
	if group.GetId() == "" || group.GetName() != "Folder A" || group.GetSort() != 5 ||
		group.GetVisibility() != identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE ||
		group.GetUserId() != "u1" || group.GetWorkspaceId() != "" {
		t.Fatalf("created group = %+v", group)
	}
	groupID := group.GetId()

	// Full agent session creation maps session fields, agent config JSON and
	// links the generated agent.
	pinned := true
	createResp, err := server1.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:   sptr("ssn_a"),
		Slug: sptr("alpha"),
		Type: identityv1.SessionType_SESSION_TYPE_AGENT,
		Session: &identityv1.SessionCreateFields{
			Title:           sptr("Session A"),
			Description:     sptr("desc"),
			Avatar:          sptr("session-avatar"),
			BackgroundColor: sptr("#000000"),
			GroupId:         &groupID,
			ClientId:        sptr("client-a"),
			Pinned:          &pinned,
		},
		Config: &identityv1.AgentCreateConfig{
			Title:            sptr("Agent A"),
			Description:      sptr("agent desc"),
			Tags:             []string{"tag1", "tag2"},
			Avatar:           sptr("agent-avatar"),
			BackgroundColor:  sptr("#ffffff"),
			Model:            sptr("gpt-4o"),
			Params:           mustStruct(t, map[string]any{"top_p": 0.9}),
			SystemRole:       sptr("be helpful"),
			Provider:         sptr("openai"),
			Plugins:          mustValue(t, []any{map[string]any{"name": "plugin-a"}}),
			OpeningMessage:   sptr("hello"),
			OpeningQuestions: []string{"q1", "q2"},
			Tts:              mustStruct(t, map[string]any{"voice": "alloy"}),
			ChatConfig:       mustStruct(t, map[string]any{"temperature": 0.5}),
			FewShots:         mustValue(t, []any{map[string]any{"role": "user"}}),
			EditorData:       mustValue(t, map[string]any{"mode": "rich"}),
			MarketIdentifier: sptr("market-1"),
		},
	}))
	if err != nil {
		t.Fatalf("CreateSession agent: %v", err)
	}
	created := createResp.Msg.GetSession()
	if created.GetId() != "ssn_a" || created.GetSlug() != "alpha" ||
		created.GetType() != identityv1.SessionType_SESSION_TYPE_AGENT ||
		created.GetUserId() != "u1" || created.GetWorkspaceId() != "" ||
		created.GetTitle() != "Session A" || created.GetDescription() != "desc" ||
		created.GetAvatar() != "session-avatar" || created.GetBackgroundColor() != "#000000" ||
		created.GetGroupId() != groupID || created.GetClientId() != "client-a" || !created.GetPinned() {
		t.Fatalf("created session = %+v", created)
	}
	if created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil || created.GetAccessedAt() == nil {
		t.Fatalf("created timestamps missing: %+v", created)
	}

	// Slug probe returns the existing session without creating a new agent.
	probeResp, err := server1.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:   sptr("ssn_probe"),
		Slug: sptr("alpha"),
		Type: identityv1.SessionType_SESSION_TYPE_AGENT,
	}))
	if err != nil {
		t.Fatalf("CreateSession slug probe: %v", err)
	}
	if probeResp.Msg.GetSession().GetId() != "ssn_a" {
		t.Fatalf("slug probe returned %q, want ssn_a", probeResp.Msg.GetSession().GetId())
	}
	if got := countSessionRows(t, `SELECT count(*) FROM agents WHERE user_id = 'u1'`); got != 1 {
		t.Fatalf("slug probe inserted an extra agent: %d", got)
	}

	// Group session creates only the session shell.
	groupSessionResp, err := server1.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:      sptr("ssn_b"),
		Slug:    sptr("beta"),
		Type:    identityv1.SessionType_SESSION_TYPE_GROUP,
		Session: &identityv1.SessionCreateFields{Title: sptr("Group shell")},
	}))
	if err != nil {
		t.Fatalf("CreateSession group: %v", err)
	}
	if groupSessionResp.Msg.GetSession().GetType() != identityv1.SessionType_SESSION_TYPE_GROUP ||
		groupSessionResp.Msg.GetSession().GetTitle() != "Group shell" {
		t.Fatalf("group session = %+v", groupSessionResp.Msg.GetSession())
	}
	if got := countSessionRows(t, `SELECT count(*) FROM agents_to_sessions WHERE session_id = 'ssn_b'`); got != 0 {
		t.Fatalf("group session created %d links", got)
	}

	// Default agent session without explicit config.
	defaultResp, err := server1.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:   sptr("ssn_c"),
		Slug: sptr("gamma"),
		Type: identityv1.SessionType_SESSION_TYPE_AGENT,
	}))
	if err != nil {
		t.Fatalf("CreateSession default agent: %v", err)
	}
	if defaultResp.Msg.GetSession().GetId() != "ssn_c" {
		t.Fatalf("default session = %+v", defaultResp.Msg.GetSession())
	}

	// Detail by slug maps linked agent JSON, group and nullable fields.
	detailResp, err := server1.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "alpha"}))
	if err != nil {
		t.Fatalf("GetSession by slug: %v", err)
	}
	detail := detailResp.Msg.GetDetail()
	if detail.GetSession().GetId() != "ssn_a" || detail.GetAgent() == nil || detail.GetGroup() == nil {
		t.Fatalf("detail = %+v", detail)
	}
	agent := detail.GetAgent()
	if agent.GetId() == "" || agent.GetTitle() != "Agent A" || agent.GetModel() != "gpt-4o" ||
		agent.GetProvider() != "openai" || agent.GetSystemRole() != "be helpful" ||
		agent.GetOpeningMessage() != "hello" || agent.GetMarketIdentifier() != "market-1" ||
		len(agent.GetTags()) != 2 || agent.GetTags()[0] != "tag1" ||
		len(agent.GetOpeningQuestions()) != 2 ||
		agent.GetParams().AsMap()["top_p"] != 0.9 ||
		agent.GetChatConfig().AsMap()["temperature"] != 0.5 ||
		agent.GetTts().AsMap()["voice"] != "alloy" ||
		agent.GetPlugins() == nil || agent.GetFewShots() == nil || agent.GetEditorData() == nil ||
		agent.GetVisibility() != identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PUBLIC {
		t.Fatalf("agent detail = %+v", agent)
	}
	if detail.GetGroup().GetId() != groupID || detail.GetGroup().GetName() != "Folder A" {
		t.Fatalf("detail group = %+v", detail.GetGroup())
	}
	if detail.GetAgent().DeletedAt != nil || detail.GetAgent().IsDeleted != nil {
		t.Fatalf("fresh agent should have unset deleted columns: %+v", detail.GetAgent())
	}

	// Group shell detail has no linked agent; missing and cross-user rows are
	// NotFound.
	shellDetail, err := server1.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_b"}))
	if err != nil {
		t.Fatalf("GetSession group shell: %v", err)
	}
	if shellDetail.Msg.GetDetail().GetAgent() != nil || shellDetail.Msg.GetDetail().GetGroup() != nil {
		t.Fatalf("group shell detail = %+v", shellDetail.Msg.GetDetail())
	}
	requireCode(t, func() error {
		_, err := server1.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "missing"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server2.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_a"}))
		return err
	}(), connect.CodeNotFound)

	// List default, pagination and relation mapping.
	listResp, err := server1.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{}))
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(listResp.Msg.GetItems()) != 3 {
		t.Fatalf("ListSessions returned %d items, want 3", len(listResp.Msg.GetItems()))
	}
	byID := map[string]*identityv1.SessionWithRelations{}
	for _, item := range listResp.Msg.GetItems() {
		byID[item.GetSession().GetId()] = item
	}
	if byID["ssn_a"].GetGroup() == nil || byID["ssn_a"].GetGroup().GetId() != groupID ||
		len(byID["ssn_a"].GetAgents()) != 1 {
		t.Fatalf("list ssn_a = %+v", byID["ssn_a"])
	}
	if len(byID["ssn_b"].GetAgents()) != 0 || byID["ssn_c"].GetSession().GetId() != "ssn_c" {
		t.Fatalf("list relation mapping unexpected: %+v", byID)
	}
	pageOne, err := server1.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{
		Current:  i32ptr(0),
		PageSize: i32ptr(2),
	}))
	if err != nil || len(pageOne.Msg.GetItems()) != 2 {
		t.Fatalf("ListSessions page 1 = %+v err=%v", pageOne, err)
	}
	pageTwo, err := server1.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{
		Current:  i32ptr(1),
		PageSize: i32ptr(2),
	}))
	if err != nil || len(pageTwo.Msg.GetItems()) != 1 {
		t.Fatalf("ListSessions page 2 = %+v err=%v", pageTwo, err)
	}
	if pageOne.Msg.GetItems()[0].GetSession().GetId() == pageTwo.Msg.GetItems()[0].GetSession().GetId() {
		t.Fatalf("pagination overlapped: %+v / %+v", pageOne.Msg.GetItems(), pageTwo.Msg.GetItems())
	}
	hasMore, err := server1.client.HasMoreThanNSessions(ctx, connect.NewRequest(&identityv1.HasMoreThanNSessionsRequest{N: 2}))
	if err != nil || !hasMore.Msg.GetHasMore() {
		t.Fatalf("HasMoreThanN(2) = %+v err=%v", hasMore, err)
	}
	hasMore, err = server1.client.HasMoreThanNSessions(ctx, connect.NewRequest(&identityv1.HasMoreThanNSessionsRequest{N: 3}))
	if err != nil || hasMore.Msg.GetHasMore() {
		t.Fatalf("HasMoreThanN(3) = %+v err=%v", hasMore, err)
	}
	crossList, err := server2.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{}))
	if err != nil || len(crossList.Msg.GetItems()) != 0 {
		t.Fatalf("cross-user ListSessions = %+v err=%v", crossList, err)
	}

	// Inbox creation is idempotent and excluded from list queries but counted
	// by HasMoreThanN.
	inboxResp, err := server1.client.CreateInboxSession(ctx, connect.NewRequest(&identityv1.CreateInboxSessionRequest{
		Config: &identityv1.AgentCreateConfig{Title: sptr("Inbox")},
	}))
	if err != nil {
		t.Fatalf("CreateInboxSession: %v", err)
	}
	if inboxResp.Msg.GetSession().GetSlug() != "inbox" || inboxResp.Msg.GetSession().GetId() == "" {
		t.Fatalf("inbox = %+v", inboxResp.Msg.GetSession())
	}
	inboxAgain, err := server1.client.CreateInboxSession(ctx, connect.NewRequest(&identityv1.CreateInboxSessionRequest{}))
	if err != nil || inboxAgain.Msg.GetSession().GetId() != inboxResp.Msg.GetSession().GetId() {
		t.Fatalf("second CreateInboxSession = %+v err=%v", inboxAgain, err)
	}
	inboxList, err := server1.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{}))
	if err != nil || len(inboxList.Msg.GetItems()) != 3 {
		t.Fatalf("inbox leaked into ListSessions: %+v err=%v", inboxList, err)
	}
	hasMore, err = server1.client.HasMoreThanNSessions(ctx, connect.NewRequest(&identityv1.HasMoreThanNSessionsRequest{N: 3}))
	if err != nil || !hasMore.Msg.GetHasMore() {
		t.Fatalf("inbox should count for HasMoreThanN: %+v err=%v", hasMore, err)
	}

	// Update: set/clear nullable fields, explicit timestamp, and isolation.
	fixedUpdatedAt := time.Date(2026, 12, 19, 9, 30, 0, 123000000, time.UTC)
	updateResp, err := server1.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
		Id: "ssn_a",
		Value: &identityv1.UpdateSessionValue{
			Title:       &identityv1.NullableString{Value: sptr("Renamed")},
			Description: &identityv1.NullableString{},
			GroupId:     &identityv1.NullableString{Value: &groupID},
			ClientId:    &identityv1.NullableString{},
			Pinned:      &identityv1.NullableBool{Value: bptr(false)},
			UpdatedAt:   timestamppb.New(fixedUpdatedAt),
		},
	}))
	if err != nil {
		t.Fatalf("UpdateSession: %v", err)
	}
	updated := updateResp.Msg.GetSession()
	if updated.GetTitle() != "Renamed" || updated.Description != nil ||
		updated.GetGroupId() != groupID || updated.ClientId != nil || updated.GetPinned() ||
		!updated.GetUpdatedAt().AsTime().Equal(fixedUpdatedAt) || updated.GetAvatar() != "session-avatar" {
		t.Fatalf("updated session = %+v", updated)
	}
	if updated.GetGroupId() != groupID {
		t.Fatalf("group id not set: %+v", updated)
	}
	clearGroupResp, err := server1.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
		Id:    "ssn_a",
		Value: &identityv1.UpdateSessionValue{GroupId: &identityv1.NullableString{}},
	}))
	if err != nil || clearGroupResp.Msg.GetSession().GroupId != nil {
		t.Fatalf("clear group = %+v err=%v", clearGroupResp, err)
	}
	requireCode(t, func() error {
		_, err := server1.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
			Id:    "ssn_a",
			Value: &identityv1.UpdateSessionValue{},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := server2.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
			Id:    "ssn_a",
			Value: &identityv1.UpdateSessionValue{Title: &identityv1.NullableString{Value: sptr("hijack")}},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server1.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
			Id:    "missing",
			Value: &identityv1.UpdateSessionValue{Title: &identityv1.NullableString{Value: sptr("x")}},
		}))
		return err
	}(), connect.CodeNotFound)

	// Single delete returns orphaned agents and enforces ownership.
	defaultDetail, err := server1.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_c"}))
	if err != nil || defaultDetail.Msg.GetDetail().GetAgent() == nil {
		t.Fatalf("default detail = %+v err=%v", defaultDetail, err)
	}
	defaultAgentID := defaultDetail.Msg.GetDetail().GetAgent().GetId()
	deleteResp, err := server1.client.DeleteSession(ctx, connect.NewRequest(&identityv1.DeleteSessionRequest{Id: "ssn_c"}))
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if deleteResp.Msg.GetDeleted() != 1 || len(deleteResp.Msg.GetOrphanedAgentIds()) != 1 ||
		deleteResp.Msg.GetOrphanedAgentIds()[0] != defaultAgentID {
		t.Fatalf("delete response = %+v", deleteResp.Msg)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM agents WHERE id = $1`, defaultAgentID); got != 0 {
		t.Fatalf("orphaned agent survived delete: %d", got)
	}
	requireCode(t, func() error {
		_, err := server1.client.DeleteSession(ctx, connect.NewRequest(&identityv1.DeleteSessionRequest{Id: "ssn_c"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server2.client.DeleteSession(ctx, connect.NewRequest(&identityv1.DeleteSessionRequest{Id: "ssn_a"}))
		return err
	}(), connect.CodeNotFound)

	// Batch delete skips cross-scope ids, rejects all-out-of-scope batches and
	// deletes orphaned agents.
	for _, id := range []string{"ssn_d", "ssn_e"} {
		if _, err := server1.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
			Id:   sptr(id),
			Slug: sptr(id),
			Type: identityv1.SessionType_SESSION_TYPE_AGENT,
		})); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	if _, err := server2.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:   sptr("ssn_u2"),
		Slug: sptr("u2"),
		Type: identityv1.SessionType_SESSION_TYPE_AGENT,
	})); err != nil {
		t.Fatalf("create u2 session: %v", err)
	}
	batchResp, err := server1.client.BatchDeleteSessions(ctx, connect.NewRequest(&identityv1.BatchDeleteSessionsRequest{
		Ids: []string{"ssn_d", "ssn_e", "ssn_u2"},
	}))
	if err != nil {
		t.Fatalf("BatchDeleteSessions: %v", err)
	}
	if batchResp.Msg.GetDeleted() != 2 || len(batchResp.Msg.GetOrphanedAgentIds()) != 2 {
		t.Fatalf("batch response = %+v", batchResp.Msg)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM sessions WHERE id = 'ssn_u2'`); got != 1 {
		t.Fatalf("cross-user session was deleted by batch")
	}
	emptyBatch, err := server1.client.BatchDeleteSessions(ctx, connect.NewRequest(&identityv1.BatchDeleteSessionsRequest{}))
	if err != nil || emptyBatch.Msg.GetDeleted() != 0 {
		t.Fatalf("empty BatchDeleteSessions = %+v err=%v", emptyBatch, err)
	}
	requireCode(t, func() error {
		_, err := server1.client.BatchDeleteSessions(ctx, connect.NewRequest(&identityv1.BatchDeleteSessionsRequest{
			Ids: []string{"ssn_u2"},
		}))
		return err
	}(), connect.CodeNotFound)

	// Empty-shell deletion respects topics/messages and caller scope.
	for _, id := range []string{"ssn_shell", "ssn_topic", "ssn_msg"} {
		if _, err := server1.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
			Id:   sptr(id),
			Slug: sptr(id),
			Type: identityv1.SessionType_SESSION_TYPE_GROUP,
		})); err != nil {
			t.Fatalf("create shell %s: %v", id, err)
		}
	}
	insertSessionTopic(t, "top_1", "ssn_topic", "u1")
	insertSessionMessage(t, "msg_1", "ssn_msg", "u1")
	shellResp, err := server1.client.DeleteEmptySessionShells(ctx, connect.NewRequest(&identityv1.DeleteEmptySessionShellsRequest{
		Ids: []string{"ssn_shell", "ssn_topic", "ssn_msg", "ssn_u2"},
	}))
	if err != nil {
		t.Fatalf("DeleteEmptySessionShells: %v", err)
	}
	if shellResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteEmptySessionShells deleted = %d, want 1", shellResp.Msg.GetDeleted())
	}
	if got := countSessionRows(t, `SELECT count(*) FROM sessions WHERE id IN ('ssn_topic', 'ssn_msg', 'ssn_u2')`); got != 3 {
		t.Fatalf("protected sessions removed: remaining=%d", got)
	}

	// DeleteAll removes only caller-scope sessions and agents.
	beforeDeleteAll := countSessionRows(t, `SELECT count(*) FROM sessions WHERE user_id = 'u1' AND workspace_id IS NULL`)
	deleteAllResp, err := server1.client.DeleteAllSessions(ctx, connect.NewRequest(&identityv1.DeleteAllSessionsRequest{}))
	if err != nil {
		t.Fatalf("DeleteAllSessions: %v", err)
	}
	if int(deleteAllResp.Msg.GetDeleted()) != beforeDeleteAll || beforeDeleteAll == 0 {
		t.Fatalf("DeleteAllSessions deleted = %d, want %d", deleteAllResp.Msg.GetDeleted(), beforeDeleteAll)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM sessions WHERE user_id = 'u1'`); got != 0 {
		t.Fatalf("u1 sessions survived DeleteAll: %d", got)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM agents WHERE user_id = 'u1'`); got != 0 {
		t.Fatalf("u1 agents survived DeleteAll: %d", got)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM sessions WHERE id = 'ssn_u2'`); got != 1 {
		t.Fatalf("other user's session removed by DeleteAll")
	}
	againResp, err := server1.client.DeleteAllSessions(ctx, connect.NewRequest(&identityv1.DeleteAllSessionsRequest{}))
	if err != nil || againResp.Msg.GetDeleted() != 0 {
		t.Fatalf("second DeleteAllSessions = %+v err=%v", againResp, err)
	}
}
