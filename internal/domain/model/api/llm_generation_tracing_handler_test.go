package api_test

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/types/known/structpb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/model/api"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type recordFeedbackCall struct {
	userID      string
	workspaceID string
	tracingID   string
	params      tracing.FeedbackParams
}

type findTracingCall struct {
	userID      string
	workspaceID string
	tracingID   string
}

type listRecentCall struct {
	userID      string
	workspaceID string
	limit       int
}

type fakeService struct {
	calls       []recordFeedbackCall
	err         error
	findRecord  *tracing.Record
	findErr     error
	findCalls   []findTracingCall
	listRecords []tracing.Record
	listErr     error
	listCalls   []listRecentCall
}

func (f *fakeService) RecordFeedback(
	_ context.Context,
	userID string,
	workspaceID string,
	tracingID string,
	params tracing.FeedbackParams,
) error {
	f.calls = append(f.calls, recordFeedbackCall{
		userID:      userID,
		workspaceID: workspaceID,
		tracingID:   tracingID,
		params:      params,
	})
	return f.err
}

func (f *fakeService) FindByID(
	_ context.Context,
	userID string,
	workspaceID string,
	tracingID string,
) (*tracing.Record, error) {
	f.findCalls = append(f.findCalls, findTracingCall{
		userID:      userID,
		workspaceID: workspaceID,
		tracingID:   tracingID,
	})
	return f.findRecord, f.findErr
}

func (f *fakeService) ListRecent(
	_ context.Context,
	userID string,
	workspaceID string,
	limit int,
) ([]tracing.Record, error) {
	f.listCalls = append(f.listCalls, listRecentCall{
		userID:      userID,
		workspaceID: workspaceID,
		limit:       limit,
	})
	return f.listRecords, f.listErr
}

type fakeRepository struct {
	updated bool
	err     error

	findResult *tracing.Record
	findErr    error
	findScope  tracing.Scope
	findID     string

	listResult []tracing.Record
	listErr    error
	listScope  tracing.Scope
	listLimit  int
}

func (f *fakeRepository) InsertTracing(context.Context, tracing.Record) (tracing.InsertedTracing, error) {
	return tracing.InsertedTracing{}, nil
}

func (f *fakeRepository) UpdateTracingStorage(context.Context, string, tracing.StorageUpdate) (int64, error) {
	return 0, nil
}

func (f *fakeRepository) UpdateTracingFeedback(context.Context, tracing.Scope, string, tracing.FeedbackUpdate) (bool, error) {
	return f.updated, f.err
}

func (f *fakeRepository) FindTracingByID(_ context.Context, scope tracing.Scope, id string) (*tracing.Record, error) {
	f.findScope = scope
	f.findID = id
	return f.findResult, f.findErr
}

func (f *fakeRepository) ListRecentTracing(_ context.Context, scope tracing.Scope, limit int) ([]tracing.Record, error) {
	f.listScope = scope
	f.listLimit = limit
	return f.listResult, f.listErr
}

func testActor(t *testing.T, userID, workspaceID string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func newH2CClient(t *testing.T) *http.Client {
	t.Helper()
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

type testServer struct {
	url    string
	client modelv1connect.LLMGenerationTracingServiceClient
	h2c    *http.Client
}

func startServer(t *testing.T, svc api.Service, actor *kernel.ActorContext, opts ...connect.ClientOption) testServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewLLMGenerationTracingHandler(svc).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newH2CClient(t)
	client := modelv1connect.NewLLMGenerationTracingServiceClient(httpClient, server.URL, opts...)
	return testServer{url: server.URL, client: client, h2c: httpClient}
}

func withRequestHeaders(headers map[string]string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(
		func(next connect.UnaryFunc) connect.UnaryFunc {
			return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
				for key, value := range headers {
					req.Header().Set(key, value)
				}
				return next(ctx, req)
			}
		},
	))
}

func requireCode(t *testing.T, err error, want connect.Code) *connect.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Connect error %s, got nil", want)
	}
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		t.Fatalf("expected *connect.Error, got %T: %v", err, err)
	}
	if connectErr.Code() != want {
		t.Fatalf("code = %s, want %s (message: %q)", connectErr.Code(), want, connectErr.Message())
	}
	return connectErr
}

func float64Ptr(value float64) *float64 {
	return &value
}

func TestLLMGenerationTracingRecordFeedbackRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const tracingID = "00000000-0000-4000-8000-000000000001"
	fake := &fakeService{}
	actor := testActor(t, "user_1", "ws_1")
	server := startServer(t, fake, actor)

	data, err := structpb.NewStruct(map[string]any{
		"accepted_text": "hello",
		"count":         2,
	})
	if err != nil {
		t.Fatalf("NewStruct: %v", err)
	}
	resp, err := server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
		TracingId: tracingID,
		Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
		Source:    "explicit_thumbs",
		Score:     float64Ptr(0.75),
		Data:      data,
	}))
	if err != nil {
		t.Fatalf("RecordFeedback: %v", err)
	}
	if !resp.Msg.GetOk() {
		t.Fatalf("ok = false, want true")
	}
	if len(fake.calls) != 1 {
		t.Fatalf("service calls = %d, want 1", len(fake.calls))
	}
	call := fake.calls[0]
	if call.userID != "user_1" || call.workspaceID != "ws_1" || call.tracingID != tracingID {
		t.Fatalf("identity/scope = (%q, %q, %q)", call.userID, call.workspaceID, call.tracingID)
	}
	if call.params.Signal != tracing.FeedbackSignalPositive ||
		call.params.Source != "explicit_thumbs" ||
		call.params.Score == nil || *call.params.Score != "0.75" {
		t.Fatalf("params = %+v", call.params)
	}
	if call.params.Data == nil || call.params.Data["accepted_text"] != "hello" ||
		call.params.Data["count"] != float64(2) {
		t.Fatalf("data = %#v", call.params.Data)
	}

	t.Run("all signals and boundary scores map", func(t *testing.T) {
		signalCases := []struct {
			proto modelv1.FeedbackSignal
			want  tracing.FeedbackSignal
		}{
			{modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE, tracing.FeedbackSignalPositive},
			{modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEGATIVE, tracing.FeedbackSignalNegative},
			{modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEUTRAL, tracing.FeedbackSignalNeutral},
		}
		for _, tc := range signalCases {
			fake.calls = nil
			_, err := server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    tc.proto,
				Source:    "manual_edit",
			}))
			if err != nil {
				t.Fatalf("RecordFeedback(%s): %v", tc.proto, err)
			}
			if fake.calls[0].params.Signal != tc.want {
				t.Fatalf("signal = %s, want %s", fake.calls[0].params.Signal, tc.want)
			}
		}
		for _, score := range []float64{-1, 1} {
			fake.calls = nil
			_, err := server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEUTRAL,
				Source:    "manual_edit",
				Score:     float64Ptr(score),
			}))
			if err != nil {
				t.Fatalf("RecordFeedback(score %v): %v", score, err)
			}
			if fake.calls[0].params.Score == nil {
				t.Fatalf("score %v mapped to nil", score)
			}
		}
	})

	t.Run("omitted versus explicit empty data and score", func(t *testing.T) {
		fake.calls = nil
		_, err := server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: tracingID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEGATIVE,
			Source:    "explicit_thumbs",
		}))
		if err != nil {
			t.Fatalf("RecordFeedback(omitted data): %v", err)
		}
		if fake.calls[0].params.Data != nil {
			t.Fatalf("omitted data = %#v, want nil", fake.calls[0].params.Data)
		}
		if fake.calls[0].params.Score != nil {
			t.Fatalf("omitted score = %q, want nil", *fake.calls[0].params.Score)
		}

		fake.calls = nil
		_, err = server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: tracingID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEUTRAL,
			Source:    "explicit_thumbs",
			Data:      &structpb.Struct{},
		}))
		if err != nil {
			t.Fatalf("RecordFeedback(empty data): %v", err)
		}
		if fake.calls[0].params.Data == nil || len(fake.calls[0].params.Data) != 0 {
			t.Fatalf("explicit empty data = %#v, want non-nil empty map", fake.calls[0].params.Data)
		}
	})

	t.Run("personal actor workspace passes empty scope", func(t *testing.T) {
		personalServer := startServer(t, fake, testActor(t, "user_1", ""))
		fake.calls = nil
		if _, err := personalServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: tracingID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
		})); err != nil {
			t.Fatalf("RecordFeedback personal: %v", err)
		}
		if fake.calls[0].userID != "user_1" || fake.calls[0].workspaceID != "" {
			t.Fatalf("personal identity = (%q, %q)", fake.calls[0].userID, fake.calls[0].workspaceID)
		}
	})

	t.Run("spoofed headers cannot override actor identity", func(t *testing.T) {
		spoofServer := startServer(t, fake, actor, withRequestHeaders(map[string]string{
			"X-User-Id":      "user_other",
			"X-Workspace-Id": "ws_other",
		}))
		fake.calls = nil
		if _, err := spoofServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: tracingID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
		})); err != nil {
			t.Fatalf("RecordFeedback spoofed: %v", err)
		}
		if fake.calls[0].userID != "user_1" || fake.calls[0].workspaceID != "ws_1" {
			t.Fatalf("spoofed headers changed identity to (%q, %q)", fake.calls[0].userID, fake.calls[0].workspaceID)
		}
	})
}

func TestLLMGenerationTracingRecordFeedbackProtoJSONRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fake := &fakeService{}
	server := startServer(t, fake, testActor(t, "user_json", "ws_json"), connect.WithProtoJSON())
	rawReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		server.url+"/"+modelv1connect.LLMGenerationTracingServiceName+"/RecordFeedback",
		strings.NewReader(`{"tracingId":"00000000-0000-4000-8000-000000000002","signal":"FEEDBACK_SIGNAL_NEGATIVE","source":"manual_edit","score":-0.5,"data":{"retry":1}}`))
	if err != nil {
		t.Fatalf("new raw request: %v", err)
	}
	rawReq.Header.Set("Content-Type", "application/json")
	rawReq.Header.Set("Connect-Protocol-Version", "1")
	rawResp, err := server.h2c.Do(rawReq)
	if err != nil {
		t.Fatalf("raw JSON request: %v", err)
	}
	defer rawResp.Body.Close()
	body, err := io.ReadAll(rawResp.Body)
	if err != nil {
		t.Fatalf("read raw response: %v", err)
	}
	if rawResp.StatusCode != http.StatusOK {
		t.Fatalf("raw status = %d body=%s", rawResp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("raw response = %s, want ok true", body)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("service calls = %d, want 1", len(fake.calls))
	}
	call := fake.calls[0]
	if call.params.Signal != tracing.FeedbackSignalNegative || call.params.Source != "manual_edit" ||
		call.params.Score == nil || *call.params.Score != "-0.5" {
		t.Fatalf("JSON params = %+v", call.params)
	}
	if call.params.Data == nil || call.params.Data["retry"] != float64(1) {
		t.Fatalf("JSON data = %#v", call.params.Data)
	}
}

func TestLLMGenerationTracingRecordFeedbackUnauthenticated(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req := &modelv1.RecordFeedbackRequest{
		TracingId: "00000000-0000-4000-8000-000000000001",
		Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
		Source:    "explicit_thumbs",
	}

	t.Run("no actor in context", func(t *testing.T) {
		fake := &fakeService{}
		server := startServer(t, fake, nil)
		_, err := server.client.RecordFeedback(ctx, connect.NewRequest(req))
		connectErr := requireCode(t, err, connect.CodeUnauthenticated)
		if connectErr.Message() != "authentication required" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		if len(fake.calls) != 0 {
			t.Fatalf("service called without actor: %+v", fake.calls)
		}
	})

	t.Run("anonymous principal actor", func(t *testing.T) {
		fake := &fakeService{}
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startServer(t, fake, anonymous)
		_, err = server.client.RecordFeedback(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeUnauthenticated)
		if len(fake.calls) != 0 {
			t.Fatalf("service called for anonymous actor: %+v", fake.calls)
		}
	})

	t.Run("webhook principal has no user id", func(t *testing.T) {
		fake := &fakeService{}
		principal, err := kernel.NewWebhookPrincipal()
		if err != nil {
			t.Fatalf("NewWebhookPrincipal: %v", err)
		}
		webhook, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startServer(t, fake, webhook)
		_, err = server.client.RecordFeedback(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeUnauthenticated)
		if len(fake.calls) != 0 {
			t.Fatalf("service called for webhook actor: %+v", fake.calls)
		}
	})
}

func TestLLMGenerationTracingRecordFeedbackValidationMatrix(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const tracingID = "00000000-0000-4000-8000-000000000001"
	fake := &fakeService{}
	server := startServer(t, fake, testActor(t, "user_1", "ws_1"))

	cases := []struct {
		name string
		req  *modelv1.RecordFeedbackRequest
	}{
		{
			name: "missing tracing id",
			req: &modelv1.RecordFeedbackRequest{
				Signal: modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
				Source: "explicit_thumbs",
			},
		},
		{
			name: "malformed tracing id",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: "not-a-uuid",
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
				Source:    "explicit_thumbs",
			},
		},
		{
			name: "unspecified signal",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_UNSPECIFIED,
				Source:    "explicit_thumbs",
			},
		},
		{
			name: "unknown signal",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal(99),
				Source:    "explicit_thumbs",
			},
		},
		{
			name: "empty source",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			},
		},
		{
			name: "score below range",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
				Source:    "explicit_thumbs",
				Score:     float64Ptr(-1.01),
			},
		},
		{
			name: "score above range",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
				Source:    "explicit_thumbs",
				Score:     float64Ptr(1.01),
			},
		},
		{
			name: "score NaN",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
				Source:    "explicit_thumbs",
				Score:     float64Ptr(math.NaN()),
			},
		},
		{
			name: "score positive infinity",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
				Source:    "explicit_thumbs",
				Score:     float64Ptr(math.Inf(1)),
			},
		},
		{
			name: "score negative infinity",
			req: &modelv1.RecordFeedbackRequest{
				TracingId: tracingID,
				Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
				Source:    "explicit_thumbs",
				Score:     float64Ptr(math.Inf(-1)),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := server.client.RecordFeedback(ctx, connect.NewRequest(tc.req))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}
	if len(fake.calls) != 0 {
		t.Fatalf("malformed requests reached service %d times", len(fake.calls))
	}
}

func TestLLMGenerationTracingRecordFeedbackErrorMapping(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	validReq := &modelv1.RecordFeedbackRequest{
		TracingId: "00000000-0000-4000-8000-000000000001",
		Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
		Source:    "explicit_thumbs",
	}
	actor := testActor(t, "user_1", "ws_1")

	t.Run("service not found maps to NotFound", func(t *testing.T) {
		fake := &fakeService{err: &tracing.Error{
			Kind:    tracing.ErrorKindNotFound,
			Message: "tracing row not found",
		}}
		server := startServer(t, fake, actor)
		_, err := server.client.RecordFeedback(ctx, connect.NewRequest(validReq))
		connectErr := requireCode(t, err, connect.CodeNotFound)
		if connectErr.Message() != "tracing row not found" {
			t.Fatalf("message = %q", connectErr.Message())
		}
	})

	t.Run("service invalid input maps to InvalidArgument", func(t *testing.T) {
		fake := &fakeService{err: &tracing.Error{
			Kind:    tracing.ErrorKindInvalidInput,
			Message: "signal must be one of positive, negative, neutral",
		}}
		server := startServer(t, fake, actor)
		_, err := server.client.RecordFeedback(ctx, connect.NewRequest(validReq))
		connectErr := requireCode(t, err, connect.CodeInvalidArgument)
		if connectErr.Message() != "signal must be one of positive, negative, neutral" {
			t.Fatalf("message = %q", connectErr.Message())
		}
	})

	t.Run("service DB failure maps to generic Internal", func(t *testing.T) {
		svc, err := tracing.NewService(&fakeRepository{err: errors.New("SELECT secret_column FROM private_table: connection refused")}, nil, nil)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		server := startServer(t, svc, actor)
		_, err = server.client.RecordFeedback(ctx, connect.NewRequest(validReq))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q, want generic internal error", connectErr.Message())
		}
		for _, leaked := range []string{"SELECT", "secret_column", "private_table", "connection refused", "tracing storage"} {
			if strings.Contains(connectErr.Error(), leaked) {
				t.Fatalf("internal error leaked %q: %q", leaked, connectErr.Error())
			}
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("internal error must not attach details: %+v", connectErr.Details())
		}
	})

	t.Run("real service not found maps to NotFound", func(t *testing.T) {
		svc, err := tracing.NewService(&fakeRepository{updated: false}, nil, nil)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		server := startServer(t, svc, actor)
		_, err = server.client.RecordFeedback(ctx, connect.NewRequest(validReq))
		connectErr := requireCode(t, err, connect.CodeNotFound)
		if connectErr.Message() != "tracing row not found" {
			t.Fatalf("message = %q", connectErr.Message())
		}
	})

	t.Run("unknown error maps to generic Internal", func(t *testing.T) {
		fake := &fakeService{err: errors.New("unexpected raw error")}
		server := startServer(t, fake, actor)
		_, err := server.client.RecordFeedback(ctx, connect.NewRequest(validReq))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		if strings.Contains(connectErr.Error(), "unexpected raw error") {
			t.Fatalf("internal error leaked raw cause: %q", connectErr.Error())
		}
	})
}

func TestLLMGenerationTracingNilRequestAndNilServiceDoNotPanic(t *testing.T) {
	ctx := kernel.WithActorContext(context.Background(), testActor(t, "user_1", "ws_1"))
	fake := &fakeService{}
	handler := api.NewLLMGenerationTracingHandler(fake)
	_, err := handler.RecordFeedback(ctx, nil)
	requireCode(t, err, connect.CodeInvalidArgument)

	nilServiceHandler := api.NewLLMGenerationTracingHandler(nil)
	_, err = nilServiceHandler.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{}))
	requireCode(t, err, connect.CodeInternal)

	var nilHandler *api.LLMGenerationTracingHandler
	_, err = nilHandler.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{}))
	requireCode(t, err, connect.CodeInternal)
	nilHandler.Mount(nil)
}
