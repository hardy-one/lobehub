package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// speechOverrideConfig is the resolved provider assembly for a dedicated
// speech provider override. It mirrors the parts of Assembly the overrides
// need (base URL, manifest/model headers, caller headers, resolved
// credentials) while bypassing the OpenAI-family protocol gate because these
// providers use native endpoints (adapter manifests or Gemini).
type speechOverrideConfig struct {
	resolution   *Resolution
	baseURL      string
	headers      http.Header
	extraHeaders map[string]string
	cred         model.Credential
}

// requestHeaders merges manifest/model headers, then the provider auth
// headers, then validated caller extra headers. The resulting header set is
// copied for each request and never mutated in place.
func (c *speechOverrideConfig) requestHeaders(auth map[string]string) http.Header {
	headers := make(http.Header)
	if c != nil && c.headers != nil {
		headers = c.headers.Clone()
	}
	for _, key := range sortedKeys(auth) {
		headers.Set(key, auth[key])
	}
	if c != nil {
		for _, key := range sortedKeys(c.extraHeaders) {
			headers.Set(key, c.extraHeaders[key])
		}
	}
	return headers
}

// setupSpeechOverride resolves credentials and builds the shared provider
// assembly for a dedicated speech override: credential resolver/KeyVaults
// decryption, inline overlays, manifest+model base URL priority, header
// merging/validation, base URL validation, and the initial SSRF check.
func (s *SpeechRuntime) setupSpeechOverride(
	ctx context.Context,
	span trace.Span,
	in speechCallInput,
	manifest providers.Provider,
	info *runtimeErrorInfo,
	secrets *[]string,
	requireCredential func(model.Credential, runtimeErrorInfo) *Error,
	normalizeBaseURL func(string) string,
) (*speechOverrideConfig, *Error) {
	info.provider = manifest.ID
	info.authScheme = manifest.AuthScheme
	info.protocol = manifest.Protocol
	if span != nil {
		span.SetAttributes(attribute.String("protocol", string(manifest.Protocol)))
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
		return nil, info.err(ErrorKindCredentialsInvalid, prefix+detail, cause)
	}
	for _, secret := range []string{cred.APIKey, cred.AccessToken} {
		if secret == "" {
			continue
		}
		*secrets = append(*secrets, secret)
		info.secrets = append(info.secrets, secret)
	}
	if requireCredential != nil {
		if err := requireCredential(cred, *info); err != nil {
			return nil, err
		}
	}

	resolution := &Resolution{
		Manifest:   manifest,
		Model:      in.Model,
		Protocol:   manifest.Protocol,
		AuthScheme: manifest.AuthScheme,
	}
	if override, exists := manifest.ModelOverrides[in.Model]; exists {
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
	if err := s.ssrfClient.ValidateURL(ctx, baseURL); err != nil {
		if isCanceled(ctx, err) || ctx.Err() != nil {
			return nil, canceledRequestError(*info, ctxErrOrSelf(ctx, err))
		}
		return nil, info.err(ErrorKindSSRFBlocked, "request target blocked by SSRF policy", err)
	}

	headers := make(http.Header)
	applyHeaderMap(headers, manifest.ExtraHeaders)
	if resolution.ModelOverride != nil {
		applyHeaderMap(headers, resolution.ModelOverride.ExtraHeaders)
	}
	extraHeaders := make(map[string]string, len(in.ExtraHeaders))
	for _, name := range sortedKeys(in.ExtraHeaders) {
		value := in.ExtraHeaders[name]
		if err := validateHeader(name, value); err != nil {
			return nil, info.err(
				ErrorKindInvalidInput,
				fmt.Sprintf("invalid extra header %q", name),
				nil,
			)
		}
		extraHeaders[name] = value
	}

	return &speechOverrideConfig{
		resolution:   resolution,
		baseURL:      baseURL,
		headers:      headers,
		extraHeaders: extraHeaders,
		cred:         cred,
	}, nil
}

func speechRequireAPIKey(cred model.Credential, info runtimeErrorInfo) *Error {
	if strings.TrimSpace(cred.APIKey) != "" {
		return nil
	}
	out := info.err(ErrorKindCredentialsMissing, "provider API key is missing", nil)
	out.ErrorType = providers.ErrorInvalidAPIKey
	return out
}

func speechRequireDoubaoCredentials(cred model.Credential, info runtimeErrorInfo) *Error {
	if strings.TrimSpace(cred.APIKey) != "" {
		return nil
	}
	if strings.TrimSpace(cred.AppID) != "" && strings.TrimSpace(cred.AccessToken) != "" {
		return nil
	}
	out := info.err(
		ErrorKindCredentialsMissing,
		"Doubao Speech needs an API Key, or an App ID together with its Access Token",
		nil,
	)
	out.ErrorType = providers.ErrorInvalidAPIKey
	return out
}

// executeSpeechMethod executes one speech HTTP request with SSRF validation
// on the final URL and consistent cancellation/network error mapping.
func (s *SpeechRuntime) executeSpeechMethod(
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
		return nil, info.err(ErrorKindInvalidInput, "failed to build speech request", nil)
	}
	for key, values := range headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if err := s.ssrfClient.ValidateURL(ctx, req.URL.String()); err != nil {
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
	if s.httpClient != nil {
		response, doErr = s.httpClient.Do(req)
	} else {
		response, doErr = s.ssrfClient.Do(req)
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
		return nil, speechNetworkError(info, "upstream speech request failed", doErr)
	}
	if response == nil {
		return nil, speechNetworkError(info, "upstream speech request failed", nil)
	}
	return response, nil
}

func closeSpeechResponse(response *http.Response) {
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
}

func speechRequestID(headers http.Header, names ...string) string {
	if headers == nil {
		return ""
	}
	for _, name := range names {
		if value := strings.TrimSpace(headers.Get(name)); value != "" {
			return value
		}
	}
	if value := strings.TrimSpace(headers.Get("x-request-id")); value != "" {
		return value
	}
	return strings.TrimSpace(headers.Get("request-id"))
}

func newSpeechOverrideError(
	info runtimeErrorInfo,
	kind ErrorKind,
	errorType providers.ErrorType,
	message string,
	status int,
	code string,
	requestID string,
	body []byte,
) *Error {
	out := info.err(kind, message, nil)
	out.ErrorType = errorType
	out.StatusCode = status
	out.Code = redactText(code, info.secrets...)
	out.RequestID = redactText(requestID, info.secrets...)
	if trimmed := bytes.TrimSpace(body); len(trimmed) > 0 && json.Valid(trimmed) {
		out.Body = redactBytes(trimmed, info.secrets...)
	}
	return out
}

// decodeSpeechHTTPError builds the shared protocol error from a raw response
// whose body has already been read.
func decodeSpeechHTTPError(status int, header http.Header, body []byte) *protocol.Error {
	response := &http.Response{
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
	if response.Status == fmt.Sprintf("%d ", status) {
		response.Status = strconv.Itoa(status)
	}
	return protocol.DecodeHTTPError(response)
}

func mapOverrideHTTPError(
	manifest providers.Provider,
	resolution *Resolution,
	info runtimeErrorInfo,
	status int,
	header http.Header,
	body []byte,
) *Error {
	protoErr := decodeSpeechHTTPError(status, header, body)
	return mapProviderUpstreamError(manifest, resolution, info, protoErr, ErrorKindUpstreamHTTP)
}

func speechStatusText(status int) string {
	text := http.StatusText(status)
	if text == "" {
		return strconv.Itoa(status)
	}
	return text
}

func normalizeTrailingSlashes(baseURL string) string {
	trimmed := strings.TrimSpace(baseURL)
	for strings.HasSuffix(trimmed, "/") {
		trimmed = strings.TrimSuffix(trimmed, "/")
	}
	return trimmed
}

func appendQueryParams(rawURL string, params ...[2]string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	for _, pair := range params {
		query.Set(pair[0], pair[1])
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
