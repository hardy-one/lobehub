package wiring

import (
	"context"
	"database/sql"

	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	modelwiring "github.com/hardy-one/lobehub-native/internal/domain/model/wiring"
)

type providerCatalogBridge struct {
	db *sql.DB
}

var _ agentwiring.ProviderCatalog = providerCatalogBridge{}

func (b providerCatalogBridge) AvailableProviders(
	ctx context.Context,
	scope tools.Scope,
	providerID string,
) ([]agentwiring.ProviderInfo, error) {
	catalog := modelwiring.NewProviderCatalog(b.db, scope.UserID, scope.WorkspaceID)
	providers, err := catalog.AvailableProviders(ctx, providerID)
	if err != nil {
		return nil, err
	}
	out := make([]agentwiring.ProviderInfo, 0, len(providers))
	for _, provider := range providers {
		models := make([]agentwiring.ProviderModelInfo, 0, len(provider.Models))
		for _, model := range provider.Models {
			models = append(models, agentwiring.ProviderModelInfo{
				ID:        model.ID,
				Name:      model.Name,
				Abilities: model.Abilities,
			})
		}
		out = append(out, agentwiring.ProviderInfo{
			ID:     provider.ID,
			Name:   provider.Name,
			Models: models,
		})
	}
	return out, nil
}
