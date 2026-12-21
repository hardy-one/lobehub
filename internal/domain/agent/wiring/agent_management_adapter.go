package wiring

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// AgentManagementAdapter implements tools.AgentManagementPort over
// AgentService with optional model/plugin/market/runtime ports.
type AgentManagementAdapter struct {
	config *AgentConfigAdapter
}

var _ tools.AgentManagementPort = (*AgentManagementAdapter)(nil)

// NewAgentManagementAdapter creates the agent-management tool adapter.
func NewAgentManagementAdapter(
	db *sql.DB,
	opts ...AgentConfigOption,
) (*AgentManagementAdapter, error) {
	config := NewAgentConfigAdapter(db, opts...)
	if config.db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	return &AgentManagementAdapter{config: config}, nil
}

func (a *AgentManagementAdapter) CreateAgent(
	ctx context.Context,
	scope tools.Scope,
	input tools.AgentCreateInput,
) (map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.config.service()
	if err != nil {
		return nil, err
	}
	createInput := store.CreateAgentInput{
		Title:            optionalString(input.Title),
		Description:      optionalString(input.Description),
		SystemRole:       optionalString(input.SystemRole),
		Avatar:           optionalString(input.Avatar),
		Model:            optionalString(input.Model),
		Provider:         optionalString(input.Provider),
		Plugins:          input.Plugins,
		OpeningMessage:   optionalString(input.OpeningMessage),
		OpeningQuestions: input.OpeningQuestions,
		Tags:             input.Tags,
		Visibility:       "public",
	}
	if len(input.Plugins) == 0 {
		createInput.Plugins = nil
	}
	rec, err := service.CreateAgent(ctx, actor, createInput)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	return agentRecordMap(rec), nil
}

func (a *AgentManagementAdapter) UpdateAgent(
	ctx context.Context,
	scope tools.Scope,
	patch tools.AgentConfigPatch,
) (map[string]any, error) {
	result, err := a.config.updateAgentConfig(ctx, scope, patch)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"agentId":        result.AgentID,
		"updatedFields":  result.UpdatedFields,
		"previousValues": result.PreviousValues,
		"newValues":      result.NewValues,
	}, nil
}

func (a *AgentManagementAdapter) DeleteAgent(
	ctx context.Context,
	scope tools.Scope,
	agentID string,
) error {
	actor, err := actorFromScope(scope)
	if err != nil {
		return err
	}
	service, err := a.config.service()
	if err != nil {
		return err
	}
	if _, err := service.DeleteAgent(ctx, actor, strings.TrimSpace(agentID)); err != nil {
		return mapAgentToolError(err)
	}
	return nil
}

func (a *AgentManagementAdapter) GetAgentDetail(
	ctx context.Context,
	scope tools.Scope,
	agentID string,
) (map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.config.service()
	if err != nil {
		return nil, err
	}
	rec, err := service.GetAgent(ctx, actor, strings.TrimSpace(agentID))
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	return agentRecordMap(rec), nil
}

func (a *AgentManagementAdapter) DuplicateAgent(
	ctx context.Context,
	scope tools.Scope,
	agentID, newTitle string,
) (map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.config.service()
	if err != nil {
		return nil, err
	}
	var titleArg *string
	if strings.TrimSpace(newTitle) != "" {
		title := strings.TrimSpace(newTitle)
		titleArg = &title
	}
	rec, err := service.DuplicateAgent(ctx, actor, strings.TrimSpace(agentID), titleArg)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	return agentRecordMap(rec), nil
}

func (a *AgentManagementAdapter) InstallPlugin(
	ctx context.Context,
	scope tools.Scope,
	agentID, identifier, source string,
) (tools.PluginInstallResult, error) {
	return a.config.installPlugin(ctx, scope, agentID, identifier, source)
}

func (a *AgentManagementAdapter) SearchMarketTools(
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

func (a *AgentManagementAdapter) UpdatePrompt(
	ctx context.Context,
	scope tools.Scope,
	agentID, prompt string,
) (tools.PromptUpdateResult, error) {
	return a.config.updatePrompt(ctx, scope, agentID, prompt, false)
}

func (a *AgentManagementAdapter) SearchAgent(
	ctx context.Context,
	scope tools.Scope,
	input tools.AgentSearchInput,
) (tools.AgentSearchResult, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.AgentSearchResult{}, err
	}
	if input.Source == "market" {
		return tools.AgentSearchResult{}, fmt.Errorf("%w: marketplace agent search is not configured", tools.ErrUnavailable)
	}
	service, err := a.config.service()
	if err != nil {
		return tools.AgentSearchResult{}, err
	}
	params := store.ListAgentsParams{
		Limit:  input.Limit,
		Offset: input.Offset,
	}
	if keyword := strings.TrimSpace(input.Keyword); keyword != "" {
		params.Keyword = &keyword
	}
	items, total, err := service.ListAgents(ctx, actor, params)
	if err != nil {
		return tools.AgentSearchResult{}, mapAgentToolError(err)
	}
	agents := make([]map[string]any, 0, len(items))
	for _, item := range items {
		agents = append(agents, agentRecordMap(item))
	}
	return tools.AgentSearchResult{
		Agents:     agents,
		HasMore:    input.Offset+len(items) < total,
		Keyword:    input.Keyword,
		Offset:     input.Offset,
		Source:     input.Source,
		TotalCount: total,
	}, nil
}

func (a *AgentManagementAdapter) CallAgent(
	ctx context.Context,
	scope tools.Scope,
	input tools.CallAgentInput,
) (tools.CallAgentResult, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.CallAgentResult{}, err
	}
	service, err := a.config.service()
	if err != nil {
		return tools.CallAgentResult{}, err
	}
	target := strings.TrimSpace(input.AgentID)
	if target == "" {
		return tools.CallAgentResult{}, tools.ErrInvalidInput
	}
	if _, err := service.GetAgent(ctx, actor, target); err != nil {
		return tools.CallAgentResult{}, mapAgentToolError(err)
	}
	if a.config.runtime == nil {
		return tools.CallAgentResult{}, fmt.Errorf("%w: agent runtime dispatch is not configured", tools.ErrUnavailable)
	}
	result, err := a.config.runtime.CallAgent(ctx, scope, input)
	if err != nil {
		return tools.CallAgentResult{}, mapAgentToolError(err)
	}
	return result, nil
}

func optionalString(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
