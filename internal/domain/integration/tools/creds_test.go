package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeCredsPort struct {
	scope        Scope
	ref          CredsDeviceReference
	authorized   []CredsDeviceReference
	composio     CredsComposioService
	connected    bool
	authorizeURL string
	redirectURI  string
	injectResult CredsInjectResult
	keys         []string
	err          error
	calls        int
}

func (f *fakeCredsPort) CheckDeviceCredential(ctx context.Context, scope Scope, key string) (CredsDeviceReference, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return CredsDeviceReference{}, f.err
	}
	ref := f.ref
	if ref.Key == "" {
		ref.Key = key
	}
	return ref, nil
}

func (f *fakeCredsPort) AuthorizeDeviceCredential(ctx context.Context, scope Scope, ref CredsDeviceReference) error {
	f.calls++
	f.scope = scope
	f.authorized = append(f.authorized, ref)
	return f.err
}

func (f *fakeCredsPort) ComposioService(ctx context.Context, scope Scope, service string) (CredsComposioService, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return CredsComposioService{}, f.err
	}
	if f.composio.Identifier == "" {
		return CredsComposioService{}, ErrNotFound
	}
	return f.composio, nil
}

func (f *fakeCredsPort) GetOAuthConnectionStatus(ctx context.Context, scope Scope, provider string) (bool, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return false, f.err
	}
	return f.connected, nil
}

func (f *fakeCredsPort) GetOAuthAuthorizeURL(ctx context.Context, scope Scope, provider, redirectURI string) (string, error) {
	f.calls++
	f.scope = scope
	f.redirectURI = redirectURI
	if f.err != nil {
		return "", f.err
	}
	return f.authorizeURL, nil
}

func (f *fakeCredsPort) InjectCreds(ctx context.Context, scope Scope, keys []string) (CredsInjectResult, error) {
	f.calls++
	f.scope = scope
	f.keys = append([]string(nil), keys...)
	if f.err != nil {
		return CredsInjectResult{}, f.err
	}
	return f.injectResult, nil
}

func (f *fakeCredsPort) ListCredKeys(ctx context.Context, scope Scope) ([]string, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return nil, f.err
	}
	return append([]string(nil), f.keys...), nil
}

func credsScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		Permissions: []string{
			PermissionCredsRead, PermissionCredsAuthorize, PermissionCredsConnect,
			PermissionCredsInject, PermissionCredsRequest,
		},
	}
}

func TestCredsToolDeviceCredentialAndApproval(t *testing.T) {
	port := &fakeCredsPort{
		ref: CredsDeviceReference{
			CredentialID: 42,
			DeviceID:     "device-1",
			Key:          "openai",
			WorkspaceID:  nil,
			EnvNames:     []string{"OPENAI_API_KEY"},
		},
	}
	tool, err := NewCredsTool(port)
	if err != nil {
		t.Fatalf("NewCredsTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	scope := credsScope()

	checked := executeOK(t, registry, Call{
		Identifier: CredsIdentifier,
		Action:     "checkDeviceCredential",
		Arguments:  mustArgs(t, map[string]any{"key": "openai"}),
		Scope:      scope,
	})
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" || port.scope.TopicID != "topic-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if !strings.Contains(checked.Content, "Environment names: OPENAI_API_KEY.") ||
		!strings.Contains(checked.Content, `"credentialId":42`) {
		t.Fatalf("check content = %q", checked.Content)
	}
	if outputMap(t, checked)["workspaceId"] != nil {
		t.Fatalf("check output = %#v", checked.Output)
	}

	authCall := Call{
		Identifier: CredsIdentifier,
		Action:     "authorizeDeviceCredential",
		Arguments: mustArgs(t, map[string]any{
			"credentialId": 42,
			"deviceId":     "device-1",
			"key":          "openai",
			"workspaceId":  nil,
		}),
		Scope: scope,
	}
	toolErr := executeErr(t, registry, authCall)
	if toolErr.Code != ErrorCodeInterventionRequired || toolErr.Intervention == nil ||
		toolErr.Intervention.Mode != InterventionRequired ||
		toolErr.Intervention.Type != InterventionTypeCredsDeviceAuthorize {
		t.Fatalf("unapproved authorize = %#v", toolErr)
	}
	if len(port.authorized) != 0 {
		t.Fatal("authorize port called without approval")
	}

	// Permission is checked before approval.
	noPerm := authCall
	noPerm.Scope = Scope{UserID: "user-1", TopicID: "topic-1"}
	toolErr = executeErr(t, registry, noPerm)
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	authCall.Approved = true
	authorized := executeOK(t, registry, authCall)
	if len(port.authorized) != 1 || port.authorized[0].CredentialID != 42 ||
		port.authorized[0].DeviceID != "device-1" || port.authorized[0].Key != "openai" ||
		port.authorized[0].WorkspaceID != nil {
		t.Fatalf("authorized ref = %#v", port.authorized)
	}
	if !strings.Contains(authorized.Content, `credentialKey="openai"`) {
		t.Fatalf("authorize content = %q", authorized.Content)
	}
}

func TestCredsToolOAuthAndComposio(t *testing.T) {
	port := &fakeCredsPort{
		composio:     CredsComposioService{Identifier: "gmail", Label: "Gmail"},
		authorizeURL: "https://auth.example/authorize?state=1",
	}
	tool, _ := NewCredsTool(port)
	registry := newToolRegistry(t, tool)
	scope := credsScope()

	composio := executeOK(t, registry, Call{
		Identifier: CredsIdentifier,
		Action:     "connectComposioService",
		Arguments:  mustArgs(t, map[string]any{"service": "gmail"}),
		Scope:      scope,
	})
	if !strings.Contains(composio.Content, "To connect Gmail, please use the LobeHub app UI") {
		t.Fatalf("composio content = %q", composio.Content)
	}
	if outputMap(t, composio)["connected"] != false {
		t.Fatalf("composio output = %#v", composio.Output)
	}

	// Unknown service is classified as not found.
	port.composio = CredsComposioService{}
	toolErr := executeErr(t, registry, Call{
		Identifier: CredsIdentifier,
		Action:     "connectComposioService",
		Arguments:  mustArgs(t, map[string]any{"service": "unknown"}),
		Scope:      scope,
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("unknown composio code = %q", toolErr.Code)
	}

	// OAuth not connected returns authorization URL with redirect URI.
	port.connected = false
	oauth := executeOK(t, registry, Call{
		Identifier: CredsIdentifier,
		Action:     "initiateOAuthConnect",
		Arguments:  mustArgs(t, map[string]any{"provider": "github"}),
		Scope:      scope,
	})
	if !strings.Contains(port.redirectURI, "/oauth/callback/success?provider=github") {
		t.Fatalf("redirect URI = %q", port.redirectURI)
	}
	if !strings.Contains(oauth.Content, "https://auth.example/authorize?state=1") {
		t.Fatalf("oauth content = %q", oauth.Content)
	}
	if outputMap(t, oauth)["providerName"] != "GitHub" {
		t.Fatalf("oauth output = %#v", oauth.Output)
	}

	// Already connected path.
	port.connected = true
	already := executeOK(t, registry, Call{
		Identifier: CredsIdentifier,
		Action:     "initiateOAuthConnect",
		Arguments:  mustArgs(t, map[string]any{"provider": "linear"}),
		Scope:      scope,
	})
	if outputMap(t, already)["alreadyConnected"] != true || !strings.Contains(already.Content, "already connected to Linear") {
		t.Fatalf("already connected = %#v", already)
	}

	// Invalid provider rejected by schema.
	toolErr = executeErr(t, registry, Call{
		Identifier: CredsIdentifier,
		Action:     "initiateOAuthConnect",
		Arguments:  mustArgs(t, map[string]any{"provider": "evil"}),
		Scope:      scope,
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("invalid provider code = %q", toolErr.Code)
	}
}

func TestCredsToolInjectRedactsSecrets(t *testing.T) {
	port := &fakeCredsPort{
		injectResult: CredsInjectResult{
			Credentials: CredsInjectedCredentials{
				Env: map[string]string{
					"DEEPSEEK_API_KEY": "sk-super-secret-ab",
					"EXTRA_TOKEN":      "tok-super-secret-cd",
				},
				Files: []CredsInjectedFile{{Filename: "sa.json", Key: "gcp", Path: "~/.creds/files/sa.json"}},
			},
			EnvVarsByKey: map[string][]string{
				"deepseek": {"DEEPSEEK_API_KEY"},
			},
			NotFound:             []string{"missing"},
			UnsupportedInSandbox: []string{"header"},
		},
	}
	tool, _ := NewCredsTool(port)
	registry := newToolRegistry(t, tool)
	scope := credsScope()

	result := executeOK(t, registry, Call{
		Identifier: CredsIdentifier,
		Action:     "injectCredsToSandbox",
		Arguments:  mustArgs(t, map[string]any{"keys": []any{"deepseek", "missing", "header", "gcp"}}),
		Scope:      scope,
	})
	if port.scope.TopicID != "topic-1" || len(port.keys) != 4 {
		t.Fatalf("port scope/keys = %#v / %#v", port.scope, port.keys)
	}
	if strings.Contains(result.Content, "sk-super-secret-ab") ||
		strings.Contains(result.Content, "tok-super-secret-cd") {
		t.Fatalf("content leaked secret: %q", result.Content)
	}
	raw, err := json.Marshal(result.Output)
	if err != nil {
		t.Fatalf("marshal output: %v", err)
	}
	if strings.Contains(string(raw), "sk-super-secret-ab") ||
		strings.Contains(string(raw), "tok-super-secret-cd") {
		t.Fatalf("output leaked secret: %s", raw)
	}
	if !strings.Contains(result.Content, "Credentials injected successfully: deepseek, header, gcp.") ||
		!strings.Contains(result.Content, "- deepseek → DEEPSEEK_API_KEY") ||
		!strings.Contains(result.Content, "- gcp → file ~/.creds/files/sa.json") ||
		!strings.Contains(result.Content, "- (unattributed) → EXTRA_TOKEN") ||
		!strings.Contains(result.Content, "Not found: missing. Please configure them in Settings > Credentials. Not supported in sandbox: header.") {
		t.Fatalf("inject content = %q", result.Content)
	}
	state := outputMap(t, result)
	if state["success"] != false || len(state["notFound"].([]string)) != 1 ||
		len(state["unsupportedInSandbox"].([]string)) != 1 {
		t.Fatalf("inject state = %#v", state)
	}
	credentials := state["credentials"].(map[string]any)
	env := credentials["env"].(map[string]string)
	if env["DEEPSEEK_API_KEY"] != "******" || env["EXTRA_TOKEN"] != "******" {
		t.Fatalf("credentials not redacted: %#v", credentials)
	}

	// Missing topic context.
	toolErr := executeErr(t, registry, Call{
		Identifier: CredsIdentifier,
		Action:     "injectCredsToSandbox",
		Arguments:  mustArgs(t, map[string]any{"keys": []any{"deepseek"}}),
		Scope:      Scope{UserID: "user-1", Permissions: scope.Permissions},
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing topic code = %q", toolErr.Code)
	}
}

func TestCredsToolRequestCredsInputAndErrors(t *testing.T) {
	port := &fakeCredsPort{}
	tool, _ := NewCredsTool(port)
	registry := newToolRegistry(t, tool)
	scope := credsScope()
	call := Call{
		Identifier: CredsIdentifier,
		Action:     "requestCredsInput",
		Arguments: mustArgs(t, map[string]any{
			"key":        "openai",
			"name":       "OpenAI API Key",
			"type":       "kv-env",
			"fieldNames": []any{"OPENAI_API_KEY"},
		}),
		Scope: scope,
	}

	// Always pauses for the user; never auto-confirms.
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInterventionRequired || toolErr.Intervention == nil ||
		toolErr.Intervention.Mode != InterventionAlways ||
		toolErr.Intervention.Type != InterventionTypeCredsInput {
		t.Fatalf("unapproved request = %#v", toolErr)
	}
	if port.calls != 0 {
		t.Fatal("request port called without approval")
	}

	// Permission checked before intervention.
	noPerm := call
	noPerm.Scope = Scope{UserID: "user-1", TopicID: "topic-1"}
	toolErr = executeErr(t, registry, noPerm)
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	call.Approved = true

	// Form not completed -> failed precondition, no secret requested.
	port.keys = nil
	toolErr = executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeFailedPrecondition ||
		!strings.Contains(toolErr.Message, "Do not ask for the secret in the chat") {
		t.Fatalf("missing creds = %#v", toolErr)
	}

	// Completed form -> key only in state.
	port.keys = []string{"openai"}
	result := executeOK(t, registry, call)
	if outputMap(t, result)["key"] != "openai" ||
		!strings.Contains(result.Content, "not visible to you") {
		t.Fatalf("request result = %#v", result)
	}

	// Invalid key pattern.
	badKey := call
	badKey.Arguments = mustArgs(t, map[string]any{
		"key": "Bad Key", "name": "x", "type": "kv-env", "fieldNames": []any{"X"},
	})
	toolErr = executeErr(t, registry, badKey)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("bad key code = %q", toolErr.Code)
	}

	// Invalid field name.
	badField := call
	badField.Arguments = mustArgs(t, map[string]any{
		"key": "openai", "name": "x", "type": "kv-env", "fieldNames": []any{"1BAD"},
	})
	toolErr = executeErr(t, registry, badField)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("bad field code = %q", toolErr.Code)
	}

	// Duplicate field names.
	dupField := call
	dupField.Arguments = mustArgs(t, map[string]any{
		"key": "openai", "name": "x", "type": "kv-env", "fieldNames": []any{"A", "A"},
	})
	toolErr = executeErr(t, registry, dupField)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("dup field code = %q", toolErr.Code)
	}

	// Additional properties rejected.
	extra := call
	extra.Arguments = mustArgs(t, map[string]any{
		"key": "openai", "name": "x", "type": "kv-env",
		"fieldNames": []any{"A"}, "values": map[string]any{"A": "secret"},
	})
	toolErr = executeErr(t, registry, extra)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("extra property code = %q", toolErr.Code)
	}

	// Raw port error is sanitized and never leaks cause.
	port.err = errors.New("vault decryption failed secret=top-secret")
	toolErr = executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" ||
		strings.Contains(toolErr.Error(), "top-secret") {
		t.Fatalf("raw error = %#v", toolErr)
	}
}
