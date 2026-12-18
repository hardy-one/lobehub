package router_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/router"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type appInvokeInput = app.InvokeInput

func stringsContains(value, substr string) bool {
	return strings.Contains(value, substr)
}

type scriptedInvoker struct {
	mu    sync.Mutex
	calls []app.InvokeInput
	fn    func(call int, input app.InvokeInput, emit protocol.EmitFunc) error
}

func (s *scriptedInvoker) Invoke(
	ctx context.Context,
	input app.InvokeInput,
	emit protocol.EmitFunc,
) error {
	s.mu.Lock()
	s.calls = append(s.calls, input)
	call := len(s.calls)
	s.mu.Unlock()
	return s.fn(call, input, emit)
}

func (s *scriptedInvoker) snapshot() []app.InvokeInput {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]app.InvokeInput(nil), s.calls...)
}

func (s *scriptedInvoker) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func boolPtr(value bool) *bool {
	return &value
}

func intPtr(value int) *int {
	return &value
}

func floatPtr(value float64) *float64 {
	return &value
}

func mustRuntime(t *testing.T, options router.Options) *router.Runtime {
	t.Helper()
	if options.Logger == nil {
		options.Logger = discardLogger()
	}
	runtime, err := router.New(options)
	if err != nil {
		t.Fatalf("new router runtime: %v", err)
	}
	return runtime
}

func textRequest(modelID string) router.ChatRequest {
	return router.ChatRequest{
		Request: protocol.Request{
			Model: modelID,
			Messages: []protocol.Message{
				{Role: protocol.RoleUser, Content: "hello"},
			},
			Stream: true,
		},
	}
}

func emitText(emit protocol.EmitFunc, text string) error {
	if err := emit(protocol.TextDelta{Text: text}); err != nil {
		return err
	}
	return emit(protocol.Done{FinishReason: "stop"})
}

func emitEmpty(emit protocol.EmitFunc, usage *protocol.Usage) error {
	if usage != nil {
		if err := emit(*usage); err != nil {
			return err
		}
	}
	return emit(protocol.Done{FinishReason: "stop"})
}

func upstreamHTTP(status int, errorType providers.ErrorType, message string) error {
	return &app.Error{
		Kind:       app.ErrorKindUpstreamHTTP,
		StatusCode: status,
		ErrorType:  errorType,
		Message:    message,
	}
}

func upstreamStream(message string) error {
	return &app.Error{
		Kind:      app.ErrorKindUpstreamStream,
		ErrorType: providers.ErrorStreamChunk,
		Message:   message,
	}
}

type eventSink struct {
	mu     sync.Mutex
	events []protocol.Event
}

func (s *eventSink) emit(event protocol.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
	return nil
}

func (s *eventSink) snapshot() []protocol.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]protocol.Event(nil), s.events...)
}

func usageRecord(
	prompt, completion, total, cached, cacheWrite, reasoning int64,
) *protocol.Usage {
	return &protocol.Usage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		TotalTokens:      total,
		CachedTokens:     cached,
		CacheWriteTokens: cacheWrite,
		ReasoningTokens:  reasoning,
	}
}

func attemptChannel(input app.InvokeInput) string {
	if input.Attempt == nil {
		return ""
	}
	return input.Attempt.ChannelID
}

func tokenUsage(prompt, completion, total int64) *model.TokenUsage {
	return &model.TokenUsage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		TotalTokens:      total,
	}
}
