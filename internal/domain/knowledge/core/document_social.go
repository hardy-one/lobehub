package core

import (
	"encoding/json"
	"strings"
	"time"
)

// Document comment limits mirror the baseline documentComment router schemas
// (apps/server/src/routers/lambda/documentComment.ts).
const (
	// DocumentCommentMaxIDLength is the trimmed id/clientId max length.
	DocumentCommentMaxIDLength = 255
	// DocumentCommentMaxContentLength is the UTF-16 length cap on trimmed
	// comment content (z.string().trim().max(10_000)).
	DocumentCommentMaxContentLength = 10_000
	// DocumentCommentMaxEditorDataBytes is the serialized JSON byte cap
	// (128 KiB).
	DocumentCommentMaxEditorDataBytes = 128 * 1024
	// DocumentCommentAnchorQuoteMax is the UTF-16 length cap on anchor quotes.
	DocumentCommentAnchorQuoteMax = 2000
	// DocumentCommentAnchorContextMax is the UTF-16 length cap on prefix and
	// suffix context.
	DocumentCommentAnchorContextMax = 100
)

// Share visibility/permission values mirror the frozen public.document_shares
// and public.file_shares schema defaults and @lobechat/types.
const (
	ShareVisibilityPrivate = "private"
	ShareVisibilityLink    = "link"

	DocumentSharePermissionRead    = "read"
	DocumentSharePermissionComment = "comment"
	DocumentSharePermissionEdit    = "edit"
)

// DocumentCommentSelectionAnchor mirrors DocumentCommentSelectionAnchor in
// packages/types/src/documentComment.ts.
type DocumentCommentSelectionAnchor struct {
	Prefix *string `json:"prefix,omitempty"`
	Quote  string  `json:"quote"`
	Start  int     `json:"start"`
	End    int     `json:"end"`
	Suffix *string `json:"suffix,omitempty"`
}

// NormalizeDocumentCommentID trims JavaScript whitespace and enforces the
// baseline idSchema (non-empty, at most 255 UTF-16 code units).
func NormalizeDocumentCommentID(value string) (string, bool) {
	trimmed := trimJS(value)
	if trimmed == "" || utf16Len(trimmed) > DocumentCommentMaxIDLength {
		return "", false
	}
	return trimmed, true
}

// NormalizeDocumentCommentContent trims JavaScript whitespace and enforces the
// baseline contentSchema length cap. Empty content is allowed by this helper;
// the body rule in ValidateDocumentCommentBody decides whether an attachment
// satisfies it.
func NormalizeDocumentCommentContent(content string) (string, bool) {
	trimmed := trimJS(content)
	if utf16Len(trimmed) > DocumentCommentMaxContentLength {
		return "", false
	}
	return trimmed, true
}

// ValidateDocumentCommentSelectionAnchor mirrors selectionAnchorSchema:
// start/end are non-negative, end === start + quote.length in UTF-16 units,
// quote is 1..2000 units and prefix/suffix are at most 100 units.
func ValidateDocumentCommentSelectionAnchor(anchor *DocumentCommentSelectionAnchor) bool {
	if anchor == nil {
		return true
	}
	if anchor.Start < 0 || anchor.End < 0 {
		return false
	}
	quoteLen := utf16Len(anchor.Quote)
	if quoteLen < 1 || quoteLen > DocumentCommentAnchorQuoteMax {
		return false
	}
	if anchor.End != anchor.Start+quoteLen {
		return false
	}
	if anchor.Prefix != nil && utf16Len(*anchor.Prefix) > DocumentCommentAnchorContextMax {
		return false
	}
	if anchor.Suffix != nil && utf16Len(*anchor.Suffix) > DocumentCommentAnchorContextMax {
		return false
	}
	return true
}

// ValidateDocumentCommentEditorDataSize enforces the baseline 128 KiB JSON
// serialized size cap. A nil editorData is treated as absent/JSON null and is
// accepted.
func ValidateDocumentCommentEditorDataSize(editorData any) bool {
	if editorData == nil {
		return true
	}
	encoded, err := json.Marshal(editorData)
	if err != nil {
		return false
	}
	return len(encoded) <= DocumentCommentMaxEditorDataBytes
}

// ScanDocumentCommentAttachments walks a Lexical comment snapshot and reports
// whether it contains completed uploaded attachments and/or incomplete ones.
// It mirrors getAttachmentState in the baseline documentComment router.
func ScanDocumentCommentAttachments(editorData any) (hasCompleted, hasIncomplete bool) {
	rootRecord, ok := editorData.(map[string]any)
	if !ok || rootRecord == nil {
		return false, false
	}
	root, ok := rootRecord["root"]
	if !ok || root == nil {
		return false, false
	}
	pending := []any{root}
	for len(pending) > 0 {
		raw := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		node, ok := raw.(map[string]any)
		if !ok || node == nil {
			continue
		}
		nodeType, _ := node["type"].(string)
		isFile := nodeType == "file"
		isImage := nodeType == "image" || nodeType == "block-image"
		if isFile || isImage {
			var url any
			if isFile {
				url = node["fileUrl"]
			} else {
				url = node["src"]
			}
			status, _ := node["status"].(string)
			urlString, _ := url.(string)
			if status == "uploaded" && urlString != "" {
				hasCompleted = true
			} else {
				hasIncomplete = true
			}
		}
		if children, ok := node["children"].([]any); ok {
			pending = append(pending, children...)
		}
	}
	return hasCompleted, hasIncomplete
}

// ValidateDocumentCommentBody mirrors validateCommentBody: incomplete
// attachments are rejected whenever editorData is supplied, and empty content
// requires a completed attachment when content is supplied. normalizedContent
// is returned for the persisted body.
func ValidateDocumentCommentBody(
	contentSet bool,
	content string,
	editorDataSet bool,
	editorData any,
) (normalizedContent string, ok bool) {
	normalizedContent = content
	if contentSet {
		trimmed, valid := NormalizeDocumentCommentContent(content)
		if !valid {
			return "", false
		}
		normalizedContent = trimmed
	}
	if !editorDataSet {
		if contentSet && normalizedContent == "" {
			return "", false
		}
		return normalizedContent, true
	}
	if !ValidateDocumentCommentEditorDataSize(editorData) {
		return "", false
	}
	completed, incomplete := ScanDocumentCommentAttachments(editorData)
	if incomplete {
		return "", false
	}
	if contentSet && normalizedContent == "" && !completed {
		return "", false
	}
	return normalizedContent, true
}

// ExtractDocumentCommentMentionedUserIDs collects member mention ids from the
// Lexical editorData tree, mirroring extractMentionedUserIds in
// apps/server/src/utils/commentMentions.ts. Only mention nodes whose metadata
// type is "member" count; agent mentions and malformed nodes are ignored.
func ExtractDocumentCommentMentionedUserIDs(editorData any) []string {
	rootRecord, ok := editorData.(map[string]any)
	if !ok || rootRecord == nil {
		return nil
	}
	root, ok := rootRecord["root"]
	if !ok || root == nil {
		return nil
	}
	pending := []any{root}
	seen := make(map[string]struct{})
	ids := make([]string, 0)
	for len(pending) > 0 {
		raw := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		node, ok := raw.(map[string]any)
		if !ok || node == nil {
			continue
		}
		if nodeType, _ := node["type"].(string); nodeType == "mention" {
			if metadata, ok := node["metadata"].(map[string]any); ok && metadata != nil {
				if metadataType, _ := metadata["type"].(string); metadataType == "member" {
					if id, _ := metadata["id"].(string); strings.TrimSpace(id) != "" {
						trimmed := trimJS(id)
						if trimmed != "" {
							if _, exists := seen[trimmed]; !exists {
								seen[trimmed] = struct{}{}
								ids = append(ids, trimmed)
							}
						}
					}
				}
			}
		}
		if children, ok := node["children"].([]any); ok {
			pending = append(pending, children...)
		}
	}
	return ids
}

// IsValidShareVisibility reports whether value is a share visibility value
// ('private' or 'link') accepted by document_shares and file_shares.
func IsValidShareVisibility(value string) bool {
	return value == ShareVisibilityPrivate || value == ShareVisibilityLink
}

// IsValidDocumentSharePermission reports whether value is a document share
// permission value ('read', 'comment' or 'edit').
func IsValidDocumentSharePermission(value string) bool {
	switch value {
	case DocumentSharePermissionRead,
		DocumentSharePermissionComment,
		DocumentSharePermissionEdit:
		return true
	default:
		return false
	}
}

// DocumentShareExpiresAt derives the share expiration timestamp from the row's
// created_at and the configured link TTL. A non-positive TTL means no expiry
// and returns nil.
func DocumentShareExpiresAt(createdAt time.Time, ttl time.Duration) *time.Time {
	if ttl <= 0 {
		return nil
	}
	expiresAt := createdAt.Add(ttl)
	return &expiresAt
}

// IsShareExpired reports whether a share created at createdAt has reached its
// configured TTL at now. A non-positive TTL never expires.
func IsShareExpired(now, createdAt time.Time, ttl time.Duration) bool {
	if ttl <= 0 {
		return false
	}
	return !now.Before(createdAt.Add(ttl))
}
