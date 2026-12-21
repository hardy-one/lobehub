package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func mapFileVisibilityFromStore(value string) (knowledgev1.FileVisibility, error) {
	switch value {
	case "private":
		return knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE, nil
	case "public":
		return knowledgev1.FileVisibility_FILE_VISIBILITY_PUBLIC, nil
	case "":
		return knowledgev1.FileVisibility_FILE_VISIBILITY_UNSPECIFIED, nil
	default:
		return knowledgev1.FileVisibility_FILE_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("knowledge/api: unknown file visibility %q", value)
	}
}

func mapFileVisibilityToStore(value knowledgev1.FileVisibility) (string, error) {
	switch value {
	case knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE:
		return "private", nil
	case knowledgev1.FileVisibility_FILE_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func mapFileDeleteMode(mode knowledgev1.FileDeleteMode) (hard bool, err error) {
	switch mode {
	case knowledgev1.FileDeleteMode_FILE_DELETE_MODE_UNSPECIFIED,
		knowledgev1.FileDeleteMode_FILE_DELETE_MODE_HARD:
		return true, nil
	case knowledgev1.FileDeleteMode_FILE_DELETE_MODE_SOFT:
		return false, nil
	default:
		return false, invalidArgument("mode must be hard or soft")
	}
}

func mapFileRecord(rec store.FileRecord) (*knowledgev1.File, error) {
	visibility, err := mapFileVisibilityFromStore(rec.Visibility)
	if err != nil {
		return nil, err
	}
	var metadata *structpb.Struct
	if rec.Metadata != nil {
		metadata, err = structpb.NewStruct(rec.Metadata)
		if err != nil {
			return nil, err
		}
	}
	message := &knowledgev1.File{
		Id:              rec.ID,
		UserId:          rec.UserID,
		FileType:        rec.FileType,
		Name:            rec.Name,
		Size:            int32(rec.Size),
		Url:             rec.URL,
		Metadata:        metadata,
		CreatedAt:       timestamppb.New(rec.CreatedAt),
		UpdatedAt:       timestamppb.New(rec.UpdatedAt),
		FileHash:        optionalText(rec.FileHash),
		ChunkTaskId:     optionalText(rec.ChunkTaskID),
		EmbeddingTaskId: optionalText(rec.EmbeddingTaskID),
		AccessedAt:      timestamppb.New(rec.AccessedAt),
		ClientId:        optionalText(rec.ClientID),
		Source:          optionalText(rec.Source),
		ParentId:        optionalText(rec.ParentID),
		WorkspaceId:     optionalText(rec.WorkspaceID),
		Visibility:      visibility,
		IsDeleted:       rec.SoftDeleted,
	}
	if rec.DeletedAt != nil {
		message.DeletedAt = timestamppb.New(*rec.DeletedAt)
	}
	return message, nil
}

func mapFileRecords(records []*store.FileRecord) ([]*knowledgev1.File, error) {
	messages := make([]*knowledgev1.File, 0, len(records))
	for _, rec := range records {
		if rec == nil {
			continue
		}
		message, err := mapFileRecord(*rec)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, nil
}

func mapReleasedFileObjects(rows []*store.FileRecord) []*knowledgev1.ReleasedFileObject {
	objects := make([]*knowledgev1.ReleasedFileObject, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		objects = append(objects, &knowledgev1.ReleasedFileObject{
			FileId: row.ID,
			Url:    row.URL,
		})
	}
	return objects
}
