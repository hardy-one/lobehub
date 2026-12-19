package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const azureTranscriptionAPIVersion = "2025-03-01-preview"

func normalizeAzureBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", err
	}
	normalizedPath := strings.TrimRight(parsed.Path, "/")
	hasOpenAISegment := false
	for _, segment := range strings.Split(normalizedPath, "/") {
		if segment == "openai" {
			hasOpenAISegment = true
			break
		}
	}
	if hasOpenAISegment {
		parsed.Path = "/openai/v1"
	} else {
		prefix := normalizedPath
		if prefix == "/" {
			prefix = ""
		}
		parsed.Path = prefix + "/openai/v1"
	}
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	return strings.TrimSuffix(parsed.String(), "/"), nil
}

func azureTranscriptionBaseURL(baseURL string) string {
	return strings.TrimSuffix(baseURL, "/v1")
}

func mergeSpeechHeaders(base http.Header, extra http.Header) http.Header {
	for key, values := range extra {
		base.Del(key)
		for _, value := range values {
			base.Add(key, value)
		}
	}
	return base
}

func (s *SpeechRuntime) transcribeAzure(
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
	var normalizeErr *Error
	cfg, err := s.setupSpeechOverride(
		ctx,
		span,
		in,
		manifest,
		&info,
		secrets,
		speechRequireAPIKey,
		func(raw string) string {
			normalized, parseErr := normalizeAzureBaseURL(raw)
			if parseErr != nil {
				normalizeErr = &Error{Kind: ErrorKindInvalidInput, Message: "resolved base URL is not a valid http(s) URL"}
				return raw
			}
			return normalized
		},
	)
	if normalizeErr != nil {
		normalizeErr.Provider = manifest.ID
		normalizeErr.Model = modelID
		return nil, normalizeErr
	}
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

	responseFormat, formatOK := normalizeResponseFormat(payload.ResponseFormat)
	if !formatOK {
		return nil, info.err(
			ErrorKindInvalidInput,
			fmt.Sprintf("invalid responseFormat %q", payload.ResponseFormat),
			nil,
		)
	}
	if payload.Temperature != nil && (*payload.Temperature < 0 || *payload.Temperature > 1) {
		return nil, info.err(ErrorKindInvalidInput, "temperature must be between 0 and 1", nil)
	}
	audio, audioErr := s.resolveASRAudio(ctx, payload, info)
	if audioErr != nil {
		return nil, audioErr
	}
	body, contentType, buildErr := buildASRMultipartBody(payload, requestModel, responseFormat, audio)
	if buildErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode transcription request", buildErr)
	}
	base := azureTranscriptionBaseURL(cfg.baseURL)
	if base == "" {
		return nil, info.err(ErrorKindInvalidInput, "no base URL resolved for the provider", nil)
	}
	endpoint := base + "/deployments/" + url.PathEscape(requestModel) +
		"/audio/transcriptions?api-version=" + url.QueryEscape(azureTranscriptionAPIVersion)
	headers := make(http.Header)
	headers.Set("Content-Type", contentType)
	headers.Set("Accept", "application/json")
	headers = mergeSpeechHeaders(headers, cfg.requestHeaders(map[string]string{"api-key": apiKey}))
	response, typedErr := s.executeSpeechMethod(ctx, http.MethodPost, endpoint, body, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	defer closeSpeechResponse(response)
	responseBody, readErr := s.readSpeechResponseBody(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, mapOverrideHTTPError(
			manifest,
			cfg.resolution,
			info,
			response.StatusCode,
			response.Header,
			responseBody,
		)
	}
	return s.parseTranscriptionResponse(
		responseBody,
		responseFormat,
		response.StatusCode,
		response.Header,
		manifest,
		cfg.resolution,
		info,
	)
}
