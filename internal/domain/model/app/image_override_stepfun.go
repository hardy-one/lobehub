package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type stepfunImageResponse struct {
	Created *int64 `json:"created"`
	ID      string `json:"id"`
	Data    []struct {
		B64JSON      string `json:"b64_json"`
		FinishReason string `json:"finish_reason"`
		Seed         *int64 `json:"seed"`
		URL          string `json:"url"`
	} `json:"data"`
}

func (g *ImageGenerator) createStepfunImage(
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
	endpoint := "generations"
	if hasImageURL {
		endpoint = "edits"
	}
	body := map[string]any{
		"model":           requestModel,
		"n":               1,
		"prompt":          params.Prompt,
		"response_format": "url",
	}
	if params.CFG != nil {
		body["cfg_scale"] = *params.CFG
	}
	if params.Seed != nil {
		body["seed"] = *params.Seed
	}
	if params.Size != nil {
		body["size"] = *params.Size
	}
	if params.Steps != nil {
		body["steps"] = *params.Steps
	}
	if requestModel == "step-image-edit-2" {
		body["text_mode"] = true
	}
	if hasImageURL {
		if requestModel == "step-1x-medium" {
			endpoint = "image2image"
			body["source_url"] = *params.ImageURL
			body["source_weight"] = 0.5
		} else {
			body["image"] = *params.ImageURL
		}
	}

	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	url := imageOverrideURL(cfg.baseURL, "images/"+endpoint)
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
		message := strings.TrimSpace(string(payload))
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
			fmt.Sprintf("Stepfun image API error: %d %s %s", status, httpStatusMessage(status), message),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			payload,
		)
	}
	var parsed stepfunImageResponse
	if err := json.Unmarshal(payload, &parsed); err != nil || len(parsed.Data) == 0 {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"No image data returned from Stepfun",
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
			"Unsupported image response format from Stepfun",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	return &CreateImageResponse{ImageURL: parsed.Data[0].URL}, nil
}
