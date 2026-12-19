package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type siliconCloudImageResponse struct {
	Images []struct {
		URL string `json:"url"`
	} `json:"images"`
	Seed    *int64 `json:"seed"`
	Timings *struct {
		Inference *float64 `json:"inference"`
	} `json:"timings"`
}

var siliconCloudParamMap = map[string]string{
	"negativePrompt": "negative_prompt",
	"size":           "image_size",
	"n":              "batch_size",
	"steps":          "num_inference_steps",
}

func (g *ImageGenerator) createSiliconCloudImage(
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
		"model":  requestModel,
		"prompt": params.Prompt,
	}
	budget := &referenceBudget{limits: g.limits}
	raw := imageParamsRawMap(params)
	for key, value := range raw {
		if key == "prompt" || key == "imageUrl" || key == "imageUrls" {
			continue
		}
		if value == nil {
			continue
		}
		if key == "cfg" {
			if strings.Contains(strings.ToLower(requestModel), "kolors") {
				body["guidance_scale"] = value
			} else {
				body["cfg"] = value
			}
			continue
		}
		mapped := key
		if alias, ok := siliconCloudParamMap[key]; ok {
			mapped = alias
		}
		body[mapped] = value
	}
	if params.ImageURL != nil {
		dataURI, refErr := imageReferenceDataURI(ctx, *params.ImageURL, g.limits, budget, g.ssrfClient)
		if refErr != nil {
			return nil, wrapImageReferenceError(info, refErr)
		}
		body["image"] = dataURI
	}
	if len(params.ImageURLs) > 0 {
		dataURI, refErr := imageReferenceDataURI(ctx, params.ImageURLs[0], g.limits, budget, g.ssrfClient)
		if refErr != nil {
			return nil, wrapImageReferenceError(info, refErr)
		}
		body["image"] = dataURI
		if requestModel == "Qwen/Qwen-Image-Edit-2509" {
			if len(params.ImageURLs) > 1 {
				value, secondErr := imageReferenceDataURI(ctx, params.ImageURLs[1], g.limits, budget, g.ssrfClient)
				if secondErr != nil {
					return nil, wrapImageReferenceError(info, secondErr)
				}
				body["image2"] = value
			}
			if len(params.ImageURLs) > 2 {
				value, thirdErr := imageReferenceDataURI(ctx, params.ImageURLs[2], g.limits, budget, g.ssrfClient)
				if thirdErr != nil {
					return nil, wrapImageReferenceError(info, thirdErr)
				}
				body["image3"] = value
			}
		}
	}

	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	endpoint := imageOverrideURL(cfg.baseURL, "images/generations")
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

	var parsed siliconCloudImageResponse
	parseOK := json.Unmarshal(payload, &parsed) == nil
	if status < 200 || status >= 300 {
		message := httpStatusMessage(status)
		code := ""
		upstreamType := ""
		if parseOK {
			if msg := extractGenericErrorMessage(payload); msg != "" {
				message = msg
			}
			code, upstreamType = extractGenericErrorCodeType(payload)
		}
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
			fmt.Sprintf("SiliconCloud API error (%d): %s", status, message),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			payload,
		)
	}
	if !parseOK || len(parsed.Images) == 0 || parsed.Images[0].URL == "" {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"No images generated",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	return &CreateImageResponse{ImageURL: parsed.Images[0].URL}, nil
}

func httpStatusMessage(status int) string {
	if text := statusText(status); text != "" {
		return text
	}
	return fmt.Sprintf("HTTP %d", status)
}

func statusText(status int) string {
	switch status {
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 429:
		return "Too Many Requests"
	case 500:
		return "Internal Server Error"
	case 502:
		return "Bad Gateway"
	case 503:
		return "Service Unavailable"
	case 504:
		return "Gateway Timeout"
	default:
		return ""
	}
}

// extractGenericErrorMessage pulls a human message from common provider error
// envelopes: {error:{message}}, {error:"..."}, {message:"..."}, {detail:[{msg}]}.
func extractGenericErrorMessage(body []byte) string {
	var envelope struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return ""
	}
	if len(envelope.Error) > 0 {
		var text string
		if json.Unmarshal(envelope.Error, &text) == nil && text != "" {
			return text
		}
		var nested struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(envelope.Error, &nested) == nil && nested.Message != "" {
			return nested.Message
		}
	}
	if envelope.Message != "" {
		return envelope.Message
	}
	var details []struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(envelope.Detail, &details) == nil && len(details) > 0 && details[0].Msg != "" {
		return details[0].Msg
	}
	return ""
}

func extractGenericErrorCodeType(body []byte) (string, string) {
	var envelope struct {
		Error   json.RawMessage `json:"error"`
		Code    json.RawMessage `json:"code"`
		Type    string          `json:"type"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return "", ""
	}
	code := rawScalarString(envelope.Code)
	upstreamType := envelope.Type
	if len(envelope.Error) > 0 {
		var nested struct {
			Code json.RawMessage `json:"code"`
			Type string          `json:"type"`
		}
		if json.Unmarshal(envelope.Error, &nested) == nil {
			if nestedCode := rawScalarString(nested.Code); nestedCode != "" {
				code = nestedCode
			}
			if nested.Type != "" {
				upstreamType = nested.Type
			}
		}
	}
	return code, upstreamType
}

func rawScalarString(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return trimmed
}
