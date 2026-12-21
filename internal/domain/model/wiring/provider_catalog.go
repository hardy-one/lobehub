// Package wiring holds adapters that bind model-domain persistence to
// integration tool ports.
package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const maxCatalogModels = 20

// ProviderModel is one enabled chat model of an enabled provider.
type ProviderModel struct {
	ID          string
	Name        string
	Description string
	Abilities   map[string]any
}

// Provider is one enabled provider with up to the catalog model budget.
type Provider struct {
	ID     string
	Name   string
	Models []ProviderModel
}

// ProviderCatalog reads enabled providers and chat models from the frozen
// ai_providers / ai_models tables in the caller's personal or workspace scope.
type ProviderCatalog struct {
	db          *sql.DB
	userID      string
	workspaceID string
}

// NewProviderCatalog creates a per-request provider catalog reader.
func NewProviderCatalog(db *sql.DB, userID, workspaceID string) *ProviderCatalog {
	return &ProviderCatalog{
		db:          db,
		userID:      strings.TrimSpace(userID),
		workspaceID: strings.TrimSpace(workspaceID),
	}
}

func (c *ProviderCatalog) scopeCondition(userCol, workspaceCol string, args *[]any) string {
	if c.workspaceID == "" {
		*args = append(*args, c.userID)
		return fmt.Sprintf("AND %s = $%d AND %s IS NULL", userCol, len(*args), workspaceCol)
	}
	*args = append(*args, c.workspaceID)
	return fmt.Sprintf("AND %s = $%d", workspaceCol, len(*args))
}

// AvailableProviders lists enabled providers (optionally filtered by id) and
// their enabled chat models, capped at 20 models total like the baseline tool.
func (c *ProviderCatalog) AvailableProviders(
	ctx context.Context,
	providerID string,
) ([]Provider, error) {
	if c == nil || c.db == nil {
		return nil, fmt.Errorf("model wiring: database is not configured")
	}
	if strings.TrimSpace(c.userID) == "" {
		return nil, fmt.Errorf("model wiring: user id is required")
	}
	args := make([]any, 0, 4)
	scope := c.scopeCondition("p.user_id", "p.workspace_id", &args)
	filter := ""
	if trimmed := strings.TrimSpace(providerID); trimmed != "" {
		args = append(args, trimmed)
		filter = fmt.Sprintf(" AND p.id = $%d", len(args))
	}
	rows, err := c.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT p.id, COALESCE(NULLIF(p.name, ''), p.id)
		FROM ai_providers p
		WHERE p.enabled IS TRUE %s %s
		ORDER BY CASE WHEN p.id = 'lobehub' THEN 0 ELSE 1 END,
			p.sort ASC NULLS LAST, p.id ASC`, scope, filter), args...)
	if err != nil {
		return nil, fmt.Errorf("model wiring: list providers: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type providerRow struct {
		id   string
		name string
	}
	providerRows := make([]providerRow, 0)
	for rows.Next() {
		var row providerRow
		if scanErr := rows.Scan(&row.id, &row.name); scanErr != nil {
			return nil, fmt.Errorf("model wiring: scan provider: %w", scanErr)
		}
		providerRows = append(providerRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("model wiring: iterate providers: %w", err)
	}

	total := 0
	providers := make([]Provider, 0, len(providerRows))
	for _, row := range providerRows {
		if total >= maxCatalogModels {
			break
		}
		remaining := maxCatalogModels - total
		modelArgs := make([]any, 0, 4)
		modelArgs = append(modelArgs, row.id)
		modelScope := c.scopeCondition("m.user_id", "m.workspace_id", &modelArgs)
		modelRows, queryErr := c.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT m.id, COALESCE(NULLIF(m.display_name, ''), m.id),
				COALESCE(m.description, ''), m.abilities
			FROM ai_models m
			WHERE m.provider_id = $1
				AND m.enabled IS TRUE
				AND m.type = 'chat'
				%s
			ORDER BY m.sort ASC NULLS LAST, m.id ASC
			LIMIT %d`, modelScope, remaining), modelArgs...)
		if queryErr != nil {
			return nil, fmt.Errorf("model wiring: list models for %s: %w", row.id, queryErr)
		}
		models := make([]ProviderModel, 0)
		for modelRows.Next() {
			var (
				model        ProviderModel
				abilitiesRaw []byte
			)
			if scanErr := modelRows.Scan(
				&model.ID, &model.Name, &model.Description, &abilitiesRaw,
			); scanErr != nil {
				_ = modelRows.Close()
				return nil, fmt.Errorf("model wiring: scan model: %w", scanErr)
			}
			if len(abilitiesRaw) > 0 {
				var abilities map[string]any
				if decodeErr := json.Unmarshal(abilitiesRaw, &abilities); decodeErr == nil {
					model.Abilities = abilities
				}
			}
			models = append(models, model)
		}
		iterErr := modelRows.Err()
		_ = modelRows.Close()
		if iterErr != nil && !errors.Is(iterErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("model wiring: iterate models: %w", iterErr)
		}
		if len(models) == 0 {
			continue
		}
		providers = append(providers, Provider{ID: row.id, Name: row.name, Models: models})
		total += len(models)
	}
	return providers, nil
}
