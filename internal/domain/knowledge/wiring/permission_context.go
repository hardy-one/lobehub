package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

const knowledgeBaseResourceMetaSQL = `
SELECT
    user_id,
    COALESCE(visibility, '')::text AS visibility,
    COALESCE(workspace_id, '')::text AS workspace_id
FROM knowledge_bases
WHERE id = $1
  AND is_deleted IS NOT TRUE
LIMIT 1
`

const workspaceGeneralAccessLevelSQL = `
SELECT access_level::text
FROM resource_permissions
WHERE workspace_id = $1
  AND resource_type = $2
  AND resource_id = $3
  AND user_id IS NULL
LIMIT 1
`

const collaboratorGrantLevelSQL = `
SELECT access_level::text
FROM resource_permissions
WHERE workspace_id = $1
  AND resource_type = $2
  AND resource_id = $3
  AND user_id = $4
LIMIT 1
`

type knowledgeBaseResourceMeta struct {
	UserID      string
	Visibility  string
	WorkspaceID string
}

// loadKnowledgeBaseResourceMeta mirrors getResourceMeta(db, 'knowledgeBase', id)
// in apps/server/src/services/resourcePermission/index.ts:93-127: the row is
// read without caller scoping and live rows satisfy is_deleted IS NOT TRUE.
func loadKnowledgeBaseResourceMeta(
	ctx context.Context,
	db *sql.DB,
	knowledgeBaseID string,
) (*knowledgeBaseResourceMeta, error) {
	var meta knowledgeBaseResourceMeta
	err := db.QueryRowContext(ctx, knowledgeBaseResourceMetaSQL, knowledgeBaseID).Scan(
		&meta.UserID,
		&meta.Visibility,
		&meta.WorkspaceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: load knowledge base resource meta: %w", err)
	}
	return &meta, nil
}

// loadGeneralAccessLevel reads the workspace-wide (user_id IS NULL)
// resource_permissions row for one resource, mirroring
// ResourcePermissionModel.getAccessLevel.
func loadGeneralAccessLevel(
	ctx context.Context,
	db *sql.DB,
	workspaceID string,
	resourceType app.ResourceType,
	resourceID string,
) (*identity.AccessLevel, error) {
	var level string
	err := db.QueryRowContext(
		ctx,
		workspaceGeneralAccessLevelSQL,
		workspaceID,
		string(resourceType),
		resourceID,
	).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: load workspace general access level: %w", err)
	}
	access := identity.AccessLevel(level)
	return &access, nil
}

// loadCollaboratorGrant reads one member's per-resource grant, mirroring
// ResourcePermissionModel.getCollaboratorLevel.
func loadCollaboratorGrant(
	ctx context.Context,
	db *sql.DB,
	workspaceID string,
	resourceType app.ResourceType,
	resourceID string,
	userID string,
) (*identity.AccessLevel, error) {
	var level string
	err := db.QueryRowContext(
		ctx,
		collaboratorGrantLevelSQL,
		workspaceID,
		string(resourceType),
		resourceID,
		userID,
	).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: load collaborator access level: %w", err)
	}
	access := identity.AccessLevel(level)
	return &access, nil
}

// loadActiveWorkspacePermissionCodes resolves the caller's effective workspace
// permission codes through the existing WorkspacePermissionsReader: only an
// active workspace member receives the role matrix plus active, unexpired
// globally-scoped DB grants. It also reports whether the user is an active
// member, matching resolveWorkspaceGrantedPermissions's membership gate.
func loadActiveWorkspacePermissionCodes(
	ctx context.Context,
	db *sql.DB,
	workspaceID string,
	userID string,
	now func() time.Time,
) ([]string, bool, error) {
	reader := NewWorkspacePermissionsReader(
		db,
		app.Actor{WorkspaceID: workspaceID},
		WithWorkspacePermissionsClock(now),
	)
	permissions, err := reader.GetWorkspaceUsersPermissions(
		ctx,
		app.WorkspaceUsersPermissionsParams{
			RequireMembership: true,
			UserIDs:           []string{userID},
			WorkspaceID:       workspaceID,
		},
	)
	if err != nil {
		return nil, false, err
	}
	codes, active := permissions[userID]
	if !active {
		return nil, false, nil
	}
	return codes, true, nil
}

// inClause renders a fixed number of positional placeholders starting at
// start. It only formats integer placeholder indexes.
func inClause(start, count int) string {
	if count <= 0 {
		return ""
	}
	out := make([]byte, 0, count*4)
	for i := 0; i < count; i++ {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, '$')
		out = appendUint(out, start+i)
	}
	return string(out)
}

func appendUint(dst []byte, value int) []byte {
	if value == 0 {
		return append(dst, '0')
	}
	var buf [20]byte
	pos := len(buf)
	for value > 0 {
		pos--
		buf[pos] = byte('0' + value%10)
		value /= 10
	}
	return append(dst, buf[pos:]...)
}
