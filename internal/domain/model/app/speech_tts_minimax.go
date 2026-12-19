package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// miniMaxDefaultBaseURL is shared with the video override dispatch
// (video_override_minimax.go) to keep one source of truth for the default endpoint.
var (
	miniMaxAnthropicModelPattern = regexp.MustCompile(`/anthropic(?:/v1/messages)?/?$`)
	miniMaxMessagesPattern       = regexp.MustCompile(`/v1/messages/?$`)
	miniMaxHexPattern            = regexp.MustCompile(`(?i)^(?:[0-9a-f]{2})+$`)
	miniMaxAudioFormats          = map[TTSAudioFormat]string{
		TTSFormatFLAC: "flac",
		TTSFormatMP3:  "mp3",
		TTSFormatOpus: "opus",
		TTSFormatPCM:  "pcm",
		TTSFormatWAV:  "wav",
	}
	miniMaxErrorTypes = map[int]providers.ErrorType{
		1002: providers.ErrorRateLimitExceeded,
		1004: providers.ErrorInvalidAPIKey,
		1008: providers.ErrorInsufficientQuota,
		1045: providers.ErrorRateLimitExceeded,
		2045: providers.ErrorRateLimitExceeded,
		2049: providers.ErrorInvalidAPIKey,
		2053: providers.ErrorInsufficientQuota,
		2056: providers.ErrorInsufficientQuota,
		2062: providers.ErrorRateLimitExceeded,
		2067: providers.ErrorInsufficientQuota,
	}
	miniMaxHTTPErrorTypes = map[int]providers.ErrorType{
		401: providers.ErrorInvalidAPIKey,
		403: providers.ErrorPermissionDenied,
		429: providers.ErrorRateLimitExceeded,
	}
)

func normalizeMiniMaxSpeechBaseURL(baseURL string) string {
	value := strings.TrimSpace(baseURL)
	if value == "" {
		return miniMaxDefaultBaseURL
	}
	value = miniMaxAnthropicModelPattern.ReplaceAllString(value, "/v1")
	value = miniMaxMessagesPattern.ReplaceAllString(value, "/v1")
	return value
}

func getMiniMaxSpeechErrorType(statusCode int) providers.ErrorType {
	if mapped, ok := miniMaxErrorTypes[statusCode]; ok {
		return mapped
	}
	return providers.ErrorProviderBiz
}

func decodeMiniMaxHexAudio(value *string) ([]byte, *Error) {
	if value == nil || !miniMaxHexPattern.MatchString(*value) {
		return nil, &Error{
			Kind:      ErrorKindSpeechResponseInvalid,
			ErrorType: providers.ErrorProviderBiz,
			Message:   "MiniMax returned no valid hex audio",
		}
	}
	decoded, err := hex.DecodeString(*value)
	if err != nil {
		return nil, &Error{
			Kind:      ErrorKindSpeechResponseInvalid,
			ErrorType: providers.ErrorProviderBiz,
			Message:   "MiniMax returned no valid hex audio",
		}
	}
	return decoded, nil
}

func buildMiniMaxSpeechRequest(
	payload TextToSpeechPayload,
	requestModel string,
	info runtimeErrorInfo,
) (map[string]any, TTSAudioFormat, *Error) {
	params := ResolveTextToSpeechParams(payload)
	format := DefaultTTSAudioFormat
	if params.Format != nil {
		format = TTSAudioFormat(*params.Format)
	}
	miniMaxFormat, ok := miniMaxAudioFormats[format]
	if !ok {
		out := info.err(
			ErrorKindInvalidInput,
			fmt.Sprintf("MiniMax speech does not support the %q format", string(format)),
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, "", out
	}
	audioSetting := map[string]any{
		"channel": 1,
		"format":  miniMaxFormat,
	}
	if params.SampleRate != nil {
		audioSetting["sample_rate"] = *params.SampleRate
	}
	voiceSetting := map[string]any{
		"voice_id": payload.Voice,
	}
	if params.Speed != nil {
		voiceSetting["speed"] = *params.Speed
	}
	if params.Volume != nil {
		voiceSetting["vol"] = *params.Volume
	}
	if params.Pitch != nil {
		voiceSetting["pitch"] = *params.Pitch
	}
	if params.Emotion != nil && *params.Emotion != "" {
		voiceSetting["emotion"] = *params.Emotion
	}
	body := map[string]any{
		"audio_setting": audioSetting,
		"model":         requestModel,
		"output_format": "hex",
		"stream":        false,
		"text":          payload.Input,
		"voice_setting": voiceSetting,
	}
	return body, format, nil
}

type miniMaxSpeechResponse struct {
	BaseResp *struct {
		StatusCode *int   `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
	Data *struct {
		Audio  *string `json:"audio"`
		Status int     `json:"status"`
	} `json:"data"`
	ExtraInfo *struct {
		UsageCharacters *float64 `json:"usage_characters"`
	} `json:"extra_info"`
	TraceID string `json:"trace_id"`
}

func parseMiniMaxResponse(raw []byte) *miniMaxSpeechResponse {
	var parsed miniMaxSpeechResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	return &parsed
}

func mapMiniMaxHTTPError(
	info runtimeErrorInfo,
	status int,
	statusText string,
	header http.Header,
	body []byte,
) *Error {
	parsed := parseMiniMaxResponse(body)
	statusCode := 0
	statusMessage := ""
	if parsed != nil && parsed.BaseResp != nil {
		if parsed.BaseResp.StatusCode != nil {
			statusCode = *parsed.BaseResp.StatusCode
		}
		statusMessage = parsed.BaseResp.StatusMsg
	}
	if statusMessage == "" {
		statusMessage = statusText
	}
	if statusMessage == "" {
		statusMessage = "request failed"
	}
	errorType := providers.ErrorProviderBiz
	if mapped, ok := miniMaxHTTPErrorTypes[status]; ok {
		errorType = mapped
	} else if statusCode != 0 {
		errorType = getMiniMaxSpeechErrorType(statusCode)
	}
	code := ""
	if statusCode != 0 {
		code = strconv.Itoa(statusCode)
	}
	return newSpeechOverrideError(
		info,
		ErrorKindUpstreamHTTP,
		errorType,
		fmt.Sprintf("MiniMax API error (%d): %s", status, statusMessage),
		status,
		code,
		speechRequestID(header),
		body,
	)
}

func (s *SpeechRuntime) textToSpeechMiniMax(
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
		normalizeMiniMaxSpeechBaseURL,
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

	body, format, buildErr := buildMiniMaxSpeechRequest(payload, requestModel, info)
	if buildErr != nil {
		return nil, buildErr
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode speech request", encodeErr)
	}
	endpoint := strings.TrimRight(cfg.baseURL, "/") + "/t2a_v2"
	headers := cfg.requestHeaders(map[string]string{"Authorization": "Bearer " + apiKey})
	headers.Set("Content-Type", "application/json")

	response, typedErr := s.executeSpeechMethod(ctx, http.MethodPost, endpoint, encoded, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	status, header, responseBody, statusText, readErr := s.readSpeechAttempt(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		return nil, mapMiniMaxHTTPError(info, status, statusText, header, responseBody)
	}
	parsed := parseMiniMaxResponse(responseBody)
	if parsed == nil {
		return nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			"MiniMax returned an invalid response",
			0,
			"",
			speechRequestID(header),
			nil,
		)
	}
	if parsed.BaseResp != nil && (parsed.BaseResp.StatusCode == nil || *parsed.BaseResp.StatusCode != 0) {
		statusCode := 0
		if parsed.BaseResp.StatusCode != nil {
			statusCode = *parsed.BaseResp.StatusCode
		}
		statusMessage := parsed.BaseResp.StatusMsg
		if statusMessage == "" {
			statusMessage = strconv.Itoa(statusCode)
		}
		return nil, newSpeechOverrideError(
			info,
			ErrorKindUpstreamBiz,
			getMiniMaxSpeechErrorType(statusCode),
			"MiniMax API error: "+statusMessage,
			0,
			strconv.Itoa(statusCode),
			parsed.TraceID,
			responseBody,
		)
	}
	var audioHex *string
	if parsed.Data != nil {
		audioHex = parsed.Data.Audio
	}
	audio, decodeErr := decodeMiniMaxHexAudio(audioHex)
	if decodeErr != nil {
		decodeErr.Provider = manifest.ID
		decodeErr.Model = modelID
		decodeErr.Protocol = manifest.Protocol
		decodeErr.AuthScheme = manifest.AuthScheme
		decodeErr.Message = redactText(decodeErr.Message, info.secrets...)
		return nil, decodeErr
	}
	characters := int64(countMiniMaxSpeechCharacters(payload.Input))
	if parsed.ExtraInfo != nil && parsed.ExtraInfo.UsageCharacters != nil {
		characters = int64(jsRound(*parsed.ExtraInfo.UsageCharacters))
	}
	usage := &ModelUsage{InputCharacters: int64Ptr(characters)}
	return &TextToSpeechResponse{
		Audio:  audio,
		Format: format,
		MIME:   TTSAudioMIME(string(format)),
		Usage:  usage,
	}, nil
}
