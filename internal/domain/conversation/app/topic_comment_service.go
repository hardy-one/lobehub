package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

const maxTopicCommentPageLimit = 50

// TopicCommentService orchestrates workspace topic comment operations over the
// TopicCommentRepository port. Content/editorData validation, mention
// extraction and pagination bounds live here using pure core rules; the store
// repeats boundary validation so direct use stays safe.
type TopicCommentService struct {
	repo  TopicCommentRepository
	perms TopicCommentPermissionGuard
}

// NewTopicCommentService builds a service over the injected repository port.
func NewTopicCommentService(repo TopicCommentRepository) *TopicCommentService {
	return &TopicCommentService{repo: repo}
}

// NewTopicCommentServiceWithPermissions builds a service that resolves
// moderation capabilities through the supplied guard.
func NewTopicCommentServiceWithPermissions(
	repo TopicCommentRepository,
	perms TopicCommentPermissionGuard,
) *TopicCommentService {
	return &TopicCommentService{repo: repo, perms: perms}
}

func (s *TopicCommentService) repository() (TopicCommentRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func (s *TopicCommentService) permissions(ctx context.Context) (TopicCommentPermissions, error) {
	if s == nil || s.perms == nil {
		return TopicCommentPermissions{}, nil
	}
	return s.perms.TopicCommentPermissions(ctx)
}

func normalizeOptionalCommentID(value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: optional comment id must be non-empty", store.ErrInvalidInput)
	}
	return &trimmed, nil
}

func prepareCreateTopicComment(input store.CreateTopicCommentInput) (store.CreateTopicCommentInput, error) {
	input.TopicID = strings.TrimSpace(input.TopicID)
	if input.TopicID == "" {
		return store.CreateTopicCommentInput{}, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	clientID, ok := core.NormalizeTopicCommentClientID(input.ClientID)
	if !ok {
		return store.CreateTopicCommentInput{}, fmt.Errorf("%w: client id is required and must be at most 255 characters", store.ErrInvalidInput)
	}
	content, ok := core.NormalizeTopicCommentContent(input.Content)
	if !ok {
		return store.CreateTopicCommentInput{}, fmt.Errorf("%w: content is required and must be at most 10000 characters", store.ErrInvalidInput)
	}
	if !core.ValidateTopicCommentEditorData(input.EditorData) {
		return store.CreateTopicCommentInput{}, fmt.Errorf("%w: editorData must not exceed 128 KiB", store.ErrInvalidInput)
	}
	messageID, err := normalizeOptionalCommentID(input.MessageID)
	if err != nil {
		return store.CreateTopicCommentInput{}, err
	}
	parentID, err := normalizeOptionalCommentID(input.ParentCommentID)
	if err != nil {
		return store.CreateTopicCommentInput{}, err
	}
	if parentID != nil && messageID != nil {
		return store.CreateTopicCommentInput{}, fmt.Errorf("%w: a reply cannot anchor to a message", store.ErrInvalidInput)
	}
	input.ClientID = clientID
	input.Content = content
	input.MessageID = messageID
	input.ParentCommentID = parentID
	input.MentionedUserIDs = core.ExtractTopicCommentMentionedUserIDs(input.EditorData)
	return input, nil
}

// Create validates the comment input, derives candidate mentions from
// editorData and inserts idempotently through the repository.
func (s *TopicCommentService) Create(
	ctx context.Context,
	input store.CreateTopicCommentInput,
) (store.CreateTopicCommentResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.CreateTopicCommentResult{}, err
	}
	prepared, err := prepareCreateTopicComment(input)
	if err != nil {
		return store.CreateTopicCommentResult{}, err
	}
	return repo.Create(ctx, prepared)
}

// FindByID returns one visible comment, hiding moderated rows per the store's
// read predicate.
func (s *TopicCommentService) FindByID(
	ctx context.Context,
	id string,
	opts store.TopicCommentReadOptions,
) (*store.TopicCommentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindByID(ctx, id, opts)
}

// Update validates the partial patch and derives the mention replacement set
// whenever editorData is supplied.
func (s *TopicCommentService) Update(
	ctx context.Context,
	id string,
	patch store.UpdateTopicCommentInput,
) (*store.UpdateTopicCommentResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: comment id is required", store.ErrInvalidInput)
	}
	if !patch.Content.Set && !patch.EditorData.Set {
		return nil, fmt.Errorf("%w: an update field is required", store.ErrInvalidInput)
	}
	if patch.Content.Set {
		content, ok := core.NormalizeTopicCommentContent(patch.Content.Value)
		if !ok {
			return nil, fmt.Errorf("%w: content is required and must be at most 10000 characters", store.ErrInvalidInput)
		}
		patch.Content = store.SetOptional(content)
	}
	if patch.EditorData.Set {
		if !core.ValidateTopicCommentEditorData(patch.EditorData.Value) {
			return nil, fmt.Errorf("%w: editorData must not exceed 128 KiB", store.ErrInvalidInput)
		}
		patch.MentionedUserIDs = store.SetOptional(core.ExtractTopicCommentMentionedUserIDs(patch.EditorData.Value))
	}
	return repo.Update(ctx, id, patch)
}

// Delete removes one comment owned by the caller, returning "hard", "soft" or
// "" when no active owned row matched.
func (s *TopicCommentService) Delete(ctx context.Context, id string) (string, error) {
	repo, err := s.repository()
	if err != nil {
		return "", err
	}
	return repo.Delete(ctx, id)
}

// DeleteWithPermissions mirrors the baseline topicComment.delete: an author
// deletes their own comment (hard/soft), while a caller holding
// topic_comment:delete:all moderates another author's comment and receives
// mode "moderated" plus the row. Without the capability the behavior remains
// author-only ("" when not owned).
func (s *TopicCommentService) DeleteWithPermissions(
	ctx context.Context,
	id string,
) (string, *store.TopicCommentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return "", nil, err
	}
	mode, err := repo.Delete(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if mode != "" {
		return mode, nil, nil
	}
	perms, err := s.permissions(ctx)
	if err != nil {
		return "", nil, err
	}
	if !perms.ModerateDelete {
		return "", nil, nil
	}
	rec, err := repo.ModerateRemove(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if rec == nil {
		return "", nil, nil
	}
	return "moderated", rec, nil
}

// ModerateRemove recoverably removes another author's active comment. The
// caller must hold topic_comment:delete:all.
func (s *TopicCommentService) ModerateRemove(
	ctx context.Context,
	id string,
) (*store.TopicCommentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: comment id is required", store.ErrInvalidInput)
	}
	perms, err := s.permissions(ctx)
	if err != nil {
		return nil, err
	}
	if !perms.ModerateDelete {
		return nil, ErrTopicCommentForbidden
	}
	return repo.ModerateRemove(ctx, id)
}

// RestoreModerated restores one owner-moderated comment within its window.
// The recorded moderator may always restore; topic_comment:restore:all also
// allows a workspace owner/delegate to restore another moderator's removal.
func (s *TopicCommentService) RestoreModerated(ctx context.Context, id string) (*store.TopicCommentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	perms, err := s.permissions(ctx)
	if err != nil {
		return nil, err
	}
	return repo.RestoreModeratedWithOverride(ctx, id, perms.RestoreAny)
}

func validatePageLimit(limit int) error {
	if limit < 0 {
		return fmt.Errorf("%w: limit must be non-negative", store.ErrInvalidInput)
	}
	if limit > maxTopicCommentPageLimit {
		return fmt.Errorf("%w: limit must be at most 50", store.ErrInvalidInput)
	}
	return nil
}

// ListThreads validates topic/limit inputs and lists root comment threads.
func (s *TopicCommentService) ListThreads(
	ctx context.Context,
	params store.ListTopicCommentThreadsParams,
	opts store.TopicCommentReadOptions,
) (store.TopicCommentThreadPage, error) {
	repo, err := s.repository()
	if err != nil {
		return store.TopicCommentThreadPage{}, err
	}
	params.TopicID = strings.TrimSpace(params.TopicID)
	if params.TopicID == "" {
		return store.TopicCommentThreadPage{}, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	if err := validatePageLimit(params.Limit); err != nil {
		return store.TopicCommentThreadPage{}, err
	}
	if params.MessageID != nil {
		messageID, err := normalizeOptionalCommentID(params.MessageID)
		if err != nil {
			return store.TopicCommentThreadPage{}, err
		}
		params.MessageID = messageID
	}
	return repo.ListThreads(ctx, params, opts)
}

// ListReplies validates root/limit inputs and lists replies for a root comment.
func (s *TopicCommentService) ListReplies(
	ctx context.Context,
	params store.ListTopicCommentRepliesParams,
	opts store.TopicCommentReadOptions,
) (store.TopicCommentReplyPage, error) {
	repo, err := s.repository()
	if err != nil {
		return store.TopicCommentReplyPage{}, err
	}
	params.RootCommentID = strings.TrimSpace(params.RootCommentID)
	if params.RootCommentID == "" {
		return store.TopicCommentReplyPage{}, fmt.Errorf("%w: root comment id is required", store.ErrInvalidInput)
	}
	if err := validatePageLimit(params.Limit); err != nil {
		return store.TopicCommentReplyPage{}, err
	}
	return repo.ListReplies(ctx, params, opts)
}

// Summary returns live totals and per-message live thread counts for a visible
// live topic.
func (s *TopicCommentService) Summary(ctx context.Context, topicID string) (store.TopicCommentSummary, error) {
	repo, err := s.repository()
	if err != nil {
		return store.TopicCommentSummary{}, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return store.TopicCommentSummary{}, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	return repo.Summary(ctx, topicID)
}
