package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func normalizeDataActor(userID, workspaceID string, principalType kernel.AuthPrincipalType) (string, string, error) {
	userID = strings.TrimSpace(userID)
	workspaceID = strings.TrimSpace(workspaceID)
	if err := authorizeAuthActor(AuthActor{UserID: userID, PrincipalType: principalType}); err != nil {
		return "", "", err
	}
	return userID, workspaceID, nil
}

func requireActiveWorkspaceMembership(
	ctx context.Context,
	db *sql.DB,
	userID, workspaceID string,
) error {
	if workspaceID == "" {
		return nil
	}
	_, found, err := store.ActiveWorkspaceRole(ctx, db, userID, workspaceID)
	if err != nil {
		return internalError("resolve workspace membership", err)
	}
	if !found {
		return forbidden("workspace membership required")
	}
	return nil
}

func requireWorkspaceAdminRole(
	ctx context.Context,
	db *sql.DB,
	userID, workspaceID string,
) error {
	if workspaceID == "" {
		return nil
	}
	role, found, err := store.ActiveWorkspaceRole(ctx, db, userID, workspaceID)
	if err != nil {
		return internalError("resolve workspace role", err)
	}
	if !found {
		return forbidden("workspace membership required")
	}
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner", "admin":
		return nil
	default:
		return forbidden("workspace admin required")
	}
}

func mapIdentityDataStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrOIDCClientIDTaken):
		return alreadyExists("oauth app already exists")
	case errors.Is(err, store.ErrOAuthHandoffIDTaken):
		return alreadyExists("oauth handoff id already exists with another client")
	case errors.Is(err, store.ErrNotificationIDTaken):
		return alreadyExists("notification already exists")
	case errors.Is(err, store.ErrNotificationDeliveryIDTaken):
		return alreadyExists("notification delivery already exists")
	case errors.Is(err, store.ErrPushTokenIDTaken):
		return alreadyExists("push token already exists")
	case errors.Is(err, store.ErrPushTokenDeviceTaken):
		return alreadyExists("push token device already registered")
	case errors.Is(err, store.ErrDataInvalidArgument):
		return badRequest("invalid request")
	case errors.Is(err, store.ErrDataEmptyUpdate):
		return badRequest("value must contain at least one field")
	case errors.Is(err, store.ErrDataInvalidInput):
		return badRequest("invalid input")
	case errors.Is(err, store.ErrDataNotFound):
		return notFoundMessage("resource not found")
	case errors.Is(err, store.ErrDataReferenceViolation):
		return failedPrecondition("referenced resource does not exist")
	case errors.Is(err, store.ErrDataConflict):
		return alreadyExists("resource already exists")
	default:
		return internalError(operation, err)
	}
}

func errNilStoreResult() error {
	return errors.New("store returned nil result")
}
