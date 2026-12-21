package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// projectScope is the per-request visibility boundary for project-owned
// stores. A blank workspaceID selects personal mode (rows with workspace_id
// NULL owned by userID); a non-blank workspaceID pins every query to that
// workspace and requires active workspace membership.
type projectScope struct {
	userID      string
	workspaceID string
}

func newProjectScope(userID string, workspaceID *string) projectScope {
	return projectScope{
		userID:      strings.TrimSpace(userID),
		workspaceID: normalizeWorkspaceID(workspaceID),
	}
}

// requireActor verifies that the actor may touch the selected scope at all.
// Personal mode only requires a non-empty user id; workspace mode requires an
// active workspace membership (any role).
func (s projectScope) requireActor(ctx context.Context, q queryRower) (activeMembership, error) {
	if s.userID == "" {
		return activeMembership{}, fmt.Errorf("%w: actor user id is required", ErrPermissionDenied)
	}
	if s.workspaceID == "" {
		return activeMembership{}, nil
	}
	membership, found, err := lookupActiveMembership(ctx, q, s.workspaceID, s.userID)
	if err != nil {
		return activeMembership{}, mapDBError("lookup project actor membership", ctx, err)
	}
	if !found {
		return activeMembership{}, fmt.Errorf("%w: actor is not an active workspace member", ErrPermissionDenied)
	}
	return membership, nil
}

// requireEditor additionally rejects workspace viewers, matching the baseline
// router `agent:update` gate / ProjectModel readOnly option for project
// mutations.
func (s projectScope) requireEditor(ctx context.Context, q queryRower) (activeMembership, error) {
	membership, err := s.requireActor(ctx, q)
	if err != nil {
		return activeMembership{}, err
	}
	if s.workspaceID != "" && !core.CanEditProjects(membership.Role) {
		return activeMembership{}, fmt.Errorf("%w: viewer cannot modify projects", ErrPermissionDenied)
	}
	return membership, nil
}

// appendReadable appends the active, scope-matching, visibility-aware
// predicate for projects to args and returns the SQL fragment.
func (s projectScope) appendReadable(args *[]any, alias string) string {
	if s.workspaceID != "" {
		*args = append(*args, s.workspaceID, s.userID)
		workspaceArg := len(*args) - 1
		userArg := len(*args)
		return fmt.Sprintf(
			"%[1]s.workspace_id = $%[2]d AND (%[1]s.visibility <> 'private' OR %[1]s.user_id = $%[3]d) "+
				"AND %[1]s.deleted_at IS NULL AND %[1]s.is_deleted IS NOT TRUE",
			alias, workspaceArg, userArg,
		)
	}
	*args = append(*args, s.userID)
	userArg := len(*args)
	return fmt.Sprintf(
		"%[1]s.workspace_id IS NULL AND %[1]s.user_id = $%[2]d "+
			"AND %[1]s.deleted_at IS NULL AND %[1]s.is_deleted IS NOT TRUE",
		alias, userArg,
	)
}

// loadProjectForActor loads one live project inside the actor's scope. A
// project outside the scope (including another workspace or another user's
// personal project) yields (nil, membership, nil) so callers report NotFound.
// A private workspace project belonging to another member yields
// ErrPermissionDenied, mirroring readable() rather than leaking row details.
func (s projectScope) loadProjectForActor(
	ctx context.Context,
	q queryRower,
	projectID string,
	lock bool,
) (*ProjectRecord, activeMembership, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, activeMembership{}, nil
	}
	membership, err := s.requireActor(ctx, q)
	if err != nil {
		return nil, activeMembership{}, err
	}

	var query string
	var args []any
	if s.workspaceID != "" {
		query = fmt.Sprintf(
			`SELECT %s FROM projects WHERE id = $1 AND workspace_id = $2`,
			projectColumns,
		)
		args = []any{projectID, s.workspaceID}
	} else {
		query = fmt.Sprintf(
			`SELECT %s FROM projects WHERE id = $1 AND workspace_id IS NULL AND user_id = $2`,
			projectColumns,
		)
		args = []any{projectID, s.userID}
	}
	if lock {
		query += ` FOR UPDATE`
	}
	project, err := scanProject(q.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, membership, nil
		}
		return nil, membership, mapDBError("load project for actor", ctx, err)
	}
	if project.DeletedAt != nil || (project.IsDeleted != nil && *project.IsDeleted) {
		return nil, membership, nil
	}
	if s.workspaceID != "" && !core.CanReadProject(project.Visibility, project.UserID, s.userID) {
		// Private projects of another member are invisible (readable() hides
		// them), so callers treat the project as missing instead of leaking
		// its existence.
		return nil, membership, nil
	}
	return project, membership, nil
}

// requireProjectEditor enforces the workspace editor rule for a loaded project.
func (s projectScope) requireProjectEditor(membership activeMembership) error {
	if s.workspaceID != "" && !core.CanEditProjects(membership.Role) {
		return fmt.Errorf("%w: viewer cannot modify projects", ErrPermissionDenied)
	}
	return nil
}

// canManageProjectMembers mirrors ProjectModel.membersManageable: the project
// creator or an active workspace owner/admin; private projects of another user
// never load past readable().
func (s projectScope) canManageProjectMembers(
	project *ProjectRecord,
	membership activeMembership,
) bool {
	if project == nil {
		return false
	}
	if s.workspaceID == "" {
		return project.UserID == s.userID
	}
	return core.CanManageProjectMembers(project.UserID, s.userID, membership.Role)
}

// scopeVisibleAgentExists checks that an optional project coordinator agent is
// visible in the actor's scope (buildWorkspaceWhere visibility + active row).
func (s projectScope) scopeVisibleAgentExists(
	ctx context.Context,
	q queryRower,
	agentID string,
) (bool, error) {
	var exists bool
	var err error
	if s.workspaceID != "" {
		err = q.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM agents
				WHERE id = $1
					AND workspace_id = $2
					AND (visibility IS NULL OR visibility = 'public' OR
						(visibility IN ('private', 'owner') AND user_id = $3))
					AND deleted_at IS NULL
					AND is_deleted IS NOT TRUE
			)`,
			agentID, s.workspaceID, s.userID,
		).Scan(&exists)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM agents
				WHERE id = $1
					AND workspace_id IS NULL
					AND user_id = $2
					AND deleted_at IS NULL
					AND is_deleted IS NOT TRUE
			)`,
			agentID, s.userID,
		).Scan(&exists)
	}
	if err != nil {
		return false, mapDBError("check coordinator agent visibility", ctx, err)
	}
	return exists, nil
}

// scopeDeviceExists checks that a device id (public.devices.id uuid) belongs to
// the actor's project scope and is usable by the actor: for workspace projects
// the device must live in that workspace and be public or owned by the actor;
// for personal projects it must be a personal device owned by the actor.
func (s projectScope) scopeDeviceExists(
	ctx context.Context,
	q queryRower,
	deviceID string,
) (bool, error) {
	if s.workspaceID != "" {
		var exists bool
		if err := q.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM devices
				WHERE id = $1
					AND workspace_id = $2
					AND (visibility = 'public' OR user_id = $3)
			)`,
			deviceID, s.workspaceID, s.userID,
		).Scan(&exists); err != nil {
			return false, mapDBError("check workspace device scope", ctx, err)
		}
		return exists, nil
	}
	var exists bool
	if err := q.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM devices
			WHERE id = $1
				AND workspace_id IS NULL
				AND user_id = $2
		)`,
		deviceID, s.userID,
	).Scan(&exists); err != nil {
		return false, mapDBError("check personal device scope", ctx, err)
	}
	return exists, nil
}

// scopeEnvironmentExists validates that an environment is visible in the
// project's scope and not owned by a different project. It mirrors the
// environmentVisibility predicate plus the schema rule that writers validate
// both resource scopes.
func (s projectScope) scopeEnvironmentExists(
	ctx context.Context,
	q queryRower,
	project *ProjectRecord,
	environmentID string,
) (bool, error) {
	if project == nil {
		return false, nil
	}
	if s.workspaceID != "" {
		var exists bool
		if err := q.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM environments
				WHERE id = $1
					AND workspace_id = $2
					AND (visibility IS NULL OR visibility = 'public' OR
						(visibility IN ('private', 'owner') AND user_id = $3))
					AND (project_id IS NULL OR project_id = $4)
			)`,
			environmentID, s.workspaceID, s.userID, project.ID,
		).Scan(&exists); err != nil {
			return false, mapDBError("check workspace environment scope", ctx, err)
		}
		return exists, nil
	}
	var exists bool
	if err := q.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM environments
			WHERE id = $1
				AND workspace_id IS NULL
				AND user_id = $2
				AND (project_id IS NULL OR project_id = $3)
		)`,
		environmentID, s.userID, project.ID,
	).Scan(&exists); err != nil {
		return false, mapDBError("check personal environment scope", ctx, err)
	}
	return exists, nil
}

// scopeInstanceBelongsToEnvironment checks the composite environment/instance
// relation behind project_environments.default_instance_id.
func scopeInstanceBelongsToEnvironment(
	ctx context.Context,
	q queryRower,
	environmentID string,
	instanceID string,
) (bool, error) {
	var exists bool
	if err := q.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM environment_instances
			WHERE id = $1 AND environment_id = $2
		)`,
		instanceID, environmentID,
	).Scan(&exists); err != nil {
		return false, mapDBError("check environment instance relation", ctx, err)
	}
	return exists, nil
}
