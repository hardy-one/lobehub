package api_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
}

func resetKnowledgeBaseDB(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		knowledge_base_files,
		documents,
		files,
		knowledge_bases,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func insertUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id) VALUES ($1)`, id)
}

func insertWorkspace(t *testing.T, id, ownerID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`, id, id, id, ownerID)
}

func insertFileFixture(t *testing.T, id, ownerID, workspaceID, visibility string, deleted bool) {
	t.Helper()
	var ws sql.NullString
	if workspaceID != "" {
		ws = sql.NullString{String: workspaceID, Valid: true}
	}
	var isDeleted sql.NullBool
	var deletedAt sql.NullTime
	if deleted {
		isDeleted = sql.NullBool{Bool: true, Valid: true}
		now := time.Now().UTC()
		deletedAt = sql.NullTime{Time: now, Valid: true}
	}
	execSQL(t, `INSERT INTO files
		(id, user_id, file_type, name, size, url, workspace_id, visibility, is_deleted, deleted_at)
		VALUES ($1, $2, 'application/pdf', $3, 1024, 'https://example.test/' || $4, $5, $6, $7, $8)`,
		id, ownerID, id, id, ws, visibility, isDeleted, deletedAt)
}

func insertDocumentFixture(t *testing.T, id, ownerID, workspaceID, visibility, fileID string, kbID *string) {
	t.Helper()
	var ws sql.NullString
	if workspaceID != "" {
		ws = sql.NullString{String: workspaceID, Valid: true}
	}
	var file sql.NullString
	if fileID != "" {
		file = sql.NullString{String: fileID, Valid: true}
	}
	var kb sql.NullString
	if kbID != nil {
		kb = sql.NullString{String: *kbID, Valid: true}
	}
	execSQL(t, `INSERT INTO documents
		(id, user_id, workspace_id, visibility, file_type, title, filename,
		 file_id, knowledge_base_id, slug, source_type, source,
		 total_char_count, total_line_count)
		VALUES ($1, $2, $3, $4, 'text/plain', $5, $6, $7, $8, $9, 'file', 'test', 0, 0)`,
		id, ownerID, ws, visibility, id, id, file, kb, id)
}

func insertKnowledgeBaseFixture(t *testing.T, id, ownerID, workspaceID, visibility, kbType string, deleted bool) {
	t.Helper()
	var ws sql.NullString
	if workspaceID != "" {
		ws = sql.NullString{String: workspaceID, Valid: true}
	}
	var typeArg sql.NullString
	if kbType != "" {
		typeArg = sql.NullString{String: kbType, Valid: true}
	}
	var isDeleted sql.NullBool
	var deletedAt sql.NullTime
	if deleted {
		isDeleted = sql.NullBool{Bool: true, Valid: true}
		deletedAt = sql.NullTime{Time: time.Now().UTC(), Valid: true}
	}
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility, type, is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, id, ownerID, ws, visibility, typeArg, isDeleted, deletedAt)
}

func visibility(v knowledgev1.KnowledgeBaseVisibility) *knowledgev1.KnowledgeBaseVisibility {
	return &v
}

func TestKnowledgeBaseServicePGLifecycleAllEightRPCs(t *testing.T) {
	resetKnowledgeBaseDB(t)
	insertUser(t, "user-1")
	insertUser(t, "user-2")
	insertKnowledgeBaseFixture(t, "kb-other-user", "user-2", "", "public", "", false)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	server := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "user-1", ""))

	// 1. CreateKnowledgeBase
	createResp, err := server.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
		Name:        "Personal Docs",
		Avatar:      stringPointer("avatar-1"),
		Description: stringPointer("initial description"),
		Cover:       stringPointer("preset:cover"),
	}))
	if err != nil {
		t.Fatalf("CreateKnowledgeBase: %v", err)
	}
	kbID := createResp.Msg.GetId()
	if kbID == "" {
		t.Fatal("created knowledge base id is empty")
	}
	if createResp.Msg.GetId() == "kb-other-user" {
		t.Fatal("unexpected reused id")
	}

	// 2. GetKnowledgeBase
	getResp, err := server.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: kbID}))
	if err != nil {
		t.Fatalf("GetKnowledgeBase: %v", err)
	}
	kb := getResp.Msg.GetKnowledgeBase()
	if kb.GetId() != kbID || kb.GetName() != "Personal Docs" ||
		kb.GetDescription() != "initial description" || kb.GetAvatar() != "avatar-1" ||
		kb.GetUserId() != "user-1" || kb.GetWorkspaceId() != "" ||
		kb.GetVisibility() != knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC {
		t.Fatalf("created knowledge base = %+v", kb)
	}
	if kb.GetSettings() == nil || kb.GetSettings().AsMap()["cover"] != "preset:cover" {
		t.Fatalf("settings = %v", kb.GetSettings())
	}
	if kb.GetIsPublic() {
		t.Fatal("is_public default should be false")
	}
	if kb.GetCreatedAt() == nil || kb.GetUpdatedAt() == nil || kb.GetAccessedAt() == nil {
		t.Fatal("timestamps are not populated")
	}

	// Create a private personal KB as well; personal reads ignore visibility
	// but List visibility filtering still applies on the stored column.
	privateResp, err := server.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
		Name:       "Private Docs",
		Visibility: visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("CreateKnowledgeBase private: %v", err)
	}
	privateID := privateResp.Msg.GetId()

	// 3. ListKnowledgeBases
	listResp, err := server.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("ListKnowledgeBases: %v", err)
	}
	listIDs := map[string]bool{}
	for _, item := range listResp.Msg.GetKnowledgeBases() {
		listIDs[item.GetId()] = true
		if item.GetId() == "kb-other-user" {
			t.Fatal("list leaked another user's personal knowledge base")
		}
	}
	if !listIDs[kbID] || !listIDs[privateID] || len(listIDs) != 2 {
		t.Fatalf("list ids = %#v", listIDs)
	}
	publicList, err := server.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{
		Visibility: visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC),
	}))
	if err != nil {
		t.Fatalf("ListKnowledgeBases public: %v", err)
	}
	if len(publicList.Msg.GetKnowledgeBases()) != 1 || publicList.Msg.GetKnowledgeBases()[0].GetId() != kbID {
		t.Fatalf("public list = %+v", publicList.Msg.GetKnowledgeBases())
	}
	privateList, err := server.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{
		Visibility: visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("ListKnowledgeBases private: %v", err)
	}
	if len(privateList.Msg.GetKnowledgeBases()) != 1 || privateList.Msg.GetKnowledgeBases()[0].GetId() != privateID {
		t.Fatalf("private list = %+v", privateList.Msg.GetKnowledgeBases())
	}

	// Preserve a sibling settings key to verify cover merging.
	execSQL(t, `UPDATE knowledge_bases SET settings = '{"cover":"preset:cover","theme":"dark"}'::jsonb WHERE id = $1`, kbID)

	// 4. UpdateKnowledgeBase
	updateResp, err := server.client.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
		Id: kbID,
		Value: &knowledgev1.UpdateKnowledgeBaseValue{
			Name:        stringPointer("Renamed Docs"),
			Avatar:      stringPointer("avatar-2"),
			Description: stringPointer("updated description"),
			Cover:       stringPointer("preset:red"),
		},
	}))
	if err != nil {
		t.Fatalf("UpdateKnowledgeBase: %v", err)
	}
	if updateResp.Msg.GetUpdated() != 1 {
		t.Fatalf("updated = %d, want 1", updateResp.Msg.GetUpdated())
	}
	updatedResp, err := server.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: kbID}))
	if err != nil {
		t.Fatalf("GetKnowledgeBase after update: %v", err)
	}
	updated := updatedResp.Msg.GetKnowledgeBase()
	if updated.GetName() != "Renamed Docs" || updated.GetAvatar() != "avatar-2" ||
		updated.GetDescription() != "updated description" {
		t.Fatalf("updated knowledge base = %+v", updated)
	}
	if updated.GetSettings() == nil ||
		updated.GetSettings().AsMap()["cover"] != "preset:red" ||
		updated.GetSettings().AsMap()["theme"] != "dark" {
		t.Fatalf("merged settings = %v", updated.GetSettings())
	}
	// Clearing the cover removes the key while keeping sibling settings.
	clearCoverResp, err := server.client.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
		Id: kbID,
		Value: &knowledgev1.UpdateKnowledgeBaseValue{
			Cover: stringPointer(""),
		},
	}))
	if err != nil {
		t.Fatalf("UpdateKnowledgeBase clear cover: %v", err)
	}
	if clearCoverResp.Msg.GetUpdated() != 1 {
		t.Fatalf("updated clear cover = %d", clearCoverResp.Msg.GetUpdated())
	}
	clearedResp, err := server.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: kbID}))
	if err != nil {
		t.Fatalf("GetKnowledgeBase after cover clear: %v", err)
	}
	if cleared := clearedResp.Msg.GetKnowledgeBase().GetSettings().AsMap(); cleared["theme"] != "dark" {
		t.Fatalf("settings after cover clear = %#v", cleared)
	}
	if _, exists := clearedResp.Msg.GetKnowledgeBase().GetSettings().AsMap()["cover"]; exists {
		t.Fatalf("cover was not removed: %#v", clearedResp.Msg.GetKnowledgeBase().GetSettings().AsMap())
	}

	// 7. AddFilesToKnowledgeBase
	insertFileFixture(t, "file-1", "user-1", "", "public", false)
	insertFileFixture(t, "file-2", "user-1", "", "public", false)
	insertFileFixture(t, "file-3", "user-1", "", "public", false)
	insertDocumentFixture(t, "docs_1", "user-1", "", "public", "file-3", nil)
	addResp, err := server.client.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: kbID,
		Ids:             []string{"file-2", "docs_1"},
	}))
	if err != nil {
		t.Fatalf("AddFilesToKnowledgeBase: %v", err)
	}
	addedFiles := addResp.Msg.GetFiles()
	if len(addedFiles) != 2 {
		t.Fatalf("added files = %+v", addedFiles)
	}
	addedIDs := map[string]bool{}
	for _, file := range addedFiles {
		addedIDs[file.GetFileId()] = true
		if file.GetKnowledgeBaseId() != kbID || file.GetUserId() != "user-1" ||
			file.GetWorkspaceId() != "" || file.GetCreatedAt() == nil {
			t.Fatalf("added file = %+v", file)
		}
	}
	if !addedIDs["file-2"] || !addedIDs["file-3"] {
		t.Fatalf("added file ids = %#v", addedIDs)
	}
	var linked int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM knowledge_base_files WHERE knowledge_base_id = $1`, kbID).Scan(&linked); err != nil {
		t.Fatalf("count knowledge_base_files: %v", err)
	}
	if linked != 2 {
		t.Fatalf("linked rows = %d, want 2", linked)
	}
	var docKB sql.NullString
	if err := testDB.QueryRowContext(ctx, `SELECT knowledge_base_id FROM documents WHERE id = 'docs_1'`).Scan(&docKB); err != nil {
		t.Fatalf("read document knowledge_base_id: %v", err)
	}
	if !docKB.Valid || docKB.String != kbID {
		t.Fatalf("document knowledge_base_id = %+v, want %q", docKB, kbID)
	}

	// Duplicate link conflicts; missing file references return NotFound.
	_, err = server.client.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: kbID,
		Ids:             []string{"file-2"},
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = server.client.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: kbID,
		Ids:             []string{"file-missing"},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// 8. RemoveFilesFromKnowledgeBase
	removeResp, err := server.client.RemoveFilesFromKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{
		KnowledgeBaseId: kbID,
		Ids:             []string{"file-2", "docs_1"},
	}))
	if err != nil {
		t.Fatalf("RemoveFilesFromKnowledgeBase: %v", err)
	}
	if removeResp.Msg.GetRemoved() != 2 {
		t.Fatalf("removed = %d, want 2", removeResp.Msg.GetRemoved())
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM knowledge_base_files WHERE knowledge_base_id = $1`, kbID).Scan(&linked); err != nil {
		t.Fatalf("count knowledge_base_files after remove: %v", err)
	}
	if linked != 0 {
		t.Fatalf("linked rows after remove = %d, want 0", linked)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT knowledge_base_id FROM documents WHERE id = 'docs_1'`).Scan(&docKB); err != nil {
		t.Fatalf("read document knowledge_base_id after remove: %v", err)
	}
	if docKB.Valid {
		t.Fatalf("document knowledge_base_id after remove = %+v, want NULL", docKB)
	}

	// 5. DeleteKnowledgeBase
	deleteResp, err := server.client.DeleteKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: kbID}))
	if err != nil {
		t.Fatalf("DeleteKnowledgeBase: %v", err)
	}
	if deleteResp.Msg.GetDeleted() != 1 {
		t.Fatalf("deleted = %d, want 1", deleteResp.Msg.GetDeleted())
	}
	_, err = server.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: kbID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = server.client.DeleteKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: kbID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = server.client.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
		Id:    kbID,
		Value: &knowledgev1.UpdateKnowledgeBaseValue{Name: stringPointer("late")},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// 6. DeleteAllKnowledgeBases only deletes the caller's personal scope.
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM knowledge_bases WHERE user_id = 'user-1' AND workspace_id IS NULL AND is_deleted IS NOT TRUE`).Scan(&linked); err != nil {
		t.Fatalf("count personal knowledge bases: %v", err)
	}
	if linked != 1 {
		t.Fatalf("remaining personal knowledge bases = %d, want 1 (private)", linked)
	}
	deleteAllResp, err := server.client.DeleteAllKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.DeleteAllKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("DeleteAllKnowledgeBases: %v", err)
	}
	if deleteAllResp.Msg.GetDeleted() != 1 {
		t.Fatalf("delete all deleted = %d, want 1", deleteAllResp.Msg.GetDeleted())
	}
	emptyList, err := server.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("ListKnowledgeBases after delete all: %v", err)
	}
	if len(emptyList.Msg.GetKnowledgeBases()) != 0 {
		t.Fatalf("list after delete all = %+v", emptyList.Msg.GetKnowledgeBases())
	}
	var otherStillThere int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb-other-user'`).Scan(&otherStillThere); err != nil {
		t.Fatalf("check other user row: %v", err)
	}
	if otherStillThere != 1 {
		t.Fatal("DeleteAllKnowledgeBases deleted another user's knowledge base")
	}

	// Dedicated agent/project libraries are rejected on single delete.
	insertKnowledgeBaseFixture(t, "kb-agent", "user-1", "", "public", "agent", false)
	_, err = server.client.DeleteKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb-agent"}))
	requireCode(t, err, connect.CodePermissionDenied)
}

func TestKnowledgeBaseServicePGWorkspaceScopeIsolationAndFiles(t *testing.T) {
	resetKnowledgeBaseDB(t)
	insertUser(t, "user-1")
	insertUser(t, "user-2")
	insertUser(t, "user-3")
	insertWorkspace(t, "ws-1", "user-1")
	insertWorkspace(t, "ws-2", "user-3")
	writeInsertMember(t, "ws-1", "user-1", "owner")
	writeInsertMember(t, "ws-1", "user-2", "member")
	writeInsertMember(t, "ws-2", "user-3", "owner")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	handler := api.NewKnowledgeBaseHandler(testDB)
	alice := startServer(t, handler, browserActor(t, "user-1", "ws-1"))
	bob := startServer(t, handler, browserActor(t, "user-2", "ws-1"))
	carol := startServer(t, handler, browserActor(t, "user-3", "ws-2"))
	alicePersonal := startServer(t, handler, browserActor(t, "user-1", ""))
	bobWithSpoofedHeaders := startServer(t, handler, browserActor(t, "user-2", "ws-1"), withRequestHeaders(map[string]string{
		"X-User-Id":      "user-1",
		"X-Workspace-Id": "ws-1",
	}))

	alicePublic, err := alice.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
		Name: "Alice Public",
	}))
	if err != nil {
		t.Fatalf("create alice public: %v", err)
	}
	alicePublicID := alicePublic.Msg.GetId()
	alicePrivate, err := alice.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
		Name:       "Alice Private",
		Visibility: visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("create alice private: %v", err)
	}
	alicePrivateID := alicePrivate.Msg.GetId()
	bobPrivate, err := bob.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
		Name:       "Bob Private",
		Visibility: visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("create bob private: %v", err)
	}
	bobPrivateID := bobPrivate.Msg.GetId()
	bobPublic, err := bob.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
		Name: "Bob Public",
	}))
	if err != nil {
		t.Fatalf("create bob public: %v", err)
	}
	bobPublicID := bobPublic.Msg.GetId()
	ws2KB, err := carol.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
		Name: "WS2 Docs",
	}))
	if err != nil {
		t.Fatalf("create ws2: %v", err)
	}
	ws2KBID := ws2KB.Msg.GetId()
	personalKB, err := alicePersonal.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
		Name: "Personal Docs",
	}))
	if err != nil {
		t.Fatalf("create personal: %v", err)
	}
	personalKBID := personalKB.Msg.GetId()

	// Verify stored scope columns.
	var storedWorkspace sql.NullString
	if err := testDB.QueryRowContext(ctx, `SELECT workspace_id FROM knowledge_bases WHERE id = $1`, alicePublicID).Scan(&storedWorkspace); err != nil {
		t.Fatalf("read workspace_id: %v", err)
	}
	if !storedWorkspace.Valid || storedWorkspace.String != "ws-1" {
		t.Fatalf("workspace knowledge base scope = %+v", storedWorkspace)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT workspace_id FROM knowledge_bases WHERE id = $1`, personalKBID).Scan(&storedWorkspace); err != nil {
		t.Fatalf("read personal workspace_id: %v", err)
	}
	if storedWorkspace.Valid {
		t.Fatalf("personal knowledge base workspace_id = %+v, want NULL", storedWorkspace)
	}

	// Same-workspace public is visible to another member; private is NotFound.
	if _, err := bob.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: alicePublicID})); err != nil {
		t.Fatalf("bob get alice public: %v", err)
	}
	_, err = bob.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: alicePrivateID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: bobPrivateID}))
	if err != nil {
		t.Fatalf("bob get own private: %v", err)
	}
	_, err = alice.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: bobPrivateID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: ws2KBID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = carol.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: alicePublicID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alicePersonal.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: alicePublicID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: personalKBID}))
	requireCode(t, err, connect.CodeNotFound)

	// Spoofed headers do not bypass actor scope: bob still cannot see alice's private KB.
	_, err = bobWithSpoofedHeaders.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: alicePrivateID}))
	requireCode(t, err, connect.CodeNotFound)

	// Invisible resources return NotFound for update/delete/add/remove too.
	_, err = bob.client.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
		Id:    alicePrivateID,
		Value: &knowledgev1.UpdateKnowledgeBaseValue{Name: stringPointer("hacked")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.DeleteKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: alicePrivateID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: alicePrivateID,
		Ids:             []string{"missing"},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.RemoveFilesFromKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{
		KnowledgeBaseId: alicePrivateID,
		Ids:             []string{"missing"},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = carol.client.DeleteKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: alicePublicID}))
	requireCode(t, err, connect.CodeNotFound)

	// Workspace list hides other members' private rows and never crosses scopes.
	listResp, err := bob.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("bob list: %v", err)
	}
	bobListIDs := map[string]bool{}
	for _, item := range listResp.Msg.GetKnowledgeBases() {
		bobListIDs[item.GetId()] = true
	}
	if len(bobListIDs) != 3 || !bobListIDs[alicePublicID] || !bobListIDs[bobPublicID] || !bobListIDs[bobPrivateID] {
		t.Fatalf("bob workspace list ids = %#v", bobListIDs)
	}
	if bobListIDs[alicePrivateID] || bobListIDs[ws2KBID] || bobListIDs[personalKBID] {
		t.Fatalf("bob workspace list leaked ids = %#v", bobListIDs)
	}
	bobPublicList, err := bob.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{
		Visibility: visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC),
	}))
	if err != nil {
		t.Fatalf("bob public list: %v", err)
	}
	if len(bobPublicList.Msg.GetKnowledgeBases()) != 2 {
		t.Fatalf("bob public list = %+v", bobPublicList.Msg.GetKnowledgeBases())
	}
	bobPrivateList, err := bob.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{
		Visibility: visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("bob private list: %v", err)
	}
	if len(bobPrivateList.Msg.GetKnowledgeBases()) != 1 || bobPrivateList.Msg.GetKnowledgeBases()[0].GetId() != bobPrivateID {
		t.Fatalf("bob private list = %+v", bobPrivateList.Msg.GetKnowledgeBases())
	}

	// Workspace file add syncs creator-owned visibility and links documents.
	insertFileFixture(t, "wf-alice", "user-1", "ws-1", "public", false)
	insertFileFixture(t, "wf-alice-2", "user-1", "ws-1", "public", false)
	insertDocumentFixture(t, "docs_ws", "user-1", "ws-1", "public", "wf-alice-2", nil)
	addResp, err := alice.client.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: alicePrivateID,
		Ids:             []string{"wf-alice", "docs_ws"},
	}))
	if err != nil {
		t.Fatalf("workspace add files: %v", err)
	}
	if len(addResp.Msg.GetFiles()) != 2 {
		t.Fatalf("workspace added files = %+v", addResp.Msg.GetFiles())
	}
	for _, file := range addResp.Msg.GetFiles() {
		if file.GetWorkspaceId() != "ws-1" || file.GetUserId() != "user-1" {
			t.Fatalf("workspace added file = %+v", file)
		}
	}
	var fileVisibility string
	if err := testDB.QueryRowContext(ctx, `SELECT visibility FROM files WHERE id = 'wf-alice'`).Scan(&fileVisibility); err != nil {
		t.Fatalf("read file visibility: %v", err)
	}
	if fileVisibility != "private" {
		t.Fatalf("synced file visibility = %q, want private", fileVisibility)
	}
	var docVisibility string
	var docKB sql.NullString
	if err := testDB.QueryRowContext(ctx, `SELECT visibility, knowledge_base_id FROM documents WHERE id = 'docs_ws'`).Scan(&docVisibility, &docKB); err != nil {
		t.Fatalf("read document visibility: %v", err)
	}
	if docVisibility != "private" || !docKB.Valid || docKB.String != alicePrivateID {
		t.Fatalf("synced document visibility/kb = %q/%+v", docVisibility, docKB)
	}

	removeResp, err := alice.client.RemoveFilesFromKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{
		KnowledgeBaseId: alicePrivateID,
		Ids:             []string{"wf-alice", "docs_ws"},
	}))
	if err != nil {
		t.Fatalf("workspace remove files: %v", err)
	}
	if removeResp.Msg.GetRemoved() != 2 {
		t.Fatalf("workspace removed = %d, want 2", removeResp.Msg.GetRemoved())
	}
	if err := testDB.QueryRowContext(ctx, `SELECT knowledge_base_id FROM documents WHERE id = 'docs_ws'`).Scan(&docKB); err != nil {
		t.Fatalf("read document knowledge_base_id after remove: %v", err)
	}
	if docKB.Valid {
		t.Fatalf("document knowledge_base_id after remove = %+v, want NULL", docKB)
	}
}

func TestKnowledgeBaseServicePGDeleteAllScope(t *testing.T) {
	resetKnowledgeBaseDB(t)
	insertUser(t, "user-1")
	insertUser(t, "user-2")
	insertWorkspace(t, "ws-1", "user-1")
	insertWorkspace(t, "ws-2", "user-2")
	writeInsertMember(t, "ws-1", "user-1", "owner")
	writeInsertMember(t, "ws-1", "user-2", "member")
	writeInsertMember(t, "ws-2", "user-2", "owner")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// bob in ws-1 owns public + private; alice (same workspace) owns public +
	// private; another workspace, personal and dedicated agent/project rows
	// must stay untouched.
	insertKnowledgeBaseFixture(t, "bob-ws1-public", "user-2", "ws-1", "public", "", false)
	insertKnowledgeBaseFixture(t, "bob-ws1-private", "user-2", "ws-1", "private", "", false)
	insertKnowledgeBaseFixture(t, "bob-ws1-agent", "user-2", "ws-1", "public", "agent", false)
	insertKnowledgeBaseFixture(t, "bob-ws1-project", "user-2", "ws-1", "public", "project", false)
	insertKnowledgeBaseFixture(t, "alice-ws1-public", "user-1", "ws-1", "public", "", false)
	insertKnowledgeBaseFixture(t, "alice-ws1-private", "user-1", "ws-1", "private", "", false)
	insertKnowledgeBaseFixture(t, "other-ws", "user-2", "ws-2", "public", "", false)
	insertKnowledgeBaseFixture(t, "bob-personal", "user-2", "", "public", "", false)
	insertKnowledgeBaseFixture(t, "bob-personal-agent", "user-2", "", "public", "agent", false)
	insertKnowledgeBaseFixture(t, "bob-personal-project", "user-2", "", "public", "project", false)
	insertKnowledgeBaseFixture(t, "bob-trashed", "user-2", "ws-1", "public", "", true)

	server := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "user-2", "ws-1"))
	resp, err := server.client.DeleteAllKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.DeleteAllKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("DeleteAllKnowledgeBases: %v", err)
	}
	if resp.Msg.GetDeleted() != 3 {
		t.Fatalf("deleted = %d, want 3", resp.Msg.GetDeleted())
	}
	rows, err := testDB.QueryContext(ctx, `SELECT id FROM knowledge_bases ORDER BY id`)
	if err != nil {
		t.Fatalf("query remaining knowledge bases: %v", err)
	}
	defer rows.Close()
	var remaining []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			t.Fatalf("scan remaining id: %v", scanErr)
		}
		remaining = append(remaining, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate remaining ids: %v", err)
	}
	wantRemaining := []string{
		"alice-ws1-private",
		"bob-personal",
		"bob-personal-agent",
		"bob-personal-project",
		"bob-trashed",
		"bob-ws1-agent",
		"bob-ws1-project",
		"other-ws",
	}
	if len(remaining) != len(wantRemaining) {
		t.Fatalf("remaining = %#v, want %#v", remaining, wantRemaining)
	}
	for i := range wantRemaining {
		if remaining[i] != wantRemaining[i] {
			t.Fatalf("remaining = %#v, want %#v", remaining, wantRemaining)
		}
	}
}
