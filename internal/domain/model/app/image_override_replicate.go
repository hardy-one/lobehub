package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	// replicateDefaultBaseURL matches the Replicate SDK default base URL.
	replicateDefaultBaseURL = "https://api.replicate.com"
	// replicateLocalImageLimit mirrors the baseline 100 MiB local image cap.
	replicateLocalImageLimit int64 = 100 << 20
	// replicatePollInterval is the SDK's fixed prediction polling interval.
	replicatePollInterval = 500 * time.Millisecond
)

var (
	replicateModelRefPattern = regexp.MustCompile(`^([^/]+)/([^/:]+)(?::(.+))?$`)
	replicatePrivate172      = regexp.MustCompile(`^172\.(?:1[6-9]|2\d|3[01])\.`)
)

type replicateModelRef struct {
	Owner   string
	Name    string
	Version string
}

func parseReplicateModelRef(model string) (replicateModelRef, error) {
	match := replicateModelRefPattern.FindStringSubmatch(model)
	if match == nil {
		return replicateModelRef{}, fmt.Errorf(
			"Invalid reference to model version: %s. Expected format: owner/name or owner/name:version",
			model,
		)
	}
	owner, name, version := match[1], match[2], match[3]
	if owner == "." || owner == ".." || name == "." || name == ".." {
		return replicateModelRef{}, fmt.Errorf(
			"Invalid reference to model version: %s. Expected format: owner/name or owner/name:version",
			model,
		)
	}
	return replicateModelRef{Owner: owner, Name: name, Version: version}, nil
}

func normalizeReplicateBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == replicateDefaultBaseURL {
		return trimmed + "/v1"
	}
	return normalizeTrailingSlashes(trimmed)
}

func replicateLocalImageURL(imageURL string) bool {
	parsed, err := url.Parse(imageURL)
	if err != nil || parsed.Scheme == "" {
		return true
	}
	hostname := strings.ToLower(parsed.Hostname())
	isLoopback := hostname == "localhost" ||
		hostname == "127.0.0.1" ||
		hostname == "::1" ||
		hostname == "[::1]"
	isPrivate10 := strings.HasPrefix(hostname, "10.")
	isPrivate192 := strings.HasPrefix(hostname, "192.168.")
	isPrivate172 := replicatePrivate172.MatchString(hostname)
	isLocalTLD := strings.HasSuffix(hostname, ".local")
	return isLoopback || isPrivate10 || isPrivate172 || isPrivate192 || isLocalTLD
}

func replicateImageParamName(model string) string {
	switch {
	case strings.Contains(model, "redux"):
		return "redux_image"
	case strings.Contains(model, "canny") || strings.Contains(model, "depth"):
		return "control_image"
	case strings.Contains(model, "fill"):
		return "image"
	default:
		return "image"
	}
}

func replicateFluxAspectRatio(width, height int) string {
	switch {
	case width == height:
		return "1:1"
	case width == 1280 && height == 720:
		return "16:9"
	case width == 720 && height == 1280:
		return "9:16"
	case width > height:
		return "16:9"
	default:
		return "9:16"
	}
}

// buildReplicateImageInput mirrors the explicit input mapping in
// providers/replicate/index.ts createImage. Extra and imageUrls are not sent
// by the baseline.
func buildReplicateImageInput(model string, params ImageParams) map[string]any {
	input := make(map[string]any)
	isRedux := strings.Contains(model, "redux")
	if !isRedux {
		input["prompt"] = params.Prompt
	}
	if params.ImageURL != nil && *params.ImageURL != "" {
		input[replicateImageParamName(model)] = *params.ImageURL
	}
	hasWidth := params.Width != nil && *params.Width != 0
	hasHeight := params.Height != nil && *params.Height != 0
	width, height := 0, 0
	if params.Width != nil {
		width = *params.Width
	}
	if params.Height != nil {
		height = *params.Height
	}
	if hasWidth && hasHeight {
		input["width"] = width
		input["height"] = height
	}
	if strings.Contains(model, "flux") {
		if params.AspectRatio != nil && *params.AspectRatio != "" {
			input["aspect_ratio"] = *params.AspectRatio
		} else if hasWidth && hasHeight {
			input["aspect_ratio"] = replicateFluxAspectRatio(width, height)
		}
		if !strings.Contains(model, "fill") {
			delete(input, "width")
			delete(input, "height")
		}
	}
	if params.CFG != nil {
		input["guidance_scale"] = *params.CFG
	}
	if params.Steps != nil {
		switch {
		case isRedux:
			input["num_inference_steps"] = *params.Steps
		case strings.Contains(model, "canny") ||
			strings.Contains(model, "depth") ||
			strings.Contains(model, "fill"):
			input["steps"] = *params.Steps
		default:
			input["num_inference_steps"] = *params.Steps
		}
	}
	if params.Seed != nil {
		input["seed"] = *params.Seed
	}
	return input
}

func (g *ImageGenerator) createReplicateImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	cfg, err := g.setupImageOverride(
		ctx,
		span,
		req,
		manifest,
		&info,
		secrets,
		normalizeReplicateBaseURL,
	)
	if err != nil {
		return nil, err
	}

	// Replicate's baseline runtime has no modelIdMapping option; RequestModel
	// still overrides the upstream model per the shared request contract.
	requestModel := strings.TrimSpace(req.Model)
	if override := strings.TrimSpace(req.RequestModel); override != "" {
		requestModel = override
	}
	ref, refErr := parseReplicateModelRef(requestModel)
	if refErr != nil {
		out := info.err(ErrorKindInvalidInput, refErr.Error(), nil)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}

	params := req.Params
	input := buildReplicateImageInput(requestModel, params)
	if params.ImageURL != nil && *params.ImageURL != "" {
		imageURL := *params.ImageURL
		if replicateLocalImageURL(imageURL) {
			payload, _, fetchErr := fetchProtectedResource(
				ctx,
				imageURL,
				"local image",
				replicateLocalImageLimit,
				g.limits.FetchTimeout,
				g.ssrfClient,
			)
			if fetchErr != nil {
				return nil, wrapImageReferenceError(info, fetchErr)
			}
			stored, storeErr := g.storeReplicateLocalImage(ctx, cfg, info, payload)
			if storeErr != nil {
				return nil, storeErr
			}
			input[replicateImageParamName(requestModel)] = stored
		}
	}

	body := map[string]any{"input": input}
	path := "predictions"
	if ref.Version != "" {
		body["version"] = ref.Version
	} else {
		path = "models/" + url.PathEscape(ref.Owner) + "/" + url.PathEscape(ref.Name) + "/predictions"
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode replicate image request", encodeErr)
	}
	endpoint := imageOverrideURL(cfg.baseURL, path)
	headers := replicateHeaders(ctx, cfg, "application/json", true)
	response, reqErr := g.executeImageOverrideRequest(ctx, "POST", endpoint, encoded, headers, info)
	if reqErr != nil {
		return nil, reqErr
	}
	status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		return nil, replicateHTTPError(manifest, cfg.resolution, info, status, header, payload)
	}
	prediction, parseErr := parseReplicatePrediction(payload, header, info)
	if parseErr != nil {
		return nil, parseErr
	}

	if prediction.Status == "starting" {
		if strings.TrimSpace(prediction.ID) == "" || !replicateValidPredictionID(prediction.ID) {
			out := info.err(ErrorKindUpstreamBiz, "Invalid prediction", nil)
			out.ErrorType = providers.ErrorProviderBiz
			return nil, out
		}
		var pollErr *Error
		prediction, pollErr = g.pollReplicatePrediction(ctx, cfg, info, prediction.ID)
		if pollErr != nil {
			return nil, pollErr
		}
	}
	if prediction.Status == "failed" {
		message := "Prediction failed: " + prediction.Error
		out := replicateThrownError(manifest, info, ErrorKindUpstreamBiz, message)
		return nil, out
	}
	imageURL, outputErr := parseReplicateOutput(prediction.Output, manifest, info)
	if outputErr != nil {
		return nil, outputErr
	}
	result := &CreateImageResponse{ImageURL: imageURL}
	if params.Width != nil {
		result.Width = *params.Width
	}
	if params.Height != nil {
		result.Height = *params.Height
	}
	return result, nil
}

func replicateHeaders(
	ctx context.Context,
	cfg *imageOverrideConfig,
	contentType string,
	preferWait bool,
) http.Header {
	headers := cfg.requestHeaders(ctx, contentType)
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", lobeUserAgent)
	}
	if preferWait && headers.Get("Prefer") == "" {
		headers.Set("Prefer", "wait")
	}
	return headers
}

func replicateFallbackDataURI(payload []byte) string {
	return "data:application/octet-stream;base64," +
		base64.StdEncoding.EncodeToString(payload)
}

func (g *ImageGenerator) storeReplicateLocalImage(
	ctx context.Context,
	cfg *imageOverrideConfig,
	info runtimeErrorInfo,
	payload []byte,
) (string, *Error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	filename := fmt.Sprintf("buffer_%d", time.Now().UnixMilli())
	contentHeader := make(textproto.MIMEHeader)
	contentHeader.Set(
		"Content-Disposition",
		fmt.Sprintf(`form-data; name="content"; filename=%q`, filename),
	)
	contentHeader.Set("Content-Type", "application/octet-stream")
	part, err := writer.CreatePart(contentHeader)
	if err != nil {
		return "", info.err(ErrorKindInvalidInput, "failed to encode replicate file upload", err)
	}
	if _, err := part.Write(payload); err != nil {
		return "", info.err(ErrorKindInvalidInput, "failed to encode replicate file upload", err)
	}
	metadataHeader := make(textproto.MIMEHeader)
	metadataHeader.Set(
		"Content-Disposition",
		`form-data; name="metadata"; filename="blob"`,
	)
	metadataHeader.Set("Content-Type", "application/json")
	metadataPart, err := writer.CreatePart(metadataHeader)
	if err != nil {
		return "", info.err(ErrorKindInvalidInput, "failed to encode replicate file upload", err)
	}
	if _, err := metadataPart.Write([]byte("{}")); err != nil {
		return "", info.err(ErrorKindInvalidInput, "failed to encode replicate file upload", err)
	}
	if err := writer.Close(); err != nil {
		return "", info.err(ErrorKindInvalidInput, "failed to encode replicate file upload", err)
	}
	contentType := writer.FormDataContentType()
	headers := replicateHeaders(ctx, cfg, contentType, false)
	response, reqErr := g.executeImageOverrideRequest(
		ctx,
		"POST",
		imageOverrideURL(cfg.baseURL, "files"),
		buffer.Bytes(),
		headers,
		info,
	)
	if reqErr != nil {
		if reqErr.Kind == ErrorKindCanceled || reqErr.Kind == ErrorKindSSRFBlocked {
			return "", reqErr
		}
		return replicateFallbackDataURI(payload), nil
	}
	status, header, responseBody, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil {
		if readErr.Kind == ErrorKindCanceled || readErr.Kind == ErrorKindSSRFBlocked {
			return "", readErr
		}
		return replicateFallbackDataURI(payload), nil
	}
	if status >= 400 && status < 500 {
		return "", replicateHTTPError(
			cfg.resolution.Manifest,
			cfg.resolution,
			info,
			status,
			header,
			responseBody,
		)
	}
	if status < 200 || status >= 300 {
		return replicateFallbackDataURI(payload), nil
	}
	var uploaded struct {
		URLs struct {
			Get string `json:"get"`
		} `json:"urls"`
	}
	if err := json.Unmarshal(responseBody, &uploaded); err != nil || uploaded.URLs.Get == "" {
		return replicateFallbackDataURI(payload), nil
	}
	return uploaded.URLs.Get, nil
}

type replicatePrediction struct {
	ID     string          `json:"id"`
	Status string          `json:"status"`
	Error  string          `json:"error"`
	Output json.RawMessage `json:"output"`
}

func parseReplicatePrediction(
	payload []byte,
	header http.Header,
	info runtimeErrorInfo,
) (*replicatePrediction, *Error) {
	var prediction replicatePrediction
	if err := json.Unmarshal(payload, &prediction); err != nil {
		out := info.err(
			ErrorKindImageResponseInvalid,
			"Replicate returned an invalid prediction response",
			nil,
		)
		out.ErrorType = providers.ErrorProviderBiz
		out.Body = append([]byte(nil), payload...)
		out.RequestID = imageOverrideRequestID(header)
		return nil, out
	}
	return &prediction, nil
}

func replicateValidPredictionID(id string) bool {
	return id != "" &&
		id != "." &&
		id != ".." &&
		!strings.ContainsAny(id, "/\\?#")
}

func (g *ImageGenerator) pollReplicatePrediction(
	ctx context.Context,
	cfg *imageOverrideConfig,
	info runtimeErrorInfo,
	predictionID string,
) (*replicatePrediction, *Error) {
	for {
		prediction, err := g.fetchReplicatePrediction(ctx, cfg, info, predictionID)
		if err != nil {
			return nil, err
		}
		switch prediction.Status {
		case "succeeded", "failed", "canceled":
			return prediction, nil
		}
		timer := time.NewTimer(replicatePollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, canceledRequestError(info, ctx.Err())
		case <-timer.C:
		}
	}
}

func (g *ImageGenerator) fetchReplicatePrediction(
	ctx context.Context,
	cfg *imageOverrideConfig,
	info runtimeErrorInfo,
	predictionID string,
) (*replicatePrediction, *Error) {
	endpoint := imageOverrideURL(cfg.baseURL, "predictions/"+url.PathEscape(predictionID))
	headers := replicateHeaders(ctx, cfg, "application/json", false)
	response, reqErr := g.executeImageOverrideRequest(ctx, "GET", endpoint, nil, headers, info)
	if reqErr != nil {
		return nil, reqErr
	}
	status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		return nil, replicateHTTPError(
			cfg.resolution.Manifest,
			cfg.resolution,
			info,
			status,
			header,
			payload,
		)
	}
	return parseReplicatePrediction(payload, header, info)
}

func parseReplicateOutput(
	output json.RawMessage,
	manifest providers.Provider,
	info runtimeErrorInfo,
) (string, *Error) {
	raw := bytes.TrimSpace(output)
	if len(raw) == 0 {
		return "", replicateThrownError(
			manifest,
			info,
			ErrorKindImageResponseInvalid,
			"Unexpected output format from Replicate: undefined",
		)
	}
	switch raw[0] {
	case '[':
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return "", replicateThrownError(
				manifest,
				info,
				ErrorKindImageResponseInvalid,
				"Unexpected output format from Replicate: array",
			)
		}
		if len(items) == 0 {
			return "", replicateThrownError(
				manifest,
				info,
				ErrorKindImageResponseInvalid,
				"Replicate returned empty array",
			)
		}
		first := bytes.TrimSpace(items[0])
		if len(first) == 0 || first[0] != '"' {
			return "", replicateThrownError(
				manifest,
				info,
				ErrorKindImageResponseInvalid,
				fmt.Sprintf(
					"Expected URL string, got %s: %s",
					replicateJSONType(first),
					replicateJSONDisplay(first),
				),
			)
		}
		var imageURL string
		if err := json.Unmarshal(first, &imageURL); err != nil {
			return "", replicateThrownError(
				manifest,
				info,
				ErrorKindImageResponseInvalid,
				"Replicate returned an invalid image URL",
			)
		}
		return imageURL, nil
	case '"':
		var imageURL string
		if err := json.Unmarshal(raw, &imageURL); err != nil {
			return "", replicateThrownError(
				manifest,
				info,
				ErrorKindImageResponseInvalid,
				"Replicate returned an invalid image URL",
			)
		}
		return imageURL, nil
	default:
		return "", replicateThrownError(
			manifest,
			info,
			ErrorKindImageResponseInvalid,
			"Unexpected output format from Replicate: "+replicateJSONType(raw),
		)
	}
}

func replicateJSONType(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "undefined"
	}
	switch trimmed[0] {
	case '"':
		return "string"
	case 't', 'f':
		return "boolean"
	case 'n':
		return "object"
	case '{', '[':
		return "object"
	default:
		return "number"
	}
}

func replicateJSONDisplay(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "undefined"
	}
	if trimmed[0] == '"' {
		var text string
		if json.Unmarshal(trimmed, &text) == nil {
			return text
		}
	}
	return string(trimmed)
}

func replicateThrownError(
	manifest providers.Provider,
	info runtimeErrorInfo,
	kind ErrorKind,
	message string,
) *Error {
	errorType := imageOverrideErrorType(
		manifest,
		0,
		"",
		"",
		message,
		providers.ErrorProviderBiz,
	)
	return newImageOverrideError(
		info,
		kind,
		errorType,
		message,
		0,
		"",
		"",
		"",
		nil,
	)
}

func replicateHTTPError(
	manifest providers.Provider,
	resolution *Resolution,
	info runtimeErrorInfo,
	status int,
	header http.Header,
	payload []byte,
) *Error {
	detail := extractGenericErrorMessage(payload)
	if detail == "" {
		detail = strings.TrimSpace(string(payload))
	}
	if detail == "" {
		detail = httpStatusMessage(status)
	}
	message := fmt.Sprintf("Replicate API error (%d): %s", status, detail)
	code, upstreamType := extractGenericErrorCodeType(payload)
	mappingText := message + " " + string(payload)
	errorType := imageOverrideErrorType(
		manifest,
		status,
		code,
		upstreamType,
		mappingText,
		providers.ErrorProviderBiz,
	)
	return newImageOverrideError(
		info,
		ErrorKindUpstreamHTTP,
		errorType,
		message,
		status,
		code,
		upstreamType,
		imageOverrideRequestID(header),
		payload,
	)
}
