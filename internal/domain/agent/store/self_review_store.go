package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const nightlySelfReviewTrigger = "agent-signal:nightly-review"

// SelfReviewProposalRecord is one unresolved Daily Brief that carries a
// self-review proposal in its namespaced metadata.
type SelfReviewProposalRecord struct {
	BriefID   string
	AgentID   string
	Title     string
	Summary   string
	Metadata  map[string]any
	Proposal  map[string]any
	Trigger   string
	CreatedAt time.Time
}

// SelfReviewProposalStore persists Agent Signal self-review proposals in the
// frozen public.briefs table (trigger agent-signal:nightly-review) with the
// proposal at metadata.agentSignal.nightlySelfReview.selfReviewProposal.
type SelfReviewProposalStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewSelfReviewProposalStore creates a per-request proposal store.
func NewSelfReviewProposalStore(
	db *sql.DB,
	opts AgentStoreOptions,
) *SelfReviewProposalStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &SelfReviewProposalStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *SelfReviewProposalStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func (s *SelfReviewProposalStore) scopeConditions(b *queryBuilder) []string {
	if s.workspaceID == "" {
		return []string{
			"user_id = " + b.add(s.userID),
			"workspace_id IS NULL",
		}
	}
	return []string{
		"user_id = " + b.add(s.userID),
		"workspace_id = " + b.add(s.workspaceID),
	}
}

func extractSelfReviewProposal(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}
	agentSignal, ok := metadata["agentSignal"].(map[string]any)
	if !ok {
		return nil
	}
	nightly, ok := agentSignal["nightlySelfReview"].(map[string]any)
	if !ok {
		return nil
	}
	proposal, ok := nightly["selfReviewProposal"].(map[string]any)
	if !ok {
		return nil
	}
	return proposal
}

func withSelfReviewProposal(metadata map[string]any, proposal map[string]any) map[string]any {
	out := make(map[string]any, len(metadata)+1)
	for key, value := range metadata {
		out[key] = value
	}
	agentSignal := map[string]any{}
	if existing, ok := out["agentSignal"].(map[string]any); ok {
		for key, value := range existing {
			agentSignal[key] = value
		}
	}
	nightly := map[string]any{}
	if existing, ok := agentSignal["nightlySelfReview"].(map[string]any); ok {
		for key, value := range existing {
			nightly[key] = value
		}
	}
	nightly["selfReviewProposal"] = proposal
	agentSignal["nightlySelfReview"] = nightly
	out["agentSignal"] = agentSignal
	return out
}

func scanSelfReviewProposal(row rowScanner) (*SelfReviewProposalRecord, error) {
	var (
		rec         SelfReviewProposalRecord
		metadataRaw []byte
	)
	if err := row.Scan(
		&rec.BriefID, &rec.AgentID, &rec.Title, &rec.Summary,
		&rec.Trigger, &metadataRaw, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	if len(metadataRaw) > 0 {
		decoded, err := decodeJSONObject(metadataRaw)
		if err != nil {
			return nil, err
		}
		rec.Metadata = decoded
	}
	rec.Proposal = extractSelfReviewProposal(rec.Metadata)
	return &rec, nil
}

// ListUnresolved returns unresolved nightly-review briefs with a proposal for
// one agent, newest first.
func (s *SelfReviewProposalStore) ListUnresolved(
	ctx context.Context,
	agentID string,
	limit int,
) ([]*SelfReviewProposalRecord, error) {
	const op = "list self-review proposals"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, invalidInputError(op, "agent id is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	b := &queryBuilder{}
	conditions := append(s.scopeConditions(b), []string{
		"agent_id = " + b.add(agentID),
		"trigger = " + b.add(nightlySelfReviewTrigger),
		"resolved_at IS NULL",
	}...)
	query := fmt.Sprintf(`
		SELECT id, COALESCE(agent_id, ''), title, summary, COALESCE(trigger, ''),
			metadata, created_at
		FROM briefs
		WHERE %s
		ORDER BY created_at DESC, id DESC
		LIMIT %d`, strings.Join(conditions, " AND "), limit)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]*SelfReviewProposalRecord, 0)
	for rows.Next() {
		rec, scanErr := scanSelfReviewProposal(rows)
		if scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		if rec.Proposal == nil {
			continue
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return records, nil
}

// Find returns one unresolved proposal by brief id or proposal key.
func (s *SelfReviewProposalStore) Find(
	ctx context.Context,
	agentID, proposalID, proposalKey string,
) (*SelfReviewProposalRecord, error) {
	records, err := s.ListUnresolved(ctx, agentID, 20)
	if err != nil {
		return nil, err
	}
	for _, rec := range records {
		if proposalID != "" && rec.BriefID == proposalID {
			return rec, nil
		}
		if proposalKey != "" {
			if key, _ := rec.Proposal["proposalKey"].(string); key == proposalKey {
				return rec, nil
			}
		}
	}
	return nil, ErrNotFound
}

// Create inserts one unresolved nightly-review proposal brief.
func (s *SelfReviewProposalStore) Create(
	ctx context.Context,
	agentID, title, summary string,
	proposal map[string]any,
) (*SelfReviewProposalRecord, error) {
	const op = "create self-review proposal"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, invalidInputError(op, "agent id is required")
	}
	if proposal == nil {
		return nil, invalidInputError(op, "proposal is required")
	}
	if strings.TrimSpace(title) == "" {
		title = "Self-review proposal"
	}
	id, err := kernel.NewPrefixedID(kernel.NamespaceBriefs)
	if err != nil {
		return nil, err
	}
	metadata := withSelfReviewProposal(map[string]any{}, proposal)
	metadataArg, err := encodeJSONObjectArg(metadata)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO briefs (
			id, user_id, workspace_id, agent_id, type, priority, title,
			summary, trigger, metadata, created_at
		) VALUES ($1, $2, $3, $4, 'decision', 'info', $5, $6, $7, $8::jsonb, $9)`,
		id.String(), s.userID, workspaceArg, agentID, title, summary,
		nightlySelfReviewTrigger, metadataArg, now,
	); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return &SelfReviewProposalRecord{
		BriefID:   id.String(),
		AgentID:   agentID,
		Title:     title,
		Summary:   summary,
		Metadata:  metadata,
		Proposal:  proposal,
		Trigger:   nightlySelfReviewTrigger,
		CreatedAt: now,
	}, nil
}

// Update replaces the proposal payload of one unresolved brief in the caller's
// scope, preserving unrelated metadata.
func (s *SelfReviewProposalStore) Update(
	ctx context.Context,
	briefID string,
	proposal map[string]any,
) (*SelfReviewProposalRecord, error) {
	const op = "update self-review proposal"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	briefID = strings.TrimSpace(briefID)
	if briefID == "" {
		return nil, invalidInputError(op, "brief id is required")
	}
	b := &queryBuilder{}
	conditions := append(s.scopeConditions(b), []string{
		"id = " + b.add(briefID),
		"resolved_at IS NULL",
	}...)
	var metadataRaw []byte
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT metadata FROM briefs WHERE %s LIMIT 1`, strings.Join(conditions, " AND "),
	), b.args...).Scan(&metadataRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, mapDBError(op, ctx, err)
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	metadata = withSelfReviewProposal(metadata, proposal)
	metadataArg, err := encodeJSONObjectArg(metadata)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	b = &queryBuilder{}
	setArg := b.add(metadataArg)
	conditions = append(s.scopeConditions(b), "id = "+b.add(briefID), "resolved_at IS NULL")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`UPDATE briefs SET metadata = %s::jsonb WHERE %s`,
		setArg, strings.Join(conditions, " AND "),
	), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if affected, affErr := result.RowsAffected(); affErr == nil && affected == 0 {
		return nil, ErrNotFound
	}
	rec, err := scanSelfReviewProposal(s.db.QueryRowContext(ctx, `
		SELECT id, COALESCE(agent_id, ''), title, summary, COALESCE(trigger, ''),
			metadata, created_at
		FROM briefs WHERE id = $1`, briefID))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}
