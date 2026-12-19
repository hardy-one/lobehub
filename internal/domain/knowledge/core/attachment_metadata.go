package core

import (
	"encoding/json"
	"math"
	"strings"
)

// NormalizeAudioDurationMs mirrors normalizeAudioDurationMs in
// packages/token-estimator/src/audio.ts (re-exported by @lobechat/utils/audio).
// Only positive finite numbers survive; the value is rounded up to whole
// milliseconds (JS Math.ceil). Non-numeric values (including numeric strings),
// NaN, infinities and non-positive values return nil (baseline undefined).
func NormalizeAudioDurationMs(value any) *float64 {
	duration, ok := toJSNumber(value)
	if !ok || duration <= 0 {
		return nil
	}
	ceil := math.Ceil(duration)
	return &ceil
}

// ReadAudioDurationMs mirrors readAudioDurationMs: it reads only the
// supported `durationMs` field from a metadata object. Null/non-object/array
// metadata or any other field (e.g. `duration`) returns nil.
func ReadAudioDurationMs(metadata any) *float64 {
	object := metadataObject(metadata)
	if object == nil {
		return nil
	}
	return NormalizeAudioDurationMs(object["durationMs"])
}

// ReadOriginalCharCount mirrors readOriginalCharCount in
// packages/database/src/utils/parsedDocument.ts: it reads
// metadata.originalCharCount and returns it only when it is a finite JS
// number; absent, non-numeric, NaN and infinite values return nil.
func ReadOriginalCharCount(metadata any) *float64 {
	object := metadataObject(metadata)
	if object == nil {
		return nil
	}
	value, ok := object["originalCharCount"]
	if !ok {
		return nil
	}
	count, ok := toJSNumber(value)
	if !ok {
		return nil
	}
	return &count
}

// GetAudioMetadata mirrors getAudioMetadata in
// apps/server/src/services/file/resolveAttachments.ts:
//
//   - codec is present only when metadata.codec is a string;
//   - durationMs comes from ReadAudioDurationMs;
//   - mimeType is metadata.mimeType when it is a string, else fileType.
func GetAudioMetadata(metadata any, fileType string) AudioMetadata {
	object := metadataObject(metadata)
	var codec *string
	mimeType := fileType
	if object != nil {
		if value, ok := object["codec"].(string); ok {
			codec = &value
		}
		if value, ok := object["mimeType"].(string); ok {
			mimeType = value
		}
	}
	return AudioMetadata{
		Codec:      codec,
		DurationMs: ReadAudioDurationMs(metadata),
		MimeType:   mimeType,
	}
}

// GetFileProxyURL mirrors getFileProxyUrl in apps/server/src/services/file/index.ts:
//
//	`${base.replace(/\/+$/, '')}/f/${fileId}`
//
// The baseline does not percent-encode fileId, so the id is concatenated
// verbatim (query, slash, `%` and Unicode characters are preserved). All
// trailing slashes on base are dropped; an empty base yields `/f/<id>`.
func GetFileProxyURL(baseURL, fileID string) string {
	return strings.TrimRight(baseURL, "/") + "/f/" + fileID
}

// ResolveFileProxyBaseURL mirrors `(LOBEHUB_URL || APP_URL)` from
// getFileProxyUrl. LOBEHUB_URL is trimmed like packages/env/src/app.ts
// (`process.env.LOBEHUB_URL?.trim() || undefined`) and wins when non-empty;
// otherwise APP_URL is used as-is. No environment is read here.
func ResolveFileProxyBaseURL(lobeHubURL, appURL string) string {
	trimmedLobeHubURL := strings.TrimSpace(lobeHubURL)
	if trimmedLobeHubURL != "" {
		return trimmedLobeHubURL
	}
	return appURL
}

// NewFileProxyURLBuilder builds a FileProxyURLBuilder from the two app config
// values. It selects LOBEHUB_URL over APP_URL and trims trailing slashes on
// every call, matching getFileProxyUrl.
func NewFileProxyURLBuilder(lobeHubURL, appURL string) FileProxyURLBuilder {
	baseURL := ResolveFileProxyBaseURL(lobeHubURL, appURL)
	return FileProxyURLBuilderFunc(func(fileID string) string {
		return GetFileProxyURL(baseURL, fileID)
	})
}

func metadataObject(metadata any) map[string]any {
	object, ok := metadata.(map[string]any)
	if !ok {
		return nil
	}
	return object
}

// toJSNumber converts Go numeric representations of JSON numbers to float64
// while rejecting NaN and infinities (JS typeof === 'number' plus
// Number.isFinite). Numeric strings stay rejected, matching baseline.
func toJSNumber(value any) (float64, bool) {
	var number float64
	switch typed := value.(type) {
	case float64:
		number = typed
	case float32:
		number = float64(typed)
	case int:
		number = float64(typed)
	case int8:
		number = float64(typed)
	case int16:
		number = float64(typed)
	case int32:
		number = float64(typed)
	case int64:
		number = float64(typed)
	case uint:
		number = float64(typed)
	case uint8:
		number = float64(typed)
	case uint16:
		number = float64(typed)
	case uint32:
		number = float64(typed)
	case uint64:
		number = float64(typed)
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		number = parsed
	default:
		return 0, false
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return number, true
}
