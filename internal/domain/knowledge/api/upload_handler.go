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
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

const (
	defaultUploadListLimit      = 50
	maxUploadListLimit          = 100
	defaultMultipartPartSize    = 32 * 1024 * 1024
	maxMultipartPartCount       = store.MaxFileUploadMultipartParts
	uploadReservationCleanupTTL = 5 * time.Second
)

type fileUploadStore interface {
	Initiate(ctx context.Context, input store.InitiateUploadInput) (*store.FileUploadRecord, error)
	FindByID(ctx context.Context, id string) (*store.FileUploadRecord, error)
	FindLatestByPathname(ctx context.Context, pathname string) (*store.FileUploadRecord, error)
	TouchActive(ctx context.Context, id string) (*store.FileUploadRecord, error)
	AttachMultipartUpload(ctx context.Context, id string, uploadID string) (*store.FileUploadRecord, error)
	Fail(ctx context.Context, id string) (*store.FileUploadRecord, error)
	Abort(ctx context.Context, id string) (*store.FileUploadRecord, error)
	MarkReleased(ctx context.Context, id string) (*store.FileUploadRecord, error)
	MarkExpired(ctx context.Context, id string) (*store.FileUploadRecord, error)
	List(ctx context.Context, params store.FileUploadListParams) (store.FileUploadListResult, error)
	Complete(
		ctx context.Context,
		id string,
		input store.CreateFileInput,
	) (*store.FileUploadRecord, *store.FileRecord, error)
}

// UploadServiceHandler adapts UploadService RPCs to the scoped file_uploads
// store and injectable object storage adapter.
type UploadServiceHandler struct {
	db            *sql.DB
	newStore      func(*sql.DB, store.FileUploadStoreOptions) fileUploadStore
	objectStorage wiring.ObjectStorage
	urlAccessor   core.FileURLAccessor
	now           func() time.Time
	sessionTTL    time.Duration
	ingest        *wiring.KnowledgeIngestService
}

var _ knowledgev1connect.UploadServiceHandler = (*UploadServiceHandler)(nil)

// UploadServiceHandlerOption customizes an UploadServiceHandler.
type UploadServiceHandlerOption func(*UploadServiceHandler)

// WithUploadServiceClock injects the store and expiry clock.
func WithUploadServiceClock(clock func() time.Time) UploadServiceHandlerOption {
	return func(h *UploadServiceHandler) {
		if clock != nil {
			h.now = clock
		}
	}
}

// WithUploadServiceObjectStorage injects the object storage adapter.
func WithUploadServiceObjectStorage(objectStorage wiring.ObjectStorage) UploadServiceHandlerOption {
	return func(h *UploadServiceHandler) { h.objectStorage = objectStorage }
}

// WithUploadServiceURLAccessor injects the file URL accessor used after
// CompleteUpload settles a file.
func WithUploadServiceURLAccessor(accessor core.FileURLAccessor) UploadServiceHandlerOption {
	return func(h *UploadServiceHandler) { h.urlAccessor = accessor }
}

// WithUploadServiceSessionTTL overrides the reservation TTL.
func WithUploadServiceSessionTTL(ttl time.Duration) UploadServiceHandlerOption {
	return func(h *UploadServiceHandler) {
		if ttl > 0 {
			h.sessionTTL = ttl
		}
	}
}

// WithUploadServiceIngest injects the file-to-document ingest service invoked
// after CompleteUpload settles a file. A nil service disables ingest.
func WithUploadServiceIngest(ingest *wiring.KnowledgeIngestService) UploadServiceHandlerOption {
	return func(h *UploadServiceHandler) { h.ingest = ingest }
}

// NewUploadServiceHandler builds a handler over the PostgreSQL pool. The
// default object storage and URL accessor read S3_* from the process
// environment when configured.
func NewUploadServiceHandler(
	db *sql.DB,
	options ...UploadServiceHandlerOption,
) *UploadServiceHandler {
	h := &UploadServiceHandler{
		db:         db,
		now:        time.Now,
		sessionTTL: store.DefaultFileUploadSessionTTL,
		ingest:     wiring.NewKnowledgeIngestService(db),
	}
	h.newStore = func(db *sql.DB, opts store.FileUploadStoreOptions) fileUploadStore {
		return store.NewFileUploadStore(db, opts)
	}
	if objectStorage, err := wiring.NewS3ObjectStorageFromEnv(); err == nil {
		h.objectStorage = objectStorage
	}
	if accessor, err := wiring.NewS3FileURLAccessorFromEnv(db); err == nil {
		h.urlAccessor = accessor
	}
	for _, option := range options {
		if option != nil {
			option(h)
		}
	}
	return h
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *UploadServiceHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return knowledgev1connect.NewUploadServiceHandler(h, opts...)
}

// Mount registers the UploadService handler on mux.
func (h *UploadServiceHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *UploadServiceHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func (h *UploadServiceHandler) workspaceOption(actor *kernel.ActorContext) *string {
	workspaceID := actor.WorkspaceID()
	if workspaceID == "" {
		return nil
	}
	return &workspaceID
}

func (h *UploadServiceHandler) store(actor *kernel.ActorContext) fileUploadStore {
	return h.newStore(h.db, store.FileUploadStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: h.workspaceOption(actor),
		Clock:       h.now,
		SessionTTL:  h.sessionTTL,
	})
}

func (h *UploadServiceHandler) resolveUpload(
	ctx context.Context,
	uploads fileUploadStore,
	id string,
	pathname string,
) (*store.FileUploadRecord, error) {
	id = strings.TrimSpace(id)
	pathname = strings.TrimSpace(pathname)
	if id == "" && pathname == "" {
		return nil, invalidArgument("id or pathname is required")
	}
	var (
		record *store.FileUploadRecord
		err    error
	)
	if id != "" {
		record, err = uploads.FindByID(ctx, id)
	} else {
		record, err = uploads.FindLatestByPathname(ctx, pathname)
	}
	if err != nil {
		return nil, mapUploadError(err)
	}
	if record == nil {
		return nil, uploadNotFoundError()
	}
	return record, nil
}

func (h *UploadServiceHandler) requireObjectStorage() error {
	if h == nil || h.objectStorage == nil {
		return newConnectError(connect.CodeFailedPrecondition, "object storage is not configured")
	}
	return nil
}

// InitiateUpload creates or resumes an active reservation and returns either a
// presigned single PUT URL or a multipart upload id.
func (h *UploadServiceHandler) InitiateUpload(
	ctx context.Context,
	req *connect.Request[knowledgev1.InitiateUploadRequest],
) (*connect.Response[knowledgev1.InitiateUploadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	pathname := strings.TrimSpace(msg.GetPathname())
	if pathname == "" {
		return nil, invalidArgument("pathname is required")
	}
	if msg.GetSize() < 0 {
		return nil, invalidArgument("size must not be negative")
	}
	uploadSize := int(msg.GetSize())
	multipart := msg.GetMultipart()
	var partSize *int
	if multipart {
		if uploadSize <= 0 {
			return nil, invalidArgument("multipart upload size must be positive")
		}
		requestedPartSize := defaultMultipartPartSize
		if msg.PartSize != nil {
			if msg.GetPartSize() <= 0 {
				return nil, invalidArgument("part_size must be positive")
			}
			requestedPartSize = int(msg.GetPartSize())
		} else {
			minimumForPartCount := (uploadSize + maxMultipartPartCount - 1) / maxMultipartPartCount
			if minimumForPartCount > requestedPartSize {
				requestedPartSize = minimumForPartCount
			}
		}
		if _, ok := uploadPartCount(uploadSize, requestedPartSize); !ok {
			return nil, invalidArgument("multipart layout exceeds 10000 parts")
		}
		partSize = &requestedPartSize
	}

	uploads := h.store(actor)
	latest, err := uploads.FindLatestByPathname(ctx, pathname)
	if err != nil {
		return nil, mapUploadError(err)
	}
	needsObjectPresenceCheck := latest == nil ||
		latest.Status == store.FileUploadStatusSettled ||
		latest.Status == store.FileUploadStatusReleased ||
		latest.Status == store.FileUploadStatusExpired
	if latest != nil && latest.Status == store.FileUploadStatusActive {
		if !latest.ExpiresAt.After(h.now().UTC()) {
			return nil, mapUploadError(store.ErrUploadExpired)
		}
		if latest.Size != uploadSize ||
			!equalOptionalIntValue(latest.MultipartPartSize, partSize) {
			return nil, mapUploadError(store.ErrUploadConflict)
		}
		needsObjectPresenceCheck = false
	} else if latest != nil && latest.Status == store.FileUploadStatusCleaning {
		return nil, mapUploadError(store.ErrUploadConflict)
	}

	if needsObjectPresenceCheck {
		if err := h.requireObjectStorage(); err != nil {
			return nil, err
		}
		if _, headErr := h.objectStorage.HeadObject(ctx, pathname); headErr == nil {
			return nil, mapUploadError(store.ErrUploadConflict)
		} else if !errors.Is(headErr, storage.ErrObjectNotFound) {
			return nil, mapUploadError(headErr)
		}
	}

	upload, err := uploads.Initiate(ctx, store.InitiateUploadInput{
		Pathname:          pathname,
		Size:              uploadSize,
		MultipartPartSize: partSize,
	})
	if err != nil {
		return nil, mapUploadError(err)
	}

	if multipart {
		if err := h.requireObjectStorage(); err != nil {
			return nil, err
		}
		if upload.MultipartUploadID == "" {
			multipartID, err := h.objectStorage.CreateMultipartUpload(
				ctx, upload.Pathname, storage.CreateMultipartOptions{
					ContentType: msg.GetContentType(),
				},
			)
			if err != nil {
				h.releaseReservationBestEffort(uploads, upload.ID)
				return nil, mapUploadError(err)
			}
			attached, attachErr := uploads.AttachMultipartUpload(ctx, upload.ID, multipartID)
			if attachErr != nil {
				_ = h.objectStorage.AbortMultipartUpload(ctx, upload.Pathname, multipartID)
				if errors.Is(attachErr, store.ErrUploadConflict) ||
					errors.Is(attachErr, store.ErrUploadInvalidTransition) {
					concurrent, findErr := uploads.FindLatestByPathname(ctx, upload.Pathname)
					if findErr == nil && concurrent != nil &&
						concurrent.Status == store.FileUploadStatusActive &&
						concurrent.MultipartUploadID != "" &&
						concurrent.Size == uploadSize &&
						equalOptionalIntValue(concurrent.MultipartPartSize, partSize) {
						return h.multipartInitiateResponse(concurrent)
					}
					return nil, mapUploadError(store.ErrUploadConflict)
				}
				return nil, mapUploadError(attachErr)
			}
			upload = attached
		}
		return h.multipartInitiateResponse(upload)
	}

	if err := h.requireObjectStorage(); err != nil {
		return nil, err
	}
	presigned, err := h.objectStorage.PresignPutObject(ctx, upload.Pathname, storage.PresignPutOptions{
		ContentLength: int64(upload.Size),
	})
	if err != nil {
		h.releaseReservationBestEffort(uploads, upload.ID)
		return nil, mapUploadError(err)
	}
	mapped, err := mapUploadRecord(*upload)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.InitiateUploadResponse{
		Upload:        mapped,
		UploadUrl:     presigned.URL,
		UploadHeaders: mapUploadHeaders(presigned.Headers),
	}), nil
}

func (h *UploadServiceHandler) multipartInitiateResponse(
	upload *store.FileUploadRecord,
) (*connect.Response[knowledgev1.InitiateUploadResponse], error) {
	if upload == nil || upload.MultipartUploadID == "" || upload.MultipartPartSize == nil {
		return nil, mapUploadError(store.ErrUploadInvalidTransition)
	}
	partCount, ok := uploadPartCount(upload.Size, *upload.MultipartPartSize)
	if !ok {
		return nil, internalError()
	}
	mapped, err := mapUploadRecord(*upload)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.InitiateUploadResponse{
		Upload:            mapped,
		MultipartUploadId: upload.MultipartUploadID,
		PartSize:          int32(*upload.MultipartPartSize),
		PartCount:         int32(partCount),
	}), nil
}

func (h *UploadServiceHandler) releaseReservationBestEffort(
	uploads fileUploadStore,
	id string,
) {
	ctx, cancel := context.WithTimeout(context.Background(), uploadReservationCleanupTTL)
	defer cancel()
	claimed, err := uploads.Fail(ctx, id)
	if err != nil || claimed == nil || claimed.Status != store.FileUploadStatusCleaning {
		return
	}
	_, _ = uploads.MarkReleased(ctx, id)
}

// GetUpload returns one upload in the caller's ownership scope.
func (h *UploadServiceHandler) GetUpload(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetUploadRequest],
) (*connect.Response[knowledgev1.GetUploadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	upload, err := h.resolveUpload(
		ctx, h.store(actor), req.Msg.GetId(), req.Msg.GetPathname(),
	)
	if err != nil {
		return nil, err
	}
	mapped, err := mapUploadRecord(*upload)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetUploadResponse{Upload: mapped}), nil
}

// UpdateUploadPart returns a presigned URL for one multipart part.
func (h *UploadServiceHandler) UpdateUploadPart(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateUploadPartRequest],
) (*connect.Response[knowledgev1.UpdateUploadPartResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetMultipartUploadId()) == "" {
		return nil, invalidArgument("multipart_upload_id is required")
	}
	if msg.GetPartNumber() < 1 {
		return nil, invalidArgument("part_number must be positive")
	}
	uploads := h.store(actor)
	upload, err := h.resolveUpload(ctx, uploads, msg.GetId(), msg.GetPathname())
	if err != nil {
		return nil, err
	}
	if upload.MultipartUploadID == "" || upload.MultipartPartSize == nil {
		return nil, mapUploadError(store.ErrUploadInvalidTransition)
	}
	if upload.MultipartUploadID != msg.GetMultipartUploadId() {
		return nil, mapUploadError(store.ErrUploadConflict)
	}
	touched, err := uploads.TouchActive(ctx, upload.ID)
	if err != nil {
		return nil, mapUploadError(err)
	}
	if touched == nil {
		return nil, uploadNotFoundError()
	}
	partCount, ok := uploadPartCount(touched.Size, *touched.MultipartPartSize)
	if !ok {
		return nil, internalError()
	}
	partNumber := msg.GetPartNumber()
	if partNumber < 1 || int(partNumber) > partCount {
		return nil, invalidArgument("part_number is out of range")
	}
	contentLength := int64(expectedPartSize(
		touched.Size, *touched.MultipartPartSize, int(partNumber), partCount,
	))
	if err := h.requireObjectStorage(); err != nil {
		return nil, err
	}
	presigned, err := h.objectStorage.PresignUploadPart(
		ctx,
		touched.Pathname,
		touched.MultipartUploadID,
		partNumber,
		storage.PresignUploadPartOptions{ContentLength: contentLength},
	)
	if err != nil {
		return nil, mapUploadError(err)
	}
	mapped, err := mapUploadRecord(*touched)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.UpdateUploadPartResponse{
		Upload:            mapped,
		MultipartUploadId: touched.MultipartUploadID,
		PartNumber:        partNumber,
		PartSize:          int32(*touched.MultipartPartSize),
		PartCount:         int32(partCount),
		ContentLength:     contentLength,
		UploadUrl:         presigned.URL,
		UploadHeaders:     mapUploadHeaders(presigned.Headers),
	}), nil
}

// CompleteUpload verifies the stored object and atomically settles the upload
// plus its files metadata row.
func (h *UploadServiceHandler) CompleteUpload(
	ctx context.Context,
	req *connect.Request[knowledgev1.CompleteUploadRequest],
) (*connect.Response[knowledgev1.CompleteUploadResponse], error) {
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
	if msg.Size != nil && msg.GetSize() < 0 {
		return nil, invalidArgument("size must not be negative")
	}
	uploads := h.store(actor)
	upload, err := h.resolveUpload(ctx, uploads, msg.GetId(), msg.GetPathname())
	if err != nil {
		return nil, err
	}
	if msg.Size != nil && int(msg.GetSize()) != upload.Size {
		return nil, invalidArgument("file size does not match upload reservation")
	}
	if msg.Url != nil && msg.GetUrl() != "" && msg.GetUrl() != upload.Pathname {
		return nil, invalidArgument("file url does not match upload reservation")
	}
	if msg.Content != nil {
		if upload.MultipartUploadID != "" {
			return nil, invalidArgument("content is not supported for multipart uploads")
		}
		if len(msg.Content) != upload.Size {
			return nil, invalidArgument("content size does not match upload reservation")
		}
	}

	if upload.Status == store.FileUploadStatusActive {
		if !upload.ExpiresAt.After(h.now().UTC()) {
			return nil, mapUploadError(store.ErrUploadExpired)
		}
		if err := h.requireObjectStorage(); err != nil {
			return nil, err
		}
		if upload.MultipartUploadID != "" {
			if err := h.finalizeMultipartObject(ctx, upload, msg); err != nil {
				return nil, err
			}
		} else if msg.Content != nil {
			if err := wiring.WriteUploadObject(
				ctx,
				h.objectStorage,
				upload.Pathname,
				msg.Content,
				msg.GetContentType(),
			); err != nil {
				return nil, mapUploadError(err)
			}
			if err := h.verifyUploadedObject(ctx, upload); err != nil {
				return nil, err
			}
		} else if err := h.verifyUploadedObject(ctx, upload); err != nil {
			return nil, err
		}
	} else if upload.Status != store.FileUploadStatusSettled {
		return nil, mapUploadError(store.ErrUploadInvalidTransition)
	}

	var visibility *string
	if msg.Visibility != nil {
		mappedVisibility, mapErr := mapFileVisibilityToStore(msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		visibility = &mappedVisibility
	}
	var metadata any
	if msg.Metadata != nil {
		metadata = msg.Metadata.AsMap()
	}
	input := store.CreateFileInput{
		FileType:        msg.GetFileType(),
		Name:            msg.GetName(),
		Size:            upload.Size,
		URL:             upload.Pathname,
		FileHash:        nilIfEmptyStringPtr(msg.FileHash),
		Source:          nilIfEmptyStringPtr(msg.Source),
		ParentID:        nilIfEmptyStringPtr(msg.ParentId),
		ClientID:        nilIfEmptyStringPtr(msg.ClientId),
		Metadata:        metadata,
		Visibility:      visibility,
		KnowledgeBaseID: nilIfEmptyStringPtr(msg.KnowledgeBaseId),
		ChunkTaskID:     nilIfEmptyStringPtr(msg.ChunkTaskId),
		EmbeddingTaskID: nilIfEmptyStringPtr(msg.EmbeddingTaskId),
	}
	settled, file, err := uploads.Complete(ctx, upload.ID, input)
	if err != nil {
		return nil, mapUploadError(err)
	}
	if settled == nil || file == nil {
		return nil, uploadNotFoundError()
	}
	if h.ingest != nil {
		if _, err := h.ingest.IngestUploadedFile(
			ctx,
			app.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()},
			file.ID,
			wiring.IngestFileOptions{},
		); err != nil {
			return nil, mapUploadError(err)
		}
	}
	mappedUpload, err := mapUploadRecord(*settled)
	if err != nil {
		return nil, internalError()
	}
	mappedFile, err := mapFileRecord(*file)
	if err != nil {
		return nil, internalError()
	}
	accessURL := ""
	if h.urlAccessor != nil {
		size := int64(file.Size)
		accessURL, err = h.urlAccessor.GetFileAccessURL(ctx, core.AttachmentFileRecord{
			ID:       file.ID,
			FileType: file.FileType,
			Name:     file.Name,
			Size:     &size,
			URL:      file.URL,
			Metadata: file.Metadata,
		})
		if err != nil {
			return nil, mapFileURLError(err)
		}
	}
	return connect.NewResponse(&knowledgev1.CompleteUploadResponse{
		Upload:    mappedUpload,
		File:      mappedFile,
		AccessUrl: accessURL,
	}), nil
}

func (h *UploadServiceHandler) finalizeMultipartObject(
	ctx context.Context,
	upload *store.FileUploadRecord,
	msg *knowledgev1.CompleteUploadRequest,
) error {
	if upload.MultipartPartSize == nil {
		return mapUploadError(store.ErrUploadInvalidTransition)
	}
	partCount, ok := uploadPartCount(upload.Size, *upload.MultipartPartSize)
	if !ok {
		return internalError()
	}
	if msg.PartCount != nil && int(msg.GetPartCount()) != partCount {
		return invalidArgument("part_count does not match upload reservation")
	}

	listed, err := h.objectStorage.ListMultipartParts(
		ctx, upload.Pathname, upload.MultipartUploadID,
	)
	if err != nil {
		if errors.Is(err, storage.ErrMultipartUploadNotFound) {
			return h.verifyUploadedObject(ctx, upload)
		}
		return mapUploadError(err)
	}
	if err := validateMultipartParts(upload, listed, msg.GetParts(), partCount); err != nil {
		return err
	}
	if err := h.objectStorage.CompleteMultipartUpload(
		ctx, upload.Pathname, upload.MultipartUploadID, listed,
	); err != nil {
		if errors.Is(err, storage.ErrMultipartUploadNotFound) {
			return h.verifyUploadedObject(ctx, upload)
		}
		return mapUploadError(err)
	}
	return h.verifyUploadedObject(ctx, upload)
}

func validateMultipartParts(
	upload *store.FileUploadRecord,
	listed []storage.MultipartPart,
	requested []*knowledgev1.UploadedPart,
	partCount int,
) error {
	if len(listed) != partCount {
		return newConnectError(connect.CodeFailedPrecondition, "multipart upload has incomplete parts")
	}
	partSize := *upload.MultipartPartSize
	for i, part := range listed {
		expectedNumber := int32(i + 1)
		if part.PartNumber != expectedNumber {
			return newConnectError(connect.CodeFailedPrecondition, "multipart upload has incomplete parts")
		}
		wantSize := int64(expectedPartSize(upload.Size, partSize, int(expectedNumber), partCount))
		if part.Size != wantSize {
			return newConnectError(connect.CodeFailedPrecondition, "multipart part size mismatch")
		}
	}
	if len(requested) == 0 {
		return nil
	}
	if len(requested) != partCount {
		return invalidArgument("parts do not match upload reservation")
	}
	requestedETags := make(map[int32]string, len(requested))
	for _, part := range requested {
		if part == nil {
			return invalidArgument("part is required")
		}
		number := part.GetPartNumber()
		if number < 1 || int(number) > partCount {
			return invalidArgument("part_number is out of range")
		}
		if _, duplicate := requestedETags[number]; duplicate {
			return invalidArgument("duplicate part_number")
		}
		etag := normalizeETag(part.GetEtag())
		if etag == "" {
			return invalidArgument("part etag is required")
		}
		requestedETags[number] = etag
	}
	for _, part := range listed {
		if requestedETags[part.PartNumber] != normalizeETag(part.ETag) {
			return newConnectError(connect.CodeAborted, "multipart part metadata does not match uploaded parts")
		}
	}
	return nil
}

func (h *UploadServiceHandler) verifyUploadedObject(
	ctx context.Context,
	upload *store.FileUploadRecord,
) error {
	info, err := h.objectStorage.HeadObject(ctx, upload.Pathname)
	if err != nil {
		if errors.Is(err, storage.ErrObjectNotFound) {
			return newConnectError(connect.CodeFailedPrecondition, "uploaded object is missing")
		}
		return mapUploadError(err)
	}
	if info.Size != int64(upload.Size) {
		return newConnectError(connect.CodeFailedPrecondition, "uploaded object size mismatch")
	}
	return nil
}

// AbortUpload removes any pending multipart upload and stored object, then
// marks the reservation released (or expired when its TTL already elapsed).
func (h *UploadServiceHandler) AbortUpload(
	ctx context.Context,
	req *connect.Request[knowledgev1.AbortUploadRequest],
) (*connect.Response[knowledgev1.AbortUploadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	uploads := h.store(actor)
	upload, err := h.resolveUpload(ctx, uploads, msg.GetId(), msg.GetPathname())
	if err != nil {
		return nil, err
	}
	if msg.MultipartUploadId != nil && msg.GetMultipartUploadId() != "" &&
		msg.GetMultipartUploadId() != upload.MultipartUploadID {
		return nil, mapUploadError(store.ErrUploadConflict)
	}
	if upload.Status == store.FileUploadStatusSettled {
		return nil, mapUploadError(store.ErrUploadInvalidTransition)
	}
	claimed, err := uploads.Abort(ctx, upload.ID)
	if err != nil {
		return nil, mapUploadError(err)
	}
	if claimed == nil {
		return nil, uploadNotFoundError()
	}
	if claimed.Status == store.FileUploadStatusCleaning {
		if err := h.requireObjectStorage(); err != nil {
			return nil, err
		}
		if err := wiring.DeleteUploadObject(
			ctx, h.objectStorage, claimed.Pathname, claimed.MultipartUploadID,
		); err != nil {
			return nil, mapUploadError(err)
		}
		if !claimed.ExpiresAt.After(h.now().UTC()) {
			claimed, err = uploads.MarkExpired(ctx, claimed.ID)
		} else {
			claimed, err = uploads.MarkReleased(ctx, claimed.ID)
		}
		if err != nil {
			return nil, mapUploadError(err)
		}
		if claimed == nil {
			return nil, uploadNotFoundError()
		}
	}
	mapped, err := mapUploadRecord(*claimed)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.AbortUploadResponse{Upload: mapped}), nil
}

// ListUploads lists uploads in the caller's ownership scope.
func (h *UploadServiceHandler) ListUploads(
	ctx context.Context,
	req *connect.Request[knowledgev1.ListUploadsRequest],
) (*connect.Response[knowledgev1.ListUploadsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	statuses := make([]store.FileUploadStatus, 0, len(msg.GetStatuses()))
	for _, status := range msg.GetStatuses() {
		mapped, mapErr := mapUploadStatusToStore(status)
		if mapErr != nil {
			return nil, mapErr
		}
		statuses = append(statuses, mapped)
	}
	limit := defaultUploadListLimit
	if msg.Limit != nil {
		if msg.GetLimit() <= 0 {
			return nil, invalidArgument("limit must be positive")
		}
		if msg.GetLimit() > maxUploadListLimit {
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
	result, err := h.store(actor).List(ctx, store.FileUploadListParams{
		Statuses:       statuses,
		PathnamePrefix: msg.GetPathnamePrefix(),
		Limit:          &limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, mapUploadError(err)
	}
	uploads, err := mapUploadRecords(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.ListUploadsResponse{
		Uploads: uploads,
		Total:   result.Total,
	}), nil
}

func uploadPartCount(size int, partSize int) (int, bool) {
	if size <= 0 || partSize <= 0 {
		return 0, false
	}
	count := (size + partSize - 1) / partSize
	if count < 1 || count > maxMultipartPartCount {
		return 0, false
	}
	return count, true
}

func expectedPartSize(size int, partSize int, partNumber int, partCount int) int {
	if partNumber == partCount {
		return size - (partCount-1)*partSize
	}
	return partSize
}

func normalizeETag(value string) string {
	return strings.Trim(strings.TrimSpace(value), "\"")
}

func equalOptionalIntValue(left, right *int) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func uploadNotFoundError() error {
	return newConnectError(connect.CodeNotFound, "upload not found")
}

func mapUploadError(err error) error {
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
	case errors.Is(err, store.ErrUploadNotFound):
		return uploadNotFoundError()
	case errors.Is(err, store.ErrFileNotFound):
		return newConnectError(connect.CodeNotFound, "file not found")
	case errors.Is(err, store.ErrUploadExpired):
		return newConnectError(connect.CodeFailedPrecondition, "upload session has expired")
	case errors.Is(err, store.ErrUploadInvalidTransition):
		return newConnectError(
			connect.CodeFailedPrecondition,
			"upload session state does not allow this operation",
		)
	case errors.Is(err, store.ErrUploadConflict), errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAborted, "upload session conflict")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid upload input")
	case errors.Is(err, store.ErrReferenceViolation):
		return newConnectError(connect.CodeNotFound, "referenced resource not found")
	case errors.Is(err, wiring.ErrObjectStorageDisabled):
		return newConnectError(connect.CodeFailedPrecondition, "object storage is disabled")
	case errors.Is(err, wiring.ErrObjectStorageCredentialsMissing):
		return newConnectError(connect.CodeFailedPrecondition, "object storage credentials are missing")
	case errors.Is(err, storage.ErrObjectNotFound):
		return newConnectError(connect.CodeFailedPrecondition, "uploaded object is missing")
	case errors.Is(err, storage.ErrMultipartUploadNotFound):
		return newConnectError(connect.CodeFailedPrecondition, "multipart upload is missing")
	case errors.Is(err, storage.ErrOperationFailed):
		return newConnectError(connect.CodeUnavailable, "object storage operation failed")
	default:
		return internalError()
	}
}
