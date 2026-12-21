package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// TaskActivityHandler adapts TaskActivityService to TaskCollabService and the
// append-only PostgreSQL task activity store. Actor and workspace scope come
// exclusively from the verified kernel.ActorContext injected by the edge authn
// layer.
type TaskActivityHandler struct {
	service *workspaceapp.TaskCollabService
}

var _ workspacev1connect.TaskActivityServiceHandler = (*TaskActivityHandler)(nil)

// NewTaskActivityHandler builds the task activity handler over db.
func NewTaskActivityHandler(
	db *sql.DB,
	opts ...workspaceapp.TaskServiceOption,
) *TaskActivityHandler {
	return &TaskActivityHandler{service: workspaceapp.NewTaskCollabService(db, opts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *TaskActivityHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return workspacev1connect.NewTaskActivityServiceHandler(h, opts...)
}

// Mount registers TaskActivityService on mux at its generated ConnectRPC path.
func (h *TaskActivityHandler) Mount(
	mux *http.ServeMux,
	opts ...connect.HandlerOption,
) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// AppendTaskActivity appends one immutable activity row to a visible task.
func (h *TaskActivityHandler) AppendTaskActivity(
	ctx context.Context,
	req *connect.Request[workspacev1.AppendTaskActivityRequest],
) (*connect.Response[workspacev1.AppendTaskActivityResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	taskID := strings.TrimSpace(msg.GetTaskId())
	if taskID == "" {
		return nil, invalidArgument("taskId is required")
	}
	if strings.TrimSpace(msg.GetType()) == "" {
		return nil, invalidArgument("type is required")
	}
	rec, err := h.service.AppendTaskActivity(ctx, taskActor(actor), store.AppendTaskActivityInput{
		TaskID:       taskID,
		Type:         msg.GetType(),
		Payload:      jsonValueFromProto(msg.GetPayload()),
		ActorUserID:  copyString(msg.ActorUserId),
		ActorAgentID: copyString(msg.ActorAgentId),
	})
	if err != nil {
		return nil, mapTaskCollabStoreError(err)
	}
	activity, err := taskActivityRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AppendTaskActivityResponse{Activity: activity}), nil
}

// GetTaskActivity returns one activity row belonging to one visible task.
func (h *TaskActivityHandler) GetTaskActivity(
	ctx context.Context,
	req *connect.Request[workspacev1.GetTaskActivityRequest],
) (*connect.Response[workspacev1.GetTaskActivityResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	taskID := strings.TrimSpace(req.Msg.GetTaskId())
	activityID := strings.TrimSpace(req.Msg.GetActivityId())
	if taskID == "" || activityID == "" {
		return nil, invalidArgument("taskId and activityId are required")
	}
	rec, err := h.service.GetTaskActivity(ctx, taskActor(actor), taskID, activityID)
	if err != nil {
		return nil, mapTaskCollabStoreError(err)
	}
	activity, err := taskActivityRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetTaskActivityResponse{Activity: activity}), nil
}

// ListTaskActivities lists one visible task's activities with filters and
// offset pagination, oldest first.
func (h *TaskActivityHandler) ListTaskActivities(
	ctx context.Context,
	req *connect.Request[workspacev1.ListTaskActivitiesRequest],
) (*connect.Response[workspacev1.ListTaskActivitiesResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	taskID := strings.TrimSpace(msg.GetTaskId())
	if taskID == "" {
		return nil, invalidArgument("taskId is required")
	}
	if msg.GetLimit() < 0 || msg.GetLimit() > core.TaskCollabMaxPageLimit {
		return nil, invalidArgument("limit must be between 0 and 200")
	}
	if msg.GetOffset() < 0 {
		return nil, invalidArgument("offset must be non-negative")
	}
	createdAfter, err := timestampFromProto(msg.GetCreatedAfter())
	if err != nil {
		return nil, err
	}
	createdBefore, err := timestampFromProto(msg.GetCreatedBefore())
	if err != nil {
		return nil, err
	}
	result, err := h.service.ListTaskActivities(ctx, taskActor(actor), store.TaskActivityFilter{
		TaskID:        taskID,
		Types:         msg.GetTypes(),
		UserID:        copyString(msg.UserId),
		ActorUserID:   copyString(msg.ActorUserId),
		ActorAgentID:  copyString(msg.ActorAgentId),
		CreatedAfter:  createdAfter,
		CreatedBefore: createdBefore,
		Limit:         msg.GetLimit(),
		Offset:        msg.GetOffset(),
	})
	if err != nil {
		return nil, mapTaskCollabStoreError(err)
	}
	items := make([]*workspacev1.TaskActivity, 0, len(result.Items))
	for _, rec := range result.Items {
		item, mapErr := taskActivityRecordToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListTaskActivitiesResponse{
		Items: items,
		Total: result.Total,
	}), nil
}
