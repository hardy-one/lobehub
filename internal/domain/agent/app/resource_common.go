package app

import (
	"strings"
	"time"
)

// ResourceServiceOption customizes DocumentService, ShareService and
// LabelService.
type ResourceServiceOption func(*resourceServiceConfig)

type resourceServiceConfig struct {
	clock func() time.Time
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
