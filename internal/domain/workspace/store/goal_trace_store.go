package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// UpsertGoalTraceInput is the payload accepted by UpsertTrace. GoalID selects
// the row; nullable columns keep their SQL NULL when nil.
type UpsertGoalTraceInput struct {
	GoalID            string
	TraceS3Key        *string
	StartedAt         *time.Time
	CompletedAt       *time.Time
	FinalStatus       *string
	AdvancesTotal     *int32
	TicksTotal        *int32
	AdvancesByTrigger map[string]any
	AdvancesByOutcome map[string]any
	TicksByBranch     map[string]any
	TotalCost         *string
	WorkOperations    *int32
	NodesTotal        *int32
	WorkResolved      *int32
	WorkRetired       *int32
	FindingsTotal     *int32
	GatesOpened       *int32
	GatesResolved     *int32
	HumanWaitingMs    *int32
}

func (s *GoalStore) goalTitles(ctx context.Context, goalIDs []string) (map[string]string, error) {
	titles := make(map[string]string)
	if len(goalIDs) == 0 {
		return titles, nil
	}
	b := &goalSQLBuilder{}
	placeholders := make([]string, 0, len(goalIDs))
	for _, id := range goalIDs {
		placeholders = append(placeholders, b.bind(id))
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, title FROM goals WHERE id IN (%s)`, strings.Join(placeholders, ", ")), b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, title string
		if err := rows.Scan(&id, &title); err != nil {
			return nil, err
		}
		titles[id] = title
	}
	return titles, rows.Err()
}

// GetTrace returns one visible goal's trace row, or (nil, nil) when absent.
func (s *GoalStore) GetTrace(ctx context.Context, goalID string) (*GoalTraceRecord, error) {
	if err := s.ready("get goal trace"); err != nil {
		return nil, err
	}
	if err := contextError("get goal trace", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownGoalError("authorize get goal trace", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	goal, err := s.findGoalInScope(ctx, s.db, goalID)
	if err != nil {
		return nil, mapKnownGoalError("find goal for trace", ctx, err)
	}
	if goal == nil {
		return nil, nil
	}
	rec, err := scanGoalTrace(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_traces WHERE goal_id = $1 LIMIT 1`, goalTraceColumns), goal.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapKnownGoalError("get goal trace", ctx, err)
	}
	title := goal.Title
	rec.Title = &title
	return rec, nil
}

// ListTraces returns trace rows of visible goals, newest started_at first.
func (s *GoalStore) ListTraces(ctx context.Context, limit int32) ([]*GoalTraceRecord, error) {
	if err := s.ready("list goal traces"); err != nil {
		return nil, err
	}
	if err := contextError("list goal traces", ctx); err != nil {
		return nil, err
	}
	if limit < 0 {
		return nil, fmt.Errorf("%w: limit must be non-negative", ErrInvalidInput)
	}
	if limit == 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	if err := mapKnownGoalError("authorize list goal traces", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	b := &goalSQLBuilder{}
	where := s.goalOwnershipSQL(b, "g")
	limitExpr := b.bind(limit)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_traces t
		INNER JOIN goals g ON g.id = t.goal_id
		WHERE %s
		ORDER BY t.started_at DESC, t.goal_id DESC
		LIMIT %s`, prefixColumns(goalTraceColumns, "t"), where, limitExpr), b.args...)
	if err != nil {
		return nil, mapKnownGoalError("list goal traces", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*GoalTraceRecord, 0)
	ids := make([]string, 0)
	for rows.Next() {
		rec, scanErr := scanGoalTrace(rows)
		if scanErr != nil {
			return nil, mapKnownGoalError("scan goal trace", ctx, scanErr)
		}
		items = append(items, rec)
		ids = append(ids, rec.GoalID)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownGoalError("iterate goal traces", ctx, err)
	}
	rows.Close()
	titles, err := s.goalTitles(ctx, ids)
	if err != nil {
		return nil, mapKnownGoalError("load trace goal titles", ctx, err)
	}
	for _, rec := range items {
		if title, ok := titles[rec.GoalID]; ok {
			value := title
			rec.Title = &value
		}
	}
	return items, nil
}

func nullableJSONArg(value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	return encodeJSONObject(value)
}

// UpsertTrace inserts or replaces the single observation trace row of one
// visible manageable goal (baseline GoalTraceModel.upsert).
func (s *GoalStore) UpsertTrace(
	ctx context.Context,
	input UpsertGoalTraceInput,
) (*GoalTraceRecord, error) {
	if err := s.ready("upsert goal trace"); err != nil {
		return nil, err
	}
	if err := contextError("upsert goal trace", ctx); err != nil {
		return nil, err
	}
	goalID := strings.TrimSpace(input.GoalID)
	if goalID == "" {
		return nil, fmt.Errorf("%w: goal_id is required", ErrInvalidInput)
	}
	byTrigger, err := nullableJSONArg(input.AdvancesByTrigger)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	byOutcome, err := nullableJSONArg(input.AdvancesByOutcome)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	byBranch, err := nullableJSONArg(input.TicksByBranch)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin upsert goal trace transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize upsert goal trace", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	goal, err := s.lockGoalInScope(ctx, tx, goalID)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for trace upsert", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal trace", ctx,
		s.requireGoalManageable(ctx, tx, goal)); err != nil {
		return nil, err
	}
	now := s.now()
	rec, err := scanGoalTrace(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_traces (
			goal_id, trace_s3_key, started_at, completed_at, final_status,
			advances_total, ticks_total, advances_by_trigger,
			advances_by_outcome, ticks_by_branch, total_cost,
			work_operations, nodes_total, work_resolved, work_retired,
			findings_total, gates_opened, gates_resolved, human_waiting_ms,
			created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb, $10::jsonb,
			$11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $20
		)
		ON CONFLICT (goal_id) DO UPDATE SET
			trace_s3_key = EXCLUDED.trace_s3_key,
			started_at = EXCLUDED.started_at,
			completed_at = EXCLUDED.completed_at,
			final_status = EXCLUDED.final_status,
			advances_total = EXCLUDED.advances_total,
			ticks_total = EXCLUDED.ticks_total,
			advances_by_trigger = EXCLUDED.advances_by_trigger,
			advances_by_outcome = EXCLUDED.advances_by_outcome,
			ticks_by_branch = EXCLUDED.ticks_by_branch,
			total_cost = EXCLUDED.total_cost,
			work_operations = EXCLUDED.work_operations,
			nodes_total = EXCLUDED.nodes_total,
			work_resolved = EXCLUDED.work_resolved,
			work_retired = EXCLUDED.work_retired,
			findings_total = EXCLUDED.findings_total,
			gates_opened = EXCLUDED.gates_opened,
			gates_resolved = EXCLUDED.gates_resolved,
			human_waiting_ms = EXCLUDED.human_waiting_ms,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, goalTraceColumns),
		goal.ID,
		nullableStringArg(trimOptionalString(input.TraceS3Key)),
		nullableTimeArg(input.StartedAt),
		nullableTimeArg(input.CompletedAt),
		nullableStringArg(trimOptionalString(input.FinalStatus)),
		nullableInt32Arg(input.AdvancesTotal),
		nullableInt32Arg(input.TicksTotal),
		byTrigger,
		byOutcome,
		byBranch,
		nullableStringArg(trimOptionalString(input.TotalCost)),
		nullableInt32Arg(input.WorkOperations),
		nullableInt32Arg(input.NodesTotal),
		nullableInt32Arg(input.WorkResolved),
		nullableInt32Arg(input.WorkRetired),
		nullableInt32Arg(input.FindingsTotal),
		nullableInt32Arg(input.GatesOpened),
		nullableInt32Arg(input.GatesResolved),
		nullableInt32Arg(input.HumanWaitingMs),
		now,
	))
	if err != nil {
		return nil, mapKnownGoalError("upsert goal trace", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit upsert goal trace", ctx, err)
	}
	title := goal.Title
	rec.Title = &title
	return rec, nil
}
