package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
	"github.com/hardy-one/lobehub-native/internal/platform/telemetry"
)

// Stage identifies one position in the fixed middleware chain.
type Stage string

const (
	// StageTracing is the span creation and traceparent injection stage.
	StageTracing Stage = "tracing"
	// StageQuotaCheck invokes the QuotaChecker port.
	StageQuotaCheck Stage = "quota_check"
	// StageKeyVaultsDecrypt resolves and decrypts provider credentials.
	StageKeyVaultsDecrypt Stage = "key_vaults_decrypt"
	// StageSSRFGuard validates the outbound target URL.
	StageSSRFGuard Stage = "ssrf_guard"
	// StageRateLimit invokes the RateLimiter port.
	StageRateLimit Stage = "rate_limit"
	// StageProtocolInvoke builds, sends, and decodes the provider request.
	StageProtocolInvoke Stage = "protocol_invoke"
	// StageUsageExtract extracts usage and schedules async recording.
	StageUsageExtract Stage = "usage_extract"
)

// Options wires the injectable dependencies of an Invoker.
type Options struct {
	Registry           *providers.Registry
	QuotaChecker       model.QuotaChecker
	CredentialResolver model.CredentialResolver
	RateLimiter        model.RateLimiter
	UsageRecorder      model.UsageRecorder
	Tracer             trace.Tracer
	HTTPClient         *http.Client
	SSRFClient         *ssrf.Client
	SSRFConfig         *ssrf.Config
	Logger             *slog.Logger
	StageHook          func(Stage)
	UsageRecordTimeout time.Duration
	Now                func() time.Time
}

// Invoker executes the fixed model runtime middleware chain:
//
//	Tracing -> QuotaCheck -> KeyVaultsDecrypt -> SSRFGuard -> RateLimit ->
//	ProtocolInvoke -> UsageExtract & AsyncRecord
type Invoker struct {
	assembler          Assembler
	quota              model.QuotaChecker
	credentials        model.CredentialResolver
	rateLimiter        model.RateLimiter
	usageRecorder      model.UsageRecorder
	tracer             trace.Tracer
	httpClient         *http.Client
	ssrfClient         *ssrf.Client
	logger             *slog.Logger
	stageHook          func(Stage)
	usageRecordTimeout time.Duration
	now                func() time.Time
	usagePending       usageTracker
}

type handler func(ctx context.Context, state *invokeState) error

type invokeState struct {
	input       InvokeInput
	emit        protocol.EmitFunc
	resolution  *Resolution
	assembly    *Assembly
	credentials model.Credential
	usage       *protocol.Usage
	started     time.Time
}

// New constructs an Invoker. A nil Registry loads the embedded provider
// manifests and a nil SSRFClient builds the platform ssrf client from
// SSRFConfig (or environment defaults).
func New(options Options) (*Invoker, error) {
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
		tracer = otel.Tracer("github.com/hardy-one/lobehub-native/internal/domain/model/app")
	}

	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	timeout := options.UsageRecordTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	now := options.Now
	if now == nil {
		now = time.Now
	}

	return &Invoker{
		assembler:          Assembler{Registry: registry},
		quota:              options.QuotaChecker,
		credentials:        options.CredentialResolver,
		rateLimiter:        options.RateLimiter,
		usageRecorder:      options.UsageRecorder,
		tracer:             tracer,
		httpClient:         options.HTTPClient,
		ssrfClient:         ssrfClient,
		logger:             logger,
		stageHook:          options.StageHook,
		usageRecordTimeout: timeout,
		now:                now,
	}, nil
}

// NewInvoker is a convenience wrapper around New.
func NewInvoker(options Options) (*Invoker, error) {
	return New(options)
}

// Invoke runs one model invocation through the middleware chain. Events are
// emitted in provider stream order; a non-nil error is a typed *Error or, when
// the caller's emit callback fails, the callback's own error.
func (i *Invoker) Invoke(ctx context.Context, input InvokeInput, emit protocol.EmitFunc) error {
	if i == nil {
		return &Error{
			Kind:    ErrorKindInvalidInput,
			Message: "invoker is nil",
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if emit == nil {
		return &Error{
			Kind:     ErrorKindInvalidInput,
			Provider: strings.TrimSpace(input.Provider),
			Model:    strings.TrimSpace(input.Model),
			Message:  "emit callback is required",
		}
	}

	state := &invokeState{
		input:   input,
		emit:    emit,
		started: i.now(),
	}

	chain := handler(i.protocolInvokeHandler)
	chain = i.rateLimitMiddleware(chain)
	chain = i.ssrfMiddleware(chain)
	chain = i.keyVaultsMiddleware(chain)
	chain = i.quotaMiddleware(chain)
	chain = i.tracingMiddleware(chain)

	err := chain(ctx, state)
	if err == nil {
		return nil
	}
	if typed, ok := AsError(err); ok {
		return typed
	}
	return err
}

// Wait blocks until every asynchronously dispatched usage record has
// finished. It is intended for tests and graceful shutdown.
func (i *Invoker) Wait() {
	_ = i.WaitUsage(context.Background())
}

// WaitUsage waits until all in-flight usage records complete or ctx expires.
func (i *Invoker) WaitUsage(ctx context.Context) error {
	if i == nil {
		return nil
	}
	return i.usagePending.wait(ctx)
}

func (i *Invoker) stage(stage Stage) {
	if i != nil && i.stageHook != nil {
		i.stageHook(stage)
	}
}

func (i *Invoker) tracingMiddleware(next handler) handler {
	return func(ctx context.Context, state *invokeState) error {
		provider := strings.TrimSpace(state.input.Provider)
		modelID := strings.TrimSpace(state.input.Model)
		if modelID == "" {
			modelID = strings.TrimSpace(state.input.Request.Model)
		}

		ctx, span := i.tracer.Start(
			ctx,
			"model.invoke",
			trace.WithAttributes(
				attribute.String("provider", provider),
				attribute.String("model", modelID),
			),
		)
		defer span.End()

		i.stage(StageTracing)

		resolution, err := i.assembler.Resolve(state.input)
		if err != nil {
			recordSpanError(span, err, state.secretValues()...)
			return err
		}
		state.resolution = resolution
		span.SetAttributes(attribute.String("protocol", string(resolution.Protocol)))
		setAttemptSpanAttributes(span, state.input.Attempt)

		if err := next(ctx, state); err != nil {
			recordSpanError(span, err, state.secretValues()...)
			return err
		}
		span.SetStatus(codes.Ok, "")
		return nil
	}
}

func (i *Invoker) quotaMiddleware(next handler) handler {
	return func(ctx context.Context, state *invokeState) error {
		i.stage(StageQuotaCheck)
		if i.quota == nil {
			return next(ctx, state)
		}
		err := i.quota.Check(ctx, model.QuotaCheckRequest{
			Provider:    state.resolution.Manifest.ID,
			Model:       state.resolution.Model,
			UserID:      state.input.UserID,
			WorkspaceID: state.input.WorkspaceID,
		})
		if err != nil {
			return stageRejectionError(
				ErrorKindQuotaExceeded,
				"quota check rejected the request",
				state,
				err,
			)
		}
		return next(ctx, state)
	}
}

func (i *Invoker) keyVaultsMiddleware(next handler) handler {
	return func(ctx context.Context, state *invokeState) error {
		i.stage(StageKeyVaultsDecrypt)

		credential, err := i.resolveCredential(ctx, state)
		if err != nil {
			return err
		}
		state.credentials = credential

		assembly, err := state.resolution.Build(state.input, credential)
		if err != nil {
			return err
		}
		state.assembly = assembly
		return next(ctx, state)
	}
}

func (i *Invoker) resolveCredential(ctx context.Context, state *invokeState) (model.Credential, error) {
	resolution := state.resolution
	request := model.CredentialRequest{
		Provider:           resolution.Manifest.ID,
		Model:              resolution.Model,
		UserID:             state.input.UserID,
		EncryptedKeyVaults: state.input.EncryptedKeyVaults,
	}
	cred, cause, prefix := resolveCredentialValues(
		ctx,
		i.credentials,
		i.logger,
		request,
		state.input.Credentials,
	)
	if prefix != "" {
		return model.Credential{}, stageRejectionError(
			ErrorKindCredentialsInvalid,
			prefix,
			state,
			cause,
		)
	}
	return cred, nil
}

// resolveCredentialValues implements the shared KeyVaultsDecrypt resolution
// used by both the chat Invoker and the image generator: injected resolver
// first, otherwise platform/crypto decryption of EncryptedKeyVaults, then
// inline credential overrides applied field by field. A non-empty prefix
// identifies the failure stage and cause carries the underlying error.
func resolveCredentialValues(
	ctx context.Context,
	resolver model.CredentialResolver,
	logger *slog.Logger,
	request model.CredentialRequest,
	inline model.Credential,
) (model.Credential, error, string) {
	cred := model.Credential{}
	switch {
	case resolver != nil:
		resolved, err := resolver.Resolve(ctx, request)
		if err != nil {
			return model.Credential{}, err, "credential resolver failed"
		}
		cred = resolved
	case request.EncryptedKeyVaults != nil && *request.EncryptedKeyVaults != "":
		vaults, err := crypto.GetUserKeyVaultsWithLogger(
			request.EncryptedKeyVaults,
			request.UserID,
			logger,
		)
		if err != nil {
			return model.Credential{}, err, "key vaults decryption failed"
		}
		cred.APIKey = stringFromVaults(vaults, "apiKey")
		cred.AccessToken = stringFromVaults(vaults, "accessToken")
		cred.AppID = stringFromVaults(vaults, "appId")
		cred.BaseURL = firstNonEmptyString(
			stringFromVaults(vaults, "baseURL"),
			stringFromVaults(vaults, "endpoint"),
		)
		cred.Project = stringFromVaults(vaults, "project")
		cred.Region = stringFromVaults(vaults, "region")
		cred.AuthType = stringFromVaults(vaults, "authType")
		cred.Username = stringFromVaults(vaults, "username")
		cred.Password = stringFromVaults(vaults, "password")
		cred.CustomHeaders = stringMapFromVaults(vaults, "customHeaders")
	}

	if inline.APIKey != "" {
		cred.APIKey = inline.APIKey
	}
	if inline.AccessToken != "" {
		cred.AccessToken = inline.AccessToken
	}
	if inline.AppID != "" {
		cred.AppID = inline.AppID
	}
	if inline.BaseURL != "" {
		cred.BaseURL = inline.BaseURL
	}
	if inline.Project != "" {
		cred.Project = inline.Project
	}
	if inline.Region != "" {
		cred.Region = inline.Region
	}
	if inline.AuthType != "" {
		cred.AuthType = inline.AuthType
	}
	if inline.Username != "" {
		cred.Username = inline.Username
	}
	if inline.Password != "" {
		cred.Password = inline.Password
	}
	if len(inline.CustomHeaders) > 0 {
		copied := make(map[string]string, len(inline.CustomHeaders))
		for name, value := range inline.CustomHeaders {
			copied[name] = value
		}
		cred.CustomHeaders = copied
	}
	return cred, nil, ""
}

func (i *Invoker) ssrfMiddleware(next handler) handler {
	return func(ctx context.Context, state *invokeState) error {
		i.stage(StageSSRFGuard)
		if err := i.ssrfCheck(ctx, state, state.assembly.BaseURL); err != nil {
			return err
		}
		return next(ctx, state)
	}
}

func (i *Invoker) ssrfCheck(ctx context.Context, state *invokeState, rawURL string) error {
	if err := i.ssrfClient.ValidateURL(ctx, rawURL); err != nil {
		return stageRejectionError(
			ErrorKindSSRFBlocked,
			"request target blocked by SSRF policy",
			state,
			err,
		)
	}
	return nil
}

func (i *Invoker) rateLimitMiddleware(next handler) handler {
	return func(ctx context.Context, state *invokeState) error {
		i.stage(StageRateLimit)
		if i.rateLimiter == nil {
			return next(ctx, state)
		}
		err := i.rateLimiter.Allow(ctx, model.RateLimitRequest{
			Provider:    state.resolution.Manifest.ID,
			Model:       state.resolution.Model,
			UserID:      state.input.UserID,
			WorkspaceID: state.input.WorkspaceID,
		})
		if err != nil {
			return stageRejectionError(
				ErrorKindRateLimited,
				"rate limit rejected the request",
				state,
				err,
			)
		}
		return next(ctx, state)
	}
}

func (i *Invoker) protocolInvokeHandler(ctx context.Context, state *invokeState) error {
	i.stage(StageProtocolInvoke)
	err := i.protocolInvoke(ctx, state)
	i.stage(StageUsageExtract)
	i.dispatchUsage(ctx, state, err)
	return err
}

func (i *Invoker) protocolInvoke(ctx context.Context, state *invokeState) error {
	assembly := state.assembly
	if assembly == nil || assembly.Adapter == nil || assembly.Resolution == nil {
		return &Error{
			Kind:    ErrorKindInvalidInput,
			Message: "protocol assembly is missing",
		}
	}

	request, err := assembly.Adapter.BuildRequest(ctx, assembly.Request)
	if err != nil {
		if isCanceled(ctx, err) {
			return canceledError(state, ctxErrOrSelf(ctx, err))
		}
		if protocolErr := asProtocolError(err); protocolErr != nil {
			redacted := redactProtocolError(protocolErr, state.secretValues()...)
			return &Error{
				Kind:         ErrorKindInvalidInput,
				Provider:     assembly.Resolution.Manifest.ID,
				Model:        assembly.Resolution.Model,
				Protocol:     assembly.Resolution.Protocol,
				StatusCode:   redacted.StatusCode,
				Category:     redacted.Category,
				Code:         redacted.Code,
				UpstreamType: redacted.Type,
				RequestID:    redacted.RequestID,
				Body:         append([]byte(nil), redacted.Body...),
				Message:      redacted.Message,
				Err:          sanitizedCause(err, state.secretValues()...),
			}
		}
		return &Error{
			Kind:     ErrorKindInvalidInput,
			Provider: assembly.Resolution.Manifest.ID,
			Model:    assembly.Resolution.Model,
			Protocol: assembly.Resolution.Protocol,
			Message:  "failed to build provider request",
			Err:      sanitizedCause(err, state.secretValues()...),
		}
	}
	if request == nil {
		return &Error{
			Kind:     ErrorKindInvalidInput,
			Provider: assembly.Resolution.Manifest.ID,
			Model:    assembly.Resolution.Model,
			Protocol: assembly.Resolution.Protocol,
			Message:  "protocol adapter returned a nil request",
		}
	}

	injectTraceparent(ctx, request.Header)
	if err := i.ssrfCheck(ctx, state, request.URL.String()); err != nil {
		return err
	}

	response, err := i.doRequest(request)
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		if isCanceled(ctx, err) {
			return canceledError(state, ctxErrOrSelf(ctx, err))
		}
		return upstreamNetworkError(state, err)
	}
	if response == nil {
		return upstreamNetworkError(state, errors.New("nil HTTP response"))
	}
	if response.Body != nil {
		defer func() {
			_ = response.Body.Close()
		}()
	}

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return mapUpstreamError(state, protocol.DecodeHTTPError(response), true)
	}

	var (
		streamErr *protocol.Error
		emitErr   error
	)
	wrappedEmit := func(event protocol.Event) error {
		switch typed := event.(type) {
		case protocol.Usage:
			usage := typed
			state.usage = &usage
		case *protocol.Usage:
			if typed != nil {
				usage := *typed
				state.usage = &usage
			}
		case protocol.Error:
			redacted := redactProtocolError(&typed, state.secretValues()...)
			streamErr = redacted
			if err := state.emit(*redacted); err != nil {
				emitErr = err
				return err
			}
			return nil
		case *protocol.Error:
			if typed == nil {
				return nil
			}
			redacted := redactProtocolError(typed, state.secretValues()...)
			streamErr = redacted
			if err := state.emit(*redacted); err != nil {
				emitErr = err
				return err
			}
			return nil
		}
		if err := state.emit(event); err != nil {
			emitErr = err
			return err
		}
		return nil
	}

	decodeErr := assembly.Adapter.DecodeResponse(ctx, response, wrappedEmit)
	if emitErr != nil {
		if isCanceled(ctx, emitErr) {
			return canceledError(state, ctxErrOrSelf(ctx, emitErr))
		}
		return emitErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return canceledError(state, ctxErr)
	}
	if isCanceled(ctx, decodeErr) {
		return canceledError(state, decodeErr)
	}
	if decodeErr != nil {
		if protocolErr := asProtocolError(decodeErr); protocolErr != nil {
			return mapUpstreamError(state, protocolErr, false)
		}
		return upstreamStreamError(state, decodeErr, response.StatusCode)
	}
	if streamErr != nil {
		return mapUpstreamError(state, streamErr, false)
	}
	return nil
}

func (i *Invoker) doRequest(request *http.Request) (*http.Response, error) {
	if i.httpClient != nil {
		return i.httpClient.Do(request)
	}
	return i.ssrfClient.Do(request)
}

func (i *Invoker) dispatchUsage(ctx context.Context, state *invokeState, invokeErr error) {
	if i == nil || i.usageRecorder == nil || state == nil || state.resolution == nil {
		return
	}

	outcome := model.UsageOutcomeSuccess
	errorKind := ""
	errorType := ""
	statusCode := 0
	if invokeErr != nil {
		outcome = model.UsageOutcomeError
		if typed, ok := AsError(invokeErr); ok {
			if typed.Kind == ErrorKindCanceled {
				outcome = model.UsageOutcomeCanceled
			}
			errorKind = string(typed.Kind)
			errorType = string(typed.ErrorType)
			statusCode = typed.StatusCode
		} else if isCanceled(ctx, invokeErr) {
			outcome = model.UsageOutcomeCanceled
		}
	}

	record := model.UsageRecord{
		Provider:   state.resolution.Manifest.ID,
		Model:      state.resolution.Model,
		Protocol:   string(state.resolution.Protocol),
		Usage:      tokenUsageFromProtocol(state.usage),
		Outcome:    outcome,
		ErrorKind:  errorKind,
		ErrorType:  errorType,
		StatusCode: statusCode,
		Duration:   i.now().Sub(state.started),
		Attempt:    cloneUsageAttempt(state.input.Attempt),
	}
	secrets := state.secretValues()

	i.usagePending.add()
	go func() {
		defer i.usagePending.done()
		defer func() {
			if recovered := recover(); recovered != nil {
				i.logRedacted(
					fmt.Sprintf("model runtime: usage recorder panicked: %v", recovered),
					secrets...,
				)
			}
		}()

		recordCtx, cancel := context.WithTimeout(
			context.WithoutCancel(ctx),
			i.usageRecordTimeout,
		)
		defer cancel()

		if err := i.usageRecorder.Record(recordCtx, record); err != nil {
			i.logRedacted("model runtime: usage recorder failed: "+err.Error(), secrets...)
		}
	}()
}

func (i *Invoker) logRedacted(message string, secrets ...string) {
	if i == nil || i.logger == nil {
		return
	}
	i.logger.Warn(redactText(message, secrets...))
}

func recordSpanError(span trace.Span, err error, secrets ...string) {
	if span == nil || err == nil {
		return
	}
	text := redactText(err.Error(), secrets...)
	if text == err.Error() {
		span.RecordError(err)
	} else {
		span.RecordError(errors.New(text))
	}
	span.SetStatus(codes.Error, text)
	if typed, ok := AsError(err); ok {
		span.SetAttributes(attribute.String("error.kind", string(typed.Kind)))
		if typed.ErrorType != "" {
			span.SetAttributes(attribute.String("error.type", string(typed.ErrorType)))
		}
		if typed.StatusCode != 0 {
			span.SetAttributes(
				attribute.Int("http.response.status_code", typed.StatusCode),
			)
		}
	}
}

func injectTraceparent(ctx context.Context, headers http.Header) {
	if headers == nil {
		return
	}
	telemetry.InjectTraceparent(ctx, headers)
	if headers.Get("traceparent") != "" {
		return
	}
	if spanContext := trace.SpanContextFromContext(ctx); spanContext.IsValid() {
		propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(headers))
	}
}

func setAttemptSpanAttributes(span trace.Span, attempt *model.UsageAttempt) {
	if span == nil || attempt == nil {
		return
	}
	attributes := make([]attribute.KeyValue, 0, 8)
	appendStringAttribute := func(key, value string) {
		if value == "" {
			return
		}
		attributes = append(attributes, attribute.String(key, value))
	}
	appendStringAttribute("route.request_id", attempt.RequestID)
	appendStringAttribute("route.attempt_id", attempt.AttemptID)
	appendStringAttribute("route.runtime_id", attempt.RuntimeID)
	appendStringAttribute("route.router_id", attempt.RouterID)
	appendStringAttribute("route.channel_id", attempt.ChannelID)
	attributes = append(attributes, attribute.Int("route.option_index", attempt.OptionIndex))
	if traceID, ok := attempt.Metadata["traceId"].(string); ok {
		appendStringAttribute("route.trace_id", traceID)
	} else if traceID, ok := attempt.Metadata["trace_id"].(string); ok {
		appendStringAttribute("route.trace_id", traceID)
	}
	if encoded := encodeMetadataAttribute(attempt.Metadata); encoded != "" {
		appendStringAttribute("route.metadata", encoded)
	}
	span.SetAttributes(attributes...)
}

func encodeMetadataAttribute(metadata map[string]any) string {
	if len(metadata) == 0 {
		return ""
	}
	encoded, err := json.Marshal(metadata)
	if err != nil || len(encoded) > 8192 {
		return ""
	}
	return string(encoded)
}

func cloneUsageAttempt(in *model.UsageAttempt) *model.UsageAttempt {
	if in == nil {
		return nil
	}
	out := *in
	out.Metadata = model.CloneMetadata(in.Metadata)
	return &out
}

func stageRejectionError(
	kind ErrorKind,
	prefix string,
	state *invokeState,
	cause error,
) *Error {
	message := prefix
	secrets := state.secretValues()
	if cause != nil {
		if detail := strings.TrimSpace(redactText(cause.Error(), secrets...)); detail != "" {
			message = prefix + ": " + detail
		}
	}
	result := &Error{
		Kind:    kind,
		Message: message,
		Err:     sanitizedCause(cause, secrets...),
	}
	if state != nil && state.resolution != nil {
		result.Provider = state.resolution.Manifest.ID
		result.Model = state.resolution.Model
		result.Protocol = state.resolution.Protocol
		result.AuthScheme = state.resolution.AuthScheme
	} else if state != nil {
		result.Provider = strings.TrimSpace(state.input.Provider)
		result.Model = strings.TrimSpace(state.input.Model)
	}
	return result
}

func canceledError(state *invokeState, cause error) *Error {
	message := "request canceled"
	secrets := state.secretValues()
	if cause != nil {
		if detail := strings.TrimSpace(redactText(cause.Error(), secrets...)); detail != "" {
			message = detail
		}
	}
	result := &Error{
		Kind:    ErrorKindCanceled,
		Message: message,
		Err:     sanitizedCause(cause, secrets...),
	}
	if state != nil && state.resolution != nil {
		result.Provider = state.resolution.Manifest.ID
		result.Model = state.resolution.Model
		result.Protocol = state.resolution.Protocol
	} else if state != nil {
		result.Provider = strings.TrimSpace(state.input.Provider)
		result.Model = strings.TrimSpace(state.input.Model)
	}
	return result
}

func upstreamNetworkError(state *invokeState, cause error) *Error {
	secrets := state.secretValues()
	message := "upstream network error"
	if cause != nil {
		if detail := strings.TrimSpace(redactText(cause.Error(), secrets...)); detail != "" {
			message = detail
		}
	}
	return &Error{
		Kind:      ErrorKindUpstreamNetwork,
		Provider:  state.resolution.Manifest.ID,
		Model:     state.resolution.Model,
		Protocol:  state.resolution.Protocol,
		ErrorType: providers.ErrorProviderNetwork,
		Message:   message,
		Err:       sanitizedCause(cause, secrets...),
	}
}

func upstreamStreamError(state *invokeState, cause error, statusCode int) *Error {
	secrets := state.secretValues()
	message := "provider stream decode failed"
	if cause != nil {
		if detail := strings.TrimSpace(redactText(cause.Error(), secrets...)); detail != "" {
			message = detail
		}
	}
	return &Error{
		Kind:       ErrorKindUpstreamStream,
		Provider:   state.resolution.Manifest.ID,
		Model:      state.resolution.Model,
		Protocol:   state.resolution.Protocol,
		StatusCode: statusCode,
		Category:   protocol.ErrorCategoryStream,
		ErrorType:  providers.ErrorStreamChunk,
		Message:    message,
		Err:        sanitizedCause(cause, secrets...),
	}
}

func mapUpstreamError(state *invokeState, protocolErr *protocol.Error, isHTTP bool) *Error {
	if protocolErr == nil {
		protocolErr = &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "empty upstream error",
		}
	}
	secrets := state.secretValues()
	redacted := redactProtocolError(protocolErr, secrets...)
	errorType, matched := matchErrorMapping(state.resolution.Manifest.ErrorMapping, redacted)
	if !matched {
		errorType = defaultErrorType(redacted.Category)
	}
	kind := ErrorKindUpstreamStream
	if isHTTP {
		kind = ErrorKindUpstreamHTTP
	}
	return &Error{
		Kind:         kind,
		Provider:     state.resolution.Manifest.ID,
		Model:        state.resolution.Model,
		Protocol:     state.resolution.Protocol,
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

func matchErrorMapping(
	rules []providers.ErrorMappingRule,
	err *protocol.Error,
) (providers.ErrorType, bool) {
	if err == nil {
		return "", false
	}
	for _, rule := range rules {
		if rule.HTTPStatus != 0 && rule.HTTPStatus != err.StatusCode {
			continue
		}
		if rule.Code != "" {
			upstreamCode := err.Code
			if upstreamCode == "" {
				upstreamCode = err.Type
			}
			if !strings.EqualFold(strings.TrimSpace(upstreamCode), rule.Code) {
				continue
			}
		}
		if rule.MessageContains != "" &&
			!strings.Contains(strings.ToLower(err.Message), strings.ToLower(rule.MessageContains)) {
			continue
		}
		return rule.ErrorType, true
	}
	return "", false
}

func defaultErrorType(category protocol.ErrorCategory) providers.ErrorType {
	switch category {
	case protocol.ErrorCategoryAuthentication:
		return providers.ErrorInvalidAPIKey
	case protocol.ErrorCategoryPermission:
		return providers.ErrorPermissionDenied
	case protocol.ErrorCategoryNotFound:
		return providers.ErrorModelNotFound
	case protocol.ErrorCategoryRequestTooLarge:
		return providers.ErrorRequestBodyTooLarge
	case protocol.ErrorCategoryRateLimit:
		return providers.ErrorRateLimitExceeded
	case protocol.ErrorCategoryQuota:
		return providers.ErrorInsufficientQuota
	case protocol.ErrorCategoryContextLength:
		return providers.ErrorContextWindowExceeded
	case protocol.ErrorCategoryStream:
		return providers.ErrorStreamChunk
	default:
		return providers.ErrorProviderBiz
	}
}

func asProtocolError(err error) *protocol.Error {
	if err == nil {
		return nil
	}
	var pointer *protocol.Error
	if errors.As(err, &pointer) {
		return pointer
	}
	var value protocol.Error
	if errors.As(err, &value) {
		return &value
	}
	return nil
}

func isCanceled(ctx context.Context, err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return ctx != nil && ctx.Err() != nil
}

func ctxErrOrSelf(ctx context.Context, err error) error {
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
	}
	return err
}

func (state *invokeState) secretValues() []string {
	if state == nil {
		return nil
	}
	values := make([]string, 0, 2)
	if state.credentials.APIKey != "" {
		values = append(values, state.credentials.APIKey)
	}
	if state.input.Credentials.APIKey != "" {
		values = append(values, state.input.Credentials.APIKey)
	}
	return values
}

func tokenUsageFromProtocol(usage *protocol.Usage) *model.TokenUsage {
	if usage == nil {
		return nil
	}
	return &model.TokenUsage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
		CachedTokens:     usage.CachedTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		ReasoningTokens:  usage.ReasoningTokens,
	}
}

func stringFromVaults(values map[string]any, key string) string {
	raw, ok := values[key]
	if !ok {
		return ""
	}
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	return text
}

// stringMapFromVaults extracts a map[string]string field (for example the
// ComfyUI keyVaults `customHeaders`) from decrypted KeyVaults. Non-string
// entries are ignored rather than stringified so malformed vault payloads
// cannot inject unintended header values.
func stringMapFromVaults(values map[string]any, key string) map[string]string {
	raw, ok := values[key]
	if !ok || raw == nil {
		return nil
	}
	source, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(source))
	for name, item := range source {
		value, isString := item.(string)
		if !isString {
			continue
		}
		out[name] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

type usageTracker struct {
	mu      sync.Mutex
	pending int
	zero    chan struct{}
}

func (t *usageTracker) add() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending == 0 {
		t.zero = make(chan struct{})
	}
	t.pending++
}

func (t *usageTracker) done() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending == 0 {
		return
	}
	t.pending--
	if t.pending == 0 && t.zero != nil {
		close(t.zero)
	}
}

func (t *usageTracker) wait(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	t.mu.Lock()
	if t.pending == 0 {
		t.mu.Unlock()
		return nil
	}
	zero := t.zero
	t.mu.Unlock()
	select {
	case <-zero:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
