package api

import (
	"fmt"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func toProtoWorkspaceTeam(record *store.WorkspaceTeamRecord) (*workspacev1.WorkspaceTeam, error) {
	if record == nil {
		return nil, fmt.Errorf("nil workspace team record")
	}
	createdAt, err := toProtoTimestamp(record.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(record.UpdatedAt)
	if err != nil {
		return nil, err
	}
	team := &workspacev1.WorkspaceTeam{
		Id:          record.ID,
		WorkspaceId: record.WorkspaceID,
		Name:        record.Name,
		Identifier:  record.Identifier,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}
	if record.Description != nil {
		value := *record.Description
		team.Description = &value
	}
	if record.Avatar != nil {
		value := *record.Avatar
		team.Avatar = &value
	}
	if record.CreatedBy != nil {
		value := *record.CreatedBy
		team.CreatedBy = &value
	}
	return team, nil
}

func toProtoWorkspaceTeamSummary(record *store.WorkspaceTeamWithMemberCount) (*workspacev1.WorkspaceTeamSummary, error) {
	if record == nil {
		return nil, fmt.Errorf("nil workspace team summary record")
	}
	team, err := toProtoWorkspaceTeam(&record.WorkspaceTeamRecord)
	if err != nil {
		return nil, err
	}
	return &workspacev1.WorkspaceTeamSummary{
		Team:        team,
		MemberCount: record.MemberCount,
	}, nil
}

func toProtoWorkspaceTeamMember(record *store.WorkspaceTeamMemberRecord) (*workspacev1.WorkspaceTeamMember, error) {
	if record == nil {
		return nil, fmt.Errorf("nil workspace team member record")
	}
	role, err := roleRecordToProto(record.Role)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(record.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.WorkspaceTeamMember{
		Id:          record.ID,
		TeamId:      record.TeamID,
		WorkspaceId: record.WorkspaceID,
		UserId:      record.UserID,
		Role:        role,
		CreatedAt:   createdAt,
	}, nil
}
