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

// TaskCommentHandler adapts TaskCommentService to TaskCollabService and the
// PostgreSQL task comment store. Actor and workspace scope come exclusively
// from the verified kernel.ActorContext injected by the edge authn layer.
type TaskCommentHandler struct {
	service *workspaceapp.TaskCollabService
}

var _ workspacev1connect.TaskCommentServiceHandler = (*TaskCommentHandler)(nil)

// NewTaskCommentHandler builds the task comment handler over db.
func NewTaskCommentHandler(
	db *sql.DB,
	opts ...workspaceapp.TaskServiceOption,
) *TaskCommentHandler {
	return &TaskCommentHandler{service: workspaceapp.NewTaskCollabService(db, opts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *TaskCommentHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return workspacev1connect.NewTaskCommentServiceHandler(h, opts...)
}

// Mount registers TaskCommentService on mux at its generated ConnectRPC path.
func (h *TaskCommentHandler) Mount(
	mux *http.ServeMux,
	opts ...connect.HandlerOption,
) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateTaskComment creates one comment on a visible task.
func (h *TaskCommentHandler) CreateTaskComment(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateTaskCommentRequest],
) (*connect.Response[workspacev1.CreateTaskCommentResponse], error) {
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
	if strings.TrimSpace(msg.GetContent()) == "" {
		return nil, invalidArgument("content is required")
	}
	rec, err := h.service.CreateTaskComment(ctx, taskActor(actor), store.CreateTaskCommentInput{
		TaskID:        taskID,
		Content:       msg.GetContent(),
		EditorData:    jsonValueFromProto(msg.GetEditorData()),
		AuthorAgentID: copyString(msg.AuthorAgentId),
		BriefID:       copyString(msg.BriefId),
		TopicID:       copyString(msg.TopicId),
	})
	if err != nil {
		return nil, mapTaskCollabStoreError(err)
	}
	comment, err := taskCommentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateTaskCommentResponse{Comment: comment}), nil
}

// GetTaskComment returns one comment belonging to one visible task.
func (h *TaskCommentHandler) GetTaskComment(
	ctx context.Context,
	req *connect.Request[workspacev1.GetTaskCommentRequest],
) (*connect.Response[workspacev1.GetTaskCommentResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	taskID := strings.TrimSpace(req.Msg.GetTaskId())
	commentID := strings.TrimSpace(req.Msg.GetCommentId())
	if taskID == "" || commentID == "" {
		return nil, invalidArgument("taskId and commentId are required")
	}
	rec, err := h.service.GetTaskComment(ctx, taskActor(actor), taskID, commentID)
	if err != nil {
		return nil, mapTaskCollabStoreError(err)
	}
	comment, err := taskCommentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetTaskCommentResponse{Comment: comment}), nil
}

// ListTaskComments lists one visible task's comments oldest first.
func (h *TaskCommentHandler) ListTaskComments(
	ctx context.Context,
	req *connect.Request[workspacev1.ListTaskCommentsRequest],
) (*connect.Response[workspacev1.ListTaskCommentsResponse], error) {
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
	result, err := h.service.ListTaskComments(
		ctx, taskActor(actor), taskID, msg.GetLimit(), msg.GetOffset(),
	)
	if err != nil {
		return nil, mapTaskCollabStoreError(err)
	}
	items := make([]*workspacev1.TaskComment, 0, len(result.Items))
	for _, rec := range result.Items {
		item, mapErr := taskCommentRecordToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListTaskCommentsResponse{
		Items: items,
		Total: result.Total,
	}), nil
}

// UpdateTaskComment replaces one manageable comment's content and edited state.
func (h *TaskCommentHandler) UpdateTaskComment(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateTaskCommentRequest],
) (*connect.Response[workspacev1.UpdateTaskCommentResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	taskID := strings.TrimSpace(msg.GetTaskId())
	commentID := strings.TrimSpace(msg.GetCommentId())
	if taskID == "" || commentID == "" {
		return nil, invalidArgument("taskId and commentId are required")
	}
	if strings.TrimSpace(msg.GetContent()) == "" {
		return nil, invalidArgument("content is required")
	}
	rec, err := h.service.UpdateTaskComment(ctx, taskActor(actor), store.UpdateTaskCommentInput{
		TaskID:     taskID,
		CommentID:  commentID,
		Content:    msg.GetContent(),
		EditorData: jsonValueFromProto(msg.GetEditorData()),
	})
	if err != nil {
		return nil, mapTaskCollabStoreError(err)
	}
	comment, err := taskCommentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateTaskCommentResponse{Comment: comment}), nil
}

// DeleteTaskComment deletes one manageable comment.
func (h *TaskCommentHandler) DeleteTaskComment(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteTaskCommentRequest],
) (*connect.Response[workspacev1.DeleteTaskCommentResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	taskID := strings.TrimSpace(req.Msg.GetTaskId())
	commentID := strings.TrimSpace(req.Msg.GetCommentId())
	if taskID == "" || commentID == "" {
		return nil, invalidArgument("taskId and commentId are required")
	}
	deleted, err := h.service.DeleteTaskComment(ctx, taskActor(actor), taskID, commentID)
	if err != nil {
		return nil, mapTaskCollabStoreError(err)
	}
	return connect.NewResponse(&workspacev1.DeleteTaskCommentResponse{Deleted: deleted}), nil
}
