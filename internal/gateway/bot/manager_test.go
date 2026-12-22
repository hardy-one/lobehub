package bot

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gatewayv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/gateway/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type fakeInboundServer struct {
	gatewayv1.UnimplementedBotInboundServiceServer
	mu       sync.Mutex
	requests []*gatewayv1.DeliverInboundRequest
}

func (s *fakeInboundServer) DeliverInbound(
	_ context.Context,
	req *gatewayv1.DeliverInboundRequest,
) (*gatewayv1.DeliverInboundResponse, error) {
	s.mu.Lock()
	s.requests = append(s.requests, req)
	s.mu.Unlock()
	return &gatewayv1.DeliverInboundResponse{OperationId: "op_" + req.GetMessageId(), Accepted: true}, nil
}

func (s *fakeInboundServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func startGRPCTestServer(t *testing.T, register func(*grpc.Server)) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := grpc.NewServer()
	register(server)
	go func() { _ = server.Serve(listener) }()
	return listener.Addr().String(), func() {
		server.Stop()
		_ = listener.Close()
	}
}

func TestManagerWebhookRoutingChallengeAndInboundSink(t *testing.T) {
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	platform := newFakePlatform(func(r *http.Request, body []byte) (int, string) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			return 200, `{"ok":true,"result":{"id":1}}`
		default:
			return 200, `{"ok":true,"result":{"message_id":11,"chat":{"id":42}}}`
		}
	})
	platformServer := httptest.NewServer(platform)
	defer platformServer.Close()

	inbound := &fakeInboundServer{}
	addr, stopGRPC := startGRPCTestServer(t, func(server *grpc.Server) {
		gatewayv1.RegisterBotInboundServiceServer(server, inbound)
	})
	defer stopGRPC()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc client: %v", err)
	}
	defer conn.Close()

	manager := NewManager(
		WithInboundSink(&GRPCInboundSink{Client: gatewayv1.NewBotInboundServiceClient(conn)}),
		WithRestartBackoff(10*time.Millisecond),
	)
	_, err = manager.Register(context.Background(), Config{
		Platform:      PlatformTelegram,
		ApplicationID: "app1",
		Credentials:   map[string]string{"botToken": "tg-token", "secretToken": "test-secret"},
		APIBaseURL:    platformServer.URL,
		Clock:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	manager.Start(context.Background())
	defer func() { _ = manager.Close(context.Background()) }()

	mux := http.NewServeMux()
	manager.RegisterRoutes(mux)
	webhookServer := httptest.NewServer(mux)
	defer webhookServer.Close()

	// Slack url_verification challenge is answered directly.
	slackAdapter, err := NewAdapter(Config{
		Platform:      PlatformSlack,
		ApplicationID: "slackapp",
		Credentials:   map[string]string{"botToken": "t", "signingSecret": "slack-secret"},
		Clock:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	slackBody := []byte(`{"type":"url_verification","challenge":"challenge-123"}`)
	slackReq := httptest.NewRequest(http.MethodPost, "http://example.test/", strings.NewReader(string(slackBody)))
	ts := jsonNumber(now.Unix())
	slackReq.Header.Set("X-Slack-Request-Timestamp", ts)
	slackReq.Header.Set("X-Slack-Signature", "v0="+hmacSHA256Hex("slack-secret", "v0:"+ts+":", string(slackBody)))
	verified, err := slackAdapter.VerifyWebhook(context.Background(), slackReq)
	if err != nil || verified.ResponseStatus != 200 || string(verified.ResponseBody) != "challenge-123" {
		t.Fatalf("slack challenge = %+v, %v", verified, err)
	}

	// QQ op 13 verification challenge signs the plain token.
	qqAdapter, err := NewAdapter(Config{
		Platform:      PlatformQQ,
		ApplicationID: "qqapp",
		Credentials:   map[string]string{"clientSecret": "qq-secret"},
		Clock:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	qqReq := httptest.NewRequest(http.MethodPost, "http://example.test/",
		strings.NewReader(`{"op":13,"d":{"event_ts":"1700000000","plain_token":"abc_123"}}`))
	qqVerified, err := qqAdapter.VerifyWebhook(context.Background(), qqReq)
	if err != nil || qqVerified.ResponseStatus != 200 {
		t.Fatalf("qq verify challenge = %+v, %v", qqVerified, err)
	}
	var challengeResponse map[string]string
	if err := json.Unmarshal(qqVerified.ResponseBody, &challengeResponse); err != nil ||
		challengeResponse["plain_token"] != "abc_123" || len(challengeResponse["signature"]) != 128 {
		t.Fatalf("qq challenge response = %s", qqVerified.ResponseBody)
	}

	// Feishu url verification answers JSON challenge.
	feishuAdapter, err := NewAdapter(Config{
		Platform:      PlatformFeishu,
		ApplicationID: "feishuapp",
		Credentials:   map[string]string{"verificationToken": "vtoken", "appSecret": "secret"},
		Clock:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	feishuReq := httptest.NewRequest(http.MethodPost, "http://example.test/",
		strings.NewReader(`{"challenge":"feishu-123","token":"vtoken","type":"url_verification"}`))
	feishuVerified, err := feishuAdapter.VerifyWebhook(context.Background(), feishuReq)
	if err != nil || !strings.Contains(string(feishuVerified.ResponseBody), "feishu-123") {
		t.Fatalf("feishu challenge = %+v, %v", feishuVerified, err)
	}

	// Discord ping returns {"type":1}.
	discordAdapter, err := NewAdapter(Config{
		Platform:      PlatformDiscord,
		ApplicationID: "discordapp",
		Credentials:   map[string]string{"botToken": "t", "publicKey": ed25519PublicKeyHex("discord-seed")},
		Clock:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	discordBody := []byte(`{"type":1}`)
	discordReq := httptest.NewRequest(http.MethodPost, "http://example.test/", strings.NewReader(string(discordBody)))
	discordTS := jsonNumber(now.Unix())
	_, discordSig := signEd25519("discord-seed", discordTS, discordBody)
	discordReq.Header.Set("X-Signature-Timestamp", discordTS)
	discordReq.Header.Set("X-Signature-Ed25519", discordSig)
	discordVerified, err := discordAdapter.VerifyWebhook(context.Background(), discordReq)
	if err != nil || string(discordVerified.ResponseBody) != `{"type":1}` {
		t.Fatalf("discord ping = %+v, %v", discordVerified, err)
	}

	// Valid Telegram webhook delivers over gRPC.
	body := []byte(`{"update_id":1,"message":{"message_id":10,"from":{"id":42,"username":"alice"},"chat":{"id":42,"type":"private"},"text":"hello grpc"}}`)
	req, _ := http.NewRequest(http.MethodPost, webhookServer.URL+"/api/agent/webhooks/telegram/app1", strings.NewReader(string(body)))
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "test-secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("webhook request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webhook status = %d", resp.StatusCode)
	}
	if inbound.count() != 1 {
		t.Fatalf("grpc inbound count = %d", inbound.count())
	}
	got := inbound.requests[0]
	if got.GetPlatform() != PlatformTelegram || got.GetText() != "hello grpc" ||
		got.GetChatId() != "42" || got.GetUserId() != "42" || !got.GetIsDirect() {
		t.Fatalf("grpc inbound = %+v", got)
	}

	// Invalid signature is rejected and unknown bot is 404.
	badReq, _ := http.NewRequest(http.MethodPost, webhookServer.URL+"/api/agent/webhooks/telegram/app1", strings.NewReader(string(body)))
	badReq.Header.Set("X-Telegram-Bot-Api-Secret-Token", "wrong")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad signature status = %d", badResp.StatusCode)
	}
	missingReq, _ := http.NewRequest(http.MethodPost, webhookServer.URL+"/api/agent/webhooks/telegram/missing", strings.NewReader(string(body)))
	missingResp, err := http.DefaultClient.Do(missingReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = missingResp.Body.Close()
	if missingResp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing bot status = %d", missingResp.StatusCode)
	}

	// BotGatewayService routes replies/updates through the registered adapter.
	grpcService := NewGRPCService(manager)
	gatewayAddr, stopGatewayGRPC := startGRPCTestServer(t, func(server *grpc.Server) {
		gatewayv1.RegisterBotGatewayServiceServer(server, grpcService)
	})
	defer stopGatewayGRPC()
	gatewayConn, err := grpc.NewClient(gatewayAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer gatewayConn.Close()
	client := gatewayv1.NewBotGatewayServiceClient(gatewayConn)
	sendResp, err := client.SendReply(context.Background(), &gatewayv1.SendReplyRequest{
		Platform:      PlatformTelegram,
		ApplicationId: "app1",
		Target:        &gatewayv1.BotReplyTarget{ChatId: "42"},
		Content:       "reply via grpc",
	})
	if err != nil || sendResp.GetMessageId() == "" {
		t.Fatalf("GRPC SendReply = %+v, %v", sendResp, err)
	}
	updateResp, err := client.StreamUpdate(context.Background(), &gatewayv1.StreamUpdateRequest{
		Platform:      PlatformTelegram,
		ApplicationId: "app1",
		Target:        &gatewayv1.BotReplyTarget{ChatId: "42"},
		MessageId:     "11",
		Content:       "updated via grpc",
	})
	if err != nil || !updateResp.GetUpdated() {
		t.Fatalf("GRPC StreamUpdate = %+v, %v", updateResp, err)
	}
}

func jsonNumber(value int64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

type supervisorAdapter struct {
	platform   string
	cfg        Config
	connects   atomic.Int32
	closed     atomic.Bool
	failFirst  atomic.Bool
	connectErr chan struct{}
	block      chan struct{}
}

func (a *supervisorAdapter) Platform() string { return a.platform }
func (a *supervisorAdapter) Config() Config   { return a.cfg }
func (a *supervisorAdapter) Connect(ctx context.Context, _ InboundHandler) error {
	a.connects.Add(1)
	select {
	case a.connectErr <- struct{}{}:
	default:
	}
	if a.failFirst.CompareAndSwap(true, false) {
		return errors.New("first connection failed")
	}
	select {
	case <-ctx.Done():
		return nil
	case <-a.block:
		return nil
	}
}
func (a *supervisorAdapter) VerifyWebhook(context.Context, *http.Request) (*VerifiedWebhook, error) {
	return nil, ErrVerification
}
func (a *supervisorAdapter) ParseInbound(context.Context, *VerifiedWebhook) ([]InboundMessage, error) {
	return nil, ErrBadWebhook
}
func (a *supervisorAdapter) SendReply(context.Context, Reply) (*SendResult, error) {
	return nil, ErrUnsupported
}
func (a *supervisorAdapter) StreamUpdate(context.Context, StreamUpdate) (*SendResult, error) {
	return nil, ErrUnsupported
}
func (a *supervisorAdapter) Close(context.Context) error {
	a.closed.Store(true)
	return nil
}

func TestManagerSupervisesAdaptersAndShutsDownGracefully(t *testing.T) {
	adapter := &supervisorAdapter{
		platform:   "custom",
		cfg:        Config{Platform: "custom", ApplicationID: "app1"},
		connectErr: make(chan struct{}, 8),
		block:      make(chan struct{}),
	}
	adapter.failFirst.Store(true)
	manager := NewManager(WithRestartBackoff(5 * time.Millisecond))
	if err := manager.RegisterAdapter(context.Background(), adapter); err != nil {
		t.Fatalf("RegisterAdapter: %v", err)
	}
	manager.Start(context.Background())
	deadline := time.After(2 * time.Second)
	for adapter.connects.Load() < 2 {
		select {
		case <-adapter.connectErr:
		case <-deadline:
			t.Fatalf("adapter did not retry; connects=%d", adapter.connects.Load())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := manager.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !adapter.closed.Load() {
		t.Fatal("adapter Close was not called")
	}
	if _, err := manager.Register(context.Background(), Config{Platform: PlatformTelegram, ApplicationID: "late"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Register after Close = %v, want ErrClosed", err)
	}
}
