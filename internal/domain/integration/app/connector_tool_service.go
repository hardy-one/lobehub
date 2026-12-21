package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// ConnectorToolServiceOption customizes a ConnectorToolService.
type ConnectorToolServiceOption func(*ConnectorToolService)

// WithConnectorToolClock overrides the clock used for tool timestamps.
func WithConnectorToolClock(now func() time.Time) ConnectorToolServiceOption {
	return func(s *ConnectorToolService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithConnectorToolElicitationService injects the MCP elicitation state machine.
// It defaults to an in-memory service; production wires a persistent store.
func WithConnectorToolElicitationService(
	service *mcp.ElicitationService,
) ConnectorToolServiceOption {
	return func(s *ConnectorToolService) {
		if service != nil {
			s.elicitation = service
		}
	}
}

// WithConnectorToolElicitationTimeout bounds how long a remote MCP
// input_required suspension remains pending before expiring. Non-positive
// values keep the default five minutes.
func WithConnectorToolElicitationTimeout(timeout time.Duration) ConnectorToolServiceOption {
	return func(s *ConnectorToolService) {
		if timeout > 0 {
			s.elicitationTimeout = timeout
		}
	}
}

// SyncConnectorToolInput is one manifest-synced tool definition.
type SyncConnectorToolInput struct {
	ToolName          string
	DisplayName       *string
	Description       *string
	InputSchema       map[string]any
	OutputSchema      map[string]any
	CRUDType          string
	DefaultPermission *string
	RenderConfig      map[string]any
	Metadata          map[string]any
}

// ConnectorToolService implements user_connector_tools metadata operations
// and remote MCP tool sync/call over configured HTTP connectors.
type ConnectorToolService struct {
	db                 *sql.DB
	members            *store.MembershipStore
	cipher             integration.SecretCipher
	ssrfConfig         *ssrf.Config
	mcpTimeout         time.Duration
	elicitation        *mcp.ElicitationService
	elicitationTimeout time.Duration
	now                func() time.Time
}

// NewConnectorToolService creates the connector tool service.
func NewConnectorToolService(
	db *sql.DB,
	opts ...ConnectorToolServiceOption,
) *ConnectorToolService {
	s := &ConnectorToolService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.elicitationTimeout <= 0 {
		s.elicitationTimeout = mcp.DefaultElicitationTimeout
	}
	if s.elicitation == nil {
		s.elicitation = mcp.NewElicitationService(mcp.ElicitationServiceOptions{
			Now:            s.now,
			DefaultTimeout: s.elicitationTimeout,
		})
	}
	return s
}

func (s *ConnectorToolService) toolStore(actor Actor) *store.ConnectorToolStore {
	return store.NewConnectorToolStore(s.db, store.ConnectorToolStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *ConnectorToolService) scopeStore(actor Actor) *store.ConnectorScopeStore {
	return store.NewConnectorScopeStore(s.db, store.ConnectorStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func validateSyncConnectorTool(input SyncConnectorToolInput) error {
	if err := core.ValidateConnectorToolName(input.ToolName); err != nil {
		return validationError(err)
	}
	if err := core.ValidateConnectorToolDisplayName(input.DisplayName); err != nil {
		return validationError(err)
	}
	if err := core.ValidateConnectorToolCRUDType(input.CRUDType); err != nil {
		return validationError(err)
	}
	if input.DefaultPermission != nil {
		if err := core.ValidateConnectorToolPermission(*input.DefaultPermission); err != nil {
			return validationError(err)
		}
	}
	return nil
}

// ListConnectorTools lists one visible connector's tools.
func (s *ConnectorToolService) ListConnectorTools(
	ctx context.Context,
	actor Actor,
	connectorID string,
	includeUnavailable bool,
) ([]*store.ConnectorToolRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	connector, err := loadVisibleConnector(ctx, s.db, normalized, connectorID)
	if err != nil {
		return nil, err
	}
	items, err := s.toolStore(normalized).ListByConnector(ctx, connector.ID, includeUnavailable)
	if err != nil {
		return nil, mapStoreError("list connector tools", err)
	}
	return items, nil
}

// QueryConnectorTools lists tools of several visible connectors.
func (s *ConnectorToolService) QueryConnectorTools(
	ctx context.Context,
	actor Actor,
	connectorIDs []string,
	includeDisabled, includeUnavailable bool,
) ([]*store.ConnectorToolRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if len(connectorIDs) == 0 {
		return []*store.ConnectorToolRecord{}, nil
	}
	items, err := s.toolStore(normalized).QueryByConnectorIDs(
		ctx, connectorIDs, includeDisabled, includeUnavailable,
	)
	if err != nil {
		return nil, mapStoreError("query connector tools", err)
	}
	return items, nil
}

// GetConnectorTool looks up one visible tool by id or tool name.
func (s *ConnectorToolService) GetConnectorTool(
	ctx context.Context,
	actor Actor,
	id, toolName, connectorID *string,
) (*store.ConnectorToolRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	hasID := id != nil && strings.TrimSpace(*id) != ""
	hasName := toolName != nil && strings.TrimSpace(*toolName) != ""
	if hasID == hasName {
		return nil, badRequest("provide exactly one of id or toolName")
	}
	tools := s.toolStore(normalized)
	if hasID {
		record, err := tools.FindByID(ctx, *id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("connector tool not found")
		}
		if err != nil {
			return nil, mapStoreError("get connector tool", err)
		}
		return record, nil
	}
	record, err := tools.FindByToolName(ctx, *toolName, connectorID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector tool not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector tool", err)
	}
	return record, nil
}

// SyncConnectorTools upserts or replaces one connector's tool catalog.
func (s *ConnectorToolService) SyncConnectorTools(
	ctx context.Context,
	actor Actor,
	connectorID string,
	inputs []SyncConnectorToolInput,
	replaceCatalog bool,
) (int, []*store.ConnectorToolRecord, *store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return 0, nil, nil, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return 0, nil, nil, err
	}
	return s.syncToolCatalog(ctx, normalized, connector, inputs, replaceCatalog)
}

// syncToolCatalog validates manifest tool inputs, writes them through the
// connector's own scope, marks the connector connected and returns the
// visible catalog.
func (s *ConnectorToolService) syncToolCatalog(
	ctx context.Context,
	actor Actor,
	connector *store.ConnectorRecord,
	inputs []SyncConnectorToolInput,
	replaceCatalog bool,
) (int, []*store.ConnectorToolRecord, *store.ConnectorRecord, error) {
	storeInputs := make([]store.ConnectorToolInput, 0, len(inputs))
	for _, input := range inputs {
		if err := validateSyncConnectorTool(input); err != nil {
			return 0, nil, nil, err
		}
		storeInputs = append(storeInputs, store.ConnectorToolInput{
			ToolName:          input.ToolName,
			DisplayName:       input.DisplayName,
			Description:       input.Description,
			InputSchema:       input.InputSchema,
			OutputSchema:      input.OutputSchema,
			CRUDType:          input.CRUDType,
			DefaultPermission: input.DefaultPermission,
			RenderConfig:      input.RenderConfig,
			Metadata:          input.Metadata,
		})
	}
	tools := s.toolStoreForConnector(actor, connector)
	if replaceCatalog {
		if err := tools.ReplaceCatalog(ctx, connector.ID, storeInputs); err != nil {
			return 0, nil, nil, mapStoreError("sync connector tools", err)
		}
	} else {
		if err := tools.UpsertMany(ctx, connector.ID, storeInputs); err != nil {
			return 0, nil, nil, mapStoreError("sync connector tools", err)
		}
	}
	updated, err := s.scopeStoreForConnector(actor, connector).UpdateVisibleStatus(
		ctx, connector.ID, core.ConnectorStatusConnected,
	)
	if err != nil {
		return 0, nil, nil, mapStoreError("mark connector connected", err)
	}
	items, err := tools.ListByConnector(ctx, connector.ID, false)
	if err != nil {
		return 0, nil, nil, mapStoreError("list connector tools after sync", err)
	}
	return len(inputs), items, updated, nil
}

// DeleteConnectorToolsNotIn prunes a connector's tools to keepToolNames.
func (s *ConnectorToolService) DeleteConnectorToolsNotIn(
	ctx context.Context,
	actor Actor,
	connectorID string,
	keepToolNames []string,
) (int64, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return 0, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return 0, err
	}
	deleted, err := s.toolStore(normalized).DeleteToolsNotIn(
		ctx, connector.ID, keepToolNames,
	)
	if err != nil {
		return 0, mapStoreError("delete connector tools", err)
	}
	return deleted, nil
}

// UpdateConnectorToolPermission updates one visible tool's permission.
func (s *ConnectorToolService) UpdateConnectorToolPermission(
	ctx context.Context,
	actor Actor,
	toolID, permission string,
) (*store.ConnectorToolRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateConnectorToolPermission(permission); err != nil {
		return nil, validationError(err)
	}
	tools := s.toolStore(normalized)
	tool, err := tools.FindByID(ctx, toolID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector tool not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector tool", err)
	}
	if _, err := loadMaintainableConnector(
		ctx, s.db, normalized, access, tool.UserConnectorID,
	); err != nil {
		return nil, err
	}
	affected, err := tools.UpdatePermission(ctx, tool.ID, permission)
	if err != nil {
		return nil, mapStoreError("update connector tool permission", err)
	}
	if affected == 0 {
		return nil, notFound("connector tool not found")
	}
	updated, err := tools.FindByID(ctx, tool.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector tool not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector tool", err)
	}
	return updated, nil
}

// ResetConnectorToolPermissions resets every available tool to auto.
func (s *ConnectorToolService) ResetConnectorToolPermissions(
	ctx context.Context,
	actor Actor,
	connectorID string,
) (int64, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return 0, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return 0, err
	}
	count, err := s.toolStore(normalized).ResetPermissions(ctx, connector.ID)
	if err != nil {
		return 0, mapStoreError("reset connector tool permissions", err)
	}
	return count, nil
}
