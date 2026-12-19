package wiring_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

type fakeFtsSyncDrainer struct {
	mu      sync.Mutex
	calls   int
	reqs    []*internalv1.FtsSyncDrainRequest
	handler func(context.Context, int, *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error)
}

func (f *fakeFtsSyncDrainer) FtsSyncDrain(
	ctx context.Context,
	req *internalv1.FtsSyncDrainRequest,
	_ ...workerclient.CallOption,
) (*internalv1.FtsSyncDrainResponse, error) {
	f.mu.Lock()
	f.calls++
	call := f.calls
	f.reqs = append(f.reqs, proto.Clone(req).(*internalv1.FtsSyncDrainRequest))
	handler := f.handler
	f.mu.Unlock()
	if handler != nil {
		return handler(ctx, call, req)
	}
	return &internalv1.FtsSyncDrainResponse{Claimed: 1, Acknowledged: 1}, nil
}

func (f *fakeFtsSyncDrainer) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeFtsSyncDrainer) requests() []*internalv1.FtsSyncDrainRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := make([]*internalv1.FtsSyncDrainRequest, len(f.reqs))
	for i, req := range f.reqs {
		copied[i] = proto.Clone(req).(*internalv1.FtsSyncDrainRequest)
	}
	return copied
}

func intPtr(value int) *int {
	return &value
}

func int64Ptr(value int64) *int64 {
	return &value
}

func isRiverJobCancel(err error) bool {
	var cancelErr *river.JobCancelError
	return errors.As(err, &cancelErr)
}

func TestFtsSyncDrainArgsValidationAndRequest(t *testing.T) {
	empty, err := (wiring.FtsSyncDrainArgs{}).Request()
	if err != nil {
		t.Fatalf("empty args Request: %v", err)
	}
	if empty.ClaimLimit != nil || empty.RequestOptions != nil {
		t.Fatalf("empty args request = %v, want optional fields omitted", empty)
	}

	req, err := (wiring.FtsSyncDrainArgs{
		ClaimLimit:       intPtr(100),
		RequestTimeoutMS: int64Ptr(2500),
	}).Request()
	if err != nil {
		t.Fatalf("valid args Request: %v", err)
	}
	if req.ClaimLimit == nil || *req.ClaimLimit != 100 ||
		req.RequestOptions == nil || req.RequestOptions.TimeoutMs == nil ||
		*req.RequestOptions.TimeoutMs != 2500 {
		t.Fatalf("valid args request = %v", req)
	}

	invalid := []wiring.FtsSyncDrainArgs{
		{ClaimLimit: intPtr(0)},
		{ClaimLimit: intPtr(-1)},
		{ClaimLimit: intPtr(101)},
		{RequestTimeoutMS: int64Ptr(0)},
		{RequestTimeoutMS: int64Ptr(-10)},
	}
	for _, args := range invalid {
		if err := args.Validate(); !errors.Is(err, wiring.ErrInvalidFtsSyncDrainArgs) {
			t.Fatalf("Validate(%+v) error = %v, want ErrInvalidFtsSyncDrainArgs", args, err)
		}
		if req, err := args.Request(); err == nil || req != nil {
			t.Fatalf("Request(%+v) = (%v, %v), want error", args, req, err)
		}
	}
}

func TestFtsSyncDrainWorkerTimeoutAndBackoff(t *testing.T) {
	fixed := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	worker := wiring.NewFtsSyncDrainWorker(wiring.FtsSyncDrainWorkerConfig{
		Now:              func() time.Time { return fixed },
		RetryBackoffBase: 10 * time.Second,
		RetryBackoffCap:  25 * time.Second,
	})
	if got := worker.Timeout(nil); got != wiring.DefaultFtsSyncDrainTimeout {
		t.Fatalf("default Timeout = %s, want %s", got, wiring.DefaultFtsSyncDrainTimeout)
	}
	noTimeout := wiring.NewFtsSyncDrainWorker(wiring.FtsSyncDrainWorkerConfig{
		Timeout: -1,
	})
	if got := noTimeout.Timeout(nil); got != -1 {
		t.Fatalf("disabled Timeout = %s, want -1", got)
	}

	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: 1, want: 10 * time.Second},
		{attempt: 2, want: 20 * time.Second},
		{attempt: 3, want: 25 * time.Second},
		{attempt: 20, want: 25 * time.Second},
	}
	for _, tc := range cases {
		job := &queue.Job[wiring.FtsSyncDrainArgs]{
			JobRow: &rivertype.JobRow{Attempt: tc.attempt},
		}
		got := worker.NextRetry(job)
		want := fixed.Add(tc.want)
		if !got.Equal(want) {
			t.Fatalf("NextRetry(attempt=%d) = %s, want %s", tc.attempt, got, want)
		}
	}
}

func TestFtsSyncDrainWorkerSuccessAndValidation(t *testing.T) {
	drainer := &fakeFtsSyncDrainer{
		handler: func(context.Context, int, *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error) {
			return &internalv1.FtsSyncDrainResponse{
				Claimed:      3,
				Acknowledged: 2,
				Released:     1,
				HasMore:      true,
			}, nil
		},
	}
	var logs bytes.Buffer
	worker := wiring.NewFtsSyncDrainWorker(wiring.FtsSyncDrainWorkerConfig{
		Drainer: drainer,
		Logger:  slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})

	job := &queue.Job[wiring.FtsSyncDrainArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1},
		Args: wiring.FtsSyncDrainArgs{
			ClaimLimit:       intPtr(25),
			RequestTimeoutMS: int64Ptr(1500),
		},
	}
	if err := worker.Work(context.Background(), job); err != nil {
		t.Fatalf("Work: %v", err)
	}
	reqs := drainer.requests()
	if len(reqs) != 1 || reqs[0].ClaimLimit == nil || *reqs[0].ClaimLimit != 25 ||
		reqs[0].RequestOptions == nil || reqs[0].RequestOptions.TimeoutMs == nil ||
		*reqs[0].RequestOptions.TimeoutMs != 1500 {
		t.Fatalf("drainer request = %v", reqs)
	}
	if !bytes.Contains(logs.Bytes(), []byte("fts sync drain completed")) ||
		!bytes.Contains(logs.Bytes(), []byte("has_more=true")) {
		t.Fatalf("completion log missing counters: %s", logs.String())
	}

	// Invalid arguments cancel the job before any RPC is sent.
	invalidJob := &queue.Job[wiring.FtsSyncDrainArgs]{
		Args: wiring.FtsSyncDrainArgs{ClaimLimit: intPtr(0)},
	}
	err := worker.Work(context.Background(), invalidJob)
	if !isRiverJobCancel(err) || !errors.Is(err, wiring.ErrInvalidFtsSyncDrainArgs) {
		t.Fatalf("invalid args Work error = %v, want JobCancel ErrInvalidFtsSyncDrainArgs", err)
	}
	if got := drainer.callCount(); got != 1 {
		t.Fatalf("invalid args called drainer: calls = %d, want 1 total", got)
	}

	// Missing drainer cancels permanently.
	noDrainer := wiring.NewFtsSyncDrainWorker(wiring.FtsSyncDrainWorkerConfig{})
	err = noDrainer.Work(context.Background(), &queue.Job[wiring.FtsSyncDrainArgs]{})
	if !isRiverJobCancel(err) || !errors.Is(err, wiring.ErrFtsSyncDrainerRequired) {
		t.Fatalf("nil drainer Work error = %v, want JobCancel ErrFtsSyncDrainerRequired", err)
	}

	// A pre-canceled context returns ctx.Err() without an RPC.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := worker.Work(ctx, &queue.Job[wiring.FtsSyncDrainArgs]{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Work error = %v, want context.Canceled", err)
	}
	if got := drainer.callCount(); got != 1 {
		t.Fatalf("canceled call reached drainer: calls = %d", got)
	}
}

func TestFtsSyncDrainWorkerErrorMappingAndRedaction(t *testing.T) {
	const secret = "TOP_SECRET_FTS_SECRET"
	rawMessage := "connection failed postgres://worker:" + secret +
		"@db.internal:5432/prod?pwd=" + secret + " Authorization: Bearer " + secret

	type mappingCase struct {
		code      codes.Code
		retryable bool
	}
	cases := []mappingCase{
		{code: codes.Unavailable, retryable: true},
		{code: codes.DeadlineExceeded, retryable: true},
		{code: codes.ResourceExhausted, retryable: true},
		{code: codes.Aborted, retryable: true},
		{code: codes.InvalidArgument, retryable: false},
		{code: codes.FailedPrecondition, retryable: false},
		{code: codes.Unimplemented, retryable: false},
		{code: codes.Canceled, retryable: false},
		{code: codes.Internal, retryable: false},
		{code: codes.Unknown, retryable: false},
	}
	for _, tc := range cases {
		t.Run(tc.code.String(), func(t *testing.T) {
			drainer := &fakeFtsSyncDrainer{
				handler: func(context.Context, int, *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error) {
					return nil, &workerclient.Error{
						Op:      "FtsSyncDrain",
						Code:    tc.code,
						Message: rawMessage,
					}
				},
			}
			var logs bytes.Buffer
			worker := wiring.NewFtsSyncDrainWorker(wiring.FtsSyncDrainWorkerConfig{
				Drainer: drainer,
				Logger:  slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
			})
			err := worker.Work(context.Background(), &queue.Job[wiring.FtsSyncDrainArgs]{})
			if err == nil {
				t.Fatal("Work succeeded, want mapped error")
			}
			var mapped *wiring.FtsSyncDrainError
			if !errors.As(err, &mapped) {
				t.Fatalf("error = %T (%v), want *wiring.FtsSyncDrainError", err, err)
			}
			if mapped.Code != tc.code || mapped.Retryable != tc.retryable {
				t.Fatalf("mapped error = %+v, want code=%s retryable=%v", mapped, tc.code, tc.retryable)
			}
			if got := isRiverJobCancel(err); got != !tc.retryable {
				t.Fatalf("JobCancel = %v, want %v for code %s", got, !tc.retryable, tc.code)
			}
			if tc.retryable && isRiverJobCancel(err) {
				t.Fatalf("retryable error was cancelled: %v", err)
			}
			if !tc.retryable && !isRiverJobCancel(err) {
				t.Fatalf("permanent error was not cancelled: %v", err)
			}
			if containsAny(err.Error(), secret) || containsAny(logs.String(), secret) {
				t.Fatalf("secret leaked into error or log: err=%q log=%q", err.Error(), logs.String())
			}
			if !containsAny(err.Error(), "***") {
				t.Fatalf("error message not redacted: %s", err.Error())
			}
		})
	}

	t.Run("context deadline from RPC is retryable", func(t *testing.T) {
		drainer := &fakeFtsSyncDrainer{
			handler: func(context.Context, int, *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error) {
				return nil, context.DeadlineExceeded
			},
		}
		worker := wiring.NewFtsSyncDrainWorker(wiring.FtsSyncDrainWorkerConfig{Drainer: drainer})
		err := worker.Work(context.Background(), &queue.Job[wiring.FtsSyncDrainArgs]{})
		if isRiverJobCancel(err) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("deadline error = %v, want retryable context.DeadlineExceeded", err)
		}
		var mapped *wiring.FtsSyncDrainError
		if !errors.As(err, &mapped) || mapped.Code != codes.DeadlineExceeded || !mapped.Retryable {
			t.Fatalf("mapped deadline error = %+v", mapped)
		}
	})

	t.Run("attempt context timeout propagates", func(t *testing.T) {
		started := make(chan struct{})
		drainer := &fakeFtsSyncDrainer{
			handler: func(ctx context.Context, _ int, _ *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error) {
				close(started)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}
		worker := wiring.NewFtsSyncDrainWorker(wiring.FtsSyncDrainWorkerConfig{Drainer: drainer})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		err := worker.Work(ctx, &queue.Job[wiring.FtsSyncDrainArgs]{})
		if !errors.Is(err, context.DeadlineExceeded) || isRiverJobCancel(err) {
			t.Fatalf("attempt timeout error = %v, want context.DeadlineExceeded", err)
		}
		select {
		case <-started:
		default:
			t.Fatal("drainer handler did not start")
		}
	})
}

func TestEnqueueFtsSyncDrainValidatesArgs(t *testing.T) {
	if _, err := wiring.EnqueueFtsSyncDrain(
		context.Background(),
		nil,
		wiring.FtsSyncDrainArgs{},
	); !errors.Is(err, wiring.ErrNilQueueClient) {
		t.Fatalf("nil client error = %v, want ErrNilQueueClient", err)
	}
}

func containsAny(value, secret string) bool {
	for i := 0; i+len(secret) <= len(value); i++ {
		if value[i:i+len(secret)] == secret {
			return true
		}
	}
	return false
}
