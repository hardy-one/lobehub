package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestTopicStoreReferenceValidationAndErrorMapping(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "bob")
	insertSession(t, "ses_alice", "alice", nil)
	insertSession(t, "ses_bob_p", "bob", nil)
	insertSession(t, "ses_bob_ws2", "bob", ptr("ws2"))
	insertAgent(t, "agt_bob_p", "bob", nil, "public")
	insertAgent(t, "agt_bob_ws1_priv", "bob", ptr("ws1"), "private")
	insertAgent(t, "agt_bob_ws1_pub", "bob", ptr("ws1"), "public")
	insertAgent(t, "agt_alice_ws1_priv", "alice", ptr("ws1"), "private")
	insertChatGroup(t, "grp_bob_ws1_priv", "bob", ptr("ws1"), "private")
	insertChatGroup(t, "grp_bob_ws1_pub", "bob", ptr("ws1"), "public")

	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	aliceWS := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"),
	})

	requireReference := func(label string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("%s = %v, want ErrReferenceViolation", label, err)
		}
		var typed *store.Error
		if errors.As(err, &typed) && typed.Kind != store.ErrorKindReference {
			t.Fatalf("%s typed kind = %q, want reference", label, typed.Kind)
		}
		if strings.Contains(err.Error(), "INSERT") || strings.Contains(err.Error(), "SELECT") {
			t.Fatalf("%s leaked SQL: %v", label, err)
		}
	}

	_, err := alice.Create(ctx, store.CreateTopicInput{Title: ptr("x"), SessionID: ptr("ses_bob_p")})
	requireReference("personal cross-user session", err)
	_, err = alice.Create(ctx, store.CreateTopicInput{Title: ptr("x"), AgentID: ptr("agt_bob_p")})
	requireReference("personal cross-user agent", err)
	_, err = alice.Create(ctx, store.CreateTopicInput{Title: ptr("x"), GroupID: ptr("grp_bob_ws1_pub")})
	requireReference("personal cross-workspace group", err)
	_, err = alice.Create(ctx, store.CreateTopicInput{Title: ptr("x"), AgentID: ptr("missing")})
	requireReference("missing agent", err)

	_, err = aliceWS.Create(ctx, store.CreateTopicInput{Title: ptr("x"), SessionID: ptr("ses_bob_ws2")})
	requireReference("workspace cross-workspace session", err)
	_, err = aliceWS.Create(ctx, store.CreateTopicInput{Title: ptr("x"), AgentID: ptr("agt_bob_ws1_priv")})
	requireReference("workspace teammate private agent", err)
	_, err = aliceWS.Create(ctx, store.CreateTopicInput{Title: ptr("x"), AgentID: ptr("agt_alice_ws1_priv")})
	if err != nil {
		t.Fatalf("workspace own private agent: %v", err)
	}
	_, err = aliceWS.Create(ctx, store.CreateTopicInput{Title: ptr("x"), AgentID: ptr("agt_bob_ws1_pub")})
	if err != nil {
		t.Fatalf("workspace teammate public agent: %v", err)
	}
	_, err = aliceWS.Create(ctx, store.CreateTopicInput{Title: ptr("x"), GroupID: ptr("grp_bob_ws1_priv")})
	requireReference("workspace teammate private group", err)
	_, err = aliceWS.Create(ctx, store.CreateTopicInput{Title: ptr("x"), GroupID: ptr("grp_bob_ws1_pub")})
	if err != nil {
		t.Fatalf("workspace teammate public group: %v", err)
	}

	// Reference validation on update leaves the row unchanged.
	owned, err := alice.Create(ctx, store.CreateTopicInput{Title: ptr("owned"), SessionID: ptr("ses_alice")})
	if err != nil {
		t.Fatalf("create owned: %v", err)
	}
	_, err = alice.Update(ctx, owned.ID, store.TopicUpdate{AgentID: store.SetOptional(ptr("agt_bob_p"))})
	requireReference("update cross-user agent", err)
	_, err = alice.Update(ctx, owned.ID, store.TopicUpdate{SessionID: store.SetOptional(ptr("ses_bob_p"))})
	requireReference("update cross-user session", err)
	rec, err := alice.FindByID(ctx, owned.ID)
	if err != nil || rec == nil || rec.AgentID != nil || rec.SessionID == nil || *rec.SessionID != "ses_alice" {
		t.Fatalf("row changed after rejected update: %#v, %v", rec, err)
	}

	// Foreign keys not covered by validateReferences still map to
	// ErrReferenceViolation through SQLSTATE 23503.
	_, err = alice.Create(ctx, store.CreateTopicInput{Title: ptr("x"), ProjectID: ptr("prj_missing")})
	requireReference("missing project FK", err)
	_, err = alice.Update(ctx, owned.ID, store.TopicUpdate{ProjectID: store.SetOptional(ptr("prj_missing"))})
	requireReference("update missing project FK", err)

	// Invalid UUID and enum validation map to ErrInvalidInput.
	_, err = alice.Create(ctx, store.CreateTopicInput{
		Title: ptr("x"), ProjectWorkingDirectoryID: ptr("not-a-uuid"),
	})
	if !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid project directory uuid = %v, want ErrInvalidInput", err)
	}
	if strings.Contains(err.Error(), "UPDATE") || strings.Contains(err.Error(), "INSERT") {
		t.Fatalf("invalid uuid leaked SQL: %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateTopicInput{Status: ptr("bogus")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid create status = %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateTopicInput{Visibility: ptr("team")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid create visibility = %v", err)
	}
	if _, err := alice.Update(ctx, owned.ID, store.TopicUpdate{
		Status: store.SetOptional(ptr("bogus")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid update status = %v", err)
	}
	if _, err := alice.Update(ctx, owned.ID, store.TopicUpdate{
		Visibility: store.SetOptional(ptr("owner")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid update visibility = %v", err)
	}

	// Unique constraint mappings and no SQL/value leakage.
	first, err := alice.Create(ctx, store.CreateTopicInput{
		Title: ptr("client 1"), ClientID: ptr("client-dup"),
	})
	if err != nil {
		t.Fatalf("create client-dup: %v", err)
	}
	_, err = alice.Create(ctx, store.CreateTopicInput{
		Title: ptr("client 2"), ClientID: ptr("client-dup"),
	})
	if !errors.Is(err, store.ErrClientIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate client id = %v, want ErrClientIDConflict + ErrConflict", err)
	}
	var typed *store.Error
	if !errors.As(err, &typed) || typed.Kind != store.ErrorKindConflict ||
		typed.Constraint != "topics_client_id_user_id_unique" {
		t.Fatalf("duplicate client typed error = %#v", typed)
	}
	if strings.Contains(err.Error(), "INSERT") || strings.Contains(err.Error(), "client-dup") ||
		strings.Contains(err.Error(), "VALUES") {
		t.Fatalf("duplicate client error leaked SQL or value: %v", err)
	}
	bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob"})
	if _, err := bob.Create(ctx, store.CreateTopicInput{
		Title: ptr("bob client"), ClientID: ptr("client-dup"),
	}); err != nil {
		t.Fatalf("same client id for another user: %v", err)
	}

	explicit, err := alice.Create(ctx, store.CreateTopicInput{ID: "tpc_dup", Title: ptr("explicit")})
	if err != nil {
		t.Fatalf("create explicit id: %v", err)
	}
	_, err = alice.Create(ctx, store.CreateTopicInput{ID: explicit.ID, Title: ptr("duplicate")})
	if !errors.Is(err, store.ErrTopicIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate topic id = %v, want ErrTopicIDConflict + ErrConflict", err)
	}
	if strings.Contains(err.Error(), "INSERT") || strings.Contains(err.Error(), "type") && strings.Contains(err.Error(), "Error") {
		t.Fatalf("duplicate topic id error leaked: %v", err)
	}
	if !errors.As(err, &typed) || typed.Constraint != "topics_pkey" {
		t.Fatalf("duplicate topic typed error = %#v", typed)
	}
	_ = first
}

func TestTopicStoreNilDatabaseAllMethods(t *testing.T) {
	ctx := context.Background()
	ops := []struct {
		name string
		run  func(*store.TopicStore) error
	}{
		{"Create", func(s *store.TopicStore) error {
			_, err := s.Create(ctx, store.CreateTopicInput{})
			return err
		}},
		{"BatchCreate", func(s *store.TopicStore) error {
			_, err := s.BatchCreate(ctx, []store.CreateTopicInput{{}})
			return err
		}},
		{"FindByID", func(s *store.TopicStore) error {
			_, err := s.FindByID(ctx, "id")
			return err
		}},
		{"FindByIDs", func(s *store.TopicStore) error {
			_, err := s.FindByIDs(ctx, []string{"id"})
			return err
		}},
		{"Update", func(s *store.TopicStore) error {
			_, err := s.Update(ctx, "id", store.TopicUpdate{})
			return err
		}},
		{"UpdateMetadata", func(s *store.TopicStore) error {
			_, err := s.UpdateMetadata(ctx, "id", map[string]any{"a": "b"})
			return err
		}},
		{"MarkRead", func(s *store.TopicStore) error {
			_, err := s.MarkRead(ctx, "id")
			return err
		}},
		{"Query", func(s *store.TopicStore) error {
			_, err := s.Query(ctx, store.QueryTopicsParams{})
			return err
		}},
		{"Delete", func(s *store.TopicStore) error {
			_, err := s.Delete(ctx, "id")
			return err
		}},
		{"BatchDelete", func(s *store.TopicStore) error {
			_, err := s.BatchDelete(ctx, []string{"id"})
			return err
		}},
		{"DeleteAll", func(s *store.TopicStore) error {
			_, err := s.DeleteAll(ctx)
			return err
		}},
		{"BatchDeleteBySessionID", func(s *store.TopicStore) error {
			_, err := s.BatchDeleteBySessionID(ctx, nil, false)
			return err
		}},
		{"BatchDeleteByGroupID", func(s *store.TopicStore) error {
			_, err := s.BatchDeleteByGroupID(ctx, nil, false)
			return err
		}},
		{"BatchDeleteByAgentID", func(s *store.TopicStore) error {
			_, err := s.BatchDeleteByAgentID(ctx, "agent", false)
			return err
		}},
		{"SoftDelete", func(s *store.TopicStore) error {
			_, err := s.SoftDelete(ctx, []string{"id"}, store.SoftDeleteOptions{})
			return err
		}},
		{"SoftDeleteBySessionID", func(s *store.TopicStore) error {
			_, err := s.SoftDeleteBySessionID(ctx, nil, store.SoftDeleteOptions{})
			return err
		}},
		{"SoftDeleteByGroupID", func(s *store.TopicStore) error {
			_, err := s.SoftDeleteByGroupID(ctx, nil, store.SoftDeleteOptions{})
			return err
		}},
		{"SoftDeleteAll", func(s *store.TopicStore) error {
			_, err := s.SoftDeleteAll(ctx, store.SoftDeleteOptions{})
			return err
		}},
		{"Restore", func(s *store.TopicStore) error {
			_, err := s.Restore(ctx, []string{"id"})
			return err
		}},
		{"FindTrashedByIDs", func(s *store.TopicStore) error {
			_, err := s.FindTrashedByIDs(ctx, []string{"id"})
			return err
		}},
		{"Purge", func(s *store.TopicStore) error {
			_, err := s.Purge(ctx, []string{"id"})
			return err
		}},
	}
	targets := []struct {
		name  string
		store *store.TopicStore
	}{
		{"nil database", store.NewTopicStore(nil, store.TopicStoreOptions{UserID: "alice"})},
		{"nil receiver", nil},
	}
	for _, target := range targets {
		for _, op := range ops {
			err := op.run(target.store)
			if !errors.Is(err, store.ErrNilDB) {
				t.Fatalf("%s / %s = %v, want ErrNilDB", target.name, op.name, err)
			}
		}
	}
}

func TestTopicStoreCanceledContext(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})

	ops := []struct {
		name string
		run  func() error
	}{
		{"Create", func() error {
			_, err := s.Create(ctx, store.CreateTopicInput{Title: ptr("x")})
			return err
		}},
		{"BatchCreate", func() error {
			_, err := s.BatchCreate(ctx, []store.CreateTopicInput{{Title: ptr("x")}})
			return err
		}},
		{"FindByID", func() error {
			_, err := s.FindByID(ctx, "id")
			return err
		}},
		{"FindByIDs", func() error {
			_, err := s.FindByIDs(ctx, []string{"id"})
			return err
		}},
		{"Update", func() error {
			_, err := s.Update(ctx, "id", store.TopicUpdate{Title: store.SetOptional(ptr("x"))})
			return err
		}},
		{"UpdateMetadata", func() error {
			_, err := s.UpdateMetadata(ctx, "id", map[string]any{"a": "b"})
			return err
		}},
		{"MarkRead", func() error {
			_, err := s.MarkRead(ctx, "id")
			return err
		}},
		{"Query", func() error {
			_, err := s.Query(ctx, store.QueryTopicsParams{})
			return err
		}},
		{"Delete", func() error {
			_, err := s.Delete(ctx, "id")
			return err
		}},
		{"BatchDelete", func() error {
			_, err := s.BatchDelete(ctx, []string{"id"})
			return err
		}},
		{"DeleteAll", func() error {
			_, err := s.DeleteAll(ctx)
			return err
		}},
		{"BatchDeleteBySessionID", func() error {
			_, err := s.BatchDeleteBySessionID(ctx, nil, false)
			return err
		}},
		{"BatchDeleteByGroupID", func() error {
			_, err := s.BatchDeleteByGroupID(ctx, nil, false)
			return err
		}},
		{"BatchDeleteByAgentID", func() error {
			_, err := s.BatchDeleteByAgentID(ctx, "agent", false)
			return err
		}},
		{"SoftDelete", func() error {
			_, err := s.SoftDelete(ctx, []string{"id"}, store.SoftDeleteOptions{})
			return err
		}},
		{"SoftDeleteBySessionID", func() error {
			_, err := s.SoftDeleteBySessionID(ctx, nil, store.SoftDeleteOptions{})
			return err
		}},
		{"SoftDeleteByGroupID", func() error {
			_, err := s.SoftDeleteByGroupID(ctx, nil, store.SoftDeleteOptions{})
			return err
		}},
		{"SoftDeleteAll", func() error {
			_, err := s.SoftDeleteAll(ctx, store.SoftDeleteOptions{})
			return err
		}},
		{"Restore", func() error {
			_, err := s.Restore(ctx, []string{"id"})
			return err
		}},
		{"FindTrashedByIDs", func() error {
			_, err := s.FindTrashedByIDs(ctx, []string{"id"})
			return err
		}},
		{"Purge", func() error {
			_, err := s.Purge(ctx, []string{"id"})
			return err
		}},
	}
	for _, op := range ops {
		if err := op.run(); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled %s = %v, want context.Canceled", op.name, err)
		}
	}
}

func TestTopicStoreEmptyInputsDoNotQuery(t *testing.T) {
	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open test DSN: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close test DSN: %v", err)
	}
	ctx := context.Background()
	s := store.NewTopicStore(closedDB, store.TopicStoreOptions{UserID: "alice"})

	if rec, err := s.FindByID(ctx, ""); err != nil || rec != nil {
		t.Fatalf("FindByID empty = %#v, %v", rec, err)
	}
	if recs, err := s.FindByIDs(ctx, nil); err != nil || len(recs) != 0 {
		t.Fatalf("FindByIDs empty = %#v, %v", recs, err)
	}
	if rec, err := s.Update(ctx, "", store.TopicUpdate{}); err != nil || rec != nil {
		t.Fatalf("Update empty id = %#v, %v", rec, err)
	}
	if rec, err := s.UpdateMetadata(ctx, "", nil); err != nil || rec != nil {
		t.Fatalf("UpdateMetadata empty id = %#v, %v", rec, err)
	}
	if rec, err := s.MarkRead(ctx, ""); err != nil || rec != nil {
		t.Fatalf("MarkRead empty id = %#v, %v", rec, err)
	}
	if recs, err := s.BatchCreate(ctx, nil); err != nil || len(recs) != 0 {
		t.Fatalf("BatchCreate empty = %#v, %v", recs, err)
	}
	if affected, err := s.Delete(ctx, ""); err != nil || affected != 0 {
		t.Fatalf("Delete empty id = %d, %v", affected, err)
	}
	if affected, err := s.BatchDelete(ctx, nil); err != nil || affected != 0 {
		t.Fatalf("BatchDelete empty = %d, %v", affected, err)
	}
	if recs, err := s.SoftDelete(ctx, nil, store.SoftDeleteOptions{}); err != nil || len(recs) != 0 {
		t.Fatalf("SoftDelete empty = %#v, %v", recs, err)
	}
	if recs, err := s.Restore(ctx, nil); err != nil || len(recs) != 0 {
		t.Fatalf("Restore empty = %#v, %v", recs, err)
	}
	if recs, err := s.FindTrashedByIDs(ctx, nil); err != nil || len(recs) != 0 {
		t.Fatalf("FindTrashedByIDs empty = %#v, %v", recs, err)
	}
	if ids, err := s.Purge(ctx, nil); err != nil || len(ids) != 0 {
		t.Fatalf("Purge empty = %#v, %v", ids, err)
	}
}
