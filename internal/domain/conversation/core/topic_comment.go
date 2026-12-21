package core

import (
	"encoding/json"
	"strings"
)

const (
	// TopicCommentMaxContentLength mirrors contentSchema max(10_000) in
	// apps/server/src/routers/lambda/topicComment.ts (UTF-16 code units).
	TopicCommentMaxContentLength = 10_000
	// TopicCommentMaxEditorDataBytes mirrors MAX_EDITOR_DATA_BYTES (128 KiB).
	TopicCommentMaxEditorDataBytes = 128 * 1024
	// TopicCommentMaxClientIDLength mirrors idSchema max(255).
	TopicCommentMaxClientIDLength = 255
	// TopicCommentAnchorPreviewMaxLength mirrors ANCHOR_PREVIEW_MAX_LENGTH.
	TopicCommentAnchorPreviewMaxLength = 200
	// LoadingFlat mirrors LOADING_FLAT in packages/const/src/message.ts.
	loadingFlat = "..."
)

// utf16Length counts UTF-16 code units the way JavaScript string.length does.
func utf16Length(value string) int {
	length := 0
	for _, r := range value {
		length += utf16RuneLength(r)
	}
	return length
}

func utf16RuneLength(r rune) int {
	if r > 0xFFFF {
		return 2
	}
	return 1
}

// NormalizeTopicCommentContent trims and validates comment content, mirroring
// the baseline contentSchema (trimmed, non-empty, at most 10,000 UTF-16 units).
func NormalizeTopicCommentContent(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || utf16Length(trimmed) > TopicCommentMaxContentLength {
		return "", false
	}
	return trimmed, true
}

// NormalizeTopicCommentClientID trims and validates a client idempotency key,
// mirroring baseline idSchema (trimmed, non-empty, at most 255 units).
func NormalizeTopicCommentClientID(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || utf16Length(trimmed) > TopicCommentMaxClientIDLength {
		return "", false
	}
	return trimmed, true
}

// ValidateTopicCommentEditorData reports whether editorData serializes to JSON
// within the baseline 128 KiB cap. nil is valid and represents SQL NULL.
func ValidateTopicCommentEditorData(value any) bool {
	if value == nil {
		return true
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return false
	}
	return len(encoded) <= TopicCommentMaxEditorDataBytes
}

// TruncateSurrogateSafe mirrors truncateSurrogateSafe in
// packages/utils/src/truncateSurrogateSafe.ts: cut to maxLength UTF-16 code
// units without leaving a lone high surrogate at the cut.
func TruncateSurrogateSafe(content string, maxLength int) string {
	if maxLength <= 0 {
		return ""
	}
	var b strings.Builder
	units := 0
	for _, r := range content {
		width := utf16RuneLength(r)
		if units+width > maxLength {
			break
		}
		b.WriteRune(r)
		units += width
	}
	return b.String()
}

// BuildTopicCommentAnchorPreviewExcerpt mirrors
// normalizeAnchorPreviewContent + resolveAnchorPreviewExcerpt truncation for
// the coarse native path: missing/blank/loading placeholder content yields an
// empty excerpt and other content is cut surrogate-safely to 200 units.
//
// Baseline computes an assistant conversation-flow final-content excerpt; the
// native coarse path snapshots the anchored message content directly and
// records that difference in the store README gaps.
func BuildTopicCommentAnchorPreviewExcerpt(content *string) string {
	if content == nil {
		return ""
	}
	if strings.TrimSpace(*content) == "" || *content == loadingFlat {
		return ""
	}
	return TruncateSurrogateSafe(*content, TopicCommentAnchorPreviewMaxLength)
}

// ExtractTopicCommentMentionedUserIDs walks the lexical editorData tree and
// returns distinct mention node member ids in first-seen order, mirroring
// extractMentionedUserIds in the baseline topicComment router. Callers still
// validate membership; editorData metadata is untrusted client input.
func ExtractTopicCommentMentionedUserIDs(editorData any) []string {
	object, ok := editorData.(map[string]any)
	if !ok {
		return nil
	}
	root, ok := object["root"]
	if !ok {
		return nil
	}
	seen := make(map[string]struct{})
	var ordered []string
	var walk func(node any)
	walk = func(value any) {
		node, ok := value.(map[string]any)
		if !ok {
			return
		}
		if nodeType, _ := node["type"].(string); nodeType == "mention" {
			if metadata, ok := node["metadata"].(map[string]any); ok {
				if metadataType, _ := metadata["type"].(string); metadataType == "member" {
					if id, _ := metadata["id"].(string); strings.TrimSpace(id) != "" {
						if _, exists := seen[id]; !exists {
							seen[id] = struct{}{}
							ordered = append(ordered, id)
						}
					}
				}
			}
		}
		children, ok := node["children"].([]any)
		if !ok {
			return
		}
		for _, child := range children {
			walk(child)
		}
	}
	walk(root)
	return ordered
}
