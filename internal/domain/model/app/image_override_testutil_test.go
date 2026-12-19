package app_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func newEmbeddedImageGenerator(t *testing.T, options app.ImageOptions) *app.ImageGenerator {
	t.Helper()
	if options.Registry == nil {
		registry, err := providers.Load()
		if err != nil {
			t.Fatalf("load embedded manifests: %v", err)
		}
		options.Registry = registry
	}
	if options.SSRFClient == nil {
		options.SSRFClient = allowLoopbackSSRF(t)
	}
	if options.Logger == nil {
		options.Logger = discardLogger()
	}
	if options.Polling == (app.ImagePollingOptions{}) {
		options.Polling = app.ImagePollingOptions{
			InitialInterval:        time.Millisecond,
			MaxInterval:            2 * time.Millisecond,
			BackoffMultiplier:      1.5,
			MaxConsecutiveFailures: 3,
		}
	}
	return newImageGenerator(t, options)
}
