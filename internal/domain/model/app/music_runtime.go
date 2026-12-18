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
	"net/url"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const falInputSchemaTTL = time.Hour

type falInputSchemaCacheEntry struct {
	expiresAt time.Time
	schema    *FalJSONSchema
}

// MusicRuntime implements the fal music generation surface:
// submit to the fal queue, single status/result queries, and polling. It
// reuses the Layer 2B provider manifest (fal auth header/capability), the
// shared credential resolver/decryption, and the platform SSRF client.
// Baseline: packages/model-runtime/src/providers/fal/createMusic.ts and
// packages/model-runtime/src/utils/musicPolling.ts.
type MusicRuntime struct {
	registry      *providers.Registry
	credentials   model.CredentialResolver
	tracer        trace.Tracer
	httpClient    *http.Client
	ssrfClient    *ssrf.Client
	logger        *slog.Logger
	limits        MusicLimits
	queueBaseURL  string
	modelsAPIURL  string
	loadSchema    FalInputSchemaLoader
	schemaCacheMu sync.Mutex
	schemaCache   map[string]falInputSchemaCacheEntry
}

// NewMusicRuntime constructs a MusicRuntime. A nil Registry loads embedded
// manifests and a nil SSRFClient builds the platform SSRF client from
// SSRFConfig or environment defaults, matching New/SpeechRuntime.
func NewMusicRuntime(options MusicOptions) (*MusicRuntime, error) {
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
		tracer = otel.Tracer("github.com/hardy-one/lobehub-native/internal/domain/model/app/music")
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	queueBaseURL := strings.TrimSpace(options.QueueBaseURL)
	if queueBaseURL == "" {
		queueBaseURL = FalQueueBaseURL
	}
	modelsAPIURL := strings.TrimSpace(options.ModelsAPIURL)
	if modelsAPIURL == "" {
		modelsAPIURL = FalModelsAPIURL
	}

	return &MusicRuntime{
		registry:     registry,
		credentials:  options.CredentialResolver,
		tracer:       tracer,
		httpClient:   options.HTTPClient,
		ssrfClient:   ssrfClient,
		logger:       logger,
		limits:       options.Limits.withDefaults(),
		queueBaseURL: queueBaseURL,
		modelsAPIURL: modelsAPIURL,
		loadSchema:   options.LoadInputSchema,
		schemaCache:  make(map[string]falInputSchemaCacheEntry),
	}, nil
}

type musicAuthInput struct {
	Provider           string
	Model              string
	Credentials        model.Credential
	EncryptedKeyVaults *string
	UserID             string
}

// prepareMusicCall validates the provider manifest, resolves credentials, and
// records redaction values / error metadata.
func (m *MusicRuntime) prepareMusicCall(
	ctx context.Context,
	in musicAuthInput,
	info *runtimeErrorInfo,
	secrets *[]string,
) (providers.Provider, model.Credential, *Error) {
	providerID := strings.TrimSpace(in.Provider)
	if providerID == "" {
		providerID = "fal"
	}
	info.provider = providerID
	manifest, ok := m.registry.Get(providerID)
	if !ok {
		return providers.Provider{}, model.Credential{}, info.err(
			ErrorKindUnknownProvider,
			fmt.Sprintf("unknown provider %q", providerID),
			nil,
		)
	}
	info.provider = manifest.ID
	info.protocol = manifest.Protocol
	info.authScheme = manifest.AuthScheme
	if manifest.ID != "fal" || !manifest.Capabilities.MusicGeneration {
		return providers.Provider{}, model.Credential{}, info.err(
			ErrorKindMusicUnsupported,
			fmt.Sprintf(
				"provider %q music generation is not supported by the fal music runtime",
				manifest.ID,
			),
			nil,
		)
	}

	credentialRequest := model.CredentialRequest{
		Provider:           manifest.ID,
		Model:              in.Model,
		UserID:             in.UserID,
		EncryptedKeyVaults: in.EncryptedKeyVaults,
	}
	cred, cause, prefix := resolveCredentialValues(
		ctx,
		m.credentials,
		m.logger,
		credentialRequest,
		in.Credentials,
	)
	if prefix != "" {
		detail := ""
		if cause != nil {
			detail = ": " + cause.Error()
		}
		return providers.Provider{}, model.Credential{}, info.err(
			ErrorKindCredentialsInvalid,
			prefix+detail,
			cause,
		)
	}
	if cred.APIKey != "" {
		*secrets = append(*secrets, cred.APIKey)
		info.secrets = append(info.secrets, cred.APIKey)
	}
	if (manifest.AuthScheme == providers.AuthHeader || manifest.AuthScheme == providers.AuthBearer) &&
		cred.APIKey == "" {
		return providers.Provider{}, model.Credential{}, info.err(
			ErrorKindCredentialsMissing,
			"provider credentials are missing",
			nil,
		)
	}
	return manifest, cred, nil
}

func (m *MusicRuntime) buildMusicHeaders(
	ctx context.Context,
	manifest providers.Provider,
	apiKey string,
	contentType string,
	extraHeaders map[string]string,
	info runtimeErrorInfo,
) (http.Header, *Error) {
	headers := make(http.Header)
	if contentType != "" {
		headers.Set("Content-Type", contentType)
	}
	applyHeaderMap(headers, manifest.ExtraHeaders)
	switch manifest.AuthScheme {
	case providers.AuthBearer:
		if apiKey != "" {
			headers.Set("Authorization", "Bearer "+apiKey)
		}
	case providers.AuthHeader:
		headerName := manifest.AuthHeader
		if headerName == "" {
			headerName = "Authorization"
		}
		if apiKey != "" {
			headers.Set(headerName, manifest.AuthPrefix+apiKey)
		}
	case providers.AuthNone:
	}
	for _, name := range sortedKeys(extraHeaders) {
		value := extraHeaders[name]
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

func validateFalSegments(value string) ([]string, bool) {
	if value == "" || strings.ContainsAny(value, "\\?#") {
		return nil, false
	}
	segments := strings.Split(value, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return nil, false
		}
		for _, r := range segment {
			if r <= 0x20 || r == 0x7f {
				return nil, false
			}
		}
	}
	return segments, true
}

func buildFalMusicURL(base string, segments ...string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("invalid fal base url")
	}
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, "/\\?#") {
			return "", errors.New("invalid fal url segment")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	for _, segment := range segments {
		path += "/" + segment
	}
	parsed.Path = path
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func musicNetworkError(info runtimeErrorInfo) *Error {
	out := info.err(ErrorKindUpstreamNetwork, "upstream music request failed", nil)
	out.ErrorType = providers.ErrorProviderNetwork
	return out
}

func (m *MusicRuntime) executeMusicRequest(
	ctx context.Context,
	method string,
	rawURL string,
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
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build music request", nil)
	}
	for key, values := range headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}

	if err := m.ssrfClient.ValidateURL(ctx, req.URL.String()); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		if errors.Is(err, ssrf.ErrBlocked) {
			return nil, info.err(
				ErrorKindSSRFBlocked,
				"request target blocked by SSRF policy",
				fmt.Errorf("request target blocked: %w", ssrf.ErrBlocked),
			)
		}
		return nil, info.err(ErrorKindSSRFBlocked, "request target blocked by SSRF policy", nil)
	}

	var (
		response *http.Response
		doErr    error
	)
	if m.httpClient != nil {
		response, doErr = m.httpClient.Do(req)
	} else {
		response, doErr = m.ssrfClient.Do(req)
	}
	if doErr != nil {
		if isCanceled(ctx, doErr) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, doErr))
		}
		if errors.Is(doErr, ssrf.ErrBlocked) {
			return nil, info.err(
				ErrorKindSSRFBlocked,
				"request target blocked by SSRF policy",
				fmt.Errorf("request target blocked: %w", ssrf.ErrBlocked),
			)
		}
		return nil, musicNetworkError(info)
	}
	if response == nil {
		return nil, musicNetworkError(info)
	}
	return response, nil
}

// doMusicHTTP executes one fal HTTP request with a per-request timeout,
// validates/guards the destination through the SSRF client, bounds the
// response body, and always closes the response body.
func (m *MusicRuntime) doMusicHTTP(
	ctx context.Context,
	method string,
	rawURL string,
	body []byte,
	headers http.Header,
	info runtimeErrorInfo,
	maxBytes int64,
) (int, []byte, *Error) {
	callCtx, cancel := context.WithTimeout(ctx, m.limits.RequestTimeout)
	defer cancel()
	response, typedErr := m.executeMusicRequest(callCtx, method, rawURL, body, headers, info)
	if typedErr != nil {
		return 0, nil, typedErr
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.Body == nil {
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			return response.StatusCode, nil, nil
		}
		return 0, nil, info.err(
			ErrorKindMusicResponseInvalid,
			"Invalid music response: empty response body",
			nil,
		)
	}
	payload, readErr := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if readErr != nil {
		if isCanceled(callCtx, readErr) || (ctx != nil && ctx.Err() != nil) {
			return 0, nil, canceledRequestError(info, ctxErrOrSelf(callCtx, readErr))
		}
		if errors.Is(readErr, ssrf.ErrResponseTooLarge) {
			if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
				return response.StatusCode, nil, nil
			}
			return 0, nil, info.err(
				ErrorKindMusicResponseInvalid,
				"Invalid music response: response body exceeds limit",
				nil,
			)
		}
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			return response.StatusCode, nil, nil
		}
		return 0, nil, musicNetworkError(info)
	}
	if int64(len(payload)) > maxBytes {
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			return response.StatusCode, nil, nil
		}
		return 0, nil, info.err(
			ErrorKindMusicResponseInvalid,
			"Invalid music response: response body exceeds limit",
			nil,
		)
	}
	return response.StatusCode, payload, nil
}

func parseFalErrorBody(payload []byte) any {
	if len(payload) == 0 {
		return nil
	}
	var decoded any
	if err := json.Unmarshal(payload, &decoded); err == nil {
		return decoded
	}
	return string(payload)
}

func falMusicHTTPError(
	status int,
	body any,
	raw []byte,
	model string,
	info runtimeErrorInfo,
) *Error {
	message := GetFalMusicErrorMessage(body, fmt.Sprintf("fal returned HTTP %d", status))
	return &Error{
		Kind:       ErrorKindUpstreamHTTP,
		Message:    redactText(message, info.secrets...),
		Provider:   info.provider,
		Model:      model,
		Protocol:   info.protocol,
		AuthScheme: info.authScheme,
		StatusCode: status,
		ErrorType:  ToFalMusicErrorType(status, body),
		Body:       redactBytes(raw, info.secrets...),
	}
}

func asMusicError(info runtimeErrorInfo, err error) *Error {
	if err == nil {
		return nil
	}
	if typed, ok := AsError(err); ok {
		return redactAsTyped(typed, info.secrets)
	}
	if isCanceledError(err) {
		return canceledRequestError(info, err)
	}
	return info.err(ErrorKindUpstreamNetwork, "music operation failed", err)
}

// CreateMusic submits one song to the fal queue and, depending on
// Options.WaitForCompletion, either returns a pending inference id or polls
// until completion. Every failure is a typed *Error.
func (m *MusicRuntime) CreateMusic(
	ctx context.Context,
	request CreateMusicRequest,
) (*CreateMusicResult, error) {
	if m == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "music runtime is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	providerID := strings.TrimSpace(request.Provider)
	if providerID == "" {
		providerID = "fal"
	}
	modelID := strings.TrimSpace(request.Model)
	secrets := make([]string, 0, 4)
	if request.Credentials.APIKey != "" {
		secrets = append(secrets, request.Credentials.APIKey)
	}
	if m.queueBaseURL != "" {
		secrets = append(secrets, m.queueBaseURL)
	}
	if m.modelsAPIURL != "" {
		secrets = append(secrets, m.modelsAPIURL)
	}

	ctx, span := m.tracer.Start(
		ctx,
		"model.music.create",
		trace.WithAttributes(
			attribute.String("provider", providerID),
			attribute.String("model", modelID),
		),
	)
	defer span.End()
	setAttemptSpanAttributes(span, request.Attempt)

	result, err := m.createMusic(ctx, request, providerID, modelID, &secrets)
	if err != nil {
		recordSpanError(span, err, secrets...)
		return nil, err
	}
	span.SetStatus(codes.Ok, "")
	return result, nil
}

func (m *MusicRuntime) createMusic(
	ctx context.Context,
	request CreateMusicRequest,
	providerID string,
	modelID string,
	secrets *[]string,
) (*CreateMusicResult, *Error) {
	info := runtimeErrorInfo{
		provider: providerID,
		model:    modelID,
		secrets:  append([]string(nil), (*secrets)...),
	}
	if modelID == "" {
		return nil, info.err(ErrorKindInvalidInput, "model is required", nil)
	}
	modelSegments, ok := validateFalSegments(modelID)
	if !ok || len(modelSegments) < 2 {
		return nil, info.err(ErrorKindInvalidInput, "invalid fal music endpoint", nil)
	}

	manifest, cred, typedErr := m.prepareMusicCall(ctx, musicAuthInput{
		Provider:           providerID,
		Model:              modelID,
		Credentials:        request.Credentials,
		EncryptedKeyVaults: request.EncryptedKeyVaults,
		UserID:             request.UserID,
	}, &info, secrets)
	if typedErr != nil {
		return nil, typedErr
	}
	info.provider = manifest.ID

	input := BuildFalMusicInput(modelID, request.Params)
	if !IsBuiltinFalMusicModel(modelID) {
		schema := m.loadFalInputSchema(ctx, modelID, manifest, cred.APIKey, info)
		if schema != nil {
			input = CoerceFalInput(input, schema)
		}
	}
	body, err := json.Marshal(input)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode fal music input", nil)
	}

	submitSegments := append([]string(nil), modelSegments...)
	submitURL, err := buildFalMusicURL(m.queueBaseURL, submitSegments...)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build fal music request URL", nil)
	}
	headers, headerErr := m.buildMusicHeaders(
		ctx,
		manifest,
		cred.APIKey,
		"application/json",
		request.ExtraHeaders,
		info,
	)
	if headerErr != nil {
		return nil, headerErr
	}

	status, payload, httpErr := m.doMusicHTTP(
		ctx,
		http.MethodPost,
		submitURL,
		body,
		headers,
		info,
		m.limits.MaxResponseBytes,
	)
	if httpErr != nil {
		return nil, httpErr
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		bodyValue := parseFalErrorBody(payload)
		return nil, falMusicHTTPError(status, bodyValue, payload, modelID, info)
	}
	if len(payload) == 0 {
		return nil, info.err(
			ErrorKindMusicResponseInvalid,
			"Invalid fal queue response: empty response body",
			nil,
		)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return nil, info.err(
			ErrorKindMusicResponseInvalid,
			"Invalid fal queue response: malformed JSON",
			nil,
		)
	}
	requestID, _ := decoded["request_id"].(string)
	if requestID == "" {
		out := info.err(ErrorKindMusicResponseInvalid, "fal returned no request id", nil)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	inferenceID := ToFalMusicInferenceID(modelID, requestID)

	if !request.Options.WaitForCompletion {
		result := &CreateMusicResult{
			Status:      MusicStatusPending,
			InferenceID: inferenceID,
		}
		if request.Route != nil {
			route := *request.Route
			result.Route = &route
		}
		return result, nil
	}

	polling := request.Options.MusicPollingOptions
	polling.Provider = manifest.ID
	polling.TaskID = inferenceID
	if polling.Model == "" {
		polling.Model = modelID
	}
	pollRequest := QueryMusicStatusRequest{
		InferenceID:        inferenceID,
		Provider:           manifest.ID,
		Model:              modelID,
		Credentials:        cred,
		EncryptedKeyVaults: request.EncryptedKeyVaults,
		ExtraHeaders:       request.ExtraHeaders,
		UserID:             request.UserID,
		WorkspaceID:        request.WorkspaceID,
		Attempt:            request.Attempt,
	}
	tracks, waitErr := WaitForMusicCompletion(
		ctx,
		func(pollCtx context.Context) (*PollMusicStatusResult, error) {
			pollResult, pollErr := m.queryMusicStatus(pollCtx, pollRequest, nil, secrets)
			if pollErr != nil {
				return nil, pollErr
			}
			return pollResult, nil
		},
		polling,
	)
	if waitErr != nil {
		return nil, asMusicError(info, waitErr)
	}
	return &CreateMusicResult{
		Status:      MusicStatusSuccess,
		InferenceID: inferenceID,
		Tracks:      tracks,
	}, nil
}

// QueryMusicStatus queries one queued fal music task once and normalizes the
// result to pending, success (tracks), or failed (message + error type).
func (m *MusicRuntime) QueryMusicStatus(
	ctx context.Context,
	request QueryMusicStatusRequest,
) (*PollMusicStatusResult, error) {
	if m == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "music runtime is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	providerID := strings.TrimSpace(request.Provider)
	if providerID == "" {
		providerID = "fal"
	}
	secrets := make([]string, 0, 4)
	if request.Credentials.APIKey != "" {
		secrets = append(secrets, request.Credentials.APIKey)
	}
	if m.queueBaseURL != "" {
		secrets = append(secrets, m.queueBaseURL)
	}
	if m.modelsAPIURL != "" {
		secrets = append(secrets, m.modelsAPIURL)
	}

	ctx, span := m.tracer.Start(
		ctx,
		"model.music.poll",
		trace.WithAttributes(
			attribute.String("provider", providerID),
			attribute.String("model", strings.TrimSpace(request.Model)),
		),
	)
	defer span.End()
	setAttemptSpanAttributes(span, request.Attempt)

	result, err := m.queryMusicStatus(ctx, request, span, &secrets)
	if err != nil {
		recordSpanError(span, err, secrets...)
		return nil, err
	}
	span.SetStatus(codes.Ok, "")
	return result, nil
}

// PollMusicStatus is an alias of QueryMusicStatus accepting a separated
// inference id and option set (baseline handlePollMusicStatus shape).
func (m *MusicRuntime) PollMusicStatus(
	ctx context.Context,
	inferenceID string,
	options PollMusicStatusOptions,
) (*PollMusicStatusResult, error) {
	return m.QueryMusicStatus(ctx, QueryMusicStatusRequest{
		InferenceID:        inferenceID,
		Provider:           options.Provider,
		Model:              options.Model,
		Credentials:        options.Credentials,
		EncryptedKeyVaults: options.EncryptedKeyVaults,
		ExtraHeaders:       options.ExtraHeaders,
		UserID:             options.UserID,
		WorkspaceID:        options.WorkspaceID,
		Attempt:            options.Attempt,
	})
}

func (m *MusicRuntime) queryMusicStatus(
	ctx context.Context,
	request QueryMusicStatusRequest,
	span trace.Span,
	secrets *[]string,
) (*PollMusicStatusResult, *Error) {
	providerID := strings.TrimSpace(request.Provider)
	if providerID == "" {
		providerID = "fal"
	}
	info := runtimeErrorInfo{
		provider: providerID,
		model:    strings.TrimSpace(request.Model),
		secrets:  append([]string(nil), (*secrets)...),
	}
	inferenceID := request.InferenceID
	if inferenceID == "" {
		return nil, info.err(ErrorKindInvalidInput, "inference id is required", nil)
	}
	endpoint, requestID, err := ParseFalMusicInferenceID(inferenceID)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, err.Error(), nil)
	}
	appID := ToFalAppID(endpoint)
	appSegments, ok := validateFalSegments(appID)
	if !ok || len(appSegments) != 2 {
		return nil, info.err(ErrorKindInvalidInput, "invalid fal music app id", nil)
	}
	requestSegments, ok := validateFalSegments(requestID)
	if !ok || len(requestSegments) != 1 {
		return nil, info.err(ErrorKindInvalidInput, "invalid fal music request id", nil)
	}
	info.model = appID

	manifest, cred, typedErr := m.prepareMusicCall(ctx, musicAuthInput{
		Provider:           providerID,
		Model:              appID,
		Credentials:        request.Credentials,
		EncryptedKeyVaults: request.EncryptedKeyVaults,
		UserID:             request.UserID,
	}, &info, secrets)
	if typedErr != nil {
		return nil, typedErr
	}
	info.provider = manifest.ID
	if span != nil {
		span.SetAttributes(attribute.String("protocol", string(manifest.Protocol)))
	}

	resultSegments := append([]string(nil), appSegments...)
	resultSegments = append(resultSegments, "requests", requestID)
	requestURL, err := buildFalMusicURL(m.queueBaseURL, resultSegments...)
	if err != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build fal music status URL", nil)
	}
	statusURL := requestURL + "/status"

	headers, headerErr := m.buildMusicHeaders(
		ctx,
		manifest,
		cred.APIKey,
		"application/json",
		request.ExtraHeaders,
		info,
	)
	if headerErr != nil {
		return nil, headerErr
	}

	statusCode, payload, httpErr := m.doMusicHTTP(
		ctx,
		http.MethodGet,
		statusURL,
		nil,
		headers,
		info,
		m.limits.MaxResponseBytes,
	)
	if httpErr != nil {
		return nil, httpErr
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		bodyValue := parseFalErrorBody(payload)
		errorType := ToFalMusicErrorType(statusCode, bodyValue)
		if errorType == providers.ErrorInvalidAPIKey || errorType == providers.ErrorInsufficientQuota {
			message := GetFalMusicErrorMessage(
				bodyValue,
				fmt.Sprintf("fal returned HTTP %d", statusCode),
			)
			return &PollMusicStatusResult{
				Status:     MusicStatusFailed,
				Error:      redactText(message, info.secrets...),
				ErrorType:  errorType,
				StatusCode: statusCode,
			}, nil
		}
		return nil, falMusicHTTPError(statusCode, bodyValue, payload, appID, info)
	}
	if len(payload) == 0 {
		return nil, info.err(
			ErrorKindMusicResponseInvalid,
			"Invalid fal status response: empty response body",
			nil,
		)
	}
	var statusDoc map[string]any
	if err := json.Unmarshal(payload, &statusDoc); err != nil {
		return nil, info.err(
			ErrorKindMusicResponseInvalid,
			"Invalid fal status response: malformed JSON",
			nil,
		)
	}
	statusValue, _ := statusDoc["status"].(string)
	if statusValue != "COMPLETED" {
		return &PollMusicStatusResult{Status: MusicStatusPending}, nil
	}
	statusError, _ := statusDoc["error"].(string)

	resultCode, resultPayload, resultErr := m.doMusicHTTP(
		ctx,
		http.MethodGet,
		requestURL,
		nil,
		headers,
		info,
		m.limits.MaxResponseBytes,
	)
	if resultErr != nil {
		return nil, resultErr
	}
	if resultCode < http.StatusOK || resultCode >= http.StatusMultipleChoices {
		bodyValue := parseFalErrorBody(resultPayload)
		fallback := statusError
		if fallback == "" {
			fallback = fmt.Sprintf("fal music task failed with HTTP %d", resultCode)
		}
		message := GetFalMusicErrorMessage(bodyValue, fallback)
		return &PollMusicStatusResult{
			Status:     MusicStatusFailed,
			Error:      redactText(message, info.secrets...),
			ErrorType:  ToFalMusicErrorType(resultCode, bodyValue),
			StatusCode: resultCode,
		}, nil
	}
	if len(resultPayload) == 0 {
		return nil, info.err(
			ErrorKindMusicResponseInvalid,
			"Invalid fal result response: empty response body",
			nil,
		)
	}
	var resultDoc any
	if err := json.Unmarshal(resultPayload, &resultDoc); err != nil {
		return nil, info.err(
			ErrorKindMusicResponseInvalid,
			"Invalid fal result response: malformed JSON",
			nil,
		)
	}
	tracks := ParseFalMusicOutput(resultDoc)
	if len(tracks) == 0 {
		return &PollMusicStatusResult{
			Status:    MusicStatusFailed,
			Error:     "fal returned no audio",
			ErrorType: providers.ErrorProviderBiz,
		}, nil
	}
	return &PollMusicStatusResult{
		Status: MusicStatusSuccess,
		Tracks: tracks,
	}, nil
}

func (m *MusicRuntime) loadFalInputSchema(
	ctx context.Context,
	endpoint string,
	manifest providers.Provider,
	apiKey string,
	info runtimeErrorInfo,
) *FalJSONSchema {
	if m.loadSchema != nil {
		schema, err := m.loadSchema(ctx, endpoint)
		if err != nil {
			m.logRedacted("failed to load fal input schema", info.secrets...)
			return nil
		}
		return schema
	}

	now := time.Now()
	m.schemaCacheMu.Lock()
	if cached, ok := m.schemaCache[endpoint]; ok && now.Before(cached.expiresAt) {
		schema := cached.schema
		m.schemaCacheMu.Unlock()
		return schema
	}
	m.schemaCacheMu.Unlock()

	schema := m.fetchFalInputSchema(ctx, endpoint, manifest, apiKey, info)

	m.schemaCacheMu.Lock()
	if schema != nil {
		m.schemaCache[endpoint] = falInputSchemaCacheEntry{
			expiresAt: time.Now().Add(falInputSchemaTTL),
			schema:    schema,
		}
	}
	m.schemaCacheMu.Unlock()
	return schema
}

func (m *MusicRuntime) fetchFalInputSchema(
	ctx context.Context,
	endpoint string,
	manifest providers.Provider,
	apiKey string,
	info runtimeErrorInfo,
) *FalJSONSchema {
	parsed, err := url.Parse(strings.TrimSpace(m.modelsAPIURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil
	}
	query := parsed.Query()
	query.Set("endpoint_id", endpoint)
	query.Set("expand", "openapi-3.0")
	parsed.RawQuery = query.Encode()

	headers, headerErr := m.buildMusicHeaders(
		ctx,
		manifest,
		apiKey,
		"",
		nil,
		info,
	)
	if headerErr != nil {
		return nil
	}
	statusCode, payload, httpErr := m.doMusicHTTP(
		ctx,
		http.MethodGet,
		parsed.String(),
		nil,
		headers,
		info,
		m.limits.MaxSchemaBytes,
	)
	if httpErr != nil || statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		m.logRedacted("failed to load fal input schema", info.secrets...)
		return nil
	}
	var page struct {
		Models []struct {
			EndpointID string          `json:"endpoint_id"`
			OpenAPI    json.RawMessage `json:"openapi"`
		} `json:"models"`
	}
	if err := json.Unmarshal(payload, &page); err != nil {
		return nil
	}
	for _, model := range page.Models {
		if model.EndpointID == endpoint {
			return ExtractFalInputSchema(model.OpenAPI, endpoint)
		}
	}
	return nil
}

func (m *MusicRuntime) logRedacted(message string, secrets ...string) {
	if m == nil || m.logger == nil {
		return
	}
	m.logger.Warn(redactText(message, secrets...))
}

// CheckCredentials verifies the key with fal's platform API, which rejects
// an invalid key with 401 without running (or billing) any model.
// Baseline: FalMusicClient.checkCredentials (createMusic.ts:362-372).
func (m *MusicRuntime) CheckCredentials(
	ctx context.Context,
	request CheckCredentialsRequest,
) error {
	if m == nil {
		return &Error{Kind: ErrorKindInvalidInput, Message: "music runtime is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	providerID := strings.TrimSpace(request.Provider)
	if providerID == "" {
		providerID = "fal"
	}
	secrets := make([]string, 0, 4)
	if request.Credentials.APIKey != "" {
		secrets = append(secrets, request.Credentials.APIKey)
	}
	if m.queueBaseURL != "" {
		secrets = append(secrets, m.queueBaseURL)
	}
	if m.modelsAPIURL != "" {
		secrets = append(secrets, m.modelsAPIURL)
	}
	ctx, span := m.tracer.Start(
		ctx,
		"model.music.check_credentials",
		trace.WithAttributes(attribute.String("provider", providerID)),
	)
	defer span.End()
	info := runtimeErrorInfo{
		provider: providerID,
		secrets:  append([]string(nil), secrets...),
	}
	manifest, cred, typedErr := m.prepareMusicCall(ctx, musicAuthInput{
		Provider:           providerID,
		Credentials:        request.Credentials,
		EncryptedKeyVaults: request.EncryptedKeyVaults,
		UserID:             request.UserID,
	}, &info, &secrets)
	if typedErr != nil {
		recordSpanError(span, typedErr, secrets...)
		return typedErr
	}
	info.provider = manifest.ID
	info.model = "fal"
	parsed, err := url.Parse(strings.TrimSpace(m.modelsAPIURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		out := info.err(ErrorKindInvalidInput, "failed to build fal credentials check URL", nil)
		recordSpanError(span, out, secrets...)
		return out
	}
	query := parsed.Query()
	query.Set("limit", "1")
	parsed.RawQuery = query.Encode()
	headers, headerErr := m.buildMusicHeaders(ctx, manifest, cred.APIKey, "", nil, info)
	if headerErr != nil {
		recordSpanError(span, headerErr, secrets...)
		return headerErr
	}
	statusCode, payload, httpErr := m.doMusicHTTP(
		ctx,
		http.MethodGet,
		parsed.String(),
		nil,
		headers,
		info,
		m.limits.MaxSchemaBytes,
	)
	if httpErr != nil {
		recordSpanError(span, httpErr, secrets...)
		return httpErr
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		bodyValue := parseFalErrorBody(payload)
		out := falMusicHTTPError(statusCode, bodyValue, payload, "fal", info)
		recordSpanError(span, out, secrets...)
		return out
	}
	span.SetStatus(codes.Ok, "")
	return nil
}
