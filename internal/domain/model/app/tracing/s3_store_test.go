package tracing_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

type fakePutCall struct {
	key  string
	body []byte
	opts storage.PutOptions
}

type fakeS3Client struct {
	objects  map[string][]byte
	putCalls []fakePutCall
	putErr   error
	getCalls []string
	getErr   error
}

func newFakeS3Client() *fakeS3Client {
	return &fakeS3Client{objects: map[string][]byte{}}
}

func (f *fakeS3Client) Put(
	_ context.Context,
	key string,
	body io.Reader,
	opts storage.PutOptions,
) error {
	read, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	f.putCalls = append(f.putCalls, fakePutCall{key: key, body: read, opts: opts})
	if f.putErr != nil {
		return f.putErr
	}
	f.objects[key] = read
	return nil
}

func (f *fakeS3Client) Get(
	_ context.Context,
	key string,
	_ storage.GetOptions,
) (io.ReadCloser, error) {
	f.getCalls = append(f.getCalls, key)
	if f.getErr != nil {
		return nil, f.getErr
	}
	data, ok := f.objects[key]
	if !ok {
		return nil, errors.New("NoSuchKey")
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func sampleS3Payload() tracing.TracingPayload {
	return tracing.TracingPayload{
		CreatedAt:     time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC).UnixMilli(),
		PromptHash:    "ab1fc3",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		TracingID:     "00000000-0000-0000-0000-000000000001",
		Version:       tracing.PayloadVersion,
	}
}

func TestBuildTracingKeyFixedVectors(t *testing.T) {
	t.Parallel()

	base := sampleS3Payload()
	cases := []struct {
		name    string
		mutate  func(*tracing.TracingPayload)
		wantKey string
	}{
		{
			name:    "canonical layout",
			mutate:  func(*tracing.TracingPayload) {},
			wantKey: "llm-generation-tracing/home_brief/v1.0-ab1fc3/2026-05-22/00000000-0000-0000-0000-000000000001.json.zst",
		},
		{
			name: "path unsafe characters",
			mutate: func(p *tracing.TracingPayload) {
				p.Scenario = "odd name!"
				p.PromptVersion = "v 2/0"
				p.PromptHash = "ab/1-f"
				p.TracingID = "id/1 2"
			},
			wantKey: "llm-generation-tracing/odd_name_/v_2_0-ab_1-f/2026-05-22/id_1_2.json.zst",
		},
		{
			name: "non-ascii collapses to one underscore per run",
			mutate: func(p *tracing.TracingPayload) {
				p.Scenario = "中文 场景"
				p.PromptVersion = "版本"
				p.PromptHash = "哈希值"
				p.TracingID = "id/中"
			},
			wantKey: "llm-generation-tracing/_/_-_/2026-05-22/id_.json.zst",
		},
		{
			name: "empty sanitized segments become unknown",
			mutate: func(p *tracing.TracingPayload) {
				p.Scenario = ""
				p.PromptVersion = ""
				p.PromptHash = ""
				p.TracingID = ""
			},
			wantKey: "llm-generation-tracing/unknown/unknown-unknown/2026-05-22/unknown.json.zst",
		},
		{
			name: "dot segments are preserved by S3 sanitize",
			mutate: func(p *tracing.TracingPayload) {
				p.Scenario = ".."
				p.PromptVersion = "."
				p.PromptHash = ".."
				p.TracingID = "."
			},
			wantKey: "llm-generation-tracing/../.-../2026-05-22/..json.zst",
		},
		{
			name: "utc date end of day",
			mutate: func(p *tracing.TracingPayload) {
				p.CreatedAt = time.Date(2026, 5, 22, 23, 59, 59, 999_000_000, time.UTC).UnixMilli()
			},
			wantKey: "llm-generation-tracing/home_brief/v1.0-ab1fc3/2026-05-22/00000000-0000-0000-0000-000000000001.json.zst",
		},
		{
			name: "utc date next midnight",
			mutate: func(p *tracing.TracingPayload) {
				p.CreatedAt = time.Date(2026, 5, 23, 0, 0, 0, 0, time.UTC).UnixMilli()
			},
			wantKey: "llm-generation-tracing/home_brief/v1.0-ab1fc3/2026-05-23/00000000-0000-0000-0000-000000000001.json.zst",
		},
		{
			name: "epoch boundary",
			mutate: func(p *tracing.TracingPayload) {
				p.CreatedAt = 0
			},
			wantKey: "llm-generation-tracing/home_brief/v1.0-ab1fc3/1970-01-01/00000000-0000-0000-0000-000000000001.json.zst",
		},
		{
			name: "pre-epoch millisecond",
			mutate: func(p *tracing.TracingPayload) {
				p.CreatedAt = -1
			},
			wantKey: "llm-generation-tracing/home_brief/v1.0-ab1fc3/1969-12-31/00000000-0000-0000-0000-000000000001.json.zst",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := base
			tc.mutate(&payload)
			if got := tracing.BuildTracingKey(payload); got != tc.wantKey {
				t.Fatalf("BuildTracingKey = %q, want %q", got, tc.wantKey)
			}
		})
	}
}

func TestS3TracingStoreSaveUploadsZstdPayload(t *testing.T) {
	t.Parallel()

	payload := sampleS3Payload()
	payload.Input = map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "hello"}},
	}
	payload.Output = map[string]any{"topic": "greeting"}
	payload.ModelMetadata = &tracing.ModelMetadata{Model: strPtr("gpt-4o"), Provider: strPtr("openai")}
	payload.ValidationFailed = boolPtr(false)

	fake := newFakeS3Client()
	store, err := tracing.NewS3TracingStore(fake)
	if err != nil {
		t.Fatalf("NewS3TracingStore: %v", err)
	}
	key, err := store.Save(context.Background(), payload)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	wantKey := tracing.BuildTracingKey(payload)
	if key == nil || *key != wantKey {
		t.Fatalf("Save key = %v, want %q", key, wantKey)
	}
	if len(fake.putCalls) != 1 {
		t.Fatalf("put calls = %d, want 1", len(fake.putCalls))
	}
	call := fake.putCalls[0]
	if call.key != wantKey {
		t.Fatalf("uploaded key = %q, want %q", call.key, wantKey)
	}
	if call.opts.ContentType != "application/zstd" {
		t.Fatalf("content type = %q, want application/zstd", call.opts.ContentType)
	}
	if call.opts.ContentLength != int64(len(call.body)) || call.opts.ContentLength <= 0 {
		t.Fatalf("content length = %d, want %d", call.opts.ContentLength, len(call.body))
	}
	if call.opts.CacheControl != "" || call.opts.Private {
		t.Fatalf("unexpected upload options: %+v", call.opts)
	}
	if len(call.body) < 4 ||
		call.body[0] != 0x28 || call.body[1] != 0xb5 || call.body[2] != 0x2f || call.body[3] != 0xfd {
		t.Fatalf("payload does not start with the zstd magic frame: %x", call.body)
	}

	decoder, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	defer decoder.Close()
	raw, err := decoder.DecodeAll(call.body, nil)
	if err != nil {
		t.Fatalf("decompress uploaded body: %v", err)
	}
	var decoded tracing.TracingPayload
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode uploaded JSON: %v", err)
	}
	if !reflect.DeepEqual(decoded, payload) {
		t.Fatalf("round-tripped payload = %+v, want %+v", decoded, payload)
	}
}

func TestS3TracingStoreSaveErrors(t *testing.T) {
	t.Parallel()

	if _, err := tracing.NewS3TracingStore(nil); err == nil {
		t.Fatal("NewS3TracingStore(nil) error = nil, want error")
	}

	uploadErr := errors.New("S3 503")
	fake := newFakeS3Client()
	fake.putErr = uploadErr
	store, err := tracing.NewS3TracingStore(fake)
	if err != nil {
		t.Fatalf("NewS3TracingStore: %v", err)
	}
	key, err := store.Save(context.Background(), sampleS3Payload())
	if key != nil || !errors.Is(err, uploadErr) {
		t.Fatalf("Save(upload failure) = (%v, %v), want (nil, S3 503)", key, err)
	}

	// Unmarshalable payload fails before touching S3.
	fake2 := newFakeS3Client()
	store2, err := tracing.NewS3TracingStore(fake2)
	if err != nil {
		t.Fatalf("NewS3TracingStore: %v", err)
	}
	bad := sampleS3Payload()
	bad.Input = func() {}
	key, err = store2.Save(context.Background(), bad)
	if err == nil || key != nil || len(fake2.putCalls) != 0 {
		t.Fatalf("Save(unmarshalable) = (%v, %v), put calls=%d", key, err, len(fake2.putCalls))
	}

	// Canceled contexts never reach S3.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fake3 := newFakeS3Client()
	store3, err := tracing.NewS3TracingStore(fake3)
	if err != nil {
		t.Fatalf("NewS3TracingStore: %v", err)
	}
	key, err = store3.Save(ctx, sampleS3Payload())
	if !errors.Is(err, context.Canceled) || key != nil || len(fake3.putCalls) != 0 {
		t.Fatalf("Save(canceled) = (%v, %v), put calls=%d", key, err, len(fake3.putCalls))
	}
}

func TestS3TracingStoreGet(t *testing.T) {
	t.Parallel()

	fake := newFakeS3Client()
	store, err := tracing.NewS3TracingStore(fake)
	if err != nil {
		t.Fatalf("NewS3TracingStore: %v", err)
	}
	payload := sampleS3Payload()
	payload.Input = map[string]any{"text": "hello"}
	key, err := store.Save(context.Background(), payload)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded := store.Get(context.Background(), *key)
	if loaded == nil || !reflect.DeepEqual(*loaded, payload) {
		t.Fatalf("Get(stored) = %+v, want %+v", loaded, payload)
	}

	if got := store.Get(context.Background(), "missing/key.json.zst"); got != nil {
		t.Fatalf("Get(missing) = %+v, want nil", got)
	}

	fake.getErr = errors.New("S3 timeout")
	if got := store.Get(context.Background(), *key); got != nil {
		t.Fatalf("Get(backend error) = %+v, want nil", got)
	}
	fake.getErr = nil

	fake.objects["bad/zstd"] = []byte("not-zstd-payload")
	if got := store.Get(context.Background(), "bad/zstd"); got != nil {
		t.Fatalf("Get(corrupt zstd) = %+v, want nil", got)
	}

	for _, raw := range []string{"{not json", "null", "[1]", `"text"`} {
		fake.objects["bad/json"] = compressTestZstd(t, []byte(raw))
		if got := store.Get(context.Background(), "bad/json"); got != nil {
			t.Fatalf("Get(corrupt JSON %q) = %+v, want nil", raw, got)
		}
	}
	if got := store.Get(context.Background(), ""); got != nil {
		t.Fatalf("Get(empty key) = %+v, want nil", got)
	}
	var nilStore *tracing.S3TracingStore
	if got := nilStore.Get(context.Background(), "key"); got != nil {
		t.Fatalf("Get(nil store) = %+v, want nil", got)
	}
}

func TestS3TracingStoreListReturnsEmptySlice(t *testing.T) {
	t.Parallel()

	fake := newFakeS3Client()
	store, err := tracing.NewS3TracingStore(fake)
	if err != nil {
		t.Fatalf("NewS3TracingStore: %v", err)
	}
	got := store.List(context.Background(), &tracing.ListOptions{Limit: 5, Scenario: "home_brief"})
	if got == nil || len(got) != 0 {
		t.Fatalf("List = %#v, want non-nil empty slice", got)
	}
	if len(fake.getCalls) != 0 || len(fake.putCalls) != 0 {
		t.Fatalf("List touched the object backend: get=%d put=%d", len(fake.getCalls), len(fake.putCalls))
	}
}

func compressTestZstd(t *testing.T, raw []byte) []byte {
	t.Helper()
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(3)))
	if err != nil {
		t.Fatalf("zstd.NewWriter: %v", err)
	}
	defer encoder.Close()
	return encoder.EncodeAll(raw, nil)
}
