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

// PluginServiceOption customizes a PluginService.
type PluginServiceOption func(*PluginService)

// WithPluginClock overrides the clock used for persisted timestamps.
func WithPluginClock(now func() time.Time) PluginServiceOption {
	return func(s *PluginService) {
		if now != nil {
			s.now = now
		}
	}
}

// ListInstalledPluginsInput filters one scoped installed-plugin listing.
type ListInstalledPluginsInput struct {
	Type   string
	Source string
	Query  string
	Limit  int
	Offset int
}

// InstallPluginInput is the writable payload for installing (upserting) one
// installed plugin. No plugin code is fetched, validated or executed.
type InstallPluginInput struct {
	Identifier   string
	Type         string
	Manifest     map[string]any
	Settings     map[string]any
	CustomParams map[string]any
	Source       *string
}

// UpdateInstalledPluginInput is the partial patch accepted by
// UpdateInstalledPlugin. The server-owned custom_params.composio block is
// never overwritten by client input.
type UpdateInstalledPluginInput struct {
	Manifest     store.Optional[map[string]any]
	Settings     store.Optional[map[string]any]
	CustomParams store.Optional[map[string]any]
}

// PluginService implements installed-plugin metadata persistence over the
// legacy user_installed_plugins table. The marketplace catalog and tag tables
// are not present in the frozen schema and remain an external concern.
type PluginService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewPluginService creates the installed-plugin application service.
func NewPluginService(db *sql.DB, opts ...PluginServiceOption) *PluginService {
	s := &PluginService{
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

func (s *PluginService) store(actor Actor) *store.PluginStore {
	return store.NewPluginStore(s.db, store.PluginStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func mapPluginStoreError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return notFound("installed plugin not found")
	}
	return mapStoreError("installed plugin", err)
}

func sanitizePluginRecord(actor Actor, rec *store.PluginRecord) *store.PluginRecord {
	if rec == nil {
		return nil
	}
	rec.CustomParams = core.SanitizePluginCustomParams(
		rec.CustomParams, actor.UserID, actor.WorkspaceID,
	)
	return rec
}

// ListInstalledPlugins lists visible installed plugins in caller scope after
// validating pagination and optional filters.
func (s *PluginService) ListInstalledPlugins(
	ctx context.Context,
	actor Actor,
	input ListInstalledPluginsInput,
) ([]*store.PluginRecord, int64, int, int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	limit, offset, err := core.ValidateListPagination(input.Limit, input.Offset)
	if err != nil {
		return nil, 0, 0, 0, validationError(err)
	}
	if value := strings.TrimSpace(input.Type); value != "" {
		if err := core.ValidatePluginType(value); err != nil {
			return nil, 0, 0, 0, validationError(err)
		}
	}
	if value := strings.TrimSpace(input.Source); value != "" {
		if len(value) > core.MaxPluginSourceLength {
			return nil, 0, 0, 0, badRequest("source is too long")
		}
	}
	items, total, err := s.store(normalized).List(ctx, store.PluginQuery{
		Type:   input.Type,
		Source: input.Source,
		Query:  input.Query,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, 0, 0, mapPluginStoreError(err)
	}
	for index, rec := range items {
		items[index] = sanitizePluginRecord(normalized, rec)
	}
	return items, total, limit, offset, nil
}

// GetInstalledPlugin returns one visible installed plugin by identifier.
func (s *PluginService) GetInstalledPlugin(
	ctx context.Context,
	actor Actor,
	identifier string,
) (*store.PluginRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := core.ValidatePluginIdentifier(identifier); err != nil {
		return nil, validationError(err)
	}
	rec, err := s.store(normalized).Get(ctx, strings.TrimSpace(identifier))
	if err != nil {
		return nil, mapPluginStoreError(err)
	}
	return sanitizePluginRecord(normalized, rec), nil
}

// InstallPlugin upserts the caller's installed plugin row for identifier.
func (s *PluginService) InstallPlugin(
	ctx context.Context,
	actor Actor,
	input InstallPluginInput,
) (*store.PluginRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	identifier := strings.TrimSpace(input.Identifier)
	if err := core.ValidatePluginIdentifier(identifier); err != nil {
		return nil, false, validationError(err)
	}
	if err := core.ValidatePluginType(input.Type); err != nil {
		return nil, false, validationError(err)
	}
	if err := core.ValidateOptionalPluginSource(input.Source); err != nil {
		return nil, false, validationError(err)
	}
	pluginStore := s.store(normalized)
	var storedCustom map[string]any
	existing, err := pluginStore.Get(ctx, identifier)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, false, mapPluginStoreError(err)
	}
	if existing != nil && existing.UserID == normalized.UserID {
		storedCustom = existing.CustomParams
	}
	mergedCustom := core.MergeServerComposioParams(input.CustomParams, storedCustom)
	rec, created, err := pluginStore.Install(ctx, store.InstallPluginInput{
		Identifier:   identifier,
		Type:         input.Type,
		Manifest:     input.Manifest,
		Settings:     input.Settings,
		CustomParams: mergedCustom,
		Source:       input.Source,
	})
	if err != nil {
		return nil, false, mapPluginStoreError(err)
	}
	return sanitizePluginRecord(normalized, rec), created, nil
}

// UpdateInstalledPlugin patches one visible plugin row. Workspace rows created
// by another member are manageable only by their creator or a workspace owner.
func (s *PluginService) UpdateInstalledPlugin(
	ctx context.Context,
	actor Actor,
	identifier string,
	input UpdateInstalledPluginInput,
) (*store.PluginRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	identifier = strings.TrimSpace(identifier)
	if err := core.ValidatePluginIdentifier(identifier); err != nil {
		return nil, validationError(err)
	}
	pluginStore := s.store(normalized)
	target, err := pluginStore.Get(ctx, identifier)
	if err != nil {
		return nil, mapPluginStoreError(err)
	}
	if access.workspace && !core.CanManageInstalledPlugin(
		access.role, normalized.UserID, target.UserID,
	) {
		return nil, forbidden("only the creator or a workspace owner can modify this installed plugin")
	}
	patch := store.PluginUpdate{
		Manifest: input.Manifest,
		Settings: input.Settings,
	}
	if input.CustomParams.Set {
		merged := core.MergeServerComposioParams(input.CustomParams.Value, target.CustomParams)
		if merged == nil {
			patch.CustomParams = store.ClearOptional[map[string]any]()
		} else {
			patch.CustomParams = store.SetOptional(merged)
		}
	}
	rec, err := pluginStore.Update(ctx, target.UserID, identifier, patch)
	if err != nil {
		return nil, mapPluginStoreError(err)
	}
	return sanitizePluginRecord(normalized, rec), nil
}

// SetInstalledPluginEnabled merges settings.enabled for one visible plugin.
func (s *PluginService) SetInstalledPluginEnabled(
	ctx context.Context,
	actor Actor,
	identifier string,
	enabled bool,
) (*store.PluginRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	identifier = strings.TrimSpace(identifier)
	if err := core.ValidatePluginIdentifier(identifier); err != nil {
		return nil, validationError(err)
	}
	pluginStore := s.store(normalized)
	target, err := pluginStore.Get(ctx, identifier)
	if err != nil {
		return nil, mapPluginStoreError(err)
	}
	if access.workspace && !core.CanManageInstalledPlugin(
		access.role, normalized.UserID, target.UserID,
	) {
		return nil, forbidden("only the creator or a workspace owner can modify this installed plugin")
	}
	rec, err := pluginStore.Update(ctx, target.UserID, identifier, store.PluginUpdate{
		Settings: store.SetOptional(core.SetPluginEnabled(target.Settings, enabled)),
	})
	if err != nil {
		return nil, mapPluginStoreError(err)
	}
	return sanitizePluginRecord(normalized, rec), nil
}

// UninstallPlugin removes the caller's own visible plugin row, or every visible
// workspace row for a workspace owner. Missing rows report deleted=false.
func (s *PluginService) UninstallPlugin(
	ctx context.Context,
	actor Actor,
	identifier string,
) (bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	identifier = strings.TrimSpace(identifier)
	if err := core.ValidatePluginIdentifier(identifier); err != nil {
		return false, validationError(err)
	}
	pluginStore := s.store(normalized)
	if access.workspace && access.role == core.WorkspaceRoleOwner {
		removed, err := pluginStore.Delete(ctx, identifier, nil)
		if err != nil {
			return false, mapPluginStoreError(err)
		}
		return removed > 0, nil
	}
	target, err := pluginStore.Get(ctx, identifier)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, mapPluginStoreError(err)
	}
	if access.workspace && !core.CanManageInstalledPlugin(
		access.role, normalized.UserID, target.UserID,
	) {
		return false, forbidden("only the creator or a workspace owner can remove this installed plugin")
	}
	removed, err := pluginStore.Delete(ctx, identifier, &normalized.UserID)
	if err != nil {
		return false, mapPluginStoreError(err)
	}
	return removed > 0, nil
}
