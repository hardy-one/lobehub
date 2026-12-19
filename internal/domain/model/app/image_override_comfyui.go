package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const (
	// comfyUIDefaultBaseURLEnv is the baseline runtime fallback env var
	// (packages/model-runtime/src/providers/comfyui/index.ts:27).
	comfyUIDefaultBaseURLEnv = "COMFYUI_DEFAULT_URL"
	// comfyUIMaxCustomHeaders and comfyUIMaxCustomHeaderBytes bound the
	// ComfyUI customHeader vault so an oversized credential blob cannot
	// exhaust memory or create an unbounded header set.
	comfyUIMaxCustomHeaders     = 64
	comfyUIMaxCustomHeaderBytes = 16 << 10
)

// createComfyUIImage dispatches the comfyui provider through the ComfyUI
// service layer (LOBE-669). It mirrors LobeComfyUI.createImage
// (packages/model-runtime/src/providers/comfyui/index.ts:71-145) without the
// internal /webapi/create-image/comfyui hop: keyVaults decrypt -> auth
// selection -> SSRF checks -> workflow build -> queue/poll -> /view output ->
// CreateImageResponse.
func (g *ImageGenerator) createComfyUIImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	info.provider = manifest.ID
	info.authScheme = manifest.AuthScheme
	info.protocol = manifest.Protocol
	if span != nil {
		span.SetAttributes(attribute.String("protocol", string(manifest.Protocol)))
	}

	modelID := strings.TrimSpace(req.Model)
	cred, cause, prefix := resolveCredentialValues(
		ctx,
		g.credentials,
		g.logger,
		model.CredentialRequest{
			Provider:           manifest.ID,
			Model:              modelID,
			UserID:             req.UserID,
			EncryptedKeyVaults: req.EncryptedKeyVaults,
		},
		req.Credentials,
	)
	if prefix != "" {
		detail := ""
		if cause != nil {
			detail = ": " + cause.Error()
		}
		return nil, info.err(ErrorKindCredentialsInvalid, prefix+detail, cause)
	}

	authType := comfyui.AuthType(strings.ToLower(strings.TrimSpace(cred.AuthType)))
	if authType == "" {
		authType = comfyui.AuthTypeNone
	}
	if span != nil {
		span.SetAttributes(attribute.String("comfyui.auth_type", string(authType)))
	}
	if err := validateComfyUIAuth(authType, cred, &info); err != nil {
		return nil, err
	}
	appendComfyUISecrets(&info, secrets, authType, cred)

	baseURL, err := g.resolveComfyUIBaseURL(ctx, manifest, modelID, cred, &info)
	if err != nil {
		return nil, err
	}
	appendComfyUIRedactionTargets(&info, secrets, baseURL, comfyUIReferenceURL(req.Params))

	if refErr := g.validateComfyUIReferenceSSRF(ctx, req.Params, &info); refErr != nil {
		return nil, refErr
	}
	headers, headerErr := g.buildComfyUIHeaders(ctx, manifest, modelID, req, &info)
	if headerErr != nil {
		return nil, headerErr
	}

	errorHandler := comfyui.NewErrorHandler(info.secrets...)
	clientOptions := comfyui.ClientOptions{
		Auth:             comfyUIComfyAuthOptions(authType, baseURL, cred),
		BaseURL:          baseURL,
		ExtraHeaders:     headers,
		SSRFClient:       g.ssrfClient,
		HTTPClient:       g.httpClient,
		MaxResponseBytes: g.maxResponseBytes,
		ErrorHandler:     errorHandler,
	}
	if g.polling.InitialInterval > 0 {
		clientOptions.PollInterval = g.polling.InitialInterval
	}

	client, clientErr := comfyui.NewClient(clientOptions)
	if clientErr != nil {
		return nil, mapComfyUIError(ctx, info, req.Params, clientErr)
	}
	resolver := comfyui.NewModelResolverService(client)
	builder := comfyui.NewWorkflowBuilderService(comfyui.WorkflowContext{
		ModelResolver: resolver,
	})
	imageService := comfyui.NewImageService(
		client,
		resolver,
		builder,
		comfyui.ImageServiceOptions{
			ErrorHandler:      errorHandler,
			MaxReferenceBytes: g.limits.MaxImageBytes,
			MaxOutputBytes:    g.maxResponseBytes,
		},
	)

	result, createErr := imageService.CreateImage(ctx, comfyui.CreateImagePayload{
		Model:  modelID,
		Params: comfyUIWorkflowParams(req.Params, modelID),
	})
	if createErr != nil {
		return nil, mapComfyUIError(ctx, info, req.Params, createErr)
	}
	return g.convertComfyUIResponse(result, &info)
}

// ComfyUIAuthHeaders resolves the ComfyUI authentication headers for a
// request's keyVaults/inline credentials without issuing a request. It
// mirrors LobeComfyUI.getAuthHeaders
// (packages/model-runtime/src/providers/comfyui/index.ts:37-67) and is used
// by callers that must download a returned /view imageUrl with credentials.
func (g *ImageGenerator) ComfyUIAuthHeaders(
	ctx context.Context,
	req CreateImageRequest,
) (map[string]string, *Error) {
	if g == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "image generator is nil"}
	}
	manifest, ok := g.registry.Get("comfyui")
	if !ok {
		return nil, &Error{
			Kind:     ErrorKindUnknownProvider,
			Provider: "comfyui",
			Message:  `unknown provider "comfyui"`,
		}
	}
	info := newImageOverrideInfo(manifest, req, nil)
	cred, cause, prefix := resolveCredentialValues(
		ctx,
		g.credentials,
		g.logger,
		model.CredentialRequest{
			Provider:           manifest.ID,
			Model:              strings.TrimSpace(req.Model),
			UserID:             req.UserID,
			EncryptedKeyVaults: req.EncryptedKeyVaults,
		},
		req.Credentials,
	)
	if prefix != "" {
		detail := ""
		if cause != nil {
			detail = ": " + cause.Error()
		}
		return nil, info.err(ErrorKindCredentialsInvalid, prefix+detail, cause)
	}
	authType := comfyui.AuthType(strings.ToLower(strings.TrimSpace(cred.AuthType)))
	if authType == "" {
		authType = comfyui.AuthTypeNone
	}
	if err := validateComfyUIAuth(authType, cred, &info); err != nil {
		return nil, err
	}
	switch authType {
	case comfyui.AuthTypeBasic:
		return map[string]string{
			"Authorization": comfyui.BasicAuthHeader(cred.Username, cred.Password),
		}, nil
	case comfyui.AuthTypeBearer:
		return map[string]string{"Authorization": "Bearer " + cred.APIKey}, nil
	case comfyui.AuthTypeCustom:
		out := make(map[string]string, len(cred.CustomHeaders))
		for name, value := range cred.CustomHeaders {
			out[name] = value
		}
		return out, nil
	default:
		return nil, nil
	}
}

func comfyUIComfyAuthOptions(
	authType comfyui.AuthType,
	baseURL string,
	cred model.Credential,
) comfyui.AuthOptions {
	options := comfyui.AuthOptions{
		APIKey:   cred.APIKey,
		AuthType: authType,
		BaseURL:  baseURL,
		Username: cred.Username,
		Password: cred.Password,
	}
	if authType == comfyui.AuthTypeCustom {
		custom := make(map[string]string, len(cred.CustomHeaders))
		for name, value := range cred.CustomHeaders {
			custom[name] = value
		}
		options.CustomHeaders = custom
	}
	return options
}

func validateComfyUIAuth(
	authType comfyui.AuthType,
	cred model.Credential,
	info *runtimeErrorInfo,
) *Error {
	switch authType {
	case comfyui.AuthTypeBasic:
		if strings.TrimSpace(cred.Username) == "" || cred.Password == "" {
			out := info.err(
				ErrorKindCredentialsMissing,
				"Basic authentication requires username and password",
				nil,
			)
			out.ErrorType = providers.ErrorInvalidAPIKey
			return out
		}
	case comfyui.AuthTypeBearer:
		if strings.TrimSpace(cred.APIKey) == "" {
			out := info.err(
				ErrorKindCredentialsMissing,
				"Bearer token authentication requires API key",
				nil,
			)
			out.ErrorType = providers.ErrorInvalidAPIKey
			return out
		}
	case comfyui.AuthTypeCustom:
		if len(cred.CustomHeaders) == 0 {
			return info.err(
				ErrorKindInvalidInput,
				"Custom authentication requires custom headers",
				nil,
			)
		}
		if len(cred.CustomHeaders) > comfyUIMaxCustomHeaders {
			return info.err(
				ErrorKindInvalidInput,
				fmt.Sprintf(
					"ComfyUI custom headers exceed the %d-header limit",
					comfyUIMaxCustomHeaders,
				),
				nil,
			)
		}
		total := 0
		for _, name := range sortedKeys(cred.CustomHeaders) {
			value := cred.CustomHeaders[name]
			if err := validateHeader(name, value); err != nil {
				return info.err(
					ErrorKindInvalidInput,
					fmt.Sprintf("invalid ComfyUI custom header %q", name),
					nil,
				)
			}
			total += len(name) + len(value)
		}
		if total > comfyUIMaxCustomHeaderBytes {
			return info.err(
				ErrorKindInvalidInput,
				fmt.Sprintf(
					"ComfyUI custom headers exceed the %d-byte limit",
					comfyUIMaxCustomHeaderBytes,
				),
				nil,
			)
		}
	}
	return nil
}

// appendComfyUISecrets adds every resolved credential value to the shared
// secret list so errors, spans, and logs redact them.
func appendComfyUISecrets(
	info *runtimeErrorInfo,
	secrets *[]string,
	authType comfyui.AuthType,
	cred model.Credential,
) {
	values := make([]string, 0, 8)
	values = append(values, cred.APIKey, cred.Password)
	switch authType {
	case comfyui.AuthTypeBasic:
		if cred.Username != "" && cred.Password != "" {
			values = append(values, comfyui.BasicAuthHeader(cred.Username, cred.Password))
		}
	case comfyui.AuthTypeBearer:
		if cred.APIKey != "" {
			values = append(values, "Bearer "+cred.APIKey)
		}
	case comfyui.AuthTypeCustom:
		for _, name := range sortedKeys(cred.CustomHeaders) {
			values = append(values, cred.CustomHeaders[name])
		}
	}
	for _, value := range values {
		if value == "" {
			continue
		}
		if secrets != nil {
			*secrets = append(*secrets, value)
		}
		info.secrets = append(info.secrets, value)
	}
}

// appendComfyUIRedactionTargets keeps the user's ComfyUI base URL and reference
// URL out of error messages and span errors.
func appendComfyUIRedactionTargets(
	info *runtimeErrorInfo,
	secrets *[]string,
	baseURL string,
	referenceURL string,
) {
	values := make([]string, 0, 4)
	if baseURL != "" {
		values = append(values, baseURL)
		if parsed, err := url.Parse(baseURL); err == nil && parsed.Host != "" {
			values = append(values, parsed.Host)
		}
	}
	if referenceURL != "" &&
		!strings.HasPrefix(referenceURL, "data:") &&
		strings.Contains(referenceURL, "://") {
		values = append(values, referenceURL)
		if parsed, err := url.Parse(referenceURL); err == nil && parsed.Host != "" {
			values = append(values, parsed.Host)
		}
	}
	for _, value := range values {
		if value == "" {
			continue
		}
		if secrets != nil {
			*secrets = append(*secrets, value)
		}
		info.secrets = append(info.secrets, value)
	}
}

// resolveComfyUIBaseURL mirrors LobeComfyUI's baseURL precedence while
// honouring the shared model-override / keyVaults / inline credential order:
// model override -> keyVaults/inline baseURL -> COMFYUI_DEFAULT_URL ->
// manifest default (http://localhost:8188) -> ComfyUI framework default.
func (g *ImageGenerator) resolveComfyUIBaseURL(
	ctx context.Context,
	manifest providers.Provider,
	modelID string,
	cred model.Credential,
	info *runtimeErrorInfo,
) (string, *Error) {
	baseURL := ""
	if override, exists := manifest.ModelOverrides[modelID]; exists {
		baseURL = strings.TrimSpace(override.BaseURL)
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(cred.BaseURL)
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv(comfyUIDefaultBaseURLEnv))
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(manifest.DefaultBaseURL)
	}
	if baseURL == "" {
		baseURL = comfyui.ComfyUIDefaults.BaseURL
	}

	normalized, err := comfyui.NormalizeBaseURL(baseURL)
	if err != nil {
		return "", info.err(
			ErrorKindInvalidInput,
			"resolved base URL is not a valid http(s) URL",
			err,
		)
	}
	if err := g.ssrfClient.ValidateURL(ctx, normalized); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return "", canceledRequestError(*info, ctxErrOrSelf(ctx, err))
		}
		return "", info.err(
			ErrorKindSSRFBlocked,
			"request target blocked by SSRF policy",
			err,
		)
	}
	return normalized, nil
}

func comfyUIReferenceURL(params ImageParams) string {
	if params.ImageURL != nil && *params.ImageURL != "" {
		return *params.ImageURL
	}
	if len(params.ImageURLs) > 0 {
		return params.ImageURLs[0]
	}
	return ""
}

// validateComfyUIReferenceSSRF rejects a blocked reference-image URL before
// any ComfyUI request is made. Only the effective reference (imageUrl, then
// imageUrls[0]) is fetched by the ComfyUI ImageService, matching the baseline.
func (g *ImageGenerator) validateComfyUIReferenceSSRF(
	ctx context.Context,
	params ImageParams,
	info *runtimeErrorInfo,
) *Error {
	raw := comfyUIReferenceURL(params)
	if raw == "" || strings.HasPrefix(raw, "data:") || !strings.Contains(raw, "://") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" {
		return info.err(ErrorKindImageReferenceFailed, "unsupported reference image URL", nil)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return info.err(ErrorKindImageReferenceFailed, "unsupported reference image URL", nil)
	}
	if err := g.ssrfClient.ValidateURL(ctx, raw); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return canceledRequestError(*info, ctxErrOrSelf(ctx, err))
		}
		return info.err(
			ErrorKindImageReferenceBlocked,
			"reference image destination blocked by SSRF policy",
			err,
		)
	}
	return nil
}

// buildComfyUIHeaders mirrors imageOverrideConfig.requestHeaders for
// ComfyUI: manifest/model headers first, caller ExtraHeaders last, then the
// active traceparent. Auth headers are applied by comfyui.Client.
func (g *ImageGenerator) buildComfyUIHeaders(
	ctx context.Context,
	manifest providers.Provider,
	modelID string,
	req CreateImageRequest,
	info *runtimeErrorInfo,
) (http.Header, *Error) {
	headers := make(http.Header)
	applyHeaderMap(headers, manifest.ExtraHeaders)
	if override, exists := manifest.ModelOverrides[modelID]; exists {
		applyHeaderMap(headers, override.ExtraHeaders)
	}
	for _, name := range sortedKeys(req.ExtraHeaders) {
		value := req.ExtraHeaders[name]
		if err := validateHeader(name, value); err != nil {
			return nil, info.err(
				ErrorKindInvalidInput,
				fmt.Sprintf("invalid extra header %q", name),
				nil,
			)
		}
		headers.Set(name, value)
	}
	injectTraceparent(ctx, headers)
	return headers, nil
}

// comfyUIWorkflowParams maps app.ImageParams to the B-layer
// WorkflowBuildParams. The model ID is passed through unchanged; fields the
// ComfyUI workflow builders do not read (size, quality, outputFormat,
// watermark, n, responseFormat, inputFidelity, extra unrelated keys) are
// ignored, matching the baseline builders.
func comfyUIWorkflowParams(params ImageParams, modelID string) comfyui.WorkflowBuildParams {
	out := comfyui.WorkflowBuildParams{
		Prompt:      params.Prompt,
		Model:       modelID,
		CFG:         params.CFG,
		Steps:       params.Steps,
		Width:       params.Width,
		Height:      params.Height,
		Seed:        params.Seed,
		Strength:    params.Strength,
		SamplerName: derefStringValue(params.SamplerName),
		Scheduler:   derefStringValue(params.Scheduler),
		AspectRatio: derefStringValue(params.AspectRatio),
	}
	if params.NegativePrompt != nil {
		out.NegativePrompt = *params.NegativePrompt
	}
	if params.ImageURL != nil {
		out.ImageURL = *params.ImageURL
	}
	if params.ImageURLs != nil {
		out.ImageURLs = append([]string(nil), params.ImageURLs...)
	}
	applyComfyUIExtraWorkflowParams(&out, params.Extra)
	return out
}

// applyComfyUIExtraWorkflowParams accepts the B-supported keys that have no
// typed ImageParams field (cfgScale, denoise, inputImage) so callers that pass
// the baseline RuntimeImageGenParams object through Extra keep working.
func applyComfyUIExtraWorkflowParams(
	out *comfyui.WorkflowBuildParams,
	extra map[string]any,
) {
	if out == nil || len(extra) == 0 {
		return
	}
	if out.CFGScale == nil {
		if value, ok := comfyUIFloatValue(extra["cfgScale"]); ok {
			out.CFGScale = &value
		}
	}
	if out.Denoise == nil {
		if value, ok := comfyUIFloatValue(extra["denoise"]); ok {
			out.Denoise = &value
		}
	}
	if out.InputImage == "" {
		if value, ok := extra["inputImage"].(string); ok {
			out.InputImage = value
		}
	}
}

func derefStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func comfyUIFloatValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}

// convertComfyUIResponse maps the B-layer response to the baseline
// CreateImageResponse shape. ComfyUI returns a /view imageUrl plus the
// decoded output bytes and dimensions; if a response ever carries bytes
// without a URL they are encoded as a size-checked data URI.
func (g *ImageGenerator) convertComfyUIResponse(
	result *comfyui.CreateImageResponse,
	info *runtimeErrorInfo,
) (*CreateImageResponse, *Error) {
	if result == nil {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			"ComfyUI returned an empty image response",
			nil,
		)
	}
	imageURL := strings.TrimSpace(result.ImageURL)
	if imageURL == "" {
		if len(result.ImageData) == 0 {
			return nil, info.err(
				ErrorKindImageResponseInvalid,
				"ComfyUI returned no image",
				nil,
			)
		}
		if g.maxResponseBytes > 0 && int64(len(result.ImageData)) > g.maxResponseBytes {
			return nil, info.err(
				ErrorKindImageResponseInvalid,
				"ComfyUI output image exceeds the response size limit",
				nil,
			)
		}
		mimeType := strings.TrimSpace(result.MimeType)
		if mimeType == "" {
			mimeType = "image/png"
		}
		imageURL = "data:" + mimeType + ";base64," +
			base64.StdEncoding.EncodeToString(result.ImageData)
	}
	out := &CreateImageResponse{
		ImageURL: imageURL,
		Width:    result.Width,
		Height:   result.Height,
	}
	if result.ModelUsage != nil {
		out.ModelUsage = &ModelUsage{
			InputCharacters:   result.ModelUsage.InputCharacters,
			InputTextTokens:   result.ModelUsage.InputTextTokens,
			OutputImageTokens: result.ModelUsage.OutputImageTokens,
			TotalTokens:       result.ModelUsage.TotalTokens,
			Cost:              result.ModelUsage.Cost,
		}
	}
	if len(result.Layers) > 0 {
		out.Layers = make([]ImageLayer, 0, len(result.Layers))
		for _, layer := range result.Layers {
			out.Layers = append(out.Layers, ImageLayer{ImageURL: layer.ImageURL})
		}
	}
	return out, nil
}

// mapComfyUIError converts a ComfyUI service-layer error into the typed
// app.Error. Cancellation/deadline wins first, then SSRF/reference failures,
// then the ComfyUI RuntimeErrorType classification.
func mapComfyUIError(
	ctx context.Context,
	info runtimeErrorInfo,
	params ImageParams,
	err error,
) *Error {
	if err == nil {
		return info.err(ErrorKindUpstreamBiz, "ComfyUI request failed", nil)
	}
	if ctx != nil && ctx.Err() != nil {
		return canceledRequestError(info, ctx.Err())
	}
	if errors.Is(err, context.Canceled) {
		return canceledRequestError(info, context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return canceledRequestError(info, context.DeadlineExceeded)
	}

	refURL := comfyUIReferenceURL(params)
	runtimeErr, ok := comfyui.AsRuntimeError(err)
	if !ok {
		if errors.Is(err, ssrf.ErrBlocked) {
			if refURL != "" {
				return info.err(
					ErrorKindImageReferenceBlocked,
					"reference image destination blocked by SSRF policy",
					err,
				)
			}
			return info.err(
				ErrorKindSSRFBlocked,
				"request target blocked by SSRF policy",
				err,
			)
		}
		return info.err(ErrorKindUpstreamBiz, "ComfyUI request failed", err)
	}

	isReference := comfyUIErrorFromReference(runtimeErr, refURL)
	isSSRF := comfyUIErrorIsSSRF(runtimeErr)
	kind := ErrorKindUpstreamBiz
	errorType := providers.ErrorProviderBiz
	message := comfyUIMessage(runtimeErr)
	switch {
	case isSSRF && isReference:
		kind = ErrorKindImageReferenceBlocked
		message = "reference image destination blocked by SSRF policy"
	case isSSRF:
		kind = ErrorKindSSRFBlocked
		message = "request target blocked by SSRF policy"
	case isReference:
		kind = ErrorKindImageReferenceFailed
	default:
		kind, errorType = classifyComfyUIRuntimeError(runtimeErr)
	}

	out := info.err(kind, message, err)
	out.ErrorType = errorType
	applyComfyUIErrorInfo(out, runtimeErr, info)
	return out
}

func classifyComfyUIRuntimeError(
	runtimeErr *comfyui.RuntimeError,
) (ErrorKind, providers.ErrorType) {
	status := 0
	reason := ""
	if runtimeErr != nil && runtimeErr.ErrorInfo != nil {
		status = runtimeErr.ErrorInfo.Status
		reason = runtimeErr.ErrorInfo.OriginalReason
	}
	var errorType comfyui.RuntimeErrorType
	if runtimeErr != nil {
		errorType = runtimeErr.ErrorType
	}
	switch errorType {
	case comfyui.RuntimeErrorTypeInvalidProviderAPIKey:
		if status > 0 {
			return ErrorKindUpstreamHTTP, providers.ErrorInvalidAPIKey
		}
		return ErrorKindUpstreamBiz, providers.ErrorInvalidAPIKey
	case comfyui.RuntimeErrorTypePermissionDenied:
		if status > 0 {
			return ErrorKindUpstreamHTTP, providers.ErrorPermissionDenied
		}
		return ErrorKindUpstreamBiz, providers.ErrorPermissionDenied
	case comfyui.RuntimeErrorTypeInvalidComfyUIArgs:
		return ErrorKindInvalidInput, providers.ErrorProviderBiz
	case comfyui.RuntimeErrorTypeModelNotFound, comfyui.RuntimeErrorTypeComfyUIModelError:
		return ErrorKindUpstreamBiz, providers.ErrorModelNotFound
	case comfyui.RuntimeErrorTypeProviderContentPolicyViolation:
		return ErrorKindUpstreamBiz, ErrorTypeProviderContentPolicyViolation
	case comfyui.RuntimeErrorTypeComfyUIEmptyResult:
		return ErrorKindImageResponseInvalid, providers.ErrorProviderBiz
	case comfyui.RuntimeErrorTypeComfyUIServiceUnavailable:
		if status >= http.StatusInternalServerError {
			return ErrorKindUpstreamHTTP, providers.ErrorProviderBiz
		}
		if comfyUIErrorIsNetwork(runtimeErr) {
			return ErrorKindUpstreamNetwork, providers.ErrorProviderNetwork
		}
		return ErrorKindUpstreamBiz, providers.ErrorProviderBiz
	default:
		switch reason {
		case comfyui.ServicesReasonImageTooLarge,
			comfyui.ServicesReasonResponseTooLarge,
			comfyui.ServicesReasonEmptyResult:
			return ErrorKindImageResponseInvalid, providers.ErrorProviderBiz
		case comfyui.ServicesReasonInvalidResponse:
			// The B layer uses INVALID_RESPONSE for both connection/history
			// parse failures and output-image decode failures. Only the
			// output-image path is an invalid image response; the rest are
			// upstream protocol failures.
			if strings.Contains(strings.ToLower(comfyUIMessage(runtimeErr)), "output image") {
				return ErrorKindImageResponseInvalid, providers.ErrorProviderBiz
			}
			return ErrorKindUpstreamBiz, providers.ErrorProviderBiz
		}
		if status > 0 {
			return ErrorKindUpstreamHTTP, providers.ErrorProviderBiz
		}
		return ErrorKindUpstreamBiz, providers.ErrorProviderBiz
	}
}

func applyComfyUIErrorInfo(
	out *Error,
	runtimeErr *comfyui.RuntimeError,
	info runtimeErrorInfo,
) {
	if out == nil || runtimeErr == nil {
		return
	}
	if runtimeErr.ErrorType != "" {
		out.ProviderReason = string(runtimeErr.ErrorType)
	}
	if runtimeErr.ErrorInfo == nil {
		return
	}
	errorInfo := runtimeErr.ErrorInfo
	out.StatusCode = errorInfo.Status
	if code := strings.TrimSpace(errorInfo.Code); code != "" {
		out.Code = redactText(code, info.secrets...)
	}
	if upstreamType := strings.TrimSpace(errorInfo.Type); upstreamType != "" {
		out.UpstreamType = redactText(upstreamType, info.secrets...)
	}
	if originalReason := strings.TrimSpace(errorInfo.OriginalReason); originalReason != "" {
		out.ReasonCode = redactText(originalReason, info.secrets...)
	}
}

func comfyUIMessage(runtimeErr *comfyui.RuntimeError) string {
	if runtimeErr == nil {
		return ""
	}
	if runtimeErr.ErrorInfo != nil {
		if message := strings.TrimSpace(runtimeErr.ErrorInfo.Message); message != "" {
			return message
		}
	}
	return strings.TrimSpace(runtimeErr.Error())
}

func comfyUIErrorIsSSRF(runtimeErr *comfyui.RuntimeError) bool {
	if runtimeErr == nil {
		return false
	}
	if errors.Is(runtimeErr, ssrf.ErrBlocked) {
		return true
	}
	if runtimeErr.ErrorInfo != nil {
		if blocked, ok := runtimeErr.ErrorInfo.Details["ssrfBlocked"].(bool); ok && blocked {
			return true
		}
	}
	return false
}

func comfyUIErrorFromReference(runtimeErr *comfyui.RuntimeError, refURL string) bool {
	if runtimeErr == nil || refURL == "" {
		return false
	}
	if runtimeErr.ErrorInfo != nil {
		if details := runtimeErr.ErrorInfo.Details; details != nil {
			if raw, ok := details["url"].(string); ok && raw != "" {
				if raw == refURL || raw == "data:" || strings.HasPrefix(raw, "data:") {
					return true
				}
			}
		}
	}
	lower := strings.ToLower(comfyUIMessage(runtimeErr))
	for _, needle := range []string{
		"reference image",
		"failed to fetch image",
		"invalid image data",
		"unable to read image dimensions",
		"failed to resize image",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func comfyUIErrorIsNetwork(runtimeErr *comfyui.RuntimeError) bool {
	if runtimeErr == nil {
		return false
	}
	var netErr net.Error
	if errors.As(runtimeErr.Cause, &netErr) {
		return true
	}
	var urlErr *url.Error
	if errors.As(runtimeErr.Cause, &urlErr) {
		return true
	}
	lower := strings.ToLower(comfyUIMessage(runtimeErr))
	for _, needle := range []string{
		"connection refused",
		"connection reset",
		"no such host",
		"i/o timeout",
		"dial tcp",
		"network is unreachable",
		"broken pipe",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}
