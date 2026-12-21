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
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// DocumentCommentHandler adapts the DocumentCommentService ConnectRPC RPCs to
// the workspace-scoped DocumentCommentStore through DocumentCommentService.
// Actor and workspace scope come exclusively from kernel.ActorContext.
type DocumentCommentHandler struct {
	db  *sql.DB
	now func() time.Time
}

var _ knowledgev1connect.DocumentCommentServiceHandler = (*DocumentCommentHandler)(nil)

// NewDocumentCommentHandler builds a handler over the PostgreSQL pool.
func NewDocumentCommentHandler(db *sql.DB, opts ...SocialOption) *DocumentCommentHandler {
	cfg := newSocialConfig(opts...)
	return &DocumentCommentHandler{db: db, now: cfg.now}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *DocumentCommentHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewDocumentCommentServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *DocumentCommentHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *DocumentCommentHandler) service(actor *kernel.ActorContext) *app.DocumentCommentService {
	repo := store.NewDocumentCommentStore(h.db, store.DocumentCommentStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
		Clock:       h.now,
	})
	return app.NewDocumentCommentService(repo)
}

func (h *DocumentCommentHandler) commentStore(actor *kernel.ActorContext) *store.DocumentCommentStore {
	return store.NewDocumentCommentStore(h.db, store.DocumentCommentStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
		Clock:       h.now,
	})
}

func socialPageParams(cursor *string, limit *int32) (string, int, error) {
	cursorValue := ""
	if cursor != nil {
		if strings.TrimSpace(*cursor) == "" {
			return "", 0, invalidArgument("cursor must be non-empty")
		}
		cursorValue = *cursor
	}
	limitValue := 0
	if limit != nil {
		if *limit < 1 || *limit > store.MaxDocumentCommentPageLimit {
			return "", 0, invalidArgument("limit must be between 1 and 50")
		}
		limitValue = int(*limit)
	}
	return cursorValue, limitValue, nil
}

// Create creates one root comment or reply in the caller's workspace.
func (h *DocumentCommentHandler) Create(
	ctx context.Context,
	req *connect.Request[knowledgev1.DocumentCommentServiceCreateRequest],
) (*connect.Response[knowledgev1.DocumentCommentServiceCreateResponse], error) {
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
	documentID, ok := core.NormalizeDocumentCommentID(msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	clientID, ok := core.NormalizeDocumentCommentID(msg.GetClientId())
	if !ok {
		return nil, invalidArgument("clientId is required")
	}
	var parentID *string
	if msg.ParentCommentId != nil {
		normalized, valid := core.NormalizeDocumentCommentID(*msg.ParentCommentId)
		if !valid {
			return nil, invalidArgument("parentCommentId must be non-empty")
		}
		parentID = &normalized
	}
	var editorData any
	if msg.EditorData != nil {
		editorData = msg.EditorData.AsInterface()
	}
	normalizedContent, validBody := core.ValidateDocumentCommentBody(
		true, msg.GetContent(), msg.EditorData != nil, editorData,
	)
	if !validBody {
		return nil, invalidArgument("invalid comment body")
	}
	if parentID != nil && msg.SelectionAnchor != nil {
		return nil, invalidArgument("a reply cannot carry a selection anchor")
	}
	anchor := mapDocumentCommentSelectionAnchorFromProto(msg.SelectionAnchor)
	if !core.ValidateDocumentCommentSelectionAnchor(anchor) {
		return nil, invalidArgument("invalid selection anchor")
	}
	if _, err := commentPermissionMatches(ctx, h.db, h.now, actor, "create"); err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, documentID); err != nil {
		return nil, err
	}
	result, err := h.service(actor).Create(ctx, store.CreateDocumentCommentInput{
		DocumentID:      documentID,
		ClientID:        clientID,
		Content:         normalizedContent,
		EditorData:      editorData,
		ParentCommentID: parentID,
		SelectionAnchor: anchor,
	})
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if result == nil || result.Comment == nil {
		return nil, internalError()
	}
	comment, err := mapDocumentCommentRecord(result.Comment)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.DocumentCommentServiceCreateResponse{
		Comment:             comment,
		IsDuplicate:         result.IsDuplicate,
		AddedMentionUserIds: append([]string(nil), result.AddedMentionUserIDs...),
	}), nil
}

// Get returns one visible comment in the caller's workspace.
func (h *DocumentCommentHandler) Get(
	ctx context.Context,
	req *connect.Request[knowledgev1.DocumentCommentServiceGetRequest],
) (*connect.Response[knowledgev1.DocumentCommentServiceGetResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if _, err := requireSocialWorkspace(actor); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, ok := core.NormalizeDocumentCommentID(req.Msg.GetId())
	if !ok {
		return nil, invalidArgument("id is required")
	}
	if _, err := commentPermissionMatches(ctx, h.db, h.now, actor, "read"); err != nil {
		return nil, err
	}
	rec, err := h.commentStore(actor).FindByID(ctx, id)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, mapSocialStoreError(store.ErrDocumentCommentNotFound)
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, rec.DocumentID); err != nil {
		return nil, err
	}
	comment, err := mapDocumentCommentRecord(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.DocumentCommentServiceGetResponse{Comment: comment}), nil
}

// Update updates one live comment authored by the caller.
func (h *DocumentCommentHandler) Update(
	ctx context.Context,
	req *connect.Request[knowledgev1.DocumentCommentServiceUpdateRequest],
) (*connect.Response[knowledgev1.DocumentCommentServiceUpdateResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if _, err := requireSocialWorkspace(actor); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id, ok := core.NormalizeDocumentCommentID(msg.GetId())
	if !ok {
		return nil, invalidArgument("id is required")
	}
	contentSet := msg.Content != nil
	editorDataSet := msg.EditorData != nil
	if !contentSet && !editorDataSet {
		return nil, invalidArgument("at least one field is required")
	}
	var editorData any
	if editorDataSet {
		editorData = msg.EditorData.AsInterface()
	}
	normalizedContent, validBody := core.ValidateDocumentCommentBody(
		contentSet, msg.GetContent(), editorDataSet, editorData,
	)
	if !validBody {
		return nil, invalidArgument("invalid comment body")
	}
	var contentPtr *string
	if contentSet {
		normalizedContentCopy := normalizedContent
		contentPtr = &normalizedContentCopy
	}
	rec, err := h.commentStore(actor).FindByID(ctx, id)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, mapSocialStoreError(store.ErrDocumentCommentNotFound)
	}
	if _, err := commentPermissionMatches(ctx, h.db, h.now, actor, "update"); err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, rec.DocumentID); err != nil {
		return nil, err
	}
	result, err := h.service(actor).Update(ctx, id, contentPtr, editorDataSet, editorData)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if result == nil || result.Comment == nil {
		return nil, internalError()
	}
	comment, err := mapDocumentCommentRecord(result.Comment)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.DocumentCommentServiceUpdateResponse{
		Comment:             comment,
		AddedMentionUserIds: append([]string(nil), result.AddedMentionUserIDs...),
	}), nil
}

// Delete deletes or tombstones one comment.
func (h *DocumentCommentHandler) Delete(
	ctx context.Context,
	req *connect.Request[knowledgev1.DocumentCommentServiceDeleteRequest],
) (*connect.Response[knowledgev1.DocumentCommentServiceDeleteResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if _, err := requireSocialWorkspace(actor); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, ok := core.NormalizeDocumentCommentID(req.Msg.GetId())
	if !ok {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.commentStore(actor).FindByID(ctx, id)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, mapSocialStoreError(store.ErrDocumentCommentNotFound)
	}
	allScope, err := commentPermissionMatches(ctx, h.db, h.now, actor, "delete")
	if err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, rec.DocumentID); err != nil {
		return nil, err
	}
	mode, err := h.service(actor).Delete(ctx, id, allScope)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if mode == "" {
		return nil, permissionDenied("Cannot delete comment")
	}
	mappedMode, err := mapDocumentCommentDeleteMode(mode)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.DocumentCommentServiceDeleteResponse{Mode: mappedMode}), nil
}

// ListAnchors returns anchored roots of a visible document.
func (h *DocumentCommentHandler) ListAnchors(
	ctx context.Context,
	req *connect.Request[knowledgev1.DocumentCommentServiceListAnchorsRequest],
) (*connect.Response[knowledgev1.DocumentCommentServiceListAnchorsResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if _, err := requireSocialWorkspace(actor); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	documentID, ok := core.NormalizeDocumentCommentID(req.Msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	if _, err := commentPermissionMatches(ctx, h.db, h.now, actor, "read"); err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, documentID); err != nil {
		return nil, err
	}
	records, err := h.service(actor).ListAnchors(ctx, documentID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	items := make([]*knowledgev1.DocumentCommentAnchor, 0, len(records))
	for i := range records {
		items = append(items, &knowledgev1.DocumentCommentAnchor{
			Id:              records[i].ID,
			SelectionAnchor: mapDocumentCommentSelectionAnchorToProto(&records[i].SelectionAnchor),
		})
	}
	return connect.NewResponse(&knowledgev1.DocumentCommentServiceListAnchorsResponse{Items: items}), nil
}

// ListReplies lists replies under one root with cursor pagination.
func (h *DocumentCommentHandler) ListReplies(
	ctx context.Context,
	req *connect.Request[knowledgev1.DocumentCommentServiceListRepliesRequest],
) (*connect.Response[knowledgev1.DocumentCommentServiceListRepliesResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if _, err := requireSocialWorkspace(actor); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rootID, ok := core.NormalizeDocumentCommentID(msg.GetRootCommentId())
	if !ok {
		return nil, invalidArgument("rootCommentId is required")
	}
	cursor, limit, err := socialPageParams(msg.Cursor, msg.Limit)
	if err != nil {
		return nil, err
	}
	if _, err := commentPermissionMatches(ctx, h.db, h.now, actor, "read"); err != nil {
		return nil, err
	}
	root, err := h.commentStore(actor).FindByID(ctx, rootID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if root == nil || root.ParentCommentID != nil {
		return nil, newConnectError(connect.CodeNotFound, "document comment thread not found")
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, root.DocumentID); err != nil {
		return nil, err
	}
	page, err := h.service(actor).ListReplies(ctx, rootID, cursor, limit)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if page == nil {
		return nil, internalError()
	}
	items, err := mapDocumentCommentRecords(page.Items)
	if err != nil {
		return nil, internalError()
	}
	resp := &knowledgev1.DocumentCommentServiceListRepliesResponse{Items: items}
	if page.NextCursor != "" {
		next := page.NextCursor
		resp.NextCursor = &next
	}
	if page.Total != nil {
		total := *page.Total
		resp.Total = &total
	}
	return connect.NewResponse(resp), nil
}

// ListThreads lists root threads of a visible document.
func (h *DocumentCommentHandler) ListThreads(
	ctx context.Context,
	req *connect.Request[knowledgev1.DocumentCommentServiceListThreadsRequest],
) (*connect.Response[knowledgev1.DocumentCommentServiceListThreadsResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if _, err := requireSocialWorkspace(actor); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	documentID, ok := core.NormalizeDocumentCommentID(msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	cursor, limit, err := socialPageParams(msg.Cursor, msg.Limit)
	if err != nil {
		return nil, err
	}
	if _, err := commentPermissionMatches(ctx, h.db, h.now, actor, "read"); err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, documentID); err != nil {
		return nil, err
	}
	page, err := h.service(actor).ListThreads(ctx, documentID, msg.Anchored, cursor, limit)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if page == nil {
		return nil, internalError()
	}
	items := make([]*knowledgev1.DocumentCommentThread, 0, len(page.Items))
	for _, item := range page.Items {
		root, mapErr := mapDocumentCommentRecord(item.Root)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, &knowledgev1.DocumentCommentThread{
			Root:       root,
			ReplyCount: item.ReplyCount,
		})
	}
	resp := &knowledgev1.DocumentCommentServiceListThreadsResponse{Items: items}
	if page.NextCursor != "" {
		next := page.NextCursor
		resp.NextCursor = &next
	}
	return connect.NewResponse(resp), nil
}

// Summary counts live comments for a visible document.
func (h *DocumentCommentHandler) Summary(
	ctx context.Context,
	req *connect.Request[knowledgev1.DocumentCommentServiceSummaryRequest],
) (*connect.Response[knowledgev1.DocumentCommentServiceSummaryResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if _, err := requireSocialWorkspace(actor); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	documentID, ok := core.NormalizeDocumentCommentID(req.Msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	if _, err := commentPermissionMatches(ctx, h.db, h.now, actor, "read"); err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, documentID); err != nil {
		return nil, err
	}
	total, err := h.service(actor).Summary(ctx, documentID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.DocumentCommentServiceSummaryResponse{Total: total}), nil
}
