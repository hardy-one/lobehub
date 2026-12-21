package wiring_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
)

type memoryBlobStore struct {
	mu    sync.Mutex
	data  map[string][]byte
	types map[string]string
}

func newMemoryBlobStore() *memoryBlobStore {
	return &memoryBlobStore{
		data:  map[string][]byte{},
		types: map[string]string{},
	}
}

func (s *memoryBlobStore) Put(
	_ context.Context,
	key string,
	data []byte,
	contentType string,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := append([]byte(nil), data...)
	s.data[key] = copied
	s.types[key] = contentType
	return nil
}

func (s *memoryBlobStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.data[key]
	if !ok {
		return nil, errors.New("blob not found")
	}
	return append([]byte(nil), data...), nil
}

func (s *memoryBlobStore) Delete(_ context.Context, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, key := range keys {
		delete(s.data, key)
		delete(s.types, key)
	}
	return nil
}

type fakeCanvasValidator struct {
	rejectSubstring string
	err             error
}

func (v *fakeCanvasValidator) ValidateCanvasProject(
	_ context.Context,
	_ tools.Scope,
	files []workspacewiring.CanvasProjectFile,
) ([]workspacewiring.CanvasValidationIssue, error) {
	if v.err != nil {
		return nil, v.err
	}
	if v.rejectSubstring != "" {
		for _, file := range files {
			if strings.Contains(string(file.Content), v.rejectSubstring) {
				line := 1
				return []workspacewiring.CanvasValidationIssue{{
					File: file.Path, Line: &line, Rule: "component",
					Message: "unknown component rejected by test validator",
				}}, nil
			}
		}
	}
	return nil, nil
}

type fakeCanvasGuideSource struct {
	guide  string
	read   bool
	err    error
	hasErr error
}

func (s *fakeCanvasGuideSource) BuildCanvasGuide(
	_ context.Context,
	_ tools.Scope,
) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.guide, nil
}

func (s *fakeCanvasGuideSource) HasReadCanvasGuide(
	_ context.Context,
	_ tools.Scope,
) (bool, error) {
	if s.hasErr != nil {
		return false, s.hasErr
	}
	return s.read, nil
}

type fakeCanvasFileRefResolver struct {
	data        []byte
	contentType string
	err         error
}

func (r *fakeCanvasFileRefResolver) ResolveCanvasFileRef(
	_ context.Context,
	_ tools.Scope,
	_ string,
) ([]byte, string, error) {
	if r.err != nil {
		return nil, "", r.err
	}
	return r.data, r.contentType, nil
}

type fakeWidgetRunExecutor struct {
	mu       sync.Mutex
	requests []workspacewiring.WidgetRunRequest
	fail     bool
	status   string
}

func (r *fakeWidgetRunExecutor) ExecuteWidgetRun(
	_ context.Context,
	_ tools.Scope,
	request workspacewiring.WidgetRunRequest,
) (workspacewiring.WidgetRunOutcome, error) {
	r.mu.Lock()
	r.requests = append(r.requests, request)
	r.mu.Unlock()
	if r.fail {
		return workspacewiring.WidgetRunOutcome{}, errors.New("sandbox unavailable")
	}
	status := r.status
	if status == "" {
		status = "succeeded"
	}
	exitCode := 0
	duration := 12
	stdout := `{"type":"data","data":{"value":42}}`
	sandboxID := "sbx_test"
	return workspacewiring.WidgetRunOutcome{
		Status:     status,
		DurationMs: &duration,
		ExitCode:   &exitCode,
		Output:     map[string]any{"type": "data", "data": map[string]any{"value": 42}},
		Stdout:     &stdout,
		SandboxID:  &sandboxID,
	}, nil
}

func (r *fakeWidgetRunExecutor) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.requests)
}

type fakeWidgetPresetCatalog struct {
	presets []workspacewiring.WidgetPresetRecord
}

func (c *fakeWidgetPresetCatalog) ListWidgetPresets(
	_ context.Context,
	_ tools.Scope,
	category string,
) ([]workspacewiring.WidgetPresetRecord, error) {
	if category == "" {
		return append([]workspacewiring.WidgetPresetRecord{}, c.presets...), nil
	}
	result := make([]workspacewiring.WidgetPresetRecord, 0)
	for _, preset := range c.presets {
		if preset.Category == category {
			result = append(result, preset)
		}
	}
	return result, nil
}

func (c *fakeWidgetPresetCatalog) FindWidgetPreset(
	_ context.Context,
	_ tools.Scope,
	id string,
) (*workspacewiring.WidgetPresetRecord, bool, error) {
	for index := range c.presets {
		if c.presets[index].ID == id {
			return &c.presets[index], true, nil
		}
	}
	return nil, false, nil
}

func executeToolErrCode(
	t *testing.T,
	registry *tools.Registry,
	call tools.Call,
) *tools.Error {
	t.Helper()
	_, err := registry.Execute(context.Background(), call)
	if err == nil {
		t.Fatalf("execute %s.%s succeeded, want error", call.Identifier, call.Action)
	}
	category := tools.ErrorCategory(err)
	if category == nil {
		t.Fatalf("execute %s.%s error %v has no category", call.Identifier, call.Action, err)
	}
	return category
}

func outputMap(t *testing.T, result tools.Execution) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(result.Output)
	if err != nil {
		t.Fatalf("marshal execution output: %v", err)
	}
	decoded := map[string]any{}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal execution output: %v", err)
	}
	return decoded
}

func uiRegistry(t *testing.T, opts ...toolswiring.Option) *tools.Registry {
	t.Helper()
	registry, err := toolswiring.NewUIRegistry(pgtest.DB, opts...)
	if err != nil {
		t.Fatalf("NewUIRegistry: %v", err)
	}
	return registry
}

func uiScope(
	userID, workspaceID, agentID, projectID string,
	permissions ...string,
) tools.Scope {
	return tools.Scope{
		UserID:      userID,
		WorkspaceID: workspaceID,
		AgentID:     agentID,
		ProjectID:   projectID,
		Permissions: permissions,
	}
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func numberValue(value any) int {
	number, _ := value.(float64)
	return int(number)
}

func workspaceIDPtr(value string) *string {
	copied := value
	return &copied
}
