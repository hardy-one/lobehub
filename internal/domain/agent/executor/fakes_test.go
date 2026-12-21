package executor_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	agentcontext "github.com/hardy-one/lobehub-native/internal/domain/agent/context"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

type fakeLLM struct {
	mu      sync.Mutex
	callFn  func(ctx context.Context, request runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error)
	calls   []runtime.LLMRequest
	aborted bool
}

func (f *fakeLLM) Call(
	ctx context.Context,
	request runtime.LLMRequest,
	onChunk func(runtime.LLMChunk) error,
) (runtime.LLMResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, request)
	fn := f.callFn
	f.mu.Unlock()
	if fn != nil {
		response, err := fn(ctx, request, onChunk)
		if errors.Is(err, context.Canceled) {
			f.mu.Lock()
			f.aborted = true
			f.mu.Unlock()
		}
		return response, err
	}
	return runtime.LLMResponse{Content: "ok"}, nil
}

func (f *fakeLLM) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeLLM) wasAborted() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.aborted
}

type fakeContextBuilder struct {
	compressFn func(ctx context.Context, input agentcontext.CompressionInput) (agentcontext.CompressionOutput, error)
}

func (f *fakeContextBuilder) Build(
	_ context.Context,
	input agentcontext.Input,
) (agentcontext.Output, error) {
	return agentcontext.Output{Messages: input.Messages}, nil
}

func (f *fakeContextBuilder) Compress(
	ctx context.Context,
	input agentcontext.CompressionInput,
) (agentcontext.CompressionOutput, error) {
	if f.compressFn != nil {
		return f.compressFn(ctx, input)
	}
	return agentcontext.CompressionOutput{
		ParentMessageID:   input.ParentMessageID,
		CurrentTokenCount: input.CurrentTokenCount,
		Skipped:           true,
	}, nil
}

func (f *fakeContextBuilder) ResolveBlob(
	_ context.Context,
	ref model.BlobRef,
) (model.ResolvedBlob, error) {
	return model.ResolvedBlob{Key: ref.Key(), Resolved: true, URL: ref.URL}, nil
}

type fakeSubAgents struct {
	dispatchFn func(ctx context.Context, request runtime.SubAgentDispatchRequest) (runtime.SubAgentsResult, error)
	calls      []runtime.SubAgentDispatchRequest
	mu         sync.Mutex
}

func (f *fakeSubAgents) Dispatch(
	ctx context.Context,
	request runtime.SubAgentDispatchRequest,
) (runtime.SubAgentsResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, request)
	fn := f.dispatchFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, request)
	}
	return runtime.SubAgentsResult{}, nil
}

type fakeBilling struct {
	mu      sync.Mutex
	allowed bool
	denyMsg string
	records []runtime.UsageRecord
	checks  int
}

func (f *fakeBilling) CheckQuota(
	_ context.Context,
	_ runtime.QuotaCheckRequest,
) (runtime.QuotaDecision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	if f.denyMsg != "" {
		return runtime.QuotaDecision{Allowed: false, Reason: f.denyMsg}, nil
	}
	return runtime.QuotaDecision{Allowed: f.allowed}, nil
}

func (f *fakeBilling) RecordUsage(_ context.Context, record runtime.UsageRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, record)
	return nil
}

type fakeTool struct {
	manifest tools.Manifest
	execFn   func(ctx context.Context, inv tools.Invocation) (tools.ToolOutput, error)
	mu       sync.Mutex
	calls    int
}

func (f *fakeTool) Manifest() tools.Manifest { return f.manifest }

func (f *fakeTool) Execute(ctx context.Context, inv tools.Invocation) (tools.ToolOutput, error) {
	f.mu.Lock()
	f.calls++
	fn := f.execFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, inv)
	}
	return tools.ToolOutput{Content: "ok"}, nil
}

func (f *fakeTool) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func echoToolManifest() tools.Manifest {
	return tools.Manifest{
		Identifier:    "test-tool",
		Name:          "Test Tool",
		Description:   "echo test tool",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []tools.ActionManifest{{
			Name:         "echo",
			Description:  "echo message",
			Intervention: tools.InterventionPolicy{Mode: tools.InterventionNever},
			Parameters: map[string]any{
				"type":                 "object",
				"additionalProperties": true,
				"properties":           map[string]any{"message": map[string]any{"type": "string"}},
				"required":             []string{"message"},
			},
		}},
	}
}

func newTestRegistry(t *testing.T, echo, approval, failing *fakeTool) *tools.Registry {
	t.Helper()
	registry, err := tools.NewRegistry(echo, approval, failing)
	if err != nil {
		t.Fatalf("tools.NewRegistry: %v", err)
	}
	return registry
}

func newFakeEchoTool() *fakeTool {
	return &fakeTool{
		manifest: echoToolManifest(),
		execFn: func(_ context.Context, inv tools.Invocation) (tools.ToolOutput, error) {
			message, _ := inv.Arguments["message"].(string)
			return tools.ToolOutput{Content: "echo:" + message}, nil
		},
	}
}

func newFakeApprovalTool() *fakeTool {
	return &fakeTool{
		manifest: tools.Manifest{
			Identifier:    "approval-tool",
			Name:          "Approval Tool",
			Description:   "needs approval",
			Type:          "builtin",
			RequiresActor: true,
			Actions: []tools.ActionManifest{{
				Name:        "danger",
				Description: "dangerous action",
				Intervention: tools.InterventionPolicy{
					Mode: tools.InterventionRequired, Type: "approval", Reason: "needs approval",
				},
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": true,
					"properties":           map[string]any{},
				},
			}},
		},
		execFn: func(_ context.Context, _ tools.Invocation) (tools.ToolOutput, error) {
			return tools.ToolOutput{Content: "approved-ok"}, nil
		},
	}
}

func newFakeFailingTool() *fakeTool {
	return &fakeTool{
		manifest: tools.Manifest{
			Identifier:    "failing-tool",
			Name:          "Failing Tool",
			Description:   "fails",
			Type:          "builtin",
			RequiresActor: true,
			Actions: []tools.ActionManifest{{
				Name:         "boom",
				Description:  "always fails",
				Intervention: tools.InterventionPolicy{Mode: tools.InterventionNever},
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": true,
					"properties":           map[string]any{},
				},
			}},
		},
		execFn: func(_ context.Context, _ tools.Invocation) (tools.ToolOutput, error) {
			return tools.ToolOutput{}, tools.ErrPermissionDenied
		},
	}
}
