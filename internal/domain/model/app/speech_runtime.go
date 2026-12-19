package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// Dedicated speech provider overrides (six TTS + three ASR) are dispatched in
// speech_override_dispatch.go; all other OpenAI-family providers use the
// generic /audio/speech and /audio/transcriptions paths below.

// SpeechRuntime implements the OpenAI-compatible speech runtime surface:
// text-to-speech (POST /audio/speech with binary or SSE responses) and
// speech-to-text (multipart POST /audio/transcriptions). It reuses the Layer
// 2B provider assembly (registry manifests, model overrides, auth headers,
// base URL priority, SSRF guard, tracing, error mapping, redaction) and the
// shared protected reference fetch.
type SpeechRuntime struct {
	assembler   Assembler
	registry    *providers.Registry
	credentials model.CredentialResolver
	tracer      trace.Tracer
	httpClient  *http.Client
	ssrfClient  *ssrf.Client
	logger      *slog.Logger
	limits      SpeechLimits
}

// NewSpeechRuntime constructs a SpeechRuntime. A nil Registry loads the
// embedded manifests and a nil SSRFClient builds the platform SSRF client from
// SSRFConfig or environment defaults, matching New and NewImageGenerator.
func NewSpeechRuntime(options SpeechOptions) (*SpeechRuntime, error) {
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
			"github.com/hardy-one/lobehub-native/internal/domain/model/app/speech",
		)
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &SpeechRuntime{
		assembler:   Assembler{Registry: registry},
		registry:    registry,
		credentials: options.CredentialResolver,
		tracer:      tracer,
		httpClient:  options.HTTPClient,
		ssrfClient:  ssrfClient,
		logger:      logger,
		limits:      options.Limits.withDefaults(),
	}, nil
}

type speechCallInput struct {
	Provider           string
	Model              string
	RequestModel       string
	Credentials        model.Credential
	EncryptedKeyVaults *string
	ExtraHeaders       map[string]string
	UserID             string
	WorkspaceID        string
	Attempt            *model.UsageAttempt
}

// assembleSpeech runs the shared Layer 2B assembly for a speech call:
// protocol resolution, credential resolution/decryption, Assembly.Build
// (base URL, auth header, manifest/model extra headers), and the base URL SSRF
// check. It mutates info with the resolved protocol and any resolved secret.
func (s *SpeechRuntime) assembleSpeech(
	ctx context.Context,
	span trace.Span,
	in speechCallInput,
	manifest providers.Provider,
	info *runtimeErrorInfo,
	secrets *[]string,
) (*Resolution, *Assembly, *Error) {
	input := InvokeInput{
		Provider:           manifest.ID,
		Model:              in.Model,
		Credentials:        in.Credentials,
		EncryptedKeyVaults: in.EncryptedKeyVaults,
		ExtraHeaders:       in.ExtraHeaders,
		UserID:             in.UserID,
		WorkspaceID:        in.WorkspaceID,
		Attempt:            in.Attempt,
	}
	resolution, err := s.assembler.Resolve(input)
	if err != nil {
		if typed, ok := AsError(err); ok {
			return nil, nil, redactAsTyped(typed, *secrets)
		}
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to resolve provider", err)
	}
	info.protocol = resolution.Protocol
	if span != nil {
		span.SetAttributes(attribute.String("protocol", string(resolution.Protocol)))
	}
	if !isOpenAIFamily(resolution.Protocol) {
		return nil, nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf(
				"provider %q protocol %q is not OpenAI-compatible for speech",
				manifest.ID,
				resolution.Protocol,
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
		s.credentials,
		s.logger,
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

	assembly, err := resolution.Build(input, cred)
	if err != nil {
		if typed, ok := AsError(err); ok {
			return nil, nil, redactAsTyped(typed, *secrets)
		}
		return nil, nil, info.err(ErrorKindInvalidInput, "failed to assemble provider", err)
	}

	if err := s.ssrfClient.ValidateURL(ctx, assembly.BaseURL); err != nil {
		if isCanceled(ctx, err) || ctx.Err() != nil {
			return nil, nil, canceledRequestError(*info, ctxErrOrSelf(ctx, err))
		}
		return nil, nil, info.err(
			ErrorKindSSRFBlocked,
			"request target blocked by SSRF policy",
			err,
		)
	}
	return resolution, assembly, nil
}

func speechRequestHeaders(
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

func (s *SpeechRuntime) executeSpeechRequest(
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
		return nil, info.err(ErrorKindInvalidInput, "failed to build speech request", nil)
	}
	for key, values := range headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}

	if err := s.ssrfClient.ValidateURL(ctx, req.URL.String()); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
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
	if s.httpClient != nil {
		response, doErr = s.httpClient.Do(req)
	} else {
		response, doErr = s.ssrfClient.Do(req)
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
		return nil, speechNetworkError(info, "upstream speech request failed", doErr)
	}
	if response == nil {
		return nil, speechNetworkError(info, "upstream speech request failed", nil)
	}
	return response, nil
}

func speechNetworkError(info runtimeErrorInfo, message string, cause error) *Error {
	out := info.err(ErrorKindUpstreamNetwork, message, cause)
	out.ErrorType = providers.ErrorProviderNetwork
	return out
}

func (s *SpeechRuntime) readSpeechResponseBody(
	ctx context.Context,
	response *http.Response,
	info runtimeErrorInfo,
) ([]byte, *Error) {
	if response.Body == nil {
		return nil, info.err(
			ErrorKindSpeechResponseInvalid,
			"Invalid speech response: empty response body",
			nil,
		)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, s.limits.MaxResponseBytes+1))
	if err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(info, ctxErrOrSelf(ctx, err))
		}
		return nil, speechNetworkError(info, "failed to read speech response", err)
	}
	if int64(len(payload)) > s.limits.MaxResponseBytes {
		return nil, info.err(
			ErrorKindSpeechResponseInvalid,
			"Invalid speech response: response body exceeds limit",
			nil,
		)
	}
	return payload, nil
}

func normalizeResponseFormat(raw string) (string, bool) {
	switch strings.TrimSpace(raw) {
	case "":
		return "", true
	case "json":
		return "json", true
	case "srt":
		return "srt", true
	case "text":
		return "text", true
	case "verbose_json":
		return "verbose_json", true
	case "vtt":
		return "vtt", true
	default:
		return "", false
	}
}
