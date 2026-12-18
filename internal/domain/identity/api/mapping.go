package api

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func mapResourceType(value identityv1.PermissionResourceType) (identity.ResourceType, error) {
	switch value {
	case identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT:
		return identity.ResourceAgent, nil
	case identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT_GROUP:
		return identity.ResourceAgentGroup, nil
	case identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT:
		return identity.ResourceDocument, nil
	case identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_KNOWLEDGE_BASE:
		return identity.ResourceKnowledgeBase, nil
	case identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_UNSPECIFIED:
		return "", invalidArgument("resourceType is required")
	default:
		return "", invalidArgument("unsupported resource type")
	}
}

func mapAccessLevel(value identityv1.ResourceAccessLevel) (identity.AccessLevel, error) {
	switch value {
	case identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW:
		return identity.AccessView, nil
	case identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE:
		return identity.AccessUse, nil
	case identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT:
		return identity.AccessEdit, nil
	case identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_UNSPECIFIED:
		return "", invalidArgument("accessLevel is required")
	default:
		return "", invalidArgument("invalid access level")
	}
}

func mapLegacyRole(value identityv1.LegacyRole) (string, error) {
	switch value {
	case identityv1.LegacyRole_LEGACY_ROLE_EDITOR:
		return "editor", nil
	case identityv1.LegacyRole_LEGACY_ROLE_VIEWER:
		return "viewer", nil
	case identityv1.LegacyRole_LEGACY_ROLE_UNSPECIFIED:
		return "", invalidArgument("role must be one of editor or viewer")
	default:
		return "", invalidArgument("role must be one of editor or viewer")
	}
}

func mapVisibility(value string) (identityv1.ResourceVisibility, error) {
	switch value {
	case string(identity.VisibilityPrivate):
		return identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PRIVATE, nil
	case string(identity.VisibilityPublic):
		return identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PUBLIC, nil
	default:
		return identityv1.ResourceVisibility_RESOURCE_VISIBILITY_UNSPECIFIED, internalError()
	}
}

func toProtoAccessLevel(value identity.AccessLevel) (identityv1.ResourceAccessLevel, error) {
	switch value {
	case identity.AccessView:
		return identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW, nil
	case identity.AccessUse:
		return identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE, nil
	case identity.AccessEdit:
		return identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT, nil
	default:
		return identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_UNSPECIFIED, internalError()
	}
}

func toProtoGeneralAccess(general app.GeneralAccess) (identityv1.ResourceAccessLevel, identityv1.ResourceVisibility, error) {
	accessLevel, err := toProtoAccessLevel(general.AccessLevel)
	if err != nil {
		return identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_UNSPECIFIED,
			identityv1.ResourceVisibility_RESOURCE_VISIBILITY_UNSPECIFIED, err
	}
	visibility, err := mapVisibility(general.Visibility)
	if err != nil {
		return identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_UNSPECIFIED,
			identityv1.ResourceVisibility_RESOURCE_VISIBILITY_UNSPECIFIED, err
	}
	return accessLevel, visibility, nil
}

func toProtoCollaborators(items []app.Collaborator) ([]*identityv1.Collaborator, error) {
	out := make([]*identityv1.Collaborator, 0, len(items))
	for _, item := range items {
		collaborator, err := toProtoCollaborator(item)
		if err != nil {
			return nil, err
		}
		out = append(out, collaborator)
	}
	return out, nil
}

func toProtoCollaborator(item app.Collaborator) (*identityv1.Collaborator, error) {
	accessLevel, err := toProtoAccessLevel(item.AccessLevel)
	if err != nil {
		return nil, err
	}
	createdAt := timestamppb.New(item.CreatedAt)
	if err := createdAt.CheckValid(); err != nil {
		return nil, internalError()
	}
	return &identityv1.Collaborator{
		AccessLevel: accessLevel,
		CreatedAt:   createdAt,
		User:        toProtoUserProfile(item.User),
		UserId:      item.UserID,
	}, nil
}

func toProtoUserProfile(profile *app.UserProfile) *identityv1.UserProfile {
	if profile == nil {
		return nil
	}
	return &identityv1.UserProfile{
		Avatar:   copyStringPointer(profile.Avatar),
		Email:    copyStringPointer(profile.Email),
		FullName: copyStringPointer(profile.FullName),
		Id:       profile.ID,
		Username: copyStringPointer(profile.Username),
	}
}

func copyStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
