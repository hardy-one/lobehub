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

// ListContextStories mirrors UserMemoryContextStoryModel.listStories. Contexts
// are user-scoped; dossier counts and evidence totals apply the store's
// workspace/agent scope on the tables that actually carry those columns.
func (s *UserMemoryStore) ListContextStories(
	ctx context.Context,
) (*UserMemoryContextStoryList, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	b := &userMemoryArgBuilder{}
	userArg := b.add(s.userID)
	parentConditions := s.storyParentConditions(b, "m")
	dossierConditions := s.dossierScopeConditions(b, "d")
	query := fmt.Sprintf(
		`SELECT c.id, c.title, c.current_status, c.now, c.next_steps, c.open_questions,
		        c.first_seen_at, c.last_evidence_at,
		        COALESCE(ds.dossier_count, 0)::int,
		        COALESCE(ds.evidence_count, 0)::int
		 FROM user_memories_contexts c
		 JOIN user_memories m ON m.id = c.user_memory_id AND %s
		 LEFT JOIN LATERAL (
			SELECT COUNT(*)::int AS dossier_count,
			       COALESCE(SUM(d.activity_count), 0)::int AS evidence_count
			FROM user_memories_dossiers d
			WHERE d.context_id = c.id AND %s
		 ) ds ON TRUE
		 WHERE c.user_id = %s
			AND c.synthesized_at IS NOT NULL
			AND c.last_evidence_at IS NOT NULL
		 ORDER BY c.last_evidence_at DESC
		 LIMIT %d`,
		strings.Join(parentConditions, " AND "),
		strings.Join(dossierConditions, " AND "),
		userArg,
		userMemoryStoryLimit,
	)
	rows, err := s.db.QueryContext(ctx, query, b.argsSlice()...)
	if err != nil {
		return nil, mapWriteError("list context stories", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	stories := make([]UserMemoryContextStorySummary, 0)
	for rows.Next() {
		var (
			summary        UserMemoryContextStorySummary
			title          sql.NullString
			currentStatus  sql.NullString
			now            sql.NullString
			nextSteps      []byte
			openQuestions  []byte
			firstSeenAt    sql.NullTime
			lastEvidenceAt sql.NullTime
			dossierCount   int
			evidenceCount  int
		)
		if err := rows.Scan(
			&summary.ID,
			&title,
			&currentStatus,
			&now,
			&nextSteps,
			&openQuestions,
			&firstSeenAt,
			&lastEvidenceAt,
			&dossierCount,
			&evidenceCount,
		); err != nil {
			return nil, mapWriteError("scan context story", ctx, err)
		}
		summary.Title = nullableStringPtr(title)
		summary.Status = core.ResolveDossierStatus(currentStatus.String)
		summary.Now = nullableStringPtr(now)
		summary.NextSteps = decodeStringArrayJSON(nextSteps)
		summary.OpenQuestions = decodeStringArrayJSON(openQuestions)
		summary.FirstSeenAt = nullTimePtr(firstSeenAt)
		summary.LastEvidenceAt = nullTimePtr(lastEvidenceAt)
		summary.DossierCount = dossierCount
		summary.EvidenceCount = evidenceCount
		stories = append(stories, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate context stories", ctx, err)
	}

	legacyCount, err := s.countLegacyContexts(ctx)
	if err != nil {
		return nil, err
	}
	return &UserMemoryContextStoryList{
		Stories:     stories,
		LegacyCount: legacyCount,
		LegacyCap:   userMemoryLegacyCountCap,
	}, nil
}

// GetContextStory returns one synthesized context story with dossiers and
// evidence, or (nil, nil) when the context is not a visible story.
func (s *UserMemoryStore) GetContextStory(
	ctx context.Context,
	id string,
) (*UserMemoryContextStory, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	b := &userMemoryArgBuilder{}
	idArg := b.add(id)
	userArg := b.add(s.userID)
	parentConditions := s.storyParentConditions(b, "m")
	query := fmt.Sprintf(
		`SELECT c.id, c.title, c.current_status, c.now, c.next_steps, c.open_questions,
		        c.first_seen_at, c.last_evidence_at
		 FROM user_memories_contexts c
		 JOIN user_memories m ON m.id = c.user_memory_id AND %s
		 WHERE c.id = %s
			AND c.user_id = %s
			AND c.synthesized_at IS NOT NULL
			AND c.last_evidence_at IS NOT NULL
		 LIMIT 1`,
		strings.Join(parentConditions, " AND "),
		idArg,
		userArg,
	)
	var (
		summary        UserMemoryContextStorySummary
		title          sql.NullString
		currentStatus  sql.NullString
		now            sql.NullString
		nextSteps      []byte
		openQuestions  []byte
		firstSeenAt    sql.NullTime
		lastEvidenceAt sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, query, b.argsSlice()...).Scan(
		&summary.ID,
		&title,
		&currentStatus,
		&now,
		&nextSteps,
		&openQuestions,
		&firstSeenAt,
		&lastEvidenceAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriteError("find context story", ctx, err)
	}
	summary.Title = nullableStringPtr(title)
	summary.Status = core.ResolveDossierStatus(currentStatus.String)
	summary.Now = nullableStringPtr(now)
	summary.NextSteps = decodeStringArrayJSON(nextSteps)
	summary.OpenQuestions = decodeStringArrayJSON(openQuestions)
	summary.FirstSeenAt = nullTimePtr(firstSeenAt)
	summary.LastEvidenceAt = nullTimePtr(lastEvidenceAt)

	dossiers, err := s.listStoryDossiers(ctx, summary.ID)
	if err != nil {
		return nil, err
	}
	summary.DossierCount = len(dossiers)
	for _, dossier := range dossiers {
		summary.EvidenceCount += dossier.ActivityCount
	}

	evidenceByDossier, err := s.listStoryEvidence(ctx, dossiers)
	if err != nil {
		return nil, err
	}
	for i := range dossiers {
		dossiers[i].Evidence = evidenceByDossier[dossiers[i].ID]
		if dossiers[i].Evidence == nil {
			dossiers[i].Evidence = []UserMemoryContextStoryEvidence{}
		}
	}
	return &UserMemoryContextStory{Summary: summary, Dossiers: dossiers}, nil
}

func (s *UserMemoryStore) countLegacyContexts(ctx context.Context) (int, error) {
	b := &userMemoryArgBuilder{}
	userArg := b.add(s.userID)
	parentConditions := s.storyParentConditions(b, "m")
	query := fmt.Sprintf(
		`SELECT COUNT(*)::int
		 FROM (
			SELECT 1
			FROM user_memories_contexts c
			JOIN user_memories m
			  ON m.id = COALESCE(
				c.user_memory_id,
				CASE WHEN jsonb_typeof(c.user_memory_ids) = 'array'
					THEN c.user_memory_ids ->> 0
					ELSE NULL
				END
			  )
			 AND %s
			WHERE c.user_id = %s AND c.synthesized_at IS NULL
			LIMIT %d
		 ) capped`,
		strings.Join(parentConditions, " AND "),
		userArg,
		userMemoryLegacyCountCap,
	)
	var count int
	if err := s.db.QueryRowContext(ctx, query, b.argsSlice()...).Scan(&count); err != nil {
		return 0, mapWriteError("count legacy contexts", ctx, err)
	}
	return count, nil
}

func (s *UserMemoryStore) listStoryDossiers(
	ctx context.Context,
	contextID string,
) ([]UserMemoryContextStoryDossier, error) {
	b := &userMemoryArgBuilder{}
	contextArg := b.add(contextID)
	scopeConditions := s.dossierScopeConditions(b, "d")
	query := fmt.Sprintf(
		`SELECT d.id, d.title, d.now, d.status, d.first_seen_at,
		        d.last_evidence_at, d.activity_count
		 FROM user_memories_dossiers d
		 WHERE d.context_id = %s AND %s
		 ORDER BY d.last_evidence_at DESC NULLS LAST`,
		contextArg,
		strings.Join(scopeConditions, " AND "),
	)
	rows, err := s.db.QueryContext(ctx, query, b.argsSlice()...)
	if err != nil {
		return nil, mapWriteError("list story dossiers", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	dossiers := make([]UserMemoryContextStoryDossier, 0)
	for rows.Next() {
		var (
			dossier        UserMemoryContextStoryDossier
			title          sql.NullString
			now            sql.NullString
			status         sql.NullString
			firstSeenAt    sql.NullTime
			lastEvidenceAt sql.NullTime
		)
		if err := rows.Scan(
			&dossier.ID,
			&title,
			&now,
			&status,
			&firstSeenAt,
			&lastEvidenceAt,
			&dossier.ActivityCount,
		); err != nil {
			return nil, mapWriteError("scan story dossier", ctx, err)
		}
		dossier.Title = nullableStringPtr(title)
		dossier.Now = nullableStringPtr(now)
		dossier.Status = core.ResolveDossierStatus(status.String)
		dossier.FirstSeenAt = nullTimePtr(firstSeenAt)
		dossier.LastEvidenceAt = nullTimePtr(lastEvidenceAt)
		dossiers = append(dossiers, dossier)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate story dossiers", ctx, err)
	}
	return dossiers, nil
}

func (s *UserMemoryStore) listStoryEvidence(
	ctx context.Context,
	dossiers []UserMemoryContextStoryDossier,
) (map[string][]UserMemoryContextStoryEvidence, error) {
	byDossier := make(map[string][]UserMemoryContextStoryEvidence, len(dossiers))
	if len(dossiers) == 0 {
		return byDossier, nil
	}
	dossierIDs := make([]string, len(dossiers))
	for i, dossier := range dossiers {
		dossierIDs[i] = dossier.ID
	}

	b := &userMemoryArgBuilder{}
	idsArg := b.add(dossierIDs)
	userArg := b.add(s.userID)
	parentConditions := s.storyParentConditions(b, "m")
	query := fmt.Sprintf(
		`SELECT a.id, a.dossier_id, m.title, a.narrative, a.captured_at,
		        t.id, t.title, t.agent_id
		 FROM user_memories_activities a
		 JOIN user_memories m ON m.id = a.user_memory_id AND %s
		 LEFT JOIN topics t
		   ON t.id = (a.metadata ->> 'sourceId')
		  AND t.user_id = %s
		 WHERE a.user_id = %s
			AND a.dossier_id = ANY(%s::text[])
		 ORDER BY a.captured_at DESC
		 LIMIT %d`,
		strings.Join(parentConditions, " AND "),
		userArg,
		userArg,
		idsArg,
		userMemoryEvidenceLimit,
	)
	rows, err := s.db.QueryContext(ctx, query, b.argsSlice()...)
	if err != nil {
		return nil, mapWriteError("list story evidence", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var (
			evidence        UserMemoryContextStoryEvidence
			title           sql.NullString
			narrative       sql.NullString
			capturedAt      time.Time
			sourceTopicID   sql.NullString
			sourceTopicName sql.NullString
			sourceAgentID   sql.NullString
			dossierID       sql.NullString
		)
		if err := rows.Scan(
			&evidence.ID,
			&dossierID,
			&title,
			&narrative,
			&capturedAt,
			&sourceTopicID,
			&sourceTopicName,
			&sourceAgentID,
		); err != nil {
			return nil, mapWriteError("scan story evidence", ctx, err)
		}
		if !dossierID.Valid {
			continue
		}
		evidence.DossierID = dossierID.String
		evidence.Title = nullableStringPtr(title)
		evidence.Narrative = nullableStringPtr(narrative)
		evidence.CapturedAt = capturedAt.UTC()
		evidence.SourceTopicID = nullableStringPtr(sourceTopicID)
		evidence.SourceTopicTitle = nullableStringPtr(sourceTopicName)
		evidence.SourceAgentID = nullableStringPtr(sourceAgentID)
		byDossier[evidence.DossierID] = append(byDossier[evidence.DossierID], evidence)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate story evidence", ctx, err)
	}
	return byDossier, nil
}

func (s *UserMemoryStore) storyParentConditions(
	b *userMemoryArgBuilder,
	alias string,
) []string {
	userArg := b.add(s.userID)
	return []string{
		fmt.Sprintf("%s.user_id = %s", alias, userArg),
		fmt.Sprintf("%s.is_deleted IS NOT TRUE", alias),
		fmt.Sprintf("(%s.state IS NULL OR %s.state NOT IN ('superseded', 'rejected'))", alias, alias),
	}
}

func (s *UserMemoryStore) dossierScopeConditions(
	b *userMemoryArgBuilder,
	alias string,
) []string {
	conditions := []string{
		fmt.Sprintf("%s.user_id = %s", alias, b.add(s.userID)),
	}
	if s.workspaceID != "" {
		conditions = append(conditions,
			fmt.Sprintf("%s.workspace_id = %s", alias, b.add(s.workspaceID)))
	} else {
		conditions = append(conditions, fmt.Sprintf("%s.workspace_id IS NULL", alias))
	}
	if s.agentID != "" {
		conditions = append(conditions,
			fmt.Sprintf("%s.agent_id = %s", alias, b.add(s.agentID)))
	} else {
		conditions = append(conditions, fmt.Sprintf("%s.agent_id IS NULL", alias))
	}
	return conditions
}
