package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// imageOverrideGapProviders lists providers whose baseline createImage is a
// dedicated provider override that is not implemented yet. The fifteen
// implemented dedicated createImage overrides are dispatched before this
// check; comfyui remains a dedicated adapter/workflow engine outside the
// standard image runtime and returns ErrorKindImageUnsupported (see README.md).
var imageOverrideGapProviders = map[string]string{
	"comfyui": "comfyui/index.ts createImage",
}

// ImageGenerator is the OpenAI-compatible image generation runtime surface.
// It reuses the Layer 2B provider assembly (registry manifests, model
// overrides, auth headers, base URL priority, SSRF guard, tracing) and adds
// Images API (generations/edits) plus chat-completions image modes.
type ImageGenerator struct {
	assembler          Assembler
	registry           *providers.Registry
	credentials        model.CredentialResolver
	modelIDMapping     map[string]string
	tracer             trace.Tracer
	httpClient         *http.Client
	ssrfClient         *ssrf.Client
	logger             *slog.Logger
	limits             ImageReferenceLimits
	polling            ImagePollingOptions
	maxResponseBytes   int64
	falQueueBaseURL    string
	falModelsAPIURL    string
	loadFalInputSchema FalInputSchemaLoader
	falSchemaMu        sync.Mutex
	falSchemaCache     map[string]falInputSchemaCacheEntry
	vertexTokenURL     string
	vertexTokenMu      sync.Mutex
	vertexTokens       map[string]vertexAccessTokenEntry
}

// NewImageGenerator constructs an ImageGenerator. A nil Registry loads the
// embedded manifests and a nil SSRFClient builds the platform SSRF client from
// SSRFConfig or environment defaults, matching app.New.
func NewImageGenerator(options ImageOptions) (*ImageGenerator, error) {
	registry := options.Registry
	if registry == nil {
		loaded, err := providers.Load()
		if err != nil {
			return nil, &Error{
				Kind:    ErrorKindInvalidInput,
				Message: "failed to load provider manifests",
				Err:     err,
			}
		}
		registry = loaded
	}

	ssrfClient := options.SSRFClient
	if ssrfClient == nil {
		config := ssrf.ConfigFromEnv()
		if options.SSRFConfig != nil {
			config = *options.SSRFConfig
		}
		client, err := ssrf.New(config)
		if err != nil {
			return nil, &Error{
				Kind:    ErrorKindInvalidInput,
				Message: "failed to initialize SSRF guard",
				Err:     err,
			}
		}
		ssrfClient = client
	}

	tracer := options.Tracer
	if tracer == nil {
		tracer = otel.Tracer(
			"github.com/hardy-one/lobehub-native/internal/domain/model/app/image",
		)
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	maxResponseBytes := options.MaxResponseBytes
	if maxResponseBytes <= 0 {
		maxResponseBytes = maxImageResponseBytes
	}
	falQueueBaseURL := normalizeTrailingSlashes(options.FalQueueBaseURL)
	if falQueueBaseURL == "" {
		falQueueBaseURL = FalQueueBaseURL
	}
	falModelsAPIURL := strings.TrimSpace(options.FalModelsAPIURL)
	if falModelsAPIURL == "" {
		falModelsAPIURL = FalModelsAPIURL
	}
	vertexTokenURL := strings.TrimSpace(options.VertexTokenURL)
	if vertexTokenURL == "" {
		vertexTokenURL = vertexAITokenURL
	}
	return &ImageGenerator{
		assembler:          Assembler{Registry: registry},
		registry:           registry,
		credentials:        options.CredentialResolver,
		modelIDMapping:     cloneModelIDMapping(options.ModelIDMapping),
		tracer:             tracer,
		httpClient:         options.HTTPClient,
		ssrfClient:         ssrfClient,
		logger:             logger,
		limits:             options.ReferenceLimits.withDefaults(),
		polling:            options.Polling.withDefaults(),
		maxResponseBytes:   maxResponseBytes,
		falQueueBaseURL:    falQueueBaseURL,
		falModelsAPIURL:    falModelsAPIURL,
		loadFalInputSchema: options.LoadFalInputSchema,
		falSchemaCache:     make(map[string]falInputSchemaCacheEntry),
		vertexTokenURL:     vertexTokenURL,
		vertexTokens:       make(map[string]vertexAccessTokenEntry),
	}, nil
}

type runtimeErrorInfo struct {
	provider   string
	model      string
	protocol   providers.Protocol
	authScheme providers.AuthScheme
	secrets    []string
	taskID     string
}

func (info runtimeErrorInfo) withSecret(secret string) runtimeErrorInfo {
	if secret == "" {
		return info
	}
	out := info
	out.secrets = append(append([]string(nil), info.secrets...), secret)
	return out
}

func (info runtimeErrorInfo) err(kind ErrorKind, message string, cause error) *Error {
	return &Error{
		Kind:       kind,
		Message:    redactText(message, info.secrets...),
		Provider:   info.provider,
		Model:      info.model,
		Protocol:   info.protocol,
		AuthScheme: info.authScheme,
		Err:        sanitizedCause(cause, info.secrets...),
	}
}

func isCanceledError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func canceledRequestError(info runtimeErrorInfo, cause error) *Error {
	message := "request canceled"
	if cause != nil {
		if detail := strings.TrimSpace(redactText(cause.Error(), info.secrets...)); detail != "" {
			message = detail
		}
	}
	return info.err(ErrorKindCanceled, message, cause)
}

func wrapImageReferenceError(info runtimeErrorInfo, err error) *Error {
	if err == nil {
		return info.err(ErrorKindImageReferenceFailed, "reference image failed", nil)
	}
	if isCanceledError(err) {
		return canceledRequestError(info, err)
	}
	var refErr *referenceImageError
	if errors.As(err, &refErr) {
		if refErr.kind == referenceErrorBlocked {
			return info.err(ErrorKindImageReferenceBlocked, refErr.message, nil)
		}
		return info.err(ErrorKindImageReferenceFailed, refErr.message, nil)
	}
	return info.err(ErrorKindImageReferenceFailed, "reference image failed", nil)
}

func redactTypedError(err error, secrets []string) error {
	if err == nil {
		return nil
	}
	typed, ok := AsError(err)
	if !ok {
		return err
	}
	out := *typed
	out.Message = redactText(out.Message, secrets...)
	out.Code = redactText(out.Code, secrets...)
	out.UpstreamType = redactText(out.UpstreamType, secrets...)
	out.Message = redactText(out.Message, secrets...)
	if len(out.Body) > 0 {
		out.Body = redactBytes(out.Body, secrets...)
	}
	if out.Err != nil {
		out.Err = sanitizedCause(out.Err, secrets...)
	}
	return &out
}

// CreateImage runs one image generation or editing request through the
// OpenAI-compatible runtime. Every failure is a typed *Error.
func (g *ImageGenerator) CreateImage(
	ctx context.Context,
	req CreateImageRequest,
) (*CreateImageResponse, error) {
	if g == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "image generator is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	providerID := strings.TrimSpace(req.Provider)
	modelID := strings.TrimSpace(req.Model)
	secrets := make([]string, 0, 2)
	if req.Credentials.APIKey != "" {
		secrets = append(secrets, req.Credentials.APIKey)
	}

	ctx, span := g.tracer.Start(
		ctx,
		"model.image.generate",
		trace.WithAttributes(
			attribute.String("provider", providerID),
			attribute.String("model", modelID),
		),
	)
	defer span.End()
	setAttemptSpanAttributes(span, req.Attempt)

	result, err := g.createImage(ctx, req, span, &secrets)
	if err != nil {
		recordSpanError(span, err, secrets...)
		return nil, err
	}
	span.SetStatus(codes.Ok, "")
	return result, nil
}

func (g *ImageGenerator) createImage(
	ctx context.Context,
	req CreateImageRequest,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	providerID := strings.TrimSpace(req.Provider)
	modelID := strings.TrimSpace(req.Model)
	info := runtimeErrorInfo{
		provider: providerID,
		model:    modelID,
		secrets:  append([]string(nil), (*secrets)...),
	}
	if providerID == "" {
		return nil, info.err(ErrorKindInvalidInput, "provider is required", nil)
	}
	if modelID == "" {
		return nil, info.err(ErrorKindInvalidInput, "model is required", nil)
	}

	manifest, ok := g.registry.Get(providerID)
	if !ok {
		return nil, info.err(
			ErrorKindUnknownProvider,
			fmt.Sprintf("unknown provider %q", providerID),
			nil,
		)
	}
	info.provider = manifest.ID
	info.authScheme = manifest.AuthScheme

	if result, handled, dispatchErr := g.dispatchImageOverride(
		ctx,
		req,
		manifest,
		span,
		secrets,
	); handled {
		return result, dispatchErr
	}

	if gap, exists := imageOverrideGapProviders[manifest.ID]; exists {
		return nil, info.err(
			ErrorKindImageUnsupported,
			fmt.Sprintf(
				"provider %q image generation path requires a dedicated override (%s) that is not implemented",
				manifest.ID,
				gap,
			),
			nil,
		)
	}
	if manifest.Protocol == providers.ProtocolAdapter {
		return nil, info.err(
			ErrorKindImageUnsupported,
			fmt.Sprintf(
				"provider %q requires dedicated adapter %q, which is not implemented",
				manifest.ID,
				manifest.Adapter,
			),
			nil,
		)
	}
	if !isOpenAIFamily(manifest.Protocol) {
		return nil, info.err(
			ErrorKindImageUnsupported,
			fmt.Sprintf(
				"provider %q protocol %q is not OpenAI-compatible for image generation",
				manifest.ID,
				manifest.Protocol,
			),
			nil,
		)
	}

	routingModel := modelID
	isChatMode := strings.HasSuffix(routingModel, ":image")
	if isChatMode {
		if !manifest.Capabilities.ImageOutput && !manifest.Capabilities.ImageGeneration {
			return nil, info.err(
				ErrorKindImageUnsupported,
				fmt.Sprintf(
					"provider %q does not support chat image generation",
					manifest.ID,
				),
				nil,
			)
		}
	} else if !manifest.Capabilities.ImageGeneration {
		return nil, info.err(
			ErrorKindImageUnsupported,
			fmt.Sprintf("provider %q does not support image generation", manifest.ID),
			nil,
		)
	}

	requestModel := strings.TrimSpace(req.RequestModel)
	if requestModel == "" {
		requestModel = routingModel
	}

	input := InvokeInput{
		Provider:           manifest.ID,
		Model:              modelID,
		Credentials:        req.Credentials,
		EncryptedKeyVaults: req.EncryptedKeyVaults,
		ExtraHeaders:       req.ExtraHeaders,
		UserID:             req.UserID,
		WorkspaceID:        req.WorkspaceID,
		Attempt:            req.Attempt,
	}
	resolution, err := g.assembler.Resolve(input)
	if err != nil {
		if typed, ok := AsError(err); ok {
			recordSpanError(span, typed, *secrets...)
			return nil, redactAsTyped(typed, *secrets)
		}
		return nil, info.err(ErrorKindInvalidInput, "failed to resolve provider", err)
	}
	info.protocol = resolution.Protocol
	span.SetAttributes(attribute.String("protocol", string(resolution.Protocol)))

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
	if cred.APIKey != "" {
		*secrets = append(*secrets, cred.APIKey)
		info.secrets = append(info.secrets, cred.APIKey)
	}

	assembly, err := resolution.Build(input, cred)
	if err != nil {
		if typed, ok := AsError(err); ok {
			return nil, redactAsTyped(typed, *secrets)
		}
		return nil, info.err(ErrorKindInvalidInput, "failed to assemble provider", err)
	}

	if err := g.ssrfClient.ValidateURL(ctx, assembly.BaseURL); err != nil {
		if isCanceled(ctx, err) || ctx.Err() != nil {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		return nil, info.err(
			ErrorKindSSRFBlocked,
			"request target blocked by SSRF policy",
			err,
		)
	}

	if isChatMode {
		return g.generateChatImage(
			ctx,
			req,
			manifest,
			resolution,
			assembly,
			routingModel,
			requestModel,
			info,
		)
	}
	return g.generateImagesImage(
		ctx,
		req,
		manifest,
		resolution,
		assembly,
		routingModel,
		requestModel,
		info,
	)
}

func redactAsTyped(typed *Error, secrets []string) *Error {
	redacted, ok := redactTypedError(typed, secrets).(*Error)
	if !ok {
		return typed
	}
	return redacted
}

func (g *ImageGenerator) generateChatImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	resolution *Resolution,
	assembly *Assembly,
	routingModel string,
	requestModel string,
	info runtimeErrorInfo,
) (*CreateImageResponse, *Error) {
	params := req.Params
	if params.ImageURL != nil && *params.ImageURL != "" {
		return nil, info.err(
			ErrorKindInvalidInput,
			"Chat image models take reference images in imageUrls, not imageUrl.",
			nil,
		)
	}
	rawRefs := params.ImageURLs
	if len(rawRefs) > g.limits.MaxImages {
		return nil, info.err(
			ErrorKindInvalidInput,
			fmt.Sprintf(
				"too many reference images: %d exceeds limit %d",
				len(rawRefs),
				g.limits.MaxImages,
			),
			nil,
		)
	}

	budget := &referenceBudget{limits: g.limits}
	dataURIs := make([]string, 0, len(rawRefs))
	for _, raw := range rawRefs {
		image, err := resolveReferenceImage(ctx, raw, g.limits, budget, g.ssrfClient)
		if err != nil {
			return nil, wrapImageReferenceError(info, err)
		}
		dataURIs = append(dataURIs, referenceDataURI(image))
	}

	body, err := buildChatImageRequestBody(requestModel, params.Prompt, dataURIs)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode chat image request", err)
	}
	endpoint, err := protocol.JoinURL(assembly.BaseURL, "/chat/completions")
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build image request URL", nil)
	}
	headers := imageRequestHeaders(ctx, assembly, "application/json")
	response, typedErr := g.executeImageRequest(ctx, endpoint, body, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		protoErr := protocol.DecodeHTTPError(response)
		return nil, mapProviderUpstreamError(manifest, resolution, info, protoErr, ErrorKindUpstreamHTTP)
	}
	payload, typedErr := readImageResponseBodyLimit(ctx, response, info, g.maxResponseBytes)
	if typedErr != nil {
		return nil, typedErr
	}
	result, businessErr, parseErr := parseChatImagesResponse(
		payload,
		params,
		response.StatusCode,
		response.Header,
	)
	if businessErr != nil {
		return nil, mapProviderUpstreamError(
			manifest,
			resolution,
			info,
			businessErr,
			ErrorKindUpstreamBiz,
		)
	}
	if parseErr != nil {
		return nil, info.err(ErrorKindImageResponseInvalid, parseErr.Error(), nil)
	}
	return result, nil
}

func (g *ImageGenerator) generateImagesImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	resolution *Resolution,
	assembly *Assembly,
	routingModel string,
	requestModel string,
	info runtimeErrorInfo,
) (*CreateImageResponse, *Error) {
	params := req.Params
	if strings.TrimSpace(params.Prompt) == "" {
		return nil, info.err(ErrorKindInvalidInput, "prompt is required", nil)
	}

	rawRefs, isImageEdit, err := extractImageReferences(params)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, err.Error(), nil)
	}
	if len(rawRefs) > g.limits.MaxImages {
		return nil, info.err(
			ErrorKindInvalidInput,
			fmt.Sprintf(
				"too many reference images: %d exceeds limit %d",
				len(rawRefs),
				g.limits.MaxImages,
			),
			nil,
		)
	}

	// Output controls are validated before downloading any reference image so
	// GIF + edit fails without network I/O, matching the baseline ordering.
	fields, requestedOutputFormat, err := buildImageAPIFields(
		params,
		routingModel,
		requestModel,
		isImageEdit,
	)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, err.Error(), nil)
	}

	var (
		body        []byte
		contentType string
		path        string
	)
	if isImageEdit {
		budget := &referenceBudget{limits: g.limits}
		files := make([]*referenceImage, 0, len(rawRefs))
		for _, raw := range rawRefs {
			image, refErr := resolveReferenceImage(ctx, raw, g.limits, budget, g.ssrfClient)
			if refErr != nil {
				return nil, wrapImageReferenceError(info, refErr)
			}
			files = append(files, image)
		}
		multipartBody, multipartType, encodeErr := buildMultipartImageBody(fields, files)
		if encodeErr != nil {
			return nil, info.err(
				ErrorKindInvalidInput,
				"failed to encode image edit request",
				encodeErr,
			)
		}
		body = multipartBody
		contentType = multipartType
		path = "/images/edits"
	} else {
		encoded, encodeErr := json.Marshal(fields)
		if encodeErr != nil {
			return nil, info.err(
				ErrorKindInvalidInput,
				"failed to encode image generation request",
				encodeErr,
			)
		}
		body = encoded
		contentType = "application/json"
		path = "/images/generations"
	}

	endpoint, err := protocol.JoinURL(assembly.BaseURL, path)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build image request URL", nil)
	}
	headers := imageRequestHeaders(ctx, assembly, contentType)
	response, typedErr := g.executeImageRequest(ctx, endpoint, body, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		protoErr := protocol.DecodeHTTPError(response)
		return nil, mapProviderUpstreamError(manifest, resolution, info, protoErr, ErrorKindUpstreamHTTP)
	}
	payload, typedErr := readImageResponseBodyLimit(ctx, response, info, g.maxResponseBytes)
	if typedErr != nil {
		return nil, typedErr
	}
	result, businessErr, parseErr := parseImagesResponse(
		payload,
		requestedOutputFormat,
		params,
		response.StatusCode,
		response.Header,
	)
	if businessErr != nil {
		return nil, mapProviderUpstreamError(
			manifest,
			resolution,
			info,
			businessErr,
			ErrorKindUpstreamBiz,
		)
	}
	if parseErr != nil {
		return nil, info.err(ErrorKindImageResponseInvalid, parseErr.Error(), nil)
	}
	return result, nil
}

func imageRequestHeaders(ctx context.Context, assembly *Assembly, contentType string) http.Header {
	headers := make(http.Header)
	headers.Set("Content-Type", contentType)
	headers.Set("Accept", "application/json")
	if assembly != nil && assembly.ClientConfig.Headers != nil {
		for key, values := range assembly.ClientConfig.Headers {
			headers.Del(key)
			for _, value := range values {
				headers.Add(key, value)
			}
		}
	}
	injectTraceparent(ctx, headers)
	return headers
}

func (g *ImageGenerator) executeImageRequest(
	ctx context.Context,
	endpoint string,
	body []byte,
	headers http.Header,
	info runtimeErrorInfo,
) (*http.Response, *Error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, canceledRequestError(info, ctx.Err())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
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
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		if errors.Is(err, ssrf.ErrBlocked) {
			return nil, info.err(
				ErrorKindSSRFBlocked,
				"request target blocked by SSRF policy",
				err,
			)
		}
		return nil, info.err(ErrorKindSSRFBlocked, "request target blocked by SSRF policy", err)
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
		if isCanceled(ctx, doErr) || (ctx != nil && ctx.Err() != nil) {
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

func readImageResponseBody(
	ctx context.Context,
	response *http.Response,
	info runtimeErrorInfo,
) ([]byte, *Error) {
	return readImageResponseBodyLimit(ctx, response, info, maxImageResponseBytes)
}

func readImageResponseBodyLimit(
	ctx context.Context,
	response *http.Response,
	info runtimeErrorInfo,
	limit int64,
) ([]byte, *Error) {
	if response.Body == nil {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			"Invalid image response: empty response body",
			nil,
		)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		return nil, info.err(ErrorKindUpstreamNetwork, "failed to read image response", err)
	}
	if int64(len(payload)) > limit {
		return nil, info.err(
			ErrorKindImageResponseInvalid,
			"Invalid image response: response body exceeds limit",
			nil,
		)
	}
	return payload, nil
}

func mapProviderUpstreamError(
	manifest providers.Provider,
	resolution *Resolution,
	info runtimeErrorInfo,
	protocolErr *protocol.Error,
	kind ErrorKind,
) *Error {
	if protocolErr == nil {
		protocolErr = &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "empty upstream error",
		}
	}
	redacted := redactProtocolError(protocolErr, info.secrets...)
	errorType, matched := matchErrorMapping(manifest.ErrorMapping, redacted)
	if !matched {
		errorType = defaultErrorType(redacted.Category)
	}
	protocolName := info.protocol
	if resolution != nil {
		protocolName = resolution.Protocol
	}
	return &Error{
		Kind:         kind,
		Provider:     manifest.ID,
		Model:        info.model,
		Protocol:     protocolName,
		AuthScheme:   manifest.AuthScheme,
		StatusCode:   redacted.StatusCode,
		Category:     redacted.Category,
		Code:         redacted.Code,
		UpstreamType: redacted.Type,
		ErrorType:    errorType,
		RequestID:    redacted.RequestID,
		Body:         append([]byte(nil), redacted.Body...),
		Message:      redacted.Message,
	}
}
