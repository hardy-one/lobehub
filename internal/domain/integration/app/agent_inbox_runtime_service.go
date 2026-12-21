package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

const (
	// DefaultInboxWakeQuotaPerAccount mirrors INBOUND_WAKE_LIMITS.perAccount.
	DefaultInboxWakeQuotaPerAccount = int64(30)
	// DefaultInboxWakeQuotaPerSender mirrors INBOUND_WAKE_LIMITS.perSender.
	DefaultInboxWakeQuotaPerSender = int64(5)
	// DefaultInboxWakeQuotaWindow mirrors INBOUND_WAKE_LIMITS.windowMs.
	DefaultInboxWakeQuotaWindow = time.Hour
	// DefaultInboxDigestLimit mirrors DIGEST_BATCH_LIMIT.
	DefaultInboxDigestLimit = 30
	// DefaultInboxDigestLookback mirrors DIGEST_LOOKBACK_MS (3 days).
	DefaultInboxDigestLookback = 72 * time.Hour
	maxInboxDigestLimit        = 200
)

// InboxWakeQuota reports the recent delivery counts and the quota verdict for
// one agent inbox account and optional sender.
type InboxWakeQuota struct {
	AccountCount    int64
	SenderCount     int64
	PerAccountLimit int64
	PerSenderLimit  int64
	Window          time.Duration
	OverBudget      bool
}

// GetInboxEntry returns one visible inbox item joined with mail content.
func (s *AgentInboxService) GetInboxEntry(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentInboxEntryRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).GetEntry(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("inbox message not found")
	}
	if err != nil {
		return nil, mapInboxStoreError(err)
	}
	return rec, nil
}

// ListInboxEntries lists visible entries joined with mail content newest-first.
func (s *AgentInboxService) ListInboxEntries(
	ctx context.Context,
	actor Actor,
	params store.ListAgentInboxMessagesParams,
) ([]*store.AgentInboxEntryRecord, *store.AgentInboxCursor, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, nil, err
	}
	limit, err := core.ValidateInboxListLimit(params.Limit)
	if err != nil {
		return nil, nil, validationError(err)
	}
	params.Limit = limit + 1
	rows, err := s.store(normalized).ListEntries(ctx, params)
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

// ClaimInboxWake atomically claims one unread inbox item for a wake run.
func (s *AgentInboxService) ClaimInboxWake(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	claimed, err := s.store(normalized).ClaimWake(ctx, id)
	if err != nil {
		return false, mapInboxStoreError(err)
	}
	return claimed, nil
}

// ReleaseInboxWake clears a wake claim lease so a provider retry can wake it.
func (s *AgentInboxService) ReleaseInboxWake(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	released, err := s.store(normalized).ReleaseWake(ctx, id)
	if err != nil {
		return false, mapInboxStoreError(err)
	}
	return released, nil
}

// MarkInboxWoken records that a wake run started for one item, marking it read
// and optionally storing the run's topic.
func (s *AgentInboxService) MarkInboxWoken(
	ctx context.Context,
	actor Actor,
	id string,
	topicID *string,
) (*store.AgentInboxMessageRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).MarkWoken(ctx, id, topicID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("inbox message not found")
	}
	if err != nil {
		return nil, mapInboxStoreError(err)
	}
	return rec, nil
}

// ClaimInboxDigest claims one account's deferred-for-digest mail entries and
// returns them oldest-first with joined content.
func (s *AgentInboxService) ClaimInboxDigest(
	ctx context.Context,
	actor Actor,
	accountID string,
	limit int,
	since *time.Time,
) ([]*store.AgentInboxEntryRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultInboxDigestLimit
	}
	if limit > maxInboxDigestLimit {
		return nil, badRequest("limit must be between 1 and 200")
	}
	windowSince := s.now().Add(-DefaultInboxDigestLookback)
	if since != nil && !since.IsZero() {
		windowSince = *since
	}
	ids, err := s.store(normalized).ClaimDigest(ctx, accountID, limit, windowSince)
	if err != nil {
		return nil, mapInboxStoreError(err)
	}
	if len(ids) == 0 {
		return []*store.AgentInboxEntryRecord{}, nil
	}
	entries, err := s.store(normalized).ListEntriesByIDs(ctx, ids)
	if err != nil {
		return nil, mapInboxStoreError(err)
	}
	return entries, nil
}

// CheckInboxWakeQuota evaluates the baseline hourly wake budget:
// 30 deliveries per account and 5 per (account, sender) per hour.
func (s *AgentInboxService) CheckInboxWakeQuota(
	ctx context.Context,
	actor Actor,
	accountID string,
	from *string,
) (*InboxWakeQuota, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, badRequest("account id is required")
	}
	since := s.now().Add(-DefaultInboxWakeQuotaWindow)
	var sender *string
	if from != nil && strings.TrimSpace(*from) != "" {
		trimmed := strings.TrimSpace(*from)
		sender = &trimmed
	}
	accountCount, err := s.store(normalized).CountRecent(ctx, accountID, nil, since)
	if err != nil {
		return nil, mapInboxStoreError(err)
	}
	senderCount := int64(0)
	if sender != nil {
		senderCount, err = s.store(normalized).CountRecent(ctx, accountID, sender, since)
		if err != nil {
			return nil, mapInboxStoreError(err)
		}
	}
	return &InboxWakeQuota{
		AccountCount:    accountCount,
		SenderCount:     senderCount,
		PerAccountLimit: DefaultInboxWakeQuotaPerAccount,
		PerSenderLimit:  DefaultInboxWakeQuotaPerSender,
		Window:          DefaultInboxWakeQuotaWindow,
		OverBudget:      senderCount > DefaultInboxWakeQuotaPerSender || accountCount > DefaultInboxWakeQuotaPerAccount,
	}, nil
}

// MarkInboxWaitConsumed records that a wait in operationID returned one item.
func (s *AgentInboxService) MarkInboxWaitConsumed(
	ctx context.Context,
	actor Actor,
	id, operationID string,
) (bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	updated, err := s.store(normalized).MarkWaitConsumed(ctx, id, operationID)
	if err != nil {
		return false, mapInboxStoreError(err)
	}
	return updated, nil
}
