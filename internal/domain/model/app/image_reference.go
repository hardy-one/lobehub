package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

type referenceImage struct {
	data     []byte
	mimeType string
	// base64Data keeps the original base64 payload for data URI inputs so the
	// chat mode normalizes the data URI without re-encoding.
	base64Data string
}

type referenceErrorKind int

const (
	referenceErrorFailed referenceErrorKind = iota
	referenceErrorBlocked
)

type referenceImageError struct {
	kind    referenceErrorKind
	message string
}

func (e *referenceImageError) Error() string { return e.message }

func refFailed(format string, args ...any) error {
	return &referenceImageError{kind: referenceErrorFailed, message: fmt.Sprintf(format, args...)}
}

func refBlocked() error {
	return &referenceImageError{
		kind:    referenceErrorBlocked,
		message: "reference image destination blocked by SSRF policy",
	}
}

// referenceBudget tracks the total decoded/downloaded reference payload of
// one request.
type referenceBudget struct {
	limits ImageReferenceLimits
	total  int64
}

func (b *referenceBudget) add(size int64) error {
	if size > b.limits.MaxImageBytes {
		return refFailed(
			"reference image exceeds the %d-byte limit",
			b.limits.MaxImageBytes,
		)
	}
	if b.total+size > b.limits.MaxTotalBytes {
		return refFailed(
			"reference images exceed the %d-byte total limit",
			b.limits.MaxTotalBytes,
		)
	}
	b.total += size
	return nil
}

var allowedReferenceMimeTypes = map[string]struct{}{
	"image/png":  {},
	"image/jpeg": {},
	"image/webp": {},
	"image/gif":  {},
}

func normalizeImageMimeType(raw string) string {
	value := strings.TrimSpace(raw)
	if index := strings.IndexByte(value, ';'); index >= 0 {
		value = value[:index]
	}
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "image/jpg" {
		return "image/jpeg"
	}
	if _, ok := allowedReferenceMimeTypes[value]; !ok {
		return ""
	}
	return value
}

// sniffImageMimeType inspects image magic bytes. It mirrors the baseline's
// resolveImageMimeTypeFromBytes preference for byte sniffing over the declared
// content type.
func sniffImageMimeType(data []byte) string {
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}):
		return "image/png"
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg"
	case len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))):
		return "image/gif"
	case len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp"
	default:
		return ""
	}
}

func resolveReferenceMimeType(data []byte, declared string) (string, error) {
	if sniffed := sniffImageMimeType(data); sniffed != "" {
		return sniffed, nil
	}
	if normalized := normalizeImageMimeType(declared); normalized != "" {
		return normalized, nil
	}
	return "", refFailed("reference image has an unsupported content type")
}

// parseBase64DataURI parses data:<mime>;base64,<payload>. The baseline uses
// indexOf to avoid regex stack overflows on large data URIs
// (packages/model-runtime/src/utils/uriParser.ts:17-33).
func parseBase64DataURI(raw string) (mimeType, base64Data string) {
	const dataPrefix = "data:"
	const base64Marker = ";base64,"
	if !strings.HasPrefix(raw, dataPrefix) {
		return "", ""
	}
	markerIndex := strings.Index(raw, base64Marker)
	if markerIndex <= len(dataPrefix) {
		return "", ""
	}
	mimeType = raw[len(dataPrefix):markerIndex]
	base64Data = raw[markerIndex+len(base64Marker):]
	return mimeType, base64Data
}

func decodeBase64Reference(encoded string) ([]byte, error) {
	if strings.TrimSpace(encoded) == "" {
		return nil, refFailed("Image URL doesn't contain base64 data")
	}
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		default:
			return r
		}
	}, encoded)
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(cleaned, "="))
	}
	if err != nil || len(decoded) == 0 {
		return nil, refFailed("Image URL doesn't contain base64 data")
	}
	return decoded, nil
}

// resolveReferenceImage converts one reference image source (data URI or
// HTTP(S) URL) into bytes plus a validated image MIME type. Remote URLs are
// fetched through the platform SSRF guard with per-image and total size caps.
func resolveReferenceImage(
	ctx context.Context,
	raw string,
	limits ImageReferenceLimits,
	budget *referenceBudget,
	ssrfClient *ssrf.Client,
) (*referenceImage, error) {
	if strings.HasPrefix(raw, "data:") {
		mimeType, base64Data := parseBase64DataURI(raw)
		if base64Data == "" {
			return nil, refFailed("Image URL doesn't contain base64 data")
		}
		decoded, err := decodeBase64Reference(base64Data)
		if err != nil {
			return nil, err
		}
		if err := budget.add(int64(len(decoded))); err != nil {
			return nil, err
		}
		resolvedMime, err := resolveReferenceMimeType(decoded, mimeType)
		if err != nil {
			return nil, err
		}
		return &referenceImage{
			data:       decoded,
			mimeType:   resolvedMime,
			base64Data: base64Data,
		}, nil
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" {
		return nil, refFailed("unsupported reference image URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, refFailed("unsupported reference image URL")
	}
	return fetchReferenceImage(ctx, raw, limits, budget, ssrfClient)
}

func fetchReferenceImage(
	ctx context.Context,
	rawURL string,
	limits ImageReferenceLimits,
	budget *referenceBudget,
	ssrfClient *ssrf.Client,
) (*referenceImage, error) {
	if ssrfClient == nil {
		return nil, refFailed("reference image fetcher is not configured")
	}
	fetchCtx, cancel := context.WithTimeout(ctx, limits.FetchTimeout)
	defer cancel()

	if err := ssrfClient.ValidateURL(fetchCtx, rawURL); err != nil {
		if errors.Is(err, ssrf.ErrBlocked) {
			return nil, refBlocked()
		}
		return nil, classifyReferenceFetchError(fetchCtx, ctx, err)
	}

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, refFailed("reference image request is invalid")
	}
	req.Header.Set("User-Agent", "LobeHub")
	resp, err := ssrfClient.Do(req)
	if err != nil {
		if errors.Is(err, ssrf.ErrBlocked) {
			return nil, refBlocked()
		}
		return nil, classifyReferenceFetchError(fetchCtx, ctx, err)
	}
	if resp == nil {
		return nil, refFailed("reference image download failed")
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, refFailed("reference image download failed: HTTP %d", resp.StatusCode)
	}

	maxBytes := limits.MaxImageBytes
	if rawLength := strings.TrimSpace(resp.Header.Get("Content-Length")); rawLength != "" {
		if declared, err := strconv.ParseInt(rawLength, 10, 64); err == nil && declared > maxBytes {
			return nil, refFailed("reference image exceeds the %d-byte limit", maxBytes)
		}
	}

	if resp.Body == nil {
		return nil, refFailed("reference image download returned no body")
	}
	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if readErr != nil {
		return nil, classifyReferenceFetchError(fetchCtx, ctx, readErr)
	}
	if int64(len(payload)) > maxBytes {
		return nil, refFailed("reference image exceeds the %d-byte limit", maxBytes)
	}
	if len(payload) == 0 {
		return nil, refFailed("reference image download returned no data")
	}
	if err := budget.add(int64(len(payload))); err != nil {
		return nil, err
	}

	mimeType, err := resolveReferenceMimeType(payload, resp.Header.Get("Content-Type"))
	if err != nil {
		return nil, err
	}
	return &referenceImage{
		data:     payload,
		mimeType: mimeType,
	}, nil
}

func classifyReferenceFetchError(fetchCtx, parent context.Context, err error) error {
	if parent != nil && parent.Err() != nil {
		return parent.Err()
	}
	if fetchCtx != nil && errors.Is(fetchCtx.Err(), context.DeadlineExceeded) {
		return refFailed("reference image download timed out")
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		if parent != nil && parent.Err() != nil {
			return parent.Err()
		}
		return refFailed("reference image download failed")
	}
	return refFailed("reference image download failed")
}

// referenceFetchTimeoutOrDefault keeps context.WithTimeout safe when called
// with zero limits in focused unit tests.
func referenceFetchTimeoutOrDefault(limits ImageReferenceLimits) time.Duration {
	if limits.FetchTimeout > 0 {
		return limits.FetchTimeout
	}
	return DefaultReferenceFetchTimeout
}
