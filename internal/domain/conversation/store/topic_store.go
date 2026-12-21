package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// TopicStore is the PostgreSQL store for public.topics. It is immutable after
// construction and safe for concurrent use; construct one per request so
// UserID, WorkspaceID and IncludeShareVisitor never leak across requests.
type TopicStore struct {
	db                  *sql.DB
	userID              string
	workspaceID         string
	includeShareVisitor bool
	now                 func() time.Time
}

// NewTopicStore creates a per-request topic store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewTopicStore(db *sql.DB, opts TopicStoreOptions) *TopicStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TopicStore{
		db:                  db,
		userID:              opts.UserID,
		workspaceID:         normalizeWorkspaceID(opts.WorkspaceID),
		includeShareVisitor: opts.IncludeShareVisitor,
		now:                 now,
	}
}

func normalizeCreateReference(value *string) *string {
	if value == nil {
		return nil
	}
	if strings.TrimSpace(*value) == "" {
		return nil
	}
	v := *value
	return &v
}

func validateStatus(op string, status *string) error {
	if status != nil && !core.IsValidTopicStatus(*status) {
		return invalidInputError(op, "topic status is not a known status")
	}
	return nil
}

func validateVisibility(op string, visibility *string) error {
	if visibility != nil && !core.IsValidTopicVisibility(*visibility) {
		return invalidInputError(op, "topic visibility must be private or public")
	}
	return nil
}

func (s *TopicStore) insertTopic(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	input CreateTopicInput,
	now time.Time,
) (*TopicRecord, error) {
	id := input.ID
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceTopics)
		if err != nil {
			return nil, fmt.Errorf("conversation/store: %s: generate topic id: %w", op, err)
		}
		id = generated.String()
	}

	sessionID := normalizeCreateReference(input.SessionID)
	agentID := normalizeCreateReference(input.AgentID)
	groupID := normalizeCreateReference(input.GroupID)
	if err := s.validateReferences(ctx, tx, op, topicReferences{
		SessionID: sessionID,
		AgentID:   agentID,
		GroupID:   groupID,
	}); err != nil {
		return nil, err
	}

	favorite := false
	if input.Favorite != nil {
		favorite = *input.Favorite
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	editorDataArg, err := encodeJSONValueArg(input.EditorData)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	costArg, err := encodeJSONObjectArg(input.Cost)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	usageArg, err := encodeJSONObjectArg(input.Usage)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}

	workspaceID := any(nil)
	if s.workspaceID != "" {
		workspaceID = s.workspaceID
	}

	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO topics (
			id, session_id, user_id, favorite, title, created_at, updated_at,
			client_id, accessed_at, history_summary, metadata, group_id,
			content, editor_data, agent_id, trigger, mode, description, status,
			completed_at, total_cost, total_input_tokens, total_output_tokens,
			total_tokens, cost, usage, model, provider, sender_id, workspace_id,
			project_id, project_working_directory_id, visibility
		) VALUES (
			$1, $2, $3, $4, $5, $6, $6,
			$7, $6, $8, $9::jsonb, $10,
			$11, $12::jsonb, $13, $14, $15, $16, $17,
			$18, $19, $20, $21,
			$22, $23::jsonb, $24::jsonb, $25, $26, $27, $28,
			$29, $30::text::uuid, $31
		) RETURNING %s`, topicColumns),
		id,
		nullableStringArg(sessionID),
		s.userID,
		favorite,
		nullableStringArg(input.Title),
		now,
		nullableStringArg(input.ClientID),
		nullableStringArg(input.HistorySummary),
		metadataArg,
		nullableStringArg(groupID),
		nullableStringArg(input.Content),
		editorDataArg,
		nullableStringArg(agentID),
		nullableStringArg(input.Trigger),
		nullableStringArg(input.Mode),
		nullableStringArg(input.Description),
		nullableStringArg(input.Status),
		nullableTimeArg(input.CompletedAt),
		nullableFloatArg(input.TotalCost),
		nullableIntArg(input.TotalInputTokens),
		nullableIntArg(input.TotalOutputTokens),
		nullableIntArg(input.TotalTokens),
		costArg,
		usageArg,
		nullableStringArg(input.Model),
		nullableStringArg(input.Provider),
		nullableStringArg(input.SenderID),
		workspaceID,
		nullableStringArg(input.ProjectID),
		nullableStringArg(input.ProjectWorkingDirectoryID),
		nullableStringArg(input.Visibility),
	)
	rec, err := scanTopic(row)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := enqueueTopicInsertTx(ctx, tx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// Create inserts one topic row with the store's user/workspace payload, a
// generated tpc_<12> id when input.ID is empty, and the store clock for
// created_at, updated_at and accessed_at. Referenced sessions, agents and
// groups must exist in the caller's scope; NULL/empty references are stored as
// SQL NULL, matching TopicModel.create's `|| null` normalization.
func (s *TopicStore) Create(ctx context.Context, input CreateTopicInput) (*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create topic", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("create topic", "user id is required")
	}
	if err := validateStatus("create topic", input.Status); err != nil {
		return nil, err
	}
	if err := validateVisibility("create topic", input.Visibility); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create topic transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := s.insertTopic(ctx, tx, "create topic", input, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create topic", ctx, err)
	}
	return rec, nil
}

// BatchCreate inserts every input in one transaction, preserving input order.
// The baseline TopicModel.batchInsert writes only a subset of columns; this
// native batch path preserves all CreateTopicInput fields and uses the same
// reference validation as Create.
func (s *TopicStore) BatchCreate(
	ctx context.Context,
	inputs []CreateTopicInput,
) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("batch create topics", ctx); err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return []*TopicRecord{}, nil
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("batch create topics", "user id is required")
	}
	for _, input := range inputs {
		if err := validateStatus("batch create topics", input.Status); err != nil {
			return nil, err
		}
		if err := validateVisibility("batch create topics", input.Visibility); err != nil {
			return nil, err
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin batch create topics transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	records := make([]*TopicRecord, 0, len(inputs))
	now := s.now()
	for _, input := range inputs {
		rec, err := s.insertTopic(ctx, tx, "batch create topics", input, now)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit batch create topics", ctx, err)
	}
	return records, nil
}

// FindByID returns the live topic in the caller's ownership scope, or
// (nil, nil) when the id does not exist, belongs to another user/workspace,
// is another member's private/owner row, is soft-deleted, or is an
// agent-share visitor topic excluded by the default scope.
func (s *TopicStore) FindByID(ctx context.Context, id string) (*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find topic by id", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.ownershipSQL(b)
	query := fmt.Sprintf(`SELECT %s FROM topics WHERE id = %s AND %s LIMIT 1`,
		topicColumns, idExpr, scope)
	rec, err := scanTopic(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find topic by id", ctx, err)
	}
	return rec, nil
}

// FindByIDs returns the visible live topics for ids, preserving the input
// order and returning each row at most once. Empty input returns an empty
// slice without touching the database. The baseline leaves order unspecified;
// deterministic ordering is a native extension.
func (s *TopicStore) FindByIDs(ctx context.Context, ids []string) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find topics by ids", ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*TopicRecord{}, nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}

	b := &queryBuilder{}
	placeholders := make([]string, len(unique))
	for i, id := range unique {
		placeholders[i] = b.add(id)
	}
	scope := s.ownershipSQL(b)
	query := fmt.Sprintf(`SELECT %s FROM topics WHERE id IN (%s) AND %s`,
		topicColumns, strings.Join(placeholders, ", "), scope)

	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("find topics by ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	found := make(map[string]*TopicRecord, len(unique))
	for rows.Next() {
		rec, scanErr := scanTopic(rows)
		if scanErr != nil {
			return nil, mapDBError("scan topic row", ctx, scanErr)
		}
		found[rec.ID] = rec
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic rows", ctx, err)
	}

	result := make([]*TopicRecord, 0, len(found))
	for _, id := range unique {
		if rec, ok := found[id]; ok {
			result = append(result, rec)
		}
	}
	return result, nil
}
