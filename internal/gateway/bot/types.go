// Package bot implements the unified BotAdapter contract and the ten IM
// platform adapters used by lobe-gateway (§6.6 Bot Gateway).
package bot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// Platform identifiers. The ten platforms required by the migration spec.
const (
	PlatformDiscord  = "discord"
	PlatformSlack    = "slack"
	PlatformTelegram = "telegram"
	PlatformFeishu   = "feishu"
	PlatformDingTalk = "dingtalk"
	PlatformWeChat   = "wechat"
	PlatformWeCom    = "wecom"
	PlatformQQ       = "qq"
	PlatformLine     = "line"
	PlatformIMessage = "imessage"
)

// Platforms returns the supported platform identifiers in deterministic order.
func Platforms() []string {
	return []string{
		PlatformDiscord,
		PlatformSlack,
		PlatformTelegram,
		PlatformFeishu,
		PlatformDingTalk,
		PlatformWeChat,
		PlatformWeCom,
		PlatformQQ,
		PlatformLine,
		PlatformIMessage,
	}
}

var (
	// ErrInvalidConfig is returned when a platform bot configuration is incomplete.
	ErrInvalidConfig = errors.New("gateway/bot: invalid configuration")
	// ErrUnsupportedPlatform is returned for unknown platform identifiers.
	ErrUnsupportedPlatform = errors.New("gateway/bot: unsupported platform")
	// ErrNotRegistered is returned when no adapter owns a platform/application.
	ErrNotRegistered = errors.New("gateway/bot: bot is not registered")
	// ErrVerification is returned when webhook authentication fails.
	ErrVerification = errors.New("gateway/bot: webhook verification failed")
	// ErrBadWebhook is returned when a verified webhook cannot be parsed.
	ErrBadWebhook = errors.New("gateway/bot: invalid webhook payload")
	// ErrSendFailed is returned when a platform API call fails.
	ErrSendFailed = errors.New("gateway/bot: platform request failed")
	// ErrUnsupported is returned for platform features that are not available.
	ErrUnsupported = errors.New("gateway/bot: unsupported platform operation")
	// ErrClosed is returned after an adapter or manager has stopped.
	ErrClosed = errors.New("gateway/bot: closed")
)

// Config describes one registered bot. Credentials are per-platform maps
// matching the baseline bot provider credentials shape. They are never logged.
type Config struct {
	Platform      string
	ApplicationID string
	TenantID      string
	UserID        string
	DeviceID      string
	Credentials   map[string]string
	Settings      map[string]any
	// APIBaseURL overrides the platform API origin (local fake servers/tests).
	APIBaseURL string
	// HTTPClient optionally overrides the outbound HTTP client.
	HTTPClient *http.Client
	// Clock optionally overrides time.Now for signature tolerance and ids.
	Clock func() time.Time
	// DesktopBridge optionally overrides the iMessage desktop bridge transport.
	DesktopBridge DesktopBridge
}

func (c Config) clone() Config {
	out := c
	if len(c.Credentials) > 0 {
		out.Credentials = make(map[string]string, len(c.Credentials))
		for key, value := range c.Credentials {
			out.Credentials[key] = value
		}
	}
	if len(c.Settings) > 0 {
		out.Settings = make(map[string]any, len(c.Settings))
		for key, value := range c.Settings {
			out.Settings[key] = value
		}
	}
	return out
}

// Credential returns a trimmed credential value.
func (c Config) Credential(keys ...string) string {
	for _, key := range keys {
		if value := c.Credentials[key]; value != "" {
			return value
		}
	}
	return ""
}

// Setting returns a string setting value.
func (c Config) Setting(key string) string {
	if c.Settings == nil {
		return ""
	}
	value, ok := c.Settings[key]
	if !ok {
		return ""
	}
	text, _ := value.(string)
	return text
}

// Key returns the unique adapter key platform + application id.
func (c Config) Key() string {
	return c.Platform + "/" + c.ApplicationID
}

// Attachment is a platform-neutral bot attachment descriptor.
type Attachment struct {
	Type       string `json:"type,omitempty"`
	Name       string `json:"name,omitempty"`
	MIMEType   string `json:"mimeType,omitempty"`
	DataBase64 string `json:"dataBase64,omitempty"`
	FetchURL   string `json:"fetchUrl,omitempty"`
	Size       int64  `json:"size,omitempty"`
}

// InboundMessage is one parsed platform message delivered to lobe-core.
type InboundMessage struct {
	Platform       string          `json:"platform"`
	ApplicationID  string          `json:"applicationId"`
	TenantID       string          `json:"tenantId,omitempty"`
	MessageID      string          `json:"messageId"`
	ChatID         string          `json:"chatId"`
	ThreadID       string          `json:"threadId,omitempty"`
	UserID         string          `json:"userId"`
	UserName       string          `json:"userName,omitempty"`
	Text           string          `json:"text"`
	IsDirect       bool            `json:"isDirect"`
	MentionsBot    bool            `json:"mentionsBot"`
	Attachments    []Attachment    `json:"attachments,omitempty"`
	Timestamp      time.Time       `json:"timestamp"`
	SessionWebhook string          `json:"sessionWebhook,omitempty"`
	ReplyToken     string          `json:"replyToken,omitempty"`
	Raw            json.RawMessage `json:"raw,omitempty"`
}

// ReplyTarget identifies the destination of a reply or stream update.
type ReplyTarget struct {
	ChatID         string `json:"chatId"`
	ThreadID       string `json:"threadId,omitempty"`
	MessageID      string `json:"messageId,omitempty"`
	SessionWebhook string `json:"sessionWebhook,omitempty"`
	ReplyToken     string `json:"replyToken,omitempty"`
}

// Reply is one outbound message.
type Reply struct {
	Target      ReplyTarget  `json:"target"`
	Content     string       `json:"content"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// StreamUpdate is one incremental or final edit for a previously sent reply.
type StreamUpdate struct {
	Target    ReplyTarget `json:"target"`
	MessageID string      `json:"messageId,omitempty"`
	Content   string      `json:"content,omitempty"`
	Delta     string      `json:"delta,omitempty"`
	Final     bool        `json:"final"`
}

// SendResult reports the platform message reference created or updated.
type SendResult struct {
	Platform  string          `json:"platform"`
	MessageID string          `json:"messageId"`
	ChatID    string          `json:"chatId"`
	ThreadID  string          `json:"threadId,omitempty"`
	Updated   bool            `json:"updated"`
	Raw       json.RawMessage `json:"raw,omitempty"`
}

// VerifiedWebhook is a webhook request whose signature/authentication has
// already been verified by the adapter. Response fields let a platform
// challenge/ping be answered directly without parsing messages.
type VerifiedWebhook struct {
	Platform       string
	Payload        []byte
	Timestamp      time.Time
	Headers        http.Header
	Query          url.Values
	Method         string
	Path           string
	ResponseStatus int
	ResponseBody   []byte
	ResponseType   string
}

// HasCannedResponse reports whether the webhook should be answered directly.
func (w *VerifiedWebhook) HasCannedResponse() bool {
	return w != nil && w.ResponseStatus != 0
}

// InboundHandler handles one parsed inbound message.
type InboundHandler func(ctx context.Context, msg InboundMessage) error

// Adapter is the unified BotAdapter contract from §6.6:
// Connect / VerifyWebhook / ParseInbound / SendReply / StreamUpdate.
type Adapter interface {
	Platform() string
	Config() Config
	// Connect runs until ctx is canceled or the connection fails. For webhook
	// platforms it validates credentials and then waits for shutdown.
	Connect(ctx context.Context, handler InboundHandler) error
	VerifyWebhook(ctx context.Context, req *http.Request) (*VerifiedWebhook, error)
	ParseInbound(ctx context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error)
	SendReply(ctx context.Context, reply Reply) (*SendResult, error)
	StreamUpdate(ctx context.Context, update StreamUpdate) (*SendResult, error)
	Close(ctx context.Context) error
}

// InboundSink receives parsed inbound messages (the internal gRPC client in
// production, or a fake in tests).
type InboundSink interface {
	DeliverInbound(ctx context.Context, msg InboundMessage) (operationID string, err error)
}

// InboundSinkFunc adapts a function to InboundSink.
type InboundSinkFunc func(ctx context.Context, msg InboundMessage) (string, error)

// DeliverInbound implements InboundSink.
func (f InboundSinkFunc) DeliverInbound(ctx context.Context, msg InboundMessage) (string, error) {
	if f == nil {
		return "", ErrSendFailed
	}
	return f(ctx, msg)
}
