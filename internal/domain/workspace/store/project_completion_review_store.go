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

const projectCompletionReviewColumns = `id::text, project_id, reviewer_user_id,
	workspace_id, round, decision, comment, accessed_at, created_at, updated_at`

// ProjectCompletionReviewRecord mirrors one row of
// public.project_completion_reviews.
type ProjectCompletionReviewRecord struct {
	ID             string
	ProjectID      string
	ReviewerUserID *string
	WorkspaceID    *string
	Round          int32
	Decision       string
	Comment        *string
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// ProjectCompletionReviewResult returns the settled project row together with
// the immutable review row recorded by the same transaction.
type ProjectCompletionReviewResult struct {
	Project *ProjectRecord
	Review  *ProjectCompletionReviewRecord
}

// ListProjectCompletionReviewsParams controls completion review filtering,
// ordering and offset pagination.
type ListProjectCompletionReviewsParams struct {
	Decision       *string
	ReviewerUserID *string
	Limit          int32
	Offset         int32
}

// ProjectCompletionReviewStore is the PostgreSQL store for
// public.project_completion_reviews and the project completion status
// transitions driven by them.
type ProjectCompletionReviewStore struct {
	db    *sql.DB
	scope projectOpsScope
	now   func() time.Time
}

// NewProjectCompletionReviewStore creates a per-request completion review
// store. A nil db is accepted; every operation then returns ErrNilDB.
func NewProjectCompletionReviewStore(
	db *sql.DB,
	opts ProjectOpsStoreOptions,
) *ProjectCompletionReviewStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectCompletionReviewStore{
		db:    db,
		scope: newProjectOpsScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ProjectCompletionReviewStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func scanProjectCompletionReview(
	row rowScanner,
) (*ProjectCompletionReviewRecord, error) {
	var (
		record    ProjectCompletionReviewRecord
		reviewer  sql.NullString
		workspace sql.NullString
		comment   sql.NullString
	)
	if err := row.Scan(
		&record.ID,
		&record.ProjectID,
		&reviewer,
		&workspace,
		&record.Round,
		&record.Decision,
		&comment,
		&record.AccessedAt,
		&record.CreatedAt,
		&record.UpdatedAt,
	); err != nil {
		return nil, err
	}
	record.ReviewerUserID = nullableString(reviewer)
	record.WorkspaceID = nullableString(workspace)
	record.Comment = nullableString(comment)
	return &record, nil
}

func normalizeCompletionComment(raw *string, required bool) (*string, error) {
	if raw == nil {
		if required {
			return nil, fmt.Errorf("%w: comment is required when rejecting completion",
				ErrInvalidInput)
		}
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		if required {
			return nil, fmt.Errorf("%w: comment is required when rejecting completion",
				ErrInvalidInput)
		}
		return nil, nil
	}
	return &trimmed, nil
}

// RequestCompletion moves an active or paused visible project into reviewing.
func (s *ProjectCompletionReviewStore) RequestCompletion(
	ctx context.Context,
	projectID string,
) (*ProjectRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("request project completion", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapProjectOpsError("begin request project completion transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireWritableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize request project completion", ctx, err)
	}
	if !core.CanRequestProjectCompletion(project.Status) {
		return nil, ErrProjectCompletionNotRequestable
	}
	now := s.now()
	updated, err := scanProject(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE projects
		SET status = $1, archived_at = NULL, updated_at = $2
		WHERE id = $3
		RETURNING %s`, projectColumns),
		core.ProjectStatusReviewing, now, project.ID,
	))
	if err != nil {
		return nil, mapProjectOpsError("update project to reviewing", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit request project completion", ctx, err)
	}
	return updated, nil
}

// Reopen clears the completion stamps on a completed or archived completed
// project and returns it to active (baseline ProjectModel.reopen).
func (s *ProjectCompletionReviewStore) Reopen(
	ctx context.Context,
	projectID string,
) (*ProjectRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("reopen project", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapProjectOpsError("begin reopen project transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireWritableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize reopen project", ctx, err)
	}
	if !core.CanReopenProject(project.Status, project.CompletedReviewID != nil) {
		return nil, ErrProjectCompletionNotReopenable
	}
	now := s.now()
	updated, err := scanProject(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE projects
		SET status = $1, completed_at = NULL, completed_review_id = NULL,
			updated_at = $2
		WHERE id = $3
		RETURNING %s`, projectColumns),
		core.ProjectStatusActive, now, project.ID,
	))
	if err != nil {
		return nil, mapProjectOpsError("reopen project row", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit reopen project", ctx, err)
	}
	return updated, nil
}

func (s *ProjectCompletionReviewStore) recordReview(
	ctx context.Context,
	projectID string,
	decision string,
	comment *string,
) (*ProjectCompletionReviewResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("record project completion review", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	if !core.IsProjectCompletionDecision(decision) {
		return nil, fmt.Errorf("%w: invalid completion decision", ErrInvalidInput)
	}
	normalizedComment, err := normalizeCompletionComment(
		comment, decision == core.ProjectCompletionDecisionRejected,
	)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapProjectOpsError("begin record completion review transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireWritableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize record completion review", ctx, err)
	}
	if project.Status != core.ProjectStatusReviewing {
		return nil, ErrProjectCompletionState
	}

	var lastRound int32
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(round), 0)
		FROM project_completion_reviews
		WHERE project_id = $1`, project.ID,
	).Scan(&lastRound); err != nil {
		return nil, mapProjectOpsError("allocate completion review round", ctx, err)
	}
	now := s.now()
	review, err := scanProjectCompletionReview(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_completion_reviews (
			project_id, reviewer_user_id, workspace_id, round, decision, comment,
			accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $7)
		RETURNING %s`, projectCompletionReviewColumns),
		project.ID,
		s.scope.userID,
		nullableStringArg(project.WorkspaceID),
		lastRound+1,
		decision,
		nullableStringArg(normalizedComment),
		now,
	))
	if err != nil {
		return nil, mapProjectOpsError("insert project completion review", ctx, err)
	}

	var updated *ProjectRecord
	if decision == core.ProjectCompletionDecisionAccepted {
		updated, err = scanProject(tx.QueryRowContext(ctx, fmt.Sprintf(`
			UPDATE projects
			SET status = $1, completed_at = $2, completed_review_id = $3::uuid,
				updated_at = $2
			WHERE id = $4
			RETURNING %s`, projectColumns),
			core.ProjectStatusCompleted, now, review.ID, project.ID,
		))
	} else {
		updated, err = scanProject(tx.QueryRowContext(ctx, fmt.Sprintf(`
			UPDATE projects
			SET status = $1, completed_at = NULL, completed_review_id = NULL,
				updated_at = $2
			WHERE id = $3
			RETURNING %s`, projectColumns),
			core.ProjectStatusActive, now, project.ID,
		))
	}
	if err != nil {
		return nil, mapProjectOpsError("settle project completion review", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit record completion review", ctx, err)
	}
	return &ProjectCompletionReviewResult{Project: updated, Review: review}, nil
}

// Accept records an accepted completion review and completes the project.
func (s *ProjectCompletionReviewStore) Accept(
	ctx context.Context,
	projectID string,
	comment *string,
) (*ProjectCompletionReviewResult, error) {
	return s.recordReview(ctx, projectID, core.ProjectCompletionDecisionAccepted, comment)
}

// Reject records a rejected completion review and returns the project to
// active. The comment is required and stored trimmed.
func (s *ProjectCompletionReviewStore) Reject(
	ctx context.Context,
	projectID string,
	comment string,
) (*ProjectCompletionReviewResult, error) {
	return s.recordReview(
		ctx, projectID, core.ProjectCompletionDecisionRejected, &comment,
	)
}

// Get resolves one completion review in a visible project by row id or round.
// A non-empty id takes precedence over round.
func (s *ProjectCompletionReviewStore) Get(
	ctx context.Context,
	projectID string,
	id string,
	round *int32,
) (*ProjectCompletionReviewRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("get project completion review", ctx); err != nil {
		return nil, err
	}
	project, _, _, err := s.scope.requireReadableProject(ctx, s.db, projectID, false)
	if err != nil {
		return nil, mapProjectOpsError("authorize get project completion review", ctx, err)
	}
	id = strings.TrimSpace(id)
	args := []any{project.ID}
	where := "project_id = $1"
	if id != "" {
		validated, validateErr := validateUUIDArg("completion review id", id)
		if validateErr != nil {
			return nil, validateErr
		}
		args = append(args, validated)
		where += fmt.Sprintf(" AND id = $%d::uuid", len(args))
	} else if round != nil {
		if *round <= 0 {
			return nil, fmt.Errorf("%w: round must be positive", ErrInvalidInput)
		}
		args = append(args, *round)
		where += fmt.Sprintf(" AND round = $%d", len(args))
	} else {
		return nil, fmt.Errorf("%w: review id or round is required", ErrInvalidInput)
	}
	review, err := scanProjectCompletionReview(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_completion_reviews
		WHERE %s
		LIMIT 1`, projectCompletionReviewColumns, where), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProjectCompletionReviewNotFound
		}
		return nil, mapProjectOpsError("get project completion review", ctx, err)
	}
	return review, nil
}

// List returns one visible project's completion reviews, newest round first,
// with optional decision/reviewer filters and offset pagination.
func (s *ProjectCompletionReviewStore) List(
	ctx context.Context,
	projectID string,
	params ListProjectCompletionReviewsParams,
) ([]ProjectCompletionReviewRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := contextError("list project completion reviews", ctx); err != nil {
		return nil, 0, err
	}
	limit, err := validateProjectWorkPage(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	project, _, _, err := s.scope.requireReadableProject(ctx, s.db, projectID, false)
	if err != nil {
		return nil, 0, mapProjectOpsError("authorize list project completion reviews", ctx, err)
	}
	args := []any{project.ID}
	where := "project_id = $1"
	if params.Decision != nil {
		decision := strings.TrimSpace(*params.Decision)
		if decision != "" {
			if !core.IsProjectCompletionDecision(decision) {
				return nil, 0, fmt.Errorf("%w: invalid completion decision", ErrInvalidInput)
			}
			args = append(args, decision)
			where += fmt.Sprintf(" AND decision = $%d", len(args))
		}
	}
	if params.ReviewerUserID != nil {
		reviewer := strings.TrimSpace(*params.ReviewerUserID)
		if reviewer != "" {
			args = append(args, reviewer)
			where += fmt.Sprintf(" AND reviewer_user_id = $%d", len(args))
		}
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM project_completion_reviews WHERE %s`, where), args...,
	).Scan(&total); err != nil {
		return nil, 0, mapProjectOpsError("count project completion reviews", ctx, err)
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	args = append(args, limit, params.Offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_completion_reviews
		WHERE %s
		ORDER BY round DESC, created_at DESC, id ASC
		LIMIT $%d OFFSET $%d`,
		projectCompletionReviewColumns, where, limitArg, offsetArg), args...)
	if err != nil {
		return nil, 0, mapProjectOpsError("list project completion reviews", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectCompletionReviewRecord, 0)
	for rows.Next() {
		item, scanErr := scanProjectCompletionReview(rows)
		if scanErr != nil {
			return nil, 0, mapProjectOpsError("scan project completion review", ctx, scanErr)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapProjectOpsError("iterate project completion reviews", ctx, err)
	}
	return items, total, nil
}
