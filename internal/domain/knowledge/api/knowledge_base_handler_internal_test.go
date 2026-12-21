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

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type fakeKnowledgeBaseStore struct {
	opts store.KnowledgeBaseStoreOptions

	record    *store.KnowledgeBaseRecord
	findErr   error
	records   []store.KnowledgeBaseRecord
	queryErr  error
	queryOpts *store.KnowledgeBaseQueryOptions

	createRec   *store.KnowledgeBaseRecord
	createInput *store.CreateKnowledgeBaseInput
	createErr   error

	updateAffected int64
	updatePatch    *store.KnowledgeBaseUpdate
	updateErr      error

	deleteAffected int64
	deleteErr      error
	deletedIDs     []string

	addRecords []store.KnowledgeBaseFileRecord
	addIDs     []string
	addErr     error

	removeCount int64
	removeIDs   []string
	removeErr   error

	setVisibilityCalled bool
	setVisibilityID     string
	setVisibilityValue  string
	setVisibilityErr    error

	transferCalled     bool
	transferID         string
	transferTargetWS   *string
	transferTargetUser string
	transferVisibility *string
	transferResultID   string
	transferErr        error

	copyCalled     bool
	copyID         string
	copyTargetWS   *string
	copyTargetUser string
	copyVisibility *string
	copyResultID   string
	copyErr        error

	reorderCalled bool
	reorderParams store.ReorderKnowledgeItemsParams
	reorderResult bool
	reorderErr    error

	treeHealth     store.KnowledgeTreeHealth
	treeHealthErr  error
	treeHealthID   string
	treeHealthCall bool

	repairCalled bool
	repairID     string
	repairResult int64
	repairErr    error

	agentSpaces      []store.AgentSpaceRecord
	agentSpacesErr   error
	agentSpacesCalls int
	fileUsage        int64
	fileUsageErr     error
	fileUsageCalls   int
	fileUsageID      string
	hasForeign       bool
	hasForeignErr    error
	hasForeignID     string
}

func (f *fakeKnowledgeBaseStore) FindByID(_ context.Context, _ string, _ ...store.CallerAgentVisibility) (*store.KnowledgeBaseRecord, error) {
	return f.record, f.findErr
}

func (f *fakeKnowledgeBaseStore) Query(_ context.Context, options store.KnowledgeBaseQueryOptions) ([]store.KnowledgeBaseRecord, error) {
	f.queryOpts = &options
	return f.records, f.queryErr
}

func (f *fakeKnowledgeBaseStore) Create(_ context.Context, input store.CreateKnowledgeBaseInput) (*store.KnowledgeBaseRecord, error) {
	f.createInput = &input
	if f.createErr != nil {
		return nil, f.createErr
	}
	if f.createRec != nil {
		return f.createRec, nil
	}
	return &store.KnowledgeBaseRecord{ID: "kb_generated", Name: input.Name}, nil
}

func (f *fakeKnowledgeBaseStore) Update(_ context.Context, _ string, patch store.KnowledgeBaseUpdate) (int64, error) {
	f.updatePatch = &patch
	return f.updateAffected, f.updateErr
}

func (f *fakeKnowledgeBaseStore) Delete(_ context.Context, id string) (int64, error) {
	f.deletedIDs = append(f.deletedIDs, id)
	if f.deleteErr != nil {
		return 0, f.deleteErr
	}
	if f.deleteAffected == 0 {
		return 1, nil
	}
	return f.deleteAffected, nil
}

func (f *fakeKnowledgeBaseStore) AddFilesToKnowledgeBase(_ context.Context, _ string, fileIDs []string) ([]store.KnowledgeBaseFileRecord, error) {
	f.addIDs = append([]string{}, fileIDs...)
	return f.addRecords, f.addErr
}

func (f *fakeKnowledgeBaseStore) RemoveFilesFromKnowledgeBase(_ context.Context, _ string, ids []string) (int64, error) {
	f.removeIDs = append([]string{}, ids...)
	return f.removeCount, f.removeErr
}

func (f *fakeKnowledgeBaseStore) SetVisibility(_ context.Context, id, visibility string) (bool, error) {
	f.setVisibilityCalled = true
	f.setVisibilityID = id
	f.setVisibilityValue = visibility
	return true, f.setVisibilityErr
}

func (f *fakeKnowledgeBaseStore) TransferTo(
	_ context.Context,
	id string,
	targetWorkspaceID *string,
	targetUserID string,
	targetVisibility *string,
) (string, error) {
	f.transferCalled = true
	f.transferID = id
	f.transferTargetWS = targetWorkspaceID
	f.transferTargetUser = targetUserID
	f.transferVisibility = targetVisibility
	if f.transferErr != nil {
		return "", f.transferErr
	}
	if f.transferResultID == "" {
		return id, nil
	}
	return f.transferResultID, nil
}

func (f *fakeKnowledgeBaseStore) CopyToWorkspace(
	_ context.Context,
	id string,
	targetWorkspaceID *string,
	targetUserID string,
	targetVisibility *string,
) (string, error) {
	f.copyCalled = true
	f.copyID = id
	f.copyTargetWS = targetWorkspaceID
	f.copyTargetUser = targetUserID
	f.copyVisibility = targetVisibility
	if f.copyErr != nil {
		return "", f.copyErr
	}
	if f.copyResultID == "" {
		return "kb_copied", nil
	}
	return f.copyResultID, nil
}

func (f *fakeKnowledgeBaseStore) ReorderItems(
	_ context.Context,
	params store.ReorderKnowledgeItemsParams,
) (bool, error) {
	f.reorderCalled = true
	f.reorderParams = params
	return f.reorderResult, f.reorderErr
}

func (f *fakeKnowledgeBaseStore) InspectDocumentTree(
	_ context.Context,
	knowledgeBaseID string,
) (store.KnowledgeTreeHealth, error) {
	f.treeHealthCall = true
	f.treeHealthID = knowledgeBaseID
	return f.treeHealth, f.treeHealthErr
}

func (f *fakeKnowledgeBaseStore) ReRootUnreachableDocuments(
	_ context.Context,
	knowledgeBaseID string,
) (int64, error) {
	f.repairCalled = true
	f.repairID = knowledgeBaseID
	return f.repairResult, f.repairErr
}

func (f *fakeKnowledgeBaseStore) AgentSpaces(_ context.Context) ([]store.AgentSpaceRecord, error) {
	f.agentSpacesCalls++
	return f.agentSpaces, f.agentSpacesErr
}

func (f *fakeKnowledgeBaseStore) CountFileUsage(_ context.Context, id string) (int64, error) {
	f.fileUsageCalls++
	f.fileUsageID = id
	return f.fileUsage, f.fileUsageErr
}
func (f *fakeKnowledgeBaseStore) HasForeignLinkedRows(_ context.Context, id string) (bool, error) {
	f.hasForeignID = id
	return f.hasForeign, f.hasForeignErr
}

func mustTestActor(t *testing.T, userID, workspaceID string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func newFakeHandler(fake *fakeKnowledgeBaseStore) (*KnowledgeBaseHandler, *[]store.KnowledgeBaseStoreOptions) {
	var seen []store.KnowledgeBaseStoreOptions
	handler := &KnowledgeBaseHandler{
		newStore: func(_ *sql.DB, opts store.KnowledgeBaseStoreOptions) knowledgeBaseStore {
			seen = append(seen, opts)
			fake.opts = opts
			return fake
		},
	}
	return handler, &seen
}

func stringPointer(value string) *string { return &value }

func visibilityPointer(value knowledgev1.KnowledgeBaseVisibility) *knowledgev1.KnowledgeBaseVisibility {
	return &value
}

func boolPointer(value bool) *bool { return &value }

func requireConnectCode(t *testing.T, err error, want connect.Code) *connect.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Connect error %s, got nil", want)
	}
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		t.Fatalf("expected *connect.Error, got %T: %v", err, err)
	}
	if connectErr.Code() != want {
		t.Fatalf("code = %s, want %s (message %q)", connectErr.Code(), want, connectErr.Message())
	}
	return connectErr
}

func TestKnowledgeBaseHandlerScopeAndMapping(t *testing.T) {
	ctx := context.Background()
	createdAt := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(time.Hour)
	accessedAt := createdAt.Add(2 * time.Hour)

	record := store.KnowledgeBaseRecord{
		ID:          "kb_1",
		Name:        "Docs",
		Description: "Team docs",
		Avatar:      "avatar",
		Type:        "custom",
		UserID:      "user_1",
		ClientID:    "client_1",
		IsPublic:    boolPointer(true),
		Settings:    map[string]any{"cover": "preset:blue", "theme": "dark"},
		WorkspaceID: "ws_1",
		Visibility:  "public",
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}
	fake := &fakeKnowledgeBaseStore{record: &record}
	handler, seen := newFakeHandler(fake)

	actor := mustTestActor(t, "user_1", "ws_1")
	reqCtx := kernel.WithActorContext(ctx, actor)

	t.Run("workspace scope maps to non-nil workspace pointer", func(t *testing.T) {
		resp, err := handler.GetKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_1"}))
		if err != nil {
			t.Fatalf("GetKnowledgeBase: %v", err)
		}
		if len(*seen) != 1 {
			t.Fatalf("store constructions = %d, want 1", len(*seen))
		}
		opts := (*seen)[0]
		if opts.UserID != "user_1" || opts.WorkspaceID == nil || *opts.WorkspaceID != "ws_1" {
			t.Fatalf("store opts = %+v", opts)
		}
		got := resp.Msg.GetKnowledgeBase()
		if got.GetId() != "kb_1" || got.GetName() != "Docs" ||
			got.GetDescription() != "Team docs" || got.GetAvatar() != "avatar" ||
			got.GetType() != "custom" || got.GetUserId() != "user_1" ||
			got.GetClientId() != "client_1" || !got.GetIsPublic() ||
			got.GetWorkspaceId() != "ws_1" ||
			got.GetVisibility() != knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC {
			t.Fatalf("mapped knowledge base = %+v", got)
		}
		if got.GetSettings() == nil ||
			got.GetSettings().AsMap()["cover"] != "preset:blue" ||
			got.GetSettings().AsMap()["theme"] != "dark" {
			t.Fatalf("settings = %v", got.GetSettings())
		}
		if !got.GetCreatedAt().AsTime().Equal(createdAt) ||
			!got.GetUpdatedAt().AsTime().Equal(updatedAt) ||
			!got.GetAccessedAt().AsTime().Equal(accessedAt) {
			t.Fatalf("timestamps = %v/%v/%v", got.GetCreatedAt(), got.GetUpdatedAt(), got.GetAccessedAt())
		}
	})

	t.Run("personal scope maps workspace id to nil", func(t *testing.T) {
		fake := &fakeKnowledgeBaseStore{record: &store.KnowledgeBaseRecord{ID: "kb_p", Name: "Personal", Visibility: "public"}}
		handler, seen := newFakeHandler(fake)
		personalCtx := kernel.WithActorContext(ctx, mustTestActor(t, "user_1", ""))
		if _, err := handler.GetKnowledgeBase(personalCtx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_p"})); err != nil {
			t.Fatalf("GetKnowledgeBase personal: %v", err)
		}
		opts := (*seen)[0]
		if opts.WorkspaceID != nil {
			t.Fatalf("personal workspace pointer = %q, want nil", *opts.WorkspaceID)
		}
	})

	t.Run("create maps request fields to store input", func(t *testing.T) {
		fake := &fakeKnowledgeBaseStore{createRec: &store.KnowledgeBaseRecord{ID: "kb_new"}}
		handler, _ := newFakeHandler(fake)
		resp, err := handler.CreateKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
			Name:        "New",
			Avatar:      stringPointer("a"),
			Description: stringPointer("d"),
			Cover:       stringPointer("preset:cover"),
			Visibility:  visibilityPointer(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
		}))
		if err != nil {
			t.Fatalf("CreateKnowledgeBase: %v", err)
		}
		if resp.Msg.GetId() != "kb_new" {
			t.Fatalf("id = %q", resp.Msg.GetId())
		}
		input := fake.createInput
		if input == nil || input.Name != "New" || input.Avatar == nil || *input.Avatar != "a" ||
			input.Description == nil || *input.Description != "d" ||
			input.Visibility == nil || *input.Visibility != "private" {
			t.Fatalf("create input = %+v", input)
		}
		if input.Settings["cover"] != "preset:cover" {
			t.Fatalf("create settings = %#v", input.Settings)
		}
	})

	t.Run("update merges cover into settings and maps fields", func(t *testing.T) {
		existing := record
		fake := &fakeKnowledgeBaseStore{record: &existing, updateAffected: 1}
		handler, _ := newFakeHandler(fake)
		resp, err := handler.UpdateKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
			Id: "kb_1",
			Value: &knowledgev1.UpdateKnowledgeBaseValue{
				Name:        stringPointer("Renamed"),
				Avatar:      stringPointer("new-avatar"),
				Description: stringPointer("new-desc"),
				Cover:       stringPointer("preset:red"),
			},
		}))
		if err != nil {
			t.Fatalf("UpdateKnowledgeBase: %v", err)
		}
		if resp.Msg.GetUpdated() != 1 {
			t.Fatalf("updated = %d", resp.Msg.GetUpdated())
		}
		patch := fake.updatePatch
		if patch == nil || !patch.Name.Set || patch.Name.Value != "Renamed" ||
			!patch.Avatar.Set || patch.Avatar.Value == nil || *patch.Avatar.Value != "new-avatar" ||
			!patch.Description.Set || patch.Description.Value == nil || *patch.Description.Value != "new-desc" {
			t.Fatalf("update patch = %+v", patch)
		}
		if !patch.Settings.Set {
			t.Fatal("settings patch not set")
		}
		settings := patch.Settings.Value
		if settings["cover"] != "preset:red" || settings["theme"] != "dark" {
			t.Fatalf("merged settings = %#v", settings)
		}
	})

	t.Run("add and remove files map ids and rows", func(t *testing.T) {
		fake := &fakeKnowledgeBaseStore{
			record: &record,
			addRecords: []store.KnowledgeBaseFileRecord{{
				KnowledgeBaseID: "kb_1",
				FileID:          "file_1",
				UserID:          "user_1",
				WorkspaceID:     "ws_1",
				CreatedAt:       createdAt,
			}},
			removeCount: 1,
		}
		handler, _ := newFakeHandler(fake)
		addResp, err := handler.AddFilesToKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
			KnowledgeBaseId: "kb_1",
			Ids:             []string{"file_1", "docs_1"},
		}))
		if err != nil {
			t.Fatalf("AddFilesToKnowledgeBase: %v", err)
		}
		if len(fake.addIDs) != 2 || fake.addIDs[0] != "file_1" || fake.addIDs[1] != "docs_1" {
			t.Fatalf("add ids = %#v", fake.addIDs)
		}
		files := addResp.Msg.GetFiles()
		if len(files) != 1 || files[0].GetKnowledgeBaseId() != "kb_1" ||
			files[0].GetFileId() != "file_1" || files[0].GetUserId() != "user_1" ||
			files[0].GetWorkspaceId() != "ws_1" ||
			!files[0].GetCreatedAt().AsTime().Equal(createdAt) {
			t.Fatalf("added files = %+v", files)
		}

		removeResp, err := handler.RemoveFilesFromKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{
			KnowledgeBaseId: "kb_1",
			Ids:             []string{"file_1"},
		}))
		if err != nil {
			t.Fatalf("RemoveFilesFromKnowledgeBase: %v", err)
		}
		if removeResp.Msg.GetRemoved() != 1 || len(fake.removeIDs) != 1 || fake.removeIDs[0] != "file_1" {
			t.Fatalf("remove response/ids = %d/%#v", removeResp.Msg.GetRemoved(), fake.removeIDs)
		}
	})

	t.Run("delete and delete all return affected counts", func(t *testing.T) {
		fake := &fakeKnowledgeBaseStore{record: &record, deleteAffected: 1}
		handler, _ := newFakeHandler(fake)
		delResp, err := handler.DeleteKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb_1"}))
		if err != nil {
			t.Fatalf("DeleteKnowledgeBase: %v", err)
		}
		if delResp.Msg.GetDeleted() != 1 {
			t.Fatalf("deleted = %d", delResp.Msg.GetDeleted())
		}

		fake = &fakeKnowledgeBaseStore{
			deleteAffected: 1,
			records: []store.KnowledgeBaseRecord{
				{ID: "kb_a", Name: "A", Visibility: "public"},
				{ID: "kb_b", Name: "B", Visibility: "private"},
				{ID: "kb_c", Name: "C", Visibility: "public"},
			},
		}
		handler, _ = newFakeHandler(fake)
		allResp, err := handler.DeleteAllKnowledgeBases(reqCtx, connect.NewRequest(&knowledgev1.DeleteAllKnowledgeBasesRequest{}))
		if err != nil {
			t.Fatalf("DeleteAllKnowledgeBases: %v", err)
		}
		if allResp.Msg.GetDeleted() != 3 {
			t.Fatalf("deleted all = %d, want 3", allResp.Msg.GetDeleted())
		}
		if fake.queryOpts == nil || fake.queryOpts.Visibility != "" || fake.queryOpts.CallerAgentVisibility != "" {
			t.Fatalf("query options = %+v, want default query excluding dedicated libraries", fake.queryOpts)
		}
		if len(fake.deletedIDs) != 3 || fake.deletedIDs[0] != "kb_a" || fake.deletedIDs[1] != "kb_b" || fake.deletedIDs[2] != "kb_c" {
			t.Fatalf("deleted ids = %#v, want [kb_a kb_b kb_c]", fake.deletedIDs)
		}
	})

	t.Run("delete all propagates query and delete errors", func(t *testing.T) {
		queryErr := &store.WriteError{Op: "query knowledge bases", Kind: store.WriteErrorDatabase, SQLState: "42P01"}
		handler, _ := newFakeHandler(&fakeKnowledgeBaseStore{queryErr: queryErr})
		_, err := handler.DeleteAllKnowledgeBases(reqCtx, connect.NewRequest(&knowledgev1.DeleteAllKnowledgeBasesRequest{}))
		requireConnectCode(t, err, connect.CodeInternal)

		deleteErr := &store.WriteError{Op: "delete knowledge base", Kind: store.WriteErrorDatabase, SQLState: "42P01"}
		handler, _ = newFakeHandler(&fakeKnowledgeBaseStore{
			records:   []store.KnowledgeBaseRecord{{ID: "kb_a"}},
			deleteErr: deleteErr,
		})
		_, err = handler.DeleteAllKnowledgeBases(reqCtx, connect.NewRequest(&knowledgev1.DeleteAllKnowledgeBasesRequest{}))
		requireConnectCode(t, err, connect.CodeInternal)
	})

	t.Run("delete rejects dedicated agent and project libraries", func(t *testing.T) {
		for _, kbType := range []string{"agent", "project"} {
			dedicated := record
			dedicated.Type = kbType
			fake := &fakeKnowledgeBaseStore{record: &dedicated}
			handler, _ := newFakeHandler(fake)
			_, err := handler.DeleteKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb_1"}))
			requireConnectCode(t, err, connect.CodePermissionDenied)
		}
	})

	t.Run("not found maps to NotFound", func(t *testing.T) {
		fake := &fakeKnowledgeBaseStore{}
		handler, _ := newFakeHandler(fake)
		_, err := handler.GetKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "missing"}))
		requireConnectCode(t, err, connect.CodeNotFound)
		_, err = handler.DeleteKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: "missing"}))
		requireConnectCode(t, err, connect.CodeNotFound)
		_, err = handler.UpdateKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
			Id:    "missing",
			Value: &knowledgev1.UpdateKnowledgeBaseValue{Name: stringPointer("x")},
		}))
		requireConnectCode(t, err, connect.CodeNotFound)
		_, err = handler.AddFilesToKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{KnowledgeBaseId: "missing"}))
		requireConnectCode(t, err, connect.CodeNotFound)
		_, err = handler.RemoveFilesFromKnowledgeBase(reqCtx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{KnowledgeBaseId: "missing"}))
		requireConnectCode(t, err, connect.CodeNotFound)
	})
}

func TestKnowledgeBaseHandlerStoreErrorMapping(t *testing.T) {
	ctx := kernel.WithActorContext(context.Background(), mustTestActor(t, "user_1", "ws_1"))

	cases := []struct {
		name        string
		err         error
		wantCode    connect.Code
		wantMessage string
		forbidden   []string
	}{
		{
			name:        "invalid input",
			err:         &store.WriteError{Op: "create knowledge base", Kind: store.WriteErrorInvalidInput, SQLState: "23502"},
			wantCode:    connect.CodeInvalidArgument,
			wantMessage: "invalid knowledge base input",
			forbidden:   []string{"23502", "SQLSTATE", "knowledge_base"},
		},
		{
			name:        "conflict",
			err:         &store.WriteError{Op: "add files", Kind: store.WriteErrorConflict, SQLState: "23505", Constraint: "knowledge_base_files_pkey"},
			wantCode:    connect.CodeAlreadyExists,
			wantMessage: "knowledge base resource already exists",
			forbidden:   []string{"23505", "knowledge_base_files_pkey", "INSERT"},
		},
		{
			name:        "missing reference",
			err:         &store.WriteError{Op: "add files", Kind: store.WriteErrorReference, SQLState: "23503", Constraint: "knowledge_base_files_file_id_fkey"},
			wantCode:    connect.CodeNotFound,
			wantMessage: "referenced resource not found",
			forbidden:   []string{"23503", "fkey"},
		},
		{
			name:        "nil db",
			err:         store.ErrNilDB,
			wantCode:    connect.CodeInternal,
			wantMessage: "internal error",
			forbidden:   []string{"nil database"},
		},
		{
			name:        "database failure",
			err:         &store.WriteError{Op: "create knowledge base", Kind: store.WriteErrorDatabase, SQLState: "42P01"},
			wantCode:    connect.CodeInternal,
			wantMessage: "internal error",
			forbidden:   []string{"42P01", "SQLSTATE"},
		},
		{
			name:        "unknown driver error",
			err:         fmt.Errorf("pgx: relation \"secret_table\" bound $1=topsecret: %w", errors.New("driver boom")),
			wantCode:    connect.CodeInternal,
			wantMessage: "internal error",
			forbidden:   []string{"secret_table", "topsecret", "driver boom"},
		},
		{
			name:        "context canceled",
			err:         fmt.Errorf("knowledge/store: create: %w", context.Canceled),
			wantCode:    connect.CodeCanceled,
			wantMessage: "request canceled",
			forbidden:   []string{"knowledge/store"},
		},
		{
			name:        "deadline exceeded",
			err:         fmt.Errorf("knowledge/store: query: %w", context.DeadlineExceeded),
			wantCode:    connect.CodeDeadlineExceeded,
			wantMessage: "request deadline exceeded",
			forbidden:   []string{"knowledge/store"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := mapStoreError(tc.err)
			connectErr := requireConnectCode(t, err, tc.wantCode)
			if connectErr.Message() != tc.wantMessage {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.wantMessage)
			}
			for _, forbidden := range tc.forbidden {
				if strings.Contains(connectErr.Message(), forbidden) {
					t.Fatalf("message %q leaked %q", connectErr.Message(), forbidden)
				}
			}
		})
	}

	t.Run("handler path maps store error without leaking", func(t *testing.T) {
		fake := &fakeKnowledgeBaseStore{
			findErr: &store.WriteError{
				Op:         "find knowledge base by id",
				Kind:       store.WriteErrorDatabase,
				SQLState:   "42P01",
				Constraint: "secret_constraint",
			},
		}
		handler, _ := newFakeHandler(fake)
		_, err := handler.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_1"}))
		connectErr := requireConnectCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q", connectErr.Message())
		}
	})

	t.Run("handler conflict on add files maps to AlreadyExists", func(t *testing.T) {
		fake := &fakeKnowledgeBaseStore{
			record: &store.KnowledgeBaseRecord{ID: "kb_1", Name: "Docs", Visibility: "public"},
			addErr: &store.WriteError{Op: "add files", Kind: store.WriteErrorConflict, SQLState: "23505"},
		}
		handler, _ := newFakeHandler(fake)
		_, err := handler.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
			KnowledgeBaseId: "kb_1",
			Ids:             []string{"file_1"},
		}))
		requireConnectCode(t, err, connect.CodeAlreadyExists)
	})
}
