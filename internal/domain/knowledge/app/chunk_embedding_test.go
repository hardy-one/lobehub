package app_test

import (
	"context"
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

type fakeChunkEmbeddingGenerator struct {
	mu       sync.Mutex
	calls    []app.EmbeddingParams
	onCall   func(context.Context, app.EmbeddingParams) (app.EmbeddingResponse, error)
	inFlight atomic.Int32
	maxSeen  atomic.Int32
}

func (f *fakeChunkEmbeddingGenerator) Embed(
	ctx context.Context,
	params app.EmbeddingParams,
) (app.EmbeddingResponse, error) {
	current := f.inFlight.Add(1)
	for {
		seen := f.maxSeen.Load()
		if current <= seen || f.maxSeen.CompareAndSwap(seen, current) {
			break
		}
	}
	defer f.inFlight.Add(-1)

	f.mu.Lock()
	f.calls = append(f.calls, params)
	hook := f.onCall
	f.mu.Unlock()

	if hook != nil {
		return hook(ctx, params)
	}
	if err := ctx.Err(); err != nil {
		return app.EmbeddingResponse{}, err
	}
	return app.EmbeddingResponse{
		Embeddings: chunkEmbeddingVectors(params, 1),
	}, nil
}

func (f *fakeChunkEmbeddingGenerator) snapshot() []app.EmbeddingParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := make([]app.EmbeddingParams, len(f.calls))
	for i, call := range f.calls {
		call.Inputs = append([]string(nil), call.Inputs...)
		copied[i] = call
	}
	return copied
}

type fakeChunkEmbeddingWriter struct {
	mu      sync.Mutex
	batches [][]app.ChunkEmbeddingInput
	err     error
	onWrite func(context.Context, []app.ChunkEmbeddingInput) error
}

func (f *fakeChunkEmbeddingWriter) UpsertChunkEmbeddings(
	ctx context.Context,
	inputs []app.ChunkEmbeddingInput,
) (int64, error) {
	f.mu.Lock()
	hook := f.onWrite
	err := f.err
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, inputs); err != nil {
			return 0, err
		}
	}
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	copied := make([]app.ChunkEmbeddingInput, len(inputs))
	for i, input := range inputs {
		input.Embeddings = append([]float32(nil), input.Embeddings...)
		copied[i] = input
	}
	f.mu.Lock()
	f.batches = append(f.batches, copied)
	f.mu.Unlock()
	return int64(len(inputs)), nil
}

func (f *fakeChunkEmbeddingWriter) snapshot() [][]app.ChunkEmbeddingInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := make([][]app.ChunkEmbeddingInput, len(f.batches))
	for i, batch := range f.batches {
		copied[i] = append([]app.ChunkEmbeddingInput(nil), batch...)
	}
	return copied
}

func chunkEmbeddingVectors(
	params app.EmbeddingParams,
	seed float32,
) [][]float32 {
	inputs := params.Inputs
	if len(inputs) == 0 {
		inputs = []string{params.Input}
	}
	vectors := make([][]float32, len(inputs))
	for i := range inputs {
		vector := make([]float32, params.Dimensions)
		for j := range vector {
			vector[j] = seed + float32(i) + float32(j)/float32(params.Dimensions)
		}
		vectors[i] = vector
	}
	return vectors
}

func TestChunkEmbeddingServiceBatchesAndWritesValidatedVectors(t *testing.T) {
	chunks := []app.EmbeddingChunk{
		{ID: "chunk-0", Text: "alpha"},
		{ID: "chunk-1", Text: "beta"},
		{ID: "chunk-2", Text: "gamma"},
		{ID: "chunk-3", Text: "delta"},
		{ID: "chunk-4", Text: "epsilon"},
	}
	generator := &fakeChunkEmbeddingGenerator{}
	writer := &fakeChunkEmbeddingWriter{}
	service := app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
		UserID:      "alice",
		WorkspaceID: "ws-1",
		Provider:    "openai",
		Model:       "text-embedding-3-small",
		BatchSize:   2,
		Concurrency: 1,
		Generator:   generator,
		Writer:      writer,
	})

	if err := service.EmbedChunks(context.Background(), chunks); err != nil {
		t.Fatalf("EmbedChunks: %v", err)
	}

	calls := generator.snapshot()
	if len(calls) != 3 {
		t.Fatalf("generator calls = %d, want 3", len(calls))
	}
	wantBatches := [][]string{
		{"alpha", "beta"},
		{"gamma", "delta"},
		{"epsilon"},
	}
	for index, call := range calls {
		if call.UserID != "alice" || call.WorkspaceID != "ws-1" ||
			call.Provider != "openai" || call.Model != "text-embedding-3-small" ||
			call.Dimensions != app.EmbeddingDimensions ||
			call.Trigger != app.RequestTriggerFileEmbedding {
			t.Fatalf("call %d params = %+v", index, call)
		}
		if call.Input != wantBatches[index][0] {
			t.Fatalf("call %d Input = %q, want %q", index, call.Input, wantBatches[index][0])
		}
		if len(call.Inputs) != len(wantBatches[index]) {
			t.Fatalf("call %d Inputs = %#v, want %#v", index, call.Inputs, wantBatches[index])
		}
		for inputIndex, text := range wantBatches[index] {
			if call.Inputs[inputIndex] != text {
				t.Fatalf("call %d Inputs[%d] = %q, want %q",
					index, inputIndex, call.Inputs[inputIndex], text)
			}
		}
	}

	writes := writer.snapshot()
	if len(writes) != 3 {
		t.Fatalf("writer batches = %d, want 3", len(writes))
	}
	wantChunkIDs := [][]string{
		{"chunk-0", "chunk-1"},
		{"chunk-2", "chunk-3"},
		{"chunk-4"},
	}
	for index, batch := range writes {
		if len(batch) != len(wantChunkIDs[index]) {
			t.Fatalf("write batch %d len = %d, want %d",
				index, len(batch), len(wantChunkIDs[index]))
		}
		for itemIndex, input := range batch {
			if input.ChunkID != wantChunkIDs[index][itemIndex] {
				t.Fatalf("write batch %d item %d chunk = %q, want %q",
					index, itemIndex, input.ChunkID, wantChunkIDs[index][itemIndex])
			}
			if input.Model != "text-embedding-3-small" {
				t.Fatalf("write batch %d item %d model = %q",
					index, itemIndex, input.Model)
			}
			if len(input.Embeddings) != app.EmbeddingDimensions {
				t.Fatalf("write batch %d item %d vector len = %d",
					index, itemIndex, len(input.Embeddings))
			}
			if input.Embeddings[0] != float32(itemIndex+1) {
				t.Fatalf("write batch %d item %d vector[0] = %v, want %d",
					index, itemIndex, input.Embeddings[0], itemIndex+1)
			}
		}
	}
}

func TestChunkEmbeddingServiceDefaultsAndConcurrencyBound(t *testing.T) {
	chunks := make([]app.EmbeddingChunk, 120)
	for i := range chunks {
		chunks[i] = app.EmbeddingChunk{
			ID:   "chunk-" + string(rune('a'+i%26)),
			Text: "text",
		}
	}
	generator := &fakeChunkEmbeddingGenerator{
		onCall: func(_ context.Context, params app.EmbeddingParams) (app.EmbeddingResponse, error) {
			return app.EmbeddingResponse{
				Embeddings: chunkEmbeddingVectors(params, 1),
			}, nil
		},
	}
	writer := &fakeChunkEmbeddingWriter{}
	service := app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
		Model:     "model",
		Generator: generator,
		Writer:    writer,
	})
	if err := service.EmbedChunks(context.Background(), chunks); err != nil {
		t.Fatalf("EmbedChunks: %v", err)
	}

	calls := generator.snapshot()
	if len(calls) != 3 {
		t.Fatalf("generator calls = %d, want 3 batches for 120 chunks at size 50", len(calls))
	}
	sizes := map[int]int{}
	for _, call := range calls {
		if call.Trigger != app.RequestTriggerFileEmbedding {
			t.Fatalf("trigger = %q, want %q", call.Trigger, app.RequestTriggerFileEmbedding)
		}
		if call.Dimensions != app.EmbeddingDimensions {
			t.Fatalf("dimensions = %d, want %d", call.Dimensions, app.EmbeddingDimensions)
		}
		sizes[len(call.Inputs)]++
	}
	if sizes[50] != 2 || sizes[20] != 1 {
		t.Fatalf("batch sizes = %#v, want two 50 and one 20", sizes)
	}
	if max := generator.maxSeen.Load(); max > app.DefaultEmbeddingConcurrency {
		t.Fatalf("max concurrency = %d, want <= %d", max, app.DefaultEmbeddingConcurrency)
	}
}

func TestChunkEmbeddingServiceRejectsInvalidResponsesWithoutWriting(t *testing.T) {
	chunks := []app.EmbeddingChunk{
		{ID: "chunk-0", Text: "alpha"},
		{ID: "chunk-1", Text: "beta"},
	}
	cases := []struct {
		name     string
		response func(app.EmbeddingParams) app.EmbeddingResponse
		wantErr  func(error) bool
	}{
		{
			name: "count mismatch",
			response: func(params app.EmbeddingParams) app.EmbeddingResponse {
				return app.EmbeddingResponse{
					Embeddings: chunkEmbeddingVectors(params, 1)[:1],
				}
			},
			wantErr: func(err error) bool {
				var target *app.EmbeddingCountMismatchError
				return errors.As(err, &target)
			},
		},
		{
			name: "dimension mismatch",
			response: func(params app.EmbeddingParams) app.EmbeddingResponse {
				vectors := chunkEmbeddingVectors(params, 1)
				vectors[1] = vectors[1][:app.EmbeddingDimensions-1]
				return app.EmbeddingResponse{Embeddings: vectors}
			},
			wantErr: func(err error) bool {
				var target *app.EmbeddingDimensionMismatchError
				return errors.As(err, &target) && target.Got == app.EmbeddingDimensions-1
			},
		},
		{
			name: "non-finite value",
			response: func(params app.EmbeddingParams) app.EmbeddingResponse {
				vectors := chunkEmbeddingVectors(params, 1)
				vectors[0][7] = float32(math.NaN())
				return app.EmbeddingResponse{Embeddings: vectors}
			},
			wantErr: func(err error) bool {
				var target *app.EmbeddingInvalidValueError
				return errors.As(err, &target) && target.Element == 7
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			generator := &fakeChunkEmbeddingGenerator{
				onCall: func(_ context.Context, params app.EmbeddingParams) (
					app.EmbeddingResponse, error,
				) {
					return tc.response(params), nil
				},
			}
			writer := &fakeChunkEmbeddingWriter{}
			service := app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
				Model:       "model",
				BatchSize:   2,
				Concurrency: 1,
				Generator:   generator,
				Writer:      writer,
			})
			err := service.EmbedChunks(context.Background(), chunks)
			if err == nil || !tc.wantErr(err) {
				t.Fatalf("error = %v, want validation error", err)
			}
			if writes := writer.snapshot(); len(writes) != 0 {
				t.Fatalf("writer calls = %d, want 0 for invalid batch", len(writes))
			}
		})
	}
}

func TestChunkEmbeddingServiceBatchFailureStopsFollowingBatches(t *testing.T) {
	chunks := []app.EmbeddingChunk{
		{ID: "chunk-0", Text: "a"},
		{ID: "chunk-1", Text: "b"},
		{ID: "chunk-2", Text: "c"},
		{ID: "chunk-3", Text: "d"},
	}
	providerErr := errors.New("provider batch failed")
	callCount := 0
	generator := &fakeChunkEmbeddingGenerator{
		onCall: func(_ context.Context, params app.EmbeddingParams) (app.EmbeddingResponse, error) {
			callCount++
			if callCount == 2 {
				return app.EmbeddingResponse{}, providerErr
			}
			return app.EmbeddingResponse{
				Embeddings: chunkEmbeddingVectors(params, 1),
			}, nil
		},
	}
	writer := &fakeChunkEmbeddingWriter{}
	service := app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
		Model:       "model",
		BatchSize:   2,
		Concurrency: 1,
		Generator:   generator,
		Writer:      writer,
	})

	err := service.EmbedChunks(context.Background(), chunks)
	if !errors.Is(err, providerErr) {
		t.Fatalf("error = %v, want provider batch failed", err)
	}
	if callCount != 2 {
		t.Fatalf("generator calls = %d, want 2 (third batch not scheduled)", callCount)
	}
	writes := writer.snapshot()
	if len(writes) != 1 || len(writes[0]) != 2 {
		t.Fatalf("writes = %#v, want only first valid batch", writes)
	}
	if writes[0][0].ChunkID != "chunk-0" || writes[0][1].ChunkID != "chunk-1" {
		t.Fatalf("first batch = %#v", writes[0])
	}
}

func TestChunkEmbeddingServicePropagatesCancellation(t *testing.T) {
	t.Run("pre-canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		generator := &fakeChunkEmbeddingGenerator{}
		writer := &fakeChunkEmbeddingWriter{}
		service := app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
			Model:     "model",
			Generator: generator,
			Writer:    writer,
		})
		err := service.EmbedChunks(ctx, []app.EmbeddingChunk{{ID: "chunk-0", Text: "x"}})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(generator.snapshot()) != 0 || len(writer.snapshot()) != 0 {
			t.Fatalf("pre-canceled call still touched ports")
		}
	})

	t.Run("in-flight cancellation stops write", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		started := make(chan struct{}, 1)
		generator := &fakeChunkEmbeddingGenerator{
			onCall: func(ctx context.Context, _ app.EmbeddingParams) (
				app.EmbeddingResponse, error,
			) {
				started <- struct{}{}
				<-ctx.Done()
				return app.EmbeddingResponse{}, ctx.Err()
			},
		}
		writer := &fakeChunkEmbeddingWriter{}
		service := app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
			Model:     "model",
			Generator: generator,
			Writer:    writer,
		})
		done := make(chan error, 1)
		go func() {
			done <- service.EmbedChunks(ctx, []app.EmbeddingChunk{
				{ID: "chunk-0", Text: "x"},
			})
		}()
		<-started
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if writes := writer.snapshot(); len(writes) != 0 {
			t.Fatalf("writes = %d, want 0 after cancellation", len(writes))
		}
	})
}

func TestChunkEmbeddingServiceConfigErrors(t *testing.T) {
	chunks := []app.EmbeddingChunk{{ID: "chunk-0", Text: "x"}}

	service := app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
		Model:  "model",
		Writer: &fakeChunkEmbeddingWriter{},
	})
	if err := service.EmbedChunks(context.Background(), chunks); !errors.Is(
		err, app.ErrChunkEmbeddingGeneratorRequired,
	) {
		t.Fatalf("missing generator error = %v", err)
	}

	service = app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
		Model:     "model",
		Generator: &fakeChunkEmbeddingGenerator{},
	})
	if err := service.EmbedChunks(context.Background(), chunks); !errors.Is(
		err, app.ErrChunkEmbeddingWriterRequired,
	) {
		t.Fatalf("missing writer error = %v", err)
	}

	service = app.NewChunkEmbeddingService(app.ChunkEmbeddingServiceConfig{
		Model:     "model",
		Generator: &fakeChunkEmbeddingGenerator{},
		Writer:    &fakeChunkEmbeddingWriter{},
	})
	if err := service.EmbedChunks(context.Background(), nil); err != nil {
		t.Fatalf("empty chunks error = %v", err)
	}
}
