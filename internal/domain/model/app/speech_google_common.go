package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	googleDefaultBaseURL = "https://generativelanguage.googleapis.com"
)

type googleErrorBody struct {
	Code    *int                `json:"code"`
	Message string              `json:"message"`
	Status  string              `json:"status"`
	Details []googleErrorDetail `json:"details"`
}

type googleErrorDetail struct {
	Reason string `json:"reason"`
}

type googleUsageMetadata struct {
	PromptTokenCount        *float64                   `json:"promptTokenCount"`
	CandidatesTokenCount    *float64                   `json:"candidatesTokenCount"`
	TotalTokenCount         *float64                   `json:"totalTokenCount"`
	CachedContentTokenCount *float64                   `json:"cachedContentTokenCount"`
	ThoughtsTokenCount      *float64                   `json:"thoughtsTokenCount"`
	ToolUsePromptTokenCount *float64                   `json:"toolUsePromptTokenCount"`
	PromptTokensDetails     []googleModalityTokenCount `json:"promptTokensDetails"`
	CandidatesTokensDetails []googleModalityTokenCount `json:"candidatesTokensDetails"`
	CacheTokensDetails      []googleModalityTokenCount `json:"cacheTokensDetails"`
}

type googleModalityTokenCount struct {
	Modality   string   `json:"modality"`
	TokenCount *float64 `json:"tokenCount"`
}

type googleInlineData struct {
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

type googleFileData struct {
	FileURI  string `json:"fileUri"`
	MimeType string `json:"mimeType"`
}

type googleAudioTranscription struct {
	Text string `json:"text"`
}

type googlePart struct {
	Text               *string                   `json:"text,omitempty"`
	SpeechMetadata     *googleSpeechMetadata     `json:"speechMetadata,omitempty"`
	InlineData         *googleInlineData         `json:"inlineData,omitempty"`
	FileData           *googleFileData           `json:"fileData,omitempty"`
	AudioTranscription *googleAudioTranscription `json:"audioTranscription,omitempty"`
	Thought            *bool                     `json:"thought,omitempty"`
}

type googleSpeechMetadata struct {
	Style string `json:"style"`
}

type googleContent struct {
	Parts []googlePart `json:"parts"`
	Role  string       `json:"role"`
}

type googleCandidate struct {
	Content       *googleContent `json:"content"`
	FinishReason  string         `json:"finishReason"`
	FinishMessage string         `json:"finishMessage"`
}

type googlePromptFeedback struct {
	BlockReason        string `json:"blockReason"`
	BlockReasonMessage string `json:"blockReasonMessage"`
}

type googleGenerateContentResponse struct {
	PromptFeedback *googlePromptFeedback `json:"promptFeedback"`
	Candidates     []googleCandidate     `json:"candidates"`
	UsageMetadata  *googleUsageMetadata  `json:"usageMetadata"`
	ResponseID     string                `json:"responseId"`
	ModelVersion   string                `json:"modelVersion"`
}

func normalizeGoogleBaseURL(baseURL string) string {
	value := normalizeTrailingSlashes(baseURL)
	if value == "" {
		value = googleDefaultBaseURL
	}
	return strings.TrimSuffix(value, "/v1beta")
}

func googleGenerateContentEndpoint(baseURL, modelID string) (string, error) {
	model := strings.TrimSpace(modelID)
	if model == "" {
		return "", fmt.Errorf("gemini: model is required")
	}
	if strings.Contains(model, "..") || strings.ContainsAny(model, "?&") {
		return "", fmt.Errorf("gemini: invalid model %q", model)
	}
	modelPath := model
	if !strings.HasPrefix(modelPath, "models/") && !strings.HasPrefix(modelPath, "tunedModels/") {
		modelPath = "models/" + modelPath
	}
	return baseURL + "/v1beta/" + modelPath + ":generateContent", nil
}

func parseGoogleErrorBody(status int, statusText string, raw []byte) (*googleErrorBody, string) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		code := status
		return &googleErrorBody{Code: &code, Message: "", Status: statusText}, statusText
	}
	var envelope struct {
		Error *googleErrorBody `json:"error"`
	}
	if err := json.Unmarshal([]byte(trimmed), &envelope); err == nil && envelope.Error != nil {
		return envelope.Error, trimmed
	}
	var direct googleErrorBody
	if err := json.Unmarshal([]byte(trimmed), &direct); err == nil &&
		(direct.Message != "" || direct.Status != "" || direct.Code != nil) {
		return &direct, trimmed
	}
	code := status
	return &googleErrorBody{Code: &code, Message: trimmed, Status: statusText}, trimmed
}

func isExceededContextWindowMessage(message string) bool {
	lower := strings.ToLower(message)
	for _, fragment := range []string{
		"exceeds the maximum number of tokens",
		"exceeds the context window",
		"context window exceeds",
		"context_length_exceeded",
		"maximum context length",
	} {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}

func getGeminiSpeechErrorType(status int, body *googleErrorBody) providers.ErrorType {
	message := ""
	if body != nil {
		message = body.Message
		if message == "" && body.Code != nil && status == 0 {
			status = *body.Code
		}
	}
	if body != nil {
		for _, detail := range body.Details {
			if detail.Reason == "API_KEY_INVALID" {
				return providers.ErrorInvalidAPIKey
			}
		}
	}
	if strings.Contains(message, "API key not valid") || strings.Contains(message, "API key expired") {
		return providers.ErrorInvalidAPIKey
	}
	if strings.Contains(message, "location is not supported") {
		return providers.ErrorLocationNotSupported
	}
	switch status {
	case 401:
		return providers.ErrorInvalidAPIKey
	case 403:
		return providers.ErrorPermissionDenied
	case 404:
		return providers.ErrorModelNotFound
	case 429:
		return providers.ErrorRateLimitExceeded
	case 500, 503, 504:
		return ErrorTypeProviderServiceUnavailable
	}
	if body != nil {
		switch body.Status {
		case "DEADLINE_EXCEEDED", "INTERNAL", "UNAVAILABLE":
			return ErrorTypeProviderServiceUnavailable
		case "INVALID_ARGUMENT":
			if isExceededContextWindowMessage(message) {
				return providers.ErrorContextWindowExceeded
			}
			return providers.ErrorProviderBiz
		case "NOT_FOUND":
			return providers.ErrorModelNotFound
		case "PERMISSION_DENIED":
			return providers.ErrorPermissionDenied
		case "RESOURCE_EXHAUSTED":
			return providers.ErrorRateLimitExceeded
		case "UNAUTHENTICATED":
			return providers.ErrorInvalidAPIKey
		}
	}
	if isExceededContextWindowMessage(message) {
		return providers.ErrorContextWindowExceeded
	}
	return providers.ErrorProviderBiz
}

func mapGoogleHTTPError(
	info runtimeErrorInfo,
	status int,
	statusText string,
	header http.Header,
	raw []byte,
) *Error {
	body, rawMessage := parseGoogleErrorBody(status, statusText, raw)
	errorType := getGeminiSpeechErrorType(status, body)
	statusLabel := strconv.Itoa(status)
	if body != nil && body.Status != "" {
		statusLabel = body.Status
	}
	message := rawMessage
	if body != nil && body.Message != "" {
		if statusLabel != "" {
			message = fmt.Sprintf("Gemini API error (%s): %s", statusLabel, body.Message)
		} else {
			message = "Gemini API error: " + body.Message
		}
	}
	if message == "" {
		message = statusText
	}
	code := ""
	if body != nil && body.Code != nil {
		code = strconv.Itoa(*body.Code)
	}
	return newSpeechOverrideError(
		info,
		ErrorKindUpstreamHTTP,
		errorType,
		message,
		status,
		code,
		speechRequestID(header),
		raw,
	)
}

func (s *SpeechRuntime) executeGoogleGenerateContent(
	ctx context.Context,
	cfg *speechOverrideConfig,
	info runtimeErrorInfo,
	modelID string,
	body map[string]any,
) (int, http.Header, []byte, string, *Error) {
	endpoint, err := googleGenerateContentEndpoint(cfg.baseURL, modelID)
	if err != nil {
		out := info.err(ErrorKindInvalidInput, err.Error(), nil)
		out.ErrorType = providers.ErrorProviderBiz
		return 0, nil, nil, "", out
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return 0, nil, nil, "", info.err(ErrorKindInvalidInput, "failed to encode speech request", encodeErr)
	}
	auth := map[string]string{"x-goog-api-key": strings.TrimSpace(cfg.cred.APIKey)}
	headers := cfg.requestHeaders(auth)
	headers.Set("Content-Type", "application/json")
	response, typedErr := s.executeSpeechMethod(ctx, http.MethodPost, endpoint, encoded, headers, info)
	if typedErr != nil {
		return 0, nil, nil, "", typedErr
	}
	status, header, responseBody, statusText, readErr := s.readSpeechAttempt(ctx, response, info)
	if readErr != nil {
		return status, header, nil, statusText, readErr
	}
	return status, header, responseBody, statusText, nil
}

func googleFloatToInt64(value *float64) *int64 {
	if value == nil {
		return nil
	}
	converted := int64(*value)
	return &converted
}

func googleTokenCount(details []googleModalityTokenCount, modality string) *float64 {
	for _, detail := range details {
		if strings.EqualFold(detail.Modality, modality) && detail.TokenCount != nil {
			return detail.TokenCount
		}
	}
	return nil
}

func convertGeminiSpeechTokenUsage(usage *googleUsageMetadata) *ModelUsage {
	if usage == nil {
		return nil
	}
	inputTokens := usage.PromptTokenCount
	outputTokens := googleTokenCount(usage.CandidatesTokensDetails, "AUDIO")
	if outputTokens == nil {
		outputTokens = usage.CandidatesTokenCount
	}
	if inputTokens == nil || outputTokens == nil {
		return nil
	}
	totalTokens := *inputTokens + *outputTokens
	if usage.TotalTokenCount != nil {
		totalTokens = *usage.TotalTokenCount
	}
	return &ModelUsage{
		InputTextTokens:   googleFloatToInt64(inputTokens),
		OutputAudioTokens: googleFloatToInt64(outputTokens),
		TotalInputTokens:  googleFloatToInt64(inputTokens),
		TotalOutputTokens: googleFloatToInt64(outputTokens),
		TotalTokens:       googleFloatToInt64(&totalTokens),
	}
}

func convertGoogleAIUsage(usage *googleUsageMetadata) *ModelUsage {
	if usage == nil {
		return nil
	}
	totalCandidates := 0.0
	if usage.CandidatesTokenCount != nil {
		totalCandidates = *usage.CandidatesTokenCount
	} else {
		for _, detail := range usage.CandidatesTokensDetails {
			if detail.TokenCount != nil {
				totalCandidates += *detail.TokenCount
			}
		}
	}
	outputImage := 0.0
	if value := googleTokenCount(usage.CandidatesTokensDetails, "IMAGE"); value != nil {
		outputImage = *value
	}
	outputText := totalCandidates - outputImage
	if textDetails := googleTokenCount(usage.CandidatesTokensDetails, "TEXT"); textDetails != nil && *textDetails > 0 {
		outputText = *textDetails
	}
	if outputText < 0 {
		outputText = 0
	}
	reasoning := 0.0
	if usage.ThoughtsTokenCount != nil {
		reasoning = *usage.ThoughtsTokenCount
	}
	totalOutput := totalCandidates + reasoning
	totalInput := usage.PromptTokenCount
	if usage.ToolUsePromptTokenCount != nil {
		base := 0.0
		if usage.PromptTokenCount != nil {
			base = *usage.PromptTokenCount
		}
		value := base + *usage.ToolUsePromptTokenCount
		totalInput = &value
	}
	normalized := &ModelUsage{
		InputAudioTokens:      googleFloatToInt64(googleTokenCount(usage.PromptTokensDetails, "AUDIO")),
		InputCachedTokens:     googleFloatToInt64(usage.CachedContentTokenCount),
		InputImageTokens:      googleFloatToInt64(googleTokenCount(usage.PromptTokensDetails, "IMAGE")),
		InputTextTokens:       googleFloatToInt64(googleTokenCount(usage.PromptTokensDetails, "TEXT")),
		InputVideoTokens:      googleFloatToInt64(googleTokenCount(usage.PromptTokensDetails, "VIDEO")),
		OutputImageTokens:     googleFloatToInt64(&outputImage),
		OutputReasoningTokens: googleFloatToInt64(usage.ThoughtsTokenCount),
		OutputTextTokens:      googleFloatToInt64(&outputText),
		TotalInputTokens:      googleFloatToInt64(totalInput),
		TotalOutputTokens:     googleFloatToInt64(&totalOutput),
		TotalTokens:           googleFloatToInt64(usage.TotalTokenCount),
	}
	return normalized
}
