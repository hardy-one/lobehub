package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func toProtoAuditLog(record *store.AuditLogRecord) (*workspacev1.WorkspaceAuditLog, error) {
	if record == nil {
		return nil, fmt.Errorf("nil workspace audit log record")
	}
	createdAt, err := toProtoTimestamp(record.CreatedAt)
	if err != nil {
		return nil, err
	}
	metadata := &structpb.Struct{}
	if len(record.Metadata) > 0 {
		metadata, err = structpb.NewStruct(record.Metadata)
		if err != nil {
			return nil, fmt.Errorf("encode audit metadata: %w", err)
		}
	}
	return &workspacev1.WorkspaceAuditLog{
		Id:           record.ID,
		WorkspaceId:  record.WorkspaceID,
		UserId:       optionalString(record.UserID),
		Action:       record.Action,
		ResourceType: optionalString(record.ResourceType),
		ResourceId:   optionalString(record.ResourceID),
		Metadata:     metadata,
		IpAddress:    optionalString(record.IPAddress),
		CreatedAt:    createdAt,
	}, nil
}
