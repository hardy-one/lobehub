package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func boolPointer(value bool) *bool { return &value }

// assertCanManageTrashedAgents applies the recycle-bin manageability guard:
// in workspace scope a non-manager member may only restore or purge agents
// they deleted themselves (trash_items.deleted_by_user_id); owners and admins
// manage every visible public root, while private roots stay invisible to
// them through the store scope filter. Legacy roots without a registry row
// fall back to the creator-or-manager authority.
func (s *AgentService) assertCanManageTrashedAgents(
	ctx context.Context,
	agentStore *store.AgentStore,
	access scopeAccess,
	actorUserID string,
	records []*store.AgentRecord,
	action string,
) error {
	if !access.workspace || core.CanManageTrash(access.role) || len(records) == 0 {
		return nil
	}
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	deletedBy, err := agentStore.TrashRootDeletedBy(ctx, ids)
	if err != nil {
		return mapStoreError("read trash deletion attribution", err)
	}
	for _, record := range records {
		if deleter, ok := deletedBy[record.ID]; ok {
			if deleter == actorUserID {
				continue
			}
			return forbidden("only the member who deleted this agent or a workspace owner/admin can " + action + " it")
		}
		if !core.CanEditAgent(access.role, actorUserID, record.UserID) {
			return forbidden("only the agent creator or a workspace owner/admin can " + action + " this agent")
		}
	}
	return nil
}

func stringPointer(value string) *string { return &value }

func copyStringSlice(values []string) []string {
	if values == nil {
		return nil
	}
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}

func (s *AgentService) workspacePrimaryOwner(ctx context.Context, workspaceID string) (string, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return "", nil
	}
	var owner sql.NullString
	err := s.db.QueryRowContext(ctx,
		"SELECT primary_owner_id FROM workspaces WHERE id = $1", workspaceID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapStoreError("read workspace primary owner", err)
	}
	if !owner.Valid {
		return "", nil
	}
	return owner.String, nil
}

func normalizeTargetWorkspace(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func (s *AgentService) validateTargetWorkspaceAccess(
	ctx context.Context,
	normalized Actor,
	targetWorkspace string,
) error {
	if targetWorkspace == "" {
		return nil
	}
	role, err := s.members.ActiveRole(ctx, targetWorkspace, normalized.UserID)
	if err != nil {
		if errors.Is(err, store.ErrNotMember) {
			return forbidden("no write access to target workspace")
		}
		return mapStoreError("resolve target workspace role", err)
	}
	if !core.CanWriteWorkspace(role) {
		return forbidden("no write access to target workspace")
	}
	return nil
}

// TransferAgent moves one live visible agent to another scope.
func (s *AgentService) TransferAgent(
	ctx context.Context,
	actor Actor,
	agentID string,
	targetWorkspaceID *string,
	targetVisibility string,
) (*store.AgentRecord, error) {
	results, err := s.TransferAgents(ctx, actor, []string{agentID}, targetWorkspaceID, targetVisibility)
	if err != nil {
		return nil, err
	}
	return results[0].Agent, nil
}

// TransferAgents moves live visible agents to the target workspace (or the
// caller's personal scope when targetWorkspaceID is blank). In workspace scope
// only the creator or the workspace primary owner for a shared row may move it;
// the target workspace requires active non-viewer membership.
func (s *AgentService) TransferAgents(
	ctx context.Context,
	actor Actor,
	agentIDs []string,
	targetWorkspaceID *string,
	targetVisibility string,
) ([]store.TransferAgentResult, error) {
	ids, err := core.ValidateTransferIDs(agentIDs)
	if err != nil {
		return nil, validationError(err)
	}
	if targetVisibility != "" {
		if err := core.ValidateAgentVisibility(targetVisibility); err != nil {
			return nil, validationError(err)
		}
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:update"); err != nil {
		return nil, err
	}
	sourceWorkspace := ""
	if access.workspace {
		sourceWorkspace = normalized.WorkspaceID
	}

	primaryOwnerID, err := s.workspacePrimaryOwner(ctx, sourceWorkspace)
	if err != nil {
		return nil, err
	}
	isPrimaryOwner := sourceWorkspace != "" && primaryOwnerID == normalized.UserID

	agentStore := s.agentStore(normalized)
	current := make([]*store.AgentRecord, len(ids))
	for index, id := range ids {
		record, getErr := agentStore.GetByID(ctx, id)
		if errors.Is(getErr, store.ErrNotFound) {
			return nil, notFound("agent not found")
		}
		if getErr != nil {
			return nil, mapStoreError("get agent", getErr)
		}
		if !core.CanTransferAgent(normalized.UserID, record.UserID, record.Visibility, isPrimaryOwner) {
			return nil, forbidden("only the agent creator or workspace primary owner can transfer this agent")
		}
		current[index] = record
	}
	targetWorkspace := normalizeTargetWorkspace(targetWorkspaceID)
	if targetWorkspace == sourceWorkspace {
		if targetWorkspace == "" {
			return nil, badRequest("cannot transfer agent to the same scope")
		}
		return nil, badRequest("cannot transfer agent to the same workspace")
	}
	if err := s.validateTargetWorkspaceAccess(ctx, normalized, targetWorkspace); err != nil {
		return nil, err
	}

	var targetWorkspacePtr *string
	if targetWorkspace != "" {
		targetWorkspacePtr = stringPointer(targetWorkspace)
	}
	results, err := agentStore.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs:             ids,
		TargetWorkspaceID:    targetWorkspacePtr,
		TargetUserID:         normalized.UserID,
		TargetVisibility:     targetVisibility,
		RejectForeignContent: access.workspace && !isPrimaryOwner,
	})
	if err != nil {
		return nil, mapStoreError("transfer agents", err)
	}
	return results, nil
}

// DuplicateAgent copies one visible live agent configuration into a fresh
// caller-owned row. The copy always receives a new id and random slug; in
// workspace scope a team pin is cleared.
func (s *AgentService) DuplicateAgent(
	ctx context.Context,
	actor Actor,
	agentID string,
	newTitle *string,
) (*store.AgentRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:fork"); err != nil {
		return nil, err
	}
	agentStore := s.agentStore(normalized)
	source, err := agentStore.GetByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent", err)
	}

	generatedID, err := generateAgentID()
	if err != nil {
		return nil, internalError("generate agent id", err)
	}
	generatedSlug, err := generateAgentSlug()
	if err != nil {
		return nil, internalError("generate agent slug", err)
	}
	title := core.CopyAgentTitle(source.Title, newTitle)
	if err := core.ValidateAgentTitle(&title); err != nil {
		return nil, validationError(err)
	}
	agencyConfig := source.AgencyConfig
	if access.workspace && agencyConfig != nil {
		agencyConfig, err = agentStore.SanitizeAgencyConfig(ctx, agencyConfig)
		if err != nil {
			return nil, mapStoreError("sanitize agency config", err)
		}
	}
	pinned := source.Pinned
	if access.workspace {
		pinned = boolPointer(false)
	}
	input := store.CreateAgentInput{
		ID:               generatedID,
		Slug:             stringPointer(generatedSlug),
		Title:            stringPointer(title),
		Description:      source.Description,
		Tags:             copyStringSlice(source.Tags),
		Avatar:           source.Avatar,
		BackgroundColor:  source.BackgroundColor,
		Plugins:          source.Plugins,
		ChatConfig:       source.ChatConfig,
		FewShots:         source.FewShots,
		Model:            source.Model,
		Params:           source.Params,
		Provider:         source.Provider,
		SystemRole:       source.SystemRole,
		TTS:              source.TTS,
		OpeningMessage:   source.OpeningMessage,
		OpeningQuestions: copyStringSlice(source.OpeningQuestions),
		Virtual:          false,
		Pinned:           pinned,
		SessionGroupID:   source.SessionGroupID,
		AgencyConfig:     agencyConfig,
		Visibility:       source.Visibility,
	}
	rec, err := agentStore.Create(ctx, input)
	if err != nil {
		return nil, mapStoreError("duplicate agent", err)
	}
	if access.workspace && rec.Visibility != core.AgentVisibilityPrivate {
		if err := agentStore.UpsertGeneralAccess(
			ctx, "agent", rec.ID, "edit", normalized.UserID,
		); err != nil {
			return nil, mapStoreError("set duplicated agent permission", err)
		}
	}
	return rec, nil
}

// DeleteAgents moves several live visible agents to the recycle bin
// atomically, applying the same builtin and authority guards as DeleteAgent.
func (s *AgentService) DeleteAgents(
	ctx context.Context,
	actor Actor,
	agentIDs []string,
) ([]*store.AgentRecord, error) {
	ids, err := core.ValidateTransferIDs(agentIDs)
	if err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:delete"); err != nil {
		return nil, err
	}
	agentStore := s.agentStore(normalized)
	for _, id := range ids {
		current, getErr := agentStore.GetByID(ctx, id)
		if errors.Is(getErr, store.ErrNotFound) {
			return nil, notFound("agent not found")
		}
		if getErr != nil {
			return nil, mapStoreError("get agent", getErr)
		}
		if current.Slug != nil && core.IsBuiltinAgentSlug(*current.Slug) {
			return nil, forbidden("builtin agents cannot be deleted")
		}
		if !core.CanDeleteAgent(access.role, normalized.UserID, current.UserID) {
			return nil, forbidden("only the agent creator or a workspace owner/admin can delete this agent")
		}
	}
	records, err := agentStore.TrashAgents(ctx, ids)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("agent not found")
		}
		return nil, mapStoreError("delete agents", err)
	}
	return records, nil
}

// PurgeAgent permanently deletes one trashed visible agent and its cascade.
func (s *AgentService) PurgeAgent(ctx context.Context, actor Actor, agentID string) (string, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return "", validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return "", err
	}
	if err := s.requireCapability(ctx, normalized, "agent:delete"); err != nil {
		return "", err
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetTrashedByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return "", notFound("trashed agent not found")
	}
	if err != nil {
		return "", mapStoreError("get trashed agent", err)
	}
	if err := s.assertCanManageTrashedAgents(
		ctx, agentStore, access, normalized.UserID, []*store.AgentRecord{current}, "purge",
	); err != nil {
		return "", err
	}
	purged, err := agentStore.PurgeAgents(ctx, []string{agentID})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", notFound("trashed agent not found")
		}
		return "", mapStoreError("purge agent", err)
	}
	return purged[0], nil
}

// PurgeAgents permanently deletes trashed visible agents atomically.
func (s *AgentService) PurgeAgents(
	ctx context.Context,
	actor Actor,
	agentIDs []string,
) ([]string, error) {
	ids, err := core.ValidateTransferIDs(agentIDs)
	if err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:delete"); err != nil {
		return nil, err
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetTrashedByIDs(ctx, ids)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("trashed agent not found")
	}
	if err != nil {
		return nil, mapStoreError("get trashed agents", err)
	}
	if err := s.assertCanManageTrashedAgents(
		ctx, agentStore, access, normalized.UserID, current, "purge",
	); err != nil {
		return nil, err
	}
	purged, err := agentStore.PurgeAgents(ctx, ids)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("trashed agent not found")
		}
		return nil, mapStoreError("purge agents", err)
	}
	return purged, nil
}

// EmptyAgentTrash purges every trashed agent visible in the caller's recycle
// bin. Workspace members empty only their own deletions; owners and admins
// empty the whole visible bin.
func (s *AgentService) EmptyAgentTrash(ctx context.Context, actor Actor) ([]string, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:delete"); err != nil {
		return nil, err
	}
	deletedBy := ""
	if access.workspace && !core.CanManageTrash(access.role) {
		deletedBy = normalized.UserID
	}
	purged, err := s.agentStore(normalized).EmptyTrash(ctx, deletedBy)
	if err != nil {
		return nil, mapStoreError("empty agent trash", err)
	}
	return purged, nil
}
