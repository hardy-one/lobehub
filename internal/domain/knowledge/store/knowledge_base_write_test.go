package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func countDBRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query failed: %v\nquery: %s", err, query)
	}
	return count
}

func TestKnowledgeBaseStoreCreateDefaultsAndScopes(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	ctx := testContext(t)
	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice",
	})

	created, err := alicePersonal.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Personal KB"})
	if err != nil {
		t.Fatalf("Create personal: %v", err)
	}
	if !strings.HasPrefix(created.ID, "kb_") || len(created.ID) != len("kb_")+12 {
		t.Fatalf("generated id = %q, want kb_<12>", created.ID)
	}
	if created.Name != "Personal KB" || created.UserID != "alice" || created.WorkspaceID != "" {
		t.Fatalf("created ownership fields = %+v", created)
	}
	if created.Visibility != "public" {
		t.Fatalf("default visibility = %q, want public", created.Visibility)
	}
	if created.IsPublic == nil || *created.IsPublic {
		t.Fatalf("default IsPublic = %v, want false", created.IsPublic)
	}
	if created.Description != "" || created.Avatar != "" || created.Type != "" ||
		created.ClientID != "" {
		t.Fatalf("default nullable strings = %+v", created)
	}
	if created.Settings != nil {
		t.Fatalf("default Settings = %#v, want nil", created.Settings)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() || created.AccessedAt.IsZero() {
		t.Fatalf("default timestamps = %+v", created)
	}

	var (
		storedWorkspace  sql.NullString
		storedVisibility string
		storedIsPublic   sql.NullBool
	)
	if err := testDB.QueryRowContext(ctx,
		`SELECT workspace_id, visibility, is_public FROM knowledge_bases WHERE id = $1`,
		created.ID,
	).Scan(&storedWorkspace, &storedVisibility, &storedIsPublic); err != nil {
		t.Fatalf("query stored defaults: %v", err)
	}
	if storedWorkspace.Valid || storedVisibility != "public" ||
		!storedIsPublic.Valid || storedIsPublic.Bool {
		t.Fatalf("stored defaults = workspace %v visibility %q isPublic %v",
			storedWorkspace, storedVisibility, storedIsPublic)
	}

	fixedCreated := time.Date(2026, 2, 3, 4, 5, 6, 123456000, time.UTC)
	fixedAccessed := fixedCreated.Add(time.Hour)
	fixedUpdated := fixedCreated.Add(2 * time.Hour)
	explicit, err := alicePersonal.Create(ctx, store.CreateKnowledgeBaseInput{
		ID:          "kb_explicit",
		Name:        "Explicit",
		Description: ptr("description"),
		Avatar:      ptr("avatar"),
		Type:        ptr("custom"),
		ClientID:    ptr("client_1"),
		IsPublic:    boolPtr(true),
		Settings:    map[string]any{"model": "gpt", "nested": map[string]any{"k": 1}},
		Visibility:  ptr("private"),
		AccessedAt:  &fixedAccessed,
		CreatedAt:   &fixedCreated,
		UpdatedAt:   &fixedUpdated,
		IsDeleted:   boolPtr(false),
	})
	if err != nil {
		t.Fatalf("Create explicit: %v", err)
	}
	if explicit.ID != "kb_explicit" || explicit.Name != "Explicit" ||
		explicit.Description != "description" || explicit.Avatar != "avatar" ||
		explicit.Type != "custom" || explicit.ClientID != "client_1" {
		t.Fatalf("explicit fields = %+v", explicit)
	}
	if explicit.IsPublic == nil || !*explicit.IsPublic {
		t.Fatalf("explicit IsPublic = %v, want true", explicit.IsPublic)
	}
	if explicit.Visibility != "private" || explicit.SoftDeleted {
		t.Fatalf("explicit scope fields = %+v", explicit)
	}
	requireJSONEqual(t, "explicit settings", explicit.Settings,
		map[string]any{"model": "gpt", "nested": map[string]any{"k": 1}})
	if !explicit.CreatedAt.Equal(fixedCreated) || !explicit.UpdatedAt.Equal(fixedUpdated) ||
		!explicit.AccessedAt.Equal(fixedAccessed) {
		t.Fatalf("explicit timestamps = %+v", explicit)
	}

	trimmedWorkspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("  ws_1  "),
	})
	wsDefault, err := trimmedWorkspace.Create(ctx, store.CreateKnowledgeBaseInput{
		Name: "Workspace Default",
	})
	if err != nil {
		t.Fatalf("Create workspace default: %v", err)
	}
	if wsDefault.WorkspaceID != "ws_1" || wsDefault.Visibility != "public" ||
		wsDefault.UserID != "alice" {
		t.Fatalf("workspace default = %+v", wsDefault)
	}
	wsPrivate, err := trimmedWorkspace.Create(ctx, store.CreateKnowledgeBaseInput{
		Name: "Workspace Private", Visibility: ptr("private"),
	})
	if err != nil {
		t.Fatalf("Create workspace private: %v", err)
	}
	if wsPrivate.WorkspaceID != "ws_1" || wsPrivate.Visibility != "private" {
		t.Fatalf("workspace private = %+v", wsPrivate)
	}

	publicAgent := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID:                "alice",
		WorkspaceID:           ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if rec, createErr := publicAgent.Create(ctx, store.CreateKnowledgeBaseInput{
		Name: "Public Agent Created",
	}); createErr != nil || rec == nil || rec.WorkspaceID != "ws_1" ||
		rec.UserID != "alice" {
		t.Fatalf("public-agent Create = (%+v, %v)", rec, createErr)
	}

	blankWorkspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})
	blankRec, err := blankWorkspace.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Blank Workspace"})
	if err != nil {
		t.Fatalf("Create blank workspace: %v", err)
	}
	if blankRec.WorkspaceID != "" {
		t.Fatalf("blank workspace stored workspace_id = %q, want empty", blankRec.WorkspaceID)
	}
}

func TestKnowledgeBaseStoreCreateTypedErrors(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_existing", UserID: "alice"})

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})

	_, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{
		ID: "kb_existing", Name: "Duplicate PK",
	})
	writeErr := requireWriteKind(t, err, store.WriteErrorConflict, store.ErrConflict)
	if writeErr.SQLState != "23505" || writeErr.Constraint != "knowledge_bases_pkey" {
		t.Fatalf("duplicate create WriteError = %+v", writeErr)
	}
	if strings.Contains(err.Error(), "kb_existing") ||
		strings.Contains(strings.ToUpper(err.Error()), "INSERT INTO") {
		t.Fatalf("duplicate create error leaked SQL or values: %v", err)
	}
	if writeErr.Cause() == nil {
		t.Fatalf("duplicate create WriteError.Cause() = nil")
	}

	_, err = alice.Create(ctx, store.CreateKnowledgeBaseInput{
		ID: "kb_missing_workspace", Name: "Missing Workspace",
	})
	if err != nil {
		// same workspace: no error expected; separate store below exercises FK.
		t.Fatalf("create in own personal workspace: %v", err)
	}
	missingWorkspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_missing"),
	})
	_, err = missingWorkspace.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Bad Workspace"})
	writeErr = requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	if writeErr.SQLState != "23503" || writeErr.Constraint != "knowledge_bases_workspace_id_workspaces_id_fk" {
		t.Fatalf("missing workspace WriteError = %+v", writeErr)
	}
	if strings.Contains(err.Error(), "ws_missing") {
		t.Fatalf("missing workspace error leaked value: %v", err)
	}

	ghost := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "ghost"})
	_, err = ghost.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Ghost User"})
	writeErr = requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	if writeErr.SQLState != "23503" || writeErr.Constraint != "knowledge_bases_user_id_users_id_fk" {
		t.Fatalf("missing user WriteError = %+v", writeErr)
	}

	var nilStore *store.KnowledgeBaseStore
	if rec, nilErr := nilStore.Create(ctx, store.CreateKnowledgeBaseInput{Name: "x"}); !errors.Is(nilErr, store.ErrNilDB) || rec != nil {
		t.Fatalf("nil store Create = (%+v, %v), want ErrNilDB", rec, nilErr)
	}
	nilDB := store.NewKnowledgeBaseStore(nil, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	if rec, nilErr := nilDB.Create(ctx, store.CreateKnowledgeBaseInput{Name: "x"}); !errors.Is(nilErr, store.ErrNilDB) || rec != nil {
		t.Fatalf("nil db Create = (%+v, %v), want ErrNilDB", rec, nilErr)
	}

	weirdName := "Robert'); DROP TABLE knowledge_bases; --"
	weird, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{
		Name: weirdName, Settings: map[string]any{"payload": "'; SELECT pg_sleep(1); --"},
	})
	if err != nil {
		t.Fatalf("create weird name: %v", err)
	}
	if weird.Name != weirdName {
		t.Fatalf("weird name stored as %q, want %q", weird.Name, weirdName)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases`); got != 3 {
		t.Fatalf("knowledge_bases count = %d, want 3 (table intact)", got)
	}
}

func TestKnowledgeBaseStoreUpdateSemantics(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	ctx := testContext(t)
	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	bobPersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})
	aliceWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	created, err := alicePersonal.Create(ctx, store.CreateKnowledgeBaseInput{
		Name: "Original", Description: ptr("old"), IsPublic: boolPtr(false),
		Settings: map[string]any{"old": true},
	})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}
	if created.Type != "" {
		t.Fatalf("unexpected initial type %q", created.Type)
	}
	time.Sleep(3 * time.Millisecond)

	fixedCreated := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	fixedAccessed := fixedCreated.Add(24 * time.Hour)
	fixedPast := fixedCreated.Add(-time.Hour)
	updated, err := alicePersonal.Update(ctx, created.ID, store.KnowledgeBaseUpdate{
		Name:        store.SetOptional("Updated"),
		Description: store.SetOptional(ptr("new description")),
		Avatar:      store.SetOptional(ptr("new avatar")),
		ClientID:    store.SetOptional(ptr("client_updated")),
		IsPublic:    store.SetOptional(boolPtr(true)),
		Settings:    store.SetOptional(map[string]any{"new": "value"}),
		AccessedAt:  store.SetOptional(&fixedAccessed),
		CreatedAt:   store.SetOptional(&fixedCreated),
		ID:          store.SetOptional("hijacked-id"),
		Type:        store.SetOptional(ptr("project")),
		UserID:      store.SetOptional("bob"),
		Visibility:  store.SetOptional("private"),
		WorkspaceID: store.SetOptional(ptr("ws_2")),
		UpdatedAt:   store.SetOptional(fixedPast),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated != 1 {
		t.Fatalf("Update affected = %d, want 1", updated)
	}

	rec := requireKnowledgeBase(t, alicePersonal, created.ID)
	if rec.Name != "Updated" || rec.Description != "new description" ||
		rec.Avatar != "new avatar" || rec.ClientID != "client_updated" {
		t.Fatalf("updated fields = %+v", rec)
	}
	if rec.IsPublic == nil || !*rec.IsPublic {
		t.Fatalf("updated IsPublic = %v, want true", rec.IsPublic)
	}
	requireJSONEqual(t, "updated settings", rec.Settings, map[string]any{"new": "value"})
	if !rec.CreatedAt.Equal(fixedCreated) || !rec.AccessedAt.Equal(fixedAccessed) {
		t.Fatalf("updated timestamps = %+v", rec)
	}
	if rec.ID != created.ID || rec.UserID != "alice" || rec.Type != "" ||
		rec.Visibility != "public" || rec.WorkspaceID != "" {
		t.Fatalf("stripped fields changed: %+v", rec)
	}
	if !rec.UpdatedAt.After(created.UpdatedAt) || rec.UpdatedAt.Equal(fixedPast) {
		t.Fatalf("UpdatedAt = %s, want refreshed after %s", rec.UpdatedAt, created.UpdatedAt)
	}

	time.Sleep(3 * time.Millisecond)
	beforeEmpty := rec.UpdatedAt
	affected, err := alicePersonal.Update(ctx, created.ID, store.KnowledgeBaseUpdate{})
	if err != nil || affected != 1 {
		t.Fatalf("empty patch Update = (%d, %v), want (1, nil)", affected, err)
	}
	rec = requireKnowledgeBase(t, alicePersonal, created.ID)
	if !rec.UpdatedAt.After(beforeEmpty) || rec.Name != "Updated" {
		t.Fatalf("empty patch record = %+v", rec)
	}

	affected, err = alicePersonal.Update(ctx, created.ID, store.KnowledgeBaseUpdate{
		Description: store.ClearOptional[*string](),
		Settings:    store.ClearOptional[map[string]any](),
	})
	if err != nil || affected != 1 {
		t.Fatalf("clear patch Update = (%d, %v), want (1, nil)", affected, err)
	}
	rec = requireKnowledgeBase(t, alicePersonal, created.ID)
	if rec.Description != "" || rec.Settings != nil {
		t.Fatalf("cleared fields = %+v", rec)
	}

	if affected, err := alicePersonal.Update(ctx, "kb_missing", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("Nope"),
	}); err != nil || affected != 0 {
		t.Fatalf("missing Update = (%d, %v), want (0, nil)", affected, err)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_trashed", UserID: "alice", IsDeleted: boolPtr(true),
		DeletedAt: timePtr(-time.Hour),
	})
	if affected, err := alicePersonal.Update(ctx, "kb_trashed", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("Should Not Change"),
	}); err != nil || affected != 0 {
		t.Fatalf("trashed Update = (%d, %v), want (0, nil)", affected, err)
	}
	var trashedName string
	if err := testDB.QueryRowContext(ctx,
		`SELECT name FROM knowledge_bases WHERE id = 'kb_trashed'`,
	).Scan(&trashedName); err != nil || trashedName != "kb_trashed" {
		t.Fatalf("trashed row name = %q, err=%v", trashedName, err)
	}

	_, err = alicePersonal.Update(ctx, created.ID, store.KnowledgeBaseUpdate{
		CreatedAt: store.ClearOptional[*time.Time](),
	})
	writeErr := requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	if writeErr.SQLState != "23502" {
		t.Fatalf("NOT NULL update WriteError = %+v", writeErr)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_bob_private", UserID: "bob"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})

	if affected, err := bobPersonal.Update(ctx, created.ID, store.KnowledgeBaseUpdate{
		Name: store.SetOptional("bob-hijack"),
	}); err != nil || affected != 0 {
		t.Fatalf("cross-user update = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := aliceWS.Update(ctx, "kb_ws2_carol_public", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("cross-workspace"),
	}); err != nil || affected != 0 {
		t.Fatalf("cross-workspace update = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := aliceWS.Update(ctx, "kb_ws1_bob_private", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("other-private"),
	}); err != nil || affected != 0 {
		t.Fatalf("other member private update = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := aliceWS.Update(ctx, "kb_ws1_bob_public", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("member-edited"),
		// Scope columns remain stripped even for public rows owned by another member.
		UserID:      store.SetOptional("alice"),
		WorkspaceID: store.SetOptional(ptr("ws_2")),
		Visibility:  store.SetOptional("private"),
	}); err != nil || affected != 1 {
		t.Fatalf("workspace member public update = (%d, %v), want (1, nil)", affected, err)
	}
	shared := requireKnowledgeBase(t, aliceWS, "kb_ws1_bob_public")
	if shared.Name != "member-edited" || shared.UserID != "bob" ||
		shared.WorkspaceID != "ws_1" || shared.Visibility != "public" {
		t.Fatalf("workspace member update stripped fields failed: %+v", shared)
	}
	if affected, err := carolWS2.Update(ctx, "kb_ws1_bob_public", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("wrong-ws"),
	}); err != nil || affected != 0 {
		t.Fatalf("ws2 update of ws1 kb = (%d, %v), want (0, nil)", affected, err)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_agent_type", UserID: "alice", Type: "agent",
	})
	if affected, err := alicePersonal.Update(ctx, "kb_agent_type", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("agent-edited"),
	}); err != nil || affected != 1 {
		t.Fatalf("agent-type KB update = (%d, %v), want (1, nil)", affected, err)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_soft_delete_via_update", UserID: "alice"})
	if affected, err := alicePersonal.Update(ctx, "kb_soft_delete_via_update", store.KnowledgeBaseUpdate{
		IsDeleted: store.SetOptional(boolPtr(true)),
	}); err != nil || affected != 1 {
		t.Fatalf("IsDeleted update = (%d, %v), want (1, nil)", affected, err)
	}
	requireNoKnowledgeBase(t, alicePersonal, "kb_soft_delete_via_update")
	if got := countDBRows(t,
		`SELECT count(*) FROM knowledge_bases WHERE id = 'kb_soft_delete_via_update' AND is_deleted IS TRUE`,
	); got != 1 {
		t.Fatalf("soft-deleted via update not stored: %d", got)
	}

	var nilStore *store.KnowledgeBaseStore
	if affected, nilErr := nilStore.Update(ctx, "x", store.KnowledgeBaseUpdate{}); !errors.Is(nilErr, store.ErrNilDB) || affected != 0 {
		t.Fatalf("nil store Update = (%d, %v), want ErrNilDB", affected, nilErr)
	}
	nilDB := store.NewKnowledgeBaseStore(nil, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	if affected, nilErr := nilDB.Update(ctx, "x", store.KnowledgeBaseUpdate{}); !errors.Is(nilErr, store.ErrNilDB) || affected != 0 {
		t.Fatalf("nil db Update = (%d, %v), want ErrNilDB", affected, nilErr)
	}
}

func TestKnowledgeBaseStoreDeleteAndDeleteAll(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	ctx := testContext(t)
	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	bobPersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})
	aliceWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	created, err := alicePersonal.Create(ctx, store.CreateKnowledgeBaseInput{Name: "To Delete"})
	if err != nil {
		t.Fatalf("create KB: %v", err)
	}
	insertFileRow(t, fileFixture{ID: "f_delete", UserID: "alice"})
	insertKnowledgeBaseFile(t, created.ID, "f_delete", "alice", nil)
	insertDocument(t, documentFixture{
		ID: "docs_delete_kb_ref", UserID: "alice", KnowledgeBaseID: created.ID,
	})

	affected, err := alicePersonal.Delete(ctx, created.ID)
	if err != nil || affected != 1 {
		t.Fatalf("Delete = (%d, %v), want (1, nil)", affected, err)
	}
	requireNoKnowledgeBase(t, alicePersonal, created.ID)
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = $1`, created.ID); got != 0 {
		t.Fatalf("deleted KB rows = %d, want 0 (hard delete)", got)
	}
	if got := countDBRows(t,
		`SELECT count(*) FROM knowledge_base_files WHERE knowledge_base_id = $1`, created.ID,
	); got != 0 {
		t.Fatalf("cascaded knowledge_base_files = %d, want 0", got)
	}
	var docKB sql.NullString
	if err := testDB.QueryRowContext(ctx,
		`SELECT knowledge_base_id FROM documents WHERE id = 'docs_delete_kb_ref'`,
	).Scan(&docKB); err != nil {
		t.Fatalf("query document after cascade: %v", err)
	}
	if docKB.Valid {
		t.Fatalf("document knowledge_base_id = %q after KB delete, want NULL", docKB.String)
	}
	if affected, err := alicePersonal.Delete(ctx, created.ID); err != nil || affected != 0 {
		t.Fatalf("repeat Delete = (%d, %v), want (0, nil)", affected, err)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_alice_personal", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_bob_personal", UserID: "bob"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_trashed", UserID: "alice", WorkspaceID: ptr("ws_1"),
		IsDeleted: boolPtr(true), DeletedAt: timePtr(-time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})

	if affected, err := bobPersonal.Delete(ctx, "kb_alice_personal"); err != nil || affected != 0 {
		t.Fatalf("cross-user Delete = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := aliceWS.Delete(ctx, "kb_ws2_carol_public"); err != nil || affected != 0 {
		t.Fatalf("cross-workspace Delete = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := aliceWS.Delete(ctx, "kb_ws1_bob_private"); err != nil || affected != 0 {
		t.Fatalf("other member private Delete = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := alicePersonal.Delete(ctx, "kb_ws1_alice_public"); err != nil || affected != 0 {
		t.Fatalf("personal Delete of workspace KB = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := aliceWS.Delete(ctx, "kb_ws1_trashed"); err != nil || affected != 0 {
		t.Fatalf("trashed Delete = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := aliceWS.Delete(ctx, "kb_ws1_bob_public"); err != nil || affected != 1 {
		t.Fatalf("workspace member public Delete = (%d, %v), want (1, nil)", affected, err)
	}

	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	alicePersonal = store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	aliceWS = store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "p_alice_1", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "p_alice_2", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "p_alice_trashed", UserID: "alice", IsDeleted: boolPtr(true),
		DeletedAt: timePtr(-time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "p_alice_workspace", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "p_bob", UserID: "bob"})

	if affected, err := alicePersonal.DeleteAll(ctx); err != nil || affected != 2 {
		t.Fatalf("personal DeleteAll = (%d, %v), want (2, nil)", affected, err)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases`); got != 3 {
		t.Fatalf("rows after personal DeleteAll = %d, want 3", got)
	}
	for _, id := range []string{"p_alice_1", "p_alice_2"} {
		if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = $1`, id); got != 0 {
			t.Fatalf("personal DeleteAll left %s", id)
		}
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'p_alice_trashed'`); got != 1 {
		t.Fatalf("personal DeleteAll removed trashed row")
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_trashed", UserID: "alice", WorkspaceID: ptr("ws_1"),
		IsDeleted: boolPtr(true), DeletedAt: timePtr(-time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "alice_personal_left", UserID: "alice"})

	if affected, err := aliceWS.DeleteAll(ctx); err != nil || affected != 4 {
		t.Fatalf("workspace DeleteAll = (%d, %v), want (4, nil)", affected, err)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id IN (
		'ws1_alice_public', 'ws1_alice_private', 'ws1_bob_public', 'p_alice_workspace')`); got != 0 {
		t.Fatalf("workspace DeleteAll left scoped rows: %d", got)
	}
	for _, id := range []string{"ws1_bob_private", "ws1_trashed", "ws2_carol_public", "alice_personal_left"} {
		if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = $1`, id); got != 1 {
			t.Fatalf("workspace DeleteAll wrongly removed %s", id)
		}
	}

	var nilStore *store.KnowledgeBaseStore
	if affected, nilErr := nilStore.Delete(ctx, "x"); !errors.Is(nilErr, store.ErrNilDB) || affected != 0 {
		t.Fatalf("nil store Delete = (%d, %v), want ErrNilDB", affected, nilErr)
	}
	if affected, nilErr := nilStore.DeleteAll(ctx); !errors.Is(nilErr, store.ErrNilDB) || affected != 0 {
		t.Fatalf("nil store DeleteAll = (%d, %v), want ErrNilDB", affected, nilErr)
	}
	nilDB := store.NewKnowledgeBaseStore(nil, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	if affected, nilErr := nilDB.Delete(ctx, "x"); !errors.Is(nilErr, store.ErrNilDB) || affected != 0 {
		t.Fatalf("nil db Delete = (%d, %v), want ErrNilDB", affected, nilErr)
	}
	if affected, nilErr := nilDB.DeleteAll(ctx); !errors.Is(nilErr, store.ErrNilDB) || affected != 0 {
		t.Fatalf("nil db DeleteAll = (%d, %v), want ErrNilDB", affected, nilErr)
	}
}
