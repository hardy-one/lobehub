package api

import (
	"fmt"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func favoriteActorFromKernel(actor *kernel.ActorContext) app.FavoriteActor {
	if actor == nil {
		return app.FavoriteActor{}
	}
	return app.FavoriteActor{
		UserID:        actor.UserID(),
		WorkspaceID:   actor.WorkspaceID(),
		PrincipalType: actor.PrincipalType(),
	}
}

func transferActorFromKernel(actor *kernel.ActorContext) app.TransferActor {
	if actor == nil {
		return app.TransferActor{}
	}
	return app.TransferActor{
		UserID:        actor.UserID(),
		WorkspaceID:   actor.WorkspaceID(),
		PrincipalType: actor.PrincipalType(),
	}
}

func favoriteTypeFromProto(value identityv1.FavoriteType) (string, error) {
	switch value {
	case identityv1.FavoriteType_FAVORITE_TYPE_AGENT:
		return "agent", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_DASHBOARD:
		return "dashboard", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_GOAL:
		return "goal", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_GROUP:
		return "group", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_LIBRARY:
		return "library", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_PAGE:
		return "page", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_PROJECT:
		return "project", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_ROUTE:
		return "route", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_TASK:
		return "task", nil
	case identityv1.FavoriteType_FAVORITE_TYPE_TOPIC:
		return "topic", nil
	default:
		return "", invalidArgument("invalid favorite type")
	}
}

func favoriteTypePtrFromProto(value *identityv1.FavoriteType) (*string, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := favoriteTypeFromProto(*value)
	if err != nil {
		return nil, err
	}
	return &mapped, nil
}

func favoriteTypeToProto(value string) (identityv1.FavoriteType, error) {
	switch value {
	case "agent":
		return identityv1.FavoriteType_FAVORITE_TYPE_AGENT, nil
	case "dashboard":
		return identityv1.FavoriteType_FAVORITE_TYPE_DASHBOARD, nil
	case "goal":
		return identityv1.FavoriteType_FAVORITE_TYPE_GOAL, nil
	case "group":
		return identityv1.FavoriteType_FAVORITE_TYPE_GROUP, nil
	case "library":
		return identityv1.FavoriteType_FAVORITE_TYPE_LIBRARY, nil
	case "page":
		return identityv1.FavoriteType_FAVORITE_TYPE_PAGE, nil
	case "project":
		return identityv1.FavoriteType_FAVORITE_TYPE_PROJECT, nil
	case "route":
		return identityv1.FavoriteType_FAVORITE_TYPE_ROUTE, nil
	case "task":
		return identityv1.FavoriteType_FAVORITE_TYPE_TASK, nil
	case "topic":
		return identityv1.FavoriteType_FAVORITE_TYPE_TOPIC, nil
	default:
		return identityv1.FavoriteType_FAVORITE_TYPE_UNSPECIFIED, fmt.Errorf("unknown favorite type %q", value)
	}
}

func transferResourceTypeFromProto(value identityv1.TransferResourceType) (string, error) {
	switch value {
	case identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT:
		return "agent", nil
	case identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT_GROUP:
		return "agentGroup", nil
	case identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_DOCUMENT:
		return "document", nil
	case identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_FILE:
		return "file", nil
	case identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_KNOWLEDGE_BASE:
		return "knowledgeBase", nil
	default:
		return "", invalidArgument("invalid resource type")
	}
}

func transferResourceTypePtrFromProto(value *identityv1.TransferResourceType) (*string, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := transferResourceTypeFromProto(*value)
	if err != nil {
		return nil, err
	}
	return &mapped, nil
}

func transferResourceTypeToProto(value string) (identityv1.TransferResourceType, error) {
	switch value {
	case "agent":
		return identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT, nil
	case "agentGroup":
		return identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT_GROUP, nil
	case "document":
		return identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_DOCUMENT, nil
	case "file":
		return identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_FILE, nil
	case "knowledgeBase":
		return identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_KNOWLEDGE_BASE, nil
	default:
		return identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_UNSPECIFIED, fmt.Errorf("unknown transfer resource type %q", value)
	}
}

func transferStatusFromProto(value identityv1.TransferRequestStatus) (string, error) {
	switch value {
	case identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_PENDING:
		return "pending", nil
	case identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_ACCEPTED:
		return "accepted", nil
	case identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_DECLINED:
		return "declined", nil
	case identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_CANCELLED:
		return "cancelled", nil
	case identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_EXPIRED:
		return "expired", nil
	default:
		return "", invalidArgument("invalid status")
	}
}

func transferStatusPtrFromProto(value *identityv1.TransferRequestStatus) (*string, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := transferStatusFromProto(*value)
	if err != nil {
		return nil, err
	}
	return &mapped, nil
}

func transferStatusToProto(value string) (identityv1.TransferRequestStatus, error) {
	switch value {
	case "pending":
		return identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_PENDING, nil
	case "accepted":
		return identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_ACCEPTED, nil
	case "declined":
		return identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_DECLINED, nil
	case "cancelled":
		return identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_CANCELLED, nil
	case "expired":
		return identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_EXPIRED, nil
	default:
		return identityv1.TransferRequestStatus_TRANSFER_REQUEST_STATUS_UNSPECIFIED, fmt.Errorf("unknown transfer status %q", value)
	}
}

func toProtoFavorite(rec store.FavoriteRecord) (*identityv1.Favorite, error) {
	favoriteType, err := favoriteTypeToProto(rec.Type)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &identityv1.Favorite{
		Id:          rec.ID,
		UserId:      rec.UserID,
		WorkspaceId: copyStringPointer(rec.WorkspaceID),
		Type:        favoriteType,
		TargetId:    rec.TargetID,
		Path:        rec.Path,
		Title:       rec.Title,
		Icon:        copyStringPointer(rec.Icon),
		SortOrder:   rec.SortOrder,
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func toProtoTransferRequest(rec store.TransferRequestRecord) (*identityv1.ResourceTransferRequest, error) {
	resourceType, err := transferResourceTypeToProto(rec.ResourceType)
	if err != nil {
		return nil, err
	}
	status, err := transferStatusToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	options, err := toProtoStruct(rec.Options)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	resolvedAt, err := toProtoOptionalTimestamp(rec.ResolvedAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &identityv1.ResourceTransferRequest{
		Id:              rec.ID,
		ResourceType:    resourceType,
		ResourceId:      rec.ResourceID,
		WorkspaceId:     rec.WorkspaceID,
		InitiatorId:     copyStringPointer(rec.InitiatorID),
		RecipientId:     copyStringPointer(rec.RecipientID),
		PreviousOwnerId: copyStringPointer(rec.PreviousOwnerID),
		Status:          status,
		Options:         options,
		ExpiresAt:       expiresAt,
		ResolvedAt:      resolvedAt,
		AccessedAt:      accessedAt,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}
