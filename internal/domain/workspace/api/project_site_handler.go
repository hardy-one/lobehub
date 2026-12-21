package api

import (
	"context"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// ListProjectSites lists one visible project's sites.
func (h *ProjectOpsHandler) ListProjectSites(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectSitesRequest],
) (*connect.Response[workspacev1.ListProjectSitesResponse], error) {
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
	params := store.ListProjectSitesParams{
		Search:       req.Msg.GetSearch(),
		AcceptanceID: copyString(req.Msg.AcceptanceId),
		Limit:        req.Msg.GetLimit(),
		Offset:       req.Msg.GetOffset(),
	}
	records, total, err := h.service.ListProjectSites(ctx, actor, projectID, params)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	items := make([]*workspacev1.ProjectSite, 0, len(records))
	for i := range records {
		item, mapErr := toProtoProjectSite(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectSitesResponse{
		Items: items,
		Total: total,
	}), nil
}

// GetProjectSite returns one site belonging to a visible project.
func (h *ProjectOpsHandler) GetProjectSite(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectSiteRequest],
) (*connect.Response[workspacev1.GetProjectSiteResponse], error) {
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
	siteID, err := requiredProjectOpsString(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	record, err := h.service.GetProjectSite(ctx, actor, projectID, siteID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	site, err := toProtoProjectSite(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetProjectSiteResponse{Site: site}), nil
}

// CreateProjectSite creates a site in a writable project.
func (h *ProjectOpsHandler) CreateProjectSite(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateProjectSiteRequest],
) (*connect.Response[workspacev1.CreateProjectSiteResponse], error) {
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
	if err := validateProjectOpsSiteName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	if err := validateProjectOpsSiteOrigins(req.Msg.GetOrigins()); err != nil {
		return nil, err
	}
	id := req.Msg.GetId()
	if id != "" && !core.IsProjectSiteIDValid(id) {
		return nil, invalidArgument("id must match psite_<12 alphanumeric characters>")
	}
	record, err := h.service.CreateProjectSite(ctx, actor, store.CreateProjectSiteInput{
		ID:           id,
		ProjectID:    projectID,
		Name:         req.Msg.GetName(),
		Origins:      append([]string(nil), req.Msg.GetOrigins()...),
		AcceptanceID: copyString(req.Msg.AcceptanceId),
	})
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	site, err := toProtoProjectSite(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateProjectSiteResponse{Site: site}), nil
}

// UpdateProjectSite patches a site in a writable project.
func (h *ProjectOpsHandler) UpdateProjectSite(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectSiteRequest],
) (*connect.Response[workspacev1.UpdateProjectSiteResponse], error) {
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
	siteID, err := requiredProjectOpsString(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	patch := store.UpdateProjectSiteInput{
		AcceptanceID: nullableStringPatch(req.Msg.AcceptanceId),
	}
	if req.Msg.Name != nil {
		if err := validateProjectOpsSiteName(*req.Msg.Name); err != nil {
			return nil, err
		}
		patch.Name = store.SetOptional(*req.Msg.Name)
	}
	if req.Msg.Origins != nil {
		if err := validateProjectOpsSiteOrigins(req.Msg.Origins.GetOrigins()); err != nil {
			return nil, err
		}
		patch.Origins = store.SetOptional(append([]string(nil), req.Msg.Origins.GetOrigins()...))
	}
	record, err := h.service.UpdateProjectSite(ctx, actor, projectID, siteID, patch)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	site, err := toProtoProjectSite(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectSiteResponse{Site: site}), nil
}

// TouchProjectSite stamps last_seen_at at most once per hour.
func (h *ProjectOpsHandler) TouchProjectSite(
	ctx context.Context,
	req *connect.Request[workspacev1.TouchProjectSiteRequest],
) (*connect.Response[workspacev1.TouchProjectSiteResponse], error) {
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
	siteID, err := requiredProjectOpsString(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	record, updated, err := h.service.TouchProjectSite(ctx, actor, projectID, siteID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	site, err := toProtoProjectSite(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.TouchProjectSiteResponse{
		Site:    site,
		Updated: updated,
	}), nil
}

// DeleteProjectSite removes a site from a writable project.
func (h *ProjectOpsHandler) DeleteProjectSite(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteProjectSiteRequest],
) (*connect.Response[workspacev1.DeleteProjectSiteResponse], error) {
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
	siteID, err := requiredProjectOpsString(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service.DeleteProjectSite(ctx, actor, projectID, siteID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	if !deleted {
		return nil, notFoundError("project site not found")
	}
	return connect.NewResponse(&workspacev1.DeleteProjectSiteResponse{
		Deleted:   true,
		ProjectId: projectID,
		Id:        siteID,
	}), nil
}
