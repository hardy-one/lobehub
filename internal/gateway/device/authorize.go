package device

import (
	"context"
	"database/sql"

	integrationapp "github.com/hardy-one/lobehub-native/internal/domain/integration/app"
)

// RequestActor is the verified user/workspace identity of a server-to-gateway
// API caller. Request bodies never supply these fields.
type RequestActor struct {
	UserID      string
	WorkspaceID string
}

// Authorizer verifies that an authenticated caller may operate on a device.
type Authorizer interface {
	Authorize(ctx context.Context, actor RequestActor, target Identity, operation string) error
}

// IntegrationAuthorizer reuses the integration DeviceService permission rules
// (personal ownership, workspace managers, and active DeviceExecGrant rows).
type IntegrationAuthorizer struct {
	service *integrationapp.DeviceService
}

// NewIntegrationAuthorizer wires the reusable integration device service over
// the gateway's PostgreSQL connection.
func NewIntegrationAuthorizer(db *sql.DB) *IntegrationAuthorizer {
	return &IntegrationAuthorizer{
		service: integrationapp.NewDeviceService(db),
	}
}

// Authorize applies CheckDeviceExecAccess to the exact target device and
// requires the request actor's workspace to match the selected connection.
func (a *IntegrationAuthorizer) Authorize(
	ctx context.Context,
	actor RequestActor,
	target Identity,
	_ string,
) error {
	if a == nil || a.service == nil || actor.UserID == "" || target.DeviceID == "" {
		return ErrForbidden
	}
	if target.WorkspaceID != "" && actor.WorkspaceID != target.WorkspaceID {
		return ErrForbidden
	}
	if target.WorkspaceID == "" && actor.WorkspaceID != "" {
		return ErrForbidden
	}
	access, err := a.service.CheckDeviceExecAccess(ctx, integrationapp.Actor{
		UserID:      actor.UserID,
		WorkspaceID: actor.WorkspaceID,
	}, target.DeviceID)
	if err != nil || !access.Allowed {
		return ErrForbidden
	}
	return nil
}
