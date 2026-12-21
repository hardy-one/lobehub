package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// DocumentCommentService validates document comment bodies, mentions and page
// bounds over the DocumentCommentRepository port.
type DocumentCommentService struct {
	repo DocumentCommentRepository
}

// NewDocumentCommentService builds a service over the injected repository.
func NewDocumentCommentService(repo DocumentCommentRepository) *DocumentCommentService {
	return &DocumentCommentService{repo: repo}
}

func (s *DocumentCommentService) repository() (DocumentCommentRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func socialInvalid(operation, message string) error {
	return fmt.Errorf("%w: %s: %s", store.ErrInvalidInput, operation, message)
}

func normalizeOptionalSocialID(operation string, value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	normalized, ok := core.NormalizeDocumentCommentID(*value)
	if !ok {
		return nil, socialInvalid(operation, "id must be non-empty and at most 255 characters")
	}
	return &normalized, nil
}

// Create validates one comment/reply payload, extracts and filters mentioned
// workspace members, then inserts idempotently through the repository.
func (s *DocumentCommentService) Create(
	ctx context.Context,
	input store.CreateDocumentCommentInput,
) (*store.CreateDocumentCommentResult, error) {
	const op = "create document comment"
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	documentID, ok := core.NormalizeDocumentCommentID(input.DocumentID)
	if !ok {
		return nil, socialInvalid(op, "document id is required")
	}
	clientID, ok := core.NormalizeDocumentCommentID(input.ClientID)
	if !ok {
		return nil, socialInvalid(op, "client id is required")
	}
	normalizedContent, ok := core.ValidateDocumentCommentBody(
		true, input.Content, input.EditorData != nil, input.EditorData,
	)
	if !ok {
		return nil, socialInvalid(op, "invalid comment body")
	}
	parentID, err := normalizeOptionalSocialID(op, input.ParentCommentID)
	if err != nil {
		return nil, err
	}
	if parentID != nil && input.SelectionAnchor != nil {
		return nil, socialInvalid(op, "a reply cannot carry a selection anchor")
	}
	if !core.ValidateDocumentCommentSelectionAnchor(input.SelectionAnchor) {
		return nil, socialInvalid(op, "invalid selection anchor")
	}
	candidates := core.ExtractDocumentCommentMentionedUserIDs(input.EditorData)
	mentions := []string{}
	if len(candidates) > 0 {
		mentions, err = repo.FilterActiveWorkspaceMemberIDs(ctx, candidates)
		if err != nil {
			return nil, err
		}
	}
	input.DocumentID = documentID
	input.ClientID = clientID
	input.Content = normalizedContent
	input.ParentCommentID = parentID
	input.MentionedUserIDs = mentions
	return repo.Create(ctx, input)
}

// Update validates one partial comment edit and recomputes mentioned members
// when editorData is supplied.
func (s *DocumentCommentService) Update(
	ctx context.Context,
	id string,
	content *string,
	editorDataSet bool,
	editorData any,
) (*store.UpdateDocumentCommentResult, error) {
	const op = "update document comment"
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedID, ok := core.NormalizeDocumentCommentID(id)
	if !ok {
		return nil, socialInvalid(op, "comment id is required")
	}
	contentSet := content != nil
	if !contentSet && !editorDataSet {
		return nil, socialInvalid(op, "at least one field is required")
	}
	rawContent := ""
	if content != nil {
		rawContent = *content
	}
	normalizedContent, ok := core.ValidateDocumentCommentBody(
		contentSet, rawContent, editorDataSet, editorData,
	)
	if !ok {
		return nil, socialInvalid(op, "invalid comment body")
	}
	patch := store.DocumentCommentUpdate{}
	if contentSet {
		patch.Content = store.SetOptional(normalizedContent)
	}
	if editorDataSet {
		patch.EditorData = store.SetOptionalAny(editorData)
		candidates := core.ExtractDocumentCommentMentionedUserIDs(editorData)
		mentions := []string{}
		if len(candidates) > 0 {
			mentions, err = repo.FilterActiveWorkspaceMemberIDs(ctx, candidates)
			if err != nil {
				return nil, err
			}
		}
		patch.MentionedUserIDs = store.SetOptional(mentions)
	}
	return repo.Update(ctx, normalizedID, patch)
}

// Delete removes or tombstones one comment; overrideAuthorScope mirrors the
// moderator delete:all path.
func (s *DocumentCommentService) Delete(
	ctx context.Context,
	id string,
	overrideAuthorScope bool,
) (string, error) {
	repo, err := s.repository()
	if err != nil {
		return "", err
	}
	normalizedID, ok := core.NormalizeDocumentCommentID(id)
	if !ok {
		return "", socialInvalid("delete document comment", "comment id is required")
	}
	return repo.Delete(ctx, normalizedID, store.DocumentCommentDeleteOptions{
		OverrideAuthorScope: overrideAuthorScope,
	})
}

// FindByID returns one comment visible in the repository's workspace scope.
func (s *DocumentCommentService) FindByID(
	ctx context.Context,
	id string,
) (*store.DocumentCommentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedID, ok := core.NormalizeDocumentCommentID(id)
	if !ok {
		return nil, socialInvalid("get document comment", "comment id is required")
	}
	return repo.FindByID(ctx, normalizedID)
}

func validateDocumentCommentLimit(operation string, limit int) error {
	if limit < 0 || limit > store.MaxDocumentCommentPageLimit {
		return socialInvalid(operation, "limit must be between 1 and 50")
	}
	return nil
}

// ListThreads lists root threads for a document.
func (s *DocumentCommentService) ListThreads(
	ctx context.Context,
	documentID string,
	anchored *bool,
	cursor string,
	limit int,
) (*store.DocumentCommentThreadsPage, error) {
	const op = "list document comment threads"
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedDocumentID, ok := core.NormalizeDocumentCommentID(documentID)
	if !ok {
		return nil, socialInvalid(op, "document id is required")
	}
	if err := validateDocumentCommentLimit(op, limit); err != nil {
		return nil, err
	}
	if cursor != "" && strings.TrimSpace(cursor) == "" {
		return nil, socialInvalid(op, "cursor must be non-empty")
	}
	return repo.ListThreads(ctx, store.DocumentCommentThreadsParams{
		DocumentID: normalizedDocumentID,
		Anchored:   anchored,
		Cursor:     cursor,
		Limit:      limit,
	})
}

// ListReplies lists replies under one root thread.
func (s *DocumentCommentService) ListReplies(
	ctx context.Context,
	rootCommentID string,
	cursor string,
	limit int,
) (*store.DocumentCommentRepliesPage, error) {
	const op = "list document comment replies"
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedRootID, ok := core.NormalizeDocumentCommentID(rootCommentID)
	if !ok {
		return nil, socialInvalid(op, "root comment id is required")
	}
	if err := validateDocumentCommentLimit(op, limit); err != nil {
		return nil, err
	}
	if cursor != "" && strings.TrimSpace(cursor) == "" {
		return nil, socialInvalid(op, "cursor must be non-empty")
	}
	return repo.ListReplies(ctx, store.DocumentCommentRepliesParams{
		RootCommentID: normalizedRootID,
		Cursor:        cursor,
		Limit:         limit,
	})
}

// ListAnchors returns anchored roots of a document.
func (s *DocumentCommentService) ListAnchors(
	ctx context.Context,
	documentID string,
) ([]store.DocumentCommentAnchorRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedDocumentID, ok := core.NormalizeDocumentCommentID(documentID)
	if !ok {
		return nil, socialInvalid("list document comment anchors", "document id is required")
	}
	return repo.ListAnchors(ctx, normalizedDocumentID)
}

// Summary counts live comments for a document.
func (s *DocumentCommentService) Summary(ctx context.Context, documentID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	normalizedDocumentID, ok := core.NormalizeDocumentCommentID(documentID)
	if !ok {
		return 0, socialInvalid("document comment summary", "document id is required")
	}
	return repo.Summary(ctx, normalizedDocumentID)
}
