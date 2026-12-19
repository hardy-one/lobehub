package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	// IsFalTaskRoutedVideoModel / built-in fal video model cards:
	// providers/fal/createVideo.ts:25-42.
	falSeedance25VideoModel = "bytedance/seedance-2.5"
	falMiniMaxH3VideoModel  = "minimax/h3-max"

	falVideoTaskTextToVideo      = "text-to-video"
	falVideoTaskImageToVideo     = "image-to-video"
	falVideoTaskReferenceToVideo = "reference-to-video"
)

type falVideoModelSpec struct {
	buildBaseInput       func(params RuntimeVideoGenParams) map[string]any
	durationAsString     bool
	referenceImagesField string
}

var falVideoModels = map[string]falVideoModelSpec{
	falSeedance25VideoModel: {
		buildBaseInput: func(params RuntimeVideoGenParams) map[string]any {
			if audio, ok := videoBoolDefined(params.GenerateAudio); ok {
				return map[string]any{"generate_audio": audio}
			}
			return map[string]any{}
		},
		durationAsString:     true,
		referenceImagesField: "image_urls",
	},
	falMiniMaxH3VideoModel: {
		buildBaseInput: func(params RuntimeVideoGenParams) map[string]any {
			mode := "balanced"
			if value, ok := params.PromptExtend.(string); ok {
				mode = value
			}
			return map[string]any{
				"enable_safety_checker": false,
				"prompt_expansion_mode": mode,
			}
		},
		referenceImagesField: "reference_image_urls",
	},
}

// IsFalTaskRoutedVideoModel reports whether a fal model card routes its task
// endpoint from request params.
func IsFalTaskRoutedVideoModel(model string) bool {
	_, ok := falVideoModels[model]
	return ok
}

// GetFalTaskRoutedVideoEndpoints returns the task endpoints of a task-routed
// fal video model card.
func GetFalTaskRoutedVideoEndpoints(model string) []string {
	if !IsFalTaskRoutedVideoModel(model) {
		return nil
	}
	return []string{
		model + "/" + falVideoTaskTextToVideo,
		model + "/" + falVideoTaskImageToVideo,
		model + "/" + falVideoTaskReferenceToVideo,
	}
}

// ToFalVideoInferenceID builds the self-contained fal queue inference id
// `<appId>/requests/<requestId>`.
func ToFalVideoInferenceID(appID, requestID string) string {
	return appID + falRequestPathSeparator + requestID
}

// ParseFalVideoInferenceID splits a fal video inference id on the last
// `/requests/` separator.
func ParseFalVideoInferenceID(inferenceID string) (appID, requestID string, err error) {
	index := strings.LastIndex(inferenceID, falRequestPathSeparator)
	if index <= 0 {
		return "", "", fmt.Errorf("Invalid fal video inference id: %s", inferenceID)
	}
	appID = inferenceID[:index]
	requestID = inferenceID[index+len(falRequestPathSeparator):]
	if requestID == "" {
		return "", "", fmt.Errorf("Invalid fal video inference id: %s", inferenceID)
	}
	return appID, requestID, nil
}

// BuildFalVideoRequest builds the task-routed endpoint and input for a
// task-routed fal video model.
// Baseline: buildFalVideoRequest (providers/fal/createVideo.ts:73-112).
func BuildFalVideoRequest(
	model string,
	params RuntimeVideoGenParams,
) (endpoint string, input map[string]any, err error) {
	spec, ok := falVideoModels[model]
	if !ok {
		return "", nil, fmt.Errorf("Unsupported fal video model: %s", model)
	}

	input = spec.buildBaseInput(params)
	input["prompt"] = params.Prompt
	if duration, ok := videoDurationTruthy(params.Duration); ok {
		if spec.durationAsString {
			input["duration"] = formatVideoNumber(duration)
		} else {
			input["duration"] = duration
		}
	}
	if resolution, ok := videoStringPtrValue(params.Resolution); ok {
		input["resolution"] = resolution
	}
	if seed, ok := videoSeedValue(params.Seed); ok {
		input["seed"] = seed
	}

	aspectRatio, hasAspectRatio := videoStringPtrValue(params.AspectRatio)
	imageURL, hasImageURL := videoStringPtrValue(params.ImageURL)
	imageURLs := make([]string, 0, len(params.ImageURLs))
	imageURLs = append(imageURLs, params.ImageURLs...)
	endImageURL, hasEndImageURL := videoStringPtrValue(params.EndImageURL)

	switch {
	case len(imageURLs) > 0:
		endpoint = model + "/" + falVideoTaskReferenceToVideo
		input[spec.referenceImagesField] = GetVideoReferenceImages(
			params.ImageURL,
			imageURLs,
			params.EndImageURL,
		)
		if hasAspectRatio {
			input["aspect_ratio"] = aspectRatio
		}
	case hasImageURL || hasEndImageURL:
		endpoint = model + "/" + falVideoTaskImageToVideo
		if hasImageURL {
			input["image_url"] = imageURL
		}
		if hasEndImageURL {
			input["end_image_url"] = endImageURL
		}
	default:
		endpoint = model + "/" + falVideoTaskTextToVideo
		if hasAspectRatio {
			input["aspect_ratio"] = aspectRatio
		}
	}

	return endpoint, input, nil
}

// BuildGenericFalVideoInput builds the common input for any fal video
// endpoint whose id already names its task.
// Baseline: buildGenericFalVideoInput (providers/fal/createVideo.ts:116-140).
func BuildGenericFalVideoInput(params RuntimeVideoGenParams) map[string]any {
	input := map[string]any{"prompt": params.Prompt}
	if aspectRatio, ok := videoStringPtrValue(params.AspectRatio); ok {
		input["aspect_ratio"] = aspectRatio
	}
	if duration, ok := videoDurationTruthy(params.Duration); ok {
		input["duration"] = duration
	}
	if resolution, ok := videoStringPtrValue(params.Resolution); ok {
		input["resolution"] = resolution
	}
	if seed, ok := videoSeedValue(params.Seed); ok {
		input["seed"] = seed
	}
	if imageURL, ok := videoStringPtrValue(params.ImageURL); ok {
		input["image_url"] = imageURL
	}
	if endImageURL, ok := videoStringPtrValue(params.EndImageURL); ok {
		input["end_image_url"] = endImageURL
	}
	if len(params.ImageURLs) > 0 {
		input["image_urls"] = append([]string(nil), params.ImageURLs...)
	}
	if audio, ok := videoBoolDefined(params.GenerateAudio); ok {
		input["generate_audio"] = audio
	}
	return input
}

func formatVideoNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func createFalVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req CreateVideoRequest,
	call *videoOverrideCall,
	model string,
	_ VideoGenerationCompletionMode,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	requestModel := v.resolveMappedModelID(model)
	if strings.TrimSpace(requestModel) == "" {
		return nil, info.err(ErrorKindInvalidInput, "model is required", nil)
	}

	var (
		endpoint string
		input    map[string]any
	)
	if IsFalTaskRoutedVideoModel(requestModel) {
		builtEndpoint, builtInput, err := BuildFalVideoRequest(requestModel, req.Params)
		if err != nil {
			return nil, info.err(ErrorKindInvalidInput, err.Error(), nil)
		}
		endpoint = builtEndpoint
		input = builtInput
	} else {
		endpoint = requestModel
		input = BuildGenericFalVideoInput(req.Params)
		if schema := v.loadFalVideoInputSchema(ctx, endpoint, call, info); schema != nil {
			input = CoerceFalInput(input, schema)
		}
	}

	segments, ok := validateFalSegments(endpoint)
	if !ok || len(segments) < 2 {
		return nil, info.err(ErrorKindInvalidInput, "invalid fal video endpoint", nil)
	}
	submitURL, err := buildFalVideoURL(call.baseURL, segments)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build fal video request URL", nil)
	}

	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodPost,
		submitURL,
		input,
		nil,
		info,
	)
	if typedErr != nil {
		return nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		bodyValue := parseFalErrorBody(payload)
		typedErr := falVideoHTTPError(call, status, payload, bodyValue, info)
		if status == http.StatusUnprocessableEntity && hasContentPolicyViolation(bodyValue) {
			typedErr.Message = "The request content violates content policy. Please modify your prompt and try again."
		}
		return nil, typedErr
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "fal queue")
	if typedErr != nil {
		return nil, typedErr
	}
	requestID := decodeOptionalStringField(fields, "request_id")
	if strings.TrimSpace(requestID) == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"fal returned no request id",
			nil,
		)
	}
	return &CreateVideoResult{
		InferenceID: ToFalVideoInferenceID(requestModel, requestID),
	}, nil
}

func queryFalVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req QueryVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*VideoStatusResponse, *Error) {
	appID, requestID, typedErr := parseFalVideoCallIDs(req.InferenceID, info)
	if typedErr != nil {
		return nil, typedErr
	}
	statusURL, typedErr := falVideoRequestURL(call.baseURL, appID, requestID, true, info)
	if typedErr != nil {
		return nil, typedErr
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
		return nil, typedErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		bodyValue := parseFalErrorBody(payload)
		return nil, falVideoHTTPError(call, status, payload, bodyValue, info)
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "fal status")
	if typedErr != nil {
		return nil, typedErr
	}
	rawStatus := decodeOptionalStringField(fields, "status")
	return &VideoStatusResponse{
		Status: rawStatus,
		ID:     requestID,
		Raw:    append(json.RawMessage(nil), payload...),
	}, nil
}

func pollFalVideoOverride(
	v *VideoRuntime,
	ctx context.Context,
	req PollVideoStatusRequest,
	call *videoOverrideCall,
	_ string,
	info runtimeErrorInfo,
) (*PollVideoStatusResult, *Error) {
	appID, requestID, typedErr := parseFalVideoCallIDs(req.InferenceID, info)
	if typedErr != nil {
		return nil, typedErr
	}
	statusURL, typedErr := falVideoRequestURL(call.baseURL, appID, requestID, true, info)
	if typedErr != nil {
		return nil, typedErr
	}
	statusCode, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodGet,
		statusURL,
		nil,
		map[string]string{"Content-Type": "application/json"},
		info,
	)
	if typedErr != nil {
		return nil, typedErr
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		bodyValue := parseFalErrorBody(payload)
		return nil, falVideoHTTPError(call, statusCode, payload, bodyValue, info)
	}
	fields, typedErr := decodeVideoOverrideObject(payload, info, "fal status")
	if typedErr != nil {
		return nil, typedErr
	}
	if decodeOptionalStringField(fields, "status") != "COMPLETED" {
		return &PollVideoStatusResult{Status: VideoPollStatusPending}, nil
	}

	resultURL, typedErr := falVideoRequestURL(call.baseURL, appID, requestID, false, info)
	if typedErr != nil {
		return nil, typedErr
	}
	resultCode, resultPayload, resultErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodGet,
		resultURL,
		nil,
		map[string]string{"Content-Type": "application/json"},
		info,
	)
	if resultErr != nil {
		if resultErr.Kind == ErrorKindCanceled {
			return nil, resultErr
		}
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  redactText(resultErr.Message, info.secrets...),
		}, nil
	}
	if resultCode < http.StatusOK || resultCode >= http.StatusMultipleChoices {
		bodyValue := parseFalErrorBody(resultPayload)
		message := GetFalMusicErrorMessage(
			bodyValue,
			fmt.Sprintf("fal returned HTTP %d", resultCode),
		)
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  redactText(message, info.secrets...),
		}, nil
	}
	resultFields, typedErr := decodeVideoOverrideObject(resultPayload, info, "fal result")
	if typedErr != nil {
		return nil, typedErr
	}
	videoURL := ""
	if video := decodeVideoOverrideObjectField(resultFields, "video"); video != nil {
		videoURL = decodeOptionalStringField(video, "url")
	}
	if videoURL == "" {
		for _, item := range decodeVideoOverrideArray(resultFields, "videos") {
			entry, err := decodeObjectFields(item)
			if err != nil {
				continue
			}
			if candidate := decodeOptionalStringField(entry, "url"); candidate != "" {
				videoURL = candidate
				break
			}
		}
	}
	if videoURL == "" {
		return &PollVideoStatusResult{
			Status: VideoPollStatusFailed,
			Error:  "fal returned no video",
		}, nil
	}
	return &PollVideoStatusResult{
		Status:   VideoPollStatusSuccess,
		VideoURL: videoURL,
	}, nil
}

func parseFalVideoCallIDs(
	inferenceID string,
	info runtimeErrorInfo,
) (appID, requestID string, typedErr *Error) {
	appID, requestID, err := ParseFalVideoInferenceID(strings.TrimSpace(inferenceID))
	if err != nil {
		return "", "", info.err(ErrorKindInvalidInput, err.Error(), nil)
	}
	appSegments, ok := validateFalSegments(appID)
	if !ok || len(appSegments) == 0 {
		return "", "", info.err(ErrorKindInvalidInput, "invalid fal video app id", nil)
	}
	requestSegments, ok := validateFalSegments(requestID)
	if !ok || len(requestSegments) != 1 {
		return "", "", info.err(ErrorKindInvalidInput, "invalid fal video request id", nil)
	}
	return appID, requestID, nil
}

func falVideoRequestURL(
	baseURL string,
	appID string,
	requestID string,
	status bool,
	info runtimeErrorInfo,
) (string, *Error) {
	segments, ok := validateFalSegments(appID)
	if !ok || len(segments) == 0 {
		return "", info.err(ErrorKindInvalidInput, "invalid fal video app id", nil)
	}
	segments = append(segments, "requests", requestID)
	if status {
		segments = append(segments, "status")
	}
	built, err := buildFalVideoURL(baseURL, segments)
	if err != nil {
		return "", info.err(ErrorKindInvalidInput, "failed to build fal video status URL", nil)
	}
	if status {
		withQuery, queryErr := appendVideoQuery(built, url.Values{"logs": []string{"0"}})
		if queryErr != nil {
			return "", info.err(ErrorKindInvalidInput, "failed to build fal video status URL", nil)
		}
		return withQuery, nil
	}
	return built, nil
}

func buildFalVideoURL(base string, segments []string) (string, error) {
	escaped := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, "/\\?#") {
			return "", fmt.Errorf("invalid fal url segment")
		}
		escaped = append(escaped, url.PathEscape(segment))
	}
	return joinVideoURL(base, strings.Join(escaped, "/"))
}

func falVideoErrorType(status int) providers.ErrorType {
	if status == http.StatusUnauthorized {
		return providers.ErrorInvalidAPIKey
	}
	return providers.ErrorProviderBiz
}

func falVideoHTTPError(
	call *videoOverrideCall,
	status int,
	payload []byte,
	bodyValue any,
	info runtimeErrorInfo,
) *Error {
	message := GetFalMusicErrorMessage(bodyValue, "")
	mapped := videoOverrideHTTPError(call, status, payload, info, message)
	if mapped != nil {
		mapped.ErrorType = falVideoErrorType(status)
	}
	return mapped
}

func (v *VideoRuntime) loadFalVideoInputSchema(
	ctx context.Context,
	endpoint string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) *FalJSONSchema {
	if v.overrides.loadFalSchema != nil {
		schema, err := v.overrides.loadFalSchema(ctx, endpoint)
		if err != nil {
			return nil
		}
		return schema
	}

	now := time.Now()
	v.overrides.schemaCacheMu.Lock()
	if cached, ok := v.overrides.schemaCache[endpoint]; ok && now.Before(cached.expiresAt) {
		schema := cached.schema
		v.overrides.schemaCacheMu.Unlock()
		return schema
	}
	v.overrides.schemaCacheMu.Unlock()

	schema := v.fetchFalVideoInputSchema(ctx, endpoint, call, info)
	v.overrides.schemaCacheMu.Lock()
	if schema != nil {
		v.overrides.schemaCache[endpoint] = falInputSchemaCacheEntry{
			expiresAt: time.Now().Add(falInputSchemaTTL),
			schema:    schema,
		}
	}
	v.overrides.schemaCacheMu.Unlock()
	return schema
}

func (v *VideoRuntime) fetchFalVideoInputSchema(
	ctx context.Context,
	endpoint string,
	call *videoOverrideCall,
	info runtimeErrorInfo,
) *FalJSONSchema {
	rawURL, err := appendVideoQuery(
		v.overrides.falModelsAPIURL,
		url.Values{
			"endpoint_id": []string{endpoint},
			"expand":      []string{"openapi-3.0"},
		},
	)
	if err != nil {
		return nil
	}
	status, payload, typedErr := v.doVideoOverrideHTTP(
		ctx,
		call,
		http.MethodGet,
		rawURL,
		nil,
		nil,
		info,
	)
	if typedErr != nil || status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil
	}
	var page struct {
		Models []struct {
			EndpointID string          `json:"endpoint_id"`
			OpenAPI    json.RawMessage `json:"openapi"`
		} `json:"models"`
	}
	if err := json.Unmarshal(payload, &page); err != nil {
		return nil
	}
	for _, model := range page.Models {
		if model.EndpointID == endpoint {
			return ExtractFalInputSchema(model.OpenAPI, endpoint)
		}
	}
	return nil
}
