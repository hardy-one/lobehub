package api

import (
	"fmt"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func toProtoWorkspaceUserSettings(record *store.WorkspaceUserSettingsRecord) (*workspacev1.WorkspaceUserSettings, error) {
	if record == nil {
		return nil, fmt.Errorf("nil workspace user settings record")
	}
	preference, err := toProtoStruct(record.Preference)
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
	return &workspacev1.WorkspaceUserSettings{
		Id:          record.ID,
		WorkspaceId: record.WorkspaceID,
		UserId:      record.UserID,
		Preference:  preference,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}
