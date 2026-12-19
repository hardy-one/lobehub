package app

import (
	"context"
	"net/http"
	"strings"
)

func createVolcengineVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	_ VideoGenerationCompletionMode,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	content := []any{
		map[string]any{"text": req.Params.Prompt, "type": "text"},
	}
	if imageURL, ok := videoStringPtrValue(req.Params.ImageURL); ok {
		content = append(content, map[string]any{
			"image_url": map[string]any{"url": imageURL},
			"role":      "first_frame",
			"type":      "image_url",
		})
	}
	if len(req.Params.ImageURLs) > 0 {
		if len(req.Params.ImageURLs) == 1 &&
			req.Params.EndImageURL != nil && *req.Params.EndImageURL != "" {
			content = append(content, map[string]any{
				"image_url": map[string]any{"url": req.Params.ImageURLs[0]},
				"role":      "first_frame",
				"type":      "image_url",
			})
		} else {
			for _, value := range req.Params.ImageURLs {
				content = append(content, map[string]any{
					"image_url": map[string]any{"url": value},
					"role":      "reference_image",
					"type":      "image_url",
				})
			}
		}
	}
	if endImageURL, ok := videoStringPtrValue(req.Params.EndImageURL); ok {
		content = append(content, map[string]any{
			"image_url": map[string]any{"url": endImageURL},
			"role":      "last_frame",
			"type":      "image_url",
		})
	}

	watermark := false
	if value, ok := videoBoolDefined(req.Params.Watermark); ok {
		watermark = value
	}
	body := map[string]any{
		"content":   content,
		"model":     model,
		"watermark": watermark,
	}
	if videoBoolTruthy(req.Params.WebSearch) {
		body["tools"] = []any{map[string]any{"type": "web_search"}}
	}
	if aspectRatio, ok := videoStringDefined(req.Params.AspectRatio); ok {
		body["ratio"] = aspectRatio
	}
	if req.Params.Duration != nil {
		body["duration"] = *req.Params.Duration
	}
	if value, ok := videoBoolDefined(req.Params.GenerateAudio); ok {
		body["generate_audio"] = value
	}
	if req.Params.Seed != nil {
		body["seed"] = *req.Params.Seed
	}
	if value, ok := videoStringDefined(req.Params.Resolution); ok {
		body["resolution"] = value
	}
	if value, ok := videoBoolDefined(req.Params.CameraFixed); ok {
		body["camera_fixed"] = value
	}
	if callbackURL := strings.TrimSpace(req.CallbackURL); callbackURL != "" {
		body["callback_url"] = callbackURL
	}

	endpoint, err := joinVideoURL(call.baseURL, "contents/generations/tasks")
	if err != nil {
		return nil, info.err(
			ErrorKindInvalidInput,
			"failed to build Volcengine video request URL",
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
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Volcengine")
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
