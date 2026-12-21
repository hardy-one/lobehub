package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// AgentMailServiceOption customizes an AgentMailService.
type AgentMailServiceOption func(*AgentMailService)

// WithAgentMailClock overrides the clock used for persisted timestamps.
func WithAgentMailClock(now func() time.Time) AgentMailServiceOption {
	return func(s *AgentMailService) {
		if now != nil {
			s.now = now
		}
	}
}

// AgentMailService implements scoped agent mail recording, reads, read
// receipts, mailboxes, threads and deletion.
type AgentMailService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewAgentMailService creates the agent mail service.
func NewAgentMailService(db *sql.DB, opts ...AgentMailServiceOption) *AgentMailService {
	s := &AgentMailService{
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

func (s *AgentMailService) store(actor Actor) *store.AgentMailStore {
	return store.NewAgentMailStore(s.db, store.AgentMailStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func mapAgentMailStoreError(err error) error {
	if errors.Is(err, store.ErrReferenceViolation) {
		return notFound("agent, account or signal not found")
	}
	if errors.Is(err, store.ErrNotFound) {
		return notFound("agent mail not found")
	}
	return mapStoreError("agent mail", err)
}

// RecordAgentMail records one provider message idempotently on
// (account_id, provider_message_id). When the message already exists in the
// caller's scope, the stored row is returned with created=false; a message
// owned by another scope surfaces a conflict without leaking its row.
func (s *AgentMailService) RecordAgentMail(
	ctx context.Context,
	actor Actor,
	input store.RecordAgentMailInput,
) (*store.AgentMailRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	if err := core.ValidateAgentMailRecordFields(
		input.AgentID, input.AccountID, input.Direction, input.Provider,
		input.ProviderMessageID, input.FromAddress, input.DeliveredAt,
	); err != nil {
		return nil, false, validationError(err)
	}
	rec, created, err := s.store(normalized).Record(ctx, input)
	if err == nil {
		return rec, created, nil
	}
	if errors.Is(err, store.ErrAgentMailConflict) {
		return nil, false, conflict("agent mail provider message already recorded")
	}
	return nil, false, mapAgentMailStoreError(err)
}

// GetAgentMail returns one visible mail row.
func (s *AgentMailService) GetAgentMail(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentMailRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).GetByID(ctx, id)
	if err != nil {
		return nil, mapAgentMailStoreError(err)
	}
	return rec, nil
}

// ListAgentMails lists visible mail rows newest-first. The page size defaults
// to 20 and is validated in 1..100; one extra row is fetched to compute the
// next keyset cursor.
func (s *AgentMailService) ListAgentMails(
	ctx context.Context,
	actor Actor,
	params store.ListAgentMailsParams,
) ([]*store.AgentMailRecord, *store.AgentMailCursor, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, nil, err
	}
	limit, err := core.ValidateAgentMailListLimit(params.Limit)
	if err != nil {
		return nil, nil, validationError(err)
	}
	if err := core.ValidateAgentMailOptionalDirection(params.Direction); err != nil {
		return nil, nil, validationError(err)
	}
	params.Limit = limit + 1
	rows, err := s.store(normalized).List(ctx, params)
	if err != nil {
		return nil, nil, mapAgentMailStoreError(err)
	}
	if len(rows) <= limit {
		return rows, nil, nil
	}
	items := rows[:limit]
	last := items[len(items)-1]
	cursor := &store.AgentMailCursor{ID: last.ID, DeliveredAt: last.DeliveredAt}
	return items, cursor, nil
}

// ListAgentMailThread lists one visible account's thread oldest-first.
func (s *AgentMailService) ListAgentMailThread(
	ctx context.Context,
	actor Actor,
	accountID, threadKey string,
) ([]*store.AgentMailRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateAgentMailThreadKey(accountID, threadKey); err != nil {
		return nil, validationError(err)
	}
	rows, err := s.store(normalized).ListThread(ctx, accountID, threadKey)
	if err != nil {
		return nil, mapAgentMailStoreError(err)
	}
	return rows, nil
}

// ListAgentMailboxes lists visible mail-capable agent accounts with derived
// message and thread counts.
func (s *AgentMailService) ListAgentMailboxes(
	ctx context.Context,
	actor Actor,
	agentID *string,
) ([]*store.AgentMailboxRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rows, err := s.store(normalized).ListMailboxes(
		ctx, store.ListAgentMailboxesParams{AgentID: agentID},
	)
	if err != nil {
		return nil, mapAgentMailStoreError(err)
	}
	return rows, nil
}

// MarkAgentMailRead touches accessed_at for one visible mail row as its read
// receipt.
func (s *AgentMailService) MarkAgentMailRead(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentMailRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).MarkRead(ctx, id)
	if err != nil {
		return nil, mapAgentMailStoreError(err)
	}
	return rec, nil
}

// DeleteAgentMail hard-deletes one visible mail row. Missing or out-of-scope
// ids return deleted=false without error.
func (s *AgentMailService) DeleteAgentMail(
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
		return false, mapAgentMailStoreError(err)
	}
	return true, nil
}
