package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// AttachmentContent is the parsed text of one file the caller may read.
// OriginalCharCount is set when the parsed text was capped at parse time.
type AttachmentContent struct {
	Content           string
	Error             string
	FileID            string
	Filename          string
	OriginalCharCount *int
}

// AttachmentsPort resolves parsed attachment text for files the caller may
// read. An adapter may reuse knowledge/core.ResolveAttachmentsByFileIDs (or
// the existing knowledge file-content capability); it must enforce the
// caller's user/workspace/agent visibility for the supplied Scope.
type AttachmentsPort interface {
	GetFileContents(ctx context.Context, scope Scope, fileIDs []string) ([]AttachmentContent, error)
}

// AttachmentsTool implements the in-process Tier 1 lobe-attachments tool.
type AttachmentsTool struct {
	port AttachmentsPort
}

// NewAttachmentsTool builds the tool over port.
func NewAttachmentsTool(port AttachmentsPort) (*AttachmentsTool, error) {
	if port == nil {
		return nil, fmt.Errorf("attachments tool requires an AttachmentsPort")
	}
	return &AttachmentsTool{port: port}, nil
}

// Manifest returns the attachments manifest aligned with
// packages/builtin-tool-attachments.
func (*AttachmentsTool) Manifest() Manifest { return attachmentsManifest() }

// Execute dispatches one attachments action.
func (t *AttachmentsTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "attachments service is not configured")
	}
	switch inv.Action {
	case "readAttachment":
		return t.readAttachment(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown attachments action %q", inv.Action))
	}
}

func (t *AttachmentsTool) readAttachment(ctx context.Context, inv Invocation) (ToolOutput, error) {
	fileID := strings.TrimSpace(stringArg(inv.Arguments, "fileId"))
	if fileID == "" {
		return ToolOutput{}, actionError("readAttachment", "fileId", "is required")
	}
	limit := intArg(inv.Arguments, "limit", DefaultReadWindowLines)
	offset := intArg(inv.Arguments, "offset", 1)

	files, err := t.port.GetFileContents(ctx, inv.Scope, []string{fileID})
	if err != nil {
		return ToolOutput{}, err
	}
	var file *AttachmentContent
	for index := range files {
		if files[index].FileID == fileID {
			file = &files[index]
			break
		}
	}
	if file == nil && len(files) > 0 {
		file = &files[0]
	}
	if file == nil || file.Error != "" {
		code := ErrorCodeNotFound
		cause := errors.New("attachment file unavailable")
		if file != nil && file.Error != "" {
			cause = errors.New(file.Error)
			if attachmentErrorIsPermission(file.Error) {
				code = ErrorCodePermissionDenied
			}
		}
		return ToolOutput{}, newCodedError(code, "attachment file is not available", cause)
	}

	window := SliceReadWindow(file.Content, limit, offset)
	noticeOptions := TextWindowNoticeOptions{
		ContinueFrom:  ReadAttachmentContinuation(fileID),
		OriginalChars: file.OriginalCharCount,
	}
	notice := FormatTextWindowNotice(window.TextWindowRange, noticeOptions)
	attributes := FormatTextWindowAttributes(window.TextWindowRange, file.OriginalCharCount)
	body := window.Content
	if notice != "" {
		body += "\n" + notice
	}
	content := fmt.Sprintf(
		"<file id=\"%s\" name=\"%s\"%s>\n%s\n</file>",
		escapeXMLAttr(fileID), escapeXMLAttr(file.Filename), attributes, body,
	)
	state := map[string]any{
		"endLine":        window.EndLine,
		"fileId":         fileID,
		"filename":       file.Filename,
		"startLine":      window.StartLine,
		"totalCharCount": window.TotalChars,
		"totalLineCount": window.TotalLines,
		"truncated":      window.Truncated,
	}
	return ToolOutput{Content: content, Output: state}, nil
}

func attachmentErrorIsPermission(message string) bool {
	lowered := strings.ToLower(message)
	for _, marker := range []string{"permission", "forbidden", "not allowed", "denied", "unauthorized"} {
		if strings.Contains(lowered, marker) {
			return true
		}
	}
	return false
}

func escapeXMLAttr(value string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"\"", "&quot;",
		"<", "&lt;",
		">", "&gt;",
	)
	return replacer.Replace(value)
}
