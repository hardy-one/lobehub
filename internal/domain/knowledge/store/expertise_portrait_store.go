package store

import (
	"context"
	"database/sql"
	"fmt"
)

// ListLessonsWithRecent returns active lessons for the requested visible
// domains together with their most recent hit outcomes (baseline
// listLessonsWithRecent). recentLimit <= 0 defaults to 6.
func (s *ExpertiseLessonStore) ListLessonsWithRecent(
	ctx context.Context,
	domainIDs []string,
	recentLimit int,
) ([]ExpertisePortraitLessonRecord, error) {
	const op = "list expertise lessons with recent"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	if len(domainIDs) == 0 {
		return []ExpertisePortraitLessonRecord{}, nil
	}
	if recentLimit <= 0 {
		recentLimit = 6
	}
	b := &expertiseSQLBuilder{args: []any{domainIDs}}
	scopeSQL := b.domainPredicate("d", s.scope)
	query := fmt.Sprintf(
		`SELECT l.id::text, l.domain_id, l.code, l.title, l.created_at,
		        l.created_by_user_id, l.hit_count, l.last_hit_at, l.layer,
		        l.origin_run_id
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE l.domain_id = ANY($1::text[])
		   AND l.status = 'active'
		   AND %s
		 ORDER BY l.hit_count DESC, l.code ASC`,
		scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	lessons := make([]ExpertisePortraitLessonRecord, 0)
	for rows.Next() {
		var (
			rec                          ExpertisePortraitLessonRecord
			createdByUserID, originRunID sql.NullString
			lastHitAt                    sql.NullTime
			layer                        sql.NullString
		)
		if err := rows.Scan(
			&rec.ID, &rec.DomainID, &rec.Code, &rec.Title, &rec.CreatedAt,
			&createdByUserID, &rec.HitCount, &lastHitAt, &layer, &originRunID,
		); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("knowledge/store: %s: scan lesson: %w", op, err)
		}
		rec.LastHitAt = expertiseNullableTimePtr(lastHitAt)
		rec.Layer = expertiseNullableStringPtr(layer)
		rec.TaughtByUser = createdByUserID.Valid && (!originRunID.Valid || originRunID.String == "")
		rec.Recent = []ExpertiseRecentOutcomeRecord{}
		lessons = append(lessons, rec)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("knowledge/store: %s: iterate lessons: %w", op, err)
	}
	_ = rows.Close()

	recentByLesson := make(map[string][]ExpertiseRecentOutcomeRecord)
	recentBuilder := &expertiseSQLBuilder{args: []any{domainIDs}}
	recentScope := recentBuilder.domainPredicate("d", s.scope)
	limitArg := recentBuilder.add(recentLimit)
	recentQuery := fmt.Sprintf(
		`WITH ranked AS (
			SELECT h.lesson_id::text AS lesson_id, h.outcome, r.run_index,
			       r.subject_id, r.subject_type,
			       row_number() OVER (
			         PARTITION BY h.lesson_id
			         ORDER BY r.run_index DESC, h.created_at DESC
			       ) AS rn
			FROM expertise_hits h
			INNER JOIN expertise_runs r ON r.id = h.run_id
			INNER JOIN expertise_domains d ON d.id = h.domain_id
			WHERE h.domain_id = ANY($1::text[])
			  AND COALESCE(r.reflection_key, '') NOT LIKE 'material:%%'
			  AND %s
		)
		SELECT ranked.lesson_id, ranked.outcome, ranked.rn, ranked.run_index,
		       ranked.subject_id, ranked.subject_type, t.title
		FROM ranked
		LEFT JOIN topics t ON ranked.subject_type = 'topic' AND t.id = ranked.subject_id
		WHERE ranked.rn <= %s
		ORDER BY ranked.lesson_id ASC, ranked.rn DESC`,
		recentScope, limitArg,
	)
	recentRows, err := s.db.QueryContext(ctx, recentQuery, recentBuilder.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	for recentRows.Next() {
		var (
			lessonID, outcome, subjectID, subjectType string
			rn, runIndex                              int
			subjectTitle                              sql.NullString
		)
		if err := recentRows.Scan(
			&lessonID, &outcome, &rn, &runIndex, &subjectID, &subjectType, &subjectTitle,
		); err != nil {
			_ = recentRows.Close()
			return nil, fmt.Errorf("knowledge/store: %s: scan recent outcome: %w", op, err)
		}
		recentByLesson[lessonID] = append(recentByLesson[lessonID], ExpertiseRecentOutcomeRecord{
			Pass:         outcome == "pass",
			RunIndex:     runIndex,
			SubjectID:    subjectID,
			SubjectTitle: expertiseNullableStringPtr(subjectTitle),
			SubjectType:  subjectType,
		})
	}
	if err := recentRows.Err(); err != nil {
		_ = recentRows.Close()
		return nil, fmt.Errorf("knowledge/store: %s: iterate recent outcomes: %w", op, err)
	}
	_ = recentRows.Close()

	for i := range lessons {
		if recent, ok := recentByLesson[lessons[i].ID]; ok {
			lessons[i].Recent = recent
		}
	}
	return lessons, nil
}
