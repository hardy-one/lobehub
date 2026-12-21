package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func insertRawDocument(t *testing.T, id, userID string, workspaceID *string, visibility, sourceType string) {
	t.Helper()
	execSQL(t, `INSERT INTO documents (
		id, title, content, file_type, filename, total_char_count, total_line_count,
		source_type, source, user_id, workspace_id, visibility, created_at, updated_at, accessed_at
	) VALUES ($1, $2, $3, 'article', $4, 4, 1, $5, $6, $7, $8, $9, now(), now(), now())`,
		id, "Existing "+id, "body", id+".html", sourceType, "https://example.com/"+id, userID, workspaceID, visibility)
}

func TestAgentDocumentStoreCreateAssociateAndMetadata(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_doc_alice", "alice", nil, "public", "alice-agent", false)
	insertRawAgent(t, "agt_doc_bob", "bob", nil, "public", "bob-agent", false)

	clock := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	alice := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	bob := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{
		UserID: "bob", Clock: func() time.Time { return clock },
	})

	title := "Guide"
	templateID := "custom"
	policyLoad := "always"
	accessShared := 10
	meta := map[string]any{"description": "meta description", "agentShare": map[string]any{"shareId": "x"}}
	rec, created, err := alice.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_doc_alice", Filename: "guide.md", Content: "hello\nworld",
		Title: &title, TemplateID: &templateID, AccessShared: &accessShared,
		PolicyLoad: &policyLoad, Metadata: meta,
	})
	if err != nil || !created {
		t.Fatalf("Create = %v, created=%v, err=%v", rec, created, err)
	}
	if rec.ID == "" || rec.DocumentID == "" || !strings.HasPrefix(rec.DocumentID, "docs_") {
		t.Fatalf("ids = %#v", rec)
	}
	if rec.Title == nil || *rec.Title != "Guide" || rec.Filename == nil || *rec.Filename != "guide.md" ||
		rec.FileType != "agent/document" || rec.SourceType != "agent" ||
		rec.Source != "agent-document://agt_doc_alice/guide.md" ||
		rec.Content != "hello\nworld" || rec.AccessSelf != 31 || rec.AccessShared != 10 ||
		rec.AccessPublic != 0 || rec.PolicyLoad != "always" ||
		rec.PolicyLoadPos != "before-first-user" || rec.PolicyLoadFormat != "raw" ||
		rec.PolicyLoadRule != "always" || rec.TemplateID == nil || *rec.TemplateID != "custom" {
		t.Fatalf("created record = %#v", rec)
	}
	if rec.Metadata == nil || rec.Metadata["description"] != "meta description" {
		t.Fatalf("metadata = %#v", rec.Metadata)
	}
	if _, ok := rec.Metadata["agentShare"]; ok {
		t.Fatalf("agentShare provenance leaked: %#v", rec.Metadata)
	}
	if rec.Description == nil || *rec.Description != "meta description" {
		t.Fatalf("description = %#v", rec.Description)
	}
	if !rec.CreatedAt.Equal(clock) || !rec.DocumentCreatedAt.Equal(clock) ||
		!rec.UpdatedAt.Equal(clock) || !rec.DocumentUpdatedAt.Equal(clock) {
		t.Fatalf("timestamps = %v %v %v %v", rec.CreatedAt, rec.DocumentCreatedAt, rec.UpdatedAt, rec.DocumentUpdatedAt)
	}

	// Default title/file type/source and metadata stats.
	defRec, _, err := alice.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_doc_alice", Filename: "brief.pdf", Content: "", SourceType: nil,
	})
	if err != nil {
		t.Fatalf("Create default: %v", err)
	}
	if defRec.Title == nil || *defRec.Title != "brief" || defRec.FileType != "agent/document" ||
		defRec.SourceType != "agent" || defRec.Content != "" {
		t.Fatalf("default record = %#v", defRec)
	}

	// Associate existing document idempotently.
	insertRawDocument(t, "docs_existing", "alice", nil, "public", "web")
	bind, created, err := alice.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_doc_alice", DocumentID: strPtr("docs_existing"), TemplateID: &templateID,
	})
	if err != nil || !created || bind.DocumentID != "docs_existing" {
		t.Fatalf("associate = %#v created=%v err=%v", bind, created, err)
	}
	again, created, err := alice.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_doc_alice", DocumentID: strPtr("docs_existing"),
	})
	if err != nil || created || again.ID != bind.ID {
		t.Fatalf("associate again = %#v created=%v err=%v", again, created, err)
	}
	if _, _, err := bob.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_doc_bob", DocumentID: strPtr("docs_existing"),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user associate err = %v", err)
	}
	if _, _, err := alice.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_doc_alice", DocumentID: strPtr("docs_missing"),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing document associate err = %v", err)
	}
	if _, _, err := alice.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_doc_bob", Filename: "x.md",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign agent create err = %v", err)
	}
	if b, err := bob.GetByID(context.Background(), rec.ID); err == nil || b != nil {
		t.Fatalf("bob GetByID alice doc = %#v, %v", b, err)
	} else if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID err = %v", err)
	}

	// Update binding and backing metadata.
	clock = clock.Add(time.Minute)
	newTitle := "Updated"
	empty := ""
	description := "manual description"
	updated, err := alice.Update(context.Background(), rec.ID, store.AgentDocumentUpdate{
		Title:        store.SetOptional(&newTitle),
		Content:      store.SetOptional(&empty),
		Metadata:     store.SetOptional(map[string]any{"other": true}),
		Description:  store.SetOptional(&description),
		AccessSelf:   store.SetOptional(7),
		AccessPublic: store.SetOptional(2),
		PolicyLoad:   store.SetOptional("disabled"),
		TemplateID:   store.ClearOptional[*string](),
	})
	if err != nil {
		var storeErr *store.Error
		if errors.As(err, &storeErr) {
			t.Fatalf("Update: %v cause=%v", err, storeErr.Cause())
		}
		t.Fatalf("Update: %v", err)
	}
	if updated.Title == nil || *updated.Title != "Updated" || updated.Content != "" ||
		updated.AccessSelf != 7 || updated.AccessPublic != 2 || updated.PolicyLoad != "disabled" ||
		updated.TemplateID != nil || updated.DocumentUpdatedAt.Before(clock) ||
		!updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated = %#v", updated)
	}
	if updated.Description == nil || *updated.Description != "manual description" {
		t.Fatalf("updated description = %#v", updated.Description)
	}
	if _, err := alice.Update(context.Background(), rec.ID, store.AgentDocumentUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty update err = %v", err)
	}
	if _, err := alice.Update(context.Background(), "not-a-uuid", store.AgentDocumentUpdate{
		AccessSelf: store.SetOptional(1),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad uuid update err = %v", err)
	}
	if _, err := bob.Update(context.Background(), rec.ID, store.AgentDocumentUpdate{
		AccessSelf: store.SetOptional(1),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user update err = %v", err)
	}
	// Metadata update derives description when description is not set.
	metadataUpdated, err := alice.Update(context.Background(), rec.ID, store.AgentDocumentUpdate{
		Metadata: store.SetOptional(map[string]any{"skill": map[string]any{"frontmatter": map[string]any{"description": "front"}}}),
	})
	if err != nil || metadataUpdated.Description == nil || *metadataUpdated.Description != "front" {
		t.Fatalf("metadata update = %#v, %v", metadataUpdated, err)
	}
}

func TestAgentDocumentStoreListSoftDeleteRestoreAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertRawAgent(t, "agt_personal", "alice", nil, "public", "alice-personal", false)
	insertRawAgent(t, "agt_ws_public", "alice", &wsOneVal, "public", "alice-ws", false)
	insertRawAgent(t, "agt_ws_private", "bob", &wsOneVal, "private", "bob-private", false)
	insertRawAgent(t, "agt_ws2", "alice", &wsTwoVal, "public", "alice-ws2", false)

	clock := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)
	alice := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	bob := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{
		UserID: "bob", Clock: func() time.Time { return clock },
	})

	for i, name := range []string{"alpha.md", "beta.md", "gamma.md"} {
		clock = clock.Add(time.Second)
		tpl := ""
		if i == 2 {
			tpl = "special"
		}
		sourceType := "agent"
		pLoad := "progressive"
		if i == 1 {
			sourceType = "web"
			pLoad = "always"
		}
		_, _, err := alice.Create(context.Background(), store.CreateAgentDocumentInput{
			AgentID: "agt_personal", Filename: name, Content: "content " + name,
			TemplateID: &tpl, SourceType: &sourceType, PolicyLoad: &pLoad,
		})
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}

	items, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		AgentID: strPtr("agt_personal"), Limit: 2, Offset: 1,
	})
	if err != nil || total != 3 || len(items) != 2 {
		t.Fatalf("List page = len %d total %d err %v", len(items), total, err)
	}
	if items[0].Filename == nil || *items[0].Filename != "beta.md" {
		t.Fatalf("List order first = %#v", items[0])
	}
	if web, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		SourceType: strPtr("web"),
	}); err != nil || total != 1 || len(web) != 1 || web[0].SourceType != "web" {
		t.Fatalf("List web = %#v total %d err %v", web, total, err)
	}
	if fileItems, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		SourceType: strPtr("file"),
	}); err != nil || total != 2 || len(fileItems) != 2 {
		t.Fatalf("List file = len %d total %d err %v", len(fileItems), total, err)
	}
	if byTemplate, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		TemplateID: strPtr("special"),
	}); err != nil || total != 1 || len(byTemplate) != 1 || *byTemplate[0].TemplateID != "special" {
		t.Fatalf("List template = %#v total %d err %v", byTemplate, total, err)
	}
	if byPolicy, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		PolicyLoad: strPtr("always"),
	}); err != nil || total != 1 || len(byPolicy) != 1 {
		t.Fatalf("List policy = %#v total %d err %v", byPolicy, total, err)
	}
	if byKeyword, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		Keyword: strPtr("beta"),
	}); err != nil || total != 1 || len(byKeyword) != 1 {
		t.Fatalf("List keyword = %#v total %d err %v", byKeyword, total, err)
	}
	// Cross-user isolation and workspace visibility isolation.
	if _, total, err := bob.List(context.Background(), store.ListAgentDocumentsParams{
		AgentID: strPtr("agt_personal"),
	}); err != nil || total != 0 {
		t.Fatalf("bob personal list total = %d err %v", total, err)
	}
	aliceWS := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: func() time.Time { return clock },
	})
	bobWS := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: func() time.Time { return clock },
	})
	if _, total, err := aliceWS.List(context.Background(), store.ListAgentDocumentsParams{}); err != nil || total != 0 {
		t.Fatalf("alice ws should not see personal docs: total %d err %v", total, err)
	}
	wsRec, created, err := aliceWS.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_ws_public", Filename: "workspace.md", Content: "ws",
	})
	if err != nil || !created {
		t.Fatalf("alice ws create = %#v %v %v", wsRec, created, err)
	}
	if wsItems, total, err := bobWS.List(context.Background(), store.ListAgentDocumentsParams{
		AgentID: strPtr("agt_ws_public"),
	}); err != nil || total != 1 || len(wsItems) != 1 || wsItems[0].ID != wsRec.ID {
		t.Fatalf("bob ws list shared = %#v total %d err %v", wsItems, total, err)
	}
	// Bob's private agent is visible to bob but hidden from alice.
	privateRec, _, err := bobWS.Create(context.Background(), store.CreateAgentDocumentInput{
		AgentID: "agt_ws_private", Filename: "private.md", Content: "secret",
	})
	if err != nil {
		t.Fatalf("bob ws private create: %v", err)
	}
	if _, total, err := aliceWS.List(context.Background(), store.ListAgentDocumentsParams{
		AgentID: strPtr("agt_ws_private"),
	}); err != nil || total != 0 {
		t.Fatalf("alice ws private list total = %d err %v", total, err)
	}
	if _, err := aliceWS.GetByID(context.Background(), privateRec.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("alice ws private get err = %v", err)
	}
	// A private document row inside a workspace is hidden from other members.
	insertRawDocument(t, "docs_ws_private", "bob", &wsOneVal, "private", "web")
	execSQL(t, `INSERT INTO agent_documents (
		user_id, workspace_id, agent_id, document_id, access_self, access_shared, access_public,
		policy_load, policy_load_position, policy_load_format, policy_load_rule
	) VALUES ('bob', $1, 'agt_ws_public', 'docs_ws_private', 31, 0, 0, 'progressive',
		'before-first-user', 'raw', 'always')`, wsOne)
	if _, total, err := aliceWS.List(context.Background(), store.ListAgentDocumentsParams{
		DocumentID: strPtr("docs_ws_private"),
	}); err != nil || total != 0 {
		t.Fatalf("alice ws private doc list total = %d err %v", total, err)
	}
	// Cross workspace isolation.
	aliceWS2 := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: func() time.Time { return clock },
	})
	if _, total, err := aliceWS2.List(context.Background(), store.ListAgentDocumentsParams{}); err != nil || total != 0 {
		t.Fatalf("ws2 total = %d err %v", total, err)
	}
	if _, err := aliceWS2.GetByID(context.Background(), wsRec.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ws2 get err = %v", err)
	}

	// Soft delete / restore.
	clock = clock.Add(time.Minute)
	deleted, err := alice.SoftDelete(context.Background(), items[1].ID, strPtr("cleanup"))
	if err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}
	if deleted.DeletedAt == nil || !deleted.DeletedAt.Equal(clock) || deleted.PolicyLoad != "disabled" ||
		deleted.DeletedByUserID == nil || *deleted.DeletedByUserID != "alice" ||
		deleted.DeleteReason == nil || *deleted.DeleteReason != "cleanup" {
		t.Fatalf("deleted = %#v", deleted)
	}
	if _, err := alice.GetByID(context.Background(), deleted.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetByID deleted err = %v", err)
	}
	if live, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		AgentID: strPtr("agt_personal"),
	}); err != nil || total != 2 || len(live) != 2 {
		t.Fatalf("default list after delete = len %d total %d err %v", len(live), total, err)
	}
	if onlyDeleted, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		DeletedOnly: true,
	}); err != nil || total != 1 || len(onlyDeleted) != 1 || onlyDeleted[0].ID != deleted.ID {
		t.Fatalf("deleted_only list = %#v total %d err %v", onlyDeleted, total, err)
	}
	if all, total, err := alice.List(context.Background(), store.ListAgentDocumentsParams{
		IncludeDeleted: true,
	}); err != nil || total != 3 || len(all) != 3 {
		t.Fatalf("include_deleted list = len %d total %d err %v", len(all), total, err)
	}
	if _, total, err := bob.List(context.Background(), store.ListAgentDocumentsParams{
		DeletedOnly: true,
	}); err != nil || total != 0 {
		t.Fatalf("bob deleted list total = %d err %v", total, err)
	}
	if _, err := bob.SoftDelete(context.Background(), items[0].ID, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob delete err = %v", err)
	}
	if _, err := alice.SoftDelete(context.Background(), deleted.ID, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete err = %v", err)
	}
	restored, err := alice.Restore(context.Background(), deleted.ID)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.DeletedAt != nil || restored.PolicyLoad != "progressive" ||
		restored.DeletedByUserID != nil || restored.DeleteReason != nil {
		t.Fatalf("restored = %#v", restored)
	}
	if got, err := alice.GetByID(context.Background(), deleted.ID); err != nil || got.ID != deleted.ID {
		t.Fatalf("GetByID restored = %#v %v", got, err)
	}
	if _, err := bob.Restore(context.Background(), deleted.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob restore err = %v", err)
	}
	// Backing documents row survived soft delete and restore.
	if count := countRows(t, `SELECT count(*) FROM documents WHERE id = $1`, deleted.DocumentID); count != 1 {
		t.Fatalf("backing document count = %d", count)
	}
}

func TestAgentDocumentStoreErrors(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertRawAgent(t, "agt_err", "alice", nil, "public", "err-agent", false)

	nilStore := store.NewAgentDocumentStore(nil, store.AgentDocumentStoreOptions{UserID: "alice"})
	if _, err := nilStore.GetByID(context.Background(), "11111111-1111-1111-1111-111111111111"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
	noUser := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{})
	if _, _, err := noUser.Create(context.Background(), store.CreateAgentDocumentInput{AgentID: "agt_err", Filename: "a"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("no user err = %v", err)
	}
	alice := store.NewAgentDocumentStore(pgtest.DB, store.AgentDocumentStoreOptions{UserID: "alice"})
	if _, _, err := alice.Create(context.Background(), store.CreateAgentDocumentInput{AgentID: "agt_err"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing filename err = %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := alice.Create(canceled, store.CreateAgentDocumentInput{AgentID: "agt_err", Filename: "a"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled create err = %v", err)
	}
}

var wsOneVal = "ws_agent_one"

var wsTwoVal = wsTwo
