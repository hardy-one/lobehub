package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const qwenDefaultDashScopeURL = "https://dashscope.aliyuncs.com"

var (
	qwenImage2VideoPatterns = []*regexp.Regexp{
		regexp.MustCompile(`^wan2\.(2|5)-i2v-`),
		regexp.MustCompile(`^wanx2\.(0|1)-i2v-`),
		regexp.MustCompile(`img2video$`),
		regexp.MustCompile(`reference2video$`),
		regexp.MustCompile(`i2v$`),
		regexp.MustCompile(`it2v$`),
	}
	qwenKeyframe2VideoPatterns = []*regexp.Regexp{
		regexp.MustCompile(`^wan2\.(2|5)-kf2v-`),
		regexp.MustCompile(`start-end2video$`),
		regexp.MustCompile(`kf2v$`),
	}
	qwenReference2VideoPatterns = []*regexp.Regexp{
		regexp.MustCompile(`r2v$`),
	}
)

func matchesQwenVideoPattern(model string, patterns []*regexp.Regexp) bool {
	for _, pattern := range patterns {
		if pattern.MatchString(model) {
			return true
		}
	}
	return false
}

// QwenDashScopeBaseURL strips the OpenAI-compatible suffix from a Qwen base
// URL, matching createQwenVideo
// (providers/qwen/createVideo.ts:375-378, 148-154).
func QwenDashScopeBaseURL(baseURL string) string {
	trimmed := strings.TrimSpace(baseURL)
	if trimmed == "" {
		return qwenDefaultDashScopeURL
	}
	if index := strings.Index(trimmed, "/compatible-mode/v1"); index > -1 {
		trimmed = trimmed[:index]
	}
	if trimmed == "" {
		return qwenDefaultDashScopeURL
	}
	return trimmed
}

func createQwenVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	_ VideoGenerationCompletionMode,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	isImage2Video := matchesQwenVideoPattern(model, qwenImage2VideoPatterns)
	isReference2Video := matchesQwenVideoPattern(model, qwenReference2VideoPatterns)
	isKeyframe2Video := matchesQwenVideoPattern(model, qwenKeyframe2VideoPatterns)
	imageURL, hasImageURL := videoStringPtrValue(req.Params.ImageURL)
	endImageURL, hasEndImageURL := videoStringPtrValue(req.Params.EndImageURL)

	if isImage2Video || isReference2Video {
		if !hasImageURL {
			return nil, info.err(
				ErrorKindInvalidInput,
				"imageUrl is required for image-to-video models",
				nil,
			)
		}
	} else if isKeyframe2Video && (!hasImageURL || !hasEndImageURL) {
		return nil, info.err(
			ErrorKindInvalidInput,
			"imageUrl (first frame) and endImageUrl (last frame) are required for keyframe-to-video models",
			nil,
		)
	}

	input := map[string]any{}
	switch {
	case strings.HasPrefix(model, "vidu/"):
		media := make([]any, 0)
		if hasImageURL {
			media = append(media, map[string]any{"type": "image", "url": imageURL})
		}
		for _, value := range req.Params.ImageURLs {
			media = append(media, map[string]any{"type": "image", "url": value})
		}
		if hasEndImageURL {
			media = append(media, map[string]any{"type": "image", "url": endImageURL})
		}
		if len(media) > 0 {
			input["media"] = media
		}
	case strings.HasPrefix(model, "kling/"):
		media := make([]any, 0)
		if hasImageURL {
			media = append(media, map[string]any{"type": "first_frame", "url": imageURL})
		}
		if len(req.Params.ImageURLs) > 0 {
			if len(req.Params.ImageURLs) == 1 && hasEndImageURL {
				media = append(media, map[string]any{
					"type": "first_frame",
					"url":  req.Params.ImageURLs[0],
				})
			} else {
				for _, value := range req.Params.ImageURLs {
					media = append(media, map[string]any{"type": "refer", "url": value})
				}
			}
		}
		if hasEndImageURL {
			media = append(media, map[string]any{"type": "last_frame", "url": endImageURL})
		}
		if len(media) > 0 {
			input["media"] = media
		}
	case strings.HasPrefix(model, "pixverse/"):
		media := make([]any, 0)
		for _, value := range req.Params.ImageURLs {
			media = append(media, map[string]any{"type": "image_url", "url": value})
		}
		if hasImageURL && !hasEndImageURL {
			media = append(media, map[string]any{"type": "image_url", "url": imageURL})
		} else if hasImageURL && hasEndImageURL {
			media = append(media,
				map[string]any{"type": "first_frame", "url": imageURL},
				map[string]any{"type": "last_frame", "url": endImageURL},
			)
		}
		if len(media) > 0 {
			input["media"] = media
		}
	case strings.HasPrefix(model, "wan2.7") || strings.HasPrefix(model, "happyhorse"):
		media := make([]any, 0)
		if hasImageURL {
			media = append(media, map[string]any{"type": "first_frame", "url": imageURL})
		}
		for _, value := range req.Params.ImageURLs {
			media = append(media, map[string]any{"type": "reference_image", "url": value})
		}
		if hasEndImageURL {
			media = append(media, map[string]any{"type": "last_frame", "url": endImageURL})
		}
		if len(media) > 0 {
			input["media"] = media
		}
	case isReference2Video:
		if hasImageURL {
			input["reference_urls"] = []string{imageURL}
		}
		if len(req.Params.ImageURLs) > 0 {
			input["reference_urls"] = append([]string(nil), req.Params.ImageURLs...)
		}
	case isKeyframe2Video:
		if hasImageURL {
			input["first_frame_url"] = imageURL
		}
		if hasEndImageURL {
			input["last_frame_url"] = endImageURL
		}
	case isImage2Video && hasImageURL:
		input["img_url"] = imageURL
	}
	input["prompt"] = req.Params.Prompt

	parameters := map[string]any{}
	if aspectRatio, ok := videoStringPtrValue(req.Params.AspectRatio); ok {
		if strings.HasPrefix(model, "wan2.7") {
			parameters["ratio"] = aspectRatio
		} else {
			parameters["aspectRatio"] = aspectRatio
		}
	}
	if size, ok := videoStringPtrValue(req.Params.Size); ok {
		parameters["size"] = strings.Replace(size, "x", "*", 1)
	}
	if duration, ok := videoDurationTruthy(req.Params.Duration); ok {
		parameters["duration"] = duration
	}
	if videoBoolTruthy(req.Params.GenerateAudio) {
		parameters["audio"] = true
	}
	if resolution, ok := videoStringPtrValue(req.Params.Resolution); ok {
		if strings.HasPrefix(model, "kling/") {
			if resolution == "1080p" {
				parameters["mode"] = "pro"
			} else {
				parameters["mode"] = "std"
			}
		} else {
			parameters["resolution"] = resolution
		}
	}
	if videoPromptExtendTruthy(req.Params.PromptExtend) {
		parameters["prompt_extend"] = req.Params.PromptExtend
	}
	if videoBoolTruthy(req.Params.Watermark) {
		parameters["watermark"] = true
	}

	taskType := "video-generation"
	if isKeyframe2Video {
		taskType = "image2video"
	}
	endpoint, err := joinVideoURL(
		QwenDashScopeBaseURL(call.baseURL),
		"api/v1/services/aigc/"+taskType+"/video-synthesis",
	)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build Qwen video request URL", nil)
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodPost,
		endpoint,
		map[string]any{
			"input":      input,
			"model":      model,
			"parameters": parameters,
		},
		map[string]string{"X-DashScope-Async": "enable"},
		info,
	)
	if typedErr != nil {
		return nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Qwen")
	if typedErr != nil {
		return nil, typedErr
	}
	output := decodeVideoOverrideObjectField(fields, "output")
	if output == nil {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: missing task_id",
			nil,
		)
	}
	taskID := strings.TrimSpace(decodeOptionalStringField(output, "task_id"))
	if taskID == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: missing task_id",
			nil,
		)
	}
	return &CreateVideoResult{InferenceID: taskID}, nil
}

func queryQwenVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	fields, payload, typedErr := fetchQwenVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	output := decodeVideoOverrideObjectField(fields, "output")
	if output == nil {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid Qwen video status response: missing output",
			nil,
		)
	}
	status := decodeOptionalStringField(output, "task_status")
	if status == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid Qwen video status response: missing task_status",
			nil,
		)
	}
	response := &VideoStatusResponse{
		ID:     firstNonEmptyStringField(output, "task_id"),
		Status: status,
		URL:    decodeOptionalStringField(output, "video_url"),
		Raw:    append(json.RawMessage(nil), payload...),
	}
	response.VideoURL = response.URL
	if message := decodeOptionalStringField(output, "error_message"); message != "" {
		response.Error = &VideoStatusError{Message: message}
	}
	return response, nil
}

func pollQwenVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	fields, _, typedErr := fetchQwenVideoStatus(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	output := decodeVideoOverrideObjectField(fields, "output")
	if output == nil {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid Qwen video status response: missing output",
			nil,
		)
	}
	switch decodeOptionalStringField(output, "task_status") {
	case "SUCCEEDED":
		videoURL := decodeOptionalStringField(output, "video_url")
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
	case "FAILED":
		message := decodeOptionalStringField(output, "error_message")
		if message == "" {
			message = "Video generation failed"
		}
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  redactText(message, info.secrets...),
		}, nil
	default:
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	}
}

func fetchQwenVideoStatus(
	ctx context.Context,
	v *VideoRuntime,
	taskID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (map[string]json.RawMessage, []byte, *Error) {
	endpoint, err := joinVideoURL(
		QwenDashScopeBaseURL(call.baseURL),
		"api/v1/tasks/"+url.PathEscape(strings.TrimSpace(taskID)),
	)
	if err != nil {
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to build Qwen video status URL", nil)
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodGet,
		endpoint,
		nil,
		nil,
		info,
	)
	if typedErr != nil {
		return nil, nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Qwen status")
	if typedErr != nil {
		return nil, nil, typedErr
	}
	return fields, payload, nil
}
