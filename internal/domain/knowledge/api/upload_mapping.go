package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func mapUploadStatusFromStore(status store.FileUploadStatus) (knowledgev1.UploadStatus, error) {
	switch status {
	case store.FileUploadStatusActive:
		return knowledgev1.UploadStatus_UPLOAD_STATUS_ACTIVE, nil
	case store.FileUploadStatusCleaning:
		return knowledgev1.UploadStatus_UPLOAD_STATUS_CLEANING, nil
	case store.FileUploadStatusSettled:
		return knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED, nil
	case store.FileUploadStatusReleased:
		return knowledgev1.UploadStatus_UPLOAD_STATUS_RELEASED, nil
	case store.FileUploadStatusExpired:
		return knowledgev1.UploadStatus_UPLOAD_STATUS_EXPIRED, nil
	default:
		return knowledgev1.UploadStatus_UPLOAD_STATUS_UNSPECIFIED,
			fmt.Errorf("knowledge/api: unknown upload status %q", status)
	}
}

func mapUploadStatusToStore(status knowledgev1.UploadStatus) (store.FileUploadStatus, error) {
	switch status {
	case knowledgev1.UploadStatus_UPLOAD_STATUS_ACTIVE:
		return store.FileUploadStatusActive, nil
	case knowledgev1.UploadStatus_UPLOAD_STATUS_CLEANING:
		return store.FileUploadStatusCleaning, nil
	case knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED:
		return store.FileUploadStatusSettled, nil
	case knowledgev1.UploadStatus_UPLOAD_STATUS_RELEASED:
		return store.FileUploadStatusReleased, nil
	case knowledgev1.UploadStatus_UPLOAD_STATUS_EXPIRED:
		return store.FileUploadStatusExpired, nil
	default:
		return "", invalidArgument("invalid upload status")
	}
}

func mapUploadRecord(rec store.FileUploadRecord) (*knowledgev1.Upload, error) {
	status, err := mapUploadStatusFromStore(rec.Status)
	if err != nil {
		return nil, err
	}
	message := &knowledgev1.Upload{
		Id:        rec.ID,
		UserId:    rec.UserID,
		Pathname:  rec.Pathname,
		Size:      int32(rec.Size),
		Status:    status,
		ExpiresAt: timestamppb.New(rec.ExpiresAt),
		CreatedAt: timestamppb.New(rec.CreatedAt),
		UpdatedAt: timestamppb.New(rec.UpdatedAt),
	}
	if rec.WorkspaceID != "" {
		message.WorkspaceId = optionalText(rec.WorkspaceID)
	}
	if rec.MultipartUploadID != "" {
		message.MultipartUploadId = optionalText(rec.MultipartUploadID)
	}
	if rec.MultipartPartSize != nil {
		partSize := int32(*rec.MultipartPartSize)
		message.MultipartPartSize = &partSize
	}
	if rec.CompletedAt != nil {
		message.CompletedAt = timestamppb.New(*rec.CompletedAt)
	}
	if rec.FileID != "" {
		message.FileId = optionalText(rec.FileID)
	}
	return message, nil
}

func mapUploadRecords(records []*store.FileUploadRecord) ([]*knowledgev1.Upload, error) {
	uploads := make([]*knowledgev1.Upload, 0, len(records))
	for _, record := range records {
		if record == nil {
			continue
		}
		upload, err := mapUploadRecord(*record)
		if err != nil {
			return nil, err
		}
		uploads = append(uploads, upload)
	}
	return uploads, nil
}

func mapUploadHeaders(headers http.Header) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	keys := make([]string, 0, len(headers))
	for key := range headers {
		if strings.EqualFold(key, "Host") {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make(map[string]string, len(keys))
	for _, key := range keys {
		value := strings.TrimSpace(headers.Get(key))
		if value != "" {
			result[key] = value
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
