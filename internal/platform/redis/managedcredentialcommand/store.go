package managedcredentialcommand

import (
	"context"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/manageddeviceticket"
)

// Input mirrors ManagedCredentialCommandInput in
// apps/server/src/services/redis/managedCredentialCommand.ts.
// Strict JSON decoding rejects any undeclared fields (e.g. plaintext secrets/env).
type Input struct {
	Command        string  `json:"command"`
	CredentialID   int     `json:"credentialId"`
	Cwd            *string `json:"cwd,omitempty"`
	DeviceID       string  `json:"deviceId"`
	Key            string  `json:"key"`
	OperationID    string  `json:"operationId"`
	Sandbox        *bool   `json:"sandbox"`
	SandboxNetwork *bool   `json:"sandboxNetwork"`
	TopicID        string  `json:"topicId"`
	UserID         string  `json:"userId"`
	WorkspaceID    *string `json:"workspaceId,omitempty"`
}

// Consumed is the redeemed command grant with its expiration timestamp.
type Consumed = manageddeviceticket.Consumed[Input]

// DeviceIdentity is the authenticating managed device principal.
type DeviceIdentity = manageddeviceticket.DeviceIdentity

// Key builds `managed_credential_command:v2:{digest}` under scope agentRun.
func Key(digest string) string {
	return "managed_credential_command:v2:" + digest
}

// Digest computes the SHA-256 ticket key digest matching Node.
func Digest(ticket string, id DeviceIdentity) string {
	return manageddeviceticket.Digest(ticket, id)
}

// Store implements the managedCredentialCommand Redis domain.
type Store struct {
	tickets *manageddeviceticket.Store[Input]
}

// New creates a managedCredentialCommand Store.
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
	if in.Command == "" ||
		in.CredentialID <= 0 ||
		!manageddeviceticket.IsValidDeviceID(in.DeviceID) ||
		in.Key == "" ||
		!manageddeviceticket.IsValidID(in.OperationID) ||
		in.Sandbox == nil ||
		in.SandboxNetwork == nil ||
		!manageddeviceticket.IsValidID(in.TopicID) ||
		!manageddeviceticket.IsValidID(in.UserID) {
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
