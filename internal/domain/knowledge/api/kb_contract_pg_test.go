package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

type pgRecordingQuotaChecker struct {
	calls []app.FileTransferStorageCheckParams
	err   error
}

func (c *pgRecordingQuotaChecker) CheckFileTransferStorage(
	_ context.Context,
	params app.FileTransferStorageCheckParams,
) error {
	c.calls = append(c.calls, params)
	return c.err
}

type pgRecordingResourceEventPublisher struct {
	events []app.ResourceEvent
}

func (p *pgRecordingResourceEventPublisher) PublishResourceEvent(
	_ context.Context,
	event app.ResourceEvent,
) error {
	p.events = append(p.events, event)
	return nil
}

func requireEventData(t *testing.T, event app.ResourceEvent, key, want string) {
	t.Helper()
	got, ok := event.Data[key].(string)
	if !ok || got != want {
		t.Fatalf("event data %q = %#v, want %q (event %+v)", key, event.Data[key], want, event)
	}
}

func TestKnowledgeBaseContractPGTreeHealthErrorSemantics(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")

	insertKnowledgeBaseFixture(t, "kb_alice_personal", "alice", "", "public", "", false)
	insertKnowledgeBaseFixture(t, "kb_bob_personal", "bob", "", "public", "", false)
	insertDocumentFixture(t, "docs_bob_cycle", "bob", "", "public", "", stringPointer("kb_bob_personal"))
	execSQL(t, `UPDATE documents SET parent_id = id WHERE id = 'docs_bob_cycle'`)

	insertKnowledgeBaseFixture(t, "kb_alice_public", "alice", "ws_1", "public", "", false)
	insertDocumentFixture(t, "docs_pub_cycle", "alice", "ws_1", "public", "", stringPointer("kb_alice_public"))
	execSQL(t, `UPDATE documents SET parent_id = id WHERE id = 'docs_pub_cycle'`)
	insertKnowledgeBaseFixture(t, "kb_alice_private", "alice", "ws_1", "private", "", false)
	insertKnowledgeBaseFixture(t, "kb_alice_restricted", "alice", "ws_1", "public", "", false)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_alice_restricted", "use", "", "alice")
	insertKnowledgeBaseFixture(t, "kb_soft_deleted", "alice", "ws_1", "public", "", true)
	insertKnowledgeBaseFixture(t, "kb_other_ws", "carol", "ws_2", "public", "", false)

	handler := api.NewKnowledgeBaseHandler(testDB)
	alicePersonal := startOpsServer(t, handler, browserActor(t, "alice", ""))
	bobWS1 := startOpsServer(t, handler, browserActor(t, "bob", "ws_1"))
	carolWS2 := startOpsServer(t, handler, browserActor(t, "carol", "ws_2"))
	daveWS1 := startOpsServer(t, handler, browserActor(t, "dave", "ws_1"))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Personal mode passes through browsability (baseline) and inspects the
	// caller's scoped documents: missing or other users' libraries are empty
	// trees, never NotFound.
	for _, id := range []string{"kb_missing_personal", "kb_bob_personal"} {
		resp, err := alicePersonal.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
			KnowledgeBaseId: id,
		}))
		if err != nil {
			t.Fatalf("personal GetKnowledgeTreeHealth(%s): %v", id, err)
		}
		if resp.Msg.GetUnreachable() != 0 || len(resp.Msg.GetCycle()) != 0 || len(resp.Msg.GetOrphan()) != 0 {
			t.Fatalf("personal health(%s) = %+v, want empty tree", id, resp.Msg)
		}
	}

	// Workspace mode: missing, soft-deleted, and cross-workspace libraries
	// report NotFound "Resource not found" (baseline assertCanPerformResourceAction).
	for _, tc := range []struct {
		name    string
		server  opsTestServer
		kbaseID string
	}{
		{name: "missing", server: bobWS1, kbaseID: "kb_missing_ws"},
		{name: "soft deleted", server: bobWS1, kbaseID: "kb_soft_deleted"},
		{name: "cross workspace", server: carolWS2, kbaseID: "kb_alice_public"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.server.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
				KnowledgeBaseId: tc.kbaseID,
			}))
			requireConnectMessage(t, err, connect.CodeNotFound, "Resource not found")
		})
	}

	// Same workspace others' private, restricted, or non-member -> Forbidden
	// (baseline evaluator), never NotFound.
	for _, tc := range []struct {
		name    string
		server  opsTestServer
		kbaseID string
	}{
		{name: "other member private", server: bobWS1, kbaseID: "kb_alice_private"},
		{name: "restricted", server: bobWS1, kbaseID: "kb_alice_restricted"},
		{name: "non-member public", server: daveWS1, kbaseID: "kb_alice_public"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.server.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
				KnowledgeBaseId: tc.kbaseID,
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this resource")
		})
	}

	// A public library is browsable by an ordinary active member, and the tree
	// health projection still reports the cycle.
	bobHealth, err := bobWS1.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
		KnowledgeBaseId: "kb_alice_public",
	}))
	if err != nil {
		t.Fatalf("bob public GetKnowledgeTreeHealth: %v", err)
	}
	if bobHealth.Msg.GetUnreachable() != 1 || len(bobHealth.Msg.GetCycle()) != 1 ||
		bobHealth.Msg.GetCycle()[0].GetId() != "docs_pub_cycle" {
		t.Fatalf("bob public tree health = %+v", bobHealth.Msg)
	}
}

func TestKnowledgeBaseContractPGCopySoftDeletedDocumentsBaselineParity(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_2", "alice", "owner")

	insertKnowledgeBaseFixture(t, "kb_copy", "alice", "ws_1", "public", "", false)
	insertFileFixture(t, "file_copy", "alice", "ws_1", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_copy', 'file_copy', 'alice', 'ws_1')`)
	insertDocumentFixture(t, "docs_copy_live", "alice", "ws_1", "public", "", stringPointer("kb_copy"))
	insertDocumentFixture(t, "docs_copy_deleted", "alice", "ws_1", "public", "", stringPointer("kb_copy"))
	execSQL(t, `UPDATE documents SET is_deleted = TRUE, deleted_at = now() WHERE id = 'docs_copy_deleted'`)
	insertDocumentFixture(t, "docs_copy_file_deleted", "alice", "ws_1", "public", "file_copy", nil)
	execSQL(t, `UPDATE documents SET is_deleted = TRUE, deleted_at = now() WHERE id = 'docs_copy_file_deleted'`)

	handler := api.NewKnowledgeBaseHandler(testDB)
	alice := startOpsServer(t, handler, browserActor(t, "alice", "ws_1"))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	resp, err := alice.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb_copy",
		TargetWorkspaceId: stringPointer("ws_2"),
		TargetVisibility:  visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC),
	}))
	if err != nil {
		t.Fatalf("CopyKnowledgeBaseToWorkspace: %v", err)
	}
	copiedID := resp.Msg.GetId()
	if copiedID == "" || copiedID == "kb_copy" {
		t.Fatalf("copied id = %q", copiedID)
	}
	if got := writeCount(t, `SELECT count(*) FROM documents
		WHERE metadata ->> 'duplicatedFrom' IN ('docs_copy_live', 'docs_copy_deleted', 'docs_copy_file_deleted')
			AND is_deleted IS NOT TRUE`); got != 3 {
		t.Fatalf("copied documents = %d, want 3 live copies including soft-deleted sources", got)
	}
	if got := writeCount(t, `SELECT count(*) FROM documents
		WHERE metadata ->> 'duplicatedFrom' = 'docs_copy_deleted' AND is_deleted IS NOT TRUE`); got != 1 {
		t.Fatal("soft-deleted source document was not copied as a live row")
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_base_files WHERE knowledge_base_id = $1`, copiedID); got != 1 {
		t.Fatalf("copied knowledge_base_files = %d, want 1", got)
	}
	if got := writeCount(t, `SELECT count(*) FROM files
		WHERE metadata ->> 'duplicatedFrom' = 'file_copy'`); got != 1 {
		t.Fatalf("copied files = %d, want 1", got)
	}
	if got := writeCount(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_copy_deleted' AND is_deleted IS TRUE`); got != 1 {
		t.Fatal("source soft-deleted document was mutated")
	}
}

func TestKnowledgeBaseContractPGTargetWorkspaceNotFound(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	insertKnowledgeBaseFixture(t, "kb_target", "alice", "ws_1", "public", "", false)
	insertFileFixture(t, "file_target", "alice", "ws_1", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_target', 'file_target', 'alice', 'ws_1')`)

	handler := api.NewKnowledgeBaseHandler(testDB)
	alice := startOpsServer(t, handler, browserActor(t, "alice", "ws_1"))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	_, err := alice.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_target",
		TargetWorkspaceId: stringPointer("ws_missing"),
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "target workspace not found")
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = 'kb_target' AND workspace_id = 'ws_1' AND user_id = 'alice'`); got != 1 {
		t.Fatal("rejected transfer changed the knowledge base row")
	}
	if got := writeCount(t, `SELECT count(*) FROM files
		WHERE id = 'file_target' AND workspace_id = 'ws_1'`); got != 1 {
		t.Fatal("rejected transfer changed the linked file")
	}

	_, err = alice.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb_target",
		TargetWorkspaceId: stringPointer("ws_missing"),
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "target workspace not found")
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases`); got != 1 {
		t.Fatalf("rejected copy created knowledge bases: %d", got)
	}
	if got := writeCount(t, `SELECT count(*) FROM files`); got != 1 {
		t.Fatalf("rejected copy created files: %d", got)
	}
}

func TestKnowledgeBaseContractPGStorageQuotaPort(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_2", "alice", "owner")

	insertKnowledgeBaseFixture(t, "kb_quota", "alice", "ws_1", "public", "", false)
	// insertFileFixture seeds files.size = 1024.
	insertFileFixture(t, "file_quota", "alice", "ws_1", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_quota', 'file_quota', 'alice', 'ws_1')`)

	checker := &pgRecordingQuotaChecker{err: app.ErrStorageQuotaExceeded}
	handler := api.NewKnowledgeBaseHandler(testDB, api.WithKnowledgeBaseStorageQuota(checker))
	alice := startOpsServer(t, handler, browserActor(t, "alice", "ws_1"))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	_, err := alice.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_quota",
		TargetWorkspaceId: stringPointer("ws_2"),
		TargetVisibility:  visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC),
	}))
	requireConnectMessage(t, err, connect.CodeResourceExhausted, "storage quota exceeded")
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = 'kb_quota' AND workspace_id = 'ws_1'`); got != 1 {
		t.Fatal("quota-rejected transfer moved the knowledge base")
	}
	if got := writeCount(t, `SELECT count(*) FROM resource_permissions
		WHERE workspace_id = 'ws_2' AND resource_id = 'kb_quota'`); got != 0 {
		t.Fatal("quota-rejected transfer wrote destination permissions")
	}

	_, err = alice.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb_quota",
		TargetWorkspaceId: stringPointer("ws_2"),
	}))
	requireConnectMessage(t, err, connect.CodeResourceExhausted, "storage quota exceeded")
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases`); got != 1 {
		t.Fatalf("quota-rejected copy created knowledge bases: %d", got)
	}
	if len(checker.calls) != 2 {
		t.Fatalf("quota calls = %d, want 2", len(checker.calls))
	}
	for i, call := range checker.calls {
		if call.AdditionalSize != 1024 || call.TargetUserID != "alice" ||
			call.TargetWorkspaceID == nil || *call.TargetWorkspaceID != "ws_2" {
			t.Fatalf("quota call %d params = %+v", i, call)
		}
	}

	// Once the quota port accepts, both writes proceed and still pass the
	// measured usage/target parameters.
	checker.err = nil
	copyResp, err := alice.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb_quota",
		TargetWorkspaceId: stringPointer("ws_2"),
		TargetVisibility:  visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("allowed copy: %v", err)
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = $1 AND workspace_id = 'ws_2' AND visibility = 'private'`, copyResp.Msg.GetId()); got != 1 {
		t.Fatal("allowed copy did not create the copied library")
	}
	if _, err := alice.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_quota",
		TargetWorkspaceId: stringPointer("ws_2"),
	})); err != nil {
		t.Fatalf("allowed transfer: %v", err)
	}
	if len(checker.calls) != 4 {
		t.Fatalf("quota calls after allowed writes = %d, want 4", len(checker.calls))
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = 'kb_quota' AND workspace_id = 'ws_2'`); got != 1 {
		t.Fatal("allowed transfer did not move the knowledge base")
	}
}

func TestKnowledgeBaseContractPGAgentSpacesFeatureFlag(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "dave")
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	insertAgentFixture(t, "agt_flag", "alice", "ws_1", "public", false, time.Now().UTC())
	insertAgentSpaceFixture(t, "kb_space_flag", "agt_flag", "alice", "ws_1", "public")

	handlerEnabled := api.NewKnowledgeBaseHandler(testDB)
	bobEnabled := startOpsServer(t, handlerEnabled, browserActor(t, "bob", "ws_1"))
	daveEnabled := startOpsServer(t, handlerEnabled, browserActor(t, "dave", "ws_1"))
	handlerDisabled := api.NewKnowledgeBaseHandler(testDB, api.WithKnowledgeBaseAgentSpacesEnabled(false))
	aliceDisabled := startOpsServer(t, handlerDisabled, browserActor(t, "alice", "ws_1"))
	bobDisabled := startOpsServer(t, handlerDisabled, browserActor(t, "bob", "ws_1"))
	daveDisabled := startOpsServer(t, handlerDisabled, browserActor(t, "dave", "ws_1"))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	enabled, err := bobEnabled.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("enabled GetAgentSpaces: %v", err)
	}
	if len(enabled.Msg.GetSpaces()) != 1 || enabled.Msg.GetSpaces()[0].GetId() != "kb_space_flag" {
		t.Fatalf("enabled spaces = %+v", enabled.Msg.GetSpaces())
	}
	_, err = daveEnabled.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this resource")

	for name, server := range map[string]opsTestServer{
		"owner": aliceDisabled, "member": bobDisabled, "non-member": daveDisabled,
	} {
		resp, err := server.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
		if err != nil {
			t.Fatalf("disabled GetAgentSpaces(%s): %v", name, err)
		}
		if len(resp.Msg.GetSpaces()) != 0 {
			t.Fatalf("disabled GetAgentSpaces(%s) = %+v, want empty", name, resp.Msg.GetSpaces())
		}
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_space_flag'`); got != 1 {
		t.Fatal("disabled GetAgentSpaces mutated the underlying space rows")
	}
}

func TestKnowledgeBaseContractPGVisibilityEventHook(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_2", "alice", "owner")
	insertKnowledgeBaseFixture(t, "kb_event", "alice", "ws_1", "private", "", false)

	publisher := &pgRecordingResourceEventPublisher{}
	handler := api.NewKnowledgeBaseHandler(testDB, api.WithKnowledgeBaseResourceEventPublisher(publisher))
	aliceWS1 := startOpsServer(t, handler, browserActor(t, "alice", "ws_1"))
	aliceWS2 := startOpsServer(t, handler, browserActor(t, "alice", "ws_2"))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if _, err := aliceWS1.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb_event",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
	})); err != nil {
		t.Fatalf("SetKnowledgeBaseVisibility: %v", err)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("events after set visibility = %d, want 1", len(publisher.events))
	}
	event := publisher.events[0]
	if event.ActorID != "alice" || event.ResourceType != "knowledgeBase" ||
		event.ResourceID != "kb_event" || event.Type != "knowledgeBase.visibilityChanged" {
		t.Fatalf("set visibility event = %+v", event)
	}
	requireEventData(t, event, "action", "setVisibility")
	requireEventData(t, event, "previousVisibility", "private")
	requireEventData(t, event, "visibility", "public")

	if _, err := aliceWS1.ops.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{
		Id: "kb_event",
	})); err != nil {
		t.Fatalf("PublishKnowledgeBaseToWorkspace: %v", err)
	}
	if len(publisher.events) != 2 {
		t.Fatalf("events after publish = %d, want 2", len(publisher.events))
	}
	publishEvent := publisher.events[1]
	requireEventData(t, publishEvent, "action", "publishToWorkspace")
	requireEventData(t, publishEvent, "previousVisibility", "public")
	requireEventData(t, publishEvent, "visibility", "public")

	if _, err := aliceWS1.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb_event",
		TargetWorkspaceId: stringPointer("ws_2"),
		TargetVisibility:  visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	})); err != nil {
		t.Fatalf("TransferKnowledgeBase: %v", err)
	}
	if len(publisher.events) != 3 {
		t.Fatalf("events after transfer = %d, want 3", len(publisher.events))
	}
	transferEvent := publisher.events[2]
	requireEventData(t, transferEvent, "action", "transfer")
	requireEventData(t, transferEvent, "previousVisibility", "public")
	requireEventData(t, transferEvent, "visibility", "private")
	requireEventData(t, transferEvent, "targetWorkspaceId", "ws_2")

	copyResp, err := aliceWS2.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb_event",
		TargetWorkspaceId: stringPointer("ws_1"),
		TargetVisibility:  visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC),
	}))
	if err != nil {
		t.Fatalf("CopyKnowledgeBaseToWorkspace: %v", err)
	}
	if len(publisher.events) != 4 {
		t.Fatalf("events after copy = %d, want 4", len(publisher.events))
	}
	copyEvent := publisher.events[3]
	if copyEvent.ResourceID != copyResp.Msg.GetId() {
		t.Fatalf("copy event resource id = %q, want %q", copyEvent.ResourceID, copyResp.Msg.GetId())
	}
	requireEventData(t, copyEvent, "action", "copy")
	requireEventData(t, copyEvent, "previousVisibility", "private")
	requireEventData(t, copyEvent, "visibility", "public")
	requireEventData(t, copyEvent, "targetWorkspaceId", "ws_1")
}
