package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeActivatorPort struct {
	scope           Scope
	activated       []string
	manifests       []ActivatorToolManifest
	marked          []string
	explain         map[string]string
	skillResult     ActivatorSkillResult
	skillCalls      []string
	toolManifestLog [][]string
	err             error
}

func (f *fakeActivatorPort) ActivatedToolIDs(ctx context.Context, scope Scope) ([]string, error) {
	f.scope = scope
	if f.err != nil {
		return nil, f.err
	}
	return append([]string(nil), f.activated...), nil
}

func (f *fakeActivatorPort) ToolManifests(ctx context.Context, scope Scope, identifiers []string) ([]ActivatorToolManifest, error) {
	f.scope = scope
	f.toolManifestLog = append(f.toolManifestLog, append([]string(nil), identifiers...))
	if f.err != nil {
		return nil, f.err
	}
	out := make([]ActivatorToolManifest, 0)
	for _, manifest := range f.manifests {
		if containsString(identifiers, manifest.Identifier) {
			out = append(out, manifest)
		}
	}
	return out, nil
}

func (f *fakeActivatorPort) ListToolManifests(ctx context.Context, scope Scope) ([]ActivatorToolManifest, error) {
	f.scope = scope
	if f.err != nil {
		return nil, f.err
	}
	return append([]ActivatorToolManifest(nil), f.manifests...), nil
}

func (f *fakeActivatorPort) MarkActivated(ctx context.Context, scope Scope, identifiers []string) error {
	f.scope = scope
	f.marked = append(f.marked, identifiers...)
	return f.err
}

func (f *fakeActivatorPort) ExplainNotFound(ctx context.Context, scope Scope, identifier string) (string, bool) {
	if f.explain == nil {
		return "", false
	}
	reason, ok := f.explain[identifier]
	return reason, ok
}

func (f *fakeActivatorPort) ActivateSkill(ctx context.Context, scope Scope, name string) (ActivatorSkillResult, error) {
	f.scope = scope
	f.skillCalls = append(f.skillCalls, name)
	if f.err != nil {
		return ActivatorSkillResult{}, f.err
	}
	if f.skillResult.Success {
		return f.skillResult, nil
	}
	return ActivatorSkillResult{Success: false}, nil
}

func activatorScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		Permissions: []string{PermissionActivatorActivate},
	}
}

func activatorWebBrowsingManifest() ActivatorToolManifest {
	return ActivatorToolManifest{
		Identifier: "lobe-web-browsing",
		Name:       "Web Browsing",
		Type:       "builtin",
		APIDescriptions: []ActivatorAPIDescription{
			{Name: "search", Description: "Search the web."},
			{Name: "crawlSinglePage", Description: "Crawl one page."},
		},
	}
}

func TestActivatorToolResolutionAndApproval(t *testing.T) {
	port := &fakeActivatorPort{manifests: []ActivatorToolManifest{activatorWebBrowsingManifest()}}
	tool, err := NewActivatorTool(port)
	if err != nil {
		t.Fatalf("NewActivatorTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	call := Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments:  mustArgs(t, map[string]any{"identifiers": []any{"lobe-web-browsing____search"}, "reason": "need search"}),
		Scope:      activatorScope(),
	}

	// Approval is required before any activation port call.
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInterventionRequired || toolErr.Intervention == nil ||
		toolErr.Intervention.Mode != InterventionRequired ||
		toolErr.Intervention.Type != InterventionTypeActivatorAudit {
		t.Fatalf("unapproved activation = %#v", toolErr)
	}
	if len(port.toolManifestLog) != 0 {
		t.Fatal("port called without approval")
	}

	call.Approved = true
	result := executeOK(t, registry, call)
	if port.scope.UserID != "user-1" || port.scope.AgentID != "agent-1" || port.scope.TopicID != "topic-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if len(port.marked) != 1 || port.marked[0] != "lobe-web-browsing" {
		t.Fatalf("marked = %#v", port.marked)
	}
	if !strings.Contains(result.Content, "Successfully activated tools: lobe-web-browsing.search, lobe-web-browsing.crawlSinglePage.") {
		t.Fatalf("content = %q", result.Content)
	}
	state := outputMap(t, result)
	if len(state["activatedTools"].([]map[string]any)) != 1 ||
		len(state["notFound"].([]string)) != 0 || len(state["alreadyActive"].([]string)) != 0 {
		t.Fatalf("state = %#v", state)
	}

	// Bare API name requires the full discovery list.
	port.toolManifestLog = nil
	port.marked = nil
	result = executeOK(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments:  mustArgs(t, map[string]any{"identifiers": []any{"search"}, "reason": "search"}),
		Scope:      activatorScope(),
		Approved:   true,
	})
	if len(port.toolManifestLog) < 2 {
		t.Fatalf("expected probe + list manifests, got %#v", port.toolManifestLog)
	}
	if !strings.Contains(result.Content, "lobe-web-browsing.search") {
		t.Fatalf("bare API content = %q", result.Content)
	}

	// Hashed api segment resolves to the identifier prefix.
	port.marked = nil
	result = executeOK(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments: mustArgs(t, map[string]any{
			"identifiers": []any{"lobe-web-browsing____" + activatorHashSegment("search")},
			"reason":      "search",
		}),
		Scope:    activatorScope(),
		Approved: true,
	})
	if !strings.Contains(result.Content, "lobe-web-browsing.search") {
		t.Fatalf("hashed wire content = %q", result.Content)
	}

	// Already-active tools are reported without being marked again.
	port.activated = []string{"lobe-web-browsing"}
	port.marked = nil
	result = executeOK(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments:  mustArgs(t, map[string]any{"identifiers": []any{"lobe-web-browsing"}, "reason": "again"}),
		Scope:      activatorScope(),
		Approved:   true,
	})
	if len(port.marked) != 0 || !strings.Contains(result.Content, "Already active: lobe-web-browsing") {
		t.Fatalf("already active result = %q marked=%#v", result.Content, port.marked)
	}
}

func TestActivatorToolNotFoundSkillFallbackAndErrors(t *testing.T) {
	port := &fakeActivatorPort{
		manifests: []ActivatorToolManifest{activatorWebBrowsingManifest()},
		explain:   map[string]string{"lobe-remote-device": "Device switching is off for this run."},
	}
	tool, _ := NewActivatorTool(port)
	registry := newToolRegistry(t, tool)

	result := executeOK(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments: mustArgs(t, map[string]any{
			"identifiers": []any{"lobe-remote-device", "nonexistent", "skill-name"},
			"reason":      "need tools",
		}),
		Scope:    activatorScope(),
		Approved: true,
	})
	if !strings.Contains(result.Content, "Not available: lobe-remote-device. Device switching is off for this run.") {
		t.Fatalf("not available content = %q", result.Content)
	}
	if !strings.Contains(result.Content, "Not found: nonexistent, skill-name") {
		t.Fatalf("not found content = %q", result.Content)
	}
	state := outputMap(t, result)
	if len(state["notAvailable"].([]map[string]any)) != 1 || len(state["notFound"].([]string)) != 3 {
		t.Fatalf("state = %#v", state)
	}

	// Skill fallback success.
	port.explain = nil
	port.skillCalls = nil
	port.skillResult = ActivatorSkillResult{Success: true, Content: "Skill activated.", State: map[string]any{"name": "skill-name"}}
	result = executeOK(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments:  mustArgs(t, map[string]any{"identifiers": []any{"skill-name"}, "reason": "need skill"}),
		Scope:      activatorScope(),
		Approved:   true,
	})
	if !strings.Contains(result.Content, "Skill activated.") {
		t.Fatalf("skill fallback content = %q", result.Content)
	}
	if len(port.skillCalls) != 1 || port.skillCalls[0] != "skill-name" {
		t.Fatalf("skill calls = %#v", port.skillCalls)
	}

	// Empty identifiers rejected.
	toolErr := executeErr(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments:  mustArgs(t, map[string]any{"identifiers": []any{}, "reason": "x"}),
		Scope:      activatorScope(),
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("empty identifiers code = %q", toolErr.Code)
	}

	// Permission denied.
	toolErr = executeErr(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments:  mustArgs(t, map[string]any{"identifiers": []any{"lobe-web-browsing"}, "reason": "x"}),
		Scope:      Scope{UserID: "user-1"},
		Approved:   true,
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	// Raw port error sanitized.
	port.err = errors.New("tool manifest store secret leaked")
	toolErr = executeErr(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments:  mustArgs(t, map[string]any{"identifiers": []any{"lobe-web-browsing"}, "reason": "x"}),
		Scope:      activatorScope(),
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("raw error = %#v", toolErr)
	}
}

func TestActivatorAmbiguousBareAPINameNotResolved(t *testing.T) {
	other := ActivatorToolManifest{
		Identifier:      "other-tool",
		Name:            "Other Tool",
		APIDescriptions: []ActivatorAPIDescription{{Name: "search", Description: "Search something else."}},
	}
	port := &fakeActivatorPort{manifests: []ActivatorToolManifest{activatorWebBrowsingManifest(), other}}
	tool, _ := NewActivatorTool(port)
	registry := newToolRegistry(t, tool)
	result := executeOK(t, registry, Call{
		Identifier: ActivatorIdentifier,
		Action:     "activateTools",
		Arguments:  mustArgs(t, map[string]any{"identifiers": []any{"search"}, "reason": "x"}),
		Scope:      activatorScope(),
		Approved:   true,
	})
	if !strings.Contains(result.Content, "Not found: search") {
		t.Fatalf("ambiguous content = %q", result.Content)
	}
}
