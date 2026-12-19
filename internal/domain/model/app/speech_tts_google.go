package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

var (
	geminiTTSFormats = map[TTSAudioFormat]struct{}{
		TTSFormatMP3: {},
		TTSFormatWAV: {},
		TTSFormatPCM: {},
	}
	geminiPromptStyledTTSPrefixes = []string{"gemini-2.5-", "gemini-3.1-"}
	geminiModerationReasons       = map[string]struct{}{
		"BLOCKLIST":          {},
		"PROHIBITED_CONTENT": {},
		"SAFETY":             {},
		"SPII":               {},
	}
)

func isPromptStyledGeminiTTSModel(modelID string) bool {
	id := strings.ToLower(strings.TrimSpace(modelID))
	if index := strings.LastIndex(id, "/"); index >= 0 {
		id = id[index+1:]
	}
	if !strings.Contains(id, "tts") {
		return false
	}
	for _, prefix := range geminiPromptStyledTTSPrefixes {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

func geminiSpeechParamError(info runtimeErrorInfo, message string) *Error {
	out := info.err(ErrorKindInvalidInput, message, nil)
	out.ErrorType = providers.ErrorProviderBiz
	return out
}

func buildGeminiSpeechRequest(
	payload TextToSpeechPayload,
	requestModel string,
	info runtimeErrorInfo,
) (map[string]any, TTSAudioFormat, *Error) {
	params := ResolveTextToSpeechParams(payload)
	format := DefaultTTSAudioFormat
	if params.Format != nil {
		format = TTSAudioFormat(*params.Format)
	}
	if _, ok := geminiTTSFormats[format]; !ok {
		return nil, "", geminiSpeechParamError(
			info,
			fmt.Sprintf(
				"Gemini speech does not support the %q format; use one of mp3, wav, pcm",
				string(format),
			),
		)
	}
	instructions := ""
	if params.Instructions != nil {
		instructions = strings.TrimSpace(*params.Instructions)
	}
	part := map[string]any{"text": payload.Input}
	if instructions != "" {
		if isPromptStyledGeminiTTSModel(requestModel) {
			part = map[string]any{"text": instructions + ": " + payload.Input}
		} else {
			part = map[string]any{
				"speechMetadata": map[string]any{"style": instructions},
				"text":           payload.Input,
			}
		}
	}
	body := map[string]any{
		"contents": []any{
			map[string]any{
				"parts": []any{part},
				"role":  "user",
			},
		},
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
			"speechConfig": map[string]any{
				"voiceConfig": map[string]any{
					"prebuiltVoiceConfig": map[string]any{"voiceName": payload.Voice},
				},
			},
		},
	}
	return body, format, nil
}

func geminiSpeechResponseError(
	info runtimeErrorInfo,
	errorType providers.ErrorType,
	message string,
) *Error {
	return newSpeechOverrideError(
		info,
		ErrorKindSpeechResponseInvalid,
		errorType,
		message,
		0,
		"",
		"",
		nil,
	)
}

func extractGeminiSpeechAudio(
	response *googleGenerateContentResponse,
	info runtimeErrorInfo,
) (googlePcmAudio, *Error) {
	if response.PromptFeedback != nil && response.PromptFeedback.BlockReason != "" {
		message := fmt.Sprintf(
			"Gemini blocked the speech request (%s)",
			response.PromptFeedback.BlockReason,
		)
		if response.PromptFeedback.BlockReasonMessage != "" {
			message += ": " + response.PromptFeedback.BlockReasonMessage
		}
		return googlePcmAudio{}, geminiSpeechResponseError(
			info,
			ErrorTypeContentModeration,
			message,
		)
	}
	var candidate *googleCandidate
	if len(response.Candidates) > 0 {
		candidate = &response.Candidates[0]
	}
	audioParts := make([]googlePart, 0, 2)
	if candidate != nil && candidate.Content != nil {
		for _, part := range candidate.Content.Parts {
			if part.InlineData != nil &&
				strings.HasPrefix(strings.ToLower(part.InlineData.MimeType), "audio/") {
				audioParts = append(audioParts, part)
			}
		}
	}
	if len(audioParts) == 0 {
		message := "Gemini returned no audio"
		finishReason := ""
		if candidate != nil {
			finishReason = candidate.FinishReason
		}
		errorType := providers.ErrorProviderBiz
		if finishReason != "" {
			message += " (finishReason: " + finishReason + ")"
			if _, moderated := geminiModerationReasons[finishReason]; moderated {
				errorType = ErrorTypeContentModeration
			}
		}
		if candidate != nil && candidate.FinishMessage != "" {
			message += ": " + candidate.FinishMessage
		}
		return googlePcmAudio{}, geminiSpeechResponseError(info, errorType, message)
	}
	decoded := make([]googlePcmAudio, 0, len(audioParts))
	for _, part := range audioParts {
		audio, err := decodeGeminiAudio(part.InlineData.Data, part.InlineData.MimeType)
		if err != nil {
			return googlePcmAudio{}, geminiSpeechResponseError(
				info,
				providers.ErrorProviderBiz,
				err.Error(),
			)
		}
		decoded = append(decoded, audio)
	}
	first := decoded[0]
	for _, audio := range decoded[1:] {
		if audio.sampleRate != first.sampleRate ||
			audio.channels != first.channels ||
			audio.bitsPerSample != first.bitsPerSample {
			return googlePcmAudio{}, geminiSpeechResponseError(
				info,
				providers.ErrorProviderBiz,
				"Gemini returned audio parts with different encodings",
			)
		}
	}
	total := 0
	for _, audio := range decoded {
		total += len(audio.data)
	}
	if total == 0 {
		return googlePcmAudio{}, geminiSpeechResponseError(
			info,
			providers.ErrorProviderBiz,
			"Gemini returned empty audio",
		)
	}
	data := make([]byte, 0, total)
	for _, audio := range decoded {
		data = append(data, audio.data...)
	}
	first.data = data
	return first, nil
}

func encodeGeminiSpeechAudio(pcm googlePcmAudio, format TTSAudioFormat) ([]byte, *Error) {
	switch format {
	case TTSFormatMP3:
		encoded, err := encodeGoogleMP3(pcm)
		if err != nil {
			out := &Error{
				Kind:      ErrorKindSpeechResponseInvalid,
				ErrorType: providers.ErrorProviderBiz,
				Message:   err.Error(),
			}
			return nil, out
		}
		return encoded, nil
	case TTSFormatWAV:
		return encodeGoogleWAV(pcm), nil
	default:
		return append([]byte(nil), pcm.data...), nil
	}
}

func (s *SpeechRuntime) textToSpeechGoogle(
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
		normalizeGoogleBaseURL,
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

	body, format, buildErr := buildGeminiSpeechRequest(payload, requestModel, info)
	if buildErr != nil {
		return nil, buildErr
	}
	status, header, responseBody, statusText, requestErr := s.executeGoogleGenerateContent(
		ctx,
		cfg,
		info,
		requestModel,
		body,
	)
	if requestErr != nil {
		return nil, requestErr
	}
	if status < 200 || status >= 300 {
		return nil, mapGoogleHTTPError(info, status, statusText, header, responseBody)
	}
	var parsed googleGenerateContentResponse
	if err := json.Unmarshal(responseBody, &parsed); err != nil {
		return nil, geminiSpeechResponseError(
			info,
			providers.ErrorProviderBiz,
			"Gemini returned an invalid response",
		)
	}
	pcm, audioErr := extractGeminiSpeechAudio(&parsed, info)
	if audioErr != nil {
		return nil, audioErr
	}
	audio, encodeErr := encodeGeminiSpeechAudio(pcm, format)
	if encodeErr != nil {
		return nil, encodeErr
	}
	tokenUsage := convertGeminiSpeechTokenUsage(parsed.UsageMetadata)
	usage := buildTextToSpeechUsage(payload.Input, false, false, "", false, tokenUsage)
	return &TextToSpeechResponse{
		Audio:  audio,
		Format: format,
		MIME:   TTSAudioMIME(string(format)),
		Usage:  usage,
	}, nil
}
