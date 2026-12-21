package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

type goalSQLBuilder struct {
	args []any
}

func (b *goalSQLBuilder) bind(value any) string {
	b.args = append(b.args, value)
	return fmt.Sprintf("$%d", len(b.args))
}

// isKnownGoalError extends the known store error set with goal sentinels so
// mapKnownGoalError preserves typed errors.
func isKnownGoalError(err error) bool {
	return errors.Is(err, ErrGoalNotFound) ||
		errors.Is(err, ErrGoalConflict) ||
		errors.Is(err, ErrGoalArchived) ||
		errors.Is(err, ErrGoalArchiveBlocked) ||
		errors.Is(err, ErrGoalProjectNotFound) ||
		errors.Is(err, ErrGoalNodeNotFound) ||
		errors.Is(err, ErrGoalNodeConflict) ||
		errors.Is(err, ErrGoalNodeDeleteBlocked) ||
		errors.Is(err, ErrGoalEdgeNotFound) ||
		errors.Is(err, ErrGoalEdgeConflict) ||
		errors.Is(err, ErrGoalEdgeInvalid) ||
		errors.Is(err, ErrGoalEdgeDeleteBlocked) ||
		errors.Is(err, ErrGoalDecisionNotFound) ||
		errors.Is(err, ErrGoalDecisionConflict) ||
		errors.Is(err, ErrGoalDecisionInvalid) ||
		errors.Is(err, ErrGoalWorkVersionNotFound) ||
		errors.Is(err, ErrGoalWorkVersionConflict) ||
		errors.Is(err, ErrGoalShareNotFound) ||
		errors.Is(err, ErrGoalShareConflict) ||
		errors.Is(err, ErrGoalSharePrivate) ||
		errors.Is(err, ErrGoalSubscriptionNotFound) ||
		errors.Is(err, ErrGoalSubscriptionConflict) ||
		errors.Is(err, ErrGoalSubscriptionRevision) ||
		errors.Is(err, ErrGoalSubscriptionSourceNotFound) ||
		errors.Is(err, ErrGoalTraceNotFound)
}

// mapKnownGoalError preserves typed domain errors and context cancellation
// while classifying raw driver errors through mapDBError.
func mapKnownGoalError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if isKnownGoalError(err) || isKnownStoreError(err) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return mapDBError(op, ctx, err)
}

// GoalStore is the PostgreSQL store for public.goals, the goal graph tables,
// goal shares, subscriptions and traces. It is immutable after construction
// and safe for concurrent use.
type GoalStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// GoalStoreOptions configures a per-request GoalStore.
type GoalStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// NewGoalStore creates a per-request goal store. A nil db is accepted; every
// operation then returns ErrNilDB.
func NewGoalStore(db *sql.DB, opts GoalStoreOptions) *GoalStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &GoalStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeTaskWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *GoalStore) ready(op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func (s *GoalStore) authorize(ctx context.Context, q queryRower, write bool) error {
	if strings.TrimSpace(s.userID) == "" {
		return fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	if s.workspaceID == "" {
		return nil
	}
	if write {
		return requireActiveEditor(ctx, q, s.workspaceID, s.userID)
	}
	return requireActiveMember(ctx, q, s.workspaceID, s.userID)
}

// AuthorizeScope verifies the actor's active member (read) or non-viewer
// editor (write) membership for the store's workspace, or merely requires a
// user id in personal scope.
func (s *GoalStore) AuthorizeScope(ctx context.Context, write bool) error {
	if err := s.ready("authorize goal scope"); err != nil {
		return err
	}
	if err := contextError("authorize goal scope", ctx); err != nil {
		return err
	}
	return mapKnownGoalError("authorize goal scope", ctx, s.authorize(ctx, s.db, write))
}

// AuthorizeProject verifies that projectID is visible in caller scope and, for
// writes, that the actor may edit it (including rejecting project viewers).
func (s *GoalStore) AuthorizeProject(ctx context.Context, projectID string, write bool) error {
	if err := s.ready("authorize goal project"); err != nil {
		return err
	}
	if err := contextError("authorize goal project", ctx); err != nil {
		return err
	}
	if err := mapKnownGoalError("authorize goal project scope", ctx, s.authorize(ctx, s.db, write)); err != nil {
		return err
	}
	_, err := s.goalProjectAccess(ctx, s.db, projectID, write)
	return mapKnownGoalError("authorize goal project", ctx, err)
}

// goalOwnershipSQL mirrors buildWorkspaceWhere for public.goals: workspace
// public rows plus the caller's private rows, or personal rows owned by the
// caller. Trashed rows (is_deleted) are excluded.
func (s *GoalStore) goalOwnershipSQL(b *goalSQLBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	if s.workspaceID != "" {
		wsExpr := b.bind(s.workspaceID)
		userExpr := b.bind(s.userID)
		return fmt.Sprintf(
			"(%sworkspace_id = %s AND (%svisibility IS NULL OR %svisibility = 'public' OR %suser_id = %s) AND %sis_deleted IS NOT TRUE)",
			prefix, wsExpr, prefix, prefix, prefix, userExpr, prefix,
		)
	}
	userExpr := b.bind(s.userID)
	return fmt.Sprintf(
		"(%suser_id = %s AND %sworkspace_id IS NULL AND %sis_deleted IS NOT TRUE)",
		prefix, userExpr, prefix, prefix,
	)
}

// goalProjectAccess mirrors the task project guard: a project member with the
// viewer role is read-only; a private project is only visible to its creator
// or an active member.
func (s *GoalStore) goalProjectAccess(
	ctx context.Context,
	q queryRower,
	projectID string,
	write bool,
) (*taskProject, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, ErrGoalProjectNotFound
	}
	var (
		project taskProject
		err     error
	)
	if s.workspaceID == "" {
		err = q.QueryRowContext(ctx, `
			SELECT user_id, visibility, COALESCE(identifier, '')
			FROM projects
			WHERE id = $1 AND workspace_id IS NULL AND is_deleted IS NOT TRUE
			LIMIT 1`,
			projectID,
		).Scan(&project.UserID, &project.Visibility, &project.Identifier)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrGoalProjectNotFound
		}
		if err != nil {
			return nil, err
		}
		if project.UserID != s.userID {
			return nil, ErrGoalProjectNotFound
		}
		return &project, nil
	}

	membership, found, err := lookupActiveMembership(ctx, q, s.workspaceID, s.userID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("%w: actor is not an active workspace member", ErrPermissionDenied)
	}
	if write && !core.IsEditorRole(membership.Role) {
		return nil, fmt.Errorf("%w: actor is not an active workspace editor", ErrPermissionDenied)
	}

	err = q.QueryRowContext(ctx, `
		SELECT user_id, visibility, COALESCE(identifier, '')
		FROM projects
		WHERE id = $1 AND workspace_id = $2 AND is_deleted IS NOT TRUE
		LIMIT 1`,
		projectID,
		s.workspaceID,
	).Scan(&project.UserID, &project.Visibility, &project.Identifier)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalProjectNotFound
	}
	if err != nil {
		return nil, err
	}

	var projectRole sql.NullString
	err = q.QueryRowContext(ctx, `
		SELECT role
		FROM project_members
		WHERE project_id = $1 AND workspace_id = $2 AND user_id = $3
		LIMIT 1`,
		projectID, s.workspaceID, s.userID,
	).Scan(&projectRole)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	isMember := projectRole.Valid
	canRead := project.Visibility == "public" || project.UserID == s.userID || isMember
	if !canRead {
		return nil, ErrGoalProjectNotFound
	}
	if write && isMember && projectRole.String == "viewer" {
		return nil, fmt.Errorf("%w: project viewer cannot modify goals", ErrPermissionDenied)
	}
	return &project, nil
}

// requireGoalManageable mirrors assertWorkspaceRowManageable:
// - personal mode: ownership filter already scopes rows to the caller;
// - workspace owner: may manage every workspace goal;
// - otherwise the goal creator must be the caller.
func (s *GoalStore) requireGoalManageable(ctx context.Context, q queryRower, goal *GoalRecord) error {
	if goal == nil {
		return ErrGoalNotFound
	}
	if s.workspaceID == "" {
		if goal.UserID != s.userID {
			return ErrGoalNotFound
		}
		return nil
	}
	if goal.UserID == s.userID {
		return nil
	}
	membership, found, err := lookupActiveMembership(ctx, q, s.workspaceID, s.userID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: actor is not an active workspace member", ErrPermissionDenied)
	}
	if membership.Role != core.RoleOwner {
		return fmt.Errorf("%w: only the creator or a workspace owner can modify this goal", ErrPermissionDenied)
	}
	return nil
}

func (s *GoalStore) findGoalInScope(ctx context.Context, q queryRower, id string) (*GoalRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	b := &goalSQLBuilder{}
	where := s.goalOwnershipSQL(b, "")
	idExpr := b.bind(id)
	rec, err := scanGoal(q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goals
		WHERE id = %s AND %s
		LIMIT 1`, goalColumns, idExpr, where),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *GoalStore) lockGoalInScope(ctx context.Context, tx *sql.Tx, id string) (*GoalRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrGoalNotFound
	}
	b := &goalSQLBuilder{}
	where := s.goalOwnershipSQL(b, "")
	idExpr := b.bind(id)
	rec, err := scanGoal(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goals
		WHERE id = %s AND %s
		LIMIT 1
		FOR UPDATE`, goalColumns, idExpr, where),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalNotFound
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *GoalStore) requireGoalReadable(ctx context.Context, q queryRower, id string) (*GoalRecord, error) {
	rec, err := s.findGoalInScope(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrGoalNotFound
	}
	return rec, nil
}
