package api

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func toProtoTimestamp(value time.Time) (*timestamppb.Timestamp, error) {
	ts := timestamppb.New(value)
	if err := ts.CheckValid(); err != nil {
		return nil, fmt.Errorf("invalid timestamp: %w", err)
	}
	return ts, nil
}

func toProtoOptionalTimestamp(value *time.Time) (*timestamppb.Timestamp, error) {
	if value == nil {
		return nil, nil
	}
	return toProtoTimestamp(*value)
}

func toProtoStruct(value map[string]any) (*structpb.Struct, error) {
	if value == nil {
		return nil, nil
	}
	converted, err := structpb.NewStruct(value)
	if err != nil {
		return nil, fmt.Errorf("encode struct: %w", err)
	}
	return converted, nil
}

func roleRecordToProto(role string) (workspacev1.WorkspaceMemberRole, error) {
	switch role {
	case "owner":
		return workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER, nil
	case "admin":
		return workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN, nil
	case "member":
		return workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER, nil
	case "viewer":
		return workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER, nil
	default:
		return workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_UNSPECIFIED,
			fmt.Errorf("unsupported workspace member role %q", role)
	}
}

// roleFromProtoForAdd maps the AddWorkspaceMember role. UNSPECIFIED keeps the
// store default ("member"); owner cannot be assigned directly.
func roleFromProtoForAdd(role workspacev1.WorkspaceMemberRole) (string, error) {
	switch role {
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_UNSPECIFIED:
		return "", nil
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN:
		return "admin", nil
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER:
		return "member", nil
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER:
		return "viewer", nil
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER:
		return "", invalidArgument("role must be admin, member or viewer")
	default:
		return "", invalidArgument("role must be admin, member or viewer")
	}
}

// roleFromProtoForUpdate maps an explicitly supplied assignable role.
func roleFromProtoForUpdate(role workspacev1.WorkspaceMemberRole) (string, error) {
	switch role {
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_UNSPECIFIED:
		return "", invalidArgument("role is required")
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN:
		return "admin", nil
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER:
		return "member", nil
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER:
		return "viewer", nil
	case workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER:
		return "", invalidArgument("role must be admin, member or viewer")
	default:
		return "", invalidArgument("role must be admin, member or viewer")
	}
}

func nullableStringPatch(value *workspacev1.NullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func toProtoWorkspace(record *store.WorkspaceRecord) (*workspacev1.Workspace, error) {
	if record == nil {
		return nil, fmt.Errorf("nil workspace record")
	}
	settings, err := toProtoStruct(record.Settings)
	if err != nil {
		return nil, err
	}
	frozenAt, err := toProtoOptionalTimestamp(record.FrozenAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(record.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(record.UpdatedAt)
	if err != nil {
		return nil, err
	}
	workspace := &workspacev1.Workspace{
		Id:             record.ID,
		Slug:           record.Slug,
		Name:           record.Name,
		PrimaryOwnerId: record.PrimaryOwnerID,
		Settings:       settings,
		Frozen:         record.Frozen,
		FrozenAt:       frozenAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}
	if record.Description != nil {
		value := *record.Description
		workspace.Description = &value
	}
	if record.Avatar != nil {
		value := *record.Avatar
		workspace.Avatar = &value
	}
	if record.FrozenReason != nil {
		value := *record.FrozenReason
		workspace.FrozenReason = &value
	}
	return workspace, nil
}

func toProtoWorkspaceMembership(item store.UserWorkspace) (*workspacev1.WorkspaceMembership, error) {
	workspace, err := toProtoWorkspace(&item.WorkspaceRecord)
	if err != nil {
		return nil, err
	}
	role, err := roleRecordToProto(item.Role)
	if err != nil {
		return nil, err
	}
	return &workspacev1.WorkspaceMembership{Workspace: workspace, Role: role}, nil
}

func toProtoWorkspaceMember(record *store.WorkspaceMemberRecord) (*workspacev1.WorkspaceMember, error) {
	if record == nil {
		return nil, fmt.Errorf("nil workspace member record")
	}
	role, err := roleRecordToProto(record.Role)
	if err != nil {
		return nil, err
	}
	config, err := toProtoStruct(record.Config)
	if err != nil {
		return nil, err
	}
	joinedAt, err := toProtoTimestamp(record.JoinedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(record.UpdatedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(record.DeletedAt)
	if err != nil {
		return nil, err
	}
	member := &workspacev1.WorkspaceMember{
		WorkspaceId: record.WorkspaceID,
		UserId:      record.UserID,
		Role:        role,
		Config:      config,
		JoinedAt:    joinedAt,
		UpdatedAt:   updatedAt,
		DeletedAt:   deletedAt,
	}
	if record.Title != nil {
		value := *record.Title
		member.Title = &value
	}
	if record.Responsibilities != nil {
		value := *record.Responsibilities
		member.Responsibilities = &value
	}
	return member, nil
}
