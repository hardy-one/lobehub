package tools

// MarketToolSearchInput is the normalized marketplace tool search query.
type MarketToolSearchInput struct {
	Category string `json:"category,omitempty"`
	PageSize int    `json:"pageSize"`
	Query    string `json:"query,omitempty"`
}

// MarketToolItem is one marketplace tool result.
type MarketToolItem struct {
	Author            string   `json:"author,omitempty"`
	CloudEndPoint     string   `json:"cloudEndPoint,omitempty"`
	Description       string   `json:"description,omitempty"`
	HaveCloudEndpoint bool     `json:"haveCloudEndpoint,omitempty"`
	Icon              string   `json:"icon,omitempty"`
	Identifier        string   `json:"identifier"`
	Installed         bool     `json:"installed,omitempty"`
	Name              string   `json:"name"`
	Tags              []string `json:"tags,omitempty"`
}

// MarketToolSearchResult is the marketplace tool search projection.
type MarketToolSearchResult struct {
	Query      string           `json:"query,omitempty"`
	Tools      []MarketToolItem `json:"tools"`
	TotalCount int              `json:"totalCount"`
}

// AvailableModel is one selectable model.
type AvailableModel struct {
	Abilities   map[string]bool `json:"abilities,omitempty"`
	Description string          `json:"description,omitempty"`
	ID          string          `json:"id"`
	Name        string          `json:"name"`
}

// AvailableProvider groups selectable models by provider.
type AvailableProvider struct {
	ID     string           `json:"id"`
	Models []AvailableModel `json:"models"`
	Name   string           `json:"name"`
}

// PluginInstallResult is the normalized plugin installation projection.
type PluginInstallResult struct {
	AgentID          string `json:"agentId,omitempty"`
	Installed        bool   `json:"installed"`
	PluginID         string `json:"pluginId"`
	PluginName       string `json:"pluginName,omitempty"`
	RedirectURL      string `json:"redirectUrl,omitempty"`
	ServerStatus     string `json:"serverStatus,omitempty"`
	AwaitingApproval bool   `json:"awaitingApproval,omitempty"`
}

// PluginToggle is a single enable/disable or toggle operation.
type PluginToggle struct {
	Enabled  *bool  `json:"enabled,omitempty"`
	PluginID string `json:"pluginId"`
}

// AgentConfigPatch is the normalized updateConfig payload shared by the
// agent-builder, agent-management and group-agent-builder tools.
type AgentConfigPatch struct {
	AgentID      string
	GroupID      string
	Config       map[string]any
	Meta         map[string]any
	TogglePlugin *PluginToggle
}

// AgentConfigUpdateResult is the updateConfig projection.
type AgentConfigUpdateResult struct {
	AgentID        string         `json:"agentId,omitempty"`
	UpdatedFields  []string       `json:"updatedFields,omitempty"`
	PreviousValues map[string]any `json:"previousValues,omitempty"`
	NewValues      map[string]any `json:"newValues,omitempty"`
}

// PromptUpdateResult is the updatePrompt projection.
type PromptUpdateResult struct {
	AgentID        string `json:"agentId,omitempty"`
	NewPrompt      string `json:"newPrompt"`
	PreviousPrompt string `json:"previousPrompt,omitempty"`
}

func normalizeAgentConfigPatch(args map[string]any, agentID, groupID string) AgentConfigPatch {
	config := copyMap(objectMapArg(args, "config"))
	var nestedMeta map[string]any
	if rawMeta, ok := config["meta"].(map[string]any); ok {
		nestedMeta = copyMap(rawMeta)
		delete(config, "meta")
	}
	meta := mergeMaps(nestedMeta, objectMapArg(args, "meta"))
	patch := AgentConfigPatch{
		AgentID: agentID,
		GroupID: groupID,
		Config:  config,
		Meta:    meta,
	}
	if rawToggle, ok := args["togglePlugin"].(map[string]any); ok {
		enabled := optionalBoolArg(rawToggle, "enabled")
		patch.TogglePlugin = &PluginToggle{Enabled: enabled, PluginID: stringArg(rawToggle, "pluginId")}
	}
	return patch
}

func copyMap(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

func mergeMaps(base, override map[string]any) map[string]any {
	out := copyMap(base)
	for key, value := range override {
		out[key] = value
	}
	return out
}
