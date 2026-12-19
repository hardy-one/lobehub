package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	chunkColumns = `id, text, abstract, metadata, index, type, client_id,
		user_id, workspace_id, accessed_at, created_at, updated_at`
	chunkColumnsAliased = `chunks.id, chunks.text, chunks.abstract, chunks.metadata,
		chunks.index, chunks.type, chunks.client_id, chunks.user_id,
		chunks.workspace_id, chunks.accessed_at, chunks.created_at, chunks.updated_at`
)

type chunkExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func prepareChunkRows(
	inputs []ChunkInput,
	userID string,
	workspaceID any,
	now time.Time,
) ([]ChunkRecord, error) {
	rows := make([]ChunkRecord, len(inputs))
	for i, input := range inputs {
		id := input.ID
		if id == "" {
			id = uuid.NewString()
		}
		metadataArg, err := encodeJSONArg("metadata", input.Metadata)
		if err != nil {
			return nil, err
		}
		rows[i] = ChunkRecord{
			ID:          id,
			Text:        cloneStringPtr(input.Text),
			Abstract:    cloneStringPtr(input.Abstract),
			Metadata:    decodeJSONArg(metadataArg),
			Index:       cloneIntPtr(input.Index),
			Type:        cloneStringPtr(input.Type),
			ClientID:    cloneStringPtr(input.ClientID),
			UserID:      stringPtrOrNil(userID),
			WorkspaceID: stringPtrFromAny(workspaceID),
			AccessedAt:  now,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
	}
	return rows, nil
}

func insertChunkRows(
	ctx context.Context,
	exec chunkExecer,
	rows []ChunkRecord,
	userID string,
	workspaceID any,
	now time.Time,
) error {
	for start := 0; start < len(rows); start += ChunkInsertBatchSize {
		end := start + ChunkInsertBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		placeholders := make([]string, 0, end-start)
		args := make([]any, 0, (end-start)*12)
		for i := start; i < end; i++ {
			base := len(args) + 1
			placeholders = append(placeholders, fmt.Sprintf(
				"($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d)",
				base, base+1, base+2, base+3, base+4, base+5,
				base+6, base+7, base+8, base+9, base+10, base+11,
			))
			row := rows[i]
			metadataArg, err := encodeJSONArg("metadata", row.Metadata)
			if err != nil {
				return err
			}
			args = append(args,
				row.ID,
				nullableString(row.Text),
				nullableString(row.Abstract),
				metadataArg,
				nullableInt(row.Index),
				nullableString(row.Type),
				nullableString(row.ClientID),
				userID,
				workspaceID,
				row.AccessedAt,
				row.CreatedAt,
				row.UpdatedAt,
			)
		}
		query := `INSERT INTO chunks (` + chunkColumns + `) VALUES ` +
			strings.Join(placeholders, ", ")
		if _, err := exec.ExecContext(ctx, query, args...); err != nil {
			return mapWriteError("bulk create chunks", ctx, err)
		}
	}
	return nil
}

func insertFileChunkRows(
	ctx context.Context,
	exec chunkExecer,
	rows []ChunkRecord,
	fileID string,
	userID string,
	workspaceID any,
	now time.Time,
) error {
	for start := 0; start < len(rows); start += ChunkInsertBatchSize {
		end := start + ChunkInsertBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		placeholders := make([]string, 0, end-start)
		args := make([]any, 0, (end-start)*5)
		for i := start; i < end; i++ {
			base := len(args) + 1
			placeholders = append(placeholders, fmt.Sprintf(
				"($%d, $%d, $%d, $%d, $%d)",
				base, base+1, base+2, base+3, base+4,
			))
			args = append(args, fileID, rows[i].ID, now, userID, workspaceID)
		}
		if _, err := exec.ExecContext(
			ctx,
			`INSERT INTO file_chunks (file_id, chunk_id, created_at, user_id, workspace_id)
			 VALUES `+strings.Join(placeholders, ", "),
			args...,
		); err != nil {
			return mapWriteError("link chunks to file", ctx, err)
		}
	}
	return nil
}

func insertDocumentChunkRows(
	ctx context.Context,
	exec chunkExecer,
	rows []ChunkRecord,
	pageIndexes []*int,
	documentID string,
	userID string,
	workspaceID any,
	now time.Time,
) error {
	for start := 0; start < len(rows); start += ChunkInsertBatchSize {
		end := start + ChunkInsertBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		placeholders := make([]string, 0, end-start)
		args := make([]any, 0, (end-start)*6)
		for i := start; i < end; i++ {
			base := len(args) + 1
			placeholders = append(placeholders, fmt.Sprintf(
				"($%d, $%d, $%d, $%d, $%d, $%d)",
				base, base+1, base+2, base+3, base+4, base+5,
			))
			args = append(args,
				documentID,
				rows[i].ID,
				nullableInt(pageIndexes[i]),
				userID,
				now,
				workspaceID,
			)
		}
		if _, err := exec.ExecContext(
			ctx,
			`INSERT INTO document_chunks
				(document_id, chunk_id, page_index, user_id, created_at, workspace_id)
			 VALUES `+strings.Join(placeholders, ", "),
			args...,
		); err != nil {
			return mapWriteError("link chunks to document", ctx, err)
		}
	}
	return nil
}

func deleteChunksByFileIDTx(
	ctx context.Context,
	exec chunkExecer,
	fileID string,
	scope readScope,
) (int64, error) {
	linkScopeSQL, linkScopeArgs := scope.buildPredicate(
		2, "file_chunks.user_id", "file_chunks.workspace_id", "",
	)
	chunkScopeSQL, chunkScopeArgs := scope.buildPredicate(
		2+len(linkScopeArgs), "chunks.user_id", "chunks.workspace_id", "",
	)
	args := make([]any, 0, 1+len(linkScopeArgs)+len(chunkScopeArgs))
	args = append(args, fileID)
	args = append(args, linkScopeArgs...)
	args = append(args, chunkScopeArgs...)
	query := fmt.Sprintf(
		`DELETE FROM chunks
		 WHERE id IN (
			SELECT file_chunks.chunk_id
			FROM file_chunks
			WHERE file_chunks.file_id = $1 AND (%s)
		 )
		 AND (%s)`,
		linkScopeSQL, chunkScopeSQL,
	)
	result, err := exec.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("delete chunks by file id", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("knowledge/store: delete chunks by file id affected rows: %w", err)
	}
	return affected, nil
}

func deleteChunksByDocumentIDTx(
	ctx context.Context,
	exec chunkExecer,
	documentID string,
	scope readScope,
) (int64, error) {
	linkScopeSQL, linkScopeArgs := scope.buildPredicate(
		2, "document_chunks.user_id", "document_chunks.workspace_id", "",
	)
	chunkScopeSQL, chunkScopeArgs := scope.buildPredicate(
		2+len(linkScopeArgs), "chunks.user_id", "chunks.workspace_id", "",
	)
	args := make([]any, 0, 1+len(linkScopeArgs)+len(chunkScopeArgs))
	args = append(args, documentID)
	args = append(args, linkScopeArgs...)
	args = append(args, chunkScopeArgs...)
	query := fmt.Sprintf(
		`DELETE FROM chunks
		 WHERE id IN (
			SELECT document_chunks.chunk_id
			FROM document_chunks
			WHERE document_chunks.document_id = $1 AND (%s)
		 )
		 AND (%s)`,
		linkScopeSQL, chunkScopeSQL,
	)
	result, err := exec.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("delete chunks by document id", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf(
			"knowledge/store: delete chunks by document id affected rows: %w", err,
		)
	}
	return affected, nil
}

type chunkScanState struct {
	rec         ChunkRecord
	text        sql.NullString
	abstract    sql.NullString
	metadataRaw []byte
	index       sql.NullInt64
	chunkType   sql.NullString
	clientID    sql.NullString
	userID      sql.NullString
	workspaceID sql.NullString
	accessedAt  time.Time
	createdAt   time.Time
	updatedAt   time.Time
}

func newChunkScanState() *chunkScanState {
	return &chunkScanState{}
}

func (s *chunkScanState) dest() []any {
	return []any{
		&s.rec.ID,
		&s.text,
		&s.abstract,
		&s.metadataRaw,
		&s.index,
		&s.chunkType,
		&s.clientID,
		&s.userID,
		&s.workspaceID,
		&s.accessedAt,
		&s.createdAt,
		&s.updatedAt,
	}
}

func (s *chunkScanState) finish() *ChunkRecord {
	s.rec.Text = nullableStringPtr(s.text)
	s.rec.Abstract = nullableStringPtr(s.abstract)
	s.rec.Metadata = decodeMetadata(s.metadataRaw)
	if s.index.Valid {
		value := int(s.index.Int64)
		s.rec.Index = &value
	}
	s.rec.Type = nullableStringPtr(s.chunkType)
	s.rec.ClientID = nullableStringPtr(s.clientID)
	s.rec.UserID = nullableStringPtr(s.userID)
	s.rec.WorkspaceID = nullableStringPtr(s.workspaceID)
	s.rec.AccessedAt = s.accessedAt
	s.rec.CreatedAt = s.createdAt
	s.rec.UpdatedAt = s.updatedAt
	return &s.rec
}

func scanChunk(row rowScanner) (*ChunkRecord, error) {
	state := newChunkScanState()
	if err := row.Scan(state.dest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return state.finish(), nil
}

func scanChunkRows(rows *sql.Rows, label string) ([]ChunkRecord, error) {
	result := make([]ChunkRecord, 0)
	for rows.Next() {
		state := newChunkScanState()
		if err := rows.Scan(state.dest()...); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan %s: %w", label, err)
		}
		result = append(result, *state.finish())
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate %s: %w", label, err)
	}
	return result, nil
}

func mapChunkText(chunk *ChunkRecord) (string, bool) {
	if chunk.Type != nil && *chunk.Type == "Table" {
		var textValue any
		if chunk.Text != nil {
			textValue = *chunk.Text
		}
		var htmlValue any = jsUndefined{}
		if chunk.Metadata != nil {
			if value, ok := chunk.Metadata["text_as_html"]; ok {
				htmlValue = value
			}
		}
		return fmt.Sprintf(
			"%s\n\ncontent in Table html is below:\n%s\n",
			jsStringify(textValue),
			jsStringify(htmlValue),
		), true
	}
	if chunk.Text == nil || *chunk.Text == "" {
		return "", false
	}
	return *chunk.Text, true
}

type jsUndefined struct{}

func jsStringify(value any) string {
	if _, ok := value.(jsUndefined); ok {
		return "undefined"
	}
	if value == nil {
		return "null"
	}
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(typed)
	}
}

func (s *ChunkStore) workspaceValue() any {
	if s.scope.kind == scopePersonal {
		return nil
	}
	return s.scope.workspaceID
}

func (s *ChunkStore) workspaceStringPtr() *string {
	if s.scope.kind == scopePersonal {
		return nil
	}
	value := s.scope.workspaceID
	return &value
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableStringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneIntPtr(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func stringPtrOrNil(value string) *string {
	if value == "" {
		return nil
	}
	copied := value
	return &copied
}

func stringPtrFromAny(value any) *string {
	typed, ok := value.(string)
	if !ok || typed == "" {
		return nil
	}
	copied := typed
	return &copied
}

func decodeJSONArg(arg any) map[string]any {
	encoded, ok := arg.(string)
	if !ok {
		return nil
	}
	return decodeMetadata([]byte(encoded))
}
