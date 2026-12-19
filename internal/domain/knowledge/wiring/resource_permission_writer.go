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

var _ app.ResourcePermissionWriter = (*ResourcePermissionWriter)(nil)

// ErrInvalidResourcePermissionParams is returned when SetAccessLevel receives
// empty or out-of-scope parameters. The wrapped message names the offending
// field.
var ErrInvalidResourcePermissionParams = errors.New("knowledge/wiring: invalid resource permission parameters")

// upsertGeneralAccessSQL mirrors
// packages/database/src/models/resourcePermission.ts setAccessLevel and
// db/queries/identity/resource_permissions_write.sql UpsertGeneralAccessLevel.
const upsertGeneralAccessSQL = `
INSERT INTO resource_permissions (
    resource_type,
    resource_id,
    workspace_id,
    user_id,
    access_level,
    created_by
) VALUES (
    $1::text,
    $2::text,
    $3::text,
    NULL,
    $4::text,
    $5::text
)
ON CONFLICT (workspace_id, resource_type, resource_id) WHERE user_id IS NULL
DO UPDATE SET
    access_level = EXCLUDED.access_level,
    created_by = EXCLUDED.created_by,
    updated_at = now()
`

// ResourcePermissionWriter adapts the workspace-wide general access upsert
// (ResourcePermissionModel.setAccessLevel) to app.ResourcePermissionWriter.
//
// The adapter is bound to one request actor scope; writes can only target the
// actor's workspace. It is immutable after construction and safe for
// concurrent use.
type ResourcePermissionWriter struct {
	db    *sql.DB
	scope app.Actor
}

// NewResourcePermissionWriter builds a permission writer for actor's request
// scope. The actor's WorkspaceID is the required workspace target.
func NewResourcePermissionWriter(db *sql.DB, actor app.Actor) *ResourcePermissionWriter {
	return &ResourcePermissionWriter{db: db, scope: actor}
}

// SetAccessLevel upserts the workspace-wide (user_id IS NULL) access level row
// for one resource. Existing collaborator grants are untouched; an existing
// general access row keeps its id/created_at and gets access_level, created_by
// and updated_at updated, matching the baseline partial unique index upsert.
func (w *ResourcePermissionWriter) SetAccessLevel(
	ctx context.Context,
	params app.SetAccessLevelParams,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if w == nil || w.db == nil {
		return store.ErrNilDB
	}

	workspaceID := strings.TrimSpace(params.WorkspaceID)
	if workspaceID == "" {
		return fmt.Errorf("%w: workspace ID is required", ErrInvalidResourcePermissionParams)
	}
	scopeWorkspaceID := strings.TrimSpace(w.scope.WorkspaceID)
	if scopeWorkspaceID == "" {
		return fmt.Errorf("%w: actor workspace scope is required", ErrInvalidResourcePermissionParams)
	}
	if scopeWorkspaceID != workspaceID {
		return fmt.Errorf(
			"%w: workspace %q does not match actor scope %q",
			ErrInvalidResourcePermissionParams,
			workspaceID,
			scopeWorkspaceID,
		)
	}
	resourceType := strings.TrimSpace(string(params.ResourceType))
	if resourceType == "" {
		return fmt.Errorf("%w: resource type is required", ErrInvalidResourcePermissionParams)
	}
	resourceID := strings.TrimSpace(params.ResourceID)
	if resourceID == "" {
		return fmt.Errorf("%w: resource ID is required", ErrInvalidResourcePermissionParams)
	}
	accessLevel := strings.TrimSpace(params.AccessLevel)
	if accessLevel == "" {
		return fmt.Errorf("%w: access level is required", ErrInvalidResourcePermissionParams)
	}

	if _, err := w.db.ExecContext(
		ctx,
		upsertGeneralAccessSQL,
		resourceType,
		resourceID,
		workspaceID,
		accessLevel,
		params.CreatedBy,
	); err != nil {
		return fmt.Errorf("knowledge/wiring: set general access: %w", err)
	}
	return nil
}
