package managedcredentialrun

import (
	"context"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/manageddeviceticket"
)

// Input mirrors ManagedCredentialRunInput in
// apps/server/src/services/redis/managedCredentialCommand.ts.
// Strict JSON decoding rejects any undeclared fields.
type Input struct {
	DeviceID       string  `json:"deviceId"`
	OperationID    string  `json:"operationId"`
	RunWorkspaceID *string `json:"runWorkspaceId,omitempty"`
	UserID         string  `json:"userId"`
	WorkspaceID    *string `json:"workspaceId,omitempty"`
}

// Consumed is the redeemed run grant with its expiration timestamp.
type Consumed = manageddeviceticket.Consumed[Input]

// DeviceIdentity is the authenticating managed device principal.
type DeviceIdentity = manageddeviceticket.DeviceIdentity

// Key builds `managed_credential_run:v1:{digest}` under scope agentRun.
func Key(digest string) string {
	return "managed_credential_run:v1:" + digest
}

// Digest computes the SHA-256 ticket key digest matching Node.
func Digest(ticket string, id DeviceIdentity) string {
	return manageddeviceticket.Digest(ticket, id)
}

// Store implements the managedCredentialRun Redis domain.
type Store struct {
	tickets *manageddeviceticket.Store[Input]
}

// New creates a managedCredentialRun Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{
		tickets: manageddeviceticket.New(mgr, Key, validateInput, scopeOf),
	}
}

// Issue issues a one-use 60s ticket bound to input's device pool using SET NX PX.
func (s *Store) Issue(ctx context.Context, input Input) (string, bool, error) {
	return s.tickets.Issue(ctx, input)
}

// Consume atomically redeems ticket via GETDEL and validates principal binding.
func (s *Store) Consume(ctx context.Context, ticket string, principal DeviceIdentity) (Consumed, bool, error) {
	return s.tickets.Consume(ctx, ticket, principal)
}

func validateInput(in Input) bool {
	if !manageddeviceticket.IsValidDeviceID(in.DeviceID) ||
		!manageddeviceticket.IsValidID(in.OperationID) ||
		!manageddeviceticket.IsValidID(in.UserID) {
		return false
	}
	if in.RunWorkspaceID != nil && !manageddeviceticket.IsValidID(*in.RunWorkspaceID) {
		return false
	}
	if in.WorkspaceID != nil && !manageddeviceticket.IsValidID(*in.WorkspaceID) {
		return false
	}
	return true
}

func scopeOf(in Input) manageddeviceticket.Scope {
	return manageddeviceticket.Scope{
		DeviceID:    in.DeviceID,
		UserID:      in.UserID,
		WorkspaceID: in.WorkspaceID,
	}
}
