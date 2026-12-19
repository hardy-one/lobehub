package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type miniMaxImageResponse struct {
	BaseResp *struct {
		StatusCode *int   `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
	Data *struct {
		ImageURLs []string `json:"image_urls"`
	} `json:"data"`
	ID string `json:"id"`
}

func (g *ImageGenerator) createMiniMaxImage(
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

	body := map[string]any{
		"model":            requestModel,
		"n":                1,
		"prompt":           params.Prompt,
		"aigc_watermark":   false,
		"prompt_optimizer": false,
	}
	if params.AspectRatio != nil {
		body["aspect_ratio"] = *params.AspectRatio
	}
	if params.Watermark != nil {
		body["aigc_watermark"] = *params.Watermark
	}
	if params.PromptExtend != nil {
		body["prompt_optimizer"] = params.PromptExtend
	}
	if params.Seed != nil {
		body["seed"] = *params.Seed
	}
	if len(params.ImageURLs) > 0 {
		refs := make([]map[string]string, 0, len(params.ImageURLs))
		for _, raw := range params.ImageURLs {
			refs = append(refs, map[string]string{
				"type":       "character",
				"image_file": raw,
			})
		}
		body["subject_reference"] = refs
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	endpoint := imageOverrideURL(cfg.baseURL, "image_generation")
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

	var parsed miniMaxImageResponse
	parseOK := json.Unmarshal(payload, &parsed) == nil
	if status < 200 || status >= 300 {
		statusCode := 0
		statusMessage := httpStatusMessage(status)
		if parseOK && parsed.BaseResp != nil {
			if parsed.BaseResp.StatusCode != nil {
				statusCode = *parsed.BaseResp.StatusCode
			}
			if parsed.BaseResp.StatusMsg != "" {
				statusMessage = parsed.BaseResp.StatusMsg
			}
		}
		if statusMessage == "" {
			statusMessage = strings.TrimSpace(string(payload))
		}
		code := ""
		if statusCode != 0 {
			code = strconv.Itoa(statusCode)
		}
		message := fmt.Sprintf("MiniMax API error (%d): %s", status, statusMessage)
		errorType := imageOverrideErrorType(manifest, status, code, "", message, providers.ErrorProviderBiz)
		return nil, newImageOverrideError(
			info,
			ErrorKindUpstreamHTTP,
			errorType,
			message,
			status,
			code,
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	if !parseOK {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"MiniMax returned an invalid response",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			nil,
		)
	}
	if parsed.BaseResp == nil {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"MiniMax returned an invalid response",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	if parsed.BaseResp.StatusCode == nil || *parsed.BaseResp.StatusCode != 0 {
		statusCode := 0
		if parsed.BaseResp.StatusCode != nil {
			statusCode = *parsed.BaseResp.StatusCode
		}
		statusMessage := parsed.BaseResp.StatusMsg
		if statusMessage == "" {
			statusMessage = strconv.Itoa(statusCode)
		}
		return nil, newImageOverrideError(
			info,
			ErrorKindUpstreamBiz,
			providers.ErrorProviderBiz,
			"MiniMax API error: "+statusMessage,
			0,
			strconv.Itoa(statusCode),
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	if parsed.Data == nil || len(parsed.Data.ImageURLs) == 0 {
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
	imageURL := parsed.Data.ImageURLs[0]
	if imageURL == "" {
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
	return &CreateImageResponse{ImageURL: imageURL}, nil
}
