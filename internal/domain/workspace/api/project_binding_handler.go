package api

import (
	"context"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func validateBindingRoleValue(value *string) error {
	if value == nil {
		return nil
	}
	return validateProjectOpsBindingText(value, "role", core.ProjectBindingRoleMax)
}

func validateBindingResponsibilityValue(value *string) error {
	if value == nil {
		return nil
	}
	return validateProjectOpsBindingText(
		value, "responsibility", core.ProjectBindingResponsibilityMax,
	)
}

// ListProjectAgents lists visible bindings of a visible project.
func (h *ProjectOpsHandler) ListProjectAgents(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectAgentsRequest],
) (*connect.Response[workspacev1.ListProjectAgentsResponse], error) {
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
	records, total, err := h.service.ListProjectAgents(ctx, actor, projectID, store.ListProjectAgentsParams{
		Enabled: req.Msg.Enabled,
		Role:    req.Msg.Role,
		Search:  req.Msg.GetSearch(),
		Limit:   req.Msg.GetLimit(),
		Offset:  req.Msg.GetOffset(),
	})
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	items := make([]*workspacev1.ProjectAgent, 0, len(records))
	for i := range records {
		item, mapErr := toProtoProjectAgent(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectAgentsResponse{
		Items: items,
		Total: total,
	}), nil
}

// GetProjectAgent returns one visible project agent binding.
func (h *ProjectOpsHandler) GetProjectAgent(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectAgentRequest],
) (*connect.Response[workspacev1.GetProjectAgentResponse], error) {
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
	agentID, err := requiredProjectOpsString(req.Msg.GetAgentId(), "agentId")
	if err != nil {
		return nil, err
	}
	record, err := h.service.GetProjectAgent(ctx, actor, projectID, agentID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	binding, err := toProtoProjectAgent(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetProjectAgentResponse{Binding: binding}), nil
}

// AddProjectAgent upserts one visible agent into a manageable project.
func (h *ProjectOpsHandler) AddProjectAgent(
	ctx context.Context,
	req *connect.Request[workspacev1.AddProjectAgentRequest],
) (*connect.Response[workspacev1.AddProjectAgentResponse], error) {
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
	agentID, err := requiredProjectOpsString(req.Msg.GetAgentId(), "agentId")
	if err != nil {
		return nil, err
	}
	if err := validateBindingRoleValue(req.Msg.Role); err != nil {
		return nil, err
	}
	if err := validateBindingResponsibilityValue(req.Msg.Responsibility); err != nil {
		return nil, err
	}
	record, err := h.service.AddProjectAgent(ctx, actor, store.AddProjectAgentInput{
		ID:             req.Msg.GetId(),
		ProjectID:      projectID,
		AgentID:        agentID,
		Role:           copyString(req.Msg.Role),
		Responsibility: copyString(req.Msg.Responsibility),
		Enabled:        req.Msg.Enabled,
		SortOrder:      req.Msg.SortOrder,
	})
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	binding, err := toProtoProjectAgent(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddProjectAgentResponse{Binding: binding}), nil
}

// UpdateProjectAgent patches one existing project agent binding.
func (h *ProjectOpsHandler) UpdateProjectAgent(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectAgentRequest],
) (*connect.Response[workspacev1.UpdateProjectAgentResponse], error) {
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
	agentID, err := requiredProjectOpsString(req.Msg.GetAgentId(), "agentId")
	if err != nil {
		return nil, err
	}
	if req.Msg.Role != nil {
		if err := validateBindingRoleValue(req.Msg.Role.Value); err != nil {
			return nil, err
		}
	}
	if req.Msg.Responsibility != nil {
		if err := validateBindingResponsibilityValue(req.Msg.Responsibility.Value); err != nil {
			return nil, err
		}
	}
	record, err := h.service.UpdateProjectAgent(ctx, actor, projectID, agentID,
		store.UpdateProjectAgentInput{
			Enabled:        projectOpsOptionalBool(req.Msg.Enabled),
			Role:           nullableStringPatch(req.Msg.Role),
			Responsibility: nullableStringPatch(req.Msg.Responsibility),
			SortOrder:      projectOpsOptionalInt32(req.Msg.SortOrder),
		})
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	binding, err := toProtoProjectAgent(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectAgentResponse{Binding: binding}), nil
}

// RemoveProjectAgent removes one project agent binding.
func (h *ProjectOpsHandler) RemoveProjectAgent(
	ctx context.Context,
	req *connect.Request[workspacev1.RemoveProjectAgentRequest],
) (*connect.Response[workspacev1.RemoveProjectAgentResponse], error) {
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
	agentID, err := requiredProjectOpsString(req.Msg.GetAgentId(), "agentId")
	if err != nil {
		return nil, err
	}
	removed, err := h.service.RemoveProjectAgent(ctx, actor, projectID, agentID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	if !removed {
		return nil, notFoundError("project agent binding not found")
	}
	return connect.NewResponse(&workspacev1.RemoveProjectAgentResponse{
		Removed:   true,
		ProjectId: projectID,
		AgentId:   agentID,
	}), nil
}

// ListProjectChatGroups lists visible bindings of a visible project.
func (h *ProjectOpsHandler) ListProjectChatGroups(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectChatGroupsRequest],
) (*connect.Response[workspacev1.ListProjectChatGroupsResponse], error) {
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
	records, total, err := h.service.ListProjectChatGroups(
		ctx, actor, projectID, store.ListProjectChatGroupsParams{
			Enabled: req.Msg.Enabled,
			Role:    req.Msg.Role,
			Search:  req.Msg.GetSearch(),
			Limit:   req.Msg.GetLimit(),
			Offset:  req.Msg.GetOffset(),
		})
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	items := make([]*workspacev1.ProjectChatGroup, 0, len(records))
	for i := range records {
		item, mapErr := toProtoProjectChatGroup(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectChatGroupsResponse{
		Items: items,
		Total: total,
	}), nil
}

// GetProjectChatGroup returns one visible project chat group binding.
func (h *ProjectOpsHandler) GetProjectChatGroup(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectChatGroupRequest],
) (*connect.Response[workspacev1.GetProjectChatGroupResponse], error) {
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
	chatGroupID, err := requiredProjectOpsString(req.Msg.GetChatGroupId(), "chatGroupId")
	if err != nil {
		return nil, err
	}
	record, err := h.service.GetProjectChatGroup(ctx, actor, projectID, chatGroupID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	binding, err := toProtoProjectChatGroup(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetProjectChatGroupResponse{
		Binding: binding,
	}), nil
}

// AddProjectChatGroup upserts one visible chat group into a manageable
// project.
func (h *ProjectOpsHandler) AddProjectChatGroup(
	ctx context.Context,
	req *connect.Request[workspacev1.AddProjectChatGroupRequest],
) (*connect.Response[workspacev1.AddProjectChatGroupResponse], error) {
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
	chatGroupID, err := requiredProjectOpsString(req.Msg.GetChatGroupId(), "chatGroupId")
	if err != nil {
		return nil, err
	}
	if err := validateBindingRoleValue(req.Msg.Role); err != nil {
		return nil, err
	}
	if err := validateBindingResponsibilityValue(req.Msg.Responsibility); err != nil {
		return nil, err
	}
	record, err := h.service.AddProjectChatGroup(ctx, actor, store.AddProjectChatGroupInput{
		ID:             req.Msg.GetId(),
		ProjectID:      projectID,
		ChatGroupID:    chatGroupID,
		Role:           copyString(req.Msg.Role),
		Responsibility: copyString(req.Msg.Responsibility),
		Enabled:        req.Msg.Enabled,
		SortOrder:      req.Msg.SortOrder,
	})
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	binding, err := toProtoProjectChatGroup(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddProjectChatGroupResponse{
		Binding: binding,
	}), nil
}

// UpdateProjectChatGroup patches one existing project chat group binding.
func (h *ProjectOpsHandler) UpdateProjectChatGroup(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectChatGroupRequest],
) (*connect.Response[workspacev1.UpdateProjectChatGroupResponse], error) {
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
	chatGroupID, err := requiredProjectOpsString(req.Msg.GetChatGroupId(), "chatGroupId")
	if err != nil {
		return nil, err
	}
	if req.Msg.Role != nil {
		if err := validateBindingRoleValue(req.Msg.Role.Value); err != nil {
			return nil, err
		}
	}
	if req.Msg.Responsibility != nil {
		if err := validateBindingResponsibilityValue(req.Msg.Responsibility.Value); err != nil {
			return nil, err
		}
	}
	record, err := h.service.UpdateProjectChatGroup(ctx, actor, projectID, chatGroupID,
		store.UpdateProjectChatGroupInput{
			Enabled:        projectOpsOptionalBool(req.Msg.Enabled),
			Role:           nullableStringPatch(req.Msg.Role),
			Responsibility: nullableStringPatch(req.Msg.Responsibility),
			SortOrder:      projectOpsOptionalInt32(req.Msg.SortOrder),
		})
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	binding, err := toProtoProjectChatGroup(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectChatGroupResponse{
		Binding: binding,
	}), nil
}

// RemoveProjectChatGroup removes one project chat group binding.
func (h *ProjectOpsHandler) RemoveProjectChatGroup(
	ctx context.Context,
	req *connect.Request[workspacev1.RemoveProjectChatGroupRequest],
) (*connect.Response[workspacev1.RemoveProjectChatGroupResponse], error) {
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
	chatGroupID, err := requiredProjectOpsString(req.Msg.GetChatGroupId(), "chatGroupId")
	if err != nil {
		return nil, err
	}
	removed, err := h.service.RemoveProjectChatGroup(ctx, actor, projectID, chatGroupID)
	if err != nil {
		return nil, mapProjectOpsStoreError(err)
	}
	if !removed {
		return nil, notFoundError("project chat group binding not found")
	}
	return connect.NewResponse(&workspacev1.RemoveProjectChatGroupResponse{
		Removed:     true,
		ProjectId:   projectID,
		ChatGroupId: chatGroupID,
	}), nil
}
