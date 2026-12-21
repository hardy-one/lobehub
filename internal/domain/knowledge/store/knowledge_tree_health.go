package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// KnowledgeTreeHealthIssue is one unreachable document top reported by
// InspectDocumentTree. ParentID is only set for orphan rows whose parent is
// not a member of the library (cycle rows leave it empty).
type KnowledgeTreeHealthIssue struct {
	ID       string
	Name     string
	ParentID string
}

// KnowledgeTreeHealth mirrors KnowledgeTreeHealth in
// packages/database/src/repositories/knowledge/treeHealth.ts.
type KnowledgeTreeHealth struct {
	Cycle       []KnowledgeTreeHealthIssue
	Orphan      []KnowledgeTreeHealthIssue
	Unreachable int64
}

// inspectDocumentTreeSQL ports the recursive CTE in
// packages/database/src/repositories/knowledge/treeHealth.ts:42-145. $1 is the
// knowledge base id, the document scope predicate is rendered from $2, and the
// parent walk depth cap is the fixed MaxParentWalkDepth constant.
const inspectDocumentTreeSQL = `
WITH RECURSIVE library_file AS (
	SELECT knowledge_base_files.file_id
	FROM knowledge_base_files
	WHERE knowledge_base_files.knowledge_base_id = $1
),
member AS (
	SELECT documents.id, documents.parent_id, documents.file_id, documents.title, documents.filename
	FROM documents
	WHERE (
			documents.knowledge_base_id = $1
			OR documents.file_id IN (SELECT library_file.file_id FROM library_file)
		)
		AND (%s)
),
reachable (id) AS (
	SELECT member.id
	FROM member
	WHERE member.parent_id IS NULL
	UNION
	SELECT member.id
	FROM member
	JOIN reachable ON member.parent_id = reachable.id
),
candidate AS (
	SELECT
		member.id,
		member.parent_id,
		member.title,
		member.filename,
		EXISTS (
			SELECT 1
			FROM documents parent
			WHERE parent.id = member.parent_id
				AND (
					parent.knowledge_base_id = $1
					OR parent.file_id IN (SELECT library_file.file_id FROM library_file)
				)
		) AS parent_present,
		member.file_id IS NOT NULL
			AND EXISTS (
				SELECT 1
				FROM documents parent
				JOIN knowledge_base_files other
					ON other.knowledge_base_id = parent.knowledge_base_id
				WHERE parent.id = member.parent_id
					AND parent.id <> member.id
					AND other.file_id = member.file_id
					AND other.knowledge_base_id <> $1
			) AS filed_elsewhere
	FROM member
	LEFT JOIN reachable ON reachable.id = member.id
	WHERE reachable.id IS NULL
),
broken AS (
	SELECT candidate.id, candidate.parent_id, candidate.title, candidate.filename, candidate.parent_present
	FROM candidate
	WHERE NOT candidate.filed_elsewhere
),
walk (origin, id, parent_id, path) AS (
	SELECT broken.id, broken.id, broken.parent_id, ARRAY[broken.id::text]
	FROM broken
	UNION ALL
	SELECT walk.origin, parent.id, parent.parent_id, walk.path || parent.id::text
	FROM documents parent
	JOIN walk ON parent.id = walk.parent_id
	WHERE parent.id::text <> ALL (walk.path)
		AND cardinality(walk.path) < %d
),
cycle_member AS (
	SELECT DISTINCT walk.origin AS id FROM walk WHERE walk.parent_id = walk.origin
)
SELECT
	broken.id AS id,
	broken.parent_id AS parent_id,
	broken.title AS title,
	broken.filename AS filename,
	broken.parent_present AS parent_present,
	cycle_member.id IS NOT NULL AS in_cycle
FROM broken
LEFT JOIN cycle_member ON cycle_member.id = broken.id
ORDER BY broken.id
`

// InspectDocumentTree reports the rows of one library that no walk from the
// library root can reach, split into cycle members and orphans whose parent is
// not a member of the library. It mirrors KnowledgeRepo.inspectDocumentTree.
func (s *KnowledgeBaseStore) InspectDocumentTree(
	ctx context.Context,
	knowledgeBaseID string,
) (KnowledgeTreeHealth, error) {
	if s == nil || s.db == nil {
		return KnowledgeTreeHealth{}, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.predicate(2)
	scopeSQL = "(" + scopeSQL + ") AND is_deleted IS NOT TRUE"
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, knowledgeBaseID)
	args = append(args, scopeArgs...)

	rows, err := s.db.QueryContext(
		ctx,
		fmt.Sprintf(inspectDocumentTreeSQL, scopeSQL, MaxParentWalkDepth),
		args...,
	)
	if err != nil {
		return KnowledgeTreeHealth{}, fmt.Errorf(
			"knowledge/store: inspect knowledge tree: %w", err,
		)
	}
	defer func() { _ = rows.Close() }()

	health := KnowledgeTreeHealth{
		Cycle:  []KnowledgeTreeHealthIssue{},
		Orphan: []KnowledgeTreeHealthIssue{},
	}
	for rows.Next() {
		var (
			id            string
			parentID      sql.NullString
			title         sql.NullString
			filename      sql.NullString
			parentPresent bool
			inCycle       bool
		)
		if scanErr := rows.Scan(
			&id, &parentID, &title, &filename, &parentPresent, &inCycle,
		); scanErr != nil {
			return KnowledgeTreeHealth{}, fmt.Errorf(
				"knowledge/store: scan knowledge tree row: %w", scanErr,
			)
		}
		name := id
		if title.Valid {
			name = title.String
		} else if filename.Valid {
			name = filename.String
		}
		health.Unreachable++
		if inCycle {
			health.Cycle = append(health.Cycle, KnowledgeTreeHealthIssue{ID: id, Name: name})
			continue
		}
		if parentID.Valid && parentID.String != "" && !parentPresent {
			health.Orphan = append(health.Orphan, KnowledgeTreeHealthIssue{
				ID:       id,
				Name:     name,
				ParentID: parentID.String,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return KnowledgeTreeHealth{}, fmt.Errorf(
			"knowledge/store: iterate knowledge tree rows: %w", err,
		)
	}
	return health, nil
}

// ReRootUnreachableDocuments detaches every unreachable document top reported
// by InspectDocumentTree, mirroring KnowledgeRepo.reRootUnreachableDocuments:
// cycle members and orphans lose their parent_id, their updated_at advances
// monotonically, and the mirror files of moved library notes lose parent_id
// too. It returns the number of document tops detached.
func (s *KnowledgeBaseStore) ReRootUnreachableDocuments(
	ctx context.Context,
	knowledgeBaseID string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	health, err := s.InspectDocumentTree(ctx, knowledgeBaseID)
	if err != nil {
		return 0, err
	}
	seen := make(map[string]struct{}, len(health.Cycle)+len(health.Orphan))
	ids := make([]string, 0, len(health.Cycle)+len(health.Orphan))
	for _, issue := range health.Cycle {
		if _, ok := seen[issue.ID]; ok {
			continue
		}
		seen[issue.ID] = struct{}{}
		ids = append(ids, issue.ID)
	}
	for _, issue := range health.Orphan {
		if _, ok := seen[issue.ID]; ok {
			continue
		}
		seen[issue.ID] = struct{}{}
		ids = append(ids, issue.ID)
	}
	if len(ids) == 0 {
		return 0, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("repair knowledge tree", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.scope.predicate(3)
	scopeSQL = "(" + scopeSQL + ") AND is_deleted IS NOT TRUE"
	args := make([]any, 0, len(scopeArgs)+2)
	args = append(args, knowledgeBaseID, ids)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`UPDATE documents
		 SET parent_id = NULL,
			updated_at = GREATEST(
				date_trunc('milliseconds', clock_timestamp()),
				updated_at + interval '1 millisecond'
			)
		 WHERE (
				knowledge_base_id = $1
				OR file_id IN (
					SELECT file_id FROM knowledge_base_files WHERE knowledge_base_id = $1
				)
			)
			AND id = ANY($2)
			AND %s
		 RETURNING id, file_id`,
		scopeSQL,
	)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("repair knowledge tree", ctx, err)
	}
	var (
		movedDocumentIDs []string
		movedFileIDs     []string
	)
	for rows.Next() {
		var (
			documentID string
			fileID     sql.NullString
		)
		if scanErr := rows.Scan(&documentID, &fileID); scanErr != nil {
			_ = rows.Close()
			return 0, mapWriteError("repair knowledge tree", ctx, scanErr)
		}
		movedDocumentIDs = append(movedDocumentIDs, documentID)
		if fileID.Valid && fileID.String != "" {
			movedFileIDs = append(movedFileIDs, fileID.String)
		}
	}
	if iterErr := rows.Err(); iterErr != nil {
		_ = rows.Close()
		return 0, mapWriteError("repair knowledge tree", ctx, iterErr)
	}
	if closeErr := rows.Close(); closeErr != nil {
		return 0, mapWriteError("repair knowledge tree", ctx, closeErr)
	}

	if len(movedFileIDs) > 0 {
		fileRows, fileErr := tx.QueryContext(ctx,
			`UPDATE files SET parent_id = NULL WHERE id = ANY($1) RETURNING id`,
			movedFileIDs,
		)
		if fileErr != nil {
			return 0, mapWriteError("repair knowledge tree files", ctx, fileErr)
		}
		var repairedFileIDs []string
		for fileRows.Next() {
			var fileID string
			if scanErr := fileRows.Scan(&fileID); scanErr != nil {
				_ = fileRows.Close()
				return 0, mapWriteError("repair knowledge tree files", ctx, scanErr)
			}
			repairedFileIDs = append(repairedFileIDs, fileID)
		}
		if iterErr := fileRows.Err(); iterErr != nil {
			_ = fileRows.Close()
			return 0, mapWriteError("repair knowledge tree files", ctx, iterErr)
		}
		if closeErr := fileRows.Close(); closeErr != nil {
			return 0, mapWriteError("repair knowledge tree files", ctx, closeErr)
		}
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, FileFtsOutboxEntity, repairedFileIDs, queue.OutboxPriorityDefault,
		); err != nil {
			return 0, err
		}
	}

	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, DocumentFtsOutboxEntity, movedDocumentIDs, queue.OutboxPriorityDefault,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("repair knowledge tree", ctx, err)
	}
	return int64(len(ids)), nil
}
