package app

import (
	"context"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// ConnectorManagePolicy is the caller's standing under the workspace
// connector member-manage policy.
type ConnectorManagePolicy struct {
	MemberManage  string
	CanEditPolicy bool
	CanManage     bool
}

func (s *ConnectorService) requireConnectorCredentialManager(
	access scopeAccess,
	actor Actor,
	target *store.ConnectorRecord,
	policy string,
) error {
	if !core.CanManageConnectorCredentialsWithPolicy(
		access.role, actor.UserID, target.UserID, target.Visibility, policy,
	) {
		return forbidden("Only the member who added this connector can perform this operation")
	}
	return nil
}

func (s *ConnectorService) editableAgent(
	ctx context.Context,
	connStore *store.ConnectorStore,
	agentID string,
) (string, error) {
	if strings.TrimSpace(agentID) == "" {
		return "", badRequest("agentId is required")
	}
	visibility, owned, err := connStore.AgentOwned(ctx, agentID)
	if err != nil {
		return "", mapStoreError("validate agent for connector", err)
	}
	if !owned {
		return "", forbidden("Agent not found or not editable")
	}
	return visibility, nil
}

func (s *ConnectorService) visibleConnectorAny(
	ctx context.Context,
	connStore *store.ConnectorStore,
	id string,
) (*store.ConnectorRecord, error) {
	rec, err := connStore.GetVisibleAny(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("Connector not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector", err)
	}
	return rec, nil
}

func (s *ConnectorService) assertConnectorAgentSlotFree(
	ctx context.Context,
	connStore *store.ConnectorStore,
	target *store.ConnectorRecord,
	agentID string,
) error {
	existing, err := connStore.FindScopedByIdentifier(ctx, target.Identifier, &agentID, nil)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return mapStoreError("find connector agent slot", err)
	}
	if existing != nil && existing.ID != target.ID {
		return conflict(`Agent already has a "` + target.Identifier + `" connector`)
	}
	return nil
}

func (s *ConnectorService) assertPrivateConnectorTarget(
	actor Actor,
	connector *store.ConnectorRecord,
	agentVisibility string,
) error {
	if !core.CanBindPrivateConnectorTarget(
		actor.UserID, connector.UserID, connector.Visibility, agentVisibility,
	) {
		return forbidden("A private connector can only be used by your own private agents")
	}
	return nil
}

// BindConnectorAgent transfers one visible connector into an editable agent's
// scope.
func (s *ConnectorService) BindConnectorAgent(
	ctx context.Context,
	actor Actor,
	connectorID, agentID string,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return nil, err
	}
	connStore := s.connectorStore(normalized)
	agentVisibility, err := s.editableAgent(ctx, connStore, agentID)
	if err != nil {
		return nil, err
	}
	connector, err := s.visibleConnectorAny(ctx, connStore, connectorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireConnectorCredentialManager(access, normalized, connector, policy); err != nil {
		return nil, err
	}
	if err := s.assertPrivateConnectorTarget(normalized, connector, agentVisibility); err != nil {
		return nil, err
	}
	if err := s.assertConnectorAgentSlotFree(ctx, connStore, connector, agentID); err != nil {
		return nil, err
	}
	trimmedAgent := strings.TrimSpace(agentID)
	updated, err := connStore.UpdateAgentBinding(ctx, connector.ID, &trimmedAgent)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("Connector not found")
	}
	if err != nil {
		return nil, mapStoreError("bind connector to agent", err)
	}
	return updated, nil
}

// UnbindConnectorAgent returns an agent-owned connector to the base scope when
// its visibility slot is free.
func (s *ConnectorService) UnbindConnectorAgent(
	ctx context.Context,
	actor Actor,
	connectorID string,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return nil, err
	}
	connStore := s.connectorStore(normalized)
	connector, err := s.visibleConnectorAny(ctx, connStore, connectorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireConnectorCredentialManager(access, normalized, connector, policy); err != nil {
		return nil, err
	}
	if connector.AgentID == nil {
		return connector, nil
	}
	scopeStore := store.NewConnectorScopeStore(s.db, store.ConnectorStoreOptions{
		UserID:      normalized.UserID,
		WorkspaceID: workspaceIDPtr(normalized.WorkspaceID),
		Clock:       s.now,
	})
	result, err := scopeStore.MoveToBaseUnlessIdentifierHeld(
		ctx, connector.ID, connector.Identifier,
	)
	if err != nil {
		return nil, mapStoreError("unbind connector from agent", err)
	}
	if result.Holder != nil {
		return nil, conflict(`A personal "` + connector.Identifier + `" connector already exists; delete the agent connector instead`)
	}
	return s.visibleConnectorAny(ctx, connStore, connector.ID)
}

// CopyConnectorToAgent clones one visible connector and its tools into a new
// agent-owned row.
func (s *ConnectorService) CopyConnectorToAgent(
	ctx context.Context,
	actor Actor,
	connectorID, agentID string,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return nil, err
	}
	connStore := s.connectorStore(normalized)
	agentVisibility, err := s.editableAgent(ctx, connStore, agentID)
	if err != nil {
		return nil, err
	}
	source, err := s.visibleConnectorAny(ctx, connStore, connectorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireConnectorCredentialManager(access, normalized, source, policy); err != nil {
		return nil, err
	}
	if err := s.assertPrivateConnectorTarget(normalized, source, agentVisibility); err != nil {
		return nil, err
	}
	if err := s.assertConnectorAgentSlotFree(ctx, connStore, source, agentID); err != nil {
		return nil, err
	}
	created, err := connStore.CopyConnectorToAgent(ctx, source.ID, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("Connector not found")
	}
	if err != nil {
		return nil, mapStoreError("copy connector to agent", err)
	}
	return created, nil
}

// MountConnectorToAgent reference-locks one base connector onto an agent.
func (s *ConnectorService) MountConnectorToAgent(
	ctx context.Context,
	actor Actor,
	connectorID, agentID string,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return nil, err
	}
	connStore := s.connectorStore(normalized)
	agentVisibility, err := s.editableAgent(ctx, connStore, agentID)
	if err != nil {
		return nil, err
	}
	connector, err := s.visibleConnectorAny(ctx, connStore, connectorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireConnectorCredentialManager(access, normalized, connector, policy); err != nil {
		return nil, err
	}
	if err := s.assertPrivateConnectorTarget(normalized, connector, agentVisibility); err != nil {
		return nil, err
	}
	if connector.AgentID != nil {
		return nil, badRequest("Only a user connector can be mounted (this one is already agent-owned)")
	}
	if connector.Metadata != nil {
		if lockedBy, ok := connector.Metadata["mountedByAgentId"].(string); ok &&
			lockedBy != "" && lockedBy != strings.TrimSpace(agentID) {
			return nil, conflict("Connector is already mounted by another agent")
		}
	}
	if err := s.assertConnectorAgentSlotFree(ctx, connStore, connector, agentID); err != nil {
		return nil, err
	}
	updated, err := connStore.UpdateMountedByAgent(ctx, connector.ID, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("Connector not found")
	}
	if err != nil {
		return nil, mapStoreError("mount connector to agent", err)
	}
	return updated, nil
}

// UnmountConnectorFromAgent clears a connector's mountedByAgentId lock.
func (s *ConnectorService) UnmountConnectorFromAgent(
	ctx context.Context,
	actor Actor,
	connectorID string,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return nil, err
	}
	connStore := s.connectorStore(normalized)
	connector, err := s.visibleConnectorAny(ctx, connStore, connectorID)
	if err != nil {
		return nil, err
	}
	if err := s.requireConnectorCredentialManager(access, normalized, connector, policy); err != nil {
		return nil, err
	}
	updated, err := connStore.ClearMountedByAgent(ctx, connector.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("Connector not found")
	}
	if err != nil {
		return nil, mapStoreError("unmount connector from agent", err)
	}
	return updated, nil
}

// GetConnectorManagePolicy returns the caller's standing under the workspace
// connector member-manage policy.
func (s *ConnectorService) GetConnectorManagePolicy(
	ctx context.Context,
	actor Actor,
) (*ConnectorManagePolicy, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	policy := core.ConnectorMemberManageAllMembers
	if access.workspace {
		policy, err = s.connectorPolicy(ctx, normalized, access)
		if err != nil {
			return nil, err
		}
	}
	return &ConnectorManagePolicy{
		MemberManage:  policy,
		CanEditPolicy: access.workspace && (access.role == core.WorkspaceRoleOwner || access.role == core.WorkspaceRoleAdmin),
		CanManage:     !access.workspace || core.CanManageWorkspaceConnectors(access.role, policy),
	}, nil
}

// UpdateConnectorManagePolicy updates the workspace connector member-manage
// policy and records it in the workspace audit log.
func (s *ConnectorService) UpdateConnectorManagePolicy(
	ctx context.Context,
	actor Actor,
	value string,
) (*ConnectorManagePolicy, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if !access.workspace {
		return nil, badRequest("Connector policy applies to workspaces only")
	}
	if access.role != core.WorkspaceRoleOwner && access.role != core.WorkspaceRoleAdmin {
		return nil, forbidden("Only workspace owners and admins can change connectors in this workspace")
	}
	if err := core.ValidateConnectorMemberManage(value); err != nil {
		return nil, validationError(err)
	}
	previous, err := store.UpdateConnectorMemberManage(
		ctx, s.db, normalized.WorkspaceID, value, s.now(),
	)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("workspace not found")
	}
	if err != nil {
		return nil, mapStoreError("update connector member manage policy", err)
	}
	resourceType := "workspace"
	resourceID := normalized.WorkspaceID
	if err := store.AppendWorkspaceAudit(ctx, s.db, store.WorkspaceAuditInput{
		WorkspaceID:  normalized.WorkspaceID,
		UserID:       normalized.UserID,
		Action:       "security.policy_updated",
		ResourceType: &resourceType,
		ResourceID:   &resourceID,
		Metadata: map[string]any{
			"policy":   "connector.member_manage",
			"previous": previous,
			"value":    value,
		},
	}, s.now); err != nil {
		return nil, mapStoreError("append connector policy audit log", err)
	}
	return &ConnectorManagePolicy{
		MemberManage:  value,
		CanEditPolicy: true,
		CanManage:     core.CanManageWorkspaceConnectors(access.role, value),
	}, nil
}
