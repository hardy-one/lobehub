package app

import (
	"context"
	"fmt"
	"time"
)

type imagePollOutcome struct {
	// Status is "pending", "success", or "failed".
	Status string
	Result *CreateImageResponse
	Err    *Error
}

type imagePollingConfig struct {
	initialInterval        time.Duration
	maxInterval            time.Duration
	backoffMultiplier      float64
	maxConsecutiveFailures int
	maxRetries             int
}

func (g *ImageGenerator) imagePollingConfig() imagePollingConfig {
	base := ImagePollingOptions{}
	if g != nil {
		base = g.polling
	}
	base = base.withDefaults()
	return imagePollingConfig{
		initialInterval:        base.InitialInterval,
		maxInterval:            base.MaxInterval,
		backoffMultiplier:      base.BackoffMultiplier,
		maxConsecutiveFailures: base.MaxConsecutiveFailures,
		maxRetries:             base.MaxRetries,
	}
}

// runImagePolling mirrors asyncifyPolling (utils/asyncifyPolling.ts): pending
// outcomes sleep with exponential backoff, task failures stop immediately, and
// query errors retry until MaxConsecutiveFailures. The caller context bounds
// the loop.
func (g *ImageGenerator) runImagePolling(
	ctx context.Context,
	info runtimeErrorInfo,
	config imagePollingConfig,
	query func(context.Context) (imagePollOutcome, *Error),
) (*CreateImageResponse, *Error) {
	attempts := 0
	consecutiveFailures := 0
	interval := config.initialInterval
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	if config.maxInterval <= 0 {
		config.maxInterval = 5 * time.Second
	}
	if config.backoffMultiplier <= 0 {
		config.backoffMultiplier = 1.5
	}
	if config.maxConsecutiveFailures <= 0 {
		config.maxConsecutiveFailures = 3
	}

	for {
		if ctx != nil && ctx.Err() != nil {
			return nil, canceledRequestError(info, ctx.Err())
		}
		outcome, queryErr := query(ctx)
		if queryErr != nil {
			if queryErr.Kind == ErrorKindCanceled {
				return nil, queryErr
			}
			consecutiveFailures++
			if consecutiveFailures >= config.maxConsecutiveFailures {
				wrapped := *queryErr
				wrapped.Message = redactText(
					fmt.Sprintf(
						"Failed to execute polling function after %d consecutive attempts: %s",
						consecutiveFailures,
						queryErr.Message,
					),
					info.secrets...,
				)
				return nil, &wrapped
			}
		} else {
			consecutiveFailures = 0
			switch outcome.Status {
			case "success":
				return outcome.Result, nil
			case "failed":
				if outcome.Err != nil {
					return nil, outcome.Err
				}
				return nil, info.err(ErrorKindUpstreamBiz, "Image generation failed", nil)
			}
		}

		attempts++
		if config.maxRetries > 0 && attempts >= config.maxRetries {
			return nil, info.err(
				ErrorKindUpstreamBiz,
				fmt.Sprintf("Task timeout after %d attempts", config.maxRetries),
				nil,
			)
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, canceledRequestError(info, ctx.Err())
		case <-timer.C:
		}
		next := time.Duration(float64(interval) * config.backoffMultiplier)
		if next > config.maxInterval {
			next = config.maxInterval
		}
		if next < interval {
			next = interval
		}
		interval = next
	}
}

func withPollingOverrides(
	base imagePollingConfig,
	maxConsecutiveFailures int,
	maxRetries int,
	backoffMultiplier float64,
) imagePollingConfig {
	if maxConsecutiveFailures > 0 {
		base.maxConsecutiveFailures = maxConsecutiveFailures
	}
	if maxRetries > 0 {
		base.maxRetries = maxRetries
	}
	if backoffMultiplier > 0 {
		base.backoffMultiplier = backoffMultiplier
	}
	return base
}
