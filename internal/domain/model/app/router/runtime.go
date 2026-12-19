package router

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

const defaultRuntimeID = "model-router"

// Runtime selects routes and runs chat attempts through the 631 middleware
// chain, implementing same-option retry and cross-channel fallback.
type Runtime struct {
	id      string
	routers []Router

	resolveRoutersFn func(context.Context, ResolveRoutersRequest) ([]Router, error)
	baseURL          string
	apiKey           string
	defaultHeaders   map[string]string
	modelParams      ModelParams
	userID           string
	workspaceID      string

	invoker Invoker
	tracer  trace.Tracer
	logger  *slog.Logger
	now     func() time.Time
	newID   func() string

	isImageOutputModel   func(context.Context, string) (bool, error)
	shouldFallback       func(context.Context, AttemptRecord) (bool, error)
	shouldRetry          func(context.Context, AttemptRecord, RetryContext) (bool, error)
	shouldStopFallback   func(context.Context, StopFallbackRequest) (bool, error)
	sortRouterOptions    func(context.Context, SortRouterOptionsRequest) ([]Option, error)
	maxSameOptionRetries int
	onAttempt            func(context.Context, AttemptRecord) error
	onAttemptDiscarded   func(context.Context, AttemptRecord) error
	onRouteSuccess       func(context.Context, RouteSuccess) error
}

// New constructs a RouterRuntime. When Options.Invoker is nil it builds an
// app.Invoker from the supplied 631 options (or embedded manifests when
// Registry is nil).
func New(options Options) (*Runtime, error) {
	invoker := options.Invoker
	if invoker == nil {
		built, err := app.New(app.Options{
			Registry:           options.Registry,
			QuotaChecker:       options.QuotaChecker,
			CredentialResolver: options.CredentialResolver,
			RateLimiter:        options.RateLimiter,
			UsageRecorder:      options.UsageRecorder,
			Tracer:             options.Tracer,
			HTTPClient:         options.HTTPClient,
			SSRFClient:         options.SSRFClient,
			SSRFConfig:         options.SSRFConfig,
			Logger:             options.Logger,
			StageHook:          options.StageHook,
			UsageRecordTimeout: options.UsageRecordTimeout,
			Now:                options.Now,
			Auth:               options.Auth,
		})
		if err != nil {
			return nil, newConfigError("failed to initialize model runtime", err)
		}
		invoker = built
	}

	id := strings.TrimSpace(options.ID)
	if id == "" {
		id = defaultRuntimeID
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	newID := options.NewID
	if newID == nil {
		newID = uuid.NewString
	}
	tracer := options.Tracer
	if tracer == nil {
		tracer = otel.Tracer("github.com/hardy-one/lobehub-native/internal/domain/model/app/router")
	}

	return &Runtime{
		id:                   id,
		routers:              append([]Router(nil), options.Routers...),
		resolveRoutersFn:     options.ResolveRouters,
		baseURL:              options.BaseURL,
		apiKey:               options.APIKey,
		defaultHeaders:       cloneStringMap(options.DefaultHeaders),
		modelParams:          cloneModelParams(options.ModelParams),
		userID:               options.UserID,
		workspaceID:          options.WorkspaceID,
		invoker:              invoker,
		tracer:               tracer,
		logger:               logger,
		now:                  now,
		newID:                newID,
		isImageOutputModel:   options.IsImageOutputModel,
		shouldFallback:       options.ShouldFallbackChatAttempt,
		shouldRetry:          options.ShouldRetryChatAttempt,
		shouldStopFallback:   options.ShouldStopFallback,
		sortRouterOptions:    options.SortRouterOptions,
		maxSameOptionRetries: options.MaxSameOptionRetries,
		onAttempt:            options.OnAttempt,
		onAttemptDiscarded:   options.OnAttemptDiscarded,
		onRouteSuccess:       options.OnRouteSuccess,
	}, nil
}

// Chat routes and executes one chat request. Normalized protocol events are
// emitted to emit only after an attempt produces visible output; discarded
// empty/interrupted attempts never leak buffered events. The returned Result
// is non-nil and carries every started attempt even when an error is returned.
func (r *Runtime) Chat(
	ctx context.Context,
	req ChatRequest,
	emit protocol.EmitFunc,
) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if emit == nil {
		emit = func(protocol.Event) error { return nil }
	}
	if r == nil {
		return nil, newConfigError("router runtime is nil", nil)
	}

	modelID, modelErr := requestModelID(req)
	if modelErr != nil {
		return nil, modelErr
	}

	userID := effectiveUserID(r, req)
	workspaceID := effectiveWorkspaceID(r, req)
	requestStart := r.now()
	requestID := r.newID()

	ctx, span := r.tracer.Start(
		ctx,
		"model.route",
		trace.WithAttributes(
			attribute.String("runtime.id", r.id),
			attribute.String("model", modelID),
			attribute.String("route.request_id", requestID),
		),
	)
	defer span.End()
	if traceID := metadataTraceID(req.Metadata); traceID != "" {
		span.SetAttributes(attribute.String("route.trace_id", traceID))
	}

	selection, err := r.selectRoute(ctx, req, modelID, userID, workspaceID)
	if err != nil {
		recordSpanError(span, err)
		return &Result{RequestID: requestID}, err
	}
	span.SetAttributes(attribute.String("route.router_id", selection.router.ID))

	holdReasoning, err := r.resolveHoldReasoning(ctx, req, modelID)
	if err != nil {
		recordSpanError(span, err)
		return &Result{RequestID: requestID, RouterID: selection.router.ID}, err
	}

	result := &Result{
		RequestID: requestID,
		RouterID:  selection.router.ID,
	}
	defer func() {
		result.Duration = maxDuration(0, r.now().Sub(requestStart))
	}()

	optionIndex := 0
	retryCount := 0
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			routeErr := newCanceledError(ctxErr, modelID, result.Attempts)
			routeErr.RouterID = selection.router.ID
			recordSpanError(span, routeErr)
			return result, routeErr
		}

		option := selection.options[optionIndex]
		attemptID := r.newID()
		record, attemptErr := r.runAttempt(
			ctx,
			selection.router,
			option,
			optionIndex,
			requestID,
			attemptID,
			modelID,
			req,
			holdReasoning,
			userID,
			workspaceID,
			emit,
		)
		result.Attempts = append(result.Attempts, record)
		addTokenUsage(&result.TotalUsage, record.Usage)
		r.notifyAttempt(ctx, record)
		recordIndex := len(result.Attempts) - 1

		switch record.Outcome {
		case OutcomeCompleted:
			r.notifyRouteSuccess(ctx, selection, record, userID, len(result.Attempts))
			serving := record
			result.Serving = &serving
			if record.Usage != nil {
				usage := *record.Usage
				result.ServingUsage = &usage
			}
			span.SetStatus(codes.Ok, "")
			return result, nil

		case OutcomeCancelled:
			cause := attemptErr
			if cause == nil {
				cause = ctx.Err()
			}
			if cause == nil {
				cause = context.Canceled
			}
			routeErr := newCanceledError(cause, modelID, result.Attempts)
			routeErr.RouterID = selection.router.ID
			routeErr.ChannelID = record.ChannelID
			recordSpanError(span, routeErr)
			return result, routeErr

		case OutcomeEmpty:
			if r.shouldFallback == nil {
				routeErr := attachAttemptContext(
					attemptErr,
					ErrorKindEmptyCompletion,
					modelID,
					selection.router.ID,
					record.ChannelID,
					result.Attempts,
				)
				recordSpanError(span, routeErr)
				return result, routeErr
			}
			nextIndex, replaced := r.resolveStreamReplacement(
				ctx,
				result,
				recordIndex,
				record,
				optionIndex,
				len(selection.options),
				&retryCount,
				requestStart,
			)
			if replaced {
				optionIndex = nextIndex
				continue
			}
			routeErr := attachAttemptContext(
				attemptErr,
				ErrorKindEmptyCompletion,
				modelID,
				selection.router.ID,
				record.ChannelID,
				result.Attempts,
			)
			recordSpanError(span, routeErr)
			return result, routeErr

		case OutcomeInterrupted:
			if record.Committed || r.shouldFallback == nil {
				recordSpanError(span, attemptErr)
				return result, attemptErr
			}
			nextIndex, replaced := r.resolveStreamReplacement(
				ctx,
				result,
				recordIndex,
				record,
				optionIndex,
				len(selection.options),
				&retryCount,
				requestStart,
			)
			if replaced {
				optionIndex = nextIndex
				continue
			}
			routeErr := &Error{
				Kind:      ErrorKindStreamInterrupted,
				Message:   "provider stream was interrupted",
				Model:     modelID,
				RouterID:  selection.router.ID,
				ChannelID: record.ChannelID,
				Attempts:  cloneAttempts(result.Attempts),
				Err:       attemptErr,
			}
			recordSpanError(span, routeErr)
			return result, routeErr

		case OutcomeFailed:
			if record.NonRetryable {
				recordSpanError(span, attemptErr)
				return result, attemptErr
			}
			if r.shouldStopFallback != nil {
				stop, stopErr := callShouldStopFallback(
					ctx,
					r.shouldStopFallback,
					StopFallbackRequest{
						Error:       attemptErr,
						Metadata:    model.CloneMetadata(req.Metadata),
						Model:       modelID,
						OptionIndex: optionIndex,
					},
				)
				if stopErr != nil {
					r.logWarn("router: shouldStopFallback callback failed: " + stopErr.Error())
				} else if stop {
					recordSpanError(span, attemptErr)
					return result, attemptErr
				}
			}
			if optionIndex+1 < len(selection.options) {
				optionIndex++
				continue
			}
			routeErr := &Error{
				Kind:      ErrorKindAllAttemptsFailed,
				Message:   fmt.Sprintf("all %d route attempts failed", len(result.Attempts)),
				Model:     modelID,
				RouterID:  selection.router.ID,
				ChannelID: record.ChannelID,
				Attempts:  cloneAttempts(result.Attempts),
				Err:       attemptErr,
			}
			recordSpanError(span, routeErr)
			return result, routeErr

		default:
			routeErr := &Error{
				Kind:      ErrorKindAllAttemptsFailed,
				Message:   fmt.Sprintf("unknown attempt outcome %q", record.Outcome),
				Model:     modelID,
				RouterID:  selection.router.ID,
				ChannelID: record.ChannelID,
				Attempts:  cloneAttempts(result.Attempts),
				Err:       attemptErr,
			}
			recordSpanError(span, routeErr)
			return result, routeErr
		}
	}
}

func (r *Runtime) resolveHoldReasoning(
	ctx context.Context,
	req ChatRequest,
	modelID string,
) (bool, error) {
	if req.HoldReasoning != nil {
		return *req.HoldReasoning, nil
	}
	if r.isImageOutputModel == nil {
		return false, nil
	}
	hold, err := r.isImageOutputModel(ctx, modelID)
	if err != nil {
		r.logWarn("router: isImageOutputModel callback failed: " + err.Error())
		return false, nil
	}
	return hold, nil
}

func (r *Runtime) resolveStream(req ChatRequest, rt *Router, option *Option) bool {
	stream := true
	if r.modelParams.Stream != nil {
		stream = *r.modelParams.Stream
	}
	if rt != nil && rt.ModelParams.Stream != nil {
		stream = *rt.ModelParams.Stream
	}
	if option != nil && option.ModelParams.Stream != nil {
		stream = *option.ModelParams.Stream
	}
	if req.Stream != nil {
		stream = *req.Stream
	}
	return stream
}

func (r *Runtime) resolveStreamReplacement(
	ctx context.Context,
	result *Result,
	recordIndex int,
	record AttemptRecord,
	optionIndex int,
	totalOptions int,
	retryCount *int,
	requestStart time.Time,
) (int, bool) {
	if r.shouldRetry != nil &&
		(r.maxSameOptionRetries <= 0 || *retryCount < r.maxSameOptionRetries) {
		retryContext := RetryContext{
			Elapsed:    maxDuration(0, r.now().Sub(requestStart)),
			RetryCount: *retryCount,
		}
		allow, err := callShouldRetry(ctx, r.shouldRetry, cloneAttemptRecord(record), retryContext)
		if err != nil {
			r.logWarn("router: shouldRetryChatAttempt callback failed: " + err.Error())
		} else if allow {
			*retryCount = *retryCount + 1
			discarded := markDiscarded(result, recordIndex, "retry")
			r.notifyAttemptDiscarded(ctx, discarded)
			return optionIndex, true
		}
	}

	if optionIndex+1 < totalOptions && r.shouldFallback != nil {
		allow, err := callShouldFallback(ctx, r.shouldFallback, cloneAttemptRecord(record))
		if err != nil {
			r.logWarn("router: shouldFallbackChatAttempt callback failed: " + err.Error())
		} else if allow {
			discarded := markDiscarded(result, recordIndex, "fallback")
			r.notifyAttemptDiscarded(ctx, discarded)
			return optionIndex + 1, true
		}
	}
	return optionIndex, false
}

func markDiscarded(result *Result, index int, reason string) AttemptRecord {
	result.Attempts[index].Discarded = true
	result.Attempts[index].DiscardedReason = reason
	return result.Attempts[index]
}

func (r *Runtime) runAttempt(
	ctx context.Context,
	rt Router,
	option Option,
	optionIndex int,
	requestID string,
	attemptID string,
	modelID string,
	req ChatRequest,
	holdReasoning bool,
	userID string,
	workspaceID string,
	emit protocol.EmitFunc,
) (AttemptRecord, error) {
	input, record, err := r.buildInvokeInput(
		rt,
		option,
		optionIndex,
		requestID,
		attemptID,
		modelID,
		req,
		userID,
		workspaceID,
	)
	if err != nil {
		now := r.now()
		record.StartedAt = now
		record.CompletedAt = now
		record.Outcome = OutcomeFailed
		record.Error = err
		record.NonRetryable = true
		fillErrorDetails(&record)
		return record, err
	}

	stream := &attemptStream{
		emit:          emit,
		holdReasoning: holdReasoning,
	}
	startedAt := r.now()
	record.StartedAt = startedAt

	invokeErr := r.invoker.Invoke(ctx, input, stream.emitEvent)
	completedAt := r.now()
	record.CompletedAt = completedAt
	record.Duration = maxDuration(0, completedAt.Sub(startedAt))
	record.FinishReason = stream.finishReason
	record.Usage = stream.tokenUsage()

	outcome, finalErr := stream.classifyOutcome(ctx, invokeErr, record.Streaming, modelID)
	record.Outcome = outcome
	record.Success = outcome == OutcomeCompleted && finalErr == nil
	record.Error = finalErr
	fillErrorDetails(&record)
	if record.ErrorKind == "" && outcome != OutcomeCompleted {
		if outcome == OutcomeCancelled {
			record.ErrorKind = string(ErrorKindCanceled)
		} else {
			record.ErrorKind = string(outcome)
		}
	}
	if finalErr != nil && outcome != OutcomeEmpty {
		record.NonRetryable, record.NonRetryableReason = classifyAttemptError(finalErr)
	}
	record.Committed = stream.committed
	return record, finalErr
}

func (r *Runtime) buildInvokeInput(
	rt Router,
	option Option,
	optionIndex int,
	requestID string,
	attemptID string,
	modelID string,
	req ChatRequest,
	userID string,
	workspaceID string,
) (app.InvokeInput, AttemptRecord, error) {
	provider := effectiveProvider(rt, option)
	apiType := effectiveAPIType(rt, option)
	protocolID := effectiveProtocol(rt, option)
	apiMode := effectiveAPIMode(rt, option)
	stream := r.resolveStream(req, &rt, &option)

	record := AttemptRecord{
		RequestID:   requestID,
		AttemptID:   attemptID,
		RuntimeID:   r.id,
		RouterID:    rt.ID,
		ChannelID:   option.ID,
		OptionIndex: optionIndex,
		APIType:     apiType,
		Provider:    provider,
		Protocol:    protocolID,
		Model:       modelID,
		Remark:      option.Remark,
		UserID:      userID,
		Streaming:   stream,
		Weight:      cloneFloat64(option.Weight),
		Metadata:    model.CloneMetadata(req.Metadata),
		ProviderParams: mergeAnyMaps(
			rt.ProviderParams,
			option.ProviderParams,
		),
	}

	if provider == "" {
		err := &Error{
			Kind:      ErrorKindInvalidConfiguration,
			Message:   fmt.Sprintf("router %q channel %q has no provider", rt.ID, option.ID),
			Model:     modelID,
			RouterID:  rt.ID,
			ChannelID: option.ID,
		}
		return app.InvokeInput{}, record, err
	}

	request := req.Request
	request.Model = modelID
	request.Stream = stream
	if request.Temperature == nil {
		request.Temperature = firstFloat64(
			option.ModelParams.Temperature,
			rt.ModelParams.Temperature,
			r.modelParams.Temperature,
		)
	}
	if request.MaxTokens == nil {
		request.MaxTokens = firstInt(
			option.ModelParams.MaxTokens,
			rt.ModelParams.MaxTokens,
			r.modelParams.MaxTokens,
		)
	}

	headers := mergeHeaders(
		r.defaultHeaders,
		rt.DefaultHeaders,
		option.DefaultHeaders,
		req.Headers,
	)
	apiKey := firstNonEmpty(option.APIKey, rt.APIKey, r.apiKey)
	baseURL := firstNonEmpty(option.BaseURL, rt.BaseURL, r.baseURL)

	input := app.InvokeInput{
		Provider: provider,
		Model:    modelID,
		Protocol: protocolID,
		APIMode:  apiMode,
		Credentials: model.Credential{
			APIKey:  apiKey,
			BaseURL: baseURL,
		},
		ExtraHeaders: headers,
		Request:      request,
		UserID:       userID,
		WorkspaceID:  workspaceID,
		Attempt: &model.UsageAttempt{
			RequestID:   requestID,
			AttemptID:   attemptID,
			RuntimeID:   r.id,
			RouterID:    rt.ID,
			ChannelID:   option.ID,
			OptionIndex: optionIndex,
			Metadata:    model.CloneMetadata(req.Metadata),
		},
	}
	return input, record, nil
}

type attemptStream struct {
	emit          protocol.EmitFunc
	holdReasoning bool

	buffered     []protocol.Event
	committed    bool
	visible      bool
	usage        *protocol.Usage
	finishReason string
	streamError  *protocol.Error
	emitErr      error
}

func (s *attemptStream) emitEvent(event protocol.Event) error {
	s.captureEvent(event)
	if !s.committed {
		s.buffered = append(s.buffered, event)
		if s.isVisible(event) {
			s.visible = true
			s.committed = true
			return s.flush()
		}
		return nil
	}
	if err := s.emit(event); err != nil {
		s.emitErr = err
		return err
	}
	return nil
}

func (s *attemptStream) captureEvent(event protocol.Event) {
	switch typed := event.(type) {
	case protocol.Usage:
		usage := typed
		s.usage = &usage
	case *protocol.Usage:
		if typed != nil {
			usage := *typed
			s.usage = &usage
		}
	case protocol.Done:
		s.finishReason = typed.FinishReason
	case *protocol.Done:
		if typed != nil {
			s.finishReason = typed.FinishReason
		}
	case protocol.Error:
		streamErr := typed
		s.streamError = &streamErr
	case *protocol.Error:
		if typed != nil {
			streamErr := *typed
			s.streamError = &streamErr
		}
	}
}

func (s *attemptStream) isVisible(event protocol.Event) bool {
	switch typed := event.(type) {
	case protocol.TextDelta:
		return strings.TrimSpace(typed.Text) != ""
	case *protocol.TextDelta:
		return typed != nil && strings.TrimSpace(typed.Text) != ""
	case protocol.ReasoningDelta:
		return !s.holdReasoning && strings.TrimSpace(typed.Text) != ""
	case *protocol.ReasoningDelta:
		return !s.holdReasoning && typed != nil && strings.TrimSpace(typed.Text) != ""
	case protocol.ToolCallDelta:
		return hasToolCallDelta(typed)
	case *protocol.ToolCallDelta:
		return typed != nil && hasToolCallDelta(*typed)
	default:
		return false
	}
}

func hasToolCallDelta(delta protocol.ToolCallDelta) bool {
	return delta.ID != "" || delta.Name != "" || delta.Arguments != "" || delta.Type != ""
}

func (s *attemptStream) flush() error {
	buffered := s.buffered
	s.buffered = nil
	for _, event := range buffered {
		if err := s.emit(event); err != nil {
			s.emitErr = err
			return err
		}
	}
	return nil
}

func (s *attemptStream) commit() error {
	if s.committed {
		return nil
	}
	s.committed = true
	return s.flush()
}

func (s *attemptStream) tokenUsage() *model.TokenUsage {
	return tokenUsageFromProtocol(s.usage)
}

func (s *attemptStream) classifyOutcome(
	ctx context.Context,
	invokeErr error,
	streaming bool,
	modelID string,
) (AttemptOutcome, error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		if invokeErr == nil {
			invokeErr = ctxErr
		}
		return OutcomeCancelled, invokeErr
	}
	if invokeErr != nil {
		if isCanceledError(invokeErr) {
			return OutcomeCancelled, invokeErr
		}
		if s.committed || isStreamError(invokeErr) {
			return OutcomeInterrupted, invokeErr
		}
		return OutcomeFailed, invokeErr
	}
	if s.streamError != nil {
		return OutcomeInterrupted, s.streamError
	}
	if s.committed || s.visible {
		return OutcomeCompleted, nil
	}
	if !streaming {
		if err := s.commit(); err != nil {
			return OutcomeInterrupted, err
		}
		return OutcomeCompleted, nil
	}
	if isRefusalFinishReason(s.finishReason) {
		return OutcomeEmpty, &Error{
			Kind:    ErrorKindModelRefusal,
			Message: "The model declined to answer this request.",
			Model:   modelID,
		}
	}
	return OutcomeEmpty, &Error{
		Kind:    ErrorKindEmptyCompletion,
		Message: "The model provider returned an empty completion.",
		Model:   modelID,
	}
}

func isCanceledError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var appErr *app.Error
	return errors.As(err, &appErr) && appErr.Kind == app.ErrorKindCanceled
}

func isStreamError(err error) bool {
	var appErr *app.Error
	return errors.As(err, &appErr) && appErr.Kind == app.ErrorKindUpstreamStream
}

func isRefusalFinishReason(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "blocklist", "content_filter", "prohibited_content", "refusal", "safety", "sensitive", "spii":
		return true
	default:
		return false
	}
}

func fillErrorDetails(record *AttemptRecord) {
	if record == nil || record.Error == nil {
		return
	}
	var appErr *app.Error
	if errors.As(record.Error, &appErr) && appErr != nil {
		record.ErrorKind = string(appErr.Kind)
		record.ErrorType = appErr.ErrorType
		record.StatusCode = appErr.StatusCode
		record.Category = appErr.Category
		return
	}
	var routeErr *Error
	if errors.As(record.Error, &routeErr) && routeErr != nil {
		record.ErrorKind = string(routeErr.Kind)
	}
}

func attachAttemptContext(
	err error,
	fallbackKind ErrorKind,
	modelID string,
	routerID string,
	channelID string,
	attempts []AttemptRecord,
) *Error {
	if typed, ok := AsError(err); ok {
		out := *typed
		if out.Model == "" {
			out.Model = modelID
		}
		if out.RouterID == "" {
			out.RouterID = routerID
		}
		if out.ChannelID == "" {
			out.ChannelID = channelID
		}
		out.Attempts = cloneAttempts(attempts)
		return &out
	}
	return &Error{
		Kind:      fallbackKind,
		Model:     modelID,
		RouterID:  routerID,
		ChannelID: channelID,
		Attempts:  cloneAttempts(attempts),
		Err:       err,
	}
}

func (r *Runtime) notifyAttempt(ctx context.Context, record AttemptRecord) {
	if r.onAttempt == nil {
		return
	}
	if err := callCallback(func() error {
		return r.onAttempt(ctx, cloneAttemptRecord(record))
	}); err != nil {
		r.logWarn("router: onAttempt callback failed: " + err.Error())
	}
}

func (r *Runtime) notifyAttemptDiscarded(ctx context.Context, record AttemptRecord) {
	if r.onAttemptDiscarded == nil {
		return
	}
	if err := callCallback(func() error {
		return r.onAttemptDiscarded(ctx, cloneAttemptRecord(record))
	}); err != nil {
		r.logWarn("router: onAttemptDiscarded callback failed: " + err.Error())
	}
}

func (r *Runtime) notifyRouteSuccess(
	ctx context.Context,
	selection *routeSelection,
	record AttemptRecord,
	userID string,
	attempts int,
) {
	if r.onRouteSuccess == nil {
		return
	}
	event := RouteSuccess{
		RequestID:      record.RequestID,
		AttemptID:      record.AttemptID,
		RuntimeID:      r.id,
		RouterID:       selection.router.ID,
		ChannelID:      record.ChannelID,
		OptionIndex:    record.OptionIndex,
		FirstChannelID: selection.firstChannelID,
		ChannelWeight:  cloneFloat64(record.Weight),
		Method:         MethodChat,
		Model:          record.Model,
		UserID:         userID,
		Weighted:       selection.weighted,
		Attempts:       attempts,
		Metadata:       model.CloneMetadata(record.Metadata),
	}
	if err := callCallback(func() error { return r.onRouteSuccess(ctx, event) }); err != nil {
		r.logWarn("router: onRouteSuccess callback failed: " + err.Error())
	}
}

func callShouldFallback(
	ctx context.Context,
	callback func(context.Context, AttemptRecord) (bool, error),
	record AttemptRecord,
) (bool, error) {
	var (
		allow bool
		err   error
	)
	panicErr := callCallback(func() error {
		allow, err = callback(ctx, record)
		return nil
	})
	if panicErr != nil {
		return false, panicErr
	}
	return allow, err
}

func callShouldRetry(
	ctx context.Context,
	callback func(context.Context, AttemptRecord, RetryContext) (bool, error),
	record AttemptRecord,
	retry RetryContext,
) (bool, error) {
	var (
		allow bool
		err   error
	)
	panicErr := callCallback(func() error {
		allow, err = callback(ctx, record, retry)
		return nil
	})
	if panicErr != nil {
		return false, panicErr
	}
	return allow, err
}

func callShouldStopFallback(
	ctx context.Context,
	callback func(context.Context, StopFallbackRequest) (bool, error),
	req StopFallbackRequest,
) (bool, error) {
	var (
		stop bool
		err  error
	)
	panicErr := callCallback(func() error {
		stop, err = callback(ctx, req)
		return nil
	})
	if panicErr != nil {
		return false, panicErr
	}
	return stop, err
}

func callCallback(fn func() error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("callback panicked: %v", recovered)
		}
	}()
	return fn()
}

func (r *Runtime) logWarn(message string) {
	if r != nil && r.logger != nil {
		r.logger.Warn(message)
	}
}

func recordSpanError(span trace.Span, err error) {
	if span == nil || err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

func effectiveUserID(r *Runtime, req ChatRequest) string {
	return firstNonEmpty(strings.TrimSpace(req.UserID), strings.TrimSpace(r.userID))
}

func effectiveWorkspaceID(r *Runtime, req ChatRequest) string {
	return firstNonEmpty(strings.TrimSpace(req.WorkspaceID), strings.TrimSpace(r.workspaceID))
}

func metadataTraceID(metadata map[string]any) string {
	if traceID, ok := metadata["traceId"].(string); ok {
		return traceID
	}
	if traceID, ok := metadata["trace_id"].(string); ok {
		return traceID
	}
	return ""
}

func mergeHeaders(maps ...map[string]string) map[string]string {
	var merged map[string]string
	for _, values := range maps {
		for key, value := range values {
			if key == "" {
				continue
			}
			if merged == nil {
				merged = make(map[string]string)
			}
			merged[http.CanonicalHeaderKey(key)] = value
		}
	}
	return merged
}

func mergeAnyMaps(maps ...map[string]any) map[string]any {
	var merged map[string]any
	for _, values := range maps {
		if len(values) == 0 {
			continue
		}
		if merged == nil {
			merged = make(map[string]any, len(values))
		}
		for key, value := range values {
			merged[key] = value
		}
	}
	return model.CloneMetadata(merged)
}

func cloneFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	out := *value
	return &out
}

func firstFloat64(values ...*float64) *float64 {
	for _, value := range values {
		if value != nil {
			return cloneFloat64(value)
		}
	}
	return nil
}

func firstInt(values ...*int) *int {
	for _, value := range values {
		if value != nil {
			copied := *value
			return &copied
		}
	}
	return nil
}

func maxDuration(minimum, value time.Duration) time.Duration {
	if value < minimum {
		return minimum
	}
	return value
}

func requestModelID(req ChatRequest) (string, *Error) {
	modelID := strings.TrimSpace(req.Request.Model)
	if modelID == "" {
		modelID = strings.TrimSpace(req.Model)
	}
	if modelID == "" {
		return "", newRequestError("model is required", "")
	}
	return modelID, nil
}

func cloneAttemptRecord(record AttemptRecord) AttemptRecord {
	out := record
	out.Metadata = model.CloneMetadata(record.Metadata)
	out.ProviderParams = model.CloneMetadata(record.ProviderParams)
	out.Usage = cloneTokenUsage(record.Usage)
	out.Weight = cloneFloat64(record.Weight)
	return out
}

func cloneAttempts(attempts []AttemptRecord) []AttemptRecord {
	if attempts == nil {
		return nil
	}
	out := make([]AttemptRecord, len(attempts))
	for i, record := range attempts {
		out[i] = cloneAttemptRecord(record)
	}
	return out
}
