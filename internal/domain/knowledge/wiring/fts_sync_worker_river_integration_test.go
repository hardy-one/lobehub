package wiring_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
)

const ftsSyncDrainProcedure = "/lobehub.internal.v1.WorkerService/FtsSyncDrain"

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type fakeFtsSyncConnectServer struct {
	mu      sync.Mutex
	calls   int
	reqs    []*internalv1.FtsSyncDrainRequest
	handler func(ctx context.Context, call int, req *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error)
}

func (f *fakeFtsSyncConnectServer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeFtsSyncConnectServer) requests() []*internalv1.FtsSyncDrainRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*internalv1.FtsSyncDrainRequest(nil), f.reqs...)
}

func startFakeFtsSyncConnectServer(
	t *testing.T,
	handler func(ctx context.Context, call int, req *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error),
) (*fakeFtsSyncConnectServer, string) {
	t.Helper()
	fake := &fakeFtsSyncConnectServer{handler: handler}
	mux := http.NewServeMux()
	mux.Handle(
		ftsSyncDrainProcedure,
		connect.NewUnaryHandler(
			ftsSyncDrainProcedure,
			func(ctx context.Context, req *connect.Request[internalv1.FtsSyncDrainRequest]) (*connect.Response[internalv1.FtsSyncDrainResponse], error) {
				fake.mu.Lock()
				fake.calls++
				call := fake.calls
				fake.reqs = append(fake.reqs, req.Msg)
				h := fake.handler
				fake.mu.Unlock()
				resp, err := h(ctx, call, req.Msg)
				if err != nil {
					return nil, err
				}
				return connect.NewResponse(resp), nil
			},
		),
	)
	server := httptest.NewServer(h2c.NewHandler(mux, &http2.Server{}))
	t.Cleanup(server.Close)
	return fake, strings.TrimPrefix(server.URL, "http://")
}

func resetWiringRiver(t *testing.T) {
	t.Helper()
	for _, statement := range []string{
		"TRUNCATE TABLE river_job RESTART IDENTITY",
		"TRUNCATE TABLE river_notification RESTART IDENTITY",
		"DELETE FROM river_queue",
		"DELETE FROM river_leader",
	} {
		if _, err := testDB.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("reset River state (%s): %v", statement, err)
		}
	}
}

func newWiringRiverClient(
	t *testing.T,
	pool *pgxpool.Pool,
	workers *queue.Workers,
) *queue.Client {
	t.Helper()
	client, err := queue.New(queue.Config{
		Pool:              pool,
		Queues:            map[string]queue.QueueConfig{queue.QueueDefault: {MaxWorkers: 1}},
		Workers:           workers,
		Logger:            slog.New(slog.NewTextHandler(&safeBuffer{}, nil)),
		JobTimeout:        5 * time.Second,
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 25 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("queue.New: %v", err)
	}
	if err := client.Start(context.Background()); err != nil {
		t.Fatalf("queue start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Stop(stopCtx); err != nil {
			t.Errorf("queue stop: %v", err)
		}
	})
	return client
}

type riverJobState struct {
	State       string
	Attempt     int
	MaxAttempts int
	ErrorsCount int
	ErrorsText  string
	Finalized   bool
}

func fetchWiringRiverJob(ctx context.Context, t *testing.T, id int64) (riverJobState, error) {
	t.Helper()
	var job riverJobState
	err := testDB.QueryRowContext(ctx, `
		SELECT state::text, attempt, max_attempts,
		       COALESCE(array_length(errors, 1), 0), COALESCE(errors::text, ''),
		       finalized_at IS NOT NULL
		FROM river_job WHERE id = $1`, id,
	).Scan(&job.State, &job.Attempt, &job.MaxAttempts, &job.ErrorsCount, &job.ErrorsText, &job.Finalized)
	return job, err
}

func waitForWiringRiverJob(
	ctx context.Context,
	t *testing.T,
	id int64,
	predicate func(riverJobState) bool,
) riverJobState {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var last riverJobState
	for {
		job, err := fetchWiringRiverJob(ctx, t, id)
		switch {
		case err == nil:
			last = job
			if predicate(job) {
				return job
			}
		case !errors.Is(err, sql.ErrNoRows):
			t.Fatalf("fetch river job %d: %v", id, err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for river job %d; last=%+v", id, last)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("context done waiting for river job %d: %v; last=%+v", id, ctx.Err(), last)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func openWiringTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), testDSN)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newWiringWorkerClient(t *testing.T, addr string, defaultTimeout time.Duration) *workerclient.Client {
	t.Helper()
	client, err := workerclient.New(workerclient.Config{
		Addr:           addr,
		DefaultTimeout: defaultTimeout,
	})
	if err != nil {
		t.Fatalf("workerclient.New: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("workerclient.Close: %v", err)
		}
	})
	return client
}

func TestFtsSyncDrainWorkerRiverSuccessThroughFakeConnect(t *testing.T) {
	resetWiringRiver(t)
	ctx := testContext(t)
	pool := openWiringTestPool(t)

	fake, addr := startFakeFtsSyncConnectServer(t, func(
		_ context.Context,
		_ int,
		_ *internalv1.FtsSyncDrainRequest,
	) (*internalv1.FtsSyncDrainResponse, error) {
		return &internalv1.FtsSyncDrainResponse{
			Claimed:      4,
			Acknowledged: 3,
			Released:     1,
			BulkBytes:    2048,
			BulkItems:    4,
			BulkRequests: 1,
			HasMore:      true,
		}, nil
	})
	wc := newWiringWorkerClient(t, addr, 2*time.Second)
	workers := queue.NewWorkers()
	if _, err := wiring.RegisterFtsSyncDrainWorker(workers, wiring.FtsSyncDrainWorkerConfig{
		Drainer: wc,
		Timeout: 2 * time.Second,
	}); err != nil {
		t.Fatalf("RegisterFtsSyncDrainWorker: %v", err)
	}
	client := newWiringRiverClient(t, pool, workers)

	if _, err := wiring.EnqueueFtsSyncDrain(ctx, client, wiring.FtsSyncDrainArgs{
		ClaimLimit: intPtr(0),
	}); !errors.Is(err, wiring.ErrInvalidFtsSyncDrainArgs) {
		t.Fatalf("invalid enqueue error = %v, want ErrInvalidFtsSyncDrainArgs", err)
	}

	inserted, err := wiring.EnqueueFtsSyncDrain(ctx, client, wiring.FtsSyncDrainArgs{
		ClaimLimit:       intPtr(25),
		RequestTimeoutMS: int64Ptr(1500),
	})
	if err != nil {
		t.Fatalf("EnqueueFtsSyncDrain: %v", err)
	}
	job := waitForWiringRiverJob(ctx, t, inserted.JobID, func(job riverJobState) bool {
		return job.State == string(queue.JobStateCompleted)
	})
	if job.Attempt != 1 || job.MaxAttempts != wiring.DefaultFtsSyncDrainMaxAttempts || !job.Finalized {
		t.Fatalf("completed job = %+v", job)
	}
	reqs := fake.requests()
	if len(reqs) != 1 {
		t.Fatalf("fake Connect calls = %d, want 1", len(reqs))
	}
	if reqs[0].ClaimLimit == nil || *reqs[0].ClaimLimit != 25 ||
		reqs[0].RequestOptions == nil || reqs[0].RequestOptions.TimeoutMs == nil ||
		*reqs[0].RequestOptions.TimeoutMs != 1500 {
		t.Fatalf("fake Connect request = %v", reqs[0])
	}
	t.Logf("[fts-worker-river] job %d completed attempt=%d max_attempts=%d; Connect received claim_limit=25 timeout_ms=1500",
		inserted.JobID, job.Attempt, job.MaxAttempts)
}

func TestFtsSyncDrainWorkerRiverRetriesTransientFailure(t *testing.T) {
	resetWiringRiver(t)
	ctx := testContext(t)
	pool := openWiringTestPool(t)

	fake, addr := startFakeFtsSyncConnectServer(t, func(
		_ context.Context,
		call int,
		_ *internalv1.FtsSyncDrainRequest,
	) (*internalv1.FtsSyncDrainResponse, error) {
		if call == 1 {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("elasticsearch unavailable"))
		}
		return &internalv1.FtsSyncDrainResponse{Claimed: 1, Acknowledged: 1}, nil
	})
	wc := newWiringWorkerClient(t, addr, 2*time.Second)
	workers := queue.NewWorkers()
	if _, err := wiring.RegisterFtsSyncDrainWorker(workers, wiring.FtsSyncDrainWorkerConfig{
		Drainer:          wc,
		Timeout:          2 * time.Second,
		RetryBackoffBase: 30 * time.Millisecond,
		RetryBackoffCap:  80 * time.Millisecond,
	}); err != nil {
		t.Fatalf("RegisterFtsSyncDrainWorker: %v", err)
	}
	client := newWiringRiverClient(t, pool, workers)

	inserted, err := wiring.EnqueueFtsSyncDrain(ctx, client, wiring.FtsSyncDrainArgs{})
	if err != nil {
		t.Fatalf("EnqueueFtsSyncDrain: %v", err)
	}
	job := waitForWiringRiverJob(ctx, t, inserted.JobID, func(job riverJobState) bool {
		return job.State == string(queue.JobStateCompleted)
	})
	if job.Attempt != 2 || job.ErrorsCount != 1 {
		t.Fatalf("retried job = %+v, want attempt=2 errors=1", job)
	}
	if !strings.Contains(job.ErrorsText, "Unavailable") || !strings.Contains(job.ErrorsText, "elasticsearch unavailable") {
		t.Fatalf("retry errors = %s, want sanitized Unavailable detail", job.ErrorsText)
	}
	if fake.count() != 2 {
		t.Fatalf("fake Connect calls = %d, want 2", fake.count())
	}
	t.Logf("[fts-worker-river] transient Unavailable retried once; job %d completed attempt=%d errors=%d",
		inserted.JobID, job.Attempt, job.ErrorsCount)
}

func TestFtsSyncDrainWorkerRiverTimeoutRetries(t *testing.T) {
	resetWiringRiver(t)
	ctx := testContext(t)
	pool := openWiringTestPool(t)

	fake, addr := startFakeFtsSyncConnectServer(t, func(
		rpcCtx context.Context,
		call int,
		_ *internalv1.FtsSyncDrainRequest,
	) (*internalv1.FtsSyncDrainResponse, error) {
		if call == 1 {
			<-rpcCtx.Done()
			return nil, rpcCtx.Err()
		}
		return &internalv1.FtsSyncDrainResponse{Claimed: 1, Acknowledged: 1}, nil
	})
	wc := newWiringWorkerClient(t, addr, 2*time.Second)
	workers := queue.NewWorkers()
	if _, err := wiring.RegisterFtsSyncDrainWorker(workers, wiring.FtsSyncDrainWorkerConfig{
		Drainer:          wc,
		Timeout:          80 * time.Millisecond,
		RetryBackoffBase: 30 * time.Millisecond,
		RetryBackoffCap:  80 * time.Millisecond,
	}); err != nil {
		t.Fatalf("RegisterFtsSyncDrainWorker: %v", err)
	}
	client := newWiringRiverClient(t, pool, workers)

	inserted, err := wiring.EnqueueFtsSyncDrain(ctx, client, wiring.FtsSyncDrainArgs{})
	if err != nil {
		t.Fatalf("EnqueueFtsSyncDrain: %v", err)
	}
	job := waitForWiringRiverJob(ctx, t, inserted.JobID, func(job riverJobState) bool {
		return job.State == string(queue.JobStateCompleted)
	})
	if job.Attempt != 2 || job.ErrorsCount != 1 {
		t.Fatalf("timeout retried job = %+v, want attempt=2 errors=1", job)
	}
	if !strings.Contains(strings.ToLower(job.ErrorsText), "deadline") {
		t.Fatalf("timeout errors = %s, want deadline exceeded", job.ErrorsText)
	}
	if fake.count() != 2 {
		t.Fatalf("fake Connect calls = %d, want 2", fake.count())
	}
	t.Logf("[fts-worker-river] 80ms attempt timeout retried; job %d completed attempt=%d errors=%d",
		inserted.JobID, job.Attempt, job.ErrorsCount)
}

func TestFtsSyncDrainWorkerRiverPermanentFailureCancelsAndRedacts(t *testing.T) {
	resetWiringRiver(t)
	ctx := testContext(t)
	pool := openWiringTestPool(t)

	const (
		secretPassword = "TOP_SECRET_RIVER_PG_VALUE"
		secretAPIKey   = "TOP_SECRET_RIVER_API_KEY"
		secretToken    = "TOP_SECRET_RIVER_BEARER"
	)
	var logs safeBuffer
	fake, addr := startFakeFtsSyncConnectServer(t, func(
		context.Context,
		int,
		*internalv1.FtsSyncDrainRequest,
	) (*internalv1.FtsSyncDrainResponse, error) {
		message := "misconfigured worker postgres://worker:" + secretPassword +
			"@db.internal:5432/prod?pwd=" + secretPassword +
			"&api_key=" + secretAPIKey +
			" Authorization: Bearer " + secretToken
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(message))
	})
	wc := newWiringWorkerClient(t, addr, 2*time.Second)
	workers := queue.NewWorkers()
	if _, err := wiring.RegisterFtsSyncDrainWorker(workers, wiring.FtsSyncDrainWorkerConfig{
		Drainer: wc,
		Logger:  slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}); err != nil {
		t.Fatalf("RegisterFtsSyncDrainWorker: %v", err)
	}
	client := newWiringRiverClient(t, pool, workers)

	inserted, err := wiring.EnqueueFtsSyncDrain(ctx, client, wiring.FtsSyncDrainArgs{})
	if err != nil {
		t.Fatalf("EnqueueFtsSyncDrain: %v", err)
	}
	job := waitForWiringRiverJob(ctx, t, inserted.JobID, func(job riverJobState) bool {
		return job.State == string(queue.JobStateCancelled)
	})
	if job.Attempt != 1 || fake.count() != 1 {
		t.Fatalf("permanent failure job = %+v calls=%d, want attempt=1 calls=1", job, fake.count())
	}
	if !strings.Contains(job.ErrorsText, "FailedPrecondition") || !strings.Contains(job.ErrorsText, "***") {
		t.Fatalf("permanent failure errors = %s, want code and redaction marker", job.ErrorsText)
	}
	for _, secret := range []string{secretPassword, secretAPIKey, secretToken} {
		if strings.Contains(job.ErrorsText, secret) {
			t.Fatalf("river_job.errors leaked secret %q: %s", secret, job.ErrorsText)
		}
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("worker log leaked secret %q: %s", secret, logs.String())
		}
	}

	// Invalid args inserted directly skip validation in EnqueueFtsSyncDrain,
	// are cancelled by the worker without an RPC, and do not consume attempts.
	invalid, err := client.Enqueue(ctx, wiring.FtsSyncDrainArgs{ClaimLimit: intPtr(0)}, nil)
	if err != nil {
		t.Fatalf("enqueue invalid args: %v", err)
	}
	invalidJob := waitForWiringRiverJob(ctx, t, invalid.JobID, func(job riverJobState) bool {
		return job.State == string(queue.JobStateCancelled)
	})
	if invalidJob.Attempt != 1 || fake.count() != 1 {
		t.Fatalf("invalid args job = %+v calls=%d, want attempt=1 calls unchanged", invalidJob, fake.count())
	}
	if !strings.Contains(invalidJob.ErrorsText, "claim_limit must be between 1 and 100") {
		t.Fatalf("invalid args job errors = %s", invalidJob.ErrorsText)
	}
	t.Logf("[fts-worker-river] permanent FailedPrecondition cancelled at attempt=1; secrets redacted in river_job.errors and logs")
}

func TestFtsSyncDrainWorkerRiverRetryBudgetExhausted(t *testing.T) {
	resetWiringRiver(t)
	ctx := testContext(t)
	pool := openWiringTestPool(t)

	fake, addr := startFakeFtsSyncConnectServer(t, func(
		context.Context,
		int,
		*internalv1.FtsSyncDrainRequest,
	) (*internalv1.FtsSyncDrainResponse, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("still unavailable"))
	})
	wc := newWiringWorkerClient(t, addr, 2*time.Second)
	workers := queue.NewWorkers()
	if _, err := wiring.RegisterFtsSyncDrainWorker(workers, wiring.FtsSyncDrainWorkerConfig{
		Drainer:          wc,
		RetryBackoffBase: 25 * time.Millisecond,
		RetryBackoffCap:  50 * time.Millisecond,
	}); err != nil {
		t.Fatalf("RegisterFtsSyncDrainWorker: %v", err)
	}
	client := newWiringRiverClient(t, pool, workers)

	inserted, err := wiring.EnqueueFtsSyncDrain(
		ctx,
		client,
		wiring.FtsSyncDrainArgs{},
		&queue.InsertOpts{MaxAttempts: 2},
	)
	if err != nil {
		t.Fatalf("EnqueueFtsSyncDrain: %v", err)
	}
	job := waitForWiringRiverJob(ctx, t, inserted.JobID, func(job riverJobState) bool {
		return job.State == string(queue.JobStateDiscarded)
	})
	if job.Attempt != 2 || job.MaxAttempts != 2 || job.ErrorsCount != 2 || fake.count() != 2 {
		t.Fatalf("discarded job = %+v calls=%d, want attempt=2 max=2 errors=2 calls=2", job, fake.count())
	}
	t.Logf("[fts-worker-river] persistent Unavailable discarded after max_attempts=%d attempts=%d",
		job.MaxAttempts, job.Attempt)
}
