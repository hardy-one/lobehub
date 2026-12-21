package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const (
	// EmbeddingVectorDimensions mirrors the vector(1024) column in
	// packages/database/src/schemas/rag.ts:83 and db/schema.sql:2326. It is a
	// schema-level fixed dimension, not a provider default.
	EmbeddingVectorDimensions = 1024
	// EmbeddingInsertBatchSize mirrors INSERT_BATCH_SIZE in
	// packages/database/src/utils/batchInsert.ts:8 for bulk embedding inserts.
	EmbeddingInsertBatchSize = 500
)

// EmbeddingStoreOptions configures a per-request EmbeddingStore.
type EmbeddingStoreOptions struct {
	// UserID is the authenticated caller. It is always written as user_id and
	// is matched in personal reads.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts:136-140.
	WorkspaceID *string
}

// EmbeddingStore reads and writes public.embeddings for one caller and scope.
//
// A EmbeddingStore is immutable after construction and safe for concurrent
// use. Construct one per request so caller and workspace options never leak
// across requests.
type EmbeddingStore struct {
	db    *sql.DB
	scope readScope
}

// NewEmbeddingStore creates a per-request embedding store. A nil db is
// accepted so callers can build a store unconditionally; all operations then
// return ErrNilDB.
func NewEmbeddingStore(db *sql.DB, opts EmbeddingStoreOptions) *EmbeddingStore {
	return &EmbeddingStore{
		db:    db,
		scope: makeReadScope(opts.UserID, opts.WorkspaceID, CallerAgentVisibilityPrivate),
	}
}

// EmbeddingInput is the writable payload for a public.embeddings row.
//
// UserID and WorkspaceID always come from the store scope, mirroring
// EmbeddingModel.create/bulkCreate in
// packages/database/src/models/embedding.ts:22-44. An empty ID generates a
// UUID. A nil Embeddings slice stores SQL NULL; a non-nil slice must contain
// exactly 1024 finite values for the vector(1024) column. A nil ChunkID,
// Model or ClientID stores SQL NULL.
type EmbeddingInput struct {
	ID         string
	ChunkID    *string
	Embeddings []float32
	Model      *string
	ClientID   *string
}

// EmbeddingRecord is the full projection of a public.embeddings row.
//
// SQL NULL values for ChunkID, Model, UserID, ClientID and WorkspaceID are
// represented as nil pointers. Embeddings is nil for SQL NULL and otherwise
// contains the 1024 values stored in the vector column.
type EmbeddingRecord struct {
	ID          string
	ChunkID     *string
	Embeddings  []float32
	Model       *string
	UserID      *string
	ClientID    *string
	WorkspaceID *string
}

const (
	embeddingColumns = `id, chunk_id, embeddings::text, model, user_id,
		client_id, workspace_id`
	embeddingColumnsAliased = `e.id, e.chunk_id, e.embeddings::text, e.model,
		e.user_id, e.client_id, e.workspace_id`
)

// Create inserts one embedding in the caller's scope and returns its UUID.
// The baseline returns the database-generated id; this implementation
// generates the UUID client-side when ID is empty so Create and BulkCreate
// share the same identifier path.
func (s *EmbeddingStore) Create(ctx context.Context, input EmbeddingInput) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	id, err := s.writeEmbedding(ctx, s.db, input)
	if err != nil {
		return "", err
	}
	return id, nil
}

// BulkCreate inserts embeddings with ON CONFLICT (chunk_id) DO NOTHING,
// matching EmbeddingModel.bulkCreate
// (packages/database/src/models/embedding.ts:31-44). It returns the number of
// rows actually inserted.
//
// Empty input returns zero without querying the database. Every statement
// batch and the whole operation run inside one transaction, so a later batch
// failure rolls back earlier batches.
func (s *EmbeddingStore) BulkCreate(
	ctx context.Context,
	inputs []EmbeddingInput,
) (int64, error) {
	return s.bulkWrite(ctx, inputs, embeddingBulkConflictDoNothing)
}

// BulkUpsert inserts embeddings and updates the existing row when the chunk
// already has an embedding in the caller's scope. It is a native extension used
// by file chunk embedding so repeated runs keep one row per chunk and a changed
// vector or model replaces the stored value.
//
// The conflict update is scoped: an existing embedding owned by another user or
// workspace is left untouched. Empty input returns zero without querying the
// database. Every statement batch and the whole operation run inside one
// transaction, so a later batch failure rolls back earlier batches. The
// returned count includes both inserted and updated rows.
func (s *EmbeddingStore) BulkUpsert(
	ctx context.Context,
	inputs []EmbeddingInput,
) (int64, error) {
	return s.bulkWrite(ctx, inputs, embeddingBulkUpsert)
}

const (
	embeddingBulkConflictDoNothing = iota
	embeddingBulkUpsert
)

func (s *EmbeddingStore) bulkWrite(
	ctx context.Context,
	inputs []EmbeddingInput,
	conflictMode int,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if len(inputs) == 0 {
		return 0, nil
	}
	op := "bulk create embeddings"
	conflictClause := ` ON CONFLICT (chunk_id) DO NOTHING`
	if conflictMode == embeddingBulkUpsert {
		op = "bulk upsert embeddings"
		conflictClause = ` ON CONFLICT (chunk_id) DO UPDATE SET
			embeddings = EXCLUDED.embeddings,
			model = EXCLUDED.model
		 WHERE embeddings.user_id = EXCLUDED.user_id
			AND embeddings.workspace_id IS NOT DISTINCT FROM EXCLUDED.workspace_id`
		seen := make(map[string]struct{}, len(inputs))
		for _, input := range inputs {
			if input.ChunkID == nil {
				continue
			}
			if _, exists := seen[*input.ChunkID]; exists {
				return 0, &WriteError{
					Op:   "bulk upsert embeddings",
					Kind: WriteErrorInvalidInput,
				}
			}
			seen[*input.ChunkID] = struct{}{}
		}
	}

	type preparedEmbedding struct {
		id        string
		chunkID   any
		vector    any
		model     any
		clientID  any
		userID    string
		workspace any
	}
	rows := make([]preparedEmbedding, len(inputs))
	for i, input := range inputs {
		vectorArg, err := encodeEmbeddingVector(input.Embeddings)
		if err != nil {
			return 0, err
		}
		id := input.ID
		if id == "" {
			id = uuid.NewString()
		}
		rows[i] = preparedEmbedding{
			id:        id,
			chunkID:   nullableString(input.ChunkID),
			vector:    vectorArg,
			model:     nullableString(input.Model),
			clientID:  nullableString(input.ClientID),
			userID:    s.scope.userID,
			workspace: s.workspaceValue(),
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var affectedTotal int64
	for start := 0; start < len(rows); start += EmbeddingInsertBatchSize {
		end := start + EmbeddingInsertBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		placeholders := make([]string, 0, end-start)
		args := make([]any, 0, (end-start)*7)
		for i := start; i < end; i++ {
			base := len(args) + 1
			placeholders = append(placeholders, fmt.Sprintf(
				"($%d, $%d, $%d::vector, $%d, $%d, $%d, $%d)",
				base, base+1, base+2, base+3, base+4, base+5, base+6,
			))
			row := rows[i]
			args = append(args,
				row.id,
				row.chunkID,
				row.vector,
				row.model,
				row.userID,
				row.clientID,
				row.workspace,
			)
		}
		result, err := tx.ExecContext(
			ctx,
			`INSERT INTO embeddings
				(id, chunk_id, embeddings, model, user_id, client_id, workspace_id)
			 VALUES `+strings.Join(placeholders, ", ")+
				conflictClause,
			args...,
		)
		if err != nil {
			return 0, mapWriteError(op, ctx, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("knowledge/store: %s rows: %w", op, err)
		}
		affectedTotal += affected
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError(op, ctx, err)
	}
	return affectedTotal, nil
}

// Delete removes an embedding in the caller's ownership scope. A missing or
// out-of-scope id returns (0, nil), matching EmbeddingModel.delete
// (packages/database/src/models/embedding.ts:46-48).
func (s *EmbeddingStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(2, "user_id", "workspace_id", "")
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, id)
	args = append(args, scopeArgs...)
	result, err := s.db.ExecContext(
		ctx,
		fmt.Sprintf(`DELETE FROM embeddings WHERE id = $1 AND (%s)`, scopeSQL),
		args...,
	)
	if err != nil {
		return 0, mapWriteError("delete embedding", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("knowledge/store: delete embedding affected rows: %w", err)
	}
	return affected, nil
}

// Query returns every embedding in the caller's scope, mirroring
// EmbeddingModel.query (packages/database/src/models/embedding.ts:50-54). The
// baseline leaves order unspecified; this implementation orders by id.
func (s *EmbeddingStore) Query(ctx context.Context) ([]EmbeddingRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(1, "user_id", "workspace_id", "")
	query := fmt.Sprintf(
		`SELECT %s FROM embeddings WHERE (%s) ORDER BY id`,
		embeddingColumns, scopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, scopeArgs...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: query embeddings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanEmbeddingRows(rows, "query embeddings")
}

// FindByID returns the embedding in the caller's ownership scope, or nil when
// it does not exist or is outside scope. Database and context errors are
// wrapped with %w and are never converted into not-found.
func (s *EmbeddingStore) FindByID(
	ctx context.Context,
	id string,
) (*EmbeddingRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(2, "user_id", "workspace_id", "")
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, id)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s FROM embeddings WHERE id = $1 AND (%s) LIMIT 1`,
		embeddingColumns, scopeSQL,
	)
	rec, err := scanEmbedding(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find embedding by id: %w", err)
	}
	return rec, nil
}

// CountUsage mirrors EmbeddingModel.countUsage
// (packages/database/src/models/embedding.ts:62-71).
func (s *EmbeddingStore) CountUsage(ctx context.Context) (int, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	scopeSQL, scopeArgs := s.scope.buildPredicate(1, "user_id", "workspace_id", "")
	query := fmt.Sprintf(`SELECT count(*) FROM embeddings WHERE (%s)`, scopeSQL)
	var count int
	if err := s.db.QueryRowContext(ctx, query, scopeArgs...).Scan(&count); err != nil {
		return 0, fmt.Errorf("knowledge/store: count embedding usage: %w", err)
	}
	return count, nil
}

// FindByChunkID returns the embedding for chunkID when both the embedding and
// its chunk are in the caller's scope. This is a native read extension; the
// baseline reaches the same relation through ChunkModel.semanticSearch joins.
func (s *EmbeddingStore) FindByChunkID(
	ctx context.Context,
	chunkID string,
) (*EmbeddingRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	embeddingScopeSQL, embeddingScopeArgs := s.scope.buildPredicate(
		2, "e.user_id", "e.workspace_id", "",
	)
	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		2+len(embeddingScopeArgs), "c.user_id", "c.workspace_id", "",
	)
	args := make([]any, 0, 1+len(embeddingScopeArgs)+len(chunkScopeArgs))
	args = append(args, chunkID)
	args = append(args, embeddingScopeArgs...)
	args = append(args, chunkScopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM embeddings e
		 INNER JOIN chunks c ON c.id = e.chunk_id
		 WHERE e.chunk_id = $1
			AND (%s)
			AND (%s)
		 LIMIT 1`,
		embeddingColumnsAliased, embeddingScopeSQL, chunkScopeSQL,
	)
	rec, err := scanEmbedding(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find embedding by chunk id: %w", err)
	}
	return rec, nil
}

// FindByFileID returns embeddings whose chunks are linked to fileID, applying
// the caller's scope to embeddings, chunks and file_chunks. This is a native
// read extension; the baseline file embedding route queries chunk text and then
// writes embeddings without reading them back by file.
func (s *EmbeddingStore) FindByFileID(
	ctx context.Context,
	fileID string,
) ([]EmbeddingRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	embeddingScopeSQL, embeddingScopeArgs := s.scope.buildPredicate(
		2, "e.user_id", "e.workspace_id", "",
	)
	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		2+len(embeddingScopeArgs), "c.user_id", "c.workspace_id", "",
	)
	fileScopeSQL, fileScopeArgs := s.scope.buildPredicate(
		2+len(embeddingScopeArgs)+len(chunkScopeArgs),
		"fc.user_id", "fc.workspace_id", "",
	)
	args := make([]any, 0, 1+len(embeddingScopeArgs)+len(chunkScopeArgs)+len(fileScopeArgs))
	args = append(args, fileID)
	args = append(args, embeddingScopeArgs...)
	args = append(args, chunkScopeArgs...)
	args = append(args, fileScopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM embeddings e
		 INNER JOIN chunks c ON c.id = e.chunk_id
		 INNER JOIN file_chunks fc ON fc.chunk_id = c.id
		 WHERE fc.file_id = $1
			AND (%s)
			AND (%s)
			AND (%s)
		 ORDER BY c.index ASC NULLS LAST, e.id ASC`,
		embeddingColumnsAliased, embeddingScopeSQL, chunkScopeSQL, fileScopeSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find embeddings by file id: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanEmbeddingRows(rows, "find embeddings by file id")
}

// DeleteByChunkID deletes the in-scope embedding for chunkID. The chunk must
// also be in scope.
func (s *EmbeddingStore) DeleteByChunkID(
	ctx context.Context,
	chunkID string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	embeddingScopeSQL, embeddingScopeArgs := s.scope.buildPredicate(
		2, "e.user_id", "e.workspace_id", "",
	)
	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		2+len(embeddingScopeArgs), "c.user_id", "c.workspace_id", "",
	)
	args := make([]any, 0, 1+len(embeddingScopeArgs)+len(chunkScopeArgs))
	args = append(args, chunkID)
	args = append(args, embeddingScopeArgs...)
	args = append(args, chunkScopeArgs...)
	query := fmt.Sprintf(
		`DELETE FROM embeddings e
		 WHERE e.chunk_id = $1
			AND (%s)
			AND EXISTS (
				SELECT 1 FROM chunks c WHERE c.id = e.chunk_id AND (%s)
			)`,
		embeddingScopeSQL, chunkScopeSQL,
	)
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("delete embedding by chunk id", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf(
			"knowledge/store: delete embedding by chunk id affected rows: %w", err,
		)
	}
	return affected, nil
}

// DeleteByFileID deletes in-scope embeddings for chunks linked to fileID,
// mirroring the embeddings cleanup in deleteFileChunks
// (packages/database/src/repositories/fileDeletion/index.ts:53-57).
func (s *EmbeddingStore) DeleteByFileID(
	ctx context.Context,
	fileID string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	embeddingScopeSQL, embeddingScopeArgs := s.scope.buildPredicate(
		2, "e.user_id", "e.workspace_id", "",
	)
	chunkScopeSQL, chunkScopeArgs := s.scope.buildPredicate(
		2+len(embeddingScopeArgs), "c.user_id", "c.workspace_id", "",
	)
	fileScopeSQL, fileScopeArgs := s.scope.buildPredicate(
		2+len(embeddingScopeArgs)+len(chunkScopeArgs),
		"fc.user_id", "fc.workspace_id", "",
	)
	args := make([]any, 0, 1+len(embeddingScopeArgs)+len(chunkScopeArgs)+len(fileScopeArgs))
	args = append(args, fileID)
	args = append(args, embeddingScopeArgs...)
	args = append(args, chunkScopeArgs...)
	args = append(args, fileScopeArgs...)
	query := fmt.Sprintf(
		`DELETE FROM embeddings e
		 USING chunks c, file_chunks fc
		 WHERE e.chunk_id = c.id
			AND fc.chunk_id = c.id
			AND fc.file_id = $1
			AND (%s)
			AND (%s)
			AND (%s)`,
		embeddingScopeSQL, chunkScopeSQL, fileScopeSQL,
	)
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("delete embeddings by file id", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf(
			"knowledge/store: delete embeddings by file id affected rows: %w", err,
		)
	}
	return affected, nil
}

func (s *EmbeddingStore) writeEmbedding(
	ctx context.Context,
	exec chunkExecer,
	input EmbeddingInput,
) (string, error) {
	vectorArg, err := encodeEmbeddingVector(input.Embeddings)
	if err != nil {
		return "", err
	}
	id := input.ID
	if id == "" {
		id = uuid.NewString()
	}
	_, err = exec.ExecContext(
		ctx,
		`INSERT INTO embeddings
			(id, chunk_id, embeddings, model, user_id, client_id, workspace_id)
		 VALUES ($1, $2, $3::vector, $4, $5, $6, $7)`,
		id,
		nullableString(input.ChunkID),
		vectorArg,
		nullableString(input.Model),
		s.scope.userID,
		nullableString(input.ClientID),
		s.workspaceValue(),
	)
	if err != nil {
		return "", mapWriteError("create embedding", ctx, err)
	}
	return id, nil
}

func (s *EmbeddingStore) workspaceValue() any {
	if s.scope.kind == scopePersonal {
		return nil
	}
	return s.scope.workspaceID
}

type embeddingScanState struct {
	rec         EmbeddingRecord
	chunkID     sql.NullString
	vectorRaw   sql.NullString
	model       sql.NullString
	userID      sql.NullString
	clientID    sql.NullString
	workspaceID sql.NullString
}

func (s *embeddingScanState) dest() []any {
	return []any{
		&s.rec.ID,
		&s.chunkID,
		&s.vectorRaw,
		&s.model,
		&s.userID,
		&s.clientID,
		&s.workspaceID,
	}
}

func (s *embeddingScanState) finish() (*EmbeddingRecord, error) {
	vector, err := decodeEmbeddingVector(s.vectorRaw)
	if err != nil {
		return nil, err
	}
	s.rec.ChunkID = nullableStringPtr(s.chunkID)
	s.rec.Embeddings = vector
	s.rec.Model = nullableStringPtr(s.model)
	s.rec.UserID = nullableStringPtr(s.userID)
	s.rec.ClientID = nullableStringPtr(s.clientID)
	s.rec.WorkspaceID = nullableStringPtr(s.workspaceID)
	return &s.rec, nil
}

func scanEmbedding(row rowScanner) (*EmbeddingRecord, error) {
	state := &embeddingScanState{}
	if err := row.Scan(state.dest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return state.finish()
}

func scanEmbeddingRows(rows *sql.Rows, label string) ([]EmbeddingRecord, error) {
	result := make([]EmbeddingRecord, 0)
	for rows.Next() {
		state := &embeddingScanState{}
		if err := rows.Scan(state.dest()...); err != nil {
			return nil, fmt.Errorf("knowledge/store: scan %s: %w", label, err)
		}
		rec, err := state.finish()
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: decode %s: %w", label, err)
		}
		result = append(result, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate %s: %w", label, err)
	}
	return result, nil
}

func encodeEmbeddingVector(values []float32) (any, error) {
	if values == nil {
		return nil, nil
	}
	if len(values) != EmbeddingVectorDimensions {
		return nil, &WriteError{
			Op:   "encode embedding vector",
			Kind: WriteErrorInvalidInput,
		}
	}
	builder := strings.Builder{}
	builder.Grow(2 + len(values)*10)
	builder.WriteByte('[')
	for i, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, &WriteError{
				Op:   "encode embedding vector",
				Kind: WriteErrorInvalidInput,
			}
		}
		if i > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(strconv.FormatFloat(float64(value), 'g', -1, 32))
	}
	builder.WriteByte(']')
	return builder.String(), nil
}

func decodeEmbeddingVector(raw sql.NullString) ([]float32, error) {
	if !raw.Valid {
		return nil, nil
	}
	text := strings.TrimSpace(raw.String)
	if len(text) < 2 || text[0] != '[' || text[len(text)-1] != ']' {
		return nil, fmt.Errorf("invalid vector text")
	}
	inner := strings.TrimSpace(text[1 : len(text)-1])
	if inner == "" {
		return nil, fmt.Errorf("invalid empty vector")
	}
	parts := strings.Split(inner, ",")
	if len(parts) != EmbeddingVectorDimensions {
		return nil, fmt.Errorf(
			"unexpected embedding dimension %d, want %d",
			len(parts), EmbeddingVectorDimensions,
		)
	}
	values := make([]float32, len(parts))
	for i, part := range parts {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(part), 32)
		if err != nil {
			return nil, fmt.Errorf("parse vector element %d: %w", i, err)
		}
		values[i] = float32(parsed)
	}
	return values, nil
}
