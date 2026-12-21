package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// newConnectError builds a ConnectRPC status with a caller-safe message only.
// Causes (which may be store/SQL details) are never attached.
func newConnectError(code connect.Code, message string) error {
	return connect.NewError(code, errors.New(message))
}

func invalidArgument(message string) error {
	return newConnectError(connect.CodeInvalidArgument, message)
}

func unauthenticatedError() error {
	return newConnectError(connect.CodeUnauthenticated, "authentication required")
}

func notFoundError(message string) error {
	return newConnectError(connect.CodeNotFound, message)
}

// internalError returns Connect CodeInternal with a fixed generic message so
// no store/SQL detail or wrapped cause can leak to the caller.
func internalError() error {
	return newConnectError(connect.CodeInternal, "internal error")
}

// mapWorkspaceStoreError maps workspace store errors onto ConnectRPC codes
// without forwarding SQL text, bound values, driver messages or the raw store
// error string. Context cancellation propagates as Canceled/DeadlineExceeded,
// validation/conflict/permission sentinels map to their typed codes, and
// everything else (including ErrNilDB and database failures) collapses to the
// generic Internal message.
func mapWorkspaceStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	switch {
	case errors.Is(err, store.ErrInvalidRole):
		return invalidArgument("role must be admin, member or viewer")
	case errors.Is(err, store.ErrSamePrimaryOwner):
		return invalidArgument("new owner must be a different user")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid input")
	case errors.Is(err, store.ErrSlugConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace slug already exists")
	case errors.Is(err, store.ErrWorkspaceIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace id already exists")
	case errors.Is(err, store.ErrMemberConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace member already exists")
	case errors.Is(err, store.ErrActiveOwnerConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace already has an active owner")
	case errors.Is(err, store.ErrTeamIdentifierConflict):
		return newConnectError(connect.CodeAlreadyExists, "team identifier already exists")
	case errors.Is(err, store.ErrTeamIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace team id already exists")
	case errors.Is(err, store.ErrTeamMemberConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace team member already exists")
	case errors.Is(err, store.ErrInvitationIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace invitation id already exists")
	case errors.Is(err, store.ErrInvitationTokenConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace invitation token already exists")
	case errors.Is(err, store.ErrUserSettingsIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace user settings id already exists")
	case errors.Is(err, store.ErrUserSettingsConflict):
		return newConnectError(connect.CodeAlreadyExists, "workspace user settings already exist")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "resource already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrTargetNotMember):
		return notFoundError("target user is not an active member")
	case errors.Is(err, store.ErrTargetNotAdmin):
		return newConnectError(connect.CodeFailedPrecondition, "target user must be an admin")
	case errors.Is(err, store.ErrOwnerCannotBeRemoved):
		return newConnectError(connect.CodeFailedPrecondition, "primary owner cannot be removed")
	case errors.Is(err, store.ErrOwnerCannotLeave):
		return newConnectError(connect.CodeFailedPrecondition,
			"primary owner cannot leave; transfer ownership first")
	case errors.Is(err, store.ErrOwnerCannotBeDemoted):
		return newConnectError(connect.CodeFailedPrecondition,
			"primary owner role changes only through ownership transfer")
	case errors.Is(err, store.ErrCannotRemoveSelf):
		return newConnectError(connect.CodeFailedPrecondition,
			"cannot remove yourself; leave the workspace instead")
	case errors.Is(err, store.ErrInvitationNotPending):
		return newConnectError(connect.CodeFailedPrecondition, "workspace invitation is not pending")
	case errors.Is(err, store.ErrInvitationExpired):
		return newConnectError(connect.CodeFailedPrecondition, "workspace invitation has expired")
	case errors.Is(err, store.ErrInvitationEmailMismatch):
		return newConnectError(connect.CodePermissionDenied, "invitation is not addressed to this user")
	case errors.Is(err, store.ErrInvalidInvitationStatus):
		return invalidArgument("invalid workspace invitation status")
	case errors.Is(err, store.ErrPendingAgentTransfer):
		return newConnectError(connect.CodeFailedPrecondition, "workspace has a pending agent transfer")
	case errors.Is(err, store.ErrProjectIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "project id already exists")
	case errors.Is(err, store.ErrProjectSlugConflict):
		return newConnectError(connect.CodeAlreadyExists, "project slug already exists")
	case errors.Is(err, store.ErrProjectIdentifierConflict):
		return newConnectError(connect.CodeAlreadyExists, "project identifier already exists")
	case errors.Is(err, store.ErrProjectMemberConflict):
		return newConnectError(connect.CodeAlreadyExists, "project member already exists")
	case errors.Is(err, store.ErrProjectMemberIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "project member id already exists")
	case errors.Is(err, store.ErrProjectWorkingDirectoryIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "project working directory id already exists")
	case errors.Is(err, store.ErrProjectWorkingDirectoryConflict):
		return newConnectError(connect.CodeAlreadyExists, "project working directory already exists")
	case errors.Is(err, store.ErrProjectWorkingDirectoryPrimaryConflict):
		return newConnectError(connect.CodeAlreadyExists, "project already has a primary working directory")
	case errors.Is(err, store.ErrProjectEnvironmentIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "project environment id already exists")
	case errors.Is(err, store.ErrProjectEnvironmentConflict):
		return newConnectError(connect.CodeAlreadyExists, "project environment already linked")
	case errors.Is(err, store.ErrProjectEnvironmentDefaultConflict):
		return newConnectError(connect.CodeAlreadyExists, "project already has a default environment")
	case errors.Is(err, store.ErrInvalidProjectStatus):
		return invalidArgument("invalid project status")
	case errors.Is(err, store.ErrProjectStatusTransition):
		return newConnectError(connect.CodeFailedPrecondition, "project status transition not allowed")
	case errors.Is(err, store.ErrProjectMemberRequiresWorkspace):
		return newConnectError(connect.CodeFailedPrecondition, "project members require a workspace project")
	case errors.Is(err, store.ErrProjectTaskMoveDisabled):
		return newConnectError(connect.CodeFailedPrecondition,
			"moving tasks between projects is temporarily disabled")
	case errors.Is(err, store.ErrProjectNotFound):
		return notFoundError("project not found")
	case errors.Is(err, store.ErrNotFound):
		return notFoundError("resource not found")
	case errors.Is(err, store.ErrPermissionDenied):
		return newConnectError(connect.CodePermissionDenied, "permission denied")
	case errors.Is(err, store.ErrScopeMismatch):
		// Cross-workspace targets are reported as missing so a caller scoped
		// to one workspace cannot probe other workspaces.
		return notFoundError("workspace not found")
	default:
		return internalError()
	}
}
