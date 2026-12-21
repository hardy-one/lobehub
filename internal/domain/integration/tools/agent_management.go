package tools

import (
	"context"
	"fmt"
)

// AgentManagementPort is the domain port consumed by the agent-management
// tool. AgentRuntime/Workflow dispatch belongs behind this port.
type AgentManagementPort interface {
	CreateAgent(ctx context.Context, scope Scope, input AgentCreateInput) (map[string]any, error)
	UpdateAgent(ctx context.Context, scope Scope, input AgentConfigPatch) (map[string]any, error)
	DeleteAgent(ctx context.Context, scope Scope, agentID string) error
	GetAgentDetail(ctx context.Context, scope Scope, agentID string) (map[string]any, error)
	DuplicateAgent(ctx context.Context, scope Scope, agentID, newTitle string) (map[string]any, error)
	InstallPlugin(ctx context.Context, scope Scope, agentID, identifier, source string) (PluginInstallResult, error)
	SearchMarketTools(ctx context.Context, scope Scope, input MarketToolSearchInput) (MarketToolSearchResult, error)
	UpdatePrompt(ctx context.Context, scope Scope, agentID, prompt string) (PromptUpdateResult, error)
	SearchAgent(ctx context.Context, scope Scope, input AgentSearchInput) (AgentSearchResult, error)
	CallAgent(ctx context.Context, scope Scope, input CallAgentInput) (CallAgentResult, error)
}

// AgentCreateInput is the createAgent payload.
type AgentCreateInput struct {
	Title            string   `json:"title"`
	Description      string   `json:"description,omitempty"`
	SystemRole       string   `json:"systemRole,omitempty"`
	Avatar           string   `json:"avatar,omitempty"`
	Model            string   `json:"model,omitempty"`
	Provider         string   `json:"provider,omitempty"`
	Plugins          []string `json:"plugins,omitempty"`
	OpeningMessage   string   `json:"openingMessage,omitempty"`
	OpeningQuestions []string `json:"openingQuestions,omitempty"`
	Tags             []string `json:"tags,omitempty"`
}

// AgentSearchInput is the searchAgent payload.
type AgentSearchInput struct {
	Category string `json:"category,omitempty"`
	Keyword  string `json:"keyword,omitempty"`
	Limit    int    `json:"limit"`
	Offset   int    `json:"offset"`
	Source   string `json:"source"`
}

// AgentSearchResult is the searchAgent projection.
type AgentSearchResult struct {
	Agents     []map[string]any `json:"agents"`
	HasMore    bool             `json:"hasMore,omitempty"`
	Keyword    string           `json:"keyword,omitempty"`
	Offset     int              `json:"offset"`
	Source     string           `json:"source"`
	TotalCount int              `json:"totalCount"`
}

// CallAgentInput is the callAgent payload.
type CallAgentInput struct {
	AgentID            string `json:"agentId"`
	Instruction        string `json:"instruction"`
	RunInBackground    bool   `json:"runInBackground,omitempty"`
	SkipCallSupervisor bool   `json:"skipCallSupervisor,omitempty"`
}

// CallAgentResult is the callAgent receipt.
type CallAgentResult struct {
	AgentID            string `json:"agentId"`
	Instruction        string `json:"instruction"`
	Mode               string `json:"mode"`
	TaskID             string `json:"taskId,omitempty"`
	SkipCallSupervisor bool   `json:"skipCallSupervisor,omitempty"`
}

// AgentManagementTool implements lobe-agent-management.
type AgentManagementTool struct {
	port AgentManagementPort
}

// NewAgentManagementTool constructs the tool over port.
func NewAgentManagementTool(port AgentManagementPort) (*AgentManagementTool, error) {
	if port == nil {
		return nil, fmt.Errorf("agent management tool requires an AgentManagementPort")
	}
	return &AgentManagementTool{port: port}, nil
}

// Manifest returns the lobe-agent-management manifest.
func (*AgentManagementTool) Manifest() Manifest {
	return Manifest{
		Identifier:    AgentManagementIdentifier,
		Name:          "Agent Management",
		Description:   "Create, manage and call agents, including updating their prompts and installing plugins.",
		Avatar:        "🤖",
		SystemRole:    "Use the agent management tool to create, inspect and orchestrate agents in the current workspace.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("createAgent", "Create a new agent in the workspace.", []string{PermissionAgentManagementWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"title":            map[string]any{"type": "string"},
					"description":      map[string]any{"type": "string"},
					"systemRole":       map[string]any{"type": "string"},
					"avatar":           map[string]any{"type": "string"},
					"model":            map[string]any{"type": "string"},
					"provider":         map[string]any{"type": "string"},
					"plugins":          batchArray(map[string]any{"type": "string"}, 0, 0),
					"openingMessage":   map[string]any{"type": "string"},
					"openingQuestions": batchArray(map[string]any{"type": "string"}, 0, 0),
					"tags":             batchArray(map[string]any{"type": "string"}, 0, 0),
				}, "title")),
			batchAction("updateAgent", "Update an existing agent configuration or metadata.", []string{PermissionAgentManagementWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId": map[string]any{"type": "string"},
					"config": batchObject(map[string]any{
						"model":            map[string]any{"type": "string"},
						"provider":         map[string]any{"type": "string"},
						"systemRole":       map[string]any{"type": "string"},
						"plugins":          batchArray(map[string]any{"type": "string"}, 0, 0),
						"openingMessage":   map[string]any{"type": "string"},
						"openingQuestions": batchArray(map[string]any{"type": "string"}, 0, 0),
					}),
					"meta": batchObject(map[string]any{
						"title":       map[string]any{"type": "string"},
						"description": map[string]any{"type": "string"},
						"avatar":      map[string]any{"type": "string"},
						"tags":        batchArray(map[string]any{"type": "string"}, 0, 0),
					}),
				}, "agentId")),
			batchAction("deleteAgent", "Delete an agent from the workspace.", []string{PermissionAgentManagementWrite},
				InterventionPolicy{Mode: InterventionRequired, Type: "agent_delete", Reason: "Deleting an agent is irreversible."},
				batchObject(map[string]any{"agentId": map[string]any{"type": "string"}}, "agentId")),
			batchAction("getAgentDetail", "Get an agent's configuration and metadata.", []string{PermissionAgentManagementRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{"agentId": map[string]any{"type": "string"}}, "agentId")),
			batchAction("duplicateAgent", "Duplicate an existing agent.", []string{PermissionAgentManagementWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId":  map[string]any{"type": "string"},
					"newTitle": map[string]any{"type": "string"},
				}, "agentId")),
			batchAction("installPlugin", "Install a plugin for an agent.", []string{PermissionAgentManagementWrite},
				InterventionPolicy{Mode: InterventionAlways, Type: "plugin_install", Reason: "Installing a plugin adds a third-party endpoint."},
				batchObject(map[string]any{
					"agentId":    map[string]any{"type": "string"},
					"identifier": map[string]any{"type": "string"},
					"source":     batchEnum("official", "market"),
				}, "agentId", "identifier", "source")),
			batchAction("searchMarketTools", "Search marketplace tools.", []string{PermissionAgentManagementRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"category": map[string]any{"type": "string"},
					"pageSize": map[string]any{"default": 10, "maximum": 20, "minimum": 1, "type": "number"},
					"query":    map[string]any{"type": "string"},
				})),
			batchAction("updatePrompt", "Update an agent's system prompt.", []string{PermissionAgentManagementWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId": map[string]any{"type": "string"},
					"prompt":  map[string]any{"type": "string"},
				}, "agentId", "prompt")),
			batchAction("searchAgent", "Search workspace and marketplace agents.", []string{PermissionAgentManagementRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"keyword":  map[string]any{"type": "string"},
					"source":   map[string]any{"default": "all", "enum": []string{"user", "market", "all"}, "type": "string"},
					"category": map[string]any{"type": "string"},
					"limit":    map[string]any{"default": 10, "maximum": 20, "minimum": 1, "type": "number"},
					"offset":   map[string]any{"default": 0, "minimum": 0, "type": "number"},
				})),
			batchAction("callAgent", "Call another agent to respond or execute a task.", []string{PermissionAgentManagementCall}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId":            map[string]any{"type": "string"},
					"instruction":        map[string]any{"type": "string"},
					"runInBackground":    map[string]any{"type": "boolean"},
					"skipCallSupervisor": map[string]any{"default": false, "type": "boolean"},
				}, "agentId", "instruction")),
		},
	}
}

// Execute dispatches an agent-management action.
func (t *AgentManagementTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "agent management service is not configured")
	}
	switch inv.Action {
	case "createAgent":
		return t.createAgent(ctx, inv)
	case "updateAgent":
		return t.updateAgent(ctx, inv)
	case "deleteAgent":
		return t.deleteAgent(ctx, inv)
	case "getAgentDetail":
		return t.getAgentDetail(ctx, inv)
	case "duplicateAgent":
		return t.duplicateAgent(ctx, inv)
	case "installPlugin":
		return t.installPlugin(ctx, inv)
	case "searchMarketTools":
		return t.searchMarketTools(ctx, inv)
	case "updatePrompt":
		return t.updatePrompt(ctx, inv)
	case "searchAgent":
		return t.searchAgent(ctx, inv)
	case "callAgent":
		return t.callAgent(ctx, inv)
	default:
		return ToolOutput{}, batchUnknownAction("agent-management", inv.Action)
	}
}

func (t *AgentManagementTool) createAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title, err := batchRequireString("createAgent", inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, err
	}
	args := inv.Arguments
	input := AgentCreateInput{
		Title:            title,
		Description:      stringArg(args, "description"),
		SystemRole:       stringArg(args, "systemRole"),
		Avatar:           stringArg(args, "avatar"),
		Model:            stringArg(args, "model"),
		Provider:         stringArg(args, "provider"),
		Plugins:          stringSliceArg(args, "plugins"),
		OpeningMessage:   stringArg(args, "openingMessage"),
		OpeningQuestions: stringSliceArg(args, "openingQuestions"),
		Tags:             stringSliceArg(args, "tags"),
	}
	result, err := t.port.CreateAgent(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Created agent %q.", title)), nil
}

func (t *AgentManagementTool) updateAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	agentID, err := batchRequireString("updateAgent", inv.Arguments, "agentId")
	if err != nil {
		return ToolOutput{}, err
	}
	patch := normalizeAgentConfigPatch(inv.Arguments, agentID, "")
	result, err := t.port.UpdateAgent(ctx, inv.Scope, patch)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Updated agent %s.", agentID)), nil
}

func (t *AgentManagementTool) deleteAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	agentID, err := batchRequireString("deleteAgent", inv.Arguments, "agentId")
	if err != nil {
		return ToolOutput{}, err
	}
	if err := t.port.DeleteAgent(ctx, inv.Scope, agentID); err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"agentId": agentID}, fmt.Sprintf("Deleted agent %s.", agentID)), nil
}

func (t *AgentManagementTool) getAgentDetail(ctx context.Context, inv Invocation) (ToolOutput, error) {
	agentID, err := batchRequireString("getAgentDetail", inv.Arguments, "agentId")
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.GetAgentDetail(ctx, inv.Scope, agentID)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Loaded agent %s.", agentID)), nil
}

func (t *AgentManagementTool) duplicateAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	agentID, err := batchRequireString("duplicateAgent", inv.Arguments, "agentId")
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.DuplicateAgent(ctx, inv.Scope, agentID, stringArg(inv.Arguments, "newTitle"))
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Duplicated agent %s.", agentID)), nil
}

func (t *AgentManagementTool) installPlugin(ctx context.Context, inv Invocation) (ToolOutput, error) {
	agentID, err := batchRequireString("installPlugin", inv.Arguments, "agentId")
	if err != nil {
		return ToolOutput{}, err
	}
	identifier, err := batchRequireString("installPlugin", inv.Arguments, "identifier")
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.InstallPlugin(ctx, inv.Scope, agentID, identifier, stringArg(inv.Arguments, "source"))
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"install": result}, fmt.Sprintf("Installed plugin %s for agent %s.", identifier, agentID)), nil
}

func (t *AgentManagementTool) searchMarketTools(ctx context.Context, inv Invocation) (ToolOutput, error) {
	pageSize := intArg(inv.Arguments, "pageSize", 10)
	if pageSize < 1 || pageSize > 20 {
		return ToolOutput{}, actionError("searchMarketTools", "pageSize", "must be between 1 and 20")
	}
	result, err := t.port.SearchMarketTools(ctx, inv.Scope, MarketToolSearchInput{
		Category: stringArg(inv.Arguments, "category"),
		PageSize: pageSize,
		Query:    stringArg(inv.Arguments, "query"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"tools": result.Tools, "totalCount": result.TotalCount},
		fmt.Sprintf("Found %d market tool(s).", result.TotalCount)), nil
}

func (t *AgentManagementTool) updatePrompt(ctx context.Context, inv Invocation) (ToolOutput, error) {
	agentID, err := batchRequireString("updatePrompt", inv.Arguments, "agentId")
	if err != nil {
		return ToolOutput{}, err
	}
	prompt, ok := inv.Arguments["prompt"].(string)
	if !ok {
		return ToolOutput{}, actionError("updatePrompt", "prompt", "must be a string")
	}
	result, err := t.port.UpdatePrompt(ctx, inv.Scope, agentID, prompt)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"agentId": result.AgentID, "newPrompt": result.NewPrompt},
		fmt.Sprintf("Updated system prompt for agent %s.", agentID)), nil
}

func (t *AgentManagementTool) searchAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	source := stringArg(inv.Arguments, "source")
	if source == "" {
		source = "all"
	}
	if source != "user" && source != "market" && source != "all" {
		return ToolOutput{}, actionError("searchAgent", "source", `must be "user", "market" or "all"`)
	}
	limit := intArg(inv.Arguments, "limit", 10)
	if limit < 1 || limit > 20 {
		return ToolOutput{}, actionError("searchAgent", "limit", "must be between 1 and 20")
	}
	offset := intArg(inv.Arguments, "offset", 0)
	if offset < 0 {
		return ToolOutput{}, actionError("searchAgent", "offset", "must be non-negative")
	}
	result, err := t.port.SearchAgent(ctx, inv.Scope, AgentSearchInput{
		Category: stringArg(inv.Arguments, "category"),
		Keyword:  stringArg(inv.Arguments, "keyword"),
		Limit:    limit,
		Offset:   offset,
		Source:   source,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{
		"agents":     result.Agents,
		"hasMore":    result.HasMore,
		"keyword":    result.Keyword,
		"offset":     result.Offset,
		"source":     result.Source,
		"totalCount": result.TotalCount,
	}, fmt.Sprintf("Found %d agent(s).", result.TotalCount)), nil
}

func (t *AgentManagementTool) callAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := requireAgentScope(inv.Scope, "call another agent"); err != nil {
		return ToolOutput{}, err
	}
	agentID, err := batchRequireString("callAgent", inv.Arguments, "agentId")
	if err != nil {
		return ToolOutput{}, err
	}
	instruction, err := batchRequireString("callAgent", inv.Arguments, "instruction")
	if err != nil {
		return ToolOutput{}, err
	}
	input := CallAgentInput{
		AgentID:            agentID,
		Instruction:        instruction,
		RunInBackground:    boolArg(inv.Arguments, "runInBackground"),
		SkipCallSupervisor: boolArg(inv.Arguments, "skipCallSupervisor"),
	}
	result, err := t.port.CallAgent(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	mode := result.Mode
	if mode == "" {
		mode = "task"
	}
	state := map[string]any{
		"agentId":     result.AgentID,
		"instruction": result.Instruction,
		"mode":        mode,
	}
	if result.TaskID != "" {
		state["taskId"] = result.TaskID
	}
	if result.SkipCallSupervisor {
		state["skipCallSupervisor"] = true
	}
	return batchPortOutput(state, fmt.Sprintf("Called agent %s (%s).", agentID, mode)), nil
}
