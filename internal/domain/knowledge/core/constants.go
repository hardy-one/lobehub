package core

// Document and file type constants mirrored from @lobechat/const
// (packages/const/src/agentDocument.ts). Only the values used by the pure
// rules in this package are copied here; do not extend this table casually.
const (
	// CustomDocumentFileType is CUSTOM_DOCUMENT_FILE_TYPE.
	CustomDocumentFileType = "custom/document"
	// CustomFolderFileType is CUSTOM_FOLDER_FILE_TYPE.
	CustomFolderFileType = "custom/folder"
	// HTMLDocumentFileType is HTML_DOCUMENT_FILE_TYPE: a self-contained HTML
	// page rendered in a sandboxed frame. It never carries editorData.
	HTMLDocumentFileType = "custom/html"
)

// DocumentCharLimitExceeded mirrors DOCUMENT_CHAR_LIMIT_EXCEEDED in
// packages/types/src/document/writeLimit.ts. It is the code sent in
// DocumentCharLimitErrorData so the editor, CLI and agent tools recognize the
// refusal.
const DocumentCharLimitExceeded = "DocumentCharLimitExceeded"
