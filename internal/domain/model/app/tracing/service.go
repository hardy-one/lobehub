package tracing

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ServiceOption customizes a TracingService.
type ServiceOption func(*TracingService)

// WithClock overrides the clock used for payload created_at and
// feedback_updated_at.
func WithClock(now func() time.Time) ServiceOption {
	return func(s *TracingService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithUUIDGenerator overrides the tracing id generator.
func WithUUIDGenerator(generate func() string) ServiceOption {
	return func(s *TracingService) {
		if generate != nil {
			s.generateUUID = generate
		}
	}
}

// WithLogger overrides the service logger.
func WithLogger(logger *slog.Logger) ServiceOption {
	return func(s *TracingService) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// TracingService records generation summaries and feedback against the
// repository and optional payload store. It mirrors
// apps/server/src/services/llmGenerationTracing/index.ts.
type TracingService struct {
	repository   Repository
	store        TracingStore
	logger       *slog.Logger
	now          func() time.Time
	generateUUID func() string
}

// NewService creates a tracing service. A nil store disables tracing, matching
// the baseline isEnabled() contract; a nil logger defaults to slog.Default().
func NewService(
	repository Repository,
	store TracingStore,
	logger *slog.Logger,
	options ...ServiceOption,
) (*TracingService, error) {
	if repository == nil {
		return nil, fmt.Errorf("%w: repository is required", ErrInvalidInput)
	}
	service := &TracingService{
		repository:   repository,
		store:        store,
		logger:       logger,
		now:          time.Now,
		generateUUID: uuid.NewString,
	}
	if service.logger == nil {
		service.logger = slog.Default()
	}
	for _, option := range options {
		if option != nil {
			option(service)
		}
	}
	return service, nil
}

// IsEnabled reports whether a payload store is configured.
func (s *TracingService) IsEnabled() bool {
	return s != nil && s.store != nil
}

// Record persists one generation summary row and, when a store is configured,
// writes the full TracingPayload and patches storage_key/metadata back onto the
// row.
//
// Flow parity with the baseline service:
//   - no configured store: tracing is disabled and Record returns (nil, nil)
//     without allocating an id or touching the database
//   - caller tracingId wins; otherwise an id is allocated before insert
//   - input_hash is computed only for truthy payload.input
//   - input_hint is resolved from the override or the first user message
//   - insert failures are logged and swallowed (Recorded=false), except that a
//     canceled context is still returned to the caller
//   - store failures keep the DB row and merge metadata.store_error without
//     mutating the caller's metadata map
//   - storage_key is patched to the store key (nil for local/non-addressable
//     stores); update failures are logged and ignored
func (s *TracingService) Record(ctx context.Context, params RecordParams) (*RecordResult, error) {
	if s == nil {
		return nil, fmt.Errorf("%w: service is nil", ErrInvalidInput)
	}
	if s.store == nil {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	id := ""
	if params.TracingID != nil {
		id = *params.TracingID
	} else {
		id = s.generateUUID()
	}

	var (
		input        any
		output       any
		schema       any
		systemPrompt *string
		rawOutput    *string
	)
	if params.Payload != nil {
		input = params.Payload.Input
		output = params.Payload.Output
		schema = params.Payload.Schema
		systemPrompt = params.Payload.SystemPrompt
		rawOutput = params.Payload.RawOutput
	}

	var inputHash *string
	if isTruthy(input) {
		computed, err := ComputeInputHash(input)
		if err != nil {
			return nil, fmt.Errorf("tracing: compute input hash: %w", err)
		}
		inputHash = &computed
	}
	inputHint := ResolveInputHint(params.InputHint, input)
	validationFailed := params.ValidationFailed != nil && *params.ValidationFailed

	record := Record{
		ID:               id,
		Scenario:         params.Scenario,
		PromptVersion:    params.PromptVersion,
		PromptHash:       params.PromptHash,
		SchemaName:       params.SchemaName,
		UserID:           params.UserID,
		AgentID:          params.AgentID,
		TopicID:          params.TopicID,
		Trigger:          params.Trigger,
		ParentTracingID:  params.ParentTracingID,
		Provider:         params.Provider,
		Model:            params.Model,
		Success:          params.Success,
		ErrorCode:        params.ErrorCode,
		ErrorDetail:      params.ErrorDetail,
		ValidationFailed: validationFailed,
		InputHash:        inputHash,
		InputHint:        inputHint,
		LatencyMs:        params.LatencyMs,
		InputTokens:      params.InputTokens,
		OutputTokens:     params.OutputTokens,
		CostUSD:          params.CostUSD,
		TraceID:          params.TraceID,
		SpanID:           params.SpanID,
		Metadata:         cloneMap(params.Metadata),
		WorkspaceID:      normalizeWorkspaceID(params.WorkspaceID),
	}

	inserted, err := s.repository.InsertTracing(ctx, record)
	if err != nil {
		s.logger.Error("tracing: insert failed", "tracing_id", id, "error", err)
		result := &RecordResult{TracingID: id, Recorded: false}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return result, ctxErr
		}
		return result, nil
	}
	if inserted.ID != "" {
		id = inserted.ID
	}

	createdAt := s.now()
	payload := TracingPayload{
		CreatedAt:        createdAt.UnixMilli(),
		Input:            input,
		ModelMetadata:    &ModelMetadata{Model: params.Model, Provider: params.Provider},
		Output:           output,
		PromptHash:       params.PromptHash,
		PromptVersion:    params.PromptVersion,
		Scenario:         params.Scenario,
		Schema:           schema,
		SystemPrompt:     systemPrompt,
		TracingID:        id,
		ValidationFailed: params.ValidationFailed,
		Version:          PayloadVersion,
	}
	if !params.Success {
		payload.Error = &ErrorPayload{Code: params.ErrorCode, Message: params.ErrorDetail}
	}
	if validationFailed {
		payload.RawOutput = rawOutput
	}

	var (
		storageKey *string
		storeError *string
	)
	key, saveErr := s.store.Save(ctx, payload)
	if saveErr != nil {
		message := saveErr.Error()
		storeError = &message
		s.logger.Warn("tracing: payload store failed; keeping row",
			"tracing_id", id, "error", saveErr)
	} else {
		storageKey = key
	}

	metadata := cloneMap(params.Metadata)
	if storeError != nil {
		if metadata == nil {
			metadata = make(map[string]any)
		}
		metadata["store_error"] = *storeError
	}
	if metadata == nil {
		metadata = make(map[string]any)
	}

	if _, updateErr := s.repository.UpdateTracingStorage(ctx, id, StorageUpdate{
		StorageKey: storageKey,
		Metadata:   metadata,
	}); updateErr != nil {
		s.logger.Warn("tracing: storage reference update failed",
			"tracing_id", id, "error", updateErr)
	}

	result := &RecordResult{
		TracingID:  id,
		Recorded:   true,
		StoreKey:   storageKey,
		StoreError: storeError,
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, ctxErr
	}
	return result, nil
}

// RecordFeedback patches caller feedback onto a tracing row. Signal, source,
// score range, and tracingId UUID format are validated at this boundary (the
// baseline tRPC router validated them with zod). A missing or out-of-scope row
// returns a typed ErrNotFound; repository failures return a typed ErrDBFailure
// without exposing internal details in Error().
func (s *TracingService) RecordFeedback(
	ctx context.Context,
	userID string,
	workspaceID string,
	tracingID string,
	params FeedbackParams,
) error {
	if s == nil {
		return fmt.Errorf("%w: service is nil", ErrInvalidInput)
	}
	if err := validateFeedbackParams(params); err != nil {
		return err
	}
	parsedID, err := uuid.Parse(tracingID)
	if err != nil {
		return invalidInput("tracingId must be a valid UUID")
	}
	normalizedID := parsedID.String()

	updated, err := s.repository.UpdateTracingFeedback(ctx, newScope(userID, workspaceID), normalizedID, FeedbackUpdate{
		Data:      cloneMap(params.Data),
		Score:     params.Score,
		Signal:    params.Signal,
		Source:    params.Source,
		UpdatedAt: s.now(),
	})
	if err != nil {
		s.logger.Warn("tracing: feedback update failed", "tracing_id", normalizedID, "error", err)
		return dbFailure("update feedback", err)
	}
	if !updated {
		s.logger.Warn("tracing: feedback matched no row", "tracing_id", normalizedID)
		return notFound()
	}
	return nil
}

// FindByID returns one tracing row visible to the caller scope, or nil when no
// row matches. A malformed tracingId is rejected as ErrInvalidInput.
func (s *TracingService) FindByID(
	ctx context.Context,
	userID string,
	workspaceID string,
	tracingID string,
) (*Record, error) {
	if s == nil {
		return nil, fmt.Errorf("%w: service is nil", ErrInvalidInput)
	}
	parsedID, err := uuid.Parse(tracingID)
	if err != nil {
		return nil, invalidInput("tracingId must be a valid UUID")
	}
	record, err := s.repository.FindTracingByID(ctx, newScope(userID, workspaceID), parsedID.String())
	if err != nil {
		return nil, dbFailure("find tracing by id", err)
	}
	return record, nil
}

// ListRecent returns caller-scoped tracing rows newest-first. A non-positive
// limit uses DefaultListLimit (50), matching listRecent(limit = 50).
func (s *TracingService) ListRecent(
	ctx context.Context,
	userID string,
	workspaceID string,
	limit int,
) ([]Record, error) {
	if s == nil {
		return nil, fmt.Errorf("%w: service is nil", ErrInvalidInput)
	}
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > math.MaxInt32 {
		limit = math.MaxInt32
	}
	records, err := s.repository.ListRecentTracing(ctx, newScope(userID, workspaceID), limit)
	if err != nil {
		return nil, dbFailure("list recent tracing", err)
	}
	if records == nil {
		records = make([]Record, 0)
	}
	return records, nil
}

func validateFeedbackParams(params FeedbackParams) error {
	if !params.Signal.IsValid() {
		return invalidInput("signal must be one of positive, negative, neutral")
	}
	if params.Source == "" {
		return invalidInput("source must not be empty")
	}
	if params.Score == nil {
		return nil
	}
	score, err := strconv.ParseFloat(*params.Score, 64)
	if err != nil || math.IsNaN(score) || math.IsInf(score, 0) || score < -1 || score > 1 {
		return invalidInput("score must be a decimal number between -1 and 1")
	}
	return nil
}

func newScope(userID, workspaceID string) Scope {
	scope := Scope{UserID: userID}
	if normalized := normalizeWorkspaceID(&workspaceID); normalized != nil {
		scope.WorkspaceID = *normalized
	}
	return scope
}

func normalizeWorkspaceID(workspaceID *string) *string {
	if workspaceID == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*workspaceID)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func cloneMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	cloned := make(map[string]any, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}
