package store

import (
	"context"
	"fmt"
	"strings"
)

// FindFileIDsByKnowledgeBaseIDs mirrors the knowledgeBaseFiles.findMany
// lookup used by KnowledgeBaseService.semanticSearchForChat
// (apps/server/src/services/knowledgeBase/index.ts:167-179).
//
// Rows are filtered by the store's personal/workspace scope
// (buildWorkspaceWhere on knowledge_base_files, which has no visibility or
// soft-delete column) and restricted to the supplied knowledge base ids. Like
// the baseline, the file ids keep duplicates and are returned in a stable
// (knowledge_base_id, file_id) order; an empty input returns an empty slice
// without querying.
func (s *KnowledgeBaseStore) FindFileIDsByKnowledgeBaseIDs(
	ctx context.Context,
	knowledgeBaseIDs []string,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if len(knowledgeBaseIDs) == 0 {
		return []string{}, nil
	}

	builder := newSearchArgBuilder()
	placeholders := make([]string, len(knowledgeBaseIDs))
	for i, id := range knowledgeBaseIDs {
		placeholders[i] = builder.add(id)
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(
		builder.next(),
		"knowledge_base_files.user_id",
		"knowledge_base_files.workspace_id",
		"",
	)
	builder.addAll(scopeArgs...)

	query := fmt.Sprintf(
		`SELECT file_id
		 FROM knowledge_base_files
		 WHERE knowledge_base_id IN (%s)
			AND (%s)
		 ORDER BY knowledge_base_id ASC, file_id ASC`,
		strings.Join(placeholders, ", "), scopeSQL,
	)

	rows, err := s.db.QueryContext(ctx, query, builder.values...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find knowledge base file ids: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]string, 0)
	for rows.Next() {
		var fileID string
		if err := rows.Scan(&fileID); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan knowledge base file id: %w", err)
		}
		result = append(result, fileID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate knowledge base file ids: %w", err)
	}
	return result, nil
}
