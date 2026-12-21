package api_test

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type opsTestServer struct {
	knowledge knowledgev1connect.KnowledgeServiceClient
	ops       knowledgev1connect.KnowledgeBaseOpsServiceClient
}

func startOpsServer(
	t *testing.T,
	handler *api.KnowledgeBaseHandler,
	actor *kernel.ActorContext,
) opsTestServer {
	t.Helper()
	mux := http.NewServeMux()
	handler.Mount(mux)
	handler.MountOps(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := &http.Client{Transport: &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}}
	t.Cleanup(httpClient.CloseIdleConnections)
	return opsTestServer{
		knowledge: knowledgev1connect.NewKnowledgeServiceClient(httpClient, server.URL),
		ops:       knowledgev1connect.NewKnowledgeBaseOpsServiceClient(httpClient, server.URL),
	}
}

func insertAgentFixture(
	t *testing.T,
	id, ownerID, workspaceID, visibility string,
	deleted bool,
	updatedAt time.Time,
) {
	t.Helper()
	var workspace any
	if workspaceID != "" {
		workspace = workspaceID
	}
	var deletedArg any
	if deleted {
		deletedArg = true
	}
	execSQL(t, `INSERT INTO agents
		(id, user_id, title, slug, avatar, description, background_color,
		 workspace_id, visibility, is_deleted, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		id, ownerID, "Agent "+id, id, "avatar-"+id, "desc-"+id, "bg-"+id,
		workspace, visibility, deletedArg, updatedAt)
}

func insertAgentSpaceFixture(
	t *testing.T,
	kbID, agentID, ownerID, workspaceID, visibility string,
) {
	t.Helper()
	var workspace any
	if workspaceID != "" {
		workspace = workspaceID
	}
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, type, user_id, workspace_id, visibility, settings)
		VALUES ($1, $2, 'agent', $3, $4, $5, $6::jsonb)`,
		kbID, "Space "+kbID, ownerID, workspace, visibility,
		`{"owner":{"id":"`+agentID+`","type":"agent"}}`)
	execSQL(t, `INSERT INTO agents_knowledge_bases
		(agent_id, knowledge_base_id, user_id, workspace_id, enabled)
		VALUES ($1, $2, $3, $4, false)`,
		agentID, kbID, ownerID, workspace)
}

func knowledgeBaseByID(t *testing.T, list []*knowledgev1.KnowledgeBase, id string) *knowledgev1.KnowledgeBase {
	t.Helper()
	for _, item := range list {
		if item.GetId() == id {
			return item
		}
	}
	t.Fatalf("knowledge base %q not found in %v", id, list)
	return nil
}

func TestKnowledgeBaseOpsPGListFlagsBrowsableAndRestrictedContent(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "dave", "vera"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "dave", "member")
	writeInsertMember(t, "ws_1", "vera", "viewer")

	handler := api.NewKnowledgeBaseHandler(testDB)
	alice := startOpsServer(t, handler, browserActor(t, "alice", "ws_1"))
	bob := startOpsServer(t, handler, browserActor(t, "bob", "ws_1"))
	dave := startOpsServer(t, handler, browserActor(t, "dave", "ws_1"))
	vera := startOpsServer(t, handler, browserActor(t, "vera", "ws_1"))
	alicePersonal := startOpsServer(t, handler, browserActor(t, "alice", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Fixtures: alice's open/restricted/private libraries and bob's open/private.
	for _, fixture := range []struct {
		id, owner, visibility string
	}{
		{"kb_open", "alice", "public"},
		{"kb_restricted", "alice", "public"},
		{"kb_private", "alice", "private"},
		{"kb_bob_open", "bob", "public"},
		{"kb_bob_private", "bob", "private"},
	} {
		execSQL(t, `INSERT INTO knowledge_bases
			(id, name, user_id, workspace_id, visibility)
			VALUES ($1, $2, $3, 'ws_1', $4)`,
			fixture.id, fixture.id, fixture.owner, fixture.visibility)
	}
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "edit", "dave", "alice")

	// List as workspace owner: restricted KB visible, flagged, manageable.
	aliceList, err := alice.knowledge.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("alice list: %v", err)
	}
	if len(aliceList.Msg.GetKnowledgeBases()) != 4 {
		t.Fatalf("alice list = %+v, want 4 rows", aliceList.Msg.GetKnowledgeBases())
	}
	restricted := knowledgeBaseByID(t, aliceList.Msg.GetKnowledgeBases(), "kb_restricted")
	if !restricted.GetMemberRestricted() || !restricted.GetPermissionManageable() {
		t.Fatalf("alice restricted flags = memberRestricted=%v permissionManageable=%v",
			restricted.GetMemberRestricted(), restricted.GetPermissionManageable())
	}
	open := knowledgeBaseByID(t, aliceList.Msg.GetKnowledgeBases(), "kb_open")
	if open.GetMemberRestricted() || !open.GetPermissionManageable() {
		t.Fatalf("alice open flags = %+v", open)
	}
	bobOpenForAlice := knowledgeBaseByID(t, aliceList.Msg.GetKnowledgeBases(), "kb_bob_open")
	if bobOpenForAlice.GetMemberRestricted() || !bobOpenForAlice.GetPermissionManageable() {
		t.Fatalf("alice bob-open flags = %+v", bobOpenForAlice)
	}

	// List as ordinary member: restricted KB hidden; flags per row.
	bobList, err := bob.knowledge.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("bob list: %v", err)
	}
	if len(bobList.Msg.GetKnowledgeBases()) != 3 {
		t.Fatalf("bob list = %+v, want 3 rows", bobList.Msg.GetKnowledgeBases())
	}
	for _, item := range bobList.Msg.GetKnowledgeBases() {
		if item.GetId() == "kb_restricted" {
			t.Fatal("restricted knowledge base leaked to ordinary member list")
		}
	}
	openForBob := knowledgeBaseByID(t, bobList.Msg.GetKnowledgeBases(), "kb_open")
	if openForBob.GetMemberRestricted() || openForBob.GetPermissionManageable() {
		t.Fatalf("bob open flags = %+v", openForBob)
	}
	bobOwn := knowledgeBaseByID(t, bobList.Msg.GetKnowledgeBases(), "kb_bob_open")
	if bobOwn.GetMemberRestricted() || !bobOwn.GetPermissionManageable() {
		t.Fatalf("bob own flags = %+v", bobOwn)
	}

	// Collaborator edit grant restores visibility; the KB stays flagged as
	// memberRestricted but is not permission-manageable for the collaborator.
	daveList, err := dave.knowledge.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("dave list: %v", err)
	}
	if len(daveList.Msg.GetKnowledgeBases()) != 3 {
		t.Fatalf("dave list = %+v, want 3 rows", daveList.Msg.GetKnowledgeBases())
	}
	restrictedForDave := knowledgeBaseByID(t, daveList.Msg.GetKnowledgeBases(), "kb_restricted")
	if !restrictedForDave.GetMemberRestricted() || restrictedForDave.GetPermissionManageable() {
		t.Fatalf("dave restricted flags = %+v", restrictedForDave)
	}

	// Viewer list: restricted hidden and nothing is manageable.
	veraList, err := vera.knowledge.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("vera list: %v", err)
	}
	if len(veraList.Msg.GetKnowledgeBases()) != 2 {
		t.Fatalf("vera list = %+v, want 2 rows", veraList.Msg.GetKnowledgeBases())
	}
	for _, item := range veraList.Msg.GetKnowledgeBases() {
		if item.GetPermissionManageable() {
			t.Fatalf("viewer received permissionManageable=true for %s", item.GetId())
		}
	}

	// Detail / browsable matrix.
	_, err = alice.knowledge.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_restricted"}))
	if err != nil {
		t.Fatalf("alice get restricted: %v", err)
	}
	_, err = dave.knowledge.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_restricted"}))
	if err != nil {
		t.Fatalf("dave get restricted: %v", err)
	}
	requireConnectMessage(
		t,
		func() error {
			_, getErr := bob.knowledge.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_restricted"}))
			return getErr
		}(),
		connect.CodePermissionDenied,
		"You do not have permission to view this resource",
	)
	requireConnectMessage(
		t,
		func() error {
			_, getErr := vera.knowledge.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_restricted"}))
			return getErr
		}(),
		connect.CodePermissionDenied,
		"You do not have permission to view this resource",
	)

	// Update: viewer fails the scoped RBAC gate; collaborator passes; ordinary
	// member fails the browse gate.
	_, err = vera.knowledge.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
		Id:    "kb_open",
		Value: &knowledgev1.UpdateKnowledgeBaseValue{Name: stringPointer("vera edit")},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = bob.knowledge.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
		Id:    "kb_restricted",
		Value: &knowledgev1.UpdateKnowledgeBaseValue{Name: stringPointer("bob edit")},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this resource")
	_, err = dave.knowledge.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
		Id:    "kb_restricted",
		Value: &knowledgev1.UpdateKnowledgeBaseValue{Name: stringPointer("dave edit")},
	}))
	if err != nil {
		t.Fatalf("dave update restricted: %v", err)
	}

	// Add/remove items guard: scope + restricted content.
	insertFileFixture(t, "file_alice_private", "alice", "ws_1", "private", false)
	insertFileFixture(t, "file_restricted", "alice", "ws_1", "public", false)
	insertFileFixture(t, "file_dave", "dave", "ws_1", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_restricted', 'file_restricted', 'alice', 'ws_1')`)

	_, err = bob.knowledge.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: "kb_open",
		Ids:             []string{"file_alice_private"},
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "One or more resources were not found or are not accessible")
	_, err = bob.knowledge.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: "kb_open",
		Ids:             []string{"file_restricted"},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only knowledge base managers can view this file")
	_, err = bob.knowledge.RemoveFilesFromKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{
		KnowledgeBaseId: "kb_open",
		Ids:             []string{"file_restricted"},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only knowledge base managers can view this file")
	_, err = bob.knowledge.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: "kb_restricted",
		Ids:             []string{"file_dave"},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this resource")
	_, err = dave.knowledge.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: "kb_restricted",
		Ids:             []string{"file_dave"},
	}))
	if err != nil {
		t.Fatalf("dave add file to restricted: %v", err)
	}
	_, err = dave.knowledge.RemoveFilesFromKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{
		KnowledgeBaseId: "kb_restricted",
		Ids:             []string{"file_dave"},
	}))
	if err != nil {
		t.Fatalf("dave remove file from restricted: %v", err)
	}
	_, err = vera.knowledge.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
		KnowledgeBaseId: "kb_open",
		Ids:             []string{"file_dave"},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")

	// SetVisibility / Publish: workspace-only, creator-only, scoped update.
	_, err = alicePersonal.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb_private",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "Knowledge base visibility only applies inside a workspace")
	_, err = alicePersonal.ops.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{Id: "kb_private"}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "Cannot publish a knowledge base outside of a workspace")

	_, err = vera.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb_open",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE,
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = bob.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb_open",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE,
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only the creator can change a knowledge base’s visibility")
	_, err = bob.ops.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{Id: "kb_open"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only the creator can publish a private knowledge base to the workspace")

	// Creator content reconciliation through the API path.
	insertFileFixture(t, "file_private_alice", "alice", "ws_1", "private", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_private', 'file_private_alice', 'alice', 'ws_1')`)
	insertDocumentFixture(t, "docs_private_alice", "alice", "ws_1", "private", "", nil)
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_private' WHERE id = 'docs_private_alice'`)
	_, err = alice.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb_private",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("alice set visibility: %v", err)
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_private' AND visibility = 'public'`); got != 1 {
		t.Fatal("knowledge base visibility not updated")
	}
	if got := writeCount(t, `SELECT count(*) FROM files WHERE id = 'file_private_alice' AND visibility = 'public'`); got != 1 {
		t.Fatal("linked file visibility not synced")
	}
	if got := writeCount(t, `SELECT count(*) FROM documents WHERE id = 'docs_private_alice' AND visibility = 'public'`); got != 1 {
		t.Fatal("linked document visibility not synced")
	}
	_, err = alice.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb_private",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("alice set visibility private: %v", err)
	}
	_, err = alice.ops.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{Id: "kb_private"}))
	if err != nil {
		t.Fatalf("alice publish: %v", err)
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_private' AND visibility = 'public'`); got != 1 {
		t.Fatal("publish did not set public visibility")
	}
}

func TestKnowledgeBaseOpsPGTransferCopyReorderTreeAndAgentSpaces(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "vera", "carol", "owen", "zoe"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertWorkspace(t, "ws_3", "owen")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "vera", "viewer")
	writeInsertMember(t, "ws_2", "carol", "owner")
	writeInsertMember(t, "ws_2", "alice", "member")
	writeInsertMember(t, "ws_3", "owen", "owner")
	writeInsertMember(t, "ws_3", "zoe", "viewer")

	handler := api.NewKnowledgeBaseHandler(testDB)
	alice := startOpsServer(t, handler, browserActor(t, "alice", "ws_1"))
	bob := startOpsServer(t, handler, browserActor(t, "bob", "ws_1"))
	vera := startOpsServer(t, handler, browserActor(t, "vera", "ws_1"))
	carol := startOpsServer(t, handler, browserActor(t, "carol", "ws_2"))
	alicePersonal := startOpsServer(t, handler, browserActor(t, "alice", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// ---- Transfer ----
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_transfer', 'Transfer Me', 'alice', 'ws_1', 'private')`)
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_transfer_public', 'Transfer Public', 'alice', 'ws_1', 'public')`)
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_ws2_collision', 'Transfer Me', 'carol', 'ws_2', 'public')`)
	insertFileFixture(t, "file_transfer", "alice", "ws_1", "private", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_transfer', 'file_transfer', 'alice', 'ws_1')`)
	insertDocumentFixture(t, "docs_transfer", "alice", "ws_1", "private", "file_transfer", nil)
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_transfer' WHERE id = 'docs_transfer'`)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_transfer", "edit", "", "alice")
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_transfer", "edit", "bob", "alice")

	_, err := alice.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_transfer",
		TargetWorkspaceId: stringPointer("ws_1"),
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "Cannot transfer to the same workspace")
	_, err = alicePersonal.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id: "kb_transfer",
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "Cannot transfer to the same workspace")
	_, err = vera.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_transfer",
		TargetWorkspaceId: stringPointer("ws_2"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = bob.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_transfer_public",
		TargetWorkspaceId: stringPointer("ws_2"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only the creator or a workspace owner can modify this knowledge base")
	_, err = carol.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_transfer",
		TargetWorkspaceId: stringPointer("ws_3"),
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "knowledge base not found")

	transferResp, err := alice.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_transfer",
		TargetWorkspaceId: stringPointer("ws_2"),
		TargetVisibility:  visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC),
	}))
	if err != nil {
		t.Fatalf("TransferKnowledgeBase: %v", err)
	}
	if transferResp.Msg.GetId() != "kb_transfer" {
		t.Fatalf("transferred id = %q", transferResp.Msg.GetId())
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = 'kb_transfer' AND user_id = 'alice' AND workspace_id = 'ws_2'
			AND name = 'Transfer Me (1)' AND visibility = 'public'`); got != 1 {
		t.Fatal("transferred knowledge base row mismatch")
	}
	if got := writeCount(t, `SELECT count(*) FROM files
		WHERE id = 'file_transfer' AND user_id = 'alice' AND workspace_id = 'ws_2' AND visibility = 'public'`); got != 1 {
		t.Fatal("transferred file mismatch")
	}
	if got := writeCount(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_transfer' AND user_id = 'alice' AND workspace_id = 'ws_2' AND visibility = 'public'`); got != 1 {
		t.Fatal("transferred document mismatch")
	}
	if got := writeCount(t, `SELECT count(*) FROM resource_permissions
		WHERE workspace_id = 'ws_1' AND resource_type = 'knowledgeBase' AND resource_id = 'kb_transfer'`); got != 0 {
		t.Fatal("source workspace permission rows were not removed")
	}
	if got := writeCount(t, `SELECT count(*) FROM resource_permissions
		WHERE workspace_id = 'ws_2' AND resource_type = 'knowledgeBase' AND resource_id = 'kb_transfer'
			AND user_id IS NULL AND access_level = 'edit'`); got != 1 {
		t.Fatal("destination general access row was not created")
	}

	// Non-owner member cannot transfer a library containing teammates' rows.
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_bob_foreign', 'Bob Foreign', 'bob', 'ws_1', 'public')`)
	insertFileFixture(t, "file_alice_for_bob", "alice", "ws_1", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_bob_foreign', 'file_alice_for_bob', 'alice', 'ws_1')`)
	_, err = bob.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_bob_foreign",
		TargetWorkspaceId: stringPointer("ws_2"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only workspace owners can transfer a knowledge base containing others' files")

	// Destination workspace write access is required.
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_no_access_target', 'No Access Target', 'alice', 'ws_1', 'public')`)
	_, err = alice.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_no_access_target",
		TargetWorkspaceId: stringPointer("ws_3"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "No write access to target workspace")

	// Dedicated libraries cannot be transferred.
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, type, user_id, workspace_id, visibility)
		VALUES ('kb_dedicated', 'Dedicated', 'agent', 'alice', 'ws_1', 'public')`)
	_, err = alice.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_dedicated",
		TargetWorkspaceId: stringPointer("ws_2"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "This knowledge base belongs to an agent or project")

	// ---- Copy ----
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_copy_src', 'Copy Source', 'alice', 'ws_1', 'public')`)
	insertFileFixture(t, "file_copy_src", "alice", "ws_1", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_copy_src', 'file_copy_src', 'alice', 'ws_1')`)
	insertDocumentFixture(t, "docs_copy_src", "alice", "ws_1", "public", "file_copy_src", nil)

	copyResp, err := alice.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id: "kb_copy_src",
	}))
	if err != nil {
		t.Fatalf("CopyKnowledgeBaseToWorkspace personal: %v", err)
	}
	copiedID := copyResp.Msg.GetId()
	if copiedID == "" || copiedID == "kb_copy_src" {
		t.Fatalf("copied id = %q", copiedID)
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = $1 AND user_id = 'alice' AND workspace_id IS NULL`, copiedID); got != 1 {
		t.Fatal("personal copy row mismatch")
	}
	if got := writeCount(t, `SELECT count(*) FROM documents d
		JOIN knowledge_base_files kbf ON kbf.file_id = d.file_id
		WHERE kbf.knowledge_base_id = $1 AND d.metadata ->> 'duplicatedFrom' = 'docs_copy_src'`, copiedID); got != 1 {
		t.Fatal("copied document missing")
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_base_files WHERE knowledge_base_id = $1`, copiedID); got != 1 {
		t.Fatal("copied file link missing")
	}
	copyWorkspaceResp, err := alice.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb_copy_src",
		TargetWorkspaceId: stringPointer("ws_2"),
		TargetVisibility:  visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("CopyKnowledgeBaseToWorkspace workspace: %v", err)
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = $1 AND workspace_id = 'ws_2' AND visibility = 'private'`, copyWorkspaceResp.Msg.GetId()); got != 1 {
		t.Fatal("workspace copy row mismatch")
	}
	_, err = bob.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id: "kb_copy_src",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only the creator or a workspace owner can modify this knowledge base")
	_, err = alice.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb_copy_src",
		TargetWorkspaceId: stringPointer("ws_3"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "No write access to target workspace")
	_, err = vera.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id: "kb_copy_src",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = carol.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id: "kb_copy_src",
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "knowledge base not found")

	// ---- Reorder ----
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_order', 'Order', 'alice', 'ws_1', 'public')`)
	insertFileFixture(t, "file_order_a", "alice", "ws_1", "public", false)
	insertFileFixture(t, "file_order_b", "alice", "ws_1", "public", false)
	execSQL(t, `UPDATE files SET name = 'File A' WHERE id = 'file_order_a'`)
	execSQL(t, `UPDATE files SET name = 'File B' WHERE id = 'file_order_b'`)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_order', 'file_order_a', 'alice', 'ws_1'), ('kb_order', 'file_order_b', 'alice', 'ws_1')`)
	insertDocumentFixture(t, "docs_order_note", "alice", "ws_1", "public", "", nil)
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_order', title = 'Doc 1', source_type = 'api'
		WHERE id = 'docs_order_note'`)
	insertDocumentFixture(t, "docs_order_folder", "alice", "ws_1", "public", "", nil)
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_order', file_type = 'custom/folder',
		title = 'Folder A', source_type = 'api' WHERE id = 'docs_order_folder'`)

	reorderResp, err := alice.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		DragIds:         []string{"file_order_b"},
		TargetId:        "docs_order_note",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
	}))
	if err != nil {
		t.Fatalf("ReorderKnowledgeItems: %v", err)
	}
	if !reorderResp.Msg.GetSuccess() {
		t.Fatal("ReorderKnowledgeItems success = false")
	}
	if got := writeCount(t, `SELECT (metadata ->> 'sortOrder')::int FROM documents WHERE id = 'docs_order_folder'`); got != 1000 {
		t.Fatalf("docs_order_folder sortOrder = %d, want 1000", got)
	}
	if got := writeCount(t, `SELECT (metadata ->> 'sortOrder')::int FROM files WHERE id = 'file_order_b'`); got != 2000 {
		t.Fatalf("file_order_b sortOrder = %d, want 2000", got)
	}
	if got := writeCount(t, `SELECT (metadata ->> 'sortOrder')::int FROM documents WHERE id = 'docs_order_note'`); got != 3000 {
		t.Fatalf("docs_order_note sortOrder = %d, want 3000", got)
	}

	_, err = alice.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		DragIds:         []string{"file_order_b"},
		TargetId:        "docs_order_note",
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "position must be before or after")
	_, err = alice.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		TargetId:        "docs_order_note",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "dragIds must contain between 1 and 10000 entries")
	_, err = alice.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		DragIds:         []string{"file_order_b"},
		TargetId:        "docs_order_note",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
		SortType:        sortDirectionPointer(knowledgev1.SortDirection_SORT_DIRECTION_UNSPECIFIED),
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "sortType must be asc or desc")
	_, err = alice.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		DragIds:         []string{"file_order_b"},
		TargetId:        "docs_order_note",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
		Sorter:          sorterPointer(knowledgev1.KnowledgeItemSorter_KNOWLEDGE_ITEM_SORTER_UNSPECIFIED),
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "sorter is invalid")
	_, err = alice.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		DragIds:         []string{"file_order_b"},
		TargetId:        "missing-item",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "One or more resources were not found or are not accessible")
	_, err = vera.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		DragIds:         []string{"file_order_b"},
		TargetId:        "docs_order_note",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = carol.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		DragIds:         []string{"file_order_b"},
		TargetId:        "docs_order_note",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "knowledge base not found")

	// Restricted KB content cannot be reordered by an ordinary member.
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_order_restricted', 'Order Restricted', 'alice', 'ws_1', 'public')`)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_order_restricted", "use", "", "alice")
	insertFileFixture(t, "file_order_restricted", "alice", "ws_1", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_order_restricted', 'file_order_restricted', 'alice', 'ws_1')`)
	_, err = bob.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb_order",
		DragIds:         []string{"file_order_restricted"},
		TargetId:        "docs_order_note",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only knowledge base managers can view this file")

	// ---- Tree health / repair ----
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_tree', 'Tree', 'alice', 'ws_1', 'public')`)
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ('kb_tree_other', 'Tree Other', 'alice', 'ws_1', 'public')`)
	insertDocumentFixture(t, "docs_tree_root", "alice", "ws_1", "public", "", nil)
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_tree', title = 'Root' WHERE id = 'docs_tree_root'`)
	insertDocumentFixture(t, "docs_tree_foreign", "alice", "ws_1", "public", "", nil)
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_tree_other', title = 'Foreign' WHERE id = 'docs_tree_foreign'`)
	insertDocumentFixture(t, "docs_tree_orphan", "alice", "ws_1", "public", "", nil)
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_tree', title = 'Orphan', parent_id = 'docs_tree_foreign' WHERE id = 'docs_tree_orphan'`)
	insertDocumentFixture(t, "docs_tree_cycle", "alice", "ws_1", "public", "", nil)
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_tree', title = 'Cycle', parent_id = 'docs_tree_cycle' WHERE id = 'docs_tree_cycle'`)

	healthResp, err := alice.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
		KnowledgeBaseId: "kb_tree",
	}))
	if err != nil {
		t.Fatalf("GetKnowledgeTreeHealth: %v", err)
	}
	if healthResp.Msg.GetUnreachable() != 2 ||
		len(healthResp.Msg.GetCycle()) != 1 || healthResp.Msg.GetCycle()[0].GetId() != "docs_tree_cycle" ||
		len(healthResp.Msg.GetOrphan()) != 1 || healthResp.Msg.GetOrphan()[0].GetId() != "docs_tree_orphan" {
		t.Fatalf("tree health = %+v", healthResp.Msg)
	}
	repairResp, err := alice.ops.RepairKnowledgeTree(ctx, connect.NewRequest(&knowledgev1.RepairKnowledgeTreeRequest{
		KnowledgeBaseId: "kb_tree",
	}))
	if err != nil {
		t.Fatalf("RepairKnowledgeTree: %v", err)
	}
	if repairResp.Msg.GetRepaired() != 2 {
		t.Fatalf("repaired = %d, want 2", repairResp.Msg.GetRepaired())
	}
	healthResp, err = alice.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
		KnowledgeBaseId: "kb_tree",
	}))
	if err != nil {
		t.Fatalf("GetKnowledgeTreeHealth after repair: %v", err)
	}
	if healthResp.Msg.GetUnreachable() != 0 || len(healthResp.Msg.GetCycle()) != 0 || len(healthResp.Msg.GetOrphan()) != 0 {
		t.Fatalf("tree health after repair = %+v", healthResp.Msg)
	}

	_, err = bob.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
		KnowledgeBaseId: "kb_order_restricted",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this resource")
	_, err = bob.ops.RepairKnowledgeTree(ctx, connect.NewRequest(&knowledgev1.RepairKnowledgeTreeRequest{
		KnowledgeBaseId: "kb_order_restricted",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this resource")
	_, err = vera.ops.RepairKnowledgeTree(ctx, connect.NewRequest(&knowledgev1.RepairKnowledgeTreeRequest{
		KnowledgeBaseId: "kb_tree",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = carol.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
		KnowledgeBaseId: "kb_tree",
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "knowledge base not found")

	// ---- Agent spaces ----
	older := time.Now().UTC().Add(-2 * time.Hour)
	newer := time.Now().UTC().Add(-1 * time.Hour)
	insertAgentFixture(t, "agt_public", "alice", "ws_1", "public", false, older)
	insertAgentFixture(t, "agt_private", "alice", "ws_1", "private", false, newer)
	insertAgentFixture(t, "agt_bob", "bob", "ws_1", "public", false, newer)
	insertAgentFixture(t, "agt_trashed", "alice", "ws_1", "public", true, newer)
	insertAgentSpaceFixture(t, "kb_space_public", "agt_public", "alice", "ws_1", "public")
	insertAgentSpaceFixture(t, "kb_space_private", "agt_private", "alice", "ws_1", "private")
	insertAgentSpaceFixture(t, "kb_space_bob", "agt_bob", "bob", "ws_1", "public")
	insertAgentSpaceFixture(t, "kb_space_trashed", "agt_trashed", "alice", "ws_1", "public")

	aliceSpaces, err := alice.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("alice GetAgentSpaces: %v", err)
	}
	aliceSpaceIDs := map[string]bool{}
	for _, space := range aliceSpaces.Msg.GetSpaces() {
		aliceSpaceIDs[space.GetId()] = true
	}
	if len(aliceSpaceIDs) != 3 || !aliceSpaceIDs["kb_space_public"] ||
		!aliceSpaceIDs["kb_space_private"] || !aliceSpaceIDs["kb_space_bob"] {
		t.Fatalf("alice spaces = %v", aliceSpaceIDs)
	}

	bobSpaces, err := bob.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("bob GetAgentSpaces: %v", err)
	}
	bobSpaceIDs := map[string]bool{}
	for _, space := range bobSpaces.Msg.GetSpaces() {
		bobSpaceIDs[space.GetId()] = true
	}
	if len(bobSpaceIDs) != 2 || !bobSpaceIDs["kb_space_public"] || !bobSpaceIDs["kb_space_bob"] {
		t.Fatalf("bob spaces = %v", bobSpaceIDs)
	}

	// Restricting a space hides it from ordinary members but not managers.
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_space_public", "use", "", "alice")
	bobSpaces, err = bob.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("bob GetAgentSpaces restricted: %v", err)
	}
	if len(bobSpaces.Msg.GetSpaces()) != 1 || bobSpaces.Msg.GetSpaces()[0].GetId() != "kb_space_bob" {
		t.Fatalf("bob spaces after restriction = %+v", bobSpaces.Msg.GetSpaces())
	}
	aliceSpaces, err = alice.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("alice GetAgentSpaces restricted: %v", err)
	}
	if len(aliceSpaces.Msg.GetSpaces()) != 3 {
		t.Fatalf("alice spaces after restriction = %+v", aliceSpaces.Msg.GetSpaces())
	}
	carolSpaces, err := carol.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("carol GetAgentSpaces: %v", err)
	}
	if len(carolSpaces.Msg.GetSpaces()) != 0 {
		t.Fatalf("carol spaces = %+v, want empty", carolSpaces.Msg.GetSpaces())
	}
}

func TestKnowledgeBaseOpsPGDeleteAllSkipsRestricted(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	execSQL(t, `INSERT INTO knowledge_bases (id, name, user_id, workspace_id, visibility)
		VALUES ('kb_open', 'Open', 'alice', 'ws_1', 'public')`)
	execSQL(t, `INSERT INTO knowledge_bases (id, name, user_id, workspace_id, visibility)
		VALUES ('kb_restricted', 'Restricted', 'alice', 'ws_1', 'public')`)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")

	handler := api.NewKnowledgeBaseHandler(testDB)
	bob := startOpsServer(t, handler, browserActor(t, "bob", "ws_1"))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	resp, err := bob.knowledge.DeleteAllKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.DeleteAllKnowledgeBasesRequest{}))
	if err != nil {
		t.Fatalf("DeleteAllKnowledgeBases: %v", err)
	}
	if resp.Msg.GetDeleted() != 1 {
		t.Fatalf("deleted = %d, want 1", resp.Msg.GetDeleted())
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_restricted'`); got != 1 {
		t.Fatal("restricted knowledge base was deleted by DeleteAllKnowledgeBases")
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_open'`); got != 0 {
		t.Fatal("open knowledge base was not deleted")
	}
}

func sortDirectionPointer(value knowledgev1.SortDirection) *knowledgev1.SortDirection {
	return &value
}

func sorterPointer(value knowledgev1.KnowledgeItemSorter) *knowledgev1.KnowledgeItemSorter {
	return &value
}
