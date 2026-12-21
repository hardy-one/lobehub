package tools

import (
	"context"
	"math"
	"net/url"
	"strconv"
	"strings"
)

const (
	defaultToolTimeoutMs = 60_000
	maxShellTimeoutMs    = 600_000
)

type toolCallPlan struct {
	Arguments map[string]any
	TimeoutMs int
	DeviceID  string
	SessionID string
}

type planBuilder func(ctx context.Context, inv Invocation) (toolCallPlan, error)

func cloneArgs(args map[string]any) map[string]any {
	cloned := make(map[string]any, len(args))
	for key, value := range args {
		cloned[key] = value
	}
	return cloned
}

func requireTrimmedArg(action string, args map[string]any, field string) (string, error) {
	value, ok := args[field].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", actionError(action, field, "must be a non-empty string")
	}
	return strings.TrimSpace(value), nil
}

func requireStringArg(action string, args map[string]any, field string) (string, error) {
	value, ok := args[field].(string)
	if !ok {
		return "", actionError(action, field, "must be a string")
	}
	return value, nil
}

func clampedIntArg(
	action string,
	args map[string]any,
	field string,
	fallback, minValue, maxValue int,
) (int, error) {
	raw, ok := args[field]
	if !ok || raw == nil {
		return fallback, nil
	}
	number, ok := asFloat(raw)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, actionError(action, field, "must be a number")
	}
	if number < float64(minValue) {
		return minValue, nil
	}
	if number > float64(maxValue) {
		return maxValue, nil
	}
	return int(number), nil
}

func requireNonEmptyListArg(action string, args map[string]any, field string) ([]any, error) {
	list, ok := args[field].([]any)
	if !ok || len(list) == 0 {
		return nil, actionError(action, field, "must be a non-empty array")
	}
	return list, nil
}

func validateAbsoluteHTTPURL(action, field, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", actionError(action, field, "must be a non-empty http(s) URL")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", actionError(action, field, "must be an absolute http(s) URL")
	}
	if parsed.User != nil {
		return "", actionError(action, field, "must not contain credentials")
	}
	return trimmed, nil
}

func remoteDevicePlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	switch inv.Action {
	case "listOnlineDevices":
		return toolCallPlan{Arguments: args, TimeoutMs: 30_000}, nil
	case "activateDevice":
		deviceID, err := requireTrimmedArg(inv.Action, args, "deviceId")
		if err != nil {
			return toolCallPlan{}, err
		}
		return toolCallPlan{Arguments: args, TimeoutMs: 60_000, DeviceID: deviceID}, nil
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown remote-device action")
	}
}

func localSystemPlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{Arguments: args, DeviceID: inv.Scope.DeviceID, TimeoutMs: 30_000}
	switch inv.Action {
	case "readFile":
		if _, err := requireTrimmedArg(inv.Action, args, "path"); err != nil {
			return toolCallPlan{}, err
		}
	case "searchFiles":
		if _, err := requireTrimmedArg(inv.Action, args, "keywords"); err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = 60_000
	case "moveFiles":
		items, err := requireNonEmptyListArg(inv.Action, args, "items")
		if err != nil {
			return toolCallPlan{}, err
		}
		for index, raw := range items {
			item, ok := raw.(map[string]any)
			if !ok {
				return toolCallPlan{}, actionError(inv.Action, "items", "entries must be objects")
			}
			if _, err := requireTrimmedArg(inv.Action, item, "oldPath"); err != nil {
				return toolCallPlan{}, actionError(inv.Action, "items["+itoa(index)+"].oldPath", "must be a non-empty string")
			}
			if _, err := requireTrimmedArg(inv.Action, item, "newPath"); err != nil {
				return toolCallPlan{}, actionError(inv.Action, "items["+itoa(index)+"].newPath", "must be a non-empty string")
			}
		}
		plan.TimeoutMs = 60_000
	case "writeFile":
		if _, err := requireTrimmedArg(inv.Action, args, "path"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireStringArg(inv.Action, args, "content"); err != nil {
			return toolCallPlan{}, err
		}
	case "editFile":
		if _, err := requireTrimmedArg(inv.Action, args, "file_path"); err != nil {
			return toolCallPlan{}, err
		}
		oldString, err := requireStringArg(inv.Action, args, "old_string")
		if err != nil || oldString == "" {
			return toolCallPlan{}, actionError(inv.Action, "old_string", "must be a non-empty string")
		}
		newString, err := requireStringArg(inv.Action, args, "new_string")
		if err != nil {
			return toolCallPlan{}, err
		}
		if oldString == newString {
			return toolCallPlan{}, actionError(inv.Action, "new_string", "must differ from old_string")
		}
	case "runCommand":
		if _, err := requireTrimmedArg(inv.Action, args, "description"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "command"); err != nil {
			return toolCallPlan{}, err
		}
		timeout, err := clampedIntArg(inv.Action, args, "timeout", defaultToolTimeoutMs, 1, maxShellTimeoutMs)
		if err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = timeout
	case "getCommandOutput":
		if _, err := requireTrimmedArg(inv.Action, args, "shell_id"); err != nil {
			return toolCallPlan{}, err
		}
		timeout, err := clampedIntArg(inv.Action, args, "timeout", defaultToolTimeoutMs, 1, maxShellTimeoutMs)
		if err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = timeout
	case "killCommand":
		if _, err := requireTrimmedArg(inv.Action, args, "shell_id"); err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = 10_000
	case "grepContent":
		if _, err := requireTrimmedArg(inv.Action, args, "pattern"); err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = 60_000
	case "globFiles":
		if _, err := requireTrimmedArg(inv.Action, args, "pattern"); err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = 60_000
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown local-system action")
	}
	return plan, nil
}

func claudeCodePlan(
	ctx context.Context,
	inv Invocation,
	guard SSRFGuard,
) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{Arguments: args, TimeoutMs: defaultToolTimeoutMs}
	switch inv.Action {
	case "Agent":
		// All fields are optional per the Claude Code Agent contract.
	case "askUserQuestion":
		// Schema enforces 1-4 questions and 2-4 options.
	case "Bash":
		if _, err := requireTrimmedArg(inv.Action, args, "command"); err != nil {
			return toolCallPlan{}, err
		}
		timeout, err := clampedIntArg(inv.Action, args, "timeout", 120_000, 1, maxShellTimeoutMs)
		if err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = timeout
	case "Edit":
		if _, err := requireTrimmedArg(inv.Action, args, "file_path"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "old_string"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireStringArg(inv.Action, args, "new_string"); err != nil {
			return toolCallPlan{}, err
		}
	case "EnterWorktree":
		name, _ := optionalTrimmedString(args, "name")
		path, _ := optionalTrimmedString(args, "path")
		if name != "" && path != "" {
			return toolCallPlan{}, actionError(inv.Action, "name", "and path are mutually exclusive")
		}
	case "ExitWorktree":
		// action enum validated by schema.
	case "Glob", "Grep":
		if _, err := requireTrimmedArg(inv.Action, args, "pattern"); err != nil {
			return toolCallPlan{}, err
		}
	case "Monitor":
		if _, err := requireTrimmedArg(inv.Action, args, "command"); err != nil {
			return toolCallPlan{}, err
		}
		timeout, err := clampedIntArg(inv.Action, args, "timeout_ms", defaultToolTimeoutMs, 1, maxShellTimeoutMs)
		if err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = timeout
	case "Read":
		if _, err := requireTrimmedArg(inv.Action, args, "file_path"); err != nil {
			return toolCallPlan{}, err
		}
	case "ScheduleWakeup":
		if raw, ok := args["delaySeconds"]; ok && raw != nil {
			delay, err := clampedIntArg(inv.Action, args, "delaySeconds", 60, 60, 3600)
			if err != nil {
				return toolCallPlan{}, err
			}
			args["delaySeconds"] = delay
		}
	case "SendMessage":
		to, _ := optionalTrimmedString(args, "to")
		recipient, _ := optionalTrimmedString(args, "recipient")
		if to == "" && recipient == "" {
			return toolCallPlan{}, actionError(inv.Action, "to", "or recipient is required")
		}
		message, _ := optionalTrimmedString(args, "message")
		content, _ := optionalTrimmedString(args, "content")
		if message == "" && content == "" {
			return toolCallPlan{}, actionError(inv.Action, "message", "or content is required")
		}
	case "Skill":
		// skill may be absent.
	case "TaskCreate":
		if _, err := requireTrimmedArg(inv.Action, args, "subject"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "description"); err != nil {
			return toolCallPlan{}, err
		}
	case "TaskGet", "TaskUpdate":
		if _, err := requireTrimmedArg(inv.Action, args, "taskId"); err != nil {
			return toolCallPlan{}, err
		}
	case "TaskList":
		// no parameters.
	case "TaskOutput":
		taskID, _ := optionalTrimmedString(args, "task_id")
		shellID, _ := optionalTrimmedString(args, "shell_id")
		if taskID == "" && shellID == "" {
			return toolCallPlan{}, actionError(inv.Action, "task_id", "or shell_id is required")
		}
		timeout, err := clampedIntArg(inv.Action, args, "timeout", defaultToolTimeoutMs, 1, maxShellTimeoutMs)
		if err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = timeout
	case "TaskStop":
		taskID, _ := optionalTrimmedString(args, "task_id")
		shellID, _ := optionalTrimmedString(args, "shell_id")
		if taskID == "" && shellID == "" {
			return toolCallPlan{}, actionError(inv.Action, "task_id", "or shell_id is required")
		}
	case "TodoWrite":
		// Schema validates required fields and statuses.
	case "ToolSearch":
		if _, err := requireTrimmedArg(inv.Action, args, "query"); err != nil {
			return toolCallPlan{}, err
		}
	case "WebFetch":
		if _, err := requireTrimmedArg(inv.Action, args, "url"); err != nil {
			return toolCallPlan{}, err
		}
		rawURL, _ := args["url"].(string)
		urlValue, err := validateAbsoluteHTTPURL(inv.Action, "url", rawURL)
		if err != nil {
			return toolCallPlan{}, err
		}
		if guard == nil {
			return toolCallPlan{}, NewError(ErrorCodeUnavailable, "network policy is not configured")
		}
		if err := guard.ValidateURL(ctx, inv.Scope, urlValue); err != nil {
			return toolCallPlan{}, newCodedError(
				ErrorCodePermissionDenied,
				"URL is not allowed by network policy",
				err,
			)
		}
		args["url"] = urlValue
	case "WebSearch":
		if _, err := requireTrimmedArg(inv.Action, args, "query"); err != nil {
			return toolCallPlan{}, err
		}
	case "Write":
		if _, err := requireTrimmedArg(inv.Action, args, "file_path"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireStringArg(inv.Action, args, "content"); err != nil {
			return toolCallPlan{}, err
		}
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown claude-code action")
	}
	return plan, nil
}

func cloudSandboxPlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{Arguments: args, TimeoutMs: defaultToolTimeoutMs}
	switch inv.Action {
	case "executeCode":
		if _, err := requireTrimmedArg(inv.Action, args, "description"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "code"); err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = 120_000
	case "listFiles":
		if _, err := requireTrimmedArg(inv.Action, args, "directoryPath"); err != nil {
			return toolCallPlan{}, err
		}
	case "readFile":
		if _, err := requireTrimmedArg(inv.Action, args, "path"); err != nil {
			return toolCallPlan{}, err
		}
	case "searchFiles":
		if _, err := requireTrimmedArg(inv.Action, args, "directory"); err != nil {
			return toolCallPlan{}, err
		}
	case "moveFiles":
		operations, err := requireNonEmptyListArg(inv.Action, args, "operations")
		if err != nil {
			return toolCallPlan{}, err
		}
		for index, raw := range operations {
			item, ok := raw.(map[string]any)
			if !ok {
				return toolCallPlan{}, actionError(inv.Action, "operations", "entries must be objects")
			}
			if _, err := requireTrimmedArg(inv.Action, item, "source"); err != nil {
				return toolCallPlan{}, actionError(inv.Action, "operations["+itoa(index)+"].source", "must be a non-empty string")
			}
			if _, err := requireTrimmedArg(inv.Action, item, "destination"); err != nil {
				return toolCallPlan{}, actionError(inv.Action, "operations["+itoa(index)+"].destination", "must be a non-empty string")
			}
		}
	case "writeFile":
		if _, err := requireTrimmedArg(inv.Action, args, "path"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireStringArg(inv.Action, args, "content"); err != nil {
			return toolCallPlan{}, err
		}
	case "editFile":
		if _, err := requireTrimmedArg(inv.Action, args, "path"); err != nil {
			return toolCallPlan{}, err
		}
		search, err := requireStringArg(inv.Action, args, "search")
		if err != nil || search == "" {
			return toolCallPlan{}, actionError(inv.Action, "search", "must be a non-empty string")
		}
		replace, err := requireStringArg(inv.Action, args, "replace")
		if err != nil {
			return toolCallPlan{}, err
		}
		if search == replace {
			return toolCallPlan{}, actionError(inv.Action, "replace", "must differ from search")
		}
	case "runCommand":
		if _, err := requireTrimmedArg(inv.Action, args, "description"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "command"); err != nil {
			return toolCallPlan{}, err
		}
		timeout, err := clampedIntArg(inv.Action, args, "timeout", 120_000, 1, maxShellTimeoutMs)
		if err != nil {
			return toolCallPlan{}, err
		}
		plan.TimeoutMs = timeout
	case "getCommandOutput", "killCommand":
		if _, err := requireTrimmedArg(inv.Action, args, "commandId"); err != nil {
			return toolCallPlan{}, err
		}
	case "grepContent":
		if _, err := requireTrimmedArg(inv.Action, args, "pattern"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireTrimmedArg(inv.Action, args, "directory"); err != nil {
			return toolCallPlan{}, err
		}
	case "globFiles":
		if _, err := requireTrimmedArg(inv.Action, args, "pattern"); err != nil {
			return toolCallPlan{}, err
		}
	case "exportFile":
		if _, err := requireTrimmedArg(inv.Action, args, "path"); err != nil {
			return toolCallPlan{}, err
		}
	case "analyzeStorage":
		if raw, ok := args["top"]; ok && raw != nil {
			top, err := clampedIntArg(inv.Action, args, "top", 20, 1, 50)
			if err != nil {
				return toolCallPlan{}, err
			}
			args["top"] = top
		}
	case "deleteFiles":
		paths, err := requireNonEmptyListArg(inv.Action, args, "paths")
		if err != nil {
			return toolCallPlan{}, err
		}
		if len(paths) > 100 {
			return toolCallPlan{}, actionError(inv.Action, "paths", "must contain at most 100 entries")
		}
		for _, raw := range paths {
			value, ok := raw.(string)
			if !ok || strings.TrimSpace(value) == "" {
				return toolCallPlan{}, actionError(inv.Action, "paths", "entries must be non-empty strings")
			}
		}
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown cloud-sandbox action")
	}
	return plan, nil
}

func browserPlan(_ context.Context, inv Invocation) (toolCallPlan, error) {
	if strings.TrimSpace(inv.Scope.TopicID) == "" {
		return toolCallPlan{}, NewError(ErrorCodeFailedPrecondition, "browser tool requires a topic context")
	}
	args := cloneArgs(inv.Arguments)
	plan := toolCallPlan{
		Arguments: args,
		TimeoutMs: 30_000,
		DeviceID:  inv.Scope.DeviceID,
		SessionID: "topic:" + strings.TrimSpace(inv.Scope.TopicID),
	}
	switch inv.Action {
	case "navigate":
		rawURL, err := requireTrimmedArg(inv.Action, args, "url")
		if err != nil {
			return toolCallPlan{}, err
		}
		validated, err := validateAbsoluteHTTPURL(inv.Action, "url", rawURL)
		if err != nil {
			return toolCallPlan{}, err
		}
		args["url"] = validated
	case "snapshot", "screenshot", "readPage":
		// no parameters.
	case "click":
		ref, _ := optionalTrimmedString(args, "ref")
		_, hasX := args["x"]
		_, hasY := args["y"]
		if ref == "" && (!hasX || !hasY) {
			return toolCallPlan{}, actionError(inv.Action, "ref", "or both x and y are required")
		}
	case "fill":
		if _, err := requireTrimmedArg(inv.Action, args, "ref"); err != nil {
			return toolCallPlan{}, err
		}
		if _, err := requireStringArg(inv.Action, args, "text"); err != nil {
			return toolCallPlan{}, err
		}
	case "press":
		if _, err := requireTrimmedArg(inv.Action, args, "key"); err != nil {
			return toolCallPlan{}, err
		}
	case "scroll":
		// dy is required by schema.
	case "setViewport":
		// width/height bounds enforced by schema.
	default:
		return toolCallPlan{}, NewError(ErrorCodeUnknownAction, "unknown browser action")
	}
	return plan, nil
}

func optionalTrimmedString(args map[string]any, field string) (string, bool) {
	value, ok := args[field]
	if !ok || value == nil {
		return "", false
	}
	str, ok := value.(string)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(str)
	return trimmed, trimmed != ""
}

func itoa(value int) string { return strconv.Itoa(value) }
