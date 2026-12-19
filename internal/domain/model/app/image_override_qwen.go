package app

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

var (
	qwenText2ImageModels = []*regexp.Regexp{
		regexp.MustCompile(`^wan2\.(2|5)-t2i-`),
		regexp.MustCompile(`^wanx2\.(0|1)-t2i-`),
		regexp.MustCompile(`^wanx-v1`),
		regexp.MustCompile(`^qwen-image(-plus)?$`),
		regexp.MustCompile(`^stable-diffusion-`),
		regexp.MustCompile(`^flux-`),
	}
	qwenImage2ImageModels = []*regexp.Regexp{
		regexp.MustCompile(`^wan2\.(2|5)-i2i-`),
	}
	qwenSyncOnlyModels = []*regexp.Regexp{
		regexp.MustCompile(`^qwen-image-(edit|max)`),
		regexp.MustCompile(`^qwen-image-2\.0`),
		regexp.MustCompile(`^z-image-turbo`),
	}
	qwenImageRequiredModels = []*regexp.Regexp{
		regexp.MustCompile(`^qwen-image-edit`),
		regexp.MustCompile(`^wan2\.(2|5)-i2i-`),
		regexp.MustCompile(`^wan2\.6-image`),
	}
)

func qwenMatchesModel(model string, patterns []*regexp.Regexp) bool {
	for _, pattern := range patterns {
		if pattern.MatchString(model) {
			return true
		}
	}
	return false
}

type qwenImageTaskResponse struct {
	Output *struct {
		Choices []struct {
			Message *struct {
				Content []struct {
					Image string `json:"image"`
					Type  string `json:"type"`
				} `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		ErrorMessage string `json:"error_message"`
		Finished     *bool  `json:"finished"`
		Results      []struct {
			URL string `json:"url"`
		} `json:"results"`
		TaskID     string `json:"task_id"`
		TaskStatus string `json:"task_status"`
	} `json:"output"`
	RequestID string `json:"request_id"`
}

func normalizeQwenBaseURL(baseURL string) string {
	value := normalizeTrailingSlashes(baseURL)
	if index := strings.Index(value, "/compatible-mode/v1"); index >= 0 {
		value = value[:index]
	}
	if value == "" {
		value = "https://dashscope.aliyuncs.com"
	}
	return value
}

func qwenHasImage(params ImageParams) bool {
	return (params.ImageURL != nil && *params.ImageURL != "") || len(params.ImageURLs) > 0
}

func qwenRequireImage(
	params ImageParams,
	requestModel string,
	info runtimeErrorInfo,
	missingMessage string,
) *Error {
	if !qwenHasImage(params) {
		out := info.err(ErrorKindInvalidInput, missingMessage, nil)
		out.ErrorType = providers.ErrorProviderBiz
		return out
	}
	return nil
}

func qwenParameters(params ImageParams, includeSize bool) map[string]any {
	parameters := map[string]any{"n": 1}
	if includeSize {
		if params.AspectRatio != nil && *params.AspectRatio != "" {
			parameters["aspect_ratio"] = *params.AspectRatio
		}
		if params.Resolution != nil && *params.Resolution != "" {
			parameters["resolution"] = *params.Resolution
		}
	}
	if params.Seed != nil {
		parameters["seed"] = *params.Seed
	}
	if includeSize {
		switch {
		case params.Width != nil && params.Height != nil && *params.Width != 0 && *params.Height != 0:
			parameters["size"] = fmt.Sprintf("%d*%d", *params.Width, *params.Height)
		case params.Size != nil && *params.Size != "":
			parameters["size"] = strings.ReplaceAll(*params.Size, "x", "*")
		default:
			parameters["size"] = "1024*1024"
		}
	}
	if imageAnyTruthy(params.PromptExtend) {
		parameters["prompt_extend"] = params.PromptExtend
	}
	if params.Watermark != nil && *params.Watermark {
		parameters["watermark"] = true
	}
	return parameters
}

func qwenTaskID(payload []byte) (string, bool) {
	var parsed qwenImageTaskResponse
	if err := json.Unmarshal(payload, &parsed); err != nil || parsed.Output == nil {
		return "", false
	}
	return parsed.Output.TaskID, parsed.Output.TaskID != ""
}

func (g *ImageGenerator) createQwenImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	cfg, err := g.setupImageOverride(ctx, span, req, manifest, &info, secrets, normalizeQwenBaseURL)
	if err != nil {
		return nil, err
	}
	params := req.Params
	requestModel := imageOverrideRequestModel(g, req)

	isText2Image := qwenMatchesModel(requestModel, qwenText2ImageModels)
	isImage2Image := qwenMatchesModel(requestModel, qwenImage2ImageModels)
	isSyncGeneration := qwenMatchesModel(requestModel, qwenSyncOnlyModels)

	if isText2Image || isImage2Image {
		endpoint := "text2image"
		if isImage2Image {
			endpoint = "image2image"
		}
		input := map[string]any{"prompt": params.Prompt}
		if isImage2Image {
			var images []string
			if len(params.ImageURLs) > 0 {
				images = append([]string(nil), params.ImageURLs...)
			} else if params.ImageURL != nil && *params.ImageURL != "" {
				images = []string{*params.ImageURL}
			}
			if len(images) == 0 {
				out := info.err(
					ErrorKindInvalidInput,
					"imageUrls or imageUrl is required for image-to-image models",
					nil,
				)
				out.ErrorType = providers.ErrorProviderBiz
				return nil, out
			}
			input["images"] = images
		}
		body := map[string]any{
			"input":      input,
			"model":      requestModel,
			"parameters": qwenParameters(params, true),
		}
		encoded, encodeErr := json.Marshal(body)
		if encodeErr != nil {
			return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
		}
		headers := cfg.requestHeaders(ctx, "application/json")
		headers.Set("X-DashScope-Async", "enable")
		url := imageOverrideURL(
			cfg.baseURL,
			"api/v1/services/aigc/"+endpoint+"/image-synthesis",
		)
		response, reqErr := g.executeImageOverrideRequest(ctx, "POST", url, encoded, headers, info)
		if reqErr != nil {
			return nil, reqErr
		}
		status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
		if readErr != nil {
			return nil, readErr
		}
		if status < 200 || status >= 300 {
			message := extractGenericErrorMessage(payload)
			if message == "" {
				message = httpStatusMessage(status)
			}
			code, upstreamType := extractGenericErrorCodeType(payload)
			return nil, newImageOverrideError(
				info,
				ErrorKindUpstreamHTTP,
				imageOverrideErrorType(
					manifest,
					status,
					code,
					upstreamType,
					message,
					providers.ErrorProviderBiz,
				),
				fmt.Sprintf(
					"Failed to create %s task for model %s (%d): %s",
					endpoint,
					requestModel,
					status,
					message,
				),
				status,
				code,
				upstreamType,
				imageOverrideRequestID(header),
				payload,
			)
		}
		taskID, ok := qwenTaskID(payload)
		if !ok {
			return nil, newImageOverrideError(
				info,
				ErrorKindImageResponseInvalid,
				providers.ErrorProviderBiz,
				"Qwen task response missing task_id",
				0,
				"",
				"",
				imageOverrideRequestID(header),
				payload,
			)
		}
		return g.pollQwenTask(ctx, info, manifest, cfg, taskID, requestModel)
	}

	if isSyncGeneration {
		if imageRequired := qwenMatchesModel(requestModel, qwenImageRequiredModels); imageRequired {
			if err := qwenRequireImage(
				params,
				requestModel,
				info,
				fmt.Sprintf("imageUrl or imageUrls is required for model %s", requestModel),
			); err != nil {
				return nil, err
			}
		}
		content := []any{map[string]any{"text": params.Prompt}}
		if params.ImageURL != nil && *params.ImageURL != "" {
			content = append([]any{map[string]any{"image": *params.ImageURL}}, content...)
		} else if len(params.ImageURLs) > 0 {
			for _, raw := range params.ImageURLs {
				content = append([]any{map[string]any{"image": raw}}, content...)
			}
		}
		body := map[string]any{
			"input": map[string]any{
				"messages": []map[string]any{{"content": content, "role": "user"}},
			},
			"model":      requestModel,
			"parameters": qwenParameters(params, false),
		}
		encoded, encodeErr := json.Marshal(body)
		if encodeErr != nil {
			return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
		}
		url := imageOverrideURL(cfg.baseURL, "api/v1/services/aigc/multimodal-generation/generation")
		response, reqErr := g.executeImageOverrideRequest(
			ctx,
			"POST",
			url,
			encoded,
			cfg.requestHeaders(ctx, "application/json"),
			info,
		)
		if reqErr != nil {
			return nil, reqErr
		}
		status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
		if readErr != nil {
			return nil, readErr
		}
		if status < 200 || status >= 300 {
			message := extractGenericErrorMessage(payload)
			if message == "" {
				message = httpStatusMessage(status)
			}
			code, upstreamType := extractGenericErrorCodeType(payload)
			return nil, newImageOverrideError(
				info,
				ErrorKindUpstreamHTTP,
				imageOverrideErrorType(
					manifest,
					status,
					code,
					upstreamType,
					message,
					providers.ErrorProviderBiz,
				),
				fmt.Sprintf(
					"Failed to create image for model %s (%d): %s",
					requestModel,
					status,
					message,
				),
				status,
				code,
				upstreamType,
				imageOverrideRequestID(header),
				payload,
			)
		}
		imageURL := qwenChoiceImage(payload)
		if imageURL == "" {
			return nil, newImageOverrideError(
				info,
				ErrorKindImageResponseInvalid,
				providers.ErrorProviderBiz,
				fmt.Sprintf("No image found in response content for model %s", requestModel),
				0,
				"",
				"",
				imageOverrideRequestID(header),
				payload,
			)
		}
		return &CreateImageResponse{ImageURL: imageURL}, nil
	}

	if imageRequired := qwenMatchesModel(requestModel, qwenImageRequiredModels); imageRequired {
		if err := qwenRequireImage(
			params,
			requestModel,
			info,
			fmt.Sprintf("imageUrl or imageUrls is required for model %s", requestModel),
		); err != nil {
			return nil, err
		}
	}
	content := []any{map[string]any{"text": params.Prompt}}
	if params.ImageURL != nil && *params.ImageURL != "" {
		content = append(content, map[string]any{"image": *params.ImageURL})
	}
	for _, raw := range params.ImageURLs {
		content = append(content, map[string]any{"image": raw})
	}
	body := map[string]any{
		"input": map[string]any{
			"messages": []map[string]any{{"content": content, "role": "user"}},
		},
		"model":      requestModel,
		"parameters": qwenParameters(params, true),
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	headers := cfg.requestHeaders(ctx, "application/json")
	headers.Set("X-DashScope-Async", "enable")
	url := imageOverrideURL(cfg.baseURL, "api/v1/services/aigc/image-generation/generation")
	response, reqErr := g.executeImageOverrideRequest(ctx, "POST", url, encoded, headers, info)
	if reqErr != nil {
		return nil, reqErr
	}
	status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		message := extractGenericErrorMessage(payload)
		if message == "" {
			message = httpStatusMessage(status)
		}
		code, upstreamType := extractGenericErrorCodeType(payload)
		return nil, newImageOverrideError(
			info,
			ErrorKindUpstreamHTTP,
			imageOverrideErrorType(
				manifest,
				status,
				code,
				upstreamType,
				message,
				providers.ErrorProviderBiz,
			),
			fmt.Sprintf(
				"Failed to create async generation task for model %s (%d): %s",
				requestModel,
				status,
				message,
			),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			payload,
		)
	}
	taskID, ok := qwenTaskID(payload)
	if !ok {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Qwen task response missing task_id",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	return g.pollQwenTask(ctx, info, manifest, cfg, taskID, requestModel)
}

func qwenChoiceImage(payload []byte) string {
	var parsed qwenImageTaskResponse
	if err := json.Unmarshal(payload, &parsed); err != nil || parsed.Output == nil {
		return ""
	}
	return qwenExtractTaskImage(&parsed)
}

func qwenExtractTaskImage(parsed *qwenImageTaskResponse) string {
	if parsed == nil || parsed.Output == nil {
		return ""
	}
	if len(parsed.Output.Results) > 0 && parsed.Output.Results[0].URL != "" {
		return parsed.Output.Results[0].URL
	}
	for _, choice := range parsed.Output.Choices {
		if choice.Message == nil {
			continue
		}
		for _, item := range choice.Message.Content {
			if item.Image != "" {
				return item.Image
			}
		}
	}
	return ""
}

func (g *ImageGenerator) pollQwenTask(
	ctx context.Context,
	info runtimeErrorInfo,
	manifest providers.Provider,
	cfg *imageOverrideConfig,
	taskID string,
	model string,
) (*CreateImageResponse, *Error) {
	config := g.imagePollingConfig()
	return g.runImagePolling(ctx, info, config, func(ctx context.Context) (imagePollOutcome, *Error) {
		url := imageOverrideURL(cfg.baseURL, "api/v1/tasks/"+taskID)
		response, reqErr := g.executeImageOverrideRequest(
			ctx,
			"GET",
			url,
			nil,
			cfg.requestHeaders(ctx, ""),
			info,
		)
		if reqErr != nil {
			return imagePollOutcome{}, reqErr
		}
		status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
		if readErr != nil {
			return imagePollOutcome{}, readErr
		}
		if status < 200 || status >= 300 {
			message := extractGenericErrorMessage(payload)
			if message == "" {
				message = httpStatusMessage(status)
			}
			return imagePollOutcome{}, newImageOverrideError(
				info,
				ErrorKindUpstreamHTTP,
				imageOverrideErrorType(manifest, status, "", "", message, providers.ErrorProviderBiz),
				fmt.Sprintf(
					"Failed to query task status for %s (%d): %s",
					taskID,
					status,
					message,
				),
				status,
				"",
				"",
				imageOverrideRequestID(header),
				payload,
			)
		}
		var parsed qwenImageTaskResponse
		if err := json.Unmarshal(payload, &parsed); err != nil || parsed.Output == nil {
			return imagePollOutcome{}, newImageOverrideError(
				info,
				ErrorKindImageResponseInvalid,
				providers.ErrorProviderBiz,
				"Qwen task status response is invalid",
				0,
				"",
				"",
				imageOverrideRequestID(header),
				payload,
			)
		}
		switch parsed.Output.TaskStatus {
		case "SUCCEEDED":
			imageURL := qwenExtractTaskImage(&parsed)
			if imageURL == "" {
				return imagePollOutcome{
					Status: "failed",
					Err: newImageOverrideError(
						info,
						ErrorKindImageResponseInvalid,
						providers.ErrorProviderBiz,
						"Task succeeded but no images generated",
						0,
						"",
						"",
						imageOverrideRequestID(header),
						payload,
					),
				}, nil
			}
			return imagePollOutcome{
				Status: "success",
				Result: &CreateImageResponse{ImageURL: imageURL},
			}, nil
		case "FAILED":
			errorMessage := parsed.Output.ErrorMessage
			if errorMessage == "" {
				errorMessage = "Task failed without error message"
			}
			return imagePollOutcome{
				Status: "failed",
				Err: newImageOverrideError(
					info,
					ErrorKindUpstreamBiz,
					providers.ErrorProviderBiz,
					fmt.Sprintf("Image generation failed for model %s: %s", model, errorMessage),
					0,
					"",
					"",
					imageOverrideRequestID(header),
					payload,
				),
			}, nil
		default:
			return imagePollOutcome{Status: "pending"}, nil
		}
	})
}
