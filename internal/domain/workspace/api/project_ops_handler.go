package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ProjectOpsHandler adapts ProjectReviewService, ProjectSiteService,
// ProjectAgentService and ProjectChatGroupService to the app.ProjectOpsService
// and PostgreSQL stores. Actor and workspace scope come exclusively from
// kernel.ActorContext injected by the edge authn layer.
type ProjectOpsHandler struct {
	db      *sql.DB
	service *workspaceapp.ProjectOpsService
}

var _ workspacev1connect.ProjectReviewServiceHandler = (*ProjectOpsHandler)(nil)
var _ workspacev1connect.ProjectSiteServiceHandler = (*ProjectOpsHandler)(nil)
var _ workspacev1connect.ProjectAgentServiceHandler = (*ProjectOpsHandler)(nil)
var _ workspacev1connect.ProjectChatGroupServiceHandler = (*ProjectOpsHandler)(nil)

// NewProjectOpsHandler builds the project operations handlers over db.
func NewProjectOpsHandler(
	db *sql.DB,
	opts ...workspaceapp.ServiceOption,
) *ProjectOpsHandler {
	return &ProjectOpsHandler{
		db:      db,
		service: workspaceapp.NewProjectOpsService(db, opts...),
	}
}

// ReviewServiceHandler returns the ProjectReviewService ConnectRPC path and
// HTTP handler.
func (h *ProjectOpsHandler) ReviewServiceHandler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return workspacev1connect.NewProjectReviewServiceHandler(h, opts...)
}

// SiteServiceHandler returns the ProjectSiteService ConnectRPC path and HTTP
// handler.
func (h *ProjectOpsHandler) SiteServiceHandler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return workspacev1connect.NewProjectSiteServiceHandler(h, opts...)
}

// AgentServiceHandler returns the ProjectAgentService ConnectRPC path and HTTP
// handler.
func (h *ProjectOpsHandler) AgentServiceHandler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return workspacev1connect.NewProjectAgentServiceHandler(h, opts...)
}

// ChatGroupServiceHandler returns the ProjectChatGroupService ConnectRPC path
// and HTTP handler.
func (h *ProjectOpsHandler) ChatGroupServiceHandler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return workspacev1connect.NewProjectChatGroupServiceHandler(h, opts...)
}

// Mount registers all four project operations services on mux at their
// generated ConnectRPC paths.
func (h *ProjectOpsHandler) Mount(
	mux *http.ServeMux,
	opts ...connect.HandlerOption,
) {
	if h == nil || mux == nil {
		return
	}
	reviewPath, reviewHandler := workspacev1connect.NewProjectReviewServiceHandler(h, opts...)
	mux.Handle(reviewPath, reviewHandler)
	sitePath, siteHandler := workspacev1connect.NewProjectSiteServiceHandler(h, opts...)
	mux.Handle(sitePath, siteHandler)
	agentPath, agentHandler := workspacev1connect.NewProjectAgentServiceHandler(h, opts...)
	mux.Handle(agentPath, agentHandler)
	chatGroupPath, chatGroupHandler := workspacev1connect.NewProjectChatGroupServiceHandler(h, opts...)
	mux.Handle(chatGroupPath, chatGroupHandler)
}

func (h *ProjectOpsHandler) resolveActor(
	ctx context.Context,
) (*kernel.ActorContext, error) {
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

func (h *ProjectOpsHandler) opsActor(ctx context.Context) (workspaceapp.Actor, error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return workspaceapp.Actor{}, err
	}
	return appActor(actor), nil
}

func requiredProjectOpsString(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", invalidArgument(field + " is required")
	}
	return trimmed, nil
}

func validateProjectOpsSiteName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return invalidArgument("name is required")
	}
	if utf8.RuneCountInString(trimmed) > core.ProjectSiteNameMax {
		return invalidArgument(fmt.Sprintf("name must be at most %d characters",
			core.ProjectSiteNameMax))
	}
	return nil
}

func validateProjectOpsSiteOrigins(origins []string) error {
	if len(origins) == 0 || len(origins) > core.ProjectSiteOriginsMax {
		return invalidArgument(fmt.Sprintf("origins must contain between 1 and %d entries",
			core.ProjectSiteOriginsMax))
	}
	for index, origin := range origins {
		if len(origin) > core.ProjectSiteOriginMaxLength {
			return invalidArgument(fmt.Sprintf("origins[%d] must be at most %d characters",
				index, core.ProjectSiteOriginMaxLength))
		}
	}
	return nil
}

func validateProjectOpsBindingText(value *string, field string, max int) error {
	if value == nil {
		return nil
	}
	if utf8.RuneCountInString(strings.TrimSpace(*value)) > max {
		return invalidArgument(fmt.Sprintf("%s must be at most %d characters", field, max))
	}
	return nil
}

func projectOpsOptionalBool(value *bool) store.Optional[bool] {
	if value == nil {
		return store.Optional[bool]{}
	}
	return store.SetOptional(*value)
}

func projectOpsOptionalInt32(value *int32) store.Optional[int32] {
	if value == nil {
		return store.Optional[int32]{}
	}
	return store.SetOptional(*value)
}

// RequestProjectCompletion moves an active or paused project into reviewing.
func (h *ProjectOpsHandler) RequestProjectCompletion(
	ctx context.Context,
	req *connect.Request[workspacev1.RequestProjectCompletionRequest],
) (*connect.Response[workspacev1.RequestProjectCompletionResponse], error) {
	actor, err := h.opsActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectOpsString(req.Msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	record, err := h.service.RequestProjectCompletion(ctx, actor, projectID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	project, err := toProtoProject(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.RequestProjectCompletionResponse{
		Project: project,
	}), nil
}

// AcceptProjectCompletion records an accepted completion review.
func (h *ProjectOpsHandler) AcceptProjectCompletion(
	ctx context.Context,
	req *connect.Request[workspacev1.AcceptProjectCompletionRequest],
) (*connect.Response[workspacev1.AcceptProjectCompletionResponse], error) {
	actor, err := h.opsActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectOpsString(req.Msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	result, err := h.service.AcceptProjectCompletion(
		ctx, actor, projectID, copyString(req.Msg.Comment),
	)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	project, err := toProtoProject(result.Project)
	if err != nil {
		return nil, internalError()
	}
	review, err := toProtoProjectCompletionReview(result.Review)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AcceptProjectCompletionResponse{
		Project: project,
		Review:  review,
	}), nil
}

// RejectProjectCompletion records a rejected completion review.
func (h *ProjectOpsHandler) RejectProjectCompletion(
	ctx context.Context,
	req *connect.Request[workspacev1.RejectProjectCompletionRequest],
) (*connect.Response[workspacev1.RejectProjectCompletionResponse], error) {
	actor, err := h.opsActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectOpsString(req.Msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	result, err := h.service.RejectProjectCompletion(
		ctx, actor, projectID, req.Msg.GetComment(),
	)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	project, err := toProtoProject(result.Project)
	if err != nil {
		return nil, internalError()
	}
	review, err := toProtoProjectCompletionReview(result.Review)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.RejectProjectCompletionResponse{
		Project: project,
		Review:  review,
	}), nil
}

// ReopenProject reopens a completed or archived completed project.
func (h *ProjectOpsHandler) ReopenProject(
	ctx context.Context,
	req *connect.Request[workspacev1.ReopenProjectRequest],
) (*connect.Response[workspacev1.ReopenProjectResponse], error) {
	actor, err := h.opsActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectOpsString(req.Msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	record, err := h.service.ReopenProject(ctx, actor, projectID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	project, err := toProtoProject(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.ReopenProjectResponse{
		Project: project,
	}), nil
}

// GetProjectCompletionReview resolves one review by id or round.
func (h *ProjectOpsHandler) GetProjectCompletionReview(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectCompletionReviewRequest],
) (*connect.Response[workspacev1.GetProjectCompletionReviewResponse], error) {
	actor, err := h.opsActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectOpsString(req.Msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	record, err := h.service.GetProjectCompletionReview(
		ctx, actor, projectID, req.Msg.GetId(), req.Msg.Round,
	)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	review, err := toProtoProjectCompletionReview(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetProjectCompletionReviewResponse{
		Review: review,
	}), nil
}

// ListProjectCompletionReviews lists one visible project's reviews.
func (h *ProjectOpsHandler) ListProjectCompletionReviews(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectCompletionReviewsRequest],
) (*connect.Response[workspacev1.ListProjectCompletionReviewsResponse], error) {
	actor, err := h.opsActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectOpsString(req.Msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	params := store.ListProjectCompletionReviewsParams{
		ReviewerUserID: copyString(req.Msg.ReviewerUserId),
		Limit:          req.Msg.GetLimit(),
		Offset:         req.Msg.GetOffset(),
	}
	if req.Msg.Decision != nil {
		decision, decisionErr := completionDecisionFromProto(*req.Msg.Decision)
		if decisionErr != nil {
			return nil, decisionErr
		}
		params.Decision = &decision
	}
	records, total, err := h.service.ListProjectCompletionReviews(
		ctx, actor, projectID, params,
	)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	items := make([]*workspacev1.ProjectCompletionReview, 0, len(records))
	for i := range records {
		item, mapErr := toProtoProjectCompletionReview(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectCompletionReviewsResponse{
		Items: items,
		Total: total,
	}), nil
}
