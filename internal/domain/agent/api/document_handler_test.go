package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func int32Ptr(value int32) *int32 { return &value }

func TestAgentDocumentHandlerPersonalLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_api_doc_a", "alice", nil, "public", "alice-doc", false)
	insertRawAgent(t, "agt_api_doc_b", "bob", nil, "public", "bob-doc", false)

	clock := time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startResourceServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startResourceServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	created, err := alice.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId:      "agt_api_doc_a",
		Filename:     "guide.md",
		Content:      "hello\nworld",
		Title:        strPtr("Guide"),
		TemplateId:   strPtr("custom"),
		AccessShared: int32Ptr(10),
		PolicyLoad:   strPtr("always"),
		Metadata:     mustStruct(t, map[string]any{"description": "meta desc"}),
		EditorData:   mustValue(t, map[string]any{"root": "node"}),
		Policy:       mustValue(t, map[string]any{"context": map[string]any{"position": "before-knowledge"}}),
	}))
	if err != nil {
		t.Fatalf("CreateAgentDocument: %v", err)
	}
	doc := created.Msg.GetDocument()
	if !created.Msg.GetCreated() || doc.GetId() == "" || doc.GetAgentId() != "agt_api_doc_a" ||
		doc.GetUserId() != "alice" || doc.GetWorkspaceId() != "" || doc.GetDocumentId() == "" ||
		doc.GetTitle() != "Guide" || doc.GetFilename() != "guide.md" ||
		doc.GetDescription() != "meta desc" || doc.GetFileType() != "agent/document" ||
		doc.GetSourceType() != "agent" || doc.GetSource() != "agent-document://agt_api_doc_a/guide.md" ||
		doc.GetContent() != "hello\nworld" || doc.GetAccessSelf() != 31 ||
		doc.GetAccessShared() != 10 || doc.GetAccessPublic() != 0 ||
		doc.GetPolicyLoad() != "always" || doc.GetPolicyLoadPosition() != "before-knowledge" ||
		doc.GetPolicyLoadFormat() != "raw" || doc.GetPolicyLoadRule() != "always" ||
		doc.GetTemplateId() != "custom" || doc.GetMetadata().AsMap()["description"] != "meta desc" ||
		doc.GetEditorData().AsInterface().(map[string]any)["root"] != "node" ||
		doc.GetDeletedAt() != nil || doc.GetCreatedAt() == nil || doc.GetUpdatedAt() == nil ||
		doc.GetDocumentCreatedAt() == nil || doc.GetDocumentUpdatedAt() == nil ||
		doc.GetCreatedAt().AsTime().Unix() != clock.Unix() ||
		doc.GetDocumentCreatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("created document = %#v", doc)
	}
	docID := doc.GetId()

	// Store duplicate backing doc count and associate existing document idempotently.
	insertRawDocumentAPI(t, "docs_api_existing", "alice", nil, "public", "web")
	associated, err := alice.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId:    "agt_api_doc_a",
		DocumentId: strPtr("docs_api_existing"),
	}))
	if err != nil {
		t.Fatalf("associate: %v", err)
	}
	if !associated.Msg.GetCreated() || associated.Msg.GetDocument().GetDocumentId() != "docs_api_existing" ||
		associated.Msg.GetDocument().GetSourceType() != "web" || associated.Msg.GetDocument().GetFileType() != "article" {
		t.Fatalf("associated document = %#v", associated.Msg.GetDocument())
	}
	assocID := associated.Msg.GetDocument().GetId()
	again, err := alice.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId:    "agt_api_doc_a",
		DocumentId: strPtr("docs_api_existing"),
	}))
	if err != nil || again.Msg.GetCreated() || again.Msg.GetDocument().GetId() != assocID {
		t.Fatalf("associate again = %#v err=%v", again, err)
	}
	if docs := countRowsAPI(t, `SELECT count(*) FROM agent_documents WHERE document_id = $1`, "docs_api_existing"); docs != 1 {
		t.Fatalf("associate created duplicate bindings: %d", docs)
	}
	if docs := countRowsAPI(t, `SELECT count(*) FROM documents WHERE id = $1`, "docs_api_existing"); docs != 1 {
		t.Fatalf("associate created backing document: %d", docs)
	}
	_, err = bob.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId: "agt_api_doc_b", DocumentId: strPtr("docs_api_existing"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId: "agt_api_doc_b", Filename: "x.md",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId: "agt_api_doc_a", Filename: "a/b.md",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Create a web document for list filters.
	web, err := alice.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId:    "agt_api_doc_a",
		Filename:   "page.html",
		Content:    "crawled",
		SourceType: strPtr("web"),
		FileType:   strPtr("article"),
	}))
	if err != nil || web.Msg.GetDocument().GetTitle() != "page" || web.Msg.GetDocument().GetSourceType() != "web" {
		t.Fatalf("web create = %#v err=%v", web, err)
	}

	// Get + scope.
	got, err := alice.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: docID}))
	if err != nil || got.Msg.GetDocument().GetId() != docID {
		t.Fatalf("GetAgentDocument = %#v err=%v", got, err)
	}
	_, err = bob.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: docID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: missingUUID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: "bad"}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// List filters + pagination.
	all, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		AgentId: strPtr("agt_api_doc_a"),
	}))
	if err != nil || all.Msg.GetTotal() != 3 || len(all.Msg.GetItems()) != 3 {
		t.Fatalf("List all = %#v err=%v", all, err)
	}
	page, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		AgentId: strPtr("agt_api_doc_a"), Limit: 1, Offset: 1,
	}))
	if err != nil || page.Msg.GetTotal() != 3 || len(page.Msg.GetItems()) != 1 {
		t.Fatalf("List page = %#v err=%v", page, err)
	}
	webList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		SourceType: strPtr("web"),
	}))
	if err != nil || webList.Msg.GetTotal() != 2 || len(webList.Msg.GetItems()) != 2 ||
		webList.Msg.GetItems()[0].GetSourceType() != "web" {
		t.Fatalf("List web = %#v err=%v", webList, err)
	}
	fileList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		SourceType: strPtr("file"),
	}))
	if err != nil || fileList.Msg.GetTotal() != 1 || len(fileList.Msg.GetItems()) != 1 {
		t.Fatalf("List file = %#v err=%v", fileList, err)
	}
	tplList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		TemplateId: strPtr("custom"),
	}))
	if err != nil || tplList.Msg.GetTotal() != 1 || len(tplList.Msg.GetItems()) != 1 {
		t.Fatalf("List template = %#v err=%v", tplList, err)
	}
	policyList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		PolicyLoad: strPtr("always"),
	}))
	if err != nil || policyList.Msg.GetTotal() != 1 || len(policyList.Msg.GetItems()) != 1 {
		t.Fatalf("List policy = %#v err=%v", policyList, err)
	}
	kwList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		Keyword: strPtr("page"),
	}))
	if err != nil || kwList.Msg.GetTotal() != 1 || len(kwList.Msg.GetItems()) != 1 {
		t.Fatalf("List keyword = %#v err=%v", kwList, err)
	}
	bobList, err := bob.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 0 {
		t.Fatalf("bob list = %#v err=%v", bobList, err)
	}
	_, err = alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{Limit: 101}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{Offset: -1}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{PolicyLoad: strPtr("bad")}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{SourceType: strPtr("bad")}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Update metadata/binding fields and validation.
	clock = clock.Add(time.Minute)
	updated, err := alice.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id:                 docID,
		Title:              &agentv1.ResourceNullableString{},
		Description:        &agentv1.ResourceNullableString{},
		Content:            &agentv1.ResourceNullableString{Value: strPtr("replaced")},
		TemplateId:         &agentv1.ResourceNullableString{},
		AccessSelf:         int32Ptr(7),
		AccessShared:       int32Ptr(2),
		AccessPublic:       int32Ptr(1),
		PolicyLoad:         &agentv1.ResourceNullableString{Value: strPtr("disabled")},
		PolicyLoadPosition: &agentv1.ResourceNullableString{Value: strPtr("context-end")},
		PolicyLoadFormat:   &agentv1.ResourceNullableString{Value: strPtr("file")},
		PolicyLoadRule:     &agentv1.ResourceNullableString{Value: strPtr("by-keywords")},
		Metadata:           &agentv1.ResourceNullableValue{Value: mustValue(t, map[string]any{"replaced": true})},
	}))
	if err != nil {
		t.Fatalf("UpdateAgentDocument: %v", err)
	}
	up := updated.Msg.GetDocument()
	if up.GetTitle() != "guide.md" || up.GetDescription() != "" || up.GetContent() != "replaced" ||
		up.GetTemplateId() != "" || up.GetAccessSelf() != 7 || up.GetAccessShared() != 2 ||
		up.GetAccessPublic() != 1 || up.GetPolicyLoad() != "disabled" ||
		up.GetPolicyLoadPosition() != "context-end" || up.GetPolicyLoadFormat() != "file" ||
		up.GetPolicyLoadRule() != "by-keywords" || up.GetMetadata().AsMap()["replaced"] != true ||
		up.GetUpdatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("updated document = %#v", up)
	}
	_, err = alice.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{Id: docID}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id: docID, AccessSelf: int32Ptr(32),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id: docID, Filename: &agentv1.ResourceNullableString{Value: strPtr("a/b")},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id: docID, FileType: &agentv1.ResourceNullableString{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id: docID, Metadata: &agentv1.ResourceNullableValue{Value: structpb.NewNumberValue(1)},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id: docID, Policy: &agentv1.ResourceNullableValue{Value: structpb.NewNumberValue(1)},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = bob.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id: docID, AccessSelf: int32Ptr(1),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Soft delete / list deleted / restore.
	clock = clock.Add(time.Minute)
	deleted, err := alice.documents.DeleteAgentDocument(ctx, connect.NewRequest(&agentv1.DeleteAgentDocumentRequest{
		Id: docID, DeleteReason: strPtr("cleanup"),
	}))
	if err != nil || !deleted.Msg.GetDeleted() || deleted.Msg.GetId() != docID ||
		deleted.Msg.GetDeletedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("DeleteAgentDocument = %#v err=%v", deleted, err)
	}
	_, err = alice.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: docID}))
	requireCode(t, err, connect.CodeNotFound)
	liveList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		AgentId: strPtr("agt_api_doc_a"),
	}))
	if err != nil || liveList.Msg.GetTotal() != 2 || len(liveList.Msg.GetItems()) != 2 {
		t.Fatalf("live list after delete = %#v err=%v", liveList, err)
	}
	deletedList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		DeletedOnly: true,
	}))
	if err != nil || deletedList.Msg.GetTotal() != 1 || len(deletedList.Msg.GetItems()) != 1 ||
		deletedList.Msg.GetItems()[0].GetId() != docID || deletedList.Msg.GetItems()[0].GetDeleteReason() != "cleanup" ||
		deletedList.Msg.GetItems()[0].GetDeletedByUserId() != "alice" {
		t.Fatalf("deleted list = %#v err=%v", deletedList, err)
	}
	incList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		IncludeDeleted: true,
	}))
	if err != nil || incList.Msg.GetTotal() != 3 || len(incList.Msg.GetItems()) != 3 {
		t.Fatalf("include deleted list = %#v err=%v", incList, err)
	}
	_, err = alice.documents.DeleteAgentDocument(ctx, connect.NewRequest(&agentv1.DeleteAgentDocumentRequest{Id: docID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.documents.DeleteAgentDocument(ctx, connect.NewRequest(&agentv1.DeleteAgentDocumentRequest{Id: assocID}))
	requireCode(t, err, connect.CodeNotFound)
	restored, err := alice.documents.RestoreAgentDocument(ctx, connect.NewRequest(&agentv1.RestoreAgentDocumentRequest{Id: docID}))
	if err != nil || restored.Msg.GetDocument().GetId() != docID ||
		restored.Msg.GetDocument().GetDeletedAt() != nil ||
		restored.Msg.GetDocument().GetPolicyLoad() != "progressive" {
		t.Fatalf("RestoreAgentDocument = %#v err=%v", restored, err)
	}
	_, err = bob.documents.RestoreAgentDocument(ctx, connect.NewRequest(&agentv1.RestoreAgentDocumentRequest{Id: docID}))
	requireCode(t, err, connect.CodeNotFound)
	if count := countRowsAPI(t, `SELECT count(*) FROM documents WHERE id = $1`, up.GetDocumentId()); count != 1 {
		t.Fatalf("backing document count = %d", count)
	}
}

func TestAgentDocumentHandlerWorkspacePermissions(t *testing.T) {
	resetDatabase(t)
	insertWorkspace(t, wsOne)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertRawAgent(t, "agt_api_ws_pub", "alice", strPtr(wsOne), "public", "api-ws-pub", false)
	insertRawAgent(t, "agt_api_ws_priv", "bob", strPtr(wsOne), "private", "api-ws-priv", false)

	clock := time.Date(2026, 12, 21, 17, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startResourceServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startResourceServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startResourceServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startResourceServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	aliceWS2 := startResourceServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)
	alicePersonal := startResourceServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)

	created, err := alice.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId: "agt_api_ws_pub", Filename: "shared.md", Content: "shared",
	}))
	if err != nil {
		t.Fatalf("ws create: %v", err)
	}
	shared := created.Msg.GetDocument()
	if shared.GetWorkspaceId() != wsOne || shared.GetUserId() != "alice" {
		t.Fatalf("ws created = %#v", shared)
	}
	// Another member can create and read bindings on a public workspace agent.
	bobCreated, err := bob.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId: "agt_api_ws_pub", Filename: "bob.md", Content: "bob",
	}))
	if err != nil || bobCreated.Msg.GetDocument().GetWorkspaceId() != wsOne {
		t.Fatalf("bob ws create = %#v err=%v", bobCreated, err)
	}
	if _, err := bob.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: shared.GetId()})); err != nil {
		t.Fatalf("bob ws get shared binding: %v", err)
	}
	// Viewer can read but cannot write.
	if _, err := carol.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{})); err != nil {
		t.Fatalf("viewer list: %v", err)
	}
	if _, err := carol.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: shared.GetId()})); err != nil {
		t.Fatalf("viewer get: %v", err)
	}
	_, err = carol.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId: "agt_api_ws_pub", Filename: "viewer.md",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carol.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id: shared.GetId(), AccessSelf: int32Ptr(1),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carol.documents.DeleteAgentDocument(ctx, connect.NewRequest(&agentv1.DeleteAgentDocumentRequest{Id: shared.GetId()}))
	requireCode(t, err, connect.CodePermissionDenied)
	// Non-member and other workspace actors are rejected.
	_, err = dave.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS2.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
	// Private agent bindings are hidden from other workspace members.
	bobPrivate, err := bob.documents.CreateAgentDocument(ctx, connect.NewRequest(&agentv1.CreateAgentDocumentRequest{
		AgentId: "agt_api_ws_priv", Filename: "secret.md", Content: "secret",
	}))
	if err != nil {
		t.Fatalf("bob private create: %v", err)
	}
	privateID := bobPrivate.Msg.GetDocument().GetId()
	if _, err := bob.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: privateID})); err != nil {
		t.Fatalf("bob private get: %v", err)
	}
	_, err = alice.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: privateID}))
	requireCode(t, err, connect.CodeNotFound)
	alicePrivList, err := alice.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{
		AgentId: strPtr("agt_api_ws_priv"),
	}))
	if err != nil || alicePrivList.Msg.GetTotal() != 0 || len(alicePrivList.Msg.GetItems()) != 0 {
		t.Fatalf("alice private list = %#v err=%v", alicePrivList, err)
	}
	_, err = alice.documents.UpdateAgentDocument(ctx, connect.NewRequest(&agentv1.UpdateAgentDocumentRequest{
		Id: privateID, AccessSelf: int32Ptr(1),
	}))
	requireCode(t, err, connect.CodeNotFound)
	// Personal scope cannot see workspace bindings and vice versa.
	_, err = alicePersonal.documents.GetAgentDocument(ctx, connect.NewRequest(&agentv1.GetAgentDocumentRequest{Id: shared.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestAgentDocumentHandlerAuthAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	for name, actor := range map[string]any{"missing": nil, "anonymous": "anonymous"} {
		t.Run(name, func(t *testing.T) {
			var server resourceTestServer
			if actor == nil {
				server = startResourceServer(t, pgtest.DB, nil)
			} else {
				server = startResourceServer(t, pgtest.DB, testAnonymousActor(t))
			}
			_, err := server.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{}))
			connectErr := requireCode(t, err, connect.CodeUnauthenticated)
			if connectErr.Message() != "authentication required" {
				t.Fatalf("message = %q", connectErr.Message())
			}
		})
	}
	t.Run("nil db", func(t *testing.T) {
		server := startResourceServer(t, nil, testActor(t, "alice", ""))
		_, err := server.documents.ListAgentDocuments(ctx, connect.NewRequest(&agentv1.ListAgentDocumentsRequest{}))
		requireGenericInternal(t, err)
	})
}
