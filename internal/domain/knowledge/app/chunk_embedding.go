package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
)

const (
	// DefaultEmbeddingBatchSize mirrors the EMBEDDING_BATCH_SIZE default (50)
	// in packages/env/src/file.ts:49. Chunks are sent to the embedding
	// generator in batches of this size.
	DefaultEmbeddingBatchSize = 50
	// DefaultEmbeddingConcurrency mirrors the EMBEDDING_CONCURRENCY default
	// (10) in packages/env/src/file.ts:50.
	DefaultEmbeddingConcurrency = 10
)

// EmbeddingChunk is one chunk sent to the embedding generator.
type EmbeddingChunk struct {
	ID   string
	Text string
}

// ChunkEmbeddingInput is one validated embedding ready to be persisted.
type ChunkEmbeddingInput struct {
	ChunkID    string
	Embeddings []float32
	Model      string
}

// ChunkEmbeddingWriter persists one batch of embeddings. Implementations must
// write the batch atomically (all rows or none) and upsert by chunk id so
// retries and content/model changes update the existing row instead of
// creating duplicates.
type ChunkEmbeddingWriter interface {
	UpsertChunkEmbeddings(
		ctx context.Context,
		inputs []ChunkEmbeddingInput,
	) (int64, error)
}

// ChunkEmbeddingServiceConfig configures ChunkEmbeddingService. Dimensions
// defaults to EmbeddingDimensions (1024), BatchSize to
// DefaultEmbeddingBatchSize (50), Concurrency to
// DefaultEmbeddingConcurrency (10) and Trigger to
// RequestTriggerFileEmbedding.
type ChunkEmbeddingServiceConfig struct {
	UserID      string
	WorkspaceID string
	Provider    string
	Model       string
	Dimensions  int
	BatchSize   int
	Concurrency int
	Trigger     string
	Generator   SearchEmbeddingGenerator
	Writer      ChunkEmbeddingWriter
}

// ChunkEmbeddingService mirrors the file.embeddingChunks orchestration in
// apps/server/src/routers/async/file.ts: it batches chunk texts, calls the
// embedding generator, validates the returned vectors and persists each
// validated batch through a ChunkEmbeddingWriter. It owns no I/O and is safe
// for concurrent calls as long as its ports are.
type ChunkEmbeddingService struct {
	config ChunkEmbeddingServiceConfig
}

// NewChunkEmbeddingService builds an embedding orchestrator from its injected
// dependencies. A nil generator or writer is reported as a configuration
// error at call time.
func NewChunkEmbeddingService(config ChunkEmbeddingServiceConfig) *ChunkEmbeddingService {
	if config.Dimensions <= 0 {
		config.Dimensions = EmbeddingDimensions
	}
	if config.BatchSize <= 0 {
		config.BatchSize = DefaultEmbeddingBatchSize
	}
	if config.Concurrency <= 0 {
		config.Concurrency = DefaultEmbeddingConcurrency
	}
	if config.Trigger == "" {
		config.Trigger = RequestTriggerFileEmbedding
	}
	return &ChunkEmbeddingService{config: config}
}

// EmbedChunks embeds chunks in batches and persists every validated batch.
//
// Semantics mirror the baseline file.embeddingChunks task:
//   - batches are processed with bounded concurrency (default 10);
//   - the first failing batch stops new work and cancels in-flight sibling
//     calls through a derived context;
//   - a batch is validated before any write: the generator must return exactly
//     one vector per chunk, each vector must have the configured dimension
//     (1024) and finite values, and a bad batch writes nothing;
//   - each successful batch is persisted atomically by the writer;
//   - already-written valid batches remain, and a retry is idempotent because
//     the writer upserts by chunk id;
//   - caller cancellation/deadline is propagated as the original context
//     error.
func (s *ChunkEmbeddingService) EmbedChunks(
	ctx context.Context,
	chunks []EmbeddingChunk,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.config.Generator == nil {
		return configError(ErrChunkEmbeddingGeneratorRequired)
	}
	if s.config.Writer == nil {
		return configError(ErrChunkEmbeddingWriterRequired)
	}
	if len(chunks) == 0 {
		return nil
	}

	batchSize := s.config.BatchSize
	batches := make([][]EmbeddingChunk, 0, (len(chunks)+batchSize-1)/batchSize)
	for start := 0; start < len(chunks); start += batchSize {
		end := start + batchSize
		if end > len(chunks) {
			end = len(chunks)
		}
		batches = append(batches, chunks[start:end])
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	concurrency := s.config.Concurrency
	if concurrency > len(batches) {
		concurrency = len(batches)
	}

	type batchJob struct {
		index  int
		chunks []EmbeddingChunk
	}

	jobs := make(chan batchJob)
	var (
		workers  sync.WaitGroup
		firstMu  sync.Mutex
		firstErr error
	)
	recordErr := func(err error) {
		firstMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		firstMu.Unlock()
		cancel()
	}

	workers.Add(concurrency)
	for worker := 0; worker < concurrency; worker++ {
		go func() {
			defer workers.Done()
			for job := range jobs {
				if runCtx.Err() != nil {
					return
				}
				if err := s.embedBatch(runCtx, job.index, job.chunks); err != nil {
					recordErr(err)
					return
				}
			}
		}()
	}

	producerDone := make(chan struct{})
	go func() {
		defer close(producerDone)
		defer close(jobs)
		for index, batch := range batches {
			select {
			case <-runCtx.Done():
				return
			case jobs <- batchJob{index: index, chunks: batch}:
			}
		}
	}()

	workers.Wait()
	<-producerDone

	if err := ctx.Err(); err != nil {
		return err
	}
	firstMu.Lock()
	err := firstErr
	firstMu.Unlock()
	if err != nil {
		return err
	}
	return runCtx.Err()
}

func (s *ChunkEmbeddingService) embedBatch(
	ctx context.Context,
	batchIndex int,
	batch []EmbeddingChunk,
) error {
	texts := make([]string, len(batch))
	for index := range batch {
		texts[index] = batch[index].Text
	}
	response, err := s.config.Generator.Embed(ctx, EmbeddingParams{
		UserID:      s.config.UserID,
		WorkspaceID: s.config.WorkspaceID,
		Provider:    s.config.Provider,
		Model:       s.config.Model,
		Input:       texts[0],
		Inputs:      texts,
		Dimensions:  s.config.Dimensions,
		Trigger:     s.config.Trigger,
	})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(response.Embeddings) != len(batch) {
		return &EmbeddingCountMismatchError{
			BatchIndex: batchIndex,
			Got:        len(response.Embeddings),
			Want:       len(batch),
		}
	}

	inputs := make([]ChunkEmbeddingInput, len(batch))
	for index, chunk := range batch {
		vector := response.Embeddings[index]
		if len(vector) != s.config.Dimensions {
			return &EmbeddingDimensionMismatchError{
				BatchIndex: batchIndex,
				ChunkID:    chunk.ID,
				Got:        len(vector),
				Want:       s.config.Dimensions,
			}
		}
		for element, value := range vector {
			if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
				return &EmbeddingInvalidValueError{
					BatchIndex: batchIndex,
					ChunkID:    chunk.ID,
					Element:    element,
				}
			}
		}
		inputs[index] = ChunkEmbeddingInput{
			ChunkID:    chunk.ID,
			Embeddings: append([]float32(nil), vector...),
			Model:      s.config.Model,
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = s.config.Writer.UpsertChunkEmbeddings(ctx, inputs)
	return err
}

// EmbeddingCountMismatchError reports a generator response whose vector count
// does not match the number of chunk texts in the batch.
type EmbeddingCountMismatchError struct {
	BatchIndex int
	Got        int
	Want       int
}

func (e *EmbeddingCountMismatchError) Error() string {
	if e == nil {
		return "knowledge/app: embedding count mismatch"
	}
	return fmt.Sprintf(
		"knowledge/app: embedding batch %d returned %d vectors, want %d",
		e.BatchIndex, e.Got, e.Want,
	)
}

// EmbeddingDimensionMismatchError reports a vector that does not match the
// schema vector dimension.
type EmbeddingDimensionMismatchError struct {
	BatchIndex int
	ChunkID    string
	Got        int
	Want       int
}

func (e *EmbeddingDimensionMismatchError) Error() string {
	if e == nil {
		return "knowledge/app: embedding dimension mismatch"
	}
	return fmt.Sprintf(
		"knowledge/app: embedding for chunk %q has dimension %d, want %d",
		e.ChunkID, e.Got, e.Want,
	)
}

// EmbeddingInvalidValueError reports a NaN or infinite vector element.
type EmbeddingInvalidValueError struct {
	BatchIndex int
	ChunkID    string
	Element    int
}

func (e *EmbeddingInvalidValueError) Error() string {
	if e == nil {
		return "knowledge/app: embedding contains a non-finite value"
	}
	return fmt.Sprintf(
		"knowledge/app: embedding for chunk %q has a non-finite value at index %d",
		e.ChunkID, e.Element,
	)
}

// Missing-dependency errors for chunk embedding.
var (
	ErrChunkEmbeddingGeneratorRequired = errors.New(
		"knowledge/app: chunk embedding generator is required",
	)
	ErrChunkEmbeddingWriterRequired = errors.New(
		"knowledge/app: chunk embedding writer is required",
	)
)
