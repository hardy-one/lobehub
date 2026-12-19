package api

import (
	"context"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

const (
	maxTeamNameLength        = 255
	maxTeamIdentifierLength  = 16
	maxTeamDescriptionLength = 1000
)

func validateTeamName(name string) error {
	if strings.TrimSpace(name) == "" {
		return invalidArgument("name is required")
	}
	if utf8.RuneCountInString(name) > maxTeamNameLength {
		return invalidArgument("name must be at most 255 characters")
	}
	return nil
}

func validateTeamIdentifier(identifier string) error {
	if strings.TrimSpace(identifier) == "" {
		return invalidArgument("identifier is required")
	}
	if utf8.RuneCountInString(identifier) > maxTeamIdentifierLength {
		return invalidArgument("identifier must be at most 16 characters")
	}
	return nil
}

func validateTeamDescription(description string) error {
	if utf8.RuneCountInString(description) > maxTeamDescriptionLength {
		return invalidArgument("description must be at most 1000 characters")
	}
	return nil
}

func requiredTeamID(value string) (string, error) {
	teamID := strings.TrimSpace(value)
	if teamID == "" {
		return "", invalidArgument("teamId is required")
	}
	return teamID, nil
}

// ListWorkspaceTeams returns every team of the workspace with member counts.
func (h *WorkspaceHandler) ListWorkspaceTeams(ctx context.Context, req *connect.Request[workspacev1.ListWorkspaceTeamsRequest]) (*connect.Response[workspacev1.ListWorkspaceTeamsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	records, err := h.teamStore(actor).List(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items := make([]*workspacev1.WorkspaceTeamSummary, 0, len(records))
	for i := range records {
		item, mapErr := toProtoWorkspaceTeamSummary(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListWorkspaceTeamsResponse{Items: items}), nil
}

// GetWorkspaceTeam returns one team of the workspace.
func (h *WorkspaceHandler) GetWorkspaceTeam(ctx context.Context, req *connect.Request[workspacev1.GetWorkspaceTeamRequest]) (*connect.Response[workspacev1.GetWorkspaceTeamResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	teamID, err := requiredTeamID(req.Msg.GetTeamId())
	if err != nil {
		return nil, err
	}
	record, err := h.teamStore(actor).FindByID(ctx, workspaceID, teamID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace team not found")
	}
	team, err := toProtoWorkspaceTeam(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetWorkspaceTeamResponse{Team: team}), nil
}

// CreateWorkspaceTeam creates a team and adds the requested active members.
func (h *WorkspaceHandler) CreateWorkspaceTeam(ctx context.Context, req *connect.Request[workspacev1.CreateWorkspaceTeamRequest]) (*connect.Response[workspacev1.CreateWorkspaceTeamResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workspaceID, err := effectiveWorkspaceID(msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	if err := validateTeamName(msg.GetName()); err != nil {
		return nil, err
	}
	if err := validateTeamIdentifier(msg.GetIdentifier()); err != nil {
		return nil, err
	}
	input := store.CreateWorkspaceTeamInput{
		WorkspaceID:   workspaceID,
		Name:          msg.GetName(),
		Identifier:    msg.GetIdentifier(),
		MemberUserIDs: msg.GetMemberUserIds(),
	}
	if msg.Description != nil {
		if err := validateTeamDescription(*msg.Description); err != nil {
			return nil, err
		}
		value := *msg.Description
		input.Description = &value
	}
	if msg.Avatar != nil {
		value := *msg.Avatar
		input.Avatar = &value
	}
	record, err := h.teamStore(actor).Create(ctx, input)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	team, err := toProtoWorkspaceTeam(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateWorkspaceTeamResponse{Team: team}), nil
}

// UpdateWorkspaceTeam patches a team's editable fields.
func (h *WorkspaceHandler) UpdateWorkspaceTeam(ctx context.Context, req *connect.Request[workspacev1.UpdateWorkspaceTeamRequest]) (*connect.Response[workspacev1.UpdateWorkspaceTeamResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workspaceID, err := effectiveWorkspaceID(msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	teamID, err := requiredTeamID(msg.GetTeamId())
	if err != nil {
		return nil, err
	}
	var patch store.WorkspaceTeamUpdate
	if msg.Name != nil {
		if err := validateTeamName(*msg.Name); err != nil {
			return nil, err
		}
		patch.Name = store.SetOptional(*msg.Name)
	}
	if msg.Identifier != nil {
		if err := validateTeamIdentifier(*msg.Identifier); err != nil {
			return nil, err
		}
		patch.Identifier = store.SetOptional(*msg.Identifier)
	}
	if msg.Description != nil {
		if msg.Description.Value == nil {
			patch.Description = store.ClearOptional[*string]()
		} else {
			if err := validateTeamDescription(*msg.Description.Value); err != nil {
				return nil, err
			}
			value := *msg.Description.Value
			patch.Description = store.SetOptional(&value)
		}
	}
	if msg.Avatar != nil {
		if msg.Avatar.Value == nil {
			patch.Avatar = store.ClearOptional[*string]()
		} else {
			value := *msg.Avatar.Value
			patch.Avatar = store.SetOptional(&value)
		}
	}
	record, err := h.teamStore(actor).Update(ctx, workspaceID, teamID, patch)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace team not found")
	}
	team, err := toProtoWorkspaceTeam(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateWorkspaceTeamResponse{Team: team}), nil
}

// DeleteWorkspaceTeam deletes a team and cascades its memberships.
func (h *WorkspaceHandler) DeleteWorkspaceTeam(ctx context.Context, req *connect.Request[workspacev1.DeleteWorkspaceTeamRequest]) (*connect.Response[workspacev1.DeleteWorkspaceTeamResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	teamID, err := requiredTeamID(req.Msg.GetTeamId())
	if err != nil {
		return nil, err
	}
	record, err := h.teamStore(actor).Delete(ctx, workspaceID, teamID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace team not found")
	}
	return connect.NewResponse(&workspacev1.DeleteWorkspaceTeamResponse{
		Deleted: true,
		TeamId:  record.ID,
	}), nil
}

// CheckWorkspaceTeamIdentifierAvailable checks identifier uniqueness.
func (h *WorkspaceHandler) CheckWorkspaceTeamIdentifierAvailable(ctx context.Context, req *connect.Request[workspacev1.CheckWorkspaceTeamIdentifierAvailableRequest]) (*connect.Response[workspacev1.CheckWorkspaceTeamIdentifierAvailableResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	identifier := req.Msg.GetIdentifier()
	if err := validateTeamIdentifier(identifier); err != nil {
		return nil, err
	}
	excludeTeamID := strings.TrimSpace(req.Msg.GetExcludeTeamId())
	taken, err := h.teamStore(actor).IsIdentifierTaken(ctx, workspaceID, identifier, excludeTeamID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.CheckWorkspaceTeamIdentifierAvailableResponse{
		Available: !taken,
	}), nil
}

// ListWorkspaceTeamMembers returns a team's memberships.
func (h *WorkspaceHandler) ListWorkspaceTeamMembers(ctx context.Context, req *connect.Request[workspacev1.ListWorkspaceTeamMembersRequest]) (*connect.Response[workspacev1.ListWorkspaceTeamMembersResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	teamID, err := requiredTeamID(req.Msg.GetTeamId())
	if err != nil {
		return nil, err
	}
	records, err := h.teamStore(actor).ListMembers(ctx, workspaceID, teamID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items := make([]*workspacev1.WorkspaceTeamMember, 0, len(records))
	for i := range records {
		item, mapErr := toProtoWorkspaceTeamMember(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListWorkspaceTeamMembersResponse{Items: items}), nil
}

// GetWorkspaceTeamMember returns one team membership.
func (h *WorkspaceHandler) GetWorkspaceTeamMember(ctx context.Context, req *connect.Request[workspacev1.GetWorkspaceTeamMemberRequest]) (*connect.Response[workspacev1.GetWorkspaceTeamMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	teamID, err := requiredTeamID(req.Msg.GetTeamId())
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	record, err := h.teamStore(actor).GetMember(ctx, workspaceID, teamID, userID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace team member not found")
	}
	member, err := toProtoWorkspaceTeamMember(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetWorkspaceTeamMemberResponse{Member: member}), nil
}

// AddWorkspaceTeamMembers idempotently adds active workspace members.
func (h *WorkspaceHandler) AddWorkspaceTeamMembers(ctx context.Context, req *connect.Request[workspacev1.AddWorkspaceTeamMembersRequest]) (*connect.Response[workspacev1.AddWorkspaceTeamMembersResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	teamID, err := requiredTeamID(req.Msg.GetTeamId())
	if err != nil {
		return nil, err
	}
	added, err := h.teamStore(actor).AddMembers(ctx, workspaceID, teamID, req.Msg.GetUserIds())
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if added == nil {
		added = []string{}
	}
	return connect.NewResponse(&workspacev1.AddWorkspaceTeamMembersResponse{AddedUserIds: added}), nil
}

// RemoveWorkspaceTeamMember removes one user from a team.
func (h *WorkspaceHandler) RemoveWorkspaceTeamMember(ctx context.Context, req *connect.Request[workspacev1.RemoveWorkspaceTeamMemberRequest]) (*connect.Response[workspacev1.RemoveWorkspaceTeamMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	teamID, err := requiredTeamID(req.Msg.GetTeamId())
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	removed, err := h.teamStore(actor).RemoveMember(ctx, workspaceID, teamID, userID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.RemoveWorkspaceTeamMemberResponse{Removed: removed}), nil
}

// UpdateWorkspaceTeamMemberRole updates a team member's reserved role column.
func (h *WorkspaceHandler) UpdateWorkspaceTeamMemberRole(ctx context.Context, req *connect.Request[workspacev1.UpdateWorkspaceTeamMemberRoleRequest]) (*connect.Response[workspacev1.UpdateWorkspaceTeamMemberRoleResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	teamID, err := requiredTeamID(req.Msg.GetTeamId())
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	role, err := roleFromProtoForUpdate(req.Msg.GetRole())
	if err != nil {
		return nil, err
	}
	affected, err := h.teamStore(actor).UpdateMemberRole(ctx, workspaceID, teamID, userID, role)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if affected == 0 {
		return nil, notFoundError("workspace team member not found")
	}
	return connect.NewResponse(&workspacev1.UpdateWorkspaceTeamMemberRoleResponse{
		Updated:     true,
		WorkspaceId: workspaceID,
		TeamId:      teamID,
		UserId:      userID,
	}), nil
}
