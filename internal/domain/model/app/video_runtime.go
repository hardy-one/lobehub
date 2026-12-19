package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const videoStatusResolutionModel = "__lobehub_video_status__"

// VideoRuntime implements the OpenAI-compatible video runtime surface:
// POST /videos task creation plus single-shot GET /videos/{id} query and
// polling normalization. It reuses the Layer 2B provider assembly (registry
// manifests, model overrides, auth headers, base URL priority, SSRF guard,
// tracing, error mapping, redaction) and never starts a background polling
// loop.
type VideoRuntime struct {
	assembler      Assembler
	registry       *providers.Registry
	credentials    model.CredentialResolver
	modelIDMapping map[string]string
	tracer         trace.Tracer
	httpClient     *http.Client
	ssrfClient     *ssrf.Client
	logger         *slog.Logger
	limits         VideoLimits
	overrides      videoOverrideState
}

// NewVideoRuntime constructs a VideoRuntime. A nil Registry loads the embedded
// manifests and a nil SSRFClient builds the platform SSRF client from
// SSRFConfig or environment defaults, matching New, NewImageGenerator, and
// NewSpeechRuntime.
func NewVideoRuntime(options VideoOptions) (*VideoRuntime, error) {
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
			"github.com/hardy-one/lobehub-native/internal/domain/model/app/video",
		)
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &VideoRuntime{
		assembler:      Assembler{Registry: registry},
		registry:       registry,
		credentials:    options.CredentialResolver,
		modelIDMapping: cloneModelIDMapping(options.ModelIDMapping),
		tracer:         tracer,
		httpClient:     options.HTTPClient,
		ssrfClient:     ssrfClient,
		logger:         logger,
		limits:         options.Limits.withDefaults(),
		overrides:      newVideoOverrideState(options),
	}, nil
}

func cloneModelIDMapping(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

// ResolveMappedModelID mirrors the baseline resolveMappedModelId helper
// (packages/model-runtime/src/utils/modelIdMapping.ts:5-6): an exact mapping
// entry wins, otherwise the model is returned unchanged.
func ResolveMappedModelID(model string, mapping map[string]string) string {
	if mapped, ok := mapping[model]; ok {
		return mapped
	}
	return model
}

func (v *VideoRuntime) resolveMappedModelID(model string) string {
	if v == nil {
		return model
	}
	return ResolveMappedModelID(model, v.modelIDMapping)
}

// Capabilities returns the completion modes supported by the common
// OpenAI-compatible video path. The frozen baseline defaults to polling
// (core/openaiCompatible/index.ts:129-135). Provider-aware capabilities are
// available through CapabilitiesFor.
func (v *VideoRuntime) Capabilities(model string) VideoGenerationCapabilities {
	if v != nil {
		_ = v.resolveMappedModelID(model)
	}
	return VideoGenerationCapabilities{
		CompletionModes: []VideoGenerationCompletionMode{VideoGenerationCompletionModePolling},
	}
}

// CapabilitiesFor returns the completion modes declared by the provider
// runtime for a routing model, mirroring the baseline
// getVideoGenerationCapabilities hook with modelIdMapping applied.
//
//   - google + Gemini Omni: polling and webhook
//     (providers/google/index.ts:421-430)
//   - volcengine: webhook only (providers/volcengine/index.ts:137)
//   - every other provider/model: polling
func (v *VideoRuntime) CapabilitiesFor(provider, model string) VideoGenerationCapabilities {
	if v == nil {
		return VideoGenerationCapabilities{
			CompletionModes: []VideoGenerationCompletionMode{VideoGenerationCompletionModePolling},
		}
	}
	return v.capabilitiesForProvider(provider, model)
}

// ResolveVideoCompletionMode mirrors resolveVideoCompletionMode
// (packages/model-runtime/src/utils/videoCompletionMode.ts:23-42).
func ResolveVideoCompletionMode(
	capabilities VideoGenerationCapabilities,
	preferred VideoGenerationCompletionMode,
	callbackURL string,
) (VideoGenerationCompletionMode, error) {
	supportsPolling := false
	supportsWebhook := false
	for _, mode := range capabilities.CompletionModes {
		switch mode {
		case VideoGenerationCompletionModePolling:
			supportsPolling = true
		case VideoGenerationCompletionModeWebhook:
			supportsWebhook = true
		}
	}

	if preferred == VideoGenerationCompletionModeWebhook && supportsWebhook && callbackURL != "" {
		return VideoGenerationCompletionModeWebhook, nil
	}
	if preferred == VideoGenerationCompletionModePolling && supportsPolling {
		return VideoGenerationCompletionModePolling, nil
	}
	if supportsPolling {
		return VideoGenerationCompletionModePolling, nil
	}
	if supportsWebhook && callbackURL != "" {
		return VideoGenerationCompletionModeWebhook, nil
	}
	if supportsWebhook {
		return "", &Error{
			Kind:    ErrorKindInvalidInput,
			Message: "Video generation requires a webhook callback URL",
		}
	}
	return "", &Error{
		Kind:    ErrorKindInvalidInput,
		Message: "Video generation runtime does not declare a supported completion mode",
	}
}

type videoCallInput struct {
	Provider           string
	Model              string
	Credentials        model.Credential
	EncryptedKeyVaults *string
	ExtraHeaders       map[string]string
	UserID             string
	WorkspaceID        string
	Attempt            *model.UsageAttempt
}

func (v *VideoRuntime) validateVideoProvider(
	providerID string,
	modelID string,
	info *runtimeErrorInfo,
) (providers.Provider, *Error) {
	if v == nil || v.registry == nil {
		return providers.Provider{}, info.err(
			ErrorKindInvalidInput,
			"provider registry is not configured",
			nil,
		)
	}
	if providerID == "" {
		return providers.Provider{}, info.err(
			ErrorKindInvalidInput,
			"provider is required",
			nil,
		)
	}

	manifest, ok := v.registry.Get(providerID)
	if !ok {
		return providers.Provider{}, info.err(
			ErrorKindUnknownProvider,
			fmt.Sprintf("unknown provider %q", providerID),
			nil,
		)
	}
	info.provider = manifest.ID
	info.authScheme = manifest.AuthScheme
	info.protocol = manifest.Protocol

	if _, isOverride := videoOverrides[manifest.ID]; isOverride {
		if !manifest.Capabilities.VideoGeneration {
			return providers.Provider{}, info.err(
				ErrorKindVideoUnsupported,
				fmt.Sprintf("provider %q does not support video generation", manifest.ID),
				nil,
			)
		}
		return manifest, nil
	}
	if manifest.Protocol == providers.ProtocolAdapter {
		return providers.Provider{}, info.err(
			ErrorKindVideoUnsupported,
			fmt.Sprintf(
				"provider %q requires dedicated adapter %q, which is not implemented",
				manifest.ID,
				manifest.Adapter,
			),
			nil,
		)
	}
	if !isOpenAIFamily(manifest.Protocol) {
		return providers.Provider{}, info.err(
			ErrorKindVideoUnsupported,
			fmt.Sprintf(
				"provider %q protocol %q is not OpenAI-compatible for video generation",
				manifest.ID,
				manifest.Protocol,
			),
			nil,
		)
	}
	if !manifest.Capabilities.VideoGeneration {
		return providers.Provider{}, info.err(
			ErrorKindVideoUnsupported,
			fmt.Sprintf("provider %q does not support video generation", manifest.ID),
			nil,
		)
	}
	return manifest, nil
}

// assembleVideo runs the shared Layer 2B assembly for one video call:
// protocol resolution, credential resolution/decryption, assembly
// build (base URL, auth header, manifest/model extra headers), and the base URL
// SSRF check. It mutates info with the resolved protocol and any resolved
// secret.
func (v *VideoRuntime) assembleVideo(
	ctx context.Context,
	span trace.Span,
	in videoCallInput,
	manifest providers.Provider,
	info *runtimeErrorInfo,
	secrets *[]string,
) (*Resolution, *Assembly, *Error) {
	resolveInput := InvokeInput{
		Provider:           manifest.ID,
		Model:              strings.TrimSpace(in.Model),
		Credentials:        in.Credentials,
		EncryptedKeyVaults: in.EncryptedKeyVaults,
		ExtraHeaders:       in.ExtraHeaders,
		UserID:             in.UserID,
		WorkspaceID:        in.WorkspaceID,
		Attempt:            in.Attempt,
	}
	modelWasEmpty := resolveInput.Model == ""
	if modelWasEmpty {
		resolveInput.Model = videoStatusResolutionModel
	}

	resolution, err := v.assembler.Resolve(resolveInput)
	if err != nil {
		if typed, ok := AsError(err); ok {
			return nil, nil, redactAsTyped(typed, *secrets)
		}
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to resolve provider", err)
	}
	if modelWasEmpty {
		resolution.Model = ""
		resolution.ModelOverride = nil
	}
	info.protocol = resolution.Protocol
	if span != nil {
		span.SetAttributes(attribute.String("protocol", string(resolution.Protocol)))
	}
	if !isOpenAIFamily(resolution.Protocol) {
		return nil, nil, info.err(
			ErrorKindVideoUnsupported,
			fmt.Sprintf(
				"provider %q protocol %q is not OpenAI-compatible for video generation",
				manifest.ID,
				resolution.Protocol,
			),
			nil,
		)
	}

	credentialRequest := model.CredentialRequest{
		Provider:           manifest.ID,
		Model:              strings.TrimSpace(in.Model),
		UserID:             in.UserID,
		EncryptedKeyVaults: in.EncryptedKeyVaults,
	}
	cred, cause, prefix := resolveCredentialValues(
		ctx,
		v.credentials,
		v.logger,
		credentialRequest,
		in.Credentials,
	)
	if prefix != "" {
		detail := ""
		if cause != nil {
			detail = ": " + cause.Error()
		}
		return nil, nil, info.err(ErrorKindCredentialsInvalid, prefix+detail, cause)
	}
	if cred.APIKey != "" {
		*secrets = append(*secrets, cred.APIKey)
		info.secrets = append(info.secrets, cred.APIKey)
	}

	resolveInput.Model = strings.TrimSpace(in.Model)
	assembly, err := resolution.Build(resolveInput, cred)
	if err != nil {
		if typed, ok := AsError(err); ok {
			return nil, nil, redactAsTyped(typed, *secrets)
		}
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to assemble provider", err)
	}

	if v.ssrfClient == nil {
		return nil, nil, info.err(
			ErrorKindInvalidInput,
			"SSRF guard is not configured",
			nil,
		)
	}
	if err := v.ssrfClient.ValidateURL(ctx, assembly.BaseURL); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, nil, canceledRequestError(*info, ctxErrOrSelf(ctx, err))
		}
		cause := error(nil)
		if errors.Is(err, ssrf.ErrBlocked) {
			cause = ssrf.ErrBlocked
		}
		return nil, nil, info.err(
			ErrorKindSSRFBlocked,
			"request target blocked by SSRF policy",
			cause,
		)
	}
	return resolution, assembly, nil
}

func videoRequestHeaders(
	ctx context.Context,
	assembly *Assembly,
	contentType string,
	accept string,
) http.Header {
	headers := make(http.Header)
	if contentType != "" {
		headers.Set("Content-Type", contentType)
	}
	if accept != "" {
		headers.Set("Accept", accept)
	}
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

func (v *VideoRuntime) executeVideoRequest(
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

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build video request", nil)
	}
	for key, values := range headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}

	if v.ssrfClient == nil {
		return nil, info.err(ErrorKindInvalidInput, "SSRF guard is not configured", nil)
	}
	if err := v.ssrfClient.ValidateURL(ctx, req.URL.String()); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		cause := error(nil)
		if errors.Is(err, ssrf.ErrBlocked) {
			cause = ssrf.ErrBlocked
		}
		return nil, info.err(
			ErrorKindSSRFBlocked,
			"request target blocked by SSRF policy",
			cause,
		)
	}

	var (
		response *http.Response
		doErr    error
	)
	if v.httpClient != nil {
		response, doErr = v.httpClient.Do(req)
	} else {
		response, doErr = v.ssrfClient.Do(req)
	}
	if doErr != nil {
		if isCanceled(ctx, doErr) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, doErr))
		}
		if errors.Is(doErr, ssrf.ErrBlocked) {
			return nil, info.err(
				ErrorKindSSRFBlocked,
				"request target blocked by SSRF policy",
				ssrf.ErrBlocked,
			)
		}
		return nil, videoNetworkError(info, "upstream video request failed", doErr)
	}
	if response == nil {
		return nil, videoNetworkError(info, "upstream video request failed", nil)
	}
	return response, nil
}

func videoNetworkError(info runtimeErrorInfo, message string, cause error) *Error {
	out := info.err(ErrorKindUpstreamNetwork, message, cause)
	out.ErrorType = providers.ErrorProviderNetwork
	return out
}

func (v *VideoRuntime) readVideoResponseBody(
	ctx context.Context,
	response *http.Response,
	info runtimeErrorInfo,
) ([]byte, *Error) {
	if response.Body == nil {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid video response: empty response body",
			nil,
		)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, v.limits.MaxResponseBytes+1))
	if err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		return nil, videoNetworkError(info, "failed to read video response", err)
	}
	if int64(len(payload)) > v.limits.MaxResponseBytes {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid video response: response body exceeds limit",
			nil,
		)
	}
	return payload, nil
}

func mapVideoUpstreamError(
	manifest providers.Provider,
	resolution *Resolution,
	info runtimeErrorInfo,
	protocolErr *protocol.Error,
	kind ErrorKind,
) *Error {
	mapped := mapProviderUpstreamError(manifest, resolution, info, protocolErr, kind)
	mapped.RequestID = redactText(mapped.RequestID, info.secrets...)
	return mapped
}

func (v *VideoRuntime) validateVideoReferenceURL(
	ctx context.Context,
	rawURL string,
	info runtimeErrorInfo,
) *Error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil
	}
	if v.ssrfClient == nil {
		return info.err(
			ErrorKindSSRFBlocked,
			"reference URL blocked by SSRF policy",
			ssrf.ErrBlocked,
		)
	}
	if err := v.ssrfClient.ValidateURL(ctx, trimmed); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		cause := error(nil)
		if errors.Is(err, ssrf.ErrBlocked) {
			cause = ssrf.ErrBlocked
		}
		return info.err(
			ErrorKindSSRFBlocked,
			"reference URL blocked by SSRF policy",
			cause,
		)
	}
	return nil
}

// CreateVideo runs one OpenAI-compatible POST /videos request and returns the
// created inferenceId plus polling completion metadata. Every failure is a
// typed *Error.
func (v *VideoRuntime) CreateVideo(
	ctx context.Context,
	req CreateVideoRequest,
) (*CreateVideoResponse, error) {
	if v == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "video runtime is nil"}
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

	ctx, span := v.tracer.Start(
		ctx,
		"model.video.create",
		trace.WithAttributes(
			attribute.String("provider", providerID),
			attribute.String("model", modelID),
		),
	)
	defer span.End()
	setAttemptSpanAttributes(span, req.Attempt)

	result, err := v.createVideo(ctx, req, span, &secrets)
	if err != nil {
		recordSpanError(span, err, secrets...)
		return nil, err
	}
	span.SetStatus(codes.Ok, "")
	return result, nil
}

func (v *VideoRuntime) createVideo(
	ctx context.Context,
	req CreateVideoRequest,
	span trace.Span,
	secrets *[]string,
) (*CreateVideoResponse, *Error) {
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
	if strings.TrimSpace(req.Params.Prompt) == "" {
		return nil, info.err(ErrorKindInvalidInput, "prompt is required", nil)
	}
	if req.Params.Duration != nil &&
		(math.IsNaN(*req.Params.Duration) || math.IsInf(*req.Params.Duration, 0)) {
		return nil, info.err(
			ErrorKindInvalidInput,
			"duration must be a finite number",
			nil,
		)
	}

	manifest, typedErr := v.validateVideoProvider(providerID, modelID, &info)
	if typedErr != nil {
		return nil, typedErr
	}

	completionMode, modeErr := ResolveVideoCompletionMode(
		v.capabilitiesForProvider(manifest.ID, modelID),
		req.PreferredCompletionMode,
		req.CallbackURL,
	)
	if modeErr != nil {
		if typed, ok := AsError(modeErr); ok {
			copied := *typed
			copied.Provider = info.provider
			copied.Model = info.model
			copied.Protocol = info.protocol
			copied.AuthScheme = info.authScheme
			return nil, &copied
		}
		return nil, info.err(ErrorKindInvalidInput, modeErr.Error(), nil)
	}

	if handler, ok := v.videoOverride(manifest.ID); ok {
		return v.createVideoOverride(
			ctx,
			req,
			manifest,
			handler,
			completionMode,
			info,
			secrets,
		)
	}

	if req.Params.ImageURL != nil {
		if refErr := v.validateVideoReferenceURL(ctx, *req.Params.ImageURL, info); refErr != nil {
			return nil, refErr
		}
	}

	resolution, assembly, typedErr := v.assembleVideo(
		ctx,
		span,
		videoCallInput{
			Provider:           manifest.ID,
			Model:              modelID,
			Credentials:        req.Credentials,
			EncryptedKeyVaults: req.EncryptedKeyVaults,
			ExtraHeaders:       req.ExtraHeaders,
			UserID:             req.UserID,
			WorkspaceID:        req.WorkspaceID,
			Attempt:            req.Attempt,
		},
		manifest,
		&info,
		secrets,
	)
	if typedErr != nil {
		return nil, typedErr
	}

	requestModel := v.resolveMappedModelID(modelID)
	body := map[string]any{
		"model":  requestModel,
		"prompt": req.Params.Prompt,
	}
	if req.Params.Duration != nil {
		body["seconds"] = strconv.FormatFloat(*req.Params.Duration, 'f', -1, 64)
	}
	if req.Params.Size != nil && *req.Params.Size != "" {
		body["size"] = *req.Params.Size
	}
	if req.Params.ImageURL != nil && *req.Params.ImageURL != "" {
		if manifest.ID == "openai" {
			body["input_reference"] = map[string]string{"image_url": *req.Params.ImageURL}
		} else {
			body["input_reference"] = *req.Params.ImageURL
		}
	}

	payload, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(
			ErrorKindInvalidInput,
			"failed to encode video request",
			encodeErr,
		)
	}
	endpoint, joinErr := protocol.JoinURL(assembly.BaseURL, "/videos")
	if joinErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build video request URL", nil)
	}
	headers := videoRequestHeaders(ctx, assembly, "application/json", "application/json")
	response, typedErr := v.executeVideoRequest(ctx, http.MethodPost, endpoint, payload, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		protoErr := protocol.DecodeHTTPError(response)
		return nil, mapVideoUpstreamError(manifest, resolution, info, protoErr, ErrorKindUpstreamHTTP)
	}
	responseBody, typedErr := v.readVideoResponseBody(ctx, response, info)
	if typedErr != nil {
		return nil, typedErr
	}
	created, typedErr := parseVideoCreateResponse(responseBody, info)
	if typedErr != nil {
		return nil, typedErr
	}
	return &CreateVideoResponse{
		CreateVideoResult: *created,
		CompletionMode:    completionMode,
	}, nil
}

func (v *VideoRuntime) createVideoOverride(
	ctx context.Context,
	req CreateVideoRequest,
	manifest providers.Provider,
	handler *videoOverrideHandler,
	completionMode VideoGenerationCompletionMode,
	info runtimeErrorInfo,
	secrets *[]string,
) (*CreateVideoResponse, *Error) {
	modelID := strings.TrimSpace(req.Model)
	if refErr := v.validateVideoOverrideReferences(ctx, req.Params, info); refErr != nil {
		return nil, refErr
	}
	call, typedErr := v.prepareVideoOverrideCall(
		ctx,
		manifest,
		modelID,
		req.Credentials,
		req.EncryptedKeyVaults,
		req.ExtraHeaders,
		req.UserID,
		req.WorkspaceID,
		&info,
		secrets,
	)
	if typedErr != nil {
		return nil, typedErr
	}
	callbackURL := ""
	if completionMode == VideoGenerationCompletionModeWebhook {
		callbackURL = req.CallbackURL
	}
	overrideReq := req
	overrideReq.CallbackURL = callbackURL

	result, typedErr := handler.create(
		v,
		ctx,
		overrideReq,
		call,
		modelID,
		completionMode,
		info,
	)
	if typedErr != nil {
		return nil, typedErr
	}
	return &CreateVideoResponse{
		CreateVideoResult: *result,
		CompletionMode:    completionMode,
	}, nil
}

func parseVideoCreateResponse(
	body []byte,
	info runtimeErrorInfo,
) (*CreateVideoResult, *Error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: empty body",
			nil,
		)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: malformed JSON",
			nil,
		)
	}
	idRaw, ok := fields["id"]
	if !ok {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: missing id",
			nil,
		)
	}
	id := decodeOptionalString(idRaw)
	if strings.TrimSpace(id) == "" {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			"Invalid response: missing id",
			nil,
		)
	}

	result := &CreateVideoResult{InferenceID: id}
	for _, key := range []string{"url", "video_url", "videoUrl"} {
		if raw, exists := fields[key]; exists {
			if value := decodeOptionalString(raw); value != "" {
				result.VideoURL = value
				break
			}
		}
	}
	return result, nil
}
