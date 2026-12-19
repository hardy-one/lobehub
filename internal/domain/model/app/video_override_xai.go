package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

func createXAIVideoOverride(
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
	if aspectRatio, ok := videoStringPtrValue(req.Params.AspectRatio); ok {
		body["aspect_ratio"] = aspectRatio
	}
	if duration, ok := videoDurationTruthy(req.Params.Duration); ok {
		body["duration"] = duration
	}
	if resolution, ok := videoStringPtrValue(req.Params.Resolution); ok {
		body["resolution"] = resolution
	}
	if size, ok := videoStringPtrValue(req.Params.Size); ok {
		body["size"] = size
	}

	endpoint, err := joinVideoURL(call.baseURL, "videos/generations")
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build xAI video request URL", nil)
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
	fields, typedErr := decodeVideoOverrideObject(payload, info, "xAI")
	if typedErr != nil {
		return nil, typedErr
	}
	requestID := strings.TrimSpace(decodeOptionalStringField(fields, "request_id"))
	if requestID == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: missing request_id",
			nil,
		)
	}
	return &CreateVideoResult{InferenceID: requestID}, nil
}

func queryXAIVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	fields, payload, typedErr := fetchXAIVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	response := &VideoStatusResponse{
		ID:     req.InferenceID,
		Model:  decodeOptionalStringField(fields, "model"),
		Status: decodeOptionalStringField(fields, "status"),
		Raw:    append(json.RawMessage(nil), payload...),
	}
	if video := decodeVideoOverrideObjectField(fields, "video"); video != nil {
		response.URL = decodeOptionalStringField(video, "url")
		response.VideoURL = response.URL
		response.Duration = decodeOptionalFloat(video, "duration")
	}
	if providerError := decodeVideoOverrideObjectField(fields, "error"); providerError != nil {
		response.Error = &VideoStatusError{
			Code:    decodeOptionalStringOrNumberField(providerError, "code"),
			Message: decodeOptionalStringField(providerError, "message"),
		}
	}
	return response, nil
}

func pollXAIVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	fields, _, typedErr := fetchXAIVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	switch decodeOptionalStringField(fields, "status") {
	case "done":
		videoURL := ""
		if video := decodeVideoOverrideObjectField(fields, "video"); video != nil {
			videoURL = decodeOptionalStringField(video, "url")
		}
		if videoURL == "" {
			return &PollVideoStatusResult{
				Status: VideoPollStatusFailed,
				Error:  "Task succeeded but no video URL found",
			}, nil
		}
		return &PollVideoStatusResult{
			Status:   VideoPollStatusSuccess,
			VideoURL: videoURL,
		}, nil
	case "failed":
		message := "Video generation failed"
		code := ""
		if providerError := decodeVideoOverrideObjectField(fields, "error"); providerError != nil {
			if candidate := decodeOptionalStringField(providerError, "message"); candidate != "" {
				message = candidate
			}
			code = decodeOptionalStringOrNumberField(providerError, "code")
		}
		return &PollVideoStatusResult{
			Status:    VideoPollStatusFailed,
			Error:     redactText(message, info.secrets...),
			ErrorCode: redactText(code, info.secrets...),
		}, nil
	default:
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	}
}

func fetchXAIVideoStatus(
	ctx context.Context,
	v *VideoRuntime,
	requestID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (map[string]json.RawMessage, []byte, *Error) {
	endpoint, err := joinVideoURL(
		call.baseURL,
		"videos/"+url.PathEscape(strings.TrimSpace(requestID)),
	)
	if err != nil {
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to build xAI status URL", nil)
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodGet,
		endpoint,
		nil,
		map[string]string{"Content-Type": "application/json"},
		info,
	)
	if typedErr != nil {
		return nil, nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "xAI status")
	if typedErr != nil {
		return nil, nil, typedErr
	}
	return fields, payload, nil
}
