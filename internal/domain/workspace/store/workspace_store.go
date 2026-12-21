package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// WorkspaceStore is the PostgreSQL store for public.workspaces plus the
// owner membership and default team seeded by WorkspaceModel.create.
//
// It is immutable after construction and safe for concurrent use. Construct
// one per request so UserID and WorkspaceID never leak across requests.
type WorkspaceStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewWorkspaceStore creates a per-request workspace store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewWorkspaceStore(db *sql.DB, opts WorkspaceStoreOptions) *WorkspaceStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &WorkspaceStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *WorkspaceStore) ensureScope(workspaceID string) error {
	if s.workspaceID != "" && workspaceID != s.workspaceID {
		return ErrScopeMismatch
	}
	return nil
}

// Create inserts the workspace, its primary-owner membership, and its default
// team with the creator as a team member in one transaction.
func (s *WorkspaceStore) Create(
	ctx context.Context,
	input CreateWorkspaceInput,
) (*WorkspaceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create workspace", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(input.Name) == "" {
		return nil, fmt.Errorf("%w: workspace name is required", ErrInvalidInput)
	}
	if strings.TrimSpace(input.Slug) == "" {
		return nil, fmt.Errorf("%w: workspace slug is required", ErrInvalidInput)
	}

	id := input.ID
	if id == "" {
		generated, err := kernel.NewNanoID(16)
		if err != nil {
			return nil, fmt.Errorf("workspace/store: generate workspace id: %w", err)
		}
		id = generated
	}
	teamID, err := kernel.NewNanoID(16)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: generate team id: %w", err)
	}
	settings, err := encodeJSONObject(input.Settings)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: encode workspace settings: %w", err)
	}
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create workspace transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	workspace, err := scanWorkspace(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO workspaces (
			id, slug, name, description, avatar, primary_owner_id, settings,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9)
		RETURNING %s`, workspaceColumns),
		id,
		input.Slug,
		input.Name,
		nullableStringArg(input.Description),
		nullableStringArg(input.Avatar),
		s.userID,
		settings,
		now,
		now,
	))
	if err != nil {
		return nil, mapDBError("create workspace", ctx, err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO workspace_members (
			workspace_id, user_id, role, joined_at, updated_at, config
		) VALUES ($1, $2, 'owner', $3, $3, '{}'::jsonb)`,
		id,
		s.userID,
		now,
	); err != nil {
		return nil, mapDBError("create workspace owner membership", ctx, err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO workspace_teams (
			id, workspace_id, name, identifier, created_by, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $6)`,
		teamID,
		id,
		input.Name,
		core.TeamIdentifierForName(input.Name),
		s.userID,
		now,
	); err != nil {
		return nil, mapDBError("create workspace default team", ctx, err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO workspace_team_members (
			team_id, workspace_id, user_id, role, created_at
		) VALUES ($1, $2, $3, 'member', $4)`,
		teamID,
		id,
		s.userID,
		now,
	); err != nil {
		return nil, mapDBError("create workspace default team member", ctx, err)
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create workspace", ctx, err)
	}
	return workspace, nil
}

// FindByID returns one workspace by id. Missing rows and out-of-scope reads
// after the store is pinned to WorkspaceID return an error only for scope
// mismatch; missing rows return (nil, nil).
func (s *WorkspaceStore) FindByID(ctx context.Context, id string) (*WorkspaceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find workspace by id", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	if err := s.ensureScope(id); err != nil {
		return nil, err
	}
	workspace, err := scanWorkspace(s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM workspaces WHERE id = $1 LIMIT 1`, workspaceColumns),
		id,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("find workspace by id", ctx, err)
	}
	return workspace, nil
}

// FindBySlug returns one workspace by its global unique slug. When the store
// is pinned to WorkspaceID, a slug belonging to another workspace yields
// (nil, nil).
func (s *WorkspaceStore) FindBySlug(ctx context.Context, slug string) (*WorkspaceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find workspace by slug", ctx); err != nil {
		return nil, err
	}
	if slug == "" {
		return nil, nil
	}
	query := fmt.Sprintf(`SELECT %s FROM workspaces WHERE slug = $1 LIMIT 1`, workspaceColumns)
	args := []any{slug}
	if s.workspaceID != "" {
		query = fmt.Sprintf(
			`SELECT %s FROM workspaces WHERE slug = $1 AND id = $2 LIMIT 1`,
			workspaceColumns,
		)
		args = append(args, s.workspaceID)
	}
	workspace, err := scanWorkspace(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("find workspace by slug", ctx, err)
	}
	return workspace, nil
}

// ListOwnedWorkspaceIDs returns workspace ids where the store's UserID is the
// primary owner.
func (s *WorkspaceStore) ListOwnedWorkspaceIDs(ctx context.Context) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list owned workspace ids", ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM workspaces
		WHERE primary_owner_id = $1
		ORDER BY created_at ASC, id ASC`,
		s.userID,
	)
	if err != nil {
		return nil, mapDBError("list owned workspace ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapDBError("scan owned workspace id", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate owned workspace ids", ctx, err)
	}
	return ids, nil
}

// CountUserMemberships counts active memberships for the store's UserID.
func (s *WorkspaceStore) CountUserMemberships(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("count user workspace memberships", ctx); err != nil {
		return 0, err
	}
	var count int64
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM workspace_members
		WHERE user_id = $1 AND deleted_at IS NULL`,
		s.userID,
	).Scan(&count); err != nil {
		return 0, mapDBError("count user workspace memberships", ctx, err)
	}
	return count, nil
}

// ListUserWorkspaces returns every active membership's workspace with the
// caller's role, newest updated workspace first. The baseline has no paging
// parameters; id is used as a deterministic tie-breaker.
func (s *WorkspaceStore) ListUserWorkspaces(ctx context.Context) ([]UserWorkspace, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list user workspaces", ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s, wm.role
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.user_id = $1 AND wm.deleted_at IS NULL
		ORDER BY w.updated_at DESC, w.id ASC`, joinedWorkspaceColumns),
		s.userID,
	)
	if err != nil {
		return nil, mapDBError("list user workspaces", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]UserWorkspace, 0)
	for rows.Next() {
		item, scanErr := scanUserWorkspace(rows)
		if scanErr != nil {
			return nil, mapDBError("scan user workspace", ctx, scanErr)
		}
		result = append(result, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate user workspaces", ctx, err)
	}
	return result, nil
}

// Update patches avatar, description, name, and slug. The baseline route
// requires Admin or Owner, so the store enforces active Admin/Owner
// membership. A missing or non-manager target yields (nil, nil) for missing
// rows and ErrPermissionDenied for an existing workspace the actor cannot
// manage.
func (s *WorkspaceStore) Update(
	ctx context.Context,
	id string,
	patch WorkspaceUpdate,
) (*WorkspaceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update workspace", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	if err := s.ensureScope(id); err != nil {
		return nil, err
	}
	if patch.Name.Set && strings.TrimSpace(patch.Name.Value) == "" {
		return nil, fmt.Errorf("%w: workspace name must not be empty", ErrInvalidInput)
	}
	if patch.Slug.Set && strings.TrimSpace(patch.Slug.Value) == "" {
		return nil, fmt.Errorf("%w: workspace slug must not be empty", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update workspace transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var existingID string
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM workspaces WHERE id = $1 FOR UPDATE`,
		id,
	).Scan(&existingID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("lock workspace for update", ctx, err)
	}
	if err := requireActiveManager(ctx, tx, id, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize workspace update", ctx, err)
	}

	now := s.now()
	sets := []string{"updated_at = $1"}
	args := []any{now}
	if patch.Avatar.Set {
		args = append(args, nullableStringArg(patch.Avatar.Value))
		sets = append(sets, fmt.Sprintf("avatar = $%d", len(args)))
	}
	if patch.Description.Set {
		args = append(args, nullableStringArg(patch.Description.Value))
		sets = append(sets, fmt.Sprintf("description = $%d", len(args)))
	}
	if patch.Name.Set {
		args = append(args, patch.Name.Value)
		sets = append(sets, fmt.Sprintf("name = $%d", len(args)))
	}
	if patch.Slug.Set {
		args = append(args, patch.Slug.Value)
		sets = append(sets, fmt.Sprintf("slug = $%d", len(args)))
	}
	args = append(args, id)
	query := fmt.Sprintf(
		`UPDATE workspaces SET %s WHERE id = $%d RETURNING %s`,
		strings.Join(sets, ", "),
		len(args),
		workspaceColumns,
	)
	workspace, err := scanWorkspace(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("update workspace", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update workspace", ctx, err)
	}
	return workspace, nil
}

// Delete hard-deletes a workspace owned by the store's UserID. Workspace
// rows have no soft-delete columns; foreign keys cascade. A pending transfer
// agent-history job referencing the workspace as its source or target blocks
// deletion. Non-owner callers affect zero rows, matching WorkspaceModel.delete.
func (s *WorkspaceStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete workspace", ctx); err != nil {
		return 0, err
	}
	if id == "" {
		return 0, nil
	}
	if err := s.ensureScope(id); err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete workspace transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var lockedID string
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM workspaces
		WHERE id = $1 AND primary_owner_id = $2
		FOR UPDATE`,
		id,
		s.userID,
	).Scan(&lockedID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, mapDBError("lock workspace for delete", ctx, err)
	}

	var pendingTransfer bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_history_jobs
			WHERE status = 'pending'
				AND type = 'transfer'
				AND (source_workspace_id = $1 OR target_workspace_id = $1)
		)`,
		id,
	).Scan(&pendingTransfer)
	if err != nil {
		return 0, mapDBError("check pending workspace agent transfer", ctx, err)
	}
	if pendingTransfer {
		return 0, ErrPendingAgentTransfer
	}

	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{WorkspaceIDs: []string{id}},
	)
	if err != nil {
		return 0, mapDBError("collect workspace delete cascade", ctx, err)
	}
	result, err := tx.ExecContext(ctx,
		`DELETE FROM workspaces WHERE id = $1 AND primary_owner_id = $2`,
		id,
		s.userID,
	)
	if err != nil {
		return 0, mapDBError("delete workspace", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("read delete workspace count", ctx, err)
	}
	if affected > 0 {
		items := make(
			[]ftsoutbox.Item, 0, len(cascade.TopicIDs)+len(cascade.MessageIDs),
		)
		for _, topicID := range cascade.TopicIDs {
			items = append(items, ftsoutbox.Item{
				Entity:   ftsoutbox.EntityTopics,
				ID:       topicID,
				Priority: queue.OutboxPriorityDestructive,
			})
		}
		for _, messageID := range cascade.MessageIDs {
			items = append(items, ftsoutbox.Item{
				Entity:   ftsoutbox.EntityMessages,
				ID:       messageID,
				Priority: queue.OutboxPriorityDestructive,
			})
		}
		if err := ftsoutbox.EnqueueItemsTx(ctx, tx, items); err != nil {
			return 0, mapDBError("enqueue workspace fts outbox", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete workspace", ctx, err)
	}
	return affected, nil
}

// TransferPrimaryOwnership atomically swaps the Owner role and
// workspaces.primary_owner_id with an active Admin (or legacy Owner label).
func (s *WorkspaceStore) TransferPrimaryOwnership(
	ctx context.Context,
	workspaceID string,
	newPrimaryOwnerUserID string,
) (*TransferOwnershipResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("transfer primary ownership", ctx); err != nil {
		return nil, err
	}
	if err := s.ensureScope(workspaceID); err != nil {
		return nil, err
	}
	return transferPrimaryOwnership(
		ctx,
		s.db,
		s.userID,
		workspaceID,
		newPrimaryOwnerUserID,
		s.now(),
	)
}

func transferPrimaryOwnership(
	ctx context.Context,
	db *sql.DB,
	actorID string,
	workspaceID string,
	newPrimaryOwnerUserID string,
	now time.Time,
) (*TransferOwnershipResult, error) {
	if newPrimaryOwnerUserID == actorID {
		return nil, ErrSamePrimaryOwner
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin transfer primary ownership transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var currentPrimaryOwner string
	if err := tx.QueryRowContext(ctx,
		`SELECT primary_owner_id FROM workspaces WHERE id = $1`,
		workspaceID,
	).Scan(&currentPrimaryOwner); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, mapDBError("read workspace owner", ctx, err)
	}
	if currentPrimaryOwner != actorID {
		return nil, fmt.Errorf("%w: only the primary owner can transfer ownership", ErrPermissionDenied)
	}

	var targetRole string
	if err := tx.QueryRowContext(ctx, `
		SELECT role FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		LIMIT 1`,
		workspaceID,
		newPrimaryOwnerUserID,
	).Scan(&targetRole); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTargetNotMember
		}
		return nil, mapDBError("read ownership transfer target", ctx, err)
	}
	if targetRole != core.RoleAdmin && targetRole != core.RoleOwner {
		return nil, ErrTargetNotAdmin
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE workspaces
		SET primary_owner_id = $1, updated_at = $2
		WHERE id = $3 AND primary_owner_id = $4`,
		newPrimaryOwnerUserID,
		now,
		workspaceID,
		actorID,
	)
	if err != nil {
		return nil, mapDBError("swap workspace primary owner", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, mapDBError("read workspace ownership swap count", ctx, err)
	}
	if affected == 0 {
		return nil, fmt.Errorf("%w: only the primary owner can transfer ownership", ErrPermissionDenied)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE workspace_members SET role = 'admin'
		WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID,
		actorID,
	); err != nil {
		return nil, mapDBError("demote previous primary owner", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workspace_members SET role = 'owner'
		WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID,
		newPrimaryOwnerUserID,
	); err != nil {
		return nil, mapDBError("promote new primary owner", ctx, err)
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit transfer primary ownership", ctx, err)
	}
	return &TransferOwnershipResult{
		WorkspaceID:                workspaceID,
		PreviousPrimaryOwnerUserID: actorID,
		NewPrimaryOwnerUserID:      newPrimaryOwnerUserID,
		UpdatedAt:                  now,
	}, nil
}
