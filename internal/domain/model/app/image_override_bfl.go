package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

var bflEndpoints = map[string]string{
	"flux-dev":           "/v1/flux-dev",
	"flux-kontext-max":   "/v1/flux-kontext-max",
	"flux-kontext-pro":   "/v1/flux-kontext-pro",
	"flux-pro":           "/v1/flux-pro",
	"flux-pro-1.1":       "/v1/flux-pro-1.1",
	"flux-pro-1.1-ultra": "/v1/flux-pro-1.1-ultra",
}

type bflAsyncResponse struct {
	ID         string `json:"id"`
	PollingURL string `json:"polling_url"`
}

type bflResultResponse struct {
	ID      string          `json:"id"`
	Status  string          `json:"status"`
	Details json.RawMessage `json:"details"`
	Result  json.RawMessage `json:"result"`
}

func (g *ImageGenerator) createBFLImage(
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
	endpoint, supported := bflEndpoints[requestModel]
	if !supported {
		out := info.err(
			ErrorKindInvalidInput,
			fmt.Sprintf("Unsupported BFL model: %s", requestModel),
			nil,
		)
		out.ErrorType = providers.ErrorModelNotFound
		return nil, out
	}

	raw := imageParamsRawMap(params)
	userPayload := make(map[string]any, len(raw))
	for key, value := range raw {
		mapped := key
		switch key {
		case "aspectRatio":
			mapped = "aspect_ratio"
		case "cfg":
			mapped = "guidance"
		}
		userPayload[mapped] = value
	}
	budget := &referenceBudget{limits: g.limits}
	if len(params.ImageURLs) > 0 {
		limit := len(params.ImageURLs)
		if limit > 4 {
			limit = 4
		}
		for index := 0; index < limit; index++ {
			encoded, refErr := imageReferenceRawBase64(
				ctx,
				params.ImageURLs[index],
				g.limits,
				budget,
				g.ssrfClient,
			)
			if refErr != nil {
				return nil, wrapImageReferenceError(info, refErr)
			}
			field := fmt.Sprintf("input_image_%d", index+1)
			if index == 0 {
				field = "input_image"
			}
			userPayload[field] = encoded
		}
		delete(userPayload, "imageUrls")
	}
	if params.ImageURL != nil && *params.ImageURL != "" {
		encoded, refErr := imageReferenceRawBase64(
			ctx,
			*params.ImageURL,
			g.limits,
			budget,
			g.ssrfClient,
		)
		if refErr != nil {
			return nil, wrapImageReferenceError(info, refErr)
		}
		userPayload["image_prompt"] = encoded
		delete(userPayload, "imageUrl")
	}

	payload := map[string]any{
		"output_format":    "png",
		"safety_tolerance": 6,
	}
	if strings.Contains(requestModel, "ultra") {
		payload["raw"] = true
	}
	for key, value := range userPayload {
		payload[key] = value
	}

	encoded, encodeErr := json.Marshal(payload)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	submitURL := imageOverrideURL(cfg.baseURL, endpoint)
	response, reqErr := g.executeImageOverrideRequest(
		ctx,
		"POST",
		submitURL,
		encoded,
		cfg.requestHeaders(ctx, "application/json"),
		info,
	)
	if reqErr != nil {
		return nil, reqErr
	}
	status, header, responseBody, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		message := extractGenericErrorMessage(responseBody)
		if message == "" {
			message = httpStatusMessage(status)
		}
		code, upstreamType := extractGenericErrorCodeType(responseBody)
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
			fmt.Sprintf("BFL API error (%d): %s", status, message),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			responseBody,
		)
	}
	var submitted bflAsyncResponse
	if err := json.Unmarshal(responseBody, &submitted); err != nil || submitted.PollingURL == "" {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"BFL task response missing polling_url",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			responseBody,
		)
	}

	config := g.imagePollingConfig()
	return g.runImagePolling(ctx, info, config, func(ctx context.Context) (imagePollOutcome, *Error) {
		pollHeaders := cfg.requestHeaders(ctx, "")
		if pollHeaders.Get("Accept") == "" {
			pollHeaders.Set("Accept", "application/json")
		}
		response, reqErr := g.executeImageOverrideRequest(
			ctx,
			"GET",
			submitted.PollingURL,
			nil,
			pollHeaders,
			info,
		)
		if reqErr != nil {
			return imagePollOutcome{}, reqErr
		}
		status, header, body, readErr := g.readImageOverrideResponse(ctx, response, info)
		if readErr != nil {
			return imagePollOutcome{}, readErr
		}
		if status < 200 || status >= 300 {
			message := extractGenericErrorMessage(body)
			if message == "" {
				message = httpStatusMessage(status)
			}
			code, upstreamType := extractGenericErrorCodeType(body)
			return imagePollOutcome{}, newImageOverrideError(
				info,
				ErrorKindUpstreamHTTP,
				imageOverrideErrorType(
					manifest,
					status,
					code,
					upstreamType,
					message,
					providers.ErrorProviderBiz,
				),
				fmt.Sprintf("Failed to query task status (%d): %s", status, message),
				status,
				code,
				upstreamType,
				imageOverrideRequestID(header),
				body,
			)
		}
		var task bflResultResponse
		if err := json.Unmarshal(body, &task); err != nil {
			return imagePollOutcome{}, newImageOverrideError(
				info,
				ErrorKindImageResponseInvalid,
				providers.ErrorProviderBiz,
				"Failed to decode BFL task status",
				0,
				"",
				"",
				imageOverrideRequestID(header),
				body,
			)
		}
		switch task.Status {
		case "Ready":
			var result struct {
				Sample string `json:"sample"`
			}
			if len(task.Result) > 0 {
				_ = json.Unmarshal(task.Result, &result)
			}
			if result.Sample == "" {
				return imagePollOutcome{
					Status: "failed",
					Err: newImageOverrideError(
						info,
						ErrorKindUpstreamBiz,
						providers.ErrorProviderBiz,
						"Task succeeded but no image generated",
						0,
						"",
						"",
						imageOverrideRequestID(header),
						body,
					),
				}, nil
			}
			return imagePollOutcome{
				Status: "success",
				Result: &CreateImageResponse{ImageURL: result.Sample},
			}, nil
		case "Error", "Content Moderated", "Request Moderated":
			message := "Image generation failed with status: " + task.Status
			if details := bytes.TrimSpace(task.Details); len(details) > 0 && !bytes.Equal(details, []byte("null")) {
				message += " - Details: " + string(details)
			} else if result := bytes.TrimSpace(task.Result); len(result) > 0 && !bytes.Equal(result, []byte("null")) {
				message += " - Result: " + string(result)
			}
			return imagePollOutcome{
				Status: "failed",
				Err: newImageOverrideError(
					info,
					ErrorKindUpstreamBiz,
					providers.ErrorProviderBiz,
					message,
					0,
					"",
					task.Status,
					imageOverrideRequestID(header),
					body,
				),
			}, nil
		case "Task not found":
			return imagePollOutcome{
				Status: "failed",
				Err: newImageOverrideError(
					info,
					ErrorKindUpstreamBiz,
					providers.ErrorProviderBiz,
					"Task not found - may have expired",
					0,
					"",
					"",
					imageOverrideRequestID(header),
					body,
				),
			}, nil
		default:
			return imagePollOutcome{Status: "pending"}, nil
		}
	})
}
