package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type wenxinImageResponse struct {
	Created int64  `json:"created"`
	ID      string `json:"id"`
	Data    []struct {
		URL string `json:"url"`
	} `json:"data"`
}

func (g *ImageGenerator) createWenxinImage(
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

	var images any
	if len(params.ImageURLs) > 0 {
		images = append([]string(nil), params.ImageURLs...)
	} else if params.ImageURL != nil {
		images = *params.ImageURL
	}
	imagesTruthy := false
	switch typed := images.(type) {
	case []string:
		imagesTruthy = len(typed) > 0
	case string:
		imagesTruthy = typed != ""
	}

	var endpoint string
	switch {
	case strings.HasPrefix(requestModel, "musesteamer"):
		endpoint = imageOverrideURL(cfg.baseURL, "musesteamer/images/generations")
	case strings.HasPrefix(requestModel, "ernie-image"):
		endpoint = imageOverrideURL(cfg.baseURL, "ernie-image/images/generations")
	case imagesTruthy:
		endpoint = imageOverrideURL(cfg.baseURL, "images/edits")
	default:
		endpoint = imageOverrideURL(cfg.baseURL, "images/generations")
	}

	body := map[string]any{
		"model":  requestModel,
		"prompt": params.Prompt,
	}
	if images != nil {
		body["image"] = images
	}
	if params.Seed != nil {
		body["seed"] = *params.Seed
	}
	if params.Width != nil && params.Height != nil {
		body["size"] = fmt.Sprintf("%dx%d", *params.Width, *params.Height)
	} else if params.Size != nil {
		body["size"] = *params.Size
	}
	if params.Steps != nil {
		body["steps"] = *params.Steps
	}
	if requestModel == "ernie-irag-edit" {
		body["feature"] = "variation"
	}
	if imageAnyTruthy(params.PromptExtend) {
		body["prompt_extend"] = params.PromptExtend
	}
	if params.Watermark != nil && *params.Watermark {
		body["watermark"] = true
	}

	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	response, reqErr := g.executeImageOverrideRequest(
		ctx,
		"POST",
		endpoint,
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
		message := wenxinErrorMessage(payload)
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
			fmt.Sprintf("Wenxin API error (%d): %s", status, message),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			payload,
		)
	}
	var parsed wenxinImageResponse
	if err := json.Unmarshal(payload, &parsed); err != nil || len(parsed.Data) == 0 {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"No images generated in response",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	if parsed.Data[0].URL == "" {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"No valid image URL in response",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	return &CreateImageResponse{ImageURL: parsed.Data[0].URL}, nil
}

func wenxinErrorMessage(payload []byte) string {
	var envelope struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(payload, &envelope); err == nil && len(envelope.Error) > 0 {
		var text string
		if json.Unmarshal(envelope.Error, &text) == nil {
			return text
		}
		return strings.TrimSpace(string(envelope.Error))
	}
	return extractGenericErrorMessage(payload)
}
