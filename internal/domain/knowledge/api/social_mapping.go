package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func socialStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func mapJSONValue(label string, value any) (*structpb.Value, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := structpb.NewValue(value)
	if err != nil {
		return nil, fmt.Errorf("knowledge/api: map %s: %w", label, err)
	}
	return mapped, nil
}

func mapDocumentCommentDeleteMode(mode string) (knowledgev1.DocumentCommentDeleteMode, error) {
	switch mode {
	case "hard":
		return knowledgev1.DocumentCommentDeleteMode_DOCUMENT_COMMENT_DELETE_MODE_HARD, nil
	case "soft":
		return knowledgev1.DocumentCommentDeleteMode_DOCUMENT_COMMENT_DELETE_MODE_SOFT, nil
	default:
		return knowledgev1.DocumentCommentDeleteMode_DOCUMENT_COMMENT_DELETE_MODE_UNSPECIFIED,
			fmt.Errorf("unsupported document comment delete mode %q", mode)
	}
}

func mapDocumentShareVisibilityToStore(value knowledgev1.DocumentShareVisibility) (string, error) {
	switch value {
	case knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_PRIVATE:
		return "private", nil
	case knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_LINK:
		return "link", nil
	default:
		return "", invalidArgument("visibility must be private or link")
	}
}

func mapDocumentShareVisibilityFromStore(value string) (knowledgev1.DocumentShareVisibility, error) {
	switch value {
	case "private":
		return knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_PRIVATE, nil
	case "link":
		return knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_LINK, nil
	default:
		return knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported document share visibility %q", value)
	}
}

func mapDocumentSharePermissionToStore(value knowledgev1.DocumentSharePermission) (string, error) {
	switch value {
	case knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_READ:
		return "read", nil
	case knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_COMMENT:
		return "comment", nil
	case knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_EDIT:
		return "edit", nil
	default:
		return "", invalidArgument("permission must be read, comment or edit")
	}
}

func mapDocumentSharePermissionFromStore(value string) (knowledgev1.DocumentSharePermission, error) {
	switch value {
	case "read":
		return knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_READ, nil
	case "comment":
		return knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_COMMENT, nil
	case "edit":
		return knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_EDIT, nil
	default:
		return knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_UNSPECIFIED,
			fmt.Errorf("unsupported document share permission %q", value)
	}
}

func mapFileShareVisibilityToStore(value knowledgev1.FileShareVisibility) (string, error) {
	switch value {
	case knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_PRIVATE:
		return "private", nil
	case knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_LINK:
		return "link", nil
	default:
		return "", invalidArgument("visibility must be private or link")
	}
}

func mapFileShareVisibilityFromStore(value string) (knowledgev1.FileShareVisibility, error) {
	switch value {
	case "private":
		return knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_PRIVATE, nil
	case "link":
		return knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_LINK, nil
	default:
		return knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported file share visibility %q", value)
	}
}

func mapDocumentCommentSelectionAnchorFromProto(
	anchor *knowledgev1.DocumentCommentSelectionAnchor,
) *store.DocumentCommentSelectionAnchor {
	if anchor == nil {
		return nil
	}
	return &store.DocumentCommentSelectionAnchor{
		Prefix: socialStringPtr(anchor.Prefix),
		Quote:  anchor.GetQuote(),
		Start:  int(anchor.GetStart()),
		End:    int(anchor.GetEnd()),
		Suffix: socialStringPtr(anchor.Suffix),
	}
}

func mapDocumentCommentSelectionAnchorToProto(
	anchor *store.DocumentCommentSelectionAnchor,
) *knowledgev1.DocumentCommentSelectionAnchor {
	if anchor == nil {
		return nil
	}
	return &knowledgev1.DocumentCommentSelectionAnchor{
		Quote:  anchor.Quote,
		Start:  int32(anchor.Start),
		End:    int32(anchor.End),
		Prefix: socialStringPtr(anchor.Prefix),
		Suffix: socialStringPtr(anchor.Suffix),
	}
}

func mapDocumentCommentRecord(rec *store.DocumentCommentRecord) (*knowledgev1.DocumentComment, error) {
	if rec == nil {
		return nil, fmt.Errorf("knowledge/api: nil document comment record")
	}
	editorData, err := mapJSONValue("editor_data", rec.EditorData)
	if err != nil {
		return nil, err
	}
	message := &knowledgev1.DocumentComment{
		Id:               rec.ID,
		DocumentId:       rec.DocumentID,
		ParentCommentId:  socialStringPtr(rec.ParentCommentID),
		ReplyToCommentId: socialStringPtr(rec.ReplyToCommentID),
		AuthorUserId:     socialStringPtr(rec.AuthorUserID),
		WorkspaceId:      rec.WorkspaceID,
		Content:          rec.Content,
		EditorData:       editorData,
		ClientId:         rec.ClientID,
		SelectionAnchor:  mapDocumentCommentSelectionAnchorToProto(rec.SelectionAnchor),
		CreatedAt:        timestamppb.New(rec.CreatedAt),
		UpdatedAt:        timestamppb.New(rec.UpdatedAt),
		MentionedUserIds: append([]string(nil), rec.MentionedUserIDs...),
	}
	if rec.DeletedAt != nil {
		message.DeletedAt = timestamppb.New(*rec.DeletedAt)
	}
	return message, nil
}

func mapDocumentCommentRecords(
	records []*store.DocumentCommentRecord,
) ([]*knowledgev1.DocumentComment, error) {
	items := make([]*knowledgev1.DocumentComment, 0, len(records))
	for _, rec := range records {
		message, err := mapDocumentCommentRecord(rec)
		if err != nil {
			return nil, err
		}
		items = append(items, message)
	}
	return items, nil
}

func mapDocumentLikeSummary(summary *store.DocumentLikeSummary) *knowledgev1.DocumentLikeSummary {
	if summary == nil {
		return nil
	}
	likers := make([]*knowledgev1.DocumentLiker, 0, len(summary.Likers))
	for _, liker := range summary.Likers {
		likers = append(likers, &knowledgev1.DocumentLiker{
			Id:       liker.ID,
			Username: socialStringPtr(liker.Username),
			FullName: socialStringPtr(liker.FullName),
			Avatar:   socialStringPtr(liker.Avatar),
		})
	}
	return &knowledgev1.DocumentLikeSummary{
		Total:  summary.Total,
		Liked:  summary.Liked,
		Likers: likers,
	}
}

func mapDocumentShareRecord(rec *store.DocumentShareRecord) (*knowledgev1.DocumentShare, error) {
	if rec == nil {
		return nil, fmt.Errorf("knowledge/api: nil document share record")
	}
	visibility, err := mapDocumentShareVisibilityFromStore(rec.Visibility)
	if err != nil {
		return nil, err
	}
	permission, err := mapDocumentSharePermissionFromStore(rec.Permission)
	if err != nil {
		return nil, err
	}
	message := &knowledgev1.DocumentShare{
		Id:            rec.ID,
		DocumentId:    rec.DocumentID,
		UserId:        rec.UserID,
		Visibility:    visibility,
		Permission:    permission,
		PageViewCount: rec.PageViewCount,
		AccessedAt:    timestamppb.New(rec.AccessedAt),
		CreatedAt:     timestamppb.New(rec.CreatedAt),
		UpdatedAt:     timestamppb.New(rec.UpdatedAt),
		WorkspaceId:   socialStringPtr(rec.WorkspaceID),
		Expired:       rec.Expired,
	}
	if rec.ExpiresAt != nil {
		message.ExpiresAt = timestamppb.New(*rec.ExpiresAt)
	}
	return message, nil
}

func mapSharedDocumentRecord(rec *store.DocumentShareAccessRecord) (*knowledgev1.SharedDocument, error) {
	if rec == nil {
		return nil, fmt.Errorf("knowledge/api: nil shared document record")
	}
	visibility, err := mapDocumentShareVisibilityFromStore(rec.Visibility)
	if err != nil {
		return nil, err
	}
	permission, err := mapDocumentSharePermissionFromStore(rec.Permission)
	if err != nil {
		return nil, err
	}
	editorData, err := mapJSONValue("editor_data", rec.EditorData)
	if err != nil {
		return nil, err
	}
	metadata, err := mapJSONStruct("metadata", rec.Metadata)
	if err != nil {
		return nil, err
	}
	pages, err := mapJSONValue("pages", rec.Pages)
	if err != nil {
		return nil, err
	}
	message := &knowledgev1.SharedDocument{
		DocumentId:  rec.DocumentID,
		Title:       socialStringPtr(rec.Title),
		Description: socialStringPtr(rec.Description),
		Content:     socialStringPtr(rec.Content),
		EditorData:  editorData,
		Metadata:    metadata,
		Pages:       pages,
		FileType:    rec.FileType,
		Permission:  permission,
		Visibility:  visibility,
		IsOwner:     rec.IsOwner,
		OwnerMeta: &knowledgev1.DocumentShareOwnerMeta{
			Avatar:      socialStringPtr(rec.OwnerAvatar),
			DisplayName: socialStringPtr(rec.OwnerDisplayName),
		},
		PageViewCount: rec.PageViewCount,
		UpdatedAt:     timestamppb.New(rec.UpdatedAt),
	}
	if rec.ExpiresAt != nil {
		message.ExpiresAt = timestamppb.New(*rec.ExpiresAt)
	}
	return message, nil
}

func mapFileShareRecord(rec *store.FileShareRecord) (*knowledgev1.FileShare, error) {
	if rec == nil {
		return nil, fmt.Errorf("knowledge/api: nil file share record")
	}
	visibility, err := mapFileShareVisibilityFromStore(rec.Visibility)
	if err != nil {
		return nil, err
	}
	var config *structpb.Struct
	if rec.Config != nil {
		config, err = structpb.NewStruct(rec.Config)
		if err != nil {
			return nil, err
		}
	}
	var metadata *structpb.Struct
	if rec.Metadata != nil {
		metadata, err = structpb.NewStruct(rec.Metadata)
		if err != nil {
			return nil, err
		}
	}
	message := &knowledgev1.FileShare{
		Id:            rec.ID,
		FileId:        rec.FileID,
		UserId:        rec.UserID,
		WorkspaceId:   socialStringPtr(rec.WorkspaceID),
		PageViewCount: rec.PageViewCount,
		Visibility:    visibility,
		Config:        config,
		Metadata:      metadata,
		AccessedAt:    timestamppb.New(rec.AccessedAt),
		CreatedAt:     timestamppb.New(rec.CreatedAt),
		UpdatedAt:     timestamppb.New(rec.UpdatedAt),
		Expired:       rec.Expired,
	}
	if rec.ExpiresAt != nil {
		message.ExpiresAt = timestamppb.New(*rec.ExpiresAt)
	}
	return message, nil
}

func mapSharedFileRecord(rec *store.SharedFileRecord) (*knowledgev1.SharedFile, error) {
	if rec == nil {
		return nil, fmt.Errorf("knowledge/api: nil shared file record")
	}
	visibility, err := mapFileShareVisibilityFromStore(rec.Visibility)
	if err != nil {
		return nil, err
	}
	message := &knowledgev1.SharedFile{
		FileId:     rec.FileID,
		Name:       rec.Name,
		FileType:   rec.FileType,
		Size:       int32(rec.Size),
		Visibility: visibility,
		IsOwner:    rec.IsOwner,
		OwnerMeta: &knowledgev1.DocumentShareOwnerMeta{
			Avatar:      socialStringPtr(rec.OwnerAvatar),
			DisplayName: socialStringPtr(rec.OwnerDisplayName),
		},
		PageViewCount: rec.PageViewCount,
	}
	if rec.ExpiresAt != nil {
		message.ExpiresAt = timestamppb.New(*rec.ExpiresAt)
	}
	return message, nil
}
