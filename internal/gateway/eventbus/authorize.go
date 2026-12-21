package eventbus

import (
	"context"
	"errors"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
)

var (
	ErrUnauthorized = errors.New("eventbus: authentication required")
	ErrForbidden    = errors.New("eventbus: stream access denied")
)

// Authorizer decides whether an authenticated actor may subscribe to a stream.
type Authorizer interface {
	Authorize(ctx context.Context, actor *kernel.ActorContext, info *eventstream.StreamInfo) error
}

// StreamAuthorizer enforces personal ownership and workspace membership. It
// reuses the edge authn workspace port instead of duplicating membership SQL.
type StreamAuthorizer struct {
	Workspace authn.WorkspaceAccessPort
}

// Authorize requires personal streams to belong to the actor and workspace
// streams to carry the actor's selected workspace plus an active membership.
func (a *StreamAuthorizer) Authorize(
	ctx context.Context,
	actor *kernel.ActorContext,
	info *eventstream.StreamInfo,
) error {
	if actor == nil || actor.UserID() == "" {
		return ErrUnauthorized
	}
	if info == nil {
		return ErrForbidden
	}
	if info.WorkspaceID != "" {
		if actor.WorkspaceID() == "" || actor.WorkspaceID() != info.WorkspaceID {
			return ErrForbidden
		}
		if a != nil && a.Workspace != nil {
			allowed, err := a.Workspace.HasActiveWorkspaceMembership(
				ctx,
				actor.UserID(),
				info.WorkspaceID,
			)
			if err != nil || !allowed {
				return ErrForbidden
			}
		}
		return nil
	}
	if info.OwnerUserID == "" || info.OwnerUserID != actor.UserID() {
		return ErrForbidden
	}
	return nil
}
