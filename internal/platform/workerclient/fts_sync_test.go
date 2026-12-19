package workerclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

type fakeConnectWorker struct {
	mu            sync.Mutex
	drainReqs     []*internalv1.FtsSyncDrainRequest
	statusReqs    []*internalv1.FtsSyncStatusRequest
	drainHandler  func(context.Context, *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error)
	statusHandler func(context.Context, *internalv1.FtsSyncStatusRequest) (*internalv1.FtsSyncStatusResponse, error)
}

func (f *fakeConnectWorker) handleDrain(
	ctx context.Context,
	req *connect.Request[internalv1.FtsSyncDrainRequest],
) (*connect.Response[internalv1.FtsSyncDrainResponse], error) {
	f.mu.Lock()
	f.drainReqs = append(f.drainReqs, proto.Clone(req.Msg).(*internalv1.FtsSyncDrainRequest))
	handler := f.drainHandler
	f.mu.Unlock()
	if handler == nil {
		return connect.NewResponse(wantFtsSyncDrainResponse()), nil
	}
	resp, err := handler(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(resp), nil
}

func (f *fakeConnectWorker) handleStatus(
	ctx context.Context,
	req *connect.Request[internalv1.FtsSyncStatusRequest],
) (*connect.Response[internalv1.FtsSyncStatusResponse], error) {
	f.mu.Lock()
	f.statusReqs = append(f.statusReqs, proto.Clone(req.Msg).(*internalv1.FtsSyncStatusRequest))
	handler := f.statusHandler
	f.mu.Unlock()
	if handler == nil {
		return connect.NewResponse(wantFtsSyncStatusResponse()), nil
	}
	resp, err := handler(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(resp), nil
}

func (f *fakeConnectWorker) setDrainHandler(
	handler func(context.Context, *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error),
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.drainHandler = handler
}

func (f *fakeConnectWorker) drainRequests() []*internalv1.FtsSyncDrainRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := make([]*internalv1.FtsSyncDrainRequest, len(f.drainReqs))
	for i, req := range f.drainReqs {
		copied[i] = proto.Clone(req).(*internalv1.FtsSyncDrainRequest)
	}
	return copied
}

func startFakeConnectWorker(t *testing.T) (*fakeConnectWorker, string) {
	t.Helper()
	fake := &fakeConnectWorker{}
	mux := http.NewServeMux()
	mux.Handle(
		"/lobehub.internal.v1.WorkerService/FtsSyncDrain",
		connect.NewUnaryHandler(
			"/lobehub.internal.v1.WorkerService/FtsSyncDrain",
			fake.handleDrain,
		),
	)
	mux.Handle(
		"/lobehub.internal.v1.WorkerService/FtsSyncStatus",
		connect.NewUnaryHandler(
			"/lobehub.internal.v1.WorkerService/FtsSyncStatus",
			fake.handleStatus,
		),
	)
	server := httptest.NewServer(h2c.NewHandler(mux, &http2.Server{}))
	t.Cleanup(server.Close)
	return fake, strings.TrimPrefix(server.URL, "http://")
}

func wantFtsSyncDrainResponse() *internalv1.FtsSyncDrainResponse {
	return &internalv1.FtsSyncDrainResponse{
		Claimed:      5,
		Acknowledged: 4,
		Released:     1,
		Failed:       1,
		Dead:         1,
		BulkBytes:    4096,
		BulkItems:    7,
		BulkRequests: 2,
		HasMore:      true,
	}
}

func wantFtsSyncStatusResponse() *internalv1.FtsSyncStatusResponse {
	oldest := int64(42)
	return &internalv1.FtsSyncStatusResponse{
		Ready:          false,
		ReadinessError: "alias missing",
		HasDeadLetters: true,
		Outbox: &internalv1.FtsOutboxStats{
			Dead:                  3,
			ExpiredLeases:         1,
			HighWaterRevision:     100,
			InFlight:              2,
			OldestActiveRevision:  &oldest,
			OldestReadyAgeSeconds: 12.5,
			Pending:               8,
			Ready:                 4,
			Retrying:              2,
			RevisionLag:           6,
			Entities: map[string]*internalv1.FtsOutboxEntityStats{
				"documents": {
					Dead:                  3,
					ExpiredLeases:         1,
					InFlight:              2,
					OldestReadyAgeSeconds: 0,
					Pending:               8,
					Ready:                 4,
					Retrying:              2,
				},
			},
		},
	}
}

func TestFtsSyncRPCsRoundTripAgainstFakeConnect(t *testing.T) {
	fake, addr := startFakeConnectWorker(t)
	client := newTestClient(t, addr, nil)

	req := &internalv1.FtsSyncDrainRequest{
		ClaimLimit:     ptrUint32(25),
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(2500)},
	}
	resp, err := client.FtsSyncDrain(context.Background(), req)
	if err != nil {
		t.Fatalf("FtsSyncDrain: %v", err)
	}
	if !proto.Equal(resp, wantFtsSyncDrainResponse()) {
		t.Fatalf("FtsSyncDrain response = %v, want %v", resp, wantFtsSyncDrainResponse())
	}
	gotReqs := fake.drainRequests()
	if len(gotReqs) != 1 || !proto.Equal(gotReqs[0], req) {
		t.Fatalf("FtsSyncDrain requests = %v, want [%v]", gotReqs, req)
	}

	statusReq := &internalv1.FtsSyncStatusRequest{
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(1500)},
	}
	statusResp, err := client.FtsSyncStatus(context.Background(), statusReq)
	if err != nil {
		t.Fatalf("FtsSyncStatus: %v", err)
	}
	if !proto.Equal(statusResp, wantFtsSyncStatusResponse()) {
		t.Fatalf("FtsSyncStatus response = %v, want %v", statusResp, wantFtsSyncStatusResponse())
	}

	for name, call := range map[string]func() error{
		"FtsSyncDrain": func() error {
			_, err := client.FtsSyncDrain(context.Background(), nil)
			return err
		},
		"FtsSyncStatus": func() error {
			_, err := client.FtsSyncStatus(context.Background(), nil)
			return err
		},
	} {
		err := call()
		if !errors.Is(err, ErrInvalidArgument) || Code(err) != codes.InvalidArgument {
			t.Fatalf("%s(nil) error = %v, want InvalidArgument", name, err)
		}
	}
	if got := len(fake.drainRequests()); got != 1 {
		t.Fatalf("nil request reached fake Connect server: drain calls = %d", got)
	}
}

func TestFtsSyncDrainTimeoutAndCancellation(t *testing.T) {
	fake, addr := startFakeConnectWorker(t)
	fake.setDrainHandler(func(ctx context.Context, _ *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error) {
		<-ctx.Done()
		return nil, connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
	})
	client := newTestClient(t, addr, func(cfg *Config) {
		cfg.DefaultTimeout = 50 * time.Millisecond
	})

	start := time.Now()
	_, err := client.FtsSyncDrain(context.Background(), &internalv1.FtsSyncDrainRequest{})
	elapsed := time.Since(start)
	var wcErr *Error
	if !errors.As(err, &wcErr) {
		t.Fatalf("FtsSyncDrain error = %T (%v), want *Error", err, err)
	}
	if wcErr.Op != opFtsSyncDrain || wcErr.Code != codes.DeadlineExceeded ||
		!errors.Is(err, ErrDeadlineExceeded) || !wcErr.Retryable() {
		t.Fatalf("timeout error = %+v", wcErr)
	}
	if elapsed > time.Second {
		t.Fatalf("FtsSyncDrain timed out after %s, want ~50ms", elapsed)
	}
	if calls := len(fake.drainRequests()); calls != 1 {
		t.Fatalf("server calls = %d, want 1", calls)
	}

	// Per-call timeout overrides the default when the caller has no deadline.
	_, err = client.FtsSyncDrain(
		context.Background(),
		&internalv1.FtsSyncDrainRequest{},
		WithTimeout(25*time.Millisecond),
	)
	if Code(err) != codes.DeadlineExceeded {
		t.Fatalf("WithTimeout error = %v, want DeadlineExceeded", err)
	}
}

func TestFtsSyncErrorMappingAndSecretRedaction(t *testing.T) {
	fake, addr := startFakeConnectWorker(t)
	client := newTestClient(t, addr, nil)

	const (
		secretPassword = "TOP_SECRET_PASSWORD_VALUE"
		secretAPIKey   = "TOP_SECRET_API_KEY_VALUE"
		secretToken    = "TOP_SECRET_BEARER_VALUE"
	)
	fake.setDrainHandler(func(context.Context, *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error) {
		message := "dial postgres://worker:" + secretPassword +
			"@db.internal:5432/prod?db_pwd=" + secretPassword +
			"&api_key=" + secretAPIKey +
			" Authorization: Bearer " + secretToken
		return nil, connect.NewError(connect.CodeUnavailable, errors.New(message))
	})
	_, err := client.FtsSyncDrain(context.Background(), &internalv1.FtsSyncDrainRequest{})
	if err == nil {
		t.Fatal("FtsSyncDrain succeeded, want Unavailable")
	}
	if Code(err) != codes.Unavailable || !errors.Is(err, ErrUnavailable) || !Retryable(err) {
		t.Fatalf("Unavailable error = %v (code=%s)", err, Code(err))
	}
	for _, secret := range []string{secretPassword, secretAPIKey, secretToken} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked secret %q: %s", secret, err.Error())
		}
		var wcErr *Error
		if errors.As(err, &wcErr) && strings.Contains(wcErr.Message, secret) {
			t.Fatalf("Error.Message leaked secret %q: %s", secret, wcErr.Message)
		}
	}
	if !strings.Contains(err.Error(), "postgres://***@") || !strings.Contains(err.Error(), "db_pwd=***") {
		t.Fatalf("error was not redacted as expected: %s", err.Error())
	}

	cases := []struct {
		name      string
		code      connect.Code
		wantCode  codes.Code
		retryable bool
		sentinel  error
	}{
		{name: "FailedPrecondition", code: connect.CodeFailedPrecondition, wantCode: codes.FailedPrecondition},
		{name: "InvalidArgument", code: connect.CodeInvalidArgument, wantCode: codes.InvalidArgument, sentinel: ErrInvalidArgument},
		{name: "ResourceExhausted", code: connect.CodeResourceExhausted, wantCode: codes.ResourceExhausted, sentinel: ErrResourceExhausted},
		{name: "Unimplemented", code: connect.CodeUnimplemented, wantCode: codes.Unimplemented, sentinel: ErrUnimplemented},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake.setDrainHandler(func(context.Context, *internalv1.FtsSyncDrainRequest) (*internalv1.FtsSyncDrainResponse, error) {
				return nil, connect.NewError(tc.code, errors.New("mapped failure"))
			})
			_, err := client.FtsSyncDrain(context.Background(), &internalv1.FtsSyncDrainRequest{})
			if Code(err) != tc.wantCode {
				t.Fatalf("Code(err) = %s, want %s (%v)", Code(err), tc.wantCode, err)
			}
			if tc.sentinel != nil && !errors.Is(err, tc.sentinel) {
				t.Fatalf("errors.Is(%v, %v) = false", err, tc.sentinel)
			}
			if Retryable(err) != tc.retryable {
				t.Fatalf("Retryable(err) = %v, want %v", Retryable(err), tc.retryable)
			}
			var wcErr *Error
			if !errors.As(err, &wcErr) || wcErr.Op != opFtsSyncDrain {
				t.Fatalf("error = %T (%v), want *Error Op=FtsSyncDrain", err, err)
			}
		})
	}
}

func TestFtsSyncConnectionErrorDoesNotLeakTargetCredentials(t *testing.T) {
	// A non-routable dial target with embedded credentials must never appear
	// verbatim in the surfaced connection error.
	const secret = "TOP_SECRET_CONNECTION_PASSWORD"
	client, err := New(Config{
		Addr:           "user:" + secret + "@127.0.0.1:1",
		DefaultTimeout: 300 * time.Millisecond,
	})
	if err != nil {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("New leaked secret: %v", err)
		}
		return
	}
	t.Cleanup(func() { _ = client.Close() })

	_, callErr := client.FtsSyncDrain(context.Background(), &internalv1.FtsSyncDrainRequest{})
	if callErr == nil {
		t.Fatal("FtsSyncDrain to closed port succeeded")
	}
	if strings.Contains(callErr.Error(), secret) {
		t.Fatalf("connection error leaked secret: %v", callErr)
	}
	var wcErr *Error
	if errors.As(callErr, &wcErr) && strings.Contains(wcErr.Message, secret) {
		t.Fatalf("Error.Message leaked secret: %v", wcErr)
	}
}
