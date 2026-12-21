package store

import (
	"errors"
	"fmt"
)

// Sentinels for the document social stores (document_comments,
// document_likes, document_shares and file_shares). Missing/out-of-scope
// resources wrap ErrNotFound so callers can inspect either granularity.
var (
	// ErrDocumentCommentNotFound reports a missing or cross-workspace comment.
	ErrDocumentCommentNotFound = fmt.Errorf("%w: document comment", ErrNotFound)
	// ErrDocumentCommentParentNotFound reports a reply parent that is missing,
	// belongs to another document or another workspace.
	ErrDocumentCommentParentNotFound = fmt.Errorf("%w: document comment parent", ErrNotFound)
	// ErrDocumentCommentForbidden reports that the caller is not allowed to
	// edit or delete the target comment (not the author or tombstoned).
	ErrDocumentCommentForbidden = errors.New("knowledge/store: document comment forbidden")
	// ErrDocumentShareNotFound reports a missing or out-of-scope document
	// share.
	ErrDocumentShareNotFound = fmt.Errorf("%w: document share", ErrNotFound)
	// ErrDocumentShareConflict reports that a document already has a share
	// row outside the caller's ownership scope.
	ErrDocumentShareConflict = errors.New("knowledge/store: document share conflict")
	// ErrDocumentShareForbidden reports that a non-owner requested a document
	// whose share is missing or private.
	ErrDocumentShareForbidden = errors.New("knowledge/store: document share forbidden")
	// ErrFileShareNotFound reports a missing or out-of-scope file share.
	ErrFileShareNotFound = fmt.Errorf("%w: file share", ErrNotFound)
	// ErrFileShareConflict reports that a file already has a share row outside
	// the caller's ownership scope.
	ErrFileShareConflict = errors.New("knowledge/store: file share conflict")
	// ErrFileShareForbidden reports that a non-owner requested a private file
	// share.
	ErrFileShareForbidden = errors.New("knowledge/store: file share forbidden")
	// ErrShareExpired reports that a share link reached its configured TTL.
	ErrShareExpired = errors.New("knowledge/store: share expired")
)

func invalidInputError(op, message string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidInput, op, message)
}
