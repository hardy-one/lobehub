// Package wiring binds the agent domain's stores and application services to
// the in-process builtin tool ports.
package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

func actorFromScope(scope tools.Scope) (app.Actor, error) {
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return app.Actor{}, tools.ErrPermissionDenied
	}
	return app.Actor{
		UserID:      userID,
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
	}, nil
}

func agentStoreFor(db *sql.DB, scope tools.Scope, now func() time.Time) (*store.AgentStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewAgentStore(db, store.AgentStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       now,
	}), nil
}

func agentDocumentStoreFor(
	db *sql.DB,
	scope tools.Scope,
	now func() time.Time,
) (*store.AgentDocumentStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewAgentDocumentStore(db, store.AgentDocumentStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       now,
	}), nil
}

func requireAgentScopeAccess(
	ctx context.Context,
	db *sql.DB,
	scope tools.Scope,
	write bool,
) error {
	if db == nil {
		return fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return tools.ErrPermissionDenied
	}
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if workspaceID == "" {
		return nil
	}
	role, err := store.NewMembershipStore(db).ActiveRole(ctx, workspaceID, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotMember) {
			return tools.ErrPermissionDenied
		}
		return mapAgentToolError(err)
	}
	if write && !core.CanWriteWorkspace(role) {
		return tools.ErrPermissionDenied
	}
	return nil
}

func stringArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	value, _ := args[key].(string)
	return strings.TrimSpace(value)
}

func mapAgentToolError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, store.ErrNilDB) {
		return fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	if kind, ok := app.ErrorKindOf(err); ok {
		switch kind {
		case app.ErrorKindBadRequest:
			return fmt.Errorf("%w: invalid agent input", tools.ErrInvalidInput)
		case app.ErrorKindUnauthenticated:
			return fmt.Errorf("%w: authentication is required", tools.ErrPermissionDenied)
		case app.ErrorKindForbidden:
			return fmt.Errorf("%w: agent operation is not permitted", tools.ErrPermissionDenied)
		case app.ErrorKindNotFound:
			return fmt.Errorf("%w: agent resource not found", tools.ErrNotFound)
		case app.ErrorKindConflict:
			return fmt.Errorf("%w: agent resource conflict", tools.ErrConflict)
		case app.ErrorKindFailedPrecondition:
			return fmt.Errorf("%w: agent operation is not available in the current state", tools.ErrFailedPrecondition)
		case app.ErrorKindUnavailable:
			return fmt.Errorf("%w: agent dependency is unavailable", tools.ErrUnavailable)
		default:
			return err
		}
	}
	switch {
	case errors.Is(err, store.ErrInvalidInput):
		return fmt.Errorf("%w: invalid agent input", tools.ErrInvalidInput)
	case errors.Is(err, store.ErrNotMember), errors.Is(err, store.ErrScopeMismatch):
		return fmt.Errorf("%w: agent operation is not permitted", tools.ErrPermissionDenied)
	case errors.Is(err, store.ErrAgentOwnedGroup), errors.Is(err, store.ErrAgentSharedTransfer):
		return fmt.Errorf("%w: agent operation is not available in the current state", tools.ErrFailedPrecondition)
	case errors.Is(err, store.ErrConflict),
		errors.Is(err, store.ErrAgentIDConflict),
		errors.Is(err, store.ErrAgentSlugConflict),
		errors.Is(err, store.ErrDocumentBindingConflict),
		errors.Is(err, store.ErrAgentTransferInProgress),
		errors.Is(err, store.ErrAgentCopyInProgress),
		errors.Is(err, store.ErrAccountRoutingConflict),
		errors.Is(err, store.ErrAccountAgentConflict),
		errors.Is(err, store.ErrLabelNameConflict),
		errors.Is(err, store.ErrShareSlugConflict),
		errors.Is(err, store.ErrOperationConflict),
		errors.Is(err, store.ErrHistoryJobAssociationConflict):
		return fmt.Errorf("%w: agent resource conflict", tools.ErrConflict)
	case errors.Is(err, store.ErrNotFound),
		errors.Is(err, store.ErrReferenceViolation),
		errors.Is(err, store.ErrLabelNotFound):
		return fmt.Errorf("%w: agent resource not found", tools.ErrNotFound)
	default:
		return err
	}
}
