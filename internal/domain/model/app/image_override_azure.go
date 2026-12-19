package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// azureSupportsInputFidelity mirrors supportsImageInputFidelity in
// providers/azureOpenai/index.ts: the gpt-image-1 family (including dated
// snapshots and .5 variants) sets input_fidelity=high on edits.
func azureSupportsInputFidelity(model string) bool {
	return model == "gpt-image-1" ||
		strings.HasPrefix(model, "gpt-image-1-") ||
		strings.HasPrefix(model, "gpt-image-1.")
}

// azureUserInput mirrors `const userInput = { ...params }` in
// providers/azureOpenai/index.ts: every present parameter keeps its baseline
// camelCase key, Extra is applied last, and the Images API extension fields
// map to their snake_case names.
func azureUserInput(params ImageParams) map[string]any {
	userInput := imageParamsRawMap(params)
	if params.ResponseFormat != nil {
		if _, overridden := params.Extra["response_format"]; !overridden {
			userInput["response_format"] = *params.ResponseFormat
		}
	}
	if params.InputFidelity != nil {
		if _, overridden := params.Extra["input_fidelity"]; !overridden {
			userInput["input_fidelity"] = *params.InputFidelity
		}
	}
	return userInput
}

func (g *ImageGenerator) createAzureImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	var normalizeErr error
	cfg, err := g.setupImageOverride(
		ctx,
		span,
		req,
		manifest,
		&info,
		secrets,
		func(raw string) string {
			normalized, parseErr := normalizeAzureBaseURL(raw)
			if parseErr != nil {
				normalizeErr = parseErr
				return raw
			}
			return normalized
		},
	)
	if normalizeErr != nil {
		return nil, info.err(
			ErrorKindInvalidInput,
			"resolved base URL is not a valid http(s) URL",
			nil,
		)
	}
	if err != nil {
		return nil, err
	}

	params := req.Params
	routingModel := strings.TrimSpace(req.Model)
	requestModel := imageOverrideRequestModel(g, req)
	userInput := azureUserInput(params)

	// Azure's createImage converts imageUrl/imageUrls into OpenAI File
	// objects before deciding whether the request is an edit. The files are
	// never serialized into the generate JSON path.
	hasImageUrlsInput := len(params.ImageURLs) > 0
	_, explicitImage := userInput["image"]
	hasSingleImageURLInput := params.ImageURL != nil &&
		*params.ImageURL != "" &&
		(!explicitImage || !imageAnyTruthy(userInput["image"]))

	var files []*referenceImage
	if hasImageUrlsInput || hasSingleImageURLInput {
		budget := &referenceBudget{limits: g.limits}
		if hasImageUrlsInput {
			if len(params.ImageURLs) > g.limits.MaxImages {
				return nil, info.err(
					ErrorKindInvalidInput,
					fmt.Sprintf(
						"too many reference images: %d exceeds limit %d",
						len(params.ImageURLs),
						g.limits.MaxImages,
					),
					nil,
				)
			}
			for _, raw := range params.ImageURLs {
				image, refErr := resolveReferenceImage(ctx, raw, g.limits, budget, g.ssrfClient)
				if refErr != nil {
					return nil, wrapImageReferenceError(info, refErr)
				}
				files = append(files, image)
			}
		} else {
			image, refErr := resolveReferenceImage(
				ctx,
				*params.ImageURL,
				g.limits,
				budget,
				g.ssrfClient,
			)
			if refErr != nil {
				return nil, wrapImageReferenceError(info, refErr)
			}
			files = append(files, image)
		}
	}
	delete(userInput, "imageUrls")
	delete(userInput, "imageUrl")
	isImageEdit := len(files) > 0 || (explicitImage && imageAnyTruthy(userInput["image"]))

	if size, ok := userInput["size"].(string); ok && size == "auto" {
		delete(userInput, "size")
	}
	if applyErr := applyImageOutputParams(userInput, isImageEdit); applyErr != nil {
		return nil, info.err(ErrorKindInvalidInput, applyErr.Error(), nil)
	}
	requestedOutputFormat, _ := userInput["output_format"].(string)

	shouldUseInputFidelity := isImageEdit && azureSupportsInputFidelity(routingModel)
	options := make(map[string]any, len(userInput)+3)
	options["model"] = requestModel
	options["n"] = 1
	if shouldUseInputFidelity {
		options["input_fidelity"] = "high"
	}
	for key, value := range userInput {
		options[key] = value
	}
	if !isImageEdit {
		delete(options, "image")
	}

	var (
		endpoint    string
		contentType string
		body        []byte
	)
	if isImageEdit {
		delete(options, "image")
		multipartBody, multipartType, encodeErr := buildMultipartImageBody(options, files)
		if encodeErr != nil {
			return nil, info.err(
				ErrorKindInvalidInput,
				"failed to encode image edit request",
				encodeErr,
			)
		}
		endpoint = imageOverrideURL(cfg.baseURL, "images/edits")
		contentType = multipartType
		body = multipartBody
	} else {
		encoded, encodeErr := json.Marshal(options)
		if encodeErr != nil {
			return nil, info.err(
				ErrorKindInvalidInput,
				"failed to encode image generation request",
				encodeErr,
			)
		}
		endpoint = imageOverrideURL(cfg.baseURL, "images/generations")
		contentType = "application/json"
		body = encoded
	}

	headers := cfg.requestHeaders(ctx, contentType)
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", lobeUserAgent)
	}
	response, reqErr := g.executeImageOverrideRequest(ctx, "POST", endpoint, body, headers, info)
	if reqErr != nil {
		return nil, reqErr
	}
	status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		protoErr := decodeSpeechHTTPError(status, header, payload)
		return nil, mapProviderUpstreamError(
			manifest,
			cfg.resolution,
			info,
			protoErr,
			ErrorKindUpstreamHTTP,
		)
	}
	return parseAzureImageResponse(payload, requestedOutputFormat, header, info)
}

func parseAzureImageResponse(
	payload []byte,
	requestedOutputFormat string,
	header http.Header,
	info runtimeErrorInfo,
) (*CreateImageResponse, *Error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			"Invalid image response: missing or empty data array",
			nil,
		)
	}
	var envelope struct {
		Data         json.RawMessage `json:"data"`
		OutputFormat string          `json:"output_format"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			"Invalid image response: malformed JSON",
			nil,
		)
	}
	rawData := bytes.TrimSpace(envelope.Data)
	if len(rawData) == 0 || bytes.Equal(rawData, []byte("null")) || rawData[0] != '[' {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			fmt.Sprintf(
				"Invalid image response: missing or empty data array. Response: %s",
				string(trimmed),
			),
			nil,
		)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawData, &items); err != nil || len(items) == 0 {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			fmt.Sprintf(
				"Invalid image response: missing or empty data array. Response: %s",
				string(trimmed),
			),
			nil,
		)
	}
	firstRaw := bytes.TrimSpace(items[0])
	if len(firstRaw) == 0 || bytes.Equal(firstRaw, []byte("null")) {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			"Invalid image response: first data item is null or undefined",
			nil,
		)
	}
	if firstRaw[0] != '{' {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			"Invalid image response: malformed data item",
			nil,
		)
	}
	var item struct {
		B64JSON string `json:"b64_json"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal(firstRaw, &item); err != nil {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			"Invalid image response: malformed data item",
			nil,
		)
	}
	if item.B64JSON != "" {
		mimeType := resolveImageOutputMimeType(
			strings.ToLower(envelope.OutputFormat),
			strings.ToLower(requestedOutputFormat),
		)
		return &CreateImageResponse{
			ImageURL: "data:" + mimeType + ";base64," + item.B64JSON,
		}, nil
	}
	if item.URL != "" {
		return &CreateImageResponse{ImageURL: item.URL}, nil
	}
	_ = header
	return nil, info.err(
		ErrorKindImageResponseInvalid,
		"Invalid image response: missing both b64_json and url fields",
		nil,
	)
}
