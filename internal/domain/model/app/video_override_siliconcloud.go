package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

func createSiliconCloudVideoOverride(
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
	if size, ok := videoStringPtrValue(req.Params.Size); ok {
		body["image_size"] = size
	}
	if req.Params.Seed != nil {
		body["seed"] = *req.Params.Seed
	}
	if imageURL, ok := videoStringPtrValue(req.Params.ImageURL); ok {
		body["image"] = imageURL
	}

	endpoint, err := joinVideoURL(call.baseURL, "video/submit")
	if err != nil {
		return nil, info.err(
			ErrorKindInvalidInput,
			"failed to build SiliconCloud video request URL",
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
		return nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "SiliconCloud")
	if typedErr != nil {
		return nil, typedErr
	}
	requestID := strings.TrimSpace(decodeOptionalStringField(fields, "requestId"))
	if requestID == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: missing requestId",
			nil,
		)
	}
	return &CreateVideoResult{InferenceID: requestID}, nil
}

func querySiliconCloudVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	fields, payload, typedErr := fetchSiliconCloudVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	response := &VideoStatusResponse{
		ID:     firstNonEmptyStringField(fields, "requestId"),
		Status: decodeOptionalStringField(fields, "status"),
		Raw:    append(json.RawMessage(nil), payload...),
	}
	if response.ID == "" {
		response.ID = req.InferenceID
	}
	if videoURL := siliconCloudVideoURL(fields); videoURL != "" {
		response.URL = videoURL
		response.VideoURL = videoURL
	}
	response.Error = siliconCloudStatusError(fields)
	return response, nil
}

func pollSiliconCloudVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	fields, _, typedErr := fetchSiliconCloudVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	switch decodeOptionalStringField(fields, "status") {
	case "Succeed":
		videoURL := siliconCloudVideoURL(fields)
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
	case "Failed":
		message := decodeOptionalStringField(fields, "reason")
		code := ""
		if providerError := decodeVideoOverrideObjectField(fields, "error"); providerError != nil {
			if message == "" {
				message = decodeOptionalStringField(providerError, "message")
			}
			code = decodeOptionalStringOrNumberField(providerError, "code")
		}
		if message == "" {
			message = "Video generation failed"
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

func fetchSiliconCloudVideoStatus(
	ctx context.Context,
	v *VideoRuntime,
	requestID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (map[string]json.RawMessage, []byte, *Error) {
	endpoint, err := joinVideoURL(call.baseURL, "video/status")
	if err != nil {
		return nil, nil, info.err(
			ErrorKindInvalidInput,
			"failed to build SiliconCloud status URL",
			nil,
		)
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodPost,
		endpoint,
		map[string]any{"requestId": strings.TrimSpace(requestID)},
		nil,
		info,
	)
	if typedErr != nil {
		return nil, nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "SiliconCloud status")
	if typedErr != nil {
		return nil, nil, typedErr
	}
	return fields, payload, nil
}

func siliconCloudVideoURL(fields map[string]json.RawMessage) string {
	results := decodeVideoOverrideObjectField(fields, "results")
	if results == nil {
		return ""
	}
	for _, rawVideo := range decodeVideoOverrideArray(results, "videos") {
		video, err := decodeObjectFields(rawVideo)
		if err != nil {
			continue
		}
		if url := decodeOptionalStringField(video, "url"); url != "" {
			return url
		}
	}
	return ""
}

func siliconCloudStatusError(fields map[string]json.RawMessage) *VideoStatusError {
	message := decodeOptionalStringField(fields, "reason")
	code := ""
	if providerError := decodeVideoOverrideObjectField(fields, "error"); providerError != nil {
		if message == "" {
			message = decodeOptionalStringField(providerError, "message")
		}
		code = decodeOptionalStringOrNumberField(providerError, "code")
	}
	if message == "" && code == "" {
		return nil
	}
	return &VideoStatusError{Code: code, Message: message}
}
