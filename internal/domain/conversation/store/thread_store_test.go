package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestThreadStoreCreateFindUpdateDeleteRoundTrip(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice", Favorite: boolPtr(false), Title: ptr("topic")})
	insertTopicRow(t, topicFixture{ID: "tpc_bob", UserID: "bob", Favorite: boolPtr(false), Title: ptr("bob topic")})
	insertMessageForTopic(t, "msg_src", "tpc_a", "alice")
	insertThreadForTopic(t, "thd_parent", "tpc_a", "alice")

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clock := t0
	ctx := testContext(t)
	s := store.NewThreadStore(testDB, store.ThreadStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return clock },
	})

	metadata := map[string]any{"subagentType": "Explore", "nested": map[string]any{"n": float64(1)}}
	editor := map[string]any{"blocks": []any{"x"}}
	created, err := s.Create(ctx, store.CreateThreadInput{
		Title:           ptr("First thread"),
		Content:         ptr("hello"),
		EditorData:      editor,
		Type:            "continuation",
		TopicID:         "tpc_a",
		SourceMessageID: ptr("msg_src"),
		ParentThreadID:  ptr("thd_parent"),
		ClientID:        ptr("client-1"),
		AgentID:         ptr("agt_a"),
		GroupID:         ptr("grp_a"),
		Metadata:        metadata,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(created.ID, "thd_") || len(created.ID) != 20 {
		t.Fatalf("generated id = %q, want thd_<16>", created.ID)
	}
	if created.UserID != "alice" || created.WorkspaceID != nil {
		t.Fatalf("ownership = user %q workspace %v", created.UserID, created.WorkspaceID)
	}
	if created.Type != "continuation" || created.TopicID != "tpc_a" {
		t.Fatalf("type/topic = %q/%q", created.Type, created.TopicID)
	}
	if created.Status == nil || *created.Status != "active" {
		t.Fatalf("default Status = %v, want active", created.Status)
	}
	if created.Title == nil || *created.Title != "First thread" ||
		created.Content == nil || *created.Content != "hello" ||
		created.ClientID == nil || *created.ClientID != "client-1" ||
		created.SourceMessageID == nil || *created.SourceMessageID != "msg_src" ||
		created.ParentThreadID == nil || *created.ParentThreadID != "thd_parent" ||
		created.AgentID == nil || *created.AgentID != "agt_a" ||
		created.GroupID == nil || *created.GroupID != "grp_a" {
		t.Fatalf("scalar/reference columns did not round-trip: %#v", created)
	}
	if !reflect.DeepEqual(created.EditorData, editor) || !reflect.DeepEqual(created.Metadata, metadata) {
		t.Fatalf("json columns = %#v / %#v", created.EditorData, created.Metadata)
	}
	if created.LastActiveAt == nil || !created.LastActiveAt.Equal(t0) ||
		!created.CreatedAt.Equal(t0) || !created.UpdatedAt.Equal(t0) || !created.AccessedAt.Equal(t0) {
		t.Fatalf("timestamps = %v/%v/%v/%v, want %v",
			created.LastActiveAt, created.CreatedAt, created.UpdatedAt, created.AccessedAt, t0)
	}
	if created.DeletedAt != nil || created.IsDeleted != nil || created.SoftDeleted() {
		t.Fatalf("new row carries soft-delete state: %#v", created)
	}

	// Explicit id, explicit status and blank reference pointers normalize to NULL.
	defaults, err := s.Create(ctx, store.CreateThreadInput{
		ID:              "thd_explicit",
		Type:            "standalone",
		Status:          ptr("completed"),
		TopicID:         "tpc_a",
		SourceMessageID: ptr("   "),
		ParentThreadID:  ptr(""),
		AgentID:         ptr(" "),
		GroupID:         ptr("\t"),
	})
	if err != nil {
		t.Fatalf("Create explicit: %v", err)
	}
	if defaults.ID != "thd_explicit" || defaults.Type != "standalone" ||
		defaults.Status == nil || *defaults.Status != "completed" {
		t.Fatalf("explicit create = %#v", defaults)
	}
	if defaults.SourceMessageID != nil || defaults.ParentThreadID != nil ||
		defaults.AgentID != nil || defaults.GroupID != nil {
		t.Fatalf("blank references were not normalized: %#v", defaults)
	}
	if defaults.Title != nil || defaults.Content != nil || defaults.EditorData != nil ||
		defaults.Metadata != nil || defaults.ClientID != nil {
		t.Fatalf("default nullable columns not NULL: %#v", defaults)
	}

	found, err := s.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if found == nil || found.ID != created.ID || found.Title == nil || *found.Title != "First thread" {
		t.Fatalf("FindByID = %#v", found)
	}
	if missing, err := s.FindByID(ctx, "thd_missing"); err != nil || missing != nil {
		t.Fatalf("FindByID missing = %#v, %v", missing, err)
	}
	if empty, err := s.FindByID(ctx, ""); err != nil || empty != nil {
		t.Fatalf("FindByID empty = %#v, %v", empty, err)
	}

	// Update every mutable column, including explicit clears.
	t1 := t0.Add(time.Hour)
	clock = t1
	updatedEditor := map[string]any{"blocks": []any{"y"}}
	updatedMetadata := map[string]any{"fresh": "metadata"}
	rec, err := s.Update(ctx, created.ID, store.ThreadUpdate{
		Title:           store.SetOptional(ptr("Updated title")),
		Content:         store.SetOptional(ptr("new content")),
		EditorData:      store.SetOptional[any](updatedEditor),
		Type:            store.SetOptional(ptr("eval")),
		Status:          store.SetOptional(ptr("failed")),
		SourceMessageID: store.ClearOptional[*string](),
		ParentThreadID:  store.SetOptional(ptr("thd_parent")),
		ClientID:        store.SetOptional(ptr("client-2")),
		AgentID:         store.ClearOptional[*string](),
		GroupID:         store.SetOptional(ptr("grp_a")),
		Metadata:        store.SetOptional(updatedMetadata),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if rec == nil || rec.Title == nil || *rec.Title != "Updated title" ||
		rec.Content == nil || *rec.Content != "new content" ||
		rec.Type != "eval" || rec.Status == nil || *rec.Status != "failed" ||
		rec.ClientID == nil || *rec.ClientID != "client-2" ||
		rec.GroupID == nil || *rec.GroupID != "grp_a" {
		t.Fatalf("updated scalars = %#v", rec)
	}
	if rec.SourceMessageID != nil || rec.AgentID != nil {
		t.Fatalf("cleared fields still present: %#v", rec)
	}
	if rec.ParentThreadID == nil || *rec.ParentThreadID != "thd_parent" {
		t.Fatalf("parent = %v", rec.ParentThreadID)
	}
	if !reflect.DeepEqual(rec.EditorData, updatedEditor) || !reflect.DeepEqual(rec.Metadata, updatedMetadata) {
		t.Fatalf("updated json = %#v / %#v", rec.EditorData, rec.Metadata)
	}
	if !rec.UpdatedAt.Equal(t1) || !rec.CreatedAt.Equal(t0) || !rec.AccessedAt.Equal(t0) ||
		rec.LastActiveAt == nil || !rec.LastActiveAt.Equal(t0) {
		t.Fatalf("updated timestamps = %v/%v/%v/%v", rec.UpdatedAt, rec.CreatedAt, rec.AccessedAt, rec.LastActiveAt)
	}

	// Clearing status writes SQL NULL; empty patch still advances updated_at.
	t2 := t1.Add(time.Hour)
	clock = t2
	cleared, err := s.Update(ctx, created.ID, store.ThreadUpdate{
		Status: store.ClearOptional[*string](),
	})
	if err != nil || cleared == nil || cleared.Status != nil {
		t.Fatalf("clear status = %#v, %v", cleared, err)
	}
	if !cleared.UpdatedAt.Equal(t2) {
		t.Fatalf("clear status updatedAt = %v, want %v", cleared.UpdatedAt, t2)
	}
	t3 := t2.Add(time.Hour)
	clock = t3
	noop, err := s.Update(ctx, created.ID, store.ThreadUpdate{})
	if err != nil || noop == nil || !noop.UpdatedAt.Equal(t3) || noop.Title == nil ||
		*noop.Title != "Updated title" {
		t.Fatalf("empty patch = %#v, %v", noop, err)
	}
	if missing, err := s.Update(ctx, "thd_missing", store.ThreadUpdate{
		Title: store.SetOptional(ptr("x")),
	}); err != nil || missing != nil {
		t.Fatalf("Update missing = %#v, %v", missing, err)
	}

	// Update validation rejects self-parent, unknown enums and clearing type.
	if _, err := s.Update(ctx, created.ID, store.ThreadUpdate{
		ParentThreadID: store.SetOptional(ptr(created.ID)),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("self-parent update = %v, want ErrInvalidInput", err)
	}
	if _, err := s.Update(ctx, created.ID, store.ThreadUpdate{
		Type: store.SetOptional(ptr("bogus")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid type update = %v", err)
	}
	if _, err := s.Update(ctx, created.ID, store.ThreadUpdate{
		Type: store.SetOptional[*string](nil),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("clear type update = %v", err)
	}
	if _, err := s.Update(ctx, created.ID, store.ThreadUpdate{
		Status: store.SetOptional(ptr("bogus")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid status update = %v", err)
	}
	if _, err := s.Create(ctx, store.CreateThreadInput{
		ID: "thd_self", Type: "continuation", TopicID: "tpc_a", ParentThreadID: ptr("thd_self"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("self-parent create = %v", err)
	}

	// Delete is scoped to visible live rows and idempotent on miss.
	deleted, err := s.Delete(ctx, defaults.ID)
	if err != nil || deleted != 1 {
		t.Fatalf("Delete defaults = %d, %v", deleted, err)
	}
	if got, err := s.FindByID(ctx, defaults.ID); err != nil || got != nil {
		t.Fatalf("Find deleted = %#v, %v", got, err)
	}
	if deleted, err := s.Delete(ctx, defaults.ID); err != nil || deleted != 0 {
		t.Fatalf("Delete again = %d, %v", deleted, err)
	}
	if deleted, err := s.Delete(ctx, created.ID); err != nil || deleted != 1 {
		t.Fatalf("Delete created = %d, %v", deleted, err)
	}
	if deleted, err := s.Delete(ctx, ""); err != nil || deleted != 0 {
		t.Fatalf("Delete empty = %d, %v", deleted, err)
	}

	// DeleteAll removes only caller-created live threads in caller scope.
	for _, id := range []string{"thd_mine_1", "thd_mine_2"} {
		insertThreadRow(t, threadFixture{ID: id, TopicID: "tpc_a", UserID: "alice", Type: "continuation"})
	}
	insertThreadRow(t, threadFixture{ID: "thd_bob", TopicID: "tpc_bob", UserID: "bob", Type: "continuation"})
	if deleted, err := s.DeleteAll(ctx); err != nil || deleted != 3 {
		t.Fatalf("DeleteAll = %d, %v", deleted, err)
	}
	bobStore := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "bob"})
	if got, err := bobStore.FindByID(ctx, "thd_bob"); err != nil || got == nil {
		t.Fatalf("bob thread after alice DeleteAll = %#v, %v", got, err)
	}
}

func TestThreadStoreQueryFiltersPaginationAndOrdering(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertAgent(t, "agt_b", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice", Favorite: boolPtr(false)})
	insertTopicRow(t, topicFixture{ID: "tpc_b", UserID: "alice", Favorite: boolPtr(false)})
	insertTopicRow(t, topicFixture{ID: "tpc_bob", UserID: "bob", Favorite: boolPtr(false)})

	base := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	rows := []threadFixture{
		{ID: "thd_1", TopicID: "tpc_a", UserID: "alice", Type: "continuation", Status: ptr("active"),
			AgentID: ptr("agt_a"), GroupID: ptr("grp_a"), UpdatedAt: base, CreatedAt: base},
		{ID: "thd_2", TopicID: "tpc_a", UserID: "alice", Type: "standalone", Status: ptr("completed"),
			ParentThreadID: ptr("thd_1"), UpdatedAt: base.Add(time.Minute), CreatedAt: base},
		{ID: "thd_3", TopicID: "tpc_b", UserID: "alice", Type: "eval", Status: ptr("failed"),
			AgentID: ptr("agt_b"), UpdatedAt: base.Add(2 * time.Minute), CreatedAt: base},
		{ID: "thd_4", TopicID: "tpc_a", UserID: "alice", Type: "isolation", Status: nil,
			ParentThreadID: ptr("thd_1"), AgentID: ptr("agt_a"),
			UpdatedAt: base.Add(2 * time.Minute), CreatedAt: base},
		{ID: "thd_bob", TopicID: "tpc_bob", UserID: "bob", Type: "continuation", Status: ptr("active"),
			UpdatedAt: base.Add(3 * time.Minute), CreatedAt: base},
		{ID: "thd_deleted", TopicID: "tpc_a", UserID: "alice", Type: "continuation", Status: ptr("active"),
			UpdatedAt: base.Add(4 * time.Minute), CreatedAt: base, DeletedAt: timePtr(base), IsDeleted: boolPtr(true)},
	}
	for _, row := range rows {
		insertThreadRow(t, row)
	}

	ctx := testContext(t)
	s := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice"})
	threadIDs := func(items []*store.ThreadRecord) []string {
		ids := make([]string, len(items))
		for i, item := range items {
			ids[i] = item.ID
		}
		return ids
	}
	requireQuery := func(label string, params store.QueryThreadsParams, wantIDs []string, wantTotal int64) {
		t.Helper()
		result, err := s.Query(ctx, params)
		if err != nil {
			t.Fatalf("%s Query: %v", label, err)
		}
		if got := threadIDs(result.Items); !reflect.DeepEqual(got, wantIDs) {
			t.Fatalf("%s ids = %v, want %v", label, got, wantIDs)
		}
		if result.Total != wantTotal {
			t.Fatalf("%s total = %d, want %d", label, result.Total, wantTotal)
		}
	}

	requireQuery("all", store.QueryThreadsParams{}, []string{"thd_3", "thd_4", "thd_2", "thd_1"}, 4)
	requireQuery("topic", store.QueryThreadsParams{TopicID: ptr("tpc_a")}, []string{"thd_4", "thd_2", "thd_1"}, 3)
	requireQuery("parent null", store.QueryThreadsParams{ParentThreadID: ptr("")}, []string{"thd_3", "thd_1"}, 2)
	requireQuery("parent value", store.QueryThreadsParams{ParentThreadID: ptr("thd_1")}, []string{"thd_4", "thd_2"}, 2)
	requireQuery("agent null", store.QueryThreadsParams{AgentID: ptr("")}, []string{"thd_2"}, 1)
	requireQuery("agent value", store.QueryThreadsParams{AgentID: ptr("agt_a")}, []string{"thd_4", "thd_1"}, 2)
	requireQuery("group null", store.QueryThreadsParams{GroupID: ptr("")}, []string{"thd_3", "thd_4", "thd_2"}, 3)
	requireQuery("group value", store.QueryThreadsParams{GroupID: ptr("grp_a")}, []string{"thd_1"}, 1)
	requireQuery("types", store.QueryThreadsParams{Types: []string{"continuation", "eval"}}, []string{"thd_3", "thd_1"}, 2)
	requireQuery("statuses", store.QueryThreadsParams{Statuses: []string{"active", "completed"}}, []string{"thd_2", "thd_1"}, 2)
	requireQuery("status failed", store.QueryThreadsParams{Statuses: []string{"failed"}}, []string{"thd_3"}, 1)
	requireQuery("combined", store.QueryThreadsParams{
		TopicID: ptr("tpc_a"), Types: []string{"isolation", "standalone"},
	}, []string{"thd_4", "thd_2"}, 2)

	requireQuery("page 0", store.QueryThreadsParams{Current: 0, PageSize: 2}, []string{"thd_3", "thd_4"}, 4)
	requireQuery("page 1", store.QueryThreadsParams{Current: 1, PageSize: 2}, []string{"thd_2", "thd_1"}, 4)
	requireQuery("page 2", store.QueryThreadsParams{Current: 2, PageSize: 2}, []string{}, 4)
	requireQuery("page default size", store.QueryThreadsParams{Current: 0, PageSize: 0},
		[]string{"thd_3", "thd_4", "thd_2", "thd_1"}, 4)

	if _, err := s.Query(ctx, store.QueryThreadsParams{Types: []string{"bogus"}}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid type filter = %v", err)
	}
	if _, err := s.Query(ctx, store.QueryThreadsParams{Statuses: []string{"bogus"}}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid status filter = %v", err)
	}
	if _, err := s.Query(ctx, store.QueryThreadsParams{Current: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative current = %v", err)
	}
	if _, err := s.Query(ctx, store.QueryThreadsParams{PageSize: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative page size = %v", err)
	}
}

func TestThreadStoreScopeIsolationPersonalAndWorkspace(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	ws1 := ptr("ws1")
	ws2 := ptr("ws2")
	at := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	deletedAt := at.Add(time.Hour)

	topics := []topicFixture{
		{ID: "tpc_alice_personal", UserID: "alice", Favorite: boolPtr(false)},
		{ID: "tpc_alice_personal_private", UserID: "alice", Favorite: boolPtr(false), Visibility: ptr("private")},
		{ID: "tpc_bob_personal", UserID: "bob", Favorite: boolPtr(false)},
		{ID: "tpc_alice_ws1_public", UserID: "alice", WorkspaceID: ws1, Favorite: boolPtr(false), Visibility: ptr("public")},
		{ID: "tpc_alice_ws1_private", UserID: "alice", WorkspaceID: ws1, Favorite: boolPtr(false), Visibility: ptr("private")},
		{ID: "tpc_bob_ws1_public", UserID: "bob", WorkspaceID: ws1, Favorite: boolPtr(false), Visibility: ptr("public")},
		{ID: "tpc_bob_ws1_private", UserID: "bob", WorkspaceID: ws1, Favorite: boolPtr(false), Visibility: ptr("private")},
		{ID: "tpc_carol_ws2_public", UserID: "carol", WorkspaceID: ws2, Favorite: boolPtr(false), Visibility: ptr("public")},
		{ID: "tpc_alice_ws1_visitor", UserID: "alice", WorkspaceID: ws1, Favorite: boolPtr(false),
			Visibility: ptr("public"), SenderID: ptr("visitor-1")},
		{ID: "tpc_alice_ws1_trashed", UserID: "alice", WorkspaceID: ws1, Favorite: boolPtr(false),
			Visibility: ptr("public"), IsDeleted: boolPtr(true), DeletedAt: &deletedAt},
		{ID: "tpc_alice_ws1_deleted_at_only", UserID: "alice", WorkspaceID: ws1, Favorite: boolPtr(false),
			Visibility: ptr("public"), DeletedAt: &deletedAt},
	}
	for _, topic := range topics {
		insertTopicRow(t, topic)
	}

	threads := []threadFixture{
		{ID: "thd_ap", TopicID: "tpc_alice_personal", UserID: "alice", UpdatedAt: at},
		{ID: "thd_ap_priv", TopicID: "tpc_alice_personal_private", UserID: "alice", UpdatedAt: at},
		{ID: "thd_bp", TopicID: "tpc_bob_personal", UserID: "bob", UpdatedAt: at},
		{ID: "thd_aws_pub", TopicID: "tpc_alice_ws1_public", UserID: "alice", WorkspaceID: ws1, UpdatedAt: at},
		{ID: "thd_aws_priv", TopicID: "tpc_alice_ws1_private", UserID: "alice", WorkspaceID: ws1, UpdatedAt: at},
		{ID: "thd_bws_pub", TopicID: "tpc_bob_ws1_public", UserID: "bob", WorkspaceID: ws1, UpdatedAt: at},
		{ID: "thd_bws_priv", TopicID: "tpc_bob_ws1_private", UserID: "bob", WorkspaceID: ws1, UpdatedAt: at},
		{ID: "thd_cws2", TopicID: "tpc_carol_ws2_public", UserID: "carol", WorkspaceID: ws2, UpdatedAt: at},
		{ID: "thd_ws_visitor", TopicID: "tpc_alice_ws1_visitor", UserID: "alice", WorkspaceID: ws1, UpdatedAt: at},
		{ID: "thd_ws_trashed_topic", TopicID: "tpc_alice_ws1_trashed", UserID: "alice", WorkspaceID: ws1, UpdatedAt: at},
		{ID: "thd_ws_deleted_at_only", TopicID: "tpc_alice_ws1_deleted_at_only", UserID: "alice", WorkspaceID: ws1, UpdatedAt: at},
		{ID: "thd_ws_softdeleted", TopicID: "tpc_alice_ws1_public", UserID: "alice", WorkspaceID: ws1,
			UpdatedAt: at, DeletedAt: &deletedAt, IsDeleted: boolPtr(true)},
	}
	for _, thread := range threads {
		insertThreadRow(t, thread)
	}

	ctx := testContext(t)
	alicePersonal := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice"})
	bobPersonal := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "bob"})
	aliceWS1 := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice", WorkspaceID: ws1})
	bobWS1 := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "bob", WorkspaceID: ws1})
	aliceWS1Visitor := store.NewThreadStore(testDB, store.ThreadStoreOptions{
		UserID: "alice", WorkspaceID: ws1, IncludeShareVisitor: true,
	})
	aliceWS2 := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice", WorkspaceID: ws2})
	aliceBlankWS := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice", WorkspaceID: ptr("   ")})

	requireSet := func(label string, result store.QueryThreadsResult, want ...string) {
		t.Helper()
		got := make(map[string]struct{}, len(result.Items))
		for _, item := range result.Items {
			got[item.ID] = struct{}{}
		}
		if len(got) != len(want) || int(result.Total) != len(want) {
			t.Fatalf("%s = %v (total %d), want set %v", label, got, result.Total, want)
		}
		for _, id := range want {
			if _, ok := got[id]; !ok {
				t.Fatalf("%s = %v, want set %v", label, got, want)
			}
		}
	}

	query := func(s *store.ThreadStore) store.QueryThreadsResult {
		t.Helper()
		result, err := s.Query(ctx, store.QueryThreadsParams{})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		return result
	}
	requireSet("alice personal", query(alicePersonal), "thd_ap", "thd_ap_priv")
	requireSet("alice blank workspace = personal", query(aliceBlankWS), "thd_ap", "thd_ap_priv")
	requireSet("bob personal", query(bobPersonal), "thd_bp")
	requireSet("alice ws1", query(aliceWS1),
		"thd_aws_pub", "thd_aws_priv", "thd_bws_pub", "thd_ws_deleted_at_only")
	requireSet("bob ws1", query(bobWS1),
		"thd_aws_pub", "thd_bws_pub", "thd_bws_priv", "thd_ws_deleted_at_only")
	requireSet("alice ws1 include visitor", query(aliceWS1Visitor),
		"thd_aws_pub", "thd_aws_priv", "thd_bws_pub", "thd_ws_deleted_at_only", "thd_ws_visitor")
	requireSet("alice ws2", query(aliceWS2), "thd_cws2")

	// Cross-scope reads are hidden.
	hidden := []struct {
		name string
		s    *store.ThreadStore
		id   string
	}{
		{"personal other user", alicePersonal, "thd_bp"},
		{"personal workspace thread", alicePersonal, "thd_aws_pub"},
		{"personal visitor thread", alicePersonal, "thd_ws_visitor"},
		{"ws1 private teammate topic", bobWS1, "thd_aws_priv"},
		{"ws1 visitor thread", aliceWS1, "thd_ws_visitor"},
		{"ws1 trashed topic", aliceWS1, "thd_ws_trashed_topic"},
		{"ws1 soft-deleted thread", aliceWS1, "thd_ws_softdeleted"},
		{"ws2 thread from ws1", aliceWS1, "thd_cws2"},
		{"ws1 thread from ws2", aliceWS2, "thd_aws_pub"},
	}
	for _, tc := range hidden {
		if rec, err := tc.s.FindByID(ctx, tc.id); err != nil || rec != nil {
			t.Fatalf("%s FindByID = %#v, %v", tc.name, rec, err)
		}
		if deleted, err := tc.s.Delete(ctx, tc.id); err != nil || deleted != 0 {
			t.Fatalf("%s Delete = %d, %v", tc.name, deleted, err)
		}
	}

	// Workspace visibility applies to updates through the parent topic fence.
	if rec, err := aliceWS1.Update(ctx, "thd_bws_priv", store.ThreadUpdate{
		Title: store.SetOptional(ptr("hack")),
	}); err != nil || rec != nil {
		t.Fatalf("update hidden thread = %#v, %v", rec, err)
	}

	// DeleteAll only removes caller-created live threads in the caller scope.
	if deleted, err := aliceWS1.DeleteAll(ctx); err != nil || deleted != 3 {
		t.Fatalf("alice ws1 DeleteAll = %d, %v", deleted, err)
	}
	requireSet("bob ws1 after alice DeleteAll", query(bobWS1), "thd_bws_pub", "thd_bws_priv")
	requireSet("alice personal after ws DeleteAll", query(alicePersonal), "thd_ap", "thd_ap_priv")
}

func TestThreadStoreReferencesConflictsAndErrors(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertAgent(t, "agt_alice", "alice", nil, "public")
	insertAgent(t, "agt_bob", "bob", nil, "public")
	insertAgent(t, "agt_bob_ws1_priv", "bob", ptr("ws1"), "private")
	insertAgent(t, "agt_bob_ws1_pub", "bob", ptr("ws1"), "public")
	insertChatGroup(t, "grp_alice", "alice", nil, "public")
	insertChatGroup(t, "grp_bob", "bob", nil, "public")
	insertChatGroup(t, "grp_bob_ws1_priv", "bob", ptr("ws1"), "private")
	insertChatGroup(t, "grp_bob_ws1_pub", "bob", ptr("ws1"), "public")
	insertTopicRow(t, topicFixture{ID: "tpc_alice", UserID: "alice", Favorite: boolPtr(false)})
	insertTopicRow(t, topicFixture{ID: "tpc_bob", UserID: "bob", Favorite: boolPtr(false)})
	insertTopicRow(t, topicFixture{ID: "tpc_alice_ws1", UserID: "alice", WorkspaceID: ptr("ws1"),
		Favorite: boolPtr(false), Visibility: ptr("public")})
	insertTopicRow(t, topicFixture{ID: "tpc_bob_ws1_pub", UserID: "bob", WorkspaceID: ptr("ws1"),
		Favorite: boolPtr(false), Visibility: ptr("public")})
	insertTopicRow(t, topicFixture{ID: "tpc_bob_ws1_priv", UserID: "bob", WorkspaceID: ptr("ws1"),
		Favorite: boolPtr(false), Visibility: ptr("private")})
	insertTopicRow(t, topicFixture{ID: "tpc_visitor", UserID: "alice", Favorite: boolPtr(false),
		SenderID: ptr("visitor-1")})
	insertTopicRow(t, topicFixture{ID: "tpc_trashed", UserID: "alice", Favorite: boolPtr(false),
		IsDeleted: boolPtr(true), DeletedAt: timePtr(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))})
	insertMessageForTopic(t, "msg_alice", "tpc_alice", "alice")
	insertMessageForTopic(t, "msg_bob", "tpc_bob", "bob")
	insertThreadForTopic(t, "thd_alice", "tpc_alice", "alice")
	insertThreadForTopic(t, "thd_bob", "tpc_bob", "bob")
	insertThreadRow(t, threadFixture{ID: "thd_trashed", TopicID: "tpc_trashed", UserID: "alice"})
	insertThreadRow(t, threadFixture{ID: "thd_soft", TopicID: "tpc_alice", UserID: "alice",
		IsDeleted: boolPtr(true), DeletedAt: timePtr(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))})

	ctx := testContext(t)
	alice := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice"})
	aliceWS := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice", WorkspaceID: ptr("ws1")})
	bob := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "bob"})

	requireReference := func(label string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("%s = %v, want ErrReferenceViolation", label, err)
		}
		var typed *store.Error
		if errors.As(err, &typed) && typed.Kind != store.ErrorKindReference {
			t.Fatalf("%s typed kind = %q, want reference", label, typed.Kind)
		}
		if strings.Contains(err.Error(), "SELECT") || strings.Contains(err.Error(), "INSERT") {
			t.Fatalf("%s leaked SQL: %v", label, err)
		}
	}
	requireInvalid := func(label string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s = %v, want ErrInvalidInput", label, err)
		}
	}

	base := func(topicID string) store.CreateThreadInput {
		return store.CreateThreadInput{Type: "continuation", TopicID: topicID}
	}
	_, err := alice.Create(ctx, base("tpc_missing"))
	requireReference("missing topic", err)
	_, err = alice.Create(ctx, base("tpc_bob"))
	requireReference("cross-user topic", err)
	_, err = alice.Create(ctx, base("tpc_alice_ws1"))
	requireReference("workspace topic from personal", err)
	_, err = alice.Create(ctx, base("tpc_visitor"))
	requireReference("visitor topic default", err)
	_, err = alice.Create(ctx, base("tpc_trashed"))
	requireReference("trashed topic", err)

	for _, tc := range []struct {
		name  string
		input store.CreateThreadInput
	}{
		{"missing source message", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_alice", SourceMessageID: ptr("msg_missing")}},
		{"cross-user source message", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_alice", SourceMessageID: ptr("msg_bob")}},
		{"missing parent thread", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_alice", ParentThreadID: ptr("thd_missing")}},
		{"cross-user parent thread", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_alice", ParentThreadID: ptr("thd_bob")}},
		{"missing agent", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_alice", AgentID: ptr("agt_missing")}},
		{"cross-user agent", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_alice", AgentID: ptr("agt_bob")}},
		{"missing group", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_alice", GroupID: ptr("grp_missing")}},
		{"cross-user group", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_alice", GroupID: ptr("grp_bob")}},
	} {
		_, err := alice.Create(ctx, tc.input)
		requireReference(tc.name, err)
	}

	_, err = alice.Create(ctx, store.CreateThreadInput{Type: "bogus", TopicID: "tpc_alice"})
	requireInvalid("invalid create type", err)
	_, err = alice.Create(ctx, store.CreateThreadInput{
		Type: "continuation", Status: ptr("bogus"), TopicID: "tpc_alice",
	})
	requireInvalid("invalid create status", err)
	_, err = alice.Create(ctx, store.CreateThreadInput{Type: "continuation"})
	requireInvalid("missing topic id", err)

	valid, err := alice.Create(ctx, store.CreateThreadInput{
		ID: "thd_dup", Type: "continuation", TopicID: "tpc_alice", ClientID: ptr("client-dup"),
		AgentID: ptr("agt_alice"), GroupID: ptr("grp_alice"),
	})
	if err != nil {
		t.Fatalf("Create valid: %v", err)
	}
	_, err = alice.Create(ctx, store.CreateThreadInput{
		ID: "thd_dup", Type: "continuation", TopicID: "tpc_alice",
	})
	if !errors.Is(err, store.ErrThreadIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate id = %v", err)
	}
	var typed *store.Error
	if !errors.As(err, &typed) || typed.Constraint != "threads_pkey" ||
		typed.Kind != store.ErrorKindConflict {
		t.Fatalf("duplicate id typed error = %#v", typed)
	}
	_, err = alice.Create(ctx, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_alice", ClientID: ptr("client-dup"),
	})
	if !errors.Is(err, store.ErrThreadClientIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate client id = %v", err)
	}
	if !errors.As(err, &typed) || typed.Constraint != "threads_client_id_user_id_unique" {
		t.Fatalf("duplicate client typed error = %#v", typed)
	}
	if strings.Contains(err.Error(), "client-dup") || strings.Contains(err.Error(), "INSERT") {
		t.Fatalf("duplicate client error leaked SQL/value: %v", err)
	}
	if _, err := bob.Create(ctx, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_bob", ClientID: ptr("client-dup"),
	}); err != nil {
		t.Fatalf("same client id for another user: %v", err)
	}

	// Update reference checks reject cross-scope references without changing the row.
	_, err = alice.Update(ctx, valid.ID, store.ThreadUpdate{
		SourceMessageID: store.SetOptional(ptr("msg_bob")),
	})
	requireReference("update cross-user source message", err)
	_, err = alice.Update(ctx, valid.ID, store.ThreadUpdate{
		ParentThreadID: store.SetOptional(ptr("thd_bob")),
	})
	requireReference("update cross-user parent", err)
	_, err = alice.Update(ctx, valid.ID, store.ThreadUpdate{
		AgentID: store.SetOptional(ptr("agt_bob")),
	})
	requireReference("update cross-user agent", err)
	_, err = alice.Update(ctx, valid.ID, store.ThreadUpdate{
		GroupID: store.SetOptional(ptr("grp_bob_ws1_pub")),
	})
	requireReference("update cross-workspace group", err)
	after, err := alice.FindByID(ctx, valid.ID)
	if err != nil || after == nil || after.SourceMessageID != nil || after.ParentThreadID != nil ||
		after.AgentID == nil || *after.AgentID != "agt_alice" {
		t.Fatalf("row changed after rejected update: %#v, %v", after, err)
	}

	// Workspace references enforce topic visibility and agent/group visibility.
	_, err = aliceWS.Create(ctx, base("tpc_bob_ws1_priv"))
	requireReference("workspace private teammate topic", err)
	_, err = aliceWS.Create(ctx, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_bob_ws1_pub", AgentID: ptr("agt_bob_ws1_priv"),
	})
	requireReference("workspace private teammate agent", err)
	_, err = aliceWS.Create(ctx, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_bob_ws1_pub", GroupID: ptr("grp_bob_ws1_priv"),
	})
	requireReference("workspace private teammate group", err)
	wsThread, err := aliceWS.Create(ctx, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_bob_ws1_pub",
		AgentID: ptr("agt_bob_ws1_pub"), GroupID: ptr("grp_bob_ws1_pub"),
	})
	if err != nil {
		t.Fatalf("workspace public teammate refs: %v", err)
	}
	_, err = aliceWS.Update(ctx, wsThread.ID, store.ThreadUpdate{
		AgentID: store.SetOptional(ptr("agt_bob_ws1_priv")),
	})
	requireReference("workspace update private agent", err)
	_, err = aliceWS.Update(ctx, wsThread.ID, store.ThreadUpdate{
		SourceMessageID: store.SetOptional(ptr("msg_bob")),
	})
	requireReference("workspace update personal message", err)

	// Visitor topics require opt-in.
	_, err = aliceWS.Create(ctx, base("tpc_visitor"))
	requireReference("workspace visitor topic default", err)
	aliceWSVisitor := store.NewThreadStore(testDB, store.ThreadStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), IncludeShareVisitor: true,
	})
	_, err = aliceWSVisitor.Create(ctx, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_visitor",
	})
	requireReference("workspace visitor topic wrong workspace", err)
	alicePersonalVisitor := store.NewThreadStore(testDB, store.ThreadStoreOptions{
		UserID: "alice", IncludeShareVisitor: true,
	})
	if _, err := alicePersonalVisitor.Create(ctx, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_visitor",
	}); err != nil {
		t.Fatalf("personal visitor opt-in create: %v", err)
	}

	// Soft-deleted threads and threads of trashed topics are hidden.
	for _, id := range []string{"thd_soft", "thd_trashed"} {
		if got, err := alice.FindByID(ctx, id); err != nil || got != nil {
			t.Fatalf("FindByID %s = %#v, %v", id, got, err)
		}
		if got, err := alice.Update(ctx, id, store.ThreadUpdate{
			Title: store.SetOptional(ptr("x")),
		}); err != nil || got != nil {
			t.Fatalf("Update %s = %#v, %v", id, got, err)
		}
		if deleted, err := alice.Delete(ctx, id); err != nil || deleted != 0 {
			t.Fatalf("Delete %s = %d, %v", id, deleted, err)
		}
	}
}

func TestThreadStoreNilDatabaseAndCanceledContext(t *testing.T) {
	ctx := context.Background()
	var nilStore *store.ThreadStore
	if _, err := nilStore.FindByID(ctx, "thd_x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil receiver FindByID = %v", err)
	}
	noDB := store.NewThreadStore(nil, store.ThreadStoreOptions{UserID: "alice"})
	ops := []struct {
		name string
		run  func() error
	}{
		{"Create", func() error {
			_, err := noDB.Create(ctx, store.CreateThreadInput{Type: "continuation", TopicID: "tpc_x"})
			return err
		}},
		{"FindByID", func() error { _, err := noDB.FindByID(ctx, "thd_x"); return err }},
		{"Query", func() error { _, err := noDB.Query(ctx, store.QueryThreadsParams{}); return err }},
		{"Update", func() error {
			_, err := noDB.Update(ctx, "thd_x", store.ThreadUpdate{})
			return err
		}},
		{"Delete", func() error { _, err := noDB.Delete(ctx, "thd_x"); return err }},
		{"DeleteAll", func() error { _, err := noDB.DeleteAll(ctx); return err }},
	}
	for _, op := range ops {
		if err := op.run(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil db %s = %v, want ErrNilDB", op.name, err)
		}
	}

	resetDatabase(t)
	insertUser(t, "alice")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice", Favorite: boolPtr(false)})
	storeWithDB := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice"})
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := storeWithDB.Create(canceled, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_a",
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Create = %v", err)
	}
	if _, err := storeWithDB.FindByID(canceled, "thd_x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindByID = %v", err)
	}
	if _, err := storeWithDB.Query(canceled, store.QueryThreadsParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Query = %v", err)
	}
	if _, err := storeWithDB.Update(canceled, "thd_x", store.ThreadUpdate{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Update = %v", err)
	}
	if _, err := storeWithDB.Delete(canceled, "thd_x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Delete = %v", err)
	}
	if _, err := storeWithDB.DeleteAll(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DeleteAll = %v", err)
	}
}
