package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// resolvedMusicPollingOptions applies the baseline polling defaults.
func resolvedMusicPollingOptions(options MusicPollingOptions) MusicPollingOptions {
	if options.MaxAttempts <= 0 {
		options.MaxAttempts = DefaultMusicPollMaxAttempts
	}
	if options.PollInterval <= 0 {
		options.PollInterval = DefaultMusicPollInterval
	}
	if options.Timeout <= 0 {
		options.Timeout = DefaultMusicPollTimeout
	}
	if options.Provider == "" {
		options.Provider = "fal"
	}
	return options
}

func sleepWithMusicContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func musicFailedPollError(info runtimeErrorInfo, result *PollMusicStatusResult) *Error {
	taskID := info.taskID
	kind := ErrorKindUpstreamBiz
	if result.StatusCode != 0 {
		kind = ErrorKindUpstreamHTTP
	}
	return &Error{
		Kind:       kind,
		Message:    redactText(result.Error, info.secrets...),
		Provider:   info.provider,
		Model:      info.model,
		Protocol:   info.protocol,
		AuthScheme: info.authScheme,
		StatusCode: result.StatusCode,
		ErrorType:  result.ErrorType,
		TaskID:     taskID,
	}
}

func musicPollTimeoutError(info runtimeErrorInfo, options MusicPollingOptions) *Error {
	return &Error{
		Kind:       ErrorKindUpstreamNetwork,
		Message:    fmt.Sprintf("Music generation did not finish within %dms / %d polls", options.Timeout.Milliseconds(), options.MaxAttempts),
		Provider:   info.provider,
		Model:      info.model,
		Protocol:   info.protocol,
		AuthScheme: info.authScheme,
		ErrorType:  providers.ErrorProviderNetwork,
		TaskID:     info.taskID,
	}
}

// WaitForMusicCompletion polls an asynchronous music task until it succeeds,
// fails, or exceeds its time / attempt budget. The poll function receives a
// context bounded by the remaining budget (and by ctx). Failures and timeouts
// are returned as typed *Error values with the baseline normalized
// ErrorType/Provider/TaskID contract.
//
// Baseline: waitForMusicCompletion
// (packages/model-runtime/src/utils/musicPolling.ts:26-83).
func WaitForMusicCompletion(
	ctx context.Context,
	poll func(context.Context) (*PollMusicStatusResult, error),
	options MusicPollingOptions,
) ([]MusicTrack, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	options = resolvedMusicPollingOptions(options)
	info := runtimeErrorInfo{
		provider: options.Provider,
		model:    options.Model,
		taskID:   options.TaskID,
	}
	if options.Provider == "" {
		info.provider = "fal"
	}
	if poll == nil {
		return nil, info.err(ErrorKindInvalidInput, "music poll function is required", nil)
	}

	deadline := time.Now().Add(options.Timeout)

	for attempt := 1; attempt <= options.MaxAttempts; attempt++ {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			remaining = time.Millisecond
		}
		pollCtx, cancel := context.WithTimeout(ctx, remaining)
		result, err := poll(pollCtx)
		pollDeadlineExceeded := errors.Is(pollCtx.Err(), context.DeadlineExceeded)
		cancel()

		if err != nil {
			if ctx.Err() != nil {
				return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
			}
			if pollDeadlineExceeded || !time.Now().Before(deadline) {
				break
			}
			return nil, err
		}
		if result == nil {
			return nil, info.err(
				ErrorKindMusicResponseInvalid,
				"Invalid music poll result: empty response",
				nil,
			)
		}

		switch result.Status {
		case MusicStatusSuccess:
			tracks := result.Tracks
			if tracks == nil {
				tracks = []MusicTrack{}
			}
			return tracks, nil
		case MusicStatusFailed:
			return nil, musicFailedPollError(info, result)
		}

		if attempt == options.MaxAttempts || time.Now().Add(options.PollInterval).After(deadline) {
			break
		}
		if err := sleepWithMusicContext(ctx, options.PollInterval); err != nil {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
	}

	return nil, musicPollTimeoutError(info, options)
}
