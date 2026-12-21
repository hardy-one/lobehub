// Package wiring binds the integration domain's stores and application
// services to the in-process tool ports.
package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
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

func mapIntegrationToolError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, store.ErrNilDB) {
		return fmt.Errorf("%w: integration database is not configured", tools.ErrUnavailable)
	}
	if appErr, ok := app.ErrorKindOf(err); ok {
		switch appErr {
		case app.ErrorKindBadRequest:
			return fmt.Errorf("%w: invalid integration input", tools.ErrInvalidInput)
		case app.ErrorKindUnauthenticated:
			return fmt.Errorf("%w: authentication is required", tools.ErrPermissionDenied)
		case app.ErrorKindForbidden:
			return fmt.Errorf("%w: integration operation is not permitted", tools.ErrPermissionDenied)
		case app.ErrorKindNotFound:
			return fmt.Errorf("%w: integration resource not found", tools.ErrNotFound)
		case app.ErrorKindConflict:
			return fmt.Errorf("%w: integration resource conflict", tools.ErrConflict)
		case app.ErrorKindFailedPrecondition:
			return fmt.Errorf("%w: integration operation is not available in the current state", tools.ErrFailedPrecondition)
		case app.ErrorKindUnavailable:
			return fmt.Errorf("%w: integration dependency is unavailable", tools.ErrUnavailable)
		default:
			return err
		}
	}
	switch {
	case errors.Is(err, store.ErrInvalidInput):
		return fmt.Errorf("%w: invalid integration input", tools.ErrInvalidInput)
	case errors.Is(err, store.ErrScopeMismatch), errors.Is(err, store.ErrNotMember):
		return fmt.Errorf("%w: integration operation is not permitted", tools.ErrPermissionDenied)
	case errors.Is(err, store.ErrConflict),
		errors.Is(err, store.ErrDeviceConflict),
		errors.Is(err, store.ErrConnectorConflict),
		errors.Is(err, store.ErrConnectorLinkNameTaken),
		errors.Is(err, store.ErrConnectorToolConflict),
		errors.Is(err, store.ErrWebhookDedupeConflict),
		errors.Is(err, store.ErrBotProviderApplicationConflict),
		errors.Is(err, store.ErrSystemBotProviderConflict),
		errors.Is(err, store.ErrInstallationConflict),
		errors.Is(err, store.ErrLinkIdentityConflict),
		errors.Is(err, store.ErrLinkApplicationConflict),
		errors.Is(err, store.ErrInboxSourceConflict),
		errors.Is(err, store.ErrAgentMailConflict),
		errors.Is(err, store.ErrPluginConflict),
		errors.Is(err, store.ErrSkillIDConflict),
		errors.Is(err, store.ErrSkillNameConflict),
		errors.Is(err, store.ErrSkillVersionConflict),
		errors.Is(err, store.ErrSkillVersionStale),
		errors.Is(err, store.ErrSkillBindingConflict),
		errors.Is(err, store.ErrManagedDeviceConflict),
		errors.Is(err, store.ErrPrivateDeviceConflict):
		return fmt.Errorf("%w: integration resource conflict", tools.ErrConflict)
	case errors.Is(err, store.ErrNotFound),
		errors.Is(err, store.ErrReferenceViolation),
		errors.Is(err, store.ErrConnectorLinkNotFound):
		return fmt.Errorf("%w: integration resource not found", tools.ErrNotFound)
	default:
		return err
	}
}

func dbReady(db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("%w: integration database is not configured", tools.ErrUnavailable)
	}
	return nil
}
