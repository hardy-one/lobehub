package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	platformpostgres "github.com/hardy-one/lobehub-native/internal/platform/postgres"
)

// ErrNilDB is returned when a TracingRepository is used without a database
// executor (*pgxpool.Pool, pgx.Tx, or another DBTX implementation).
var ErrNilDB = errors.New("model/store: nil database")

var _ tracing.Repository = (*TracingRepository)(nil)

// TracingRepository implements tracing.Repository over PostgreSQL using the
// sqlc-generated queries in llm_generation_tracing.sql.go.
//
// The repository is stateless and safe for concurrent use when the injected
// DBTX is; it accepts *pgxpool.Pool, pgx.Tx, or any matching DBTX.
type TracingRepository struct {
	queries *Queries
}

// NewTracingRepository creates a repository over db. A nil db is accepted at
// construction and reported as ErrNilDB by every operation.
func NewTracingRepository(db DBTX) *TracingRepository {
	return &TracingRepository{queries: New(db)}
}

// InsertTracing inserts one summary row. record.ID is generated when empty; a
// malformed id or invalid UUID/numeric/json input returns an error (never
// swallowed at this layer). metadata defaults to {} when nil, matching the
// baseline model.record.
func (r *TracingRepository) InsertTracing(ctx context.Context, record tracing.Record) (tracing.InsertedTracing, error) {
	if err := r.requireDB(); err != nil {
		return tracing.InsertedTracing{}, err
	}

	id := record.ID
	if id == "" {
		id = uuid.NewString()
	}
	pgID, err := pgUUID(id)
	if err != nil {
		return tracing.InsertedTracing{}, fmt.Errorf("model/store: parse tracing id: %w", err)
	}
	parentID, err := pgUUIDPtr(record.ParentTracingID)
	if err != nil {
		return tracing.InsertedTracing{}, fmt.Errorf("model/store: parse parent tracing id: %w", err)
	}
	costUSD, err := pgNumeric(record.CostUSD)
	if err != nil {
		return tracing.InsertedTracing{}, fmt.Errorf("model/store: parse cost_usd: %w", err)
	}
	metadata, err := encodeJSONObject(record.Metadata, true)
	if err != nil {
		return tracing.InsertedTracing{}, fmt.Errorf("model/store: encode metadata: %w", err)
	}

	row, err := r.queries.InsertTracing(ctx, InsertTracingParams{
		ID:               pgID,
		Scenario:         record.Scenario,
		PromptVersion:    record.PromptVersion,
		PromptHash:       record.PromptHash,
		SchemaName:       record.SchemaName,
		UserID:           record.UserID,
		AgentID:          record.AgentID,
		TopicID:          record.TopicID,
		Trigger:          record.Trigger,
		ParentTracingID:  parentID,
		Provider:         record.Provider,
		Model:            record.Model,
		Success:          record.Success,
		ErrorCode:        record.ErrorCode,
		ErrorDetail:      record.ErrorDetail,
		ValidationFailed: record.ValidationFailed,
		InputHash:        record.InputHash,
		InputHint:        record.InputHint,
		LatencyMs:        record.LatencyMs,
		InputTokens:      record.InputTokens,
		OutputTokens:     record.OutputTokens,
		CostUsd:          costUSD,
		StorageKey:       record.StorageKey,
		TraceID:          record.TraceID,
		SpanID:           record.SpanID,
		Metadata:         metadata,
		WorkspaceID:      platformpostgres.NormalizeWorkspaceID(record.WorkspaceID),
	})
	if err != nil {
		return tracing.InsertedTracing{}, fmt.Errorf("model/store: insert tracing: %w", err)
	}

	return tracing.InsertedTracing{
		ID:        uuidString(row.ID),
		CreatedAt: row.CreatedAt.Time,
	}, nil
}

// UpdateTracingStorage patches storage_key and metadata for one row. It
// returns the number of affected rows; metadata defaults to {} when nil.
func (r *TracingRepository) UpdateTracingStorage(
	ctx context.Context,
	id string,
	params tracing.StorageUpdate,
) (int64, error) {
	if err := r.requireDB(); err != nil {
		return 0, err
	}
	pgID, err := pgUUID(id)
	if err != nil {
		return 0, fmt.Errorf("model/store: parse tracing id: %w", err)
	}
	metadata, err := encodeJSONObject(params.Metadata, true)
	if err != nil {
		return 0, fmt.Errorf("model/store: encode metadata: %w", err)
	}

	rows, err := r.queries.UpdateTracingStorage(ctx, UpdateTracingStorageParams{
		StorageKey: params.StorageKey,
		Metadata:   metadata,
		ID:         pgID,
	})
	if err != nil {
		return 0, fmt.Errorf("model/store: update tracing storage: %w", err)
	}
	return rows, nil
}

// UpdateTracingFeedback patches feedback columns using the baseline
// buildWorkspaceWhere scope:
//   - personal (workspace empty): user_id = caller AND workspace_id IS NULL
//   - team: workspace_id = caller's workspace (the table has no visibility
//     column, so team rows are workspace-scoped rather than per-user)
//
// A nil params.Data leaves feedback_data untouched (COALESCE), matching
// Drizzle ignoring undefined update fields. It reports whether a row matched.
func (r *TracingRepository) UpdateTracingFeedback(
	ctx context.Context,
	scope tracing.Scope,
	id string,
	params tracing.FeedbackUpdate,
) (bool, error) {
	if err := r.requireDB(); err != nil {
		return false, err
	}
	pgID, err := pgUUID(id)
	if err != nil {
		return false, fmt.Errorf("model/store: parse tracing id: %w", err)
	}
	score, err := pgNumeric(params.Score)
	if err != nil {
		return false, fmt.Errorf("model/store: parse feedback_score: %w", err)
	}
	data, err := encodeJSONObject(params.Data, false)
	if err != nil {
		return false, fmt.Errorf("model/store: encode feedback_data: %w", err)
	}
	updatedAt := params.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now()
	}
	signal := string(params.Signal)
	source := params.Source

	rows, err := r.queries.UpdateTracingFeedback(ctx, UpdateTracingFeedbackParams{
		FeedbackData:      data,
		FeedbackScore:     score,
		FeedbackSignal:    &signal,
		FeedbackSource:    &source,
		FeedbackUpdatedAt: pgtype.Timestamptz{Time: updatedAt, Valid: true},
		ID:                pgID,
		WorkspaceID:       normalizeScopeWorkspace(scope.WorkspaceID),
		UserID:            scope.UserID,
	})
	if err != nil {
		return false, fmt.Errorf("model/store: update tracing feedback: %w", err)
	}
	return rows > 0, nil
}

// FindTracingByID returns the row matching id within scope, or nil when no row
// is visible to the caller (pgx.ErrNoRows maps to a nil result, matching the
// baseline model.findById).
func (r *TracingRepository) FindTracingByID(
	ctx context.Context,
	scope tracing.Scope,
	id string,
) (*tracing.Record, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	pgID, err := pgUUID(id)
	if err != nil {
		return nil, fmt.Errorf("model/store: parse tracing id: %w", err)
	}

	row, err := r.queries.FindTracingByID(ctx, FindTracingByIDParams{
		ID:          pgID,
		WorkspaceID: normalizeScopeWorkspace(scope.WorkspaceID),
		UserID:      scope.UserID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("model/store: find tracing by id: %w", err)
	}

	record, err := recordFromRow(row)
	if err != nil {
		return nil, err
	}
	return &record, nil
}

// ListRecentTracing returns caller-scoped rows ordered by created_at DESC.
// A non-positive limit defaults to tracing.DefaultListLimit.
func (r *TracingRepository) ListRecentTracing(
	ctx context.Context,
	scope tracing.Scope,
	limit int,
) ([]tracing.Record, error) {
	if err := r.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = tracing.DefaultListLimit
	}
	if limit > math.MaxInt32 {
		limit = math.MaxInt32
	}

	rows, err := r.queries.ListRecentTracing(ctx, ListRecentTracingParams{
		WorkspaceID: normalizeScopeWorkspace(scope.WorkspaceID),
		UserID:      scope.UserID,
		LimitCount:  int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("model/store: list recent tracing: %w", err)
	}

	records := make([]tracing.Record, 0, len(rows))
	for _, row := range rows {
		record, mapErr := recordFromRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		records = append(records, record)
	}
	return records, nil
}

func (r *TracingRepository) requireDB() error {
	if r == nil || r.queries == nil || r.queries.db == nil {
		return ErrNilDB
	}
	return nil
}

func recordFromRow(row LlmGenerationTracing) (tracing.Record, error) {
	costUSD, err := numericString(row.CostUsd)
	if err != nil {
		return tracing.Record{}, fmt.Errorf("model/store: decode cost_usd: %w", err)
	}
	feedbackScore, err := numericString(row.FeedbackScore)
	if err != nil {
		return tracing.Record{}, fmt.Errorf("model/store: decode feedback_score: %w", err)
	}
	feedbackData, err := decodeJSONObject(row.FeedbackData)
	if err != nil {
		return tracing.Record{}, fmt.Errorf("model/store: decode feedback_data: %w", err)
	}
	metadata, err := decodeJSONObject(row.Metadata)
	if err != nil {
		return tracing.Record{}, fmt.Errorf("model/store: decode metadata: %w", err)
	}

	var feedbackUpdatedAt *time.Time
	if row.FeedbackUpdatedAt.Valid {
		value := row.FeedbackUpdatedAt.Time
		feedbackUpdatedAt = &value
	}

	return tracing.Record{
		ID:                uuidString(row.ID),
		Scenario:          row.Scenario,
		PromptVersion:     row.PromptVersion,
		PromptHash:        row.PromptHash,
		SchemaName:        row.SchemaName,
		UserID:            row.UserID,
		AgentID:           row.AgentID,
		TopicID:           row.TopicID,
		Trigger:           row.Trigger,
		ParentTracingID:   uuidPtrString(row.ParentTracingID),
		Provider:          row.Provider,
		Model:             row.Model,
		Success:           row.Success,
		ErrorCode:         row.ErrorCode,
		ErrorDetail:       row.ErrorDetail,
		ValidationFailed:  row.ValidationFailed,
		InputHash:         row.InputHash,
		InputHint:         row.InputHint,
		LatencyMs:         row.LatencyMs,
		InputTokens:       row.InputTokens,
		OutputTokens:      row.OutputTokens,
		CostUSD:           costUSD,
		StorageKey:        row.StorageKey,
		FeedbackSignal:    row.FeedbackSignal,
		FeedbackScore:     feedbackScore,
		FeedbackSource:    row.FeedbackSource,
		FeedbackData:      feedbackData,
		FeedbackUpdatedAt: feedbackUpdatedAt,
		TraceID:           row.TraceID,
		SpanID:            row.SpanID,
		Metadata:          metadata,
		CreatedAt:         row.CreatedAt.Time,
		WorkspaceID:       row.WorkspaceID,
	}, nil
}

func pgUUID(raw string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("invalid uuid %q: %w", raw, err)
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

func pgUUIDPtr(raw *string) (pgtype.UUID, error) {
	if raw == nil {
		return pgtype.UUID{}, nil
	}
	return pgUUID(*raw)
}

func uuidString(value pgtype.UUID) string {
	if !value.Valid {
		return ""
	}
	return uuid.UUID(value.Bytes).String()
}

func uuidPtrString(value pgtype.UUID) *string {
	if !value.Valid {
		return nil
	}
	text := uuid.UUID(value.Bytes).String()
	return &text
}

func pgNumeric(raw *string) (pgtype.Numeric, error) {
	if raw == nil {
		return pgtype.Numeric{}, nil
	}
	var numeric pgtype.Numeric
	if err := numeric.Scan(*raw); err != nil {
		return pgtype.Numeric{}, fmt.Errorf("invalid numeric %q: %w", *raw, err)
	}
	return numeric, nil
}

func numericString(value pgtype.Numeric) (*string, error) {
	if !value.Valid {
		return nil, nil
	}
	encoded, err := value.Value()
	if err != nil {
		return nil, err
	}
	text, ok := encoded.(string)
	if !ok {
		return nil, fmt.Errorf("unexpected numeric value type %T", encoded)
	}
	return &text, nil
}

func encodeJSONObject(value map[string]any, nullAsEmpty bool) ([]byte, error) {
	if value == nil {
		if nullAsEmpty {
			return []byte("{}"), nil
		}
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func decodeJSONObject(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

func normalizeScopeWorkspace(workspaceID string) *string {
	return platformpostgres.NormalizeWorkspaceID(&workspaceID)
}
