package wiring

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// GroupAgentBuilderAdapter implements tools.GroupAgentBuilderPort.
type GroupAgentBuilderAdapter struct {
	db     *sql.DB
	now    func() time.Time
	config *AgentConfigAdapter
}

var _ tools.GroupAgentBuilderPort = (*GroupAgentBuilderAdapter)(nil)

// NewGroupAgentBuilderAdapter creates the group-agent-builder adapter.
func NewGroupAgentBuilderAdapter(
	db *sql.DB,
	opts ...AgentConfigOption,
) (*GroupAgentBuilderAdapter, error) {
	config := NewAgentConfigAdapter(db, opts...)
	if config.db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	return &GroupAgentBuilderAdapter{db: db, now: config.now, config: config}, nil
}

func (a *GroupAgentBuilderAdapter) groupStoreFor(
	scope tools.Scope,
) (*store.ChatGroupStore, error) {
	if a == nil || a.db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewChatGroupStore(a.db, store.ChatGroupStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func chatGroupMap(rec *store.ChatGroupRecord) map[string]any {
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
		"id":              rec.ID,
		"title":           value(rec.Title),
		"description":     value(rec.Description),
		"config":          rec.Config,
		"content":         value(rec.Content),
		"avatar":          value(rec.Avatar),
		"backgroundColor": value(rec.BackgroundColor),
		"visibility":      rec.Visibility,
		"userId":          rec.UserID,
		"workspaceId":     value(rec.WorkspaceID),
		"createdAt":       rec.CreatedAt,
		"updatedAt":       rec.UpdatedAt,
	}
}

func (a *GroupAgentBuilderAdapter) hardDeleteAgent(
	ctx context.Context,
	scope tools.Scope,
	agentID string,
) {
	if a == nil || a.db == nil || strings.TrimSpace(agentID) == "" {
		return
	}
	agentID = strings.TrimSpace(agentID)
	userID := strings.TrimSpace(scope.UserID)
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if workspaceID == "" {
		_, _ = a.db.ExecContext(context.WithoutCancel(ctx),
			`DELETE FROM agents WHERE id = $1 AND user_id = $2 AND workspace_id IS NULL`,
			agentID, userID)
		return
	}
	_, _ = a.db.ExecContext(context.WithoutCancel(ctx),
		`DELETE FROM agents WHERE id = $1 AND user_id = $2 AND workspace_id = $3`,
		agentID, userID, workspaceID)
}

func (a *GroupAgentBuilderAdapter) hardDeleteGroup(
	ctx context.Context,
	scope tools.Scope,
	groupID string,
) {
	if a == nil || a.db == nil || strings.TrimSpace(groupID) == "" {
		return
	}
	groupID = strings.TrimSpace(groupID)
	userID := strings.TrimSpace(scope.UserID)
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if workspaceID == "" {
		_, _ = a.db.ExecContext(context.WithoutCancel(ctx),
			`DELETE FROM chat_groups WHERE id = $1 AND user_id = $2 AND workspace_id IS NULL`,
			groupID, userID)
		return
	}
	_, _ = a.db.ExecContext(context.WithoutCancel(ctx),
		`DELETE FROM chat_groups WHERE id = $1 AND user_id = $2 AND workspace_id = $3`,
		groupID, userID, workspaceID)
}

func (a *GroupAgentBuilderAdapter) GetAgentInfo(
	ctx context.Context,
	scope tools.Scope,
	groupID, agentID string,
) (map[string]any, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return nil, err
	}
	if _, err := groupStore.Get(ctx, groupID); err != nil {
		return nil, mapAgentToolError(err)
	}
	member, err := groupStore.GetMember(ctx, groupID, agentID)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.config.service()
	if err != nil {
		return nil, err
	}
	rec, err := service.GetAgent(ctx, actor, agentID)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	info := agentRecordMap(rec)
	info["role"] = member.Role
	info["order"] = member.Order
	info["enabled"] = member.Enabled
	info["groupId"] = groupID
	return info, nil
}

func (a *GroupAgentBuilderAdapter) SearchAgent(
	ctx context.Context,
	scope tools.Scope,
	query string,
	limit int,
) (map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.config.service()
	if err != nil {
		return nil, err
	}
	params := store.ListAgentsParams{Limit: limit}
	if trimmed := strings.TrimSpace(query); trimmed != "" {
		params.Keyword = &trimmed
	}
	items, total, err := service.ListAgents(ctx, actor, params)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	agents := make([]map[string]any, 0, len(items))
	for _, item := range items {
		agents = append(agents, agentRecordMap(item))
	}
	return map[string]any{"agents": agents, "totalCount": total}, nil
}

func (a *GroupAgentBuilderAdapter) createAgentInGroup(
	ctx context.Context,
	scope tools.Scope,
	group *store.ChatGroupRecord,
	input tools.GroupAgentCreateInput,
	role string,
	order *int32,
) (map[string]any, string, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, "", err
	}
	service, err := a.config.service()
	if err != nil {
		return nil, "", err
	}
	visibility := "public"
	if group.Visibility == "private" || group.Visibility == "owner" {
		visibility = "private"
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, "", tools.ErrInvalidInput
	}
	description := optionalString(input.Description)
	systemRole := optionalString(input.SystemRole)
	avatar := optionalString(input.Avatar)
	var plugins any
	if len(input.Tools) > 0 {
		plugins = input.Tools
	}
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return nil, "", err
	}
	rec, err := service.CreateAgent(ctx, actor, store.CreateAgentInput{
		Title:       &title,
		Description: description,
		SystemRole:  systemRole,
		Avatar:      avatar,
		Plugins:     plugins,
		Virtual:     true,
		Visibility:  visibility,
	})
	if err != nil {
		return nil, "", mapAgentToolError(err)
	}
	member, err := groupStore.AddMember(ctx, group.ID, store.AddChatGroupMemberInput{
		AgentID: rec.ID,
		Role:    role,
		Order:   order,
	})
	if err != nil {
		_, _ = service.DeleteAgent(ctx, actor, rec.ID)
		a.hardDeleteAgent(ctx, scope, rec.ID)
		return nil, "", mapAgentToolError(err)
	}
	out := agentRecordMap(rec)
	out["role"] = member.Role
	out["order"] = member.Order
	out["groupId"] = group.ID
	return out, rec.ID, nil
}

func (a *GroupAgentBuilderAdapter) CreateAgent(
	ctx context.Context,
	scope tools.Scope,
	groupID string,
	input tools.GroupAgentCreateInput,
) (map[string]any, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return nil, err
	}
	group, err := groupStore.Get(ctx, groupID)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	out, _, err := a.createAgentInGroup(ctx, scope, group, input, "assistant", nil)
	return out, err
}

func (a *GroupAgentBuilderAdapter) CreateGroup(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupCreateInput,
) (map[string]any, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, tools.ErrInvalidInput
	}
	configMap := map[string]any{}
	if strings.TrimSpace(input.OpeningMessage) != "" {
		configMap["openingMessage"] = input.OpeningMessage
	}
	if len(input.OpeningQuestions) > 0 {
		configMap["openingQuestions"] = input.OpeningQuestions
	}
	var configArg map[string]any
	if len(configMap) > 0 {
		configArg = configMap
	}
	var contentArg *string
	if strings.TrimSpace(input.Prompt) != "" {
		prompt := input.Prompt
		contentArg = &prompt
	}
	group, err := groupStore.Create(ctx, store.CreateChatGroupInput{
		Title:           title,
		Description:     optionalString(input.Description),
		Config:          configArg,
		Avatar:          optionalString(input.Avatar),
		BackgroundColor: optionalString(input.BackgroundColor),
		Content:         contentArg,
		Visibility:      "public",
	})
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	result := chatGroupMap(group)
	if input.Supervisor != nil {
		supervisorTitle := strings.TrimSpace(input.Supervisor.Title)
		if supervisorTitle == "" {
			supervisorTitle = title + " Supervisor"
		}
		order := int32(-1)
		supervisorInput := tools.GroupAgentCreateInput{
			Avatar:      input.Supervisor.Avatar,
			Description: input.Supervisor.Description,
			SystemRole:  input.Supervisor.SystemRole,
			Title:       supervisorTitle,
		}
		supervisor, supervisorID, supErr := a.createAgentInGroup(
			ctx, scope, group, supervisorInput, "supervisor", &order,
		)
		if supErr != nil {
			a.hardDeleteGroup(ctx, scope, group.ID)
			return nil, supErr
		}
		if input.Supervisor.Model != "" || input.Supervisor.Provider != "" || input.Supervisor.Params != nil {
			actor, actErr := actorFromScope(scope)
			if actErr == nil {
				if service, svcErr := a.config.service(); svcErr == nil {
					update := store.AgentUpdate{}
					if input.Supervisor.Model != "" {
						update.Model = store.SetOptional(stringPtr(input.Supervisor.Model))
					}
					if input.Supervisor.Provider != "" {
						update.Provider = store.SetOptional(stringPtr(input.Supervisor.Provider))
					}
					if input.Supervisor.Params != nil {
						update.Params = store.SetOptional[any](input.Supervisor.Params)
					}
					if _, updErr := service.UpdateAgent(ctx, actor, supervisorID, update); updErr != nil {
						_, _ = service.DeleteAgent(ctx, actor, supervisorID)
						a.hardDeleteAgent(ctx, scope, supervisorID)
						a.hardDeleteGroup(ctx, scope, group.ID)
						return nil, mapAgentToolError(updErr)
					}
				} else {
					a.hardDeleteAgent(ctx, scope, supervisorID)
					a.hardDeleteGroup(ctx, scope, group.ID)
					return nil, svcErr
				}
			} else {
				a.hardDeleteAgent(ctx, scope, supervisorID)
				a.hardDeleteGroup(ctx, scope, group.ID)
				return nil, actErr
			}
		}
		result["supervisor"] = supervisor
	}
	result["groupId"] = group.ID
	return result, nil
}

func (a *GroupAgentBuilderAdapter) BatchCreateAgents(
	ctx context.Context,
	scope tools.Scope,
	groupID string,
	inputs []tools.GroupAgentCreateInput,
) (map[string]any, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return nil, err
	}
	group, err := groupStore.Get(ctx, groupID)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	created := make([]map[string]any, 0, len(inputs))
	createdIDs := make([]string, 0, len(inputs))
	for _, input := range inputs {
		out, agentID, createErr := a.createAgentInGroup(ctx, scope, group, input, "assistant", nil)
		if createErr != nil {
			actor, _ := actorFromScope(scope)
			for _, id := range createdIDs {
				if actor.UserID != "" {
					if service, svcErr := a.config.service(); svcErr == nil {
						_, _ = service.DeleteAgent(ctx, actor, id)
					}
				}
				a.hardDeleteAgent(ctx, scope, id)
			}
			return nil, createErr
		}
		created = append(created, out)
		createdIDs = append(createdIDs, agentID)
	}
	return map[string]any{"agents": created, "createdCount": len(created), "groupId": group.ID}, nil
}

func (a *GroupAgentBuilderAdapter) InviteAgent(
	ctx context.Context,
	scope tools.Scope,
	groupID, agentID string,
) (map[string]any, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return nil, err
	}
	if existing, getErr := groupStore.GetMember(ctx, groupID, agentID); getErr == nil && existing != nil {
		return map[string]any{
			"agentId": agentID,
			"groupId": groupID,
			"role":    existing.Role,
			"status":  "existing",
		}, nil
	}
	member, err := groupStore.AddMember(ctx, groupID, store.AddChatGroupMemberInput{
		AgentID: agentID,
		Role:    "assistant",
	})
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	return map[string]any{
		"agentId": agentID,
		"groupId": groupID,
		"role":    member.Role,
		"status":  "invited",
	}, nil
}

func (a *GroupAgentBuilderAdapter) RemoveAgent(
	ctx context.Context,
	scope tools.Scope,
	groupID, agentID string,
) (map[string]any, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return nil, err
	}
	removed, err := groupStore.RemoveMember(ctx, groupID, agentID)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	return map[string]any{"agentId": agentID, "groupId": groupID, "removed": removed}, nil
}

func (a *GroupAgentBuilderAdapter) GetAvailableModels(
	ctx context.Context,
	scope tools.Scope,
	providerID string,
) ([]tools.AvailableProvider, error) {
	builder := &AgentBuilderAdapter{config: a.config}
	return builder.GetAvailableModels(ctx, scope, providerID)
}

func (a *GroupAgentBuilderAdapter) SearchMarketTools(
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

func (a *GroupAgentBuilderAdapter) supervisorAgentID(
	ctx context.Context,
	scope tools.Scope,
	groupID string,
) (string, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return "", err
	}
	members, err := groupStore.ListMembers(ctx, groupID)
	if err != nil {
		return "", mapAgentToolError(err)
	}
	for _, member := range members {
		if member.Role == "supervisor" {
			return member.AgentID, nil
		}
	}
	return "", nil
}

func (a *GroupAgentBuilderAdapter) InstallPlugin(
	ctx context.Context,
	scope tools.Scope,
	identifier, source string,
) (tools.PluginInstallResult, error) {
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		if groupID := strings.TrimSpace(scope.GroupID); groupID != "" {
			supervisor, err := a.supervisorAgentID(ctx, scope, groupID)
			if err != nil {
				return tools.PluginInstallResult{}, err
			}
			if supervisor != "" {
				agentID = supervisor
			}
		}
	}
	if agentID == "" {
		return tools.PluginInstallResult{}, tools.ErrFailedPrecondition
	}
	return a.config.installPlugin(ctx, scope, agentID, identifier, source)
}

func (a *GroupAgentBuilderAdapter) UpdateAgentConfig(
	ctx context.Context,
	scope tools.Scope,
	patch tools.AgentConfigPatch,
) (tools.AgentConfigUpdateResult, error) {
	if strings.TrimSpace(patch.AgentID) == "" {
		groupID := strings.TrimSpace(patch.GroupID)
		if groupID == "" {
			groupID = strings.TrimSpace(scope.GroupID)
		}
		if groupID != "" {
			supervisor, err := a.supervisorAgentID(ctx, scope, groupID)
			if err != nil {
				return tools.AgentConfigUpdateResult{}, err
			}
			patch.AgentID = supervisor
		}
	}
	if strings.TrimSpace(patch.AgentID) == "" {
		return tools.AgentConfigUpdateResult{}, tools.ErrFailedPrecondition
	}
	return a.config.updateAgentConfig(ctx, scope, patch)
}

func (a *GroupAgentBuilderAdapter) UpdateAgentPrompt(
	ctx context.Context,
	scope tools.Scope,
	groupID, agentID, prompt string,
) (tools.PromptUpdateResult, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return tools.PromptUpdateResult{}, err
	}
	if _, err := groupStore.GetMember(ctx, groupID, agentID); err != nil {
		return tools.PromptUpdateResult{}, mapAgentToolError(err)
	}
	return a.config.updatePrompt(ctx, scope, agentID, prompt, false)
}

func (a *GroupAgentBuilderAdapter) UpdateGroup(
	ctx context.Context,
	scope tools.Scope,
	groupID string,
	config, meta map[string]any,
) (map[string]any, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return nil, err
	}
	current, err := groupStore.Get(ctx, groupID)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	update := store.ChatGroupUpdate{}
	if config != nil {
		merged := make(map[string]any, len(current.Config)+len(config))
		for key, value := range current.Config {
			merged[key] = value
		}
		for key, value := range config {
			merged[key] = value
		}
		update.Config = store.SetOptional(merged)
	}
	if meta != nil {
		if raw, ok := meta["title"]; ok {
			title, _ := raw.(string)
			update.Title = store.SetOptional(&title)
		}
		if raw, ok := meta["description"]; ok {
			description, _ := raw.(string)
			update.Description = store.SetOptional(&description)
		}
		if raw, ok := meta["avatar"]; ok {
			avatar, _ := raw.(string)
			update.Avatar = store.SetOptional(&avatar)
		}
	}
	if !update.Title.Set && !update.Description.Set && !update.Avatar.Set && !update.Config.Set {
		return nil, tools.ErrInvalidInput
	}
	updated, err := groupStore.Update(ctx, groupID, update)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	return chatGroupMap(updated), nil
}

func (a *GroupAgentBuilderAdapter) UpdateGroupPrompt(
	ctx context.Context,
	scope tools.Scope,
	groupID, prompt string,
	streaming bool,
) (tools.PromptUpdateResult, error) {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return tools.PromptUpdateResult{}, err
	}
	updated, err := groupStore.Update(ctx, groupID, store.ChatGroupUpdate{
		Content: store.SetOptional(&prompt),
	})
	if err != nil {
		return tools.PromptUpdateResult{}, mapAgentToolError(err)
	}
	_ = updated
	_ = streaming
	return tools.PromptUpdateResult{AgentID: groupID, NewPrompt: prompt}, nil
}
