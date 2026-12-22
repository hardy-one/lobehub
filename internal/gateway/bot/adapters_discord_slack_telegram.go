package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

// ---------------- Discord ----------------

func newDiscordAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://discord.com/api/v10")
	token := cfg.Credential("botToken")
	headers := map[string]string{"Authorization": "Bot " + token}
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodGet, api+"/users/@me", headers, nil)
			if err != nil {
				return fmt.Errorf("%w: discord connect: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return errorFromStatus(PlatformDiscord, status, raw)
			}
			return nil
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseDiscordInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: func(ctx context.Context, reply Reply) (*SendResult, error) {
			return sendDiscordReply(ctx, cfg, api, headers, reply)
		},
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			if strings.TrimSpace(update.MessageID) == "" {
				return sendDiscordReply(ctx, cfg, api, headers, Reply{
					Target: update.Target, Content: firstNonEmpty(update.Content, update.Delta),
				})
			}
			channel := firstNonEmpty(update.Target.ThreadID, update.Target.ChatID)
			if channel == "" {
				return nil, fmt.Errorf("%w: discord chat id is required", ErrUnsupported)
			}
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPatch,
				api+"/channels/"+channel+"/messages/"+update.MessageID, headers,
				map[string]any{"content": firstNonEmpty(update.Content, update.Delta)})
			if err != nil {
				return nil, fmt.Errorf("%w: discord update: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformDiscord, status, raw)
			}
			obj, _ := jsonObject(raw)
			return &SendResult{
				Platform:  PlatformDiscord,
				MessageID: firstNonEmpty(stringAt(obj, "id"), update.MessageID),
				ChatID:    firstNonEmpty(stringAt(obj, "channel_id"), channel),
				ThreadID:  update.Target.ThreadID,
				Updated:   true,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		verified, err := verifyWithAuthn(ctx, req, PlatformDiscord, &authn.DiscordWebhookVerifier{
			PublicKeyHex: cfg.Credential("publicKey"),
			Clock:        adapter.clock,
		})
		if err != nil {
			return nil, err
		}
		if payload, parseErr := jsonObject(verified.Payload); parseErr == nil {
			if typeCode, ok := payload["type"].(float64); ok && int(typeCode) == 1 {
				body, _ := responseJSON(map[string]any{"type": 1})
				verified.ResponseStatus = http.StatusOK
				verified.ResponseType = "application/json"
				verified.ResponseBody = body
			}
		}
		return verified, nil
	}
	return &adapter
}

func sendDiscordReply(
	ctx context.Context,
	cfg Config,
	api string,
	headers map[string]string,
	reply Reply,
) (*SendResult, error) {
	channel := firstNonEmpty(reply.Target.ThreadID, reply.Target.ChatID)
	if channel == "" {
		return nil, fmt.Errorf("%w: discord chat id is required", ErrUnsupported)
	}
	status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
		api+"/channels/"+channel+"/messages", headers, map[string]any{"content": reply.Content})
	if err != nil {
		return nil, fmt.Errorf("%w: discord send: %v", ErrSendFailed, err)
	}
	if status < 200 || status >= 300 {
		return nil, errorFromStatus(PlatformDiscord, status, raw)
	}
	obj, _ := jsonObject(raw)
	return &SendResult{
		Platform:  PlatformDiscord,
		MessageID: stringAt(obj, "id"),
		ChatID:    firstNonEmpty(stringAt(obj, "channel_id"), reply.Target.ChatID),
		ThreadID:  reply.Target.ThreadID,
		Raw:       append(json.RawMessage(nil), raw...),
	}, nil
}

func parseDiscordInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	typeCode := 0
	if value, ok := payload["type"].(float64); ok {
		typeCode = int(value)
	}
	message := InboundMessage{
		Platform:      PlatformDiscord,
		ApplicationID: cfg.ApplicationID,
		TenantID:      cfg.TenantID,
		Timestamp:     ts,
		Raw:           append(json.RawMessage(nil), raw...),
	}
	if typeCode == 2 || typeCode == 3 {
		message.MessageID = stringAt(payload, "id")
		message.ChatID = stringAt(payload, "channel_id")
		author := objectAt(objectAt(payload, "member"), "user")
		if author == nil {
			author = objectAt(payload, "user")
		}
		message.UserID = stringAt(author, "id")
		message.UserName = stringAt(author, "username")
		data := objectAt(payload, "data")
		message.Text = discordInteractionText(data)
		message.MentionsBot = true
		message.IsDirect = stringAt(payload, "guild_id") == ""
		return []InboundMessage{message}
	}
	if typeCode != 0 || stringAt(payload, "content") == "" && len(arrayAt(payload, "attachments")) == 0 {
		return nil
	}
	message.MessageID = stringAt(payload, "id")
	message.ChatID = stringAt(payload, "channel_id")
	message.ThreadID = stringAt(payload, "thread_id")
	message.IsDirect = stringAt(payload, "guild_id") == ""
	author := objectAt(payload, "author")
	message.UserID = stringAt(author, "id")
	message.UserName = stringAt(author, "username")
	message.Text = stringAt(payload, "content")
	botUserID := cfg.Setting("botUserId")
	for _, mention := range arrayAt(payload, "mentions") {
		if obj, ok := mention.(map[string]any); ok {
			if botUserID != "" && stringAt(obj, "id") == botUserID {
				message.MentionsBot = true
			}
		}
	}
	if botUserID != "" && strings.Contains(message.Text, "<@"+botUserID+">") {
		message.MentionsBot = true
	}
	if message.MentionsBot {
		if botUserID != "" {
			message.Text = strings.ReplaceAll(message.Text, "<@"+botUserID+">", "")
			message.Text = strings.TrimSpace(message.Text)
		}
	}
	for _, item := range arrayAt(payload, "attachments") {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		message.Attachments = append(message.Attachments, Attachment{
			Type:     "file",
			Name:     stringAt(obj, "filename"),
			MIMEType: stringAt(obj, "content_type"),
			FetchURL: stringAt(obj, "url"),
			Size:     int64FromAny(obj["size"]),
		})
	}
	return []InboundMessage{message}
}

func discordInteractionText(data map[string]any) string {
	if data == nil {
		return ""
	}
	if text := stringAt(data, "content"); text != "" {
		return text
	}
	name := stringAt(data, "name")
	var values []string
	for _, option := range arrayAt(data, "options") {
		if obj, ok := option.(map[string]any); ok {
			if value := firstNonEmpty(stringAt(obj, "value"), stringAt(obj, "name")); value != "" {
				values = append(values, value)
			}
		}
	}
	if len(values) > 0 {
		return strings.TrimSpace(name + " " + strings.Join(values, " "))
	}
	return name
}

// ---------------- Slack ----------------

func newSlackAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://slack.com/api")
	headers := map[string]string{"Authorization": "Bearer " + cfg.Credential("botToken")}
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost, api+"/auth.test", headers, map[string]any{})
			if err != nil {
				return fmt.Errorf("%w: slack connect: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return errorFromStatus(PlatformSlack, status, raw)
			}
			obj, _ := jsonObject(raw)
			if ok, exists := obj["ok"].(bool); exists && !ok {
				return fmt.Errorf("%w: slack auth.test failed", ErrSendFailed)
			}
			return nil
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseSlackInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: func(ctx context.Context, reply Reply) (*SendResult, error) {
			body := map[string]any{"channel": reply.Target.ChatID, "text": reply.Content}
			if reply.Target.ThreadID != "" {
				body["thread_ts"] = reply.Target.ThreadID
			}
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost, api+"/chat.postMessage", headers, body)
			if err != nil {
				return nil, fmt.Errorf("%w: slack send: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformSlack, status, raw)
			}
			obj, _ := jsonObject(raw)
			if ok, exists := obj["ok"].(bool); exists && !ok {
				return nil, fmt.Errorf("%w: slack chat.postMessage: %s", ErrSendFailed, stringAt(obj, "error"))
			}
			return &SendResult{
				Platform:  PlatformSlack,
				MessageID: stringAt(obj, "ts"),
				ChatID:    firstNonEmpty(stringAt(obj, "channel"), reply.Target.ChatID),
				ThreadID:  reply.Target.ThreadID,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		},
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			if update.MessageID == "" {
				return nil, fmt.Errorf("%w: slack message ts is required", ErrUnsupported)
			}
			body := map[string]any{
				"channel": update.Target.ChatID,
				"ts":      update.MessageID,
				"text":    firstNonEmpty(update.Content, update.Delta),
			}
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost, api+"/chat.update", headers, body)
			if err != nil {
				return nil, fmt.Errorf("%w: slack update: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformSlack, status, raw)
			}
			obj, _ := jsonObject(raw)
			if ok, exists := obj["ok"].(bool); exists && !ok {
				return nil, fmt.Errorf("%w: slack chat.update: %s", ErrSendFailed, stringAt(obj, "error"))
			}
			return &SendResult{
				Platform:  PlatformSlack,
				MessageID: firstNonEmpty(stringAt(obj, "ts"), update.MessageID),
				ChatID:    update.Target.ChatID,
				ThreadID:  update.Target.ThreadID,
				Updated:   true,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		verified, err := verifyWithAuthn(ctx, req, PlatformSlack, &authn.SlackWebhookVerifier{
			SigningSecret: cfg.Credential("signingSecret"),
			Clock:         adapter.clock,
		})
		if err != nil {
			return nil, err
		}
		if payload, parseErr := jsonObject(verified.Payload); parseErr == nil {
			if stringAt(payload, "type") == "url_verification" {
				if challenge := stringAt(payload, "challenge"); challenge != "" {
					verified.ResponseStatus = http.StatusOK
					verified.ResponseType = "text/plain"
					verified.ResponseBody = []byte(challenge)
				}
			}
		}
		return verified, nil
	}
	return &adapter
}

func parseSlackInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	eventType := stringAt(payload, "type")
	if eventType != "event_callback" {
		return nil
	}
	event := objectAt(payload, "event")
	if event == nil {
		return nil
	}
	kind := stringAt(event, "type")
	if kind != "message" && kind != "app_mention" {
		return nil
	}
	if stringAt(event, "bot_id") != "" || stringAt(event, "subtype") == "bot_message" {
		return nil
	}
	message := InboundMessage{
		Platform:      PlatformSlack,
		ApplicationID: cfg.ApplicationID,
		TenantID:      firstNonEmpty(stringAt(payload, "team_id"), cfg.TenantID),
		MessageID:     stringAt(event, "ts"),
		ChatID:        stringAt(event, "channel"),
		ThreadID:      stringAt(event, "thread_ts"),
		UserID:        stringAt(event, "user"),
		Text:          stringAt(event, "text"),
		IsDirect:      stringAt(event, "channel_type") == "im" || strings.HasPrefix(stringAt(event, "channel"), "D"),
		MentionsBot:   kind == "app_mention",
		Timestamp:     ts,
		Raw:           append(json.RawMessage(nil), raw...),
	}
	botUserID := cfg.Setting("botUserId")
	if botUserID != "" && strings.Contains(message.Text, "<@"+botUserID+">") {
		message.MentionsBot = true
		message.Text = strings.TrimSpace(strings.ReplaceAll(message.Text, "<@"+botUserID+">", ""))
	}
	for _, item := range arrayAt(event, "files") {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		message.Attachments = append(message.Attachments, Attachment{
			Type:     "file",
			Name:     stringAt(obj, "name"),
			MIMEType: stringAt(obj, "mimetype"),
			FetchURL: stringAt(obj, "url_private"),
			Size:     int64FromAny(obj["size"]),
		})
	}
	return []InboundMessage{message}
}

// ---------------- Telegram ----------------

func newTelegramAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://api.telegram.org")
	token := cfg.Credential("botToken")
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
				api+"/bot"+token+"/getMe", nil, map[string]any{})
			if err != nil {
				return fmt.Errorf("%w: telegram connect: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return errorFromStatus(PlatformTelegram, status, raw)
			}
			obj, _ := jsonObject(raw)
			if ok, exists := obj["ok"].(bool); exists && !ok {
				return fmt.Errorf("%w: telegram getMe failed", ErrSendFailed)
			}
			return nil
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseTelegramInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: func(ctx context.Context, reply Reply) (*SendResult, error) {
			if reply.Target.ChatID == "" {
				return nil, fmt.Errorf("%w: telegram chat id is required", ErrUnsupported)
			}
			body := map[string]any{"chat_id": reply.Target.ChatID, "text": reply.Content}
			if reply.Target.ThreadID != "" {
				body["message_thread_id"] = reply.Target.ThreadID
			}
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
				api+"/bot"+token+"/sendMessage", nil, body)
			if err != nil {
				return nil, fmt.Errorf("%w: telegram send: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformTelegram, status, raw)
			}
			obj, _ := jsonObject(raw)
			if ok, exists := obj["ok"].(bool); exists && !ok {
				return nil, fmt.Errorf("%w: telegram sendMessage failed", ErrSendFailed)
			}
			resultObj := objectAt(obj, "result")
			return &SendResult{
				Platform:  PlatformTelegram,
				MessageID: stringAt(resultObj, "message_id"),
				ChatID:    firstNonEmpty(stringAt(objectAt(resultObj, "chat"), "id"), reply.Target.ChatID),
				ThreadID:  reply.Target.ThreadID,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		},
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			if update.MessageID == "" {
				return nil, fmt.Errorf("%w: telegram message id is required", ErrUnsupported)
			}
			body := map[string]any{
				"chat_id":    update.Target.ChatID,
				"message_id": update.MessageID,
				"text":       firstNonEmpty(update.Content, update.Delta),
			}
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
				api+"/bot"+token+"/editMessageText", nil, body)
			if err != nil {
				return nil, fmt.Errorf("%w: telegram update: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformTelegram, status, raw)
			}
			obj, _ := jsonObject(raw)
			if ok, exists := obj["ok"].(bool); exists && !ok {
				return nil, fmt.Errorf("%w: telegram editMessageText failed", ErrSendFailed)
			}
			resultObj := objectAt(obj, "result")
			return &SendResult{
				Platform:  PlatformTelegram,
				MessageID: firstNonEmpty(stringAt(resultObj, "message_id"), update.MessageID),
				ChatID:    update.Target.ChatID,
				ThreadID:  update.Target.ThreadID,
				Updated:   true,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		return verifyWithAuthn(ctx, req, PlatformTelegram, &authn.TelegramWebhookVerifier{
			SecretToken: cfg.Credential("secretToken", "webhookSecret"),
			Clock:       adapter.clock,
		})
	}
	return &adapter
}

func parseTelegramInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	message := objectAt(payload, "message")
	if message == nil {
		message = objectAt(payload, "channel_post")
	}
	if message == nil {
		return nil
	}
	chat := objectAt(message, "chat")
	from := objectAt(message, "from")
	chatType := stringAt(chat, "type")
	text := firstNonEmpty(stringAt(message, "text"), stringAt(message, "caption"))
	msg := InboundMessage{
		Platform:      PlatformTelegram,
		ApplicationID: cfg.ApplicationID,
		TenantID:      cfg.TenantID,
		MessageID:     stringAt(message, "message_id"),
		ChatID:        stringAt(chat, "id"),
		ThreadID:      stringAt(message, "message_thread_id"),
		UserID:        stringAt(from, "id"),
		UserName:      firstNonEmpty(stringAt(from, "username"), stringAt(from, "first_name")),
		Text:          text,
		IsDirect:      chatType == "private",
		MentionsBot:   chatType == "private",
		Timestamp:     ts,
		Raw:           append(json.RawMessage(nil), raw...),
	}
	botUsername := cfg.Setting("botUsername")
	if botUsername != "" && strings.Contains(strings.ToLower(text), "@"+strings.ToLower(botUsername)) {
		msg.MentionsBot = true
	}
	for _, entity := range arrayAt(message, "entities") {
		if obj, ok := entity.(map[string]any); ok && stringAt(obj, "type") == "mention" {
			msg.MentionsBot = true
		}
	}
	return []InboundMessage{msg}
}

func int64FromAny(value any) int64 {
	switch typed := value.(type) {
	case float64:
		return int64(typed)
	case int:
		return int64(typed)
	case int64:
		return typed
	case json.Number:
		parsed, _ := typed.Int64()
		return parsed
	default:
		return 0
	}
}
