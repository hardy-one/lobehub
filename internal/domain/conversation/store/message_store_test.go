package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestMessageStoreCreateFindUpdateRoundTrip(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertSession(t, "ses_a", "alice", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice"})
	insertThreadFixture(t, "thd_a", "tpc_a", "alice", nil, "continuation", nil, false)
	insertMessageGroupFixture(t, "mg_a", "tpc_a", "alice", nil)

	fixed := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	createdAt := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "alice",
		Clock:  fixedClock(fixed),
	})

	editorData := map[string]any{"blocks": []any{"x"}}
	reasoning := map[string]any{"content": "think"}
	search := map[string]any{"query": "q"}
	errorValue := map[string]any{"type": "error"}
	tools := []any{map[string]any{"id": "call_1", "identifier": "search"}}
	root, err := s.Create(ctx, store.CreateMessageInput{
		Role:          "user",
		Content:       ptr("hello"),
		EditorData:    editorData,
		Summary:       ptr("summary"),
		Reasoning:     reasoning,
		Search:        search,
		Metadata:      map[string]any{"keep": "yes", "usage": map[string]any{"legacy": 1.0}},
		Model:         ptr("gpt-4o"),
		Provider:      ptr("openai"),
		Favorite:      boolPtr(true),
		Error:         errorValue,
		Tools:         tools,
		TraceID:       ptr("trace-1"),
		ObservationID: ptr("obs-1"),
		ClientID:      ptr("client-1"),
		SessionID:     ptr("ses_a"),
		TopicID:       ptr("tpc_a"),
		AgentID:       ptr("agt_a"),
		CreatedAt:     &createdAt,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(root.ID, "msg_") || len(root.ID) != 22 {
		t.Fatalf("generated id = %q, want msg_<18>", root.ID)
	}
	if root.Role != "user" || root.Content == nil || *root.Content != "hello" {
		t.Fatalf("role/content = %q/%v", root.Role, root.Content)
	}
	if root.Summary == nil || *root.Summary != "summary" || root.Model == nil || *root.Model != "gpt-4o" ||
		root.Provider == nil || *root.Provider != "openai" || root.Favorite == nil || !*root.Favorite {
		t.Fatalf("scalar fields did not round-trip: %#v", root)
	}
	if root.UserID != "alice" || root.WorkspaceID != nil || root.SessionID == nil || *root.SessionID != "ses_a" ||
		root.TopicID == nil || *root.TopicID != "tpc_a" || root.AgentID == nil || *root.AgentID != "agt_a" {
		t.Fatalf("references/ownership did not round-trip: %#v", root)
	}
	if root.ClientID == nil || *root.ClientID != "client-1" || root.TraceID == nil || *root.TraceID != "trace-1" ||
		root.ObservationID == nil || *root.ObservationID != "obs-1" {
		t.Fatalf("client/trace fields did not round-trip: %#v", root)
	}
	if root.Metadata["keep"] != "yes" {
		t.Fatalf("metadata = %#v", root.Metadata)
	}
	if _, exists := root.Metadata["usage"]; exists {
		t.Fatalf("metadata still carries usage: %#v", root.Metadata)
	}
	if root.Usage["legacy"] != float64(1) {
		t.Fatalf("legacy usage not promoted: %#v", root.Usage)
	}
	if root.EditorData == nil || root.Reasoning == nil || root.Search == nil || root.Error == nil || root.Tools == nil {
		t.Fatalf("json values missing: %#v", root)
	}
	if !root.CreatedAt.Equal(createdAt) || !root.UpdatedAt.Equal(fixed) || !root.AccessedAt.Equal(fixed) {
		t.Fatalf("timestamps = %v/%v/%v", root.CreatedAt, root.UpdatedAt, root.AccessedAt)
	}
	if root.DeletedAt != nil || root.IsDeleted != nil || root.SoftDeleted() {
		t.Fatalf("new row carries soft-delete state: %#v", root)
	}

	// Defaults and explicit id; groupId clears sessionId.
	defaults, err := s.Create(ctx, store.CreateMessageInput{Role: "assistant"})
	if err != nil {
		t.Fatalf("Create defaults: %v", err)
	}
	if defaults.Favorite == nil || *defaults.Favorite {
		t.Fatalf("default favorite = %v, want false", defaults.Favorite)
	}
	if defaults.Content != nil || defaults.Metadata != nil || defaults.SessionID != nil {
		t.Fatalf("default nullable fields not nil: %#v", defaults)
	}
	withExplicitID, err := s.Create(ctx, store.CreateMessageInput{
		ID:        "msg_explicit",
		Role:      "assistant",
		GroupID:   ptr("grp_a"),
		SessionID: ptr("ses_a"),
	})
	if err != nil {
		t.Fatalf("Create explicit: %v", err)
	}
	if withExplicitID.ID != "msg_explicit" {
		t.Fatalf("explicit id = %q", withExplicitID.ID)
	}
	if withExplicitID.SessionID != nil {
		t.Fatalf("group message kept session: %v", *withExplicitID.SessionID)
	}
	if withExplicitID.GroupID == nil || *withExplicitID.GroupID != "grp_a" {
		t.Fatalf("group id = %v", withExplicitID.GroupID)
	}

	// FindByID / FindByIDs / FindByClientID.
	found, err := s.FindByID(ctx, root.ID)
	if err != nil || found == nil || found.ID != root.ID {
		t.Fatalf("FindByID = %#v, %v", found, err)
	}
	if missing, err := s.FindByID(ctx, "msg_missing"); err != nil || missing != nil {
		t.Fatalf("FindByID missing = %#v, %v", missing, err)
	}
	byIDs, err := s.FindByIDs(ctx, []string{withExplicitID.ID, "msg_missing", root.ID, withExplicitID.ID})
	if err != nil {
		t.Fatalf("FindByIDs: %v", err)
	}
	if got := messageIDs(byIDs); len(got) != 2 || got[0] != withExplicitID.ID || got[1] != root.ID {
		t.Fatalf("FindByIDs order = %v", got)
	}
	byClient, err := s.FindByClientID(ctx, "client-1")
	if err != nil || byClient == nil || byClient.ID != root.ID {
		t.Fatalf("FindByClientID = %#v, %v", byClient, err)
	}
	if absent, err := s.FindByClientID(ctx, "nope"); err != nil || absent != nil {
		t.Fatalf("FindByClientID absent = %#v, %v", absent, err)
	}

	// Update scalar fields, metadata merge/usage promotion, clear NULL, and
	// ensured updated_at is not advanced (baseline MessageModel.update).
	updated, err := s.Update(ctx, root.ID, store.MessageUpdate{
		Role:          store.SetOptional(ptr("assistant")),
		Content:       store.SetOptional(ptr("a" + string(rune(0)) + "b")),
		EditorData:    store.SetOptional(any(map[string]any{"blocks": []any{"y"}})),
		Error:         store.SetOptional(any(map[string]any{"type": "new"})),
		Model:         store.ClearOptional[*string](),
		Provider:      store.SetOptional(ptr("anthropic")),
		Reasoning:     store.SetOptional(any(map[string]any{"content": "next"})),
		Search:        store.SetOptional(any(nil)),
		Tools:         store.SetOptional(any(nil)),
		TraceID:       store.SetOptional(ptr("trace-2")),
		ObservationID: store.ClearOptional[*string](),
		Metadata: store.SetOptional(map[string]any{
			"nested": map[string]any{"b": 2.0},
			"arr":    []any{3.0},
			"usage":  map[string]any{"new": 2.0},
		}),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Role != "assistant" || updated.Content == nil || *updated.Content != "ab" {
		t.Fatalf("updated role/content = %q/%v", updated.Role, updated.Content)
	}
	if updated.Model != nil || updated.Provider == nil || *updated.Provider != "anthropic" {
		t.Fatalf("model/provider = %v/%v", updated.Model, updated.Provider)
	}
	if updated.TraceID == nil || *updated.TraceID != "trace-2" || updated.ObservationID != nil {
		t.Fatalf("trace/observation = %v/%v", updated.TraceID, updated.ObservationID)
	}
	if updated.Search != nil || updated.Tools != nil {
		t.Fatalf("cleared json fields = %v/%v", updated.Search, updated.Tools)
	}
	if updated.Metadata["keep"] != "yes" || updated.Metadata["nested"].(map[string]any)["b"] != float64(2) ||
		len(updated.Metadata["arr"].([]any)) != 1 || updated.Metadata["arr"].([]any)[0] != float64(3) {
		t.Fatalf("merged metadata = %#v", updated.Metadata)
	}
	if _, exists := updated.Metadata["usage"]; exists {
		t.Fatalf("metadata kept usage: %#v", updated.Metadata)
	}
	if updated.Usage["new"] != float64(2) {
		t.Fatalf("promoted usage = %#v", updated.Usage)
	}
	if !updated.UpdatedAt.Equal(fixed) {
		t.Fatalf("updated_at advanced to %v, want %v", updated.UpdatedAt, fixed)
	}

	// Usage-only patch cleans metadata.usage and replaces usage.
	usageOnly, err := s.Update(ctx, root.ID, store.MessageUpdate{
		Usage: store.SetOptional(map[string]any{"total": 5.0}),
	})
	if err != nil {
		t.Fatalf("Update usage: %v", err)
	}
	if usageOnly.Usage["total"] != float64(5) {
		t.Fatalf("usage-only = %#v", usageOnly.Usage)
	}
	if _, exists := usageOnly.Metadata["usage"]; exists {
		t.Fatalf("usage-only left metadata.usage: %#v", usageOnly.Metadata)
	}
	if usageOnly.Metadata["nested"] == nil {
		t.Fatalf("usage-only lost metadata: %#v", usageOnly.Metadata)
	}

	// Explicit metadata clear to SQL NULL and empty patch no-op.
	cleared, err := s.Update(ctx, root.ID, store.MessageUpdate{
		Metadata: store.ClearOptional[map[string]any](),
	})
	if err != nil {
		t.Fatalf("Update clear metadata: %v", err)
	}
	if cleared.Metadata != nil {
		t.Fatalf("cleared metadata = %#v, want nil", cleared.Metadata)
	}
	noop, err := s.Update(ctx, root.ID, store.MessageUpdate{})
	if err != nil || noop == nil || noop.ID != root.ID {
		t.Fatalf("empty patch Update = %#v, %v", noop, err)
	}
	if missing, err := s.Update(ctx, "msg_missing", store.MessageUpdate{Content: store.SetOptional(ptr("x"))}); err != nil || missing != nil {
		t.Fatalf("Update missing = %#v, %v", missing, err)
	}

	// UpdateMetadata deep merge + usage promotion, no updated_at change.
	metadataUpdated, err := s.UpdateMetadata(ctx, root.ID, map[string]any{
		"deep":  map[string]any{"k": "v"},
		"usage": map[string]any{"meta": 3.0},
	})
	if err != nil {
		t.Fatalf("UpdateMetadata: %v", err)
	}
	if metadataUpdated.Metadata["deep"].(map[string]any)["k"] != "v" {
		t.Fatalf("UpdateMetadata merge = %#v", metadataUpdated.Metadata)
	}
	if metadataUpdated.Usage["meta"] != float64(3) {
		t.Fatalf("UpdateMetadata usage = %#v", metadataUpdated.Usage)
	}
	if _, exists := metadataUpdated.Metadata["usage"]; exists {
		t.Fatalf("UpdateMetadata kept metadata.usage: %#v", metadataUpdated.Metadata)
	}
	if !metadataUpdated.UpdatedAt.Equal(fixed) {
		t.Fatalf("UpdateMetadata advanced updated_at: %v", metadataUpdated.UpdatedAt)
	}
	if missing, err := s.UpdateMetadata(ctx, "msg_missing", map[string]any{"x": 1.0}); err != nil || missing != nil {
		t.Fatalf("UpdateMetadata missing = %#v, %v", missing, err)
	}
	if _, err := s.UpdateMetadata(ctx, root.ID, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("UpdateMetadata nil patch err = %v", err)
	}

	// Invalid role updates fail before touching the row.
	if _, err := s.Update(ctx, root.ID, store.MessageUpdate{Role: store.SetOptional(ptr("bogus"))}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid role err = %v", err)
	}
	if _, err := s.Update(ctx, root.ID, store.MessageUpdate{Role: store.ClearOptional[*string]()}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("cleared role err = %v", err)
	}
}

func TestMessageStoreCreateValidationConflictsAndBatch(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertSession(t, "ses_a", "alice", nil)
	insertSession(t, "ses_bob", "bob", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice"})
	insertTopicRow(t, topicFixture{ID: "tpc_bob", UserID: "bob"})
	insertThreadFixture(t, "thd_a", "tpc_a", "alice", nil, "continuation", nil, false)
	insertMessageGroupFixture(t, "mg_a", "tpc_a", "alice", nil)

	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	if _, err := s.Create(ctx, store.CreateMessageInput{Role: "bogus"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid role err = %v", err)
	}
	if _, err := store.NewMessageStore(testDB, store.MessageStoreOptions{}).Create(ctx, store.CreateMessageInput{Role: "user"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing user err = %v", err)
	}
	if _, err := s.Create(ctx, store.CreateMessageInput{Role: "user", EditorData: make(chan int)}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad json err = %v", err)
	}

	crossRefCases := []store.CreateMessageInput{
		{Role: "user", TopicID: ptr("tpc_bob")},
		{Role: "user", SessionID: ptr("ses_bob")},
		{Role: "user", TopicID: ptr("tpc_missing")},
		{Role: "user", ThreadID: ptr("thd_missing")},
		{Role: "user", AgentID: ptr("agt_missing")},
		{Role: "user", GroupID: ptr("grp_missing")},
		{Role: "user", ParentID: ptr("msg_missing")},
		{Role: "user", QuotaID: ptr("msg_missing")},
		{Role: "user", MessageGroupID: ptr("mg_missing")},
	}
	for i, input := range crossRefCases {
		if _, err := s.Create(ctx, input); !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("case %d (%#v) err = %v, want ErrReferenceViolation", i, input, err)
		}
	}

	// Agent-share visitor topics are excluded unless opt-in.
	insertTopicRow(t, topicFixture{
		ID: "tpc_visitor", UserID: "alice", SenderID: ptr("visitor-1"),
	})
	if _, err := s.Create(ctx, store.CreateMessageInput{Role: "user", TopicID: ptr("tpc_visitor")}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("visitor topic create err = %v", err)
	}
	visitorStore := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "alice", IncludeShareVisitor: true,
	})
	if _, err := visitorStore.Create(ctx, store.CreateMessageInput{Role: "user", TopicID: ptr("tpc_visitor")}); err != nil {
		t.Fatalf("visitor opt-in create: %v", err)
	}

	// Unique constraint conflicts map to typed sentinels without leaking values.
	if _, err := s.Create(ctx, store.CreateMessageInput{Role: "user", ClientID: ptr("client-secret-xyz")}); err != nil {
		t.Fatalf("create client: %v", err)
	}
	_, err := s.Create(ctx, store.CreateMessageInput{Role: "user", ClientID: ptr("client-secret-xyz")})
	if !errors.Is(err, store.ErrMessageClientIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("client conflict err = %v", err)
	}
	if strings.Contains(err.Error(), "client-secret-xyz") || strings.Contains(strings.ToLower(err.Error()), "insert") {
		t.Fatalf("error leaks SQL/value: %v", err)
	}
	if _, err := s.Create(ctx, store.CreateMessageInput{Role: "user", ID: "msg_fixed"}); err != nil {
		t.Fatalf("create explicit: %v", err)
	}
	_, err = s.Create(ctx, store.CreateMessageInput{Role: "user", ID: "msg_fixed"})
	if !errors.Is(err, store.ErrMessageIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("id conflict err = %v", err)
	}
	longRole := strings.Repeat("x", 300)
	if _, err := s.Create(ctx, store.CreateMessageInput{Role: longRole}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long role err = %v", err)
	}

	// BatchCreate preserves order and rolls back on failure.
	firstAt := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	records, err := s.BatchCreate(ctx, []store.CreateMessageInput{
		{ID: "msg_b1", Role: "user", Content: ptr("one"), CreatedAt: &firstAt},
		{ID: "msg_b2", Role: "assistant", Content: ptr("two"), ParentID: ptr("msg_b1")},
	})
	if err != nil {
		t.Fatalf("BatchCreate: %v", err)
	}
	if got := messageIDs(records); len(got) != 2 || got[0] != "msg_b1" || got[1] != "msg_b2" {
		t.Fatalf("batch order = %v", got)
	}
	if records[1].ParentID == nil || *records[1].ParentID != "msg_b1" {
		t.Fatalf("batch parent = %v", records[1].ParentID)
	}
	if _, err := s.BatchCreate(ctx, []store.CreateMessageInput{
		{ID: "msg_b3", Role: "user"},
		{ID: "msg_b4", Role: "bogus"},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("batch invalid err = %v", err)
	}
	if queryMessageExists(t, "msg_b3") {
		t.Fatal("batch failure did not roll back")
	}
	emptyBatch, err := s.BatchCreate(ctx, nil)
	if err != nil || len(emptyBatch) != 0 {
		t.Fatalf("empty batch = %#v, %v", emptyBatch, err)
	}
}

func TestMessageStoreScopeVisibilityAndContext(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertTopicRow(t, topicFixture{ID: "tpc_pub", UserID: "alice"})
	insertTopicRow(t, topicFixture{ID: "tpc_priv", UserID: "alice", Visibility: ptr("private")})
	insertTopicRow(t, topicFixture{ID: "tpc_bob_priv", UserID: "bob", Visibility: ptr("private")})
	insertTopicRow(t, topicFixture{ID: "tpc_visitor", UserID: "alice", SenderID: ptr("visitor")})
	insertTopicRow(t, topicFixture{
		ID: "tpc_trashed", UserID: "alice", DeletedAt: timePtr(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)),
		IsDeleted: boolPtr(true),
	})

	ctx := testContext(t)
	alice := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})
	aliceWS := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"),
	})
	bobWS := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws1"),
	})
	carolWS := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws1"),
	})

	// Personal rows.
	insertMessageFixture(t, messageFixture{ID: "m_personal", UserID: "alice"})
	insertMessageFixture(t, messageFixture{ID: "m_public_topic", UserID: "alice", TopicID: ptr("tpc_pub")})
	insertMessageFixture(t, messageFixture{ID: "m_private_topic", UserID: "alice", TopicID: ptr("tpc_priv")})
	insertMessageFixture(t, messageFixture{ID: "m_bob_topic", UserID: "bob", TopicID: ptr("tpc_bob_priv")})
	insertMessageFixture(t, messageFixture{ID: "m_visitor_topic", UserID: "alice", TopicID: ptr("tpc_visitor")})
	insertMessageFixture(t, messageFixture{ID: "m_trashed_topic", UserID: "alice", TopicID: ptr("tpc_trashed")})
	insertMessageFixture(t, messageFixture{
		ID: "m_deleted", UserID: "alice", DeletedAt: timePtr(time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)),
		IsDeleted: boolPtr(true),
	})
	// Workspace rows.
	insertMessageFixture(t, messageFixture{ID: "m_ws_personal", UserID: "alice", WorkspaceID: ptr("ws1")})

	// Personal Alice sees own personal message and public-topic personal message,
	// but not visitor/trashed-topic/deleted or other-user rows.
	for _, id := range []string{"m_personal", "m_public_topic", "m_private_topic"} {
		rec, err := alice.FindByID(ctx, id)
		if err != nil || rec == nil {
			t.Fatalf("alice FindByID(%s) = %#v, %v", id, rec, err)
		}
	}
	for _, id := range []string{"m_bob_topic", "m_visitor_topic", "m_trashed_topic", "m_deleted", "m_ws_personal"} {
		if rec, err := alice.FindByID(ctx, id); err != nil || rec != nil {
			t.Fatalf("alice FindByID(%s) = %#v, %v, want nil", id, rec, err)
		}
	}

	// Workspace scope: topicless workspace rows and public-topic workspace rows
	// are visible to workspace members; private topics are creator-only; personal
	// rows stay invisible.
	bobRec, err := bobWS.FindByID(ctx, "m_ws_personal")
	if err != nil || bobRec == nil {
		t.Fatalf("bob workspace FindByID(m_ws_personal) = %#v, %v", bobRec, err)
	}
	if rec, err := bobWS.FindByID(ctx, "m_personal"); err != nil || rec != nil {
		t.Fatalf("bob workspace saw personal message: %#v, %v", rec, err)
	}
	// Insert workspace messages in workspace topics to test visibility fence.
	insertTopicRow(t, topicFixture{ID: "tpc_ws_pub", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: ptr("public")})
	insertTopicRow(t, topicFixture{ID: "tpc_ws_priv", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: ptr("private")})
	insertMessageFixture(t, messageFixture{ID: "m_ws_privmsg", UserID: "alice", WorkspaceID: ptr("ws1"), TopicID: ptr("tpc_ws_priv")})
	insertMessageFixture(t, messageFixture{ID: "m_ws_pubmsg", UserID: "alice", WorkspaceID: ptr("ws1"), TopicID: ptr("tpc_ws_pub")})
	if rec, err := aliceWS.FindByID(ctx, "m_ws_privmsg"); err != nil || rec == nil {
		t.Fatalf("alice own private topic message = %#v, %v", rec, err)
	}
	if rec, err := bobWS.FindByID(ctx, "m_ws_privmsg"); err != nil || rec != nil {
		t.Fatalf("bob saw alice private topic message: %#v, %v", rec, err)
	}
	if rec, err := bobWS.FindByID(ctx, "m_ws_pubmsg"); err != nil || rec == nil {
		t.Fatalf("bob public topic message = %#v, %v", rec, err)
	}
	_ = carolWS

	// IncludeShareVisitor opts in.
	visitor := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "alice", IncludeShareVisitor: true,
	})
	if rec, err := visitor.FindByID(ctx, "m_visitor_topic"); err != nil || rec == nil {
		t.Fatalf("visitor opt-in = %#v, %v", rec, err)
	}

	// FindByIDs preserves order, dedupes and omits hidden rows.
	ids, err := alice.FindByIDs(ctx, []string{"m_public_topic", "m_deleted", "m_personal", "m_public_topic", "m_bob_topic"})
	if err != nil {
		t.Fatalf("FindByIDs: %v", err)
	}
	if got := messageIDs(ids); len(got) != 2 || got[0] != "m_public_topic" || got[1] != "m_personal" {
		t.Fatalf("FindByIDs scope order = %v", got)
	}

	// Canceled context propagates.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alice.Create(canceledCtx, store.CreateMessageInput{Role: "user"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Create err = %v", err)
	}
	if _, err := alice.FindByID(canceledCtx, "m_personal"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindByID err = %v", err)
	}
}
