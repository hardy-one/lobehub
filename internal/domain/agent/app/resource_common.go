package app

import (
	"context"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// ResourceServiceOption customizes DocumentService, ShareService and
// LabelService.
type ResourceServiceOption func(*resourceServiceConfig)

type resourceServiceConfig struct {
	clock                     func() time.Time
	interventionResolvedHook  InterventionResolvedHook
	interventionCancelledHook InterventionCancelledHook
}

// InterventionResolutionEvent is delivered after an intervention batch is
// resolved or cancelled so the AgentRuntime executor can continue a parked
// operation. Items carry the sealed batch rows and Resolution the decision.
type InterventionResolutionEvent struct {
	OperationID string
	BatchID     string
	Source      string
	ActorID     string
	Action      map[string]any
	Items       []*store.AgentInterventionRecord
	Resolution  *store.AgentInterventionResolutionRecord
	Idempotent  bool
}

// InterventionResolvedHook receives resolved intervention batches. Returning
// an error surfaces to the RPC caller so the continuation enqueue can retry.
type InterventionResolvedHook func(ctx context.Context, event InterventionResolutionEvent) error

// InterventionCancelledHook receives cancelled intervention items.
type InterventionCancelledHook func(ctx context.Context, event InterventionResolutionEvent) error

// WithInterventionResolvedHook wires the AgentRuntime continuation hook.
func WithInterventionResolvedHook(hook InterventionResolvedHook) ResourceServiceOption {
	return func(c *resourceServiceConfig) {
		c.interventionResolvedHook = hook
	}
}

// WithInterventionCancelledHook wires the cancellation continuation hook.
func WithInterventionCancelledHook(hook InterventionCancelledHook) ResourceServiceOption {
	return func(c *resourceServiceConfig) {
		c.interventionCancelledHook = hook
	}
}

// WithResourceClock overrides the clock used for persisted resource
// timestamps.
func WithResourceClock(now func() time.Time) ResourceServiceOption {
	return func(c *resourceServiceConfig) {
		if now != nil {
			c.clock = now
		}
	}
}

func newResourceServiceConfig(opts []ResourceServiceOption) resourceServiceConfig {
	cfg := resourceServiceConfig{clock: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

func normalizeResourceListLimit(limit, offset int) (int, int, error) {
	if limit < 0 {
		return 0, 0, badRequest("limit must not be negative")
	}
	if limit > MaxListLimit {
		return 0, 0, badRequest("limit must be at most 100")
	}
	if limit == 0 {
		limit = DefaultListLimit
	}
	if offset < 0 {
		return 0, 0, badRequest("offset must not be negative")
	}
	return limit, offset, nil
}

func trimmedValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
