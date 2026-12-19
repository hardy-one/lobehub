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

type userMemoryServiceFactory func(
	*sql.DB,
	store.UserMemoryStoreOptions,
	app.Actor,
) *app.UserMemoryService

// UserMemoryHandler adapts the standalone knowledge UserMemoryService proto to
// the scoped PostgreSQL user memory store and app service.
type UserMemoryHandler struct {
	db         *sql.DB
	newService userMemoryServiceFactory
	now        func() time.Time
}

var _ knowledgev1connect.UserMemoryServiceHandler = (*UserMemoryHandler)(nil)

// NewUserMemoryHandler builds a handler over the PostgreSQL pool.
func NewUserMemoryHandler(db *sql.DB) *UserMemoryHandler {
	h := &UserMemoryHandler{db: db, now: time.Now}
	h.newService = func(
		db *sql.DB,
		opts store.UserMemoryStoreOptions,
		actor app.Actor,
	) *app.UserMemoryService {
		return app.NewUserMemoryService(
			store.NewUserMemoryStore(db, opts),
			actor,
		).WithClock(h.now)
	}
	return h
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *UserMemoryHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewUserMemoryServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *UserMemoryHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *UserMemoryHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func (h *UserMemoryHandler) service(actor *kernel.ActorContext) *app.UserMemoryService {
	opts := store.UserMemoryStoreOptions{UserID: actor.UserID()}
	workspaceID := strings.TrimSpace(actor.WorkspaceID())
	if workspaceID != "" {
		opts.WorkspaceID = &workspaceID
	}
	if agentID := strings.TrimSpace(actor.ActingAgentID()); agentID != "" {
		opts.AgentID = &agentID
	}
	return h.newService(
		h.db,
		opts,
		app.Actor{UserID: actor.UserID(), WorkspaceID: workspaceID},
	)
}

func userMemoryRequestMessage[T any](req *connect.Request[T]) (*T, error) {
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	return req.Msg, nil
}

// CreateMemory inserts one parent memory row.
func (h *UserMemoryHandler) CreateMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateMemoryRequest],
) (*connect.Response[knowledgev1.CreateMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	if msg.Memory == nil {
		return nil, invalidArgument("memory is required")
	}
	input, err := baseMemoryInputFromProto(msg.Memory)
	if err != nil {
		return nil, err
	}
	record, err := h.service(actor).CreateMemory(ctx, input)
	if err != nil {
		return nil, mapAppError(err)
	}
	memory, err := userMemoryToProto(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreateMemoryResponse{Memory: memory}), nil
}

// GetMemory returns one visible parent memory.
func (h *UserMemoryHandler) GetMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetMemoryRequest],
) (*connect.Response[knowledgev1.GetMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	record, err := h.service(actor).GetMemory(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	memory, err := userMemoryToProto(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetMemoryResponse{Memory: memory}), nil
}

// QueryMemories returns one filtered, sorted, paginated layer page.
func (h *UserMemoryHandler) QueryMemories(
	ctx context.Context,
	req *connect.Request[knowledgev1.QueryMemoriesRequest],
) (*connect.Response[knowledgev1.QueryMemoriesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	layer := ""
	if msg.Layer != nil {
		layer, err = userMemoryLayerFromProto(*msg.Layer)
		if err != nil {
			return nil, err
		}
	}
	sortKey, err := userMemorySortFromProto(msg.GetSort())
	if err != nil {
		return nil, err
	}
	order, err := sortOrderFromProto(msg.GetOrder())
	if err != nil {
		return nil, err
	}
	states := make([]string, 0, len(msg.GetStates()))
	for _, state := range msg.GetStates() {
		if state == knowledgev1.UserMemoryState_USER_MEMORY_STATE_UNSPECIFIED {
			return nil, invalidArgument("invalid memory state")
		}
		mapped, mapErr := userMemoryStateFromProto(state)
		if mapErr != nil {
			return nil, mapErr
		}
		states = append(states, mapped)
	}
	queryText := ""
	if msg.Q != nil {
		queryText = *msg.Q
	}
	result, err := h.service(actor).QueryMemories(ctx, store.UserMemoryQuery{
		Layer:         layer,
		Categories:    copyStrings(msg.GetCategories()),
		Types:         copyStrings(msg.GetTypes()),
		Statuses:      copyStrings(msg.GetStatuses()),
		Tags:          copyStrings(msg.GetTags()),
		Query:         queryText,
		States:        states,
		Relationships: copyStrings(msg.GetRelationships()),
		Sort:          sortKey,
		Order:         order,
		Page:          int(msg.GetPage()),
		PageSize:      int(msg.GetPageSize()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.UserMemoryDetail, 0, len(result.Items))
	for i := range result.Items {
		item, mapErr := userMemoryDetailToProto(&result.Items[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&knowledgev1.QueryMemoriesResponse{
		Items:    items,
		Page:     int32(result.Page),
		PageSize: int32(result.PageSize),
		Total:    result.Total,
	}), nil
}

// UpdateMemory applies a partial parent memory patch.
func (h *UserMemoryHandler) UpdateMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateMemoryRequest],
) (*connect.Response[knowledgev1.UpdateMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	if msg.Update == nil {
		return nil, invalidArgument("update is required")
	}
	patch, err := userMemoryUpdateFromProto(msg.Update)
	if err != nil {
		return nil, err
	}
	record, err := h.service(actor).UpdateMemory(ctx, msg.GetId(), patch)
	if err != nil {
		return nil, mapAppError(err)
	}
	memory, err := userMemoryToProto(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.UpdateMemoryResponse{Memory: memory}), nil
}

func userMemoryUpdateFromProto(
	input *knowledgev1.UserMemoryUpdate,
) (store.UserMemoryUpdate, error) {
	patch := store.UserMemoryUpdate{}
	if input.MemoryCategory != nil {
		patch.MemoryCategory = store.SetOptional(cloneString(input.MemoryCategory))
	}
	if input.MemoryLayer != nil {
		layer, err := optionalUserMemoryLayerFromProto(input.MemoryLayer)
		if err != nil {
			return store.UserMemoryUpdate{}, err
		}
		patch.MemoryLayer = store.SetOptional(layer)
	}
	if input.MemoryType != nil {
		patch.MemoryType = store.SetOptional(cloneString(input.MemoryType))
	}
	if input.Title != nil {
		patch.Title = store.SetOptional(cloneString(input.Title))
	}
	if input.Summary != nil {
		patch.Summary = store.SetOptional(cloneString(input.Summary))
	}
	if input.Details != nil {
		patch.Details = store.SetOptional(cloneString(input.Details))
	}
	if input.Status != nil {
		patch.Status = store.SetOptional(cloneString(input.Status))
	}
	if input.State != nil {
		state, err := optionalUserMemoryStateFromProto(input.State)
		if err != nil {
			return store.UserMemoryUpdate{}, err
		}
		patch.State = store.SetOptional(state)
	}
	if input.UserLocked != nil {
		patch.UserLocked = store.SetOptional(cloneBool(input.UserLocked))
	}
	if input.AccessedCount != nil {
		patch.AccessedCount = store.SetOptional(cloneInt64(input.AccessedCount))
	}
	if input.LastAccessedAt != nil {
		parsed, err := timeFromProto(input.LastAccessedAt)
		if err != nil {
			return store.UserMemoryUpdate{}, err
		}
		patch.LastAccessedAt = store.SetOptional(parsed)
	}
	if input.CapturedAt != nil {
		parsed, err := timeFromProto(input.CapturedAt)
		if err != nil {
			return store.UserMemoryUpdate{}, err
		}
		patch.CapturedAt = store.SetOptional(parsed)
	}
	if input.Metadata != nil {
		patch.Metadata = store.SetOptional(structToMap(input.Metadata))
	}
	if input.Tags != nil {
		patch.Tags = store.SetOptional(copyStrings(input.Tags.GetValues()))
	}
	return patch, nil
}

// DeleteMemory hard-deletes one owned memory.
func (h *UserMemoryHandler) DeleteMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteMemoryRequest],
) (*connect.Response[knowledgev1.DeleteMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	deleted, err := h.service(actor).DeleteMemory(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteMemoryResponse{Success: deleted}), nil
}

// TrashMemory soft-deletes one owned memory.
func (h *UserMemoryHandler) TrashMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.TrashMemoryRequest],
) (*connect.Response[knowledgev1.TrashMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	record, err := h.service(actor).TrashMemory(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	memory, err := userMemoryToProto(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.TrashMemoryResponse{Success: true, Memory: memory}), nil
}

// RestoreMemory restores one soft-deleted memory.
func (h *UserMemoryHandler) RestoreMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.RestoreMemoryRequest],
) (*connect.Response[knowledgev1.RestoreMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	record, err := h.service(actor).RestoreMemory(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	memory, err := userMemoryToProto(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.RestoreMemoryResponse{
		Success: true,
		Memory:  memory,
	}), nil
}

// DeleteAll deletes every caller memory/persona and resets topic extraction.
func (h *UserMemoryHandler) DeleteAll(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteAllRequest],
) (*connect.Response[knowledgev1.DeleteAllResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := userMemoryRequestMessage(req); err != nil {
		return nil, err
	}
	deleted, err := h.service(actor).DeleteAll(ctx)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteAllResponse{
		Success: true,
		Deleted: deleted,
	}), nil
}

// GetMemoryExtractionTask returns the current/requested extraction task.
func (h *UserMemoryHandler) GetMemoryExtractionTask(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetMemoryExtractionTaskRequest],
) (*connect.Response[knowledgev1.GetMemoryExtractionTaskResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	task, err := h.service(actor).GetMemoryExtractionTask(ctx, msg.GetTaskId())
	if err != nil {
		return nil, mapAppError(err)
	}
	if task == nil {
		return connect.NewResponse(&knowledgev1.GetMemoryExtractionTaskResponse{}), nil
	}
	mapped, err := memoryExtractionTaskToProto(task)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetMemoryExtractionTaskResponse{Task: mapped}), nil
}

// RequestMemoryFromChatTopic validates dates then reports the deferred workflow
// capability as Unimplemented.
func (h *UserMemoryHandler) RequestMemoryFromChatTopic(
	ctx context.Context,
	req *connect.Request[knowledgev1.RequestMemoryFromChatTopicRequest],
) (*connect.Response[knowledgev1.RequestMemoryFromChatTopicResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	fromDate, err := timeFromProto(msg.FromDate)
	if err != nil {
		return nil, err
	}
	toDate, err := timeFromProto(msg.ToDate)
	if err != nil {
		return nil, err
	}
	if err := h.service(actor).RequestMemoryFromChatTopic(ctx, fromDate, toDate); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.RequestMemoryFromChatTopicResponse{}), nil
}
