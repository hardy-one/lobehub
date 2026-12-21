package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func loadVisibleConnector(
	ctx context.Context,
	db *sql.DB,
	actor Actor,
	id string,
) (*store.ConnectorRecord, error) {
	scopeStore := store.NewConnectorScopeStore(db, store.ConnectorStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
	})
	rec, err := scopeStore.GetVisibleByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector", err)
	}
	return rec, nil
}

func assertConnectorMaintainable(
	access scopeAccess,
	actor Actor,
	connector *store.ConnectorRecord,
) error {
	if !core.CanMaintainConnector(access.role, actor.UserID, connector.UserID, connector.Visibility) {
		return forbidden("only the creator or a workspace owner/admin can modify this connector")
	}
	return nil
}

func loadMaintainableConnector(
	ctx context.Context,
	db *sql.DB,
	actor Actor,
	access scopeAccess,
	id string,
) (*store.ConnectorRecord, error) {
	connector, err := loadVisibleConnector(ctx, db, actor, id)
	if err != nil {
		return nil, err
	}
	if err := assertConnectorMaintainable(access, actor, connector); err != nil {
		return nil, err
	}
	return connector, nil
}
