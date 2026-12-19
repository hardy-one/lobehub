package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const (
	// GoogleGeminiOmniVideoModelID mirrors GEMINI_OMNI_VIDEO_MODEL_ID
	// (packages/model-bank/src/standard-parameters/video.ts:31).
	GoogleGeminiOmniVideoModelID = "gemini-omni-1.1-flash"

	googleFileDownloadBaseURL = "https://generativelanguage.googleapis.com/v1beta"
)

var googleVideoFileURI = regexp.MustCompile(`(?:^|/)(files/[^/:?#]+)`)

// IsGeminiOmniVideoModel reports whether model is the stateful Gemini Omni
// video card.
func IsGeminiOmniVideoModel(model string) bool {
	return strings.TrimSpace(model) == GoogleGeminiOmniVideoModelID
}

func googleAPIRoot(baseURL string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid google base URL")
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(path, "/v1beta") || strings.HasSuffix(path, "/v1beta1") {
		return trimmed, nil
	}
	return trimmed + "/v1beta", nil
}

func createGoogleVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	_ VideoGenerationCompletionMode,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	requestModel := v.resolveMappedModelID(model)
	if IsGeminiOmniVideoModel(requestModel) {
		return createGoogleOmniVideoOverride(ctx, v, req, call, requestModel, info)
	}
	return createGoogleVeoVideoOverride(ctx, v, req, call, requestModel, info)
}

func createGoogleOmniVideoOverride(
	ctx context.Context,
	v *VideoRuntime,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	images := googleOmniImages(req.Params)
	isFrameInterpolation := req.Params.EndImageURL != nil &&
		*req.Params.EndImageURL != "" &&
		len(images) <= 2
	resolvedTask := ""
	switch {
	case req.PreviousInteractionID != "":
		resolvedTask = "edit"
	case isFrameInterpolation:
		resolvedTask = ""
	case len(images) > 1:
		resolvedTask = "reference_to_video"
	case len(images) == 1:
		resolvedTask = "image_to_video"
	default:
		resolvedTask = "text_to_video"
	}

	var input any = req.Params.Prompt
	if req.PreviousInteractionID == "" && len(images) > 0 {
		budget := &referenceBudget{limits: v.overrides.referenceLimits}
		content := make([]any, 0, len(images)+1)
		for _, imageURL := range images {
			image, typedErr := googleOmniImageContent(ctx, v, imageURL, budget, info)
			if typedErr != nil {
				return nil, typedErr
			}
			content = append(content, image)
		}
		content = append(content, map[string]any{"text": req.Params.Prompt, "type": "text"})
		input = content
	}

	responseFormat := map[string]any{
		"delivery": "uri",
		"type":     "video",
	}
	if aspectRatio, ok := videoStringPtrValue(req.Params.AspectRatio); ok {
		responseFormat["aspect_ratio"] = aspectRatio
	}
	if resolution, ok := videoStringPtrValue(req.Params.Resolution); ok {
		responseFormat["resolution"] = resolution
	}

	body := map[string]any{
		"background":      true,
		"input":           input,
		"model":           model,
		"response_format": responseFormat,
		"store":           true,
	}
	if req.PreviousInteractionID == "" && resolvedTask != "" {
		body["generation_config"] = map[string]any{
			"video_config": map[string]any{"task": resolvedTask},
		}
	}
	if req.PreviousInteractionID != "" {
		body["previous_interaction_id"] = req.PreviousInteractionID
	}
	if req.CallbackURL != "" {
		body["webhook_config"] = map[string]any{"uris": []string{req.CallbackURL}}
	}

	root, err := googleAPIRoot(call.baseURL)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google video request URL", nil)
	}
	endpoint, err := joinVideoURL(root, "interactions")
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google video request URL", nil)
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
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Gemini interaction")
	if typedErr != nil {
		return nil, typedErr
	}
	interactionID := strings.TrimSpace(decodeOptionalStringField(fields, "id"))
	if interactionID == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Gemini interaction response is missing an id",
			nil,
		)
	}
	return &CreateVideoResult{InferenceID: interactionID}, nil
}

func createGoogleVeoVideoOverride(
	ctx context.Context,
	v *VideoRuntime,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	budget := &referenceBudget{limits: v.overrides.referenceLimits}
	instance := map[string]any{"prompt": req.Params.Prompt}
	parameters := map[string]any{}

	if aspectRatio, ok := videoStringPtrValue(req.Params.AspectRatio); ok {
		parameters["aspectRatio"] = aspectRatio
	}
	if duration, ok := videoDurationTruthy(req.Params.Duration); ok {
		parameters["durationSeconds"] = duration
	}
	if videoBoolTruthy(req.Params.GenerateAudio) {
		parameters["generateAudio"] = true
	}
	if resolution, ok := videoStringPtrValue(req.Params.Resolution); ok {
		parameters["resolution"] = resolution
	}
	if req.Params.Seed != nil {
		parameters["seed"] = *req.Params.Seed
	}
	if imageURL, ok := videoStringPtrValue(req.Params.ImageURL); ok {
		image, typedErr := googleVeoImage(ctx, v, imageURL, budget, info)
		if typedErr != nil {
			return nil, typedErr
		}
		instance["image"] = image
	}
	if len(req.Params.ImageURLs) == 1 {
		image, typedErr := googleVeoImage(ctx, v, req.Params.ImageURLs[0], budget, info)
		if typedErr != nil {
			return nil, typedErr
		}
		instance["image"] = image
	} else if len(req.Params.ImageURLs) > 1 {
		references := make([]any, 0, len(req.Params.ImageURLs))
		for _, imageURL := range req.Params.ImageURLs {
			image, typedErr := googleVeoImage(ctx, v, imageURL, budget, info)
			if typedErr != nil {
				return nil, typedErr
			}
			references = append(references, map[string]any{"image": image})
		}
		instance["referenceImages"] = references
	}
	if endImageURL, ok := videoStringPtrValue(req.Params.EndImageURL); ok {
		image, typedErr := googleVeoImage(ctx, v, endImageURL, budget, info)
		if typedErr != nil {
			return nil, typedErr
		}
		instance["lastFrame"] = image
	}

	body := map[string]any{"instances": []any{instance}}
	if len(parameters) > 0 {
		body["parameters"] = parameters
	}

	modelPath := model
	if !strings.HasPrefix(modelPath, "models/") && !strings.HasPrefix(modelPath, "tunedModels/") {
		modelPath = "models/" + modelPath
	}
	escapedModel, err := escapeVideoPathSegments(modelPath)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "invalid google video model", nil)
	}
	root, err := googleAPIRoot(call.baseURL)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google video request URL", nil)
	}
	endpoint, err := joinVideoURL(root, escapedModel+":predictLongRunning")
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google video request URL", nil)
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
	fields, typedErr := decodeVideoOverrideObject(payload, info, "google video operation")
	if typedErr != nil {
		return nil, typedErr
	}
	return &CreateVideoResult{
		InferenceID: decodeOptionalStringField(fields, "name"),
	}, nil
}

func googleOmniImages(params RuntimeVideoGenParams) []string {
	images := make([]string, 0, len(params.ImageURLs)+2)
	if value, ok := videoStringPtrValue(params.ImageURL); ok {
		images = append(images, value)
	}
	for _, value := range params.ImageURLs {
		if value != "" {
			images = append(images, value)
		}
	}
	if value, ok := videoStringPtrValue(params.EndImageURL); ok {
		images = append(images, value)
	}
	return images
}

func googleOmniImageContent(
	ctx context.Context,
	v *VideoRuntime,
	rawURL string,
	budget *referenceBudget,
	info runtimeErrorInfo,
) (map[string]any, *Error) {
	data, mimeType, typedErr := googleImageBase64(ctx, v, rawURL, budget, info)
	if typedErr != nil {
		return nil, typedErr
	}
	return map[string]any{
		"data":      data,
		"mime_type": mimeType,
		"type":      "image",
	}, nil
}

func googleVeoImage(
	ctx context.Context,
	v *VideoRuntime,
	rawURL string,
	budget *referenceBudget,
	info runtimeErrorInfo,
) (map[string]any, *Error) {
	data, mimeType, typedErr := googleImageBase64(ctx, v, rawURL, budget, info)
	if typedErr != nil {
		return nil, typedErr
	}
	return map[string]any{
		"bytesBase64Encoded": data,
		"mimeType":           mimeType,
	}, nil
}

func googleImageBase64(
	ctx context.Context,
	v *VideoRuntime,
	rawURL string,
	budget *referenceBudget,
	info runtimeErrorInfo,
) (string, string, *Error) {
	if strings.HasPrefix(rawURL, "data:") {
		mimeType, payload := parseBase64DataURI(rawURL)
		if payload == "" {
			return "", "", info.err(
				ErrorKindInvalidInput,
				"Image URL doesn't contain base64 data",
				nil,
			)
		}
		if _, err := decodeBase64Reference(payload); err != nil {
			return "", "", info.err(ErrorKindInvalidInput, err.Error(), nil)
		}
		if mimeType == "" {
			mimeType = "image/png"
		}
		return payload, mimeType, nil
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", "", info.err(
			ErrorKindInvalidInput,
			"currently we don't support this image url",
			nil,
		)
	}
	image, err := resolveReferenceImage(
		ctx,
		rawURL,
		v.overrides.referenceLimits,
		budget,
		v.ssrfClient,
	)
	if err != nil {
		return "", "", v.mapVideoOverrideReferenceError(ctx, err, info)
	}
	return base64.StdEncoding.EncodeToString(image.data), image.mimeType, nil
}

func (v *VideoRuntime) mapVideoOverrideReferenceError(
	ctx context.Context,
	err error,
	info runtimeErrorInfo,
) *Error {
	if err == nil {
		return nil
	}
	if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
		return canceledRequestError(info, ctxErrOrSelf(ctx, err))
	}
	var refErr *referenceImageError
	if errors.As(err, &refErr) && refErr.kind == referenceErrorBlocked {
		return info.err(
			ErrorKindSSRFBlocked,
			"reference image URL blocked by SSRF policy",
			refErr,
		)
	}
	message := "reference image failed"
	if refErr != nil && refErr.message != "" {
		message = refErr.message
	}
	return info.err(ErrorKindInvalidInput, message, nil)
}

func queryGoogleVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	if isGoogleOperationInferenceID(req.InferenceID) {
		return queryGoogleOperationOverride(ctx, v, req, call, info)
	}
	return queryGoogleInteractionOverride(ctx, v, req, call, info)
}

func pollGoogleVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	if !isGoogleOperationInferenceID(req.InferenceID) {
		return pollGoogleInteractionOverride(ctx, v, req, call, info)
	}
	return pollGoogleOperationOverride(ctx, v, req, call, info)
}

func isGoogleOperationInferenceID(inferenceID string) bool {
	trimmed := strings.TrimSpace(inferenceID)
	return strings.HasPrefix(trimmed, "operations/") || strings.Contains(trimmed, "/operations/")
}

func googleInteractionRequest(
	ctx context.Context,
	v *VideoRuntime,
	inferenceID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) ([]byte, *Error) {
	root, err := googleAPIRoot(call.baseURL)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google video status URL", nil)
	}
	endpoint, err := joinVideoURL(
		root,
		"interactions/"+url.PathEscape(strings.TrimSpace(inferenceID)),
	)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google video status URL", nil)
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
		return nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	return payload, nil
}

func queryGoogleInteractionOverride(
	ctx context.Context,
	v *VideoRuntime,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	payload, typedErr := googleInteractionRequest(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Gemini interaction")
	if typedErr != nil {
		return nil, typedErr
	}
	response := &VideoStatusResponse{
		ID:     firstNonEmptyStringField(fields, "id"),
		Status: decodeOptionalStringField(fields, "status"),
		Raw:    append(json.RawMessage(nil), payload...),
	}
	if video := extractOmniVideoMap(fields); video != nil {
		if uri := decodeOptionalStringField(video, "uri"); uri != "" {
			response.URL = uri
			response.VideoURL = uri
		}
	}
	if message, code := extractOmniErrorFromFields(fields); message != "" {
		response.Error = &VideoStatusError{Code: code, Message: message}
	}
	if usage := decodeVideoOverrideObjectField(fields, "usage"); usage != nil {
		response.Usage = convertOmniVideoUsage(usage)
	}
	return response, nil
}

func pollGoogleInteractionOverride(
	ctx context.Context,
	v *VideoRuntime,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	payload, typedErr := googleInteractionRequest(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "Gemini interaction")
	if typedErr != nil {
		return nil, typedErr
	}
	status := strings.TrimSpace(decodeOptionalStringField(fields, "status"))
	usage := convertOmniVideoUsage(decodeVideoOverrideObjectField(fields, "usage"))
	switch status {
	case "queued", "in_progress":
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	case "completed":
	default:
		message, _ := extractOmniErrorFromFields(fields)
		if message == "" {
			message = "Gemini interaction " + status
		}
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  redactText(message, info.secrets...),
		}, nil
	}

	video := extractOmniVideoMap(fields)
	if video == nil {
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  "Gemini interaction completed without video output",
		}, nil
	}
	if data := decodeOptionalStringField(video, "data"); data != "" {
		mimeType := decodeOptionalStringField(video, "mime_type")
		if mimeType == "" {
			mimeType = "video/mp4"
		}
		return &PollVideoStatusResult{
			Status:   VideoPollStatusSuccess,
			VideoURL: "data:" + mimeType + ";base64," + data,
			Usage:    usage,
		}, nil
	}
	uri := strings.TrimSpace(decodeOptionalStringField(video, "uri"))
	if uri == "" {
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  "Gemini interaction video output is missing data and URI",
		}, nil
	}
	credentialsHeaders := googleVideoDownloadHeaders(call.apiKey)
	match := googleVideoFileURI.FindStringSubmatch(uri)
	if len(match) < 2 {
		return &PollVideoStatusResult{
			Status:   VideoPollStatusSuccess,
			VideoURL: uri,
			Headers:  credentialsHeaders,
			Usage:    usage,
		}, nil
	}

	fileName := match[1]
	fileID := strings.TrimPrefix(fileName, "files/")
	root, err := googleAPIRoot(call.baseURL)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google file URL", nil)
	}
	escapedFileID, err := escapeVideoPathSegments(fileID)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "invalid Gemini video file name", nil)
	}
	fileURL, err := joinVideoURL(root, "files/"+escapedFileID)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google file URL", nil)
	}
	statusCode, filePayload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodGet,
		fileURL,
		nil,
		nil,
		info,
	)
	if typedErr != nil {
		return nil, typedErr
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return nil, videoOverrideHTTPError(call, statusCode, filePayload, info, "")
	}
	fileFields, typedErr := decodeVideoOverrideObject(filePayload, info, "Gemini file")
	if typedErr != nil {
		return nil, typedErr
	}
	state := strings.ToUpper(strings.TrimSpace(decodeOptionalStringField(fileFields, "state")))
	if state == "FAILED" {
		message := "Gemini generated video file processing failed"
		if fileError := decodeVideoOverrideObjectField(fileFields, "error"); fileError != nil {
			if candidate := decodeOptionalStringField(fileError, "message"); candidate != "" {
				message = candidate
			}
		}
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  redactText(message, info.secrets...),
		}, nil
	}
	if state != "ACTIVE" {
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	}
	videoURL := decodeOptionalStringField(fileFields, "downloadUri")
	if videoURL == "" {
		videoURL = googleFileDownloadBaseURL + "/" + fileName + ":download?alt=media"
	}
	return &PollVideoStatusResult{
		Status:   VideoPollStatusSuccess,
		VideoURL: videoURL,
		Headers:  credentialsHeaders,
		Usage:    usage,
	}, nil
}

func googleOperationRequest(
	ctx context.Context,
	v *VideoRuntime,
	inferenceID string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) ([]byte, *Error) {
	escaped, err := escapeVideoPathSegments(strings.TrimSpace(inferenceID))
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "Invalid operation name", nil)
	}
	root, err := googleAPIRoot(call.baseURL)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google operation URL", nil)
	}
	endpoint, err := joinVideoURL(root, escaped)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build google operation URL", nil)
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
		return nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, videoOverrideHTTPError(call, status, payload, info, "")
	}
	return payload, nil
}

func queryGoogleOperationOverride(
	ctx context.Context,
	v *VideoRuntime,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	payload, typedErr := googleOperationRequest(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "google operation")
	if typedErr != nil {
		return nil, typedErr
	}
	response := &VideoStatusResponse{
		ID:     req.InferenceID,
		Raw:    append(json.RawMessage(nil), payload...),
		Status: "pending",
	}
	done, _ := decodeVideoOverrideBoolField(fields, "done")
	if !done {
		return response, nil
	}
	response.Status = "completed"
	if operationError := decodeVideoOverrideObjectField(fields, "error"); operationError != nil {
		response.Status = "failed"
		response.Error = &VideoStatusError{
			Code:    decodeOptionalStringOrNumberField(operationError, "code"),
			Message: decodeOptionalStringField(operationError, "message"),
		}
	}
	if videoURL, _ := extractGoogleOperationVideoURL(fields); videoURL != "" {
		response.URL = videoURL
		response.VideoURL = videoURL
	}
	if reasons := extractGoogleRAIReasons(fields); len(reasons) > 0 {
		response.Error = &VideoStatusError{Message: reasons[0]}
		response.Status = "failed"
	}
	return response, nil
}

func pollGoogleOperationOverride(
	ctx context.Context,
	v *VideoRuntime,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	payload, typedErr := googleOperationRequest(ctx, v, req.InferenceID, call, info)
	if typedErr != nil {
		return nil, typedErr
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "google operation")
	if typedErr != nil {
		return nil, typedErr
	}
	done, _ := decodeVideoOverrideBoolField(fields, "done")
	if !done {
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	}
	if operationError := decodeVideoOverrideObjectField(fields, "error"); operationError != nil {
		message := decodeOptionalStringField(operationError, "message")
		if message == "" {
			message = "Video generation failed"
		}
		return &PollVideoStatusResult{
			Status:    VideoPollStatusFailed,
			Error:     redactText(message, info.secrets...),
			ErrorCode: redactText(decodeOptionalStringOrNumberField(operationError, "code"), info.secrets...),
		}, nil
	}
	videoURL, hasVideo := extractGoogleOperationVideoURL(fields)
	if hasVideo && videoURL == "" {
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  "Video URL is empty",
		}, nil
	}
	if !hasVideo {
		if reasons := extractGoogleRAIReasons(fields); len(reasons) > 0 {
			return &PollVideoStatusResult{
				Status: VideoPollStatusFailed,
				Error:  redactText(reasons[0], info.secrets...),
			}, nil
		}
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  "No video generated",
		}, nil
	}
	return &PollVideoStatusResult{
		Status:   VideoPollStatusSuccess,
		VideoURL: videoURL,
		Headers:  googleVideoDownloadHeaders(call.apiKey),
	}, nil
}

func extractGoogleOperationVideoURL(fields map[string]json.RawMessage) (string, bool) {
	response := decodeVideoOverrideObjectField(fields, "response")
	if response == nil {
		return "", false
	}
	if generated := decodeVideoOverrideArray(response, "generatedVideos"); len(generated) > 0 {
		uri, hasVideo := googleGeneratedVideoURI(generated[0])
		return uri, hasVideo
	}
	if generateResponse := decodeVideoOverrideObjectField(response, "generateVideoResponse"); generateResponse != nil {
		if samples := decodeVideoOverrideArray(generateResponse, "generatedSamples"); len(samples) > 0 {
			uri, hasVideo := googleGeneratedVideoURI(samples[0])
			return uri, hasVideo
		}
	}
	return "", false
}

func googleGeneratedVideoURI(raw json.RawMessage) (string, bool) {
	entry, err := decodeObjectFields(raw)
	if err != nil {
		return "", false
	}
	video := decodeVideoOverrideObjectField(entry, "video")
	if video == nil {
		return "", false
	}
	return decodeOptionalStringField(video, "uri"), true
}

func extractGoogleRAIReasons(fields map[string]json.RawMessage) []string {
	response := decodeVideoOverrideObjectField(fields, "response")
	if response == nil {
		return nil
	}
	reasons := googleReasonsFromMap(response)
	if len(reasons) > 0 {
		return reasons
	}
	if generateResponse := decodeVideoOverrideObjectField(response, "generateVideoResponse"); generateResponse != nil {
		return googleReasonsFromMap(generateResponse)
	}
	return nil
}

func googleReasonsFromMap(fields map[string]json.RawMessage) []string {
	items := decodeVideoOverrideArray(fields, "raiMediaFilteredReasons")
	reasons := make([]string, 0, len(items))
	for _, item := range items {
		if value := decodeOptionalString(item); value != "" {
			reasons = append(reasons, value)
		}
	}
	return reasons
}

func extractOmniVideoMap(fields map[string]json.RawMessage) map[string]json.RawMessage {
	if video := decodeVideoOverrideObjectField(fields, "output_video"); video != nil {
		return video
	}
	for _, rawStep := range decodeVideoOverrideArray(fields, "steps") {
		step, err := decodeObjectFields(rawStep)
		if err != nil {
			continue
		}
		if decodeOptionalStringField(step, "type") != "model_output" {
			continue
		}
		for _, rawContent := range decodeVideoOverrideArray(step, "content") {
			content, err := decodeObjectFields(rawContent)
			if err != nil {
				continue
			}
			if decodeOptionalStringField(content, "type") == "video" {
				return content
			}
		}
	}
	return nil
}

func extractOmniErrorFromFields(fields map[string]json.RawMessage) (string, string) {
	for _, rawStep := range decodeVideoOverrideArray(fields, "steps") {
		step, err := decodeObjectFields(rawStep)
		if err != nil {
			continue
		}
		stepError := decodeVideoOverrideObjectField(step, "error")
		if stepError == nil {
			continue
		}
		if message := decodeOptionalStringField(stepError, "message"); message != "" {
			return message, decodeOptionalStringOrNumberField(stepError, "code")
		}
	}
	return "", ""
}

func googleVideoDownloadHeaders(apiKey string) map[string]string {
	if apiKey == "" {
		return nil
	}
	return map[string]string{"x-goog-api-key": apiKey}
}

func convertOmniVideoUsage(usage map[string]json.RawMessage) *VideoGenerationUsage {
	if usage == nil {
		return nil
	}
	totalOutputFloat, ok := decodeVideoOverrideNumberField(usage, "total_output_tokens")
	if !ok || totalOutputFloat <= 0 {
		return nil
	}
	totalOutputTokens := int64(totalOutputFloat)
	outputVideoTokens, _ := sumOmniModalityTokens(usage, "output_tokens_by_modality", "video")
	outputReasoningTokensFloat, _ := decodeVideoOverrideNumberField(usage, "total_thought_tokens")
	outputReasoningTokens := int64(outputReasoningTokensFloat)

	modelUsage := &ModelUsage{}
	if value, found := sumOmniModalityTokens(usage, "input_tokens_by_modality", "image"); found {
		modelUsage.InputImageTokens = videoInt64Ptr(value)
	}
	inputTextTokens, _ := sumOmniModalityTokens(usage, "input_tokens_by_modality", "text")
	modelUsage.InputTextTokens = videoInt64Ptr(inputTextTokens)
	if value, found := sumOmniModalityTokens(usage, "input_tokens_by_modality", "video"); found {
		modelUsage.InputVideoTokens = videoInt64Ptr(value)
	}
	modelUsage.OutputReasoningTokens = videoInt64Ptr(outputReasoningTokens)
	outputTextTokens := totalOutputTokens - outputVideoTokens
	if outputTextTokens < 0 {
		outputTextTokens = 0
	}
	modelUsage.OutputTextTokens = videoInt64Ptr(outputTextTokens)
	modelUsage.OutputVideoTokens = videoInt64Ptr(outputVideoTokens)
	totalInputTokens, _ := decodeVideoOverrideNumberField(usage, "total_input_tokens")
	modelUsage.TotalInputTokens = videoInt64Ptr(int64(totalInputTokens))
	modelUsage.TotalOutputTokens = videoInt64Ptr(totalOutputTokens + outputReasoningTokens)
	if value, ok := decodeVideoOverrideNumberField(usage, "total_tokens"); ok {
		modelUsage.TotalTokens = videoInt64Ptr(int64(value))
	}

	totalTokens := totalOutputTokens
	if value, ok := decodeVideoOverrideNumberField(usage, "total_tokens"); ok {
		totalTokens = int64(value)
	}
	return &VideoGenerationUsage{
		CompletionTokens: totalOutputTokens,
		ModelUsage:       modelUsage,
		TotalTokens:      totalTokens,
	}
}

func sumOmniModalityTokens(
	usage map[string]json.RawMessage,
	key string,
	modality string,
) (int64, bool) {
	items := decodeVideoOverrideArray(usage, key)
	if len(items) == 0 {
		return 0, false
	}
	var total int64
	found := false
	for _, item := range items {
		entry, err := decodeObjectFields(item)
		if err != nil {
			continue
		}
		if decodeOptionalStringField(entry, "modality") != modality {
			continue
		}
		found = true
		if tokens, ok := decodeVideoOverrideNumberField(entry, "tokens"); ok {
			total += int64(tokens)
		}
	}
	if !found {
		return 0, false
	}
	return total, true
}

func videoInt64Ptr(value int64) *int64 {
	return &value
}
