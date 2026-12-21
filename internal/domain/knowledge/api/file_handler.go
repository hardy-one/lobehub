package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	defaultFileListLimit = 50
	maxFileListLimit     = 100
)

type fileReadStore interface {
	FindByID(ctx context.Context, id string, scopes ...core.FileAccessScope) (*store.FileRecord, error)
	FindByIDs(ctx context.Context, ids []string, scopes ...core.FileAccessScope) ([]*store.FileRecord, error)
}

type fileWriteStore interface {
	CreateFile(ctx context.Context, input store.CreateFileInput) (*store.FileRecord, error)
	UpdateFile(ctx context.Context, id string, patch store.FileUpdate) (*store.FileRecord, error)
	DeleteFile(ctx context.Context, id string, options ...store.FileDeleteOptions) (int64, error)
	DeleteFiles(ctx context.Context, ids []string, options ...store.FileDeleteOptions) (int64, error)
	HardDeleteFile(ctx context.Context, id string, options ...store.FileHardDeleteOptions) (store.FileHardDeleteResult, error)
	HardDeleteFiles(ctx context.Context, ids []string, options ...store.FileHardDeleteOptions) (store.FileHardDeleteResult, error)
	QueryFiles(ctx context.Context, params store.QueryFilesParams) (store.QueryFilesResult, error)
}

// FileServiceHandler adapts the knowledge FileService RPCs to the scoped
// PostgreSQL FileStore and FileWriteStore. Actor and workspace come only from
// kernel.ActorContext; request messages never carry identity.
type FileServiceHandler struct {
	db                  *sql.DB
	newReadStore        func(*sql.DB, store.FileStoreOptions) fileReadStore
	newWriteStore       func(*sql.DB, store.FileWriteStoreOptions) fileWriteStore
	objectStorage       wiring.ObjectStorage
	urlAccessor         core.FileURLAccessor
	knowledgeBaseAccess *wiring.KnowledgeBaseAccess
	now                 func() time.Time
}

var _ knowledgev1connect.FileServiceHandler = (*FileServiceHandler)(nil)

// FileServiceHandlerOption customizes a FileServiceHandler.
type FileServiceHandlerOption func(*FileServiceHandler)

// WithFileServiceURLAccessor injects the object-storage URL adapter.
func WithFileServiceURLAccessor(accessor core.FileURLAccessor) FileServiceHandlerOption {
	return func(h *FileServiceHandler) { h.urlAccessor = accessor }
}

// WithFileServiceObjectStorage injects the object storage adapter used to
// delete the backing objects of hard-deleted files.
func WithFileServiceObjectStorage(
	objectStorage wiring.ObjectStorage,
) FileServiceHandlerOption {
	return func(h *FileServiceHandler) { h.objectStorage = objectStorage }
}

// WithFileServiceClock injects the store clock used for write timestamps.
func WithFileServiceClock(clock func() time.Time) FileServiceHandlerOption {
	return func(h *FileServiceHandler) {
		if clock != nil {
			h.now = clock
		}
	}
}

// NewFileServiceHandler builds a handler over the PostgreSQL pool. The default
// URL adapter reads LOBEHUB_URL / APP_URL / NODE_ENV / S3_* from the process
// environment and degrades to proxy mode or explicit prerequisites errors.
func NewFileServiceHandler(
	db *sql.DB,
	options ...FileServiceHandlerOption,
) *FileServiceHandler {
	h := &FileServiceHandler{
		db:                  db,
		now:                 time.Now,
		knowledgeBaseAccess: wiring.NewKnowledgeBaseAccess(db),
	}
	h.newReadStore = func(db *sql.DB, opts store.FileStoreOptions) fileReadStore {
		return store.NewFileStore(db, opts)
	}
	h.newWriteStore = func(db *sql.DB, opts store.FileWriteStoreOptions) fileWriteStore {
		return store.NewFileWriteStore(db, opts)
	}
	if accessor, err := wiring.NewS3FileURLAccessorFromEnv(db); err == nil {
		h.urlAccessor = accessor
	}
	if objectStorage, err := wiring.NewS3ObjectStorageFromEnv(); err == nil {
		h.objectStorage = objectStorage
	}
	for _, option := range options {
		if option != nil {
			option(h)
		}
	}
	return h
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *FileServiceHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewFileServiceHandler(h, opts...)
}

// Mount registers the FileService handler on mux.
func (h *FileServiceHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *FileServiceHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous ||
		!actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func (h *FileServiceHandler) workspaceOption(actor *kernel.ActorContext) *string {
	ws := actor.WorkspaceID()
	if ws == "" {
		return nil
	}
	return &ws
}

func (h *FileServiceHandler) readStore(actor *kernel.ActorContext) fileReadStore {
	return h.newReadStore(h.db, store.FileStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: h.workspaceOption(actor),
	})
}

func (h *FileServiceHandler) writeStore(actor *kernel.ActorContext) fileWriteStore {
	return h.newWriteStore(h.db, store.FileWriteStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: h.workspaceOption(actor),
		Clock:       h.now,
	})
}

func nilIfEmptyStringPtr(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	copied := *value
	return &copied
}

// CreateFile creates one metadata row in the caller's scope.
func (h *FileServiceHandler) CreateFile(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateFileRequest],
) (*connect.Response[knowledgev1.CreateFileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetFileType()) == "" {
		return nil, invalidArgument("file_type is required")
	}
	if strings.TrimSpace(msg.GetName()) == "" {
		return nil, invalidArgument("name is required")
	}
	if strings.TrimSpace(msg.GetUrl()) == "" {
		return nil, invalidArgument("url is required")
	}
	if msg.GetSize() < 0 {
		return nil, invalidArgument("size must not be negative")
	}

	var metadata any
	if msg.Metadata != nil {
		metadata = msg.Metadata.AsMap()
	}
	input := store.CreateFileInput{
		ID:              msg.GetId(),
		FileType:        msg.GetFileType(),
		Name:            msg.GetName(),
		Size:            int(msg.GetSize()),
		URL:             msg.GetUrl(),
		FileHash:        nilIfEmptyStringPtr(msg.FileHash),
		Source:          nilIfEmptyStringPtr(msg.Source),
		ParentID:        nilIfEmptyStringPtr(msg.ParentId),
		ClientID:        nilIfEmptyStringPtr(msg.ClientId),
		Metadata:        metadata,
		ChunkTaskID:     nilIfEmptyStringPtr(msg.ChunkTaskId),
		EmbeddingTaskID: nilIfEmptyStringPtr(msg.EmbeddingTaskId),
		KnowledgeBaseID: nilIfEmptyStringPtr(msg.KnowledgeBaseId),
	}
	if msg.Visibility != nil {
		visibility, mapErr := mapFileVisibilityToStore(msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		input.Visibility = &visibility
	}

	record, err := h.writeStore(actor).CreateFile(ctx, input)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if record == nil {
		return nil, internalError()
	}
	file, err := mapFileRecord(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreateFileResponse{File: file}), nil
}

// GetFile returns one visible live ordinary file.
func (h *FileServiceHandler) GetFile(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetFileRequest],
) (*connect.Response[knowledgev1.GetFileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if req.Msg.GetId() == "" {
		return nil, invalidArgument("id is required")
	}
	record, err := h.readStore(actor).FindByID(ctx, req.Msg.GetId())
	if err != nil {
		return nil, mapStoreError(err)
	}
	if record == nil {
		return nil, fileNotFoundError()
	}
	file, err := mapFileRecord(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetFileResponse{File: file}), nil
}

// ListFiles lists visible live ordinary files with pagination.
func (h *FileServiceHandler) ListFiles(
	ctx context.Context,
	req *connect.Request[knowledgev1.ListFilesRequest],
) (*connect.Response[knowledgev1.ListFilesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	params := store.QueryFilesParams{
		Category: msg.GetCategory(),
		Keyword:  msg.GetKeyword(),
		Sorter:   msg.GetSorter(),
		SortType: msg.GetSortType(),
	}
	if msg.FileType != nil {
		fileType := msg.GetFileType()
		params.FileType = &fileType
	}
	if msg.ParentId != nil {
		if msg.GetParentId() == "" {
			params.ParentID = store.SetOptional[*string](nil)
		} else {
			parentID := msg.GetParentId()
			params.ParentID = store.SetOptional(&parentID)
		}
	}
	if msg.Visibility != nil {
		visibility, mapErr := mapFileVisibilityToStore(msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		params.Visibility = &visibility
	}
	limit := defaultFileListLimit
	if msg.Limit != nil {
		if msg.GetLimit() <= 0 {
			return nil, invalidArgument("limit must be positive")
		}
		if msg.GetLimit() > maxFileListLimit {
			return nil, invalidArgument("limit must be at most 100")
		}
		limit = int(msg.GetLimit())
	}
	offset := 0
	if msg.Offset != nil {
		if msg.GetOffset() < 0 {
			return nil, invalidArgument("offset must not be negative")
		}
		offset = int(msg.GetOffset())
	}
	params.Limit = &limit
	params.Offset = &offset

	result, err := h.writeStore(actor).QueryFiles(ctx, params)
	if err != nil {
		return nil, mapStoreError(err)
	}
	files, err := mapFileRecords(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.ListFilesResponse{
		Files: files,
		Total: result.Total,
	}), nil
}

// UpdateFile patches metadata on one visible live ordinary file.
func (h *FileServiceHandler) UpdateFile(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateFileRequest],
) (*connect.Response[knowledgev1.UpdateFileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetId()) == "" {
		return nil, invalidArgument("id is required")
	}
	if msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	value := msg.Value
	var patch store.FileUpdate
	if value.FileType != nil {
		patch.FileType = store.SetOptional(value.GetFileType())
	}
	if value.Name != nil {
		patch.Name = store.SetOptional(value.GetName())
	}
	if value.Size != nil {
		if value.GetSize() < 0 {
			return nil, invalidArgument("size must not be negative")
		}
		patch.Size = store.SetOptional(int(value.GetSize()))
	}
	if value.Url != nil {
		patch.URL = store.SetOptional(value.GetUrl())
	}
	if value.Metadata != nil {
		patch.Metadata = store.SetOptionalAny(value.Metadata.AsMap())
	}
	if value.FileHash != nil {
		patch.FileHash = nullableStringPatch(value.FileHash)
	}
	if value.Source != nil {
		patch.Source = nullableStringPatch(value.Source)
	}
	if value.ParentId != nil {
		patch.ParentID = nullableStringPatch(value.ParentId)
	}
	if value.ClientId != nil {
		patch.ClientID = nullableStringPatch(value.ClientId)
	}
	if value.ChunkTaskId != nil {
		patch.ChunkTaskID = nullableStringPatch(value.ChunkTaskId)
	}
	if value.EmbeddingTaskId != nil {
		patch.EmbeddingTaskID = nullableStringPatch(value.EmbeddingTaskId)
	}
	if value.Visibility != nil {
		visibility, mapErr := mapFileVisibilityToStore(value.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		patch.Visibility = store.SetOptional(visibility)
	}

	resolvedParentID, guardErr := h.guardUpdateFile(ctx, actor, msg.GetId(), value)
	if guardErr != nil {
		return nil, guardErr
	}
	if resolvedParentID != nil {
		patch.ParentID = store.SetOptional(resolvedParentID)
	}
	record, err := h.writeStore(actor).UpdateFile(ctx, msg.GetId(), patch)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if record == nil {
		return nil, fileNotFoundError()
	}
	file, err := mapFileRecord(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.UpdateFileResponse{File: file}), nil
}

func nullableStringPatch(value *string) store.Optional[*string] {
	if value == nil || *value == "" {
		return store.ClearOptional[*string]()
	}
	copied := *value
	return store.SetOptional(&copied)
}

// DeleteFile deletes one visible live ordinary file in hard (baseline) or
// soft mode.
func (h *FileServiceHandler) DeleteFile(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteFileRequest],
) (*connect.Response[knowledgev1.DeleteFileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetId()) == "" {
		return nil, invalidArgument("id is required")
	}
	hard, err := mapFileDeleteMode(msg.GetMode())
	if err != nil {
		return nil, err
	}
	existing, err := h.readStore(actor).FindByID(ctx, msg.GetId())
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, fileNotFoundError()
	}

	writes := h.writeStore(actor)
	if hard {
		options := store.FileHardDeleteOptions{}
		if h.objectStorage != nil {
			options.ObjectDeleter = wiring.NewFileObjectDeleter(h.objectStorage)
		}
		if msg.RemoveGlobalFile != nil {
			remove := msg.GetRemoveGlobalFile()
			options.RemoveGlobalFile = &remove
		}
		result, err := writes.HardDeleteFile(ctx, msg.GetId(), options)
		if err != nil {
			return nil, mapFileHardDeleteError(err)
		}
		return connect.NewResponse(&knowledgev1.DeleteFileResponse{
			Deleted:            result.Deleted,
			GlobalFilesDeleted: result.GlobalFilesDeleted,
			ReleasedObjects:    mapReleasedFileObjects(result.Released),
		}), nil
	}
	deleted, err := writes.DeleteFile(ctx, msg.GetId())
	if err != nil {
		return nil, mapStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteFileResponse{Deleted: deleted}), nil
}

// DeleteFiles batch-deletes visible live ordinary files.
func (h *FileServiceHandler) DeleteFiles(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteFilesRequest],
) (*connect.Response[knowledgev1.DeleteFilesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	hard, err := mapFileDeleteMode(msg.GetMode())
	if err != nil {
		return nil, err
	}
	unique := make([]string, 0, len(msg.GetIds()))
	seen := make(map[string]struct{}, len(msg.GetIds()))
	for _, id := range msg.GetIds() {
		if strings.TrimSpace(id) == "" {
			return nil, invalidArgument("file id is required")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return connect.NewResponse(&knowledgev1.DeleteFilesResponse{}), nil
	}

	found, err := h.readStore(actor).FindByIDs(ctx, unique)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if len(found) != len(unique) {
		return nil, fileNotFoundError()
	}

	writes := h.writeStore(actor)
	if hard {
		options := store.FileHardDeleteOptions{
			RestrictToCreator: msg.GetRestrictToCreator(),
		}
		if h.objectStorage != nil {
			options.ObjectDeleter = wiring.NewFileObjectDeleter(h.objectStorage)
		}
		if msg.RemoveGlobalFile != nil {
			remove := msg.GetRemoveGlobalFile()
			options.RemoveGlobalFile = &remove
		}
		result, err := writes.HardDeleteFiles(ctx, unique, options)
		if err != nil {
			return nil, mapFileHardDeleteError(err)
		}
		return connect.NewResponse(&knowledgev1.DeleteFilesResponse{
			Deleted:            result.Deleted,
			GlobalFilesDeleted: result.GlobalFilesDeleted,
			ReleasedObjects:    mapReleasedFileObjects(result.Released),
		}), nil
	}
	deleted, err := writes.DeleteFiles(ctx, unique, store.FileDeleteOptions{
		RestrictToCreator: msg.GetRestrictToCreator(),
	})
	if err != nil {
		return nil, mapStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteFilesResponse{Deleted: deleted}), nil
}

// GetFileAccessURL resolves the file's browser/model access URL.
func (h *FileServiceHandler) GetFileAccessURL(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetFileAccessURLRequest],
) (*connect.Response[knowledgev1.GetFileAccessURLResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if strings.TrimSpace(req.Msg.GetId()) == "" {
		return nil, invalidArgument("id is required")
	}
	record, err := h.readStore(actor).FindByID(ctx, req.Msg.GetId())
	if err != nil {
		return nil, mapStoreError(err)
	}
	if record == nil {
		return nil, fileNotFoundError()
	}
	if h.urlAccessor == nil {
		return nil, newConnectError(connect.CodeFailedPrecondition, "object storage is not configured")
	}
	size := int64(record.Size)
	url, err := h.urlAccessor.GetFileAccessURL(ctx, core.AttachmentFileRecord{
		ID:       record.ID,
		FileType: record.FileType,
		Name:     record.Name,
		Size:     &size,
		URL:      record.URL,
		Metadata: record.Metadata,
	})
	if err != nil {
		return nil, mapFileURLError(err)
	}
	return connect.NewResponse(&knowledgev1.GetFileAccessURLResponse{Url: url}), nil
}

func mapFileURLError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	switch {
	case errors.Is(err, wiring.ErrObjectStorageDisabled):
		return newConnectError(connect.CodeFailedPrecondition, "object storage is disabled")
	case errors.Is(err, wiring.ErrObjectStorageCredentialsMissing):
		return newConnectError(connect.CodeFailedPrecondition, "object storage credentials are missing")
	case errors.Is(err, wiring.ErrFileStorageKeyNotFound):
		return newConnectError(connect.CodeNotFound, "file storage key not found")
	default:
		return newConnectError(connect.CodeInternal, "file url resolution failed")
	}
}

// mapFileHardDeleteError keeps object-storage cleanup failures explicit
// without exposing storage internals or credentials. The store rolls the
// database transaction back before returning an ObjectCleanupError, so a
// retry after fixing storage can complete the deletion.
func mapFileHardDeleteError(err error) error {
	if err == nil {
		return nil
	}
	var cleanupErr *store.ObjectCleanupError
	if !errors.As(err, &cleanupErr) {
		return mapStoreError(err)
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	switch {
	case errors.Is(err, wiring.ErrObjectStorageDisabled):
		return newConnectError(connect.CodeFailedPrecondition, "object storage is disabled")
	case errors.Is(err, wiring.ErrObjectStorageCredentialsMissing):
		return newConnectError(connect.CodeFailedPrecondition, "object storage credentials are missing")
	default:
		return newConnectError(connect.CodeUnavailable, "object storage operation failed")
	}
}
