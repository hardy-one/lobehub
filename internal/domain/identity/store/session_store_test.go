package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func resetSessionFixtures(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		messages,
		topics,
		sessions,
		session_groups,
		agents_to_sessions,
		chat_groups,
		agents,
		workspace_members,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }
func intPtr(value int) *int       { return &value }
func insertSessionRow(t *testing.T, id, slug, userID string, workspaceID *string, groupID *string, sessionType string, updatedAt time.Time) {
	t.Helper()
	execSQL(t, `INSERT INTO sessions
		(id, slug, type, user_id, workspace_id, group_id, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, slug, sessionType, userID, nullableSessionArg(workspaceID), nullableSessionArg(groupID), updatedAt)
}

func nullableSessionArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func insertSessionAgentFixture(t *testing.T, id, userID string, workspaceID *string, visibility string, deleted bool, sessionGroupID *string) {
	t.Helper()
	var deletedAt any
	if deleted {
		deletedAt = time.Now().UTC()
	}
	execSQL(t, `INSERT INTO agents
		(id, user_id, workspace_id, visibility, session_group_id, is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4, $5,
			CASE WHEN $6 THEN true ELSE NULL END, $7)`,
		id, userID, nullableSessionArg(workspaceID), visibility, nullableSessionArg(sessionGroupID), deleted, deletedAt)
}

func linkSessionAgent(t *testing.T, agentID, sessionID, userID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO agents_to_sessions (agent_id, session_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`,
		agentID, sessionID, userID, nullableSessionArg(workspaceID))
}

func insertTopicFixture(t *testing.T, id, sessionID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO topics (id, session_id, user_id) VALUES ($1, $2, $3)`, id, sessionID, userID)
}

func insertMessageFixture(t *testing.T, id, sessionID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO messages (id, role, user_id, session_id) VALUES ($1, 'user', $2, $3)`, id, userID, sessionID)
}

func insertChatGroupFixture(t *testing.T, id, userID string, workspaceID *string, groupID *string, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO chat_groups (id, user_id, workspace_id, group_id, visibility)
		VALUES ($1, $2, $3, $4, $5)`,
		id, userID, nullableSessionArg(workspaceID), nullableSessionArg(groupID), visibility)
}

func countRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query failed: %v\nquery: %s", err, query)
	}
	return count
}

func TestSessionStorePersonalScopeCRUDAndVisibility(t *testing.T) {
	resetSessionFixtures(t)
	insertUser(t, "u1")
	insertUser(t, "u2")

	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	now := base
	clock := func() time.Time { return now }
	s1 := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "u1", Clock: clock})
	other := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "u2"})

	// Agent session with baseline config fields mapped onto the linked agent.
	created, err := s1.Create(context.Background(), store.CreateSessionParams{
		ID:   "ssn_a",
		Slug: "alpha",
		Type: "agent",
		Session: store.SessionCreateFields{
			Title:       strPtr("Session A"),
			Description: strPtr("desc"),
			Avatar:      strPtr("avatar"),
			ClientID:    strPtr("client-a"),
			Pinned:      boolPtr(true),
		},
		Config: &store.AgentCreateConfig{
			Title:            strPtr("Agent A"),
			Description:      strPtr("agent desc"),
			Model:            strPtr("gpt-4o"),
			Provider:         strPtr("openai"),
			SystemRole:       strPtr("be helpful"),
			Tags:             []string{"tag1", "tag2"},
			ChatConfig:       map[string]any{"temperature": 0.5},
			Params:           map[string]any{"top_p": 0.9},
			TTS:              map[string]any{"voice": "alloy"},
			OpeningQuestions: []string{"q1", "q2"},
			FewShots:         []any{map[string]any{"role": "user"}},
			Plugins:          []string{"plugin-a"},
			EditorData:       map[string]any{"mode": "rich"},
		},
	})
	if err != nil {
		t.Fatalf("create agent session: %v", err)
	}
	if created.ID != "ssn_a" || created.Slug != "alpha" || created.UserID != "u1" {
		t.Fatalf("unexpected created session identity: %+v", created)
	}
	if created.WorkspaceID != nil {
		t.Fatalf("expected personal workspace NULL, got %v", *created.WorkspaceID)
	}
	if created.Title == nil || *created.Title != "Session A" || created.Pinned == nil || !*created.Pinned {
		t.Fatalf("unexpected created session fields: %+v", created)
	}
	if !created.CreatedAt.Equal(base) || !created.UpdatedAt.Equal(base) {
		t.Fatalf("expected clock timestamps, got created=%s updated=%s", created.CreatedAt, created.UpdatedAt)
	}

	now = base.Add(time.Minute)
	groupSession, err := s1.Create(context.Background(), store.CreateSessionParams{
		ID:   "ssn_b",
		Slug: "beta",
		Type: "group",
		Session: store.SessionCreateFields{
			Title: strPtr("Group shell"),
		},
	})
	if err != nil {
		t.Fatalf("create group session: %v", err)
	}
	if groupSession.Type == nil || *groupSession.Type != "group" {
		t.Fatalf("expected group type, got %+v", groupSession.Type)
	}
	if groupSession.Pinned == nil || *groupSession.Pinned {
		t.Fatalf("expected default pinned=false, got %+v", groupSession.Pinned)
	}
	if countRows(t, `SELECT count(*) FROM agents`) != 1 {
		t.Fatalf("group session must not create an agent row")
	}

	now = base.Add(2 * time.Minute)
	defaultSession, err := s1.Create(context.Background(), store.CreateSessionParams{
		ID:   "ssn_c",
		Slug: "gamma",
		Type: "agent",
	})
	if err != nil {
		t.Fatalf("create default agent session: %v", err)
	}
	if defaultSession.Pinned == nil || *defaultSession.Pinned {
		t.Fatalf("expected default pinned=false, got %+v", defaultSession.Pinned)
	}

	// Slug probe returns the existing session in the same scope, even of a
	// different caller-supplied id, without creating another agent.
	probed, err := s1.Create(context.Background(), store.CreateSessionParams{
		ID:   "ssn_probe",
		Slug: "alpha",
		Type: "agent",
	})
	if err != nil {
		t.Fatalf("probe create: %v", err)
	}
	if probed.ID != "ssn_a" {
		t.Fatalf("expected slug probe to return existing ssn_a, got %s", probed.ID)
	}
	if countRows(t, `SELECT count(*) FROM agents`) != 2 {
		t.Fatalf("slug probe must not insert agents")
	}

	// Detail by id and by slug, including agent JSON/NULL mapping.
	detail, err := s1.FindByIdOrSlug(context.Background(), "alpha")
	if err != nil {
		t.Fatalf("find by slug: %v", err)
	}
	if detail == nil || detail.Session.ID != "ssn_a" {
		t.Fatalf("expected detail for ssn_a, got %+v", detail)
	}
	if detail.Agent == nil || detail.Agent.Model == nil || *detail.Agent.Model != "gpt-4o" {
		t.Fatalf("expected agent model gpt-4o, got %+v", detail.Agent)
	}
	if detail.Agent.Provider == nil || *detail.Agent.Provider != "openai" {
		t.Fatalf("expected agent provider openai, got %+v", detail.Agent.Provider)
	}
	if len(detail.Agent.Tags) != 2 || detail.Agent.Tags[0] != "tag1" {
		t.Fatalf("unexpected agent tags: %#v", detail.Agent.Tags)
	}
	if detail.Agent.ChatConfig["temperature"] != 0.5 {
		t.Fatalf("unexpected chat_config: %#v", detail.Agent.ChatConfig)
	}
	if len(detail.Agent.OpeningQuestions) != 2 || detail.Agent.OpeningQuestions[0] != "q1" {
		t.Fatalf("unexpected opening questions: %#v", detail.Agent.OpeningQuestions)
	}
	if detail.Agent.EditorData == nil {
		t.Fatalf("expected decoded editor_data")
	}
	detailByID, err := s1.FindByIdOrSlug(context.Background(), "ssn_a")
	if err != nil || detailByID == nil || detailByID.Session.ID != "ssn_a" {
		t.Fatalf("find by id failed: detail=%+v err=%v", detailByID, err)
	}

	// Defaults for a session created without config: empty JSON containers,
	// nil optional JSON columns.
	defaultDetail, err := s1.FindByIdOrSlug(context.Background(), "ssn_c")
	if err != nil || defaultDetail == nil || defaultDetail.Agent == nil {
		t.Fatalf("find default session: detail=%+v err=%v", defaultDetail, err)
	}
	if defaultDetail.Agent.Tags == nil || len(defaultDetail.Agent.Tags) != 0 {
		t.Fatalf("expected empty non-nil tags, got %#v", defaultDetail.Agent.Tags)
	}
	if defaultDetail.Agent.ChatConfig == nil || len(defaultDetail.Agent.ChatConfig) != 0 {
		t.Fatalf("expected empty non-nil chat_config map, got %#v", defaultDetail.Agent.ChatConfig)
	}
	if defaultDetail.Agent.Params == nil || len(defaultDetail.Agent.Params) != 0 {
		t.Fatalf("expected empty non-nil params map, got %#v", defaultDetail.Agent.Params)
	}
	if defaultDetail.Agent.TTS == nil || len(defaultDetail.Agent.TTS) != 0 {
		t.Fatalf("expected empty non-nil tts map, got %#v", defaultDetail.Agent.TTS)
	}
	if defaultDetail.Agent.OpeningQuestions == nil || len(defaultDetail.Agent.OpeningQuestions) != 0 {
		t.Fatalf("expected empty non-nil opening questions, got %#v", defaultDetail.Agent.OpeningQuestions)
	}
	if defaultDetail.Agent.FewShots != nil || defaultDetail.Agent.EditorData != nil || defaultDetail.Agent.Plugins != nil {
		t.Fatalf("expected nil optional JSON columns, got fewShots=%#v editor=%#v plugins=%#v",
			defaultDetail.Agent.FewShots, defaultDetail.Agent.EditorData, defaultDetail.Agent.Plugins)
	}
	if defaultDetail.Agent.Model != nil || defaultDetail.Agent.Provider != nil {
		t.Fatalf("expected nil model/provider, got %v/%v", defaultDetail.Agent.Model, defaultDetail.Agent.Provider)
	}

	// Force SQL NULL JSON columns on the first agent and verify nil mapping.
	execSQL(t, `UPDATE agents SET chat_config = NULL, params = NULL, tts = NULL, tags = NULL
		WHERE id = $1`, detail.Agent.ID)
	nullDetail, err := s1.FindByIdOrSlug(context.Background(), "ssn_a")
	if err != nil || nullDetail == nil || nullDetail.Agent == nil {
		t.Fatalf("find after NULL json update: detail=%+v err=%v", nullDetail, err)
	}
	if nullDetail.Agent.ChatConfig != nil || nullDetail.Agent.Params != nil ||
		nullDetail.Agent.TTS != nil || nullDetail.Agent.Tags != nil {
		t.Fatalf("expected nil maps/slice for SQL NULL json columns: %+v", nullDetail.Agent)
	}

	// Query ordering, pagination and inbox exclusion.
	page, err := s1.Query(context.Background(), store.SessionQueryOptions{Current: 0, PageSize: 2})
	if err != nil {
		t.Fatalf("query page 0: %v", err)
	}
	if len(page) != 2 || page[0].Session.ID != "ssn_c" || page[1].Session.ID != "ssn_b" {
		t.Fatalf("unexpected first page order: %+v", page)
	}
	if len(page[0].Agents) != 1 {
		t.Fatalf("expected ssn_c linked agent in query, got %+v", page[0].Agents)
	}
	if page[1].Agents == nil || len(page[1].Agents) != 0 {
		t.Fatalf("expected empty agents slice for group shell, got %#v", page[1].Agents)
	}
	page2, err := s1.Query(context.Background(), store.SessionQueryOptions{Current: 1, PageSize: 2})
	if err != nil || len(page2) != 1 || page2[0].Session.ID != "ssn_a" {
		t.Fatalf("unexpected second page: %+v err=%v", page2, err)
	}
	if _, err := s1.Query(context.Background(), store.SessionQueryOptions{Current: -1}); !errors.Is(err, store.ErrInvalidSessionArgument) {
		t.Fatalf("expected ErrInvalidSessionArgument for negative current, got %v", err)
	}

	hasMore, err := s1.HasMoreThanN(context.Background(), 2)
	if err != nil || !hasMore {
		t.Fatalf("HasMoreThanN(2) = %v, %v; want true", hasMore, err)
	}
	hasMore, err = s1.HasMoreThanN(context.Background(), 3)
	if err != nil || hasMore {
		t.Fatalf("HasMoreThanN(3) = %v, %v; want false", hasMore, err)
	}

	// Inbox: create once, return existing on repeat, and hidden from Query.
	inbox, err := s1.CreateInbox(context.Background(), nil)
	if err != nil || inbox == nil || inbox.Slug != "inbox" || inbox.ID == "" {
		t.Fatalf("create inbox: inbox=%+v err=%v", inbox, err)
	}
	inboxAgain, err := s1.CreateInbox(context.Background(), nil)
	if err != nil || inboxAgain == nil || inboxAgain.ID != inbox.ID {
		t.Fatalf("create inbox again: inbox=%+v err=%v", inboxAgain, err)
	}
	page, err = s1.Query(context.Background(), store.SessionQueryOptions{})
	if err != nil || len(page) != 3 {
		t.Fatalf("inbox must be excluded from query; got %d sessions err=%v", len(page), err)
	}
	foundInbox, err := s1.FindByIdOrSlug(context.Background(), "inbox")
	if err != nil || foundInbox == nil || foundInbox.Session.ID != inbox.ID {
		t.Fatalf("inbox should be resolvable by slug: %+v err=%v", foundInbox, err)
	}

	// Cross-user isolation: invisible/missing returns nil or empty, writes no-op.
	if d, err := other.FindByIdOrSlug(context.Background(), "ssn_a"); err != nil || d != nil {
		t.Fatalf("cross-user find should be nil: %+v err=%v", d, err)
	}
	if rows, err := other.Query(context.Background(), store.SessionQueryOptions{}); err != nil || len(rows) != 0 {
		t.Fatalf("cross-user query should be empty: %+v err=%v", rows, err)
	}
	if more, err := other.HasMoreThanN(context.Background(), 0); err != nil || more {
		t.Fatalf("cross-user HasMoreThanN should be false: %v err=%v", more, err)
	}
	if updated, err := other.Update(context.Background(), "ssn_a", store.SessionUpdate{
		Title: store.SetOptional[*string](strPtr("hijack")),
	}); err != nil || updated != nil {
		t.Fatalf("cross-user update should be nil: %+v err=%v", updated, err)
	}
	del, err := other.Delete(context.Background(), "ssn_a")
	if err != nil || del.Count != 0 || len(del.OrphanedAgentIDs) != 0 {
		t.Fatalf("cross-user delete should no-op: %+v err=%v", del, err)
	}

	// Update: fields apply, cleared nullable fields become NULL, updated_at is
	// not implicitly bumped, empty patch rejected.
	updated, err := s1.Update(context.Background(), "ssn_a", store.SessionUpdate{
		Title:       store.SetOptional[*string](strPtr("Renamed")),
		Description: store.ClearOptional[*string](),
		GroupID:     store.SetOptional[*string](strPtr("g_fake")),
		ClientID:    store.ClearOptional[*string](),
		Pinned:      store.SetOptional[*bool](boolPtr(false)),
	})
	// group_id references session_groups, so use a real group first.
	if err == nil {
		t.Fatalf("expected FK failure for fake group, got %+v", updated)
	}
	if _, err := s1.Update(context.Background(), "ssn_a", store.SessionUpdate{}); !errors.Is(err, store.ErrEmptyUpdate) {
		t.Fatalf("expected ErrEmptyUpdate, got %v", err)
	}
	groupStore := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "u1", Clock: clock})
	realGroup, err := groupStore.Create(context.Background(), store.SessionGroupCreateInput{ID: "sg_real", Name: "Real"})
	if err != nil {
		t.Fatalf("create real group: %v", err)
	}
	updated, err = s1.Update(context.Background(), "ssn_a", store.SessionUpdate{
		Title:       store.SetOptional[*string](strPtr("Renamed")),
		Description: store.ClearOptional[*string](),
		GroupID:     store.SetOptional[*string](strPtr(realGroup.ID)),
		ClientID:    store.ClearOptional[*string](),
		Pinned:      store.SetOptional[*bool](boolPtr(false)),
	})
	if err != nil || updated == nil {
		t.Fatalf("update session: updated=%+v err=%v", updated, err)
	}
	if updated.Title == nil || *updated.Title != "Renamed" || updated.Description != nil ||
		updated.GroupID == nil || *updated.GroupID != "sg_real" || updated.Pinned == nil || *updated.Pinned {
		t.Fatalf("unexpected updated fields: %+v", updated)
	}
	if !updated.UpdatedAt.Equal(base) {
		t.Fatalf("update must not implicitly bump updated_at, got %s want %s", updated.UpdatedAt, base)
	}
	if updated.ClientID != nil {
		t.Fatalf("expected cleared client_id NULL, got %v", *updated.ClientID)
	}
	detail, err = s1.FindByIdOrSlug(context.Background(), "ssn_a")
	if err != nil || detail == nil || detail.Group == nil || detail.Group.ID != "sg_real" {
		t.Fatalf("expected joined group sg_real, got %+v err=%v", detail, err)
	}
	cleared, err := s1.Update(context.Background(), "ssn_a", store.SessionUpdate{
		Title: store.ClearOptional[*string](),
	})
	if err != nil || cleared == nil || cleared.Title != nil {
		t.Fatalf("clear title: cleared=%+v err=%v", cleared, err)
	}
	if missing, err := s1.Update(context.Background(), "missing", store.SessionUpdate{
		Title: store.SetOptional[*string](strPtr("x")),
	}); err != nil || missing != nil {
		t.Fatalf("missing update should be nil: %+v err=%v", missing, err)
	}

	// Soft-delete/recovery goes through the linked agent: trashing the agent
	// hides the shell from reads and writes; restoring it brings the shell back.
	execSQL(t, `UPDATE agents SET is_deleted = true, deleted_at = now() WHERE id = $1`, detail.Agent.ID)
	if d, err := s1.FindByIdOrSlug(context.Background(), "ssn_a"); err != nil || d != nil {
		t.Fatalf("trashed agent shell should be invisible: %+v err=%v", d, err)
	}
	page, err = s1.Query(context.Background(), store.SessionQueryOptions{})
	if err != nil || len(page) != 2 {
		t.Fatalf("trashed agent shell should drop from query, got %d err=%v", len(page), err)
	}
	if more, err := s1.HasMoreThanN(context.Background(), 3); err != nil || more {
		t.Fatalf("trashed agent shell should not count, got %v err=%v", more, err)
	}
	if upd, err := s1.Update(context.Background(), "ssn_a", store.SessionUpdate{
		Title: store.SetOptional[*string](strPtr("hidden")),
	}); err != nil || upd != nil {
		t.Fatalf("trashed agent shell must not update: %+v err=%v", upd, err)
	}
	if del, err := s1.Delete(context.Background(), "ssn_a"); err != nil || del.Count != 0 {
		t.Fatalf("trashed agent shell must not delete: %+v err=%v", del, err)
	}
	execSQL(t, `UPDATE agents SET is_deleted = NULL, deleted_at = NULL WHERE id = $1`, detail.Agent.ID)
	if d, err := s1.FindByIdOrSlug(context.Background(), "ssn_a"); err != nil || d == nil {
		t.Fatalf("restored agent shell should be visible: %+v err=%v", d, err)
	}
}

func TestSessionStoreWorkspaceScopeAndAgentsIsolation(t *testing.T) {
	resetSessionFixtures(t)
	for _, id := range []string{"owner", "member", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "owner")
	insertWorkspace(t, "ws2", "outsider")
	insertWorkspaceMember(t, "ws1", "owner", "owner", false)
	insertWorkspaceMember(t, "ws1", "member", "member", false)

	ws1 := "ws1"
	ws2 := "ws2"
	blank := "   "
	ownerWS1 := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "owner", WorkspaceID: &ws1})
	memberWS1 := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "member", WorkspaceID: &ws1})
	ownerWS2 := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "outsider", WorkspaceID: &ws2})
	ownerPersonal := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "owner"})
	blankPersonal := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "owner", WorkspaceID: &blank})

	created, err := ownerWS1.Create(context.Background(), store.CreateSessionParams{
		ID:   "ssn_ws1",
		Slug: "shared",
		Type: "agent",
		Config: &store.AgentCreateConfig{
			Title: strPtr("Workspace agent"),
		},
	})
	if err != nil {
		t.Fatalf("create workspace session: %v", err)
	}
	if created.WorkspaceID == nil || *created.WorkspaceID != "ws1" {
		t.Fatalf("expected workspace_id ws1, got %+v", created.WorkspaceID)
	}
	personal, err := ownerPersonal.Create(context.Background(), store.CreateSessionParams{
		ID:   "ssn_personal",
		Slug: "shared",
		Type: "group",
	})
	if err != nil {
		t.Fatalf("create personal session with same slug: %v", err)
	}
	if personal.WorkspaceID != nil {
		t.Fatalf("expected personal workspace NULL, got %v", *personal.WorkspaceID)
	}

	// Workspace member sees shared workspace sessions; other workspace and
	// personal scopes do not.
	if d, err := memberWS1.FindByIdOrSlug(context.Background(), "ssn_ws1"); err != nil || d == nil {
		t.Fatalf("member should see workspace session: %+v err=%v", d, err)
	}
	if rows, err := memberWS1.Query(context.Background(), store.SessionQueryOptions{}); err != nil || len(rows) != 1 || rows[0].Session.ID != "ssn_ws1" {
		t.Fatalf("member workspace query: %+v err=%v", rows, err)
	}
	if d, err := ownerWS2.FindByIdOrSlug(context.Background(), "ssn_ws1"); err != nil || d != nil {
		t.Fatalf("cross-workspace find should be nil: %+v err=%v", d, err)
	}
	if rows, err := ownerWS2.Query(context.Background(), store.SessionQueryOptions{}); err != nil || len(rows) != 0 {
		t.Fatalf("cross-workspace query should be empty: %+v err=%v", rows, err)
	}
	if upd, err := ownerWS2.Update(context.Background(), "ssn_ws1", store.SessionUpdate{
		Title: store.SetOptional[*string](strPtr("hijack")),
	}); err != nil || upd != nil {
		t.Fatalf("cross-workspace update should be nil: %+v err=%v", upd, err)
	}
	if del, err := ownerWS2.Delete(context.Background(), "ssn_ws1"); err != nil || del.Count != 0 {
		t.Fatalf("cross-workspace delete should no-op: %+v err=%v", del, err)
	}
	if d, err := ownerWS1.FindByIdOrSlug(context.Background(), "ssn_personal"); err != nil || d != nil {
		t.Fatalf("workspace store must not see personal session: %+v err=%v", d, err)
	}
	if d, err := ownerPersonal.FindByIdOrSlug(context.Background(), "ssn_ws1"); err != nil || d != nil {
		t.Fatalf("personal store must not see workspace session: %+v err=%v", d, err)
	}
	// Blank workspace normalizes to personal.
	if d, err := blankPersonal.FindByIdOrSlug(context.Background(), "ssn_personal"); err != nil || d == nil {
		t.Fatalf("blank workspace should behave as personal: %+v err=%v", d, err)
	}
	if d, err := blankPersonal.FindByIdOrSlug(context.Background(), "ssn_ws1"); err != nil || d != nil {
		t.Fatalf("blank workspace must not see workspace session: %+v err=%v", d, err)
	}

	// Orphaned agent deletion from workspace scope adds visibility: a private
	// agent owned by owner is not in member's agents scope, so deleting the
	// session as member reports the orphan but leaves the private agent row.
	insertSessionRow(t, "ssn_priv", "priv-shell", "owner", &ws1, nil, "agent", time.Now().UTC())
	insertSessionAgentFixture(t, "agt_priv", "owner", &ws1, "private", false, nil)
	linkSessionAgent(t, "agt_priv", "ssn_priv", "owner", &ws1)
	del, err := memberWS1.Delete(context.Background(), "ssn_priv")
	if err != nil {
		t.Fatalf("member delete private-agent shell: %v", err)
	}
	if del.Count != 1 || len(del.OrphanedAgentIDs) != 1 || del.OrphanedAgentIDs[0] != "agt_priv" {
		t.Fatalf("unexpected member delete result: %+v", del)
	}
	if countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_priv'`) != 1 {
		t.Fatalf("private agent must survive member-scope orphan deletion")
	}
	// Owner's scope includes that private agent; deleting its matching shell
	// semantics are covered elsewhere; cleanup via raw rows for isolation.

	// Workspace delete as owner removes its public agent row.
	execSQL(t, `UPDATE agents SET visibility = 'public' WHERE id = 'agt_priv'`)
	// Reattach a shell for owner delete check.
	insertSessionRow(t, "ssn_priv2", "priv-shell-2", "owner", &ws1, nil, "agent", time.Now().UTC())
	linkSessionAgent(t, "agt_priv", "ssn_priv2", "owner", &ws1)
	del, err = ownerWS1.Delete(context.Background(), "ssn_priv2")
	if err != nil || del.Count != 1 || len(del.OrphanedAgentIDs) != 1 {
		t.Fatalf("owner delete public-agent shell: %+v err=%v", del, err)
	}
	if countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_priv'`) != 0 {
		t.Fatalf("public agent should be deleted as orphan in owner scope")
	}
}

func TestSessionStoreDeleteBatchDeleteDeleteAllAndEmptyShells(t *testing.T) {
	resetSessionFixtures(t)
	insertUser(t, "u1")
	insertUser(t, "u2")
	insertWorkspace(t, "ws1", "u1")

	ctx := context.Background()
	s1 := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "u1"})
	s2 := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "u2"})
	ws1 := "ws1"
	s1ws := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "u1", WorkspaceID: &ws1})

	_, err := s1.Create(ctx, store.CreateSessionParams{ID: "ssn_a", Slug: "a", Type: "agent"})
	if err != nil {
		t.Fatalf("create ssn_a: %v", err)
	}
	_, err = s1.Create(ctx, store.CreateSessionParams{ID: "ssn_b", Slug: "b", Type: "agent"})
	if err != nil {
		t.Fatalf("create ssn_b: %v", err)
	}
	_, err = s1.Create(ctx, store.CreateSessionParams{ID: "ssn_c", Slug: "c", Type: "agent"})
	if err != nil {
		t.Fatalf("create ssn_c: %v", err)
	}
	_, err = s2.Create(ctx, store.CreateSessionParams{ID: "ssn_u2", Slug: "u2", Type: "agent"})
	if err != nil {
		t.Fatalf("create ssn_u2: %v", err)
	}
	_, err = s1ws.Create(ctx, store.CreateSessionParams{ID: "ssn_ws", Slug: "ws", Type: "agent"})
	if err != nil {
		t.Fatalf("create ssn_ws: %v", err)
	}

	// Link ssn_a's agent also to ssn_b so deleting ssn_a leaves it non-orphan.
	var agentA, agentB string
	if err := testDB.QueryRowContext(ctx, `SELECT agents_to_sessions.agent_id FROM agents_to_sessions
		WHERE session_id = 'ssn_a'`).Scan(&agentA); err != nil {
		t.Fatalf("lookup agentA: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT agents_to_sessions.agent_id FROM agents_to_sessions
		WHERE session_id = 'ssn_b'`).Scan(&agentB); err != nil {
		t.Fatalf("lookup agentB: %v", err)
	}
	linkSessionAgent(t, agentA, "ssn_b", "u1", nil)

	del, err := s1.Delete(ctx, "ssn_a")
	if err != nil {
		t.Fatalf("delete ssn_a: %v", err)
	}
	if del.Count != 1 || len(del.OrphanedAgentIDs) != 0 {
		t.Fatalf("deleting session with shared agent should delete no orphan: %+v", del)
	}
	if countRows(t, `SELECT count(*) FROM agents WHERE id = $1`, agentA) != 1 {
		t.Fatalf("shared agent must not be deleted")
	}
	if countRows(t, `SELECT count(*) FROM agents_to_sessions WHERE session_id = 'ssn_a'`) != 0 {
		t.Fatalf("session links must be removed")
	}
	if del, err := s1.Delete(ctx, "ssn_a"); err != nil || del.Count != 0 {
		t.Fatalf("deleting missing session should no-op: %+v err=%v", del, err)
	}
	if del, err := s1.Delete(ctx, "ssn_u2"); err != nil || del.Count != 0 {
		t.Fatalf("deleting cross-user session should no-op: %+v err=%v", del, err)
	}

	// Batch delete skips out-of-scope ids and deletes orphaned agents.
	batch, err := s1.BatchDelete(ctx, []string{"ssn_b", "ssn_c", "ssn_u2"})
	if err != nil {
		t.Fatalf("batch delete: %v", err)
	}
	if batch.Count != 2 {
		t.Fatalf("expected 2 deleted sessions, got %+v", batch)
	}
	orphans := map[string]bool{}
	for _, id := range batch.OrphanedAgentIDs {
		orphans[id] = true
	}
	if !orphans[agentA] || !orphans[agentB] {
		t.Fatalf("expected both agents orphaned and returned: %+v", batch.OrphanedAgentIDs)
	}
	if countRows(t, `SELECT count(*) FROM agents WHERE id IN ($1, $2)`, agentA, agentB) != 0 {
		t.Fatalf("orphaned agents should be hard-deleted")
	}
	if countRows(t, `SELECT count(*) FROM sessions WHERE id = 'ssn_u2'`) != 1 {
		t.Fatalf("cross-user session must survive batch delete")
	}
	if res, err := s1.BatchDelete(ctx, nil); err != nil || res.Count != 0 || len(res.OrphanedAgentIDs) != 0 {
		t.Fatalf("empty batch delete should no-op: %+v err=%v", res, err)
	}

	// Empty shells: skip sessions with topics or messages and out-of-scope ids.
	insertSessionRow(t, "ssn_empty", "empty", "u1", nil, nil, "agent", time.Now().UTC())
	insertSessionRow(t, "ssn_topic", "topic", "u1", nil, nil, "agent", time.Now().UTC())
	insertSessionRow(t, "ssn_msg", "msg", "u1", nil, nil, "agent", time.Now().UTC())
	insertTopicFixture(t, "tpc_1", "ssn_topic", "u1")
	insertMessageFixture(t, "msg_1", "ssn_msg", "u1")
	affected, err := s1.DeleteEmptyShellsByIDs(ctx,
		[]string{"ssn_empty", "ssn_topic", "ssn_msg", "ssn_u2"})
	if err != nil {
		t.Fatalf("delete empty shells: %v", err)
	}
	if affected != 1 {
		t.Fatalf("expected only ssn_empty deleted, got %d", affected)
	}
	if countRows(t, `SELECT count(*) FROM sessions WHERE id IN ('ssn_topic', 'ssn_msg', 'ssn_u2')`) != 3 {
		t.Fatalf("sessions with topics/messages or other owner must stay")
	}

	// DeleteAll only touches the caller's scope; baseline also deletes all live
	// agents in the caller agents scope.
	insertSessionAgentFixture(t, "agt_unlinked", "u1", nil, "public", false, nil)
	var u2Agent string
	if err := testDB.QueryRowContext(ctx, `SELECT agents_to_sessions.agent_id FROM agents_to_sessions
		WHERE session_id = 'ssn_u2'`).Scan(&u2Agent); err != nil {
		t.Fatalf("lookup u2 agent: %v", err)
	}
	count, err := s1.DeleteAll(ctx)
	if err != nil {
		t.Fatalf("delete all: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 personal u1 sessions deleted by DeleteAll, got %d", count)
	}
	if countRows(t, `SELECT count(*) FROM sessions WHERE user_id = 'u1' AND workspace_id IS NULL`) != 0 {
		t.Fatalf("personal u1 sessions should all be deleted")
	}
	if countRows(t, `SELECT count(*) FROM agents WHERE user_id = 'u1' AND workspace_id IS NULL`) != 0 {
		t.Fatalf("personal u1 agents (including unlinked) should be deleted")
	}
	if countRows(t, `SELECT count(*) FROM sessions WHERE id IN ('ssn_u2', 'ssn_ws')`) != 2 {
		t.Fatalf("other-user and workspace sessions must survive personal DeleteAll")
	}
	if countRows(t, `SELECT count(*) FROM agents WHERE id = $1`, u2Agent) != 1 {
		t.Fatalf("other user's agent must survive DeleteAll")
	}
}

func TestSessionStoreGroupShellVisibilityAndGroupJoin(t *testing.T) {
	resetSessionFixtures(t)
	insertUser(t, "u1")
	ctx := context.Background()
	now := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	s := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "u1", Clock: clock})
	groups := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "u1", Clock: clock})
	group, err := groups.Create(ctx, store.SessionGroupCreateInput{Name: "Folder"})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}

	// Legacy group shell with one live and one trashed linked agent stays
	// visible; the trashed member is dropped from the returned agent list.
	insertSessionRow(t, "ssn_group", "grp", "u1", nil, &group.ID, "group", now)
	insertSessionAgentFixture(t, "agt_live", "u1", nil, "public", false, nil)
	insertSessionAgentFixture(t, "agt_trashed", "u1", nil, "public", true, nil)
	linkSessionAgent(t, "agt_live", "ssn_group", "u1", nil)
	linkSessionAgent(t, "agt_trashed", "ssn_group", "u1", nil)

	detail, err := s.FindByIdOrSlug(ctx, "ssn_group")
	if err != nil || detail == nil {
		t.Fatalf("group shell with live agent should be visible: %+v err=%v", detail, err)
	}
	if detail.Agent == nil || detail.Agent.ID != "agt_live" {
		t.Fatalf("expected live agent only, got %+v", detail.Agent)
	}
	if detail.Group == nil || detail.Group.ID != group.ID {
		t.Fatalf("expected joined group %s, got %+v", group.ID, detail.Group)
	}
	rows, err := s.Query(ctx, store.SessionQueryOptions{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("group shell should appear once in query: %+v err=%v", rows, err)
	}
	if len(rows[0].Agents) != 1 || rows[0].Agents[0].ID != "agt_live" {
		t.Fatalf("query should only include live agent: %+v", rows[0].Agents)
	}
	if rows[0].Group == nil || rows[0].Group.ID != group.ID {
		t.Fatalf("query should include joined group: %+v", rows[0].Group)
	}

	// Trashing the remaining live agent hides the group shell.
	execSQL(t, `UPDATE agents SET is_deleted = true, deleted_at = now() WHERE id = 'agt_live'`)
	if d, err := s.FindByIdOrSlug(ctx, "ssn_group"); err != nil || d != nil {
		t.Fatalf("all-trashed group shell should be hidden: %+v err=%v", d, err)
	}
	// Non-group shell with any trashed agent is hidden too.
	insertSessionRow(t, "ssn_single", "single", "u1", nil, nil, "agent", now)
	insertSessionAgentFixture(t, "agt_single_live", "u1", nil, "public", false, nil)
	insertSessionAgentFixture(t, "agt_single_trashed", "u1", nil, "public", true, nil)
	linkSessionAgent(t, "agt_single_live", "ssn_single", "u1", nil)
	linkSessionAgent(t, "agt_single_trashed", "ssn_single", "u1", nil)
	if d, err := s.FindByIdOrSlug(ctx, "ssn_single"); err != nil || d != nil {
		t.Fatalf("non-group shell with trashed agent should be hidden: %+v err=%v", d, err)
	}

	// Unlinked group shell has no trashed agent and stays visible with no agent.
	execSQL(t, `UPDATE agents SET is_deleted = NULL, deleted_at = NULL WHERE id IN ('agt_live', 'agt_trashed', 'agt_single_trashed')`)
	insertSessionRow(t, "ssn_solo", "solo", "u1", nil, &group.ID, "group", now)
	solo, err := s.FindByIdOrSlug(ctx, "ssn_solo")
	if err != nil || solo == nil || solo.Agent != nil || solo.Group == nil {
		t.Fatalf("unlinked group shell detail: %+v err=%v", solo, err)
	}

	// Session group soft-deleted row is still returned through the session
	// left-join (baseline join has no trash/scope filter), while SessionGroupStore
	// itself hides it.
	execSQL(t, `UPDATE session_groups SET is_deleted = true, deleted_at = now() WHERE id = $1`, group.ID)
	joined, err := s.FindByIdOrSlug(ctx, "ssn_group")
	if err != nil || joined == nil || joined.Group == nil || joined.Group.IsDeleted == nil || !*joined.Group.IsDeleted {
		t.Fatalf("baseline left join should still expose soft-deleted group: %+v err=%v", joined, err)
	}
	if g, err := groups.FindByID(ctx, group.ID); err != nil || g != nil {
		t.Fatalf("SessionGroupStore must hide soft-deleted group: %+v err=%v", g, err)
	}
}

func TestSessionStoreNilDBAndCanceledContext(t *testing.T) {
	ctx := context.Background()
	nilStore := store.NewSessionStore(nil, store.SessionStoreOptions{UserID: "u1"})
	checks := []struct {
		name string
		err  error
	}{
		{"Query", errFrom(nilStore.Query(ctx, store.SessionQueryOptions{}))},
		{"FindByIdOrSlug", errFrom(nilStore.FindByIdOrSlug(ctx, "x"))},
		{"HasMoreThanN", errFrom(nilStore.HasMoreThanN(ctx, 1))},
		{"Create", errFrom(nilStore.Create(ctx, store.CreateSessionParams{}))},
		{"CreateInbox", errFrom(nilStore.CreateInbox(ctx, nil))},
		{"Delete", errFrom(nilStore.Delete(ctx, "x"))},
		{"BatchDelete", errFrom(nilStore.BatchDelete(ctx, []string{"x"}))},
		{"DeleteAll", errFrom(nilStore.DeleteAll(ctx))},
		{"DeleteEmptyShellsByIDs", errFrom(nilStore.DeleteEmptyShellsByIDs(ctx, []string{"x"}))},
		{"Update", errFrom(nilStore.Update(ctx, "x", store.SessionUpdate{
			Title: store.SetOptional[*string](strPtr("x")),
		}))},
	}
	for _, check := range checks {
		if !errors.Is(check.err, store.ErrNilDB) {
			t.Fatalf("SessionStore.%s nil db error = %v, want ErrNilDB", check.name, check.err)
		}
	}

	nilGroups := store.NewSessionGroupStore(nil, store.SessionGroupStoreOptions{UserID: "u1"})
	groupChecks := []struct {
		name string
		err  error
	}{
		{"Create", errFrom(nilGroups.Create(ctx, store.SessionGroupCreateInput{Name: "g"}))},
		{"Delete", errFrom(nilGroups.Delete(ctx, "g"))},
		{"DeleteAll", errFrom(nilGroups.DeleteAll(ctx))},
		{"Query", errFrom(nilGroups.Query(ctx))},
		{"FindByID", errFrom(nilGroups.FindByID(ctx, "g"))},
		{"Update", errFrom(nilGroups.Update(ctx, "g", store.SessionGroupUpdate{}))},
		{"PublishToWorkspace", errFrom(nilGroups.PublishToWorkspace(ctx, "g"))},
		{"UpdateOrder", nilGroups.UpdateOrder(ctx, []store.SessionGroupSort{{ID: "g", Sort: 1}})},
	}
	for _, check := range groupChecks {
		if !errors.Is(check.err, store.ErrNilDB) {
			t.Fatalf("SessionGroupStore.%s nil db error = %v, want ErrNilDB", check.name, check.err)
		}
	}

	resetSessionFixtures(t)
	insertUser(t, "u1")
	realSessions := store.NewSessionStore(testDB, store.SessionStoreOptions{UserID: "u1"})
	realGroups := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "u1"})
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	canceledChecks := []struct {
		name string
		err  error
	}{
		{"sessions.Query", errFrom(realSessions.Query(canceled, store.SessionQueryOptions{}))},
		{"sessions.FindByIdOrSlug", errFrom(realSessions.FindByIdOrSlug(canceled, "x"))},
		{"sessions.Create", errFrom(realSessions.Create(canceled, store.CreateSessionParams{}))},
		{"sessions.Delete", errFrom(realSessions.Delete(canceled, "x"))},
		{"sessions.BatchDelete", errFrom(realSessions.BatchDelete(canceled, []string{"x"}))},
		{"sessions.DeleteAll", errFrom(realSessions.DeleteAll(canceled))},
		{"sessions.Update", errFrom(realSessions.Update(canceled, "x", store.SessionUpdate{
			Title: store.SetOptional[*string](strPtr("x")),
		}))},
		{"groups.Create", errFrom(realGroups.Create(canceled, store.SessionGroupCreateInput{Name: "g"}))},
		{"groups.Query", errFrom(realGroups.Query(canceled))},
		{"groups.FindByID", errFrom(realGroups.FindByID(canceled, "g"))},
		{"groups.Update", errFrom(realGroups.Update(canceled, "g", store.SessionGroupUpdate{}))},
		{"groups.Delete", errFrom(realGroups.Delete(canceled, "g"))},
		{"groups.UpdateOrder", realGroups.UpdateOrder(canceled, []store.SessionGroupSort{{ID: "g", Sort: 1}})},
		{"groups.PublishToWorkspace", errFrom(realGroups.PublishToWorkspace(canceled, "g"))},
	}
	for _, check := range canceledChecks {
		if check.err == nil || !errors.Is(check.err, context.Canceled) {
			t.Fatalf("%s with canceled ctx error = %v, want context.Canceled", check.name, check.err)
		}
	}
}

func errFrom(_ any, err error) error { return err }
