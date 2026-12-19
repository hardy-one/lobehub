package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// AgentInboxServiceOption customizes an AgentInboxService.
type AgentInboxServiceOption func(*AgentInboxService)

// WithAgentInboxClock overrides the clock used for persisted timestamps.
func WithAgentInboxClock(now func() time.Time) AgentInboxServiceOption {
	return func(s *AgentInboxService) {
		if now != nil {
			s.now = now
		}
	}
}

// AgentInboxService implements scoped agent inbox delivery, reads, updates and
// read-state operations.
type AgentInboxService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewAgentInboxService creates the agent inbox service.
func NewAgentInboxService(db *sql.DB, opts ...AgentInboxServiceOption) *AgentInboxService {
	s := &AgentInboxService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *AgentInboxService) store(actor Actor) *store.AgentInboxStore {
	return store.NewAgentInboxStore(s.db, store.AgentInboxStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func mapInboxStoreError(err error) error {
	if errors.Is(err, store.ErrReferenceViolation) {
		return notFound("agent, account or topic not found")
	}
	if errors.Is(err, store.ErrNotFound) {
		return notFound("inbox message not found")
	}
	return mapStoreError("agent inbox", err)
}

// DeliverInboxMessage inserts one inbox item idempotently on
// (source_type, source_id). When the source already exists in the caller's
// scope, the existing row is returned with created=false; a source owned by
// another scope surfaces a conflict without leaking its row.
func (s *AgentInboxService) DeliverInboxMessage(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentInboxMessageInput,
) (*store.AgentInboxMessageRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	if err := core.ValidateInboxDeliverFields(
		input.AgentID, input.SourceType, input.SourceID, input.Sender,
	); err != nil {
		return nil, false, validationError(err)
	}
	inbox := s.store(normalized)
	rec, err := inbox.Create(ctx, input)
	if err == nil {
		return rec, true, nil
	}
	if !errors.Is(err, store.ErrInboxSourceConflict) {
		return nil, false, mapInboxStoreError(err)
	}
	existing, findErr := inbox.FindBySource(ctx, input.SourceType, input.SourceID)
	if findErr == nil {
		return existing, false, nil
	}
	if errors.Is(findErr, store.ErrNotFound) {
		return nil, false, conflict("inbox source already exists outside caller scope")
	}
	return nil, false, mapInboxStoreError(findErr)
}

// GetInboxMessage returns one visible inbox message.
func (s *AgentInboxService) GetInboxMessage(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentInboxMessageRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).GetByID(ctx, id)
	if err != nil {
		return nil, mapInboxStoreError(err)
	}
	return rec, nil
}

// ListInboxMessages lists visible inbox messages newest-first. The page size
// defaults to 20 and is validated in 1..100; one extra row is fetched to
// compute the next keyset cursor.
func (s *AgentInboxService) ListInboxMessages(
	ctx context.Context,
	actor Actor,
	params store.ListAgentInboxMessagesParams,
) ([]*store.AgentInboxMessageRecord, *store.AgentInboxCursor, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, nil, err
	}
	limit, err := core.ValidateInboxListLimit(params.Limit)
	if err != nil {
		return nil, nil, validationError(err)
	}
	params.Limit = limit + 1
	rows, err := s.store(normalized).List(ctx, params)
	if err != nil {
		return nil, nil, mapInboxStoreError(err)
	}
	if len(rows) <= limit {
		return rows, nil, nil
	}
	items := rows[:limit]
	last := items[len(items)-1]
	cursor := &store.AgentInboxCursor{ID: last.ID, ReceivedAt: last.ReceivedAt}
	return items, cursor, nil
}

// UpdateInboxMessage patches one visible inbox message.
func (s *AgentInboxService) UpdateInboxMessage(
	ctx context.Context,
	actor Actor,
	id string,
	update store.AgentInboxMessageUpdate,
) (*store.AgentInboxMessageRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).Update(ctx, id, update)
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) &&
			update.TopicID.Set && update.TopicID.Value != nil {
			return nil, notFound("topic not found")
		}
		return nil, mapInboxStoreError(err)
	}
	return rec, nil
}

// DeleteInboxMessage hard-deletes one visible inbox message. Missing or
// out-of-scope ids return deleted=false without error.
func (s *AgentInboxService) DeleteInboxMessage(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	if err := s.store(normalized).Delete(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, mapInboxStoreError(err)
	}
	return true, nil
}

// MarkInboxMessagesRead marks up to 200 visible messages read.
func (s *AgentInboxService) MarkInboxMessagesRead(
	ctx context.Context,
	actor Actor,
	ids []string,
) (int64, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, badRequest("at least one id is required")
	}
	if len(ids) > core.MaxInboxMarkReadIDs {
		return 0, badRequest("at most 200 ids are allowed")
	}
	count, err := s.store(normalized).MarkRead(ctx, ids)
	if err != nil {
		return 0, mapInboxStoreError(err)
	}
	return count, nil
}

// MarkAgentInboxRead marks every unread visible message for an agent read.
func (s *AgentInboxService) MarkAgentInboxRead(
	ctx context.Context,
	actor Actor,
	agentID string,
	accountID *string,
) (int64, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return 0, err
	}
	count, err := s.store(normalized).MarkAllRead(ctx, agentID, accountID)
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return 0, notFound("agent not found")
		}
		return 0, mapInboxStoreError(err)
	}
	return count, nil
}

// CountUnreadInboxMessages counts unread visible messages for an agent.
func (s *AgentInboxService) CountUnreadInboxMessages(
	ctx context.Context,
	actor Actor,
	agentID string,
	accountID *string,
) (int64, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return 0, err
	}
	count, err := s.store(normalized).CountUnread(ctx, agentID, accountID)
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return 0, notFound("agent not found")
		}
		return 0, mapInboxStoreError(err)
	}
	return count, nil
}
