package tools

import (
	"context"
	"fmt"
	"strings"
)

// AgentBuilderPort is the domain port consumed by the agent-builder tool.
type AgentBuilderPort interface {
	GetAvailableModels(ctx context.Context, scope Scope, providerID string) ([]AvailableProvider, error)
	SearchMarketTools(ctx context.Context, scope Scope, input MarketToolSearchInput) (MarketToolSearchResult, error)
	InstallPlugin(ctx context.Context, scope Scope, agentID, identifier, source string) (PluginInstallResult, error)
	UpdateAgentConfig(ctx context.Context, scope Scope, input AgentConfigPatch) (AgentConfigUpdateResult, error)
	UpdatePrompt(ctx context.Context, scope Scope, agentID, prompt string, streaming bool) (PromptUpdateResult, error)
}

// AgentBuilderTool implements lobe-agent-builder.
type AgentBuilderTool struct {
	port AgentBuilderPort
}

// NewAgentBuilderTool constructs the tool over port.
func NewAgentBuilderTool(port AgentBuilderPort) (*AgentBuilderTool, error) {
	if port == nil {
		return nil, fmt.Errorf("agent builder tool requires an AgentBuilderPort")
	}
	return &AgentBuilderTool{port: port}, nil
}

// Manifest returns the lobe-agent-builder manifest.
func (*AgentBuilderTool) Manifest() Manifest {
	installPolicy := InterventionPolicy{
		Mode:   InterventionAlways,
		Type:   "plugin_install",
		Reason: "Installing a plugin adds a third-party endpoint the agent can call later.",
	}
	return Manifest{
		Identifier:    AgentBuilderIdentifier,
		Name:          "Agent Builder",
		Description:   "Configure the current agent, install plugins and inspect available models and market tools.",
		Avatar:        "🛠️",
		SystemRole:    "Use the agent builder tool to configure the current agent and its tools.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("getAvailableModels", "List available AI models and providers.", []string{PermissionAgentBuilderRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"providerId": map[string]any{"description": "Optional provider id filter.", "type": "string"},
				})),
			batchAction("searchMarketTools", "Search marketplace tools.", []string{PermissionAgentBuilderRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"category": map[string]any{"type": "string"},
					"pageSize": map[string]any{"default": 10, "maximum": 20, "minimum": 1, "type": "number"},
					"query":    map[string]any{"type": "string"},
				})),
			batchAction("installPlugin", "Install a plugin for the current agent.", []string{PermissionAgentBuilderWrite}, installPolicy,
				batchObject(map[string]any{
					"identifier": map[string]any{"type": "string"},
					"source":     batchEnum("market", "official"),
				}, "identifier", "source")),
			batchAction("updateConfig", "Update the current agent configuration and metadata.", []string{PermissionAgentBuilderWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"config": batchObject(map[string]any{
						"chatConfig":       batchStringMap("Chat configuration settings."),
						"model":            map[string]any{"type": "string"},
						"openingMessage":   map[string]any{"type": "string"},
						"openingQuestions": batchArray(map[string]any{"type": "string"}, 0, 0),
						"params":           batchStringMap("Model parameters."),
						"plugins":          batchArray(map[string]any{"type": "string"}, 0, 0),
						"provider":         map[string]any{"type": "string"},
					}),
					"meta": batchObject(map[string]any{
						"avatar":      map[string]any{"type": "string"},
						"description": map[string]any{"type": "string"},
						"name":        map[string]any{"type": "string"},
						"tags":        batchArray(map[string]any{"type": "string"}, 0, 0),
						"title":       map[string]any{"type": "string"},
					}),
					"togglePlugin": batchObject(map[string]any{
						"enabled":  map[string]any{"type": "boolean"},
						"pluginId": map[string]any{"type": "string"},
					}, "pluginId"),
				})),
			batchAction("updatePrompt", "Update the current agent system prompt.", []string{PermissionAgentBuilderWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"prompt":    map[string]any{"type": "string"},
					"streaming": map[string]any{"default": true, "type": "boolean"},
				}, "prompt")),
		},
	}
}

// Execute dispatches an agent-builder action.
func (t *AgentBuilderTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "agent builder service is not configured")
	}
	switch inv.Action {
	case "getAvailableModels":
		providers, err := t.port.GetAvailableModels(ctx, inv.Scope, stringArg(inv.Arguments, "providerId"))
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"providers": providers}, fmt.Sprintf("Found %d enabled provider(s).", len(providers))), nil
	case "searchMarketTools":
		return t.searchMarketTools(ctx, inv)
	case "installPlugin":
		if err := requireAgentScope(inv.Scope, "install a plugin"); err != nil {
			return ToolOutput{}, err
		}
		identifier, err := batchRequireString("installPlugin", inv.Arguments, "identifier")
		if err != nil {
			return ToolOutput{}, err
		}
		source := stringArg(inv.Arguments, "source")
		result, err := t.port.InstallPlugin(ctx, inv.Scope, inv.Scope.AgentID, identifier, source)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"install": result}, fmt.Sprintf("Installed plugin %s.", result.PluginID)), nil
	case "updateConfig":
		if err := requireAgentScope(inv.Scope, "update the agent configuration"); err != nil {
			return ToolOutput{}, err
		}
		patch := normalizeAgentConfigPatch(inv.Arguments, inv.Scope.AgentID, "")
		if patch.TogglePlugin != nil && strings.TrimSpace(patch.TogglePlugin.PluginID) == "" {
			return ToolOutput{}, actionError("updateConfig", "togglePlugin.pluginId", "is required")
		}
		result, err := t.port.UpdateAgentConfig(ctx, inv.Scope, patch)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"agentId": result.AgentID, "updatedFields": result.UpdatedFields},
			fmt.Sprintf("Updated agent %s.", result.AgentID)), nil
	case "updatePrompt":
		if err := requireAgentScope(inv.Scope, "update the agent prompt"); err != nil {
			return ToolOutput{}, err
		}
		prompt, ok := inv.Arguments["prompt"].(string)
		if !ok {
			return ToolOutput{}, actionError("updatePrompt", "prompt", "must be a string")
		}
		streaming := true
		if value := optionalBoolArg(inv.Arguments, "streaming"); value != nil {
			streaming = *value
		}
		result, err := t.port.UpdatePrompt(ctx, inv.Scope, inv.Scope.AgentID, prompt, streaming)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"agentId": result.AgentID, "newPrompt": result.NewPrompt},
			fmt.Sprintf("Updated system prompt for agent %s.", result.AgentID)), nil
	default:
		return ToolOutput{}, batchUnknownAction("agent-builder", inv.Action)
	}
}

func (t *AgentBuilderTool) searchMarketTools(ctx context.Context, inv Invocation) (ToolOutput, error) {
	pageSize := intArg(inv.Arguments, "pageSize", 10)
	if pageSize < 1 || pageSize > 20 {
		return ToolOutput{}, actionError("searchMarketTools", "pageSize", "must be between 1 and 20")
	}
	input := MarketToolSearchInput{
		Category: stringArg(inv.Arguments, "category"),
		PageSize: pageSize,
		Query:    stringArg(inv.Arguments, "query"),
	}
	result, err := t.port.SearchMarketTools(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"tools": result.Tools, "totalCount": result.TotalCount, "query": result.Query},
		fmt.Sprintf("Found %d market tool(s).", result.TotalCount)), nil
}

func requireAgentScope(scope Scope, action string) error {
	if strings.TrimSpace(scope.AgentID) == "" {
		return NewError(ErrorCodeFailedPrecondition, fmt.Sprintf("cannot %s without the current agent", action))
	}
	return nil
}
