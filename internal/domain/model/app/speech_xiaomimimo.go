package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	xiaomiMiMoSpeechFormat       = "wav"
	xiaomiMiMoVoiceDesignModel   = "mimo-v2.5-tts-voicedesign"
	xiaomiMiMoVoiceCloneModel    = "mimo-v2.5-tts-voiceclone"
	xiaomiMiMoDefaultVoice       = "mimo_default"
	xiaomiMiMoMaxBase64AudioSize = 10 * 1024 * 1024
)

var (
	xiaomiMiMoAudioDataURLPattern = regexp.MustCompile(`(?i)^data:audio/(?:mpeg|mp3|wav|wave|x-wav);base64,`)
	xiaomiMiMoAudioTypes          = map[string]string{
		"audio/mp3":   "audio/mpeg",
		"audio/mpeg":  "audio/mpeg",
		"audio/wav":   "audio/wav",
		"audio/wave":  "audio/wav",
		"audio/x-wav": "audio/wav",
	}
)

func xiaomiMiMoBaseURL(baseURL string) string {
	return normalizeTrailingSlashes(baseURL)
}

func estimateBase64Size(rawBytes int) int {
	return ((rawBytes + 2) / 3) * 4
}

func formatMegabytes(bytes int) string {
	return fmt.Sprintf("%.1f", float64(bytes)/1024/1024)
}

func assertXiaomiMiMoBase64AudioWithinLimit(encodedSize int, subject string, info runtimeErrorInfo) *Error {
	if encodedSize <= xiaomiMiMoMaxBase64AudioSize {
		return nil
	}
	out := info.err(
		ErrorKindInvalidInput,
		fmt.Sprintf(
			"MiMo accepts at most 10 MB of base64 audio per %s; this one reaches %s MB. Shorten or compress it first.",
			subject,
			formatMegabytes(encodedSize),
		),
		nil,
	)
	out.ErrorType = providers.ErrorProviderBiz
	return out
}

func resolveXiaomiMiMoLanguage(language string) string {
	value := strings.ToLower(strings.TrimSpace(language))
	if value == "" || value == "auto" {
		return "auto"
	}
	primary := value
	if index := strings.IndexAny(value, "-_"); index >= 0 {
		primary = value[:index]
	}
	switch primary {
	case "zh", "en":
		return primary
	default:
		return "auto"
	}
}

func resolveXiaomiMiMoAudioType(mimeType string, info runtimeErrorInfo) (string, *Error) {
	normalized := strings.ToLower(strings.TrimSpace(mimeType))
	if index := strings.IndexByte(normalized, ';'); index >= 0 {
		normalized = strings.TrimSpace(normalized[:index])
	}
	if mapped, ok := xiaomiMiMoAudioTypes[normalized]; ok {
		return mapped, nil
	}
	out := info.err(
		ErrorKindInvalidInput,
		"MiMo speech recognition accepts wav and mp3 audio only; convert the file before transcribing it.",
		nil,
	)
	out.ErrorType = providers.ErrorProviderBiz
	return "", out
}

func extractXiaomiMiMoTranscript(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err == nil {
		return strings.TrimSpace(text)
	}
	var parts []json.RawMessage
	if err := json.Unmarshal(trimmed, &parts); err == nil {
		var builder strings.Builder
		for _, part := range parts {
			var asString string
			if json.Unmarshal(part, &asString) == nil {
				builder.WriteString(asString)
				continue
			}
			var object struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(part, &object) == nil {
				builder.WriteString(object.Text)
			}
		}
		return strings.TrimSpace(builder.String())
	}
	return ""
}

func buildXiaomiMiMoSpeechBody(
	payload TextToSpeechPayload,
	requestModel string,
	info runtimeErrorInfo,
) (map[string]any, *Error) {
	params := ResolveTextToSpeechParams(payload)
	style := ""
	if params.Instructions != nil {
		style = strings.TrimSpace(*params.Instructions)
	}
	messages := make([]map[string]any, 0, 2)
	switch requestModel {
	case xiaomiMiMoVoiceDesignModel:
		if style == "" {
			out := info.err(
				ErrorKindInvalidInput,
				fmt.Sprintf(
					"%s derives its voice from a text description; pass one in instructions.",
					xiaomiMiMoVoiceDesignModel,
				),
				nil,
			)
			out.ErrorType = providers.ErrorProviderBiz
			return nil, out
		}
		messages = append(messages, map[string]any{"role": "user", "content": style})
	default:
		if style != "" {
			messages = append(messages, map[string]any{"role": "user", "content": style})
		}
	}
	messages = append(messages, map[string]any{"role": "assistant", "content": payload.Input})

	voice, voiceErr := resolveXiaomiMiMoSpeechVoice(requestModel, payload.Voice, info)
	if voiceErr != nil {
		return nil, voiceErr
	}
	audio := map[string]any{"format": xiaomiMiMoSpeechFormat}
	if voice != "" {
		audio["voice"] = voice
	}
	return map[string]any{
		"audio":    audio,
		"messages": messages,
		"model":    requestModel,
		"stream":   false,
	}, nil
}

func resolveXiaomiMiMoSpeechVoice(modelID, rawVoice string, info runtimeErrorInfo) (string, *Error) {
	if modelID == xiaomiMiMoVoiceDesignModel {
		return "", nil
	}
	value := strings.TrimSpace(rawVoice)
	if modelID == xiaomiMiMoVoiceCloneModel {
		if value == "" || !xiaomiMiMoAudioDataURLPattern.MatchString(value) {
			out := info.err(
				ErrorKindInvalidInput,
				fmt.Sprintf(
					"%s needs a wav or mp3 sample as the voice: pass a `data:audio/wav;base64,...` or `data:audio/mpeg;base64,...` URL.",
					xiaomiMiMoVoiceCloneModel,
				),
				nil,
			)
			out.ErrorType = providers.ErrorProviderBiz
			return "", out
		}
		encodedLength := len(value) - (strings.Index(value, ",") + 1)
		if limitErr := assertXiaomiMiMoBase64AudioWithinLimit(encodedLength, "voice-clone sample", info); limitErr != nil {
			return "", limitErr
		}
		return value, nil
	}
	if value == "" {
		return xiaomiMiMoDefaultVoice, nil
	}
	return value, nil
}

func (s *SpeechRuntime) executeXiaomiMiMoChat(
	ctx context.Context,
	cfg *speechOverrideConfig,
	info runtimeErrorInfo,
	body map[string]any,
) (http.Header, []byte, *Error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to encode speech request", err)
	}
	apiKey := strings.TrimSpace(cfg.cred.APIKey)
	endpoint := cfg.baseURL + "/chat/completions"
	headers := cfg.requestHeaders(map[string]string{"Authorization": "Bearer " + apiKey})
	headers.Set("Content-Type", "application/json")
	response, typedErr := s.executeSpeechMethod(ctx, http.MethodPost, endpoint, encoded, headers, info)
	if typedErr != nil {
		return nil, nil, typedErr
	}
	status, header, responseBody, _, readErr := s.readSpeechAttempt(ctx, response, info)
	if readErr != nil {
		return nil, nil, readErr
	}
	if status < 200 || status >= 300 {
		return nil, nil, mapOverrideHTTPError(
			cfg.resolution.Manifest,
			cfg.resolution,
			info,
			status,
			header,
			responseBody,
		)
	}
	return header, responseBody, nil
}

func (s *SpeechRuntime) textToSpeechXiaomiMiMo(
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
		xiaomiMiMoBaseURL,
	)
	if err != nil {
		return nil, err
	}
	info = runtimeErrorInfo{
		provider:   manifest.ID,
		model:      modelID,
		protocol:   manifest.Protocol,
		authScheme: manifest.AuthScheme,
		secrets:    append([]string(nil), (*secrets)...),
	}
	body, buildErr := buildXiaomiMiMoSpeechBody(payload, requestModel, info)
	if buildErr != nil {
		return nil, buildErr
	}
	header, responseBody, requestErr := s.executeXiaomiMiMoChat(ctx, cfg, info, body)
	if requestErr != nil {
		return nil, requestErr
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Audio *struct {
					Data *string `json:"data"`
				} `json:"audio"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &parsed); err != nil {
		return nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			"MiMo returned an invalid response",
			0,
			"",
			speechRequestID(header),
			nil,
		)
	}
	audioBase64 := ""
	if len(parsed.Choices) > 0 && parsed.Choices[0].Message.Audio != nil &&
		parsed.Choices[0].Message.Audio.Data != nil {
		audioBase64 = *parsed.Choices[0].Message.Audio.Data
	}
	if audioBase64 == "" {
		return nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			"MiMo returned no audio for this synthesis request.",
			0,
			"",
			speechRequestID(header),
			nil,
		)
	}
	audio, decodeErr := base64.StdEncoding.DecodeString(audioBase64)
	if decodeErr != nil {
		audio, decodeErr = base64.RawStdEncoding.DecodeString(strings.TrimRight(audioBase64, "="))
	}
	if decodeErr != nil {
		return nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			"MiMo returned invalid base64 audio",
			0,
			"",
			speechRequestID(header),
			nil,
		)
	}
	format := TTSAudioFormat(xiaomiMiMoSpeechFormat)
	return &TextToSpeechResponse{
		Audio:  audio,
		Format: format,
		MIME:   TTSAudioMIME(string(format)),
	}, nil
}

func (s *SpeechRuntime) transcribeXiaomiMiMo(
	ctx context.Context,
	payload ASRPayload,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*ASRResponse, *Error) {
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
		xiaomiMiMoBaseURL,
	)
	if err != nil {
		return nil, err
	}
	info = runtimeErrorInfo{
		provider:   manifest.ID,
		model:      modelID,
		protocol:   manifest.Protocol,
		authScheme: manifest.AuthScheme,
		secrets:    append([]string(nil), (*secrets)...),
	}
	audio, audioErr := s.resolveASRAudio(ctx, payload, info)
	if audioErr != nil {
		return nil, audioErr
	}
	if limitErr := assertXiaomiMiMoBase64AudioWithinLimit(
		estimateBase64Size(len(audio.data)),
		"recognition input",
		info,
	); limitErr != nil {
		return nil, limitErr
	}
	mimeType, mimeErr := resolveXiaomiMiMoAudioType(audio.mimeType, info)
	if mimeErr != nil {
		return nil, mimeErr
	}
	dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(audio.data)
	body := map[string]any{
		"asr_options": map[string]any{"language": resolveXiaomiMiMoLanguage(payload.Language)},
		"messages": []map[string]any{
			{
				"content": []map[string]any{
					{
						"input_audio": map[string]any{"data": dataURL},
						"type":        "input_audio",
					},
				},
				"role": "user",
			},
		},
		"model":  requestModel,
		"stream": false,
	}
	header, responseBody, requestErr := s.executeXiaomiMiMoChat(ctx, cfg, info, body)
	if requestErr != nil {
		return nil, requestErr
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &parsed); err != nil {
		return nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			"MiMo returned an invalid response",
			0,
			"",
			speechRequestID(header),
			nil,
		)
	}
	var content json.RawMessage
	if len(parsed.Choices) > 0 {
		content = parsed.Choices[0].Message.Content
	}
	text := extractXiaomiMiMoTranscript(content)
	if text == "" {
		return nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			"MiMo returned an empty transcript for this audio.",
			0,
			"",
			speechRequestID(header),
			nil,
		)
	}
	return &ASRResponse{Text: text}, nil
}
