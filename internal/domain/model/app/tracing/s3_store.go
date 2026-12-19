package tracing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

const (
	// S3TracingKeyPrefix is the top-level key prefix shared by all tracing blobs.
	S3TracingKeyPrefix = "llm-generation-tracing"
	// S3TracingPayloadSuffix is appended to every compressed tracing blob.
	S3TracingPayloadSuffix = ".json.zst"
	// S3TracingPayloadContentType is uploaded as the object Content-Type.
	// Content-Encoding is intentionally omitted so HTTP middleware treats the
	// object as opaque and callers decompress explicitly.
	S3TracingPayloadContentType = "application/zstd"
	// s3TracingZstdLevel matches the baseline zstdCompress level 3.
	s3TracingZstdLevel = 3
)

// S3ObjectClient is the minimal subset of internal/platform/storage.Client
// used by S3TracingStore. Tests inject an in-memory fake; production code uses
// *storage.Client.
type S3ObjectClient interface {
	Put(ctx context.Context, key string, body io.Reader, opts storage.PutOptions) error
	Get(ctx context.Context, key string, opts storage.GetOptions) (io.ReadCloser, error)
}

// S3TracingStore persists tracing payloads as zstd-compressed JSON objects. It
// mirrors apps/server/src/modules/LLMGenerationTracing/S3TracingStore.ts.
type S3TracingStore struct {
	client S3ObjectClient
}

// NewS3TracingStore creates an S3-backed store using the given object client.
func NewS3TracingStore(client S3ObjectClient) (*S3TracingStore, error) {
	if client == nil {
		return nil, errors.New("tracing: S3 object client is required")
	}
	return &S3TracingStore{client: client}, nil
}

// NewS3TracingStoreFromEnv builds an S3 store from the S3_* environment
// variables. S3 unavailable/invalid is reported as an error so callers can
// apply the baseline default-store fallback chain.
func NewS3TracingStoreFromEnv() (*S3TracingStore, error) {
	client, err := storage.NewFromEnv()
	if err != nil {
		return nil, fmt.Errorf("tracing: create S3 client: %w", err)
	}
	return NewS3TracingStore(client)
}

// BuildTracingKey returns the canonical S3 key for a tracing payload. Layout:
//
//	llm-generation-tracing/{scenario}/{promptVersion}-{promptHash}/{yyyy-mm-dd}/{tracingId}.json.zst
//
// Segment sanitisation matches the baseline buildTracingKey: runs of characters
// outside [A-Za-z0-9_.-] become a single "_", an empty result becomes
// "unknown", and the date is the UTC ISO date of created_at (Unix millis).
func BuildTracingKey(payload TracingPayload) string {
	date := time.UnixMilli(payload.CreatedAt).UTC().Format("2006-01-02")
	return strings.Join([]string{
		S3TracingKeyPrefix,
		sanitizeS3KeySegment(payload.Scenario),
		sanitizeS3KeySegment(payload.PromptVersion) + "-" + sanitizeS3KeySegment(payload.PromptHash),
		date,
		sanitizeS3KeySegment(payload.TracingID) + S3TracingPayloadSuffix,
	}, "/")
}

// Save compresses the payload JSON with zstd level 3, uploads it under the
// canonical key with Content-Type application/zstd (no Content-Encoding), and
// returns that key.
func (s *S3TracingStore) Save(ctx context.Context, payload TracingPayload) (*string, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("tracing: nil S3 tracing store")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	key := BuildTracingKey(payload)
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("tracing: marshal payload: %w", err)
	}
	compressed, err := compressTracingPayload(raw)
	if err != nil {
		return nil, err
	}
	if err := s.client.Put(ctx, key, bytes.NewReader(compressed), storage.PutOptions{
		ContentType:   S3TracingPayloadContentType,
		ContentLength: int64(len(compressed)),
	}); err != nil {
		return nil, fmt.Errorf("tracing: upload payload: %w", err)
	}
	return &key, nil
}

// Get fetches, decompresses and decodes the payload stored under key. Missing,
// unreadable, corrupt or non-object data all yield nil, matching the baseline
// retrieval helper that swallows every error.
func (s *S3TracingStore) Get(ctx context.Context, key string) *TracingPayload {
	if s == nil || s.client == nil || key == "" {
		return nil
	}
	body, err := s.client.Get(ctx, key, storage.GetOptions{})
	if err != nil || body == nil {
		return nil
	}
	defer func() { _ = body.Close() }()

	compressed, err := io.ReadAll(body)
	if err != nil {
		return nil
	}
	raw, err := decompressTracingPayload(compressed)
	if err != nil {
		return nil
	}
	return decodeTracingPayload(raw)
}

// List returns an empty slice. The baseline S3 store intentionally implements
// no listing (analytics queries use the database row).
func (s *S3TracingStore) List(_ context.Context, _ *ListOptions) []TracingSummary {
	return []TracingSummary{}
}

func compressTracingPayload(raw []byte) ([]byte, error) {
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(s3TracingZstdLevel)))
	if err != nil {
		return nil, fmt.Errorf("tracing: init zstd encoder: %w", err)
	}
	defer encoder.Close()
	return encoder.EncodeAll(raw, make([]byte, 0, len(raw))), nil
}

func decompressTracingPayload(compressed []byte) ([]byte, error) {
	decoder, err := zstd.NewReader(nil)
	if err != nil {
		return nil, fmt.Errorf("tracing: init zstd decoder: %w", err)
	}
	defer decoder.Close()
	return decoder.DecodeAll(compressed, nil)
}

// sanitizeS3KeySegment mirrors the baseline S3 sanitize exactly: invalid runs
// collapse to "_", and only an empty result falls back to "unknown". Unlike
// the file store, "." and ".." are valid S3 key segments and are preserved.
func sanitizeS3KeySegment(value string) string {
	var builder strings.Builder
	builder.Grow(len(value))
	replacing := false
	for _, r := range value {
		if isSafeSegmentRune(r) {
			builder.WriteRune(r)
			replacing = false
			continue
		}
		if !replacing {
			builder.WriteByte('_')
			replacing = true
		}
	}
	segment := builder.String()
	if segment == "" {
		return "unknown"
	}
	return segment
}

var _ TracingStore = (*S3TracingStore)(nil)
