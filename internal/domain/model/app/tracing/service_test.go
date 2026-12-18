package tracing_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

type storageCall struct {
	id     string
	params tracing.StorageUpdate
}

type feedbackCall struct {
	scope  tracing.Scope
	id     string
	params tracing.FeedbackUpdate
}

type listCall struct {
	scope tracing.Scope
	limit int
}

type findCall struct {
	scope tracing.Scope
	id    string
}

type recordingRepository struct {
	insertCalls    []tracing.Record
	insertResult   tracing.InsertedTracing
	insertErr      error
	onInsert       func(ctx context.Context, record tracing.Record) error
	storageCalls   []storageCall
	storageErr     error
	feedbackCalls  []feedbackCall
	feedbackResult bool
	feedbackErr    error
	findCalls      []findCall
	findResult     *tracing.Record
	findErr        error
	listCalls      []listCall
	listResult     []tracing.Record
	listErr        error
}

func (r *recordingRepository) InsertTracing(ctx context.Context, record tracing.Record) (tracing.InsertedTracing, error) {
	r.insertCalls = append(r.insertCalls, record)
	if r.onInsert != nil {
		if err := r.onInsert(ctx, record); err != nil {
			return tracing.InsertedTracing{}, err
		}
	}
	if r.insertErr != nil {
		return tracing.InsertedTracing{}, r.insertErr
	}
	inserted := r.insertResult
	if inserted.ID == "" {
		inserted.ID = record.ID
	}
	return inserted, nil
}

func (r *recordingRepository) UpdateTracingStorage(
	_ context.Context,
	id string,
	params tracing.StorageUpdate,
) (int64, error) {
	r.storageCalls = append(r.storageCalls, storageCall{id: id, params: params})
	if r.storageErr != nil {
		return 0, r.storageErr
	}
	return 1, nil
}

func (r *recordingRepository) UpdateTracingFeedback(
	_ context.Context,
	scope tracing.Scope,
	id string,
	params tracing.FeedbackUpdate,
) (bool, error) {
	r.feedbackCalls = append(r.feedbackCalls, feedbackCall{scope: scope, id: id, params: params})
	return r.feedbackResult, r.feedbackErr
}

func (r *recordingRepository) FindTracingByID(
	_ context.Context,
	scope tracing.Scope,
	id string,
) (*tracing.Record, error) {
	r.findCalls = append(r.findCalls, findCall{scope: scope, id: id})
	return r.findResult, r.findErr
}

func (r *recordingRepository) ListRecentTracing(
	_ context.Context,
	scope tracing.Scope,
	limit int,
) ([]tracing.Record, error) {
	r.listCalls = append(r.listCalls, listCall{scope: scope, limit: limit})
	return r.listResult, r.listErr
}

type recordingStore struct {
	calls []tracing.TracingPayload
	key   *string
	err   error
}

func (s *recordingStore) Save(_ context.Context, payload tracing.TracingPayload) (*string, error) {
	s.calls = append(s.calls, payload)
	if s.err != nil {
		return nil, s.err
	}
	return s.key, nil
}

func TestNewServiceRequiresRepository(t *testing.T) {
	t.Parallel()

	service, err := tracing.NewService(nil, nil, nil)
	if service != nil || !tracing.IsInvalidInput(err) {
		t.Fatalf("NewService(nil) = (%v, %v), want typed invalid input", service, err)
	}
}

func TestServiceRecordSuccess(t *testing.T) {
	t.Parallel()

	fixedID := "11111111-1111-4111-8111-111111111111"
	fixedTime := time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC)
	key := "s3://bucket/trace.json"
	store := &recordingStore{key: &key}
	repo := &recordingRepository{}
	logger, _ := discardLogger()
	service, err := tracing.NewService(
		repo,
		store,
		logger,
		tracing.WithClock(func() time.Time { return fixedTime }),
		tracing.WithUUIDGenerator(func() string { return fixedID }),
	)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if !service.IsEnabled() {
		t.Fatal("IsEnabled = false with a configured store")
	}

	input := []any{map[string]any{"role": "user", "content": "hello world"}}
	output := map[string]any{"topic": "greeting"}
	schema := map[string]any{"type": "object"}
	metadata := map[string]any{"caller": "home_brief_handler"}
	workspaceID := " ws-1 "
	params := tracing.RecordParams{
		AgentID:         strPtr("agent-1"),
		CostUSD:         strPtr("0.00123456"),
		InputTokens:     int32Ptr(120),
		LatencyMs:       int32Ptr(420),
		Metadata:        metadata,
		Model:           strPtr("gpt-4o"),
		OutputTokens:    int32Ptr(40),
		ParentTracingID: strPtr("22222222-2222-4222-8222-222222222222"),
		Payload: &tracing.GenerationCallPayload{
			Input:        input,
			Output:       output,
			Schema:       schema,
			SystemPrompt: strPtr("be helpful"),
		},
		PromptHash:       "aaaaaa",
		PromptVersion:    "v1.0",
		Provider:         strPtr("openai"),
		Scenario:         "home_brief",
		SchemaName:       strPtr("HomeBriefOutputSchema"),
		SpanID:           strPtr("span-1"),
		Success:          true,
		TopicID:          strPtr("topic-1"),
		TraceID:          strPtr("trace-1"),
		Trigger:          strPtr("home_brief"),
		UserID:           "user-1",
		ValidationFailed: boolPtr(false),
		WorkspaceID:      &workspaceID,
	}

	result, err := service.Record(context.Background(), params)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if result == nil || !result.Recorded || result.TracingID != fixedID {
		t.Fatalf("Record result = %+v, want recorded fixed id", result)
	}
	if result.StoreKey == nil || *result.StoreKey != key || result.StoreError != nil {
		t.Fatalf("Record store result = %+v, want key %q", result, key)
	}

	if len(store.calls) != 1 {
		t.Fatalf("store calls = %d, want 1", len(store.calls))
	}
	payload := store.calls[0]
	if payload.CreatedAt != fixedTime.UnixMilli() {
		t.Fatalf("payload created_at = %d, want %d", payload.CreatedAt, fixedTime.UnixMilli())
	}
	if payload.TracingID != fixedID || payload.Version != tracing.PayloadVersion {
		t.Fatalf("payload identity = %s/%s, want %s/1.0", payload.TracingID, payload.Version, fixedID)
	}
	if payload.Error != nil {
		t.Fatalf("success payload error = %+v, want nil", payload.Error)
	}
	if !reflect.DeepEqual(payload.Input, input) || !reflect.DeepEqual(payload.Output, output) ||
		!reflect.DeepEqual(payload.Schema, schema) {
		t.Fatalf("payload detail mismatch: %+v", payload)
	}
	if payload.SystemPrompt == nil || *payload.SystemPrompt != "be helpful" {
		t.Fatalf("payload system_prompt = %v", payload.SystemPrompt)
	}
	if payload.RawOutput != nil {
		t.Fatalf("payload raw_output = %v, want nil for success", payload.RawOutput)
	}
	if payload.ValidationFailed == nil || *payload.ValidationFailed {
		t.Fatalf("payload validation_failed = %v, want false", payload.ValidationFailed)
	}
	if payload.ModelMetadata == nil || payload.ModelMetadata.Model == nil ||
		*payload.ModelMetadata.Model != "gpt-4o" || payload.ModelMetadata.Provider == nil ||
		*payload.ModelMetadata.Provider != "openai" {
		t.Fatalf("payload model_metadata = %+v", payload.ModelMetadata)
	}
	if payload.PromptHash != "aaaaaa" || payload.PromptVersion != "v1.0" ||
		payload.Scenario != "home_brief" {
		t.Fatalf("payload prompt fields mismatch: %+v", payload)
	}

	if len(repo.insertCalls) != 1 {
		t.Fatalf("insert calls = %d, want 1", len(repo.insertCalls))
	}
	row := repo.insertCalls[0]
	expectedInputHash, err := tracing.ComputeInputHash(input)
	if err != nil {
		t.Fatalf("ComputeInputHash: %v", err)
	}
	if row.ID != fixedID || row.InputHash == nil || *row.InputHash != expectedInputHash {
		t.Fatalf("inserted row hash = %v, want %s", row.InputHash, expectedInputHash)
	}
	if row.InputHint == nil || *row.InputHint != "hello world" {
		t.Fatalf("inserted row input_hint = %v, want hello world", row.InputHint)
	}
	if row.WorkspaceID == nil || *row.WorkspaceID != "ws-1" {
		t.Fatalf("inserted row workspace_id = %v, want ws-1", row.WorkspaceID)
	}
	if row.ValidationFailed || row.Metadata["caller"] != "home_brief_handler" {
		t.Fatalf("inserted row = %+v", row)
	}

	if len(repo.storageCalls) != 1 {
		t.Fatalf("storage update calls = %d, want 1", len(repo.storageCalls))
	}
	update := repo.storageCalls[0]
	if update.id != fixedID || update.params.StorageKey == nil || *update.params.StorageKey != key {
		t.Fatalf("storage update = %+v, want key %q", update, key)
	}
	if !reflect.DeepEqual(update.params.Metadata, metadata) {
		t.Fatalf("storage update metadata = %#v, want %#v", update.params.Metadata, metadata)
	}
}

func TestServiceRecordFailurePayloadAndCallerID(t *testing.T) {
	t.Parallel()

	preallocated := "33333333-3333-4333-8333-333333333333"
	repo := &recordingRepository{}
	store := &recordingStore{}
	service, err := tracing.NewService(repo, store, nil, tracing.WithUUIDGenerator(func() string {
		t.Fatal("UUID generator called despite caller-supplied tracingId")
		return ""
	}))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	result, err := service.Record(context.Background(), tracing.RecordParams{
		ErrorCode:        strPtr("validation_failed"),
		ErrorDetail:      strPtr("missing summary"),
		Payload:          &tracing.GenerationCallPayload{RawOutput: strPtr("raw text")},
		PromptHash:       "bbbbbb",
		PromptVersion:    "v1.0",
		Scenario:         "topic_title",
		Success:          false,
		TracingID:        &preallocated,
		UserID:           "user-1",
		ValidationFailed: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if result == nil || !result.Recorded || result.TracingID != preallocated {
		t.Fatalf("Record result = %+v", result)
	}
	if len(repo.insertCalls) != 1 || repo.insertCalls[0].ID != preallocated {
		t.Fatalf("insert record id not caller-supplied: %+v", repo.insertCalls)
	}
	if repo.insertCalls[0].ValidationFailed != true {
		t.Fatal("inserted row validation_failed = false, want true")
	}

	payload := store.calls[0]
	if payload.Error == nil || payload.Error.Code == nil || *payload.Error.Code != "validation_failed" ||
		payload.Error.Message == nil || *payload.Error.Message != "missing summary" ||
		payload.Error.Stack != nil {
		t.Fatalf("payload error = %+v", payload.Error)
	}
	if payload.RawOutput == nil || *payload.RawOutput != "raw text" {
		t.Fatalf("payload raw_output = %v", payload.RawOutput)
	}
	if payload.ValidationFailed == nil || !*payload.ValidationFailed {
		t.Fatalf("payload validation_failed = %v", payload.ValidationFailed)
	}
	if payload.ModelMetadata == nil {
		t.Fatal("payload model_metadata = nil, want empty object")
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if _, ok := decoded["input"]; ok {
		t.Fatalf("payload unexpectedly included input: %s", encoded)
	}
	metadata, ok := decoded["model_metadata"].(map[string]any)
	if !ok || len(metadata) != 0 {
		t.Fatalf("payload model_metadata = %#v, want {}", decoded["model_metadata"])
	}
	if _, ok := decoded["system_prompt"]; ok {
		t.Fatalf("payload unexpectedly included system_prompt: %s", encoded)
	}
}

func TestServiceRecordValidationPayloadRules(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name                    string
		success                 bool
		errorCode               *string
		errorDetail             *string
		validationFailed        *bool
		rawOutput               *string
		systemPrompt            *string
		wantPayloadError        bool
		wantPayloadValidation   *bool
		wantPayloadRawOutput    *string
		wantPayloadSystemPrompt *string
		wantRowValidation       bool
	}{
		{
			name:             "success omits error even when error fields are set",
			success:          true,
			errorCode:        strPtr("ignored"),
			errorDetail:      strPtr("ignored detail"),
			wantPayloadError: false,
		},
		{
			name:             "failure without code emits empty error object",
			success:          false,
			wantPayloadError: true,
		},
		{
			name:                    "omitted validation_failed is omitted from payload and false in DB",
			success:                 true,
			rawOutput:               strPtr("raw"),
			wantPayloadValidation:   nil,
			wantPayloadRawOutput:    nil,
			wantPayloadSystemPrompt: nil,
			wantRowValidation:       false,
		},
		{
			name:                    "explicit false validation_failed is kept in payload",
			success:                 true,
			validationFailed:        boolPtr(false),
			rawOutput:               strPtr("raw"),
			wantPayloadValidation:   boolPtr(false),
			wantPayloadRawOutput:    nil,
			wantPayloadSystemPrompt: nil,
			wantRowValidation:       false,
		},
		{
			name:                    "true validation_failed emits raw_output when present",
			success:                 false,
			validationFailed:        boolPtr(true),
			rawOutput:               strPtr("raw"),
			wantPayloadError:        true,
			wantPayloadValidation:   boolPtr(true),
			wantPayloadRawOutput:    strPtr("raw"),
			wantPayloadSystemPrompt: nil,
			wantRowValidation:       true,
		},
		{
			name:                    "empty system_prompt pointer is preserved",
			success:                 true,
			systemPrompt:            strPtr(""),
			wantPayloadValidation:   nil,
			wantPayloadRawOutput:    nil,
			wantPayloadSystemPrompt: strPtr(""),
			wantRowValidation:       false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo := &recordingRepository{}
			store := &recordingStore{}
			service, err := tracing.NewService(repo, store, nil)
			if err != nil {
				t.Fatalf("NewService: %v", err)
			}
			payload := &tracing.GenerationCallPayload{
				RawOutput:    tc.rawOutput,
				SystemPrompt: tc.systemPrompt,
			}
			if _, err := service.Record(context.Background(), tracing.RecordParams{
				ErrorCode:        tc.errorCode,
				ErrorDetail:      tc.errorDetail,
				Payload:          payload,
				PromptHash:       "cccccc",
				PromptVersion:    "v1.0",
				Scenario:         "home_brief",
				Success:          tc.success,
				UserID:           "user-1",
				ValidationFailed: tc.validationFailed,
			}); err != nil {
				t.Fatalf("Record: %v", err)
			}

			captured := store.calls[0]
			if (captured.Error != nil) != tc.wantPayloadError {
				t.Fatalf("payload error presence = %v, want %v", captured.Error != nil, tc.wantPayloadError)
			}
			if !sameBoolPtr(captured.ValidationFailed, tc.wantPayloadValidation) {
				t.Fatalf("payload validation_failed = %v, want %v", derefBool(captured.ValidationFailed), derefBool(tc.wantPayloadValidation))
			}
			if !sameStringPtr(captured.RawOutput, tc.wantPayloadRawOutput) {
				t.Fatalf("payload raw_output = %v, want %v", derefString(captured.RawOutput), derefString(tc.wantPayloadRawOutput))
			}
			if !sameStringPtr(captured.SystemPrompt, tc.wantPayloadSystemPrompt) {
				t.Fatalf("payload system_prompt = %v, want %v", derefString(captured.SystemPrompt), derefString(tc.wantPayloadSystemPrompt))
			}
			if repo.insertCalls[0].ValidationFailed != tc.wantRowValidation {
				t.Fatalf("row validation_failed = %v, want %v", repo.insertCalls[0].ValidationFailed, tc.wantRowValidation)
			}
		})
	}
}

func TestServiceRecordInputHashTruthiness(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		input   any
		hasHash bool
	}{
		{name: "nil", input: nil, hasHash: false},
		{name: "empty string", input: "", hasHash: false},
		{name: "non-empty string", input: "hello", hasHash: true},
		{name: "false", input: false, hasHash: false},
		{name: "true", input: true, hasHash: true},
		{name: "zero int", input: 0, hasHash: false},
		{name: "one int", input: 1, hasHash: true},
		{name: "zero float", input: float64(0), hasHash: false},
		{name: "non-zero float", input: 1.5, hasHash: true},
		{name: "empty slice is truthy", input: []any{}, hasHash: true},
		{name: "empty map is truthy", input: map[string]any{}, hasHash: true},
		{name: "raw null", input: json.RawMessage("null"), hasHash: false},
		{name: "raw empty object", input: json.RawMessage("{}"), hasHash: true},
		{name: "raw empty array", input: json.RawMessage("[]"), hasHash: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo := &recordingRepository{}
			store := &recordingStore{}
			service, err := tracing.NewService(repo, store, nil)
			if err != nil {
				t.Fatalf("NewService: %v", err)
			}
			if _, err := service.Record(context.Background(), tracing.RecordParams{
				Payload:       &tracing.GenerationCallPayload{Input: tc.input},
				PromptHash:    "dddddd",
				PromptVersion: "v1.0",
				Scenario:      "home_brief",
				Success:       true,
				UserID:        "user-1",
			}); err != nil {
				t.Fatalf("Record: %v", err)
			}

			got := repo.insertCalls[0].InputHash
			if !tc.hasHash {
				if got != nil {
					t.Fatalf("input_hash = %q, want nil", *got)
				}
				return
			}
			expected, err := tracing.ComputeInputHash(tc.input)
			if err != nil {
				t.Fatalf("ComputeInputHash: %v", err)
			}
			if got == nil || *got != expected {
				t.Fatalf("input_hash = %v, want %s", got, expected)
			}
		})
	}
}

func TestServiceRecordInsertFailureIsSwallowed(t *testing.T) {
	t.Parallel()

	repo := &recordingRepository{insertErr: errors.New("db down")}
	store := &recordingStore{}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service, err := tracing.NewService(repo, store, logger, tracing.WithUUIDGenerator(func() string {
		return "44444444-4444-4444-8444-444444444444"
	}))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	result, err := service.Record(context.Background(), tracing.RecordParams{
		PromptHash:    "dddddd",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		Success:       true,
		UserID:        "user-1",
	})
	if err != nil {
		t.Fatalf("Record returned error on insert failure: %v", err)
	}
	if result == nil || result.Recorded || result.TracingID != "44444444-4444-4444-8444-444444444444" {
		t.Fatalf("Record result = %+v, want unrecorded id", result)
	}
	if len(store.calls) != 0 || len(repo.storageCalls) != 0 {
		t.Fatalf("store/storage called after insert failure: %d/%d", len(store.calls), len(repo.storageCalls))
	}
	if !strings.Contains(logs.String(), "insert failed") {
		t.Fatalf("logger did not record insert failure: %s", logs.String())
	}
}

func TestServiceRecordInsertFailurePropagatesCanceledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	repo := &recordingRepository{
		onInsert: func(context.Context, tracing.Record) error {
			cancel()
			return errors.New("query canceled")
		},
	}
	service, err := tracing.NewService(repo, &recordingStore{}, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	result, err := service.Record(ctx, tracing.RecordParams{
		PromptHash:    "dddddd",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		Success:       true,
		UserID:        "user-1",
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Record error = %v, want context.Canceled", err)
	}
	if result == nil || result.Recorded {
		t.Fatalf("Record result = %+v, want unrecorded", result)
	}

	repo2 := &recordingRepository{}
	service2, err := tracing.NewService(repo2, &recordingStore{}, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	canceledCtx, cancel2 := context.WithCancel(context.Background())
	cancel2()
	result, err = service2.Record(canceledCtx, tracing.RecordParams{Success: true, UserID: "u"})
	if !errors.Is(err, context.Canceled) || result != nil {
		t.Fatalf("Record(canceled) = (%+v, %v), want (nil, context.Canceled)", result, err)
	}
	if len(repo2.insertCalls) != 0 {
		t.Fatalf("database touched for pre-canceled context: %d calls", len(repo2.insertCalls))
	}
}

func TestServiceRecordDisabledWithoutStore(t *testing.T) {
	t.Parallel()

	repo := &recordingRepository{}
	service, err := tracing.NewService(repo, nil, nil, tracing.WithUUIDGenerator(func() string {
		t.Fatal("UUID generator called while tracing is disabled")
		return ""
	}))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if service.IsEnabled() {
		t.Fatal("IsEnabled = true without a store")
	}
	result, err := service.Record(context.Background(), tracing.RecordParams{
		PromptHash:    "dddddd",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		Success:       true,
		UserID:        "user-1",
	})
	if err != nil || result != nil {
		t.Fatalf("Record without store = (%+v, %v), want (nil, nil)", result, err)
	}
	if len(repo.insertCalls) != 0 || len(repo.storageCalls) != 0 {
		t.Fatalf("database touched while tracing disabled: %+v", repo)
	}
}

func TestServiceRecordStoreFailureKeepsRowAndMetadata(t *testing.T) {
	t.Parallel()

	repo := &recordingRepository{}
	store := &recordingStore{err: errors.New("S3 5xx")}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service, err := tracing.NewService(repo, store, logger)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	metadata := map[string]any{"caller": "home_brief_handler"}
	result, err := service.Record(context.Background(), tracing.RecordParams{
		Metadata:      metadata,
		PromptHash:    "eeeeee",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		Success:       true,
		UserID:        "user-1",
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if result == nil || !result.Recorded {
		t.Fatalf("Record result = %+v, want recorded row", result)
	}
	if result.StoreKey != nil || result.StoreError == nil || *result.StoreError != "S3 5xx" {
		t.Fatalf("Record store result = %+v", result)
	}
	if len(repo.insertCalls) != 1 {
		t.Fatalf("insert calls = %d, want 1", len(repo.insertCalls))
	}
	if len(repo.storageCalls) != 1 {
		t.Fatalf("storage calls = %d, want 1", len(repo.storageCalls))
	}
	update := repo.storageCalls[0]
	if update.params.StorageKey != nil {
		t.Fatalf("storage_key = %q, want nil after store failure", *update.params.StorageKey)
	}
	if update.params.Metadata["caller"] != "home_brief_handler" ||
		update.params.Metadata["store_error"] != "S3 5xx" {
		t.Fatalf("merged metadata = %#v", update.params.Metadata)
	}
	if _, mutated := metadata["store_error"]; mutated {
		t.Fatalf("caller metadata was mutated: %#v", metadata)
	}
	if !strings.Contains(logs.String(), "payload store failed") {
		t.Fatalf("logger did not record store failure: %s", logs.String())
	}

	repoNilKey := &recordingRepository{}
	serviceNilKey, err := tracing.NewService(repoNilKey, &recordingStore{}, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	result, err = serviceNilKey.Record(context.Background(), tracing.RecordParams{
		PromptHash:    "eeeeee",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		Success:       true,
		UserID:        "user-1",
	})
	if err != nil || result == nil || !result.Recorded || result.StoreKey != nil {
		t.Fatalf("Record(nil key) = (%+v, %v)", result, err)
	}
	update = repoNilKey.storageCalls[0]
	if update.params.StorageKey != nil {
		t.Fatalf("storage_key = %q, want nil for local store", *update.params.StorageKey)
	}
	if update.params.Metadata == nil || len(update.params.Metadata) != 0 {
		t.Fatalf("metadata = %#v, want empty object", update.params.Metadata)
	}
}

func TestServiceRecordUpdateStorageFailureIsIgnored(t *testing.T) {
	t.Parallel()

	repo := &recordingRepository{storageErr: errors.New("update failed")}
	store := &recordingStore{key: strPtr("s3://key")}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service, err := tracing.NewService(repo, store, logger)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	result, err := service.Record(context.Background(), tracing.RecordParams{
		PromptHash:    "ffffff",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		Success:       true,
		UserID:        "user-1",
	})
	if err != nil {
		t.Fatalf("Record returned error on patch failure: %v", err)
	}
	if result == nil || !result.Recorded || result.StoreKey == nil || *result.StoreKey != "s3://key" {
		t.Fatalf("Record result = %+v", result)
	}
	if !strings.Contains(logs.String(), "storage reference update failed") {
		t.Fatalf("logger did not record update failure: %s", logs.String())
	}
}

func TestServiceRecordInputHashErrorPropagates(t *testing.T) {
	t.Parallel()

	repo := &recordingRepository{}
	store := &recordingStore{}
	service, err := tracing.NewService(repo, store, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	result, err := service.Record(context.Background(), tracing.RecordParams{
		Payload:       &tracing.GenerationCallPayload{Input: func() {}},
		PromptHash:    "ffffff",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		Success:       true,
		UserID:        "user-1",
	})
	if err == nil || result != nil {
		t.Fatalf("Record(unmarshalable input) = (%+v, %v), want error", result, err)
	}
	if len(repo.insertCalls) != 0 || len(store.calls) != 0 {
		t.Fatal("repository or store called after input hash error")
	}
}

func TestServiceRecordFeedbackSuccessAndValidation(t *testing.T) {
	t.Parallel()

	feedbackAt := time.Date(2026, 5, 22, 12, 0, 0, 123_456_000, time.UTC)
	repo := &recordingRepository{feedbackResult: true}
	service, err := tracing.NewService(repo, nil, nil, tracing.WithClock(func() time.Time {
		return feedbackAt
	}))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	data := map[string]any{"clicked_question_index": 1}
	err = service.RecordFeedback(
		context.Background(),
		"user-1",
		" ws-1 ",
		"AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA",
		tracing.FeedbackParams{
			Data:   data,
			Score:  strPtr("0.5"),
			Signal: tracing.FeedbackSignalPositive,
			Source: "explicit_thumbs",
		},
	)
	if err != nil {
		t.Fatalf("RecordFeedback: %v", err)
	}
	if len(repo.feedbackCalls) != 1 {
		t.Fatalf("feedback calls = %d, want 1", len(repo.feedbackCalls))
	}
	call := repo.feedbackCalls[0]
	if call.scope.UserID != "user-1" || call.scope.WorkspaceID != "ws-1" {
		t.Fatalf("feedback scope = %+v", call.scope)
	}
	if call.id != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("feedback id = %q, want canonical lowercase uuid", call.id)
	}
	if !reflect.DeepEqual(call.params.Data, data) ||
		call.params.Score == nil || *call.params.Score != "0.5" ||
		call.params.Signal != tracing.FeedbackSignalPositive ||
		call.params.Source != "explicit_thumbs" ||
		!call.params.UpdatedAt.Equal(feedbackAt) {
		t.Fatalf("feedback params = %+v", call.params)
	}

	invalid := []struct {
		name   string
		id     string
		params tracing.FeedbackParams
	}{
		{
			name:   "invalid signal",
			id:     "00000000-0000-4000-8000-000000000001",
			params: tracing.FeedbackParams{Signal: "meh", Source: "explicit_thumbs"},
		},
		{
			name:   "empty source",
			id:     "00000000-0000-4000-8000-000000000001",
			params: tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: ""},
		},
		{
			name:   "score above 1",
			id:     "00000000-0000-4000-8000-000000000001",
			params: tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "s", Score: strPtr("1.01")},
		},
		{
			name:   "score below -1",
			id:     "00000000-0000-4000-8000-000000000001",
			params: tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "s", Score: strPtr("-1.01")},
		},
		{
			name:   "score NaN",
			id:     "00000000-0000-4000-8000-000000000001",
			params: tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "s", Score: strPtr("NaN")},
		},
		{
			name:   "score Inf",
			id:     "00000000-0000-4000-8000-000000000001",
			params: tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "s", Score: strPtr("Inf")},
		},
		{
			name:   "non-numeric score",
			id:     "00000000-0000-4000-8000-000000000001",
			params: tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "s", Score: strPtr("abc")},
		},
		{
			name:   "malformed tracing id",
			id:     "not-a-uuid",
			params: tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "explicit_thumbs"},
		},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			before := len(repo.feedbackCalls)
			err := service.RecordFeedback(context.Background(), "user-1", "", tc.id, tc.params)
			if !tracing.IsInvalidInput(err) {
				t.Fatalf("RecordFeedback error = %v, want ErrInvalidInput", err)
			}
			kind, ok := tracing.KindOf(err)
			if !ok || kind != tracing.ErrorKindInvalidInput {
				t.Fatalf("KindOf = (%q, %v)", kind, ok)
			}
			if len(repo.feedbackCalls) != before {
				t.Fatal("repository called for invalid feedback input")
			}
		})
	}
}

func TestServiceRecordFeedbackNotFoundAndDBFailure(t *testing.T) {
	t.Parallel()

	id := "00000000-0000-4000-8000-000000000001"
	repo := &recordingRepository{}
	service, err := tracing.NewService(repo, nil, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	err = service.RecordFeedback(context.Background(), "user-1", "", id, tracing.FeedbackParams{
		Signal: tracing.FeedbackSignalPositive,
		Source: "explicit_thumbs",
	})
	if err == nil || !tracing.IsNotFound(err) || !errors.Is(err, tracing.ErrNotFound) {
		t.Fatalf("RecordFeedback missing row error = %v, want ErrNotFound", err)
	}
	if strings.Contains(err.Error(), id) || strings.Contains(err.Error(), "user-1") {
		t.Fatalf("not-found message leaks identifiers: %q", err.Error())
	}
	kind, ok := tracing.KindOf(err)
	if !ok || kind != tracing.ErrorKindNotFound {
		t.Fatalf("KindOf = (%q, %v), want not_found", kind, ok)
	}

	cause := errors.New("pg: relation secret_table does not exist")
	repo.feedbackErr = cause
	err = service.RecordFeedback(context.Background(), "user-1", "", id, tracing.FeedbackParams{
		Signal: tracing.FeedbackSignalPositive,
		Source: "explicit_thumbs",
	})
	if err == nil || !tracing.IsDBFailure(err) || !errors.Is(err, tracing.ErrDBFailure) {
		t.Fatalf("RecordFeedback db failure error = %v, want ErrDBFailure", err)
	}
	if strings.Contains(err.Error(), "secret_table") {
		t.Fatalf("db failure message leaks internal details: %q", err.Error())
	}
	if !errors.Is(err, cause) {
		t.Fatalf("db failure does not unwrap to cause: %v", err)
	}
	kind, ok = tracing.KindOf(err)
	if !ok || kind != tracing.ErrorKindDBFailure {
		t.Fatalf("KindOf = (%q, %v), want db_failure", kind, ok)
	}
}

func TestServiceFindByIDAndListRecent(t *testing.T) {
	t.Parallel()

	record := &tracing.Record{ID: "00000000-0000-4000-8000-000000000001", Scenario: "home_brief"}
	repo := &recordingRepository{
		findResult: record,
		listResult: []tracing.Record{
			{ID: "00000000-0000-4000-8000-000000000002"},
			{ID: "00000000-0000-4000-8000-000000000001"},
		},
	}
	service, err := tracing.NewService(repo, nil, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	got, err := service.FindByID(
		context.Background(),
		"user-1",
		" ws-1 ",
		"AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA",
	)
	if err != nil || got != record {
		t.Fatalf("FindByID = (%+v, %v)", got, err)
	}
	if len(repo.findCalls) != 1 || repo.findCalls[0].scope.WorkspaceID != "ws-1" ||
		repo.findCalls[0].id != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("find call = %+v", repo.findCalls)
	}
	if _, err := service.FindByID(context.Background(), "user-1", "", "not-a-uuid"); !tracing.IsInvalidInput(err) {
		t.Fatalf("FindByID(malformed) error = %v", err)
	}

	records, err := service.ListRecent(context.Background(), "user-1", " ws-2 ", 0)
	if err != nil || len(records) != 2 {
		t.Fatalf("ListRecent = (%d, %v), want 2 records", len(records), err)
	}
	if len(repo.listCalls) != 1 || repo.listCalls[0].limit != tracing.DefaultListLimit ||
		repo.listCalls[0].scope.WorkspaceID != "ws-2" {
		t.Fatalf("default list call = %+v", repo.listCalls)
	}

	if _, err := service.ListRecent(context.Background(), "user-1", "", 7); err != nil {
		t.Fatalf("ListRecent(limit=7): %v", err)
	}
	if repo.listCalls[1].limit != 7 {
		t.Fatalf("list limit = %d, want 7", repo.listCalls[1].limit)
	}

	if _, err := service.ListRecent(context.Background(), "user-1", "", -3); err != nil {
		t.Fatalf("ListRecent(limit=-3): %v", err)
	}
	if repo.listCalls[2].limit != tracing.DefaultListLimit {
		t.Fatalf("negative list limit = %d, want default", repo.listCalls[2].limit)
	}

	if _, err := service.ListRecent(context.Background(), "user-1", "", math.MaxInt); err != nil {
		t.Fatalf("ListRecent(limit=MaxInt): %v", err)
	}
	if repo.listCalls[3].limit != math.MaxInt32 {
		t.Fatalf("huge list limit = %d, want MaxInt32", repo.listCalls[3].limit)
	}

	repo.listResult = nil
	records, err = service.ListRecent(context.Background(), "user-1", "", 10)
	if err != nil || records == nil || len(records) != 0 {
		t.Fatalf("ListRecent(nil rows) = (%#v, %v), want empty non-nil slice", records, err)
	}

	repo.findErr = errors.New("find failed")
	if _, err := service.FindByID(
		context.Background(),
		"user-1",
		"",
		"00000000-0000-4000-8000-000000000001",
	); !tracing.IsDBFailure(err) {
		t.Fatalf("FindByID error = %v, want ErrDBFailure", err)
	}
	repo.listErr = errors.New("list failed")
	if _, err := service.ListRecent(context.Background(), "user-1", "", 1); !tracing.IsDBFailure(err) {
		t.Fatalf("ListRecent error = %v, want ErrDBFailure", err)
	}
}

func discardLogger() (*slog.Logger, *bytes.Buffer) {
	var buffer bytes.Buffer
	return slog.New(slog.NewTextHandler(&buffer, nil)), &buffer
}

func boolPtr(value bool) *bool { return &value }

func int32Ptr(value int32) *int32 { return &value }

func sameStringPtr(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func sameBoolPtr(left, right *bool) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func derefString(value *string) string {
	if value == nil {
		return "<nil>"
	}
	return *value
}

func derefBool(value *bool) string {
	if value == nil {
		return "<nil>"
	}
	if *value {
		return "true"
	}
	return "false"
}
