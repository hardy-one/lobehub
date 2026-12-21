package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

const (
	hiddenRequestState = "opaque:do-not-disclose"
	hiddenAnswer       = "private-answer"
)

// deferResponse tells the harness not to answer the current request yet.
var deferResponse = &struct{}{}

type rpcHarness struct {
	t         *testing.T
	transport *fakeTransport
	handler   func(index int, message core.Message) (any, *core.RPCError)

	mu        sync.Mutex
	requests  []core.Message
	responses []core.Message
	onReply   func(message core.Message)

	stopCh   chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

func startHarness(
	t *testing.T,
	transport *fakeTransport,
	handler func(index int, message core.Message) (any, *core.RPCError),
) *rpcHarness {
	t.Helper()
	harness := &rpcHarness{
		t:         t,
		transport: transport,
		handler:   handler,
		stopCh:    make(chan struct{}),
		done:      make(chan struct{}),
	}
	go func() {
		defer close(harness.done)
		for {
			select {
			case raw := <-transport.sent:
				messages, err := core.DecodeMessages(raw)
				if err != nil {
					t.Errorf("harness decode: %v", err)
					return
				}
				for _, message := range messages {
					switch message.Kind {
					case core.MessageKindResponse:
						harness.mu.Lock()
						harness.responses = append(harness.responses, message)
						onReply := harness.onReply
						harness.mu.Unlock()
						if onReply != nil {
							onReply(message)
						}
					case core.MessageKindRequest:
						harness.mu.Lock()
						harness.requests = append(harness.requests, message)
						index := len(harness.requests) - 1
						harness.mu.Unlock()
						result, rpcErr := handler(index, message)
						if rpcErr != nil {
							pushRPCError(t, transport, message.ID, rpcErr.Code, rpcErr.Message, rpcErr.Data)
						} else if result != deferResponse {
							pushRPCResponse(t, transport, message.ID, result)
						}
					}
				}
			case <-harness.stopCh:
				return
			case <-transport.closed:
				return
			}
		}
	}()
	return harness
}

func (h *rpcHarness) Close() {
	h.stopOnce.Do(func() {
		close(h.stopCh)
	})
	<-h.done
}

func (h *rpcHarness) RequestCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.requests)
}

func (h *rpcHarness) Request(index int) core.Message {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.requests[index]
}

func (h *rpcHarness) Responses() []core.Message {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]core.Message(nil), h.responses...)
}

func (h *rpcHarness) setOnReply(fn func(message core.Message)) {
	h.mu.Lock()
	h.onReply = fn
	h.mu.Unlock()
}

func formInputRequiredResult(message, state string, extra map[string]any) map[string]any {
	result := map[string]any{
		"resultType": "input_required",
		"inputRequests": map[string]any{
			"details": map[string]any{
				"method": "elicitation/create",
				"params": map[string]any{
					"mode":    "form",
					"message": message,
					"requestedSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"label": map[string]any{"type": "string", "minLength": 2},
						},
						"required": []string{"label"},
					},
				},
			},
		},
	}
	if state != "" {
		result["requestState"] = state
	}
	for key, value := range extra {
		result[key] = value
	}
	return result
}

func TestElicitationModernSuspendResumeAndPrivacy(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	pendingCh := make(chan PendingElicitation, 4)
	service := NewElicitationService(ElicitationServiceOptions{
		OnPending: func(pending PendingElicitation) { pendingCh <- pending },
	})
	client := initializeModernClient(t, transport, ClientOptions{
		ElicitationEnabled: true,
		Elicitation:        service,
	})
	defer func() { _ = client.Close() }()

	harness := startHarness(t, transport, func(index int, message core.Message) (any, *core.RPCError) {
		if message.Method != "tools/call" {
			return nil, &core.RPCError{Code: core.CodeMethodNotFound, Message: "unexpected"}
		}
		if index == 0 {
			return formInputRequiredResult("Label?", hiddenRequestState, nil), nil
		}
		var params map[string]any
		_ = json.Unmarshal(message.Params, &params)
		responses, _ := params["inputResponses"].(map[string]any)
		details, _ := responses["details"].(map[string]any)
		content, _ := details["content"].(map[string]any)
		return map[string]any{
			"resultType": "complete",
			"content":    []map[string]any{{"type": "text", "text": fmt.Sprintf("saved:%v", content["label"])}},
		}, nil
	})
	defer harness.Close()

	params := core.CallToolParams{
		Name:      "form",
		Arguments: json.RawMessage(`{"mode":"x"}`),
	}
	startDone := asyncCall(func() (*PendingElicitation, error) {
		_, pending, err := client.StartToolCall(context.Background(), params, CallOptions{})
		return pending, err
	})
	pending := waitPending(t, pendingCh)
	startResult := awaitCall(t, startDone)
	if startResult.err != nil || startResult.value == nil || startResult.value.ID != pending.ID {
		t.Fatalf("StartToolCall = %+v, %v", startResult.value, startResult.err)
	}
	if pending.Kind != ElicitationKindModernInputRequired || pending.Round != 1 || pending.Status != ElicitationStatusPending {
		t.Fatalf("pending = %+v", pending)
	}
	request := pending.Requests["details"]
	if request.Message != "Label?" || request.RequestedSchema == nil || request.RequestedSchema.Properties["label"].Type != "string" {
		t.Fatalf("pending request = %+v", request)
	}

	// Public projection and errors never contain requestState or answers.
	encodedPending, _ := json.Marshal(pending)
	for _, forbidden := range []string{hiddenRequestState, "requestState", hiddenAnswer} {
		if strings.Contains(string(encodedPending), forbidden) {
			t.Fatalf("pending projection leaked %q: %s", forbidden, encodedPending)
		}
	}
	if formatted := fmt.Sprintf("%+v", pending); strings.Contains(formatted, hiddenRequestState) {
		t.Fatalf("formatted pending leaked requestState: %s", formatted)
	}
	if harness.RequestCount() != 1 {
		t.Fatalf("pending must not auto-resume; requests = %d", harness.RequestCount())
	}
	time.Sleep(10 * time.Millisecond)
	if harness.RequestCount() != 1 {
		t.Fatalf("pending auto-resumed; requests = %d", harness.RequestCount())
	}

	// Invalid resolutions are rejected and keep the item pending.
	invalidCases := []map[string]core.ElicitResult{
		{"wrong": {Action: core.ElicitActionAccept}},
		{"details": {Action: core.ElicitActionAccept, Content: map[string]any{}}},
		{"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "x"}}},
		{"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": hiddenAnswer, "extra": "no"}}},
		{"details": {Action: core.ElicitActionDecline, Content: map[string]any{"label": hiddenAnswer}}},
	}
	for index, responses := range invalidCases {
		_, err := service.Resolve(context.Background(), pending.ID, fmt.Sprintf("invalid-%d", index), responses)
		if err == nil || errorKindOf(t, err) != ErrorKindInvalidArgument {
			t.Fatalf("invalid resolve %d = %v", index, err)
		}
		if strings.Contains(err.Error(), hiddenAnswer) {
			t.Fatalf("invalid resolve leaked answer: %v", err)
		}
	}
	if _, err := service.Resolve(context.Background(), pending.ID, "", map[string]core.ElicitResult{
		"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": hiddenAnswer}},
	}); err == nil || errorKindOf(t, err) != ErrorKindInvalidArgument {
		t.Fatalf("empty resolution id err = %v", err)
	}
	stored, err := service.Get(context.Background(), pending.ID)
	if err != nil || stored.Status != ElicitationStatusPending {
		t.Fatalf("invalid resolves changed state: %+v, %v", stored, err)
	}
	if harness.RequestCount() != 1 {
		t.Fatalf("invalid resolves triggered a call: %d", harness.RequestCount())
	}

	validResponses := map[string]core.ElicitResult{
		"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": hiddenAnswer}},
	}
	outcome, err := service.Resolve(context.Background(), pending.ID, "res-1", validResponses)
	if err != nil || outcome.Status != ElicitationStatusResolving {
		t.Fatalf("Resolve = %+v, %v", outcome, err)
	}
	retryOutcome, err := service.Resolve(context.Background(), pending.ID, "res-1", validResponses)
	if err != nil || retryOutcome.Status != ElicitationStatusResolving {
		t.Fatalf("idempotent Resolve = %+v, %v", retryOutcome, err)
	}
	if _, err := service.Resolve(context.Background(), pending.ID, "res-1", map[string]core.ElicitResult{
		"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "other"}},
	}); err == nil || errorKindOf(t, err) != ErrorKindConflict {
		t.Fatalf("reused resolution id err = %v", err)
	}
	if _, err := service.Resolve(context.Background(), pending.ID, "res-2", validResponses); err == nil || errorKindOf(t, err) != ErrorKindConflict {
		t.Fatalf("second resolution id err = %v", err)
	}

	waited, err := service.Wait(context.Background(), pending.ID)
	if err != nil || waited.Status != ElicitationStatusResolving {
		t.Fatalf("Wait = %+v, %v", waited, err)
	}

	// A continuation must use the original call parameters.
	if _, _, err := client.ResumeToolCall(context.Background(), core.CallToolParams{
		Name:      "other",
		Arguments: json.RawMessage(`{"mode":"x"}`),
	}, pending.ID, CallOptions{}); err == nil || errorKindOf(t, err) != ErrorKindInvalidArgument {
		t.Fatalf("mismatched Resume err = %v", err)
	}
	if harness.RequestCount() != 1 {
		t.Fatalf("mismatched Resume sent a call: %d", harness.RequestCount())
	}

	resumeDone := asyncCall(func() (*core.ToolCallResult, error) {
		result, _, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{})
		return result, err
	})
	resumeResult := awaitCall(t, resumeDone)
	if resumeResult.err != nil || resumeResult.value == nil || len(resumeResult.value.Content) != 1 {
		t.Fatalf("ResumeToolCall = %+v, %v", resumeResult.value, resumeResult.err)
	}
	if resumeResult.value.Content[0].Text != "saved:"+hiddenAnswer {
		t.Fatalf("resume content = %+v", resumeResult.value.Content)
	}
	if harness.RequestCount() != 2 {
		t.Fatalf("expected 2 tools/call requests, got %d", harness.RequestCount())
	}
	var retryParams map[string]json.RawMessage
	if err := json.Unmarshal(harness.Request(1).Params, &retryParams); err != nil {
		t.Fatalf("retry params: %v", err)
	}
	if string(retryParams["requestState"]) != `"`+hiddenRequestState+`"` {
		t.Fatalf("requestState echo = %s", retryParams["requestState"])
	}
	if !strings.Contains(string(retryParams["inputResponses"]), hiddenAnswer) {
		t.Fatalf("inputResponses missing answer: %s", retryParams["inputResponses"])
	}
	if string(retryParams["arguments"]) != `{"mode":"x"}` {
		t.Fatalf("original arguments lost: %s", retryParams["arguments"])
	}

	completed, err := service.Get(context.Background(), pending.ID)
	if err != nil || completed.Status != ElicitationStatusResolved {
		t.Fatalf("completed state = %+v, %v", completed, err)
	}
	completedJSON, _ := json.Marshal(completed)
	if strings.Contains(string(completedJSON), hiddenRequestState) || strings.Contains(string(completedJSON), hiddenAnswer) {
		t.Fatalf("completed projection leaked private data: %s", completedJSON)
	}
	finalOutcome, err := service.Wait(context.Background(), pending.ID)
	if err != nil || finalOutcome.Status != ElicitationStatusResolved {
		t.Fatalf("final Wait = %+v, %v", finalOutcome, err)
	}
}

func TestElicitationFirstWinnerAndConcurrentResolve(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	pendingCh := make(chan PendingElicitation, 4)
	service := NewElicitationService(ElicitationServiceOptions{
		OnPending: func(pending PendingElicitation) { pendingCh <- pending },
	})
	client := initializeModernClient(t, transport, ClientOptions{
		ElicitationEnabled: true,
		Elicitation:        service,
	})
	defer func() { _ = client.Close() }()
	harness := startHarness(t, transport, func(int, core.Message) (any, *core.RPCError) {
		return formInputRequiredResult("Label?", "state", nil), nil
	})
	defer harness.Close()

	_, pending, err := client.StartToolCall(context.Background(), core.CallToolParams{Name: "form"}, CallOptions{})
	if err != nil || pending == nil {
		t.Fatalf("StartToolCall = %+v, %v", pending, err)
	}
	<-pendingCh

	type resolveAttempt struct {
		id        string
		responses map[string]core.ElicitResult
	}
	attempts := []resolveAttempt{
		{
			id: "first",
			responses: map[string]core.ElicitResult{
				"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "one"}},
			},
		},
		{
			id: "second",
			responses: map[string]core.ElicitResult{
				"details": {Action: core.ElicitActionDecline},
			},
		},
	}
	type attemptResult struct {
		attempt resolveAttempt
		outcome *ElicitationOutcome
		err     error
	}
	results := make(chan attemptResult, len(attempts))
	start := make(chan struct{})
	for _, attempt := range attempts {
		attempt := attempt
		go func() {
			<-start
			outcome, resolveErr := service.Resolve(context.Background(), pending.ID, attempt.id, attempt.responses)
			results <- attemptResult{attempt: attempt, outcome: outcome, err: resolveErr}
		}()
	}
	close(start)
	var winner *attemptResult
	var loser *attemptResult
	for i := 0; i < len(attempts); i++ {
		result := <-results
		if result.err == nil {
			if winner != nil {
				t.Fatalf("multiple resolves succeeded: %+v and %+v", winner, result)
			}
			copied := result
			winner = &copied
		} else {
			copied := result
			loser = &copied
		}
	}
	if winner == nil || loser == nil {
		t.Fatalf("winner=%+v loser=%+v", winner, loser)
	}
	stored, err := service.Get(context.Background(), pending.ID)
	if err != nil || stored.Status != winner.outcome.Status {
		t.Fatalf("stored status = %+v, winner %+v, %v", stored, winner, err)
	}
	retry, err := service.Resolve(context.Background(), pending.ID, winner.attempt.id, winner.attempt.responses)
	if err != nil || retry.Status != winner.outcome.Status {
		t.Fatalf("winner retry = %+v, %v", retry, err)
	}
}

func TestCallToolInteractiveModernLoop(t *testing.T) {
	t.Parallel()

	t.Run("accept resumes original call", func(t *testing.T) {
		transport := newFakeTransport(true)
		pendingCh := make(chan PendingElicitation, 4)
		service := NewElicitationService(ElicitationServiceOptions{
			OnPending: func(pending PendingElicitation) { pendingCh <- pending },
		})
		client := initializeModernClient(t, transport, ClientOptions{
			ElicitationEnabled: true,
			Elicitation:        service,
		})
		defer func() { _ = client.Close() }()
		harness := startHarness(t, transport, func(index int, message core.Message) (any, *core.RPCError) {
			if index == 0 {
				return formInputRequiredResult("Label?", hiddenRequestState, nil), nil
			}
			var params map[string]any
			_ = json.Unmarshal(message.Params, &params)
			responses, _ := params["inputResponses"].(map[string]any)
			details, _ := responses["details"].(map[string]any)
			content, _ := details["content"].(map[string]any)
			return map[string]any{
				"resultType": "complete",
				"content":    []map[string]any{{"type": "text", "text": fmt.Sprintf("saved:%v", content["label"])}},
			}, nil
		})
		defer harness.Close()

		callDone := asyncCall(func() (*core.ToolCallResult, error) {
			return client.CallTool(context.Background(), core.CallToolParams{Name: "form"}, CallOptions{
				Interactive: true,
			})
		})
		pending := waitPending(t, pendingCh)
		if _, err := service.Resolve(context.Background(), pending.ID, "interactive", map[string]core.ElicitResult{
			"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "hello"}},
		}); err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		result := awaitCall(t, callDone)
		if result.err != nil || result.value == nil || result.value.Content[0].Text != "saved:hello" {
			t.Fatalf("interactive CallTool = %+v, %v", result.value, result.err)
		}
		if harness.RequestCount() != 2 {
			t.Fatalf("interactive CallTool requests = %d", harness.RequestCount())
		}
		stored, _ := service.Get(context.Background(), pending.ID)
		if stored.Status != ElicitationStatusResolved {
			t.Fatalf("interactive state = %+v", stored)
		}
	})

	t.Run("decline terminates without retry", func(t *testing.T) {
		transport := newFakeTransport(true)
		pendingCh := make(chan PendingElicitation, 4)
		service := NewElicitationService(ElicitationServiceOptions{
			OnPending: func(pending PendingElicitation) { pendingCh <- pending },
		})
		client := initializeModernClient(t, transport, ClientOptions{
			ElicitationEnabled: true,
			Elicitation:        service,
		})
		defer func() { _ = client.Close() }()
		harness := startHarness(t, transport, func(int, core.Message) (any, *core.RPCError) {
			return formInputRequiredResult("Label?", hiddenRequestState, nil), nil
		})
		defer harness.Close()

		callDone := asyncCall(func() (*core.ToolCallResult, error) {
			return client.CallTool(context.Background(), core.CallToolParams{Name: "form"}, CallOptions{
				Interactive: true,
			})
		})
		pending := waitPending(t, pendingCh)
		if _, err := service.Resolve(context.Background(), pending.ID, "interactive-decline", map[string]core.ElicitResult{
			"details": {Action: core.ElicitActionDecline},
		}); err != nil {
			t.Fatalf("Resolve decline: %v", err)
		}
		result := awaitCall(t, callDone)
		if result.err == nil || errorKindOf(t, result.err) != ErrorKindUserDeclined {
			t.Fatalf("interactive decline err = %v", result.err)
		}
		if harness.RequestCount() != 1 {
			t.Fatalf("interactive decline retried: %d", harness.RequestCount())
		}
	})
}

func TestElicitationDeclineCancelAndTimeout(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	pendingCh := make(chan PendingElicitation, 16)
	service := NewElicitationService(ElicitationServiceOptions{
		OnPending: func(pending PendingElicitation) { pendingCh <- pending },
	})
	client := initializeModernClient(t, transport, ClientOptions{
		ElicitationEnabled: true,
		Elicitation:        service,
	})
	defer func() { _ = client.Close() }()
	harness := startHarness(t, transport, func(int, core.Message) (any, *core.RPCError) {
		return formInputRequiredResult("Label?", hiddenRequestState, nil), nil
	})
	defer harness.Close()

	startPending := func(opts CallOptions) *PendingElicitation {
		t.Helper()
		_, pending, err := client.StartToolCall(
			context.Background(),
			core.CallToolParams{Name: "form", Arguments: json.RawMessage(`{"n":1}`)},
			opts,
		)
		if err != nil || pending == nil {
			t.Fatalf("StartToolCall = %+v, %v", pending, err)
		}
		<-pendingCh
		return pending
	}
	accepted := map[string]core.ElicitResult{
		"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "ok"}},
	}
	declined := map[string]core.ElicitResult{"details": {Action: core.ElicitActionDecline}}
	canceled := map[string]core.ElicitResult{"details": {Action: core.ElicitActionCancel}}
	params := core.CallToolParams{Name: "form", Arguments: json.RawMessage(`{"n":1}`)}

	t.Run("decline", func(t *testing.T) {
		before := harness.RequestCount()
		pending := startPending(CallOptions{})
		outcome, err := service.Resolve(context.Background(), pending.ID, "decline", declined)
		if err != nil || outcome.Status != ElicitationStatusDeclined {
			t.Fatalf("Resolve decline = %+v, %v", outcome, err)
		}
		if _, err := service.Wait(context.Background(), pending.ID); err == nil || errorKindOf(t, err) != ErrorKindUserDeclined {
			t.Fatalf("Wait decline err = %v", err)
		}
		if _, _, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{}); err == nil || errorKindOf(t, err) != ErrorKindUserDeclined {
			t.Fatalf("Resume decline err = %v", err)
		}
		if harness.RequestCount() != before+1 {
			t.Fatalf("decline retried tools/call: %d -> %d", before, harness.RequestCount())
		}
		stored, _ := service.Get(context.Background(), pending.ID)
		if stored.Status != ElicitationStatusDeclined {
			t.Fatalf("declined state = %+v", stored)
		}
	})

	t.Run("resolve cancel", func(t *testing.T) {
		before := harness.RequestCount()
		pending := startPending(CallOptions{})
		outcome, err := service.Resolve(context.Background(), pending.ID, "cancel", canceled)
		if err != nil || outcome.Status != ElicitationStatusCanceled {
			t.Fatalf("Resolve cancel = %+v, %v", outcome, err)
		}
		if _, err := service.Wait(context.Background(), pending.ID); err == nil || errorKindOf(t, err) != ErrorKindCanceled {
			t.Fatalf("Wait cancel err = %v", err)
		}
		if _, _, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{}); err == nil || errorKindOf(t, err) != ErrorKindCanceled {
			t.Fatalf("Resume cancel err = %v", err)
		}
		if harness.RequestCount() != before+1 {
			t.Fatalf("cancel retried tools/call")
		}
	})

	t.Run("explicit cancel", func(t *testing.T) {
		before := harness.RequestCount()
		pending := startPending(CallOptions{})
		if err := service.Cancel(context.Background(), pending.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		if err := service.Cancel(context.Background(), pending.ID); err != nil {
			t.Fatalf("idempotent Cancel: %v", err)
		}
		if _, err := service.Wait(context.Background(), pending.ID); err == nil || errorKindOf(t, err) != ErrorKindCanceled {
			t.Fatalf("Wait explicit cancel err = %v", err)
		}
		if _, _, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{}); err == nil || errorKindOf(t, err) != ErrorKindCanceled {
			t.Fatalf("Resume explicit cancel err = %v", err)
		}
		if harness.RequestCount() != before+1 {
			t.Fatalf("explicit cancel retried tools/call")
		}
	})

	t.Run("caller context cancel", func(t *testing.T) {
		before := harness.RequestCount()
		pending := startPending(CallOptions{})
		waitCtx, cancel := context.WithCancel(context.Background())
		waitDone := asyncCall(func() (*ElicitationOutcome, error) {
			return service.Wait(waitCtx, pending.ID)
		})
		cancel()
		waited := awaitCall(t, waitDone)
		if waited.err == nil || errorKindOf(t, waited.err) != ErrorKindCanceled {
			t.Fatalf("Wait ctx cancel err = %v", waited.err)
		}
		stored, _ := service.Get(context.Background(), pending.ID)
		if stored.Status != ElicitationStatusCanceled {
			t.Fatalf("caller cancel state = %+v", stored)
		}
		if _, _, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{}); err == nil || errorKindOf(t, err) != ErrorKindCanceled {
			t.Fatalf("Resume after caller cancel err = %v", err)
		}
		if harness.RequestCount() != before+1 {
			t.Fatalf("caller cancel retried tools/call")
		}
		_ = accepted
	})

	t.Run("past deadline", func(t *testing.T) {
		before := harness.RequestCount()
		pending := startPending(CallOptions{Deadline: time.Now().Add(-time.Second)})
		if _, err := service.Wait(context.Background(), pending.ID); err == nil || errorKindOf(t, err) != ErrorKindTimeout {
			t.Fatalf("Wait past deadline err = %v", err)
		}
		if _, _, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{}); err == nil || errorKindOf(t, err) != ErrorKindTimeout {
			t.Fatalf("Resume past deadline err = %v", err)
		}
		stored, _ := service.Get(context.Background(), pending.ID)
		if stored.Status != ElicitationStatusTimedOut {
			t.Fatalf("timeout state = %+v", stored)
		}
		if harness.RequestCount() != before+1 {
			t.Fatalf("timeout retried tools/call")
		}
	})

	t.Run("timer deadline", func(t *testing.T) {
		pending := startPending(CallOptions{Deadline: time.Now().Add(40 * time.Millisecond)})
		waitDone := asyncCall(func() (*ElicitationOutcome, error) {
			return service.Wait(context.Background(), pending.ID)
		})
		waited := awaitCall(t, waitDone)
		if waited.err == nil || errorKindOf(t, waited.err) != ErrorKindTimeout {
			t.Fatalf("Wait timer err = %v", waited.err)
		}
		stored, _ := service.Get(context.Background(), pending.ID)
		if stored.Status != ElicitationStatusTimedOut {
			t.Fatalf("timer timeout state = %+v", stored)
		}
	})

	t.Run("wait context deadline", func(t *testing.T) {
		pending := startPending(CallOptions{})
		waitCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		if _, err := service.Wait(waitCtx, pending.ID); err == nil || errorKindOf(t, err) != ErrorKindTimeout {
			t.Fatalf("Wait context deadline err = %v", err)
		}
		stored, _ := service.Get(context.Background(), pending.ID)
		if stored.Status != ElicitationStatusTimedOut {
			t.Fatalf("wait deadline state = %+v", stored)
		}
	})
}

func TestElicitationStateOnlyAndMultipleRounds(t *testing.T) {
	t.Parallel()

	t.Run("state only", func(t *testing.T) {
		transport := newFakeTransport(true)
		service := NewElicitationService(ElicitationServiceOptions{})
		client := initializeModernClient(t, transport, ClientOptions{
			ElicitationEnabled: true,
			Elicitation:        service,
		})
		defer func() { _ = client.Close() }()
		var retryParams map[string]json.RawMessage
		var mu sync.Mutex
		harness := startHarness(t, transport, func(index int, message core.Message) (any, *core.RPCError) {
			if index == 0 {
				return map[string]any{"resultType": "input_required", "requestState": hiddenRequestState}, nil
			}
			mu.Lock()
			_ = json.Unmarshal(message.Params, &retryParams)
			mu.Unlock()
			return map[string]any{
				"resultType": "complete",
				"content":    []map[string]any{{"type": "text", "text": "state-done"}},
			}, nil
		})
		defer harness.Close()

		params := core.CallToolParams{Name: "state_url"}
		_, pending, err := client.StartToolCall(context.Background(), params, CallOptions{})
		if err != nil || pending == nil || !pending.ContinuationOnly || len(pending.Requests) != 0 || pending.Status != ElicitationStatusPending {
			t.Fatalf("state-only pending = %+v, %v", pending, err)
		}
		rawPending, _ := json.Marshal(pending)
		if strings.Contains(string(rawPending), hiddenRequestState) || strings.Contains(string(rawPending), "requestState") {
			t.Fatalf("state-only pending leaked requestState: %s", rawPending)
		}
		if _, err := service.Resolve(context.Background(), pending.ID, "state-res", map[string]core.ElicitResult{
			core.ContinuationControlKey: {Action: core.ElicitActionAccept},
		}); err != nil {
			t.Fatalf("Resolve continuation: %v", err)
		}
		result, nextPending, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{})
		if err != nil || nextPending != nil || result == nil || result.Content[0].Text != "state-done" {
			t.Fatalf("Resume state-only = %+v, %+v, %v", result, nextPending, err)
		}
		mu.Lock()
		encoded, _ := json.Marshal(retryParams)
		mu.Unlock()
		if string(retryParams["requestState"]) != `"`+hiddenRequestState+`"` {
			t.Fatalf("state-only requestState echo = %s", encoded)
		}
		if string(retryParams["inputResponses"]) != `{}` {
			t.Fatalf("state-only inputResponses = %s", retryParams["inputResponses"])
		}
		if strings.Contains(string(retryParams["inputResponses"]), core.ContinuationControlKey) {
			t.Fatalf("continuation control leaked to wire: %s", encoded)
		}
	})

	t.Run("multiple rounds and stale rejection", func(t *testing.T) {
		transport := newFakeTransport(true)
		pendingCh := make(chan PendingElicitation, 4)
		service := NewElicitationService(ElicitationServiceOptions{
			OnPending: func(pending PendingElicitation) { pendingCh <- pending },
		})
		client := initializeModernClient(t, transport, ClientOptions{
			ElicitationEnabled: true,
			Elicitation:        service,
		})
		defer func() { _ = client.Close() }()
		harness := startHarness(t, transport, func(index int, _ core.Message) (any, *core.RPCError) {
			switch index {
			case 0:
				return formInputRequiredResult("First", "state-1", nil), nil
			case 1:
				return formInputRequiredResult("Second", "state-2", nil), nil
			default:
				return map[string]any{
					"resultType": "complete",
					"content":    []map[string]any{{"type": "text", "text": "rounds-done"}},
				}, nil
			}
		})
		defer harness.Close()

		params := core.CallToolParams{Name: "multi"}
		_, first, err := client.StartToolCall(context.Background(), params, CallOptions{})
		if err != nil || first == nil || first.Round != 1 {
			t.Fatalf("first pending = %+v, %v", first, err)
		}
		<-pendingCh
		acceptFirst := map[string]core.ElicitResult{
			"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "first"}},
		}
		if _, err := service.Resolve(context.Background(), first.ID, "first-res", acceptFirst); err != nil {
			t.Fatalf("resolve first: %v", err)
		}
		result, second, err := client.ResumeToolCall(context.Background(), params, first.ID, CallOptions{})
		if err != nil || result != nil || second == nil || second.Round != 2 {
			t.Fatalf("second pending = %+v, %+v, %v", result, second, err)
		}
		<-pendingCh
		if _, err := service.Resolve(context.Background(), first.ID, "stale-res", acceptFirst); err == nil || errorKindOf(t, err) != ErrorKindConflict {
			t.Fatalf("stale resolve err = %v", err)
		}
		firstStored, _ := service.Get(context.Background(), first.ID)
		if firstStored.Status != ElicitationStatusResolved {
			t.Fatalf("first round state = %+v", firstStored)
		}
		acceptSecond := map[string]core.ElicitResult{
			"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "second"}},
		}
		if _, err := service.Resolve(context.Background(), second.ID, "second-res", acceptSecond); err != nil {
			t.Fatalf("resolve second: %v", err)
		}
		final, nextPending, err := client.ResumeToolCall(context.Background(), params, second.ID, CallOptions{})
		if err != nil || nextPending != nil || final == nil || final.Content[0].Text != "rounds-done" {
			t.Fatalf("final resume = %+v, %+v, %v", final, nextPending, err)
		}
		if harness.RequestCount() != 3 {
			t.Fatalf("tools/call count = %d", harness.RequestCount())
		}
	})

	t.Run("round cap", func(t *testing.T) {
		transport := newFakeTransport(true)
		service := NewElicitationService(ElicitationServiceOptions{})
		client := initializeModernClient(t, transport, ClientOptions{
			ElicitationEnabled: true,
			Elicitation:        service,
		})
		defer func() { _ = client.Close() }()
		harness := startHarness(t, transport, func(int, core.Message) (any, *core.RPCError) {
			return formInputRequiredResult("Again", "state", nil), nil
		})
		defer harness.Close()

		params := core.CallToolParams{Name: "loop"}
		opts := CallOptions{MaxRounds: 2}
		_, first, err := client.StartToolCall(context.Background(), params, opts)
		if err != nil || first == nil {
			t.Fatalf("start: %+v, %v", first, err)
		}
		if _, err := service.Resolve(context.Background(), first.ID, "r1", map[string]core.ElicitResult{
			"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "one"}},
		}); err != nil {
			t.Fatalf("resolve 1: %v", err)
		}
		_, second, err := client.ResumeToolCall(context.Background(), params, first.ID, opts)
		if err != nil || second == nil {
			t.Fatalf("round 2: %+v, %v", second, err)
		}
		if _, err := service.Resolve(context.Background(), second.ID, "r2", map[string]core.ElicitResult{
			"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "two"}},
		}); err != nil {
			t.Fatalf("resolve 2: %v", err)
		}
		_, next, err := client.ResumeToolCall(context.Background(), params, second.ID, opts)
		if err == nil || errorKindOf(t, err) != ErrorKindProtocol || next != nil {
			t.Fatalf("round cap result = %+v, %v", next, err)
		}
		if harness.RequestCount() != 3 {
			t.Fatalf("round cap request count = %d", harness.RequestCount())
		}
	})
}

func TestElicitationLegacyURLRequiredFlow(t *testing.T) {
	t.Parallel()
	urlErrorData := map[string]any{
		"elicitations": []map[string]any{{
			"mode":          "url",
			"message":       "Open setup",
			"url":           "https://example.com/complete",
			"elicitationId": "elicit-1",
		}},
	}

	t.Run("accept retries original call without continuation fields", func(t *testing.T) {
		transport := newFakeTransport(true)
		service := NewElicitationService(ElicitationServiceOptions{})
		client := initializeModernClient(t, transport, ClientOptions{
			ElicitationEnabled: true,
			Elicitation:        service,
		})
		defer func() { _ = client.Close() }()
		var mu sync.Mutex
		var retryParams map[string]json.RawMessage
		harness := startHarness(t, transport, func(index int, message core.Message) (any, *core.RPCError) {
			if index == 0 {
				return nil, &core.RPCError{
					Code:    core.CodeURLElicitationRequired,
					Message: "URL elicitation required",
					Data:    mustMarshal(urlErrorData),
				}
			}
			mu.Lock()
			_ = json.Unmarshal(message.Params, &retryParams)
			mu.Unlock()
			return map[string]any{
				"resultType": "complete",
				"content":    []map[string]any{{"type": "text", "text": "url-saved"}},
			}, nil
		})
		defer harness.Close()

		params := core.CallToolParams{Name: "legacy_url", Arguments: json.RawMessage(`{"x":1}`)}
		_, pending, err := client.StartToolCall(context.Background(), params, CallOptions{})
		if err != nil || pending == nil || pending.Kind != ElicitationKindLegacyURL || pending.Round != 1 {
			t.Fatalf("legacy URL pending = %+v, %v", pending, err)
		}
		request := pending.Requests["url_0"]
		if request.Mode != core.ElicitModeURL || request.URL != "https://example.com/complete" || request.ElicitationID != "elicit-1" {
			t.Fatalf("legacy URL request = %+v", request)
		}
		if _, err := service.Resolve(context.Background(), pending.ID, "url-res", map[string]core.ElicitResult{
			"url_0": {Action: core.ElicitActionAccept},
		}); err != nil {
			t.Fatalf("Resolve URL accept: %v", err)
		}
		result, next, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{})
		if err != nil || next != nil || result == nil || result.Content[0].Text != "url-saved" {
			t.Fatalf("Resume legacy URL = %+v, %+v, %v", result, next, err)
		}
		mu.Lock()
		_, hasResponses := retryParams["inputResponses"]
		_, hasState := retryParams["requestState"]
		encoded, _ := json.Marshal(retryParams)
		mu.Unlock()
		if hasResponses || hasState {
			t.Fatalf("legacy URL retry carried continuation fields: %s", encoded)
		}
	})

	t.Run("decline never retries", func(t *testing.T) {
		transport := newFakeTransport(true)
		service := NewElicitationService(ElicitationServiceOptions{})
		client := initializeModernClient(t, transport, ClientOptions{
			ElicitationEnabled: true,
			Elicitation:        service,
		})
		defer func() { _ = client.Close() }()
		harness := startHarness(t, transport, func(int, core.Message) (any, *core.RPCError) {
			return nil, &core.RPCError{
				Code:    core.CodeURLElicitationRequired,
				Message: "URL elicitation required",
				Data:    mustMarshal(urlErrorData),
			}
		})
		defer harness.Close()

		params := core.CallToolParams{Name: "legacy_url"}
		_, pending, err := client.StartToolCall(context.Background(), params, CallOptions{})
		if err != nil || pending == nil {
			t.Fatalf("StartToolCall = %+v, %v", pending, err)
		}
		if _, err := service.Resolve(context.Background(), pending.ID, "url-decline", map[string]core.ElicitResult{
			"url_0": {Action: core.ElicitActionDecline},
		}); err != nil {
			t.Fatalf("Resolve URL decline: %v", err)
		}
		if _, _, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{}); err == nil || errorKindOf(t, err) != ErrorKindUserDeclined {
			t.Fatalf("Resume URL decline err = %v", err)
		}
		if harness.RequestCount() != 1 {
			t.Fatalf("declined URL call retried: %d", harness.RequestCount())
		}
	})

	t.Run("invalid legacy error shape", func(t *testing.T) {
		transport := newFakeTransport(true)
		service := NewElicitationService(ElicitationServiceOptions{})
		client := initializeModernClient(t, transport, ClientOptions{
			ElicitationEnabled: true,
			Elicitation:        service,
		})
		defer func() { _ = client.Close() }()
		harness := startHarness(t, transport, func(int, core.Message) (any, *core.RPCError) {
			return nil, &core.RPCError{
				Code: core.CodeURLElicitationRequired,
				// Legacy URL shape is missing elicitationId.
				Data: mustMarshal(map[string]any{
					"elicitations": []map[string]any{{"mode": "url", "message": "x", "url": "https://example.com"}},
				}),
			}
		})
		defer harness.Close()
		if _, _, err := client.StartToolCall(context.Background(), core.CallToolParams{Name: "legacy_url"}, CallOptions{}); err == nil || errorKindOf(t, err) != ErrorKindProtocol {
			t.Fatalf("invalid URL error shape err = %v", err)
		}
	})
}

func TestLegacyServerElicitationRequestFlow(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	pendingCh := make(chan PendingElicitation, 8)
	service := NewElicitationService(ElicitationServiceOptions{
		OnPending: func(pending PendingElicitation) { pendingCh <- pending },
	})
	client := initializeLegacyClient(t, transport, ClientOptions{
		ElicitationEnabled: true,
		Elicitation:        service,
	})
	defer func() { _ = client.Close() }()

	var (
		mu          sync.Mutex
		toolCallIDs = map[string]json.RawMessage{}
		replies     []core.Message
	)
	formSchema := map[string]any{
		"type":       "object",
		"properties": map[string]any{"label": map[string]any{"type": "string"}},
	}
	deferElicit := func(serverID string, message core.Message, params map[string]any) (any, *core.RPCError) {
		mu.Lock()
		toolCallIDs[serverID] = append(json.RawMessage(nil), message.ID...)
		mu.Unlock()
		pushRPCRequest(t, transport, serverID, "elicitation/create", params)
		return deferResponse, nil
	}
	harness := startHarness(t, transport, func(_ int, message core.Message) (any, *core.RPCError) {
		var params map[string]json.RawMessage
		_ = json.Unmarshal(message.Params, &params)
		var name string
		_ = json.Unmarshal(params["name"], &name)
		switch name {
		case "form":
			return deferElicit("srv-1", message, map[string]any{
				"mode":            "form",
				"message":         "Label?",
				"requestedSchema": formSchema,
			})
		case "invalid":
			return deferElicit("srv-invalid", message, map[string]any{
				"mode":    "form",
				"message": "Bad",
				"requestedSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"passwd": map[string]any{"type": "string"}},
				},
			})
		case "decline":
			return deferElicit("srv-decline", message, map[string]any{
				"mode":            "form",
				"message":         "Decline?",
				"requestedSchema": formSchema,
			})
		case "timeout":
			return deferElicit("srv-timeout", message, map[string]any{
				"mode":            "form",
				"message":         "Timeout?",
				"requestedSchema": formSchema,
			})
		default:
			return map[string]any{}, nil
		}
	})
	defer harness.Close()
	harness.setOnReply(func(reply core.Message) {
		mu.Lock()
		replies = append(replies, reply)
		serverID := strings.Trim(core.IDKey(reply.ID), `"`)
		toolCallID := append(json.RawMessage(nil), toolCallIDs[serverID]...)
		mu.Unlock()
		var result core.ElicitResult
		if reply.Error == nil {
			_ = json.Unmarshal(reply.Result, &result)
		}
		var text string
		switch serverID {
		case "srv-1":
			label, _ := result.Content["label"].(string)
			text = "saved:" + label
		case "srv-decline":
			text = "declined:" + string(result.Action)
		case "srv-timeout":
			text = "timed-out:" + string(result.Action)
		case "srv-invalid":
			text = "invalid-handled"
		}
		if len(toolCallID) == 0 {
			t.Errorf("unexpected server reply id %s", reply.ID)
			return
		}
		pushRPCResponse(t, transport, toolCallID, map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
		})
	})

	// Accept flow.
	acceptDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "form"}, CallOptions{Interactive: true})
	})
	pending := waitPending(t, pendingCh)
	if pending.Kind != ElicitationKindLegacyRequest || pending.Requests["input"].Message != "Label?" {
		t.Fatalf("legacy pending = %+v", pending)
	}
	if _, err := service.Resolve(context.Background(), pending.ID, "legacy-res", map[string]core.ElicitResult{
		"input": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "hello"}},
	}); err != nil {
		t.Fatalf("Resolve legacy: %v", err)
	}
	accepted := awaitCall(t, acceptDone)
	if accepted.err != nil || accepted.value == nil || accepted.value.Content[0].Text != "saved:hello" {
		t.Fatalf("legacy accept result = %+v, %v", accepted.value, accepted.err)
	}
	stored, _ := service.Get(context.Background(), pending.ID)
	if stored.Status != ElicitationStatusResolved {
		t.Fatalf("legacy accepted state = %+v", stored)
	}

	// Invalid legacy request schema -> JSON-RPC Invalid params, not a pending item.
	invalidDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "invalid"}, CallOptions{Interactive: true})
	})
	invalidResult := awaitCall(t, invalidDone)
	if invalidResult.err != nil || invalidResult.value == nil || invalidResult.value.Content[0].Text != "invalid-handled" {
		t.Fatalf("invalid request call = %+v, %v", invalidResult.value, invalidResult.err)
	}
	select {
	case leaked := <-pendingCh:
		t.Fatalf("invalid elicitation created a pending item: %+v", leaked)
	case <-time.After(20 * time.Millisecond):
	}
	mu.Lock()
	var invalidReply *core.Message
	for index := range replies {
		if core.IDKey(replies[index].ID) == `"srv-invalid"` {
			invalidReply = &replies[index]
		}
	}
	mu.Unlock()
	if invalidReply == nil || invalidReply.Error == nil || invalidReply.Error.Code != core.CodeInvalidParams {
		t.Fatalf("invalid elicitation reply = %+v", invalidReply)
	}
	if strings.Contains(invalidReply.Error.Message, "passwd") {
		t.Fatalf("invalid reply leaked request: %+v", invalidReply.Error)
	}

	// Decline flow: the server receives the decline and the pending state stays declined.
	declineDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "decline"}, CallOptions{Interactive: true})
	})
	declinePending := waitPending(t, pendingCh)
	if _, err := service.Resolve(context.Background(), declinePending.ID, "legacy-decline", map[string]core.ElicitResult{
		"input": {Action: core.ElicitActionDecline},
	}); err != nil {
		t.Fatalf("Resolve decline: %v", err)
	}
	declineResult := awaitCall(t, declineDone)
	if declineResult.err != nil || declineResult.value == nil || declineResult.value.Content[0].Text != "declined:decline" {
		t.Fatalf("legacy decline result = %+v, %v", declineResult.value, declineResult.err)
	}
	declineState, _ := service.Get(context.Background(), declinePending.ID)
	if declineState.Status != ElicitationStatusDeclined {
		t.Fatalf("legacy decline state = %+v", declineState)
	}

	// Timeout flow: the client answers cancel automatically to the server request.
	timeoutDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "timeout"}, CallOptions{
			Interactive: true,
			Deadline:    time.Now().Add(60 * time.Millisecond),
		})
	})
	timeoutPending := waitPending(t, pendingCh)
	timeoutResult := awaitCall(t, timeoutDone)
	if timeoutResult.err != nil || timeoutResult.value == nil || timeoutResult.value.Content[0].Text != "timed-out:cancel" {
		t.Fatalf("legacy timeout result = %+v, %v", timeoutResult.value, timeoutResult.err)
	}
	timeoutState, _ := service.Get(context.Background(), timeoutPending.ID)
	if timeoutState.Status != ElicitationStatusTimedOut {
		t.Fatalf("legacy timeout state = %+v", timeoutState)
	}
	if _, err := service.Wait(context.Background(), timeoutPending.ID); err == nil || errorKindOf(t, err) != ErrorKindTimeout {
		t.Fatalf("legacy timeout wait err = %v", err)
	}
}
