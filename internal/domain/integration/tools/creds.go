package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

// CredsDeviceReference is the approval reference returned by checkDeviceCredential.
type CredsDeviceReference struct {
	CredentialID int64    `json:"credentialId"`
	DeviceID     string   `json:"deviceId"`
	Key          string   `json:"key"`
	WorkspaceID  *string  `json:"workspaceId"`
	EnvNames     []string `json:"-"`
}

// CredsComposioService is the resolved Composio service metadata.
type CredsComposioService struct {
	Identifier string
	Label      string
}

// CredsInjectedFile is one file credential injected into the sandbox.
type CredsInjectedFile struct {
	Filename string `json:"filename"`
	Key      string `json:"key"`
	Path     string `json:"path"`
}

// CredsInjectedCredentials is the raw injection result from the port. Env
// values are redacted before leaving the tool boundary.
type CredsInjectedCredentials struct {
	Env   map[string]string
	Files []CredsInjectedFile
}

// CredsInjectResult is the injectCredsToSandbox port result.
type CredsInjectResult struct {
	Credentials          CredsInjectedCredentials
	EnvVarsByKey         map[string][]string
	NotFound             []string
	UnsupportedInSandbox []string
	Success              bool
}

// CredsPort is the domain port consumed by lobe-creds. Implementations own
// credential storage, managed-device authorization, OAuth flow initiation and
// sandbox injection; values never cross into tool arguments or output.
type CredsPort interface {
	CheckDeviceCredential(ctx context.Context, scope Scope, key string) (CredsDeviceReference, error)
	AuthorizeDeviceCredential(ctx context.Context, scope Scope, ref CredsDeviceReference) error
	ComposioService(ctx context.Context, scope Scope, service string) (CredsComposioService, error)
	GetOAuthConnectionStatus(ctx context.Context, scope Scope, provider string) (bool, error)
	GetOAuthAuthorizeURL(ctx context.Context, scope Scope, provider, redirectURI string) (string, error)
	InjectCreds(ctx context.Context, scope Scope, keys []string) (CredsInjectResult, error)
	ListCredKeys(ctx context.Context, scope Scope) ([]string, error)
}

var (
	credsOAuthProviders = map[string]string{
		"github":    "GitHub",
		"linear":    "Linear",
		"microsoft": "Outlook Calendar",
		"notion":    "Notion",
		"twitter":   "X",
	}
	credsOAuthProviderIDs = []string{"github", "linear", "microsoft", "notion", "twitter"}
	credsKeyPattern       = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	credsFieldNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
)

// CredsTool implements the in-process Tier 1 lobe-creds tool.
type CredsTool struct {
	port CredsPort
}

// NewCredsTool builds the tool over port.
func NewCredsTool(port CredsPort) (*CredsTool, error) {
	if port == nil {
		return nil, fmt.Errorf("creds tool requires a CredsPort")
	}
	return &CredsTool{port: port}, nil
}

// Manifest returns the creds manifest aligned with packages/builtin-tool-creds.
func (*CredsTool) Manifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	return Manifest{
		Identifier:    CredsIdentifier,
		Name:          "Credentials",
		Description:   "Activate first to connect a third-party account, manage API keys or tokens, or run code that needs secrets. Collect secrets securely through this tool. Never ask users to paste them into chat.",
		Avatar:        "🔐",
		SystemRole:    "Use the creds tool to manage credentials securely. Never ask users to paste secrets into chat; use requestCredsInput so values go straight to the credential store.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "checkDeviceCredential",
				Description:  "Check whether a saved environment credential can be used on the selected managed cloud computer. Reads only metadata and returns a reference for approval.",
				Permissions:  []string{PermissionCredsRead},
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"key": map[string]any{"type": "string"},
					},
					"required": []string{"key"},
				},
			},
			{
				Name:        "authorizeDeviceCredential",
				Description: "Allow commands in this run to use one credential on the selected managed cloud computer. Pass the exact reference from checkDeviceCredential. Approval does not run a command.",
				Permissions: []string{PermissionCredsAuthorize},
				Intervention: InterventionPolicy{
					Mode:   InterventionRequired,
					Type:   InterventionTypeCredsDeviceAuthorize,
					Reason: "Allowing commands in this run to use a saved credential requires user approval.",
				},
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"credentialId": map[string]any{"type": "integer"},
						"deviceId":     map[string]any{"type": "string"},
						"key":          map[string]any{"type": "string"},
						"workspaceId":  map[string]any{"type": []string{"string", "null"}},
					},
					"required": []string{"credentialId", "deviceId", "key", "workspaceId"},
				},
			},
			{
				Name:         "connectComposioService",
				Description:  "Connect a Composio integration service via OAuth. Check the available Composio services in the credentials context before calling this.",
				Permissions:  []string{PermissionCredsConnect},
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"service": map[string]any{
							"type":        "string",
							"description": "The Composio service identifier to connect (e.g., \"gmail\", \"google-calendar\").",
						},
					},
					"required": []string{"service"},
				},
			},
			{
				Name:         "initiateOAuthConnect",
				Description:  "Initiate OAuth connection flow for a LobeHub Skill provider (e.g., GitHub, Linear, Microsoft Outlook, Notion, Twitter/X). Returns an authorization URL that the user must click to authorize.",
				Permissions:  []string{PermissionCredsConnect},
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"provider": map[string]any{
							"type":        "string",
							"enum":        credsOAuthProviderIDs,
							"description": "The OAuth provider ID.",
						},
					},
					"required": []string{"provider"},
				},
			},
			{
				Name:         "injectCredsToSandbox",
				Description:  "Inject credentials into the cloud sandbox environment as environment variables. Only useful when the sandbox is reachable this run.",
				Permissions:  []string{PermissionCredsInject},
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"keys": map[string]any{
							"type":        "array",
							"description": "Array of credential keys to inject into the sandbox",
							"items":       map[string]any{"type": "string"},
						},
					},
					"required": []string{"keys"},
				},
			},
			{
				Name:        "requestCredsInput",
				Description: "Ask the user to enter a credential in a secure form, then store it encrypted. You only name the credential and its fields; the user types the values into the form, which saves them directly. The values never appear in this conversation, so never ask the user to paste a secret into the chat.",
				Permissions: []string{PermissionCredsRequest},
				Intervention: InterventionPolicy{
					Mode:   InterventionAlways,
					Type:   InterventionTypeCredsInput,
					Reason: "Only the user can type a secret into the secure form.",
				},
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"description": map[string]any{"type": "string"},
						"fieldNames": map[string]any{
							"type":        "array",
							"description": "Names of the values the user should fill in.",
							"items": map[string]any{
								"type":    "string",
								"pattern": "^[A-Za-z_][A-Za-z0-9_-]*$",
							},
							"minItems":    1,
							"maxItems":    10,
							"uniqueItems": true,
						},
						"key": map[string]any{
							"type":        "string",
							"pattern":     "^[a-z][a-z0-9-]*$",
							"description": "Unique identifier key for the credential (e.g., \"openai\", \"github-token\").",
						},
						"name": map[string]any{"type": "string"},
						"type": map[string]any{
							"type": "string",
							"enum": []string{"kv-env", "kv-header"},
						},
					},
					"required": []string{"key", "name", "type", "fieldNames"},
				},
			},
		},
	}
}

// Execute dispatches one creds action.
func (t *CredsTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "creds service is not configured")
	}
	switch inv.Action {
	case "checkDeviceCredential":
		return t.checkDeviceCredential(ctx, inv)
	case "authorizeDeviceCredential":
		return t.authorizeDeviceCredential(ctx, inv)
	case "connectComposioService":
		return t.connectComposioService(ctx, inv)
	case "initiateOAuthConnect":
		return t.initiateOAuthConnect(ctx, inv)
	case "injectCredsToSandbox":
		return t.injectCredsToSandbox(ctx, inv)
	case "requestCredsInput":
		return t.requestCredsInput(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown creds action %q", inv.Action))
	}
}

func (t *CredsTool) checkDeviceCredential(ctx context.Context, inv Invocation) (ToolOutput, error) {
	key := strings.TrimSpace(stringArg(inv.Arguments, "key"))
	if key == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "key is required")
	}
	ref, err := t.port.CheckDeviceCredential(ctx, inv.Scope, key)
	if err != nil {
		return ToolOutput{}, err
	}
	refMap := credsRefMap(ref)
	refJSON, err := json.Marshal(refMap)
	if err != nil {
		return ToolOutput{}, NewError(ErrorCodeInternal, "tool execution failed")
	}
	fields := ""
	if len(ref.EnvNames) > 0 {
		fields = " Environment names: " + strings.Join(ref.EnvNames, ", ") + "."
	}
	content := "Found an eligible credential in this space. The device was not contacted and the credential was not injected or tested." +
		fields + " Approval reference: " + string(refJSON)
	return ToolOutput{Content: content, Output: refMap}, nil
}

func (t *CredsTool) authorizeDeviceCredential(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	credentialID, ok := asInt(args["credentialId"])
	if !ok {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "credentialId must be an integer")
	}
	deviceID := strings.TrimSpace(stringArg(args, "deviceId"))
	key := strings.TrimSpace(stringArg(args, "key"))
	if deviceID == "" || key == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "deviceId and key are required")
	}
	rawWorkspace, exists := args["workspaceId"]
	if !exists {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "workspaceId is required")
	}
	var workspaceID *string
	if rawWorkspace != nil {
		value, ok := rawWorkspace.(string)
		if !ok {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "workspaceId must be a string or null")
		}
		workspaceID = &value
	}
	ref := CredsDeviceReference{
		CredentialID: int64(credentialID),
		DeviceID:     deviceID,
		Key:          key,
		WorkspaceID:  workspaceID,
	}
	if err := t.port.AuthorizeDeviceCredential(ctx, inv.Scope, ref); err != nil {
		return ToolOutput{}, err
	}
	quotedKey, _ := json.Marshal(key)
	content := fmt.Sprintf("Approved for this run on %s. Use runCommand with credentialKey=%s only for commands that need it.", deviceID, string(quotedKey))
	return ToolOutput{
		Content: content,
		Output:  credsRefMap(ref),
	}, nil
}

func (t *CredsTool) connectComposioService(ctx context.Context, inv Invocation) (ToolOutput, error) {
	service := strings.TrimSpace(stringArg(inv.Arguments, "service"))
	if service == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "service is required")
	}
	resolved, err := t.port.ComposioService(ctx, inv.Scope, service)
	if err != nil {
		return ToolOutput{}, err
	}
	label := resolved.Label
	if label == "" {
		label = resolved.Identifier
	}
	content := fmt.Sprintf(
		"To connect %s, please use the LobeHub app UI to initiate the Composio OAuth flow. Server-side execution cannot open OAuth popups. Go to Settings or the onboarding page to connect %s.",
		label, label,
	)
	state := map[string]any{
		"connected":          false,
		"identifier":         service,
		"requiresUserAction": true,
		"serviceName":        label,
	}
	return ToolOutput{Content: content, Output: state}, nil
}

func (t *CredsTool) initiateOAuthConnect(ctx context.Context, inv Invocation) (ToolOutput, error) {
	provider := stringArg(inv.Arguments, "provider")
	label, ok := credsOAuthProviders[provider]
	if !ok {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "provider is not an allowed value")
	}
	connected, err := t.port.GetOAuthConnectionStatus(ctx, inv.Scope, provider)
	if err != nil {
		return ToolOutput{}, err
	}
	if connected {
		content := fmt.Sprintf("You are already connected to %s. The credential is available for use.", label)
		state := map[string]any{
			"alreadyConnected": true,
			"providerName":     label,
		}
		return ToolOutput{Content: content, Output: state}, nil
	}
	appURL := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_URL")), "/")
	if appURL == "" {
		appURL = "https://app.lobehub.com"
	}
	redirectURI := appURL + "/oauth/callback/success?provider=" + provider
	authorizeURL, err := t.port.GetOAuthAuthorizeURL(ctx, inv.Scope, provider, redirectURI)
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf(
		"To connect to %s, please click the following authorization link:\n\n%s\n\nAfter authorization, the credential will be automatically saved and available for use.",
		label, authorizeURL,
	)
	state := map[string]any{
		"authorizeUrl":       authorizeURL,
		"connected":          false,
		"providerName":       label,
		"requiresUserAction": true,
	}
	return ToolOutput{Content: content, Output: state}, nil
}

func (t *CredsTool) injectCredsToSandbox(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if strings.TrimSpace(inv.Scope.TopicID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "injectCredsToSandbox requires a topic context")
	}
	if strings.TrimSpace(inv.Scope.UserID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "injectCredsToSandbox requires an authenticated user")
	}
	keys := stringSliceArg(inv.Arguments, "keys")
	result, err := t.port.InjectCreds(ctx, inv.Scope, keys)
	if err != nil {
		return ToolOutput{}, err
	}
	content, state := buildCredsInjectResult(keys, result)
	return ToolOutput{Content: content, Output: state}, nil
}

func (t *CredsTool) requestCredsInput(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	key := stringArg(args, "key")
	if !credsKeyPattern.MatchString(key) {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "key is not valid")
	}
	fieldNames := stringSliceArg(args, "fieldNames")
	if len(fieldNames) < 1 || len(fieldNames) > 10 {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "fieldNames must contain 1 to 10 entries")
	}
	seen := map[string]struct{}{}
	for _, field := range fieldNames {
		if !credsFieldNamePattern.MatchString(field) {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "fieldNames contains an invalid name")
		}
		if _, duplicate := seen[field]; duplicate {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "fieldNames must be unique")
		}
		seen[field] = struct{}{}
	}
	name := stringArg(args, "name")
	keys, err := t.port.ListCredKeys(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	found := false
	for _, existing := range keys {
		if existing == key {
			found = true
			break
		}
	}
	if !found {
		return ToolOutput{}, NewError(
			ErrorCodeFailedPrecondition,
			fmt.Sprintf(
				"No credential with key %q was found, so the user did not complete the secure form. Do not ask for the secret in the chat. Call requestCredsInput again only if the user asks to.",
				key,
			),
		)
	}
	display := name
	if display == "" {
		display = key
	}
	content := fmt.Sprintf(
		"Credential %q is saved under key %q. The user entered its values in a secure form; they are encrypted and not visible to you. Refer to the credential by its key.",
		display, key,
	)
	return ToolOutput{
		Content: content,
		Output:  map[string]any{"key": key},
	}, nil
}

func credsRefMap(ref CredsDeviceReference) map[string]any {
	var workspace any
	if ref.WorkspaceID != nil {
		workspace = *ref.WorkspaceID
	}
	return map[string]any{
		"credentialId": ref.CredentialID,
		"deviceId":     ref.DeviceID,
		"key":          ref.Key,
		"workspaceId":  workspace,
	}
}

func buildCredsInjectResult(keys []string, result CredsInjectResult) (string, map[string]any) {
	notFound := result.NotFound
	if notFound == nil {
		notFound = []string{}
	}
	unsupported := result.UnsupportedInSandbox
	if unsupported == nil {
		unsupported = []string{}
	}
	notFoundSet := make(map[string]struct{}, len(notFound))
	for _, key := range notFound {
		notFoundSet[key] = struct{}{}
	}
	unsupportedSet := make(map[string]struct{}, len(unsupported))
	for _, key := range unsupported {
		unsupportedSet[key] = struct{}{}
	}
	injected := make([]string, 0, len(keys))
	for _, key := range keys {
		if _, missing := notFoundSet[key]; !missing {
			injected = append(injected, key)
		}
	}

	envNames := make([]string, 0, len(result.Credentials.Env))
	for name := range result.Credentials.Env {
		envNames = append(envNames, name)
	}
	sort.Strings(envNames)

	attributable := make([]string, 0, len(injected))
	for _, key := range injected {
		if _, unsupported := unsupportedSet[key]; !unsupported {
			attributable = append(attributable, key)
		}
	}
	byKey := map[string][]string{}
	if result.EnvVarsByKey != nil {
		for _, key := range attributable {
			names, ok := result.EnvVarsByKey[key]
			if !ok || len(names) == 0 {
				continue
			}
			byKey[key] = uniqueStrings(names)
		}
	} else if len(attributable) == 1 && len(envNames) > 0 {
		byKey[attributable[0]] = append([]string(nil), envNames...)
	}
	attributed := map[string]struct{}{}
	for _, names := range byKey {
		for _, name := range names {
			attributed[name] = struct{}{}
		}
	}
	unattributed := make([]string, 0)
	for _, name := range envNames {
		if _, ok := attributed[name]; !ok {
			unattributed = append(unattributed, name)
		}
	}

	lines := make([]string, 0)
	if len(injected) > 0 {
		lines = append(lines, fmt.Sprintf("Credentials injected successfully: %s.", strings.Join(injected, ", ")))
	}
	filesByKey := map[string][]string{}
	for _, file := range result.Credentials.Files {
		filesByKey[file.Key] = append(filesByKey[file.Key], file.Path)
	}
	mappingLines := make([]string, 0)
	for _, key := range injected {
		parts := make([]string, 0)
		if names := byKey[key]; len(names) > 0 {
			parts = append(parts, strings.Join(names, ", "))
		}
		if files := filesByKey[key]; len(files) > 0 {
			parts = append(parts, "file "+strings.Join(files, ", "))
		}
		if len(parts) > 0 {
			mappingLines = append(mappingLines, fmt.Sprintf("- %s → %s", key, strings.Join(parts, "; ")))
		}
	}
	if len(unattributed) > 0 {
		mappingLines = append(mappingLines, fmt.Sprintf("- (unattributed) → %s", strings.Join(unattributed, ", ")))
	}
	if len(mappingLines) > 0 {
		lines = append(lines, "Injected per key (variable names only, values are never shown):")
		lines = append(lines, mappingLines...)
	}
	tail := ""
	if len(notFound) > 0 {
		tail += fmt.Sprintf(" Not found: %s. Please configure them in Settings > Credentials.", strings.Join(notFound, ", "))
	}
	if len(unsupported) > 0 {
		tail += fmt.Sprintf(" Not supported in sandbox: %s.", strings.Join(unsupported, ", "))
	}
	content := strings.Join(lines, "\n")
	if trimmedTail := strings.TrimSpace(tail); trimmedTail != "" {
		if content != "" {
			content += "\n"
		}
		content += trimmedTail
	}

	redactedEnv := map[string]string{}
	for name := range result.Credentials.Env {
		redactedEnv[name] = "******"
	}
	credentials := map[string]any{}
	if len(redactedEnv) > 0 {
		credentials["env"] = redactedEnv
	}
	if len(result.Credentials.Files) > 0 {
		credentials["files"] = result.Credentials.Files
	}
	envVarsByKeyOut := map[string][]string{}
	for key, names := range byKey {
		envVarsByKeyOut[key] = names
	}
	state := map[string]any{
		"credentials":          credentials,
		"envVarsByKey":         envVarsByKeyOut,
		"injected":             injected,
		"notFound":             notFound,
		"success":              len(notFound) == 0,
		"unattributedEnvVars":  unattributed,
		"unsupportedInSandbox": unsupported,
	}
	return content, state
}

func uniqueStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
