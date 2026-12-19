package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// mapDocumentVisibilityFromStore converts the stored documents.visibility
// string into the proto enum.
func mapDocumentVisibilityFromStore(value string) (knowledgev1.DocumentVisibility, error) {
	switch value {
	case "private":
		return knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE, nil
	case "public":
		return knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC, nil
	case "":
		return knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_UNSPECIFIED, nil
	default:
		return knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("knowledge/api: unknown document visibility %q", value)
	}
}

// mapHistorySaveSourceFromStore converts the stored save_source string into
// the proto enum.
func mapHistorySaveSourceFromStore(value store.DocumentHistorySaveSource) (knowledgev1.DocumentHistorySaveSource, error) {
	switch value {
	case store.DocumentHistorySaveSourceAutosave:
		return knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE, nil
	case store.DocumentHistorySaveSourceManual:
		return knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL, nil
	case store.DocumentHistorySaveSourceRestore:
		return knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE, nil
	case store.DocumentHistorySaveSourceSystem:
		return knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM, nil
	case store.DocumentHistorySaveSourceLLMCall:
		return knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_LLM_CALL, nil
	default:
		return knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_UNSPECIFIED,
			fmt.Errorf("knowledge/api: unknown document history save source %q", value)
	}
}

func optionalStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

// mapJSONStruct converts a decoded JSON object to a Struct while preserving
// presence: nil/unset stays nil, an empty non-nil object stays an empty Struct.
func mapJSONStruct(label string, value any) (*structpb.Struct, error) {
	if value == nil {
		return nil, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("knowledge/api: %s is not a JSON object (%T)", label, value)
	}
	message, err := structpb.NewStruct(object)
	if err != nil {
		return nil, fmt.Errorf("knowledge/api: map %s: %w", label, err)
	}
	return message, nil
}

// mapJSONList converts a decoded JSON array to a ListValue.
func mapJSONList(label string, value any) (*structpb.ListValue, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("knowledge/api: %s is not a JSON array (%T)", label, value)
	}
	message, err := structpb.NewList(items)
	if err != nil {
		return nil, fmt.Errorf("knowledge/api: map %s: %w", label, err)
	}
	return message, nil
}

// mapDocumentRecord maps a full DocumentRecord to the Document message.
func mapDocumentRecord(rec store.DocumentRecord) (*knowledgev1.Document, error) {
	visibility, err := mapDocumentVisibilityFromStore(rec.Visibility)
	if err != nil {
		return nil, err
	}
	metadata, err := mapJSONStruct("metadata", rec.Metadata)
	if err != nil {
		return nil, err
	}
	editorData, err := mapJSONStruct("editor_data", rec.EditorData)
	if err != nil {
		return nil, err
	}
	pages, err := mapJSONList("pages", rec.Pages)
	if err != nil {
		return nil, err
	}

	message := &knowledgev1.Document{
		Id:               rec.ID,
		KnowledgeBaseId:  optionalText(rec.KnowledgeBaseID),
		ParentId:         optionalText(rec.ParentID),
		FileId:           optionalText(rec.FileID),
		FileType:         rec.FileType,
		UserId:           rec.UserID,
		WorkspaceId:      optionalText(rec.WorkspaceID),
		Visibility:       visibility,
		Title:            optionalText(rec.Title),
		Description:      optionalText(rec.Description),
		Content:          optionalStringPtr(rec.Content),
		Filename:         optionalText(rec.Filename),
		Source:           rec.Source,
		SourceType:       rec.SourceType,
		ClientId:         optionalText(rec.ClientID),
		Slug:             optionalText(rec.Slug),
		CreatedByAgentId: optionalText(rec.CreatedByAgentID),
		Metadata:         metadata,
		EditorData:       editorData,
		Pages:            pages,
		TotalCharCount:   int32(rec.TotalCharCount),
		TotalLineCount:   int32(rec.TotalLineCount),
		AccessedAt:       timestamppb.New(rec.AccessedAt),
		CreatedAt:        timestamppb.New(rec.CreatedAt),
		UpdatedAt:        timestamppb.New(rec.UpdatedAt),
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

// mapHistoryItem maps a DocumentHistoryItem snapshot to the proto message.
func mapHistoryItem(item *store.DocumentHistoryItem) (*knowledgev1.DocumentHistoryItem, error) {
	if item == nil {
		return nil, fmt.Errorf("knowledge/api: nil document history item")
	}
	saveSource, err := mapHistorySaveSourceFromStore(item.SaveSource)
	if err != nil {
		return nil, err
	}
	editorData, err := mapJSONStruct("editor_data", item.EditorData)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.DocumentHistoryItem{
		EditorData: editorData,
		Id:         item.ID,
		IsCurrent:  item.IsCurrent,
		SaveSource: saveSource,
		SavedAt:    timestamppb.New(item.SavedAt),
	}, nil
}

// mapHistoryListItems maps history list entries (metadata only, no editor
// data) to the proto messages.
func mapHistoryListItems(items []store.DocumentHistoryListItem) ([]*knowledgev1.DocumentHistoryListItem, error) {
	messages := make([]*knowledgev1.DocumentHistoryListItem, 0, len(items))
	for i := range items {
		item := items[i]
		saveSource, err := mapHistorySaveSourceFromStore(item.SaveSource)
		if err != nil {
			return nil, err
		}
		var editorIDs []string
		if item.EditorIDs != nil {
			editorIDs = append([]string{}, item.EditorIDs...)
		}
		var agentID *string
		if item.AgentID != nil {
			value := *item.AgentID
			agentID = &value
		}
		messages = append(messages, &knowledgev1.DocumentHistoryListItem{
			Id:         item.ID,
			IsCurrent:  item.IsCurrent,
			SaveSource: saveSource,
			SavedAt:    timestamppb.New(item.SavedAt),
			UserId:     item.UserID,
			AgentId:    agentID,
			EditorIds:  editorIDs,
		})
	}
	return messages, nil
}
