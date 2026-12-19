package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// ExpertiseMetricsStore reads and writes expertise_runs, expertise_hits and
// expertise_domain_snapshots for one caller and scope. Construct one per
// request; it is immutable after construction and safe for concurrent use.
type ExpertiseMetricsStore struct {
	db    *sql.DB
	scope expertiseScope
	now   func() time.Time
}

// NewExpertiseMetricsStore creates a per-request metrics store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewExpertiseMetricsStore(db *sql.DB, opts ExpertiseStoreOptions) *ExpertiseMetricsStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ExpertiseMetricsStore{
		db:    db,
		scope: newExpertiseScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ExpertiseMetricsStore) clock() time.Time {
	return s.now().UTC()
}

func (s *ExpertiseMetricsStore) ready(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := expertiseContextErr(op, ctx); err != nil {
		return err
	}
	if strings.TrimSpace(s.scope.userID) == "" {
		return expertiseInvalid(op, "user id is required")
	}
	return nil
}

func scanSnapshotRows(rows *sql.Rows) ([]ExpertiseSnapshotRecord, error) {
	result := make([]ExpertiseSnapshotRecord, 0)
	for rows.Next() {
		rec, err := scanExpertiseSnapshot(rows)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			result = append(result, *rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// ListSnapshots returns all snapshots of one visible domain ordered by
// run_index ASC.
func (s *ExpertiseMetricsStore) ListSnapshots(
	ctx context.Context,
	domainID string,
) ([]ExpertiseSnapshotRecord, error) {
	const op = "list expertise snapshots"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(domainID) == "" {
		return []ExpertiseSnapshotRecord{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_domain_snapshots s
		 INNER JOIN expertise_domains d ON d.id = s.domain_id
		 WHERE s.domain_id = $1 AND %s
		 ORDER BY s.run_index ASC`,
		expertiseSnapshotColumns, scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result, err := scanSnapshotRows(rows)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: scan rows: %w", op, err)
	}
	return result, nil
}

// LatestSnapshots returns the latest snapshot for each requested visible
// domain.
func (s *ExpertiseMetricsStore) LatestSnapshots(
	ctx context.Context,
	domainIDs []string,
) ([]ExpertiseSnapshotRecord, error) {
	const op = "latest expertise snapshots"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if len(domainIDs) == 0 {
		return []ExpertiseSnapshotRecord{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainIDs}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT DISTINCT ON (s.domain_id) %s
		 FROM expertise_domain_snapshots s
		 INNER JOIN expertise_domains d ON d.id = s.domain_id
		 WHERE s.domain_id = ANY($1::text[]) AND %s
		 ORDER BY s.domain_id DESC, s.run_index DESC`,
		expertiseSnapshotColumns, scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result, err := scanSnapshotRows(rows)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: scan rows: %w", op, err)
	}
	return result, nil
}

// SeriesForDomains returns snapshot points for the requested visible domains
// ordered by domain_id ASC, run_index ASC.
func (s *ExpertiseMetricsStore) SeriesForDomains(
	ctx context.Context,
	domainIDs []string,
) ([]ExpertiseSeriesRecord, error) {
	const op = "expertise series for domains"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if len(domainIDs) == 0 {
		return []ExpertiseSeriesRecord{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainIDs}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT s.domain_id, s.run_index, s.active_count, s.learned_total, s.compiled_count
		 FROM expertise_domain_snapshots s
		 INNER JOIN expertise_domains d ON d.id = s.domain_id
		 WHERE s.domain_id = ANY($1::text[]) AND %s
		 ORDER BY s.domain_id ASC, s.run_index ASC`,
		scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseSeriesRecord, 0)
	for rows.Next() {
		var rec ExpertiseSeriesRecord
		if err := rows.Scan(
			&rec.DomainID, &rec.RunIndex, &rec.ActiveCount,
			&rec.LearnedTotal, &rec.CompiledCount,
		); err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, err)
		}
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

// ReliabilitySeries returns per-run pass/violation counts for the requested
// visible domains, excluding material runs (baseline reliabilitySeries).
func (s *ExpertiseMetricsStore) ReliabilitySeries(
	ctx context.Context,
	domainIDs []string,
) ([]ExpertiseReliabilityRecord, error) {
	const op = "expertise reliability series"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if len(domainIDs) == 0 {
		return []ExpertiseReliabilityRecord{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainIDs}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT h.domain_id, r.run_index,
		        count(*) FILTER (WHERE h.outcome = 'pass')::int,
		        count(*) FILTER (WHERE h.outcome = 'violation')::int
		 FROM expertise_hits h
		 INNER JOIN expertise_runs r ON r.id = h.run_id
		 INNER JOIN expertise_domains d ON d.id = h.domain_id
		 WHERE h.domain_id = ANY($1::text[]) AND %s
		   AND COALESCE(r.reflection_key, '') NOT LIKE 'material:%%'
		 GROUP BY h.domain_id, r.run_index
		 ORDER BY h.domain_id ASC, r.run_index ASC`,
		scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseReliabilityRecord, 0)
	for rows.Next() {
		var rec ExpertiseReliabilityRecord
		if err := rows.Scan(&rec.DomainID, &rec.RunIndex, &rec.Pass, &rec.Violation); err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, err)
		}
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

// ListRuns lists runs of one visible domain newest run_index first (baseline
// listRuns). limit <= 0 defaults to 50.
func (s *ExpertiseMetricsStore) ListRuns(
	ctx context.Context,
	domainID string,
	limit int,
) ([]ExpertiseRunRecord, error) {
	const op = "list expertise runs"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(domainID) == "" {
		return []ExpertiseRunRecord{}, nil
	}
	if limit <= 0 {
		limit = 50
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	limitArg := b.add(limit)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_runs r
		 INNER JOIN expertise_domains d ON d.id = r.domain_id
		 WHERE r.domain_id = $1 AND %s
		 ORDER BY r.run_index DESC
		 LIMIT %s`,
		prefixColumns("r", expertiseRunColumns), scopeSQL, limitArg,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseRunRecord, 0)
	for rows.Next() {
		rec, scanErr := scanExpertiseRun(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, scanErr)
		}
		if rec != nil {
			result = append(result, *rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

// CountRuns counts all runs of one visible domain.
func (s *ExpertiseMetricsStore) CountRuns(ctx context.Context, domainID string) (int, error) {
	const op = "count expertise runs"
	if err := s.ready(op, ctx); err != nil {
		return 0, err
	}
	if strings.TrimSpace(domainID) == "" {
		return 0, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	var count int
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*)::int
		 FROM expertise_runs r
		 INNER JOIN expertise_domains d ON d.id = r.domain_id
		 WHERE r.domain_id = $1 AND %s`,
		scopeSQL,
	), b.args...).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	return count, nil
}

// RunHumanFlags returns the had_human_in_loop flag for each run of a visible
// domain ordered by run_index ASC.
func (s *ExpertiseMetricsStore) RunHumanFlags(
	ctx context.Context,
	domainID string,
) ([]ExpertiseHumanFlagRecord, error) {
	const op = "expertise run human flags"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(domainID) == "" {
		return []ExpertiseHumanFlagRecord{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT r.had_human_in_loop, r.run_index
		 FROM expertise_runs r
		 INNER JOIN expertise_domains d ON d.id = r.domain_id
		 WHERE r.domain_id = $1 AND %s
		 ORDER BY r.run_index ASC`,
		scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseHumanFlagRecord, 0)
	for rows.Next() {
		var rec ExpertiseHumanFlagRecord
		if err := rows.Scan(&rec.HadHumanInLoop, &rec.RunIndex); err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, err)
		}
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

// LessonStats summarizes active lesson count, total hits and unused lessons
// for one visible domain (baseline lessonStats).
func (s *ExpertiseMetricsStore) LessonStats(
	ctx context.Context,
	domainID string,
) (ExpertiseLessonStatsRecord, error) {
	const op = "expertise lesson stats"
	if err := s.ready(op, ctx); err != nil {
		return ExpertiseLessonStatsRecord{}, err
	}
	if strings.TrimSpace(domainID) == "" {
		return ExpertiseLessonStatsRecord{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	var rec ExpertiseLessonStatsRecord
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*)::int,
		        COALESCE(sum(l.hit_count), 0)::int,
		        count(*) FILTER (WHERE l.hit_count = 0)::int
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE l.domain_id = $1 AND l.status = 'active' AND %s`,
		scopeSQL,
	), b.args...).Scan(&rec.Total, &rec.Hits, &rec.Unused)
	if err != nil {
		return ExpertiseLessonStatsRecord{}, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	return rec, nil
}

// LayerCounts counts active lessons by non-null layer for one visible domain.
func (s *ExpertiseMetricsStore) LayerCounts(
	ctx context.Context,
	domainID string,
) (map[string]int, error) {
	const op = "expertise layer counts"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	result := make(map[string]int)
	if strings.TrimSpace(domainID) == "" {
		return result, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT l.layer, count(*)::int
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE l.domain_id = $1 AND l.status = 'active'
		   AND l.layer IS NOT NULL AND %s
		 GROUP BY l.layer`,
		scopeSQL,
	), b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var layer string
		var count int
		if err := rows.Scan(&layer, &count); err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, err)
		}
		if layer != "" {
			result[layer] = count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

// CanonAnchorCounts counts active lessons by canon_anchor, including
// unanchored lessons (baseline canonAnchorCounts).
func (s *ExpertiseMetricsStore) CanonAnchorCounts(
	ctx context.Context,
	domainID string,
) (*ExpertiseCanonAnchorCounts, error) {
	const op = "expertise canon anchor counts"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	result := &ExpertiseCanonAnchorCounts{ByKey: map[string]int{}}
	if strings.TrimSpace(domainID) == "" {
		return result, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT l.canon_anchor, count(*)::int
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE l.domain_id = $1 AND l.status = 'active' AND %s
		 GROUP BY l.canon_anchor`,
		scopeSQL,
	), b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var anchor sql.NullString
		var count int
		if err := rows.Scan(&anchor, &count); err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, err)
		}
		if anchor.Valid && anchor.String != "" {
			result.ByKey[anchor.String] = count
		} else {
			result.Unanchored += count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

// SetHitDecision sets or clears a person's verdict on one hit visible through
// its domain scope (baseline setHitDecision).
func (s *ExpertiseMetricsStore) SetHitDecision(
	ctx context.Context,
	hitID string,
	decision *string,
) (*ExpertiseHitDecisionRecord, error) {
	const op = "set expertise hit decision"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(hitID) == "" {
		return nil, expertiseInvalid(op, "hit id is required")
	}
	if decision != nil && !core.IsValidExpertiseHitDecision(*decision) {
		return nil, expertiseInvalid(op, "decision must be agree, reject or incident")
	}
	now := s.clock()
	var decisionAtArg any
	if decision != nil {
		decisionAtArg = now
	}
	b := &expertiseSQLBuilder{args: []any{hitID, expertiseStringPtrArg(decision), decisionAtArg}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`UPDATE expertise_hits h
		 SET user_decision = $2::text,
		     user_decision_at = $3
		 WHERE h.id::text = $1
		   AND EXISTS (
		     SELECT 1 FROM expertise_domains d
		     WHERE d.id = h.domain_id AND %s
		   )
		 RETURNING h.id::text, h.user_decision, h.user_decision_at`,
		scopeSQL,
	)
	rec := &ExpertiseHitDecisionRecord{}
	var decisionOut sql.NullString
	var decisionAt sql.NullTime
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&rec.ID, &decisionOut, &decisionAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	rec.UserDecision = expertiseNullableStringPtr(decisionOut)
	rec.UserDecisionAt = expertiseNullableTimePtr(decisionAt)
	return rec, nil
}

func (s *ExpertiseMetricsStore) lockDomain(
	ctx context.Context,
	tx *sql.Tx,
	domainID string,
	requireAnchor bool,
) (bool, error) {
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	anchor := ""
	if requireAnchor {
		anchor = " AND d.anchor_chosen_at IS NOT NULL"
	}
	var id string
	err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT d.id FROM expertise_domains d WHERE d.id = $1%s AND %s FOR UPDATE`,
		anchor, scopeSQL,
	), b.args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("knowledge/store: lock expertise domain: %w", err)
	}
	return true, nil
}

// CreateRun inserts one run on a visible domain. RunIndex is computed as
// max+1 when omitted. Missing/out-of-scope domain returns (nil, nil).
func (s *ExpertiseMetricsStore) CreateRun(
	ctx context.Context,
	input CreateExpertiseRunInput,
) (*ExpertiseRunRecord, error) {
	const op = "create expertise run"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.DomainID) == "" {
		return nil, expertiseInvalid(op, "domain id is required")
	}
	if strings.TrimSpace(input.ActorType) == "" || strings.TrimSpace(input.ActorID) == "" ||
		strings.TrimSpace(input.SubjectType) == "" || strings.TrimSpace(input.SubjectID) == "" {
		return nil, expertiseInvalid(op, "actor and subject are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	found, err := s.lockDomain(ctx, tx, input.DomainID, false)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	runIndex := 0
	if input.RunIndex != nil {
		runIndex = *input.RunIndex
	} else {
		var prior sql.NullInt32
		if err := tx.QueryRowContext(ctx,
			`SELECT max(run_index) FROM expertise_runs WHERE domain_id = $1`,
			input.DomainID,
		).Scan(&prior); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		runIndex = 1
		if prior.Valid {
			runIndex = int(prior.Int32) + 1
		}
	}
	now := s.clock()
	startedAt := now
	if input.StartedAt != nil {
		startedAt = input.StartedAt.UTC()
	}
	var id string
	err = tx.QueryRowContext(ctx,
		`INSERT INTO expertise_runs (
			domain_id, run_index, is_seed_run, actor_type, actor_id, subject_type,
			subject_id, window_start, window_end, reflection_key, had_human_in_loop,
			user_id, workspace_id, instance_count, refine_count, new_count,
			started_at, completed_at, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11,
			$12, $13, $14, $15, $16, $17, $18, $19, $19, $19
		) RETURNING id::text`,
		input.DomainID, runIndex, input.IsSeedRun, input.ActorType, input.ActorID,
		input.SubjectType, input.SubjectID, expertiseTimePtrArg(input.WindowStart),
		expertiseTimePtrArg(input.WindowEnd), expertiseStringPtrArg(input.ReflectionKey),
		input.HadHumanInLoop, s.scope.userID, workspaceArg(s.scope),
		input.InstanceCount, input.RefineCount, input.NewCount, startedAt,
		expertiseTimePtrArg(input.CompletedAt), now,
	).Scan(&id)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return s.findRunByID(ctx, id)
}

func (s *ExpertiseMetricsStore) findRunByID(
	ctx context.Context,
	runID string,
) (*ExpertiseRunRecord, error) {
	query := fmt.Sprintf(`SELECT %s FROM expertise_runs WHERE id::text = $1`, expertiseRunColumns)
	rec, err := scanExpertiseRun(s.db.QueryRowContext(ctx, query, runID))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find expertise run: %w", err)
	}
	return rec, nil
}

// CreateHit inserts one hit on a visible domain; composite foreign keys
// enforce that the run and lesson belong to the same domain.
func (s *ExpertiseMetricsStore) CreateHit(
	ctx context.Context,
	input CreateExpertiseHitInput,
) (*ExpertiseHitRecord, error) {
	const op = "create expertise hit"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.LessonID) == "" ||
		strings.TrimSpace(input.DomainID) == "" || strings.TrimSpace(input.Outcome) == "" {
		return nil, expertiseInvalid(op, "run id, lesson id, domain id and outcome are required")
	}
	if input.Outcome != "pass" && input.Outcome != "violation" {
		return nil, expertiseInvalid(op, "outcome must be pass or violation")
	}
	if input.UserDecision != nil && !core.IsValidExpertiseHitDecision(*input.UserDecision) {
		return nil, expertiseInvalid(op, "decision must be agree, reject or incident")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &expertiseSQLBuilder{args: []any{input.DomainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	var domainID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT d.id FROM expertise_domains d WHERE d.id = $1 AND %s`, scopeSQL,
	), b.args...).Scan(&domainID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: verify domain: %w", op, err)
	}
	now := s.clock()
	var id string
	err = tx.QueryRowContext(ctx,
		`INSERT INTO expertise_hits (
			run_id, lesson_id, domain_id, outcome, "where", note, example,
			severity, evidence_id, operation_id, source_check_result_id,
			source_message_id, user_decision, user_decision_at, created_at
		) VALUES (
			$1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9::uuid, $10,
			$11::uuid, $12, $13, $14, $15
		) RETURNING id::text`,
		input.RunID, input.LessonID, input.DomainID, input.Outcome,
		expertiseStringPtrArg(input.Where), expertiseStringPtrArg(input.Note),
		expertiseStringPtrArg(input.Example), expertiseStringPtrArg(input.Severity),
		expertiseStringPtrArg(input.EvidenceID), expertiseStringPtrArg(input.OperationID),
		expertiseStringPtrArg(input.SourceCheckResultID),
		expertiseStringPtrArg(input.SourceMessageID),
		expertiseStringPtrArg(input.UserDecision),
		expertiseTimePtrArg(input.UserDecisionAt), now,
	).Scan(&id)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	query := fmt.Sprintf(`SELECT %s FROM expertise_hits WHERE id::text = $1`, expertiseHitColumns)
	rec, err := scanExpertiseHit(s.db.QueryRowContext(ctx, query, id))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: read hit: %w", op, err)
	}
	return rec, nil
}

// CreateSnapshot inserts one snapshot for a visible domain. Unique
// (domain_id, run_index) conflicts map to ErrConflict.
func (s *ExpertiseMetricsStore) CreateSnapshot(
	ctx context.Context,
	input CreateExpertiseSnapshotInput,
) (*ExpertiseSnapshotRecord, error) {
	const op = "create expertise snapshot"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.DomainID) == "" {
		return nil, expertiseInvalid(op, "domain id is required")
	}
	layerCountsArg, err := expertiseJSONArg("layer_counts", defaultJSONArray(input.LayerCounts))
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &expertiseSQLBuilder{args: []any{input.DomainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	var domainID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT d.id FROM expertise_domains d WHERE d.id = $1 AND %s`, scopeSQL,
	), b.args...).Scan(&domainID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: verify domain: %w", op, err)
	}
	now := s.clock()
	var id string
	err = tx.QueryRowContext(ctx,
		`INSERT INTO expertise_domain_snapshots (
			domain_id, run_id, run_index, learned_total, retired_total, active_count,
			compiled_count, layer_counts, p_inf, tau, maturity, fit_sample_size,
			fit_r2, fit_confidence, fit_computed_at, tau_pinned, observed_span,
			plateau_kind, layer_coverage, canon_coverage, active_rate, captured_at
		) VALUES (
			$1, $2::uuid, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, $11, $12,
			$13, $14, $15, $16, $17, $18, $19, $20, $21, $22
		) RETURNING id::text`,
		input.DomainID, expertiseStringPtrArg(input.RunID), input.RunIndex,
		input.LearnedTotal, input.RetiredTotal, input.ActiveCount, input.CompiledCount,
		layerCountsArg, expertiseFloatArg(input.PInf), expertiseFloatArg(input.Tau),
		expertiseFloatArg(input.Maturity), expertiseIntPtrArg(input.FitSampleSize),
		expertiseFloatArg(input.FitR2), expertiseStringPtrArg(input.FitConfidence),
		expertiseTimePtrArg(input.FitComputedAt), input.TauPinned,
		expertiseFloatArg(input.ObservedSpan), expertiseStringPtrArg(input.PlateauKind),
		expertiseFloatArg(input.LayerCoverage), expertiseFloatArg(input.CanonCoverage),
		expertiseFloatArg(input.ActiveRate), now,
	).Scan(&id)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	query := fmt.Sprintf(
		`SELECT %s FROM expertise_domain_snapshots s WHERE s.id::text = $1`,
		expertiseSnapshotColumns,
	)
	rec, err := scanExpertiseSnapshot(s.db.QueryRowContext(ctx, query, id))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: read snapshot: %w", op, err)
	}
	return rec, nil
}

// UpdateSnapshotFit patches backfilled fit columns of one snapshot visible
// through its domain scope. It reports whether a row matched.
func (s *ExpertiseMetricsStore) UpdateSnapshotFit(
	ctx context.Context,
	snapshotID string,
	patch ExpertiseSnapshotFitPatch,
) (bool, error) {
	const op = "update expertise snapshot fit"
	if err := s.ready(op, ctx); err != nil {
		return false, err
	}
	if strings.TrimSpace(snapshotID) == "" {
		return false, expertiseInvalid(op, "snapshot id is required")
	}
	args := []any{snapshotID}
	sets := make([]string, 0, 13)
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if patch.PInf.Set {
		add("p_inf", patch.PInf.Value)
	}
	if patch.Tau.Set {
		add("tau", patch.Tau.Value)
	}
	if patch.Maturity.Set {
		add("maturity", patch.Maturity.Value)
	}
	if patch.FitSampleSize.Set {
		add("fit_sample_size", patch.FitSampleSize.Value)
	}
	if patch.FitR2.Set {
		add("fit_r2", patch.FitR2.Value)
	}
	if patch.FitConfidence.Set {
		add("fit_confidence", nullableText(patch.FitConfidence.Value))
	}
	if patch.FitComputedAt.Set {
		add("fit_computed_at", expertiseTimePtrArg(patch.FitComputedAt.Value))
	}
	if patch.TauPinned.Set {
		add("tau_pinned", patch.TauPinned.Value)
	}
	if patch.ObservedSpan.Set {
		add("observed_span", patch.ObservedSpan.Value)
	}
	if patch.PlateauKind.Set {
		add("plateau_kind", nullableText(patch.PlateauKind.Value))
	}
	if patch.LayerCoverage.Set {
		add("layer_coverage", patch.LayerCoverage.Value)
	}
	if patch.CanonCoverage.Set {
		add("canon_coverage", patch.CanonCoverage.Value)
	}
	if patch.ActiveRate.Set {
		add("active_rate", patch.ActiveRate.Value)
	}
	if len(sets) == 0 {
		b := &expertiseSQLBuilder{args: []any{snapshotID}}
		scopeSQL := b.domainPredicate("d", s.scope)
		var exists int
		err := s.db.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT 1 FROM expertise_domain_snapshots s
			 INNER JOIN expertise_domains d ON d.id = s.domain_id
			 WHERE s.id::text = $1 AND %s LIMIT 1`,
			scopeSQL,
		), b.args...).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("knowledge/store: %s: %w", op, err)
		}
		return true, nil
	}
	b := &expertiseSQLBuilder{args: args}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`UPDATE expertise_domain_snapshots s SET %s
		 WHERE s.id::text = $1
		   AND EXISTS (SELECT 1 FROM expertise_domains d WHERE d.id = s.domain_id AND %s)
		 RETURNING s.id::text`,
		strings.Join(sets, ", "), scopeSQL,
	)
	var id string
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError(op, ctx, err)
	}
	return true, nil
}
