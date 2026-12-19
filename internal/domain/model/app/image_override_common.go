package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// imageOverrideConfig is the resolved provider assembly shared by the fifteen
// dedicated image provider overrides. It mirrors speechOverrideConfig and
// bypasses the OpenAI-family protocol gate because these providers use native
// endpoints (adapter manifests, Gemini, or provider-specific REST paths).
type imageOverrideConfig struct {
	resolution   *Resolution
	baseURL      string
	headers      http.Header
	extraHeaders map[string]string
	cred         model.Credential
}

func (c *imageOverrideConfig) authHeaders() map[string]string {
	if c == nil || c.resolution == nil {
		return nil
	}
	apiKey := strings.TrimSpace(c.cred.APIKey)
	if apiKey == "" {
		return nil
	}
	switch c.resolution.AuthScheme {
	case providers.AuthBearer:
		return map[string]string{"Authorization": "Bearer " + apiKey}
	case providers.AuthHeader:
		header := c.resolution.Manifest.AuthHeader
		if header == "" {
			header = "Authorization"
		}
		return map[string]string{header: c.resolution.Manifest.AuthPrefix + apiKey}
	default:
		return nil
	}
}

// requestHeaders merges manifest/model headers, provider auth headers, then
// validated caller extra headers, and injects the active traceparent.
func (c *imageOverrideConfig) requestHeaders(ctx context.Context, contentType string) http.Header {
	headers := make(http.Header)
	if c != nil && c.headers != nil {
		headers = c.headers.Clone()
	}
	auth := c.authHeaders()
	for _, key := range sortedKeys(auth) {
		headers.Set(key, auth[key])
	}
	if c != nil {
		for _, key := range sortedKeys(c.extraHeaders) {
			headers.Set(key, c.extraHeaders[key])
		}
	}
	if contentType != "" && headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", contentType)
	}
	injectTraceparent(ctx, headers)
	return headers
}

// setupImageOverride resolves credentials and builds the shared provider
// assembly for a dedicated image override: credential resolver/KeyVaults
// decryption, inline overlays, manifest+model base URL priority, header
// merging/validation, base URL validation, and the initial SSRF check.
func (g *ImageGenerator) setupImageOverride(
	ctx context.Context,
	span trace.Span,
	req CreateImageRequest,
	manifest providers.Provider,
	info *runtimeErrorInfo,
	secrets *[]string,
	normalizeBaseURL func(string) string,
) (*imageOverrideConfig, *Error) {
	return g.setupImageOverrideWithDefaults(
		ctx, span, req, manifest, info, secrets, normalizeBaseURL, nil,
	)
}

// imageOverrideDefaultBaseURL computes a provider default base URL after the
// credentials are resolved (Vertex AI derives its endpoint from project and
// location; fal defaults to the queue API base).
type imageOverrideDefaultBaseURL func(cred model.Credential, info *runtimeErrorInfo) (string, *Error)

// setupImageOverrideWithDefaults is setupImageOverride with an optional
// fallback base URL computed from the resolved credentials. It runs after
// the model override and credential BaseURL priority.
func (g *ImageGenerator) setupImageOverrideWithDefaults(
	ctx context.Context,
	span trace.Span,
	req CreateImageRequest,
	manifest providers.Provider,
	info *runtimeErrorInfo,
	secrets *[]string,
	normalizeBaseURL func(string) string,
	defaultBaseURL imageOverrideDefaultBaseURL,
) (*imageOverrideConfig, *Error) {
	modelID := strings.TrimSpace(req.Model)
	info.provider = manifest.ID
	info.authScheme = manifest.AuthScheme
	info.protocol = manifest.Protocol
	if span != nil {
		span.SetAttributes(attribute.String("protocol", string(manifest.Protocol)))
	}

	credentialRequest := model.CredentialRequest{
		Provider:           manifest.ID,
		Model:              modelID,
		UserID:             req.UserID,
		EncryptedKeyVaults: req.EncryptedKeyVaults,
	}
	cred, cause, prefix := resolveCredentialValues(
		ctx,
		g.credentials,
		g.logger,
		credentialRequest,
		req.Credentials,
	)
	if prefix != "" {
		detail := ""
		if cause != nil {
			detail = ": " + cause.Error()
		}
		return nil, info.err(ErrorKindCredentialsInvalid, prefix+detail, cause)
	}
	for _, secret := range []string{cred.APIKey, cred.AccessToken} {
		if secret == "" {
			continue
		}
		*secrets = append(*secrets, secret)
		info.secrets = append(info.secrets, secret)
	}
	if strings.TrimSpace(cred.APIKey) == "" {
		out := info.err(ErrorKindCredentialsMissing, "provider API key is missing", nil)
		out.ErrorType = providers.ErrorInvalidAPIKey
		return nil, out
	}

	resolution := &Resolution{
		Manifest:   manifest,
		Model:      modelID,
		Protocol:   manifest.Protocol,
		AuthScheme: manifest.AuthScheme,
	}
	if override, exists := manifest.ModelOverrides[modelID]; exists {
		copied := override
		resolution.ModelOverride = &copied
	}

	baseURL := ""
	if resolution.ModelOverride != nil && resolution.ModelOverride.BaseURL != "" {
		baseURL = resolution.ModelOverride.BaseURL
	} else if trimmed := strings.TrimSpace(cred.BaseURL); trimmed != "" {
		baseURL = trimmed
	} else if manifest.DefaultBaseURL != "" {
		baseURL = manifest.DefaultBaseURL
	}
	fallbackBaseURL := ""
	if defaultBaseURL != nil {
		fallback, fallbackErr := defaultBaseURL(cred, info)
		if fallbackErr != nil {
			return nil, fallbackErr
		}
		fallbackBaseURL = fallback
	}
	if baseURL == "" {
		baseURL = fallbackBaseURL
	}
	if normalizeBaseURL != nil && baseURL != "" {
		baseURL = normalizeBaseURL(baseURL)
	}
	if baseURL == "" {
		return nil, info.err(
			ErrorKindInvalidInput,
			"no base URL resolved for the provider",
			nil,
		)
	}
	if err := validateBaseURL(baseURL); err != nil {
		return nil, info.err(
			ErrorKindInvalidInput,
			"resolved base URL is not a valid http(s) URL",
			nil,
		)
	}
	if err := g.ssrfClient.ValidateURL(ctx, baseURL); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(*info, ctxErrOrSelf(ctx, err))
		}
		return nil, info.err(ErrorKindSSRFBlocked, "request target blocked by SSRF policy", err)
	}

	headers := make(http.Header)
	applyHeaderMap(headers, manifest.ExtraHeaders)
	if resolution.ModelOverride != nil {
		applyHeaderMap(headers, resolution.ModelOverride.ExtraHeaders)
	}
	extraHeaders := make(map[string]string, len(req.ExtraHeaders))
	for _, name := range sortedKeys(req.ExtraHeaders) {
		value := req.ExtraHeaders[name]
		if err := validateHeader(name, value); err != nil {
			return nil, info.err(
				ErrorKindInvalidInput,
				fmt.Sprintf("invalid extra header %q", name),
				nil,
			)
		}
		extraHeaders[name] = value
	}

	return &imageOverrideConfig{
		resolution:   resolution,
		baseURL:      baseURL,
		headers:      headers,
		extraHeaders: extraHeaders,
		cred:         cred,
	}, nil
}

func (g *ImageGenerator) resolveImageMappedModelID(model string) string {
	if g == nil {
		return model
	}
	return ResolveMappedModelID(model, g.modelIDMapping)
}

func imageOverrideRequestModel(g *ImageGenerator, req CreateImageRequest) string {
	requestModel := g.resolveImageMappedModelID(strings.TrimSpace(req.Model))
	if override := strings.TrimSpace(req.RequestModel); override != "" {
		requestModel = override
	}
	return requestModel
}

// executeImageOverrideRequest executes one provider-override HTTP request
// with SSRF validation on the final URL and consistent cancellation/network
// error mapping.
func (g *ImageGenerator) executeImageOverrideRequest(
	ctx context.Context,
	method string,
	endpoint string,
	body []byte,
	headers http.Header,
	info runtimeErrorInfo,
) (*http.Response, *Error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, canceledRequestError(info, ctx.Err())
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build image request", nil)
	}
	for key, values := range headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if err := g.ssrfClient.ValidateURL(ctx, req.URL.String()); err != nil {
		if isCanceled(ctx, err) || ctx.Err() != nil {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		return nil, info.err(
			ErrorKindSSRFBlocked,
			"request target blocked by SSRF policy",
			err,
		)
	}

	var (
		response *http.Response
		doErr    error
	)
	if g.httpClient != nil {
		response, doErr = g.httpClient.Do(req)
	} else {
		response, doErr = g.ssrfClient.Do(req)
	}
	if doErr != nil {
		if isCanceled(ctx, doErr) || ctx.Err() != nil {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, doErr))
		}
		if errors.Is(doErr, ssrf.ErrBlocked) {
			return nil, info.err(
				ErrorKindSSRFBlocked,
				"request target blocked by SSRF policy",
				doErr,
			)
		}
		return nil, info.err(ErrorKindUpstreamNetwork, "upstream image request failed", doErr)
	}
	if response == nil {
		return nil, info.err(ErrorKindUpstreamNetwork, "upstream image request failed", nil)
	}
	return response, nil
}

// readImageOverrideResponse reads and closes one override response body with
// the runtime response byte cap. It returns the status and headers alongside
// the payload so callers can map provider-specific error bodies.
func (g *ImageGenerator) readImageOverrideResponse(
	ctx context.Context,
	response *http.Response,
	info runtimeErrorInfo,
) (int, http.Header, []byte, *Error) {
	if response == nil {
		return 0, nil, nil, info.err(ErrorKindUpstreamNetwork, "upstream image request failed", nil)
	}
	status := response.StatusCode
	header := response.Header.Clone()
	payload, typedErr := readImageResponseBodyLimit(
		ctx,
		response,
		info,
		g.maxResponseBytes,
	)
	closeImageResponse(response)
	return status, header, payload, typedErr
}

func closeImageResponse(response *http.Response) {
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
}

func newImageOverrideError(
	info runtimeErrorInfo,
	kind ErrorKind,
	errorType providers.ErrorType,
	message string,
	status int,
	code string,
	upstreamType string,
	requestID string,
	body []byte,
) *Error {
	out := info.err(kind, message, nil)
	out.ErrorType = errorType
	out.StatusCode = status
	out.Code = redactText(code, info.secrets...)
	out.UpstreamType = redactText(upstreamType, info.secrets...)
	out.RequestID = redactText(requestID, info.secrets...)
	if trimmed := bytes.TrimSpace(body); len(trimmed) > 0 {
		out.Body = redactBytes(trimmed, info.secrets...)
	}
	return out
}

// imageOverrideErrorType applies manifest error_mapping rules to a provider
// error status/code/message and falls back to the provider baseline default.
func imageOverrideErrorType(
	manifest providers.Provider,
	status int,
	code string,
	upstreamType string,
	message string,
	fallback providers.ErrorType,
) providers.ErrorType {
	protoErr := &protocol.Error{
		StatusCode: status,
		Code:       code,
		Type:       upstreamType,
		Message:    message,
	}
	if matched, ok := matchErrorMapping(manifest.ErrorMapping, protoErr); ok {
		return matched
	}
	if fallback != "" {
		return fallback
	}
	return providers.ErrorProviderBiz
}

func imageOverrideRequestID(header http.Header) string {
	return speechRequestID(header)
}

// imageParamsRawMap mirrors Object.entries(RuntimeImageGenParams): every
// present documented parameter keeps its baseline camelCase key, and Extra is
// merged last for pass-through extensions.
func imageParamsRawMap(params ImageParams) map[string]any {
	out := make(map[string]any, 32)
	out["prompt"] = params.Prompt
	if params.ImageURL != nil {
		out["imageUrl"] = *params.ImageURL
	}
	if params.ImageURLs != nil {
		out["imageUrls"] = append([]string(nil), params.ImageURLs...)
	}
	if params.NegativePrompt != nil {
		out["negativePrompt"] = *params.NegativePrompt
	}
	if params.Width != nil {
		out["width"] = *params.Width
	}
	if params.Height != nil {
		out["height"] = *params.Height
	}
	if params.Size != nil {
		out["size"] = *params.Size
	}
	if params.AspectRatio != nil {
		out["aspectRatio"] = *params.AspectRatio
	}
	if params.Resolution != nil {
		out["resolution"] = *params.Resolution
	}
	if params.CFG != nil {
		out["cfg"] = *params.CFG
	}
	if params.Strength != nil {
		out["strength"] = *params.Strength
	}
	if params.Steps != nil {
		out["steps"] = *params.Steps
	}
	if params.Quality != nil {
		out["quality"] = *params.Quality
	}
	if params.OutputFormat != nil {
		out["outputFormat"] = *params.OutputFormat
	}
	if params.ImageTask != nil {
		out["imageTask"] = *params.ImageTask
	}
	if params.LayerCount != nil {
		out["layerCount"] = *params.LayerCount
	}
	if params.FrameCount != nil {
		out["frameCount"] = *params.FrameCount
	}
	if params.FrameDurationMs != nil {
		out["frameDurationMs"] = *params.FrameDurationMs
	}
	if params.PromptExtend != nil {
		out["promptExtend"] = params.PromptExtend
	}
	if params.Watermark != nil {
		out["watermark"] = *params.Watermark
	}
	if params.ThinkingLevel != nil {
		out["thinkingLevel"] = *params.ThinkingLevel
	}
	if params.WebSearch != nil {
		out["webSearch"] = *params.WebSearch
	}
	if params.Seed != nil {
		out["seed"] = *params.Seed
	}
	if params.SamplerName != nil {
		out["samplerName"] = *params.SamplerName
	}
	if params.Scheduler != nil {
		out["scheduler"] = *params.Scheduler
	}
	if params.N != nil {
		out["n"] = *params.N
	}
	for key, value := range params.Extra {
		out[key] = value
	}
	return out
}

// imageAnyTruthy mirrors JavaScript truthiness for promptExtend/watermark
// values (nil, false, empty string, zero are falsy).
func imageAnyTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	default:
		return true
	}
}

// imageReferenceRawBase64 converts a reference image source to raw base64 for
// BFL. Data URIs are passed through; remote URLs are fetched through the SSRF
// guard and validated like every other reference image.
func imageReferenceRawBase64(
	ctx context.Context,
	raw string,
	limits ImageReferenceLimits,
	budget *referenceBudget,
	ssrfClient *ssrf.Client,
) (string, error) {
	if strings.HasPrefix(raw, "data:") {
		_, encoded := parseBase64DataURI(raw)
		if encoded == "" {
			return "", refFailed("Invalid base64 format")
		}
		return encoded, nil
	}
	image, err := resolveReferenceImage(ctx, raw, limits, budget, ssrfClient)
	if err != nil {
		return "", err
	}
	if image.base64Data != "" {
		return image.base64Data, nil
	}
	return base64.StdEncoding.EncodeToString(image.data), nil
}

// imageReferenceDataURI normalizes a reference image source to a data URI for
// SiliconCloud.
func imageReferenceDataURI(
	ctx context.Context,
	raw string,
	limits ImageReferenceLimits,
	budget *referenceBudget,
	ssrfClient *ssrf.Client,
) (string, error) {
	if strings.HasPrefix(raw, "data:") {
		mimeType, encoded := parseBase64DataURI(raw)
		if encoded == "" {
			return "", refFailed("Image URL doesn't contain base64 data")
		}
		if mimeType == "" {
			mimeType = "image/png"
		}
		return "data:" + mimeType + ";base64," + encoded, nil
	}
	image, err := resolveReferenceImage(ctx, raw, limits, budget, ssrfClient)
	if err != nil {
		return "", err
	}
	encoded := image.base64Data
	if encoded == "" {
		encoded = base64.StdEncoding.EncodeToString(image.data)
	}
	return "data:" + image.mimeType + ";base64," + encoded, nil
}

// imageReferenceInlineData converts a reference image source to Google inline
// data for generateContent parts.
func imageReferenceInlineData(
	ctx context.Context,
	raw string,
	limits ImageReferenceLimits,
	budget *referenceBudget,
	ssrfClient *ssrf.Client,
) (*googleInlineData, error) {
	if strings.HasPrefix(raw, "data:") {
		mimeType, encoded := parseBase64DataURI(raw)
		if encoded == "" {
			return nil, refFailed("Image URL doesn't contain base64 data")
		}
		if mimeType == "" {
			mimeType = "image/png"
		}
		return &googleInlineData{Data: encoded, MimeType: mimeType}, nil
	}
	image, err := resolveReferenceImage(ctx, raw, limits, budget, ssrfClient)
	if err != nil {
		return nil, err
	}
	encoded := image.base64Data
	if encoded == "" {
		encoded = base64.StdEncoding.EncodeToString(image.data)
	}
	return &googleInlineData{Data: encoded, MimeType: image.mimeType}, nil
}

func imageOverrideURL(baseURL string, path string) string {
	return normalizeTrailingSlashes(baseURL) + "/" + strings.TrimLeft(path, "/")
}

func imageBaseURLNoSuffix(baseURL string, suffix string) string {
	trimmed := normalizeTrailingSlashes(baseURL)
	if index := strings.Index(trimmed, suffix); index >= 0 {
		return trimmed[:index]
	}
	return trimmed
}
