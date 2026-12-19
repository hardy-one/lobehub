package api

import (
	"context"
	"encoding/json"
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

func TestDocumentQueryHandlerRequiresActor(t *testing.T) {
	cases := []struct {
		name    string
		context func() context.Context
	}{
		{name: "missing actor", context: func() context.Context { return context.Background() }},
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
				"QueryDocuments": func() error {
					_, err := handler.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
					return err
				},
				"GetFolderBreadcrumb": func() error {
					_, err := handler.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "root"}))
					return err
				},
				"SaveDocumentHistory": func() error {
					_, err := handler.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
						DocumentId: "doc_1",
						EditorData: "{}",
						SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
					}))
					return err
				},
				"SnapshotPageVersion": func() error {
					_, err := handler.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
						DocumentId: "doc_1",
						SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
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
			if len(*docSeen) != 0 || len(*histSeen) != 0 || docFake.queryCalls != 0 ||
				docFake.breadcrumbCalls != 0 || docFake.canEditCalls != 0 || histFake.createCalls != 0 {
				t.Fatalf("store constructed for unauthenticated actor")
			}
		})
	}
}

func TestDocumentQueryHandlerQueryDocumentsMappingAndErrors(t *testing.T) {
	ctx := context.Background()
	doc := &fakeDocumentStore{}
	handler, docSeen, _ := newDocumentFakeHandler(doc, &fakeDocumentHistoryStore{})
	reqCtx := kernel.WithActorContext(ctx, mustTestActor(t, "user_1", "ws_1"))

	updatedAt := time.Date(2026, 6, 1, 11, 0, 0, 0, time.UTC)
	createdAt := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	doc.queryResult = store.QueryDocumentsResult{
		Items: []*store.DocumentRecord{
			{
				ID: "doc_1", ParentID: "folder_1", FileID: "file_1", FileType: "text/markdown",
				UserID: "user_1", WorkspaceID: "ws_1", Visibility: "public",
				Title: "Alpha", Filename: "alpha.md", Source: "https://example.test",
				SourceType: "api", ClientID: "client_1", Slug: "alpha",
				TotalCharCount: 3, TotalLineCount: 1,
				Metadata:   map[string]any{"k": "v"},
				AccessedAt: updatedAt, CreatedAt: createdAt, UpdatedAt: updatedAt,
			},
			{ID: "doc_2", UserID: "user_1", Visibility: "private", Title: "Beta",
				AccessedAt: updatedAt, CreatedAt: createdAt, UpdatedAt: updatedAt},
		},
		Total: 5,
	}

	creator := knowledgev1.DocumentQueryCreator_DOCUMENT_QUERY_CREATOR_SELF
	current := int32(1)
	pageSize := int32(2)
	sortBy := knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_TITLE
	standalone := true
	resp, err := handler.QueryDocuments(reqCtx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{
		Creator:        &creator,
		Current:        &current,
		FileTypes:      []string{"text/markdown"},
		PageSize:       &pageSize,
		SortBy:         &sortBy,
		SourceTypes:    []string{"api", "web"},
		StandaloneOnly: &standalone,
	}))
	if err != nil {
		t.Fatalf("QueryDocuments: %v", err)
	}
	if len(*docSeen) != 1 || (*docSeen)[0].UserID != "user_1" ||
		(*docSeen)[0].WorkspaceID == nil || *(*docSeen)[0].WorkspaceID != "ws_1" {
		t.Fatalf("document store opts = %+v", *docSeen)
	}
	params := doc.queryParams
	if params.Creator != store.DocumentQueryCreatorSelf ||
		params.Current == nil || *params.Current != 1 ||
		params.PageSize == nil || *params.PageSize != 2 ||
		params.SortBy != store.DocumentQuerySortByTitle ||
		len(params.FileTypes) != 1 || params.FileTypes[0] != "text/markdown" ||
		len(params.SourceTypes) != 2 || params.SourceTypes[1] != "web" ||
		!params.StandaloneOnly || params.Offset != nil || params.ParentID.Set ||
		params.Keyword != "" || len(params.ExcludeKnowledgeBaseIDs) != 0 {
		t.Fatalf("query params = %+v", params)
	}
	if resp.Msg.GetTotal() != 5 || len(resp.Msg.GetItems()) != 2 {
		t.Fatalf("query response = %+v", resp.Msg)
	}
	first := resp.Msg.GetItems()[0]
	if first.GetId() != "doc_1" || first.GetTitle() != "Alpha" || first.GetParentId() != "folder_1" ||
		first.GetFileId() != "file_1" || first.GetFileType() != "text/markdown" ||
		first.GetUserId() != "user_1" || first.GetWorkspaceId() != "ws_1" ||
		first.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC ||
		first.GetFilename() != "alpha.md" || first.GetSource() != "https://example.test" ||
		first.GetSourceType() != "api" || first.GetClientId() != "client_1" ||
		first.GetSlug() != "alpha" || first.GetTotalCharCount() != 3 ||
		first.GetTotalLineCount() != 1 ||
		first.GetMetadata().AsMap()["k"] != "v" ||
		!first.GetCreatedAt().AsTime().Equal(createdAt) ||
		!first.GetUpdatedAt().AsTime().Equal(updatedAt) {
		t.Fatalf("first mapped document = %+v", first)
	}
	if first.Content != nil || first.EditorData != nil || first.Pages != nil {
		t.Fatalf("summary projection should leave body columns unset: %+v", first)
	}

	// Defaults: all optional fields unset maps to zero params; personal scope
	// builds a nil workspace.
	doc.queryResult = store.QueryDocumentsResult{}
	doc.queryParams = store.QueryDocumentsParams{}
	personalCtx := kernel.WithActorContext(ctx, mustTestActor(t, "user_1", ""))
	if _, err := handler.QueryDocuments(personalCtx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{})); err != nil {
		t.Fatalf("QueryDocuments defaults: %v", err)
	}
	if len(*docSeen) != 2 || (*docSeen)[1].WorkspaceID != nil {
		t.Fatalf("personal store opts = %+v", *docSeen)
	}
	if doc.queryParams.Creator != "" || doc.queryParams.Current != nil || doc.queryParams.PageSize != nil ||
		doc.queryParams.SortBy != "" || len(doc.queryParams.FileTypes) != 0 ||
		len(doc.queryParams.SourceTypes) != 0 || doc.queryParams.StandaloneOnly {
		t.Fatalf("default query params = %+v", doc.queryParams)
	}
	if len(resp.Msg.GetItems()) == 0 {
		t.Fatal("expected non-nil mapped items slice")
	}

	// Validation errors never hit the store.
	before := doc.queryCalls
	badCreator := knowledgev1.DocumentQueryCreator_DOCUMENT_QUERY_CREATOR_UNSPECIFIED
	badSort := knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_UNSPECIFIED
	neg := int32(-1)
	tooBig := int32(101)
	cases := []struct {
		name string
		req  *knowledgev1.QueryDocumentsRequest
	}{
		{"unspecified creator", &knowledgev1.QueryDocumentsRequest{Creator: &badCreator}},
		{"unknown creator", &knowledgev1.QueryDocumentsRequest{Creator: knowledgev1.DocumentQueryCreator(99).Enum()}},
		{"unknown sortBy", &knowledgev1.QueryDocumentsRequest{SortBy: &badSort}},
		{"negative current", &knowledgev1.QueryDocumentsRequest{Current: &neg}},
		{"negative pageSize", &knowledgev1.QueryDocumentsRequest{PageSize: &neg}},
		{"pageSize over 100", &knowledgev1.QueryDocumentsRequest{PageSize: &tooBig}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := handler.QueryDocuments(reqCtx, connect.NewRequest(tc.req))
			requireConnectCode(t, err, connect.CodeInvalidArgument)
		})
	}
	if doc.queryCalls != before {
		t.Fatalf("store called on invalid input: %d -> %d", before, doc.queryCalls)
	}

	// Store errors map without leaking SQL.
	doc.queryErr = fmt.Errorf("knowledge/store: query: %w", errors.New("SQLSTATE 42P01 secret bound topsecret"))
	_, err = handler.QueryDocuments(reqCtx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	connectErr := requireConnectCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" || strings.Contains(connectErr.Message(), "SQLSTATE") {
		t.Fatalf("sanitized message = %q", connectErr.Message())
	}
	doc.queryErr = store.ErrInvalidInput
	_, err = handler.QueryDocuments(reqCtx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	doc.queryErr = context.Canceled
	_, err = handler.QueryDocuments(reqCtx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	requireConnectCode(t, err, connect.CodeCanceled)
}

func TestDocumentQueryHandlerBreadcrumbMappingAndErrors(t *testing.T) {
	ctx := kernel.WithActorContext(context.Background(), mustTestActor(t, "user_1", "ws_1"))
	doc := &fakeDocumentStore{
		breadcrumbs: []store.FolderBreadcrumbItem{
			{ID: "root", Name: "Root", Slug: "root"},
			{ID: "child", Name: "child.md", Slug: "child"},
		},
	}
	handler, _, _ := newDocumentFakeHandler(doc, &fakeDocumentHistoryStore{})

	resp, err := handler.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "docs_child"}))
	if err != nil {
		t.Fatalf("GetFolderBreadcrumb: %v", err)
	}
	if doc.gotSlug != "docs_child" || len(resp.Msg.GetItems()) != 2 {
		t.Fatalf("breadcrumb slug/items = %q/%+v", doc.gotSlug, resp.Msg.GetItems())
	}
	items := resp.Msg.GetItems()
	if items[0].GetId() != "root" || items[0].GetName() != "Root" || items[0].GetSlug() != "root" ||
		items[1].GetId() != "child" || items[1].GetName() != "child.md" || items[1].GetSlug() != "child" {
		t.Fatalf("breadcrumb items = %+v", items)
	}

	if _, err := handler.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{})); err == nil {
		t.Fatal("expected invalid argument for empty slug")
	} else {
		requireConnectCode(t, err, connect.CodeInvalidArgument)
	}

	doc.breadcrumbs = nil
	_, err = handler.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "missing"}))
	connectErr := requireConnectCode(t, err, connect.CodeNotFound)
	if connectErr.Message() != "document not found" {
		t.Fatalf("not found message = %q", connectErr.Message())
	}

	doc.breadcrumbErr = fmt.Errorf("knowledge/store: breadcrumb: %w", errors.New("SQLSTATE 42P01 secret"))
	_, err = handler.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "docs_1"}))
	connectErr = requireConnectCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" {
		t.Fatalf("sanitized message = %q", connectErr.Message())
	}
}

func TestDocumentHistoryWriteHandlerSaveMappingAndErrors(t *testing.T) {
	ctx := kernel.WithActorContext(context.Background(), mustTestActor(t, "user_1", "ws_1"))
	savedAt := time.Date(2026, 6, 1, 12, 30, 0, 0, time.UTC)
	hist := &fakeDocumentHistoryStore{
		createResult: &store.DocumentHistorySaveResult{ID: "hist_new", SavedAt: savedAt},
	}
	handler, _, histSeen := newDocumentFakeHandler(&fakeDocumentStore{}, hist)

	editorJSON := `{"root":{"type":"root","children":[` +
		`{"type":"diff","diffType":"add","children":[{"type":"text","text":"gone"}]},` +
		`{"type":"paragraph","children":[{"type":"text","text":"kept"}]}]}}`
	lockOwner := "lock_1"
	resp, err := handler.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId:  "doc_1",
		EditorData:  editorJSON,
		LockOwnerId: &lockOwner,
		SaveSource:  knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE,
	}))
	if err != nil {
		t.Fatalf("SaveDocumentHistory: %v", err)
	}
	if len(*histSeen) != 1 || (*histSeen)[0].UserID != "user_1" ||
		(*histSeen)[0].WorkspaceID == nil || *(*histSeen)[0].WorkspaceID != "ws_1" {
		t.Fatalf("history store opts = %+v", *histSeen)
	}
	input := hist.createInput
	if input.DocumentID != "doc_1" || input.SaveSource != store.DocumentHistorySaveSourceAutosave ||
		!input.SavedAt.Equal(fixedDocumentNow) || input.BreakAutosaveWindow ||
		input.OperationID != nil || input.AgentID != nil || len(input.EditorIDs) != 0 {
		t.Fatalf("create history input = %+v", input)
	}
	root := input.EditorData.(map[string]any)["root"].(map[string]any)
	children := root["children"].([]any)
	if len(children) != 1 {
		t.Fatalf("normalized children = %#v", children)
	}
	paragraph := children[0].(map[string]any)
	if paragraph["type"] != "paragraph" {
		t.Fatalf("normalized child = %#v", paragraph)
	}
	if resp.Msg.GetHistoryId() != "hist_new" || !resp.Msg.GetSavedAt().AsTime().Equal(savedAt) {
		t.Fatalf("save response = %+v", resp.Msg)
	}

	// All five known save sources are accepted; UNSPECIFIED/unknown rejected.
	for _, tc := range []struct {
		value knowledgev1.DocumentHistorySaveSource
		want  store.DocumentHistorySaveSource
	}{
		{knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE, store.DocumentHistorySaveSourceAutosave},
		{knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL, store.DocumentHistorySaveSourceManual},
		{knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE, store.DocumentHistorySaveSourceRestore},
		{knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM, store.DocumentHistorySaveSourceSystem},
		{knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_LLM_CALL, store.DocumentHistorySaveSourceLLMCall},
	} {
		hist.createResult = &store.DocumentHistorySaveResult{ID: string(tc.want), SavedAt: savedAt}
		if _, err := handler.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
			DocumentId: "doc_1", EditorData: "{}", SaveSource: tc.value,
		})); err != nil {
			t.Fatalf("SaveDocumentHistory(%s): %v", tc.want, err)
		}
		if hist.createInput.SaveSource != tc.want {
			t.Fatalf("save source = %q, want %q", hist.createInput.SaveSource, tc.want)
		}
	}

	// Validation errors never hit the store.
	before := hist.createCalls
	badRequests := map[string]*knowledgev1.SaveDocumentHistoryRequest{
		"missing documentId": {EditorData: "{}", SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL},
		"invalid json":       {DocumentId: "doc_1", EditorData: "{", SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL},
		"empty editorData":   {DocumentId: "doc_1", SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL},
		"unspecified source": {DocumentId: "doc_1", EditorData: "{}"},
		"unknown source": {
			DocumentId: "doc_1", EditorData: "{}",
			SaveSource: knowledgev1.DocumentHistorySaveSource(99),
		},
		"editorData too long": {
			DocumentId: "doc_1", EditorData: strings.Repeat("a", maxDocumentEditorDataChars+1),
			SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
		},
	}
	for name, req := range badRequests {
		t.Run(name, func(t *testing.T) {
			_, err := handler.SaveDocumentHistory(ctx, connect.NewRequest(req))
			requireConnectCode(t, err, connect.CodeInvalidArgument)
		})
	}
	if hist.createCalls != before {
		t.Fatalf("store called on invalid input")
	}

	// Store errors: missing/invisible -> NotFound; SQL errors sanitized.
	hist.createErr = store.ErrDocumentNotFound
	_, err = handler.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "doc_1", EditorData: "{}",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	connectErr := requireConnectCode(t, err, connect.CodeNotFound)
	if connectErr.Message() != "document not found" {
		t.Fatalf("not found message = %q", connectErr.Message())
	}
	hist.createErr = fmt.Errorf("knowledge/store: create: %w", errors.New("SQLSTATE 23505 bound value"))
	_, err = handler.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "doc_1", EditorData: "{}",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	connectErr = requireConnectCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" || strings.Contains(connectErr.Message(), "SQLSTATE") {
		t.Fatalf("sanitized message = %q", connectErr.Message())
	}
	hist.createErr = nil
	hist.createResult = nil
	_, err = handler.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "doc_1", EditorData: "{}",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	requireConnectCode(t, err, connect.CodeInternal)
}

func TestDocumentHistoryWriteHandlerSnapshotMappingAndErrors(t *testing.T) {
	ctx := kernel.WithActorContext(context.Background(), mustTestActor(t, "user_1", "ws_1"))
	doc := &fakeDocumentStore{record: &store.DocumentRecord{ID: "doc_1"}, canEdit: true}
	handler, docSeen, _ := newDocumentFakeHandler(doc, &fakeDocumentHistoryStore{})

	resp, err := handler.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "doc_1",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	if err != nil {
		t.Fatalf("SnapshotPageVersion: %v", err)
	}
	if resp.Msg.GetRecorded() {
		t.Fatal("native has no live room; recorded must be false")
	}
	if len(*docSeen) != 1 || (*docSeen)[0].UserID != "user_1" ||
		(*docSeen)[0].WorkspaceID == nil || *(*docSeen)[0].WorkspaceID != "ws_1" {
		t.Fatalf("document store opts = %+v", *docSeen)
	}
	if doc.calls != 1 || doc.gotID != "doc_1" || doc.canEditCalls != 1 || doc.canEditDoc != "doc_1" ||
		doc.canEditAddr.UserID != "user_1" || doc.canEditAddr.WorkspaceID != "ws_1" {
		t.Fatalf("snapshot calls = %+v", doc)
	}

	// Missing/invisible document -> NotFound before edit resolution.
	doc.record = nil
	_, err = handler.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "missing",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	connectErr := requireConnectCode(t, err, connect.CodeNotFound)
	if connectErr.Message() != "document not found" {
		t.Fatalf("not found message = %q", connectErr.Message())
	}
	if doc.canEditCalls != 1 {
		t.Fatalf("edit access resolved for missing doc")
	}

	// Visible but not editable -> PermissionDenied with baseline message.
	doc.record = &store.DocumentRecord{ID: "doc_1"}
	doc.canEdit = false
	_, err = handler.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "doc_1",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	connectErr = requireConnectCode(t, err, connect.CodePermissionDenied)
	if connectErr.Message() != "No permission to edit this page" {
		t.Fatalf("permission denied message = %q", connectErr.Message())
	}

	// Edit-access SQL errors are sanitized.
	doc.canEditErr = fmt.Errorf("knowledge/wiring: load: %w", errors.New("SQLSTATE 42P01 secret_table"))
	_, err = handler.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "doc_1",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	connectErr = requireConnectCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" || strings.Contains(connectErr.Message(), "SQLSTATE") {
		t.Fatalf("sanitized message = %q", connectErr.Message())
	}
	doc.canEditErr = nil

	// Validation errors happen before store access.
	doc.record = &store.DocumentRecord{ID: "doc_1"}
	doc.canEdit = true
	before := doc.calls
	invalid := map[string]*knowledgev1.SnapshotPageVersionRequest{
		"missing documentId": {
			SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
		},
		"unspecified saveSource": {DocumentId: "doc_1"},
		"autosave rejected": {
			DocumentId: "doc_1",
			SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE,
		},
		"system rejected": {
			DocumentId: "doc_1",
			SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM,
		},
		"unknown rejected": {
			DocumentId: "doc_1",
			SaveSource: knowledgev1.DocumentHistorySaveSource(99),
		},
	}
	for name, req := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := handler.SnapshotPageVersion(ctx, connect.NewRequest(req))
			requireConnectCode(t, err, connect.CodeInvalidArgument)
		})
	}
	if doc.calls != before {
		t.Fatalf("store called on invalid snapshot request")
	}

	// Personal actor: store scope is nil workspace and edit resolver sees
	// empty workspace.
	personalDoc := &fakeDocumentStore{record: &store.DocumentRecord{ID: "doc_p"}, canEdit: true}
	personalHandler, personalSeen, _ := newDocumentFakeHandler(personalDoc, &fakeDocumentHistoryStore{})
	personalCtx := kernel.WithActorContext(context.Background(), mustTestActor(t, "user_1", ""))
	if _, err := personalHandler.SnapshotPageVersion(personalCtx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "doc_p",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	})); err != nil {
		t.Fatalf("SnapshotPageVersion personal: %v", err)
	}
	if len(*personalSeen) != 1 || (*personalSeen)[0].WorkspaceID != nil ||
		personalDoc.canEditAddr.WorkspaceID != "" || personalDoc.canEditAddr.UserID != "user_1" {
		t.Fatalf("personal snapshot scope = %+v / %+v", *personalSeen, personalDoc.canEditAddr)
	}

	// Sanity check the JSON helper shape used by the editor fixture.
	var decoded map[string]any
	if err := json.Unmarshal([]byte(`{"root":{}}`), &decoded); err != nil || decoded["root"] == nil {
		t.Fatalf("json fixture invalid: %v", err)
	}
	_ = timestamppb.Now
	_ = app.Actor{}
}
