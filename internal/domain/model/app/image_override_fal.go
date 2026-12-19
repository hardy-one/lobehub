package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	falMaxImageSide = 2048
	// falDefaultClientUserAgent matches the @fal-ai/client version pinned at
	// the frozen baseline.
	falClientUserAgent = "@fal-ai/client/1.11.0"
)

var (
	falResolutionBaseEdge    = map[string]float64{"1K": 1024, "2K": 2048}
	falAcceleratedByDefault  = map[string]struct{}{"fal-ai/flux/krea": {}}
	falLegacyShortIDPrefixes = []string{
		"flux/",
		"flux-kontext/",
		"flux-pro/",
		"hunyuan-image/",
		"imagen4/",
	}
	falLegacyShortIDs = map[string]struct{}{
		"bytedance/seedream/v4":   {},
		"bytedance/seedream/v4.5": {},
	}
	falEditOrTextToImageFamilies = []*regexp.Regexp{
		regexp.MustCompile(`^fal-ai/bytedance/seedream/v[\d.]+$`),
		regexp.MustCompile(`^fal-ai/hunyuan-image/v[\d.]+$`),
		regexp.MustCompile(`^alibaba/qwen-image-3$`),
	}
	falEditWithImagesModels = map[string]struct{}{"fal-ai/nano-banana": {}}
	falImageParameterFields = map[string]string{
		"steps":       "num_inference_steps",
		"cfg":         "guidance_scale",
		"imageUrl":    "image_url",
		"imageUrls":   "image_urls",
		"size":        "image_size",
		"aspectRatio": "aspect_ratio",
	}
)

// ResolveFalEndpointID mirrors resolveFalEndpointId
// (providers/fal/endpoint.ts:33-43).
func ResolveFalEndpointID(model string) string {
	id := strings.TrimSpace(model)
	id = strings.Trim(id, "/")
	if !strings.Contains(id, "/") {
		return "fal-ai/" + id
	}
	if _, ok := falLegacyShortIDs[id]; ok {
		return "fal-ai/" + id
	}
	for _, prefix := range falLegacyShortIDPrefixes {
		if strings.HasPrefix(id, prefix) {
			return "fal-ai/" + id
		}
	}
	return id
}

// ResolveFalImageEndpoint mirrors resolveFalImageEndpoint
// (providers/fal/endpoint.ts:52-63).
func ResolveFalImageEndpoint(model string, hasImageURLs bool) string {
	endpoint := ResolveFalEndpointID(model)
	for _, family := range falEditOrTextToImageFamilies {
		if family.MatchString(endpoint) {
			if hasImageURLs {
				return endpoint + "/edit"
			}
			return endpoint + "/text-to-image"
		}
	}
	if _, ok := falEditWithImagesModels[endpoint]; ok && hasImageURLs {
		return endpoint + "/edit"
	}
	return endpoint
}

func isFalResolutionTierEndpoint(endpoint string) bool {
	return strings.HasPrefix(endpoint, "alibaba/qwen-image-3/")
}

// ResolveFalImageSize mirrors resolveFalImageSize
// (providers/fal/index.ts:47-63). It converts an aspect ratio and resolution
// preset into width/height with both sides multiples of 16, within the
// resolution pixel budget and MAX_IMAGE_SIDE.
func ResolveFalImageSize(aspectRatio, resolution string) (width, height int, ok bool) {
	baseEdge, exists := falResolutionBaseEdge[resolution]
	if !exists {
		return 0, 0, false
	}
	ratio := strings.Split(aspectRatio, ":")
	if len(ratio) < 2 {
		return 0, 0, false
	}
	ratioWidth, errWidth := strconv.ParseFloat(strings.TrimSpace(ratio[0]), 64)
	ratioHeight, errHeight := strconv.ParseFloat(strings.TrimSpace(ratio[1]), 64)
	if errWidth != nil || errHeight != nil ||
		ratioWidth == 0 || ratioHeight == 0 ||
		math.IsNaN(ratioWidth) || math.IsNaN(ratioHeight) ||
		math.IsInf(ratioWidth, 0) || math.IsInf(ratioHeight, 0) {
		return 0, 0, false
	}
	scale := math.Min(
		math.Sqrt((baseEdge*baseEdge)/(ratioWidth*ratioHeight)),
		falMaxImageSide/math.Max(ratioWidth, ratioHeight),
	)
	if math.IsNaN(scale) || math.IsInf(scale, 0) || scale <= 0 {
		return 0, 0, false
	}
	roundDown := func(value float64) int {
		return int(math.Floor(value/16)) * 16
	}
	return roundDown(ratioWidth * scale), roundDown(ratioHeight * scale), true
}

// buildFalBuiltinEndpointSet mirrors loadBuiltinFalEndpoints
// (providers/fal/index.ts:73-85): every built-in model card id, its two image
// task endpoints, and its task-routed video endpoints are sent uncoerced.
func buildFalBuiltinEndpointSet() map[string]struct{} {
	modelIDs := []string{
		// workflows/model-bank/src/aiModels/fal.ts image cards.
		"fal-ai/nano-banana",
		"fal-ai/bytedance/seedream/v4",
		"fal-ai/hunyuan-image/v3",
		"fal-ai/flux-kontext/dev",
		"fal-ai/flux-pro/kontext",
		"fal-ai/flux/schnell",
		"fal-ai/flux/krea",
		"fal-ai/imagen4/preview",
		"alibaba/qwen-image-3",
		"fal-ai/qwen-image-edit",
		"fal-ai/qwen-image",
		// video and music cards present in the same model-bank module.
		"bytedance/seedance-2.5",
		"minimax/h3-max",
		"fal-ai/minimax-music/v2.6",
		"minimax/music-3",
		"fal-ai/minimax-music",
		"fal-ai/ace-step-1.5",
	}
	endpoints := make(map[string]struct{}, len(modelIDs)*6)
	for _, id := range modelIDs {
		endpoints[id] = struct{}{}
		endpoints[ResolveFalImageEndpoint(id, false)] = struct{}{}
		endpoints[ResolveFalImageEndpoint(id, true)] = struct{}{}
		for _, taskEndpoint := range GetFalTaskRoutedVideoEndpoints(id) {
			endpoints[taskEndpoint] = struct{}{}
		}
	}
	return endpoints
}

var falBuiltinImageEndpoints = buildFalBuiltinEndpointSet()

func falEmptyImageParamValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case []string:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	default:
		return false
	}
}

// buildFalImageUserInput mirrors the Object.entries(params) filter and
// parameter rename in providers/fal/index.ts:186-203.
func buildFalImageUserInput(params ImageParams) map[string]any {
	raw := imageParamsRawMap(params)
	userInput := make(map[string]any, len(raw))
	for key, value := range raw {
		if falEmptyImageParamValue(value) {
			continue
		}
		mapped := key
		if alias, ok := falImageParameterFields[key]; ok {
			mapped = alias
		}
		userInput[mapped] = value
	}
	return userInput
}

func falImageAppID(endpoint string) (string, bool) {
	segments, ok := validateFalSegments(endpoint)
	if !ok || len(segments) < 2 {
		return "", false
	}
	if segments[0] == "workflows" || segments[0] == "comfy" {
		if len(segments) < 3 {
			return "", false
		}
		return segments[0] + "/" + segments[1] + "/" + segments[2], true
	}
	return segments[0] + "/" + segments[1], true
}

func falImageRequestHeaders(
	ctx context.Context,
	cfg *imageOverrideConfig,
	contentType string,
) http.Header {
	headers := cfg.requestHeaders(ctx, contentType)
	if headers.Get("Accept") == "" {
		headers.Set("Accept", "application/json")
	}
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", falClientUserAgent)
	}
	return headers
}

func (g *ImageGenerator) createFalImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	cfg, err := g.setupImageOverrideWithDefaults(
		ctx,
		span,
		req,
		manifest,
		&info,
		secrets,
		normalizeTrailingSlashes,
		func(_ model.Credential, _ *runtimeErrorInfo) (string, *Error) {
			return g.falQueueBaseURL, nil
		},
	)
	if err != nil {
		return nil, err
	}

	params := req.Params
	requestModel := imageOverrideRequestModel(g, req)
	endpoint := ResolveFalImageEndpoint(requestModel, len(params.ImageURLs) > 0)
	if segments, ok := validateFalSegments(endpoint); !ok || len(segments) < 2 {
		return nil, info.err(ErrorKindInvalidInput, "invalid fal image endpoint", nil)
	}

	userInput := buildFalImageUserInput(params)
	if isFalResolutionTierEndpoint(endpoint) {
		if resolution, ok := userInput["resolution"].(string); ok {
			if _, supported := falResolutionBaseEdge[resolution]; supported {
				aspectRatio := "1:1"
				if value, ok := userInput["aspect_ratio"].(string); ok {
					aspectRatio = value
				}
				if width, height, ok := ResolveFalImageSize(aspectRatio, resolution); ok {
					userInput["image_size"] = map[string]any{"height": height, "width": width}
				}
				delete(userInput, "aspect_ratio")
				delete(userInput, "resolution")
			}
		}
	}

	if _, hasWidth := userInput["width"]; hasWidth {
		if _, hasHeight := userInput["height"]; hasHeight {
			if sizeValue, hasSize := userInput["size"]; hasSize && imageAnyTruthy(sizeValue) {
				out := info.err(
					ErrorKindInvalidInput,
					"width/height and size are not supported at the same time",
					nil,
				)
				out.ErrorType = providers.ErrorProviderBiz
				return nil, out
			}
			userInput["image_size"] = map[string]any{
				"height": userInput["height"],
				"width":  userInput["width"],
			}
			delete(userInput, "width")
			delete(userInput, "height")
		}
	}

	input := map[string]any{
		"enable_safety_checker": false,
		"num_images":            1,
	}
	if _, accelerated := falAcceleratedByDefault[endpoint]; accelerated {
		input["acceleration"] = "high"
	}
	for key, value := range userInput {
		input[key] = value
	}

	finalInput := input
	if _, builtin := falBuiltinImageEndpoints[endpoint]; !builtin {
		if schema := g.loadFalImageInputSchema(ctx, endpoint, cfg, info); schema != nil {
			finalInput = CoerceFalInput(input, schema)
		}
	}

	encodedInput, encodeErr := json.Marshal(finalInput)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode fal image input", encodeErr)
	}
	submitSegments, _ := validateFalSegments(endpoint)
	submitURL, buildErr := buildFalMusicURL(cfg.baseURL, submitSegments...)
	if buildErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build fal image request URL", nil)
	}
	response, reqErr := g.executeImageOverrideRequest(
		ctx,
		"POST",
		submitURL,
		encodedInput,
		falImageRequestHeaders(ctx, cfg, "application/json"),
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
		return nil, falImageHTTPError(manifest, cfg.resolution, info, status, header, payload)
	}
	var queued map[string]any
	if err := json.Unmarshal(payload, &queued); err != nil {
		out := info.err(
			ErrorKindImageResponseInvalid,
			"Invalid fal queue response: malformed JSON",
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	requestID := ""
	if value, ok := queued["request_id"].(string); ok {
		requestID = value
	}
	if requestID == "" {
		out := info.err(ErrorKindImageResponseInvalid, "fal returned no request id", nil)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	if !falValidateRequestID(requestID) {
		out := info.err(ErrorKindImageResponseInvalid, "fal returned an invalid request id", nil)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	appID, ok := falImageAppID(endpoint)
	if !ok {
		return nil, info.err(ErrorKindInvalidInput, "invalid fal image endpoint", nil)
	}
	return g.subscribeFalImage(ctx, info, cfg, manifest, endpoint, appID, requestID)
}

func falValidateRequestID(requestID string) bool {
	segments, ok := validateFalSegments(requestID)
	return ok && len(segments) == 1
}

func falImageHTTPError(
	manifest providers.Provider,
	resolution *Resolution,
	info runtimeErrorInfo,
	status int,
	header http.Header,
	payload []byte,
) *Error {
	bodyValue := parseFalErrorBody(payload)
	message := GetFalMusicErrorMessage(bodyValue, fmt.Sprintf("fal returned HTTP %d", status))
	if status == 422 && hasContentPolicyViolation(bodyValue) {
		message = "The request content violates content policy. Please modify your prompt and try again."
	}
	errorType := imageOverrideErrorType(
		manifest,
		status,
		"",
		"",
		message,
		providers.ErrorProviderBiz,
	)
	return newImageOverrideError(
		info,
		ErrorKindUpstreamHTTP,
		errorType,
		message,
		status,
		"",
		"",
		imageOverrideRequestID(header),
		payload,
	)
}

func (g *ImageGenerator) subscribeFalImage(
	ctx context.Context,
	info runtimeErrorInfo,
	cfg *imageOverrideConfig,
	manifest providers.Provider,
	endpoint string,
	appID string,
	requestID string,
) (*CreateImageResponse, *Error) {
	config := g.imagePollingConfig()
	return g.runImagePolling(ctx, info, config, func(pollCtx context.Context) (imagePollOutcome, *Error) {
		appSegments, ok := validateFalSegments(appID)
		if !ok || len(appSegments) == 0 {
			return imagePollOutcome{}, info.err(ErrorKindInvalidInput, "invalid fal image app id", nil)
		}
		statusSegments := append(append([]string(nil), appSegments...), "requests", requestID, "status")
		statusURL, err := buildFalMusicURL(cfg.baseURL, statusSegments...)
		if err != nil {
			return imagePollOutcome{}, info.err(
				ErrorKindInvalidInput,
				"failed to build fal image status URL",
				nil,
			)
		}
		withQuery, queryErr := appendQueryParams(statusURL, [2]string{"logs", "0"})
		if queryErr != nil {
			return imagePollOutcome{}, info.err(
				ErrorKindInvalidInput,
				"failed to build fal image status URL",
				nil,
			)
		}
		response, reqErr := g.executeImageOverrideRequest(
			pollCtx,
			"GET",
			withQuery,
			nil,
			falImageRequestHeaders(pollCtx, cfg, "application/json"),
			info,
		)
		if reqErr != nil {
			return imagePollOutcome{}, reqErr
		}
		status, header, payload, readErr := g.readImageOverrideResponse(pollCtx, response, info)
		if readErr != nil {
			return imagePollOutcome{}, readErr
		}
		if status < 200 || status >= 300 {
			return imagePollOutcome{}, falImageHTTPError(
				manifest,
				cfg.resolution,
				info,
				status,
				header,
				payload,
			)
		}
		var statusBody map[string]any
		if err := json.Unmarshal(payload, &statusBody); err != nil {
			out := info.err(
				ErrorKindImageResponseInvalid,
				"Invalid fal status response: malformed JSON",
				nil,
			)
			out.ErrorType = providers.ErrorProviderBiz
			return imagePollOutcome{}, out
		}
		if rawStatus, _ := statusBody["status"].(string); rawStatus != "COMPLETED" {
			return imagePollOutcome{Status: "pending"}, nil
		}

		resultSegments := append(append([]string(nil), appSegments...), "requests", requestID)
		resultURL, err := buildFalMusicURL(cfg.baseURL, resultSegments...)
		if err != nil {
			return imagePollOutcome{}, info.err(
				ErrorKindInvalidInput,
				"failed to build fal image result URL",
				nil,
			)
		}
		resultResponse, resultReqErr := g.executeImageOverrideRequest(
			pollCtx,
			"GET",
			resultURL,
			nil,
			falImageRequestHeaders(pollCtx, cfg, "application/json"),
			info,
		)
		if resultReqErr != nil {
			return imagePollOutcome{}, resultReqErr
		}
		resultStatus, resultHeader, resultPayload, resultReadErr := g.readImageOverrideResponse(
			pollCtx,
			resultResponse,
			info,
		)
		if resultReadErr != nil {
			return imagePollOutcome{}, resultReadErr
		}
		if resultStatus < 200 || resultStatus >= 300 {
			return imagePollOutcome{
				Status: "failed",
				Err: falImageHTTPError(
					manifest,
					cfg.resolution,
					info,
					resultStatus,
					resultHeader,
					resultPayload,
				),
			}, nil
		}
		parsed, parseErr := parseFalImageResult(resultPayload, endpoint, resultHeader, info)
		if parseErr != nil {
			return imagePollOutcome{Status: "failed", Err: parseErr}, nil
		}
		return imagePollOutcome{Status: "success", Result: parsed}, nil
	})
}

func parseFalImageResult(
	payload []byte,
	endpoint string,
	header http.Header,
	info runtimeErrorInfo,
) (*CreateImageResponse, *Error) {
	var output map[string]any
	if err := json.Unmarshal(payload, &output); err != nil {
		out := info.err(
			ErrorKindImageResponseInvalid,
			"Invalid fal image response: malformed JSON",
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	var imageValue any
	if images, ok := output["images"].([]any); ok && len(images) > 0 && images[0] != nil {
		imageValue = images[0]
	} else {
		imageValue = output["image"]
	}
	image, ok := imageValue.(map[string]any)
	if !ok {
		out := info.err(
			ErrorKindImageResponseInvalid,
			fmt.Sprintf("fal returned no image for %s", endpoint),
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	imageURL, _ := image["url"].(string)
	if imageURL == "" {
		out := info.err(
			ErrorKindImageResponseInvalid,
			fmt.Sprintf("fal returned no image for %s", endpoint),
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	result := &CreateImageResponse{ImageURL: imageURL}
	if width, ok := falPositiveInt(image["width"]); ok {
		result.Width = width
	}
	if height, ok := falPositiveInt(image["height"]); ok {
		result.Height = height
	}
	_ = header
	return result, nil
}

func falPositiveInt(value any) (int, bool) {
	number, ok := falNumberValue(value)
	if !ok || number <= 0 {
		return 0, false
	}
	return int(number), true
}

func (g *ImageGenerator) loadFalImageInputSchema(
	ctx context.Context,
	endpoint string,
	cfg *imageOverrideConfig,
	info runtimeErrorInfo,
) *FalJSONSchema {
	if g.loadFalInputSchema != nil {
		schema, err := g.loadFalInputSchema(ctx, endpoint)
		if err != nil {
			return nil
		}
		return schema
	}
	now := time.Now()
	g.falSchemaMu.Lock()
	if cached, ok := g.falSchemaCache[endpoint]; ok && now.Before(cached.expiresAt) {
		schema := cached.schema
		g.falSchemaMu.Unlock()
		return schema
	}
	g.falSchemaMu.Unlock()
	schema := g.fetchFalImageInputSchema(ctx, endpoint, cfg, info)
	if schema != nil {
		g.falSchemaMu.Lock()
		g.falSchemaCache[endpoint] = falInputSchemaCacheEntry{
			expiresAt: time.Now().Add(falInputSchemaTTL),
			schema:    schema,
		}
		g.falSchemaMu.Unlock()
	}
	return schema
}

func (g *ImageGenerator) fetchFalImageInputSchema(
	ctx context.Context,
	endpoint string,
	cfg *imageOverrideConfig,
	info runtimeErrorInfo,
) *FalJSONSchema {
	parsed, err := url.Parse(strings.TrimSpace(g.falModelsAPIURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil
	}
	query := parsed.Query()
	query.Set("endpoint_id", endpoint)
	query.Set("expand", "openapi-3.0")
	parsed.RawQuery = query.Encode()
	response, reqErr := g.executeImageOverrideRequest(
		ctx,
		"GET",
		parsed.String(),
		nil,
		falImageRequestHeaders(ctx, cfg, ""),
		info,
	)
	if reqErr != nil {
		return nil
	}
	status, _, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil || status < 200 || status >= 300 {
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
