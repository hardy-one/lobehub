package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type fakeDocumentStore struct {
	opts   store.DocumentStoreOptions
	record *store.DocumentRecord
	err    error
	calls  int
	gotID  string

	queryResult store.QueryDocumentsResult
	queryErr    error
	queryCalls  int
	queryParams store.QueryDocumentsParams

	breadcrumbs     []store.FolderBreadcrumbItem
	breadcrumbErr   error
	breadcrumbCalls int
	gotSlug         string

	canEdit      bool
	canEditErr   error
	canEditCalls int
	canEditDoc   string
	canEditAddr  app.Actor
}

func (f *fakeDocumentStore) FindByIDFull(_ context.Context, id string) (*store.DocumentRecord, error) {
	f.calls++
	f.gotID = id
	return f.record, f.err
}

func (f *fakeDocumentStore) FindByIDs(_ context.Context, _ []string) ([]*store.DocumentRecord, error) {
	return nil, f.err
}

func (f *fakeDocumentStore) QueryDocuments(
	_ context.Context,
	params store.QueryDocumentsParams,
) (store.QueryDocumentsResult, error) {
	f.queryCalls++
	f.queryParams = params
	return f.queryResult, f.queryErr
}

func (f *fakeDocumentStore) FolderBreadcrumb(
	_ context.Context,
	slugOrID string,
) ([]store.FolderBreadcrumbItem, error) {
	f.breadcrumbCalls++
	f.gotSlug = slugOrID
	return f.breadcrumbs, f.breadcrumbErr
}

func (f *fakeDocumentStore) SetVisibility(_ context.Context, id string, visibility string) ([]string, error) {
	f.calls++
	f.gotID = id
	if f.err != nil {
		return nil, f.err
	}
	if f.record != nil {
		f.record.Visibility = visibility
	}
	return []string{id}, nil
}

func (f *fakeDocumentStore) TransferTo(
	_ context.Context,
	documentID string,
	_ *string,
	_ string,
	_ *string,
	_ bool,
) ([]string, error) {
	f.calls++
	f.gotID = documentID
	if f.err != nil {
		return nil, f.err
	}
	return []string{documentID}, nil
}

type fakeDocumentHistoryStore struct {
	opts store.DocumentHistoryStoreOptions

	historyItem *store.DocumentHistoryItem
	getErr      error
	getCalls    int
	gotDocument string
	gotHistory  string
	getOpts     []store.DocumentHistoryAccessOptions

	listResult store.ListDocumentHistoryResult
	listErr    error
	listCalls  int
	listInput  store.ListDocumentHistoryInput
	listOpts   []store.DocumentHistoryAccessOptions

	compareResult store.CompareDocumentHistoryItemsResult
	compareErr    error
	compareCalls  int
	gotFrom       string
	gotTo         string
	compareOpts   []store.DocumentHistoryAccessOptions

	createResult *store.DocumentHistorySaveResult
	createErr    error
	createCalls  int
	createInput  store.CreateDocumentHistoryInput
}

func (f *fakeDocumentHistoryStore) CreateHistory(
	_ context.Context,
	input store.CreateDocumentHistoryInput,
) (*store.DocumentHistorySaveResult, error) {
	f.createCalls++
	f.createInput = input
	return f.createResult, f.createErr
}

func (f *fakeDocumentHistoryStore) GetHistory(_ context.Context, documentID string, historyID string, options ...store.DocumentHistoryAccessOptions) (*store.DocumentHistoryItem, error) {
	f.getCalls++
	f.gotDocument = documentID
	f.gotHistory = historyID
	f.getOpts = append(f.getOpts, options...)
	return f.historyItem, f.getErr
}

func (f *fakeDocumentHistoryStore) GetHistoryItems(_ context.Context, documentID string, fromHistoryID string, toHistoryID string, options ...store.DocumentHistoryAccessOptions) (store.CompareDocumentHistoryItemsResult, error) {
	f.compareCalls++
	f.gotDocument = documentID
	f.gotFrom = fromHistoryID
	f.gotTo = toHistoryID
	f.compareOpts = append(f.compareOpts, options...)
	return f.compareResult, f.compareErr
}

func (f *fakeDocumentHistoryStore) ListHistory(_ context.Context, input store.ListDocumentHistoryInput, options ...store.DocumentHistoryAccessOptions) (store.ListDocumentHistoryResult, error) {
	f.listCalls++
	f.listInput = input
	f.listOpts = append(f.listOpts, options...)
	return f.listResult, f.listErr
}

var fixedDocumentNow = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func newDocumentFakeHandler(doc *fakeDocumentStore, hist *fakeDocumentHistoryStore) (*KnowledgeBaseHandler, *[]store.DocumentStoreOptions, *[]store.DocumentHistoryStoreOptions) {
	var docSeen []store.DocumentStoreOptions
	var histSeen []store.DocumentHistoryStoreOptions
	handler := &KnowledgeBaseHandler{
		newStore: func(_ *sql.DB, _ store.KnowledgeBaseStoreOptions) knowledgeBaseStore {
			return &fakeKnowledgeBaseStore{}
		},
		newDocumentStore: func(_ *sql.DB, opts store.DocumentStoreOptions) documentStore {
			docSeen = append(docSeen, opts)
			doc.opts = opts
			return doc
		},
		newHistoryStore: func(_ *sql.DB, opts store.DocumentHistoryStoreOptions) documentHistoryStore {
			histSeen = append(histSeen, opts)
			hist.opts = opts
			return hist
		},
		now: func() time.Time { return fixedDocumentNow },
		canEditDocumentPage: func(_ context.Context, actor app.Actor, documentID string) (bool, error) {
			doc.canEditCalls++
			doc.canEditAddr = actor
			doc.canEditDoc = documentID
			return doc.canEdit, doc.canEditErr
		},
	}
	return handler, &docSeen, &histSeen
}

func anonymousTestActor(t *testing.T) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext anonymous: %v", err)
	}
	return actor
}

func TestDocumentHandlerGetDocumentScopingAndMapping(t *testing.T) {
	ctx := context.Background()
	createdAt := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(time.Hour)
	accessedAt := createdAt.Add(2 * time.Hour)
	content := "full body"
	record := store.DocumentRecord{
		ID:               "doc_1",
		KnowledgeBaseID:  "kb_1",
		ParentID:         "folder_1",
		FileID:           "file_1",
		FileType:         "article",
		UserID:           "user_1",
		WorkspaceID:      "ws_1",
		Visibility:       "public",
		Title:            "Doc title",
		Description:      "Doc description",
		Content:          &content,
		Filename:         "doc.md",
		Source:           "https://example.com/source",
		SourceType:       "web",
		ClientID:         "client_1",
		CreatedByAgentID: "agent_creator",
		Slug:             "doc-slug",
		Metadata:         map[string]any{"purpose": "test"},
		EditorData:       map[string]any{"root": map[string]any{"type": "root"}},
		Pages:            []any{map[string]any{"text": "page"}},
		TotalCharCount:   9,
		TotalLineCount:   1,
		AccessedAt:       accessedAt,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
	}
	doc := &fakeDocumentStore{record: &record}
	horiz := &fakeDocumentHistoryStore{}
	handler, docSeen, _ := newDocumentFakeHandler(doc, horiz)

	actor := mustTestActor(t, "user_1", "ws_1")
	reqCtx := kernel.WithActorContext(ctx, actor)
	resp, err := handler.GetDocument(reqCtx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_1"}))
	if err != nil {
		t.Fatalf("GetDocument: %v", err)
	}
	if len(*docSeen) != 1 {
		t.Fatalf("document store constructions = %d, want 1", len(*docSeen))
	}
	opts := (*docSeen)[0]
	if opts.UserID != "user_1" || opts.WorkspaceID == nil || *opts.WorkspaceID != "ws_1" {
		t.Fatalf("document store opts = %+v", opts)
	}
	if doc.gotID != "doc_1" {
		t.Fatalf("FindByIDFull id = %q", doc.gotID)
	}
	got := resp.Msg.GetDocument()
	if got.GetId() != "doc_1" || got.GetKnowledgeBaseId() != "kb_1" ||
		got.GetParentId() != "folder_1" || got.GetFileId() != "file_1" ||
		got.GetFileType() != "article" || got.GetUserId() != "user_1" ||
		got.GetWorkspaceId() != "ws_1" ||
		got.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC ||
		got.GetTitle() != "Doc title" || got.GetDescription() != "Doc description" ||
		got.GetContent() != "full body" || got.GetFilename() != "doc.md" ||
		got.GetSource() != "https://example.com/source" || got.GetSourceType() != "web" ||
		got.GetClientId() != "client_1" || got.GetSlug() != "doc-slug" ||
		got.GetCreatedByAgentId() != "agent_creator" ||
		got.GetTotalCharCount() != 9 || got.GetTotalLineCount() != 1 {
		t.Fatalf("mapped document = %+v", got)
	}
	if got.GetMetadata().AsMap()["purpose"] != "test" ||
		got.GetEditorData().AsMap()["root"].(map[string]any)["type"] != "root" ||
		len(got.GetPages().GetValues()) != 1 {
		t.Fatalf("mapped json = metadata:%v editor:%v pages:%v", got.GetMetadata(), got.GetEditorData(), got.GetPages())
	}
	if !got.GetCreatedAt().AsTime().Equal(createdAt) ||
		!got.GetUpdatedAt().AsTime().Equal(updatedAt) ||
		!got.GetAccessedAt().AsTime().Equal(accessedAt) {
		t.Fatalf("mapped timestamps = %v/%v/%v", got.GetCreatedAt(), got.GetUpdatedAt(), got.GetAccessedAt())
	}

	// Personal actor: workspace option is nil.
	personalDoc := &fakeDocumentStore{record: &store.DocumentRecord{ID: "doc_personal", Visibility: "private"}}
	personalHandler, personalSeen, _ := newDocumentFakeHandler(personalDoc, &fakeDocumentHistoryStore{})
	personalCtx := kernel.WithActorContext(ctx, mustTestActor(t, "user_1", ""))
	personalResp, err := personalHandler.GetDocument(personalCtx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_personal"}))
	if err != nil {
		t.Fatalf("GetDocument personal: %v", err)
	}
	if len(*personalSeen) != 1 || (*personalSeen)[0].WorkspaceID != nil {
		t.Fatalf("personal document store opts = %+v", *personalSeen)
	}
	if personalResp.Msg.GetDocument().GetContent() != "" ||
		personalResp.Msg.GetDocument().Content != nil ||
		personalResp.Msg.GetDocument().GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE {
		t.Fatalf("personal document = %+v", personalResp.Msg.GetDocument())
	}

	// Empty content is preserved as present, unlike nil/SQL NULL.
	empty := ""
	emptyDoc := &fakeDocumentStore{record: &store.DocumentRecord{ID: "doc_empty", Visibility: "public", Content: &empty}}
	emptyHandler, _, _ := newDocumentFakeHandler(emptyDoc, &fakeDocumentHistoryStore{})
	emptyResp, err := emptyHandler.GetDocument(reqCtx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_empty"}))
	if err != nil {
		t.Fatalf("GetDocument empty content: %v", err)
	}
	if emptyResp.Msg.GetDocument().Content == nil || *emptyResp.Msg.GetDocument().Content != "" {
		t.Fatalf("empty content presence = %v", emptyResp.Msg.GetDocument().Content)
	}
}

func TestDocumentHandlerGetDocumentErrors(t *testing.T) {
	doc := &fakeDocumentStore{}
	horiz := &fakeDocumentHistoryStore{}
	handler, docSeen, _ := newDocumentFakeHandler(doc, horiz)

	actorCtx := kernel.WithActorContext(context.Background(), mustTestActor(t, "user_1", "ws_1"))

	t.Run("not found", func(t *testing.T) {
		_, err := handler.GetDocument(actorCtx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "missing"}))
		connectErr := requireConnectCode(t, err, connect.CodeNotFound)
		if connectErr.Message() != "document not found" {
			t.Fatalf("message = %q", connectErr.Message())
		}
	})

	t.Run("store error is sanitized", func(t *testing.T) {
		doc.err = fmt.Errorf("knowledge/store: find: %w", errors.New("SQLSTATE 42P01 secret_table bound topsecret"))
		_, err := handler.GetDocument(actorCtx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_1"}))
		connectErr := requireConnectCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		for _, forbidden := range []string{"SQLSTATE", "secret_table", "topsecret"} {
			if strings.Contains(connectErr.Message(), forbidden) {
				t.Fatalf("message leaked %q", forbidden)
			}
		}
	})

	t.Run("context canceled maps to Canceled", func(t *testing.T) {
		doc.err = fmt.Errorf("knowledge/store: find: %w", context.Canceled)
		_, err := handler.GetDocument(actorCtx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_1"}))
		requireConnectCode(t, err, connect.CodeCanceled)
	})

	t.Run("mapping error is internal without details", func(t *testing.T) {
		doc.err = nil
		doc.record = &store.DocumentRecord{ID: "bad", Visibility: "secret-visibility"}
		_, err := handler.GetDocument(actorCtx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "bad"}))
		connectErr := requireConnectCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q", connectErr.Message())
		}
	})

	if len(*docSeen) == 0 {
		t.Fatal("expected store construction on valid actor")
	}
}

func TestDocumentHandlerHistoryMappingAndWindow(t *testing.T) {
	ctx := context.Background()
	actor := mustTestActor(t, "user_1", "ws_1")
	reqCtx := kernel.WithActorContext(ctx, actor)
	horiz := &fakeDocumentHistoryStore{}
	handler, _, histSeen := newDocumentFakeHandler(&fakeDocumentStore{}, horiz)
	wantSince := fixedDocumentNow.Add(-30 * 24 * time.Hour)

	savedAt := time.Date(2026, 5, 12, 8, 30, 0, 0, time.UTC)
	docUpdatedAt := time.Date(2026, 5, 13, 9, 0, 0, 0, time.UTC)
	horiz.listResult = store.ListDocumentHistoryResult{
		Items: []store.DocumentHistoryListItem{
			{ID: "head", IsCurrent: true, SaveSource: store.DocumentHistorySaveSourceSystem, SavedAt: docUpdatedAt, UserID: "user_1"},
			{
				ID: "hist_1", SaveSource: store.DocumentHistorySaveSourceManual, SavedAt: savedAt,
				UserID: "user_1", AgentID: stringPointer("agent_1"), EditorIDs: []string{"user_1", "user_2"},
			},
		},
		NextBeforeID:      stringPointer("hist_1"),
		NextBeforeSavedAt: &savedAt,
	}

	limit := int32(10)
	include := false
	beforeID := "hist_cursor"
	beforeAt := time.Date(2026, 5, 12, 9, 0, 0, 0, time.UTC)
	listResp, err := handler.ListDocumentHistory(reqCtx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId:     "doc_1",
		Limit:          &limit,
		IncludeCurrent: &include,
		BeforeId:       &beforeID,
		BeforeSavedAt:  timestamppb.New(beforeAt),
	}))
	if err != nil {
		t.Fatalf("ListDocumentHistory: %v", err)
	}
	if len(*histSeen) != 1 || (*histSeen)[0].UserID != "user_1" ||
		(*histSeen)[0].WorkspaceID == nil || *(*histSeen)[0].WorkspaceID != "ws_1" {
		t.Fatalf("history store opts = %+v", *histSeen)
	}
	if horiz.listInput.DocumentID != "doc_1" || horiz.listInput.Limit == nil || *horiz.listInput.Limit != 10 ||
		horiz.listInput.IncludeCurrent == nil || *horiz.listInput.IncludeCurrent ||
		horiz.listInput.BeforeID == nil || *horiz.listInput.BeforeID != "hist_cursor" ||
		horiz.listInput.BeforeSavedAt == nil || !horiz.listInput.BeforeSavedAt.Equal(beforeAt) {
		t.Fatalf("list input = %+v", horiz.listInput)
	}
	if len(horiz.listOpts) != 1 || horiz.listOpts[0].HistorySince == nil ||
		!horiz.listOpts[0].HistorySince.Equal(wantSince) {
		t.Fatalf("list options = %+v, want since %v", horiz.listOpts, wantSince)
	}
	items := listResp.Msg.GetItems()
	if len(items) != 2 {
		t.Fatalf("items len = %d", len(items))
	}
	if items[0].GetId() != "head" || !items[0].GetIsCurrent() ||
		items[0].GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM ||
		items[0].GetUserId() != "user_1" || !items[0].GetSavedAt().AsTime().Equal(docUpdatedAt) {
		t.Fatalf("head item = %+v", items[0])
	}
	if items[1].GetId() != "hist_1" || items[1].GetAgentId() != "agent_1" ||
		len(items[1].GetEditorIds()) != 2 || items[1].GetEditorIds()[1] != "user_2" ||
		items[1].GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL {
		t.Fatalf("history item = %+v", items[1])
	}
	if listResp.Msg.GetNextBeforeId() != "hist_1" || listResp.Msg.NextBeforeId == nil ||
		listResp.Msg.NextBeforeSavedAt == nil ||
		!listResp.Msg.GetNextBeforeSavedAt().AsTime().Equal(savedAt) {
		t.Fatalf("cursor = %q/%v", listResp.Msg.GetNextBeforeId(), listResp.Msg.GetNextBeforeSavedAt())
	}

	// Default list request leaves optional inputs unset.
	horiz.listResult = store.ListDocumentHistoryResult{Items: []store.DocumentHistoryListItem{}}
	if _, err := handler.ListDocumentHistory(reqCtx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_1"})); err != nil {
		t.Fatalf("ListDocumentHistory default: %v", err)
	}
	if horiz.listInput.Limit != nil || horiz.listInput.IncludeCurrent != nil ||
		horiz.listInput.BeforeID != nil || horiz.listInput.BeforeSavedAt != nil {
		t.Fatalf("default list input = %+v", horiz.listInput)
	}
	if len(horiz.listOpts) != 2 || horiz.listOpts[1].HistorySince == nil ||
		!horiz.listOpts[1].HistorySince.Equal(wantSince) {
		t.Fatalf("default list options = %+v", horiz.listOpts)
	}

	// GetDocumentHistoryItem maps head and verifies the 30-day window.
	editorData := map[string]any{"root": map[string]any{"type": "root"}}
	horiz.historyItem = &store.DocumentHistoryItem{
		EditorData: editorData,
		ID:         "head",
		IsCurrent:  true,
		SaveSource: store.DocumentHistorySaveSourceSystem,
		SavedAt:    docUpdatedAt,
	}
	getResp, err := handler.GetDocumentHistoryItem(reqCtx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
		DocumentId: "doc_1",
		HistoryId:  "head",
	}))
	if err != nil {
		t.Fatalf("GetDocumentHistoryItem: %v", err)
	}
	if horiz.gotDocument != "doc_1" || horiz.gotHistory != "head" {
		t.Fatalf("GetHistory args = %q@%q", horiz.gotDocument, horiz.gotHistory)
	}
	if len(horiz.getOpts) != 1 || horiz.getOpts[0].HistorySince == nil ||
		!horiz.getOpts[0].HistorySince.Equal(wantSince) {
		t.Fatalf("GetHistory options = %+v", horiz.getOpts)
	}
	item := getResp.Msg.GetItem()
	if item.GetId() != "head" || !item.GetIsCurrent() ||
		item.GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM ||
		!item.GetSavedAt().AsTime().Equal(docUpdatedAt) ||
		item.GetEditorData().AsMap()["root"].(map[string]any)["type"] != "root" {
		t.Fatalf("mapped history item = %+v", item)
	}

	// Compare maps both snapshots and passes the window.
	horiz.compareResult = store.CompareDocumentHistoryItemsResult{
		From: store.DocumentHistoryItem{
			EditorData: map[string]any{"v": "old"}, ID: "hist_1", IsCurrent: false,
			SaveSource: store.DocumentHistorySaveSourceManual, SavedAt: savedAt,
		},
		To: store.DocumentHistoryItem{
			EditorData: map[string]any{"v": "new"}, ID: "head", IsCurrent: true,
			SaveSource: store.DocumentHistorySaveSourceSystem, SavedAt: docUpdatedAt,
		},
	}
	compareResp, err := handler.CompareDocumentHistoryItems(reqCtx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
		DocumentId:    "doc_1",
		FromHistoryId: "hist_1",
		ToHistoryId:   "head",
	}))
	if err != nil {
		t.Fatalf("CompareDocumentHistoryItems: %v", err)
	}
	if horiz.gotDocument != "doc_1" || horiz.gotFrom != "hist_1" || horiz.gotTo != "head" {
		t.Fatalf("compare args = %q %q %q", horiz.gotDocument, horiz.gotFrom, horiz.gotTo)
	}
	if len(horiz.compareOpts) != 1 || horiz.compareOpts[0].HistorySince == nil ||
		!horiz.compareOpts[0].HistorySince.Equal(wantSince) {
		t.Fatalf("compare options = %+v", horiz.compareOpts)
	}
	if compareResp.Msg.GetFrom().GetId() != "hist_1" || compareResp.Msg.GetTo().GetId() != "head" ||
		compareResp.Msg.GetFrom().GetEditorData().AsMap()["v"] != "old" ||
		compareResp.Msg.GetTo().GetEditorData().AsMap()["v"] != "new" ||
		compareResp.Msg.GetFrom().GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL {
		t.Fatalf("compare response = from:%+v to:%+v", compareResp.Msg.GetFrom(), compareResp.Msg.GetTo())
	}
}

func TestDocumentHandlerRequestValidation(t *testing.T) {
	ctx := kernel.WithActorContext(context.Background(), mustTestActor(t, "user_1", "ws_1"))
	docFake := &fakeDocumentStore{}
	histFake := &fakeDocumentHistoryStore{}
	handler, docSeen, histSeen := newDocumentFakeHandler(docFake, histFake)

	limitZero := int32(0)
	limitNegative := int32(-1)
	beforeID := "hist_cursor"
	invalidTimestamp := &timestamppb.Timestamp{Seconds: 1, Nanos: 2_000_000_000}

	cases := []struct {
		name string
		call func() error
	}{
		{"get document nil request", func() error { _, err := handler.GetDocument(ctx, nil); return err }},
		{"get document missing id", func() error {
			_, err := handler.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{}))
			return err
		}},
		{"list history missing document id", func() error {
			_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{}))
			return err
		}},
		{"list history zero limit", func() error {
			_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_1", Limit: &limitZero}))
			return err
		}},
		{"list history negative limit", func() error {
			_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_1", Limit: &limitNegative}))
			return err
		}},
		{"list history before id without timestamp", func() error {
			_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_1", BeforeId: &beforeID}))
			return err
		}},
		{"list history timestamp without before id", func() error {
			_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_1", BeforeSavedAt: timestamppb.New(fixedDocumentNow)}))
			return err
		}},
		{"list history invalid timestamp", func() error {
			_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
				DocumentId: "doc_1", BeforeId: &beforeID, BeforeSavedAt: invalidTimestamp,
			}))
			return err
		}},
		{"get history missing document id", func() error {
			_, err := handler.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{HistoryId: "head"}))
			return err
		}},
		{"get history missing history id", func() error {
			_, err := handler.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{DocumentId: "doc_1"}))
			return err
		}},
		{"compare missing document id", func() error {
			_, err := handler.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
				FromHistoryId: "a", ToHistoryId: "b",
			}))
			return err
		}},
		{"compare missing from id", func() error {
			_, err := handler.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
				DocumentId: "doc_1", ToHistoryId: "b",
			}))
			return err
		}},
		{"compare missing to id", func() error {
			_, err := handler.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
				DocumentId: "doc_1", FromHistoryId: "a",
			}))
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireConnectCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}
	if len(*docSeen) != 0 || len(*histSeen) != 0 || docFake.calls != 0 || histFake.listCalls != 0 ||
		histFake.getCalls != 0 || histFake.compareCalls != 0 {
		t.Fatalf("stores constructed/called before validation: docs=%d hist=%d calls=%d/%d/%d/%d",
			len(*docSeen), len(*histSeen), docFake.calls, histFake.listCalls, histFake.getCalls, histFake.compareCalls)
	}
}

func TestDocumentHandlerHistoryErrors(t *testing.T) {
	ctx := kernel.WithActorContext(context.Background(), mustTestActor(t, "user_1", "ws_1"))

	cases := []struct {
		name        string
		err         error
		wantCode    connect.Code
		wantMessage string
	}{
		{
			name:        "document not found",
			err:         fmt.Errorf("knowledge/store: get history: %w", store.ErrDocumentNotFound),
			wantCode:    connect.CodeNotFound,
			wantMessage: "document not found",
		},
		{
			name:        "history not found",
			err:         fmt.Errorf("knowledge/store: get history: %w", store.ErrHistoryNotFound),
			wantCode:    connect.CodeNotFound,
			wantMessage: "document history not found",
		},
		{
			name:        "store error sanitized",
			err:         fmt.Errorf("knowledge/store: list: %w", errors.New("SQLSTATE 42P01 secret_table bound topsecret")),
			wantCode:    connect.CodeInternal,
			wantMessage: "internal error",
		},
		{
			name:        "deadline exceeded",
			err:         fmt.Errorf("knowledge/store: compare: %w", context.DeadlineExceeded),
			wantCode:    connect.CodeDeadlineExceeded,
			wantMessage: "request deadline exceeded",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/get", func(t *testing.T) {
			hist := &fakeDocumentHistoryStore{getErr: tc.err}
			handler, _, _ := newDocumentFakeHandler(&fakeDocumentStore{}, hist)
			_, err := handler.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
				DocumentId: "doc_1", HistoryId: "hist_1",
			}))
			connectErr := requireConnectCode(t, err, tc.wantCode)
			if connectErr.Message() != tc.wantMessage {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.wantMessage)
			}
			for _, forbidden := range []string{"SQLSTATE", "secret_table", "topsecret", "knowledge/store"} {
				if strings.Contains(connectErr.Message(), forbidden) {
					t.Fatalf("message leaked %q", forbidden)
				}
			}
		})
		t.Run(tc.name+"/compare", func(t *testing.T) {
			hist := &fakeDocumentHistoryStore{compareErr: tc.err}
			handler, _, _ := newDocumentFakeHandler(&fakeDocumentStore{}, hist)
			_, err := handler.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
				DocumentId: "doc_1", FromHistoryId: "a", ToHistoryId: "b",
			}))
			requireConnectCode(t, err, tc.wantCode)
		})
		t.Run(tc.name+"/list", func(t *testing.T) {
			hist := &fakeDocumentHistoryStore{listErr: tc.err}
			handler, _, _ := newDocumentFakeHandler(&fakeDocumentStore{}, hist)
			_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_1"}))
			requireConnectCode(t, err, tc.wantCode)
		})
	}

	// Invalid enum/save-source values during mapping become generic Internal.
	t.Run("invalid save source mapping", func(t *testing.T) {
		hist := &fakeDocumentHistoryStore{
			listResult: store.ListDocumentHistoryResult{
				Items: []store.DocumentHistoryListItem{{ID: "bad", SaveSource: "unknown"}},
			},
		}
		handler, _, _ := newDocumentFakeHandler(&fakeDocumentStore{}, hist)
		_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_1"}))
		connectErr := requireConnectCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q", connectErr.Message())
		}
	})
}

func TestDocumentHandlerRequiresActor(t *testing.T) {
	cases := []struct {
		name    string
		context func() context.Context
	}{
		{
			name:    "missing actor",
			context: func() context.Context { return context.Background() },
		},
		{
			name: "anonymous actor",
			context: func() context.Context {
				return kernel.WithActorContext(context.Background(), anonymousTestActor(t))
			},
		},
	}
	for _, actorCase := range cases {
		t.Run(actorCase.name, func(t *testing.T) {
			docFake := &fakeDocumentStore{}
			histFake := &fakeDocumentHistoryStore{}
			handler, docSeen, histSeen := newDocumentFakeHandler(docFake, histFake)
			ctx := actorCase.context()
			calls := map[string]func() error{
				"GetDocument": func() error {
					_, err := handler.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_1"}))
					return err
				},
				"ListDocumentHistory": func() error {
					_, err := handler.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_1"}))
					return err
				},
				"GetDocumentHistoryItem": func() error {
					_, err := handler.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{DocumentId: "doc_1", HistoryId: "head"}))
					return err
				},
				"CompareDocumentHistoryItems": func() error {
					_, err := handler.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
						DocumentId: "doc_1", FromHistoryId: "a", ToHistoryId: "b",
					}))
					return err
				},
			}
			for name, call := range calls {
				t.Run(name, func(t *testing.T) {
					connectErr := requireConnectCode(t, call(), connect.CodeUnauthenticated)
					if connectErr.Message() != "authentication required" {
						t.Fatalf("message = %q", connectErr.Message())
					}
				})
			}
			if len(*docSeen) != 0 || len(*histSeen) != 0 || docFake.calls != 0 ||
				histFake.listCalls != 0 || histFake.getCalls != 0 || histFake.compareCalls != 0 {
				t.Fatalf("store constructed/called without actor")
			}
		})
	}
}
