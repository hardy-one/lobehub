package device

import (
	"context"
	"errors"
	"strings"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/manageddeviceticket"
)

const deviceTicketKeyPrefix = "gateway:device-ticket:"

// DeviceTicketGrant is the strict one-use grant stored by the shared managed
// device ticket protocol.
type DeviceTicketGrant struct {
	DeviceID    string  `json:"deviceId"`
	UserID      string  `json:"userId"`
	WorkspaceID *string `json:"workspaceId,omitempty"`
}

// TicketService issues and consumes one-use device connection tickets through
// the existing platform/redis/manageddeviceticket implementation.
type TicketService struct {
	store *manageddeviceticket.Store[DeviceTicketGrant]
}

// NewTicketService builds the ticket service over Redis.
func NewTicketService(mgr *platformredis.Manager) (*TicketService, error) {
	if mgr == nil {
		return nil, errors.New("device: redis manager is required")
	}
	store := manageddeviceticket.New[DeviceTicketGrant](
		mgr,
		func(digest string) string { return deviceTicketKeyPrefix + digest },
		validateTicketGrant,
		ticketScope,
	)
	return &TicketService{store: store}, nil
}

func validateTicketGrant(grant DeviceTicketGrant) bool {
	if !manageddeviceticket.IsValidID(grant.DeviceID) ||
		len(grant.DeviceID) > 64 ||
		!manageddeviceticket.IsValidID(grant.UserID) {
		return false
	}
	if grant.WorkspaceID != nil {
		return manageddeviceticket.IsValidID(*grant.WorkspaceID)
	}
	return true
}

func ticketScope(grant DeviceTicketGrant) manageddeviceticket.Scope {
	return manageddeviceticket.Scope{
		DeviceID:    grant.DeviceID,
		UserID:      grant.UserID,
		WorkspaceID: grant.WorkspaceID,
	}
}

// Issue creates a short-lived one-use ticket bound to the exact device and
// principal. The same protocol handles personal and workspace scopes.
func (s *TicketService) Issue(ctx context.Context, grant DeviceTicketGrant) (string, bool, error) {
	if s == nil || s.store == nil {
		return "", false, errors.New("device: ticket service is not configured")
	}
	return s.store.Issue(ctx, grant)
}

// Consume redeems a ticket atomically and returns its grant only to the same
// device and principal it was issued for.
func (s *TicketService) Consume(
	ctx context.Context,
	ticket, deviceID, userID, workspaceID string,
) (*DeviceTicketGrant, bool, error) {
	if s == nil || s.store == nil {
		return nil, false, errors.New("device: ticket service is not configured")
	}
	var workspace *string
	if trimmed := strings.TrimSpace(workspaceID); trimmed != "" {
		workspace = &trimmed
	}
	sub := strings.TrimSpace(userID)
	if workspace != nil {
		sub = *workspace
	}
	consumed, ok, err := s.store.Consume(ctx, ticket, manageddeviceticket.DeviceIdentity{
		DeviceID:    deviceID,
		Sub:         sub,
		WorkspaceID: workspace,
	})
	if err != nil || !ok {
		return nil, false, err
	}
	grant := consumed.Grant
	return &grant, true, nil
}
