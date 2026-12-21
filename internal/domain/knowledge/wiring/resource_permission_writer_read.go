package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// GetAccessLevel reads the explicitly persisted workspace-wide (user_id IS
// NULL) access level for one resource, mirroring
// ResourcePermissionModel.getAccessLevel. A missing row returns (nil, nil).
func (w *ResourcePermissionWriter) GetAccessLevel(
	ctx context.Context,
	workspaceID string,
	resourceType app.ResourceType,
	resourceID string,
) (*string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if w == nil || w.db == nil {
		return nil, store.ErrNilDB
	}
	targetWorkspace := strings.TrimSpace(workspaceID)
	scopeWorkspace := strings.TrimSpace(w.scope.WorkspaceID)
	if targetWorkspace == "" || scopeWorkspace == "" {
		return nil, fmt.Errorf(
			"%w: workspace ID and actor workspace scope are required",
			ErrInvalidResourcePermissionParams,
		)
	}
	if scopeWorkspace != targetWorkspace {
		return nil, fmt.Errorf(
			"%w: workspace %q does not match actor scope %q",
			ErrInvalidResourcePermissionParams, targetWorkspace, scopeWorkspace,
		)
	}
	resourceTypeValue := strings.TrimSpace(string(resourceType))
	resourceIDValue := strings.TrimSpace(resourceID)
	if resourceTypeValue == "" || resourceIDValue == "" {
		return nil, fmt.Errorf(
			"%w: resource type and id are required",
			ErrInvalidResourcePermissionParams,
		)
	}

	var level string
	err := w.db.QueryRowContext(ctx,
		`SELECT access_level::text
		 FROM resource_permissions
		 WHERE workspace_id = $1
			AND resource_type = $2
			AND resource_id = $3
			AND user_id IS NULL
		 LIMIT 1`,
		targetWorkspace, resourceTypeValue, resourceIDValue,
	).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: read general access level: %w", err)
	}
	return &level, nil
}
