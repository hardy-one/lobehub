package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func (s *ExpertiseLessonStore) lockLessonByID(
	ctx context.Context,
	q expertiseQueryer,
	lessonID string,
) (*ExpertiseLessonRecord, error) {
	b := &expertiseSQLBuilder{args: []any{lessonID}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE l.id::text = $1 AND %s
		 FOR UPDATE OF l`,
		expertiseLessonSelectColumns, scopeSQL,
	)
	return scanExpertiseLesson(q.QueryRowContext(ctx, query, b.args...))
}

func (s *ExpertiseLessonStore) reachOfTx(
	ctx context.Context,
	q expertiseQueryer,
	domainID string,
) (string, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT b.agent_id FROM expertise_bindings b
		 WHERE b.domain_id = $1 AND b.enabled = TRUE`,
		domainID,
	)
	if err != nil {
		return "", fmt.Errorf("knowledge/store: resolve expertise reach: %w", err)
	}
	defer func() { _ = rows.Close() }()
	agentIDs := make([]string, 0)
	hasNonAgent := false
	for rows.Next() {
		var agentID sql.NullString
		if err := rows.Scan(&agentID); err != nil {
			return "", fmt.Errorf("knowledge/store: resolve expertise reach: scan row: %w", err)
		}
		if !agentID.Valid || agentID.String == "" {
			hasNonAgent = true
			continue
		}
		agentIDs = append(agentIDs, agentID.String)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("knowledge/store: resolve expertise reach: iterate rows: %w", err)
	}
	return core.ExpertiseReachKey(agentIDs, hasNonAgent), nil
}

func (s *ExpertiseLessonStore) sameReachTx(
	ctx context.Context,
	q expertiseQueryer,
	domainA, domainB string,
) (bool, error) {
	if domainA == domainB {
		return true, nil
	}
	reachA, err := s.reachOfTx(ctx, q, domainA)
	if err != nil {
		return false, err
	}
	reachB, err := s.reachOfTx(ctx, q, domainB)
	if err != nil {
		return false, err
	}
	return reachA == reachB, nil
}

func (s *ExpertiseLessonStore) insertRuleTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	input CreateRuleInput,
	now time.Time,
) (*CreateRuleResult, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, expertiseInvalid(op, "title is required")
	}
	if strings.TrimSpace(input.DomainID) == "" {
		return nil, expertiseInvalid(op, "domain id is required")
	}
	enforcement := core.ExpertiseEnforcementRemind
	if input.Enforcement != nil {
		if !core.IsValidExpertiseEnforcement(*input.Enforcement) {
			return nil, expertiseInvalid(op, "enforcement must be block or remind")
		}
		enforcement = *input.Enforcement
	}
	if input.Direction != nil && !core.IsValidExpertiseDirection(*input.Direction) {
		return nil, expertiseInvalid(op, "direction must be positive or negative")
	}
	compilability := core.ExpertiseCompilabilityNotCompilable
	if input.Compilability != nil {
		if !core.IsValidExpertiseCompilability(*input.Compilability) {
			return nil, expertiseInvalid(op, "compilability must be compiled, compilable or not-compilable")
		}
		compilability = *input.Compilability
	}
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
	var minSort sql.NullInt32
	if err := tx.QueryRowContext(ctx,
		`SELECT min(sort_order) FROM expertise_lessons WHERE domain_id = $1`,
		input.DomainID,
	).Scan(&minSort); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	sortOrder := 0
	if minSort.Valid {
		sortOrder = int(minSort.Int32) - 1
	}
	sections := core.ExpertiseLessonSectionsForRule(title, input.Why, input.How, input.Limits)
	sectionsArg, err := expertiseJSONArg("sections", sections)
	if err != nil {
		return nil, err
	}
	var id string
	err = tx.QueryRowContext(ctx,
		`INSERT INTO expertise_lessons (
			domain_id, created_by_user_id, code, polarity, title, sections,
			reason_kind, reason_source, enforcement, direction, compilability,
			origin_run_id, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, 'rule', $4, $5::jsonb, 'taste', 'reviewer', $6, $7, $8,
		          $9::uuid, $10, $11, $11, $11)
		RETURNING id::text, code`,
		input.DomainID, s.scope.userID, code, title, sectionsArg, enforcement,
		expertiseStringPtrArg(input.Direction), compilability,
		expertiseStringPtrArg(input.OriginRunID), sortOrder, now,
	).Scan(&id, &code)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &CreateRuleResult{ID: id, Code: code}, nil
}

// CreateRule creates one hand-written rule in a visible anchored domain
// (baseline createRule). Missing or out-of-scope domains return (nil, nil).
func (s *ExpertiseLessonStore) CreateRule(
	ctx context.Context,
	input CreateRuleInput,
) (*CreateRuleResult, error) {
	const op = "create expertise rule"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	now := s.clock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := s.insertRuleTx(ctx, tx, op, input, now)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return result, nil
}

// UpdateRule applies a field-level rule edit, versioning wording edits and
// leaving switches unversioned (baseline ExpertiseRuleRepository.updateRule).
// Missing or out-of-scope lessons return (nil, nil).
func (s *ExpertiseLessonStore) UpdateRule(
	ctx context.Context,
	lessonID string,
	patch core.ExpertiseRuleUpdatePatch,
) (*UpdateRuleResult, error) {
	const op = "update expertise rule"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(lessonID) == "" {
		return nil, expertiseInvalid(op, "lesson id is required")
	}
	if patch.Enforcement != nil && !core.IsValidExpertiseEnforcement(*patch.Enforcement) {
		return nil, expertiseInvalid(op, "enforcement must be block or remind")
	}
	if patch.Direction != nil && !core.IsValidExpertiseDirection(*patch.Direction) {
		return nil, expertiseInvalid(op, "direction must be positive or negative")
	}
	if patch.Compilability != nil && !core.IsValidExpertiseCompilability(*patch.Compilability) {
		return nil, expertiseInvalid(op, "compilability must be compiled, compilable or not-compilable")
	}
	if patch.ReasonKind != nil && !core.IsValidExpertiseReasonKind(*patch.ReasonKind) {
		return nil, expertiseInvalid(op, "reason kind must be mechanism or taste")
	}
	now := s.clock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	lesson, err := s.lockLessonByID(ctx, tx, lessonID)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: lock lesson: %w", op, err)
	}
	if lesson == nil {
		return nil, nil
	}
	plan, err := core.ApplyExpertiseRuleUpdate(core.ExpertiseRuleUpdateState{
		Title:           lesson.Title,
		Sections:        lesson.Sections,
		CurrentRevision: lesson.CurrentRevision,
	}, patch)
	if err != nil {
		return nil, expertiseInvalid(op, err.Error())
	}
	if plan.Versioned {
		sectionsArg, encodeErr := expertiseJSONArg("sections", plan.Sections)
		if encodeErr != nil {
			return nil, encodeErr
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO expertise_lesson_revisions (
				lesson_id, revision, sections, feedback, changed_by, kind,
				prev_title, changed_by_user_id, created_at
			) VALUES ($1::uuid, $2, $3::jsonb, $4, 'user', 'user-feedback', $5, $6, $7)`,
			lesson.ID, plan.Revision, sectionsArg, expertiseStringPtrArg(plan.Feedback),
			expertiseStringPtrArg(plan.PrevTitle), s.scope.userID, now,
		); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
	}
	args := []any{lesson.ID, now}
	sets := []string{"updated_at = $2"}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if plan.TitleChanged {
		add("title", plan.Title)
	}
	if plan.SectionsChanged {
		sectionsArg, encodeErr := expertiseJSONArg("sections", plan.Sections)
		if encodeErr != nil {
			return nil, encodeErr
		}
		args = append(args, sectionsArg)
		sets = append(sets, fmt.Sprintf("sections = $%d::jsonb", len(args)))
	}
	if plan.Versioned {
		add("current_revision", plan.Revision)
	}
	if plan.Enforcement != nil {
		add("enforcement", *plan.Enforcement)
	}
	if plan.Direction != nil {
		add("direction", *plan.Direction)
	}
	if plan.Compilability != nil {
		add("compilability", *plan.Compilability)
	}
	if plan.ReasonKind != nil {
		add("reason_kind", *plan.ReasonKind)
	}
	query := fmt.Sprintf(
		`UPDATE expertise_lessons SET %s WHERE id::text = $1`,
		strings.Join(sets, ", "),
	)
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &UpdateRuleResult{ID: lesson.ID, Revision: plan.Revision}, nil
}

// ReorderRule reorders one active lesson inside its group (baseline
// reorderRule). Missing domain or non-member lesson returns (nil, nil).
func (s *ExpertiseLessonStore) ReorderRule(
	ctx context.Context,
	domainID, lessonID string,
	beforeID *string,
) (*ReorderRuleResult, error) {
	const op = "reorder expertise rule"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(domainID) == "" || strings.TrimSpace(lessonID) == "" {
		return nil, expertiseInvalid(op, "domain id and lesson id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	found, err := s.lockDomainTx(ctx, tx, domainID, true)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	type orderRow struct {
		id        string
		sortOrder *int
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT l.id::text, l.sort_order
		 FROM expertise_lessons l
		 WHERE l.domain_id = $1 AND l.status = 'active'
		 ORDER BY l.sort_order ASC NULLS LAST, l.created_at ASC`,
		domainID,
	)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: load order: %w", op, err)
	}
	existing := make([]orderRow, 0)
	for rows.Next() {
		var (
			row       orderRow
			sortOrder sql.NullInt32
		)
		if err := rows.Scan(&row.id, &sortOrder); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("knowledge/store: %s: scan order row: %w", op, err)
		}
		row.sortOrder = expertiseNullableIntPtr(sortOrder)
		existing = append(existing, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("knowledge/store: %s: iterate order rows: %w", op, err)
	}
	_ = rows.Close()
	foundLesson := false
	for _, row := range existing {
		if row.id == lessonID {
			foundLesson = true
			break
		}
	}
	if !foundLesson {
		return nil, nil
	}
	order := make([]string, 0, len(existing))
	for _, row := range existing {
		if row.id != lessonID {
			order = append(order, row.id)
		}
	}
	at := -1
	if beforeID != nil && *beforeID != "" {
		for i, id := range order {
			if id == *beforeID {
				at = i
				break
			}
		}
	}
	if at == -1 {
		order = append(order, lessonID)
	} else {
		order = append(order, "")
		copy(order[at+1:], order[at:])
		order[at] = lessonID
	}
	current := make(map[string]*int, len(existing))
	for _, row := range existing {
		current[row.id] = row.sortOrder
	}
	now := s.clock()
	for index, id := range order {
		if current[id] != nil && *current[id] == index {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE expertise_lessons SET sort_order = $2, updated_at = $3 WHERE id::text = $1`,
			id, index, now,
		); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &ReorderRuleResult{DomainID: domainID, Order: order}, nil
}

// MoveRule files a rule under another group of the same reach (baseline
// moveRule). A rule with hits is re-created with salvaged_from_id pointing at
// the original, which is hidden as rejected with moved-to provenance.
func (s *ExpertiseLessonStore) MoveRule(
	ctx context.Context,
	lessonID, domainID string,
) (*MoveRuleResult, error) {
	const op = "move expertise rule"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(lessonID) == "" || strings.TrimSpace(domainID) == "" {
		return nil, expertiseInvalid(op, "lesson id and domain id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	lesson, err := s.lockLessonByID(ctx, tx, lessonID)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: lock lesson: %w", op, err)
	}
	if lesson == nil {
		return nil, nil
	}
	targetFound, err := s.lockDomainTx(ctx, tx, domainID, true)
	if err != nil {
		return nil, err
	}
	if !targetFound {
		return nil, nil
	}
	if lesson.DomainID == domainID {
		return &MoveRuleResult{ID: lesson.ID, DomainID: domainID}, nil
	}
	sameReach, err := s.sameReachTx(ctx, tx, lesson.DomainID, domainID)
	if err != nil {
		return nil, err
	}
	if !sameReach || lesson.Status != core.ExpertiseLessonStatusActive {
		return nil, nil
	}
	code, err := s.nextLessonCodeTx(ctx, tx, op, domainID)
	if err != nil {
		return nil, err
	}
	var lastSort sql.NullInt32
	if err := tx.QueryRowContext(ctx,
		`SELECT max(sort_order) FROM expertise_lessons WHERE domain_id = $1`,
		domainID,
	).Scan(&lastSort); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	sortOrder := 0
	if lastSort.Valid {
		sortOrder = int(lastSort.Int32) + 1
	}
	var hitCount int
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*)::int FROM expertise_hits WHERE lesson_id::text = $1`,
		lesson.ID,
	).Scan(&hitCount); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	now := s.clock()
	if hitCount == 0 {
		if _, err := tx.ExecContext(ctx,
			`UPDATE expertise_lessons
			 SET code = $2, domain_id = $3, sort_order = $4, updated_at = $5
			 WHERE id::text = $1`,
			lesson.ID, code, domainID, sortOrder, now,
		); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		return &MoveRuleResult{ID: lesson.ID, DomainID: domainID}, nil
	}

	sectionsArg, err := expertiseJSONArg("sections", lesson.Sections)
	if err != nil {
		return nil, err
	}
	var tagsArg any
	if lesson.Tags != nil {
		tagsArg = lesson.Tags
	}
	var generalizedArg any
	if lesson.GeneralizedFromIDs != nil {
		encoded, encodeErr := expertiseJSONArg("generalized_from_ids", lesson.GeneralizedFromIDs)
		if encodeErr != nil {
			return nil, encodeErr
		}
		generalizedArg = encoded
	}
	backtestArg, err := expertiseJSONArg("backtest", lesson.Backtest)
	if err != nil {
		return nil, err
	}
	var copyID string
	err = tx.QueryRowContext(ctx,
		`INSERT INTO expertise_lessons (
			domain_id, created_by_user_id, code, polarity, title, sections, layer,
			tags, canon_anchor, origin_run_id, origin_hit_id, status, rejected_reason,
			salvaged_from_id, retired_at, compilability, compiled_criterion_id,
			hit_count, hit_run_count, false_positive_count, last_hit_at,
			last_hit_run_id, generalized_from_ids, specificity, example_count,
			current_revision, accessed_at, created_at, updated_at, reason_kind,
			reason_source, backtest, sort_order, enforcement, direction
		) VALUES (
			$1, $2, $3, $4, $5, $6::jsonb, $7,
			$8::text[], $9, $10::uuid, $11::uuid, $12, $13,
			$14::uuid, $15, $16, $17::uuid,
			$18, $19, $20, $21,
			$22::uuid, $23::jsonb, $24, $25,
			$26, $27, $27, $27, $28,
			$29, $30::jsonb, $31, $32, $33
		) RETURNING id::text`,
		domainID, expertiseStringPtrArg(lesson.CreatedByUserID), code, lesson.Polarity,
		lesson.Title, sectionsArg, expertiseStringPtrArg(lesson.Layer), tagsArg,
		expertiseStringPtrArg(lesson.CanonAnchor), expertiseStringPtrArg(lesson.OriginRunID),
		expertiseStringPtrArg(lesson.OriginHitID), lesson.Status,
		expertiseStringPtrArg(lesson.RejectedReason), lesson.ID,
		expertiseTimePtrArg(lesson.RetiredAt), lesson.Compilability,
		expertiseStringPtrArg(lesson.CompiledCriterionID), lesson.HitCount,
		lesson.HitRunCount, lesson.FalsePositiveCount, expertiseTimePtrArg(lesson.LastHitAt),
		expertiseStringPtrArg(lesson.LastHitRunID), generalizedArg,
		expertiseStringPtrArg(lesson.Specificity), lesson.ExampleCount,
		lesson.CurrentRevision, now, expertiseStringPtrArg(lesson.ReasonKind),
		expertiseStringPtrArg(lesson.ReasonSource), backtestArg, sortOrder,
		expertiseStringPtrArg(lesson.Enforcement), expertiseStringPtrArg(lesson.Direction),
	).Scan(&copyID)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE expertise_lessons
		 SET rejected_reason = $2, status = 'rejected', updated_at = $3
		 WHERE id::text = $1`,
		lesson.ID, "moved-to:"+copyID, now,
	); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &MoveRuleResult{ID: copyID, DomainID: domainID}, nil
}

// MergeRules folds one active rule into another of the same reach (baseline
// ExpertiseRuleRepository.mergeRules). Missing/inactive/cross-reach rules
// return (nil, nil).
func (s *ExpertiseLessonStore) MergeRules(
	ctx context.Context,
	fromID, intoID string,
) (*MergeRulesResult, error) {
	const op = "merge expertise rules"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(fromID) == "" || strings.TrimSpace(intoID) == "" {
		return nil, expertiseInvalid(op, "from id and into id are required")
	}
	if fromID == intoID {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	ids := []string{fromID, intoID}
	sort.Strings(ids)
	locked := make(map[string]*ExpertiseLessonRecord, 2)
	for _, id := range ids {
		lesson, lockErr := s.lockLessonByID(ctx, tx, id)
		if lockErr != nil {
			return nil, fmt.Errorf("knowledge/store: %s: lock lesson: %w", op, lockErr)
		}
		locked[id] = lesson
	}
	from := locked[fromID]
	into := locked[intoID]
	if from == nil || into == nil {
		return nil, nil
	}
	if from.Status != core.ExpertiseLessonStatusActive || into.Status != core.ExpertiseLessonStatusActive {
		return nil, nil
	}
	sameReach, err := s.sameReachTx(ctx, tx, from.DomainID, into.DomainID)
	if err != nil {
		return nil, err
	}
	if !sameReach {
		return nil, nil
	}
	now := s.clock()
	revision := into.CurrentRevision + 1
	intoSectionsArg, err := expertiseJSONArg("sections", into.Sections)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO expertise_lesson_revisions (
			lesson_id, revision, sections, feedback, changed_by, kind,
			prev_title, changed_by_user_id, created_at
		) VALUES ($1::uuid, $2, $3::jsonb, $4, 'user', 'generalize', NULL, $5, $6)`,
		into.ID, revision, intoSectionsArg, from.Title, s.scope.userID, now,
	); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	generalized := append(append([]string{}, into.GeneralizedFromIDs...), from.ID)
	generalizedArg, err := expertiseJSONArg("generalized_from_ids", generalized)
	if err != nil {
		return nil, err
	}
	lastHitAt := into.LastHitAt
	if from.LastHitAt != nil && (lastHitAt == nil || from.LastHitAt.After(*lastHitAt)) {
		lastHitAt = from.LastHitAt
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE expertise_lessons
		 SET current_revision = $2, example_count = $3, false_positive_count = $4,
		     generalized_from_ids = $5::jsonb, hit_count = $6, last_hit_at = $7,
		     updated_at = $8
		 WHERE id::text = $1`,
		into.ID, revision, into.ExampleCount+from.ExampleCount,
		into.FalsePositiveCount+from.FalsePositiveCount, generalizedArg,
		into.HitCount+from.HitCount, expertiseTimePtrArg(lastHitAt), now,
	); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	lineages, err := s.resolveLessonLineages(ctx, tx, []string{into.ID})
	if err != nil {
		return nil, err
	}
	lineage := lineages[into.ID]
	var hitRunCount int
	if len(lineage) > 0 {
		if err := tx.QueryRowContext(ctx,
			`SELECT count(distinct h.run_id)::int FROM expertise_hits h
			 WHERE h.lesson_id::text = ANY($1::text[])`,
			lineage,
		).Scan(&hitRunCount); err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE expertise_lessons SET hit_run_count = $2, updated_at = $3 WHERE id::text = $1`,
		into.ID, hitRunCount, now,
	); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE expertise_lessons
		 SET rejected_reason = $2, retired_at = $3, status = 'retired', updated_at = $3
		 WHERE id::text = $1`,
		from.ID, "merged-into:"+into.ID, now,
	); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &MergeRulesResult{FromID: from.ID, IntoID: into.ID, Revision: revision}, nil
}

func (s *ExpertiseLessonStore) insertMaterialRunTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	input MaterialRunInput,
	now time.Time,
) (*string, error) {
	found, err := s.lockDomainTx(ctx, tx, input.DomainID, false)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	var prior sql.NullInt32
	if err := tx.QueryRowContext(ctx,
		`SELECT max(run_index) FROM expertise_runs WHERE domain_id = $1`,
		input.DomainID,
	).Scan(&prior); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	runIndex := 1
	if prior.Valid {
		runIndex = int(prior.Int32) + 1
	}
	var id string
	err = tx.QueryRowContext(ctx,
		`INSERT INTO expertise_runs (
			domain_id, run_index, actor_type, actor_id, subject_type, subject_id,
			reflection_key, had_human_in_loop, user_id, workspace_id,
			started_at, completed_at, accessed_at, created_at, updated_at
		) VALUES ($1, $2, 'user', $3, $4, $5, $6, TRUE, $3, $7, $8, $8, $8, $8, $8)
		RETURNING id::text`,
		input.DomainID, runIndex, s.scope.userID, input.SubjectType, input.SubjectID,
		nullableText(input.ReflectionKey), workspaceArg(s.scope), now,
	).Scan(&id)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &id, nil
}

func workspaceArg(scope expertiseScope) any {
	if scope.workspaceID == "" {
		return nil
	}
	return scope.workspaceID
}

// InsertMaterialRun records one material reading as a run (baseline
// insertMaterialRun). Missing/out-of-scope domain returns (nil, nil).
func (s *ExpertiseLessonStore) InsertMaterialRun(
	ctx context.Context,
	input MaterialRunInput,
) (*ExpertiseRunRecord, error) {
	const op = "insert expertise material run"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.DomainID) == "" || strings.TrimSpace(input.ReflectionKey) == "" ||
		strings.TrimSpace(input.SubjectType) == "" || strings.TrimSpace(input.SubjectID) == "" {
		return nil, expertiseInvalid(op, "domain id, reflection key, subject type and subject id are required")
	}
	now := s.clock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	id, err := s.insertMaterialRunTx(ctx, tx, op, input, now)
	if err != nil {
		return nil, err
	}
	if id == nil {
		return nil, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	query := fmt.Sprintf(`SELECT %s FROM expertise_runs WHERE id::text = $1`, expertiseRunColumns)
	rec, scanErr := scanExpertiseRun(s.db.QueryRowContext(ctx, query, *id))
	if scanErr != nil {
		return nil, fmt.Errorf("knowledge/store: %s: read run: %w", op, scanErr)
	}
	return rec, nil
}

func (s *ExpertiseLessonStore) insertMaterialHitTx(
	ctx context.Context,
	tx *sql.Tx,
	op, domainID, lessonID, runID, quote, where string,
	now time.Time,
) (*string, error) {
	var id string
	err := tx.QueryRowContext(ctx,
		`INSERT INTO expertise_hits (
			run_id, lesson_id, domain_id, outcome, "where", example, created_at
		) VALUES ($1::uuid, $2::uuid, $3, 'pass', $4, $5, $6)
		RETURNING id::text`,
		runID, lessonID, domainID, nullableText(where), nullableText(quote), now,
	).Scan(&id)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return &id, nil
}

// InsertMaterialHit records one material passage hit on a visible lesson
// (baseline insertMaterialHit). Missing/out-of-scope domain returns (nil, nil).
func (s *ExpertiseLessonStore) InsertMaterialHit(
	ctx context.Context,
	input MaterialHitInput,
) (*string, error) {
	const op = "insert expertise material hit"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.DomainID) == "" || strings.TrimSpace(input.LessonID) == "" ||
		strings.TrimSpace(input.RunID) == "" {
		return nil, expertiseInvalid(op, "domain id, lesson id and run id are required")
	}
	now := s.clock()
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
	id, err := s.insertMaterialHitTx(
		ctx, tx, op, input.DomainID, input.LessonID, input.RunID,
		input.Quote, input.Where, now,
	)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return id, nil
}

// CommitDistilled persists reviewer-kept distilled candidates from one
// material atomically (baseline ExpertiseRuleRepository.commitDistilled).
func (s *ExpertiseLessonStore) CommitDistilled(
	ctx context.Context,
	material DistilledMaterial,
	items []DistilledItem,
) ([]DistilledResult, error) {
	const op = "commit distilled expertise rules"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	switch material.Type {
	case "document", "file", "text", "topic":
	default:
		return nil, expertiseInvalid(op, "material type must be document, file, text or topic")
	}
	switch material.SubjectType {
	case "document", "standalone", "topic":
	default:
		return nil, expertiseInvalid(op, "material subject type must be document, standalone or topic")
	}
	if len(items) == 0 {
		return []DistilledResult{}, nil
	}
	now := s.clock()
	commitID := uuid.NewString()
	reflectionKey := fmt.Sprintf("material:%s:%s", material.Type, commitID)
	subjectID := commitID
	if material.SubjectID != nil {
		subjectID = *material.SubjectID
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	domains := &ExpertiseDomainStore{db: s.db, scope: s.scope, now: s.now}
	runs := make(map[string]*string)
	runFor := func(domainID string) (*string, error) {
		if runID, ok := runs[domainID]; ok {
			return runID, nil
		}
		runID, runErr := s.insertMaterialRunTx(ctx, tx, op, MaterialRunInput{
			DomainID:      domainID,
			ReflectionKey: reflectionKey,
			SubjectID:     subjectID,
			SubjectType:   material.SubjectType,
		}, now)
		if runErr != nil {
			return nil, runErr
		}
		runs[domainID] = runID
		return runID, nil
	}
	openedGroups := make(map[string]string)
	results := make([]DistilledResult, 0)

	for _, item := range items {
		switch item.Kind {
		case "merge":
			if item.IntoID == nil || strings.TrimSpace(*item.IntoID) == "" {
				return nil, expertiseInvalid(op, "merge item requires into_id")
			}
			target, lockErr := s.lockLessonByID(ctx, tx, *item.IntoID)
			if lockErr != nil {
				return nil, fmt.Errorf("knowledge/store: %s: lock target: %w", op, lockErr)
			}
			if target == nil || target.Status != core.ExpertiseLessonStatusActive {
				continue
			}
			runID, runErr := runFor(target.DomainID)
			if runErr != nil {
				return nil, runErr
			}
			if runID == nil {
				continue
			}
			if _, hitErr := s.insertMaterialHitTx(
				ctx, tx, op, target.DomainID, target.ID, *runID,
				item.Quote, material.Title, now,
			); hitErr != nil {
				return nil, hitErr
			}
			if _, updateErr := tx.ExecContext(ctx,
				`UPDATE expertise_lessons
				 SET example_count = $2, updated_at = $3
				 WHERE id::text = $1`,
				target.ID, target.ExampleCount+1, now,
			); updateErr != nil {
				return nil, mapWriteError(op, ctx, updateErr)
			}
			results = append(results, DistilledResult{ID: target.ID, Kind: "merge"})

		case "create":
			if item.Rule == nil {
				return nil, expertiseInvalid(op, "create item requires rule")
			}
			domainID := ""
			if item.DomainID != nil {
				domainID = strings.TrimSpace(*item.DomainID)
			}
			if domainID == "" && item.NewGroup != nil {
				groupTitle := strings.TrimSpace(item.NewGroup.Title)
				key := strings.ToLower(groupTitle)
				if existing, ok := openedGroups[key]; ok {
					domainID = existing
				} else {
					createdGroup, groupErr := domains.createRuleGroupTx(
						ctx, tx, op, groupTitle, item.NewGroup.Gate, "",
					)
					if groupErr != nil {
						return nil, groupErr
					}
					openedGroups[key] = createdGroup
					domainID = createdGroup
				}
			}
			if domainID == "" {
				continue
			}
			runID, runErr := runFor(domainID)
			if runErr != nil {
				return nil, runErr
			}
			if runID == nil {
				continue
			}
			created, createErr := s.insertRuleTx(ctx, tx, op, CreateRuleInput{
				DomainID:      domainID,
				Title:         item.Rule.Title,
				Why:           stringValue(item.Rule.Why),
				How:           stringValue(item.Rule.How),
				Limits:        stringValue(item.Rule.Limits),
				Enforcement:   item.Rule.Enforcement,
				Compilability: item.Rule.Compilability,
				OriginRunID:   runID,
			}, now)
			if createErr != nil {
				return nil, createErr
			}
			if created == nil {
				continue
			}
			hitID, hitErr := s.insertMaterialHitTx(
				ctx, tx, op, domainID, created.ID, *runID,
				item.Quote, material.Title, now,
			)
			if hitErr != nil {
				return nil, hitErr
			}
			if _, updateErr := tx.ExecContext(ctx,
				`UPDATE expertise_lessons
				 SET example_count = 1, origin_hit_id = $2::uuid, updated_at = $3
				 WHERE id::text = $1`,
				created.ID, *hitID, now,
			); updateErr != nil {
				return nil, mapWriteError(op, ctx, updateErr)
			}
			results = append(results, DistilledResult{ID: created.ID, Kind: "create"})

		default:
			return nil, expertiseInvalid(op, "distilled item kind must be create or merge")
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	return results, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
