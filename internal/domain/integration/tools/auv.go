package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const auvDefaultTimeout = 120 * time.Second

// AUVCommandInput is the typed command forwarded to the active device.
type AUVCommandInput struct {
	Argv      []string
	Reasoning string
}

// AUVCommandResult mirrors the AUV runCommand payload: argv, exitCode,
// parsed output and optional stderr. A zero exit code does not verify the
// intended UI effect; the caller still inspects the resulting application.
type AUVCommandResult struct {
	Argv     []string `json:"argv"`
	ExitCode int      `json:"exitCode"`
	Output   any      `json:"output"`
	Stderr   string   `json:"stderr,omitempty"`
}

// AUVCommandError carries the structured result of a nonzero exit. The
// classified tool error stays caller-safe while internal callers can inspect
// the result through errors.As.
type AUVCommandError struct {
	Result AUVCommandResult
	Err    error
}

// Error implements error.
func (e *AUVCommandError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("Computer Use exited with code %d", e.Result.ExitCode)
}

// Unwrap exposes the underlying cause.
func (e *AUVCommandError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// AUVPort dispatches one typed AUV CLI invoke command to the active desktop
// device (desktop app or lh connect --auv). The adapter owns capability
// detection, device gateway routing and replay safety.
type AUVPort interface {
	RunCommand(ctx context.Context, scope Scope, input AUVCommandInput) (AUVCommandResult, error)
}

// AUVTool implements the in-process Tier 1 lobe-computer-use tool.
type AUVTool struct {
	port AUVPort
}

// NewAUVTool builds the tool over port.
func NewAUVTool(port AUVPort) (*AUVTool, error) {
	if port == nil {
		return nil, fmt.Errorf("auv tool requires an AUVPort")
	}
	return &AUVTool{port: port}, nil
}

// Manifest returns the Computer Use manifest aligned with
// packages/builtin-tool-auv.
func (*AUVTool) Manifest() Manifest { return auvManifest() }

// Execute dispatches one Computer Use action.
func (t *AUVTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "computer use service is not configured")
	}
	switch inv.Action {
	case "runCommand":
		return t.runCommand(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown computer use action %q", inv.Action))
	}
}

func (t *AUVTool) runCommand(ctx context.Context, inv Invocation) (ToolOutput, error) {
	argv, err := auvArgv(inv.Arguments)
	if err != nil {
		return ToolOutput{}, actionError("runCommand", "argv", err.Error())
	}
	reasoning := stringArg(inv.Arguments, "reasoning")

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, auvDefaultTimeout)
		defer cancel()
	}

	result, err := t.port.RunCommand(ctx, inv.Scope, AUVCommandInput{
		Argv:      argv,
		Reasoning: reasoning,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	encoded, marshalErr := json.Marshal(result)
	if marshalErr != nil {
		return ToolOutput{}, newCodedError(
			ErrorCodeInternal, "tool execution failed", marshalErr,
		)
	}
	if result.ExitCode != 0 {
		message := strings.TrimSpace(result.Stderr)
		if message == "" {
			message = fmt.Sprintf("Computer Use exited with code %d", result.ExitCode)
		}
		return ToolOutput{}, newCodedError(
			ErrorCodeFailedPrecondition,
			message,
			&AUVCommandError{Result: result},
		)
	}
	return ToolOutput{Content: string(encoded), Output: result}, nil
}

func auvArgv(args map[string]any) ([]string, error) {
	raw, exists := args["argv"]
	if !exists {
		return nil, fmt.Errorf("is required")
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("must be an array of strings")
	}
	if len(list) < 2 {
		return nil, fmt.Errorf("must have at least two items: [\"invoke\", command]")
	}
	argv := make([]string, 0, len(list))
	for index, item := range list {
		value, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("[%d] must be a string", index)
		}
		if strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("[%d] must not contain NUL", index)
		}
		argv = append(argv, value)
	}
	if strings.TrimSpace(argv[0]) != "invoke" {
		return nil, fmt.Errorf("first argument must be \"invoke\"")
	}
	if strings.TrimSpace(argv[1]) == "" {
		return nil, fmt.Errorf("second argument (command) must not be blank")
	}
	return argv, nil
}
