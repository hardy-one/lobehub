package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

var hunyuanSizeSeparator = regexp.MustCompile(`(?i)x`)

type hunyuanError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Type    string `json:"type"`
}

type hunyuanSubmitResponse struct {
	Error     *hunyuanError `json:"error"`
	ID        string        `json:"id"`
	JobID     string        `json:"job_id"`
	RequestID string        `json:"request_id"`
}

type hunyuanQueryResponse struct {
	Data []struct {
		URL           string `json:"url"`
		RevisedPrompt string `json:"revised_prompt"`
	} `json:"data"`
	Error     *hunyuanError `json:"error"`
	Object    string        `json:"object"`
	RequestID string        `json:"request_id"`
	Status    string        `json:"status"`
}

func isHunyuanLiteModel(model string) bool {
	return strings.Contains(strings.ToLower(model), "hy-image-lite")
}

func (g *ImageGenerator) createHunyuanImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	cfg, err := g.setupImageOverride(ctx, span, req, manifest, &info, secrets, normalizeTrailingSlashes)
	if err != nil {
		return nil, err
	}
	params := req.Params
	requestModel := imageOverrideRequestModel(g, req)
	lite := isHunyuanLiteModel(requestModel)

	resolution := "1024:1024"
	if params.Width != nil && params.Height != nil && *params.Width != 0 && *params.Height != 0 {
		resolution = fmt.Sprintf("%d:%d", *params.Width, *params.Height)
	} else if params.Size != nil && *params.Size != "" {
		resolution = hunyuanSizeSeparator.ReplaceAllString(*params.Size, ":")
	}
	body := map[string]any{
		"model":      requestModel,
		"prompt":     params.Prompt,
		"resolution": resolution,
	}
	if len(params.ImageURLs) > 0 {
		body["images"] = append([]string(nil), params.ImageURLs...)
	} else if params.ImageURL != nil && *params.ImageURL != "" {
		body["images"] = []string{*params.ImageURL}
	}
	if imageAnyTruthy(params.PromptExtend) {
		revise := 0
		if enabled, ok := params.PromptExtend.(bool); ok && enabled {
			revise = 1
		}
		body["revise"] = revise
	}
	if params.Watermark != nil && *params.Watermark {
		body["logo_add"] = 1
	}
	if params.Seed != nil {
		body["seed"] = *params.Seed
	}
	if lite {
		body["rsp_img_type"] = "url"
	}

	submitPath := "api/image/submit"
	errorLabel := "Hunyuan API submit error"
	if lite {
		submitPath = "api/image/lite"
		errorLabel = "Hunyuan API lite submit error"
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	response, reqErr := g.executeImageOverrideRequest(
		ctx,
		"POST",
		imageOverrideURL(cfg.baseURL, submitPath),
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
			fmt.Sprintf("%s (%d): %s", errorLabel, status, message),
			status,
			code,
			upstreamType,
			imageOverrideRequestID(header),
			payload,
		)
	}

	if lite {
		var parsed hunyuanQueryResponse
		if err := json.Unmarshal(payload, &parsed); err != nil {
			return nil, newImageOverrideError(
				info,
				ErrorKindImageResponseInvalid,
				providers.ErrorProviderBiz,
				"Hunyuan lite response is invalid",
				0,
				"",
				"",
				imageOverrideRequestID(header),
				payload,
			)
		}
		if parsed.Error != nil && parsed.Error.Message != "" {
			return nil, hunyuanBizError(info, parsed.Error, header, payload)
		}
		if len(parsed.Data) == 0 {
			return nil, newImageOverrideError(
				info,
				ErrorKindImageResponseInvalid,
				providers.ErrorProviderBiz,
				"Lite image task returned no images",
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
				"No valid image URL in lite response",
				0,
				"",
				"",
				imageOverrideRequestID(header),
				payload,
			)
		}
		return &CreateImageResponse{ImageURL: parsed.Data[0].URL}, nil
	}

	var submitted hunyuanSubmitResponse
	if err := json.Unmarshal(payload, &submitted); err != nil {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			"Hunyuan submit response is invalid",
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	if submitted.Error != nil && submitted.Error.Message != "" {
		return nil, hunyuanBizError(info, submitted.Error, header, payload)
	}
	jobID := submitted.ID
	if jobID == "" {
		jobID = submitted.JobID
	}
	if jobID == "" {
		return nil, newImageOverrideError(
			info,
			ErrorKindImageResponseInvalid,
			providers.ErrorProviderBiz,
			fmt.Sprintf(
				"No job id returned from submit endpoint. Response: %s",
				strings.TrimSpace(string(payload)),
			),
			0,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}

	config := withPollingOverrides(g.imagePollingConfig(), 5, 60, 0)
	return g.runImagePolling(ctx, info, config, func(ctx context.Context) (imagePollOutcome, *Error) {
		queryBody, _ := json.Marshal(map[string]any{"model": requestModel, "id": jobID})
		response, reqErr := g.executeImageOverrideRequest(
			ctx,
			"POST",
			imageOverrideURL(cfg.baseURL, "api/image/query"),
			queryBody,
			cfg.requestHeaders(ctx, "application/json"),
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
				message = strings.TrimSpace(string(body))
			}
			if message == "" {
				message = httpStatusMessage(status)
			}
			return imagePollOutcome{}, newImageOverrideError(
				info,
				ErrorKindUpstreamHTTP,
				imageOverrideErrorType(manifest, status, "", "", message, providers.ErrorProviderBiz),
				fmt.Sprintf("Hunyuan API query error (%d): %s", status, message),
				status,
				"",
				"",
				imageOverrideRequestID(header),
				body,
			)
		}
		var queried hunyuanQueryResponse
		if err := json.Unmarshal(body, &queried); err != nil {
			return imagePollOutcome{}, newImageOverrideError(
				info,
				ErrorKindImageResponseInvalid,
				providers.ErrorProviderBiz,
				"Hunyuan query response is invalid",
				0,
				"",
				"",
				imageOverrideRequestID(header),
				body,
			)
		}
		if queried.Error != nil && queried.Error.Message != "" {
			return imagePollOutcome{
				Status: "failed",
				Err:    hunyuanBizError(info, queried.Error, header, body),
			}, nil
		}
		switch queried.Status {
		case "":
			return imagePollOutcome{
				Status: "failed",
				Err: newImageOverrideError(
					info,
					ErrorKindImageResponseInvalid,
					providers.ErrorProviderBiz,
					"Invalid query response: missing status",
					0,
					"",
					"",
					imageOverrideRequestID(header),
					body,
				),
			}, nil
		case "completed":
			if len(queried.Data) == 0 {
				return imagePollOutcome{
					Status: "failed",
					Err: newImageOverrideError(
						info,
						ErrorKindImageResponseInvalid,
						providers.ErrorProviderBiz,
						"Task completed but no images generated",
						0,
						"",
						"",
						imageOverrideRequestID(header),
						body,
					),
				}, nil
			}
			if queried.Data[0].URL == "" {
				return imagePollOutcome{
					Status: "failed",
					Err: newImageOverrideError(
						info,
						ErrorKindImageResponseInvalid,
						providers.ErrorProviderBiz,
						"No valid image URL in response",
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
				Result: &CreateImageResponse{ImageURL: queried.Data[0].URL},
			}, nil
		case "failed":
			return imagePollOutcome{
				Status: "failed",
				Err: newImageOverrideError(
					info,
					ErrorKindUpstreamBiz,
					providers.ErrorProviderBiz,
					"Task failed",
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

func hunyuanBizError(
	info runtimeErrorInfo,
	err *hunyuanError,
	header http.Header,
	payload []byte,
) *Error {
	message := "Hunyuan API error: " + err.Message
	out := newImageOverrideError(
		info,
		ErrorKindUpstreamBiz,
		providers.ErrorProviderBiz,
		message,
		0,
		err.Code,
		err.Type,
		imageOverrideRequestID(header),
		payload,
	)
	return out
}
