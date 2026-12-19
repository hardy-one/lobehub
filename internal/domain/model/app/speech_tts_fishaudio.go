package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	fishAudioDefaultBaseURL = "https://api.fish.audio"
	fishAudioVoiceHint      = "Check the voice id: pass the reference_id of a voice you own or are licensed to use with --voice, or omit --voice for the Fish Audio default voice."
)

var (
	fishAudioModels = map[string]struct{}{
		"s1":            {},
		"s2-pro":        {},
		"s2.1-pro":      {},
		"s2.1-pro-free": {},
		"drama-3":       {},
	}
	fishAudioModelsOrdered  = []string{"s1", "s2-pro", "s2.1-pro", "s2.1-pro-free", "drama-3"}
	fishAudioDirectedModels = map[string]struct{}{
		"s2-pro":        {},
		"s2.1-pro":      {},
		"s2.1-pro-free": {},
		"drama-3":       {},
	}
	fishAudioFormats = map[TTSAudioFormat]struct{}{
		TTSFormatMP3:  {},
		TTSFormatOpus: {},
		TTSFormatPCM:  {},
		TTSFormatWAV:  {},
	}
	fishAudioReferenceIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{32}$`)
	fishAudioSampleRates        = map[TTSAudioFormat][]int{
		TTSFormatMP3:  {32000, 44100},
		TTSFormatOpus: {48000},
		TTSFormatPCM:  {8000, 16000, 24000, 32000, 44100},
		TTSFormatWAV:  {8000, 16000, 24000, 32000, 44100},
	}
	fishAudioHTTPErrorTypes = map[int]providers.ErrorType{
		401: providers.ErrorInvalidAPIKey,
		402: providers.ErrorInsufficientQuota,
		403: providers.ErrorPermissionDenied,
		429: providers.ErrorRateLimitExceeded,
	}
	fishAudioVoiceRejectedPattern = regexp.MustCompile(`(?i)reference|voice|model`)
)

func normalizeFishAudioBaseURL(baseURL string) string {
	value := normalizeTrailingSlashes(baseURL)
	if value == "" {
		value = fishAudioDefaultBaseURL
	}
	return strings.TrimSuffix(value, "/v1")
}

func baseFishAudioError(info runtimeErrorInfo, message string) *Error {
	out := info.err(ErrorKindInvalidInput, message, nil)
	out.ErrorType = providers.ErrorProviderBiz
	return out
}

func resolveFishAudioText(
	input string,
	modelID string,
	instructions string,
	info runtimeErrorInfo,
) (string, *Error) {
	direction := strings.TrimSpace(instructions)
	if direction == "" {
		return input, nil
	}
	if _, directed := fishAudioDirectedModels[modelID]; !directed {
		return "", baseFishAudioError(info, fmt.Sprintf("Fish Audio %s does not take instructions", modelID))
	}
	if utf16Length(direction) > FishAudioMaxInstructionsLength {
		return "", baseFishAudioError(
			info,
			fmt.Sprintf("Fish Audio instructions are limited to %d characters", FishAudioMaxInstructionsLength),
		)
	}
	sanitized := strings.NewReplacer("[", " ", "]", " ").Replace(direction)
	sanitized = strings.Join(strings.Fields(sanitized), " ")
	return "[" + sanitized + "] " + input, nil
}

func buildFishAudioSpeechRequest(
	payload TextToSpeechPayload,
	requestModel string,
	info runtimeErrorInfo,
) (map[string]any, TTSAudioFormat, string, *Error) {
	if _, ok := fishAudioModels[requestModel]; !ok {
		return nil, "", "", baseFishAudioError(
			info,
			fmt.Sprintf(
				"Unknown Fish Audio model %q; expected one of %s",
				requestModel,
				strings.Join(fishAudioModelsOrdered, ", "),
			),
		)
	}
	params := ResolveTextToSpeechParams(payload)
	if schema := fishTTSSchemaFor(requestModel); schema != nil {
		if issues := validateTTSParamsAgainstSchema(*schema, params); len(issues) > 0 {
			parts := make([]string, 0, len(issues))
			for _, issue := range issues {
				parts = append(parts, fmt.Sprintf("params.%s %s", issue.key, issue.reason))
			}
			return nil, "", "", baseFishAudioError(
				info,
				fmt.Sprintf("Fish Audio %s: %s", requestModel, strings.Join(parts, "; ")),
			)
		}
	}
	format := DefaultTTSAudioFormat
	if params.Format != nil {
		format = TTSAudioFormat(*params.Format)
	}
	if _, ok := fishAudioFormats[format]; !ok {
		return nil, "", "", baseFishAudioError(
			info,
			fmt.Sprintf("Fish Audio speech does not support the %q format", string(format)),
		)
	}
	voice := strings.TrimSpace(payload.Voice)
	if voice != "" && voice != FishAudioDefaultVoiceID && !fishAudioReferenceIDPattern.MatchString(voice) {
		return nil, "", "", baseFishAudioError(
			info,
			fmt.Sprintf(
				"%q is not a Fish Audio voice id (32 hex characters, as in fish.audio/m/<id>). %s",
				voice,
				fishAudioVoiceHint,
			),
		)
	}
	if params.SampleRate != nil {
		rates := fishAudioSampleRates[format]
		if !intInSlice(*params.SampleRate, rates) {
			values := make([]string, 0, len(rates))
			for _, rate := range rates {
				values = append(values, strconv.Itoa(rate))
			}
			return nil, "", "", baseFishAudioError(
				info,
				fmt.Sprintf(
					"Fish Audio %s does not support a %d Hz sample rate; use one of %s",
					string(format),
					*params.SampleRate,
					strings.Join(values, ", "),
				),
			)
		}
	}
	instructions := ""
	if params.Instructions != nil {
		instructions = *params.Instructions
	}
	text, textErr := resolveFishAudioText(payload.Input, requestModel, instructions, info)
	if textErr != nil {
		return nil, "", "", textErr
	}
	body := map[string]any{
		"format": string(format),
		"text":   text,
	}
	if voice != "" && voice != FishAudioDefaultVoiceID {
		body["reference_id"] = voice
	}
	if params.SampleRate != nil {
		body["sample_rate"] = *params.SampleRate
	}
	if params.Speed != nil {
		body["prosody"] = map[string]any{"speed": *params.Speed}
	}
	return body, format, text, nil
}

type fishAudioErrorBody struct {
	Message string          `json:"message"`
	Detail  json.RawMessage `json:"detail"`
	Reason  string          `json:"reason"`
}

func parseFishAudioErrorBody(raw []byte) (body *fishAudioErrorBody, readable string) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, ""
	}
	var parsed fishAudioErrorBody
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		truncated := trimmed
		if len([]rune(truncated)) > 500 {
			truncated = string([]rune(truncated)[:500])
		}
		return &fishAudioErrorBody{Message: truncated}, truncated
	}
	return &parsed, fishAudioReadableMessage(&parsed)
}

func fishAudioReadableMessage(body *fishAudioErrorBody) string {
	if body == nil {
		return ""
	}
	if body.Message != "" {
		return body.Message
	}
	detail := strings.TrimSpace(string(body.Detail))
	if detail != "" && detail != "null" {
		if detail[0] == '"' {
			var text string
			if json.Unmarshal([]byte(detail), &text) == nil && text != "" {
				return text
			}
		}
		if detail[0] == '[' {
			var items []struct {
				Msg string `json:"msg"`
			}
			if json.Unmarshal([]byte(detail), &items) == nil {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					if item.Msg != "" {
						parts = append(parts, item.Msg)
					}
				}
				if len(parts) > 0 {
					return strings.Join(parts, "; ")
				}
			}
		}
	}
	if body.Reason != "" {
		return body.Reason
	}
	return ""
}

func mapFishAudioError(
	info runtimeErrorInfo,
	status int,
	statusText string,
	header http.Header,
	body []byte,
	sentReferenceID bool,
) *Error {
	_, readable := parseFishAudioErrorBody(body)
	reason := readable
	if reason == "" {
		reason = statusText
	}
	if reason == "" {
		reason = "request failed"
	}
	voiceRejected := sentReferenceID &&
		(status == http.StatusNotFound || (status == http.StatusBadRequest && fishAudioVoiceRejectedPattern.MatchString(reason)))
	message := fmt.Sprintf("Fish Audio API error (%d): %s", status, reason)
	if voiceRejected {
		message = fmt.Sprintf(
			"Fish Audio API error (%d): %s. %s",
			status,
			strings.TrimRight(reason, "."),
			fishAudioVoiceHint,
		)
	}
	errorType := providers.ErrorProviderBiz
	if mapped, ok := fishAudioHTTPErrorTypes[status]; ok {
		errorType = mapped
	}
	return newSpeechOverrideError(
		info,
		ErrorKindUpstreamHTTP,
		errorType,
		message,
		status,
		"",
		speechRequestID(header),
		body,
	)
}

func (s *SpeechRuntime) textToSpeechFishAudio(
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
		normalizeFishAudioBaseURL,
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

	if payload.VoiceIsDefault && !fishAudioReferenceIDPattern.MatchString(payload.Voice) {
		payload.Voice = FishAudioDefaultVoiceID
	}
	inputCharacters := countTextToSpeechCharacters(payload.Input)
	if inputCharacters > FishAudioMaxInputCharacters {
		return nil, baseFishAudioError(
			info,
			fmt.Sprintf(
				"Fish Audio speech input is %d characters; the limit is %d per request. Split the text into shorter requests.",
				inputCharacters,
				FishAudioMaxInputCharacters,
			),
		)
	}
	if strings.TrimSpace(payload.Input) == "" {
		return nil, baseFishAudioError(info, "Fish Audio speech input is empty")
	}

	body, format, text, buildErr := buildFishAudioSpeechRequest(payload, requestModel, info)
	if buildErr != nil {
		return nil, buildErr
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode speech request", encodeErr)
	}
	sentReferenceID := false
	if _, exists := body["reference_id"]; exists {
		sentReferenceID = true
	}
	endpoint := cfg.baseURL + "/v1/tts"
	headers := cfg.requestHeaders(map[string]string{"Authorization": "Bearer " + apiKey})
	headers.Set("Content-Type", "application/json")
	headers.Set("model", requestModel)

	response, typedErr := s.executeSpeechMethod(ctx, http.MethodPost, endpoint, encoded, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	status, header, responseBody, statusText, readErr := s.readSpeechAttempt(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		return nil, mapFishAudioError(info, status, statusText, header, responseBody, sentReferenceID)
	}
	if strings.Contains(strings.ToLower(header.Get("Content-Type")), "application/json") {
		_, readable := parseFishAudioErrorBody(responseBody)
		if readable == "" {
			readable = "unexpected JSON response"
		}
		return nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			"Fish Audio returned no audio: "+readable,
			0,
			"",
			"",
			nil,
		)
	}
	if len(responseBody) == 0 {
		return nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			"Fish Audio returned empty audio",
			0,
			"",
			"",
			nil,
		)
	}
	usage := &ModelUsage{InputCharacters: int64Ptr(countFishAudioBilledBytes(text))}
	return &TextToSpeechResponse{
		Audio:  responseBody,
		Format: format,
		MIME:   TTSAudioMIME(string(format)),
		Usage:  usage,
	}, nil
}
