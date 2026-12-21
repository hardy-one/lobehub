package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// MessageService orchestrates the conversation Message operations over the
// MessageRepository port. Pure normalization (role validation, NUL
// sanitization, metadata.usage promotion, groupId clearing sessionId) happens
// here using core rules before the port is called; the store repeats the same
// checks so direct store use stays safe.
type MessageService struct {
	repo     MessageRepository
	external ExternalMessagePort
}

// NewMessageService builds a service over the injected repository port.
func NewMessageService(repo MessageRepository) *MessageService {
	return &MessageService{repo: repo, external: FailClosedExternalMessagePort{}}
}

// NewMessageServiceWithExternal injects an external-service port. A nil port
// falls back to the explicit fail-closed implementation.
func NewMessageServiceWithExternal(repo MessageRepository, external ExternalMessagePort) *MessageService {
	if external == nil {
		external = FailClosedExternalMessagePort{}
	}
	return &MessageService{repo: repo, external: external}
}

func (s *MessageService) repository() (MessageRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func prepareCreateMessageInput(input store.CreateMessageInput) (store.CreateMessageInput, error) {
	if !core.IsValidMessageRole(input.Role) {
		return store.CreateMessageInput{}, fmt.Errorf("%w: message role is not known", store.ErrInvalidInput)
	}
	normalizeRef := func(value *string) *string {
		if value == nil || strings.TrimSpace(*value) == "" {
			return nil
		}
		copied := *value
		return &copied
	}
	input.TopicID = normalizeRef(input.TopicID)
	input.SessionID = normalizeRef(input.SessionID)
	input.AgentID = normalizeRef(input.AgentID)
	input.GroupID = normalizeRef(input.GroupID)
	input.ThreadID = normalizeRef(input.ThreadID)
	input.ParentID = normalizeRef(input.ParentID)
	input.QuotaID = normalizeRef(input.QuotaID)
	input.MessageGroupID = normalizeRef(input.MessageGroupID)
	if input.GroupID != nil {
		input.SessionID = nil
	}
	if input.Content != nil {
		sanitized := core.SanitizeNullBytes(*input.Content)
		input.Content = &sanitized
	}
	input.Metadata = core.OmitServerOwnedMessageMetadata(input.Metadata)
	input.Metadata, input.Usage = core.PrepareCreateMessageUsage(input.Usage, input.Metadata)
	return input, nil
}

// Create prepares the message input and inserts it through the repository.
func (s *MessageService) Create(
	ctx context.Context,
	input store.CreateMessageInput,
) (*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	prepared, err := prepareCreateMessageInput(input)
	if err != nil {
		return nil, err
	}
	return repo.Create(ctx, prepared)
}

// BatchCreate prepares every input and inserts the batch atomically.
func (s *MessageService) BatchCreate(
	ctx context.Context,
	inputs []store.CreateMessageInput,
) ([]*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	prepared := make([]store.CreateMessageInput, len(inputs))
	for i, input := range inputs {
		item, prepErr := prepareCreateMessageInput(input)
		if prepErr != nil {
			return nil, prepErr
		}
		prepared[i] = item
	}
	return repo.BatchCreate(ctx, prepared)
}

func (s *MessageService) FindByID(ctx context.Context, id string) (*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindByID(ctx, id)
}

func (s *MessageService) FindByIDs(ctx context.Context, ids []string) ([]*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindByIDs(ctx, ids)
}

func (s *MessageService) FindByClientID(ctx context.Context, clientID string) (*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindByClientID(ctx, clientID)
}

func (s *MessageService) Query(
	ctx context.Context,
	params store.QueryMessagesParams,
) (store.QueryMessagesResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryMessagesResult{}, err
	}
	return repo.Query(ctx, params)
}

func (s *MessageService) QueryBySessionID(
	ctx context.Context,
	sessionID *string,
) ([]*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.QueryBySessionID(ctx, sessionID)
}

func (s *MessageService) QueryTopicMessageTree(
	ctx context.Context,
	topicID string,
	threadID *string,
) ([]store.MessageTreeNode, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.QueryTopicMessageTree(ctx, topicID, threadID)
}

func (s *MessageService) Children(ctx context.Context, parentID string) ([]*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.Children(ctx, parentID)
}

func (s *MessageService) IsDescendantOf(
	ctx context.Context,
	topicID, ancestorID, descendantID string,
) (bool, error) {
	repo, err := s.repository()
	if err != nil {
		return false, err
	}
	return repo.IsDescendantOf(ctx, topicID, ancestorID, descendantID)
}

func (s *MessageService) Update(
	ctx context.Context,
	id string,
	patch store.MessageUpdate,
) (*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if patch.Role.Set && (patch.Role.Value == nil || !core.IsValidMessageRole(*patch.Role.Value)) {
		return nil, fmt.Errorf("%w: message role is not known", store.ErrInvalidInput)
	}
	return repo.Update(ctx, id, patch)
}

func (s *MessageService) UpdateMetadata(
	ctx context.Context,
	id string,
	patch map[string]any,
) (*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateMetadata(ctx, id, core.OmitServerOwnedMessageMetadata(patch))
}

func (s *MessageService) Delete(ctx context.Context, id string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.Delete(ctx, id)
}

func (s *MessageService) DeleteMany(ctx context.Context, ids []string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteMany(ctx, ids)
}

func (s *MessageService) DeleteAll(ctx context.Context) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteAll(ctx)
}

func (s *MessageService) SoftDelete(
	ctx context.Context,
	ids []string,
	opts store.MessageSoftDeleteOptions,
) ([]*store.SoftDeletedMessage, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.SoftDelete(ctx, ids, opts)
}

func (s *MessageService) Restore(
	ctx context.Context,
	entries []store.RestoreMessageEntry,
) ([]*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.Restore(ctx, entries)
}

func (s *MessageService) FindTrashedByIDs(
	ctx context.Context,
	ids []string,
) ([]*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindTrashedByIDs(ctx, ids)
}

func (s *MessageService) Purge(ctx context.Context, ids []string) ([]string, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.Purge(ctx, ids)
}
