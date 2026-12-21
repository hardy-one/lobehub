package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// ConnectorScopeServiceOption customizes a ConnectorScopeService.
type ConnectorScopeServiceOption func(*ConnectorScopeService)

// WithConnectorScopeClock overrides the service clock.
func WithConnectorScopeClock(now func() time.Time) ConnectorScopeServiceOption {
	return func(s *ConnectorScopeService) {
		if now != nil {
			s.now = now
		}
	}
}

// ConnectorScopeService implements agent-aware connector resolution, private
// binding counts, identifier claims and metadata-guarded mutations.
type ConnectorScopeService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewConnectorScopeService creates the connector scope service.
func NewConnectorScopeService(
	db *sql.DB,
	opts ...ConnectorScopeServiceOption,
) *ConnectorScopeService {
	s := &ConnectorScopeService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *ConnectorScopeService) scopeStore(actor Actor) *store.ConnectorScopeStore {
	return store.NewConnectorScopeStore(s.db, store.ConnectorStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

// CountPrivateConnectorBindings counts private workspace connectors serving
// one usable agent.
func (s *ConnectorScopeService) CountPrivateConnectorBindings(
	ctx context.Context,
	actor Actor,
	agentID string,
) (int64, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return 0, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return 0, badRequest("agent id is required")
	}
	scopeStore := s.scopeStore(normalized)
	if err := scopeStore.ValidateAgentUsable(ctx, agentID); err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return 0, notFound("agent not found")
		}
		return 0, mapStoreError("validate agent scope", err)
	}
	count, err := scopeStore.CountPrivateConnectorBindings(ctx, agentID)
	if err != nil {
		return 0, mapStoreError("count private connector bindings", err)
	}
	return count, nil
}

// ListConnectorBaseHolders lists base rows holding one identifier.
func (s *ConnectorScopeService) ListConnectorBaseHolders(
	ctx context.Context,
	actor Actor,
	identifier string,
	visibility *string,
) ([]*store.ConnectorRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(identifier) == "" {
		return nil, badRequest("identifier is required")
	}
	if visibility != nil {
		if err := core.ValidateConnectorVisibility(*visibility); err != nil {
			return nil, validationError(err)
		}
	}
	holders, err := s.scopeStore(normalized).QueryBaseHolders(ctx, identifier, visibility)
	if err != nil {
		return nil, mapStoreError("list connector base holders", err)
	}
	return holders, nil
}

// MoveConnectorToBase moves an agent-owned connector into the base scope.
func (s *ConnectorScopeService) MoveConnectorToBase(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, id)
	if err != nil {
		return nil, err
	}
	result, err := s.scopeStore(normalized).MoveToBaseUnlessIdentifierHeld(
		ctx, connector.ID, connector.Identifier,
	)
	if err != nil {
		return nil, mapStoreError("move connector to base", err)
	}
	if result.Holder != nil {
		return nil, conflict("connector identifier is already held in this scope")
	}
	updated, err := loadVisibleConnector(ctx, s.db, normalized, connector.ID)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// ChangeConnectorVisibility changes one base connector's workspace visibility
// under the identifier claim lock.
func (s *ConnectorScopeService) ChangeConnectorVisibility(
	ctx context.Context,
	actor Actor,
	id, visibility string,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateConnectorVisibility(visibility); err != nil {
		return nil, validationError(err)
	}
	policy, err := connectorMemberPolicy(ctx, s.db, normalized, access)
	if err != nil {
		return nil, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, id)
	if err != nil {
		return nil, err
	}
	if connector.AgentID != nil {
		return nil, failedPrecondition("visibility can only be changed on base connectors")
	}
	if connector.Visibility == visibility {
		return connector, nil
	}
	if !core.CanChangeConnectorVisibilityWithPolicy(
		access.role, normalized.UserID, connector.UserID, visibility, policy,
	) {
		return nil, forbidden("only the member who added this connector can change who it is shared with")
	}
	result, err := s.scopeStore(normalized).ChangeBaseVisibilityUnlessHeld(
		ctx, connector.ID, connector.Identifier, visibility,
	)
	if err != nil {
		return nil, mapStoreError("change connector visibility", err)
	}
	if result.Holder != nil {
		if visibility == core.ConnectorVisibilityPublic {
			return nil, conflict("the workspace already shares this connector identifier")
		}
		return nil, conflict("you already have a private connector with this identifier")
	}
	updated, err := loadVisibleConnector(ctx, s.db, normalized, connector.ID)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// ResolveConnectors resolves at most one connector per identifier for a run.
func (s *ConnectorScopeService) ResolveConnectors(
	ctx context.Context,
	actor Actor,
	target store.ConnectorRunTarget,
	identifiers []string,
) ([]*store.ConnectorRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	target = normalizeConnectorRunTarget(target)
	records, err := s.scopeStore(normalized).ResolveByIdentifiers(ctx, target, identifiers)
	if err != nil {
		return nil, mapStoreError("resolve connectors", err)
	}
	return records, nil
}

// ResolveConnectorToolSets resolves a run's connector rows as tool sets.
func (s *ConnectorScopeService) ResolveConnectorToolSets(
	ctx context.Context,
	actor Actor,
	target store.ConnectorRunTarget,
	identifiers, excludedIdentifiers []string,
) ([]*store.ConnectorToolSetRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	target = normalizeConnectorRunTarget(target)
	records, err := s.scopeStore(normalized).ResolveToolSets(
		ctx, target, identifiers, excludedIdentifiers,
	)
	if err != nil {
		return nil, mapStoreError("resolve connector tool sets", err)
	}
	return records, nil
}

// ListConfigurableConnectors lists the connectors an agent configuration may
// name, without credentials.
func (s *ConnectorScopeService) ListConfigurableConnectors(
	ctx context.Context,
	actor Actor,
	agentID string,
) ([]*store.ConfigurableConnectorRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	records, err := s.scopeStore(normalized).QueryAvailableForAgent(
		ctx, strings.TrimSpace(agentID),
	)
	if err != nil {
		return nil, mapStoreError("list configurable connectors", err)
	}
	return records, nil
}

// UpdateConnectorMetadataIfContains replaces metadata while it still contains
// match and carries no evaluation marker.
func (s *ConnectorScopeService) UpdateConnectorMetadataIfContains(
	ctx context.Context,
	actor Actor,
	id string,
	match, metadata map[string]any,
) (bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	if match == nil {
		return false, badRequest("match metadata is required")
	}
	if metadata == nil {
		return false, badRequest("metadata is required")
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, id)
	if err != nil {
		return false, err
	}
	updated, err := s.scopeStore(normalized).UpdateMetadataIfContains(
		ctx, connector.ID, match, metadata,
	)
	if err != nil {
		return false, mapStoreError("update connector metadata if contains", err)
	}
	return updated, nil
}

// DeleteConnectorIfMetadataContains deletes a connector while its metadata
// still contains match.
func (s *ConnectorScopeService) DeleteConnectorIfMetadataContains(
	ctx context.Context,
	actor Actor,
	id string,
	match map[string]any,
) (bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	if match == nil {
		return false, badRequest("match metadata is required")
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, id)
	if err != nil {
		return false, err
	}
	deleted, err := s.scopeStore(normalized).DeleteIfMetadataContains(
		ctx, connector.ID, match,
	)
	if err != nil {
		return false, mapStoreError("delete connector if metadata contains", err)
	}
	return deleted, nil
}

func normalizeConnectorRunTarget(target store.ConnectorRunTarget) store.ConnectorRunTarget {
	return store.ConnectorRunTarget{
		AgentID: strings.TrimSpace(target.AgentID),
		TopicID: strings.TrimSpace(target.TopicID),
	}
}
