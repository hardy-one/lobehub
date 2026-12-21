package api

import (
	"fmt"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func projectStatusToProto(status string) (workspacev1.ProjectStatus, error) {
	switch status {
	case "backlog":
		return workspacev1.ProjectStatus_PROJECT_STATUS_BACKLOG, nil
	case "active":
		return workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE, nil
	case "paused":
		return workspacev1.ProjectStatus_PROJECT_STATUS_PAUSED, nil
	case "reviewing":
		return workspacev1.ProjectStatus_PROJECT_STATUS_REVIEWING, nil
	case "completed":
		return workspacev1.ProjectStatus_PROJECT_STATUS_COMPLETED, nil
	case "canceled":
		return workspacev1.ProjectStatus_PROJECT_STATUS_CANCELED, nil
	case "archived":
		return workspacev1.ProjectStatus_PROJECT_STATUS_ARCHIVED, nil
	default:
		return workspacev1.ProjectStatus_PROJECT_STATUS_UNSPECIFIED,
			fmt.Errorf("unsupported project status %q", status)
	}
}

func projectStatusFromProtoForUpdate(status workspacev1.ProjectStatus) (string, error) {
	switch status {
	case workspacev1.ProjectStatus_PROJECT_STATUS_BACKLOG:
		return "backlog", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE:
		return "active", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_PAUSED:
		return "paused", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_CANCELED:
		return "canceled", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_ARCHIVED:
		return "archived", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_REVIEWING,
		workspacev1.ProjectStatus_PROJECT_STATUS_COMPLETED:
		return "", invalidArgument("status must be backlog, active, paused, canceled or archived")
	default:
		return "", invalidArgument("status must be backlog, active, paused, canceled or archived")
	}
}

func projectStatusFromProto(status workspacev1.ProjectStatus) (string, error) {
	switch status {
	case workspacev1.ProjectStatus_PROJECT_STATUS_BACKLOG:
		return "backlog", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE:
		return "active", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_PAUSED:
		return "paused", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_REVIEWING:
		return "reviewing", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_COMPLETED:
		return "completed", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_CANCELED:
		return "canceled", nil
	case workspacev1.ProjectStatus_PROJECT_STATUS_ARCHIVED:
		return "archived", nil
	default:
		return "", invalidArgument("statuses must be known project statuses")
	}
}

func projectVisibilityToProto(visibility string) (workspacev1.ProjectVisibility, error) {
	switch visibility {
	case "private":
		return workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE, nil
	case "public":
		return workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PUBLIC, nil
	default:
		return workspacev1.ProjectVisibility_PROJECT_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported project visibility %q", visibility)
	}
}

func projectVisibilityFromProto(visibility workspacev1.ProjectVisibility, allowUnspecified bool) (string, error) {
	switch visibility {
	case workspacev1.ProjectVisibility_PROJECT_VISIBILITY_UNSPECIFIED:
		if allowUnspecified {
			return "", nil
		}
		return "", invalidArgument("visibility is required")
	case workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE:
		return "private", nil
	case workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func projectMemberRoleToProto(role string) (workspacev1.ProjectMemberRole, error) {
	switch role {
	case "viewer":
		return workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_VIEWER, nil
	case "member":
		return workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_MEMBER, nil
	case "admin":
		return workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_ADMIN, nil
	default:
		return workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_UNSPECIFIED,
			fmt.Errorf("unsupported project member role %q", role)
	}
}

func projectMemberRoleFromProto(role workspacev1.ProjectMemberRole, allowUnspecified bool) (string, error) {
	switch role {
	case workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_UNSPECIFIED:
		if allowUnspecified {
			return "", nil
		}
		return "", invalidArgument("role is required")
	case workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_VIEWER:
		return "viewer", nil
	case workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_MEMBER:
		return "member", nil
	case workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_ADMIN:
		return "admin", nil
	default:
		return "", invalidArgument("role must be admin, member or viewer")
	}
}

func workingDirectoryPermissionToProto(permission string) (workspacev1.ProjectWorkingDirectoryPermission, error) {
	switch permission {
	case "readOnly":
		return workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_ONLY, nil
	case "readWrite":
		return workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_WRITE, nil
	default:
		return workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_UNSPECIFIED,
			fmt.Errorf("unsupported working directory permission %q", permission)
	}
}

func workingDirectoryPermissionFromProto(
	permission workspacev1.ProjectWorkingDirectoryPermission,
	allowUnspecified bool,
) (string, error) {
	switch permission {
	case workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_UNSPECIFIED:
		if allowUnspecified {
			return "", nil
		}
		return "", invalidArgument("permission must be readOnly or readWrite")
	case workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_ONLY:
		return "readOnly", nil
	case workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_WRITE:
		return "readWrite", nil
	default:
		return "", invalidArgument("permission must be readOnly or readWrite")
	}
}

func toProtoProject(record *store.ProjectRecord) (*workspacev1.Project, error) {
	if record == nil {
		return nil, fmt.Errorf("nil project record")
	}
	status, err := projectStatusToProto(record.Status)
	if err != nil {
		return nil, err
	}
	visibility, err := projectVisibilityToProto(record.Visibility)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(record.AccessedAt)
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
	startedAt, err := toProtoOptionalTimestamp(record.StartedAt)
	if err != nil {
		return nil, err
	}
	completedAt, err := toProtoOptionalTimestamp(record.CompletedAt)
	if err != nil {
		return nil, err
	}
	archivedAt, err := toProtoOptionalTimestamp(record.ArchivedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(record.DeletedAt)
	if err != nil {
		return nil, err
	}
	project := &workspacev1.Project{
		Id:                 record.ID,
		Slug:               optionalString(record.Slug),
		Name:               record.Name,
		Description:        optionalString(record.Description),
		Avatar:             optionalString(record.Avatar),
		Identifier:         optionalString(record.Identifier),
		Status:             status,
		SortOrder:          record.SortOrder,
		UserId:             record.UserID,
		WorkspaceId:        optionalString(record.WorkspaceID),
		Visibility:         visibility,
		CoordinatorAgentId: optionalString(record.CoordinatorAgentID),
		CompletedReviewId:  optionalString(record.CompletedReviewID),
		StartedAt:          startedAt,
		CompletedAt:        completedAt,
		ArchivedAt:         archivedAt,
		AccessedAt:         accessedAt,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
		DeletedAt:          deletedAt,
		IsDeleted:          record.IsDeleted,
	}
	return project, nil
}

func toProtoProjectMember(record *store.ProjectMemberRecord) (*workspacev1.ProjectMember, error) {
	if record == nil {
		return nil, fmt.Errorf("nil project member record")
	}
	role, err := projectMemberRoleToProto(record.Role)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(record.AccessedAt)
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
	return &workspacev1.ProjectMember{
		Id:            record.ID,
		ProjectId:     record.ProjectID,
		WorkspaceId:   record.WorkspaceID,
		UserId:        record.UserID,
		AddedByUserId: optionalString(record.AddedByUserID),
		Role:          role,
		AccessedAt:    accessedAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}

func toProtoProjectWorkingDirectory(
	record *store.ProjectWorkingDirectoryRecord,
) (*workspacev1.ProjectWorkingDirectory, error) {
	if record == nil {
		return nil, fmt.Errorf("nil project working directory record")
	}
	permission, err := workingDirectoryPermissionToProto(record.Permission)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(record.AccessedAt)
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
	return &workspacev1.ProjectWorkingDirectory{
		Id:            record.ID,
		ProjectId:     record.ProjectID,
		DeviceId:      optionalString(record.DeviceID),
		WorkspaceId:   optionalString(record.WorkspaceID),
		AddedByUserId: optionalString(record.AddedByUserID),
		Path:          record.Path,
		Name:          record.Name,
		Permission:    permission,
		IsPrimary:     record.IsPrimary,
		SortOrder:     record.SortOrder,
		AccessedAt:    accessedAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}

func toProtoProjectEnvironment(
	record *store.ProjectEnvironmentRecord,
) (*workspacev1.ProjectEnvironment, error) {
	if record == nil {
		return nil, fmt.Errorf("nil project environment record")
	}
	accessedAt, err := toProtoTimestamp(record.AccessedAt)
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
	return &workspacev1.ProjectEnvironment{
		Id:                record.ID,
		ProjectId:         record.ProjectID,
		EnvironmentId:     record.EnvironmentID,
		WorkspaceId:       optionalString(record.WorkspaceID),
		AddedByUserId:     optionalString(record.AddedByUserID),
		DefaultInstanceId: optionalString(record.DefaultInstanceID),
		Enabled:           record.Enabled,
		IsDefault:         record.IsDefault,
		SortOrder:         record.SortOrder,
		AccessedAt:        accessedAt,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}, nil
}

func optionalString(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
