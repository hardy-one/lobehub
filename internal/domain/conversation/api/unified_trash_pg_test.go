package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

type failingObjectStorage struct {
	*knowledgewiring.InMemoryObjectStorage
	failKey string
	err     error
}

func (f *failingObjectStorage) DeleteObject(ctx context.Context, key string) error {
	if key == f.failKey {
		return f.err
	}
	return f.InMemoryObjectStorage.DeleteObject(ctx, key)
}

func unifiedTrashHandler(
	t *testing.T,
	objectStorage knowledgewiring.ObjectStorage,
) *api.TrashHandler {
	t.Helper()
	opts := []api.TrashHandlerOption{
		api.WithTrashPortFactory(agentwiring.NewTrashPortFactory(testDB)),
		api.WithTrashPortFactory(conversationwiring.NewChannelTrashPortFactory(testDB)),
	}
	if objectStorage != nil {
		opts = append(opts, api.WithTrashPortFactory(
			knowledgewiring.NewTrashPortFactory(
				testDB, knowledgewiring.WithTrashObjectStorage(objectStorage),
			),
		))
	} else {
		opts = append(opts, api.WithTrashPortFactory(
			knowledgewiring.NewTrashPortFactory(testDB),
		))
	}
	return api.NewTrashHandler(testDB, opts...)
}

func startUnifiedTrashServer(
	t *testing.T,
	actor *kernel.ActorContext,
	objectStorage knowledgewiring.ObjectStorage,
) trashTestServer {
	t.Helper()
	mux := http.NewServeMux()
	unifiedTrashHandler(t, objectStorage).Mount(mux)
	api.NewConversationHandler(testDB).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTrashH2CClient(t)
	return trashTestServer{
		url:          server.URL,
		client:       conversationv1connect.NewTrashServiceClient(httpClient, server.URL),
		conversation: conversationv1connect.NewConversationServiceClient(httpClient, server.URL),
		h2c:          httpClient,
	}
}

func ptrOrNil(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func insertUnifiedDoc(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	visibility string,
	title string,
	fileType string,
	parentID *string,
	knowledgeBaseID *string,
	fileID *string,
	sourceType string,
	source string,
) {
	t.Helper()
	if fileType == "" {
		fileType = "markdown"
	}
	if visibility == "" {
		visibility = "public"
	}
	if sourceType == "" {
		sourceType = "notebook"
	}
	if source == "" {
		source = "notebook"
	}
	execSQL(t, `INSERT INTO documents (
		id, title, content, file_type, total_char_count, total_line_count,
		source_type, source, file_id, user_id, parent_id, knowledge_base_id,
		workspace_id, visibility
	) VALUES ($1, $2, 'body', $3, 4, 1, $4, $5, $6, $7, $8, $9, $10, $11)`,
		id, title, fileType, sourceType, source,
		ptrOrNil(fileID), userID, ptrOrNil(parentID), ptrOrNil(knowledgeBaseID),
		ptrOrNil(workspaceID), visibility,
	)
}

func insertUnifiedFile(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	visibility string,
	name string,
	url string,
	fileHash string,
	parentID *string,
	chunkTaskID *string,
	embeddingTaskID *string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	execSQL(t, `INSERT INTO files (
		id, user_id, file_type, name, size, url, metadata, file_hash,
		chunk_task_id, embedding_task_id, parent_id, workspace_id, visibility
	) VALUES ($1, $2, 'text/plain', $3, 7, $4, '{}'::jsonb, $5::text,
		$6::uuid, $7::uuid, $8, $9, $10)`,
		id, userID, name, url, fileHash,
		ptrOrNil(chunkTaskID), ptrOrNil(embeddingTaskID),
		ptrOrNil(parentID), ptrOrNil(workspaceID), visibility,
	)
}

func insertUnifiedKB(
	t *testing.T,
	id string,
	name string,
	userID string,
	workspaceID *string,
	visibility string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	execSQL(t, `INSERT INTO knowledge_bases (id, name, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5)`, id, name, userID, ptrOrNil(workspaceID), visibility)
}

func insertUnifiedChunkLinks(
	t *testing.T,
	fileID string,
	chunkID string,
	userID string,
	workspaceID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO chunks (id, text, user_id, workspace_id)
		VALUES ($1::uuid, 'chunk', $2, $3)`, chunkID, userID, ptrOrNil(workspaceID))
	execSQL(t, `INSERT INTO file_chunks (file_id, chunk_id, user_id, workspace_id)
		VALUES ($1, $2::uuid, $3, $4)`, fileID, chunkID, userID, ptrOrNil(workspaceID))
}

func insertUnifiedGlobalFile(t *testing.T, hash, url string) {
	t.Helper()
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url)
		VALUES ($1, 'text/plain', 7, $2)`, hash, url)
}

func insertUnifiedAsyncTask(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO async_tasks (id, user_id, workspace_id)
		VALUES ($1::uuid, $2, $3)`, id, userID, ptrOrNil(workspaceID))
}

func putUnifiedObject(
	t *testing.T,
	store knowledgewiring.ObjectStorage,
	key string,
) {
	t.Helper()
	if err := store.PutObject(
		context.Background(), key, strings.NewReader("hello"),
		storage.PutOptions{ContentType: "text/plain"},
	); err != nil {
		t.Fatalf("PutObject(%s): %v", key, err)
	}
}

func queryInt(t *testing.T, query string, args ...any) int {
	t.Helper()
	var value int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("query int %q: %v", query, err)
	}
	return value
}

func requireObjectMissing(
	t *testing.T,
	store knowledgewiring.ObjectStorage,
	key string,
) {
	t.Helper()
	_, err := store.HeadObject(context.Background(), key)
	if !errors.Is(err, storage.ErrObjectNotFound) {
		t.Fatalf("HeadObject(%s) err = %v, want ErrObjectNotFound", key, err)
	}
}

func trashIDsFromItems(items []*conversationv1.TrashItem) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.GetId())
	}
	return ids
}

func metaValue(item *conversationv1.TrashItem, key string) any {
	if item == nil || item.GetMeta() == nil {
		return nil
	}
	return item.GetMeta().AsMap()[key]
}

func TestUnifiedTrashHandlerCrossDomainLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := topicTestContext(t)

	insertRawTopic(t, "tpc_u", "alice", "", "public", "", "Unified topic")
	insertAgent(t, "agt_u", "alice", nil, "public")
	insertUnifiedDoc(
		t, "doc_u", "alice", nil, "public", "Unified document", "markdown",
		nil, nil, nil, "notebook", "notebook",
	)
	chunkTask := "11111111-1111-4111-8111-111111111111"
	embedTask := "22222222-2222-4222-8222-222222222222"
	chunkID := "33333333-3333-4333-8333-333333333333"
	insertUnifiedAsyncTask(t, chunkTask, "alice", nil)
	insertUnifiedAsyncTask(t, embedTask, "alice", nil)
	insertUnifiedGlobalFile(t, "hash-u", "unified/key-u")
	insertUnifiedFile(
		t, "file_u", "alice", nil, "public", "unified.txt",
		"unified/key-u", "hash-u", nil, &chunkTask, &embedTask,
	)
	insertUnifiedChunkLinks(t, "file_u", chunkID, "alice", nil)
	insertUnifiedDoc(
		t, "doc_mirror_u", "alice", nil, "public", "Mirror", "text/plain",
		nil, nil, strPtr("file_u"), "file", "file",
	)
	insertUnifiedKB(t, "kb_u", "Unified KB", "alice", nil, "public")
	insertUnifiedGlobalFile(t, "hash-kb", "unified/key-kb")
	insertUnifiedFile(
		t, "file_kb_u", "alice", nil, "public", "kb.txt",
		"unified/key-kb", "hash-kb", nil, nil, nil,
	)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id)
		VALUES ('kb_u', 'file_kb_u', 'alice')`)

	objectStorage := knowledgewiring.NewInMemoryObjectStorage()
	putUnifiedObject(t, objectStorage, "unified/key-u")
	putUnifiedObject(t, objectStorage, "unified/key-kb")
	alice := startUnifiedTrashServer(t, testActor(t, "alice", ""), objectStorage)
	bob := startUnifiedTrashServer(t, testActor(t, "bob", ""), objectStorage)

	register := func(resources ...*conversationv1.TrashResource) *conversationv1.TrashResourcesResponse {
		resp, err := alice.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
			Resources: resources,
		}))
		if err != nil {
			t.Fatalf("TrashResources: %v", err)
		}
		return resp.Msg
	}
	resources := []*conversationv1.TrashResource{
		{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC, ResourceId: "tpc_u"},
		{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_AGENT, ResourceId: "agt_u"},
		{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_DOCUMENT, ResourceId: "doc_u"},
		{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_FILE, ResourceId: "file_u"},
		{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_KNOWLEDGE_BASE, ResourceId: "kb_u"},
	}
	first := register(resources...)
	if len(first.GetItems()) != 5 || len(first.GetFailures()) != 0 {
		t.Fatalf("TrashResources items = %#v failures = %#v", first.GetItems(), first.GetFailures())
	}
	wantTypes := []conversationv1.TrashResourceType{
		conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC,
		conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_AGENT,
		conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_DOCUMENT,
		conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_FILE,
		conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_KNOWLEDGE_BASE,
	}
	for index, item := range first.GetItems() {
		if item.GetResourceType() != wantTypes[index] ||
			item.GetDeletedByUserId() != "alice" || item.GetUserId() != "alice" ||
			item.GetDeletedAt() == nil || item.GetExpiresAt() == nil ||
			item.GetExpiresAt().AsTime().Sub(item.GetDeletedAt().AsTime()) != 30*24*time.Hour {
			t.Fatalf("registered item[%d] = %#v", index, item)
		}
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE root_id IS NULL`); got != 5 {
		t.Fatalf("trash root count = %d, want 5", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM agents WHERE id='agt_u' AND is_deleted IS TRUE`); got != 1 {
		t.Fatalf("agent not stamped")
	}
	if got := queryInt(t, `SELECT count(*) FROM documents WHERE id='doc_u' AND is_deleted IS TRUE`); got != 1 {
		t.Fatalf("document not stamped")
	}
	if got := queryInt(t, `SELECT count(*) FROM files WHERE id='file_u' AND is_deleted IS TRUE`); got != 1 {
		t.Fatalf("file not stamped")
	}
	if got := queryInt(t, `SELECT count(*) FROM knowledge_bases WHERE id='kb_u' AND is_deleted IS TRUE`); got != 1 {
		t.Fatalf("knowledge base not stamped")
	}
	if first.GetItems()[2].GetMeta().AsMap()["kind"] != "markdown" ||
		first.GetItems()[3].GetMeta().AsMap()["kind"] != "text/plain" {
		t.Fatalf("meta = %#v / %#v", first.GetItems()[2].GetMeta().AsMap(), first.GetItems()[3].GetMeta().AsMap())
	}

	again := register(resources...)
	if len(again.GetItems()) != 5 {
		t.Fatalf("idempotent TrashResources items = %d", len(again.GetItems()))
	}
	for index := range again.GetItems() {
		if again.GetItems()[index].GetId() != first.GetItems()[index].GetId() {
			t.Fatalf("idempotent root id[%d] changed: %s -> %s",
				index, first.GetItems()[index].GetId(), again.GetItems()[index].GetId())
		}
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE root_id IS NULL`); got != 5 {
		t.Fatalf("idempotent root count = %d, want 5", got)
	}

	list, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil || list.Msg.GetTotal() != 5 || len(list.Msg.GetItems()) != 5 {
		t.Fatalf("ListTrashItems = %#v, %v", list.Msg, err)
	}
	filtered, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
		ResourceTypes: []conversationv1.TrashResourceType{
			conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_AGENT,
			conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_DOCUMENT,
		},
	}))
	if err != nil || filtered.Msg.GetTotal() != 2 {
		t.Fatalf("filtered ListTrashItems = %#v, %v", filtered.Msg, err)
	}
	counts, err := alice.client.CountTrashByType(ctx, connect.NewRequest(&conversationv1.CountTrashByTypeRequest{}))
	if err != nil || counts.Msg.GetTotal() != 5 ||
		counts.Msg.GetCounts()["agent"] != 1 || counts.Msg.GetCounts()["document"] != 1 ||
		counts.Msg.GetCounts()["file"] != 1 || counts.Msg.GetCounts()["knowledgeBase"] != 1 ||
		counts.Msg.GetCounts()["topic"] != 1 {
		t.Fatalf("CountTrashByType = %#v, %v", counts.Msg, err)
	}

	bobList, err := bob.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 0 {
		t.Fatalf("bob ListTrashItems = %#v, %v", bobList.Msg, err)
	}
	requireCode(t, func() error {
		_, err := bob.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
			Ids: []string{first.GetItems()[0].GetId()},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
			Ids: []string{first.GetItems()[2].GetId()},
		}))
		return err
	}(), connect.CodeNotFound)

	restoreIDs := []string{
		first.GetItems()[2].GetId(),
		first.GetItems()[1].GetId(),
		first.GetItems()[0].GetId(),
	}
	restored, err := alice.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: restoreIDs,
	}))
	if err != nil || len(restored.Msg.GetItems()) != 3 || len(restored.Msg.GetFailures()) != 0 {
		t.Fatalf("RestoreTrashItems = %#v, %v", restored.Msg, err)
	}
	for index, id := range restoreIDs {
		if restored.Msg.GetItems()[index].GetId() != id {
			t.Fatalf("restored order[%d] = %s, want %s", index, restored.Msg.GetItems()[index].GetId(), id)
		}
	}
	if got := queryInt(t, `SELECT count(*) FROM agents WHERE id='agt_u' AND is_deleted IS NULL`); got != 1 {
		t.Fatalf("agent not restored")
	}
	if got := queryInt(t, `SELECT count(*) FROM documents WHERE id='doc_u' AND is_deleted IS NULL`); got != 1 {
		t.Fatalf("document not restored")
	}
	if got := queryInt(t, `SELECT count(*) FROM topics WHERE id='tpc_u' AND is_deleted IS NULL`); got != 1 {
		t.Fatalf("topic not restored")
	}

	purgeItems := []string{first.GetItems()[3].GetId(), first.GetItems()[4].GetId()}
	purged, err := alice.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: purgeItems,
	}))
	if err != nil || len(purged.Msg.GetRemovedItemIds()) != 2 ||
		len(purged.Msg.GetRemovedResourceIds()) != 2 || len(purged.Msg.GetFailures()) != 0 {
		t.Fatalf("PurgeTrashItems = %#v, %v", purged.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM files WHERE id='file_u'`); got != 0 {
		t.Fatalf("purged file row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM chunks WHERE id=$1::uuid`, chunkID); got != 0 {
		t.Fatalf("purged chunk row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM file_chunks WHERE file_id='file_u'`); got != 0 {
		t.Fatalf("purged file_chunks row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM global_files WHERE hash_id='hash-u'`); got != 0 {
		t.Fatalf("purged global_files row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM documents WHERE id='doc_mirror_u'`); got != 0 {
		t.Fatalf("purged mirror document remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM async_tasks WHERE id=$1::uuid`, chunkTask); got != 0 {
		t.Fatalf("purged async task remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM knowledge_bases WHERE id='kb_u'`); got != 0 {
		t.Fatalf("purged knowledge base remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM files WHERE id='file_kb_u'`); got != 0 {
		t.Fatalf("purged exclusive KB file remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM global_files WHERE hash_id='hash-kb'`); got != 0 {
		t.Fatalf("purged KB global_files row remains")
	}
	requireObjectMissing(t, objectStorage, "unified/key-u")
	requireObjectMissing(t, objectStorage, "unified/key-kb")
	final, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil || final.Msg.GetTotal() != 0 {
		t.Fatalf("final ListTrashItems = %#v, %v", final.Msg, err)
	}
	requireCode(t, func() error {
		_, err := alice.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
			Ids: []string{purgeItems[0]},
		}))
		return err
	}(), connect.CodeNotFound)
}

func TestUnifiedTrashWorkspaceRBACAndPrivateSides(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "dave")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	insertWorkspaceMember(t, "ws1", "carol", "admin")
	insertWorkspaceMember(t, "ws2", "dave", "owner")
	ws1 := strPtr("ws1")
	ctx := topicTestContext(t)

	insertAgent(t, "agt_pub_bob", "bob", ws1, "public")
	insertAgent(t, "agt_priv_bob", "bob", ws1, "private")
	insertAgent(t, "agt_pub_carol", "carol", ws1, "public")
	insertRawTopic(t, "tpc_priv_bob", "bob", "ws1", "public", "", "Private parent topic")
	execSQL(t, `UPDATE topics SET agent_id = 'agt_priv_bob' WHERE id = 'tpc_priv_bob'`)
	insertUnifiedDoc(
		t, "doc_pub_bob", "bob", ws1, "public", "Bob public doc", "markdown",
		nil, nil, nil, "notebook", "notebook",
	)

	alice := startUnifiedTrashServer(t, testActor(t, "alice", "ws1"), knowledgewiring.NewInMemoryObjectStorage())
	bob := startUnifiedTrashServer(t, testActor(t, "bob", "ws1"), knowledgewiring.NewInMemoryObjectStorage())
	carol := startUnifiedTrashServer(t, testActor(t, "carol", "ws1"), knowledgewiring.NewInMemoryObjectStorage())
	daveWS2 := startUnifiedTrashServer(t, testActor(t, "dave", "ws2"), knowledgewiring.NewInMemoryObjectStorage())
	daveWS1 := startUnifiedTrashServer(t, testActor(t, "dave", "ws1"), knowledgewiring.NewInMemoryObjectStorage())

	bobTrashed, err := bob.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_AGENT, ResourceId: "agt_pub_bob"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_AGENT, ResourceId: "agt_priv_bob"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC, ResourceId: "tpc_priv_bob"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_DOCUMENT, ResourceId: "doc_pub_bob"},
		},
	}))
	if err != nil {
		t.Fatalf("bob TrashResources: %v", err)
	}
	if len(bobTrashed.Msg.GetItems()) != 4 {
		t.Fatalf("bob TrashResources items = %#v", bobTrashed.Msg.GetItems())
	}
	itemsByResource := make(map[string]*conversationv1.TrashItem)
	for _, item := range bobTrashed.Msg.GetItems() {
		itemsByResource[item.GetResourceId()] = item
	}
	// Snapshot the side at trash time, then make the still-live parent public.
	execSQL(t, `UPDATE agents SET visibility = 'public' WHERE id = 'agt_priv_bob'`)
	if metaValue(itemsByResource["agt_priv_bob"], "private") != true ||
		metaValue(itemsByResource["tpc_priv_bob"], "private") != true ||
		metaValue(itemsByResource["agt_pub_bob"], "private") != false ||
		metaValue(itemsByResource["doc_pub_bob"], "private") != false {
		t.Fatalf("private meta snapshot = %#v", itemsByResource)
	}

	listTypes := func(server trashTestServer, visibility *conversationv1.TrashVisibility) []string {
		t.Helper()
		resp, listErr := server.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
			Visibility: visibility,
		}))
		if listErr != nil {
			t.Fatalf("ListTrashItems visibility=%v: %v", visibility, listErr)
		}
		return trashIDsFromItems(resp.Msg.GetItems())
	}
	publicVisibility := conversationv1.TrashVisibility_TRASH_VISIBILITY_PUBLIC
	privateVisibility := conversationv1.TrashVisibility_TRASH_VISIBILITY_PRIVATE
	if got := len(listTypes(bob, nil)); got != 4 {
		t.Fatalf("bob own list = %d, want 4", got)
	}
	if got := len(listTypes(bob, &publicVisibility)); got != 2 {
		t.Fatalf("bob public list = %d, want 2", got)
	}
	if got := len(listTypes(bob, &privateVisibility)); got != 2 {
		t.Fatalf("bob private list = %d, want 2", got)
	}
	if got := len(listTypes(alice, &publicVisibility)); got != 2 {
		t.Fatalf("alice public list = %d, want 2", got)
	}
	if got := len(listTypes(alice, &privateVisibility)); got != 0 {
		t.Fatalf("alice private list = %d, want 0", got)
	}
	if got := len(listTypes(alice, nil)); got != 0 {
		t.Fatalf("alice own list = %d, want 0", got)
	}
	if got := len(listTypes(carol, &publicVisibility)); got != 2 {
		t.Fatalf("carol public list = %d, want 2", got)
	}
	publicCounts, err := alice.client.CountTrashByType(ctx, connect.NewRequest(&conversationv1.CountTrashByTypeRequest{
		Visibility: &publicVisibility,
	}))
	if err != nil || publicCounts.Msg.GetTotal() != 2 {
		t.Fatalf("alice public count = %#v, %v", publicCounts.Msg, err)
	}

	carolTrashed, err := carol.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_AGENT,
			ResourceId:   "agt_pub_carol",
		}},
	}))
	if err != nil || len(carolTrashed.Msg.GetItems()) != 1 {
		t.Fatalf("carol TrashResources = %#v, %v", carolTrashed.Msg, err)
	}
	carolItem := carolTrashed.Msg.GetItems()[0]
	// Non-manager member cannot manage another member's public root.
	requireCode(t, func() error {
		_, err := bob.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
			Ids: []string{carolItem.GetId()},
		}))
		return err
	}(), connect.CodePermissionDenied)
	// Owner cannot manage another member's private root.
	requireCode(t, func() error {
		_, err := alice.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
			Ids: []string{itemsByResource["agt_priv_bob"].GetId()},
		}))
		return err
	}(), connect.CodePermissionDenied)

	// Owner restores and purges another member's public roots.
	restoredDoc, err := alice.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{itemsByResource["doc_pub_bob"].GetId()},
	}))
	if err != nil || len(restoredDoc.Msg.GetItems()) != 1 {
		t.Fatalf("owner restore bob public doc = %#v, %v", restoredDoc.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM documents WHERE id='doc_pub_bob' AND is_deleted IS NULL`); got != 1 {
		t.Fatalf("bob public doc not restored")
	}
	purgedAgent, err := alice.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{itemsByResource["agt_pub_bob"].GetId()},
	}))
	if err != nil || len(purgedAgent.Msg.GetRemovedItemIds()) != 1 {
		t.Fatalf("owner purge bob public agent = %#v, %v", purgedAgent.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM agents WHERE id='agt_pub_bob'`); got != 0 {
		t.Fatalf("bob public agent row remains after purge")
	}

	// Non-manager cannot empty the public side; owner can and private rows stay.
	requireCode(t, func() error {
		_, err := bob.client.EmptyTrash(ctx, connect.NewRequest(&conversationv1.EmptyTrashRequest{
			Visibility: &publicVisibility,
		}))
		return err
	}(), connect.CodePermissionDenied)
	emptied, err := alice.client.EmptyTrash(ctx, connect.NewRequest(&conversationv1.EmptyTrashRequest{
		Visibility: &publicVisibility,
	}))
	if err != nil || emptied.Msg.GetPurgedCount() != 1 || len(emptied.Msg.GetFailures()) != 0 {
		t.Fatalf("owner EmptyTrash public = %#v, %v", emptied.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM agents WHERE id='agt_pub_carol'`); got != 0 {
		t.Fatalf("carol public agent row remains after public empty")
	}
	if got := len(listTypes(bob, &privateVisibility)); got != 2 {
		t.Fatalf("bob private roots after public empty = %d, want 2", got)
	}

	// Deleter restores their private roots.
	bobPrivate, err := bob.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{
			itemsByResource["tpc_priv_bob"].GetId(),
			itemsByResource["agt_priv_bob"].GetId(),
		},
	}))
	if err != nil || len(bobPrivate.Msg.GetItems()) != 2 {
		t.Fatalf("bob restore private roots = %#v, %v", bobPrivate.Msg, err)
	}

	// Cross-workspace and non-member isolation.
	if got := len(listTypes(daveWS2, &publicVisibility)); got != 0 {
		t.Fatalf("dave ws2 public list = %d, want 0", got)
	}
	requireCode(t, func() error {
		_, err := daveWS1.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
		return err
	}(), connect.CodePermissionDenied)
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE workspace_id='ws1'`); got != 0 {
		t.Fatalf("workspace trash rows remain: %d", got)
	}
}

func TestUnifiedTrashPartialFailureDocumentCleanupAndSweep(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := topicTestContext(t)

	insertRawTopic(t, "tpc_ok", "alice", "", "public", "", "Topic ok")
	chunkTask := "44444444-4444-4444-8444-444444444444"
	embedTask := "55555555-5555-4555-8555-555555555555"
	chunkFail := "66666666-6666-4666-8666-666666666666"
	insertUnifiedAsyncTask(t, chunkTask, "alice", nil)
	insertUnifiedAsyncTask(t, embedTask, "alice", nil)
	insertUnifiedGlobalFile(t, "hash-fail", "fail/key")
	insertUnifiedFile(
		t, "file_fail", "alice", nil, "public", "fail.txt",
		"fail/key", "hash-fail", nil, &chunkTask, &embedTask,
	)
	insertUnifiedChunkLinks(t, "file_fail", chunkFail, "alice", nil)
	baseStorage := knowledgewiring.NewInMemoryObjectStorage()
	putUnifiedObject(t, baseStorage, "fail/key")
	failingStorage := &failingObjectStorage{
		InMemoryObjectStorage: baseStorage,
		failKey:               "fail/key",
		err:                   errors.New("object delete failed"),
	}
	alice := startUnifiedTrashServer(t, testActor(t, "alice", ""), failingStorage)

	trashed, err := alice.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC, ResourceId: "tpc_ok"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_FILE, ResourceId: "file_fail"},
		},
	}))
	if err != nil || len(trashed.Msg.GetItems()) != 2 {
		t.Fatalf("TrashResources = %#v, %v", trashed.Msg, err)
	}
	purged, err := alice.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{trashed.Msg.GetItems()[0].GetId(), trashed.Msg.GetItems()[1].GetId()},
	}))
	if err != nil {
		t.Fatalf("partial purge err = %v", err)
	}
	if len(purged.Msg.GetRemovedItemIds()) != 1 ||
		purged.Msg.GetRemovedResourceIds()[0] != "tpc_ok" ||
		len(purged.Msg.GetFailures()) != 1 ||
		purged.Msg.GetFailures()[0].GetItemId() != trashed.Msg.GetItems()[1].GetId() ||
		purged.Msg.GetFailures()[0].GetCode() != "blocked" {
		t.Fatalf("partial purge response = %#v", purged.Msg)
	}
	if got := queryInt(t, `SELECT count(*) FROM files WHERE id='file_fail'`); got != 1 {
		t.Fatalf("failed purge should roll back file row")
	}
	if got := queryInt(t, `SELECT count(*) FROM chunks WHERE id=$1::uuid`, chunkFail); got != 1 {
		t.Fatalf("failed purge should roll back chunk row")
	}
	if got := queryInt(t, `SELECT count(*) FROM global_files WHERE hash_id='hash-fail'`); got != 1 {
		t.Fatalf("failed purge should roll back global_files row")
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE resource_type='file' AND resource_id='file_fail' AND root_id IS NULL`); got != 1 {
		t.Fatalf("failed root should stay listed")
	}

	// Retry with healthy storage converges.
	healthy := startUnifiedTrashServer(t, testActor(t, "alice", ""), baseStorage)
	retried, err := healthy.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{trashed.Msg.GetItems()[1].GetId()},
	}))
	if err != nil || len(retried.Msg.GetRemovedItemIds()) != 1 || len(retried.Msg.GetFailures()) != 0 {
		t.Fatalf("retry purge = %#v, %v", retried.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM files WHERE id='file_fail'`); got != 0 {
		t.Fatalf("file row remains after retry")
	}
	if got := queryInt(t, `SELECT count(*) FROM async_tasks WHERE id=$1::uuid`, embedTask); got != 0 {
		t.Fatalf("async task remains after retry")
	}
	requireObjectMissing(t, baseStorage, "fail/key")
	requireCode(t, func() error {
		_, err := healthy.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
			Ids: []string{trashed.Msg.GetItems()[1].GetId()},
		}))
		return err
	}(), connect.CodeNotFound)

	// Document subtree purge cleans documents, anchored files, chunks,
	// global_files, registry rows and objects.
	docChunk := "77777777-7777-4777-8777-777777777777"
	insertUnifiedDoc(
		t, "doc_folder", "alice", nil, "public", "Folder", "custom/folder",
		nil, nil, nil, "notebook", "notebook",
	)
	insertUnifiedGlobalFile(t, "hash-anchor", "unified/anchor")
	insertUnifiedFile(
		t, "file_anchor", "alice", nil, "public", "anchor.txt",
		"unified/anchor", "hash-anchor", strPtr("doc_folder"), nil, nil,
	)
	insertUnifiedDoc(
		t, "doc_child", "alice", nil, "public", "Child", "markdown",
		strPtr("doc_folder"), nil, strPtr("file_anchor"), "notebook", "notebook",
	)
	insertUnifiedChunkLinks(t, "file_anchor", docChunk, "alice", nil)
	putUnifiedObject(t, baseStorage, "unified/anchor")
	docTrashed, err := healthy.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_DOCUMENT,
			ResourceId:   "doc_folder",
		}},
	}))
	if err != nil || len(docTrashed.Msg.GetItems()) != 1 {
		t.Fatalf("trash document subtree = %#v, %v", docTrashed.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE resource_type='document' AND root_id IS NOT NULL`); got != 1 {
		t.Fatalf("document child registry rows = %d, want 1", got)
	}
	docPurged, err := healthy.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{docTrashed.Msg.GetItems()[0].GetId()},
	}))
	if err != nil || len(docPurged.Msg.GetRemovedItemIds()) != 1 || len(docPurged.Msg.GetFailures()) != 0 {
		t.Fatalf("purge document subtree = %#v, %v", docPurged.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM documents WHERE id IN ('doc_folder','doc_child')`); got != 0 {
		t.Fatalf("document subtree rows remain: %d", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM files WHERE id='file_anchor'`); got != 0 {
		t.Fatalf("anchored file row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM chunks WHERE id=$1::uuid`, docChunk); got != 0 {
		t.Fatalf("anchored chunk row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM global_files WHERE hash_id='hash-anchor'`); got != 0 {
		t.Fatalf("anchored global_files row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE resource_type='document'`); got != 0 {
		t.Fatalf("document registry rows remain")
	}
	requireObjectMissing(t, baseStorage, "unified/anchor")

	// Partial restore: one valid root plus one unknown id reports a failure
	// without blocking the valid restore.
	insertRawTopic(t, "tpc_partial", "alice", "", "public", "", "Partial topic")
	partialTrash, err := healthy.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC,
			ResourceId:   "tpc_partial",
		}},
	}))
	if err != nil || len(partialTrash.Msg.GetItems()) != 1 {
		t.Fatalf("partial trash = %#v, %v", partialTrash.Msg, err)
	}
	unknownID := "88888888-8888-4888-8888-888888888888"
	partialRestore, err := healthy.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{unknownID, partialTrash.Msg.GetItems()[0].GetId()},
	}))
	if err != nil || len(partialRestore.Msg.GetItems()) != 1 ||
		len(partialRestore.Msg.GetFailures()) != 1 ||
		partialRestore.Msg.GetFailures()[0].GetItemId() != unknownID ||
		partialRestore.Msg.GetFailures()[0].GetCode() != "notFound" {
		t.Fatalf("partial restore = %#v, %v", partialRestore.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM topics WHERE id='tpc_partial' AND is_deleted IS NULL`); got != 1 {
		t.Fatalf("valid root not restored in partial batch")
	}

	// Sweep worker: bounded expired purge plus orphan prune.
	insertRawTopic(t, "tpc_sweep", "alice", "", "public", "", "Sweep topic")
	insertUnifiedDoc(
		t, "doc_sweep", "alice", nil, "public", "Sweep doc", "markdown",
		nil, nil, nil, "notebook", "notebook",
	)
	sweepTrash, err := healthy.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC, ResourceId: "tpc_sweep"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_DOCUMENT, ResourceId: "doc_sweep"},
		},
	}))
	if err != nil || len(sweepTrash.Msg.GetItems()) != 2 {
		t.Fatalf("sweep trash setup = %#v, %v", sweepTrash.Msg, err)
	}
	execSQL(t, `UPDATE trash_items SET expires_at = now() - interval '1 day'
		WHERE resource_id IN ('tpc_sweep', 'doc_sweep')`)
	workerHandler := unifiedTrashHandler(t, baseStorage)
	future := time.Now().Add(96 * time.Hour)
	worker := workerHandler.SweepWorker(
		app.WithSweepLimit(1),
		app.WithSweepClock(func() time.Time { return future }),
	)
	firstTick, err := worker.Tick(ctx)
	if err != nil || firstTick.Purged != 1 || firstTick.Pruned != 0 || !firstTick.HasMore {
		t.Fatalf("sweep tick 1 = %#v, %v", firstTick, err)
	}
	secondTick, err := worker.Tick(ctx)
	if err != nil || secondTick.Purged != 1 || secondTick.HasMore {
		t.Fatalf("sweep tick 2 = %#v, %v", secondTick, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM topics WHERE id='tpc_sweep'`); got != 0 {
		t.Fatalf("sweep topic row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM documents WHERE id='doc_sweep'`); got != 0 {
		t.Fatalf("sweep document row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE root_id IS NULL`); got != 0 {
		t.Fatalf("sweep left trash rows: %d", got)
	}
	execSQL(t, `INSERT INTO trash_items (
			resource_type, resource_id, title, user_id, deleted_at, expires_at
		) VALUES ('topic', 'missing-topic', 'orphan', 'alice', now(), now() + interval '1 year')`)
	pruneTick, err := worker.Tick(ctx)
	if err != nil || pruneTick.Purged != 0 || pruneTick.Pruned != 1 {
		t.Fatalf("prune tick = %#v, %v", pruneTick, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE root_id IS NULL`); got != 0 {
		t.Fatalf("orphan prune left trash rows: %d", got)
	}
}

func TestUnifiedTrashAgentPurgeCleansCrossDomainRegistry(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	at := time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC)
	ws1 := strPtr("ws1")

	insertAgent(t, "agt_clean", "alice", ws1, "public")
	insertRawTopic(t, "tpc_clean", "alice", "ws1", "public", "", "Agent cleanup topic")
	execSQL(t, `UPDATE topics SET agent_id = 'agt_clean' WHERE id = 'tpc_clean'`)
	insertAPIThreadFixture(t, apiThreadFixture{
		ID: "thd_clean", TopicID: "tpc_clean", Title: strPtr("Cleanup thread"),
		UserID: "alice", WorkspaceID: ws1, AgentID: strPtr("agt_clean"), CreatedAt: at,
	})
	insertAPITopicComment(t, apiTopicCommentFixture{
		ID: "cmt_clean", TopicID: "tpc_clean", AuthorUserID: strPtr("bob"),
		WorkspaceID: "ws1", Content: "bob comment", ClientID: "client-clean", CreatedAt: at,
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_clean", Title: strPtr("Cleanup doc"), Content: strPtr("body"),
		UserID: "alice", WorkspaceID: ws1, Visibility: "public", CreatedAt: at,
	})
	insertAPITopicDocument(t, "doc_clean", "tpc_clean", "alice", ws1, at)
	execSQL(t, `INSERT INTO resource_permissions (
			resource_type, resource_id, workspace_id, access_level, created_by, user_id
		) VALUES ('agent', 'agt_clean', 'ws1', 'edit', 'alice', 'alice')`)

	ctx := topicTestContext(t)
	alice := startUnifiedTrashServer(t, testActor(t, "alice", "ws1"), knowledgewiring.NewInMemoryObjectStorage())
	docKey := "tpc_clean:doc_clean"
	children, err := alice.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_THREAD, ResourceId: "thd_clean"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_COMMENT, ResourceId: "cmt_clean"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_DOCUMENT, ResourceId: docKey},
		},
	}))
	if err != nil || len(children.Msg.GetItems()) != 3 {
		t.Fatalf("child trash resources = %#v, %v", children, err)
	}
	agentTrash, err := alice.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_AGENT,
			ResourceId:   "agt_clean",
		}},
	}))
	if err != nil || len(agentTrash.Msg.GetItems()) != 1 {
		t.Fatalf("agent trash = %#v, %v", agentTrash, err)
	}
	list, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil || list.Msg.GetTotal() != 4 {
		t.Fatalf("list before agent purge = %#v, %v", list.Msg, err)
	}
	purged, err := alice.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{agentTrash.Msg.GetItems()[0].GetId()},
	}))
	if err != nil || len(purged.Msg.GetRemovedItemIds()) != 1 || len(purged.Msg.GetFailures()) != 0 {
		t.Fatalf("agent purge = %#v, %v", purged.Msg, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM agents WHERE id='agt_clean'`); got != 0 {
		t.Fatalf("agent row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM topics WHERE id='tpc_clean'`); got != 0 {
		t.Fatalf("agent topic row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM threads WHERE id='thd_clean'`); got != 0 {
		t.Fatalf("agent thread row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM topic_comments WHERE id='cmt_clean'`); got != 0 {
		t.Fatalf("agent topic comment row remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM topic_documents WHERE topic_id='tpc_clean'`); got != 0 {
		t.Fatalf("agent topic document association remains")
	}
	if got := queryInt(t, `SELECT count(*) FROM resource_permissions WHERE resource_type='agent' AND resource_id='agt_clean'`); got != 0 {
		t.Fatalf("agent resource permissions remain")
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items`); got != 0 {
		t.Fatalf("cross-domain trash registry rows remain: %d", got)
	}
}
