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
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// WorkHandler adapts the WorkService ConnectRPC contract to the workspace app
// WorkService and PostgreSQL stores. Actor and workspace scope come
// exclusively from kernel.ActorContext injected by the edge authn layer;
// request messages never carry a caller identity or selectable scope.
type WorkHandler struct {
	db      *sql.DB
	service *workspaceapp.WorkService
}

var _ workspacev1connect.WorkServiceHandler = (*WorkHandler)(nil)

// NewWorkHandler builds a WorkService handler over the PostgreSQL pool.
func NewWorkHandler(db *sql.DB, opts ...workspaceapp.ServiceOption) *WorkHandler {
	return &WorkHandler{
		db:      db,
		service: workspaceapp.NewWorkService(db, opts...),
	}
}

// Handler returns the WorkService ConnectRPC path and HTTP handler.
func (h *WorkHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return workspacev1connect.NewWorkServiceHandler(h, opts...)
}

// Mount registers the WorkService on mux at its generated ConnectRPC path.
func (h *WorkHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *WorkHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func workAppActor(actor *kernel.ActorContext) workspaceapp.Actor {
	if actor == nil {
		return workspaceapp.Actor{}
	}
	return workspaceapp.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()}
}

func requiredWorkString(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", invalidArgument(field + " is required")
	}
	return trimmed, nil
}

// CreateWork creates one Work identity in caller scope.
func (h *WorkHandler) CreateWork(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateWorkRequest],
) (*connect.Response[workspacev1.CreateWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := store.CreateWorkInput{
		ID:             strings.TrimSpace(msg.GetId()),
		Type:           msg.GetType(),
		ResourceType:   msg.GetResourceType(),
		ResourceID:     copyString(msg.ResourceId),
		Title:          copyString(msg.Title),
		Description:    copyString(msg.Description),
		Identifier:     copyString(msg.Identifier),
		Status:         copyString(msg.Status),
		URL:            copyString(msg.Url),
		ToolName:       msg.GetToolName(),
		ToolIdentifier: msg.GetToolIdentifier(),
		OriginTopicID:  copyString(msg.OriginTopicId),
		OriginThreadID: copyString(msg.OriginThreadId),
		OriginAgentID:  copyString(msg.OriginAgentId),
		Metadata:       structFromProto(msg.Metadata),
	}
	if msg.Visibility != nil {
		visibility, visibilityErr := workVisibilityFromProto(*msg.Visibility, true)
		if visibilityErr != nil {
			return nil, visibilityErr
		}
		input.Visibility = visibility
	}
	rec, err := h.service.CreateWork(ctx, workAppActor(actor), input)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	work, err := workRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateWorkResponse{Work: work}), nil
}

// GetWork returns one visible live Work by id.
func (h *WorkHandler) GetWork(
	ctx context.Context,
	req *connect.Request[workspacev1.GetWorkRequest],
) (*connect.Response[workspacev1.GetWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredWorkString(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.GetWork(ctx, workAppActor(actor), id)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("work not found")
	}
	work, err := workRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetWorkResponse{Work: work}), nil
}

// ListWorks lists visible live Works with filters and keyset pagination.
func (h *WorkHandler) ListWorks(
	ctx context.Context,
	req *connect.Request[workspacev1.ListWorksRequest],
) (*connect.Response[workspacev1.ListWorksResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := store.WorkListParams{
		Type:                   copyString(msg.Type),
		ResourceType:           copyString(msg.ResourceType),
		Status:                 copyString(msg.Status),
		OriginTopicID:          copyString(msg.OriginTopicId),
		OriginAgentID:          copyString(msg.OriginAgentId),
		Search:                 msg.GetSearch(),
		Limit:                  msg.GetLimit(),
		Cursor:                 msg.GetCursor(),
		IncludeFileWorks:       msg.GetIncludeFileWorks(),
		IncludeArtboardWorks:   msg.GetIncludeArtboardWorks(),
		IncludeLiveReportWorks: msg.GetIncludeLiveReportWorks(),
	}
	if msg.Visibility != nil {
		visibility, visibilityErr := workVisibilityFromProto(*msg.Visibility, true)
		if visibilityErr != nil {
			return nil, visibilityErr
		}
		if visibility != "" {
			params.Visibility = &visibility
		}
	}
	page, err := h.service.ListWorks(ctx, workAppActor(actor), params)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	items := make([]*workspacev1.Work, 0, len(page.Items))
	for i := range page.Items {
		work, mapErr := workRecordToProto(&page.Items[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, work)
	}
	return connect.NewResponse(&workspacev1.ListWorksResponse{
		Items:      items,
		NextCursor: page.NextCursor,
	}), nil
}

// UpdateWork patches one visible live Work.
func (h *WorkHandler) UpdateWork(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateWorkRequest],
) (*connect.Response[workspacev1.UpdateWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id, err := requiredWorkString(msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	patch := store.WorkUpdate{
		Title:       workNullableStringPatch(msg.Title),
		Description: workNullableStringPatch(msg.Description),
		Identifier:  workNullableStringPatch(msg.Identifier),
		Status:      workNullableStringPatch(msg.Status),
		URL:         workNullableStringPatch(msg.Url),
		Metadata:    workNullableStructPatch(msg.Metadata),
	}
	if msg.Visibility != nil {
		visibility, visibilityErr := workVisibilityFromProto(*msg.Visibility, false)
		if visibilityErr != nil {
			return nil, visibilityErr
		}
		patch.Visibility = store.SetOptional(visibility)
	}
	rec, err := h.service.UpdateWork(ctx, workAppActor(actor), id, patch)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	work, err := workRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateWorkResponse{Work: work}), nil
}

// UpdateWorkStatus sets or clears works.status on one visible live Work.
func (h *WorkHandler) UpdateWorkStatus(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateWorkStatusRequest],
) (*connect.Response[workspacev1.UpdateWorkStatusResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id, err := requiredWorkString(msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	if msg.Status == nil {
		return nil, invalidArgument("status is required")
	}
	rec, err := h.service.UpdateWorkStatus(
		ctx, workAppActor(actor), id, workNullableStringPatch(msg.Status),
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	work, err := workRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateWorkStatusResponse{Work: work}), nil
}

// DeleteWork soft-deletes one visible live Work.
func (h *WorkHandler) DeleteWork(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteWorkRequest],
) (*connect.Response[workspacev1.DeleteWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredWorkString(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service.DeleteWork(ctx, workAppActor(actor), id)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	if !deleted {
		return nil, notFoundError("work not found")
	}
	return connect.NewResponse(&workspacev1.DeleteWorkResponse{
		Deleted: true,
		Id:      id,
	}), nil
}

// RestoreWork clears the recycle-bin stamps on one trashed Work.
func (h *WorkHandler) RestoreWork(
	ctx context.Context,
	req *connect.Request[workspacev1.RestoreWorkRequest],
) (*connect.Response[workspacev1.RestoreWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredWorkString(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.RestoreWork(ctx, workAppActor(actor), id)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	work, err := workRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.RestoreWorkResponse{Work: work}), nil
}

// PurgeWork hard-deletes one Work and cascades its versions and bindings.
func (h *WorkHandler) PurgeWork(
	ctx context.Context,
	req *connect.Request[workspacev1.PurgeWorkRequest],
) (*connect.Response[workspacev1.PurgeWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredWorkString(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	purged, err := h.service.PurgeWork(ctx, workAppActor(actor), id)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	if !purged {
		return nil, notFoundError("work not found")
	}
	return connect.NewResponse(&workspacev1.PurgeWorkResponse{
		Purged: true,
		Id:     id,
	}), nil
}

// CreateWorkVersion appends one immutable version to a visible live Work.
func (h *WorkHandler) CreateWorkVersion(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateWorkVersionRequest],
) (*connect.Response[workspacev1.CreateWorkVersionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workID, err := requiredWorkString(msg.GetWorkId(), "workId")
	if err != nil {
		return nil, err
	}
	input := store.CreateWorkVersionInput{
		WorkID:          workID,
		Title:           copyString(msg.Title),
		Description:     copyString(msg.Description),
		Content:         copyString(msg.Content),
		Identifier:      copyString(msg.Identifier),
		Status:          copyString(msg.Status),
		URL:             copyString(msg.Url),
		ToolName:        msg.GetToolName(),
		ToolIdentifier:  msg.GetToolIdentifier(),
		TopicID:         copyString(msg.TopicId),
		ThreadID:        copyString(msg.ThreadId),
		MessageID:       copyString(msg.MessageId),
		RootOperationID: copyString(msg.RootOperationId),
		ToolCallID:      copyString(msg.ToolCallId),
		AgentID:         copyString(msg.AgentId),
		Metadata:        structFromProto(msg.Metadata),
		CumulativeCost:  copyString(msg.CumulativeCost),
		CumulativeUsage: structFromProto(msg.CumulativeUsage),
	}
	changeType, err := workVersionChangeTypeFromProto(msg.GetChangeType(), true)
	if err != nil {
		return nil, err
	}
	input.ChangeType = changeType
	result, err := h.service.CreateWorkVersion(ctx, workAppActor(actor), input)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	version, err := workVersionRecordToProto(result.Version)
	if err != nil {
		return nil, internalError()
	}
	work, err := workRecordToProto(result.Work)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateWorkVersionResponse{
		Version: version,
		Work:    work,
		Created: result.Created,
	}), nil
}

// GetWorkVersion resolves one visible Work version by id or number.
func (h *WorkHandler) GetWorkVersion(
	ctx context.Context,
	req *connect.Request[workspacev1.GetWorkVersionRequest],
) (*connect.Response[workspacev1.GetWorkVersionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workID, err := requiredWorkString(msg.GetWorkId(), "workId")
	if err != nil {
		return nil, err
	}
	versionID := strings.TrimSpace(msg.GetId())
	version := msg.GetVersion()
	if versionID == "" && version <= 0 {
		return nil, invalidArgument("version id or version is required")
	}
	if version < 0 {
		return nil, invalidArgument("version must be positive")
	}
	rec, err := h.service.GetWorkVersion(ctx, workAppActor(actor), workID, versionID, version)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("work version not found")
	}
	mapped, err := workVersionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetWorkVersionResponse{Version: mapped}), nil
}

// ListWorkVersions returns one visible Work's history with paging and total.
func (h *WorkHandler) ListWorkVersions(
	ctx context.Context,
	req *connect.Request[workspacev1.ListWorkVersionsRequest],
) (*connect.Response[workspacev1.ListWorkVersionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workID, err := requiredWorkString(msg.GetWorkId(), "workId")
	if err != nil {
		return nil, err
	}
	records, total, err := h.service.ListWorkVersions(
		ctx, workAppActor(actor), workID, msg.GetLimit(), msg.GetOffset(),
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	items := make([]*workspacev1.WorkVersion, 0, len(records))
	for i := range records {
		mapped, mapErr := workVersionRecordToProto(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&workspacev1.ListWorkVersionsResponse{
		Items: items,
		Total: total,
	}), nil
}

// PublishWorkVersion makes one historical version the current projection.
func (h *WorkHandler) PublishWorkVersion(
	ctx context.Context,
	req *connect.Request[workspacev1.PublishWorkVersionRequest],
) (*connect.Response[workspacev1.PublishWorkVersionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workID, err := requiredWorkString(msg.GetWorkId(), "workId")
	if err != nil {
		return nil, err
	}
	if msg.GetVersion() <= 0 {
		return nil, invalidArgument("version must be positive")
	}
	result, err := h.service.PublishWorkVersion(
		ctx,
		workAppActor(actor),
		workID,
		msg.GetVersion(),
		workNullableStringPatch(msg.Status),
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	work, err := workRecordToProto(result.Work)
	if err != nil {
		return nil, internalError()
	}
	version, err := workVersionRecordToProto(result.Version)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.PublishWorkVersionResponse{
		Work:    work,
		Version: version,
	}), nil
}

// DeleteWorkVersion removes one non-current version of a visible Work.
func (h *WorkHandler) DeleteWorkVersion(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteWorkVersionRequest],
) (*connect.Response[workspacev1.DeleteWorkVersionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workID, err := requiredWorkString(msg.GetWorkId(), "workId")
	if err != nil {
		return nil, err
	}
	if msg.GetVersion() <= 0 {
		return nil, invalidArgument("version must be positive")
	}
	deleted, err := h.service.DeleteWorkVersion(
		ctx, workAppActor(actor), workID, msg.GetVersion(),
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	if !deleted {
		return nil, notFoundError("work version not found")
	}
	return connect.NewResponse(&workspacev1.DeleteWorkVersionResponse{
		Deleted: true,
		WorkId:  workID,
		Version: msg.GetVersion(),
	}), nil
}

// ListProjectWorks lists the Works curated by one visible project.
func (h *WorkHandler) ListProjectWorks(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectWorksRequest],
) (*connect.Response[workspacev1.ListProjectWorksResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredWorkString(msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	records, total, err := h.service.ListProjectWorks(
		ctx, workAppActor(actor), projectID, msg.GetLimit(), msg.GetOffset(),
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	items := make([]*workspacev1.ProjectWork, 0, len(records))
	for i := range records {
		mapped, mapErr := projectWorkRecordToProto(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&workspacev1.ListProjectWorksResponse{
		Items: items,
		Total: total,
	}), nil
}

// AddProjectWork associates one visible Work with a writable project.
func (h *WorkHandler) AddProjectWork(
	ctx context.Context,
	req *connect.Request[workspacev1.AddProjectWorkRequest],
) (*connect.Response[workspacev1.AddProjectWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredWorkString(msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	workID, err := requiredWorkString(msg.GetWorkId(), "workId")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.AddProjectWork(ctx, workAppActor(actor), store.AddProjectWorkInput{
		ProjectID: projectID,
		WorkID:    workID,
		SortOrder: copyInt32(msg.SortOrder),
	})
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	binding, err := projectWorkRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddProjectWorkResponse{Binding: binding}), nil
}

// UpdateProjectWork patches one project Work binding's sort_order.
func (h *WorkHandler) UpdateProjectWork(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectWorkRequest],
) (*connect.Response[workspacev1.UpdateProjectWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredWorkString(msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	workID, err := requiredWorkString(msg.GetWorkId(), "workId")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateProjectWork(
		ctx,
		workAppActor(actor),
		projectID,
		workID,
		store.UpdateProjectWorkInput{SortOrder: workOptionalInt32(msg.SortOrder)},
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	binding, err := projectWorkRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectWorkResponse{Binding: binding}), nil
}

// RemoveProjectWork unbinds one Work from a project.
func (h *WorkHandler) RemoveProjectWork(
	ctx context.Context,
	req *connect.Request[workspacev1.RemoveProjectWorkRequest],
) (*connect.Response[workspacev1.RemoveProjectWorkResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredWorkString(msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	workID, err := requiredWorkString(msg.GetWorkId(), "workId")
	if err != nil {
		return nil, err
	}
	removed, err := h.service.RemoveProjectWork(ctx, workAppActor(actor), projectID, workID)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	if !removed {
		return nil, notFoundError("project work binding not found")
	}
	return connect.NewResponse(&workspacev1.RemoveProjectWorkResponse{
		Removed:   true,
		ProjectId: projectID,
		WorkId:    workID,
	}), nil
}

// ListProjectKnowledgeBases lists knowledge bases bound to one visible project.
func (h *WorkHandler) ListProjectKnowledgeBases(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectKnowledgeBasesRequest],
) (*connect.Response[workspacev1.ListProjectKnowledgeBasesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredWorkString(msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	records, total, err := h.service.ListProjectKnowledgeBases(
		ctx, workAppActor(actor), projectID, msg.GetLimit(), msg.GetOffset(),
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	items := make([]*workspacev1.ProjectKnowledgeBase, 0, len(records))
	for i := range records {
		mapped, mapErr := projectKnowledgeBaseRecordToProto(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&workspacev1.ListProjectKnowledgeBasesResponse{
		Items: items,
		Total: total,
	}), nil
}

// AddProjectKnowledgeBase binds one visible user knowledge base to a project.
func (h *WorkHandler) AddProjectKnowledgeBase(
	ctx context.Context,
	req *connect.Request[workspacev1.AddProjectKnowledgeBaseRequest],
) (*connect.Response[workspacev1.AddProjectKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredWorkString(msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	knowledgeBaseID, err := requiredWorkString(msg.GetKnowledgeBaseId(), "knowledgeBaseId")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.AddProjectKnowledgeBase(
		ctx,
		workAppActor(actor),
		store.AddProjectKnowledgeBaseInput{
			ProjectID:       projectID,
			KnowledgeBaseID: knowledgeBaseID,
			Enabled:         copyBool(msg.Enabled),
			SortOrder:       copyInt32(msg.SortOrder),
		},
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	binding, err := projectKnowledgeBaseRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddProjectKnowledgeBaseResponse{
		Binding: binding,
	}), nil
}

// UpdateProjectKnowledgeBase patches one project knowledge base binding.
func (h *WorkHandler) UpdateProjectKnowledgeBase(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectKnowledgeBaseRequest],
) (*connect.Response[workspacev1.UpdateProjectKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredWorkString(msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	knowledgeBaseID, err := requiredWorkString(msg.GetKnowledgeBaseId(), "knowledgeBaseId")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateProjectKnowledgeBase(
		ctx,
		workAppActor(actor),
		projectID,
		knowledgeBaseID,
		store.UpdateProjectKnowledgeBaseInput{
			Enabled:   workOptionalBool(msg.Enabled),
			SortOrder: workOptionalInt32(msg.SortOrder),
		},
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	binding, err := projectKnowledgeBaseRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectKnowledgeBaseResponse{
		Binding: binding,
	}), nil
}

// RemoveProjectKnowledgeBase unbinds one knowledge base from a project.
func (h *WorkHandler) RemoveProjectKnowledgeBase(
	ctx context.Context,
	req *connect.Request[workspacev1.RemoveProjectKnowledgeBaseRequest],
) (*connect.Response[workspacev1.RemoveProjectKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredWorkString(msg.GetProjectId(), "projectId")
	if err != nil {
		return nil, err
	}
	knowledgeBaseID, err := requiredWorkString(msg.GetKnowledgeBaseId(), "knowledgeBaseId")
	if err != nil {
		return nil, err
	}
	removed, err := h.service.RemoveProjectKnowledgeBase(
		ctx, workAppActor(actor), projectID, knowledgeBaseID,
	)
	if err != nil {
		return nil, mapWorkStoreError(err)
	}
	if !removed {
		return nil, notFoundError("project knowledge base binding not found")
	}
	return connect.NewResponse(&workspacev1.RemoveProjectKnowledgeBaseResponse{
		Removed:         true,
		ProjectId:       projectID,
		KnowledgeBaseId: knowledgeBaseID,
	}), nil
}
