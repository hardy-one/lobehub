package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	elevenLabsDefaultBaseURL     = "https://api.elevenlabs.io"
	elevenLabsDefaultVoiceID     = "CwhRBWXzGAHq8TQ4Fs17"
	elevenLabsMaxInputCharacters = 4096
	elevenLabsFallbackVoiceTTL   = time.Hour
	elevenLabsFallbackVoiceLimit = 500
	elevenLabsNoAccountVoiceHint = "The default voice is not available to this ElevenLabs account and no usable voice was found in it (the key needs the voices_read permission to look one up): pass a voice you own with --voice."
	elevenLabsPaidVoiceHint      = "Free-tier ElevenLabs keys cannot use Voice Library voices (such as Talia) through the API: upgrade the plan, or pass the default voice or a voice you own with --voice."
)

var elevenLabsVoiceIDs = map[string]struct{}{
	"CwhRBWXzGAHq8TQ4Fs17": {},
	"gOupLcAkjEnguROwi4oS": {},
	"OZ0L6eISlOejga3XjDFt": {},
	"WQP7cQUF5aAS6Axh5yaa": {},
	"jSuBIjxMKhqIfb0wCK1F": {},
	"6WwXjDDEMyNmFG95zycZ": {},
	"fs2OqxduwXgp9foh2xjK": {},
	"dvbL7qkNGZY1IqPGZAjM": {},
	"10NkTYmU7tSz3Kkl3Lex": {},
	"ktkP7Nsj67dw2zcplQYt": {},
	"BFd5oBc2DDna33pSi4Gf": {},
	"QtY3JBOUKEB5xzrRfOKc": {},
	"7QN34D2r3hCNwbOYIeK0": {},
	"g7LVvkPWALzPxOQbF6OE": {},
	"l7kNoIfnJKPg7779LI2t": {},
	"AaOhDHYJ1XLZk74lXhdE": {},
	"8dEUmyPMdDdK91vboYih": {},
	"fnYMz3F5gMEDGMWcH1ex": {},
	"22N9cF8z0o7y23njdyaY": {},
	"FrS6cKLB1wg4WYgPa9GW": {},
}

type elevenLabsOutputFormatEntry struct {
	defaultFormat string
	sampleRates   map[int]string
}

var elevenLabsOutputFormats = map[TTSAudioFormat]elevenLabsOutputFormatEntry{
	TTSFormatMP3: {
		defaultFormat: "mp3_44100_128",
		sampleRates: map[int]string{
			22050: "mp3_22050_32",
			24000: "mp3_24000_48",
		},
	},
	TTSFormatOpus: {
		defaultFormat: "opus_48000_128",
	},
	TTSFormatPCM: {
		defaultFormat: "pcm_24000",
		sampleRates: map[int]string{
			8000:  "pcm_8000",
			16000: "pcm_16000",
			22050: "pcm_22050",
			24000: "pcm_24000",
			44100: "pcm_44100",
			48000: "pcm_48000",
		},
	},
	TTSFormatWAV: {
		defaultFormat: "wav_44100",
		sampleRates: map[int]string{
			8000:  "wav_8000",
			16000: "wav_16000",
			22050: "wav_22050",
			24000: "wav_24000",
			44100: "wav_44100",
			48000: "wav_48000",
		},
	},
}

var elevenLabsHTTPErrorTypes = map[int]providers.ErrorType{
	401: providers.ErrorInvalidAPIKey,
	402: providers.ErrorInsufficientQuota,
	403: providers.ErrorPermissionDenied,
	429: providers.ErrorRateLimitExceeded,
}

var elevenLabsDetailStatusTypes = map[string]providers.ErrorType{
	"concurrent_limit_exceeded":    providers.ErrorRateLimitExceeded,
	"insufficient_credits":         providers.ErrorInsufficientQuota,
	"invalid_api_key":              providers.ErrorInvalidAPIKey,
	"missing_permissions":          providers.ErrorPermissionDenied,
	"payment_required":             providers.ErrorInsufficientQuota,
	"quota_exceeded":               providers.ErrorInsufficientQuota,
	"rate_limit_exceeded":          providers.ErrorRateLimitExceeded,
	"system_busy":                  providers.ErrorRateLimitExceeded,
	"too_many_concurrent_requests": providers.ErrorRateLimitExceeded,
}

var elevenLabsVoiceUnavailableCodes = map[string]struct{}{
	"paid_plan_required":   {},
	"payment_required":     {},
	"voice_does_not_exist": {},
	"voice_not_found":      {},
}

var elevenLabsQuotaCodes = map[string]struct{}{
	"insufficient_credits": {},
	"quota_exceeded":       {},
}

type elevenLabsFallbackEntry struct {
	expiresAt time.Time
	voice     string
}

var elevenLabsFallbackCache = struct {
	mu      sync.Mutex
	entries map[string]elevenLabsFallbackEntry
}{entries: map[string]elevenLabsFallbackEntry{}}

// ClearElevenLabsFallbackVoices forgets every cached fallback voice. It
// mirrors the baseline test helper clearElevenLabsFallbackVoices.
func ClearElevenLabsFallbackVoices() {
	elevenLabsFallbackCache.mu.Lock()
	defer elevenLabsFallbackCache.mu.Unlock()
	elevenLabsFallbackCache.entries = map[string]elevenLabsFallbackEntry{}
}

func normalizeElevenLabsBaseURL(baseURL string) string {
	value := normalizeTrailingSlashes(baseURL)
	if value == "" {
		value = elevenLabsDefaultBaseURL
	}
	return strings.TrimSuffix(value, "/v1")
}

func resolveElevenLabsOutputFormat(format TTSAudioFormat, sampleRate *int) (string, bool) {
	entry, ok := elevenLabsOutputFormats[format]
	if !ok {
		return "", false
	}
	if sampleRate != nil {
		if mapped, exists := entry.sampleRates[*sampleRate]; exists {
			return mapped, true
		}
	}
	return entry.defaultFormat, true
}

func elevenLabsFallbackCacheKey(baseURL, apiKey string) string {
	sum := sha256.Sum256([]byte(baseURL + "\n" + apiKey))
	return hex.EncodeToString(sum[:])
}

func readElevenLabsFallbackVoice(key string, now time.Time) string {
	if key == "" {
		return ""
	}
	elevenLabsFallbackCache.mu.Lock()
	defer elevenLabsFallbackCache.mu.Unlock()
	entry, ok := elevenLabsFallbackCache.entries[key]
	if !ok {
		return ""
	}
	if !entry.expiresAt.After(now) {
		delete(elevenLabsFallbackCache.entries, key)
		return ""
	}
	return entry.voice
}

func writeElevenLabsFallbackVoice(key, voice string, now time.Time) {
	if key == "" {
		return
	}
	elevenLabsFallbackCache.mu.Lock()
	defer elevenLabsFallbackCache.mu.Unlock()
	delete(elevenLabsFallbackCache.entries, key)
	if len(elevenLabsFallbackCache.entries) >= elevenLabsFallbackVoiceLimit {
		for oldest := range elevenLabsFallbackCache.entries {
			delete(elevenLabsFallbackCache.entries, oldest)
			break
		}
	}
	elevenLabsFallbackCache.entries[key] = elevenLabsFallbackEntry{
		expiresAt: now.Add(elevenLabsFallbackVoiceTTL),
		voice:     voice,
	}
}

func deleteElevenLabsFallbackVoice(key string) {
	if key == "" {
		return
	}
	elevenLabsFallbackCache.mu.Lock()
	defer elevenLabsFallbackCache.mu.Unlock()
	delete(elevenLabsFallbackCache.entries, key)
}

type elevenLabsMappedError struct {
	err         *Error
	unavailable bool
	paidVoice   bool
	message     string
}

func parseElevenLabsErrorBody(raw []byte) (codes []string, message string) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, ""
	}
	var envelope struct {
		Detail json.RawMessage `json:"detail"`
	}
	if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
		return nil, trimmed
	}
	detail := strings.TrimSpace(string(envelope.Detail))
	if detail == "" || detail == "null" {
		return nil, ""
	}
	switch detail[0] {
	case '"':
		var text string
		if json.Unmarshal([]byte(detail), &text) == nil {
			return nil, text
		}
	case '[':
		var items []struct {
			Loc []any  `json:"loc"`
			Msg string `json:"msg"`
		}
		if json.Unmarshal([]byte(detail), &items) == nil {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				entry := item.Msg
				if len(item.Loc) > 0 {
					segments := make([]string, 0, len(item.Loc))
					for _, segment := range item.Loc {
						segments = append(segments, fmt.Sprint(segment))
					}
					entry = strings.Join(segments, ".") + ": " + item.Msg
				}
				if entry != "" {
					parts = append(parts, entry)
				}
			}
			return nil, strings.Join(parts, "; ")
		}
	case '{':
		var object struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Status  string `json:"status"`
		}
		if json.Unmarshal([]byte(detail), &object) == nil {
			if object.Status != "" {
				codes = append(codes, object.Status)
			}
			if object.Code != "" {
				codes = append(codes, object.Code)
			}
			return codes, object.Message
		}
	}
	return nil, ""
}

func classifyElevenLabsError(httpStatus int, codes []string, message string) (providers.ErrorType, bool, bool) {
	for _, code := range codes {
		if _, quota := elevenLabsQuotaCodes[code]; quota {
			// Account-level billing failures never trigger a voice fallback.
			return errorTypeOrBiz(elevenLabsDetailStatusTypes, code, httpStatus), false, false
		}
	}
	paidVoice := false
	for _, code := range codes {
		if code == "payment_required" || code == "paid_plan_required" {
			paidVoice = true
		}
	}
	if httpStatus == 402 && strings.Contains(strings.ToLower(message), "voice") {
		paidVoice = true
	}
	unavailable := paidVoice || httpStatus == 404
	if !unavailable {
		for _, code := range codes {
			if _, ok := elevenLabsVoiceUnavailableCodes[code]; ok {
				unavailable = true
				break
			}
		}
	}
	errorType := providers.ErrorProviderBiz
	for _, code := range codes {
		if mapped, ok := elevenLabsDetailStatusTypes[code]; ok {
			errorType = mapped
			break
		}
	}
	if errorType == providers.ErrorProviderBiz {
		if mapped, ok := elevenLabsHTTPErrorTypes[httpStatus]; ok {
			errorType = mapped
		}
	}
	return errorType, paidVoice, unavailable
}

func errorTypeOrBiz(table map[string]providers.ErrorType, key string, httpStatus int) providers.ErrorType {
	if mapped, ok := table[key]; ok {
		return mapped
	}
	if mapped, ok := elevenLabsHTTPErrorTypes[httpStatus]; ok {
		return mapped
	}
	return providers.ErrorProviderBiz
}

func mapElevenLabsError(
	info runtimeErrorInfo,
	status int,
	statusText string,
	header http.Header,
	body []byte,
) *elevenLabsMappedError {
	codes, parsedMessage := parseElevenLabsErrorBody(body)
	errorType, paidVoice, unavailable := classifyElevenLabsError(status, codes, parsedMessage)
	reason := parsedMessage
	if reason == "" {
		reason = statusText
	}
	if reason == "" {
		reason = "request failed"
	}
	message := fmt.Sprintf("ElevenLabs API error (%d): %s", status, reason)
	if paidVoice {
		message = fmt.Sprintf(
			"ElevenLabs API error (%d): %s. %s",
			status,
			strings.TrimRight(reason, "."),
			elevenLabsPaidVoiceHint,
		)
	}
	err := newSpeechOverrideError(
		info,
		ErrorKindUpstreamHTTP,
		errorType,
		message,
		status,
		"",
		speechRequestID(header, "request-id"),
		body,
	)
	return &elevenLabsMappedError{
		err:         err,
		unavailable: unavailable,
		paidVoice:   paidVoice,
		message:     message,
	}
}

func speechResponseStatusText(response *http.Response, status int) string {
	if response != nil {
		prefix := fmt.Sprintf("%d ", status)
		if strings.HasPrefix(response.Status, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(response.Status, prefix))
		}
		if response.Status != "" && response.Status != fmt.Sprint(status) {
			return strings.TrimSpace(response.Status)
		}
	}
	return http.StatusText(status)
}

func (s *SpeechRuntime) readSpeechAttempt(
	ctx context.Context,
	response *http.Response,
	info runtimeErrorInfo,
) (int, http.Header, []byte, string, *Error) {
	defer closeSpeechResponse(response)
	status := response.StatusCode
	header := response.Header.Clone()
	statusText := speechResponseStatusText(response, status)
	body, readErr := s.readSpeechResponseBody(ctx, response, info)
	if readErr != nil {
		return status, header, nil, statusText, readErr
	}
	return status, header, body, statusText, nil
}

func (s *SpeechRuntime) resolveElevenLabsAccountVoice(
	ctx context.Context,
	cfg *speechOverrideConfig,
	info runtimeErrorInfo,
	apiKey string,
) (string, *Error) {
	type query struct {
		name     string
		value    string
		personal bool
	}
	queries := []query{
		{name: "voice_type", value: "personal", personal: true},
		{name: "category", value: "premade", personal: false},
	}
	for _, entry := range queries {
		endpoint := cfg.baseURL + "/v2/voices?" + entry.name + "=" + url.QueryEscape(entry.value) + "&page_size=2"
		headers := cfg.requestHeaders(map[string]string{"xi-api-key": apiKey})
		response, typedErr := s.executeSpeechMethod(ctx, http.MethodGet, endpoint, nil, headers, info)
		if typedErr != nil {
			return "", typedErr
		}
		status, _, body, _, readErr := s.readSpeechAttempt(ctx, response, info)
		if readErr != nil {
			return "", readErr
		}
		if status < 200 || status >= 300 {
			return "", nil
		}
		var payload struct {
			Voices []struct {
				VoiceID string `json:"voice_id"`
				IsOwner *bool  `json:"is_owner"`
			} `json:"voices"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return "", nil
		}
		for _, voice := range payload.Voices {
			if voice.VoiceID == "" || voice.VoiceID == elevenLabsDefaultVoiceID {
				continue
			}
			if entry.personal && voice.IsOwner != nil && !*voice.IsOwner {
				continue
			}
			return voice.VoiceID, nil
		}
	}
	return "", nil
}

func (s *SpeechRuntime) textToSpeechElevenLabs(
	ctx context.Context,
	payload TextToSpeechPayload,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*TextToSpeechResponse, *Error) {
	modelID := strings.TrimSpace(payload.Model)
	requestModel := strings.TrimSpace(payload.RequestModel)
	if requestModel == "" {
		requestModel = modelID
	}
	info := runtimeErrorInfo{provider: manifest.ID, model: modelID, secrets: append([]string(nil), (*secrets)...)}
	in := speechCallInput{
		Provider:           manifest.ID,
		Model:              modelID,
		RequestModel:       requestModel,
		Credentials:        payload.Credentials,
		EncryptedKeyVaults: payload.EncryptedKeyVaults,
		ExtraHeaders:       payload.ExtraHeaders,
		UserID:             payload.UserID,
		WorkspaceID:        payload.WorkspaceID,
		Attempt:            payload.Attempt,
	}
	cfg, err := s.setupSpeechOverride(
		ctx,
		span,
		in,
		manifest,
		&info,
		secrets,
		speechRequireAPIKey,
		normalizeElevenLabsBaseURL,
	)
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(cfg.cred.APIKey)
	info = runtimeErrorInfo{
		provider:   manifest.ID,
		model:      modelID,
		protocol:   manifest.Protocol,
		authScheme: manifest.AuthScheme,
		secrets:    append([]string(nil), (*secrets)...),
	}

	if payload.VoiceIsDefault {
		if _, known := elevenLabsVoiceIDs[payload.Voice]; !known {
			payload.Voice = elevenLabsDefaultVoiceID
		}
	}
	inputCharacters := countTextToSpeechCharacters(payload.Input)
	if inputCharacters > elevenLabsMaxInputCharacters {
		out := info.err(
			ErrorKindInvalidInput,
			fmt.Sprintf(
				"ElevenLabs speech input is %d characters; the limit is %d per request. Split the text into shorter requests.",
				inputCharacters,
				elevenLabsMaxInputCharacters,
			),
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}

	params := ResolveTextToSpeechParams(payload)
	format := DefaultTTSAudioFormat
	if params.Format != nil {
		format = TTSAudioFormat(*params.Format)
	}
	outputFormat, ok := resolveElevenLabsOutputFormat(format, params.SampleRate)
	if !ok {
		out := info.err(
			ErrorKindInvalidInput,
			fmt.Sprintf("ElevenLabs speech does not support the %q format", string(format)),
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	if strings.TrimSpace(payload.Voice) == "" {
		out := info.err(ErrorKindInvalidInput, "ElevenLabs speech requires a voice id", nil)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	bodyMap := map[string]any{
		"model_id": requestModel,
		"text":     payload.Input,
	}
	if params.Speed != nil {
		bodyMap["voice_settings"] = map[string]any{"speed": *params.Speed}
	}
	encoded, encodeErr := json.Marshal(bodyMap)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode speech request", encodeErr)
	}

	send := func(voice string) (*http.Response, *Error) {
		endpoint := cfg.baseURL + "/v1/text-to-speech/" + url.PathEscape(voice) +
			"?output_format=" + url.QueryEscape(outputFormat)
		headers := cfg.requestHeaders(map[string]string{"xi-api-key": apiKey})
		headers.Set("Content-Type", "application/json")
		headers.Set("Accept", "audio/*")
		return s.executeSpeechMethod(ctx, http.MethodPost, endpoint, encoded, headers, info)
	}

	fallbackKey := ""
	if payload.VoiceIsDefault && payload.Voice == elevenLabsDefaultVoiceID {
		fallbackKey = elevenLabsFallbackCacheKey(cfg.baseURL, apiKey)
	}
	cachedVoice := readElevenLabsFallbackVoice(fallbackKey, time.Now())
	initialVoice := payload.Voice
	if cachedVoice != "" {
		initialVoice = cachedVoice
	}

	response, typedErr := send(initialVoice)
	if typedErr != nil {
		return nil, typedErr
	}
	status, header, responseBody, statusText, readErr := s.readSpeechAttempt(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	var mapped *elevenLabsMappedError
	if status < 200 || status >= 300 {
		mapped = mapElevenLabsError(info, status, statusText, header, responseBody)
		if cachedVoice != "" {
			if !mapped.unavailable {
				return nil, mapped.err
			}
			deleteElevenLabsFallbackVoice(fallbackKey)
			response, typedErr = send(payload.Voice)
			if typedErr != nil {
				return nil, typedErr
			}
			status, header, responseBody, statusText, readErr = s.readSpeechAttempt(ctx, response, info)
			if readErr != nil {
				return nil, readErr
			}
			mapped = nil
			if status < 200 || status >= 300 {
				mapped = mapElevenLabsError(info, status, statusText, header, responseBody)
			}
		}
	}
	if status < 200 || status >= 300 {
		if mapped == nil {
			mapped = mapElevenLabsError(info, status, statusText, header, responseBody)
		}
		if fallbackKey == "" || !mapped.unavailable {
			return nil, mapped.err
		}
		fallbackVoice, resolveErr := s.resolveElevenLabsAccountVoice(ctx, cfg, info, apiKey)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if fallbackVoice == "" {
			message := strings.TrimRight(mapped.err.Message, ".") + ". " + elevenLabsNoAccountVoiceHint
			return nil, newSpeechOverrideError(
				info,
				ErrorKindUpstreamHTTP,
				mapped.err.ErrorType,
				message,
				mapped.err.StatusCode,
				mapped.err.Code,
				mapped.err.RequestID,
				responseBody,
			)
		}
		response, typedErr = send(fallbackVoice)
		if typedErr != nil {
			return nil, typedErr
		}
		status, header, responseBody, statusText, readErr = s.readSpeechAttempt(ctx, response, info)
		if readErr != nil {
			return nil, readErr
		}
		if status < 200 || status >= 300 {
			finalMapped := mapElevenLabsError(info, status, statusText, header, responseBody)
			return nil, finalMapped.err
		}
		writeElevenLabsFallbackVoice(fallbackKey, fallbackVoice, time.Now())
	}
	if len(responseBody) == 0 {
		out := info.err(
			ErrorKindSpeechResponseInvalid,
			"ElevenLabs returned empty audio",
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	usage := buildTextToSpeechUsage(payload.Input, false, false, "", false, nil)
	return &TextToSpeechResponse{
		Audio:  responseBody,
		Format: format,
		MIME:   TTSAudioMIME(string(format)),
		Usage:  usage,
	}, nil
}
