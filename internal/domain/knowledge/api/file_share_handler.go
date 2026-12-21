package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// FileShareHandler adapts FileShareService RPCs to the scoped FileShareStore
// through FileShareService.
type FileShareHandler struct {
	db  *sql.DB
	now func() time.Time
	ttl time.Duration
}

var _ knowledgev1connect.FileShareServiceHandler = (*FileShareHandler)(nil)

// NewFileShareHandler builds a handler over the PostgreSQL pool.
func NewFileShareHandler(db *sql.DB, opts ...SocialOption) *FileShareHandler {
	cfg := newSocialConfig(opts...)
	return &FileShareHandler{db: db, now: cfg.now, ttl: cfg.shareTTL}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *FileShareHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewFileShareServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *FileShareHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *FileShareHandler) service(actor *kernel.ActorContext) *app.FileShareService {
	userID := ""
	var workspaceID *string
	if actor != nil {
		userID = actor.UserID()
		workspaceID = workspaceIDOption(actor)
	}
	repo := store.NewFileShareStore(h.db, store.FileShareStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       h.now,
		ShareTTL:    h.ttl,
	})
	return app.NewFileShareService(repo)
}

func normalizeFileShareID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", invalidArgument("fileId is required")
	}
	return trimmed, nil
}

// CreateFileShare creates or returns the existing share for a visible file.
func (h *FileShareHandler) CreateFileShare(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateFileShareRequest],
) (*connect.Response[knowledgev1.CreateFileShareResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	fileID, err := normalizeFileShareID(req.Msg.GetFileId())
	if err != nil {
		return nil, err
	}
	var visibility *string
	if req.Msg.Visibility != nil {
		mapped, mapErr := mapFileShareVisibilityToStore(req.Msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		visibility = &mapped
	}
	var config, metadata map[string]any
	if req.Msg.Config != nil {
		config = structToMap(req.Msg.Config)
	}
	if req.Msg.Metadata != nil {
		metadata = structToMap(req.Msg.Metadata)
	}
	result, err := h.service(actor).CreateShare(ctx, fileID, visibility, config, metadata)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if result == nil || result.Share == nil {
		return nil, internalError()
	}
	share, err := mapFileShareRecord(result.Share)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreateFileShareResponse{
		Share:   share,
		Created: result.Created,
	}), nil
}

// GetShareSettings returns the caller-visible share settings for a file.
func (h *FileShareHandler) GetShareSettings(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetShareSettingsRequest],
) (*connect.Response[knowledgev1.GetShareSettingsResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	fileID, err := normalizeFileShareID(req.Msg.GetFileId())
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).GetShare(ctx, fileID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, mapSocialStoreError(store.ErrFileShareNotFound)
	}
	share, err := mapFileShareRecord(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetShareSettingsResponse{Share: share}), nil
}

// UpdateShareSettings updates visibility, config and/or metadata.
func (h *FileShareHandler) UpdateShareSettings(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateShareSettingsRequest],
) (*connect.Response[knowledgev1.UpdateShareSettingsResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	fileID, err := normalizeFileShareID(msg.GetFileId())
	if err != nil {
		return nil, err
	}
	input := app.FileShareUpdateInput{
		ConfigSet:   msg.Config != nil,
		MetadataSet: msg.Metadata != nil,
	}
	if msg.Visibility == nil && !input.ConfigSet && !input.MetadataSet {
		return nil, invalidArgument("at least one field is required")
	}
	if msg.Visibility != nil {
		mapped, mapErr := mapFileShareVisibilityToStore(msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		input.Visibility = &mapped
	}
	if msg.Config != nil {
		input.Config = structToMap(msg.Config)
	}
	if msg.Metadata != nil {
		input.Metadata = structToMap(msg.Metadata)
	}
	rec, err := h.service(actor).UpdateShare(ctx, fileID, input)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, mapSocialStoreError(store.ErrFileShareNotFound)
	}
	share, err := mapFileShareRecord(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.UpdateShareSettingsResponse{Share: share}), nil
}

// DeleteFileShare deletes the share row in caller scope.
func (h *FileShareHandler) DeleteFileShare(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteFileShareRequest],
) (*connect.Response[knowledgev1.DeleteFileShareResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	fileID, err := normalizeFileShareID(req.Msg.GetFileId())
	if err != nil {
		return nil, err
	}
	deleted, err := h.service(actor).DeleteShare(ctx, fileID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteFileShareResponse{Deleted: deleted}), nil
}

// GetSharedFile resolves a public shared file by share token.
func (h *FileShareHandler) GetSharedFile(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetSharedFileRequest],
) (*connect.Response[knowledgev1.GetSharedFileResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	shareID := strings.TrimSpace(req.Msg.GetShareId())
	if shareID == "" {
		return nil, invalidArgument("shareId is required")
	}
	accessUserID := optionalActorUserID(ctx)
	rec, err := h.service(nil).GetSharedFile(ctx, shareID, accessUserID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, internalError()
	}
	file, err := mapSharedFileRecord(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetSharedFileResponse{File: file}), nil
}
