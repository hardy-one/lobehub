package wiring

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

// NoopResourceEventPublisher is the default resource-event writer until a
// realtime transport (Redis Streams / WebSocket fan-out) is wired. It keeps
// the write-side hook visible without pretending to deliver events.
type NoopResourceEventPublisher struct{}

// PublishResourceEvent discards the event.
func (NoopResourceEventPublisher) PublishResourceEvent(
	context.Context,
	app.ResourceEvent,
) error {
	return nil
}
