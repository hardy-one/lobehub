package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// ProjectOpsStoreOptions configures the per-request stores for project
// completion reviews, sites, agent bindings and chat-group bindings.
type ProjectOpsStoreOptions struct {
	// UserID is the authenticated caller and the added_by/created_by/reviewer
	// attribution.
	UserID string
	// WorkspaceID selects workspace mode when non-nil/non-blank; nil or blank is
	// personal mode.
	WorkspaceID *string
	// Clock supplies timestamps written by the stores. Nil means time.Now.
	Clock func() time.Time
}

// projectOpsScope is the per-request authorization boundary shared by the four
// project operation stores. It extends projectScope with effective project
// roles and cross-entity visibility lookups.
type projectOpsScope struct {
	projectScope
}

func newProjectOpsScope(userID string, workspaceID *string) projectOpsScope {
	return projectOpsScope{projectScope: newProjectScope(userID, workspaceID)}
}

// effectiveProjectRole resolves the caller's project role from their active
// workspace membership, letting an active project_members override win
// (baseline resolveProjectReviewRole). Personal projects resolve to admin for
// their owner.
func (s projectOpsScope) effectiveProjectRole(
	ctx context.Context,
	q queryRower,
	project *ProjectRecord,
	membership activeMembership,
) (string, error) {
	if project == nil {
		return "", nil
	}
	if project.WorkspaceID == nil || strings.TrimSpace(*project.WorkspaceID) == "" {
		if project.UserID == s.userID {
			return core.ProjectMemberRoleAdmin, nil
		}
		return "", nil
	}
	var override sql.NullString
	err := q.QueryRowContext(ctx, `
		SELECT role FROM project_members
		WHERE project_id = $1 AND workspace_id = $2 AND user_id = $3
		LIMIT 1`,
		project.ID, *project.WorkspaceID, s.userID,
	).Scan(&override)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", mapDBError("resolve effective project role", ctx, err)
	}
	overrideRole := ""
	if err == nil {
		overrideRole = strings.TrimSpace(override.String)
	}
	return core.ResolveProjectRole(membership.Role, overrideRole), nil
}

// requireReadableProject loads one visible project and resolves the caller's
// effective project role.
func (s projectOpsScope) requireReadableProject(
	ctx context.Context,
	q queryRower,
	projectID string,
	lock bool,
) (*ProjectRecord, activeMembership, string, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, activeMembership{}, "", ErrInvalidInput
	}
	project, membership, err := s.loadProjectForActor(ctx, q, projectID, lock)
	if err != nil {
		return nil, membership, "", err
	}
	if project == nil {
		return nil, membership, "", ErrProjectNotFound
	}
	role, err := s.effectiveProjectRole(ctx, q, project, membership)
	if err != nil {
		return nil, membership, "", err
	}
	if role == "" {
		return nil, membership, "", ErrProjectNotFound
	}
	return project, membership, role, nil
}

// requireWritableProject additionally rejects viewers and non-editor project
// roles, matching baseline project review/site write gates.
func (s projectOpsScope) requireWritableProject(
	ctx context.Context,
	q queryRower,
	projectID string,
	lock bool,
) (*ProjectRecord, string, error) {
	project, _, role, err := s.requireReadableProject(ctx, q, projectID, lock)
	if err != nil {
		return nil, "", err
	}
	if !core.CanWriteProjectContent(role) {
		return nil, "", ErrPermissionDenied
	}
	return project, role, nil
}

// requireManageableProject requires the project creator with a non-viewer
// role or a project administrator (baseline membersManageable).
func (s projectOpsScope) requireManageableProject(
	ctx context.Context,
	q queryRower,
	projectID string,
	lock bool,
) (*ProjectRecord, string, error) {
	project, _, role, err := s.requireReadableProject(ctx, q, projectID, lock)
	if err != nil {
		return nil, "", err
	}
	if !core.CanManageProjectBindings(project.UserID, s.userID, role) {
		return nil, "", ErrPermissionDenied
	}
	return project, role, nil
}

type scopedAgent struct {
	ID         string
	Visibility string
}

// visibleAgent loads one live agent visible in the caller's workspace/personal
// scope. A nil record means missing or invisible.
func (s projectOpsScope) visibleAgent(
	ctx context.Context,
	q queryRower,
	agentID string,
) (*scopedAgent, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, nil
	}
	var (
		record scopedAgent
		err    error
	)
	if s.workspaceID != "" {
		err = q.QueryRowContext(ctx, `
			SELECT id, COALESCE(visibility, 'public')
			FROM agents
			WHERE id = $1
				AND workspace_id = $2
				AND (visibility IS NULL OR visibility = 'public'
					OR (visibility IN ('private', 'owner') AND user_id = $3))
				AND deleted_at IS NULL
				AND is_deleted IS NOT TRUE
			LIMIT 1`,
			agentID, s.workspaceID, s.userID,
		).Scan(&record.ID, &record.Visibility)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT id, COALESCE(visibility, 'public')
			FROM agents
			WHERE id = $1
				AND workspace_id IS NULL
				AND user_id = $2
				AND deleted_at IS NULL
				AND is_deleted IS NOT TRUE
			LIMIT 1`,
			agentID, s.userID,
		).Scan(&record.ID, &record.Visibility)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("load visible agent", ctx, err)
	}
	return &record, nil
}

type scopedChatGroup struct {
	ID         string
	Visibility string
}

// visibleChatGroup loads one live chat group visible in the caller's
// workspace/personal scope. A nil record means missing or invisible.
func (s projectOpsScope) visibleChatGroup(
	ctx context.Context,
	q queryRower,
	chatGroupID string,
) (*scopedChatGroup, error) {
	chatGroupID = strings.TrimSpace(chatGroupID)
	if chatGroupID == "" {
		return nil, nil
	}
	var (
		record scopedChatGroup
		err    error
	)
	if s.workspaceID != "" {
		err = q.QueryRowContext(ctx, `
			SELECT id, COALESCE(visibility, 'public')
			FROM chat_groups
			WHERE id = $1
				AND workspace_id = $2
				AND (COALESCE(visibility, 'public') <> 'private' OR user_id = $3)
				AND deleted_at IS NULL
				AND is_deleted IS NOT TRUE
			LIMIT 1`,
			chatGroupID, s.workspaceID, s.userID,
		).Scan(&record.ID, &record.Visibility)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT id, COALESCE(visibility, 'public')
			FROM chat_groups
			WHERE id = $1
				AND workspace_id IS NULL
				AND user_id = $2
				AND deleted_at IS NULL
				AND is_deleted IS NOT TRUE
			LIMIT 1`,
			chatGroupID, s.userID,
		).Scan(&record.ID, &record.Visibility)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("load visible chat group", ctx, err)
	}
	return &record, nil
}

// acceptanceAccessible reports whether an acceptance exists in the project's
// scope and is either unbound or bound to the same project.
func (s projectOpsScope) acceptanceAccessible(
	ctx context.Context,
	q queryRower,
	project *ProjectRecord,
	acceptanceID string,
) (bool, error) {
	validated, err := validateUUIDArg("acceptance id", acceptanceID)
	if err != nil || validated == "" {
		return false, err
	}
	var exists bool
	if s.workspaceID != "" {
		err = q.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM acceptances
				WHERE id = $1::uuid
					AND workspace_id = $2
					AND (project_id IS NULL OR project_id = $3)
					AND (COALESCE(visibility, 'public') <> 'private' OR user_id = $4)
			)`,
			validated, s.workspaceID, project.ID, s.userID,
		).Scan(&exists)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM acceptances
				WHERE id = $1::uuid
					AND workspace_id IS NULL
					AND (project_id IS NULL OR project_id = $2)
					AND user_id = $3
			)`,
			validated, project.ID, s.userID,
		).Scan(&exists)
	}
	if err != nil {
		return false, mapDBError("check acceptance accessibility", ctx, err)
	}
	return exists, nil
}

func isKnownProjectOpsError(err error) bool {
	for _, target := range []error{
		ErrInvalidInput,
		ErrPermissionDenied,
		ErrReferenceViolation,
		ErrConflict,
		ErrProjectNotFound,
		ErrProjectCompletionReviewNotFound,
		ErrProjectCompletionReviewConflict,
		ErrProjectCompletionState,
		ErrProjectCompletionNotRequestable,
		ErrProjectCompletionNotReopenable,
		ErrProjectSiteNotFound,
		ErrProjectSiteConflict,
		ErrProjectAgentNotFound,
		ErrProjectAgentConflict,
		ErrProjectAgentCoordinator,
		ErrProjectAgentAgentNotFound,
		ErrProjectAgentSharedResource,
		ErrProjectChatGroupNotFound,
		ErrProjectChatGroupConflict,
		ErrProjectChatGroupChatGroupNotFound,
		ErrProjectChatGroupSharedResource,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// mapProjectOpsError preserves typed project-operation errors and context
// propagation while classifying raw PostgreSQL failures without exposing SQL
// or bound values.
func mapProjectOpsError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if isKnownProjectOpsError(err) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return mapDBError(op, ctx, err)
}
