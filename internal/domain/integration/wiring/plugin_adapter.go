package wiring

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// PluginAdapter wraps integration/app.PluginService for builtin tools.
type PluginAdapter struct {
	db  *sql.DB
	now func() time.Time
}

// NewPluginAdapter creates the installed-plugin adapter.
func NewPluginAdapter(db *sql.DB, now func() time.Time) *PluginAdapter {
	if now == nil {
		now = time.Now
	}
	return &PluginAdapter{db: db, now: now}
}

func (a *PluginAdapter) service() (*app.PluginService, error) {
	if err := dbReady(a.db); err != nil {
		return nil, err
	}
	return app.NewPluginService(a.db, app.WithPluginClock(a.now)), nil
}

// GetInstalled returns one visible installed plugin.
func (a *PluginAdapter) GetInstalled(
	ctx context.Context,
	scope tools.Scope,
	identifier string,
) (*store.PluginRecord, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.service()
	if err != nil {
		return nil, err
	}
	rec, err := service.GetInstalledPlugin(ctx, actor, identifier)
	if err != nil {
		return nil, mapIntegrationToolError(err)
	}
	return rec, nil
}

// Install upserts one installed plugin in the caller's library.
func (a *PluginAdapter) Install(
	ctx context.Context,
	scope tools.Scope,
	identifier, source string,
) (*store.PluginRecord, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.service()
	if err != nil {
		return nil, err
	}
	var sourceArg *string
	if source != "" {
		sourceArg = &source
	}
	rec, _, err := service.InstallPlugin(ctx, actor, app.InstallPluginInput{
		Identifier: identifier,
		Type:       "plugin",
		Manifest: map[string]any{
			"identifier": identifier,
			"meta":       map[string]any{"title": identifier},
		},
		Source: sourceArg,
	})
	if err != nil {
		return nil, mapIntegrationToolError(err)
	}
	return rec, nil
}

// IsInstalled reports whether one visible installed plugin row exists.
func (a *PluginAdapter) IsInstalled(
	ctx context.Context,
	scope tools.Scope,
	identifier string,
) (bool, error) {
	if _, err := a.GetInstalled(ctx, scope, identifier); err != nil {
		if errors.Is(err, tools.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// EnsureInstalled upserts an installed plugin record when one is absent.
func (a *PluginAdapter) EnsureInstalled(
	ctx context.Context,
	scope tools.Scope,
	identifier, source string,
) error {
	installed, err := a.IsInstalled(ctx, scope, identifier)
	if err != nil {
		return err
	}
	if installed {
		return nil
	}
	_, err = a.Install(ctx, scope, identifier, source)
	return err
}
