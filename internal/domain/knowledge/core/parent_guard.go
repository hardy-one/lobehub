package core

import (
	"context"
	"errors"
)

// DocumentParentRejection mirrors DocumentParentRejection in
// apps/server/src/services/document/parentGuard.ts. Each code is a state a
// bare `parent_id REFERENCES documents(id)` accepts: a row naming itself, a
// row in another library, a leaf holding children, and an ancestor that closes
// a loop. All four detach the subtree from the library root.
type DocumentParentRejection string

const (
	// DocumentParentSelf: the parent is the document/file itself.
	DocumentParentSelf DocumentParentRejection = "DOCUMENT_PARENT_SELF"
	// DocumentParentNotFound: the parent row does not exist in the caller's scope.
	DocumentParentNotFound DocumentParentRejection = "DOCUMENT_PARENT_NOT_FOUND"
	// DocumentParentNotFolder: a library document's parent is not a folder.
	DocumentParentNotFolder DocumentParentRejection = "DOCUMENT_PARENT_NOT_FOLDER"
	// DocumentParentOutsideKnowledgeBase: the parent lives in another library.
	DocumentParentOutsideKnowledgeBase DocumentParentRejection = "DOCUMENT_PARENT_OUTSIDE_KNOWLEDGE_BASE"
	// DocumentParentCycle: the parent sits under the document (or the file's
	// own page sits on the parent chain).
	DocumentParentCycle DocumentParentRejection = "DOCUMENT_PARENT_CYCLE"
)

// DocumentParentError is the typed refusal returned by the parent guards. Its
// message is the code itself, matching the baseline TRPCError message.
type DocumentParentError struct {
	Code     DocumentParentRejection
	ParentID string
}

// Error returns the baseline message (the rejection code).
func (e *DocumentParentError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return string(e.Code)
}

// AsDocumentParentError extracts a *DocumentParentError from an error chain.
func AsDocumentParentError(err error) (*DocumentParentError, bool) {
	var target *DocumentParentError
	if !errors.As(err, &target) || target == nil {
		return nil, false
	}
	return target, true
}

// IsDocumentParentRejection reports whether err is a parent guard refusal with
// the given code.
func IsDocumentParentRejection(err error, code DocumentParentRejection) bool {
	target, ok := AsDocumentParentError(err)
	return ok && target.Code == code
}

// DocumentParentRecord is the minimal parent row projection the guard needs,
// mirroring the fields parentGuard.ts reads from DocumentModel.findById.
// KnowledgeBaseID maps SQL NULL / undefined to the empty string.
type DocumentParentRecord struct {
	ID              string
	FileType        string
	KnowledgeBaseID string
}

// DocumentLookup is the read port for document parent validation. It replaces
// the baseline DocumentModel methods findById and isAncestorOf; stores provide
// the implementation and tests use fakes.
type DocumentLookup interface {
	// FindByID returns the parent document in the caller's scope, or nil when
	// it does not exist.
	FindByID(ctx context.Context, id string) (*DocumentParentRecord, error)
	// IsAncestorOf reports whether ancestorID sits on nodeID's parent chain
	// (a node counts as its own ancestor), depth-capped by the store.
	IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error)
}

// DocumentParentInput mirrors DocumentParentInput in parentGuard.ts.
type DocumentParentInput struct {
	// DocumentID is the row being written. Empty on create, where the insert
	// assigns the id.
	DocumentID string
	// FileBacked marks a page derived from an uploaded file (file_id set, no
	// knowledge_base_id). Its library membership lives on the file, so library
	// and folder rules cannot be judged from the document alone; the self and
	// cycle rules still apply.
	FileBacked bool
	// KnowledgeBaseID is the library the child belongs to. Empty means absent
	// (SQL NULL / undefined), for a standalone page tree or a file-backed page.
	KnowledgeBaseID string
	// ParentID is the proposed parent row id.
	ParentID string
}

// AssertValidDocumentParent mirrors assertValidDocumentParent in parentGuard.ts.
// Every create / update / move path funnels through this so the rule cannot
// drift per caller. The parent must exist in the caller's scope, live in the
// same library, be a folder when the child is filed in a library, differ from
// the child, and not sit under it. Standalone pages nest under pages, so the
// folder rule is scoped to library rows. A file-backed page without a library
// of its own is only held to the self and cycle rules.
//
// Check order and short-circuiting match the baseline exactly:
// self -> find -> same library (unless fileBacked without a library) ->
// folder (only with a library) -> cycle.
func AssertValidDocumentParent(
	ctx context.Context,
	lookup DocumentLookup,
	input DocumentParentInput,
) error {
	if input.DocumentID != "" && input.DocumentID == input.ParentID {
		return &DocumentParentError{Code: DocumentParentSelf, ParentID: input.ParentID}
	}

	if lookup == nil {
		return errors.New("knowledge: document lookup is required")
	}
	parent, err := lookup.FindByID(ctx, input.ParentID)
	if err != nil {
		return err
	}
	if parent == nil {
		return &DocumentParentError{Code: DocumentParentNotFound, ParentID: input.ParentID}
	}

	libraryUnknown := input.FileBacked && input.KnowledgeBaseID == ""
	if !libraryUnknown && parent.KnowledgeBaseID != input.KnowledgeBaseID {
		return &DocumentParentError{Code: DocumentParentOutsideKnowledgeBase, ParentID: input.ParentID}
	}
	if input.KnowledgeBaseID != "" && parent.FileType != CustomFolderFileType {
		return &DocumentParentError{Code: DocumentParentNotFolder, ParentID: input.ParentID}
	}
	if input.DocumentID != "" {
		isAncestor, err := lookup.IsAncestorOf(ctx, input.DocumentID, input.ParentID)
		if err != nil {
			return err
		}
		if isAncestor {
			return &DocumentParentError{Code: DocumentParentCycle, ParentID: input.ParentID}
		}
	}
	return nil
}

// FileParentTarget mirrors the `parent` object passed to assertValidFileParent:
// `{ fileId: string | null; id: string }`. An empty FileID means SQL NULL /
// absent (a folder or page with no backing file).
type FileParentTarget struct {
	FileID string
	ID     string
}

// FileParentInput mirrors the second argument of assertValidFileParent.
type FileParentInput struct {
	FileID string
	Parent FileParentTarget
}

// FileParentLookup is the read port for the file-side parent guard, replacing
// DocumentModel.isFileOnParentChain.
type FileParentLookup interface {
	// IsFileOnParentChain reports whether a document backed by fileID sits on
	// nodeID's parent chain (nodeID included).
	IsFileOnParentChain(ctx context.Context, fileID, nodeID string) (bool, error)
}

// AssertValidFileParent mirrors assertValidFileParent in parentGuard.ts.
// Filing a file under its own page, or under anything below that page, writes
// the same self-reference or loop the document write path refuses; this runs
// the same two rules on the file path. Self is checked first and does not call
// the lookup.
func AssertValidFileParent(
	ctx context.Context,
	lookup FileParentLookup,
	input FileParentInput,
) error {
	if input.Parent.FileID != "" && input.Parent.FileID == input.FileID {
		return &DocumentParentError{Code: DocumentParentSelf, ParentID: input.Parent.ID}
	}
	if lookup == nil {
		return errors.New("knowledge: file parent lookup is required")
	}
	onChain, err := lookup.IsFileOnParentChain(ctx, input.FileID, input.Parent.ID)
	if err != nil {
		return err
	}
	if onChain {
		return &DocumentParentError{Code: DocumentParentCycle, ParentID: input.Parent.ID}
	}
	return nil
}
