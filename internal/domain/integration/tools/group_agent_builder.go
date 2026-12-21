package tools

import (
	"context"
	"fmt"
	"strings"
)

// GroupAgentBuilderPort is the domain port consumed by the group-agent-builder
// tool. It owns group membership mutations and supervisor configuration.
type GroupAgentBuilderPort interface {
	GetAgentInfo(ctx context.Context, scope Scope, groupID, agentID string) (map[string]any, error)
	SearchAgent(ctx context.Context, scope Scope, query string, limit int) (map[string]any, error)
	CreateAgent(ctx context.Context, scope Scope, groupID string, input GroupAgentCreateInput) (map[string]any, error)
	CreateGroup(ctx context.Context, scope Scope, input GroupCreateInput) (map[string]any, error)
	BatchCreateAgents(ctx context.Context, scope Scope, groupID string, inputs []GroupAgentCreateInput) (map[string]any, error)
	InviteAgent(ctx context.Context, scope Scope, groupID, agentID string) (map[string]any, error)
	RemoveAgent(ctx context.Context, scope Scope, groupID, agentID string) (map[string]any, error)
	GetAvailableModels(ctx context.Context, scope Scope, providerID string) ([]AvailableProvider, error)
	SearchMarketTools(ctx context.Context, scope Scope, input MarketToolSearchInput) (MarketToolSearchResult, error)
	InstallPlugin(ctx context.Context, scope Scope, identifier, source string) (PluginInstallResult, error)
	UpdateAgentConfig(ctx context.Context, scope Scope, input AgentConfigPatch) (AgentConfigUpdateResult, error)
	UpdateAgentPrompt(ctx context.Context, scope Scope, groupID, agentID, prompt string) (PromptUpdateResult, error)
	UpdateGroup(ctx context.Context, scope Scope, groupID string, config, meta map[string]any) (map[string]any, error)
	UpdateGroupPrompt(ctx context.Context, scope Scope, groupID, prompt string, streaming bool) (PromptUpdateResult, error)
}

// GroupAgentCreateInput is the createAgent payload inside a group.
type GroupAgentCreateInput struct {
	Avatar      string   `json:"avatar,omitempty"`
	Description string   `json:"description,omitempty"`
	SystemRole  string   `json:"systemRole"`
	Title       string   `json:"title"`
	Tools       []string `json:"tools,omitempty"`
}

// GroupSupervisorInput is the optional supervisor configuration for createGroup.
type GroupSupervisorInput struct {
	Avatar          string         `json:"avatar,omitempty"`
	BackgroundColor string         `json:"backgroundColor,omitempty"`
	Description     string         `json:"description,omitempty"`
	Model           string         `json:"model,omitempty"`
	Params          map[string]any `json:"params,omitempty"`
	Provider        string         `json:"provider,omitempty"`
	SystemRole      string         `json:"systemRole,omitempty"`
	Tags            []string       `json:"tags,omitempty"`
	Title           string         `json:"title,omitempty"`
}

// GroupCreateInput is the createGroup payload.
type GroupCreateInput struct {
	Avatar           string
	BackgroundColor  string
	Description      string
	OpeningMessage   string
	OpeningQuestions []string
	Prompt           string
	Supervisor       *GroupSupervisorInput
	Title            string
}

// GroupAgentBuilderTool implements lobe-group-agent-builder.
type GroupAgentBuilderTool struct {
	port GroupAgentBuilderPort
}

// NewGroupAgentBuilderTool constructs the tool over port.
func NewGroupAgentBuilderTool(port GroupAgentBuilderPort) (*GroupAgentBuilderTool, error) {
	if port == nil {
		return nil, fmt.Errorf("group agent builder tool requires a GroupAgentBuilderPort")
	}
	return &GroupAgentBuilderTool{port: port}, nil
}

// Manifest returns the lobe-group-agent-builder manifest.
func (*GroupAgentBuilderTool) Manifest() Manifest {
	targetGroupID := map[string]any{"description": "Target group; omit to use the active group.", "type": "string"}
	agentTarget := InterventionPolicy{Mode: InterventionRequired, Type: "agent_create", Reason: "Creating an agent changes group membership."}
	groupTarget := InterventionPolicy{Mode: InterventionRequired, Type: "group_create", Reason: "Creating a group creates a new multi-agent workspace."}
	installPolicy := InterventionPolicy{Mode: InterventionAlways, Type: "plugin_install", Reason: "Installing a plugin adds a third-party endpoint."}
	return Manifest{
		Identifier:    GroupAgentBuilderIdentifier,
		Name:          "Group Agent Builder",
		Description:   "Build and configure agent groups, including members, supervisor and group prompt.",
		Avatar:        "👥",
		SystemRole:    "Use the group agent builder tool to create groups and manage their agents, supervisor and shared prompt.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("getAgentInfo", "Get details about a group member agent.", []string{PermissionGroupAgentBuilderRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId": map[string]any{"type": "string"},
					"groupId": targetGroupID,
				}, "agentId")),
			batchAction("searchAgent", "Search user agents that can be invited.", []string{PermissionGroupAgentBuilderRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"limit": map[string]any{"default": 10, "maximum": 20, "minimum": 1, "type": "number"},
					"query": map[string]any{"type": "string"},
				})),
			batchAction("createAgent", "Create a new agent and add it to the group.", []string{PermissionGroupAgentBuilderWrite}, agentTarget,
				batchObject(map[string]any{
					"avatar":      map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"groupId":     targetGroupID,
					"systemRole":  map[string]any{"type": "string"},
					"title":       map[string]any{"type": "string"},
					"tools":       batchArray(map[string]any{"type": "string"}, 0, 0),
				}, "title", "systemRole")),
			batchAction("createGroup", "Create a new agent group with a supervisor.", []string{PermissionGroupAgentBuilderWrite}, groupTarget,
				batchObject(map[string]any{
					"avatar":           map[string]any{"type": "string"},
					"description":      map[string]any{"type": "string"},
					"openingMessage":   map[string]any{"type": "string"},
					"openingQuestions": batchArray(map[string]any{"type": "string"}, 0, 0),
					"prompt":           map[string]any{"type": "string"},
					"supervisor": batchObject(map[string]any{
						"avatar":      map[string]any{"type": "string"},
						"description": map[string]any{"type": "string"},
						"model":       map[string]any{"type": "string"},
						"params":      map[string]any{"type": "object"},
						"provider":    map[string]any{"type": "string"},
						"systemRole":  map[string]any{"type": "string"},
						"tags":        batchArray(map[string]any{"type": "string"}, 0, 0),
						"title":       map[string]any{"type": "string"},
					}),
					"title": map[string]any{"type": "string"},
				}, "title")),
			batchAction("batchCreateAgents", "Create multiple agents and add them to the group.", []string{PermissionGroupAgentBuilderWrite}, agentTarget,
				batchObject(map[string]any{
					"agents": batchArray(batchObject(map[string]any{
						"avatar":      map[string]any{"type": "string"},
						"description": map[string]any{"type": "string"},
						"systemRole":  map[string]any{"type": "string"},
						"title":       map[string]any{"type": "string"},
						"tools":       batchArray(map[string]any{"type": "string"}, 0, 0),
					}, "avatar", "title", "description", "systemRole"), 0, 0),
					"groupId": targetGroupID,
				}, "agents")),
			batchAction("inviteAgent", "Invite an existing agent to the group.", []string{PermissionGroupAgentBuilderWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId": map[string]any{"type": "string"},
					"groupId": targetGroupID,
				}, "agentId")),
			batchAction("removeAgent", "Remove an agent from the group.", []string{PermissionGroupAgentBuilderWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId": map[string]any{"type": "string"},
					"groupId": targetGroupID,
				}, "agentId")),
			batchAction("getAvailableModels", "List available models for the supervisor.", []string{PermissionGroupAgentBuilderRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{"providerId": map[string]any{"type": "string"}})),
			batchAction("searchMarketTools", "Search marketplace tools for the supervisor.", []string{PermissionGroupAgentBuilderRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"category": map[string]any{"type": "string"},
					"pageSize": map[string]any{"default": 10, "maximum": 20, "minimum": 1, "type": "number"},
					"query":    map[string]any{"type": "string"},
				})),
			batchAction("installPlugin", "Install a plugin for the supervisor agent.", []string{PermissionGroupAgentBuilderWrite}, installPolicy,
				batchObject(map[string]any{
					"identifier": map[string]any{"type": "string"},
					"source":     batchEnum("market", "official"),
				}, "identifier", "source")),
			batchAction("updateConfig", "Update an agent configuration, defaulting to the supervisor.", []string{PermissionGroupAgentBuilderWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId": map[string]any{"type": "string"},
					"config": batchObject(map[string]any{
						"chatConfig": map[string]any{"type": "object"},
						"model":      map[string]any{"type": "string"},
						"params":     map[string]any{"type": "object"},
						"plugins":    batchArray(map[string]any{"type": "string"}, 0, 0),
						"provider":   map[string]any{"type": "string"},
					}),
					"togglePlugin": batchObject(map[string]any{
						"enabled":  map[string]any{"type": "boolean"},
						"pluginId": map[string]any{"type": "string"},
					}, "pluginId"),
				})),
			batchAction("updateAgentPrompt", "Update a group agent's system prompt.", []string{PermissionGroupAgentBuilderWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId": map[string]any{"type": "string"},
					"groupId": targetGroupID,
					"prompt":  map[string]any{"type": "string"},
				}, "agentId", "prompt")),
			batchAction("updateGroup", "Update group configuration and metadata.", []string{PermissionGroupAgentBuilderWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"config": batchObject(map[string]any{
						"openingMessage":   map[string]any{"type": "string"},
						"openingQuestions": batchArray(map[string]any{"type": "string"}, 0, 0),
					}),
					"groupId": map[string]any{"type": "string"},
					"meta": batchObject(map[string]any{
						"avatar":      map[string]any{"type": "string"},
						"description": map[string]any{"type": "string"},
						"title":       map[string]any{"type": "string"},
					}),
				})),
			batchAction("updateGroupPrompt", "Update the group's shared prompt.", []string{PermissionGroupAgentBuilderWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"groupId": map[string]any{"type": "string"},
					"prompt":  map[string]any{"type": "string"},
				}, "prompt")),
		},
	}
}

// Execute dispatches a group-agent-builder action.
func (t *GroupAgentBuilderTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "group agent builder service is not configured")
	}
	switch inv.Action {
	case "getAgentInfo":
		groupID, err := resolveGroupID(inv)
		if err != nil {
			return ToolOutput{}, err
		}
		agentID, err := batchRequireString(inv.Action, inv.Arguments, "agentId")
		if err != nil {
			return ToolOutput{}, err
		}
		result, err := t.port.GetAgentInfo(ctx, inv.Scope, groupID, agentID)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(result, fmt.Sprintf("Loaded agent %s.", agentID)), nil
	case "searchAgent":
		limit := intArg(inv.Arguments, "limit", 10)
		if limit < 1 || limit > 20 {
			return ToolOutput{}, actionError(inv.Action, "limit", "must be between 1 and 20")
		}
		result, err := t.port.SearchAgent(ctx, inv.Scope, stringArg(inv.Arguments, "query"), limit)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(result, "Searched available agents."), nil
	case "createAgent":
		return t.createAgent(ctx, inv)
	case "createGroup":
		return t.createGroup(ctx, inv)
	case "batchCreateAgents":
		return t.batchCreateAgents(ctx, inv)
	case "inviteAgent":
		return t.membership(ctx, inv, false)
	case "removeAgent":
		return t.membership(ctx, inv, true)
	case "getAvailableModels":
		providers, err := t.port.GetAvailableModels(ctx, inv.Scope, stringArg(inv.Arguments, "providerId"))
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"providers": providers}, fmt.Sprintf("Found %d enabled provider(s).", len(providers))), nil
	case "searchMarketTools":
		pageSize := intArg(inv.Arguments, "pageSize", 10)
		if pageSize < 1 || pageSize > 20 {
			return ToolOutput{}, actionError(inv.Action, "pageSize", "must be between 1 and 20")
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
	case "installPlugin":
		if strings.TrimSpace(inv.Scope.GroupID) == "" && strings.TrimSpace(inv.Scope.AgentID) == "" {
			return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "installing a plugin needs the current group or supervisor agent")
		}
		identifier, err := batchRequireString(inv.Action, inv.Arguments, "identifier")
		if err != nil {
			return ToolOutput{}, err
		}
		result, err := t.port.InstallPlugin(ctx, inv.Scope, identifier, stringArg(inv.Arguments, "source"))
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"install": result}, fmt.Sprintf("Installed plugin %s.", identifier)), nil
	case "updateConfig":
		return t.updateConfig(ctx, inv)
	case "updateAgentPrompt":
		groupID, err := resolveGroupID(inv)
		if err != nil {
			return ToolOutput{}, err
		}
		agentID, err := batchRequireString(inv.Action, inv.Arguments, "agentId")
		if err != nil {
			return ToolOutput{}, err
		}
		prompt, ok := inv.Arguments["prompt"].(string)
		if !ok {
			return ToolOutput{}, actionError(inv.Action, "prompt", "must be a string")
		}
		result, err := t.port.UpdateAgentPrompt(ctx, inv.Scope, groupID, agentID, prompt)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"agentId": result.AgentID, "newPrompt": result.NewPrompt},
			fmt.Sprintf("Updated agent %s prompt.", agentID)), nil
	case "updateGroup":
		groupID, err := resolveGroupID(inv)
		if err != nil {
			return ToolOutput{}, err
		}
		result, err := t.port.UpdateGroup(ctx, inv.Scope, groupID, objectMapArg(inv.Arguments, "config"), objectMapArg(inv.Arguments, "meta"))
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(result, fmt.Sprintf("Updated group %s.", groupID)), nil
	case "updateGroupPrompt":
		groupID, err := resolveGroupID(inv)
		if err != nil {
			return ToolOutput{}, err
		}
		prompt, ok := inv.Arguments["prompt"].(string)
		if !ok {
			return ToolOutput{}, actionError(inv.Action, "prompt", "must be a string")
		}
		result, err := t.port.UpdateGroupPrompt(ctx, inv.Scope, groupID, prompt, boolArg(inv.Arguments, "streaming"))
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"newPrompt": result.NewPrompt},
			fmt.Sprintf("Updated group %s prompt.", groupID)), nil
	default:
		return ToolOutput{}, batchUnknownAction("group-agent-builder", inv.Action)
	}
}

func (t *GroupAgentBuilderTool) createAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	groupID, err := resolveGroupID(inv)
	if err != nil {
		return ToolOutput{}, err
	}
	title, err := batchRequireString(inv.Action, inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, err
	}
	systemRole, err := batchRequireString(inv.Action, inv.Arguments, "systemRole")
	if err != nil {
		return ToolOutput{}, err
	}
	input := GroupAgentCreateInput{
		Avatar:      stringArg(inv.Arguments, "avatar"),
		Description: stringArg(inv.Arguments, "description"),
		SystemRole:  systemRole,
		Title:       title,
		Tools:       stringSliceArg(inv.Arguments, "tools"),
	}
	result, err := t.port.CreateAgent(ctx, inv.Scope, groupID, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Created agent %q in group %s.", title, groupID)), nil
}

func (t *GroupAgentBuilderTool) createGroup(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title, err := batchRequireString(inv.Action, inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, err
	}
	input := GroupCreateInput{
		Avatar:           stringArg(inv.Arguments, "avatar"),
		BackgroundColor:  stringArg(inv.Arguments, "backgroundColor"),
		Description:      stringArg(inv.Arguments, "description"),
		OpeningMessage:   stringArg(inv.Arguments, "openingMessage"),
		OpeningQuestions: stringSliceArg(inv.Arguments, "openingQuestions"),
		Prompt:           stringArg(inv.Arguments, "prompt"),
		Title:            title,
	}
	if rawSupervisor, ok := inv.Arguments["supervisor"].(map[string]any); ok {
		input.Supervisor = &GroupSupervisorInput{
			Avatar:          stringArg(rawSupervisor, "avatar"),
			BackgroundColor: stringArg(rawSupervisor, "backgroundColor"),
			Description:     stringArg(rawSupervisor, "description"),
			Model:           stringArg(rawSupervisor, "model"),
			Params:          objectMapArg(rawSupervisor, "params"),
			Provider:        stringArg(rawSupervisor, "provider"),
			SystemRole:      stringArg(rawSupervisor, "systemRole"),
			Tags:            stringSliceArg(rawSupervisor, "tags"),
			Title:           stringArg(rawSupervisor, "title"),
		}
	}
	result, err := t.port.CreateGroup(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Created group %q.", title)), nil
}

func (t *GroupAgentBuilderTool) batchCreateAgents(ctx context.Context, inv Invocation) (ToolOutput, error) {
	groupID, err := resolveGroupID(inv)
	if err != nil {
		return ToolOutput{}, err
	}
	rawAgents, ok := inv.Arguments["agents"].([]any)
	if !ok || len(rawAgents) == 0 {
		return ToolOutput{}, actionError(inv.Action, "agents", "requires at least one agent")
	}
	inputs := make([]GroupAgentCreateInput, 0, len(rawAgents))
	for index, raw := range rawAgents {
		item, ok := raw.(map[string]any)
		if !ok {
			return ToolOutput{}, actionError(inv.Action, fmt.Sprintf("agents[%d]", index), "must be an object")
		}
		title, err := batchRequireString(inv.Action, item, "title")
		if err != nil {
			return ToolOutput{}, err
		}
		systemRole, err := batchRequireString(inv.Action, item, "systemRole")
		if err != nil {
			return ToolOutput{}, err
		}
		inputs = append(inputs, GroupAgentCreateInput{
			Avatar:      stringArg(item, "avatar"),
			Description: stringArg(item, "description"),
			SystemRole:  systemRole,
			Title:       title,
			Tools:       stringSliceArg(item, "tools"),
		})
	}
	result, err := t.port.BatchCreateAgents(ctx, inv.Scope, groupID, inputs)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Created %d agent(s) in group %s.", len(inputs), groupID)), nil
}

func (t *GroupAgentBuilderTool) membership(ctx context.Context, inv Invocation, remove bool) (ToolOutput, error) {
	groupID, err := resolveGroupID(inv)
	if err != nil {
		return ToolOutput{}, err
	}
	agentID, err := batchRequireString(inv.Action, inv.Arguments, "agentId")
	if err != nil {
		return ToolOutput{}, err
	}
	var result map[string]any
	if remove {
		result, err = t.port.RemoveAgent(ctx, inv.Scope, groupID, agentID)
	} else {
		result, err = t.port.InviteAgent(ctx, inv.Scope, groupID, agentID)
	}
	if err != nil {
		return ToolOutput{}, err
	}
	verb := "Invited"
	if remove {
		verb = "Removed"
	}
	return batchPortOutput(result, fmt.Sprintf("%s agent %s in group %s.", verb, agentID, groupID)), nil
}

func (t *GroupAgentBuilderTool) updateConfig(ctx context.Context, inv Invocation) (ToolOutput, error) {
	agentID := stringArg(inv.Arguments, "agentId")
	if strings.TrimSpace(agentID) == "" && strings.TrimSpace(inv.Scope.GroupID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "updating the supervisor needs the current group")
	}
	patch := normalizeAgentConfigPatch(inv.Arguments, agentID, inv.Scope.GroupID)
	if patch.TogglePlugin != nil && strings.TrimSpace(patch.TogglePlugin.PluginID) == "" {
		return ToolOutput{}, actionError(inv.Action, "togglePlugin.pluginId", "is required")
	}
	result, err := t.port.UpdateAgentConfig(ctx, inv.Scope, patch)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"agentId": result.AgentID, "updatedFields": result.UpdatedFields},
		fmt.Sprintf("Updated agent %s.", result.AgentID)), nil
}

func resolveGroupID(inv Invocation) (string, error) {
	groupID := strings.TrimSpace(stringArg(inv.Arguments, "groupId"))
	if groupID == "" {
		groupID = strings.TrimSpace(inv.Scope.GroupID)
	}
	if groupID == "" {
		return "", NewError(ErrorCodeFailedPrecondition, "this action needs the active group; pass groupId or run inside a group")
	}
	return groupID, nil
}
