package core

// sameDocumentKindFileTypes mirrors SAME_DOCUMENT_KIND_FILE_TYPES in
// packages/database/src/models/topicDocument.ts: plain text document kinds
// (markdown + markdown MIME types, agent/document, custom/document) are all
// the same document, while labelled kinds (article/note/report) and structured
// artifacts (agent/plan) keep their own kind.
var sameDocumentKindFileTypes = []string{
	"markdown",
	"text/markdown",
	"text/x-markdown",
	"agent/document",
	"custom/document",
}

// IsSameDocumentKind reports whether fileType belongs to the interchangeable
// plain-document kind set.
func IsSameDocumentKind(fileType string) bool {
	for _, kind := range sameDocumentKindFileTypes {
		if fileType == kind {
			return true
		}
	}
	return false
}

// DocumentFileTypesOfKind mirrors documentFileTypesOfKind: a plain document
// maps to every equivalent kind, anything else matches itself exactly.
func DocumentFileTypesOfKind(fileType string) []string {
	if IsSameDocumentKind(fileType) {
		out := make([]string, len(sameDocumentKindFileTypes))
		copy(out, sameDocumentKindFileTypes)
		return out
	}
	return []string{fileType}
}
