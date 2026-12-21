package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	testRequestID    = "req-edge-123"
	traceparentValue = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	testTraceID      = "4bf92f3577b34da6a3ce929d0e0e4736"
)

var generatedRequestIDPattern = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
)

type recordingObserver struct {
	mu      sync.Mutex
	records []middleware.AccessRecord
}

func (o *recordingObserver) ObserveRequest(record middleware.AccessRecord) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.records = append(o.records, record)
}

func (o *recordingObserver) snapshot() []middleware.AccessRecord {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]middleware.AccessRecord(nil), o.records...)
}

func decodeLogLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	trimmed := strings.TrimSpace(buf.String())
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	records := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

func apiKeyRecord(id, userID string, scopes []string) *authn.APIKeyRecord {
	record := &authn.APIKeyRecord{
		ID:      id,
		Name:    id,
		UserID:  userID,
		Enabled: true,
	}
	if scopes != nil {
		copied := make([]string, len(scopes))
		copy(copied, scopes)
		record.Scopes = &copied
	}
	return record
}

func realAPIKeyAuth(records map[string]*authn.APIKeyRecord) *authn.Authenticator {
	now := time.Unix(1_800_000_000, 0)
	return &authn.Authenticator{
		APIKeys: &authn.APIKeyVerifier{
			Store:     &fakeAPIKeyStore{records: records},
			Workspace: allowWorkspace{},
			Clock:     func() time.Time { return now },
		},
	}
}

type rawHTTPResponse struct {
	status  int
	header  http.Header
	trailer http.Header
	body    string
}

func postConnectJSON(
	t *testing.T,
	ts *httptest.Server,
	path string,
	headers map[string]string,
) rawHTTPResponse {
	t.Helper()
	req, err := http.NewRequestWithContext(
		testContext(t),
		http.MethodPost,
		ts.URL+path,
		strings.NewReader("{}"),
	)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("Do %s: %v", path, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ReadAll %s: %v", path, err)
	}
	return rawHTTPResponse{
		status:  resp.StatusCode,
		header:  resp.Header.Clone(),
		trailer: resp.Trailer.Clone(),
		body:    string(payload),
	}
}

func TestMiddlewareRequestMetaEchoAndGeneration(t *testing.T) {
	const servicePath = "/lobehub.v1.test.EchoService/"
	opts := baseOptions(fixedAuthenticator{outcome: testOutcome(t, "session_user", "session_ws")})
	opts.Services = []edgeserver.ServiceFactory{
		func(...connect.HandlerOption) (string, http.Handler) {
			return servicePath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				meta, _ := middleware.RequestMetaFromContext(r.Context())
				actor, _ := kernel.ActorContextFrom(r.Context())
				userID := ""
				if actor != nil {
					userID = actor.UserID()
				}
				_, _ = io.WriteString(w, meta.RequestID+"|"+meta.TraceID+"|"+userID)
			})
		},
	}
	_, ts := newTestServer(t, opts)

	t.Run("valid inbound correlation is preserved", func(t *testing.T) {
		resp := postConnectJSON(t, ts, servicePath+"Echo", map[string]string{
			middleware.HeaderRequestID:   testRequestID,
			middleware.HeaderTraceparent: traceparentValue,
			middleware.HeaderTracestate:  "vendor=value",
		})
		if resp.status != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %q)", resp.status, resp.body)
		}
		if got := resp.header.Get(middleware.HeaderRequestID); got != testRequestID {
			t.Fatalf("response request id = %q, want %q", got, testRequestID)
		}
		if got := resp.header.Get(middleware.HeaderTraceparent); got != traceparentValue {
			t.Fatalf("response traceparent = %q, want %q", got, traceparentValue)
		}
		if got := resp.header.Get(middleware.HeaderTracestate); got != "vendor=value" {
			t.Fatalf("response tracestate = %q, want vendor=value", got)
		}
		if got := resp.body; got != testRequestID+"|"+testTraceID+"|session_user" {
			t.Fatalf("handler body = %q", got)
		}
	})

	t.Run("missing correlation is generated", func(t *testing.T) {
		resp := postConnectJSON(t, ts, servicePath+"Echo", nil)
		if resp.status != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.status)
		}
		requestID := resp.header.Get(middleware.HeaderRequestID)
		if !generatedRequestIDPattern.MatchString(requestID) {
			t.Fatalf("generated request id = %q, want UUID v4", requestID)
		}
		traceparent := resp.header.Get(middleware.HeaderTraceparent)
		parts := strings.Split(traceparent, "-")
		if len(parts) != 4 || parts[0] != "00" || len(parts[1]) != 32 || len(parts[2]) != 16 || parts[3] != "01" {
			t.Fatalf("generated traceparent = %q", traceparent)
		}
		wantBody := requestID + "|" + parts[1] + "|session_user"
		if resp.body != wantBody {
			t.Fatalf("handler body = %q, want %q", resp.body, wantBody)
		}
	})
}

func TestMiddlewareAccessLogObserverAndStructuredLog(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	observer := &recordingObserver{}

	opts := baseOptions(fixedAuthenticator{outcome: testOutcome(t, "session_user", "session_ws")})
	opts.IdentityService = &fakeIdentityService{getOut: defaultGeneralAccess()}
	opts.Logger = logger
	opts.Observer = observer
	_, ts := newTestServer(t, opts)

	identityResp, err := newIdentityClient(
		ts,
		withHeaders(map[string]string{middleware.HeaderRequestID: testRequestID}),
	).GetGeneralAccess(testContext(t), connect.NewRequest(generalAccessRequest()))
	if err != nil {
		t.Fatalf("GetGeneralAccess: %v", err)
	}
	if !identityResp.Msg.GetCanManage() {
		t.Fatalf("unexpected GetGeneralAccess response: %+v", identityResp.Msg)
	}

	invalidReq := validFeedbackRequest()
	invalidReq.TracingId = ""
	_, err = newModelClient(
		ts,
		withHeaders(map[string]string{middleware.HeaderRequestID: "req-invalid"}),
	).RecordFeedback(testContext(t), connect.NewRequest(invalidReq))
	requireCode(t, err, connect.CodeInvalidArgument)

	records := observer.snapshot()
	if len(records) != 2 {
		t.Fatalf("observer records = %d, want 2: %+v", len(records), records)
	}
	identityRecord, modelRecord := records[0], records[1]
	if identityRecord.Method != http.MethodPost ||
		identityRecord.Path != identityv1connect.ResourcePermissionServiceGetGeneralAccessProcedure ||
		identityRecord.Status != http.StatusOK ||
		identityRecord.RequestID != testRequestID {
		t.Fatalf("identity access record = %+v", identityRecord)
	}
	if modelRecord.Path != "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback" ||
		modelRecord.Status != http.StatusBadRequest ||
		modelRecord.RequestID != "req-invalid" {
		t.Fatalf("model access record = %+v", modelRecord)
	}
	for _, record := range records {
		if record.TraceID == "" || record.Traceparent == "" {
			t.Fatalf("access record missing trace metadata: %+v", record)
		}
		if record.Duration < 0 {
			t.Fatalf("negative duration: %s", record.Duration)
		}
	}

	logRecords := decodeLogLines(t, &logBuf)
	if len(logRecords) != 2 {
		t.Fatalf("log records = %d, want 2: %s", len(logRecords), logBuf.String())
	}
	seenRequestIDs := map[string]int{}
	for _, record := range logRecords {
		if record["msg"] != "edge request" {
			t.Fatalf("unexpected log msg: %v", record["msg"])
		}
		for _, field := range []string{"method", "path", "status", "duration", "duration_ms", "request_id"} {
			if _, ok := record[field]; !ok {
				t.Fatalf("log record missing %q: %v", field, record)
			}
		}
		requestID, _ := record["request_id"].(string)
		status, _ := record["status"].(float64)
		seenRequestIDs[requestID] = int(status)
	}
	if seenRequestIDs[testRequestID] != http.StatusOK || seenRequestIDs["req-invalid"] != http.StatusBadRequest {
		t.Fatalf("logged statuses = %v", seenRequestIDs)
	}
}

func TestMiddlewareRecoverPanicKeepsServerHealthy(t *testing.T) {
	const (
		panicPath = "/lobehub.v1.test.PanicService/"
		plainPath = "/plain.PanicService/"
	)
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	opts := baseOptions(fixedAuthenticator{outcome: testOutcome(t, "session_user", "session_ws")})
	opts.Logger = logger
	opts.Services = []edgeserver.ServiceFactory{
		func(...connect.HandlerOption) (string, http.Handler) {
			return panicPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/Boom") {
					panic("kaboom-secret")
				}
				w.WriteHeader(http.StatusNoContent)
			})
		},
		func(...connect.HandlerOption) (string, http.Handler) {
			return plainPath, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				panic("plain-secret")
			})
		},
	}
	_, ts := newTestServer(t, opts)

	t.Run("connect panic returns internal error without leaking panic", func(t *testing.T) {
		resp := postConnectJSON(t, ts, panicPath+"Boom", map[string]string{
			middleware.HeaderRequestID: "req-panic-connect",
		})
		if resp.status != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500 (body %q)", resp.status, resp.body)
		}
		if !strings.Contains(resp.body, `"code":"internal"`) ||
			!strings.Contains(resp.body, `"message":"internal error"`) {
			t.Fatalf("connect panic body = %q", resp.body)
		}
		if strings.Contains(resp.body, "kaboom-secret") {
			t.Fatalf("panic value leaked to client: %q", resp.body)
		}
		if got := resp.header.Get(middleware.HeaderRequestID); got != "req-panic-connect" {
			t.Fatalf("response request id = %q, want req-panic-connect", got)
		}
	})

	t.Run("grpc panic returns internal status", func(t *testing.T) {
		req, err := http.NewRequestWithContext(
			testContext(t),
			http.MethodPost,
			ts.URL+panicPath+"Boom",
			strings.NewReader(""),
		)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/grpc")
		req.Header.Set(middleware.HeaderRequestID, "req-panic-grpc")
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		defer resp.Body.Close()
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			t.Fatalf("drain body: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("grpc panic HTTP status = %d, want 200", resp.StatusCode)
		}
		if got := resp.Trailer.Get("Grpc-Status"); got != "13" {
			t.Fatalf("Grpc-Status = %q, want 13 (headers %v, trailer %v)", got, resp.Header, resp.Trailer)
		}
		if strings.Contains(resp.Trailer.Get("Grpc-Message"), "kaboom-secret") {
			t.Fatalf("grpc panic leaked message: %v", resp.Trailer)
		}
	})

	t.Run("non-connect plain path falls back to http 500", func(t *testing.T) {
		req, err := http.NewRequestWithContext(
			testContext(t),
			http.MethodPost,
			ts.URL+plainPath+"Boom",
			nil,
		)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		defer resp.Body.Close()
		payload, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", resp.StatusCode)
		}
		if string(payload) != "internal error\n" {
			t.Fatalf("body = %q, want %q", payload, "internal error\n")
		}
		if strings.Contains(string(payload), "plain-secret") {
			t.Fatalf("panic value leaked: %q", payload)
		}
	})

	t.Run("server still serves after panics", func(t *testing.T) {
		resp := postConnectJSON(t, ts, panicPath+"Ok", nil)
		if resp.status != http.StatusNoContent {
			t.Fatalf("status after panics = %d, want 204", resp.status)
		}
	})

	logRecords := decodeLogLines(t, &logBuf)
	panicLogs := 0
	accessFiveHundreds := 0
	for _, record := range logRecords {
		switch record["msg"] {
		case "edge panic recovered":
			panicLogs++
			if record["panic"] != "kaboom-secret" && record["panic"] != "plain-secret" {
				t.Fatalf("unexpected panic log: %v", record)
			}
			if record["stack"] == nil || record["method"] == nil || record["path"] == nil {
				t.Fatalf("panic log missing fields: %v", record)
			}
		case "edge request":
			status, _ := record["status"].(float64)
			if int(status) == http.StatusInternalServerError {
				accessFiveHundreds++
			}
		}
	}
	if panicLogs != 3 {
		t.Fatalf("panic log records = %d, want 3", panicLogs)
	}
	if accessFiveHundreds != 2 {
		t.Fatalf("access log 500 records = %d, want 2", accessFiveHundreds)
	}
}

func TestMiddlewareRateLimit429RetryAfterAndClockReset(t *testing.T) {
	keyA := validAPIKey("a")
	keyB := validAPIKey("b")
	records := map[string]*authn.APIKeyRecord{
		keyA: apiKeyRecord("key_a", "user_a", nil),
		keyB: apiKeyRecord("key_b", "user_b", nil),
	}

	now := time.Unix(1_800_000_000, 0)
	modelSvc := &fakeModelService{}
	opts := baseOptions(realAPIKeyAuth(records))
	opts.ModelService = modelSvc
	opts.RateLimit = edgeserver.RateLimitOptions{
		RatePerSecond: 2,
		Burst:         2,
		Clock:         func() time.Time { return now },
	}
	_, ts := newTestServer(t, opts)

	clientA := newModelClient(ts, withHeaders(map[string]string{authn.HeaderAPIKey: keyA}))
	clientB := newModelClient(ts, withHeaders(map[string]string{authn.HeaderAPIKey: keyB}))

	for i := 0; i < 2; i++ {
		if _, err := clientA.RecordFeedback(testContext(t), connect.NewRequest(validFeedbackRequest())); err != nil {
			t.Fatalf("burst request %d with key A: %v", i, err)
		}
	}

	limited := postConnectJSON(t, ts, "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback", map[string]string{
		middleware.HeaderRequestID: "req-rate-limited",
		authn.HeaderAPIKey:         keyA,
	})
	if limited.status != http.StatusTooManyRequests {
		t.Fatalf("rate-limited status = %d, want 429 (body %q)", limited.status, limited.body)
	}
	if got := limited.header.Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After = %q, want 1", got)
	}
	if !strings.Contains(limited.body, `"code":"resource_exhausted"`) ||
		!strings.Contains(limited.body, `"message":"rate limit exceeded"`) {
		t.Fatalf("rate-limited body = %q", limited.body)
	}
	if calls := len(modelSvc.snapshot()); calls != 2 {
		t.Fatalf("model service calls = %d, want 2 (rate-limited request must not reach handler)", calls)
	}

	if _, err := clientB.RecordFeedback(testContext(t), connect.NewRequest(validFeedbackRequest())); err != nil {
		t.Fatalf("key B must have an independent bucket: %v", err)
	}

	now = now.Add(500 * time.Millisecond)
	if _, err := clientA.RecordFeedback(testContext(t), connect.NewRequest(validFeedbackRequest())); err != nil {
		t.Fatalf("request after clock advance: %v", err)
	}
	limitedAgain := postConnectJSON(t, ts, "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback", map[string]string{
		authn.HeaderAPIKey: keyA,
	})
	if limitedAgain.status != http.StatusTooManyRequests || limitedAgain.header.Get("Retry-After") != "1" {
		t.Fatalf("second limit = (%d, %q), want (429, 1)", limitedAgain.status, limitedAgain.header.Get("Retry-After"))
	}
}

func TestMiddlewareRateLimitDisabledAndValidation(t *testing.T) {
	key := validAPIKey("a")
	records := map[string]*authn.APIKeyRecord{
		key: apiKeyRecord("key_a", "user_a", nil),
	}

	t.Run("disabled allows beyond burst", func(t *testing.T) {
		opts := baseOptions(realAPIKeyAuth(records))
		opts.RateLimit = edgeserver.RateLimitOptions{
			Disabled:      true,
			RatePerSecond: 1,
			Burst:         1,
		}
		_, ts := newTestServer(t, opts)
		client := newModelClient(ts, withHeaders(map[string]string{authn.HeaderAPIKey: key}))
		for i := 0; i < 5; i++ {
			if _, err := client.RecordFeedback(testContext(t), connect.NewRequest(validFeedbackRequest())); err != nil {
				t.Fatalf("disabled limiter request %d: %v", i, err)
			}
		}
	})

	t.Run("negative rate rejected", func(t *testing.T) {
		opts := baseOptions(realAPIKeyAuth(records))
		opts.RateLimit = edgeserver.RateLimitOptions{RatePerSecond: -1}
		if _, err := edgeserver.New(opts); err == nil {
			t.Fatal("New accepted negative rate limit")
		}
	})

	t.Run("negative burst rejected", func(t *testing.T) {
		opts := baseOptions(realAPIKeyAuth(records))
		opts.RateLimit = edgeserver.RateLimitOptions{Burst: -1}
		if _, err := edgeserver.New(opts); err == nil {
			t.Fatal("New accepted negative burst")
		}
	})
}

func TestMiddlewareAPIKeyScopeAuthorization(t *testing.T) {
	fullKey := validAPIKey("a")
	wildcardKey := validAPIKey("b")
	readKey := validAPIKey("c")
	writeKey := validAPIKey("d")
	fileKey := validAPIKey("e")
	records := map[string]*authn.APIKeyRecord{
		fullKey:     apiKeyRecord("key_full", "user_full", nil),
		wildcardKey: apiKeyRecord("key_wild", "user_wild", []string{"*"}),
		readKey:     apiKeyRecord("key_read", "user_read", []string{"knowledge:read"}),
		writeKey:    apiKeyRecord("key_write", "user_write", []string{"knowledge:write"}),
		fileKey:     apiKeyRecord("key_file", "user_file", []string{"file:read"}),
	}

	identitySvc := &fakeIdentityService{getOut: defaultGeneralAccess()}
	opts := baseOptions(realAPIKeyAuth(records))
	opts.IdentityService = identitySvc
	opts.Services = []edgeserver.ServiceFactory{
		func(...connect.HandlerOption) (string, http.Handler) {
			return "/lobehub.v1.knowledge.KnowledgeService/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				actor, _ := kernel.ActorContextFrom(r.Context())
				if actor == nil {
					http.Error(w, "missing actor", http.StatusInternalServerError)
					return
				}
				_, _ = io.WriteString(w, "ok:"+actor.UserID())
			})
		},
	}
	_, ts := newTestServer(t, opts)

	t.Run("full access key reaches blocked service", func(t *testing.T) {
		client := newIdentityClient(ts, withHeaders(map[string]string{authn.HeaderAPIKey: fullKey}))
		if _, err := client.GetGeneralAccess(testContext(t), connect.NewRequest(generalAccessRequest())); err != nil {
			t.Fatalf("full access key rejected: %v", err)
		}
		gets := identitySvc.getSnapshot()
		if len(gets) != 1 || gets[0].actor.UserID != "user_full" {
			t.Fatalf("identity service calls = %+v", gets)
		}
	})

	t.Run("wildcard scope key reaches blocked service", func(t *testing.T) {
		client := newIdentityClient(ts, withHeaders(map[string]string{authn.HeaderAPIKey: wildcardKey}))
		if _, err := client.GetGeneralAccess(testContext(t), connect.NewRequest(generalAccessRequest())); err != nil {
			t.Fatalf("wildcard key rejected: %v", err)
		}
	})

	t.Run("restricted key denied on blocked service", func(t *testing.T) {
		before := len(identitySvc.getSnapshot())
		client := newIdentityClient(ts, withHeaders(map[string]string{authn.HeaderAPIKey: readKey}))
		_, err := client.GetGeneralAccess(testContext(t), connect.NewRequest(generalAccessRequest()))
		connectErr := requireCode(t, err, connect.CodePermissionDenied)
		if connectErr.Message() != "API key is missing required scope" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		if after := len(identitySvc.getSnapshot()); after != before {
			t.Fatalf("identity service called for denied key: %d -> %d", before, after)
		}
	})

	t.Run("restricted scope denial returns HTTP 403", func(t *testing.T) {
		resp := postConnectJSON(
			t,
			ts,
			identityv1connect.ResourcePermissionServiceGetGeneralAccessProcedure,
			map[string]string{authn.HeaderAPIKey: readKey},
		)
		if resp.status != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body %q)", resp.status, resp.body)
		}
		if !strings.Contains(resp.body, `"code":"permission_denied"`) ||
			!strings.Contains(resp.body, `"message":"API key is missing required scope"`) {
			t.Fatalf("denial body = %q", resp.body)
		}
	})

	t.Run("matching read scope allowed", func(t *testing.T) {
		resp := postConnectJSON(t, ts, "/lobehub.v1.knowledge.KnowledgeService/GetKnowledgeBase", map[string]string{
			authn.HeaderAPIKey: readKey,
		})
		if resp.status != http.StatusOK || resp.body != "ok:user_read" {
			t.Fatalf("read response = (%d, %q)", resp.status, resp.body)
		}
	})

	t.Run("write scope implies read", func(t *testing.T) {
		resp := postConnectJSON(t, ts, "/lobehub.v1.knowledge.KnowledgeService/GetKnowledgeBase", map[string]string{
			authn.HeaderAPIKey: writeKey,
		})
		if resp.status != http.StatusOK || resp.body != "ok:user_write" {
			t.Fatalf("write-implies-read response = (%d, %q)", resp.status, resp.body)
		}
	})

	t.Run("read scope denied on write RPC", func(t *testing.T) {
		resp := postConnectJSON(t, ts, "/lobehub.v1.knowledge.KnowledgeService/CreateKnowledgeBase", map[string]string{
			authn.HeaderAPIKey: readKey,
		})
		if resp.status != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body %q)", resp.status, resp.body)
		}
	})

	t.Run("wrong scope denied", func(t *testing.T) {
		resp := postConnectJSON(t, ts, "/lobehub.v1.knowledge.KnowledgeService/GetKnowledgeBase", map[string]string{
			authn.HeaderAPIKey: fileKey,
		})
		if resp.status != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body %q)", resp.status, resp.body)
		}
	})

	t.Run("session user unaffected by API key scope rules", func(t *testing.T) {
		sessionOpts := baseOptions(fixedAuthenticator{
			outcome: testOutcome(t, "session_user", "session_ws"),
		})
		sessionOpts.IdentityService = &fakeIdentityService{getOut: defaultGeneralAccess()}
		_, sessionTS := newTestServer(t, sessionOpts)
		if _, err := newIdentityClient(sessionTS).GetGeneralAccess(
			testContext(t),
			connect.NewRequest(generalAccessRequest()),
		); err != nil {
			t.Fatalf("session user rejected by API key scope rules: %v", err)
		}
	})
}

func TestMiddlewareCustomScopeRulesAndMount(t *testing.T) {
	readKey := validAPIKey("a")
	transferKey := validAPIKey("b")
	records := map[string]*authn.APIKeyRecord{
		readKey:     apiKeyRecord("key_read", "user_read", []string{"file:read"}),
		transferKey: apiKeyRecord("key_transfer", "user_transfer", []string{"agent:write", "agent:transfer"}),
	}

	rules := &middleware.ScopeRules{
		Default: middleware.ScopeRule{Blocked: true},
		Services: map[string]middleware.ScopeRule{
			"lobehub.v1.test.EchoService":   {Open: true},
			"lobehub.v1.test.CustomService": {Scopes: []string{"agent:write", "agent:transfer"}},
		},
		Procedures: map[string]middleware.ScopeRule{
			"/lobehub.v1.test.CustomService/ReadOnly": {Scopes: []string{"file:read"}},
		},
	}

	opts := baseOptions(realAPIKeyAuth(records))
	opts.ScopeRules = rules
	opts.Services = []edgeserver.ServiceFactory{
		func(...connect.HandlerOption) (string, http.Handler) {
			return "/lobehub.v1.test.EchoService/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "echo")
			})
		},
		func(...connect.HandlerOption) (string, http.Handler) {
			return "/lobehub.v1.test.CustomService/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "custom")
			})
		},
	}

	srv, err := edgeserver.New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	t.Run("open service allows restricted key", func(t *testing.T) {
		ts := httptest.NewServer(srv.Handler())
		t.Cleanup(ts.Close)
		resp := postConnectJSON(t, ts, "/lobehub.v1.test.EchoService/Ping", map[string]string{
			authn.HeaderAPIKey: readKey,
		})
		if resp.status != http.StatusOK || resp.body != "echo" {
			t.Fatalf("open service response = (%d, %q)", resp.status, resp.body)
		}
	})

	t.Run("service scopes require every listed scope", func(t *testing.T) {
		ts := httptest.NewServer(srv.Handler())
		t.Cleanup(ts.Close)
		denied := postConnectJSON(t, ts, "/lobehub.v1.test.CustomService/DoThing", map[string]string{
			authn.HeaderAPIKey: readKey,
		})
		if denied.status != http.StatusForbidden {
			t.Fatalf("denied status = %d, want 403", denied.status)
		}
		allowed := postConnectJSON(t, ts, "/lobehub.v1.test.CustomService/DoThing", map[string]string{
			authn.HeaderAPIKey: transferKey,
		})
		if allowed.status != http.StatusOK || allowed.body != "custom" {
			t.Fatalf("allowed response = (%d, %q)", allowed.status, allowed.body)
		}
	})

	t.Run("procedure override wins over service rule", func(t *testing.T) {
		ts := httptest.NewServer(srv.Handler())
		t.Cleanup(ts.Close)
		allowed := postConnectJSON(t, ts, "/lobehub.v1.test.CustomService/ReadOnly", map[string]string{
			authn.HeaderAPIKey: readKey,
		})
		if allowed.status != http.StatusOK || allowed.body != "custom" {
			t.Fatalf("procedure override response = (%d, %q)", allowed.status, allowed.body)
		}
		denied := postConnectJSON(t, ts, "/lobehub.v1.test.CustomService/ReadOnly", map[string]string{
			authn.HeaderAPIKey: transferKey,
		})
		if denied.status != http.StatusForbidden {
			t.Fatalf("procedure override denial status = %d, want 403", denied.status)
		}
	})

	t.Run("Mount keeps middleware and caller routes", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "healthy")
		})
		srv.Mount(mux)
		ts := httptest.NewServer(mux)
		t.Cleanup(ts.Close)

		health := postConnectJSON(t, ts, "/healthz", nil)
		if health.status != http.StatusOK || health.body != "healthy" {
			t.Fatalf("healthz = (%d, %q)", health.status, health.body)
		}
		mounted := postConnectJSON(t, ts, "/lobehub.v1.test.EchoService/Ping", map[string]string{
			authn.HeaderAPIKey:         readKey,
			middleware.HeaderRequestID: "req-mounted",
		})
		if mounted.status != http.StatusOK || mounted.body != "echo" {
			t.Fatalf("mounted route = (%d, %q)", mounted.status, mounted.body)
		}
		if got := mounted.header.Get(middleware.HeaderRequestID); got != "req-mounted" {
			t.Fatalf("mounted request id = %q, want req-mounted", got)
		}
		if mounted.header.Get(middleware.HeaderTraceparent) == "" {
			t.Fatal("mounted route missing generated traceparent")
		}
	})
}

func TestMiddlewareDefaultScopeRulesDenyWriteBeyondReadScope(t *testing.T) {
	key := validAPIKey("a")
	records := map[string]*authn.APIKeyRecord{
		key: apiKeyRecord("key_a", "user_a", []string{"knowledge:read"}),
	}
	opts := baseOptions(realAPIKeyAuth(records))
	opts.Services = []edgeserver.ServiceFactory{
		func(...connect.HandlerOption) (string, http.Handler) {
			return "/lobehub.v1.knowledge.KnowledgeService/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "should-not-run")
			})
		},
	}
	_, ts := newTestServer(t, opts)

	resp := postConnectJSON(t, ts, "/lobehub.v1.knowledge.KnowledgeService/DeleteKnowledgeBase", map[string]string{
		authn.HeaderAPIKey: key,
	})
	if resp.status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.status)
	}
	if strings.Contains(resp.body, "should-not-run") {
		t.Fatalf("denied request reached handler: %q", resp.body)
	}
}
