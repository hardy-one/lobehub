package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	googleASRDefaultPrompt      = "Transcribe the speech in this audio verbatim. Output only the transcript text — no commentary, labels, speaker tags, or timestamps."
	googleASRInlineMaxBytes     = 14 * 1024 * 1024
	googleASRFileProcessTimeout = 60 * time.Second
	googleASRFilePollInterval   = time.Second
)

var googleASRExtensionMIME = map[string]string{
	"aac":  "audio/aac",
	"aiff": "audio/aiff",
	"flac": "audio/flac",
	"m4a":  "audio/mp4",
	"mp3":  "audio/mp3",
	"ogg":  "audio/ogg",
	"wav":  "audio/wav",
}

func googleASRMimeType(payload ASRPayload, audio *resolvedAudio) string {
	if declared := strings.TrimSpace(payload.ContentType); declared != "" {
		return declared
	}
	fileName := strings.TrimSpace(payload.FileName)
	if fileName == "" && audio != nil {
		fileName = audio.filename
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(fileName), "."))
	if mapped, ok := googleASRExtensionMIME[ext]; ok {
		return mapped
	}
	return "audio/mp3"
}

func googleASRPartFromUploaded(file *googleUploadedFile, fallbackMime string) map[string]any {
	mimeType := file.MimeType
	if mimeType == "" {
		mimeType = fallbackMime
	}
	return map[string]any{
		"fileData": map[string]any{
			"fileUri":  file.URI,
			"mimeType": mimeType,
		},
	}
}

type googleUploadedFile struct {
	Name     string `json:"name"`
	URI      string `json:"uri"`
	MimeType string `json:"mimeType"`
	State    string `json:"state"`
}

func (s *SpeechRuntime) uploadGoogleASRAudio(
	ctx context.Context,
	cfg *speechOverrideConfig,
	info runtimeErrorInfo,
	audio *resolvedAudio,
	mimeType string,
) (map[string]any, *Error) {
	auth := map[string]string{"x-goog-api-key": strings.TrimSpace(cfg.cred.APIKey)}
	metadata := map[string]any{
		"file": map[string]any{
			"sizeBytes": strconv.Itoa(len(audio.data)),
			"mimeType":  mimeType,
		},
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode file upload metadata", err)
	}
	headers := cfg.requestHeaders(auth)
	headers.Set("Content-Type", "application/json")
	headers.Set("X-Goog-Upload-Protocol", "resumable")
	headers.Set("X-Goog-Upload-Command", "start")
	headers.Set("X-Goog-Upload-Header-Content-Length", strconv.Itoa(len(audio.data)))
	headers.Set("X-Goog-Upload-Header-Content-Type", mimeType)
	endpoint := cfg.baseURL + "/upload/v1beta/files"
	response, typedErr := s.executeSpeechMethod(ctx, http.MethodPost, endpoint, encoded, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	status, responseHeader, responseBody, statusText, readErr := s.readSpeechAttempt(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		return nil, mapGoogleHTTPError(info, status, statusText, responseHeader, responseBody)
	}
	uploadURL := strings.TrimSpace(responseHeader.Get("x-goog-upload-url"))
	if uploadURL == "" {
		return nil, geminiSpeechResponseError(
			info,
			providers.ErrorProviderBiz,
			"Failed to get upload url. Server did not return the x-google-upload-url in the headers",
		)
	}
	if parsed, parseErr := url.Parse(uploadURL); parseErr == nil && !parsed.IsAbs() {
		if base, baseErr := url.Parse(cfg.baseURL); baseErr == nil {
			uploadURL = base.ResolveReference(parsed).String()
		}
	}
	uploadHeaders := cfg.requestHeaders(auth)
	uploadHeaders.Set("X-Goog-Upload-Command", "upload, finalize")
	uploadHeaders.Set("X-Goog-Upload-Offset", "0")
	uploadResponse, typedErr := s.executeSpeechMethod(ctx, http.MethodPost, uploadURL, audio.data, uploadHeaders, info)
	if typedErr != nil {
		return nil, typedErr
	}
	uploadStatus, uploadedHeader, uploadedBody, uploadStatusText, uploadReadErr := s.readSpeechAttempt(ctx, uploadResponse, info)
	if uploadReadErr != nil {
		return nil, uploadReadErr
	}
	if uploadStatus < 200 || uploadStatus >= 300 {
		return nil, mapGoogleHTTPError(info, uploadStatus, uploadStatusText, uploadedHeader, uploadedBody)
	}
	if uploadedHeader.Get("x-goog-upload-status") != "final" {
		return nil, geminiSpeechResponseError(
			info,
			providers.ErrorProviderBiz,
			"Failed to upload file: Upload status is not finalized.",
		)
	}
	var payload struct {
		File *googleUploadedFile `json:"file"`
	}
	if err := json.Unmarshal(uploadedBody, &payload); err != nil || payload.File == nil {
		return nil, geminiSpeechResponseError(
			info,
			providers.ErrorProviderBiz,
			"Failed to parse uploaded file response",
		)
	}
	file := payload.File
	deadline := time.Now().Add(googleASRFileProcessTimeout)
	for file.State == "PROCESSING" {
		if ctx != nil && ctx.Err() != nil {
			return nil, canceledRequestError(info, ctx.Err())
		}
		if time.Now().After(deadline) {
			return nil, geminiSpeechResponseError(
				info,
				providers.ErrorProviderBiz,
				"Gemini file processing timed out",
			)
		}
		timer := time.NewTimer(googleASRFilePollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, canceledRequestError(info, ctx.Err())
		case <-timer.C:
		}
		fileID := strings.TrimPrefix(file.Name, "files/")
		pollEndpoint := cfg.baseURL + "/v1beta/files/" + url.PathEscape(fileID)
		pollHeaders := cfg.requestHeaders(auth)
		pollResponse, pollErr := s.executeSpeechMethod(ctx, http.MethodGet, pollEndpoint, nil, pollHeaders, info)
		if pollErr != nil {
			return nil, pollErr
		}
		pollStatus, pollHeader, pollBody, pollStatusText, pollReadErr := s.readSpeechAttempt(ctx, pollResponse, info)
		if pollReadErr != nil {
			return nil, pollReadErr
		}
		if pollStatus < 200 || pollStatus >= 300 {
			return nil, mapGoogleHTTPError(info, pollStatus, pollStatusText, pollHeader, pollBody)
		}
		var updated googleUploadedFile
		if err := json.Unmarshal(pollBody, &updated); err != nil {
			return nil, geminiSpeechResponseError(
				info,
				providers.ErrorProviderBiz,
				"Failed to parse uploaded file status",
			)
		}
		file = &updated
	}
	if file.State == "FAILED" || file.URI == "" {
		return nil, geminiSpeechResponseError(
			info,
			providers.ErrorProviderBiz,
			fmt.Sprintf("Gemini file processing failed (state: %s)", file.State),
		)
	}
	part := googleASRPartFromUploaded(file, mimeType)
	return part, nil
}

func googleASRInstruction(prompt, language string) string {
	instruction := prompt
	if instruction == "" {
		instruction = googleASRDefaultPrompt
	}
	if language != "" {
		instruction += fmt.Sprintf(` The spoken language is "%s".`, language)
	}
	return instruction
}

func googleASRResponseText(response *googleGenerateContentResponse) string {
	var textBuilder strings.Builder
	anyText := false
	var transcriptionBuilder strings.Builder
	if len(response.Candidates) > 0 && response.Candidates[0].Content != nil {
		for _, part := range response.Candidates[0].Content.Parts {
			if part.Text != nil {
				if part.Thought != nil && *part.Thought {
					continue
				}
				anyText = true
				textBuilder.WriteString(*part.Text)
			}
			if part.AudioTranscription != nil {
				transcriptionBuilder.WriteString(part.AudioTranscription.Text)
			}
		}
	}
	if anyText && textBuilder.String() != "" {
		return strings.TrimSpace(textBuilder.String())
	}
	return strings.TrimSpace(transcriptionBuilder.String())
}

func (s *SpeechRuntime) transcribeGoogle(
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
	audio, audioErr := s.resolveASRAudio(ctx, payload, info)
	if audioErr != nil {
		return nil, audioErr
	}
	mimeType := googleASRMimeType(payload, audio)
	var audioPart map[string]any
	if len(audio.data) <= googleASRInlineMaxBytes {
		audioPart = map[string]any{
			"inlineData": map[string]any{
				"data":     base64.StdEncoding.EncodeToString(audio.data),
				"mimeType": mimeType,
			},
		}
	} else {
		uploadedPart, uploadErr := s.uploadGoogleASRAudio(ctx, cfg, info, audio, mimeType)
		if uploadErr != nil {
			return nil, uploadErr
		}
		audioPart = uploadedPart
	}
	instruction := googleASRInstruction(payload.Prompt, payload.Language)
	body := map[string]any{
		"contents": []any{
			map[string]any{
				"parts": []any{
					audioPart,
					map[string]any{"text": instruction},
				},
				"role": "user",
			},
		},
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
	result := &ASRResponse{Text: googleASRResponseText(&parsed)}
	if parsed.UsageMetadata != nil {
		result.Usage = convertGoogleAIUsage(parsed.UsageMetadata)
	}
	return result, nil
}
