package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// ProviderModelInfo is one selectable model from the model-domain catalog.
type ProviderModelInfo struct {
	ID        string
	Name      string
	Abilities map[string]any
}

// ProviderInfo is one enabled provider with its models.
type ProviderInfo struct {
	ID     string
	Name   string
	Models []ProviderModelInfo
}

// ProviderCatalog is the read-only model catalog port.
type ProviderCatalog interface {
	AvailableProviders(
		ctx context.Context,
		scope tools.Scope,
		providerID string,
	) ([]ProviderInfo, error)
}

// PluginResolver ensures an installed plugin metadata row exists and reports
// whether one is visible in caller scope.
type PluginResolver interface {
	IsInstalled(ctx context.Context, scope tools.Scope, identifier string) (bool, error)
	EnsureInstalled(ctx context.Context, scope tools.Scope, identifier, source string) error
}

// MarketToolSearcher is the deferred external marketplace tool search port.
type MarketToolSearcher interface {
	SearchMarketTools(
		ctx context.Context,
		scope tools.Scope,
		input tools.MarketToolSearchInput,
	) (tools.MarketToolSearchResult, error)
}

// AgentCallRuntime is the deferred AgentRuntime sub-agent dispatch port.
type AgentCallRuntime interface {
	CallAgent(
		ctx context.Context,
		scope tools.Scope,
		input tools.CallAgentInput,
	) (tools.CallAgentResult, error)
}

// AgentConfigAdapter exposes agent CRUD/config operations over AgentService.
type AgentConfigAdapter struct {
	db        *sql.DB
	now       func() time.Time
	providers ProviderCatalog
	plugins   PluginResolver
	market    MarketToolSearcher
	runtime   AgentCallRuntime
}

// AgentConfigOption customizes AgentConfigAdapter.
type AgentConfigOption func(*AgentConfigAdapter)

// WithAgentProviderCatalog injects the model catalog.
func WithAgentProviderCatalog(catalog ProviderCatalog) AgentConfigOption {
	return func(a *AgentConfigAdapter) { a.providers = catalog }
}

// WithAgentPluginResolver injects the installed-plugin resolver.
func WithAgentPluginResolver(resolver PluginResolver) AgentConfigOption {
	return func(a *AgentConfigAdapter) { a.plugins = resolver }
}

// WithAgentMarketSearcher injects the deferred marketplace tool searcher.
func WithAgentMarketSearcher(searcher MarketToolSearcher) AgentConfigOption {
	return func(a *AgentConfigAdapter) { a.market = searcher }
}

// WithAgentCallRuntime injects the deferred AgentRuntime dispatcher.
func WithAgentCallRuntime(runtime AgentCallRuntime) AgentConfigOption {
	return func(a *AgentConfigAdapter) { a.runtime = runtime }
}

// WithAgentClock overrides the clock used by agent services.
func WithAgentClock(now func() time.Time) AgentConfigOption {
	return func(a *AgentConfigAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// NewAgentConfigAdapter creates the shared agent config adapter.
func NewAgentConfigAdapter(db *sql.DB, opts ...AgentConfigOption) *AgentConfigAdapter {
	adapter := &AgentConfigAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *AgentConfigAdapter) service() (*app.AgentService, error) {
	if a == nil || a.db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	return app.NewAgentService(a.db, app.WithClock(a.now)), nil
}

func agentRecordMap(rec *store.AgentRecord) map[string]any {
	if rec == nil {
		return map[string]any{}
	}
	value := func(ptr *string) string {
		if ptr == nil {
			return ""
		}
		return *ptr
	}
	return map[string]any{
		"id":               rec.ID,
		"slug":             value(rec.Slug),
		"title":            value(rec.Title),
		"description":      value(rec.Description),
		"avatar":           value(rec.Avatar),
		"systemRole":       value(rec.SystemRole),
		"model":            value(rec.Model),
		"provider":         value(rec.Provider),
		"plugins":          rec.Plugins,
		"tags":             rec.Tags,
		"openingMessage":   value(rec.OpeningMessage),
		"openingQuestions": rec.OpeningQuestions,
		"visibility":       rec.Visibility,
		"virtual":          rec.Virtual,
		"userId":           rec.UserID,
		"workspaceId":      value(rec.WorkspaceID),
		"createdAt":        rec.CreatedAt,
		"updatedAt":        rec.UpdatedAt,
	}
}

func parsePluginIdentifiers(raw any) []string {
	ids := make([]string, 0)
	add := func(value any) {
		switch typed := value.(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				ids = append(ids, trimmed)
			}
		case map[string]any:
			if id, ok := typed["identifier"].(string); ok && strings.TrimSpace(id) != "" {
				ids = append(ids, strings.TrimSpace(id))
			} else if id, ok := typed["pluginId"].(string); ok && strings.TrimSpace(id) != "" {
				ids = append(ids, strings.TrimSpace(id))
			}
		}
	}
	switch typed := raw.(type) {
	case []any:
		for _, item := range typed {
			add(item)
		}
	case []string:
		for _, item := range typed {
			add(item)
		}
	case string:
		var decoded []any
		if err := json.Unmarshal([]byte(typed), &decoded); err == nil {
			for _, item := range decoded {
				add(item)
			}
		} else {
			add(typed)
		}
	}
	return ids
}

func setPluginEnabled(current any, pluginID string, enabled *bool) []string {
	ids := parsePluginIdentifiers(current)
	found := false
	for _, id := range ids {
		if id == pluginID {
			found = true
			break
		}
	}
	enable := true
	if enabled != nil {
		enable = *enabled
	} else if found {
		enable = false
	}
	out := make([]string, 0, len(ids)+1)
	for _, id := range ids {
		if id == pluginID {
			if enable {
				out = append(out, id)
			}
			continue
		}
		out = append(out, id)
	}
	if enable && !found {
		out = append(out, pluginID)
	}
	return out
}

func stringSliceFromAny(raw any) []string {
	switch typed := raw.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if value, ok := item.(string); ok {
				out = append(out, value)
			}
		}
		return out
	}
	return nil
}

func mapFromAny(raw any) map[string]any {
	if value, ok := raw.(map[string]any); ok {
		return value
	}
	return nil
}

func (a *AgentConfigAdapter) updateAgentConfig(
	ctx context.Context,
	scope tools.Scope,
	patch tools.AgentConfigPatch,
) (tools.AgentConfigUpdateResult, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.AgentConfigUpdateResult{}, err
	}
	agentID := strings.TrimSpace(patch.AgentID)
	if agentID == "" {
		agentID = strings.TrimSpace(scope.AgentID)
	}
	if agentID == "" {
		return tools.AgentConfigUpdateResult{}, tools.ErrFailedPrecondition
	}
	service, err := a.service()
	if err != nil {
		return tools.AgentConfigUpdateResult{}, err
	}
	current, err := service.GetAgent(ctx, actor, agentID)
	if err != nil {
		return tools.AgentConfigUpdateResult{}, mapAgentToolError(err)
	}
	update := store.AgentUpdate{}
	updatedFields := make([]string, 0, 10)
	newValues := map[string]any{}
	previousValues := map[string]any{}
	if patch.Config != nil {
		if raw, ok := patch.Config["model"]; ok {
			model, _ := raw.(string)
			update.Model = store.SetOptional(stringPtr(model))
			updatedFields = append(updatedFields, "model")
			newValues["model"] = model
			if current.Model != nil {
				previousValues["model"] = *current.Model
			}
		}
		if raw, ok := patch.Config["provider"]; ok {
			provider, _ := raw.(string)
			update.Provider = store.SetOptional(stringPtr(provider))
			updatedFields = append(updatedFields, "provider")
			newValues["provider"] = provider
			if current.Provider != nil {
				previousValues["provider"] = *current.Provider
			}
		}
		if raw, ok := patch.Config["systemRole"]; ok {
			systemRole, _ := raw.(string)
			update.SystemRole = store.SetOptional(stringPtr(systemRole))
			updatedFields = append(updatedFields, "systemRole")
			newValues["systemRole"] = systemRole
			if strings.TrimSpace(systemRole) == "" {
				update.EditorData = store.SetOptional[any](nil)
			}
		}
		if raw, ok := patch.Config["plugins"]; ok {
			plugins := stringSliceFromAny(raw)
			update.Plugins = store.SetOptional[any](plugins)
			updatedFields = append(updatedFields, "plugins")
			newValues["plugins"] = plugins
		}
		if raw, ok := patch.Config["openingMessage"]; ok {
			message, _ := raw.(string)
			update.OpeningMessage = store.SetOptional(stringPtr(message))
			updatedFields = append(updatedFields, "openingMessage")
			newValues["openingMessage"] = message
		}
		if raw, ok := patch.Config["openingQuestions"]; ok {
			questions := stringSliceFromAny(raw)
			update.OpeningQuestions = store.SetOptional(questions)
			updatedFields = append(updatedFields, "openingQuestions")
			newValues["openingQuestions"] = questions
		}
		if raw, ok := patch.Config["params"]; ok {
			if params := mapFromAny(raw); params != nil {
				update.Params = store.SetOptional[any](params)
				updatedFields = append(updatedFields, "params")
				newValues["params"] = params
			}
		}
		if raw, ok := patch.Config["chatConfig"]; ok {
			if chatConfig := mapFromAny(raw); chatConfig != nil {
				update.ChatConfig = store.SetOptional[any](chatConfig)
				updatedFields = append(updatedFields, "chatConfig")
				newValues["chatConfig"] = chatConfig
			}
		}
	}
	if patch.Meta != nil {
		if raw, ok := patch.Meta["name"]; ok {
			name, _ := raw.(string)
			update.Name = store.SetOptional(stringPtr(name))
			updatedFields = append(updatedFields, "name")
			newValues["name"] = name
		}
		if raw, ok := patch.Meta["title"]; ok {
			title, _ := raw.(string)
			update.Title = store.SetOptional(stringPtr(title))
			updatedFields = append(updatedFields, "title")
			newValues["title"] = title
			if current.Title != nil {
				previousValues["title"] = *current.Title
			}
		}
		if raw, ok := patch.Meta["description"]; ok {
			description, _ := raw.(string)
			update.Description = store.SetOptional(stringPtr(description))
			updatedFields = append(updatedFields, "description")
			newValues["description"] = description
		}
		if raw, ok := patch.Meta["avatar"]; ok {
			avatar, _ := raw.(string)
			update.Avatar = store.SetOptional(stringPtr(avatar))
			updatedFields = append(updatedFields, "avatar")
			newValues["avatar"] = avatar
		}
		if raw, ok := patch.Meta["tags"]; ok {
			tags := stringSliceFromAny(raw)
			update.Tags = store.SetOptional(tags)
			updatedFields = append(updatedFields, "tags")
			newValues["tags"] = tags
		}
	}
	if patch.TogglePlugin != nil {
		pluginID := strings.TrimSpace(patch.TogglePlugin.PluginID)
		if pluginID == "" {
			return tools.AgentConfigUpdateResult{}, tools.ErrInvalidInput
		}
		nextPlugins := setPluginEnabled(current.Plugins, pluginID, patch.TogglePlugin.Enabled)
		update.Plugins = store.SetOptional[any](nextPlugins)
		updatedFields = append(updatedFields, "plugins")
		newValues["plugins"] = nextPlugins
		enabled := false
		for _, id := range nextPlugins {
			if id == pluginID {
				enabled = true
				break
			}
		}
		if enabled && a.plugins != nil {
			if err := a.plugins.EnsureInstalled(ctx, scope, pluginID, ""); err != nil {
				return tools.AgentConfigUpdateResult{}, err
			}
		}
	}
	if len(updatedFields) == 0 {
		return tools.AgentConfigUpdateResult{}, tools.ErrInvalidInput
	}
	updated, err := service.UpdateAgent(ctx, actor, agentID, update)
	if err != nil {
		return tools.AgentConfigUpdateResult{}, mapAgentToolError(err)
	}
	return tools.AgentConfigUpdateResult{
		AgentID:        updated.ID,
		UpdatedFields:  updatedFields,
		PreviousValues: previousValues,
		NewValues:      newValues,
	}, nil
}

// AgentBuilderAdapter implements tools.AgentBuilderPort.
type AgentBuilderAdapter struct {
	config *AgentConfigAdapter
}

var _ tools.AgentBuilderPort = (*AgentBuilderAdapter)(nil)

// NewAgentBuilderAdapter creates the agent-builder tool adapter.
func NewAgentBuilderAdapter(
	db *sql.DB,
	opts ...AgentConfigOption,
) (*AgentBuilderAdapter, error) {
	config := NewAgentConfigAdapter(db, opts...)
	if config.db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	if config.providers == nil {
		return nil, fmt.Errorf("%w: provider catalog is not configured", tools.ErrUnavailable)
	}
	if config.plugins == nil {
		return nil, fmt.Errorf("%w: installed plugin resolver is not configured", tools.ErrUnavailable)
	}
	return &AgentBuilderAdapter{config: config}, nil
}

// GetAvailableModels returns enabled providers and chat models.
func (a *AgentBuilderAdapter) GetAvailableModels(
	ctx context.Context,
	scope tools.Scope,
	providerID string,
) ([]tools.AvailableProvider, error) {
	if _, err := actorFromScope(scope); err != nil {
		return nil, err
	}
	providers, err := a.config.providers.AvailableProviders(ctx, scope, providerID)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	out := make([]tools.AvailableProvider, 0, len(providers))
	for _, provider := range providers {
		models := make([]tools.AvailableModel, 0, len(provider.Models))
		for _, model := range provider.Models {
			abilities := map[string]bool{}
			for key, value := range model.Abilities {
				if flag, ok := value.(bool); ok {
					abilities[key] = flag
				}
			}
			models = append(models, tools.AvailableModel{
				ID:        model.ID,
				Name:      model.Name,
				Abilities: abilities,
			})
		}
		out = append(out, tools.AvailableProvider{ID: provider.ID, Name: provider.Name, Models: models})
	}
	return out, nil
}

// SearchMarketTools searches the external marketplace when configured.
func (a *AgentBuilderAdapter) SearchMarketTools(
	ctx context.Context,
	scope tools.Scope,
	input tools.MarketToolSearchInput,
) (tools.MarketToolSearchResult, error) {
	if _, err := actorFromScope(scope); err != nil {
		return tools.MarketToolSearchResult{}, err
	}
	if a.config.market == nil {
		return tools.MarketToolSearchResult{}, fmt.Errorf("%w: marketplace tool search is not configured", tools.ErrUnavailable)
	}
	return a.config.market.SearchMarketTools(ctx, scope, input)
}

// InstallPlugin installs plugin metadata and enables it on the target agent.
func (a *AgentBuilderAdapter) InstallPlugin(
	ctx context.Context,
	scope tools.Scope,
	agentID, identifier, source string,
) (tools.PluginInstallResult, error) {
	return a.config.installPlugin(ctx, scope, agentID, identifier, source)
}

func (a *AgentConfigAdapter) installPlugin(
	ctx context.Context,
	scope tools.Scope,
	agentID, identifier, source string,
) (tools.PluginInstallResult, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.PluginInstallResult{}, err
	}
	service, err := a.service()
	if err != nil {
		return tools.PluginInstallResult{}, err
	}
	agentID = strings.TrimSpace(agentID)
	identifier = strings.TrimSpace(identifier)
	if agentID == "" || identifier == "" {
		return tools.PluginInstallResult{}, tools.ErrInvalidInput
	}
	if a.plugins == nil {
		return tools.PluginInstallResult{}, fmt.Errorf("%w: installed plugin resolver is not configured", tools.ErrUnavailable)
	}
	current, err := service.GetAgent(ctx, actor, agentID)
	if err != nil {
		return tools.PluginInstallResult{}, mapAgentToolError(err)
	}
	if err := a.plugins.EnsureInstalled(ctx, scope, identifier, source); err != nil {
		return tools.PluginInstallResult{}, err
	}
	nextPlugins := setPluginEnabled(current.Plugins, identifier, boolPointer(true))
	if _, err := service.UpdateAgent(ctx, actor, agentID, store.AgentUpdate{
		Plugins: store.SetOptional[any](nextPlugins),
	}); err != nil {
		return tools.PluginInstallResult{}, mapAgentToolError(err)
	}
	return tools.PluginInstallResult{
		AgentID:      agentID,
		Installed:    true,
		PluginID:     identifier,
		PluginName:   identifier,
		ServerStatus: "installed",
	}, nil
}

// UpdateAgentConfig updates the current agent configuration.
func (a *AgentBuilderAdapter) UpdateAgentConfig(
	ctx context.Context,
	scope tools.Scope,
	patch tools.AgentConfigPatch,
) (tools.AgentConfigUpdateResult, error) {
	return a.config.updateAgentConfig(ctx, scope, patch)
}

// UpdatePrompt updates the current agent's system prompt.
func (a *AgentBuilderAdapter) UpdatePrompt(
	ctx context.Context,
	scope tools.Scope,
	agentID, prompt string,
	streaming bool,
) (tools.PromptUpdateResult, error) {
	return a.config.updatePrompt(ctx, scope, agentID, prompt, streaming)
}

func (a *AgentConfigAdapter) updatePrompt(
	ctx context.Context,
	scope tools.Scope,
	agentID, prompt string,
	streaming bool,
) (tools.PromptUpdateResult, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.PromptUpdateResult{}, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		agentID = strings.TrimSpace(scope.AgentID)
	}
	if agentID == "" {
		return tools.PromptUpdateResult{}, tools.ErrFailedPrecondition
	}
	service, err := a.service()
	if err != nil {
		return tools.PromptUpdateResult{}, err
	}
	current, err := service.GetAgent(ctx, actor, agentID)
	if err != nil {
		return tools.PromptUpdateResult{}, mapAgentToolError(err)
	}
	update := store.AgentUpdate{SystemRole: store.SetOptional(stringPtr(prompt))}
	if strings.TrimSpace(prompt) == "" {
		update.EditorData = store.SetOptional[any](nil)
	}
	if _, err := service.UpdateAgent(ctx, actor, agentID, update); err != nil {
		return tools.PromptUpdateResult{}, mapAgentToolError(err)
	}
	previous := ""
	if current.SystemRole != nil {
		previous = *current.SystemRole
	}
	_ = streaming
	return tools.PromptUpdateResult{AgentID: agentID, NewPrompt: prompt, PreviousPrompt: previous}, nil
}

func boolPointer(value bool) *bool { return &value }

func stringPtr(value string) *string { return &value }
