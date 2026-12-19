package app

import (
	"context"
	"encoding/json"
	"fmt"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type xaiImageResponse struct {
	Data []struct {
		B64JSON       *string `json:"b64_json"`
		RevisedPrompt string  `json:"revised_prompt"`
		URL           *string `json:"url"`
	} `json:"data"`
}

func (g *ImageGenerator) createXAIImage(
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
	hasImageURL := params.ImageURL != nil && *params.ImageURL != ""
	hasImageURLs := len(params.ImageURLs) > 0
	isEdit := hasImageURL || hasImageURLs
	endpoint := imageOverrideURL(cfg.baseURL, "images/generations")
	if isEdit {
		endpoint = imageOverrideURL(cfg.baseURL, "images/edits")
	}

	body := map[string]any{
		"model":  requestModel,
		"prompt": params.Prompt,
	}
	if !isEdit && params.AspectRatio != nil && *params.AspectRatio != "" {
		body["aspect_ratio"] = *params.AspectRatio
	}
	if params.Resolution != nil && *params.Resolution != "" {
		body["resolution"] = *params.Resolution
	}
	if params.Quality != nil && *params.Quality != "" {
		body["quality"] = *params.Quality
	}
	if isEdit {
		if hasImageURL {
			body["image"] = map[string]string{
				"type": "image_url",
				"url":  *params.ImageURL,
			}
		} else if hasImageURLs {
			images := make([]map[string]string, 0, len(params.ImageURLs))
			for _, raw := range params.ImageURLs {
				images = append(images, map[string]string{
					"type": "image_url",
					"url":  raw,
				})
			}
			body["images"] = images
		}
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
		message := extractGenericErrorMessage(payload)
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
			fmt.Sprintf("XAI API error (%d): %s", status, message),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			payload,
		)
	}
	var parsed xaiImageResponse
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
	if parsed.Data[0].URL == nil || *parsed.Data[0].URL == "" {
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
	return &CreateImageResponse{ImageURL: *parsed.Data[0].URL}, nil
}
