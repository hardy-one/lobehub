package api_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func sortedStrings(values []string) []string {
	copied := append([]string(nil), values...)
	sort.Strings(copied)
	return copied
}

func insertTransferAnchoredFile(t *testing.T, id, ownerID, workspaceID, visibility, parentID string) {
	t.Helper()
	var ws any
	if workspaceID != "" {
		ws = workspaceID
	}
	execSQL(t, `INSERT INTO files
		(id, user_id, workspace_id, visibility, file_type, name, size, url, parent_id)
		VALUES ($1, $2, $3, $4, 'application/pdf', $5, 12, 'files/' || $1, $6)`,
		id, ownerID, ws, visibility, id, parentID)
}

func TestDocumentTransferRPCsPG(t *testing.T) {
	resetDocumentOpsDB(t)
	for _, userID := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertWorkspace(t, "ws_3", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "dave", "viewer")
	writeInsertMember(t, "ws_2", "alice", "member")
	writeInsertMember(t, "ws_2", "bob", "member")
	writeInsertMember(t, "ws_2", "carol", "owner")
	writeInsertMember(t, "ws_3", "carol", "owner")

	insertDocumentRow(t, documentRowSeed{
		ID: "transfer_root", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/folder", Title: "Root", Slug: "transfer-root",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "transfer_child", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Child", ParentID: "transfer_root", Slug: "transfer-child",
	})
	insertTransferAnchoredFile(t, "file_anchor", "alice", "ws_1", "public", "transfer_child")
	execSQL(t, `INSERT INTO document_comments (document_id, author_user_id, workspace_id, content, client_id)
		VALUES ('transfer_child', 'alice', 'ws_1', 'comment', 'client-1')`)
	execSQL(t, `WITH c AS (
			INSERT INTO document_comments (document_id, author_user_id, workspace_id, content, client_id)
			VALUES ('transfer_child', 'alice', 'ws_1', 'mention comment', 'client-2')
			RETURNING id
		)
		INSERT INTO document_comment_mentions (comment_id, mentioned_user_id, workspace_id)
		SELECT id, 'bob', 'ws_1' FROM c`)
	execSQL(t, `INSERT INTO document_likes (document_id, user_id, workspace_id)
		VALUES ('transfer_child', 'alice', 'ws_1')`)
	insertDocumentHistoryRow(t, "hist_transfer", "transfer_child", "alice", "ws_1",
		map[string]any{"v": "transfer"}, "manual", time.Now().UTC(), []string{"alice"}, nil, nil)
	insertGeneralPermission(t, "ws_1", "document", "transfer_root", "edit", "alice")
	insertGeneralPermission(t, "ws_1", "document", "transfer_child", "view", "alice")
	execSQL(t, `INSERT INTO resource_permissions
		(workspace_id, resource_type, resource_id, access_level, user_id, created_by)
		VALUES ('ws_1', 'document', 'transfer_child', 'edit', 'bob', 'alice')`)

	insertDocumentRow(t, documentRowSeed{
		ID: "doc_existing_target", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
		FileType: "custom/document", Title: "Existing", Slug: "transfer-slug",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "transfer_slug_root", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Slug collision", Slug: "transfer-slug",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "transfer_private_target", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Private target",
	})
	insertGeneralPermission(t, "ws_1", "document", "transfer_private_target", "edit", "alice")

	insertDocumentRow(t, documentRowSeed{
		ID: "pers_root", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/folder", Title: "Pers root",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "pers_child", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Pers child", ParentID: "pers_root",
	})
	insertTransferAnchoredFile(t, "file_pers", "alice", "ws_1", "public", "pers_child")
	execSQL(t, `INSERT INTO document_comments (document_id, author_user_id, workspace_id, content, client_id)
		VALUES ('pers_child', 'alice', 'ws_1', 'pers comment', 'client-3')`)
	execSQL(t, `INSERT INTO document_likes (document_id, user_id, workspace_id)
		VALUES ('pers_child', 'alice', 'ws_1')`)
	insertDocumentHistoryRow(t, "hist_pers", "pers_child", "alice", "ws_1",
		map[string]any{"v": "pers"}, "manual", time.Now().UTC(), []string{"alice"}, nil, nil)
	insertGeneralPermission(t, "ws_1", "document", "pers_child", "edit", "alice")

	insertDocumentRow(t, documentRowSeed{
		ID: "doc_no_access", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "No access",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws2", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
		FileType: "custom/document", Title: "WS2",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_personal_move", UserID: "alice", Visibility: "private",
		FileType: "custom/document", Title: "Personal move",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_personal_stay", UserID: "alice", Visibility: "private",
		FileType: "custom/document", Title: "Personal stay",
	})

	// Foreign-rows transfer scenarios.
	insertDocumentRow(t, documentRowSeed{
		ID: "bob_foreign_root", UserID: "bob", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/folder", Title: "Bob root",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "bob_foreign_child", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Alice child", ParentID: "bob_foreign_root",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "bob_comment_root", UserID: "bob", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Bob with foreign comment",
	})
	execSQL(t, `INSERT INTO document_comments (document_id, author_user_id, workspace_id, content, client_id)
		VALUES ('bob_comment_root', 'alice', 'ws_1', 'foreign comment', 'client-4')`)

	handler := api.NewKnowledgeBaseHandler(testDB)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	aliceWS := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	aliceWS2 := startServer(t, handler, browserActor(t, "alice", "ws_2"))
	alicePersonal := startServer(t, handler, browserActor(t, "alice", ""))
	bobWS := startServer(t, handler, browserActor(t, "bob", "ws_1"))
	daveWS := startServer(t, handler, browserActor(t, "dave", "ws_1"))

	targetWS := "ws_2"
	pubTarget := visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC)
	viewLevel := accessLevelPtr(knowledgev1.DocumentAccessLevel_DOCUMENT_ACCESS_LEVEL_VIEW)
	resp, err := aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "transfer_root",
		TargetAccessLevel: viewLevel,
		TargetVisibility:  docVisibilityPointer(pubTarget),
		TargetWorkspaceId: &targetWS,
	}))
	if err != nil {
		t.Fatalf("TransferDocument workspace: %v", err)
	}
	gotIDs := sortedStrings(resp.Msg.GetDocumentIds())
	wantIDs := []string{"transfer_child", "transfer_root"}
	if len(gotIDs) != 2 || gotIDs[0] != wantIDs[0] || gotIDs[1] != wantIDs[1] {
		t.Fatalf("transferred ids = %v, want %v", gotIDs, wantIDs)
	}
	for _, id := range wantIDs {
		var userID, workspaceID, visibility string
		if err := testDB.QueryRowContext(ctx,
			`SELECT user_id, COALESCE(workspace_id, ''), visibility FROM documents WHERE id = $1`, id,
		).Scan(&userID, &workspaceID, &visibility); err != nil {
			t.Fatalf("load transferred %s: %v", id, err)
		}
		if userID != "alice" || workspaceID != "ws_2" || visibility != "public" {
			t.Fatalf("transferred %s = (%s,%s,%s)", id, userID, workspaceID, visibility)
		}
	}
	if count := scalarCount(t, "document_comments", "document_id = 'transfer_child' AND workspace_id = 'ws_2'"); count != 2 {
		t.Fatalf("comments workspace count = %d, want 2", count)
	}
	if count := scalarCount(t, "document_comment_mentions", "workspace_id = 'ws_2'"); count != 1 {
		t.Fatal("comment mentions not rehomed")
	}
	if count := scalarCount(t, "document_likes", "document_id = 'transfer_child' AND workspace_id = 'ws_2'"); count != 1 {
		t.Fatal("likes not rehomed")
	}
	if count := scalarCount(t, "document_histories", "id = 'hist_transfer' AND workspace_id = 'ws_2'"); count != 1 {
		t.Fatal("history not rehomed")
	}
	if count := scalarCount(t, "files", "id = 'file_anchor' AND user_id = 'alice' AND workspace_id = 'ws_2' AND visibility = 'public' AND parent_id = 'transfer_child'"); count != 1 {
		t.Fatal("anchored file not rehomed")
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_1' AND resource_type = 'document' AND resource_id IN ('transfer_root', 'transfer_child')"); count != 0 {
		t.Fatalf("source permission rows left: %d", count)
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_2' AND resource_type = 'document' AND access_level = 'view' AND resource_id IN ('transfer_root', 'transfer_child')"); count != 2 {
		t.Fatalf("target view permission rows = %d, want 2", count)
	}

	// Target scope slug conflict is suffixed.
	slugResp, err := aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "transfer_slug_root",
		TargetVisibility:  docVisibilityPointer(pubTarget),
		TargetWorkspaceId: &targetWS,
	}))
	if err != nil || len(slugResp.Msg.GetDocumentIds()) != 1 {
		t.Fatalf("transfer slug collision = (%+v, %v)", slugResp.Msg, err)
	}
	var resolvedSlug string
	if err := testDB.QueryRowContext(ctx, `SELECT slug FROM documents WHERE id = 'transfer_slug_root'`).Scan(&resolvedSlug); err != nil {
		t.Fatalf("load slug: %v", err)
	}
	if resolvedSlug != "transfer-slug-1" {
		t.Fatalf("resolved slug = %q, want transfer-slug-1", resolvedSlug)
	}

	// Target private visibility does not seed permission rows.
	privTarget := visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE)
	if _, err := aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "transfer_private_target",
		TargetVisibility:  docVisibilityPointer(privTarget),
		TargetWorkspaceId: &targetWS,
	})); err != nil {
		t.Fatalf("transfer private target: %v", err)
	}
	if got := writeLoadDocument(t, "transfer_private_target"); got == nil || got.Visibility != "private" {
		t.Fatalf("private target document = %+v", got)
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_2' AND resource_type = 'document' AND resource_id = 'transfer_private_target'"); count != 0 {
		t.Fatal("private target seeded permission rows")
	}

	// Workspace -> personal deletes workspace-only comments/likes and rehomes history/files.
	persResp, err := aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId: "pers_root",
	}))
	if err != nil || len(persResp.Msg.GetDocumentIds()) != 2 {
		t.Fatalf("transfer personal = (%+v, %v)", persResp.Msg, err)
	}
	for _, id := range []string{"pers_root", "pers_child"} {
		var userID, workspaceID string
		if err := testDB.QueryRowContext(ctx,
			`SELECT user_id, COALESCE(workspace_id, '') FROM documents WHERE id = $1`, id,
		).Scan(&userID, &workspaceID); err != nil {
			t.Fatalf("load personal %s: %v", id, err)
		}
		if userID != "alice" || workspaceID != "" {
			t.Fatalf("personal document %s = (%s,%s)", id, userID, workspaceID)
		}
	}
	if count := scalarCount(t, "document_comments", "document_id = 'pers_child'"); count != 0 {
		t.Fatalf("personal transfer left comments: %d", count)
	}
	if count := scalarCount(t, "document_likes", "document_id = 'pers_child'"); count != 0 {
		t.Fatal("personal transfer left likes")
	}
	if count := scalarCount(t, "document_histories", "id = 'hist_pers' AND user_id = 'alice' AND workspace_id IS NULL"); count != 1 {
		t.Fatal("personal transfer did not rehome history")
	}
	if count := scalarCount(t, "files", "id = 'file_pers' AND user_id = 'alice' AND workspace_id IS NULL"); count != 1 {
		t.Fatal("personal transfer did not rehome file")
	}
	if count := scalarCount(t, "resource_permissions", "resource_id = 'pers_child'"); count != 0 {
		t.Fatal("personal transfer left source permissions")
	}

	// Personal -> workspace seeds target public permissions.
	ws2Target := "ws_2"
	if _, err := alicePersonal.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "docs_personal_move",
		TargetVisibility:  docVisibilityPointer(pubTarget),
		TargetWorkspaceId: &ws2Target,
	})); err != nil {
		t.Fatalf("personal to workspace transfer: %v", err)
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_2' AND resource_type = 'document' AND resource_id = 'docs_personal_move' AND access_level = 'edit'"); count != 1 {
		t.Fatal("personal->workspace transfer did not seed target edit access")
	}

	// Same-scope / no-access / action / visibility errors.
	_, err = aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "doc_no_access",
		TargetWorkspaceId: stringPointer("ws_1"),
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "Cannot transfer document to the same workspace")
	_, err = alicePersonal.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId: "docs_personal_stay",
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "Cannot transfer document to the same workspace")
	_, err = aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "doc_no_access",
		TargetWorkspaceId: stringPointer("ws_3"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "No write access to target workspace")
	_, err = bobWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "doc_no_access",
		TargetWorkspaceId: &ws2Target,
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to transfer this resource")
	_, err = daveWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "doc_no_access",
		TargetWorkspaceId: &ws2Target,
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "missing",
		TargetWorkspaceId: &ws2Target,
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "Document not found")
	_, err = aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "doc_ws2",
		TargetWorkspaceId: &ws2Target,
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "Document not found")

	// Non-owner member cannot transfer a tree containing foreign rows.
	_, err = bobWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "bob_foreign_root",
		TargetWorkspaceId: &ws2Target,
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied,
		"Only workspace owners can transfer a document tree containing others' content")
	if got := writeLoadDocument(t, "bob_foreign_root"); got == nil || got.Visibility != "public" {
		t.Fatal("forbidden transfer mutated root")
	}
	if count := scalarCount(t, "documents", "id = 'bob_foreign_root' AND workspace_id = 'ws_1'"); count != 1 {
		t.Fatal("forbidden transfer moved root")
	}
	// Foreign comment also blocks a non-owner transfer.
	_, err = bobWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "bob_comment_root",
		TargetWorkspaceId: &ws2Target,
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied,
		"Only workspace owners can transfer a document tree containing others' content")
	// Workspace owner overrides the foreign-row restriction.
	ownerResp, err := aliceWS.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "bob_foreign_root",
		TargetWorkspaceId: &ws2Target,
		TargetVisibility:  docVisibilityPointer(pubTarget),
	}))
	if err != nil {
		t.Fatalf("owner foreign transfer: %v", err)
	}
	if len(ownerResp.Msg.GetDocumentIds()) != 2 {
		t.Fatalf("owner foreign transfer ids = %v", ownerResp.Msg.GetDocumentIds())
	}
	if count := scalarCount(t, "documents", "id IN ('bob_foreign_root', 'bob_foreign_child') AND user_id = 'alice' AND workspace_id = 'ws_2'"); count != 2 {
		t.Fatal("owner transfer did not rehome foreign subtree")
	}
	// Target-scoped caller (alice in ws_2) can transfer the moved tree back.
	ws1Target := "ws_1"
	if _, err := aliceWS2.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{
		DocumentId:        "bob_foreign_root",
		TargetWorkspaceId: &ws1Target,
		TargetVisibility:  docVisibilityPointer(pubTarget),
	})); err != nil {
		t.Fatalf("transfer back from ws_2: %v", err)
	}
	if count := scalarCount(t, "documents", "id IN ('bob_foreign_root', 'bob_foreign_child') AND user_id = 'alice' AND workspace_id = 'ws_1'"); count != 2 {
		t.Fatal("transfer from ws_2 did not move the subtree back")
	}
}
