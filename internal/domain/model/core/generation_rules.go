package core

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

const (
	// TopicTypeImage is the default generation topic type.
	TopicTypeImage = "image"
	// TopicTypeMusic is the music generation topic type.
	TopicTypeMusic = "music"
	// TopicTypeVideo is the video generation topic type.
	TopicTypeVideo = "video"

	// VisibilityPrivate hides a workspace topic from other members.
	VisibilityPrivate = "private"
	// VisibilityPublic shares a workspace topic with members.
	VisibilityPublic = "public"

	// AsyncTaskStatusPending marks a queued async task.
	AsyncTaskStatusPending = "pending"
	// AsyncTaskStatusProcessing marks a running async task.
	AsyncTaskStatusProcessing = "processing"
	// AsyncTaskStatusSuccess marks a finished async task.
	AsyncTaskStatusSuccess = "success"
	// AsyncTaskStatusError marks a failed async task.
	AsyncTaskStatusError = "error"

	// AsyncTaskTimeout mirrors ASYNC_TASK_TIMEOUT = (60*5 - 2) * 1000 ms in
	// packages/business/config/src/server/route.ts.
	AsyncTaskTimeout = 298 * time.Second

	// DefaultRecentBatchLimit mirrors generationBatch.listRecentBatches default.
	DefaultRecentBatchLimit = int32(30)
	// MaxRecentBatchLimit mirrors generationBatch.listRecentBatches max.
	MaxRecentBatchLimit = int32(100)
	// MaxGenerationTopicTitleLength mirrors generationTopic.createTopic max.
	MaxGenerationTopicTitleLength = 100

	recentBatchCursorSep = "\x00"
)

var validTopicTypes = map[string]struct{}{
	TopicTypeImage: {},
	TopicTypeMusic: {},
	TopicTypeVideo: {},
}

var validVisibilities = map[string]struct{}{
	VisibilityPrivate: {},
	VisibilityPublic:  {},
}

var validAsyncTaskStatuses = map[string]struct{}{
	AsyncTaskStatusPending:    {},
	AsyncTaskStatusProcessing: {},
	AsyncTaskStatusSuccess:    {},
	AsyncTaskStatusError:      {},
}

// NormalizeTopicType mirrors the baseline default `type ?? 'image'`.
func NormalizeTopicType(topicType string) string {
	if topicType == "" {
		return TopicTypeImage
	}
	return topicType
}

// IsValidTopicType reports whether topicType is image/music/video.
func IsValidTopicType(topicType string) bool {
	_, ok := validTopicTypes[topicType]
	return ok
}

// IsValidVisibility reports whether visibility is private/public.
func IsValidVisibility(visibility string) bool {
	_, ok := validVisibilities[visibility]
	return ok
}

// IsValidAsyncTaskStatus reports whether status is one of the baseline
// AsyncTaskStatus values.
func IsValidAsyncTaskStatus(status string) bool {
	_, ok := validAsyncTaskStatuses[status]
	return ok
}

// RequestedModelIDFromMetadata mirrors the requestedModelId extraction in
// generation.getGenerationStatus: a trimmed, non-empty string.
func RequestedModelIDFromMetadata(metadata map[string]any) string {
	if metadata == nil {
		return ""
	}
	raw, ok := metadata["requestedModelId"]
	if !ok {
		return ""
	}
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

// PreviousGenerationIDFromMetadata mirrors the previousGenerationId extraction
// in GenerationModel.transformGeneration.
func PreviousGenerationIDFromMetadata(metadata map[string]any) string {
	if metadata == nil {
		return ""
	}
	raw, ok := metadata["previousGenerationId"]
	if !ok {
		return ""
	}
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

// NormalizeRecentBatchLimit mirrors the listRecentBatches zod bounds: unset
// (0) defaults to 30; values outside 1..100 are rejected.
func NormalizeRecentBatchLimit(limit int32) (int32, error) {
	if limit == 0 {
		return DefaultRecentBatchLimit, nil
	}
	if limit < 1 || limit > MaxRecentBatchLimit {
		return 0, errors.New("limit must be between 1 and 100")
	}
	return limit, nil
}

// NormalizeCreateTopicTitle mirrors createTopic's optional trimmed title:
// empty is allowed (baseline title ?? ”), non-empty is capped at 100 chars.
func NormalizeCreateTopicTitle(title string) (string, error) {
	trimmed := strings.TrimSpace(title)
	if len([]rune(trimmed)) > MaxGenerationTopicTitleLength {
		return "", errors.New("title must be at most 100 characters")
	}
	return trimmed, nil
}

// EncodeRecentBatchCursor encodes the baseline (createdAt, id) page cursor.
// The timestamp is truncated to milliseconds to match the JS Date precision
// used by the baseline cursor and SQL ordering.
func EncodeRecentBatchCursor(createdAt time.Time, id string) string {
	stamp := createdAt.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano)
	return base64.RawURLEncoding.EncodeToString([]byte(stamp + recentBatchCursorSep + id))
}

// DecodeRecentBatchCursor decodes a cursor produced by
// EncodeRecentBatchCursor.
func DecodeRecentBatchCursor(cursor string) (time.Time, string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", errors.New("malformed cursor")
	}
	stamp, id, ok := strings.Cut(string(decoded), recentBatchCursorSep)
	if !ok || strings.TrimSpace(id) == "" {
		return time.Time{}, "", errors.New("malformed cursor")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return time.Time{}, "", errors.New("malformed cursor")
	}
	return createdAt.UTC().Truncate(time.Millisecond), id, nil
}
