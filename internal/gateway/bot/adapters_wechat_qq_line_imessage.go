package bot

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

// ---------------- WeChat (iLink) ----------------

func newWeChatAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://ilinkai.weixin.qq.com")
	botToken := cfg.Credential("botToken")
	headers := map[string]string{
		"Authorization": "Bearer " + botToken,
		"X-WECHAT-UIN":  base64.StdEncoding.EncodeToString([]byte(cfg.ApplicationID)),
	}
	var contextMu sync.RWMutex
	contextTokens := make(map[string]string)
	getContext := func(chatID string) string {
		contextMu.RLock()
		defer contextMu.RUnlock()
		return contextTokens[chatID]
	}
	setContext := func(chatID, token string) {
		if chatID == "" {
			return
		}
		contextMu.Lock()
		contextTokens[chatID] = token
		contextMu.Unlock()
	}
	var send func(ctx context.Context, reply Reply) (*SendResult, error)
	send = func(ctx context.Context, reply Reply) (*SendResult, error) {
		item := map[string]any{"type": 1, "text_item": map[string]any{"text": reply.Content}}
		body := map[string]any{
			"base_info": map[string]any{"channel_version": "1"},
			"msg": map[string]any{
				"client_id":     "wechat-" + tsString(cfg),
				"context_token": getContext(reply.Target.ChatID),
				"from_user_id":  cfg.Credential("botId"),
				"to_user_id":    reply.Target.ChatID,
				"message_type":  2,
				"message_state": 2,
				"item_list":     []any{item},
			},
		}
		status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost, api+"/ilink/bot/sendmessage", headers, body)
		if err != nil {
			return nil, fmt.Errorf("%w: wechat send: %v", ErrSendFailed, err)
		}
		if status < 200 || status >= 300 {
			return nil, errorFromStatus(PlatformWeChat, status, raw)
		}
		obj, _ := jsonObject(raw)
		if code := int64FromAny(obj["errcode"]); code != 0 {
			return nil, fmt.Errorf("%w: wechat send errcode %d", ErrSendFailed, code)
		}
		return &SendResult{
			Platform:  PlatformWeChat,
			MessageID: "wechat-" + tsString(cfg),
			ChatID:    reply.Target.ChatID,
			ThreadID:  reply.Target.ThreadID,
			Raw:       append(json.RawMessage(nil), raw...),
		}, nil
	}
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
				api+"/ilink/bot/getupdates", headers, map[string]any{
					"base_info":       map[string]any{"channel_version": "1"},
					"get_updates_buf": "",
				})
			if err != nil {
				return fmt.Errorf("%w: wechat probe: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return errorFromStatus(PlatformWeChat, status, raw)
			}
			return nil
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseWeChatInbound(cfg, payload, webhook.Payload, webhook.Timestamp, setContext), nil
		},
		sendReply: send,
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			result, err := send(ctx, Reply{
				Target:  update.Target,
				Content: firstNonEmpty(update.Content, update.Delta),
			})
			if result != nil && update.MessageID != "" {
				result.MessageID = update.MessageID
			}
			return result, err
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		token := firstNonEmpty(cfg.Credential("webhookToken"), deriveWechatWebhookToken(botToken))
		return verifyWithAuthn(ctx, req, PlatformWeChat, &authn.WeChatServiceWebhookVerifier{
			ServiceToken: token,
			Clock:        adapter.clock,
		})
	}
	return &adapter
}

func parseWeChatInbound(
	cfg Config,
	payload map[string]any,
	raw []byte,
	ts time.Time,
	rememberContext func(chatID, token string),
) []InboundMessage {
	if len(arrayAt(payload, "msgs")) > 0 {
		// Tolerate a batched getupdates envelope as well as the single
		// forwarded message shape used by the baseline webhook.
		var out []InboundMessage
		for _, entry := range arrayAt(payload, "msgs") {
			if obj, ok := entry.(map[string]any); ok {
				out = append(out, parseWeChatInbound(cfg, obj, raw, ts, rememberContext)...)
			}
		}
		return out
	}
	if int64FromAny(payload["message_type"]) == 2 {
		return nil
	}
	if state, ok := payload["message_state"]; ok && int64FromAny(state) != 2 {
		return nil
	}
	from := stringAt(payload, "from_user_id")
	if from == "" {
		return nil
	}
	var texts []string
	var attachments []Attachment
	for _, entry := range arrayAt(payload, "item_list") {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		switch int64FromAny(item["type"]) {
		case 1:
			if textObj := objectAt(item, "text_item"); textObj != nil {
				texts = append(texts, stringAt(textObj, "text"))
			}
		case 3:
			if voice := objectAt(item, "voice_item"); voice != nil {
				if text := stringAt(voice, "text"); text != "" {
					texts = append(texts, text)
				}
			}
		case 4:
			if file := objectAt(item, "file_item"); file != nil {
				name := stringAt(file, "file_name")
				texts = append(texts, "[file: "+firstNonEmpty(name, "unknown")+"]")
				attachments = append(attachments, Attachment{
					Type: "file", Name: name, FetchURL: stringAt(objectAt(file, "media"), "encrypt_query_param"),
				})
			}
		case 2:
			attachments = append(attachments, Attachment{Type: "image", Name: "image.jpg"})
		case 5:
			attachments = append(attachments, Attachment{Type: "video", Name: "video.mp4"})
		}
	}
	message := InboundMessage{
		Platform:      PlatformWeChat,
		ApplicationID: cfg.ApplicationID,
		TenantID:      cfg.TenantID,
		MessageID:     stringAt(payload, "message_id"),
		ChatID:        from,
		ThreadID:      from,
		UserID:        from,
		Text:          strings.Join(texts, "\n"),
		IsDirect:      true,
		MentionsBot:   true,
		Attachments:   attachments,
		Timestamp:     ts,
		ReplyToken:    stringAt(payload, "context_token"),
		Raw:           append(json.RawMessage(nil), raw...),
	}
	if ts.IsZero() {
		if millis := int64FromAny(payload["create_time_ms"]); millis > 0 {
			message.Timestamp = time.UnixMilli(millis)
		}
	}
	rememberContext(from, stringAt(payload, "context_token"))
	return []InboundMessage{message}
}

// ---------------- QQ ----------------

func newQQAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://api.sgroup.qq.com")
	clientSecret := cfg.Credential("clientSecret")
	tokens := newTokenCache(cfg.Clock, func(ctx context.Context) (string, time.Duration, error) {
		status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost,
			api+"/app/getAppAccessToken", nil, map[string]any{
				"appId":        cfg.ApplicationID,
				"clientSecret": clientSecret,
			})
		if err != nil {
			return "", 0, fmt.Errorf("%w: qq token: %v", ErrSendFailed, err)
		}
		if status < 200 || status >= 300 {
			return "", 0, errorFromStatus(PlatformQQ, status, raw)
		}
		obj, _ := jsonObject(raw)
		token := stringAt(obj, "access_token")
		if token == "" {
			return "", 0, fmt.Errorf("%w: qq access token missing", ErrSendFailed)
		}
		ttl := time.Duration(int64FromAny(obj["expires_in"])-60) * time.Second
		return token, ttl, nil
	})
	qqHeaders := func(ctx context.Context) (map[string]string, error) {
		token, err := tokens.get(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]string{"Authorization": "QQBot " + token}, nil
	}
	var send func(ctx context.Context, reply Reply) (*SendResult, error)
	send = func(ctx context.Context, reply Reply) (*SendResult, error) {
		headers, err := qqHeaders(ctx)
		if err != nil {
			return nil, err
		}
		kind, id := qqTarget(reply.Target)
		var path string
		switch kind {
		case "c2c":
			path = "/v2/users/" + url.PathEscape(id) + "/messages"
		case "guild":
			path = "/channels/" + url.PathEscape(id) + "/messages"
		case "dms":
			path = "/dms/" + url.PathEscape(id) + "/messages"
		default:
			path = "/v2/groups/" + url.PathEscape(id) + "/messages"
		}
		body := map[string]any{"content": reply.Content, "msg_type": 0}
		if reply.Target.MessageID != "" {
			body["msg_id"] = reply.Target.MessageID
		}
		status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost, api+path, headers, body)
		if err != nil {
			return nil, fmt.Errorf("%w: qq send: %v", ErrSendFailed, err)
		}
		if status < 200 || status >= 300 {
			return nil, errorFromStatus(PlatformQQ, status, raw)
		}
		obj, _ := jsonObject(raw)
		msgID := stringAt(obj, "id")
		if msgID == "" {
			msgID = "qq-" + tsString(cfg)
		}
		return &SendResult{
			Platform:  PlatformQQ,
			MessageID: msgID,
			ChatID:    id,
			ThreadID:  reply.Target.ThreadID,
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
			return parseQQInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: send,
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			result, err := send(ctx, Reply{
				Target:  update.Target,
				Content: firstNonEmpty(update.Content, update.Delta),
			})
			if result != nil && update.MessageID != "" {
				result.MessageID = update.MessageID
			}
			return result, err
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		body, err := readRequestBody(req)
		if err != nil {
			return nil, err
		}
		if payload, parseErr := jsonObject(body); parseErr == nil {
			if int64FromAny(payload["op"]) == 13 {
				d := objectAt(payload, "d")
				plainToken := stringAt(d, "plain_token")
				eventTS := stringAt(d, "event_ts")
				if isPlainToken(plainToken) && isDigits(eventTS) {
					signature := signQQWebhookResponse(eventTS, plainToken, clientSecret)
					responseBody, _ := responseJSON(map[string]any{
						"plain_token": plainToken,
						"signature":   signature,
					})
					return &VerifiedWebhook{
						Platform:       PlatformQQ,
						Payload:        body,
						Headers:        req.Header.Clone(),
						Query:          cloneValues(req.URL.Query()),
						Method:         req.Method,
						Path:           req.URL.Path,
						ResponseStatus: http.StatusOK,
						ResponseType:   "application/json",
						ResponseBody:   responseBody,
					}, nil
				}
				return nil, fmt.Errorf("%w: invalid qq verification challenge", ErrVerification)
			}
		}
		return verifyWithAuthn(ctx, req, PlatformQQ, &authn.QQWebhookVerifier{
			ClientSecret: clientSecret,
			Clock:        adapter.clock,
		})
	}
	return &adapter
}

func parseQQInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	if int64FromAny(payload["op"]) != 0 {
		return nil
	}
	eventType := stringAt(payload, "t")
	data := objectAt(payload, "d")
	if data == nil {
		return nil
	}
	threadType := ""
	id := ""
	switch eventType {
	case "GROUP_AT_MESSAGE_CREATE", "GROUP_MESSAGE_CREATE":
		threadType, id = "group", stringAt(data, "group_openid")
	case "C2C_MESSAGE_CREATE":
		threadType, id = "c2c", firstNonEmpty(stringAt(objectAt(data, "author"), "id"), stringAt(objectAt(data, "author"), "user_openid"))
	case "AT_MESSAGE_CREATE":
		threadType, id = "guild", stringAt(data, "channel_id")
	case "DIRECT_MESSAGE_CREATE":
		threadType, id = "dms", stringAt(data, "guild_id")
	default:
		return nil
	}
	if id == "" {
		return nil
	}
	author := objectAt(data, "author")
	msg := InboundMessage{
		Platform:      PlatformQQ,
		ApplicationID: cfg.ApplicationID,
		TenantID:      cfg.TenantID,
		MessageID:     stringAt(data, "id"),
		ChatID:        id,
		ThreadID:      "qq:" + threadType + ":" + id,
		UserID:        firstNonEmpty(stringAt(author, "id"), stringAt(author, "user_openid"), stringAt(author, "member_openid")),
		UserName:      stringAt(author, "username"),
		Text:          stringAt(data, "content"),
		IsDirect:      threadType == "c2c" || threadType == "dms",
		MentionsBot:   strings.HasPrefix(eventType, "AT_") || strings.HasPrefix(eventType, "GROUP_AT_"),
		Timestamp:     ts,
		Raw:           append(json.RawMessage(nil), raw...),
	}
	for _, item := range arrayAt(data, "mentions") {
		if obj, ok := item.(map[string]any); ok && boolAt(obj, "is_you") {
			msg.MentionsBot = true
		}
	}
	for _, item := range arrayAt(data, "attachments") {
		if obj, ok := item.(map[string]any); ok {
			msg.Attachments = append(msg.Attachments, Attachment{
				Type:     "file",
				Name:     stringAt(obj, "filename"),
				MIMEType: stringAt(obj, "content_type"),
				FetchURL: stringAt(obj, "url"),
				Size:     int64FromAny(obj["size"]),
			})
		}
	}
	if ts.IsZero() {
		if parsed, err := time.Parse(time.RFC3339, stringAt(data, "timestamp")); err == nil {
			msg.Timestamp = parsed
		}
	}
	return []InboundMessage{msg}
}

func qqTarget(target ReplyTarget) (kind, id string) {
	parts := strings.Split(target.ThreadID, ":")
	if len(parts) >= 3 && parts[0] == "qq" {
		kind = parts[1]
		id = strings.Join(parts[2:], ":")
	}
	if id == "" {
		id = target.ChatID
	}
	if kind == "" {
		kind = "group"
	}
	return kind, id
}

func isPlainToken(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '+' || r == '/' || r == '=' || r == '.' || r == '-':
		default:
			return false
		}
	}
	return true
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ---------------- LINE ----------------

func newLineAdapter(cfg Config) Adapter {
	api := baseURL(cfg, "https://api.line.me")
	accessToken := cfg.Credential("channelAccessToken")
	headers := map[string]string{"Authorization": "Bearer " + accessToken}
	var send func(ctx context.Context, reply Reply) (*SendResult, error)
	send = func(ctx context.Context, reply Reply) (*SendResult, error) {
		to := reply.Target.ChatID
		if to == "" {
			if _, id := lineTarget(reply.Target); id != "" {
				to = id
			}
		}
		if to == "" {
			return nil, fmt.Errorf("%w: line destination is required", ErrUnsupported)
		}
		status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost, api+"/v2/bot/message/push", headers,
			map[string]any{
				"to": to,
				"messages": []any{
					map[string]any{"type": "text", "text": reply.Content},
				},
			})
		if err != nil {
			return nil, fmt.Errorf("%w: line send: %v", ErrSendFailed, err)
		}
		if status < 200 || status >= 300 {
			return nil, errorFromStatus(PlatformLine, status, raw)
		}
		return &SendResult{
			Platform:  PlatformLine,
			MessageID: "line-" + tsString(cfg),
			ChatID:    to,
			ThreadID:  reply.Target.ThreadID,
			Raw:       append(json.RawMessage(nil), raw...),
		}, nil
	}
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodGet, api+"/v2/bot/info", headers, nil)
			if err != nil {
				return fmt.Errorf("%w: line probe: %v", ErrSendFailed, err)
			}
			if status < 200 || status >= 300 {
				return errorFromStatus(PlatformLine, status, raw)
			}
			return nil
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseLineInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: send,
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			result, err := send(ctx, Reply{
				Target:  update.Target,
				Content: firstNonEmpty(update.Content, update.Delta),
			})
			if result != nil && update.MessageID != "" {
				result.MessageID = update.MessageID
			}
			return result, err
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
		return verifyWithAuthn(ctx, req, PlatformLine, &authn.LineWebhookVerifier{
			ChannelSecret: cfg.Credential("channelSecret"),
			Clock:         adapter.clock,
		})
	}
	return &adapter
}

func parseLineInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	var out []InboundMessage
	for _, entry := range arrayAt(payload, "events") {
		event, ok := entry.(map[string]any)
		if !ok || stringAt(event, "type") != "message" {
			continue
		}
		message := objectAt(event, "message")
		source := objectAt(event, "source")
		if message == nil || source == nil || stringAt(message, "id") == "" {
			continue
		}
		sourceType := firstNonEmpty(stringAt(source, "type"), "user")
		sourceID := stringAt(source, "userId")
		switch sourceType {
		case "group":
			sourceID = firstNonEmpty(stringAt(source, "groupId"), sourceID)
		case "room":
			sourceID = firstNonEmpty(stringAt(source, "roomId"), sourceID)
		}
		if sourceID == "" {
			continue
		}
		msg := InboundMessage{
			Platform:      PlatformLine,
			ApplicationID: cfg.ApplicationID,
			TenantID:      cfg.TenantID,
			MessageID:     stringAt(message, "id"),
			ChatID:        sourceID,
			ThreadID:      "line:" + sourceType + ":" + sourceID,
			UserID:        stringAt(source, "userId"),
			Text:          stringAt(message, "text"),
			IsDirect:      sourceType == "user",
			MentionsBot:   true,
			Timestamp:     ts,
			Raw:           append(json.RawMessage(nil), raw...),
		}
		if millis := int64FromAny(event["timestamp"]); millis > 0 {
			msg.Timestamp = time.UnixMilli(millis)
		}
		out = append(out, msg)
	}
	return out
}

func lineTarget(target ReplyTarget) (kind, id string) {
	parts := strings.Split(target.ThreadID, ":")
	if len(parts) >= 3 && parts[0] == "line" {
		return parts[1], strings.Join(parts[2:], ":")
	}
	return "user", target.ChatID
}

// ---------------- iMessage (BlueBubbles desktop bridge) ----------------

func newIMessageAdapter(cfg Config) Adapter {
	api := strings.TrimRight(cfg.APIBaseURL, "/")
	webhookSecret := cfg.Credential("webhookSecret")
	callBridge := func(ctx context.Context, name string, payload map[string]any) (json.RawMessage, error) {
		if cfg.DesktopBridge != nil {
			return cfg.DesktopBridge.Call(ctx, cfg, name, payload)
		}
		if api == "" {
			return nil, ErrDesktopUnavailable
		}
		status, raw, err := doJSON(ctx, cfg.HTTPClient, http.MethodPost, api+"/"+name, nil, payload)
		if err != nil {
			return nil, fmt.Errorf("%w: imessage %s: %v", ErrSendFailed, name, err)
		}
		if status < 200 || status >= 300 {
			return nil, errorFromStatus(PlatformIMessage, status, raw)
		}
		return raw, nil
	}
	var send func(ctx context.Context, reply Reply) (*SendResult, error)
	send = func(ctx context.Context, reply Reply) (*SendResult, error) {
		chatGUID := firstNonEmpty(reply.Target.ChatID, strings.TrimPrefix(reply.Target.ThreadID, "imessage:"))
		if chatGUID == "" {
			return nil, fmt.Errorf("%w: imessage chat guid is required", ErrUnsupported)
		}
		raw, err := callBridge(ctx, "sendText", map[string]any{
			"applicationId": cfg.ApplicationID,
			"chatGuid":      chatGUID,
			"message":       reply.Content,
		})
		if err != nil {
			return nil, err
		}
		obj, _ := jsonObject(raw)
		msgID := firstNonEmpty(stringAt(obj, "guid"), stringAt(obj, "tempGuid"))
		if msgID == "" {
			msgID = "imessage-" + tsString(cfg)
		}
		return &SendResult{
			Platform:  PlatformIMessage,
			MessageID: msgID,
			ChatID:    chatGUID,
			ThreadID:  "imessage:" + chatGUID,
			Raw:       append(json.RawMessage(nil), raw...),
		}, nil
	}
	hooks := adapterHooks{
		probe: func(ctx context.Context) error {
			_, err := callBridge(ctx, "ping", map[string]any{"applicationId": cfg.ApplicationID})
			return err
		},
		parse: func(_ context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
			payload, err := jsonObject(webhook.Payload)
			if err != nil {
				return nil, err
			}
			return parseIMessageInbound(cfg, payload, webhook.Payload, webhook.Timestamp), nil
		},
		sendReply: send,
		streamUpdate: func(ctx context.Context, update StreamUpdate) (*SendResult, error) {
			result, err := send(ctx, Reply{
				Target:  update.Target,
				Content: firstNonEmpty(update.Content, update.Delta),
			})
			if result != nil && update.MessageID != "" {
				result.MessageID = update.MessageID
			}
			return result, err
		},
	}
	adapter := newBaseAdapter(cfg, hooks)
	adapter.hooks.verify = func(_ context.Context, req *http.Request) (*VerifiedWebhook, error) {
		if req.Method != http.MethodPost {
			return nil, fmt.Errorf("%w: imessage webhook requires POST", ErrVerification)
		}
		provided := req.URL.Query().Get("secret")
		if webhookSecret == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(webhookSecret)) != 1 {
			return nil, fmt.Errorf("%w: imessage webhook secret mismatch", ErrVerification)
		}
		body, err := readRequestBody(req)
		if err != nil {
			return nil, err
		}
		return &VerifiedWebhook{
			Platform:  PlatformIMessage,
			Payload:   body,
			Headers:   req.Header.Clone(),
			Query:     cloneValues(req.URL.Query()),
			Method:    req.Method,
			Path:      req.URL.Path,
			Timestamp: adapter.clock(),
		}, nil
	}
	return &adapter
}

func parseIMessageInbound(cfg Config, payload map[string]any, raw []byte, ts time.Time) []InboundMessage {
	if stringAt(payload, "type") != "new-message" {
		return nil
	}
	data := objectAt(payload, "data")
	if data == nil || boolAt(data, "isFromMe") {
		return nil
	}
	chats := arrayAt(data, "chats")
	var chat map[string]any
	if len(chats) > 0 {
		chat, _ = chats[0].(map[string]any)
	}
	chatGUID := stringAt(chat, "guid")
	if chatGUID == "" {
		chatGUID = stringAt(data, "chatGuid")
	}
	if chatGUID == "" || stringAt(data, "guid") == "" {
		return nil
	}
	handle := objectAt(data, "handle")
	msg := InboundMessage{
		Platform:      PlatformIMessage,
		ApplicationID: cfg.ApplicationID,
		TenantID:      cfg.TenantID,
		MessageID:     stringAt(data, "guid"),
		ChatID:        chatGUID,
		ThreadID:      "imessage:" + chatGUID,
		UserID:        firstNonEmpty(stringAt(handle, "address"), stringAt(data, "handleId")),
		UserName:      stringAt(handle, "address"),
		Text:          firstNonEmpty(stringAt(data, "text"), stringAt(data, "subject")),
		IsDirect:      true,
		MentionsBot:   true,
		Timestamp:     ts,
		Raw:           append(json.RawMessage(nil), raw...),
	}
	for _, item := range arrayAt(data, "attachments") {
		if obj, ok := item.(map[string]any); ok {
			msg.Attachments = append(msg.Attachments, Attachment{
				Type:     "file",
				Name:     firstNonEmpty(stringAt(obj, "transferName"), stringAt(obj, "filename")),
				MIMEType: stringAt(obj, "mimeType"),
				FetchURL: stringAt(obj, "guid"),
				Size:     int64FromAny(obj["totalBytes"]),
			})
		}
	}
	return []InboundMessage{msg}
}
