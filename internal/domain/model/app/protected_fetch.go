package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// fetchProtectedResource downloads one remote reference resource (image or
// audio) through the platform SSRF guard with a bounded byte cap and timeout.
// It is shared by the image reference resolver and the ASR audio source
// resolver. Errors are *referenceImageError values so callers can map them to
// their surface-specific typed error kinds without re-implementing validation.
func fetchProtectedResource(
	ctx context.Context,
	rawURL string,
	label string,
	maxBytes int64,
	timeout time.Duration,
	ssrfClient *ssrf.Client,
) ([]byte, string, error) {
	if ssrfClient == nil {
		return nil, "", refFailed("%s fetcher is not configured", label)
	}
	if timeout <= 0 {
		timeout = DefaultReferenceFetchTimeout
	}
	fetchCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := ssrfClient.ValidateURL(fetchCtx, rawURL); err != nil {
		if errors.Is(err, ssrf.ErrBlocked) {
			return nil, "", refBlocked()
		}
		return nil, "", classifyProtectedFetchError(fetchCtx, ctx, err, label)
	}

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", refFailed("%s request is invalid", label)
	}
	req.Header.Set("User-Agent", "LobeHub")
	resp, err := ssrfClient.Do(req)
	if err != nil {
		if errors.Is(err, ssrf.ErrBlocked) {
			return nil, "", refBlocked()
		}
		return nil, "", classifyProtectedFetchError(fetchCtx, ctx, err, label)
	}
	if resp == nil {
		return nil, "", refFailed("%s download failed", label)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, "", refFailed("%s download failed: HTTP %d", label, resp.StatusCode)
	}

	if rawLength := strings.TrimSpace(resp.Header.Get("Content-Length")); rawLength != "" {
		if declared, parseErr := strconv.ParseInt(rawLength, 10, 64); parseErr == nil && declared > maxBytes {
			return nil, "", refFailed("%s exceeds the %d-byte limit", label, maxBytes)
		}
	}

	if resp.Body == nil {
		return nil, "", refFailed("%s download returned no body", label)
	}
	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if readErr != nil {
		return nil, "", classifyProtectedFetchError(fetchCtx, ctx, readErr, label)
	}
	if int64(len(payload)) > maxBytes {
		return nil, "", refFailed("%s exceeds the %d-byte limit", label, maxBytes)
	}
	if len(payload) == 0 {
		return nil, "", refFailed("%s download returned no data", label)
	}
	return payload, resp.Header.Get("Content-Type"), nil
}

func classifyProtectedFetchError(fetchCtx, parent context.Context, err error, label string) error {
	if parent != nil && parent.Err() != nil {
		return parent.Err()
	}
	if fetchCtx != nil && errors.Is(fetchCtx.Err(), context.DeadlineExceeded) {
		return refFailed("%s download timed out", label)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		if parent != nil && parent.Err() != nil {
			return parent.Err()
		}
		return refFailed("%s download failed", label)
	}
	return refFailed("%s download failed", label)
}
