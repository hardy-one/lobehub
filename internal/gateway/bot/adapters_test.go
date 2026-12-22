package bot

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedRequest struct {
	Method string
	Path   string
	Query  string
	Body   string
	Header http.Header
}

type fakePlatform struct {
	mu       sync.Mutex
	records  []recordedRequest
	probeHit chan string
	respond  func(r *http.Request, body []byte) (int, string)
}

func newFakePlatform(respond func(r *http.Request, body []byte) (int, string)) *fakePlatform {
	return &fakePlatform{probeHit: make(chan string, 4), respond: respond}
}

func (f *fakePlatform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.records = append(f.records, recordedRequest{
		Method: r.Method,
		Path:   r.URL.Path,
		Query:  r.URL.RawQuery,
		Body:   string(body),
		Header: r.Header.Clone(),
	})
	f.mu.Unlock()
	select {
	case f.probeHit <- r.URL.Path:
	default:
	}
	status, response := 200, "{}"
	if f.respond != nil {
		status, response = f.respond(r, body)
	}
	if response == "" {
		response = "{}"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, response)
}

func (f *fakePlatform) last() recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.records) == 0 {
		return recordedRequest{}
	}
	return f.records[len(f.records)-1]
}

func (f *fakePlatform) find(method, path string) (recordedRequest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.records) - 1; i >= 0; i-- {
		if f.records[i].Method == method && f.records[i].Path == path {
			return f.records[i], true
		}
	}
	return recordedRequest{}, false
}

func hmacSHA256Hex(secret string, parts ...string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	for _, part := range parts {
		mac.Write([]byte(part))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func hmacSHA256Base64(secret string, parts ...string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	for _, part := range parts {
		mac.Write([]byte(part))
	}
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func signEd25519(seedSource, timestamp string, body []byte) (publicKeyHex, signatureHex string) {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = seedSource[i%len(seedSource)]
	}
	private := ed25519.NewKeyFromSeed(seed)
	public := private.Public().(ed25519.PublicKey)
	msg := append([]byte(timestamp), body...)
	return hex.EncodeToString(public), hex.EncodeToString(ed25519.Sign(private, msg))
}

type platformCase struct {
	name          string
	credentials   func(secret string) map[string]string
	settings      map[string]any
	probePath     string
	respond       func(r *http.Request, body []byte) (int, string)
	buildRequest  func(t *testing.T, url string, cfg Config, body []byte) *http.Request
	payload       string
	checkInbound  func(t *testing.T, msg InboundMessage)
	reply         Reply
	checkSend     func(t *testing.T, rec recordedRequest)
	update        StreamUpdate
	expectUpdated bool
}

func TestAllTenPlatformAdaptersInboundVerifyReplyAndUpdate(t *testing.T) {
	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	for _, tc := range platformCases(now) {
		t.Run(tc.name, func(t *testing.T) {
			var serverURL string
			var fake *fakePlatform
			fake = newFakePlatform(func(r *http.Request, body []byte) (int, string) {
				return tc.respond(r, body)
			})
			server := httptest.NewServer(fake)
			defer server.Close()
			serverURL = server.URL
			secret := "test-secret"
			cfg := Config{
				Platform:      tc.name,
				ApplicationID: "app1",
				TenantID:      "tenant1",
				Credentials:   tc.credentials(secret),
				Settings:      tc.settings,
				APIBaseURL:    serverURL,
				Clock:         func() time.Time { return now },
			}
			adapter, err := NewAdapter(cfg)
			if err != nil {
				t.Fatalf("NewAdapter: %v", err)
			}
			if adapter.Platform() != tc.name {
				t.Fatalf("Platform() = %q", adapter.Platform())
			}
			// Connect probes the fake platform then blocks until ctx is canceled.
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- adapter.Connect(ctx, nil) }()
			select {
			case hit := <-fake.probeHit:
				if tc.probePath != "" && hit != tc.probePath {
					t.Fatalf("probe path = %q, want %q", hit, tc.probePath)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("adapter Connect did not probe the fake platform")
			}
			// Wait until probe response has been processed.
			time.Sleep(10 * time.Millisecond)
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("Connect: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("Connect did not stop after cancel")
			}

			body := []byte(tc.payload)
			req := tc.buildRequest(t, serverURL, cfg, body)
			verified, err := adapter.VerifyWebhook(context.Background(), req)
			if err != nil {
				t.Fatalf("VerifyWebhook: %v", err)
			}
			messages, err := adapter.ParseInbound(context.Background(), verified)
			if err != nil {
				t.Fatalf("ParseInbound: %v", err)
			}
			if len(messages) == 0 {
				t.Fatal("ParseInbound returned no messages")
			}
			msg := messages[0]
			if msg.Platform != tc.name || msg.ApplicationID != "app1" || msg.Text == "" {
				t.Fatalf("inbound message = %+v", msg)
			}
			tc.checkInbound(t, msg)

			// Invalid signature/secret must be rejected.
			badReq := tc.buildRequest(t, serverURL, cfg, body)
			badReq.Header.Set("X-Signature-Ed25519", strings.Repeat("0", 128))
			badReq.Header.Set("x-slack-signature", "v0=bad")
			badReq.Header.Set("x-line-signature", "bad")
			badReq.Header.Set("x-lobehub-wecom-signature", "00")
			badReq.Header.Set("X-Telegram-Bot-Api-Secret-Token", "wrong")
			badReq.Header.Set("X-Signature-Ed25519", strings.Repeat("0", 128))
			if tc.name == PlatformIMessage {
				badReq = httptest.NewRequest(http.MethodPost,
					serverURL+"/api/agent/webhooks/imessage/app1?secret=wrong",
					strings.NewReader(string(body)))
			}
			if tc.name == PlatformTelegram {
				badReq.Header.Set("X-Telegram-Bot-Api-Secret-Token", "wrong")
			}
			if tc.name == PlatformWeChat {
				badReq.Header.Set("Authorization", "Bearer wrong")
			}
			if tc.name == PlatformFeishu {
				badReq = httptest.NewRequest(http.MethodPost, serverURL, strings.NewReader(`{"header":{"token":"wrong"}}`))
			}
			if tc.name == PlatformQQ {
				badReq.Header.Set("X-Signature-Ed25519", strings.Repeat("0", 128))
			}
			if tc.name == PlatformDiscord {
				badReq.Header.Set("X-Signature-Ed25519", strings.Repeat("0", 128))
			}
			if tc.name == PlatformDingTalk {
				badReq.Header.Set("sign", "bad")
			}
			if tc.name == PlatformSlack {
				badReq.Header.Set("x-slack-signature", "v0=bad")
			}
			if tc.name == PlatformWeCom {
				badReq.Header.Set("x-lobehub-wecom-signature", "00")
			}
			if tc.name == PlatformLine {
				badReq.Header.Set("x-line-signature", "bad")
			}
			if _, err := adapter.VerifyWebhook(context.Background(), badReq); err == nil {
				t.Fatal("VerifyWebhook accepted invalid credentials")
			}

			sendTarget := ReplyTarget{ChatID: msg.ChatID, ThreadID: msg.ThreadID, MessageID: msg.MessageID, SessionWebhook: msg.SessionWebhook, ReplyToken: msg.ReplyToken}
			if tc.reply.Target == (ReplyTarget{}) {
				reply := Reply{Target: sendTarget, Content: "reply text"}
				if tc.name == PlatformDingTalk {
					reply.Target.SessionWebhook = serverURL + "/session"
				}
				result, err := adapter.SendReply(context.Background(), reply)
				if err != nil {
					t.Fatalf("SendReply: %v", err)
				}
				if result == nil || result.MessageID == "" || result.ChatID == "" {
					t.Fatalf("SendReply result = %+v", result)
				}
				tc.checkSend(t, fake.last())
			} else {
				reply := tc.reply
				if strings.Contains(reply.Target.SessionWebhook, "SESSION_URL") {
					reply.Target.SessionWebhook = strings.ReplaceAll(reply.Target.SessionWebhook, "SESSION_URL", serverURL+"/session")
				}
				result, err := adapter.SendReply(context.Background(), reply)
				if err != nil {
					t.Fatalf("SendReply: %v", err)
				}
				if result == nil || result.MessageID == "" {
					t.Fatalf("SendReply result = %+v", result)
				}
			}
			update := StreamUpdate{
				Target:    sendTarget,
				MessageID: "m1",
				Content:   "updated text",
			}
			if tc.name == PlatformDingTalk {
				update.Target.SessionWebhook = serverURL + "/session"
			}
			updateResult, err := adapter.StreamUpdate(context.Background(), update)
			if err != nil {
				t.Fatalf("StreamUpdate: %v", err)
			}
			if updateResult == nil || updateResult.Updated != tc.expectUpdated {
				t.Fatalf("StreamUpdate result = %+v, want updated=%v", updateResult, tc.expectUpdated)
			}
		})
	}
}

func platformCases(now time.Time) []platformCase {
	tsSeconds := fmt.Sprintf("%d", now.Unix())
	tsMillis := fmt.Sprintf("%d", now.UnixMilli())
	imSecret := "im-secret"
	return []platformCase{
		{
			name: PlatformDiscord,
			credentials: func(secret string) map[string]string {
				return map[string]string{"botToken": "discord-token", "publicKey": ed25519PublicKeyHex("discord-secret")}
			},
			probePath: "/users/@me",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch {
				case r.URL.Path == "/users/@me":
					return 200, `{"id":"bot1"}`
				case r.Method == http.MethodPatch:
					return 200, `{"id":"m1","channel_id":"c1"}`
				default:
					return 200, `{"id":"m2","channel_id":"c1"}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				req := httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/discord/app1", strings.NewReader(string(body)))
				ts := tsSeconds
				_, sig := signEd25519("discord-secret", ts, body)
				req.Header.Set("X-Signature-Timestamp", ts)
				req.Header.Set("X-Signature-Ed25519", sig)
				return req
			},
			payload: `{"id":"i1","type":2,"channel_id":"c1","guild_id":"g1","member":{"user":{"id":"u1","username":"alice"}},"data":{"name":"ask","options":[{"name":"q","value":"hello"}]}}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "c1" || msg.UserID != "u1" || !strings.Contains(msg.Text, "hello") || !msg.MentionsBot {
					t.Fatalf("discord inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if rec.Path != "/channels/c1/messages" || !strings.Contains(rec.Body, "reply text") || rec.Header.Get("Authorization") != "Bot discord-token" {
					t.Fatalf("discord send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "c1"}, MessageID: "m1", Content: "updated text"},
			expectUpdated: true,
		},
		{
			name: PlatformSlack,
			credentials: func(secret string) map[string]string {
				return map[string]string{"botToken": "slack-token", "signingSecret": secret}
			},
			settings:  map[string]any{"botUserId": "UBOT"},
			probePath: "/auth.test",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch r.URL.Path {
				case "/auth.test":
					return 200, `{"ok":true,"user_id":"UBOT"}`
				case "/chat.update":
					return 200, `{"ok":true,"ts":"111.222","channel":"C1"}`
				default:
					return 200, `{"ok":true,"ts":"222.333","channel":"C1"}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				req := httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/slack/app1", strings.NewReader(string(body)))
				ts := tsSeconds
				req.Header.Set("X-Slack-Request-Timestamp", ts)
				req.Header.Set("X-Slack-Signature", "v0="+hmacSHA256Hex("test-secret", "v0:"+ts+":", string(body)))
				return req
			},
			payload: `{"type":"event_callback","team_id":"t1","event":{"type":"app_mention","channel":"C1","ts":"111.222","thread_ts":"111.000","user":"U1","text":"<@UBOT> hello"}}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "C1" || msg.ThreadID != "111.000" || !msg.MentionsBot || !strings.Contains(msg.Text, "hello") {
					t.Fatalf("slack inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if rec.Path != "/chat.postMessage" || !strings.Contains(rec.Body, "reply text") {
					t.Fatalf("slack send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "C1", ThreadID: "111.000"}, MessageID: "111.222", Content: "updated text"},
			expectUpdated: true,
		},
		{
			name: PlatformTelegram,
			credentials: func(secret string) map[string]string {
				return map[string]string{"botToken": "tg-token", "secretToken": secret}
			},
			probePath: "/bottg-token/getMe",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/getMe"):
					return 200, `{"ok":true,"result":{"id":1}}`
				case strings.HasSuffix(r.URL.Path, "/editMessageText"):
					return 200, `{"ok":true,"result":{"message_id":11}}`
				default:
					return 200, `{"ok":true,"result":{"message_id":11,"chat":{"id":42}}}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				req := httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/telegram/app1", strings.NewReader(string(body)))
				req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "test-secret")
				return req
			},
			payload: `{"update_id":1,"message":{"message_id":10,"from":{"id":42,"username":"alice"},"chat":{"id":42,"type":"private"},"text":"hello"}}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "42" || msg.UserID != "42" || !msg.IsDirect || msg.Text != "hello" {
					t.Fatalf("telegram inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if !strings.HasSuffix(rec.Path, "/sendMessage") || !strings.Contains(rec.Body, "reply text") {
					t.Fatalf("telegram send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "42"}, MessageID: "11", Content: "updated text"},
			expectUpdated: true,
		},
		{
			name: PlatformFeishu,
			credentials: func(secret string) map[string]string {
				return map[string]string{"appSecret": secret, "verificationToken": "vtoken"}
			},
			probePath: "/open-apis/auth/v3/tenant_access_token/internal",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch {
				case strings.Contains(r.URL.Path, "tenant_access_token"):
					return 200, `{"code":0,"tenant_access_token":"feishu-token","expire":7200}`
				case r.Method == http.MethodPatch:
					return 200, `{"code":0}`
				default:
					return 200, `{"code":0,"data":{"message_id":"om2"}}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				return httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/feishu/app1", strings.NewReader(string(body)))
			},
			payload: `{"schema":"2.0","header":{"event_type":"im.message.receive_v1","token":"vtoken","tenant_key":"t1"},"event":{"sender":{"sender_id":{"open_id":"ou1"}},"message":{"message_id":"om1","chat_id":"oc1","chat_type":"p2p","message_type":"text","content":"{\"text\":\"hello\"}","create_time":"1700000000000"}}}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "oc1" || msg.UserID != "ou1" || msg.Text != "hello" || !msg.IsDirect {
					t.Fatalf("feishu inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if !strings.Contains(rec.Path, "/open-apis/im/v1/messages") || rec.Header.Get("Authorization") != "Bearer feishu-token" || !strings.Contains(rec.Body, "reply text") {
					t.Fatalf("feishu send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "oc1"}, MessageID: "om2", Content: "updated text"},
			expectUpdated: true,
		},
		{
			name: PlatformDingTalk,
			credentials: func(secret string) map[string]string {
				return map[string]string{"clientSecret": secret, "appKey": "ding-app"}
			},
			probePath: "/v1.0/oauth2/accessToken",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch {
				case r.URL.Path == "/v1.0/oauth2/accessToken":
					return 200, `{"accessToken":"ding-token","expireIn":7200}`
				case r.URL.Path == "/session":
					return 200, `{"errcode":0,"processQueryKey":"pq1"}`
				default:
					return 200, `{"processQueryKey":"pq2"}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				req := httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/dingtalk/app1", strings.NewReader(string(body)))
				req.Header.Set("timestamp", tsMillis)
				sign := base64.StdEncoding.EncodeToString([]byte(hmacSHA256Raw("test-secret", tsMillis+"\n"+"test-secret")))
				req.Header.Set("sign", sign)
				return req
			},
			payload: `{"msgtype":"text","text":{"content":"hello"},"msgId":"dm1","conversationId":"cid1","conversationType":"1","senderId":"u1","senderNick":"Alice","sessionWebhook":"SESSION_URL","createAt":1766390400000}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "cid1" || msg.UserID != "u1" || msg.Text != "hello" || msg.SessionWebhook == "" {
					t.Fatalf("dingtalk inbound = %+v", msg)
				}
			},
			reply: Reply{Target: ReplyTarget{ChatID: "cid1", SessionWebhook: "SESSION_URL"}, Content: "reply text"},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if !strings.Contains(rec.Body, "reply text") {
					t.Fatalf("dingtalk send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "cid1"}, MessageID: "dm1", Content: "updated text"},
			expectUpdated: false,
		},
		{
			name: PlatformWeChat,
			credentials: func(secret string) map[string]string {
				return map[string]string{"botToken": "wechat-token", "botId": "wxbot", "webhookToken": "wechat-webhook"}
			},
			probePath: "/ilink/bot/getupdates",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch r.URL.Path {
				case "/ilink/bot/getupdates":
					return 200, `{"ret":0,"msgs":[],"get_updates_buf":""}`
				default:
					return 200, `{"ret":0}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				req := httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/wechat/app1", strings.NewReader(string(body)))
				req.Header.Set("Authorization", "Bearer wechat-webhook")
				return req
			},
			payload: `{"message_id":123,"from_user_id":"wxu1","context_token":"ctx1","message_type":1,"message_state":2,"item_list":[{"type":1,"text_item":{"text":"hello"}}],"create_time_ms":1766390400000}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "wxu1" || msg.Text != "hello" || msg.ReplyToken != "ctx1" {
					t.Fatalf("wechat inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if rec.Path != "/ilink/bot/sendmessage" || !strings.Contains(rec.Body, "reply text") || !strings.Contains(rec.Body, "ctx1") {
					t.Fatalf("wechat send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "wxu1"}, MessageID: "123", Content: "updated text"},
			expectUpdated: false,
		},
		{
			name: PlatformWeCom,
			credentials: func(secret string) map[string]string {
				return map[string]string{"secret": secret}
			},
			probePath: "/cgi-bin/aibot/subscribe",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch r.URL.Path {
				case "/cgi-bin/aibot/subscribe":
					return 200, `{"errcode":0}`
				default:
					return 200, `{"errcode":0,"headers":{"req_id":"req1"}}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				req := httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/wecom/app1", strings.NewReader(string(body)))
				req.Header.Set("x-lobehub-wecom-timestamp", tsMillis)
				req.Header.Set("x-lobehub-wecom-signature", hmacSHA256Hex("test-secret", tsMillis+".", string(body)))
				return req
			},
			payload: `{"cmd":"aibot_msg_callback","headers":{"req_id":"req1"},"body":{"aibotid":"app1","chatid":"chat1","chattype":"group","from":{"userid":"u1"},"msgid":"wm1","msgtype":"text","text":{"content":"hello"}}}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "chat1" || msg.UserID != "u1" || msg.Text != "hello" || msg.ReplyToken != "req1" {
					t.Fatalf("wecom inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if rec.Path != "/cgi-bin/aibot/send" || !strings.Contains(rec.Body, "reply text") {
					t.Fatalf("wecom send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "chat1", ReplyToken: "req1"}, MessageID: "wm1", Content: "updated text"},
			expectUpdated: false,
		},
		{
			name: PlatformQQ,
			credentials: func(secret string) map[string]string {
				return map[string]string{"clientSecret": secret}
			},
			probePath: "/app/getAppAccessToken",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch {
				case r.URL.Path == "/app/getAppAccessToken":
					return 200, `{"access_token":"qq-token","expires_in":7200}`
				default:
					return 200, `{"id":"qm2","timestamp":"2026-12-22T00:00:01Z"}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				req := httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/qq/app1", strings.NewReader(string(body)))
				ts := tsSeconds
				_, sig := signEd25519("test-secret", ts, body)
				req.Header.Set("X-Signature-Timestamp", ts)
				req.Header.Set("X-Signature-Ed25519", sig)
				return req
			},
			payload: `{"op":0,"id":"evt1","t":"C2C_MESSAGE_CREATE","d":{"id":"qm1","content":"hello","author":{"id":"qu1","username":"Alice"},"timestamp":"2026-12-22T00:00:00Z"}}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "qu1" || msg.UserID != "qu1" || msg.Text != "hello" || !msg.IsDirect || !strings.HasPrefix(msg.ThreadID, "qq:c2c:") {
					t.Fatalf("qq inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if rec.Path != "/v2/users/qu1/messages" || !strings.Contains(rec.Body, "reply text") || rec.Header.Get("Authorization") != "QQBot qq-token" {
					t.Fatalf("qq send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "qu1", ThreadID: "qq:c2c:qu1"}, MessageID: "qm1", Content: "updated text"},
			expectUpdated: false,
		},
		{
			name: PlatformLine,
			credentials: func(secret string) map[string]string {
				return map[string]string{"channelAccessToken": "line-token", "channelSecret": secret}
			},
			probePath: "/v2/bot/info",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch r.URL.Path {
				case "/v2/bot/info":
					return 200, `{"userId":"bot1","displayName":"Bot"}`
				default:
					return 200, `{}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				req := httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/line/app1", strings.NewReader(string(body)))
				req.Header.Set("X-Line-Signature", hmacSHA256Base64("test-secret", string(body)))
				return req
			},
			payload: `{"events":[{"type":"message","replyToken":"rt","source":{"type":"user","userId":"lu1"},"timestamp":1766390400000,"message":{"id":"lm1","type":"text","text":"hello"}}]}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "lu1" || msg.UserID != "lu1" || msg.Text != "hello" || msg.ThreadID != "line:user:lu1" {
					t.Fatalf("line inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if rec.Path != "/v2/bot/message/push" || !strings.Contains(rec.Body, "reply text") || rec.Header.Get("Authorization") != "Bearer line-token" {
					t.Fatalf("line send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "lu1", ThreadID: "line:user:lu1"}, MessageID: "lm1", Content: "updated text"},
			expectUpdated: false,
		},
		{
			name: PlatformIMessage,
			credentials: func(secret string) map[string]string {
				return map[string]string{"webhookSecret": imSecret}
			},
			probePath: "/ping",
			respond: func(r *http.Request, body []byte) (int, string) {
				switch r.URL.Path {
				case "/ping":
					return 200, `{}`
				default:
					return 200, `{"guid":"im2","tempGuid":"tmp2"}`
				}
			},
			buildRequest: func(t *testing.T, url string, cfg Config, body []byte) *http.Request {
				return httptest.NewRequest(http.MethodPost, url+"/api/agent/webhooks/imessage/app1?secret="+imSecret, strings.NewReader(string(body)))
			},
			payload: `{"type":"new-message","data":{"guid":"im1","text":"hello","isFromMe":false,"chats":[{"guid":"iMessage;-;+1555"}],"handle":{"address":"+1555"}}}`,
			checkInbound: func(t *testing.T, msg InboundMessage) {
				if msg.ChatID != "iMessage;-;+1555" || msg.UserID != "+1555" || msg.Text != "hello" {
					t.Fatalf("imessage inbound = %+v", msg)
				}
			},
			checkSend: func(t *testing.T, rec recordedRequest) {
				if rec.Path != "/sendText" || !strings.Contains(rec.Body, "reply text") {
					t.Fatalf("imessage send request = %+v", rec)
				}
			},
			update:        StreamUpdate{Target: ReplyTarget{ChatID: "iMessage;-;+1555"}, MessageID: "im1", Content: "updated text"},
			expectUpdated: false,
		},
	}
}

func ed25519PublicKeyHex(seedSource string) string {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = seedSource[i%len(seedSource)]
	}
	private := ed25519.NewKeyFromSeed(seed)
	return hex.EncodeToString(private.Public().(ed25519.PublicKey))
}

func hmacSHA256Raw(secret string, message string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(message))
	return mac.Sum(nil)
}

var _ = json.Valid
