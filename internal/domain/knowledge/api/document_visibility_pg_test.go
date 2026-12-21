package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func resetDocumentOpsDB(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		fts_search_sync_outbox,
		document_comment_mentions,
		document_comments,
		document_likes,
		document_shares,
		document_histories,
		agent_documents,
		works,
		resource_permissions,
		knowledge_base_files,
		documents,
		files,
		knowledge_bases,
		workspace_members,
		rbac_user_roles,
		rbac_role_permissions,
		rbac_roles,
		rbac_permissions,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func accessLevelPtr(v knowledgev1.DocumentAccessLevel) *knowledgev1.DocumentAccessLevel {
	return &v
}

func visibilityValue(v knowledgev1.DocumentVisibility) knowledgev1.DocumentVisibility {
	return v
}

func docVisibilityPointer(v knowledgev1.DocumentVisibility) *knowledgev1.DocumentVisibility {
	return &v
}

func insertGeneralPermission(t *testing.T, workspaceID, resourceType, resourceID, level, createdBy string) {
	t.Helper()
	execSQL(t, `INSERT INTO resource_permissions
		(workspace_id, resource_type, resource_id, access_level, user_id, created_by)
		VALUES ($1, $2, $3, $4, NULL, $5)`,
		workspaceID, resourceType, resourceID, level, createdBy)
}

func insertWorksDocumentMirror(t *testing.T, id, documentID, userID, workspaceID, visibility string) {
	t.Helper()
	var ws any
	if workspaceID != "" {
		ws = workspaceID
	}
	execSQL(t, `INSERT INTO works
		(id, type, resource_type, resource_id, title, tool_name, tool_identifier,
		 user_id, workspace_id, visibility)
		VALUES ($1, 'document', 'document', $2, $3, 'document', 'lobehub-document', $4, $5, $6)`,
		id, documentID, documentID, userID, ws, visibility)
}

func TestDocumentVisibilityRPCsPG(t *testing.T) {
	resetDocumentOpsDB(t)
	for _, userID := range []string{"alice", "bob", "dave"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "dave", "viewer")

	insertFileFixture(t, "file_priv", "alice", "ws_1", "private", false)
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_priv", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
		FileType: "custom/document", Title: "Private", FileID: "file_priv",
	})
	insertWorksDocumentMirror(t, "work_priv", "docs_priv", "alice", "ws_1", "private")
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_bob_public", UserID: "bob", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Bob public",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_bob_private", UserID: "bob", WorkspaceID: "ws_1", Visibility: "private",
		FileType: "custom/document", Title: "Bob private",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_personal", UserID: "alice", Visibility: "public",
		FileType: "custom/document", Title: "Personal",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_publish_1", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
		FileType: "custom/document", Title: "Publish 1",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_publish_staged", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
		FileType: "custom/document", Title: "Publish staged",
	})
	insertGeneralPermission(t, "ws_1", "document", "docs_publish_staged", "view", "alice")
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_publish_explicit", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
		FileType: "custom/document", Title: "Publish explicit",
	})
	insertGeneralPermission(t, "ws_1", "document", "docs_publish_explicit", "edit", "alice")
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_publish_public", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Already public",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_alice_private_publish", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
		FileType: "custom/document", Title: "Alice private",
	})

	handler := api.NewKnowledgeBaseHandler(testDB)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	aliceWS := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	bobWS := startServer(t, handler, browserActor(t, "bob", "ws_1"))
	daveWS := startServer(t, handler, browserActor(t, "dave", "ws_1"))
	alicePersonal := startServer(t, handler, browserActor(t, "alice", ""))

	// Validation and authorization errors.
	_, err := aliceWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_priv",
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "visibility must be private or public")
	_, err = aliceWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id:          "docs_priv",
		Visibility:  visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
		AccessLevel: accessLevelPtr(knowledgev1.DocumentAccessLevel_DOCUMENT_ACCESS_LEVEL_UNSPECIFIED),
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "accessLevel must be view or edit")
	_, err = alicePersonal.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_personal", Visibility: visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "Document visibility only applies inside a workspace")
	_, err = aliceWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "missing", Visibility: visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "Document not found")
	_, err = daveWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_priv", Visibility: visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = bobWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_priv", Visibility: visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "Document not found")
	_, err = aliceWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_bob_public", Visibility: visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to changeVisibility this resource")

	// Private -> public mirrors files/works and seeds the default edit access.
	pub := visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC)
	priv := visibilityValue(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE)
	resp, err := aliceWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_priv", Visibility: pub,
	}))
	if err != nil {
		t.Fatalf("SetDocumentVisibility public: %v", err)
	}
	state := resp.Msg.GetState()
	if state.GetAccessLevel() != "edit" || !state.GetCanManage() || state.GetCreatorId() != "alice" ||
		state.GetGeneralAccess() != "editor" || state.GetVisibility() != pub ||
		len(state.GetDocumentIds()) != 1 || state.GetDocumentIds()[0] != "docs_priv" {
		t.Fatalf("published state = %+v", state)
	}
	if got := writeLoadDocument(t, "docs_priv").Visibility; got != "public" {
		t.Fatalf("document visibility = %q", got)
	}
	if count := scalarCount(t, "files", "id = 'file_priv' AND visibility = 'public'"); count != 1 {
		t.Fatal("paired file visibility not mirrored")
	}
	if count := scalarCount(t, "works", "id = 'work_priv' AND visibility = 'public'"); count != 1 {
		t.Fatal("work visibility not mirrored")
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_1' AND resource_type = 'document' AND resource_id = 'docs_priv' AND access_level = 'edit' AND user_id IS NULL"); count != 1 {
		t.Fatal("default edit permission row not created")
	}

	// Idempotent public visibility with explicit view updates the permission row.
	viewLevel := accessLevelPtr(knowledgev1.DocumentAccessLevel_DOCUMENT_ACCESS_LEVEL_VIEW)
	same, err := aliceWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_priv", Visibility: pub, AccessLevel: viewLevel,
	}))
	if err != nil {
		t.Fatalf("SetDocumentVisibility same visibility: %v", err)
	}
	if same.Msg.GetState().GetAccessLevel() != "view" || same.Msg.GetState().GetGeneralAccess() != "viewer" {
		t.Fatalf("same visibility state = %+v", same.Msg.GetState())
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_1' AND resource_type = 'document' AND resource_id = 'docs_priv'"); count != 1 {
		t.Fatalf("same visibility duplicated permission rows: %d", count)
	}

	// Public -> private removes every permission row and mirrors back.
	execSQL(t, `INSERT INTO resource_permissions
		(workspace_id, resource_type, resource_id, access_level, user_id, created_by)
		VALUES ('ws_1', 'document', 'docs_priv', 'edit', 'bob', 'alice')`)
	back, err := aliceWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_priv", Visibility: priv,
	}))
	if err != nil {
		t.Fatalf("SetDocumentVisibility private: %v", err)
	}
	if back.Msg.GetState().GetVisibility() != priv || back.Msg.GetState().GetAccessLevel() != "edit" {
		t.Fatalf("unpublished state = %+v", back.Msg.GetState())
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_1' AND resource_type = 'document' AND resource_id = 'docs_priv'"); count != 0 {
		t.Fatalf("private visibility left permission rows: %d", count)
	}
	if count := scalarCount(t, "files", "id = 'file_priv' AND visibility = 'private'"); count != 1 {
		t.Fatal("paired file visibility not unmirrored")
	}
	if count := scalarCount(t, "works", "id = 'work_priv' AND visibility = 'private'"); count != 1 {
		t.Fatal("work visibility not unmirrored")
	}

	// A staged row preserved across a publish.
	insertGeneralPermission(t, "ws_1", "document", "docs_priv", "view", "alice")
	resp, err = aliceWS.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{
		Id: "docs_priv", Visibility: pub,
	}))
	if err != nil || resp.Msg.GetState().GetAccessLevel() != "view" {
		t.Fatalf("staged publish = (%+v, %v)", resp.Msg, err)
	}

	// PublishDocumentToWorkspace variants.
	publish, err := aliceWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "docs_publish_1",
	}))
	if err != nil || len(publish.Msg.GetDocumentIds()) != 1 || publish.Msg.GetDocumentIds()[0] != "docs_publish_1" {
		t.Fatalf("publish 1 = (%+v, %v)", publish.Msg, err)
	}
	if writeLoadDocument(t, "docs_publish_1").Visibility != "public" ||
		scalarCount(t, "resource_permissions", "workspace_id = 'ws_1' AND resource_type = 'document' AND resource_id = 'docs_publish_1' AND access_level = 'edit'") != 1 {
		t.Fatal("publish 1 did not publish/seeding edit")
	}
	// Preserve staged view level.
	if _, err := aliceWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "docs_publish_staged",
	})); err != nil {
		t.Fatalf("publish staged: %v", err)
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_1' AND resource_type = 'document' AND resource_id = 'docs_publish_staged' AND access_level = 'view'"); count != 1 {
		t.Fatal("publish did not preserve staged view level")
	}
	// Explicit level wins over staged.
	if _, err := aliceWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "docs_publish_explicit", AccessLevel: viewLevel,
	})); err != nil {
		t.Fatalf("publish explicit: %v", err)
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_1' AND resource_type = 'document' AND resource_id = 'docs_publish_explicit' AND access_level = 'view'"); count != 1 {
		t.Fatal("publish explicit level not applied")
	}
	// Already public publish is idempotent.
	for i := 0; i < 2; i++ {
		if _, err := aliceWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
			Id: "docs_publish_public",
		})); err != nil {
			t.Fatalf("publish already public %d: %v", i, err)
		}
	}
	if count := scalarCount(t, "resource_permissions", "workspace_id = 'ws_1' AND resource_type = 'document' AND resource_id = 'docs_publish_public'"); count != 1 {
		t.Fatalf("publish already public rows = %d", count)
	}
	// Personal publish flips visibility without a workspace permission row.
	if _, err := alicePersonal.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "docs_personal",
	})); err != nil {
		t.Fatalf("personal publish: %v", err)
	}
	if writeLoadDocument(t, "docs_personal").Visibility != "public" {
		t.Fatal("personal publish did not flip visibility")
	}
	// Publish permission failures.
	_, err = bobWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "docs_alice_private_publish",
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "Document not found")
	_, err = bobWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "docs_bob_public",
	}))
	if err != nil {
		t.Fatalf("bob publish own public: %v", err)
	}
	_, err = aliceWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "missing",
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "Document not found")
	_, err = daveWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "docs_publish_1",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = aliceWS.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{
		Id: "docs_bob_public",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to changeVisibility this resource")
}
