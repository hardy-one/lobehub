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

// ExpertiseLessonStore persists expertise_lessons, expertise_lesson_revisions
// and lineage/rule queries for one caller and scope. Construct one per request;
// it is immutable after construction and safe for concurrent use.
type ExpertiseLessonStore struct {
	db    *sql.DB
	scope expertiseScope
	now   func() time.Time
}

// NewExpertiseLessonStore creates a per-request lesson/rule store. A nil db
// is accepted; every operation then returns ErrNilDB.
func NewExpertiseLessonStore(db *sql.DB, opts ExpertiseStoreOptions) *ExpertiseLessonStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ExpertiseLessonStore{
		db:    db,
		scope: newExpertiseScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ExpertiseLessonStore) clock() time.Time {
	return s.now().UTC()
}

func (s *ExpertiseLessonStore) ready(op string, ctx context.Context) error {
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

// FindLesson returns one lesson visible through its domain scope, or nil when
// missing or out of scope.
func (s *ExpertiseLessonStore) FindLesson(
	ctx context.Context,
	lessonID string,
) (*ExpertiseLessonRecord, error) {
	const op = "find expertise lesson"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(lessonID) == "" {
		return nil, nil
	}
	b := &expertiseSQLBuilder{args: []any{lessonID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE l.id::text = $1 AND %s
		 LIMIT 1`,
		expertiseLessonSelectColumns, scopeSQL,
	)
	rec, err := scanExpertiseLesson(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	return rec, nil
}

// ListLessons lists active lessons in a visible domain ordered by hit_count
// DESC, code ASC with computed usage tiers (baseline listLessons).
func (s *ExpertiseLessonStore) ListLessons(
	ctx context.Context,
	domainID string,
	layer *string,
	search *string,
) ([]ExpertiseLessonWithTier, error) {
	const op = "list expertise lessons"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(domainID) == "" {
		return []ExpertiseLessonWithTier{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{domainID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	conditions := []string{"l.domain_id = $1", "l.status = 'active'", scopeSQL}
	if layer != nil && *layer != "" {
		conditions = append(conditions, fmt.Sprintf("l.layer = %s", b.add(*layer)))
	}
	if search != nil && *search != "" {
		conditions = append(conditions, fmt.Sprintf("l.title ILIKE %s", b.add("%"+*search+"%")))
	}
	query := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE %s
		 ORDER BY l.hit_count DESC, l.code ASC`,
		expertiseLessonSelectColumns, strings.Join(conditions, " AND "),
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	lessons := make([]*ExpertiseLessonRecord, 0)
	maxHit := 0
	for rows.Next() {
		rec, scanErr := scanExpertiseLesson(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, scanErr)
		}
		if rec == nil {
			continue
		}
		if rec.HitCount > maxHit {
			maxHit = rec.HitCount
		}
		lessons = append(lessons, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	result := make([]ExpertiseLessonWithTier, 0, len(lessons))
	for _, lesson := range lessons {
		result = append(result, ExpertiseLessonWithTier{
			Lesson: lesson,
			Tier:   core.ExpertiseLessonTier(lesson.HitCount, maxHit),
		})
	}
	return result, nil
}

// ListLessonHits lists recent hits of one lesson together with run/topic
// metadata (baseline listLessonHits). limit <= 0 defaults to 20.
func (s *ExpertiseLessonStore) ListLessonHits(
	ctx context.Context,
	lessonID string,
	limit int,
) ([]ExpertiseLessonHitRecord, error) {
	const op = "list expertise lesson hits"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(lessonID) == "" {
		return []ExpertiseLessonHitRecord{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	b := &expertiseSQLBuilder{args: []any{lessonID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	limitArg := b.add(limit)
	query := fmt.Sprintf(
		`SELECT h.created_at, h.example, h.note, h.outcome, r.run_index,
		        COALESCE(t.title, r.subject_id), h.severity, r.subject_id,
		        r.subject_type, h."where"
		 FROM expertise_hits h
		 INNER JOIN expertise_runs r ON r.id = h.run_id
		 INNER JOIN expertise_domains d ON d.id = h.domain_id
		 LEFT JOIN topics t ON r.subject_type = 'topic' AND t.id = r.subject_id
		 WHERE h.lesson_id::text = $1 AND %s
		 ORDER BY h.created_at DESC
		 LIMIT %s`,
		scopeSQL, limitArg,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseLessonHitRecord, 0)
	for rows.Next() {
		var (
			rec                     ExpertiseLessonHitRecord
			example, note, severity sql.NullString
			where                   sql.NullString
		)
		if err := rows.Scan(
			&rec.CreatedAt, &example, &note, &rec.Outcome, &rec.RunIndex,
			&rec.RunTitle, &severity, &rec.SubjectID, &rec.SubjectType, &where,
		); err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, err)
		}
		rec.Example = expertiseNullableStringPtr(example)
		rec.Note = expertiseNullableStringPtr(note)
		rec.Severity = expertiseNullableStringPtr(severity)
		rec.Where = expertiseNullableStringPtr(where)
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

func (s *ExpertiseLessonStore) lockDomainTx(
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
	query := fmt.Sprintf(
		`SELECT d.id FROM expertise_domains d
		 WHERE d.id = $1%s AND %s
		 FOR UPDATE`,
		anchor, scopeSQL,
	)
	var id string
	err := tx.QueryRowContext(ctx, query, b.args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("knowledge/store: lock expertise domain: %w", err)
	}
	return true, nil
}

func (s *ExpertiseLessonStore) nextLessonCodeTx(
	ctx context.Context,
	tx *sql.Tx,
	op, domainID string,
) (string, error) {
	rows, err := tx.QueryContext(
		ctx,
		`SELECT l.code FROM expertise_lessons l WHERE l.domain_id = $1`,
		domainID,
	)
	if err != nil {
		return "", fmt.Errorf("knowledge/store: %s: list lesson codes: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	codes := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return "", fmt.Errorf("knowledge/store: %s: scan lesson code: %w", op, err)
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("knowledge/store: %s: iterate lesson codes: %w", op, err)
	}
	return core.NextExpertiseLessonCode(codes), nil
}

// TeachLesson stores a directly taught lesson with a domain-unique P-nn code
// (baseline teachLesson). Missing/out-of-scope domain returns (nil, nil).
func (s *ExpertiseLessonStore) TeachLesson(
	ctx context.Context,
	input TeachLessonInput,
) (*TeachLessonResult, error) {
	const op = "teach expertise lesson"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.DomainID) == "" {
		return nil, expertiseInvalid(op, "domain id is required")
	}
	text := strings.TrimSpace(input.Text)
	if text == "" {
		return nil, expertiseInvalid(op, "text is required")
	}
	title := core.ExpertiseLessonTitleFromText(text)
	sections := []core.ExpertiseLessonSection{{Key: "rule", Body: text}}
	sectionsArg, err := expertiseJSONArg("sections", sections)
	if err != nil {
		return nil, err
	}
	now := s.clock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	found, err := s.lockDomainTx(ctx, tx, input.DomainID, true)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	code, err := s.nextLessonCodeTx(ctx, tx, op, input.DomainID)
	if err != nil {
		return nil, err
	}
	var id string
	err = tx.QueryRowContext(ctx,
		`INSERT INTO expertise_lessons (
			domain_id, created_by_user_id, code, polarity, title, sections,
			accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, 'rule', $4, $5::jsonb, $6, $6, $6)
		RETURNING id`,
		input.DomainID, s.scope.userID, code, title, sectionsArg, now,
	).Scan(&id)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &TeachLessonResult{ID: id, Code: code}, nil
}

// ReviseLesson records a conversational correction as a new revision and
// folds it into the lesson's limits section (baseline reviseLesson).
func (s *ExpertiseLessonStore) ReviseLesson(
	ctx context.Context,
	lessonID, feedback string,
) (*ReviseLessonResult, error) {
	const op = "revise expertise lesson"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(lessonID) == "" {
		return nil, expertiseInvalid(op, "lesson id is required")
	}
	text := strings.TrimSpace(feedback)
	if text == "" {
		return nil, expertiseInvalid(op, "text is required")
	}
	now := s.clock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	b := &expertiseSQLBuilder{args: []any{lessonID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	selectQuery := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE l.id::text = $1 AND %s
		 FOR UPDATE OF l`,
		expertiseLessonSelectColumns, scopeSQL,
	)
	lesson, err := scanExpertiseLesson(tx.QueryRowContext(ctx, selectQuery, b.args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: lock lesson: %w", op, err)
	}
	if lesson == nil {
		return nil, nil
	}
	sections := core.ReviseExpertiseLessonSections(lesson.Sections, text)
	sectionsArg, err := expertiseJSONArg("sections", sections)
	if err != nil {
		return nil, err
	}
	revision := lesson.CurrentRevision + 1
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO expertise_lesson_revisions (
			lesson_id, revision, sections, feedback, changed_by, kind,
			prev_title, changed_by_user_id, created_at
		) VALUES ($1, $2, $3::jsonb, $4, 'user', 'user-feedback', $5, $6, $7)`,
		lesson.ID, revision, sectionsArg, text, lesson.Title, s.scope.userID, now,
	); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE expertise_lessons
		 SET current_revision = $2, sections = $3::jsonb, updated_at = $4
		 WHERE id = $1`,
		lesson.ID, revision, sectionsArg, now,
	); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &ReviseLessonResult{ID: lesson.ID, Revision: revision}, nil
}

// ListLessonRevisions lists the edit history newest-first, following
// salvagedFromId re-files up to 16 hops (baseline listLessonRevisions).
// limit <= 0 defaults to 10.
func (s *ExpertiseLessonStore) ListLessonRevisions(
	ctx context.Context,
	lessonID string,
	limit int,
) ([]ExpertiseLessonRevisionView, error) {
	const op = "list expertise lesson revisions"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(lessonID) == "" {
		return []ExpertiseLessonRevisionView{}, nil
	}
	if limit <= 0 {
		limit = 10
	}
	chain := []string{lessonID}
	for depth := 0; depth < 16; depth++ {
		current := chain[len(chain)-1]
		b := &expertiseSQLBuilder{args: []any{current}}
		scopeSQL := b.domainPredicate("d", s.scope)
		query := fmt.Sprintf(
			`SELECT l.salvaged_from_id
			 FROM expertise_lessons l
			 INNER JOIN expertise_domains d ON d.id = l.domain_id
			 WHERE l.id::text = $1 AND %s
			 LIMIT 1`,
			scopeSQL,
		)
		var previous sql.NullString
		err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&previous)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: resolve lineage: %w", op, err)
		}
		if !previous.Valid || previous.String == "" {
			break
		}
		if containsString(chain, previous.String) {
			break
		}
		chain = append(chain, previous.String)
	}

	b := &expertiseSQLBuilder{args: []any{chain}}
	scopeSQL := b.domainPredicate("d", s.scope)
	limitArg := b.add(limit)
	query := fmt.Sprintf(
		`SELECT r.id::text, r.revision, r.feedback, r.changed_by, r.kind, r.prev_title,
		        r.created_at, r.changed_by_user_id
		 FROM expertise_lesson_revisions r
		 INNER JOIN expertise_lessons l ON l.id = r.lesson_id
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE r.lesson_id::text = ANY($1::text[]) AND %s
		 ORDER BY r.revision DESC, r.created_at DESC
		 LIMIT %s`,
		scopeSQL, limitArg,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseLessonRevisionView, 0)
	for rows.Next() {
		var (
			rec             ExpertiseLessonRevisionView
			feedback, prev  sql.NullString
			changedByUserID sql.NullString
		)
		if err := rows.Scan(
			&rec.ID, &rec.Revision, &feedback, &rec.ChangedBy, &rec.Kind,
			&prev, &rec.CreatedAt, &changedByUserID,
		); err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, err)
		}
		rec.Feedback = expertiseNullableStringPtr(feedback)
		rec.PrevTitle = expertiseNullableStringPtr(prev)
		rec.ByViewer = changedByUserID.Valid && changedByUserID.String == s.scope.userID
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// RestoreLesson returns a retired lesson to active status; a lesson archived
// by a merge is not restorable (baseline restoreLesson).
func (s *ExpertiseLessonStore) RestoreLesson(ctx context.Context, lessonID string) (bool, error) {
	const op = "restore expertise lesson"
	if err := s.ready(op, ctx); err != nil {
		return false, err
	}
	if strings.TrimSpace(lessonID) == "" {
		return false, expertiseInvalid(op, "lesson id is required")
	}
	b := &expertiseSQLBuilder{args: []any{lessonID, s.clock()}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`UPDATE expertise_lessons l
		 SET retired_at = NULL, status = 'active', updated_at = $2
		 FROM expertise_domains d
		 WHERE l.id::text = $1 AND l.domain_id = d.id AND %s
		   AND (l.rejected_reason IS NULL OR l.rejected_reason NOT LIKE 'merged-into:%%')
		 RETURNING l.id`,
		scopeSQL,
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

// RetireLesson marks a lesson retired while keeping the row (baseline
// retireLesson).
func (s *ExpertiseLessonStore) RetireLesson(ctx context.Context, lessonID string) (bool, error) {
	const op = "retire expertise lesson"
	if err := s.ready(op, ctx); err != nil {
		return false, err
	}
	if strings.TrimSpace(lessonID) == "" {
		return false, expertiseInvalid(op, "lesson id is required")
	}
	now := s.clock()
	b := &expertiseSQLBuilder{args: []any{lessonID, now, now}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`UPDATE expertise_lessons l
		 SET status = 'retired', retired_at = $2, updated_at = $3
		 FROM expertise_domains d
		 WHERE l.id::text = $1 AND l.domain_id = d.id AND %s
		 RETURNING l.id`,
		scopeSQL,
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

// resolveLessonLineages loads scoped lesson lineage edges and resolves each
// root's ordered lineage (baseline resolveLineages).
func (s *ExpertiseLessonStore) resolveLessonLineages(
	ctx context.Context,
	q expertiseQueryer,
	roots []string,
) (map[string][]string, error) {
	parents := map[string][]string{}
	frontier := uniqueStrings(roots)
	for depth := 0; depth <= 16 && len(frontier) > 0; depth++ {
		b := &expertiseSQLBuilder{args: []any{frontier}}
		scopeSQL := b.domainPredicate("d", s.scope)
		query := fmt.Sprintf(
			`SELECT l.id, l.generalized_from_ids, l.salvaged_from_id
			 FROM expertise_lessons l
			 INNER JOIN expertise_domains d ON d.id = l.domain_id
			 WHERE l.id::text = ANY($1::text[]) AND %s`,
			scopeSQL,
		)
		rows, err := q.QueryContext(ctx, query, b.args...)
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: resolve lesson lineage: %w", err)
		}
		next := make([]string, 0)
		for rows.Next() {
			var (
				id             string
				generalizedRaw []byte
				salvagedFromID sql.NullString
			)
			if err := rows.Scan(&id, &generalizedRaw, &salvagedFromID); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("knowledge/store: resolve lesson lineage: scan row: %w", err)
			}
			edges := expertiseStringSliceFromJSON(generalizedRaw)
			if salvagedFromID.Valid && salvagedFromID.String != "" {
				edges = append(edges, salvagedFromID.String)
			}
			parents[id] = edges
			for _, edge := range edges {
				if edge == "" {
					continue
				}
				if _, loaded := parents[edge]; !loaded {
					next = append(next, edge)
				}
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("knowledge/store: resolve lesson lineage: iterate rows: %w", err)
		}
		_ = rows.Close()
		frontier = uniqueStrings(next)
	}
	result := make(map[string][]string, len(roots))
	for _, root := range roots {
		result[root] = core.ResolveExpertiseLineage(root, parents)
	}
	return result, nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

// ListLessonSources returns lineage hits for one lesson (baseline
// listLessonSources). limit <= 0 defaults to 20.
func (s *ExpertiseLessonStore) ListLessonSources(
	ctx context.Context,
	lessonID string,
	limit int,
) ([]ExpertiseLessonSourceRecord, error) {
	const op = "list expertise lesson sources"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(lessonID) == "" {
		return []ExpertiseLessonSourceRecord{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	lineages, err := s.resolveLessonLineages(ctx, s.db, []string{lessonID})
	if err != nil {
		return nil, err
	}
	lineage := lineages[lessonID]
	if len(lineage) == 0 {
		return []ExpertiseLessonSourceRecord{}, nil
	}
	b := &expertiseSQLBuilder{args: []any{lineage}}
	scopeSQL := b.domainPredicate("d", s.scope)
	topicScope := b.workspaceVisibilityPredicate("t", s.scope, true)
	documentScope := b.workspaceVisibilityPredicate("doc", s.scope, true)
	ownerUser := b.add(s.scope.userID)
	limitArg := b.add(limit)
	query := fmt.Sprintf(
		`SELECT vr.acceptance_id::text, vcr.check_item_title, h.created_at, h.example,
		        doc.file_id, doc.id,
		        (COALESCE(r.reflection_key, '') LIKE 'acceptance:%%'),
		        CASE WHEN r.reflection_key LIKE 'material:%%'
		             THEN split_part(r.reflection_key, ':', 2) END,
		        h.id::text, h.source_message_id,
		        (vcr.user_decision_detail ->> 'comment'), vr.round_index,
		        h.severity, t.agent_id, t.id, h.user_decision, h."where"
		 FROM expertise_hits h
		 INNER JOIN expertise_domains d ON d.id = h.domain_id
		 INNER JOIN expertise_runs r ON r.id = h.run_id
		 LEFT JOIN topics t ON r.subject_type = 'topic'
		   AND t.id = r.subject_id AND %s
		 LEFT JOIN documents doc ON r.subject_type = 'document'
		   AND doc.id = r.subject_id AND %s
		 LEFT JOIN verify_check_results vcr ON vcr.id = h.source_check_result_id
		 LEFT JOIN verify_runs vr ON vr.id = vcr.verify_run_id
		 WHERE h.lesson_id::text = ANY($1::text[]) AND %s
		   AND (vcr.user_id = %s OR vr.visibility = 'public'
		        OR (vcr.id IS NULL AND r.user_id = %s))
		 ORDER BY h.created_at DESC
		 LIMIT %s`,
		topicScope, documentScope, scopeSQL, ownerUser, ownerUser, limitArg,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ExpertiseLessonSourceRecord, 0)
	for rows.Next() {
		var (
			rec                                        ExpertiseLessonSourceRecord
			acceptanceID, checkTitle, example          sql.NullString
			documentFileID, documentID, materialType   sql.NullString
			messageID, reviewerComment, severity       sql.NullString
			topicAgentID, topicID, userDecision, where sql.NullString
			roundIndex                                 sql.NullInt32
		)
		if err := rows.Scan(
			&acceptanceID, &checkTitle, &rec.CreatedAt, &example,
			&documentFileID, &documentID, &rec.FromAcceptance, &materialType,
			&rec.ID, &messageID, &reviewerComment, &roundIndex,
			&severity, &topicAgentID, &topicID, &userDecision, &where,
		); err != nil {
			return nil, fmt.Errorf("knowledge/store: %s: scan row: %w", op, err)
		}
		rec.AcceptanceID = expertiseNullableStringPtr(acceptanceID)
		rec.CheckTitle = expertiseNullableStringPtr(checkTitle)
		rec.Example = expertiseNullableStringPtr(example)
		rec.DocumentFileID = expertiseNullableStringPtr(documentFileID)
		rec.DocumentID = expertiseNullableStringPtr(documentID)
		rec.MaterialType = expertiseNullableStringPtr(materialType)
		rec.MessageID = expertiseNullableStringPtr(messageID)
		rec.ReviewerComment = expertiseNullableStringPtr(reviewerComment)
		rec.RoundIndex = expertiseNullableIntPtr(roundIndex)
		rec.Severity = expertiseNullableStringPtr(severity)
		rec.TopicAgentID = expertiseNullableStringPtr(topicAgentID)
		rec.TopicID = expertiseNullableStringPtr(topicID)
		rec.UserDecision = expertiseNullableStringPtr(userDecision)
		rec.Where = expertiseNullableStringPtr(where)
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: iterate rows: %w", op, err)
	}
	return result, nil
}
