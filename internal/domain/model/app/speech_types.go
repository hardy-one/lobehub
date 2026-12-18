package app

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// TTSAudioFormat is one container format the speech runtime can request and
// return. The set mirrors TTS_AUDIO_FORMATS in
// packages/model-bank/src/standard-parameters/tts.ts:7-17.
type TTSAudioFormat string

const (
	TTSFormatMP3  TTSAudioFormat = "mp3"
	TTSFormatOpus TTSAudioFormat = "opus"
	TTSFormatAAC  TTSAudioFormat = "aac"
	TTSFormatFLAC TTSAudioFormat = "flac"
	TTSFormatWAV  TTSAudioFormat = "wav"
	TTSFormatPCM  TTSAudioFormat = "pcm"
)

// DefaultTTSAudioFormat is applied when neither params.format nor the request
// names a format. Baseline: DEFAULT_TTS_AUDIO_FORMAT = 'mp3'
// (packages/model-bank/src/standard-parameters/tts.ts:12).
const DefaultTTSAudioFormat = TTSFormatMP3

// Speech constants mirrored from the TypeScript baseline.
const (
	// FishAudioDefaultVoiceID is the "no reference voice" sentinel
	// (model-bank/src/const/ttsParameters.ts:233).
	FishAudioDefaultVoiceID = "default"
	// FishAudioMaxInputCharacters caps one gateway Fish Audio request
	// (model-bank/src/const/ttsParameters.ts:413).
	FishAudioMaxInputCharacters = 4096
	// FishAudioMaxInstructionsLength caps delivery directions for directed
	// Fish models (model-bank/src/const/ttsParameters.ts:424).
	FishAudioMaxInstructionsLength = 200

	// DefaultMaxASRAudioBytes is the per-request ASR audio input limit. It
	// matches the OpenAI Whisper 25 MiB upload cap.
	DefaultMaxASRAudioBytes int64 = 25 << 20
	// DefaultSpeechResponseBytes bounds one speech (TTS or ASR) response body.
	DefaultSpeechResponseBytes int64 = 64 << 20
	// DefaultSpeechFetchTimeout bounds one remote ASR audio download.
	DefaultSpeechFetchTimeout = 30 * time.Second
)

var ttsAudioMIMETypes = map[TTSAudioFormat]string{
	TTSFormatAAC:  "audio/aac",
	TTSFormatFLAC: "audio/flac",
	TTSFormatMP3:  "audio/mpeg",
	TTSFormatOpus: "audio/opus",
	TTSFormatPCM:  "audio/pcm",
	TTSFormatWAV:  "audio/wav",
}

var ttsContentTypeMIMETypes = map[string]string{
	"audio/aac":    "audio/aac",
	"audio/aacp":   "audio/aac",
	"audio/flac":   "audio/flac",
	"audio/l16":    "audio/pcm",
	"audio/mp3":    "audio/mpeg",
	"audio/mpeg":   "audio/mpeg",
	"audio/mpeg3":  "audio/mpeg",
	"audio/ogg":    "audio/opus",
	"audio/opus":   "audio/opus",
	"audio/pcm":    "audio/pcm",
	"audio/wav":    "audio/wav",
	"audio/wave":   "audio/wav",
	"audio/x-flac": "audio/flac",
	"audio/x-mp3":  "audio/mpeg",
	"audio/x-mpeg": "audio/mpeg",
	"audio/x-pcm":  "audio/pcm",
	"audio/x-wav":  "audio/wav",
	"audio/x-wave": "audio/wav",
}

// TTSAudioMIME returns the canonical MIME type for a standard TTS format. An
// unknown or empty format falls back to application/octet-stream.
func TTSAudioMIME(format string) string {
	if mime, ok := ttsAudioMIMETypes[TTSAudioFormat(strings.ToLower(strings.TrimSpace(format)))]; ok {
		return mime
	}
	return "application/octet-stream"
}

// normalizeSpeechContentType returns the canonical audio MIME type for a
// response Content-Type header, or "" when it is absent/not audio.
func normalizeSpeechContentType(raw string) string {
	value := strings.TrimSpace(raw)
	if index := strings.IndexByte(value, ';'); index >= 0 {
		value = value[:index]
	}
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return ""
	}
	if mapped, ok := ttsContentTypeMIMETypes[value]; ok {
		return mapped
	}
	if strings.HasPrefix(value, "audio/") {
		return value
	}
	if value == "application/ogg" {
		return "audio/opus"
	}
	if value == "video/mp4" || value == "audio/mp4" {
		return "audio/mp4"
	}
	return ""
}

// TTSParams mirrors RuntimeTTSParams
// (packages/model-bank/src/standard-parameters/tts.ts:97-105). Pointer fields
// distinguish an absent parameter from an explicit zero/empty value, matching
// the baseline's `value === undefined` checks.
type TTSParams struct {
	Emotion      *string  `json:"emotion,omitempty"`
	Format       *string  `json:"format,omitempty"`
	Instructions *string  `json:"instructions,omitempty"`
	Pitch        *float64 `json:"pitch,omitempty"`
	SampleRate   *int     `json:"sampleRate,omitempty"`
	Speed        *float64 `json:"speed,omitempty"`
	Volume       *float64 `json:"volume,omitempty"`
}

// TextToSpeechPayload mirrors TextToSpeechPayload
// (packages/model-runtime/src/types/tts.ts:9-26): input, model, voice,
// optional params, deprecated top-level speed, and voiceIsDefault. Provider,
// Model routing, credentials, headers, and tracing fields reuse the Layer 2B
// assembly contract.
type TextToSpeechPayload struct {
	Input          string     `json:"input"`
	Model          string     `json:"model"`
	Params         *TTSParams `json:"params,omitempty"`
	Speed          *float64   `json:"speed,omitempty"`
	Voice          string     `json:"voice"`
	VoiceIsDefault bool       `json:"voiceIsDefault,omitempty"`

	// Provider selects the manifest used for assembly.
	Provider string
	// RequestModel optionally overrides the upstream model ID after model-id
	// mapping while Model stays the routing model.
	RequestModel string

	Credentials        model.Credential
	EncryptedKeyVaults *string
	ExtraHeaders       map[string]string

	UserID      string
	WorkspaceID string
	Attempt     *model.UsageAttempt

	// TokenBilled is the caller-supplied pricing hint that corresponds to the
	// baseline `isTokenBilledTextToSpeech(pricing)` check. When true,
	// stream_format=sse is requested so the gateway reports
	// speech.audio.done token usage. Pricing/cost lookup is not part of this
	// layer, so callers pass the hint from their model catalog.
	TokenBilled *bool
}

// TextToSpeechResponse mirrors TextToSpeechResponse
// (packages/model-runtime/src/types/tts.ts:38-44): audio bytes, format, and
// normalized usage. MIME exposes the upstream Content-Type (or the format's
// canonical MIME fallback) and Streamed reports whether audio came from an
// SSE speech.audio.delta stream.
type TextToSpeechResponse struct {
	Audio    []byte         `json:"audio"`
	Format   TTSAudioFormat `json:"format"`
	MIME     string         `json:"mime,omitempty"`
	Streamed bool           `json:"streamed,omitempty"`
	Usage    *ModelUsage    `json:"usage,omitempty"`
}

// ASRPayload mirrors ASRPayload (packages/model-runtime/src/types/asr.ts:4-35)
// with a Go-native audio source. Exactly one of File (raw bytes) or FileURL
// (data: URI, http://, or https://) must be provided.
type ASRPayload struct {
	// File is the raw audio content. Baseline ASRPayload.file is a Blob.
	File []byte
	// FileURL is an alternative source: a data:<mime>;base64,... URI or an
	// http(s) URL fetched through the SSRF guard.
	FileURL string
	// FileName is the multipart filename. Defaults to the URL basename when
	// FileURL is used, otherwise "audio" (baseline fileName || 'audio').
	FileName string
	// ContentType optionally declares the audio MIME type; magic bytes and
	// filename extension are used as fallbacks.
	ContentType string

	Language       string   `json:"language,omitempty"`
	Model          string   `json:"model"`
	Prompt         string   `json:"prompt,omitempty"`
	ResponseFormat string   `json:"responseFormat,omitempty"`
	Temperature    *float64 `json:"temperature,omitempty"`

	Provider     string
	RequestModel string

	Credentials        model.Credential
	EncryptedKeyVaults *string
	ExtraHeaders       map[string]string

	UserID      string
	WorkspaceID string
	Attempt     *model.UsageAttempt
}

// ASRSegment is one verbose_json segment from POST /audio/transcriptions.
type ASRSegment struct {
	ID               int      `json:"id"`
	Seek             int      `json:"seek,omitempty"`
	Start            float64  `json:"start"`
	End              float64  `json:"end"`
	Text             string   `json:"text"`
	Tokens           []int    `json:"tokens,omitempty"`
	Temperature      float64  `json:"temperature,omitempty"`
	AvgLogprob       *float64 `json:"avg_logprob,omitempty"`
	CompressionRatio *float64 `json:"compression_ratio,omitempty"`
	NoSpeechProb     *float64 `json:"no_speech_prob,omitempty"`
}

// ASRResponse mirrors ASRResponse (packages/model-runtime/src/types/asr.ts:48-53)
// and exposes the extra verbose_json fields as additive extensions.
type ASRResponse struct {
	Text     string       `json:"text"`
	Task     string       `json:"task,omitempty"`
	Language string       `json:"language,omitempty"`
	Duration *float64     `json:"duration,omitempty"`
	Segments []ASRSegment `json:"segments,omitempty"`
	Usage    *ModelUsage  `json:"usage,omitempty"`
}

// SpeechLimits overrides the speech runtime guardrails. Zero values select the
// Default* constants.
type SpeechLimits struct {
	// MaxResponseBytes caps one TTS/ASR response body (default 64 MiB).
	MaxResponseBytes int64
	// MaxAudioBytes caps one ASR audio input (default 25 MiB).
	MaxAudioBytes int64
	// FetchTimeout bounds one remote ASR audio download (default 30s).
	FetchTimeout time.Duration
}

func (l SpeechLimits) withDefaults() SpeechLimits {
	if l.MaxResponseBytes <= 0 {
		l.MaxResponseBytes = DefaultSpeechResponseBytes
	}
	if l.MaxAudioBytes <= 0 {
		l.MaxAudioBytes = DefaultMaxASRAudioBytes
	}
	if l.FetchTimeout <= 0 {
		l.FetchTimeout = DefaultSpeechFetchTimeout
	}
	return l
}

// SpeechOptions wires the injectable dependencies of a SpeechRuntime. It
// mirrors ImageOptions so speech shares registry, credentials, SSRF, HTTP,
// tracing, and logging configuration with the chat and image surfaces.
type SpeechOptions struct {
	Registry           *providers.Registry
	CredentialResolver model.CredentialResolver
	Tracer             trace.Tracer
	HTTPClient         *http.Client
	SSRFClient         *ssrf.Client
	SSRFConfig         *ssrf.Config
	Logger             *slog.Logger
	Limits             SpeechLimits
}
