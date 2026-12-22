package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

// ---------------- Feishu / Lark ----------------

func newFeishuAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://open.feishu.cn")
	tokens := newTokenCache(cfg.Clock, func(ctx context.Context) (string, time.Duration, error) {
		status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
			api+"/open-apis/auth/v3/tenant_access_token/internal", nil, map[string]any{
				"app_id":     cfg.ApplicationID,
				"app_secret": cfg.Credential("appSecret"),
			})
		if err != nil {
			return "", 0, fmt.Errorf("%w: feishu token: %v", ErrSendFailed, err)
		}
		if status < 200 || status >= 300 {
			return "", 0, errorFromStatus(PlatformFeishu, status, raw)
		}
		obj, _ := jsonObject(raw)
		if code, ok := obj["code"].(float64); ok && int(code) != 0 {
			return "", 0, fmt.Errorf("%w: feishu token code %d", ErrSendFailed, int(code))
		}
		token := stringAt(obj, "tenant_access_token")
		if token == "" {
			return "", 0, fmt.Errorf("%w: feishu token missing", ErrSendFailed)
		}
		ttl := time.Duration(int64FromAny(obj["expire"])-60) * time.Second
		return token, ttl, nil
	})
	authHeader := func(ctx context.Context) (map[string]string, error) {
		token, err := tokens.get(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]string{"Authorization": "Bearer " + token}, nil
	}
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			_, err := tokens.get(ctx)
			return err
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseFeishuInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: func(ctx context.Context, reply Reply) (*SendResult, error) {
			headers, err := authHeader(ctx)
			if err != nil {
				return nil, err
			}
			content, _ := responseJSON(map[string]any{"text": reply.Content})
			body := map[string]any{
				"receive_id": reply.Target.ChatID,
				"msg_type":   "text",
				"content":    string(content),
			}
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
				api+"/open-apis/im/v1/messages?receive_id_type=chat_id", headers, body)
			if err != nil {
				return nil, fmt.Errorf("%w: feishu send: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformFeishu, status, raw)
			}
			obj, _ := jsonObject(raw)
			if code, ok := obj["code"].(float64); ok && int(code) != 0 {
				return nil, fmt.Errorf("%w: feishu send code %d", ErrSendFailed, int(code))
			}
			data := objectAt(obj, "data")
			return &SendResult{
				Platform:  PlatformFeishu,
				MessageID: stringAt(data, "message_id"),
				ChatID:    reply.Target.ChatID,
				ThreadID:  reply.Target.ThreadID,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		},
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			if update.MessageID == "" {
				return nil, fmt.Errorf("%w: feishu message id is required", ErrUnsupported)
			}
			headers, err := authHeader(ctx)
			if err != nil {
				return nil, err
			}
			content, _ := responseJSON(map[string]any{"text": firstNonEmpty(update.Content, update.Delta)})
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPatch,
				api+"/open-apis/im/v1/messages/"+url.PathEscape(update.MessageID), headers,
				map[string]any{"msg_type": "text", "content": string(content)})
			if err != nil {
				return nil, fmt.Errorf("%w: feishu update: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformFeishu, status, raw)
			}
			obj, _ := jsonObject(raw)
			if code, ok := obj["code"].(float64); ok && int(code) != 0 {
				return nil, fmt.Errorf("%w: feishu update code %d", ErrSendFailed, int(code))
			}
			return &SendResult{
				Platform:  PlatformFeishu,
				MessageID: update.MessageID,
				ChatID:    update.Target.ChatID,
				ThreadID:  update.Target.ThreadID,
				Updated:   true,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		verified, err := verifyWithAuthn(ctx, req, PlatformFeishu, &authn.FeishuWebhookVerifier{
			VerificationToken: cfg.Credential("verificationToken"),
			AppSecret:         cfg.Credential("appSecret"),
			EncryptKey:        cfg.Credential("encryptKey"),
			Clock:             adapter.clock,
		})
		if err != nil {
			return nil, err
		}
		if payload, parseErr := jsonObject(verified.Payload); parseErr == nil {
			if challenge := stringAt(payload, "challenge"); challenge != "" {
				body, _ := responseJSON(map[string]any{"challenge": challenge})
				verified.ResponseStatus = http.StatusOK
				verified.ResponseType = "application/json"
				verified.ResponseBody = body
			}
		}
		return verified, nil
	}
	return &adapter
}

func parseFeishuInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	header := objectAt(payload, "header")
	eventType := firstNonEmpty(stringAt(header, "event_type"), stringAt(payload, "type"))
	if eventType != "im.message.receive_v1" {
		return nil
	}
	event := objectAt(payload, "event")
	message := objectAt(event, "message")
	if message == nil {
		return nil
	}
	text := ""
	var attachments []Attachment
	if contentText := stringAt(message, "content"); contentText != "" {
		var content map[string]any
		if json.Unmarshal([]byte(contentText), &content) == nil {
			text = stringAt(content, "text")
			if text == "" {
				text = stringAt(content, "title")
			}
		}
	}
	sender := objectAt(event, "sender")
	senderID := objectAt(sender, "sender_id")
	msg := InboundMessage{
		Platform:      PlatformFeishu,
		ApplicationID: cfg.ApplicationID,
		TenantID:      firstNonEmpty(stringAt(header, "tenant_key"), cfg.TenantID),
		MessageID:     stringAt(message, "message_id"),
		ChatID:        stringAt(message, "chat_id"),
		ThreadID:      firstNonEmpty(stringAt(message, "root_id"), stringAt(message, "parent_id")),
		UserID:        firstNonEmpty(stringAt(senderID, "open_id"), stringAt(senderID, "user_id")),
		UserName:      stringAt(senderID, "union_id"),
		Text:          text,
		IsDirect:      stringAt(message, "chat_type") == "p2p",
		MentionsBot:   len(arrayAt(message, "mentions")) > 0 || stringAt(message, "chat_type") == "p2p",
		Attachments:   attachments,
		Timestamp:     ts,
		Raw:           append(json.RawMessage(nil), raw...),
	}
	if ts.IsZero() {
		if millis := int64FromAny(message["create_time"]); millis > 0 {
			msg.Timestamp = time.UnixMilli(millis)
		}
	}
	return []InboundMessage{msg}
}

// ---------------- DingTalk ----------------

func newDingTalkAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://api.dingtalk.com")
	tokens := newTokenCache(cfg.Clock, func(ctx context.Context) (string, time.Duration, error) {
		appKey := firstNonEmpty(cfg.Credential("appKey"), cfg.ApplicationID)
		status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
			api+"/v1.0/oauth2/accessToken", nil, map[string]any{
				"appKey":    appKey,
				"appSecret": cfg.Credential("clientSecret"),
			})
		if err != nil {
			return "", 0, fmt.Errorf("%w: dingtalk token: %v", ErrSendFailed, err)
		}
		if status < 200 || status >= 300 {
			return "", 0, errorFromStatus(PlatformDingTalk, status, raw)
		}
		obj, _ := jsonObject(raw)
		token := stringAt(obj, "accessToken")
		if token == "" {
			return "", 0, fmt.Errorf("%w: dingtalk access token missing", ErrSendFailed)
		}
		ttl := time.Duration(int64FromAny(obj["expireIn"])-300) * time.Second
		return token, ttl, nil
	})
	sendVia := func(ctx context.Context, reply Reply) (*SendResult, error) {
		target := reply.Target
		if target.SessionWebhook != "" {
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost, target.SessionWebhook, nil,
				map[string]any{"msgtype": "text", "text": map[string]any{"content": reply.Content}})
			if err != nil {
				return nil, fmt.Errorf("%w: dingtalk session send: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformDingTalk, status, raw)
			}
			return &SendResult{
				Platform:  PlatformDingTalk,
				MessageID: "dingtalk-session-" + tsString(cfg),
				ChatID:    target.ChatID,
				ThreadID:  target.ThreadID,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		}
		token, err := tokens.get(ctx)
		if err != nil {
			return nil, err
		}
		headers := map[string]string{"x-acs-dingtalk-access-token": token}
		params, _ := responseJSON(map[string]any{"content": reply.Content})
		body := map[string]any{
			"robotCode":          firstNonEmpty(cfg.Credential("robotCode"), cfg.ApplicationID),
			"openConversationId": target.ChatID,
			"msgKey":             "sampleText",
			"msgParam":           string(params),
		}
		status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
			api+"/v1.0/robot/groupMessages/send", headers, body)
		if err != nil {
			return nil, fmt.Errorf("%w: dingtalk send: %v", ErrSendFailed, err)
		}
		if status < 200 || status >= 300 {
			return nil, errorFromStatus(PlatformDingTalk, status, raw)
		}
		obj, _ := jsonObject(raw)
		msgID := stringAt(obj, "processQueryKey")
		if msgID == "" {
			msgID = "dingtalk-" + tsString(cfg)
		}
		return &SendResult{
			Platform:  PlatformDingTalk,
			MessageID: msgID,
			ChatID:    target.ChatID,
			ThreadID:  target.ThreadID,
			Raw:       append(json.RawMessage(nil), raw...),
		}, nil
	}
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			_, err := tokens.get(ctx)
			return err
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseDingTalkInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: sendVia,
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			reply := Reply{
				Target:  update.Target,
				Content: firstNonEmpty(update.Content, update.Delta),
			}
			reply.Target.MessageID = update.MessageID
			result, err := sendVia(ctx, reply)
			if result != nil && update.MessageID != "" {
				result.MessageID = update.MessageID
			}
			if result != nil {
				result.Updated = false
			}
			return result, err
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		return verifyWithAuthn(ctx, req, PlatformDingTalk, &authn.DingTalkWebhookVerifier{
			ClientSecret: cfg.Credential("clientSecret"),
			Clock:        adapter.clock,
		})
	}
	return &adapter
}

func parseDingTalkInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	if data := stringAt(payload, "data"); data != "" {
		var inner map[string]any
		if json.Unmarshal([]byte(data), &inner) == nil && inner != nil {
			payload = inner
		}
	}
	textObj := objectAt(payload, "text")
	text := firstNonEmpty(stringAt(textObj, "content"), stringAt(payload, "content"))
	if text == "" && stringAt(payload, "msgId") == "" {
		return nil
	}
	msg := InboundMessage{
		Platform:       PlatformDingTalk,
		ApplicationID:  cfg.ApplicationID,
		TenantID:       cfg.TenantID,
		MessageID:      firstNonEmpty(stringAt(payload, "msgId"), stringAt(payload, "messageId")),
		ChatID:         firstNonEmpty(stringAt(payload, "conversationId"), stringAt(payload, "conversation_id")),
		ThreadID:       firstNonEmpty(stringAt(payload, "conversationId"), stringAt(payload, "conversation_id")),
		UserID:         firstNonEmpty(stringAt(payload, "senderId"), stringAt(payload, "senderStaffId")),
		UserName:       stringAt(payload, "senderNick"),
		Text:           text,
		IsDirect:       firstNonEmpty(stringAt(payload, "conversationType"), stringAt(payload, "conversation_type")) == "1",
		MentionsBot:    true,
		Timestamp:      ts,
		SessionWebhook: stringAt(payload, "sessionWebhook"),
		Raw:            append(json.RawMessage(nil), raw...),
	}
	if ts.IsZero() {
		if millis := int64FromAny(payload["createAt"]); millis > 0 {
			msg.Timestamp = time.UnixMilli(millis)
		}
	}
	return []InboundMessage{msg}
}

// ---------------- WeCom (WeChat Work) ----------------

func newWeComAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://qyapi.weixin.qq.com")
	secret := firstNonEmpty(cfg.Credential("secret"), cfg.Credential("botSecret"))
	var wecomSend func(ctx context.Context, reply Reply) (*SendResult, error)
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
				api+"/cgi-bin/aibot/subscribe", nil, map[string]any{
					"bot_id": cfg.ApplicationID,
					"secret": secret,
				})
			if err != nil {
				return fmt.Errorf("%w: wecom subscribe: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return errorFromStatus(PlatformWeCom, status, raw)
			}
			obj, _ := jsonObject(raw)
			if code := int64FromAny(obj["errcode"]); code != 0 {
				return fmt.Errorf("%w: wecom subscribe errcode %d", ErrSendFailed, code)
			}
			return nil
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseWeComInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: func(ctx context.Context, reply Reply) (*SendResult, error) {
			headers := map[string]any{"req_id": firstNonEmpty(reply.Target.ReplyToken, "send-"+tsString(cfg))}
			body := map[string]any{
				"cmd":     "aibot_send_msg",
				"headers": headers,
				"body": map[string]any{
					"chatid":  reply.Target.ChatID,
					"msgtype": "text",
					"text":    map[string]any{"content": reply.Content},
				},
			}
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
				api+"/cgi-bin/aibot/send", nil, body)
			if err != nil {
				return nil, fmt.Errorf("%w: wecom send: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return nil, errorFromStatus(PlatformWeCom, status, raw)
			}
			obj, _ := jsonObject(raw)
			if code := int64FromAny(obj["errcode"]); code != 0 {
				return nil, fmt.Errorf("%w: wecom send errcode %d", ErrSendFailed, code)
			}
			msgID := stringAt(objectAt(obj, "headers"), "req_id")
			if msgID == "" {
				msgID = "wecom-" + tsString(cfg)
			}
			return &SendResult{
				Platform:  PlatformWeCom,
				MessageID: msgID,
				ChatID:    reply.Target.ChatID,
				ThreadID:  reply.Target.ThreadID,
				Raw:       append(json.RawMessage(nil), raw...),
			}, nil
		},
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			// WeCom AI bots cannot edit a sent message; stream updates are sent
			// as a fresh message, matching the baseline adapter.
			result, err := wecomSend(ctx, Reply{
				Target:  update.Target,
				Content: firstNonEmpty(update.Content, update.Delta),
			})
			if result != nil && update.MessageID != "" {
				result.MessageID = update.MessageID
			}
			return result, err
		},
	}
	wecomSend = hooks.sendReply
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		return verifyWithAuthn(ctx, req, PlatformWeCom, &authn.WeComWebhookVerifier{
			Secret: secret,
			Clock:  adapter.clock,
		})
	}
	return &adapter
}

func parseWeComInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	// Only message callbacks are inbound messages.
	if cmd := stringAt(payload, "cmd"); cmd != "" && cmd != "aibot_msg_callback" {
		return nil
	}
	body := objectAt(payload, "body")
	if body == nil {
		body = payload
	}
	chatType := stringAt(body, "chattype")
	from := objectAt(body, "from")
	userID := stringAt(from, "userid")
	chatID := firstNonEmpty(stringAt(body, "chatid"), userID)
	text := ""
	if textObj := objectAt(body, "text"); textObj != nil {
		text = stringAt(textObj, "content")
	}
	if text == "" {
		if voice := objectAt(body, "voice"); voice != nil {
			text = stringAt(voice, "content")
		}
	}
	if text == "" {
		if mixed := objectAt(body, "mixed"); mixed != nil {
			var parts []string
			for _, item := range arrayAt(mixed, "msg_item") {
				if obj, ok := item.(map[string]any); ok {
					if inner := objectAt(obj, "text"); inner != nil {
						parts = append(parts, stringAt(inner, "content"))
					}
				}
			}
			text = strings.Join(parts, "\n")
		}
	}
	replyToken := stringAt(objectAt(payload, "headers"), "req_id")
	msg := InboundMessage{
		Platform:      PlatformWeCom,
		ApplicationID: cfg.ApplicationID,
		TenantID:      cfg.TenantID,
		MessageID:     stringAt(body, "msgid"),
		ChatID:        chatID,
		ThreadID:      chatID,
		UserID:        userID,
		Text:          text,
		IsDirect:      chatType != "group",
		MentionsBot:   true,
		Timestamp:     ts,
		ReplyToken:    replyToken,
		Raw:           append(json.RawMessage(nil), raw...),
	}
	if ts.IsZero() {
		if millis := int64FromAny(body["create_time"]); millis > 0 {
			msg.Timestamp = time.UnixMilli(millis)
		}
	}
	return []InboundMessage{msg}
}

func tsString(cfg Config) string {
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return fmt.Sprintf("%d", clock().UnixNano())
}
