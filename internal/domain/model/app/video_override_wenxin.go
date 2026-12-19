package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

const wenxinDefaultBaseURL = "https://qianfan.baidubce.com"

// WenxinVideoBaseURL strips the OpenAI-compatible `/v2` suffix, matching
// providers/wenxin/createVideo.ts:113 and index.ts:40-46.
func WenxinVideoBaseURL(baseURL string) string {
	trimmed := strings.Replace(strings.TrimSpace(baseURL), "/v2", "", 1)
	if trimmed == "" {
		return wenxinDefaultBaseURL
	}
	return trimmed
}

func createWenxinVideoOverride(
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
			"type":      "image_url",
		})
	}
	body := map[string]any{
		"content": content,
		"model":   model,
	}
	if aspectRatio, ok := videoStringPtrValue(req.Params.AspectRatio); ok {
		body["aspect_ratio"] = aspectRatio
	}
	if duration, ok := videoDurationTruthy(req.Params.Duration); ok {
		body["duration"] = duration
	}
	if value, ok := videoBoolDefined(req.Params.GenerateAudio); ok {
		body["generate_audio"] = value
	}
	if videoPromptExtendTruthy(req.Params.PromptExtend) {
		body["prompt_extend"] = req.Params.PromptExtend
	}
	if videoBoolTruthy(req.Params.Watermark) {
		body["watermark"] = true
	}

	endpoint, err := joinVideoURL(WenxinVideoBaseURL(call.baseURL), "video/generations")
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build Wenxin video request URL", nil)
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
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Wenxin")
	if typedErr != nil {
		return nil, typedErr
	}
	taskID := strings.TrimSpace(decodeOptionalStringField(fields, "task_id"))
	if taskID == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: missing task_id",
			nil,
		)
	}
	return &CreateVideoResult{InferenceID: taskID}, nil
}

func queryWenxinVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	fields, payload, typedErr := fetchWenxinVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	response := &VideoStatusResponse{
		ID:     firstNonEmptyStringField(fields, "task_id", "id"),
		Model:  decodeOptionalStringField(fields, "model"),
		Status: decodeOptionalStringField(fields, "status"),
		Raw:    append(json.RawMessage(nil), payload...),
	}
	if response.ID == "" {
		response.ID = req.InferenceID
	}
	response.Width = decodeOptionalInt(fields, "width")
	response.Height = decodeOptionalInt(fields, "height")
	response.Duration = decodeOptionalFloat(fields, "duration")
	response.CreatedAt = decodeOptionalInt64(fields, "created_at")
	if content := decodeVideoOverrideObjectField(fields, "content"); content != nil {
		response.URL = decodeOptionalStringField(content, "video_url")
		response.VideoURL = response.URL
	}
	return response, nil
}

func pollWenxinVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	fields, _, typedErr := fetchWenxinVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	switch decodeOptionalStringField(fields, "status") {
	case "succeeded":
		videoURL := ""
		if content := decodeVideoOverrideObjectField(fields, "content"); content != nil {
			videoURL = decodeOptionalStringField(content, "video_url")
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
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  "Video generation failed",
		}, nil
	default:
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	}
}

func fetchWenxinVideoStatus(
	ctx context.Context,
	v *VideoRuntime,
	taskID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (map[string]json.RawMessage, []byte, *Error) {
	statusURL, err := joinVideoURL(WenxinVideoBaseURL(call.baseURL), "video/generations")
	if err != nil {
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to build Wenxin status URL", nil)
	}
	statusURL, err = appendVideoQuery(
		statusURL,
		url.Values{"task_id": []string{strings.TrimSpace(taskID)}},
	)
	if err != nil {
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to build Wenxin status URL", nil)
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodGet,
		statusURL,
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
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Wenxin status")
	if typedErr != nil {
		return nil, nil, typedErr
	}
	return fields, payload, nil
}
