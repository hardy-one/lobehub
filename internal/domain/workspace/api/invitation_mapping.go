package api

import (
	"fmt"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func invitationStatusRecordToProto(status string) (workspacev1.WorkspaceInvitationStatus, error) {
	switch status {
	case store.InvitationStatusPending:
		return workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING, nil
	case store.InvitationStatusAccepted:
		return workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_ACCEPTED, nil
	case store.InvitationStatusExpired:
		return workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_EXPIRED, nil
	case store.InvitationStatusRevoked:
		return workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_REVOKED, nil
	default:
		return workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_UNSPECIFIED,
			fmt.Errorf("unsupported workspace invitation status %q", status)
	}
}

func invitationTransitionStatusFromProto(status workspacev1.WorkspaceInvitationStatus) (string, error) {
	switch status {
	case workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_ACCEPTED:
		return store.InvitationStatusAccepted, nil
	case workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_EXPIRED:
		return store.InvitationStatusExpired, nil
	case workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_REVOKED:
		return store.InvitationStatusRevoked, nil
	default:
		return "", invalidArgument("status must be accepted, expired or revoked")
	}
}

func toProtoWorkspaceInvitation(record *store.WorkspaceInvitationRecord) (*workspacev1.WorkspaceInvitation, error) {
	if record == nil {
		return nil, fmt.Errorf("nil workspace invitation record")
	}
	role, err := roleRecordToProto(record.Role)
	if err != nil {
		return nil, err
	}
	status, err := invitationStatusRecordToProto(record.Status)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoOptionalTimestamp(record.ExpiresAt)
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
	invitation := &workspacev1.WorkspaceInvitation{
		Id:          record.ID,
		WorkspaceId: record.WorkspaceID,
		InviterId:   record.InviterID,
		Role:        role,
		Token:       record.Token,
		Status:      status,
		Reusable:    record.Reusable,
		ExpiresAt:   expiresAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}
	if record.Email != nil {
		value := *record.Email
		invitation.Email = &value
	}
	return invitation, nil
}

func toProtoWorkspaceInvitations(records []store.WorkspaceInvitationRecord) ([]*workspacev1.WorkspaceInvitation, error) {
	items := make([]*workspacev1.WorkspaceInvitation, 0, len(records))
	for i := range records {
		item, err := toProtoWorkspaceInvitation(&records[i])
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}
