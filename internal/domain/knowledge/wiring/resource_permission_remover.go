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

var (
	_ app.ResourcePermissionRemover = (*ResourcePermissionRemover)(nil)

	// ErrInvalidResourcePermissionRemoveParams is returned when
	// RemoveAllResourcePermissions receives an empty, out-of-scope or
	// mismatched workspace/resource parameter.
	ErrInvalidResourcePermissionRemoveParams = errors.New("knowledge/wiring: invalid resource permission remove parameters")
)

// ResourcePermissionRemover adapts ResourcePermissionModel.removeAll to
// app.ResourcePermissionRemover: it removes every permission row (workspace
// general access and member collaborator grants) for the given resources in
// the actor's workspace.
type ResourcePermissionRemover struct {
	db    *sql.DB
	scope app.Actor
}

// NewResourcePermissionRemover builds a permission remover bound to actor's
// workspace scope.
func NewResourcePermissionRemover(db *sql.DB, actor app.Actor) *ResourcePermissionRemover {
	return &ResourcePermissionRemover{db: db, scope: actor}
}

// RemoveAllResourcePermissions deletes all resource_permissions rows for the
// supplied resources in the actor's workspace. The actor workspace scope must
// match workspaceID; empty resourceIDs is a no-op.
func (r *ResourcePermissionRemover) RemoveAllResourcePermissions(
	ctx context.Context,
	workspaceID string,
	resourceType app.ResourceType,
	resourceIDs []string,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if r == nil || r.db == nil {
		return store.ErrNilDB
	}
	if len(resourceIDs) == 0 {
		return nil
	}

	targetWorkspace := strings.TrimSpace(workspaceID)
	scopeWorkspace := strings.TrimSpace(r.scope.WorkspaceID)
	if targetWorkspace == "" {
		return fmt.Errorf("%w: workspace ID is required", ErrInvalidResourcePermissionRemoveParams)
	}
	if scopeWorkspace == "" {
		return fmt.Errorf("%w: actor workspace scope is required", ErrInvalidResourcePermissionRemoveParams)
	}
	if scopeWorkspace != targetWorkspace {
		return fmt.Errorf(
			"%w: workspace %q does not match actor scope %q",
			ErrInvalidResourcePermissionRemoveParams,
			targetWorkspace,
			scopeWorkspace,
		)
	}

	resourceTypeValue := strings.TrimSpace(string(resourceType))
	if resourceTypeValue == "" {
		return fmt.Errorf("%w: resource type is required", ErrInvalidResourcePermissionRemoveParams)
	}

	ids := make([]string, 0, len(resourceIDs))
	seen := make(map[string]struct{}, len(resourceIDs))
	for _, id := range resourceIDs {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("%w: resource ID is required", ErrInvalidResourcePermissionRemoveParams)
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, 2+len(ids))
	args = append(args, targetWorkspace, resourceTypeValue)
	for index, id := range ids {
		placeholders[index] = fmt.Sprintf("$%d", index+3)
		args = append(args, id)
	}

	query := fmt.Sprintf(
		`DELETE FROM resource_permissions
		 WHERE workspace_id = $1
			AND resource_type = $2
			AND resource_id IN (%s)`,
		strings.Join(placeholders, ", "),
	)
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("knowledge/wiring: remove resource permissions: %w", err)
	}
	return nil
}
