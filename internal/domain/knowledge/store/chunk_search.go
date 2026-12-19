package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// ChunkSemanticSearchRecord is one chunk returned by
// ChunkStore.SemanticSearchForChat. FileID, FileName, Index and Text are nil
// when the corresponding joined column is SQL NULL (or Text when a non-Table
// chunk holds SQL NULL). Table chunks carry the formatted text produced by
// ChunkModel.mapChunkText.
type ChunkSemanticSearchRecord struct {
	FileID     *string
	FileName   *string
	ChunkID    string
	Index      *int
	Similarity float64
	Text       *string
	Type       *string
	Metadata   map[string]any
}

// SemanticSearchForChat mirrors ChunkModel.semanticSearchForChat in
// packages/database/src/models/chunk.ts:207-253.
//
// Chunks are ranked by cosine similarity (1 - cosine distance) against the
// supplied 1024-dimensional query embedding and limited to topK rows. The
// chunks and file_chunks scope predicates restrict rows to the store's
// personal/workspace scope; like the baseline, the left-joined files row is
// not scope-filtered (it only supplies file id/name). An empty fileIDs list,
// a non-positive topK, or a nil database never queries rows.
func (s *ChunkStore) SemanticSearchForChat(
	ctx context.Context,
	embedding []float32,
	fileIDs []string,
	topK int,
) ([]ChunkSemanticSearchRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if len(fileIDs) == 0 || topK <= 0 {
		return []ChunkSemanticSearchRecord{}, nil
	}
	if embedding == nil {
		return nil, &WriteError{Op: "semantic search chunks", Kind: WriteErrorInvalidInput}
	}
	vectorArg, err := encodeEmbeddingVector(embedding)
	if err != nil {
		return nil, err
	}

	builder := newSearchArgBuilder()
	builder.add(vectorArg)
	placeholders := make([]string, len(fileIDs))
	for i, id := range fileIDs {
		placeholders[i] = builder.add(id)
	}

	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		builder.next(), "chunks.user_id", "chunks.workspace_id", "",
	)
	builder.addAll(chunkScopeArgs...)
	fileScopeSQL, fileScopeArgs := s.scope.buildPredicate(
		builder.next(), "fc.user_id", "fc.workspace_id", "",
	)
	builder.addAll(fileScopeArgs...)
	limitPlaceholder := builder.add(topK)

	query := fmt.Sprintf(
		`SELECT f.id, f.name, chunks.id, chunks.index, chunks.metadata,
			chunks.text, chunks.type,
			1 - (e.embeddings <=> $1::vector) AS similarity
		 FROM chunks
		 LEFT JOIN embeddings e ON chunks.id = e.chunk_id
		 LEFT JOIN file_chunks fc ON chunks.id = fc.chunk_id
		 LEFT JOIN files f ON fc.file_id = f.id
		 WHERE fc.file_id IN (%s)
			AND (%s)
			AND (%s)
		 ORDER BY similarity DESC, chunks.id ASC
		 LIMIT %s`,
		strings.Join(placeholders, ", "),
		chunkScopeSQL,
		fileScopeSQL,
		limitPlaceholder,
	)

	rows, err := s.db.QueryContext(ctx, query, builder.values...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: semantic search chunks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]ChunkSemanticSearchRecord, 0)
	for rows.Next() {
		var (
			fileID     sql.NullString
			fileName   sql.NullString
			chunkID    string
			index      sql.NullInt64
			metadata   []byte
			text       sql.NullString
			chunkType  sql.NullString
			similarity sql.NullFloat64
		)
		if err := rows.Scan(
			&fileID,
			&fileName,
			&chunkID,
			&index,
			&metadata,
			&text,
			&chunkType,
			&similarity,
		); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan semantic chunk row: %w", err)
		}
		record := ChunkSemanticSearchRecord{
			FileID:   nullableStringPtr(fileID),
			FileName: nullableStringPtr(fileName),
			ChunkID:  chunkID,
			Text:     nullableStringPtr(text),
			Type:     nullableStringPtr(chunkType),
			Metadata: decodeMetadata(metadata),
		}
		if index.Valid {
			value := int(index.Int64)
			record.Index = &value
		}
		if similarity.Valid {
			record.Similarity = similarity.Float64
		}
		record.Text = formatSemanticChunkText(record.Text, record.Type, record.Metadata)
		result = append(result, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate semantic chunks: %w", err)
	}
	return result, nil
}

// formatSemanticChunkText mirrors ChunkModel.mapChunkText. Non-Table chunks
// keep their stored text (including NULL and empty strings); Table chunks
// always render the text_as_html wrapper.
func formatSemanticChunkText(
	text *string,
	chunkType *string,
	metadata map[string]any,
) *string {
	if chunkType == nil || *chunkType != "Table" {
		return cloneStringPtr(text)
	}
	var textValue any
	if text != nil {
		textValue = *text
	}
	htmlValue := any(jsUndefined{})
	if metadata != nil {
		if value, ok := metadata["text_as_html"]; ok {
			htmlValue = value
		}
	}
	formatted := fmt.Sprintf(
		"%s\n\ncontent in Table html is below:\n%s\n",
		jsStringify(textValue),
		jsStringify(htmlValue),
	)
	return &formatted
}

type searchArgBuilder struct {
	values []any
}

func newSearchArgBuilder() *searchArgBuilder {
	return &searchArgBuilder{values: make([]any, 0, 16)}
}

func (b *searchArgBuilder) next() int {
	return len(b.values) + 1
}

func (b *searchArgBuilder) add(value any) string {
	b.values = append(b.values, value)
	return fmt.Sprintf("$%d", len(b.values))
}

func (b *searchArgBuilder) addAll(values ...any) {
	b.values = append(b.values, values...)
}
