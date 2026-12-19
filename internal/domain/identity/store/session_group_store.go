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

// SessionGroupPublishError reports why PublishToWorkspace refused a folder.
// It unwraps to ErrSessionGroupHasPrivateChildren.
type SessionGroupPublishError struct {
	PrivateAgents     int64
	PrivateChatGroups int64
}

func (e *SessionGroupPublishError) Error() string {
	return fmt.Sprintf(
		"identity/store: session group has %d private agents and %d private chat groups",
		e.PrivateAgents, e.PrivateChatGroups,
	)
}

// Unwrap returns ErrSessionGroupHasPrivateChildren.
func (e *SessionGroupPublishError) Unwrap() error { return ErrSessionGroupHasPrivateChildren }

// SessionGroupStoreOptions configures a per-request SessionGroupStore.
type SessionGroupStoreOptions struct {
	// UserID is the authenticated caller. It scopes personal mode and the
	// caller's own private folders in workspace mode.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode.
	WorkspaceID *string
	// Clock supplies created_at/updated_at/accessed_at timestamps. Nil means
	// time.Now.
	Clock func() time.Time
}

// SessionGroupStore is the PostgreSQL store for public.session_groups, aligned
// with SessionGroupModel (packages/database/src/models/sessionGroup.ts).
type SessionGroupStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewSessionGroupStore creates a per-request session group store. A nil db is
// accepted so callers can build a store unconditionally; every operation then
// returns ErrNilDB.
func NewSessionGroupStore(db *sql.DB, opts SessionGroupStoreOptions) *SessionGroupStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &SessionGroupStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeStoreWorkspace(opts.WorkspaceID),
		now:         now,
	}
}

// ownershipPredicate mirrors buildWorkspaceWhere for session_groups: personal
// requires user_id + workspace_id NULL; workspace requires workspace_id plus
// the visibility filter (NULL/public visible to all, private/owner only to
// their creator). It always adds is_deleted IS NOT TRUE.
func (s *SessionGroupStore) ownershipPredicate(start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf(
			`session_groups.user_id = $%d
			 AND session_groups.workspace_id IS NULL
			 AND session_groups.is_deleted IS NOT TRUE`,
			start,
		), []any{s.userID}
	}
	return fmt.Sprintf(
		`session_groups.workspace_id = $%d
		 AND (session_groups.visibility IS NULL
		      OR session_groups.visibility = 'public'
		      OR (session_groups.visibility IN ('private', 'owner')
		          AND session_groups.user_id = $%d))
		 AND session_groups.is_deleted IS NOT TRUE`,
		start, start+1,
	), []any{s.workspaceID, s.userID}
}

// Create inserts a session group in the caller's workspace/personal scope and
// returns the full row.
func (s *SessionGroupStore) Create(
	ctx context.Context,
	input SessionGroupCreateInput,
) (*SessionGroupRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	id := input.ID
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceSessionGroups)
		if err != nil {
			return nil, fmt.Errorf("identity/store: generate session group id: %w", err)
		}
		id = generated.String()
	}
	visibility := "public"
	if input.Visibility != nil {
		visibility = *input.Visibility
	}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()
	query := fmt.Sprintf(`INSERT INTO session_groups (
		id, name, sort, user_id, client_id, workspace_id, visibility,
		accessed_at, created_at, updated_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	RETURNING %s`, sessionGroupColumns)
	rec, err := scanSessionGroup(s.db.QueryRowContext(ctx, query,
		id,
		input.Name,
		nullableIntArg(input.Sort),
		s.userID,
		nil,
		workspaceArg,
		visibility,
		now,
		now,
		now,
	))
	if err != nil {
		return nil, fmt.Errorf("identity/store: create session group: %w", err)
	}
	return rec, nil
}

// Delete hard-deletes a folder inside caller ownership. Foreign keys set
// sessions.group_id, agents.session_group_id and chat_groups.group_id to NULL.
func (s *SessionGroupStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{id}, scopeArgs...)
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(
			`DELETE FROM session_groups WHERE session_groups.id = $1 AND (%s)`,
			scopeSQL,
		),
		args...,
	)
	if err != nil {
		return 0, fmt.Errorf("identity/store: delete session group: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("identity/store: delete session group count: %w", err)
	}
	return affected, nil
}

// DeleteAll hard-deletes every folder inside caller ownership.
func (s *SessionGroupStore) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(1)
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM session_groups WHERE (%s)`, scopeSQL),
		scopeArgs...,
	)
	if err != nil {
		return 0, fmt.Errorf("identity/store: delete all session groups: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("identity/store: delete all session groups count: %w", err)
	}
	return affected, nil
}

// Query lists folders inside caller ownership ordered by sort ASC (NULLS
// LAST, matching PostgreSQL ASC), created_at DESC.
func (s *SessionGroupStore) Query(ctx context.Context) ([]SessionGroupRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(1)
	query := fmt.Sprintf(
		`SELECT %s FROM session_groups
		 WHERE (%s)
		 ORDER BY session_groups.sort ASC, session_groups.created_at DESC`,
		sessionGroupColumns, scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, scopeArgs...)
	if err != nil {
		return nil, fmt.Errorf("identity/store: query session groups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]SessionGroupRecord, 0)
	for rows.Next() {
		rec, scanErr := scanSessionGroup(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("identity/store: scan session group row: %w", scanErr)
		}
		result = append(result, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("identity/store: iterate session groups: %w", err)
	}
	return result, nil
}

// FindByID returns one folder inside caller ownership, or (nil, nil) when it
// does not exist, is out of scope, is private to another member, or is
// soft-deleted.
func (s *SessionGroupStore) FindByID(ctx context.Context, id string) (*SessionGroupRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := append([]any{id}, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s FROM session_groups
		 WHERE session_groups.id = $1 AND (%s)
		 LIMIT 1`,
		sessionGroupColumns, scopeSQL,
	)
	rec, err := scanSessionGroup(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("identity/store: find session group: %w", err)
	}
	return rec, nil
}

// Update renames/reorders a folder inside caller ownership. Only Name and Sort
// are patchable; updated_at is always refreshed. Returns affected row count.
func (s *SessionGroupStore) Update(
	ctx context.Context,
	id string,
	patch SessionGroupUpdate,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	args := []any{id, s.now()}
	sets := []string{"updated_at = $2"}
	if patch.Name.Set {
		args = append(args, patch.Name.Value)
		sets = append(sets, fmt.Sprintf("name = $%d", len(args)))
	}
	if patch.Sort.Set {
		args = append(args, nullableIntArg(patch.Sort.Value))
		sets = append(sets, fmt.Sprintf("sort = $%d", len(args)))
	}
	scopeSQL, scopeArgs := s.ownershipPredicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`UPDATE session_groups SET %s
		 WHERE session_groups.id = $1 AND (%s)`,
		strings.Join(sets, ", "), scopeSQL,
	)
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("identity/store: update session group: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("identity/store: update session group count: %w", err)
	}
	return affected, nil
}

// PublishToWorkspace promotes a creator-private folder to workspace-public.
// It refuses when the folder still holds a private agent or private chat group
// (no visibility mixed inside one folder). The update is one-way and
// restricted to visibility='private' rows owned by the caller.
func (s *SessionGroupStore) PublishToWorkspace(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	var privateAgents int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agents WHERE session_group_id = $1 AND visibility = 'private'`,
		id,
	).Scan(&privateAgents); err != nil {
		return 0, fmt.Errorf("identity/store: count private session group agents: %w", err)
	}
	var privateChatGroups int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM chat_groups WHERE group_id = $1 AND visibility = 'private'`,
		id,
	).Scan(&privateChatGroups); err != nil {
		return 0, fmt.Errorf("identity/store: count private session group chat groups: %w", err)
	}
	if privateAgents > 0 || privateChatGroups > 0 {
		return 0, &SessionGroupPublishError{
			PrivateAgents:     privateAgents,
			PrivateChatGroups: privateChatGroups,
		}
	}

	args := []any{id, s.now()}
	scopeSQL, scopeArgs := s.ownershipPredicate(len(args) + 1)
	next := len(args) + len(scopeArgs) + 1
	args = append(args, scopeArgs...)
	args = append(args, s.userID)
	query := fmt.Sprintf(
		`UPDATE session_groups
		 SET visibility = 'public', updated_at = $2
		 WHERE session_groups.id = $1
		 AND (%s)
		 AND session_groups.user_id = $%d
		 AND session_groups.visibility = 'private'`,
		scopeSQL, next,
	)
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("identity/store: publish session group: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("identity/store: publish session group count: %w", err)
	}
	return affected, nil
}

// UpdateOrder writes the sort value of each entry inside caller ownership in
// one transaction. Missing/out-of-scope ids are silently ignored, matching the
// baseline update loop.
func (s *SessionGroupStore) UpdateOrder(ctx context.Context, sortMap []SessionGroupSort) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if len(sortMap) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("identity/store: begin session group order transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now()
	for _, item := range sortMap {
		scopeSQL, scopeArgs := s.ownershipPredicate(4)
		args := append([]any{item.Sort, now, item.ID}, scopeArgs...)
		query := fmt.Sprintf(
			`UPDATE session_groups SET sort = $1, updated_at = $2
			 WHERE session_groups.id = $3 AND (%s)`,
			scopeSQL,
		)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("identity/store: update session group order: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("identity/store: commit session group order: %w", err)
	}
	return nil
}
