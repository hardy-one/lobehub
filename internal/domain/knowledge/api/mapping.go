package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// mapVisibilityToStore converts the proto visibility enum to the baseline
// schema string. UNSPECIFIED and unknown values are rejected as invalid input.
func mapVisibilityToStore(value knowledgev1.KnowledgeBaseVisibility) (string, error) {
	switch value {
	case knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE:
		return "private", nil
	case knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

// mapVisibilityFromStore converts a stored knowledge base visibility string.
func mapVisibilityFromStore(value string) (knowledgev1.KnowledgeBaseVisibility, error) {
	switch value {
	case "private":
		return knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE, nil
	case "public":
		return knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC, nil
	case "":
		return knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_UNSPECIFIED, nil
	default:
		return knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("knowledge/api: unknown visibility %q", value)
	}
}

// optionalText maps the store's ""-for-NULL string projection to proto3
// optional presence: non-empty values are present, empty values are unset.
func optionalText(value string) *string {
	if value == "" {
		return nil
	}
	copy := value
	return &copy
}

func mapKnowledgeBaseRecord(rec store.KnowledgeBaseRecord) (*knowledgev1.KnowledgeBase, error) {
	visibility, err := mapVisibilityFromStore(rec.Visibility)
	if err != nil {
		return nil, err
	}

	var settings *structpb.Struct
	if rec.Settings != nil {
		settings, err = structpb.NewStruct(rec.Settings)
		if err != nil {
			return nil, err
		}
	}

	message := &knowledgev1.KnowledgeBase{
		Id:          rec.ID,
		Name:        rec.Name,
		Description: optionalText(rec.Description),
		Avatar:      optionalText(rec.Avatar),
		Type:        optionalText(rec.Type),
		UserId:      rec.UserID,
		ClientId:    optionalText(rec.ClientID),
		IsPublic:    rec.IsPublic,
		Settings:    settings,
		WorkspaceId: optionalText(rec.WorkspaceID),
		Visibility:  visibility,
		AccessedAt:  timestamppb.New(rec.AccessedAt),
		CreatedAt:   timestamppb.New(rec.CreatedAt),
		UpdatedAt:   timestamppb.New(rec.UpdatedAt),
	}
	if rec.SoftDeleted {
		deleted := true
		message.IsDeleted = &deleted
	}
	if rec.DeletedAt != nil {
		message.DeletedAt = timestamppb.New(*rec.DeletedAt)
	}
	return message, nil
}

func mapKnowledgeBaseRecords(records []store.KnowledgeBaseRecord) ([]*knowledgev1.KnowledgeBase, error) {
	messages := make([]*knowledgev1.KnowledgeBase, 0, len(records))
	for i := range records {
		message, err := mapKnowledgeBaseRecord(records[i])
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, nil
}

func mapKnowledgeBaseFileRecords(records []store.KnowledgeBaseFileRecord) []*knowledgev1.KnowledgeBaseFile {
	messages := make([]*knowledgev1.KnowledgeBaseFile, 0, len(records))
	for i := range records {
		rec := records[i]
		messages = append(messages, &knowledgev1.KnowledgeBaseFile{
			KnowledgeBaseId: rec.KnowledgeBaseID,
			FileId:          rec.FileID,
			UserId:          rec.UserID,
			WorkspaceId:     optionalText(rec.WorkspaceID),
			CreatedAt:       timestamppb.New(rec.CreatedAt),
		})
	}
	return messages
}

// mergeKnowledgeBaseCover mirrors mergeKnowledgeBaseCover in the baseline
// knowledgeBase router: copy the stored settings, drop the previous cover key
// and write the new cover only when it is non-empty.
func mergeKnowledgeBaseCover(settings map[string]any, cover string) map[string]any {
	merged := make(map[string]any, len(settings)+1)
	for key, value := range settings {
		if key != "cover" {
			merged[key] = value
		}
	}
	if cover != "" {
		merged["cover"] = cover
	}
	return merged
}
