package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type videoStatusQueryResult struct {
	response   *VideoStatusResponse
	manifest   providers.Provider
	resolution *Resolution
	assembly   *Assembly
	info       runtimeErrorInfo
}

// QueryVideoStatus runs one OpenAI-compatible GET /videos/{inferenceId}
// request and returns the parsed status payload. It performs a single request
// and never starts a polling loop.
func (v *VideoRuntime) QueryVideoStatus(
	ctx context.Context,
	req QueryVideoStatusRequest,
) (*VideoStatusResponse, error) {
	if v == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "video runtime is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	providerID := strings.TrimSpace(req.Provider)
	modelID := strings.TrimSpace(req.Model)
	secrets := make([]string, 0, 2)
	if req.Credentials.APIKey != "" {
		secrets = append(secrets, req.Credentials.APIKey)
	}

	ctx, span := v.tracer.Start(
		ctx,
		"model.video.query",
		trace.WithAttributes(
			attribute.String("provider", providerID),
			attribute.String("model", modelID),
		),
	)
	defer span.End()
	setAttemptSpanAttributes(span, req.Attempt)

	providerID = strings.TrimSpace(providerID)
	modelID = strings.TrimSpace(modelID)
	info := runtimeErrorInfo{
		provider: providerID,
		model:    modelID,
		secrets:  append([]string(nil), secrets...),
	}
	manifest, typedErr := v.validateVideoStatusRequest(req, &info)
	if typedErr != nil {
		recordSpanError(span, typedErr, secrets...)
		return nil, typedErr
	}
	if handler, ok := v.videoOverride(manifest.ID); ok {
		if handler.statusUnsupportedText != "" {
			typedErr := info.err(
				ErrorKindVideoUnsupported,
				handler.statusUnsupportedText,
				nil,
			)
			recordSpanError(span, typedErr, secrets...)
			return nil, typedErr
		}
		call, typedErr := v.prepareVideoOverrideCall(
			ctx,
			manifest,
			modelID,
			req.Credentials,
			req.EncryptedKeyVaults,
			req.ExtraHeaders,
			req.UserID,
			req.WorkspaceID,
			&info,
			&secrets,
		)
		if typedErr != nil {
			recordSpanError(span, typedErr, secrets...)
			return nil, typedErr
		}
		if span != nil {
			span.SetAttributes(attribute.String("protocol", string(manifest.Protocol)))
		}
		response, typedErr := handler.query(v, ctx, req, call, modelID, info)
		if typedErr != nil {
			recordSpanError(span, typedErr, secrets...)
			return nil, typedErr
		}
		span.SetStatus(codes.Ok, "")
		return response, nil
	}

	queried, typedErr := v.queryCommonVideoStatus(ctx, req, span, &secrets, manifest, info)
	if typedErr != nil {
		recordSpanError(span, typedErr, secrets...)
		return nil, typedErr
	}
	span.SetStatus(codes.Ok, "")
	return queried.response, nil
}

// PollVideoStatus performs one status query and normalizes the upstream state
// into pending, success, or failed. The common path never loops or retries.
func (v *VideoRuntime) PollVideoStatus(
	ctx context.Context,
	req PollVideoStatusRequest,
) (*PollVideoStatusResult, error) {
	if v == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "video runtime is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	providerID := strings.TrimSpace(req.Provider)
	modelID := strings.TrimSpace(req.Model)
	secrets := make([]string, 0, 2)
	if req.Credentials.APIKey != "" {
		secrets = append(secrets, req.Credentials.APIKey)
	}

	ctx, span := v.tracer.Start(
		ctx,
		"model.video.poll",
		trace.WithAttributes(
			attribute.String("provider", providerID),
			attribute.String("model", modelID),
		),
	)
	defer span.End()
	setAttemptSpanAttributes(span, req.Attempt)

	providerID = strings.TrimSpace(providerID)
	modelID = strings.TrimSpace(modelID)
	info := runtimeErrorInfo{
		provider: providerID,
		model:    modelID,
		secrets:  append([]string(nil), secrets...),
	}
	manifest, typedErr := v.validateVideoStatusRequest(req, &info)
	if typedErr != nil {
		recordSpanError(span, typedErr, secrets...)
		return nil, typedErr
	}
	if handler, ok := v.videoOverride(manifest.ID); ok {
		if handler.statusUnsupportedText != "" {
			typedErr := info.err(
				ErrorKindVideoUnsupported,
				handler.statusUnsupportedText,
				nil,
			)
			recordSpanError(span, typedErr, secrets...)
			return nil, typedErr
		}
		call, typedErr := v.prepareVideoOverrideCall(
			ctx,
			manifest,
			modelID,
			req.Credentials,
			req.EncryptedKeyVaults,
			req.ExtraHeaders,
			req.UserID,
			req.WorkspaceID,
			&info,
			&secrets,
		)
		if typedErr != nil {
			recordSpanError(span, typedErr, secrets...)
			return nil, typedErr
		}
		if span != nil {
			span.SetAttributes(attribute.String("protocol", string(manifest.Protocol)))
		}
		result, typedErr := handler.poll(v, ctx, req, call, modelID, info)
		if typedErr != nil {
			recordSpanError(span, typedErr, secrets...)
			return nil, typedErr
		}
		span.SetStatus(codes.Ok, "")
		return result, nil
	}

	queried, typedErr := v.queryCommonVideoStatus(ctx, req, span, &secrets, manifest, info)
	if typedErr != nil {
		recordSpanError(span, typedErr, secrets...)
		return nil, typedErr
	}

	result, typedErr := v.normalizeVideoPollResult(req.InferenceID, queried)
	if typedErr != nil {
		recordSpanError(span, typedErr, secrets...)
		return nil, typedErr
	}
	span.SetStatus(codes.Ok, "")
	return result, nil
}

func (v *VideoRuntime) validateVideoStatusRequest(
	req QueryVideoStatusRequest,
	info *runtimeErrorInfo,
) (providers.Provider, *Error) {
	providerID := strings.TrimSpace(req.Provider)
	modelID := strings.TrimSpace(req.Model)
	inferenceID := strings.TrimSpace(req.InferenceID)
	if providerID == "" {
		return providers.Provider{}, info.err(ErrorKindInvalidInput, "provider is required", nil)
	}
	if inferenceID == "" {
		return providers.Provider{}, info.err(
			ErrorKindInvalidInput,
			"inferenceId is required",
			nil,
		)
	}
	return v.validateVideoProvider(providerID, modelID, info)
}

func (v *VideoRuntime) queryCommonVideoStatus(
	ctx context.Context,
	req QueryVideoStatusRequest,
	span trace.Span,
	secrets *[]string,
	manifest providers.Provider,
	info runtimeErrorInfo,
) (*videoStatusQueryResult, *Error) {
	modelID := strings.TrimSpace(req.Model)
	inferenceID := strings.TrimSpace(req.InferenceID)

	resolution, assembly, typedErr := v.assembleVideo(
		ctx,
		span,
		videoCallInput{
			Provider:           manifest.ID,
			Model:              modelID,
			Credentials:        req.Credentials,
			EncryptedKeyVaults: req.EncryptedKeyVaults,
			ExtraHeaders:       req.ExtraHeaders,
			UserID:             req.UserID,
			WorkspaceID:        req.WorkspaceID,
			Attempt:            req.Attempt,
		},
		manifest,
		&info,
		secrets,
	)
	if typedErr != nil {
		return nil, typedErr
	}

	path := "/videos/" + url.PathEscape(inferenceID)
	endpoint, joinErr := protocol.JoinURL(assembly.BaseURL, path)
	if joinErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build video status URL", nil)
	}
	headers := videoRequestHeaders(ctx, assembly, "application/json", "application/json")
	response, typedErr := v.executeVideoRequest(ctx, http.MethodGet, endpoint, nil, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		protoErr := protocol.DecodeHTTPError(response)
		return nil, mapVideoUpstreamError(manifest, resolution, info, protoErr, ErrorKindUpstreamHTTP)
	}
	body, typedErr := v.readVideoResponseBody(ctx, response, info)
	if typedErr != nil {
		return nil, typedErr
	}
	parsed, typedErr := decodeVideoStatusResponse(body, info)
	if typedErr != nil {
		return nil, typedErr
	}

	return &videoStatusQueryResult{
		response:   parsed,
		manifest:   manifest,
		resolution: resolution,
		assembly:   assembly,
		info:       info,
	}, nil
}

func (v *VideoRuntime) normalizeVideoPollResult(
	inferenceID string,
	queried *videoStatusQueryResult,
) (*PollVideoStatusResult, *Error) {
	switch normalizeVideoPollStatus(queried.response.Status) {
	case VideoPollStatusSuccess:
		videoURL := strings.TrimSpace(queried.response.URL)
		if videoURL == "" {
			videoURL = strings.TrimSpace(queried.response.VideoURL)
		}
		if videoURL == "" {
			contentPath := "/videos/" + url.PathEscape(strings.TrimSpace(inferenceID)) + "/content"
			built, err := protocol.JoinURL(queried.assembly.BaseURL, contentPath)
			if err != nil {
				return nil, queried.info.err(
					ErrorKindInvalidInput,
					"failed to build video content URL",
					nil,
				)
			}
			videoURL = built
		}
		return &PollVideoStatusResult{
			Status:   VideoPollStatusSuccess,
			VideoURL: videoURL,
			Headers:  videoDownloadHeaders(queried.manifest, queried.assembly),
			Usage:    queried.response.Usage,
		}, nil

	case VideoPollStatusFailed:
		message := "Video generation failed"
		code := ""
		if queried.response.Error != nil {
			if responseMessage := strings.TrimSpace(queried.response.Error.Message); responseMessage != "" {
				message = responseMessage
			}
			code = queried.response.Error.Code
		}
		return &PollVideoStatusResult{
			Status:    VideoPollStatusFailed,
			Error:     redactText(message, queried.info.secrets...),
			ErrorCode: redactText(code, queried.info.secrets...),
		}, nil

	default:
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	}
}

func normalizeVideoPollStatus(raw string) VideoPollStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "succeeded", "success", "done":
		return VideoPollStatusSuccess
	case "failed", "failure", "error", "cancelled", "canceled", "expired":
		return VideoPollStatusFailed
	default:
		// The baseline treats queued, in_progress, and every other unknown
		// non-completed/non-failed status as pending
		// (core/openaiCompatible/createVideo.ts:106-107).
		return VideoPollStatusPending
	}
}

func videoDownloadHeaders(
	manifest providers.Provider,
	assembly *Assembly,
) map[string]string {
	if assembly == nil || assembly.ClientConfig.Headers == nil {
		return nil
	}
	headers := assembly.ClientConfig.Headers
	if authorization := headers.Get("Authorization"); authorization != "" {
		return map[string]string{"Authorization": authorization}
	}
	if manifest.AuthScheme == providers.AuthHeader && manifest.AuthHeader != "" {
		if value := headers.Get(manifest.AuthHeader); value != "" {
			return map[string]string{manifest.AuthHeader: value}
		}
	}
	return nil
}

func decodeVideoStatusResponse(
	body []byte,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid video status response: empty response body",
			nil,
		)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid video status response: malformed JSON",
			nil,
		)
	}

	statusRaw, ok := fields["status"]
	if !ok || !hasJSONValue(statusRaw) {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid video status response: missing status field",
			nil,
		)
	}
	var status string
	if err := json.Unmarshal(statusRaw, &status); err != nil {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid video status response: malformed status field",
			nil,
		)
	}
	status = strings.TrimSpace(status)
	if status == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid video status response: missing status field",
			nil,
		)
	}

	result := &VideoStatusResponse{
		Status: status,
		Raw:    append(json.RawMessage(nil), trimmed...),
	}
	result.CompletedAt = decodeOptionalInt64(fields, "completed_at")
	result.Created = decodeOptionalInt64(fields, "created")
	result.CreatedAt = decodeOptionalInt64(fields, "created_at")
	result.Duration = decodeOptionalFloat(fields, "duration")
	result.ExpiresAt = decodeOptionalInt64(fields, "expires_at")
	result.Height = decodeOptionalInt(fields, "height")
	result.ID = decodeOptionalStringField(fields, "id")
	result.Model = decodeOptionalStringField(fields, "model")
	result.Object = decodeOptionalStringField(fields, "object")
	result.Progress = decodeOptionalFloat(fields, "progress")
	result.Prompt = decodeOptionalStringField(fields, "prompt")
	if seconds := decodeOptionalStringOrNumberField(fields, "seconds"); seconds != "" {
		result.Seconds = &seconds
	}
	result.Size = decodeOptionalStringField(fields, "size")
	result.URL = decodeOptionalStringField(fields, "url")
	result.VideoURL = firstNonEmptyStringField(fields, "video_url", "videoUrl")
	result.Width = decodeOptionalInt(fields, "width")

	if errorRaw, exists := fields["error"]; exists && hasJSONValue(errorRaw) {
		statusError, err := decodeVideoStatusError(errorRaw)
		if err != nil {
			return nil, info.err(
				ErrorKindVideoResponseInvalid,
				"Invalid video status response: malformed error field",
				nil,
			)
		}
		result.Error = statusError
	}
	if usageRaw, exists := fields["usage"]; exists && hasJSONValue(usageRaw) {
		usage, err := decodeVideoUsage(usageRaw)
		if err != nil {
			return nil, info.err(
				ErrorKindVideoResponseInvalid,
				"Invalid video status response: malformed usage field",
				nil,
			)
		}
		result.Usage = usage
	}
	return result, nil
}

func decodeVideoStatusError(raw json.RawMessage) (*VideoStatusError, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] == '"' {
		var message string
		if err := json.Unmarshal(trimmed, &message); err != nil {
			return nil, err
		}
		return &VideoStatusError{Message: message}, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, errors.New("video status error must be an object or string")
	}
	return &VideoStatusError{
		Code:    decodeOptionalStringOrNumberField(fields, "code"),
		Message: decodeOptionalStringOrNumberField(fields, "message"),
	}, nil
}

func decodeVideoUsage(raw json.RawMessage) (*VideoGenerationUsage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, errors.New("video usage must be a JSON object")
	}

	usage := &VideoGenerationUsage{}
	present := false

	inputTokens, hasInput, err := firstVideoTokenField(
		fields,
		"input_tokens",
		"inputTokens",
		"total_input_tokens",
		"totalInputTokens",
	)
	if err != nil {
		return nil, err
	}
	completionTokens, hasCompletion, err := firstVideoTokenField(
		fields,
		"completion_tokens",
		"completionTokens",
		"output_tokens",
		"outputTokens",
		"total_output_tokens",
		"totalOutputTokens",
	)
	if err != nil {
		return nil, err
	}
	totalTokens, hasTotal, err := firstVideoTokenField(fields, "total_tokens", "totalTokens")
	if err != nil {
		return nil, err
	}
	if hasCompletion {
		usage.CompletionTokens = completionTokens
		present = true
	}
	if hasTotal {
		usage.TotalTokens = totalTokens
		present = true
	} else if hasCompletion {
		if hasInput {
			usage.TotalTokens = inputTokens + completionTokens
		} else {
			usage.TotalTokens = completionTokens
		}
	}

	if modelUsageRaw, exists := firstRawField(fields, "model_usage", "modelUsage"); exists &&
		hasJSONValue(modelUsageRaw) {
		modelUsage, err := decodeVideoModelUsage(modelUsageRaw)
		if err != nil {
			return nil, err
		}
		usage.ModelUsage = modelUsage
		present = true
	} else {
		details, hasDetails, err := decodeVideoUsageDetails(fields, inputTokens, completionTokens)
		if err != nil {
			return nil, err
		}
		if hasDetails {
			usage.ModelUsage = details
			present = true
		}
	}

	if !present {
		return nil, nil
	}
	return usage, nil
}

func decodeVideoUsageDetails(
	fields map[string]json.RawMessage,
	inputTokens int64,
	completionTokens int64,
) (*ModelUsage, bool, error) {
	inputRaw, hasInput := firstRawField(fields, "input_tokens_details", "inputTokensDetails")
	outputRaw, hasOutput := firstRawField(fields, "output_tokens_details", "outputTokensDetails")
	if !hasInput && !hasOutput {
		return nil, false, nil
	}

	out := &ModelUsage{}
	hasDetails := false
	inputDetailsParsed := false
	outputDetailsParsed := false
	if hasInput && hasJSONValue(inputRaw) {
		detailFields, err := decodeObjectFields(inputRaw)
		if err != nil {
			return nil, false, err
		}
		inputDetailsParsed = true
		mapping := []struct {
			keys []string
			dest **int64
		}{
			{[]string{"text_tokens", "textTokens"}, &out.InputTextTokens},
			{[]string{"image_tokens", "imageTokens"}, &out.InputImageTokens},
			{[]string{"audio_tokens", "audioTokens"}, &out.InputAudioTokens},
			{[]string{"video_tokens", "videoTokens"}, &out.InputVideoTokens},
			{[]string{"cached_tokens", "cachedTokens"}, &out.InputCachedTokens},
		}
		for _, item := range mapping {
			value, present, err := firstVideoTokenField(detailFields, item.keys...)
			if err != nil {
				return nil, false, err
			}
			if present {
				*item.dest = int64Ptr(value)
				hasDetails = true
			}
		}
	}
	if hasOutput && hasJSONValue(outputRaw) {
		detailFields, err := decodeObjectFields(outputRaw)
		if err != nil {
			return nil, false, err
		}
		outputDetailsParsed = true
		mapping := []struct {
			keys []string
			dest **int64
		}{
			{[]string{"text_tokens", "textTokens"}, &out.OutputTextTokens},
			{[]string{"image_tokens", "imageTokens"}, &out.OutputImageTokens},
			{[]string{"audio_tokens", "audioTokens"}, &out.OutputAudioTokens},
			{[]string{"video_tokens", "videoTokens"}, &out.OutputVideoTokens},
			{[]string{"reasoning_tokens", "reasoningTokens"}, &out.OutputReasoningTokens},
		}
		for _, item := range mapping {
			value, present, err := firstVideoTokenField(detailFields, item.keys...)
			if err != nil {
				return nil, false, err
			}
			if present {
				*item.dest = int64Ptr(value)
				hasDetails = true
			}
		}
	}
	if !hasDetails {
		return nil, false, nil
	}
	if inputTokens > 0 || inputDetailsParsed {
		out.TotalInputTokens = int64Ptr(inputTokens)
	}
	if completionTokens > 0 || outputDetailsParsed {
		out.TotalOutputTokens = int64Ptr(completionTokens)
	}
	return out, true, nil
}

func decodeVideoModelUsage(raw json.RawMessage) (*ModelUsage, error) {
	fields, err := decodeObjectFields(raw)
	if err != nil {
		return nil, err
	}
	out := &ModelUsage{}
	mapping := []struct {
		keys []string
		dest **int64
	}{
		{[]string{"inputCharacters", "input_characters"}, &out.InputCharacters},
		{[]string{"inputTextTokens", "input_text_tokens"}, &out.InputTextTokens},
		{[]string{"inputImageTokens", "input_image_tokens"}, &out.InputImageTokens},
		{[]string{"inputAudioTokens", "input_audio_tokens"}, &out.InputAudioTokens},
		{[]string{"inputVideoTokens", "input_video_tokens"}, &out.InputVideoTokens},
		{[]string{"inputCachedTokens", "input_cached_tokens"}, &out.InputCachedTokens},
		{[]string{"outputTextTokens", "output_text_tokens"}, &out.OutputTextTokens},
		{[]string{"outputImageTokens", "output_image_tokens"}, &out.OutputImageTokens},
		{[]string{"outputAudioTokens", "output_audio_tokens"}, &out.OutputAudioTokens},
		{[]string{"outputVideoTokens", "output_video_tokens"}, &out.OutputVideoTokens},
		{[]string{"outputReasoningTokens", "output_reasoning_tokens"}, &out.OutputReasoningTokens},
		{[]string{"totalInputTokens", "total_input_tokens"}, &out.TotalInputTokens},
		{[]string{"totalOutputTokens", "total_output_tokens"}, &out.TotalOutputTokens},
		{[]string{"totalTokens", "total_tokens"}, &out.TotalTokens},
	}
	for _, item := range mapping {
		value, present, err := firstVideoTokenField(fields, item.keys...)
		if err != nil {
			return nil, err
		}
		if present {
			*item.dest = int64Ptr(value)
		}
	}
	if costRaw, exists := firstRawField(fields, "cost", "cost_usd"); exists && hasJSONValue(costRaw) {
		cost, err := decodeJSONNumber(costRaw)
		if err != nil {
			return nil, err
		}
		out.Cost = &cost
	}
	return out, nil
}

func decodeObjectFields(raw json.RawMessage) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errors.New("expected a JSON object")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, errors.New("expected a JSON object")
	}
	return fields, nil
}

func firstRawField(
	fields map[string]json.RawMessage,
	keys ...string,
) (json.RawMessage, bool) {
	for _, key := range keys {
		if raw, exists := fields[key]; exists {
			return raw, true
		}
	}
	return nil, false
}

func firstVideoTokenField(
	fields map[string]json.RawMessage,
	keys ...string,
) (int64, bool, error) {
	raw, exists := firstRawField(fields, keys...)
	if !exists || !hasJSONValue(raw) {
		return 0, false, nil
	}
	value, err := decodeJSONNumber(raw)
	if err != nil {
		return 0, false, err
	}
	return int64(value), true, nil
}

func decodeJSONNumber(raw json.RawMessage) (float64, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, errors.New("missing number")
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return 0, err
		}
		trimmed = []byte(strings.TrimSpace(text))
	}
	value, err := strconv.ParseFloat(string(trimmed), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, errors.New("invalid number")
	}
	return value, nil
}

func decodeOptionalString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '"' {
		return ""
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return ""
	}
	return value
}

func decodeOptionalStringField(fields map[string]json.RawMessage, key string) string {
	raw, exists := fields[key]
	if !exists {
		return ""
	}
	return decodeOptionalString(raw)
}

func firstNonEmptyStringField(fields map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		if value := decodeOptionalStringField(fields, key); value != "" {
			return value
		}
	}
	return ""
}

func decodeOptionalStringOrNumberField(fields map[string]json.RawMessage, key string) string {
	raw, exists := fields[key]
	if !exists || !hasJSONValue(raw) {
		return ""
	}
	if value := decodeOptionalString(raw); value != "" {
		return value
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return ""
	}
	return number.String()
}

func decodeOptionalFloat(fields map[string]json.RawMessage, key string) *float64 {
	raw, exists := fields[key]
	if !exists || !hasJSONValue(raw) {
		return nil
	}
	value, err := decodeJSONNumber(raw)
	if err != nil {
		return nil
	}
	return &value
}

func decodeOptionalInt64(fields map[string]json.RawMessage, key string) *int64 {
	value := decodeOptionalFloat(fields, key)
	if value == nil {
		return nil
	}
	integer := int64(*value)
	return &integer
}

func decodeOptionalInt(fields map[string]json.RawMessage, key string) *int {
	value := decodeOptionalFloat(fields, key)
	if value == nil {
		return nil
	}
	integer := int(*value)
	return &integer
}
