package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

const (
	// pgSearchMaxCandidateMultiplier mirrors
	// WORKSPACE_FILTER_CANDIDATE_MULTIPLIER in
	// packages/database/src/repositories/ftsSearch/postgres/context.ts.
	pgSearchMaxCandidateMultiplier = 5
	// pgSearchMinCandidates mirrors WORKSPACE_FILTER_MIN_CANDIDATES.
	pgSearchMinCandidates = 500
	// pgSearchMaxQueryTerms mirrors BM25_MAX_TERMS / SAFE_BM25_QUERY_OPTIONS.
	pgSearchMaxQueryTerms = 48
)

// SearchKnowledgeBaseDocumentsPgSearch mirrors the pg_search (ParadeDB BM25)
// provider's searchKnowledgeBaseDocuments query
// (packages/database/src/repositories/ftsSearch/postgres/documents.ts:238-352
// with pgSearch/dialect.ts and utils/bm25.ts).
//
// The query deliberately runs inline and file-backed documents as two scoring
// statements because ParadeDB's "@@@" operator must stay inside a single-table
// BM25 scan. Rows are merged by document id keeping the highest score and
// sorted by score descending. In personal mode the scan candidate pool is
// deepened to max(limit*5, 500) like scanCandidateLimit; workspace mode uses
// the requested limit.
//
// Unlike the pg_like method this method requires the pg_search extension and
// its documents_bm25_idx index (installed by the baseline migrations when
// ParadeDB is available). A blank query, only boolean operators, or empty
// knowledgeBaseIDs returns an empty slice; a non-positive limit returns an
// invalid-input WriteError.
func (s *DocumentStore) SearchKnowledgeBaseDocumentsPgSearch(
	ctx context.Context,
	query string,
	knowledgeBaseIDs []string,
	limit int,
) ([]DocumentSearchHit, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" || len(knowledgeBaseIDs) == 0 {
		return []DocumentSearchHit{}, nil
	}
	if limit <= 0 {
		return nil, &WriteError{
			Op:   "search knowledge base documents (pg_search)",
			Kind: WriteErrorInvalidInput,
		}
	}
	preparedQuery, err := sanitizeBm25Query(trimmed)
	if err != nil {
		return nil, fmt.Errorf(
			"%w: %s",
			&WriteError{
				Op:   "search knowledge base documents (pg_search)",
				Kind: WriteErrorInvalidInput,
			},
			err,
		)
	}

	candidateLimit := limit
	if s.scope.kind == scopePersonal {
		candidateLimit = max(limit*pgSearchMaxCandidateMultiplier, pgSearchMinCandidates)
	}

	inlineQuery, inlineArgs := buildPgSearchInlineQuery(
		s.scope, preparedQuery, knowledgeBaseIDs, limit, candidateLimit,
	)
	fileQuery, fileArgs := buildPgSearchFileBackedQuery(
		s.scope, preparedQuery, knowledgeBaseIDs, limit, candidateLimit,
	)

	inlineRows, err := s.queryDocumentSearchHits(
		ctx, "search inline knowledge base documents (pg_search)", inlineQuery, inlineArgs,
	)
	if err != nil {
		return nil, err
	}
	fileRows, err := s.queryDocumentSearchHits(
		ctx, "search file-backed knowledge base documents (pg_search)", fileQuery, fileArgs,
	)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]int, len(inlineRows)+len(fileRows))
	merged := make([]DocumentSearchHit, 0, len(inlineRows)+len(fileRows))
	add := func(row DocumentSearchHit) {
		if index, ok := byID[row.DocumentID]; ok {
			if row.Score > merged[index].Score {
				merged[index] = row
			}
			return
		}
		byID[row.DocumentID] = len(merged)
		merged = append(merged, row)
	}
	for _, row := range inlineRows {
		add(row)
	}
	for _, row := range fileRows {
		add(row)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].Score == merged[j].Score {
			return merged[i].DocumentID < merged[j].DocumentID
		}
		return merged[i].Score > merged[j].Score
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return merged, nil
}

// buildPgSearchInlineQuery renders the inline-document BM25 query. The outer
// filter mirrors notAgentShareDocument("documents.metadata") in the baseline;
// the inner filter mirrors notAgentShareFileReference("documents.file_id").
func buildPgSearchInlineQuery(
	scope readScope,
	preparedQuery string,
	knowledgeBaseIDs []string,
	limit int,
	candidateLimit int,
) (string, []any) {
	builder := newSearchArgBuilder()
	scopeSQL, scopeArgs := scope.buildPredicate(
		builder.next(), "documents.user_id", "documents.workspace_id", "documents.visibility",
	)
	builder.addAll(scopeArgs...)

	queryPlaceholder := builder.add(preparedQuery)
	kbPlaceholders := make([]string, len(knowledgeBaseIDs))
	for i, id := range knowledgeBaseIDs {
		kbPlaceholders[i] = builder.add(id)
	}
	candidatePlaceholder := builder.add(candidateLimit)
	limitPlaceholder := builder.add(limit)

	query := fmt.Sprintf(
		`SELECT hits.id, hits.file_id, hits.knowledge_base_id, hits.score,
			hits.content, hits.title, hits.filename, hits.updated_at
		 FROM (
			SELECT documents.id AS id,
				documents.file_id AS file_id,
				documents.knowledge_base_id AS knowledge_base_id,
				paradedb.score(documents.id)::double precision AS score,
				documents.content AS content,
				documents.title AS title,
				documents.filename AS filename,
				documents.updated_at AS updated_at,
				documents.metadata AS metadata
			FROM documents
			WHERE (%s)
				AND documents.is_deleted IS NOT TRUE
				AND documents.file_type <> 'custom/folder'
				AND documents.knowledge_base_id IN (%s)
				AND NOT EXISTS (
					SELECT 1 FROM files
					WHERE files.id = documents.file_id
						AND COALESCE(files.metadata ? 'agentShare', false)
				)
				AND (
					documents.title @@@ %s
					OR documents.slug @@@ %s
					OR documents.content @@@ %s
				)
			ORDER BY score DESC, documents.id ASC
			LIMIT %s
		 ) AS hits
		 WHERE NOT COALESCE(hits.metadata ? 'agentShare', false)
		 ORDER BY hits.score DESC, hits.id ASC
		 LIMIT %s`,
		scopeSQL,
		strings.Join(kbPlaceholders, ", "),
		queryPlaceholder,
		queryPlaceholder,
		queryPlaceholder,
		candidatePlaceholder,
		limitPlaceholder,
	)
	return query, builder.values
}

// buildPgSearchFileBackedQuery renders the file-backed document BM25 query.
func buildPgSearchFileBackedQuery(
	scope readScope,
	preparedQuery string,
	knowledgeBaseIDs []string,
	limit int,
	candidateLimit int,
) (string, []any) {
	builder := newSearchArgBuilder()
	scopeSQL, scopeArgs := scope.buildPredicate(
		builder.next(), "documents.user_id", "documents.workspace_id", "documents.visibility",
	)
	builder.addAll(scopeArgs...)
	fileScopeSQL, fileScopeArgs := scope.buildPredicate(
		builder.next(),
		"knowledge_base_files.user_id",
		"knowledge_base_files.workspace_id",
		"",
	)
	builder.addAll(fileScopeArgs...)

	queryPlaceholder := builder.add(preparedQuery)
	kbPlaceholders := make([]string, len(knowledgeBaseIDs))
	for i, id := range knowledgeBaseIDs {
		kbPlaceholders[i] = builder.add(id)
	}
	candidatePlaceholder := builder.add(candidateLimit)
	limitPlaceholder := builder.add(limit)

	query := fmt.Sprintf(
		`SELECT hits.id, hits.file_id, hits.knowledge_base_id, hits.score,
			hits.content, hits.title, hits.filename, hits.updated_at
		 FROM (
			SELECT documents.id AS id,
				documents.file_id AS file_id,
				knowledge_base_files.knowledge_base_id AS knowledge_base_id,
				paradedb.score(documents.id)::double precision AS score,
				documents.content AS content,
				documents.title AS title,
				documents.filename AS filename,
				documents.updated_at AS updated_at,
				documents.metadata AS metadata
			FROM documents
			INNER JOIN knowledge_base_files
				ON knowledge_base_files.file_id = documents.file_id
				AND (%s)
				AND knowledge_base_files.knowledge_base_id IN (%s)
			WHERE (%s)
				AND documents.is_deleted IS NOT TRUE
				AND documents.file_type <> 'custom/folder'
				AND NOT EXISTS (
					SELECT 1 FROM files
					WHERE files.id = documents.file_id
						AND COALESCE(files.metadata ? 'agentShare', false)
				)
				AND (
					documents.title @@@ %s
					OR documents.slug @@@ %s
					OR documents.content @@@ %s
				)
			ORDER BY score DESC, documents.id ASC
			LIMIT %s
		 ) AS hits
		 WHERE NOT COALESCE(hits.metadata ? 'agentShare', false)
		 ORDER BY hits.score DESC, hits.id ASC
		 LIMIT %s`,
		fileScopeSQL,
		strings.Join(kbPlaceholders, ", "),
		scopeSQL,
		queryPlaceholder,
		queryPlaceholder,
		queryPlaceholder,
		candidatePlaceholder,
		limitPlaceholder,
	)
	return query, builder.values
}

// sanitizeBm25Query mirrors sanitizeBm25Query / normalizeBm25Terms in
// packages/database/src/utils/bm25.ts with SAFE_BM25_QUERY_OPTIONS.
func sanitizeBm25Query(query string) (string, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(query), "-", " ")
	fields := strings.Fields(normalized)
	terms := make([]string, 0, len(fields))
	for _, field := range fields {
		if field == "" {
			continue
		}
		switch strings.ToUpper(field) {
		case "AND", "OR", "NOT":
			continue
		}
		if len(terms) >= pgSearchMaxQueryTerms {
			break
		}
		terms = append(terms, escapeBm25Term(field))
	}
	if len(terms) == 0 {
		return "", fmt.Errorf("Query is empty after sanitization")
	}
	return strings.Join(terms, " AND "), nil
}

func escapeBm25Term(term string) string {
	var builder strings.Builder
	builder.Grow(len(term))
	for _, char := range term {
		switch char {
		case '+', '&', '|', '!', '(', ')', '{', '}', '[', ']', '^', '"', '\'', '`',
			'~', '*', '?', ':', '\\', '/', '<', '>':
			builder.WriteByte('\\')
		}
		builder.WriteRune(char)
	}
	return builder.String()
}
