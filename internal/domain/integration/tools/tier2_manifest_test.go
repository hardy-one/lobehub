package tools

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

func tier2TestDeps() (Tier2Dependencies, *fakeRunner, *fakeRelay, *fakeHTTPPort, *fakeSSRFGuard) {
	runner := &fakeRunner{}
	relay := &fakeRelay{}
	httpPort := &fakeHTTPPort{}
	ssrf := &fakeSSRFGuard{}
	return Tier2Dependencies{
		Runner:      runner,
		DeviceRelay: relay,
		HTTP:        httpPort,
		SSRF:        ssrf,
	}, runner, relay, httpPort, ssrf
}

func newTier2TestRegistry(t *testing.T) (*Registry, Tier2Dependencies) {
	t.Helper()
	deps, _, _, _, _ := tier2TestDeps()
	registry, err := NewTier2BuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewTier2BuiltinRegistry: %v", err)
	}
	return registry, deps
}

func fullBuiltinDeps(tier2 Tier2Dependencies) BuiltinDependencies {
	return BuiltinDependencies{
		KnowledgeBase: &stubKnowledgeBasePort{},
		Memory:        &stubMemoryPort{},
		Message:       &stubMessagePort{},
		Task:          &stubTaskPort{},
		Goal:          &stubGoalPort{},
		Tier2:         &tier2,
	}
}

func allTier2Permissions() []string {
	return []string{
		PermissionRemoteDeviceRead,
		PermissionRemoteDeviceWrite,
		PermissionLocalSystemRead,
		PermissionLocalSystemWrite,
		PermissionClaudeCodeRead,
		PermissionClaudeCodeWrite,
		PermissionAgentEmailRead,
		PermissionAgentEmailWrite,
		PermissionMcpEventsRead,
		PermissionMcpEventsWrite,
		PermissionCloudSandboxRead,
		PermissionCloudSandboxWrite,
		PermissionBrowserRead,
		PermissionBrowserControl,
		PermissionImageGenerationRead,
		PermissionImageGenerationWrite,
		PermissionVideoGenerationRead,
		PermissionVideoGenerationWrite,
		PermissionWebBrowsingRead,
		PermissionWebhookRead,
		PermissionWebhookWrite,
	}
}

func tier2Scope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "tpc-1",
		TaskID:      "task-1",
		MessageID:   "msg-1",
		DeviceID:    "dev-scope",
		OperationID: "op-1",
		Permissions: allTier2Permissions(),
	}
}

func executeTier2OK(t *testing.T, registry *Registry, call Call) Execution {
	t.Helper()
	if call.Scope.UserID == "" {
		call.Scope = tier2Scope()
	}
	result, err := registry.Execute(context.Background(), call)
	if err != nil {
		t.Fatalf("Execute(%s.%s) error: %v", call.Identifier, call.Action, err)
	}
	if !result.Success {
		t.Fatalf("Execute(%s.%s) not successful: %#v", call.Identifier, call.Action, result)
	}
	return result
}

func TestTier2ManifestsAndRegistration(t *testing.T) {
	tier2Deps, _, _, _, _ := tier2TestDeps()
	registry, err := NewBuiltinRegistry(fullBuiltinDeps(tier2Deps))
	if err != nil {
		t.Fatalf("NewBuiltinRegistry with Tier2: %v", err)
	}

	wantIDs := append([]string{}, BuiltinIdentifiers()...)
	wantIDs = append(wantIDs, Tier2Identifiers()...)
	sort.Strings(wantIDs)
	gotIDs := registry.Identifiers()
	if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("identifiers = %#v, want %#v", gotIDs, wantIDs)
	}
	if len(gotIDs) != 17 {
		t.Fatalf("identifier count = %d, want 17", len(gotIDs))
	}

	expectedActions := map[string][]string{
		RemoteDeviceIdentifier:    {"listOnlineDevices", "activateDevice"},
		LocalSystemIdentifier:     {"readFile", "searchFiles", "moveFiles", "writeFile", "editFile", "runCommand", "getCommandOutput", "killCommand", "grepContent", "globFiles"},
		ClaudeCodeIdentifier:      {"Agent", "askUserQuestion", "Bash", "Edit", "EnterWorktree", "ExitWorktree", "Glob", "Grep", "Monitor", "Read", "ScheduleWakeup", "SendMessage", "Skill", "TaskCreate", "TaskGet", "TaskList", "TaskOutput", "TaskStop", "TaskUpdate", "TodoWrite", "ToolSearch", "WebFetch", "WebSearch", "Write"},
		AgentEmailIdentifier:      {"listMailboxes", "createMailbox", "readInbox", "searchMessages", "readMessage", "readThread", "sendMessage", "waitForMessage"},
		McpEventsIdentifier:       {"listEventTypes", "subscribeEvent", "listSubscriptions", "renameSubscription", "checkSubscription", "unsubscribeEvent"},
		CloudSandboxIdentifier:    {"executeCode", "listFiles", "readFile", "searchFiles", "moveFiles", "writeFile", "editFile", "runCommand", "getCommandOutput", "killCommand", "grepContent", "globFiles", "exportFile", "analyzeStorage", "deleteFiles"},
		BrowserIdentifier:         {"navigate", "snapshot", "click", "fill", "press", "scroll", "setViewport", "screenshot", "readPage"},
		ImageGenerationIdentifier: {"listImageModels", "getImageModelParameters", "generateImage", "getImageGenerationStatus"},
		VideoGenerationIdentifier: {"listVideoModels", "getVideoModelParameters", "generateVideo", "getVideoGenerationStatus"},
		WebBrowsingIdentifier:     {"search", "crawlSinglePage", "crawlMultiPages"},
		WebhookIdentifier:         {"listWebhooks", "createWebhook", "updateWebhook", "setWebhookRoute", "removeWebhookRoute", "sendTestWebhook", "listWebhookCalls", "deleteWebhook"},
	}

	manifests := registry.List()
	byID := make(map[string]Manifest, len(manifests))
	for _, manifest := range manifests {
		byID[manifest.Identifier] = manifest
		if _, err := json.Marshal(manifest); err != nil {
			t.Fatalf("%s manifest not JSON serializable: %v", manifest.Identifier, err)
		}
	}
	for id, wantActions := range expectedActions {
		manifest, ok := byID[id]
		if !ok {
			t.Fatalf("manifest %s missing", id)
		}
		if manifest.Type != "builtin" {
			t.Fatalf("%s type = %q", id, manifest.Type)
		}
		if !manifest.RequiresActor {
			t.Fatalf("%s should require an actor", id)
		}
		if len(manifest.Actions) != len(wantActions) {
			t.Fatalf("%s actions = %d, want %d", id, len(manifest.Actions), len(wantActions))
		}
		for _, actionName := range wantActions {
			action, ok := manifest.Action(actionName)
			if !ok {
				t.Fatalf("%s.%s missing", id, actionName)
			}
			if len(action.Permissions) == 0 {
				t.Fatalf("%s.%s has no permissions", id, actionName)
			}
			if action.Parameters == nil || action.Parameters["type"] != "object" {
				t.Fatalf("%s.%s has invalid parameters schema", id, actionName)
			}
			if _, err := json.Marshal(action.Parameters); err != nil {
				t.Fatalf("%s.%s schema not serializable: %v", id, actionName, err)
			}
			if action.Intervention.Normalized().Mode == "" {
				t.Fatalf("%s.%s has invalid intervention", id, actionName)
			}
		}
	}

	webSearch, _ := byID[WebBrowsingIdentifier].Action("search")
	if webSearch.MaxCallsPerOperation != 10 {
		t.Fatalf("web search maxCalls = %d", webSearch.MaxCallsPerOperation)
	}
	localRead, _ := byID[LocalSystemIdentifier].Action("readFile")
	if localRead.Intervention.Mode != InterventionRequired || localRead.Intervention.Type != "pathScopeAudit" {
		t.Fatalf("local readFile intervention = %#v", localRead.Intervention)
	}
	localRun, _ := byID[LocalSystemIdentifier].Action("runCommand")
	if localRun.Intervention.Mode != InterventionRequired {
		t.Fatalf("local runCommand intervention = %#v", localRun.Intervention)
	}
	cloudDelete, _ := byID[CloudSandboxIdentifier].Action("deleteFiles")
	if cloudDelete.Intervention.Mode != InterventionAlways || cloudDelete.Intervention.Type != "cloudSandboxDeleteAudit" {
		t.Fatalf("cloud deleteFiles intervention = %#v", cloudDelete.Intervention)
	}
	emailSend, _ := byID[AgentEmailIdentifier].Action("sendMessage")
	if emailSend.Intervention.Mode != InterventionAlways || emailSend.Intervention.Type != "agentEmailOutboundAudit" {
		t.Fatalf("email sendMessage intervention = %#v", emailSend.Intervention)
	}
	mcpSubscribe, _ := byID[McpEventsIdentifier].Action("subscribeEvent")
	if mcpSubscribe.Intervention.Mode != InterventionRequired {
		t.Fatalf("mcp subscribe intervention = %#v", mcpSubscribe.Intervention)
	}
	webhookCreate, _ := byID[WebhookIdentifier].Action("createWebhook")
	if webhookCreate.Intervention.Mode != InterventionRequired {
		t.Fatalf("webhook create intervention = %#v", webhookCreate.Intervention)
	}

	// Leaving Tier2 nil preserves the original six-tool registry.
	legacy, err := NewBuiltinRegistry(BuiltinDependencies{
		KnowledgeBase: &stubKnowledgeBasePort{},
		Memory:        &stubMemoryPort{},
		Message:       &stubMessagePort{},
		Task:          &stubTaskPort{},
		Goal:          &stubGoalPort{},
	})
	if err != nil {
		t.Fatalf("legacy NewBuiltinRegistry: %v", err)
	}
	if len(legacy.Identifiers()) != 6 {
		t.Fatalf("legacy identifiers = %#v", legacy.Identifiers())
	}
}

func TestTier2DependenciesRequired(t *testing.T) {
	base, _, _, _, _ := tier2TestDeps()
	base.Runner = nil
	if _, err := NewTier2BuiltinTools(base); err == nil {
		t.Fatal("missing Runner accepted")
	}
	base, _, _, _, _ = tier2TestDeps()
	base.DeviceRelay = nil
	if _, err := NewTier2BuiltinTools(base); err == nil {
		t.Fatal("missing DeviceRelay accepted")
	}
	base, _, _, _, _ = tier2TestDeps()
	base.HTTP = nil
	if _, err := NewTier2BuiltinTools(base); err == nil {
		t.Fatal("missing HTTP accepted")
	}
	base, _, _, _, _ = tier2TestDeps()
	base.SSRF = nil
	if _, err := NewTier2BuiltinTools(base); err == nil {
		t.Fatal("missing SSRF accepted")
	}
	if _, err := NewClaudeCodeTool(&fakeRunner{}, nil); err == nil {
		t.Fatal("claude-code accepted nil SSRF")
	}
}

func TestTier2BuiltinToolsWithTier2Field(t *testing.T) {
	tier2Deps, _, _, _, _ := tier2TestDeps()
	tools, err := NewBuiltinTools(fullBuiltinDeps(tier2Deps))
	if err != nil {
		t.Fatalf("NewBuiltinTools: %v", err)
	}
	if len(tools) != 17 {
		t.Fatalf("tools = %d, want 17", len(tools))
	}
}
