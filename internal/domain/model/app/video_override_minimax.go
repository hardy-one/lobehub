package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

const (
	miniMaxInferenceSeparator = "::"
	miniMaxH3Model            = "MiniMax-H3"
	miniMaxDefaultBaseURL     = "https://api.minimaxi.com/v1"
)

func isMiniMaxH3(model string) bool {
	return strings.EqualFold(strings.TrimSpace(model), miniMaxH3Model)
}

func buildMiniMaxInferenceID(model, taskID string) string {
	return model + miniMaxInferenceSeparator + taskID
}

func parseMiniMaxInferenceID(inferenceID string) (model, taskID string) {
	trimmed := strings.TrimSpace(inferenceID)
	index := strings.Index(trimmed, miniMaxInferenceSeparator)
	if index == -1 {
		return "", trimmed
	}
	return trimmed[:index], trimmed[index+len(miniMaxInferenceSeparator):]
}

// ResolveMiniMaxV2BaseURL rewrites a MiniMax `/v1` base URL to `/v2`.
// Baseline: resolveMiniMaxV2BaseURL (providers/minimax/createVideo.ts:70-76).
func ResolveMiniMaxV2BaseURL(baseURL string) string {
	normalized := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if normalized == "" {
		normalized = miniMaxDefaultBaseURL
	}
	if strings.HasSuffix(normalized, "/v2") {
		return normalized
	}
	if strings.HasSuffix(normalized, "/v1") {
		return normalized[:len(normalized)-3] + "/v2"
	}
	return normalized + "/v2"
}

func createMiniMaxVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	_ VideoGenerationCompletionMode,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	requestModel := v.resolveMappedModelID(model)
	if isMiniMaxH3(model) || isMiniMaxH3(requestModel) {
		return createMiniMaxH3VideoOverride(ctx, v, req, call, requestModel, info)
	}
	return createMiniMaxLegacyVideoOverride(ctx, v, req, call, model, requestModel, info)
}

func createMiniMaxH3VideoOverride(
	ctx context.Context,
	v *VideoRuntime,
	req CreateVideoRequest,
	call *videoOverrideCall,
	requestModel string,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	content := []any{
		map[string]any{"text": req.Params.Prompt, "type": "text"},
	}
	references := GetVideoReferenceImages(
		req.Params.ImageURL,
		req.Params.ImageURLs,
		req.Params.EndImageURL,
	)
	if len(references) > 9 {
		return nil, info.err(
			ErrorKindInvalidInput,
			"MiniMax-H3 supports up to 9 reference images",
			nil,
		)
	}
	hasReferenceImages := len(references) > 0
	if hasReferenceImages {
		for _, reference := range references {
			content = append(content, map[string]any{
				"image_url": map[string]any{"url": reference},
				"role":      "reference_image",
				"type":      "image_url",
			})
		}
	} else {
		if imageURL, ok := videoStringPtrValue(req.Params.ImageURL); ok {
			content = append(content, map[string]any{
				"image_url": map[string]any{"url": imageURL},
				"role":      "first_frame",
				"type":      "image_url",
			})
		}
		if endImageURL, ok := videoStringPtrValue(req.Params.EndImageURL); ok {
			content = append(content, map[string]any{
				"image_url": map[string]any{"url": endImageURL},
				"role":      "last_frame",
				"type":      "image_url",
			})
		}
	}

	ratio := "16:9"
	if aspectRatio, ok := videoStringPtrValue(req.Params.AspectRatio); ok {
		ratio = aspectRatio
	}
	hasFrame := req.Params.ImageURL != nil && *req.Params.ImageURL != "" ||
		req.Params.EndImageURL != nil && *req.Params.EndImageURL != ""
	if !hasReferenceImages && hasFrame {
		ratio = "adaptive"
	}
	watermark := false
	if value, ok := videoBoolDefined(req.Params.Watermark); ok {
		watermark = value
	}
	body := map[string]any{
		"aigc_watermark": watermark,
		"content":        content,
		"model":          requestModel,
		"ratio":          ratio,
	}
	if req.Params.Duration != nil {
		body["duration"] = *req.Params.Duration
	}
	if value, ok := videoStringDefined(req.Params.Resolution); ok {
		body["resolution"] = value
	}

	endpoint, err := joinVideoURL(
		ResolveMiniMaxV2BaseURL(call.baseURL),
		"video_generation",
	)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build MiniMax H3 video request URL", nil)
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
		return nil, miniMaxHTTPError(call, status, payload, info)
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "MiniMax H3")
	if typedErr != nil {
		return nil, typedErr
	}
	if typedErr := miniMaxBaseRespError(fields, info, "MiniMax H3 video API error: "); typedErr != nil {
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
	return &CreateVideoResult{
		InferenceID: buildMiniMaxInferenceID(miniMaxH3Model, taskID),
	}, nil
}

func createMiniMaxLegacyVideoOverride(
	ctx context.Context,
	v *VideoRuntime,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	requestModel string,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	watermark := false
	if value, ok := videoBoolDefined(req.Params.Watermark); ok {
		watermark = value
	}
	var promptOptimizer any = false
	if req.Params.PromptExtend != nil {
		promptOptimizer = req.Params.PromptExtend
	}
	body := map[string]any{
		"aigc_watermark":   watermark,
		"model":            requestModel,
		"prompt":           req.Params.Prompt,
		"prompt_optimizer": promptOptimizer,
	}
	if req.Params.Duration != nil {
		body["duration"] = *req.Params.Duration
	}
	if value, ok := videoStringDefined(req.Params.Resolution); ok {
		body["resolution"] = value
	}
	if imageURL, ok := videoStringPtrValue(req.Params.ImageURL); ok {
		if model == "S2V-01" {
			body["subject_reference"] = []any{
				map[string]any{
					"image": []string{imageURL},
					"type":  "character",
				},
			}
		} else {
			body["first_frame_image"] = imageURL
		}
	}
	if endImageURL, ok := videoStringPtrValue(req.Params.EndImageURL); ok {
		body["last_frame_image"] = endImageURL
	}

	endpoint, err := joinVideoURL(call.baseURL, "video_generation")
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build MiniMax video request URL", nil)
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
		return nil, miniMaxHTTPError(call, status, payload, info)
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "MiniMax")
	if typedErr != nil {
		return nil, typedErr
	}
	if typedErr := miniMaxBaseRespError(fields, info, "MiniMax video API error: "); typedErr != nil {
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

func queryMiniMaxVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	model, taskID := parseMiniMaxInferenceID(req.InferenceID)
	fields, payload, typedErr := fetchMiniMaxVideoStatus(ctx, v, model, taskID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	response := &VideoStatusResponse{
		ID:  taskID,
		Raw: append(json.RawMessage(nil), payload...),
	}
	if isMiniMaxH3(model) {
		task := decodeVideoOverrideObjectField(fields, "task")
		if task == nil {
			return nil, info.err(
				ErrorKindVideoResponseInvalid,
				"Missing task in MiniMax H3 status response",
				nil,
			)
		}
		response.Status = decodeOptionalStringField(task, "status")
		response.Width = decodeOptionalInt(task, "width")
		response.Height = decodeOptionalInt(task, "height")
		response.Duration = decodeOptionalFloat(task, "duration")
		if content := decodeVideoOverrideObjectField(task, "content"); content != nil {
			response.URL = decodeOptionalStringField(content, "url")
			response.VideoURL = response.URL
		}
		if message, code := miniMaxH3TaskError(task); message != "" {
			response.Error = &VideoStatusError{Code: code, Message: message}
		}
		return response, nil
	}
	response.Status = decodeOptionalStringField(fields, "status")
	response.Width = decodeOptionalInt(fields, "video_width")
	response.Height = decodeOptionalInt(fields, "video_height")
	response.Duration = decodeOptionalFloat(fields, "duration")
	if baseResp := decodeVideoOverrideObjectField(fields, "base_resp"); baseResp != nil {
		if statusCode, ok := decodeVideoOverrideNumberField(baseResp, "status_code"); ok && statusCode != 0 {
			response.Error = &VideoStatusError{
				Code:    formatVideoNumber(statusCode),
				Message: decodeOptionalStringField(baseResp, "status_msg"),
			}
		}
	}
	return response, nil
}

func pollMiniMaxVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	model, taskID := parseMiniMaxInferenceID(req.InferenceID)
	fields, _, typedErr := fetchMiniMaxVideoStatus(ctx, v, model, taskID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	if isMiniMaxH3(model) {
		task := decodeVideoOverrideObjectField(fields, "task")
		if task == nil {
			return &PollVideoStatusResult{
				Status: VideoPollStatusFailed,
				Error:  "Missing task in MiniMax H3 status response",
			}, nil
		}
		status := decodeOptionalStringField(task, "status")
		switch status {
		case "succeeded":
			videoURL := ""
			if content := decodeVideoOverrideObjectField(task, "content"); content != nil {
				videoURL = decodeOptionalStringField(content, "url")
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
		case "failed", "expired":
			message, code := miniMaxH3TaskError(task)
			if message == "" {
				message = "Video generation " + status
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

	status := decodeOptionalStringField(fields, "status")
	if status == "Success" {
		fileID := strings.TrimSpace(decodeOptionalStringField(fields, "file_id"))
		if fileID == "" {
			return &PollVideoStatusResult{
				Status: VideoPollStatusFailed,
				Error:  "Task succeeded but no file_id found",
			}, nil
		}
		videoURL, fileErr := retrieveMiniMaxVideoFileOverride(ctx, v, fileID, call, info)
		if fileErr != nil {
			if fileErr.Kind == ErrorKindCanceled {
				return nil, fileErr
			}
			return &PollVideoStatusResult{
				Status: VideoPollStatusFailed,
				Error:  redactText("Failed to retrieve video file: "+fileErr.Message, info.secrets...),
			}, nil
		}
		return &PollVideoStatusResult{
			Status:   VideoPollStatusSuccess,
			VideoURL: videoURL,
		}, nil
	}
	if status == "Fail" {
		message := "Video generation failed"
		if baseResp := decodeVideoOverrideObjectField(fields, "base_resp"); baseResp != nil {
			if candidate := decodeOptionalStringField(baseResp, "status_msg"); candidate != "" {
				message = candidate
			}
		}
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  redactText(message, info.secrets...),
		}, nil
	}
	return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
}

func fetchMiniMaxVideoStatus(
	ctx context.Context,
	v *VideoRuntime,
	model string,
	taskID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (map[string]json.RawMessage, []byte, *Error) {
	var endpoint string
	var err error
	if isMiniMaxH3(model) {
		v2Base := ResolveMiniMaxV2BaseURL(call.baseURL)
		endpoint, err = joinVideoURL(
			v2Base,
			"query/video_generation/"+url.PathEscape(taskID),
		)
	} else {
		statusURL, buildErr := joinVideoURL(call.baseURL, "query/video_generation")
		if buildErr != nil {
			err = buildErr
		} else {
			endpoint, err = appendVideoQuery(statusURL, url.Values{"task_id": []string{taskID}})
		}
	}
	if err != nil {
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to build MiniMax video status URL", nil)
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
		return nil, nil, miniMaxHTTPError(call, status, payload, info)
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "MiniMax status")
	if typedErr != nil {
		return nil, nil, typedErr
	}
	return fields, payload, nil
}

func retrieveMiniMaxVideoFileOverride(
	ctx context.Context,
	v *VideoRuntime,
	fileID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (string, *Error) {
	retrieveURL, err := joinVideoURL(call.baseURL, "files/retrieve")
	if err != nil {
		return "", info.err(ErrorKindInvalidInput, "failed to build MiniMax file URL", nil)
	}
	retrieveURL, err = appendVideoQuery(retrieveURL, url.Values{"file_id": []string{fileID}})
	if err != nil {
		return "", info.err(ErrorKindInvalidInput, "failed to build MiniMax file URL", nil)
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodGet,
		retrieveURL,
		nil,
		nil,
		info,
	)
	if typedErr != nil {
		return "", typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return "", miniMaxHTTPError(call, status, payload, info)
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "MiniMax file retrieve")
	if typedErr != nil {
		return "", typedErr
	}
	if baseResp := decodeVideoOverrideObjectField(fields, "base_resp"); baseResp != nil {
		if statusCode, ok := decodeVideoOverrideNumberField(baseResp, "status_code"); ok && statusCode != 0 {
			return "", videoOverrideBizError(
				info,
				"MiniMax file retrieve error: "+decodeOptionalStringField(baseResp, "status_msg"),
				formatVideoNumber(statusCode),
			)
		}
	}
	file := decodeVideoOverrideObjectField(fields, "file")
	if file == nil {
		return "", info.err(
			ErrorKindVideoResponseInvalid,
			"Missing download_url in MiniMax file retrieve response",
			nil,
		)
	}
	downloadURL := decodeOptionalStringField(file, "download_url")
	if downloadURL == "" {
		return "", info.err(
			ErrorKindVideoResponseInvalid,
			"Missing download_url in MiniMax file retrieve response",
			nil,
		)
	}
	return downloadURL, nil
}

func miniMaxHTTPError(
	call *videoOverrideCall,
	status int,
	payload []byte,
	info runtimeErrorInfo,
) *Error {
	preferred := ""
	if fields, err := decodeObjectFields(payload); err == nil {
		if baseResp := decodeVideoOverrideObjectField(fields, "base_resp"); baseResp != nil {
			preferred = decodeOptionalStringField(baseResp, "status_msg")
		}
	}
	return videoOverrideHTTPError(call, status, payload, info, preferred)
}

func miniMaxBaseRespError(
	fields map[string]json.RawMessage,
	info runtimeErrorInfo,
	prefix string,
) *Error {
	baseResp := decodeVideoOverrideObjectField(fields, "base_resp")
	if baseResp == nil {
		return nil
	}
	statusCode, ok := decodeVideoOverrideNumberField(baseResp, "status_code")
	if !ok || statusCode == 0 {
		return nil
	}
	message := decodeOptionalStringField(baseResp, "status_msg")
	if message == "" {
		message = "status_code " + formatVideoNumber(statusCode)
	}
	return videoOverrideBizError(info, prefix+message, formatVideoNumber(statusCode))
}

func miniMaxH3TaskError(task map[string]json.RawMessage) (string, string) {
	rawError, exists := task["error"]
	if exists && hasJSONValue(rawError) {
		if message := decodeOptionalString(rawError); message != "" {
			return message, ""
		}
		if errorFields, err := decodeObjectFields(rawError); err == nil {
			message := decodeOptionalStringField(errorFields, "message")
			code := decodeOptionalStringOrNumberField(errorFields, "code")
			if message != "" {
				return message, code
			}
		}
	}
	return decodeOptionalStringField(task, "message"), ""
}
