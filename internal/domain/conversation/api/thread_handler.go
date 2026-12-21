package api

import (
	"context"
	"database/sql"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const maxThreadQueryPageSize = 100

// ThreadHandler adapts the conversation ConversationService Thread RPCs to the
// PostgreSQL ThreadStore through the app ThreadService. Actor and workspace
// scope come exclusively from the verified kernel.ActorContext; request
// messages never carry a caller identity.
type ThreadHandler struct {
	db *sql.DB
}

// NewThreadHandler builds a handler over the PostgreSQL pool.
func NewThreadHandler(db *sql.DB) *ThreadHandler {
	return &ThreadHandler{db: db}
}

func (h *ThreadHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func (h *ThreadHandler) threadService(actor *kernel.ActorContext) *app.ThreadService {
	repo := store.NewThreadStore(h.db, store.ThreadStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewThreadService(repo)
}

// GetThread returns one visible live thread by id.
func (h *ThreadHandler) GetThread(ctx context.Context, req *connect.Request[conversationv1.GetThreadRequest]) (*connect.Response[conversationv1.GetThreadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.threadService(actor).FindByID(ctx, id)
	if err != nil {
		return nil, mapThreadStoreError(err)
	}
	if rec == nil {
		return nil, threadNotFoundError()
	}
	thread, err := threadRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetThreadResponse{Thread: thread}), nil
}

// ListThreads lists visible live threads with optional filters and pagination.
func (h *ThreadHandler) ListThreads(ctx context.Context, req *connect.Request[conversationv1.ListThreadsRequest]) (*connect.Response[conversationv1.ListThreadsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	types, err := threadTypesFromProto(msg.GetTypes())
	if err != nil {
		return nil, err
	}
	statuses, err := threadStatusesFromProto(msg.GetStatuses())
	if err != nil {
		return nil, err
	}
	if msg.Current != nil && *msg.Current < 0 {
		return nil, invalidArgument("current must be non-negative")
	}
	if msg.PageSize != nil {
		if *msg.PageSize < 0 {
			return nil, invalidArgument("pageSize must be non-negative")
		}
		if *msg.PageSize > maxThreadQueryPageSize {
			return nil, invalidArgument("pageSize must be at most 100")
		}
	}
	params := store.QueryThreadsParams{
		TopicID:        copyString(msg.TopicId),
		ParentThreadID: copyString(msg.ParentThreadId),
		AgentID:        copyString(msg.AgentId),
		GroupID:        copyString(msg.GroupId),
		Types:          types,
		Statuses:       statuses,
		Current:        int(msg.GetCurrent()),
		PageSize:       int(msg.GetPageSize()),
	}
	result, err := h.threadService(actor).Query(ctx, params)
	if err != nil {
		return nil, mapThreadStoreError(err)
	}
	items, err := threadRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListThreadsResponse{
		Items: items,
		Total: result.Total,
	}), nil
}

// CreateThread creates one thread in caller scope.
func (h *ThreadHandler) CreateThread(ctx context.Context, req *connect.Request[conversationv1.CreateThreadRequest]) (*connect.Response[conversationv1.CreateThreadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := threadCreateInputFromProto(req.Msg.Input)
	if err != nil {
		return nil, err
	}
	rec, err := h.threadService(actor).Create(ctx, input)
	if err != nil {
		return nil, mapThreadStoreError(err)
	}
	thread, err := threadRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateThreadResponse{Thread: thread}), nil
}

// UpdateThread applies a partial update to one visible live thread.
func (h *ThreadHandler) UpdateThread(ctx context.Context, req *connect.Request[conversationv1.UpdateThreadRequest]) (*connect.Response[conversationv1.UpdateThreadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("id is required")
	}
	patch, err := threadUpdateFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}
	rec, err := h.threadService(actor).Update(ctx, id, patch)
	if err != nil {
		return nil, mapThreadStoreError(err)
	}
	if rec == nil {
		return nil, threadNotFoundError()
	}
	thread, err := threadRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateThreadResponse{Thread: thread}), nil
}

// DeleteThread hard-deletes one visible live thread.
func (h *ThreadHandler) DeleteThread(ctx context.Context, req *connect.Request[conversationv1.DeleteThreadRequest]) (*connect.Response[conversationv1.DeleteThreadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("id is required")
	}
	deleted, err := h.threadService(actor).Delete(ctx, id)
	if err != nil {
		return nil, mapThreadStoreError(err)
	}
	if deleted == 0 {
		return nil, threadNotFoundError()
	}
	return connect.NewResponse(&conversationv1.DeleteThreadResponse{Deleted: deleted}), nil
}

// DeleteAllThreads hard-deletes every live thread created by the caller.
func (h *ThreadHandler) DeleteAllThreads(ctx context.Context, req *connect.Request[conversationv1.DeleteAllThreadsRequest]) (*connect.Response[conversationv1.DeleteAllThreadsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.threadService(actor).DeleteAll(ctx)
	if err != nil {
		return nil, mapThreadStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DeleteAllThreadsResponse{Deleted: deleted}), nil
}
