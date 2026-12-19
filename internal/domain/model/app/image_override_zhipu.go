package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type zhipuImageStatusResponse struct {
	Created *int64 `json:"created"`
	Data    []struct {
		URL string `json:"url"`
	} `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	ID          string `json:"id"`
	ImageResult []struct {
		B64JSON string `json:"b64_json"`
		URL     string `json:"url"`
	} `json:"image_result"`
	RequestID  string `json:"request_id"`
	TaskStatus string `json:"task_status"`
}

func (g *ImageGenerator) createZhipuImage(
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
	routingModel := strings.TrimSpace(req.Model)
	requestModel := imageOverrideRequestModel(g, req)

	body := map[string]any{
		"model":  requestModel,
		"prompt": params.Prompt,
	}
	if params.Resolution != nil && *params.Resolution != "" {
		body["quality"] = *params.Resolution
	}
	if params.Size != nil && *params.Size != "" {
		body["size"] = *params.Size
	} else if params.Width != nil && params.Height != nil {
		body["size"] = fmt.Sprintf("%dx%d", *params.Width, *params.Height)
	}
	watermark := false
	if params.Watermark != nil {
		watermark = *params.Watermark
	}
	body["watermark_enabled"] = watermark

	isSyncModel := strings.HasPrefix(routingModel, "cogview")
	endpoint := imageOverrideURL(cfg.baseURL, "async/images/generations")
	if isSyncModel {
		endpoint = imageOverrideURL(cfg.baseURL, "images/generations")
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
		errorText := strings.TrimSpace(string(payload))
		code, upstreamType := extractGenericErrorCodeType(payload)
		errorType := imageOverrideErrorType(
			manifest,
			status,
			code,
			upstreamType,
			errorText,
			providers.ErrorProviderBiz,
		)
		return nil, newImageOverrideError(
			info,
			ErrorKindUpstreamHTTP,
			errorType,
			fmt.Sprintf("Zhipu image API error: %d %s", status, errorText),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			payload,
		)
	}
	var parsed zhipuImageStatusResponse
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Zhipu image API returned an invalid response",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	if len(parsed.Data) > 0 && parsed.Data[0].URL != "" {
		return &CreateImageResponse{ImageURL: parsed.Data[0].URL}, nil
	}
	if isSyncModel {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Invalid sync response: missing image URL",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	if parsed.ID == "" {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Invalid response: missing task id",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	taskID := parsed.ID
	config := withPollingOverrides(g.imagePollingConfig(), 0, 0, 1)
	return g.runImagePolling(ctx, info, config, func(ctx context.Context) (imagePollOutcome, *Error) {
		statusURL := imageOverrideURL(cfg.baseURL, "async-result/"+taskID)
		response, reqErr := g.executeImageOverrideRequest(
			ctx,
			"GET",
			statusURL,
			nil,
			cfg.requestHeaders(ctx, "application/json"),
			info,
		)
		if reqErr != nil {
			return imagePollOutcome{}, reqErr
		}
		status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
		if readErr != nil {
			return imagePollOutcome{}, readErr
		}
		if status < 200 || status >= 300 {
			errorText := strings.TrimSpace(string(payload))
			return imagePollOutcome{}, newImageOverrideError(
				info,
				ErrorKindUpstreamHTTP,
				imageOverrideErrorType(manifest, status, "", "", errorText, providers.ErrorProviderBiz),
				fmt.Sprintf("Zhipu image status API error: %d %s", status, errorText),
				status,
				"",
				"",
				imageOverrideRequestID(header),
				payload,
			)
		}
		var statusPayload zhipuImageStatusResponse
		if err := json.Unmarshal(payload, &statusPayload); err != nil {
			return imagePollOutcome{}, newImageOverrideError(
				info,
				ErrorKindImageResponseInvalid,
				providers.ErrorProviderBiz,
				"Zhipu image status API returned an invalid response",
				0,
				"",
				"",
				imageOverrideRequestID(header),
				payload,
			)
		}
		switch statusPayload.TaskStatus {
		case "SUCCESS":
			imageURL := ""
			if len(statusPayload.ImageResult) > 0 {
				imageURL = statusPayload.ImageResult[0].URL
			}
			if imageURL == "" {
				return imagePollOutcome{
					Status: "failed",
					Err: newImageOverrideError(
						info,
						ErrorKindImageResponseInvalid,
						providers.ErrorProviderBiz,
						"Task succeeded but no image URL found",
						0,
						"",
						"",
						imageOverrideRequestID(header),
						payload,
					),
				}, nil
			}
			return imagePollOutcome{
				Status: "success",
				Result: &CreateImageResponse{ImageURL: imageURL},
			}, nil
		case "FAIL":
			message := "Image generation failed"
			code := ""
			if statusPayload.Error != nil && statusPayload.Error.Message != "" {
				message = statusPayload.Error.Message
			}
			if statusPayload.Error != nil {
				code = statusPayload.Error.Code
			}
			return imagePollOutcome{
				Status: "failed",
				Err: newImageOverrideError(
					info,
					ErrorKindUpstreamBiz,
					providers.ErrorProviderBiz,
					message,
					0,
					code,
					"",
					imageOverrideRequestID(header),
					payload,
				),
			}, nil
		default:
			return imagePollOutcome{Status: "pending"}, nil
		}
	})
}
