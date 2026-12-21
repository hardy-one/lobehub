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

// ThreadStore is the PostgreSQL store for public.threads. It is immutable after
// construction and safe for concurrent use; construct one per request so UserID,
// WorkspaceID and IncludeShareVisitor never leak across requests.
type ThreadStore struct {
	db                  *sql.DB
	userID              string
	workspaceID         string
	includeShareVisitor bool
	now                 func() time.Time
}

// NewThreadStore creates a per-request thread store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewThreadStore(db *sql.DB, opts ThreadStoreOptions) *ThreadStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ThreadStore{
		db:                  db,
		userID:              opts.UserID,
		workspaceID:         normalizeWorkspaceID(opts.WorkspaceID),
		includeShareVisitor: opts.IncludeShareVisitor,
		now:                 now,
	}
}

func validateThreadType(op, value string) error {
	if !core.IsValidThreadType(value) {
		return invalidInputError(op, "thread type is not a known type")
	}
	return nil
}

func validateThreadStatus(op string, value *string) error {
	if value != nil && !core.IsValidThreadStatus(*value) {
		return invalidInputError(op, "thread status is not a known status")
	}
	return nil
}

func (s *ThreadStore) insertThread(
	ctx context.Context,
	q dbTX,
	op string,
	input CreateThreadInput,
	now time.Time,
) (*ThreadRecord, error) {
	if err := validateThreadType(op, input.Type); err != nil {
		return nil, err
	}
	status, ok := core.DefaultThreadStatus(input.Status)
	if !ok {
		return nil, invalidInputError(op, "thread status is not a known status")
	}

	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := kernel.NewPrefixedIDSize(kernel.NamespaceThreads, 16)
		if err != nil {
			return nil, fmt.Errorf("conversation/store: %s: generate thread id: %w", op, err)
		}
		id = generated.String()
	}

	topicID := strings.TrimSpace(input.TopicID)
	if topicID == "" {
		return nil, invalidInputError(op, "topic id is required")
	}
	sourceMessageID := normalizeThreadRef(input.SourceMessageID)
	parentThreadID := normalizeThreadRef(input.ParentThreadID)
	agentID := normalizeThreadRef(input.AgentID)
	groupID := normalizeThreadRef(input.GroupID)
	if parentThreadID != nil && *parentThreadID == id {
		return nil, invalidInputError(op, "thread cannot be its own parent")
	}

	if err := s.validateThreadReferences(ctx, q, op, threadReferences{
		TopicID:         &topicID,
		SourceMessageID: sourceMessageID,
		ParentThreadID:  parentThreadID,
		AgentID:         agentID,
		GroupID:         groupID,
	}); err != nil {
		return nil, err
	}

	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	editorDataArg, err := encodeJSONValueArg(input.EditorData)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}

	workspaceID := any(nil)
	if s.workspaceID != "" {
		workspaceID = s.workspaceID
	}

	row := q.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO threads (
			id, title, type, status, topic_id, source_message_id,
			parent_thread_id, user_id, last_active_at, accessed_at, created_at,
			updated_at, client_id, content, editor_data, agent_id, group_id,
			metadata, workspace_id
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $9, $9,
			$9, $10, $11, $12::jsonb, $13, $14,
			$15::jsonb, $16
		) RETURNING %s`, threadColumns),
		id,
		nullableStringArg(input.Title),
		input.Type,
		status,
		topicID,
		nullableStringArg(sourceMessageID),
		nullableStringArg(parentThreadID),
		s.userID,
		now,
		nullableStringArg(input.ClientID),
		nullableStringArg(input.Content),
		editorDataArg,
		nullableStringArg(agentID),
		nullableStringArg(groupID),
		metadataArg,
		workspaceID,
	)
	rec, err := scanThread(row)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Create inserts one thread row with the store's user/workspace payload, a
// generated thd_<16> id when input.ID is empty, the default active status when
// input.Status is nil, and the store clock for created_at/updated_at/
// accessed_at/last_active_at. Referenced topic, source message, parent thread,
// agent and group must exist in caller scope.
func (s *ThreadStore) Create(ctx context.Context, input CreateThreadInput) (*ThreadRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create thread", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("create thread", "user id is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create thread transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := s.insertThread(ctx, tx, "create thread", input, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create thread", ctx, err)
	}
	return rec, nil
}

// FindByID returns the visible live thread in caller scope, or (nil, nil) when
// the id is missing, belongs to another user/workspace, is soft-deleted or its
// parent topic is invisible.
func (s *ThreadStore) FindByID(ctx context.Context, id string) (*ThreadRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find thread by id", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.threadOwnershipSQL(b)
	query := fmt.Sprintf(`SELECT %s FROM threads WHERE threads.id = %s AND %s LIMIT 1`,
		threadColumns, idExpr, scope)
	rec, err := scanThread(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find thread by id", ctx, err)
	}
	return rec, nil
}

// Update applies patch to the visible live thread and returns the new row, or
// (nil, nil) when no visible row matched. updated_at is always advanced to the
// store clock, including for an empty patch, matching ThreadModel.update.
func (s *ThreadStore) Update(
	ctx context.Context,
	id string,
	patch ThreadUpdate,
) (*ThreadRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update thread", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	if patch.Type.Set {
		if patch.Type.Value == nil {
			return nil, invalidInputError("update thread", "thread type cannot be cleared")
		}
		if err := validateThreadType("update thread", *patch.Type.Value); err != nil {
			return nil, err
		}
	}
	if patch.Status.Set {
		if err := validateThreadStatus("update thread", patch.Status.Value); err != nil {
			return nil, err
		}
	}
	if patch.ParentThreadID.Set && patch.ParentThreadID.Value != nil &&
		*patch.ParentThreadID.Value == id {
		return nil, invalidInputError("update thread", "thread cannot be its own parent")
	}

	var refs threadReferences
	if patch.SourceMessageID.Set {
		refs.SourceMessageID = patch.SourceMessageID.Value
	}
	if patch.ParentThreadID.Set {
		refs.ParentThreadID = patch.ParentThreadID.Value
	}
	if patch.AgentID.Set {
		refs.AgentID = patch.AgentID.Value
	}
	if patch.GroupID.Set {
		refs.GroupID = patch.GroupID.Value
	}

	b := &queryBuilder{}
	sets := make([]string, 0, 12)
	addSet := func(column string, value any) {
		sets = append(sets, fmt.Sprintf("%s = %s", column, b.add(value)))
	}

	if patch.Title.Set {
		addSet("title", nullableStringArg(patch.Title.Value))
	}
	if patch.Content.Set {
		addSet("content", nullableStringArg(patch.Content.Value))
	}
	if patch.EditorData.Set {
		encoded, err := encodeJSONValueArg(patch.EditorData.Value)
		if err != nil {
			return nil, invalidInputError("update thread", err.Error())
		}
		sets = append(sets, "editor_data = "+b.add(encoded)+"::jsonb")
	}
	if patch.Type.Set {
		addSet("type", nullableStringArg(patch.Type.Value))
	}
	if patch.Status.Set {
		addSet("status", nullableStringArg(patch.Status.Value))
	}
	if patch.SourceMessageID.Set {
		addSet("source_message_id", nullableStringArg(patch.SourceMessageID.Value))
	}
	if patch.ParentThreadID.Set {
		addSet("parent_thread_id", nullableStringArg(patch.ParentThreadID.Value))
	}
	if patch.ClientID.Set {
		addSet("client_id", nullableStringArg(patch.ClientID.Value))
	}
	if patch.AgentID.Set {
		addSet("agent_id", nullableStringArg(patch.AgentID.Value))
	}
	if patch.GroupID.Set {
		addSet("group_id", nullableStringArg(patch.GroupID.Value))
	}
	if patch.Metadata.Set {
		encoded, err := encodeJSONObjectArg(patch.Metadata.Value)
		if err != nil {
			return nil, invalidInputError("update thread", err.Error())
		}
		sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	idExpr := b.add(id)
	scope := s.threadOwnershipSQL(b)
	query := fmt.Sprintf(`UPDATE threads SET %s WHERE threads.id = %s AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, scope, threadColumns)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update thread transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if refs.SourceMessageID != nil || refs.ParentThreadID != nil ||
		refs.AgentID != nil || refs.GroupID != nil {
		if err := s.validateThreadReferences(ctx, tx, "update thread", refs); err != nil {
			return nil, err
		}
	}
	rec, err := scanThread(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update thread", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update thread", ctx, err)
	}
	return rec, nil
}
