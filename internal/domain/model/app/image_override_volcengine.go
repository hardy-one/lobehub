package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// lobeUserAgent matches the frozen baseline @lobechat/const LOBE_USER_AGENT
// (`lobehub/<package.json version>` at baseline commit).
const lobeUserAgent = "lobehub/2.3.9"

var volcengineSizePattern = regexp.MustCompile(`^(\d+)x(\d+)$`)

type volcengineImageResponse struct {
	Data []json.RawMessage `json:"data"`
}

type volcengineImageItem struct {
	B64JSON string `json:"b64_json"`
	URL     string `json:"url"`
	Size    string `json:"size"`
}

func (g *ImageGenerator) createVolcengineImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	cfg, err := g.setupImageOverride(ctx, span, req, manifest, &info, secrets, nil)
	if err != nil {
		return nil, err
	}
	params := req.Params
	requestModel := imageOverrideRequestModel(g, req)

	raw := imageParamsRawMap(params)
	userInput := make(map[string]any, len(raw))
	for key, value := range raw {
		switch key {
		case "imageUrl", "imageUrls", "cfg":
			continue
		default:
			userInput[key] = value
		}
	}
	if params.CFG != nil {
		userInput["guidance_scale"] = *params.CFG
	}
	if params.ImageURL != nil {
		userInput["image"] = *params.ImageURL
	}
	if params.ImageURLs != nil {
		userInput["image"] = append([]string(nil), params.ImageURLs...)
	}

	if size, ok := userInput["size"].(string); ok && size != "" {
		delete(userInput, "height")
		delete(userInput, "width")
	} else {
		height, hasHeight := userInput["height"]
		width, hasWidth := userInput["width"]
		if hasHeight && hasWidth {
			userInput["size"] = fmt.Sprintf("%vx%v", width, height)
			delete(userInput, "height")
			delete(userInput, "width")
		}
	}

	hasImageInput := false
	if value, exists := userInput["image"]; exists && value != nil {
		switch typed := value.(type) {
		case []string:
			hasImageInput = len(typed) > 0
		default:
			hasImageInput = true
		}
	}
	if !hasImageInput {
		delete(userInput, "image")
	}
	delete(userInput, "promptExtend")
	delete(userInput, "webSearch")

	requestOptions := make(map[string]any, len(userInput)+4)
	for key, value := range userInput {
		requestOptions[key] = value
	}
	requestOptions["model"] = requestModel
	if _, exists := requestOptions["watermark"]; !exists {
		requestOptions["watermark"] = false
	}
	if params.WebSearch != nil && *params.WebSearch {
		requestOptions["tools"] = []map[string]string{{"type": "web_search"}}
	}
	if imageAnyTruthy(params.PromptExtend) {
		if mode, ok := params.PromptExtend.(string); !ok || mode != "off" {
			requestOptions["optimize_prompt_options"] = map[string]any{"mode": params.PromptExtend}
		}
	}

	encoded, encodeErr := json.Marshal(requestOptions)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	endpoint := imageOverrideURL(cfg.baseURL, "images/generations")
	headers := cfg.requestHeaders(ctx, "application/json")
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", lobeUserAgent)
	}
	response, reqErr := g.executeImageOverrideRequest(ctx, "POST", endpoint, encoded, headers, info)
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
			message = strings.TrimSpace(string(payload))
		}
		if message == "" {
			message = httpStatusMessage(status)
		}
		code, upstreamType := extractGenericErrorCodeType(payload)
		errorType := imageOverrideErrorType(
			manifest,
			status,
			code,
			upstreamType,
			message,
			providers.ErrorProviderBiz,
		)
		return nil, newImageOverrideError(
			info,
			ErrorKindUpstreamHTTP,
			errorType,
			fmt.Sprintf("Volcengine API error (%d): %s", status, message),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			payload,
		)
	}
	var parsed volcengineImageResponse
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Invalid response: malformed JSON",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	if len(parsed.Data) == 0 {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Invalid response: missing or empty data array",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	firstRaw := bytes.TrimSpace(parsed.Data[0])
	if len(firstRaw) == 0 || bytes.Equal(firstRaw, []byte("null")) {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Invalid response: first data item is null or undefined",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	var item volcengineImageItem
	if err := json.Unmarshal(firstRaw, &item); err != nil {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Invalid response: malformed data item",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	var imageURL string
	switch {
	case item.B64JSON != "":
		imageURL = "data:image/jpeg;base64," + item.B64JSON
	case item.URL != "":
		imageURL = item.URL
	default:
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Invalid response: missing both b64_json and url fields",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	result := &CreateImageResponse{ImageURL: imageURL}
	if matches := volcengineSizePattern.FindStringSubmatch(item.Size); len(matches) == 3 {
		width, _ := strconv.Atoi(matches[1])
		height, _ := strconv.Atoi(matches[2])
		result.Width = width
		result.Height = height
	}
	return result, nil
}
