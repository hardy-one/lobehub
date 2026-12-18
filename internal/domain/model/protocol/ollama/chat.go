package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

// Decode reads an Ollama /api/chat NDJSON stream and emits normalized events.
func (*Protocol) Decode(ctx context.Context, r io.Reader, emit protocol.EmitFunc) error {
	if r == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: nil stream",
		}
	}
	if emit == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: nil event sink",
		}
	}

	state := chatStreamState{}
	reader := newLineReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		line, err := reader.next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("ollama: read chat stream: %w", err)
		}

		stop, err := state.decodeLine(ctx, line, emit)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
}

type chatStreamState struct {
	nextToolIndex int
}

type chatResponse struct {
	Model           string               `json:"model"`
	CreatedAt       string               `json:"created_at"`
	Message         *chatResponseMessage `json:"message"`
	Done            bool                 `json:"done"`
	DoneReason      string               `json:"done_reason"`
	PromptEvalCount *int64               `json:"prompt_eval_count"`
	EvalCount       *int64               `json:"eval_count"`
	Error           json.RawMessage      `json:"error"`
}

type chatResponseMessage struct {
	Role      string                 `json:"role"`
	Content   string                 `json:"content"`
	Thinking  string                 `json:"thinking"`
	ToolCalls []chatResponseToolCall `json:"tool_calls"`
}

type chatResponseToolCall struct {
	Function chatToolCallFunction `json:"function"`
}

type chatToolCallFunction struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (s *chatStreamState) decodeLine(
	ctx context.Context,
	line []byte,
	emit protocol.EmitFunc,
) (bool, error) {
	var response chatResponse
	if err := json.Unmarshal(line, &response); err != nil {
		return false, fmt.Errorf("ollama: decode chat stream chunk: %w", err)
	}

	if hasJSONValue(response.Error) {
		streamErr := decodeStreamError(response.Error)
		if err := emitEvent(ctx, emit, *streamErr); err != nil {
			return false, err
		}
		return true, nil
	}

	if response.Message != nil {
		if response.Message.Thinking != "" {
			if err := emitEvent(ctx, emit, protocol.ReasoningDelta{
				Text: response.Message.Thinking,
			}); err != nil {
				return false, err
			}
		}
		if response.Message.Content != "" {
			if err := emitEvent(ctx, emit, protocol.TextDelta{
				Text: response.Message.Content,
			}); err != nil {
				return false, err
			}
		}
		if err := s.decodeToolCalls(ctx, response.Message.ToolCalls, emit); err != nil {
			return false, err
		}
	}

	if response.Done {
		if err := emitEvent(ctx, emit, protocol.Done{
			FinishReason: mapDoneReason(response.DoneReason),
		}); err != nil {
			return false, err
		}
		if response.PromptEvalCount != nil || response.EvalCount != nil {
			prompt := int64PointerValue(response.PromptEvalCount)
			completion := int64PointerValue(response.EvalCount)
			if err := emitEvent(ctx, emit, protocol.Usage{
				PromptTokens:     prompt,
				CompletionTokens: completion,
				TotalTokens:      prompt + completion,
			}); err != nil {
				return false, err
			}
		}
	}

	return false, nil
}

func (s *chatStreamState) decodeToolCalls(
	ctx context.Context,
	calls []chatResponseToolCall,
	emit protocol.EmitFunc,
) error {
	for _, call := range calls {
		index := s.nextToolIndex
		s.nextToolIndex++

		arguments, err := decodeToolArguments(call.Function.Arguments)
		if err != nil {
			return fmt.Errorf("ollama: tool call %q: %w", call.Function.Name, err)
		}
		event := protocol.ToolCallDelta{
			Index:     index,
			ID:        synthesizeToolCallID(index, call.Function.Name),
			Name:      call.Function.Name,
			Arguments: arguments,
			Type:      "function",
		}
		if err := emitEvent(ctx, emit, event); err != nil {
			return err
		}
	}
	return nil
}

func decodeToolArguments(raw json.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "{}", nil
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal([]byte(trimmed), &text); err != nil {
			return "", errors.New("arguments string is malformed")
		}
		trimmed = strings.TrimSpace(text)
		if trimmed == "" || trimmed == "null" {
			return "{}", nil
		}
	}
	if !json.Valid([]byte(trimmed)) {
		return "", errors.New("arguments are not valid JSON")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(trimmed)); err != nil {
		return "", fmt.Errorf("compact arguments: %w", err)
	}
	return compact.String(), nil
}

func synthesizeToolCallID(index int, name string) string {
	if name == "" {
		name = "unknown_tool_call"
	}
	return name + "_" + strconv.Itoa(index)
}

func mapDoneReason(reason string) string {
	switch reason {
	case "", "stop":
		return "stop"
	default:
		return reason
	}
}

func int64PointerValue(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

type streamErrorPayload struct {
	Message string          `json:"message"`
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code"`
	Param   string          `json:"param"`
}

func decodeStreamError(raw json.RawMessage) *protocol.Error {
	trimmed := bytes.TrimSpace(raw)
	var (
		message string
		typ     string
		code    string
		param   string
	)

	if len(trimmed) > 0 {
		switch trimmed[0] {
		case '{':
			var payload streamErrorPayload
			if err := json.Unmarshal(trimmed, &payload); err == nil {
				message = payload.Message
				typ = payload.Type
				code = rawScalarString(payload.Code)
				param = payload.Param
			}
		case '"':
			var text string
			if err := json.Unmarshal(trimmed, &text); err == nil {
				message = text
			}
		default:
			message = string(trimmed)
		}
	}

	normalized := protocol.NewStreamError(code, typ, message)
	normalized.Param = param
	return normalized
}
