package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeAgentBuilderPort struct {
	AgentBuilderPort
	scope   Scope
	patch   AgentConfigPatch
	models  []AvailableProvider
	install string
	err     error
}

func (f *fakeAgentBuilderPort) GetAvailableModels(_ context.Context, scope Scope, _ string) ([]AvailableProvider, error) {
	f.scope = scope
	return f.models, f.err
}

func (f *fakeAgentBuilderPort) InstallPlugin(_ context.Context, scope Scope, _ string, identifier, _ string) (PluginInstallResult, error) {
	f.scope, f.install = scope, identifier
	return PluginInstallResult{Installed: true, PluginID: identifier}, f.err
}

func (f *fakeAgentBuilderPort) UpdateAgentConfig(_ context.Context, scope Scope, input AgentConfigPatch) (AgentConfigUpdateResult, error) {
	f.scope, f.patch = scope, input
	return AgentConfigUpdateResult{AgentID: input.AgentID, UpdatedFields: []string{"model"}}, f.err
}

func TestAgentBuilderToolManifestAndExecution(t *testing.T) {
	port := &fakeAgentBuilderPort{
		models: []AvailableProvider{{ID: "openai", Name: "OpenAI", Models: []AvailableModel{{ID: "gpt-4o", Name: "GPT-4o"}}}},
	}
	tool, err := NewAgentBuilderTool(port)
	if err != nil {
		t.Fatalf("NewAgentBuilderTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 5 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	install, ok := tool.Manifest().Action("installPlugin")
	if !ok || install.Intervention.Mode != InterventionAlways || install.Intervention.Type != "plugin_install" {
		t.Fatalf("installPlugin policy = %#v", install.Intervention)
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", AgentID: "agent-1",
		Permissions: []string{PermissionAgentBuilderRead, PermissionAgentBuilderWrite},
	}
	call := Call{
		Identifier: AgentBuilderIdentifier, Action: "getAvailableModels",
		Arguments: mustArgs(t, map[string]any{"providerId": "openai"}), Scope: scope,
	}
	result := executeOK(t, registry, call)
	if port.scope.AgentID != "agent-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if len(outputMap(t, result)["providers"].([]AvailableProvider)) != 1 {
		t.Fatalf("models output = %#v", result.Output)
	}
	assertBatchUnknownAction(t, registry, AgentBuilderIdentifier, scope)
	assertBatchPermissionDenied(t, registry, call)

	// Legacy nested config.meta is normalized into meta and kept out of config.
	updateCall := Call{
		Identifier: AgentBuilderIdentifier, Action: "updateConfig",
		Arguments: mustArgs(t, map[string]any{
			"config": map[string]any{"model": "gpt-4o", "meta": map[string]any{"title": "Nested"}},
			"meta":   map[string]any{"avatar": "🤖"},
		}),
		Scope: scope,
	}
	executeOK(t, registry, updateCall)
	if port.patch.AgentID != "agent-1" || port.patch.Config["model"] != "gpt-4o" {
		t.Fatalf("patch = %#v", port.patch)
	}
	if _, exists := port.patch.Config["meta"]; exists {
		t.Fatalf("nested meta leaked into config: %#v", port.patch.Config)
	}
	if port.patch.Meta["title"] != "Nested" || port.patch.Meta["avatar"] != "🤖" {
		t.Fatalf("normalized meta = %#v", port.patch.Meta)
	}

	installCall := Call{
		Identifier: AgentBuilderIdentifier, Action: "installPlugin",
		Arguments: mustArgs(t, map[string]any{"identifier": "lobe-web-browsing", "source": "official"}),
		Scope:     scope,
	}
	if errCode := executeErr(t, registry, installCall).Code; errCode != ErrorCodeInterventionRequired {
		t.Fatalf("install approval code = %q", errCode)
	}
	installCall.Approved = true
	executeOK(t, registry, installCall)
	if port.install != "lobe-web-browsing" {
		t.Fatalf("install identifier = %q", port.install)
	}

	// Missing active agent is a failed precondition.
	noAgent := scope
	noAgent.AgentID = ""
	toolErr := executeErr(t, registry, Call{
		Identifier: AgentBuilderIdentifier, Action: "updatePrompt",
		Arguments: mustArgs(t, map[string]any{"prompt": "hello"}), Scope: noAgent,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing agent code = %q", toolErr.Code)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: AgentBuilderIdentifier, Action: "updatePrompt",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: AgentBuilderIdentifier, Action: "searchMarketTools",
		Arguments: mustArgs(t, map[string]any{"pageSize": 50}), Scope: scope,
	})

	port.err = ErrUnavailable
	toolErr = executeErr(t, registry, Call{
		Identifier: AgentBuilderIdentifier, Action: "getAvailableModels",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
	if toolErr.Code != ErrorCodeUnavailable {
		t.Fatalf("port unavailable = %#v", toolErr)
	}
	port.err = errors.New("provider secret")
	assertBatchInternalSanitized(t, registry, Call{
		Identifier: AgentBuilderIdentifier, Action: "getAvailableModels",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
}
