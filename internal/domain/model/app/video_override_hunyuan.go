package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

const hunyuanVideoInferenceSeparator = "::"

func createHunyuanVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	_ VideoGenerationCompletionMode,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	body := map[string]any{
		"model":  model,
		"prompt": req.Params.Prompt,
	}
	if imageURL, ok := videoStringPtrValue(req.Params.ImageURL); ok {
		body["image"] = map[string]any{"url": imageURL}
	}
	if resolution, ok := videoStringPtrValue(req.Params.Resolution); ok {
		body["resolution"] = resolution
	}
	if videoBoolTruthy(req.Params.Watermark) {
		body["logo_add"] = 1
	}

	endpoint, err := joinVideoURL(call.baseURL, "api/video/submit")
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build Hunyuan video request URL", nil)
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodPost,
		endpoint,
		body,
		nil,
		info,
	)
	if typedErr != nil {
		return nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Hunyuan submit")
	if typedErr != nil {
		return nil, typedErr
	}
	if providerError := decodeVideoOverrideObjectField(fields, "error"); providerError != nil {
		if message := decodeOptionalStringField(providerError, "message"); message != "" {
			return nil, videoOverrideBizError(
				info,
				"Hunyuan API error: "+message,
				decodeOptionalStringOrNumberField(providerError, "code"),
			)
		}
	}
	taskID := strings.TrimSpace(decodeOptionalStringField(fields, "id"))
	if taskID == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"No task id returned from submit endpoint",
			nil,
		)
	}
	return &CreateVideoResult{
		InferenceID: model + hunyuanVideoInferenceSeparator + taskID,
	}, nil
}

func queryHunyuanVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	fields, payload, typedErr := fetchHunyuanVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	return hunyuanVideoStatusResponse(fields, payload, req.InferenceID), nil
}

func pollHunyuanVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	fields, _, typedErr := fetchHunyuanVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	if providerError := decodeVideoOverrideObjectField(fields, "error"); providerError != nil {
		if message := decodeOptionalStringField(providerError, "message"); message != "" {
			return &PollVideoStatusResult{
				Status:    VideoPollStatusFailed,
				Error:     redactText(message, info.secrets...),
				ErrorCode: redactText(decodeOptionalStringOrNumberField(providerError, "code"), info.secrets...),
			}, nil
		}
	}
	status := strings.TrimSpace(decodeOptionalStringField(fields, "status"))
	switch status {
	case "":
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	case "completed":
		videoURL := hunyuanVideoURL(fields)
		if videoURL == "" {
			return &PollVideoStatusResult{
				Status: VideoPollStatusFailed,
				Error:  "Video task completed but no URL was returned",
			}, nil
		}
		return &PollVideoStatusResult{
			Status:   VideoPollStatusSuccess,
			VideoURL: videoURL,
		}, nil
	case "failed":
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  "Video generation failed",
		}, nil
	default:
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	}
}

func hunyuanVideoStatusResponse(
	fields map[string]json.RawMessage,
	payload []byte,
	inferenceID string,
) *VideoStatusResponse {
	status := decodeOptionalStringField(fields, "status")
	response := &VideoStatusResponse{
		Status: status,
		ID:     firstNonEmptyStringField(fields, "request_id", "id"),
		URL:    hunyuanVideoURL(fields),
		Raw:    append(json.RawMessage(nil), payload...),
	}
	response.VideoURL = response.URL
	if response.ID == "" {
		response.ID = inferenceID
	}
	if providerError := decodeVideoOverrideObjectField(fields, "error"); providerError != nil {
		response.Error = &VideoStatusError{
			Code:    decodeOptionalStringOrNumberField(providerError, "code"),
			Message: decodeOptionalStringField(providerError, "message"),
		}
	}
	return response
}

func fetchHunyuanVideoStatus(
	ctx context.Context,
	v *VideoRuntime,
	inferenceID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (map[string]json.RawMessage, []byte, *Error) {
	model, taskID := parseHunyuanVideoInferenceID(inferenceID)
	body := map[string]any{"id": taskID}
	if model != "" {
		body["model"] = model
	}
	endpoint, err := joinVideoURL(call.baseURL, "api/video/query")
	if err != nil {
		return nil, nil, info.err(
			ErrorKindInvalidInput,
			"failed to build Hunyuan video status URL",
			nil,
		)
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodPost,
		endpoint,
		body,
		nil,
		info,
	)
	if typedErr != nil {
		return nil, nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Hunyuan query")
	if typedErr != nil {
		return nil, nil, typedErr
	}
	return fields, payload, nil
}

func parseHunyuanVideoInferenceID(inferenceID string) (model, taskID string) {
	parts := strings.Split(strings.TrimSpace(inferenceID), hunyuanVideoInferenceSeparator)
	if len(parts) < 2 || parts[1] == "" {
		return "", strings.TrimSpace(inferenceID)
	}
	return parts[0], parts[1]
}

func hunyuanVideoURL(fields map[string]json.RawMessage) string {
	if data := decodeVideoOverrideObjectField(fields, "data"); data != nil {
		if url := decodeOptionalStringField(data, "url"); url != "" {
			return url
		}
	}
	return decodeOptionalStringField(fields, "url")
}
