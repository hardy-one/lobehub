package tools

import (
	"context"
	"math"
	"strings"
	"time"
)

func validateISOTimestamp(action, field string, args map[string]any) error {
	raw, ok := args[field]
	if !ok || raw == nil {
		return nil
	}
	value, ok := raw.(string)
	if !ok {
		return actionError(action, field, "must be an ISO-8601 timestamp string")
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return actionError(action, field, "must be a non-empty ISO-8601 timestamp")
	}
	if _, err := time.Parse(time.RFC3339, trimmed); err != nil {
		return actionError(action, field, "must be an ISO-8601 timestamp")
	}
	return nil
}

func agentEmailPlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{Arguments: args, TimeoutMs: defaultToolTimeoutMs}
	switch inv.Action {
	case "listMailboxes":
		// no parameters.
	case "createMailbox":
		// displayName/prefix optional strings.
	case "readInbox":
		if _, ok := args["limit"]; ok {
			limit, err := clampedIntArg(inv.Action, args, "limit", 10, 1, 20)
			if err != nil {
				return toolCallPlan{}, err
			}
			args["limit"] = limit
		}
	case "searchMessages":
		if _, ok := args["limit"]; ok {
			limit, err := clampedIntArg(inv.Action, args, "limit", 10, 1, 20)
			if err != nil {
				return toolCallPlan{}, err
			}
			args["limit"] = limit
		}
		if err := validateISOTimestamp(inv.Action, "since", args); err != nil {
			return toolCallPlan{}, err
		}
		if err := validateISOTimestamp(inv.Action, "until", args); err != nil {
			return toolCallPlan{}, err
		}
	case "readMessage":
		if _, err := requireTrimmedArg(inv.Action, args, "messageId"); err != nil {
			return toolCallPlan{}, err
		}
	case "readThread":
		if _, err := requireTrimmedArg(inv.Action, args, "threadKey"); err != nil {
			return toolCallPlan{}, err
		}
		if _, ok := args["limit"]; ok {
			limit, err := clampedIntArg(inv.Action, args, "limit", 20, 1, 50)
			if err != nil {
				return toolCallPlan{}, err
			}
			args["limit"] = limit
		}
	case "sendMessage":
		if _, err := requireTrimmedArg(inv.Action, args, "to"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "text"); err != nil {
			return toolCallPlan{}, err
		}
	case "waitForMessage":
		timeout, err := clampedIntArg(inv.Action, args, "timeoutMs", 60_000, 1, 125_000)
		if err != nil {
			return toolCallPlan{}, err
		}
		if _, present := args["timeoutMs"]; present {
			args["timeoutMs"] = timeout
		}
		plan.TimeoutMs = timeout
		if err := validateISOTimestamp(inv.Action, "since", args); err != nil {
			return toolCallPlan{}, err
		}
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown agent-email action")
	}
	return plan, nil
}

func mcpEventsPlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{Arguments: args, TimeoutMs: defaultToolTimeoutMs}
	switch inv.Action {
	case "listEventTypes":
		// connector optional.
	case "subscribeEvent":
		if _, err := requireTrimmedArg(inv.Action, args, "connector"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "name"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "instructions"); err != nil {
			return toolCallPlan{}, err
		}
	case "listSubscriptions":
		// scope enum validated by schema.
	case "renameSubscription":
		if _, err := requireTrimmedArg(inv.Action, args, "subscriptionId"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireStringArg(inv.Action, args, "name"); err != nil {
			return toolCallPlan{}, err
		}
	case "checkSubscription":
		if _, err := requireTrimmedArg(inv.Action, args, "subscriptionId"); err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = 30_000
	case "unsubscribeEvent":
		if _, err := requireTrimmedArg(inv.Action, args, "subscriptionId"); err != nil {
			return toolCallPlan{}, err
		}
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown mcp-events action")
	}
	return plan, nil
}

func imageGenerationPlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{Arguments: args, TimeoutMs: 30_000}
	switch inv.Action {
	case "listImageModels":
		if _, ok := args["limit"]; ok {
			limit, err := clampedIntArg(inv.Action, args, "limit", 20, 1, 50)
			if err != nil {
				return toolCallPlan{}, err
			}
			args["limit"] = limit
		}
	case "getImageModelParameters":
		if _, err := requireTrimmedArg(inv.Action, args, "provider"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "model"); err != nil {
			return toolCallPlan{}, err
		}
	case "generateImage":
		if _, err := requireTrimmedArg(inv.Action, args, "prompt"); err != nil {
			return toolCallPlan{}, err
		}
		if raw, ok := args["imageUrl"]; ok && raw != nil {
			imageURL, ok := raw.(string)
			if !ok {
				return toolCallPlan{}, actionError(inv.Action, "imageUrl", "must be a string or null")
			}
			if strings.TrimSpace(imageURL) != "" {
				validated, err := validateAbsoluteHTTPURL(inv.Action, "imageUrl", imageURL)
				if err != nil {
					return toolCallPlan{}, err
				}
				args["imageUrl"] = validated
			}
		}
		if _, ok := args["imageNum"]; ok {
			imageNum, err := clampedIntArg(inv.Action, args, "imageNum", 1, 1, 8)
			if err != nil {
				return toolCallPlan{}, err
			}
			args["imageNum"] = imageNum
		}
		timeout, err := clampedIntArg(inv.Action, args, "waitTimeoutMs", 120_000, 1000, 175_000)
		if err != nil {
			return toolCallPlan{}, err
		}
		if _, present := args["waitTimeoutMs"]; present {
			args["waitTimeoutMs"] = timeout
		}
		plan.TimeoutMs = timeout
	case "getImageGenerationStatus":
		if _, err := requireTrimmedArg(inv.Action, args, "generationId"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "asyncTaskId"); err != nil {
			return toolCallPlan{}, err
		}
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown image-generation action")
	}
	return plan, nil
}

func videoGenerationPlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{Arguments: args, TimeoutMs: 30_000}
	switch inv.Action {
	case "listVideoModels":
		if _, ok := args["limit"]; ok {
			limit, err := clampedIntArg(inv.Action, args, "limit", 20, 1, 50)
			if err != nil {
				return toolCallPlan{}, err
			}
			args["limit"] = limit
		}
	case "getVideoModelParameters":
		if _, err := requireTrimmedArg(inv.Action, args, "provider"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "model"); err != nil {
			return toolCallPlan{}, err
		}
	case "generateVideo":
		if _, err := requireTrimmedArg(inv.Action, args, "prompt"); err != nil {
			return toolCallPlan{}, err
		}
		firstFrame, _ := optionalTrimmedString(args, "imageUrl")
		lastFrame, _ := optionalTrimmedString(args, "endImageUrl")
		if lastFrame != "" && firstFrame == "" {
			return toolCallPlan{}, actionError(inv.Action, "endImageUrl", "requires imageUrl to provide the first frame")
		}
		for _, field := range []string{"imageUrl", "endImageUrl"} {
			raw, ok := args[field]
			if !ok || raw == nil {
				continue
			}
			value, ok := raw.(string)
			if !ok {
				return toolCallPlan{}, actionError(inv.Action, field, "must be a string or null")
			}
			if strings.TrimSpace(value) != "" {
				validated, err := validateAbsoluteHTTPURL(inv.Action, field, value)
				if err != nil {
					return toolCallPlan{}, err
				}
				args[field] = validated
			}
		}
		timeout, err := clampedIntArg(inv.Action, args, "waitTimeoutMs", 120_000, 1000, 175_000)
		if err != nil {
			return toolCallPlan{}, err
		}
		if _, present := args["waitTimeoutMs"]; present {
			args["waitTimeoutMs"] = timeout
		}
		plan.TimeoutMs = timeout
	case "getVideoGenerationStatus":
		if _, err := requireTrimmedArg(inv.Action, args, "generationId"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "asyncTaskId"); err != nil {
			return toolCallPlan{}, err
		}
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown video-generation action")
	}
	return plan, nil
}

func normalizeWebBrowsingSearch(inv Invocation) (map[string]any, int, error) {
	args := cloneArgs(inv.Arguments)
	if _, err := requireTrimmedArg(inv.Action, args, "query"); err != nil {
		return nil, 0, err
	}
	return args, defaultToolTimeoutMs, nil
}

func normalizeCrawlSingle(inv Invocation) (string, int, error) {
	rawURL, err := requireTrimmedArg(inv.Action, inv.Arguments, "url")
	if err != nil {
		return "", 0, err
	}
	urlValue, err := validateAbsoluteHTTPURL(inv.Action, "url", rawURL)
	if err != nil {
		return "", 0, err
	}
	offset := 1
	if raw, ok := inv.Arguments["offset"]; ok && raw != nil {
		number, ok := asFloat(raw)
		if !ok || number < 1 || math.Trunc(number) != number {
			return "", 0, actionError(inv.Action, "offset", "must be a positive integer")
		}
		offset = int(number)
	}
	return urlValue, offset, nil
}

func normalizeCrawlMulti(inv Invocation) ([]string, error) {
	list, err := requireNonEmptyListArg(inv.Action, inv.Arguments, "urls")
	if err != nil {
		return nil, err
	}
	if len(list) > 12 {
		return nil, actionError(inv.Action, "urls", "must contain at most 12 URLs")
	}
	urls := make([]string, 0, len(list))
	for _, raw := range list {
		value, ok := raw.(string)
		if !ok {
			return nil, actionError(inv.Action, "urls", "entries must be strings")
		}
		validated, err := validateAbsoluteHTTPURL(inv.Action, "urls", value)
		if err != nil {
			return nil, err
		}
		urls = append(urls, validated)
	}
	return urls, nil
}

func webhookPlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{Arguments: args, TimeoutMs: 30_000}
	switch inv.Action {
	case "listWebhooks":
		// no parameters.
	case "createWebhook":
		// all settings optional.
	case "updateWebhook":
		if _, err := requireTrimmedArg(inv.Action, args, "webhookId"); err != nil {
			return toolCallPlan{}, err
		}
		changed := false
		for _, field := range []string{"autoApprove", "deliverTo", "instructions", "name", "paused", "topicMode"} {
			if _, ok := args[field]; ok {
				changed = true
				break
			}
		}
		if !changed {
			return toolCallPlan{}, actionError(inv.Action, "", "at least one setting is required")
		}
	case "setWebhookRoute":
		if _, err := requireTrimmedArg(inv.Action, args, "webhookId"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "instructions"); err != nil {
			return toolCallPlan{}, err
		}
	case "removeWebhookRoute":
		if _, err := requireTrimmedArg(inv.Action, args, "webhookId"); err != nil {
			return toolCallPlan{}, err
		}
	case "sendTestWebhook":
		if _, err := requireTrimmedArg(inv.Action, args, "webhookId"); err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = 60_000
	case "listWebhookCalls":
		if _, err := requireTrimmedArg(inv.Action, args, "webhookId"); err != nil {
			return toolCallPlan{}, err
		}
		if raw, ok := args["cursor"]; ok && raw != nil {
			cursor, ok := raw.(map[string]any)
			if !ok {
				return toolCallPlan{}, actionError(inv.Action, "cursor", "must be an object")
			}
			if _, err := requireTrimmedArg(inv.Action, cursor, "createdAt"); err != nil {
				return toolCallPlan{}, actionError(inv.Action, "cursor.createdAt", "must be a non-empty string")
			}
			if _, err := requireTrimmedArg(inv.Action, cursor, "id"); err != nil {
				return toolCallPlan{}, actionError(inv.Action, "cursor.id", "must be a non-empty string")
			}
		}
	case "deleteWebhook":
		if _, err := requireTrimmedArg(inv.Action, args, "webhookId"); err != nil {
			return toolCallPlan{}, err
		}
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown webhook action")
	}
	return plan, nil
}
