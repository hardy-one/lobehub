package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// DocumentSearchHit is one ranked row returned by
// DocumentStore.SearchKnowledgeBaseDocuments.
type DocumentSearchHit struct {
	DocumentID      string
	FileID          *string
	KnowledgeBaseID *string
	Score           float64
	Content         *string
	Title           *string
	Filename        *string
	UpdatedAt       time.Time
}

type likeSearchField struct {
	expression string
	weight     int
}

const (
	knowledgeBaseDocumentMaxTerms = 48
	knowledgeBaseDocumentSnippet  = 300
)

var uuidTextPattern = regexp.MustCompile(
	`^(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
)

// SearchKnowledgeBaseDocuments mirrors the pg_like FTS backend's
// searchKnowledgeBaseDocuments query (packages/database/src/repositories/
// ftsSearch/postgres/documents.ts:238-352) for knowledge-base documents.
//
// Inline documents are matched through documents.knowledge_base_id; parsed
// file-backed documents are matched through knowledge_base_files.file_id, and
// rows are merged by document id keeping the highest score. Only the
// extension-free pg_like scoring dialect is implemented; pg_search BM25 and
// Elasticsearch provider selection are documented gaps in the wiring README.
// A blank query or empty knowledgeBaseIDs returns an empty slice without
// querying; a non-positive limit is reported as invalid input.
func (s *DocumentStore) SearchKnowledgeBaseDocuments(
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
			Op:   "search knowledge base documents",
			Kind: WriteErrorInvalidInput,
		}
	}

	inlineRows, err := s.searchInlineKnowledgeBaseDocuments(
		ctx, trimmed, knowledgeBaseIDs, limit,
	)
	if err != nil {
		return nil, err
	}
	fileBackedRows, err := s.searchFileBackedKnowledgeBaseDocuments(
		ctx, trimmed, knowledgeBaseIDs, limit,
	)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]int, len(inlineRows)+len(fileBackedRows))
	merged := make([]DocumentSearchHit, 0, len(inlineRows)+len(fileBackedRows))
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
	for _, row := range fileBackedRows {
		add(row)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		return merged[i].Score > merged[j].Score
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return merged, nil
}

func (s *DocumentStore) searchInlineKnowledgeBaseDocuments(
	ctx context.Context,
	query string,
	knowledgeBaseIDs []string,
	limit int,
) ([]DocumentSearchHit, error) {
	builder := newSearchArgBuilder()
	scopeStart := builder.next()
	scopeSQL, scopeArgs := s.scope.buildPredicate(
		scopeStart, "documents.user_id", "documents.workspace_id", "documents.visibility",
	)
	builder.addAll(scopeArgs...)

	placeholders := make([]string, len(knowledgeBaseIDs))
	for i, id := range knowledgeBaseIDs {
		placeholders[i] = builder.add(id)
	}
	matchSQL, scoreSQL := builder.likeSearchFragments(query)
	limitPlaceholder := builder.add(limit)

	querySQL := fmt.Sprintf(
		`SELECT hits.id, hits.file_id, hits.knowledge_base_id, hits.score,
			hits.content, hits.title, hits.filename, hits.updated_at
		 FROM (
			SELECT documents.id AS id,
				documents.file_id AS file_id,
				documents.knowledge_base_id AS knowledge_base_id,
				%s::double precision AS score,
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
				AND %s
			ORDER BY score DESC, documents.id ASC
			LIMIT %s
		 ) AS hits
		 WHERE NOT COALESCE(hits.metadata ? 'agentShare', false)
		 ORDER BY hits.score DESC, hits.id ASC
		 LIMIT %s`,
		scoreSQL,
		scopeSQL,
		strings.Join(placeholders, ", "),
		matchSQL,
		limitPlaceholder,
		limitPlaceholder,
	)
	return s.queryDocumentSearchHits(ctx, "search inline knowledge base documents", querySQL, builder.values)
}

func (s *DocumentStore) searchFileBackedKnowledgeBaseDocuments(
	ctx context.Context,
	query string,
	knowledgeBaseIDs []string,
	limit int,
) ([]DocumentSearchHit, error) {
	builder := newSearchArgBuilder()
	scopeStart := builder.next()
	scopeSQL, scopeArgs := s.scope.buildPredicate(
		scopeStart, "documents.user_id", "documents.workspace_id", "documents.visibility",
	)
	builder.addAll(scopeArgs...)

	fileScopeStart := builder.next()
	fileScopeSQL, fileScopeArgs := s.scope.buildPredicate(
		fileScopeStart,
		"knowledge_base_files.user_id",
		"knowledge_base_files.workspace_id",
		"",
	)
	builder.addAll(fileScopeArgs...)

	placeholders := make([]string, len(knowledgeBaseIDs))
	for i, id := range knowledgeBaseIDs {
		placeholders[i] = builder.add(id)
	}
	matchSQL, scoreSQL := builder.likeSearchFragments(query)
	limitPlaceholder := builder.add(limit)

	querySQL := fmt.Sprintf(
		`SELECT hits.id, hits.file_id, hits.knowledge_base_id, hits.score,
			hits.content, hits.title, hits.filename, hits.updated_at
		 FROM (
			SELECT documents.id AS id,
				documents.file_id AS file_id,
				knowledge_base_files.knowledge_base_id AS knowledge_base_id,
				%s::double precision AS score,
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
				AND %s
			ORDER BY score DESC, documents.id ASC
			LIMIT %s
		 ) AS hits
		 WHERE NOT COALESCE(hits.metadata ? 'agentShare', false)
		 ORDER BY hits.score DESC, hits.id ASC
		 LIMIT %s`,
		scoreSQL,
		fileScopeSQL,
		strings.Join(placeholders, ", "),
		scopeSQL,
		matchSQL,
		limitPlaceholder,
		limitPlaceholder,
	)
	return s.queryDocumentSearchHits(ctx, "search file-backed knowledge base documents", querySQL, builder.values)
}

func (s *DocumentStore) queryDocumentSearchHits(
	ctx context.Context,
	operation string,
	query string,
	args []any,
) ([]DocumentSearchHit, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", operation, err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]DocumentSearchHit, 0)
	for rows.Next() {
		var (
			documentID string
			fileID     sql.NullString
			kbID       sql.NullString
			score      float64
			content    sql.NullString
			title      sql.NullString
			filename   sql.NullString
			updatedAt  time.Time
		)
		if err := rows.Scan(
			&documentID, &fileID, &kbID, &score, &content, &title, &filename, &updatedAt,
		); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan %s row: %w", operation, err)
		}
		record := DocumentSearchHit{
			DocumentID:      documentID,
			FileID:          nullableStringPtr(fileID),
			KnowledgeBaseID: nullableStringPtr(kbID),
			Score:           score,
			Content:         nullableStringPtr(content),
			Title:           nullableStringPtr(title),
			Filename:        nullableStringPtr(filename),
			UpdatedAt:       updatedAt,
		}
		result = append(result, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate %s rows: %w", operation, err)
	}
	return result, nil
}

// likeSearchFragments renders the pg_like dialect match and score SQL
// fragments (packages/database/src/repositories/ftsSearch/pgLike/dialect.ts).
// Literal values are escaped and always bound as parameters; field names are
// fixed identifiers.
func (b *searchArgBuilder) likeSearchFragments(query string) (string, string) {
	trimmed := strings.TrimSpace(query)
	phrase := escapeLikeLiteral(trimmed)
	phrasePlaceholder := b.add(phrase)
	prefixPlaceholder := b.add(phrase + "%")
	containsPlaceholder := b.add("%" + phrase + "%")

	terms := splitLikeTerms(trimmed)
	termPlaceholders := make([]string, len(terms))
	for i, term := range terms {
		termPlaceholders[i] = b.add("%" + escapeLikeLiteral(term) + "%")
	}

	fields := []likeSearchField{
		{expression: "documents.title", weight: 4},
		{expression: "documents.slug", weight: 3},
		{expression: "documents.content", weight: 1},
	}
	matchParts := make([]string, 0, len(fields))
	scoreParts := make([]string, 0, len(fields))
	for _, field := range fields {
		termMatches := make([]string, len(termPlaceholders))
		for i, placeholder := range termPlaceholders {
			termMatches[i] = fmt.Sprintf(
				"%s ILIKE %s ESCAPE '\\'", field.expression, placeholder,
			)
		}
		allTerms := "(" + strings.Join(termMatches, " AND ") + ")"
		matchParts = append(matchParts, allTerms)
		scoreParts = append(scoreParts, fmt.Sprintf(
			`(CASE
				WHEN %s ILIKE %s ESCAPE '\' THEN %d
				WHEN %s ILIKE %s ESCAPE '\' THEN %d
				WHEN %s ILIKE %s ESCAPE '\' THEN %d
				WHEN %s THEN %d
				ELSE 0 END)`,
			field.expression, phrasePlaceholder, field.weight*4,
			field.expression, prefixPlaceholder, field.weight*3,
			field.expression, containsPlaceholder, field.weight*2,
			allTerms, field.weight,
		))
	}
	return "(" + strings.Join(matchParts, " OR ") + ")",
		"(" + strings.Join(scoreParts, " + ") + ")"
}

func escapeLikeLiteral(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

func splitLikeTerms(query string) []string {
	trimmed := strings.TrimSpace(query)
	fields := strings.Fields(strings.ReplaceAll(trimmed, "-", " "))
	if len(fields) > knowledgeBaseDocumentMaxTerms {
		fields = fields[:knowledgeBaseDocumentMaxTerms]
	}
	if len(fields) == 0 {
		return []string{trimmed}
	}
	return fields
}

// ListRevokedFromAllAgents mirrors AgentDocumentModel.listRevokedFromAllAgents
// (packages/database/src/models/agentDocuments/agentDocument/queries.ts:419-445).
//
// It considers non-UUID document ids only, reads agent_documents bindings in
// the store's workspace scope whose backing document is not agentShare
// metadata, treats a binding as live when it is not soft-deleted and
// access_self has the READ bit (2), and subtracts documents that are still
// knowledge-base members (inline user knowledge base or linked through
// knowledge_base_files). The store should be constructed with the standard
// caller visibility because the baseline constructs AgentDocumentModel without
// callerAgentVisibility.
func (s *DocumentStore) ListRevokedFromAllAgents(
	ctx context.Context,
	documentIDs []string,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	ids := make([]string, 0, len(documentIDs))
	seen := make(map[string]struct{}, len(documentIDs))
	for _, id := range documentIDs {
		if id == "" || uuidTextPattern.MatchString(id) {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return []string{}, nil
	}

	bindings, err := s.loadAgentDocumentBindings(ctx, ids)
	if err != nil {
		return nil, err
	}
	live := make(map[string]struct{})
	candidates := make([]string, 0)
	candidateSeen := make(map[string]struct{})
	allBound := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		if _, ok := candidateSeen[binding.documentID]; !ok {
			candidateSeen[binding.documentID] = struct{}{}
			allBound = append(allBound, binding.documentID)
		}
		if !binding.deleted && binding.accessSelf&2 == 2 {
			live[binding.documentID] = struct{}{}
		}
	}
	for _, id := range allBound {
		if _, ok := live[id]; !ok {
			candidates = append(candidates, id)
		}
	}
	if len(candidates) == 0 {
		return []string{}, nil
	}

	members, err := s.listKnowledgeBaseMemberIDs(ctx, candidates)
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(candidates))
	for _, id := range candidates {
		if _, ok := members[id]; !ok {
			result = append(result, id)
		}
	}
	return result, nil
}

type agentDocumentBinding struct {
	accessSelf int
	deleted    bool
	documentID string
}

func (s *DocumentStore) loadAgentDocumentBindings(
	ctx context.Context,
	ids []string,
) ([]agentDocumentBinding, error) {
	builder := newSearchArgBuilder()
	scopeStart := builder.next()
	scopeSQL, scopeArgs := s.scope.buildPredicate(
		scopeStart, "agent_documents.user_id", "agent_documents.workspace_id", "",
	)
	builder.addAll(scopeArgs...)

	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = builder.add(id)
	}
	query := fmt.Sprintf(
		`SELECT agent_documents.access_self, agent_documents.deleted_at,
			agent_documents.document_id
		 FROM agent_documents
		 WHERE (%s)
			AND agent_documents.document_id IN (%s)
			AND EXISTS (
				SELECT 1 FROM documents
				WHERE documents.id = agent_documents.document_id
					AND NOT COALESCE(documents.metadata ? 'agentShare', false)
			)
		 ORDER BY agent_documents.document_id ASC, agent_documents.id ASC`,
		scopeSQL, strings.Join(placeholders, ", "),
	)
	rows, err := s.db.QueryContext(ctx, query, builder.values...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: list agent document bindings: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]agentDocumentBinding, 0)
	for rows.Next() {
		var (
			accessSelf int
			deletedAt  sql.NullTime
			documentID string
		)
		if err := rows.Scan(&accessSelf, &deletedAt, &documentID); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan agent document binding: %w", err)
		}
		result = append(result, agentDocumentBinding{
			accessSelf: accessSelf,
			deleted:    deletedAt.Valid,
			documentID: documentID,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate agent document bindings: %w", err)
	}
	return result, nil
}

func (s *DocumentStore) listKnowledgeBaseMemberIDs(
	ctx context.Context,
	ids []string,
) (map[string]struct{}, error) {
	builder := newSearchArgBuilder()
	scopeStart := builder.next()
	scopeSQL, scopeArgs := s.scope.buildPredicate(
		scopeStart, "documents.user_id", "documents.workspace_id", "documents.visibility",
	)
	builder.addAll(scopeArgs...)

	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = builder.add(id)
	}
	query := fmt.Sprintf(
		`SELECT DISTINCT documents.id
		 FROM documents
		 LEFT JOIN knowledge_base_files
			ON documents.file_id = knowledge_base_files.file_id
		 LEFT JOIN knowledge_bases
			ON documents.knowledge_base_id = knowledge_bases.id
		 WHERE (%s)
			AND documents.is_deleted IS NOT TRUE
			AND NOT COALESCE(documents.metadata ? 'agentShare', false)
			AND documents.id IN (%s)
			AND (
				(documents.knowledge_base_id IS NOT NULL
					AND (knowledge_bases.type IS NULL
						OR knowledge_bases.type NOT IN ('agent', 'project')))
				OR knowledge_base_files.file_id IS NOT NULL
			)
		 ORDER BY documents.id ASC`,
		scopeSQL, strings.Join(placeholders, ", "),
	)
	rows, err := s.db.QueryContext(ctx, query, builder.values...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: list knowledge base member documents: %w", err)
	}
	defer func() { _ = rows.Close() }()

	members := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan knowledge base member document: %w", err)
		}
		members[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate knowledge base member documents: %w", err)
	}
	return members, nil
}
