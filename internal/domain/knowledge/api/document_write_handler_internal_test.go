package api

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type fakeWriteDocumentLookup struct {
	byID          map[string]*app.DocumentRecord
	bySlug        map[string]*app.DocumentRecord
	byIDs         []*app.DocumentRecord
	findIDErr     error
	findSlugErr   error
	findByIDsErr  error
	ancestor      bool
	ancestorErr   error
	findIDCalls   []string
	findSlugCalls []string
	findIDsCalls  [][]string
}

func (f *fakeWriteDocumentLookup) FindByID(_ context.Context, id string) (*app.DocumentRecord, error) {
	f.findIDCalls = append(f.findIDCalls, id)
	if f.findIDErr != nil {
		return nil, f.findIDErr
	}
	return f.byID[id], nil
}

func (f *fakeWriteDocumentLookup) FindBySlug(_ context.Context, slug string) (*app.DocumentRecord, error) {
	f.findSlugCalls = append(f.findSlugCalls, slug)
	if f.findSlugErr != nil {
		return nil, f.findSlugErr
	}
	return f.bySlug[slug], nil
}

func (f *fakeWriteDocumentLookup) FindByIDs(_ context.Context, ids []string) ([]*app.DocumentRecord, error) {
	f.findIDsCalls = append(f.findIDsCalls, append([]string(nil), ids...))
	if f.findByIDsErr != nil {
		return nil, f.findByIDsErr
	}
	return f.byIDs, nil
}

func (f *fakeWriteDocumentLookup) IsAncestorOf(_ context.Context, _, _ string) (bool, error) {
	return f.ancestor, f.ancestorErr
}

type fakeWriteDocumentWriter struct {
	calls   []app.CreateDocumentParams
	results []app.CreateDocumentResult
	err     error
}

func (f *fakeWriteDocumentWriter) CreateDocument(
	_ context.Context,
	params app.CreateDocumentParams,
) (app.CreateDocumentResult, error) {
	f.calls = append(f.calls, params)
	if f.err != nil {
		return app.CreateDocumentResult{}, f.err
	}
	if len(f.results) == 0 {
		return app.CreateDocumentResult{}, nil
	}
	index := len(f.calls) - 1
	if index >= len(f.results) {
		index = len(f.results) - 1
	}
	return f.results[index], nil
}

type fakeWriteRoomWriter struct {
	calls  []fakeRoomWriterCall
	result app.UpdateDocumentResult
	err    error
}

type fakeRoomWriterCall struct {
	documentID string
	params     app.UpdateDocumentParams
	actor      app.Actor
}

func (f *fakeWriteRoomWriter) UpdateDocumentThroughRoom(
	_ context.Context,
	documentID string,
	params app.UpdateDocumentParams,
	actor app.Actor,
) (app.UpdateDocumentResult, error) {
	f.calls = append(f.calls, fakeRoomWriterCall{documentID: documentID, params: params, actor: actor})
	return f.result, f.err
}

type fakeWriteKnowledgeBaseAccess struct {
	browsableCalls  []string
	restrictedCalls [][]string
	browsableErr    error
	restrictedErr   error
}

func (f *fakeWriteKnowledgeBaseAccess) AssertKnowledgeBaseBrowsable(
	_ context.Context,
	_ app.Actor,
	knowledgeBaseID string,
) error {
	f.browsableCalls = append(f.browsableCalls, knowledgeBaseID)
	return f.browsableErr
}

func (f *fakeWriteKnowledgeBaseAccess) AssertContentsNotInRestrictedKnowledgeBase(
	_ context.Context,
	_ app.Actor,
	ids []string,
) error {
	f.restrictedCalls = append(f.restrictedCalls, append([]string(nil), ids...))
	return f.restrictedErr
}

type fakeWriteResourceMetaReader struct {
	byResourceID []fakeResourceMetaEntry
	metas        []fakeResourceMetaCall
	err          error
}

type fakeResourceMetaEntry struct {
	resourceID string
	meta       *app.ResourceMeta
}

type fakeResourceMetaCall struct {
	resourceType app.ResourceType
	resourceID   string
}

func (f *fakeWriteResourceMetaReader) GetResourceMeta(
	_ context.Context,
	resourceType app.ResourceType,
	resourceID string,
) (*app.ResourceMeta, error) {
	f.metas = append(f.metas, fakeResourceMetaCall{resourceType: resourceType, resourceID: resourceID})
	if f.err != nil {
		return nil, f.err
	}
	return f.getMeta(resourceID), nil
}

func (f *fakeWriteResourceMetaReader) getMeta(resourceID string) *app.ResourceMeta {
	for i := range f.byResourceID {
		if f.byResourceID[i].resourceID == resourceID {
			return f.byResourceID[i].meta
		}
	}
	return nil
}

type fakeWriteResourcePermissionWriter struct {
	calls []app.SetAccessLevelParams
	err   error
}

func (f *fakeWriteResourcePermissionWriter) SetAccessLevel(
	_ context.Context,
	params app.SetAccessLevelParams,
) error {
	f.calls = append(f.calls, params)
	return f.err
}

type fakeWriteWorkspacePermissionsReader struct {
	permissions map[string][]string
	err         error
}

func (f *fakeWriteWorkspacePermissionsReader) GetWorkspaceUsersPermissions(
	_ context.Context,
	_ app.WorkspaceUsersPermissionsParams,
) (map[string][]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.permissions, nil
}

type fakeWriteDocumentContentAccess struct {
	allowed bool
	err     error
}

func (f *fakeWriteDocumentContentAccess) CanViewDocumentContent(
	_ context.Context,
	_ app.CanViewDocumentContentParams,
) (bool, error) {
	return f.allowed, f.err
}

type fakeWriteMentionNotifier struct {
	calls []app.DocumentMentionParams
}

func (f *fakeWriteMentionNotifier) NotifyDocumentMention(
	_ context.Context,
	params app.DocumentMentionParams,
) error {
	f.calls = append(f.calls, params)
	return nil
}

type fakeWriteSnapshotBuilder struct {
	calls  []string
	result core.MarkdownEditorSnapshot
	err    error
}

func (f *fakeWriteSnapshotBuilder) CreateMarkdownSnapshot(
	_ context.Context,
	content string,
) (core.MarkdownEditorSnapshot, error) {
	f.calls = append(f.calls, content)
	return f.result, f.err
}

type fakeWriteCharLimitChecker struct {
	calls  []core.CheckDocumentCharLimitParams
	result core.CheckDocumentCharLimitResult
	err    error
}

func (f *fakeWriteCharLimitChecker) CheckDocumentCharLimit(
	_ context.Context,
	params core.CheckDocumentCharLimitParams,
) (core.CheckDocumentCharLimitResult, error) {
	f.calls = append(f.calls, params)
	return f.result, f.err
}

type fakeWriteDocumentDeleter struct {
	calls   []string
	deleted int64
	err     error
}

func (f *fakeWriteDocumentDeleter) DeleteDocument(
	_ context.Context,
	id string,
) (int64, error) {
	f.calls = append(f.calls, id)
	if f.err != nil {
		return 0, f.err
	}
	return f.deleted, nil
}

type fakeWriteResourcePermissionRemover struct {
	calls []fakeRemovePermissionCall
	err   error
}

type fakeRemovePermissionCall struct {
	workspaceID  string
	resourceType app.ResourceType
	resourceIDs  []string
}

func (f *fakeWriteResourcePermissionRemover) RemoveAllResourcePermissions(
	_ context.Context,
	workspaceID string,
	resourceType app.ResourceType,
	resourceIDs []string,
) error {
	f.calls = append(f.calls, fakeRemovePermissionCall{
		workspaceID:  workspaceID,
		resourceType: resourceType,
		resourceIDs:  append([]string(nil), resourceIDs...),
	})
	return f.err
}

type fakeSequenceDocumentStore struct {
	records   map[string]*store.DocumentRecord
	opts      []store.DocumentStoreOptions
	findCalls []string
	err       error
}

func (f *fakeSequenceDocumentStore) FindByIDFull(
	_ context.Context,
	id string,
) (*store.DocumentRecord, error) {
	f.findCalls = append(f.findCalls, id)
	if f.err != nil {
		return nil, f.err
	}
	return f.records[id], nil
}

func (f *fakeSequenceDocumentStore) FindByIDs(
	_ context.Context,
	ids []string,
) ([]*store.DocumentRecord, error) {
	if f.err != nil {
		return nil, f.err
	}
	result := make([]*store.DocumentRecord, 0, len(ids))
	for _, id := range ids {
		if rec, ok := f.records[id]; ok && rec != nil {
			result = append(result, rec)
		}
	}
	return result, nil
}

func (f *fakeSequenceDocumentStore) QueryDocuments(
	_ context.Context,
	_ store.QueryDocumentsParams,
) (store.QueryDocumentsResult, error) {
	return store.QueryDocumentsResult{}, nil
}

func (f *fakeSequenceDocumentStore) FolderBreadcrumb(
	_ context.Context,
	_ string,
) ([]store.FolderBreadcrumbItem, error) {
	return nil, nil
}

func (f *fakeSequenceDocumentStore) SetVisibility(
	_ context.Context,
	id string,
	visibility string,
) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	if rec := f.records[id]; rec != nil {
		rec.Visibility = visibility
	}
	return []string{id}, nil
}

func (f *fakeSequenceDocumentStore) TransferTo(
	_ context.Context,
	documentID string,
	_ *string,
	_ string,
	_ *string,
	_ bool,
) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return []string{documentID}, nil
}

type documentWriteTestEnv struct {
	handler      *KnowledgeBaseHandler
	lookup       *fakeWriteDocumentLookup
	writer       *fakeWriteDocumentWriter
	room         *fakeWriteRoomWriter
	kbAccess     *fakeWriteKnowledgeBaseAccess
	meta         *fakeWriteResourceMetaReader
	perms        *fakeWriteResourcePermissionWriter
	wpPerms      *fakeWriteWorkspacePermissionsReader
	content      *fakeWriteDocumentContentAccess
	mention      *fakeWriteMentionNotifier
	snapshot     *fakeWriteSnapshotBuilder
	limit        *fakeWriteCharLimitChecker
	deleter      *fakeWriteDocumentDeleter
	permissionRm *fakeWriteResourcePermissionRemover
	docStore     *fakeSequenceDocumentStore
	actors       []app.Actor
}

func newDocumentWriteTestEnv() *documentWriteTestEnv {
	env := &documentWriteTestEnv{
		lookup: &fakeWriteDocumentLookup{
			byID:   map[string]*app.DocumentRecord{},
			bySlug: map[string]*app.DocumentRecord{},
		},
		writer:   &fakeWriteDocumentWriter{},
		room:     &fakeWriteRoomWriter{},
		kbAccess: &fakeWriteKnowledgeBaseAccess{},
		meta:     &fakeWriteResourceMetaReader{},
		perms:    &fakeWriteResourcePermissionWriter{},
		wpPerms:  &fakeWriteWorkspacePermissionsReader{},
		content:  &fakeWriteDocumentContentAccess{allowed: true},
		mention:  &fakeWriteMentionNotifier{},
		snapshot: &fakeWriteSnapshotBuilder{result: core.MarkdownEditorSnapshot{
			Content:    "snapshot",
			EditorData: map[string]any{"root": map[string]any{"type": "root"}},
		}},
		limit:        &fakeWriteCharLimitChecker{result: core.CheckDocumentCharLimitResult{Allowed: true}},
		deleter:      &fakeWriteDocumentDeleter{deleted: 1},
		permissionRm: &fakeWriteResourcePermissionRemover{},
		docStore:     &fakeSequenceDocumentStore{records: map[string]*store.DocumentRecord{}},
	}
	env.handler = &KnowledgeBaseHandler{
		newStore: func(_ *sql.DB, _ store.KnowledgeBaseStoreOptions) knowledgeBaseStore {
			return &fakeKnowledgeBaseStore{}
		},
		newDocumentStore: func(_ *sql.DB, opts store.DocumentStoreOptions) documentStore {
			env.docStore.opts = append(env.docStore.opts, opts)
			return env.docStore
		},
		newWriteContext: func(actor app.Actor) *app.DocumentWriteContext {
			env.actors = append(env.actors, actor)
			return &app.DocumentWriteContext{
				Actor:                    actor,
				Documents:                env.lookup,
				DocumentWriter:           env.writer,
				RoomWriter:               env.room,
				KnowledgeBaseAccess:      env.kbAccess,
				ResourceMeta:             env.meta,
				ResourcePermissions:      env.perms,
				WorkspacePermissions:     env.wpPerms,
				DocumentContentAccess:    env.content,
				MentionNotifier:          env.mention,
				SnapshotBuilder:          env.snapshot,
				CharLimitChecker:         env.limit,
				DocumentDeleter:          env.deleter,
				ResourcePermissionRemove: env.permissionRm,
			}
		},
	}
	return env
}

func mustStructValue(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	message, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return message
}

func documentVisibility(value knowledgev1.DocumentVisibility) *knowledgev1.DocumentVisibility {
	return &value
}

func recordPtr(call fakeRoomWriterCall) fakeRoomWriterCall { return call }

func requireNoConnectError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDocumentWriteHandlerRequiresActor(t *testing.T) {
	ctx := context.Background()
	anonymous := anonymousTestActor(t)

	calls := map[string]func(h *KnowledgeBaseHandler, actor *kernel.ActorContext) error{
		"CreateDocument": func(h *KnowledgeBaseHandler, actor *kernel.ActorContext) error {
			reqCtx := ctx
			if actor != nil {
				reqCtx = kernel.WithActorContext(ctx, actor)
			}
			_, err := h.CreateDocument(reqCtx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{Title: "Doc"}))
			return err
		},
		"CreateDocuments": func(h *KnowledgeBaseHandler, actor *kernel.ActorContext) error {
			reqCtx := ctx
			if actor != nil {
				reqCtx = kernel.WithActorContext(ctx, actor)
			}
			_, err := h.CreateDocuments(reqCtx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{}))
			return err
		},
		"UpdateDocument": func(h *KnowledgeBaseHandler, actor *kernel.ActorContext) error {
			reqCtx := ctx
			if actor != nil {
				reqCtx = kernel.WithActorContext(ctx, actor)
			}
			_, err := h.UpdateDocument(reqCtx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{Id: "docs_1"}))
			return err
		},
		"DeleteDocument": func(h *KnowledgeBaseHandler, actor *kernel.ActorContext) error {
			reqCtx := ctx
			if actor != nil {
				reqCtx = kernel.WithActorContext(ctx, actor)
			}
			_, err := h.DeleteDocument(reqCtx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_1"}))
			return err
		},
		"DeleteDocuments": func(h *KnowledgeBaseHandler, actor *kernel.ActorContext) error {
			reqCtx := ctx
			if actor != nil {
				reqCtx = kernel.WithActorContext(ctx, actor)
			}
			_, err := h.DeleteDocuments(reqCtx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{Ids: []string{"docs_1"}}))
			return err
		},
	}

	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			env := newDocumentWriteTestEnv()
			if err := call(env.handler, nil); err == nil {
				t.Fatalf("expected error without actor")
			} else {
				requireConnectCode(t, err, connect.CodeUnauthenticated)
			}
			if err := call(env.handler, anonymous); err == nil {
				t.Fatalf("expected error for anonymous actor")
			} else {
				requireConnectCode(t, err, connect.CodeUnauthenticated)
			}
			if len(env.actors) != 0 {
				t.Fatalf("write context built for unauthenticated call: %v", env.actors)
			}
		})
	}
}

func TestCreateDocumentHandlerMappingAndResponse(t *testing.T) {
	env := newDocumentWriteTestEnv()
	actor := mustTestActor(t, "user_1", "")
	env.writer.results = []app.CreateDocumentResult{{ID: "docs_created"}}
	env.docStore.records["docs_created"] = &store.DocumentRecord{
		ID:       "docs_created",
		UserID:   "user_1",
		FileType: core.CustomDocumentFileType,
		Title:    "Doc",
		Content:  stringPointer("body"),
	}
	env.lookup.bySlug["folder_slug"] = &app.DocumentRecord{ID: "folder_none"}

	ctx := kernel.WithActorContext(context.Background(), actor)
	_, err := env.handler.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Content:         stringPointer("body"),
		EditorData:      stringPointer(`{"root":{"type":"root","children":[{"type":"paragraph"}]}}`),
		FileType:        stringPointer(core.CustomDocumentFileType),
		KnowledgeBaseId: stringPointer("kb_1"),
		Metadata:        mustStructValue(t, map[string]any{"k": "v", "agentShare": "strip-me"}),
		ParentId:        stringPointer("folder_slug"),
		Slug:            stringPointer("my-slug"),
		Title:           "Doc",
		Visibility:      documentVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
		OperationId:     stringPointer("op_1"),
	}))
	requireNoConnectError(t, err)

	if len(env.writer.calls) != 1 {
		t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
	}
	got := env.writer.calls[0]
	if got.Content == nil || *got.Content != "body" {
		t.Fatalf("content = %v", got.Content)
	}
	if got.EditorData == nil {
		t.Fatalf("editorData = nil")
	}
	if got.FileType == nil || *got.FileType != core.CustomDocumentFileType {
		t.Fatalf("fileType = %v", got.FileType)
	}
	if got.KnowledgeBaseID != "kb_1" {
		t.Fatalf("knowledgeBaseId = %q", got.KnowledgeBaseID)
	}
	if got.ParentID != "folder_none" {
		t.Fatalf("parentId = %q, want folder_none", got.ParentID)
	}
	if got.Slug == nil || *got.Slug != "my-slug" {
		t.Fatalf("slug = %v", got.Slug)
	}
	if got.Title != "Doc" {
		t.Fatalf("title = %q", got.Title)
	}
	if got.Visibility == nil || *got.Visibility != "public" {
		t.Fatalf("visibility = %v", got.Visibility)
	}
	if got.Metadata == nil || got.Metadata["k"] != "v" {
		t.Fatalf("metadata = %#v", got.Metadata)
	}
	if !reflect.DeepEqual(env.lookup.findSlugCalls, []string{"folder_slug"}) {
		t.Fatalf("findSlugCalls = %v", env.lookup.findSlugCalls)
	}
	if env.actors[0].UserID != "user_1" || env.actors[0].WorkspaceID != "" {
		t.Fatalf("actor = %+v", env.actors[0])
	}
	if len(env.docStore.opts) != 1 || env.docStore.opts[0].UserID != "user_1" || env.docStore.opts[0].WorkspaceID != nil {
		t.Fatalf("document store options = %+v", env.docStore.opts)
	}
}

func TestCreateDocumentHandlerWorkspaceSeedsAccessAndUsesWorkspaceScope(t *testing.T) {
	env := newDocumentWriteTestEnv()
	actor := mustTestActor(t, "user_1", "ws_1")
	env.writer.results = []app.CreateDocumentResult{{ID: "docs_created"}}
	env.docStore.records["docs_created"] = &store.DocumentRecord{ID: "docs_created", Title: "Doc"}
	env.lookup.bySlug["folder_slug"] = &app.DocumentRecord{ID: "folder_id"}
	env.meta.byResourceID = []fakeResourceMetaEntry{{
		resourceID: "folder_id",
		meta:       &app.ResourceMeta{UserID: "user_1", Visibility: "public", WorkspaceID: "ws_1"},
	}}

	ctx := kernel.WithActorContext(context.Background(), actor)
	_, err := env.handler.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Content:         stringPointer("body"),
		EditorData:      stringPointer(`{"root":{"type":"root","children":[{"type":"paragraph"}]}}`),
		KnowledgeBaseId: stringPointer("kb_1"),
		ParentId:        stringPointer("folder_slug"),
		Title:           "Doc",
		Visibility:      documentVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	}))
	requireNoConnectError(t, err)

	if len(env.kbAccess.browsableCalls) != 1 || env.kbAccess.browsableCalls[0] != "kb_1" {
		t.Fatalf("browsable calls = %v", env.kbAccess.browsableCalls)
	}
	if len(env.limit.calls) != 1 {
		t.Fatalf("limit calls = %d, want 1", len(env.limit.calls))
	}
	if len(env.perms.calls) != 1 {
		t.Fatalf("access seeds = %d, want 1", len(env.perms.calls))
	}
	seed := env.perms.calls[0]
	if seed.WorkspaceID != "ws_1" || seed.ResourceType != app.ResourceTypeDocument ||
		seed.ResourceID != "docs_created" || seed.AccessLevel != app.DefaultDocumentAccessLevel ||
		seed.CreatedBy != "user_1" {
		t.Fatalf("access seed = %+v", seed)
	}
	if len(env.docStore.opts) != 1 || env.docStore.opts[0].WorkspaceID == nil ||
		*env.docStore.opts[0].WorkspaceID != "ws_1" {
		t.Fatalf("document store options = %+v", env.docStore.opts)
	}
}

func TestCreateDocumentHandlerValidation(t *testing.T) {
	env := newDocumentWriteTestEnv()
	actor := mustTestActor(t, "user_1", "")
	ctx := kernel.WithActorContext(context.Background(), actor)

	t.Run("nil request", func(t *testing.T) {
		_, err := env.handler.CreateDocument(ctx, nil)
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
	t.Run("invalid visibility", func(t *testing.T) {
		_, err := env.handler.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
			Title:      "Doc",
			Visibility: documentVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_UNSPECIFIED),
		}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
	t.Run("content too long", func(t *testing.T) {
		content := strings.Repeat("a", maxDocumentContentLength+1)
		_, err := env.handler.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
			Title:   "Doc",
			Content: &content,
		}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
	t.Run("editorData too long", func(t *testing.T) {
		editorData := strings.Repeat("a", maxDocumentEditorDataChars+1)
		_, err := env.handler.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
			Title:      "Doc",
			EditorData: &editorData,
		}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
	if len(env.writer.calls) != 0 {
		t.Fatalf("writer called for invalid requests: %d", len(env.writer.calls))
	}
	if len(env.actors) != 0 {
		t.Fatalf("write context built for invalid requests: %v", env.actors)
	}
}

func TestCreateDocumentsHandlerBatch(t *testing.T) {
	t.Run("empty batch returns empty response", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		ctx := kernel.WithActorContext(context.Background(), actor)
		resp, err := env.handler.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{}))
		requireNoConnectError(t, err)
		if len(resp.Msg.GetDocuments()) != 0 {
			t.Fatalf("documents = %d, want 0", len(resp.Msg.GetDocuments()))
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("creates in order and re-reads each document", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		ctx := kernel.WithActorContext(context.Background(), actor)
		env.writer.results = []app.CreateDocumentResult{{ID: "docs_1"}, {ID: "docs_2"}}
		env.docStore.records["docs_1"] = &store.DocumentRecord{ID: "docs_1", Title: "One"}
		env.docStore.records["docs_2"] = &store.DocumentRecord{ID: "docs_2", Title: "Two"}

		resp, err := env.handler.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
			Documents: []*knowledgev1.CreateDocumentInput{
				{
					Title:      "One",
					EditorData: stringPointer(`{"root":{"type":"root","children":[{"type":"paragraph"}]}}`),
				},
				{
					Title: "Two",
				},
			},
		}))
		requireNoConnectError(t, err)
		if len(resp.Msg.GetDocuments()) != 2 {
			t.Fatalf("documents = %d, want 2", len(resp.Msg.GetDocuments()))
		}
		if resp.Msg.GetDocuments()[0].GetId() != "docs_1" || resp.Msg.GetDocuments()[1].GetId() != "docs_2" {
			t.Fatalf("order = %v", resp.Msg.GetDocuments())
		}
		if !reflect.DeepEqual(env.docStore.findCalls, []string{"docs_1", "docs_2"}) {
			t.Fatalf("re-read calls = %v", env.docStore.findCalls)
		}
	})

	t.Run("validation failure prevents all writes", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		ctx := kernel.WithActorContext(context.Background(), actor)
		_, err := env.handler.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
			Documents: []*knowledgev1.CreateDocumentInput{
				{Title: "One"},
				{
					Title:      "Two",
					Visibility: documentVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_UNSPECIFIED),
				},
			},
		}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("nil document element rejected", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		ctx := kernel.WithActorContext(context.Background(), actor)
		_, err := env.handler.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
			Documents: []*knowledgev1.CreateDocumentInput{nil},
		}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
}

func TestUpdateDocumentHandlerMapping(t *testing.T) {
	validEditor := `{"root":{"type":"root","children":[{"type":"paragraph"}]}}`
	expected := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	saved := time.Date(2026, 6, 1, 11, 0, 0, 0, time.UTC)
	updated := time.Date(2026, 6, 1, 11, 0, 0, 0, time.UTC)

	t.Run("absent parent leaves state untouched and maps fields", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		env.room.result = app.UpdateDocumentResult{
			AddedMentionUserIDs: []string{"user_2"},
			HistoryAppended:     true,
			ID:                  "docs_1",
			SavedAt:             &saved,
			UpdatedAt:           updated,
		}
		ctx := kernel.WithActorContext(context.Background(), actor)
		resp, err := env.handler.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
			Id:                   "docs_1",
			BreakAutosaveWindow:  boolPointer(true),
			Content:              stringPointer("body"),
			EditorData:           stringPointer(validEditor),
			ExpectedUpdatedAt:    timestamppb.New(expected),
			FileType:             stringPointer(core.CustomDocumentFileType),
			LockOwnerId:          stringPointer("lock_1"),
			Metadata:             mustStructValue(t, map[string]any{}),
			RestoreFromHistoryId: stringPointer("hist_1"),
			SaveSource: documentSaveSource(
				knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			),
			Title:       stringPointer("Renamed"),
			OperationId: stringPointer("op_ignored"),
		}))
		requireNoConnectError(t, err)
		if len(env.room.calls) != 1 {
			t.Fatalf("room calls = %d, want 1", len(env.room.calls))
		}
		call := env.room.calls[0]
		if call.documentID != "docs_1" {
			t.Fatalf("documentID = %q", call.documentID)
		}
		params := call.params
		if params.Content == nil || *params.Content != "body" {
			t.Fatalf("content = %v", params.Content)
		}
		if params.EditorData == nil {
			t.Fatalf("editorData = nil")
		}
		if params.ExpectedUpdatedAt == nil || !params.ExpectedUpdatedAt.Equal(expected) {
			t.Fatalf("expectedUpdatedAt = %v", params.ExpectedUpdatedAt)
		}
		if params.ParentID.Set {
			t.Fatalf("parentId = %#v, want absent", params.ParentID)
		}
		if params.Metadata == nil || len(params.Metadata) != 0 {
			t.Fatalf("metadata = %#v, want non-nil empty", params.Metadata)
		}
		if params.SaveSource != "manual" {
			t.Fatalf("saveSource = %q", params.SaveSource)
		}
		if params.LockOwnerID == nil || *params.LockOwnerID != "lock_1" {
			t.Fatalf("lockOwnerId = %v", params.LockOwnerID)
		}
		if params.RestoreFromHistoryID == nil || *params.RestoreFromHistoryID != "hist_1" {
			t.Fatalf("restoreFromHistoryId = %v", params.RestoreFromHistoryID)
		}
		if params.WriteSource != core.DocumentWriteSourceUser {
			t.Fatalf("writeSource = %q", params.WriteSource)
		}
		if params.BreakAutosaveWindow == nil || !*params.BreakAutosaveWindow {
			t.Fatalf("breakAutosaveWindow = %v", params.BreakAutosaveWindow)
		}
		if resp.Msg.GetId() != "docs_1" || !resp.Msg.GetHistoryAppended() ||
			!reflect.DeepEqual(resp.Msg.GetAddedMentionUserIds(), []string{"user_2"}) {
			t.Fatalf("response = %+v", resp.Msg)
		}
		if resp.Msg.GetSavedAt() == nil || !resp.Msg.GetSavedAt().AsTime().Equal(saved) {
			t.Fatalf("savedAt = %v", resp.Msg.GetSavedAt())
		}
		if resp.Msg.GetUpdatedAt() == nil || !resp.Msg.GetUpdatedAt().AsTime().Equal(updated) {
			t.Fatalf("updatedAt = %v", resp.Msg.GetUpdatedAt())
		}
	})

	t.Run("empty parent detaches and missing savedAt stays nil", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		env.lookup.byID["docs_1"] = &app.DocumentRecord{
			ID:              "docs_1",
			ParentID:        "folder_old",
			FileType:        core.CustomDocumentFileType,
			KnowledgeBaseID: "kb_1",
		}
		env.room.result = app.UpdateDocumentResult{ID: "docs_1", UpdatedAt: updated}
		ctx := kernel.WithActorContext(context.Background(), actor)
		resp, err := env.handler.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
			Id:       "docs_1",
			ParentId: stringPointer(""),
		}))
		requireNoConnectError(t, err)
		if !env.room.calls[0].params.ParentID.Set || env.room.calls[0].params.ParentID.Value != nil {
			t.Fatalf("parentId = %#v, want explicit detach", env.room.calls[0].params.ParentID)
		}
		if resp.Msg.GetSavedAt() != nil {
			t.Fatalf("savedAt = %v, want nil", resp.Msg.GetSavedAt())
		}
	})

	t.Run("move validates destination parent", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		env.lookup.byID["docs_1"] = &app.DocumentRecord{
			ID:       "docs_1",
			ParentID: "folder_old",
			FileType: core.CustomDocumentFileType,
		}
		env.lookup.byID["folder_new"] = &app.DocumentRecord{
			ID:       "folder_new",
			FileType: core.CustomFolderFileType,
		}
		ctx := kernel.WithActorContext(context.Background(), actor)
		_, err := env.handler.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
			Id:       "docs_1",
			ParentId: stringPointer("folder_new"),
		}))
		requireNoConnectError(t, err)
		if got := env.room.calls[0].params.ParentID; !got.Set || got.Value == nil || *got.Value != "folder_new" {
			t.Fatalf("parentId = %#v", got)
		}
	})
}

func TestUpdateDocumentHandlerValidationAndErrors(t *testing.T) {
	env := newDocumentWriteTestEnv()
	actor := mustTestActor(t, "user_1", "")
	ctx := kernel.WithActorContext(context.Background(), actor)

	t.Run("nil request", func(t *testing.T) {
		_, err := env.handler.UpdateDocument(ctx, nil)
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
	t.Run("missing id", func(t *testing.T) {
		_, err := env.handler.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
	t.Run("invalid timestamp", func(t *testing.T) {
		_, err := env.handler.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
			Id:                "docs_1",
			ExpectedUpdatedAt: &timestamppb.Timestamp{Seconds: math.MaxInt64},
		}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
	t.Run("unspecified save source", func(t *testing.T) {
		_, err := env.handler.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
			Id:         "docs_1",
			SaveSource: documentSaveSource(knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_UNSPECIFIED),
		}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
	t.Run("conflict maps to aborted", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		env.lookup.byID["docs_1"] = &app.DocumentRecord{ID: "docs_1", FileType: core.CustomDocumentFileType}
		env.room.err = app.NewConflictError("Document has been updated by another session")
		_, err := env.handler.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
			Id:    "docs_1",
			Title: stringPointer("Renamed"),
		}))
		connErr := requireConnectCode(t, err, connect.CodeAborted)
		if connErr.Message() != "Document has been updated by another session" {
			t.Fatalf("message = %q", connErr.Message())
		}
	})
	t.Run("internal error does not leak driver details", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		env.lookup.byID["docs_1"] = &app.DocumentRecord{ID: "docs_1", FileType: core.CustomDocumentFileType}
		env.room.err = errors.New("SQLSTATE 23505 secret bound value")
		_, err := env.handler.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
			Id:    "docs_1",
			Title: stringPointer("Renamed"),
		}))
		connErr := requireConnectCode(t, err, connect.CodeInternal)
		if connErr.Message() != "internal error" {
			t.Fatalf("message = %q", connErr.Message())
		}
	})
	if len(env.actors) != 0 {
		t.Fatalf("write context built for invalid requests: %v", env.actors)
	}
}

func TestDeleteDocumentHandlerSemantics(t *testing.T) {
	t.Run("personal delete", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		env.lookup.byID["docs_1"] = &app.DocumentRecord{ID: "docs_1"}
		env.deleter.deleted = 3
		ctx := kernel.WithActorContext(context.Background(), actor)
		resp, err := env.handler.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_1"}))
		requireNoConnectError(t, err)
		if resp.Msg.GetDeleted() != 3 {
			t.Fatalf("deleted = %d, want 3", resp.Msg.GetDeleted())
		}
		if !reflect.DeepEqual(env.deleter.calls, []string{"docs_1"}) {
			t.Fatalf("deleter calls = %v", env.deleter.calls)
		}
		if len(env.permissionRm.calls) != 0 {
			t.Fatalf("permission removals = %v, want none", env.permissionRm.calls)
		}
		if len(env.kbAccess.restrictedCalls) != 0 {
			t.Fatalf("restricted checks = %v, want none in personal scope", env.kbAccess.restrictedCalls)
		}
	})

	t.Run("workspace delete removes permission rows", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "ws_1")
		env.lookup.byID["docs_1"] = &app.DocumentRecord{ID: "docs_1"}
		env.deleter.deleted = 1
		ctx := kernel.WithActorContext(context.Background(), actor)
		resp, err := env.handler.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_1"}))
		requireNoConnectError(t, err)
		if resp.Msg.GetDeleted() != 1 {
			t.Fatalf("deleted = %d, want 1", resp.Msg.GetDeleted())
		}
		if len(env.permissionRm.calls) != 1 {
			t.Fatalf("permission removals = %d, want 1", len(env.permissionRm.calls))
		}
		rm := env.permissionRm.calls[0]
		if rm.workspaceID != "ws_1" || rm.resourceType != app.ResourceTypeDocument ||
			!reflect.DeepEqual(rm.resourceIDs, []string{"docs_1"}) {
			t.Fatalf("removal = %+v", rm)
		}
	})

	t.Run("missing document is not found and does not delete", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		ctx := kernel.WithActorContext(context.Background(), actor)
		_, err := env.handler.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_missing"}))
		connErr := requireConnectCode(t, err, connect.CodeNotFound)
		if connErr.Message() != "Document not found" {
			t.Fatalf("message = %q", connErr.Message())
		}
		if len(env.deleter.calls) != 0 {
			t.Fatalf("deleter calls = %v, want none", env.deleter.calls)
		}
	})

	t.Run("restricted knowledge base blocks delete", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "ws_1")
		env.lookup.byID["docs_1"] = &app.DocumentRecord{ID: "docs_1"}
		env.kbAccess.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")
		ctx := kernel.WithActorContext(context.Background(), actor)
		_, err := env.handler.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_1"}))
		connErr := requireConnectCode(t, err, connect.CodePermissionDenied)
		if connErr.Message() != "Only knowledge base managers can view this document" {
			t.Fatalf("message = %q", connErr.Message())
		}
		if len(env.deleter.calls) != 0 {
			t.Fatalf("deleter calls = %v, want none", env.deleter.calls)
		}
	})

	t.Run("empty id invalid", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		ctx := kernel.WithActorContext(context.Background(), actor)
		_, err := env.handler.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
}

func TestDeleteDocumentsHandlerBatch(t *testing.T) {
	t.Run("dedupes, deletes each and cleans permissions", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "ws_1")
		env.lookup.byIDs = []*app.DocumentRecord{{ID: "docs_1"}, {ID: "docs_2"}}
		env.deleter.deleted = 1
		ctx := kernel.WithActorContext(context.Background(), actor)
		resp, err := env.handler.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
			Ids: []string{"docs_1", "docs_2", "docs_1"},
		}))
		requireNoConnectError(t, err)
		if resp.Msg.GetDeleted() != 2 {
			t.Fatalf("deleted = %d, want 2", resp.Msg.GetDeleted())
		}
		if !reflect.DeepEqual(env.lookup.findIDsCalls, [][]string{{"docs_1", "docs_2"}}) {
			t.Fatalf("findByIDs calls = %v", env.lookup.findIDsCalls)
		}
		if !reflect.DeepEqual(env.deleter.calls, []string{"docs_1", "docs_2"}) {
			t.Fatalf("deleter calls = %v", env.deleter.calls)
		}
		if len(env.permissionRm.calls) != 1 ||
			!reflect.DeepEqual(env.permissionRm.calls[0].resourceIDs, []string{"docs_1", "docs_2"}) {
			t.Fatalf("removal calls = %+v", env.permissionRm.calls)
		}
	})

	t.Run("missing member fails before any deletion", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		env.lookup.byIDs = []*app.DocumentRecord{{ID: "docs_1"}}
		ctx := kernel.WithActorContext(context.Background(), actor)
		_, err := env.handler.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
			Ids: []string{"docs_1", "docs_missing"},
		}))
		connErr := requireConnectCode(t, err, connect.CodeNotFound)
		if connErr.Message() != "One or more documents were not found or are not accessible" {
			t.Fatalf("message = %q", connErr.Message())
		}
		if len(env.deleter.calls) != 0 {
			t.Fatalf("deleter calls = %v, want none", env.deleter.calls)
		}
	})

	t.Run("empty list returns zero", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		ctx := kernel.WithActorContext(context.Background(), actor)
		resp, err := env.handler.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{}))
		requireNoConnectError(t, err)
		if resp.Msg.GetDeleted() != 0 {
			t.Fatalf("deleted = %d, want 0", resp.Msg.GetDeleted())
		}
		if len(env.lookup.findIDsCalls) != 0 || len(env.deleter.calls) != 0 {
			t.Fatalf("unexpected calls: lookup=%v deleter=%v", env.lookup.findIDsCalls, env.deleter.calls)
		}
	})

	t.Run("empty element invalid", func(t *testing.T) {
		env := newDocumentWriteTestEnv()
		actor := mustTestActor(t, "user_1", "")
		ctx := kernel.WithActorContext(context.Background(), actor)
		_, err := env.handler.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
			Ids: []string{"docs_1", ""},
		}))
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	})
}

func TestMapAppError(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		code    connect.Code
		message string
	}{
		{name: "bad request", err: app.NewBadRequestError("DOCUMENT_PARENT_SELF"), code: connect.CodeInvalidArgument, message: "DOCUMENT_PARENT_SELF"},
		{name: "not found", err: app.NewNotFoundError("Document not found"), code: connect.CodeNotFound, message: "Document not found"},
		{name: "forbidden", err: app.NewForbiddenError("Only knowledge base managers can view this document"), code: connect.CodePermissionDenied, message: "Only knowledge base managers can view this document"},
		{name: "unauthenticated", err: app.NewUnauthenticatedError("token expired"), code: connect.CodeUnauthenticated, message: "authentication required"},
		{name: "conflict", err: app.NewConflictError("Document has been updated by another session"), code: connect.CodeAborted, message: "Document has been updated by another session"},
		{name: "precondition", err: app.NewPreconditionFailedError("live room unavailable"), code: connect.CodeFailedPrecondition, message: "live room unavailable"},
		{name: "internal", err: app.NewInternalError(errors.New("SQLSTATE 23505 secret")), code: connect.CodeInternal, message: "internal error"},
		{name: "canceled", err: context.Canceled, code: connect.CodeCanceled, message: "request canceled"},
		{name: "deadline", err: context.DeadlineExceeded, code: connect.CodeDeadlineExceeded, message: "request deadline exceeded"},
		{name: "store fallback", err: store.ErrConflict, code: connect.CodeAlreadyExists, message: "knowledge base resource already exists"},
		{name: "unknown fallback", err: errors.New("raw driver message"), code: connect.CodeInternal, message: "internal error"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mapped := mapAppError(tc.err)
			connErr := requireConnectCode(t, mapped, tc.code)
			if connErr.Message() != tc.message {
				t.Fatalf("message = %q, want %q", connErr.Message(), tc.message)
			}
			if strings.Contains(connErr.Message(), "23505") || strings.Contains(connErr.Message(), "driver") {
				t.Fatalf("message leaked underlying detail: %q", connErr.Message())
			}
		})
	}
}

func documentSaveSource(value knowledgev1.DocumentHistorySaveSource) *knowledgev1.DocumentHistorySaveSource {
	return &value
}
