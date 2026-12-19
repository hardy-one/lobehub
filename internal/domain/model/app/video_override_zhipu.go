package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

func createZhipuVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	_ VideoGenerationCompletionMode,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	requestModel := v.resolveMappedModelID(model)
	body := map[string]any{
		"model":  requestModel,
		"prompt": req.Params.Prompt,
	}
	imageURLs := make([]string, 0, len(req.Params.ImageURLs)+2)
	if imageURL, ok := videoStringPtrValue(req.Params.ImageURL); ok {
		imageURLs = append(imageURLs, imageURL)
	}
	imageURLs = append(imageURLs, req.Params.ImageURLs...)
	if endImageURL, ok := videoStringPtrValue(req.Params.EndImageURL); ok {
		imageURLs = append(imageURLs, endImageURL)
	}
	if len(imageURLs) > 0 {
		body["image_url"] = imageURLs
	}
	if aspectRatio, ok := videoStringPtrValue(req.Params.AspectRatio); ok {
		body["aspect_ratio"] = aspectRatio
	}
	if duration, ok := videoDurationTruthy(req.Params.Duration); ok {
		body["duration"] = duration
	}
	if value, ok := videoBoolDefined(req.Params.GenerateAudio); ok {
		body["with_audio"] = value
	}
	if size, ok := videoStringPtrValue(req.Params.Size); ok {
		body["size"] = size
	}
	if resolution, ok := videoStringPtrValue(req.Params.Resolution); ok {
		body["quality"] = resolution
	}
	if value, ok := videoBoolDefined(req.Params.Watermark); ok {
		body["watermark_enabled"] = value
	}

	endpoint, err := joinVideoURL(call.baseURL, "videos/generations")
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build Zhipu video request URL", nil)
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
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Zhipu")
	if typedErr != nil {
		return nil, typedErr
	}
	taskID := strings.TrimSpace(decodeOptionalStringField(fields, "id"))
	if taskID == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: missing task id",
			nil,
		)
	}
	return &CreateVideoResult{InferenceID: taskID}, nil
}

func queryZhipuVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	fields, payload, typedErr := fetchZhipuVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	response := &VideoStatusResponse{
		ID:     firstNonEmptyStringField(fields, "id"),
		Status: decodeOptionalStringField(fields, "task_status"),
		Raw:    append(json.RawMessage(nil), payload...),
	}
	if response.ID == "" {
		response.ID = req.InferenceID
	}
	response.URL = zhipuVideoURL(fields)
	response.VideoURL = response.URL
	if providerError := decodeVideoOverrideObjectField(fields, "error"); providerError != nil {
		response.Error = &VideoStatusError{
			Code:    decodeOptionalStringOrNumberField(providerError, "code"),
			Message: decodeOptionalStringField(providerError, "message"),
		}
	}
	return response, nil
}

func pollZhipuVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	fields, _, typedErr := fetchZhipuVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	switch decodeOptionalStringField(fields, "task_status") {
	case "SUCCESS":
		videoURL := zhipuVideoURL(fields)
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
	case "FAIL":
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

func fetchZhipuVideoStatus(
	ctx context.Context,
	v *VideoRuntime,
	inferenceID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (map[string]json.RawMessage, []byte, *Error) {
	endpoint, err := joinVideoURL(
		call.baseURL,
		"async-result/"+url.PathEscape(strings.TrimSpace(inferenceID)),
	)
	if err != nil {
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to build Zhipu status URL", nil)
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
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Zhipu status")
	if typedErr != nil {
		return nil, nil, typedErr
	}
	return fields, payload, nil
}

func zhipuVideoURL(fields map[string]json.RawMessage) string {
	for _, rawResult := range decodeVideoOverrideArray(fields, "video_result") {
		result, err := decodeObjectFields(rawResult)
		if err != nil {
			continue
		}
		if url := decodeOptionalStringField(result, "url"); url != "" {
			return url
		}
	}
	return ""
}
