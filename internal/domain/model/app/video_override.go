package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// videoOverrides maps the ten providers whose baseline createVideo is a
// dedicated provider override rather than the generic OpenAI-compatible path.
//
// Baseline:
//   - fal: providers/fal/createVideo.ts
//   - google: providers/google/createVideo.ts
//   - hunyuan: providers/hunyuan/createVideo.ts
//   - minimax: providers/minimax/createVideo.ts
//   - qwen: providers/qwen/createVideo.ts
//   - siliconcloud: providers/siliconcloud/createVideo.ts
//   - volcengine: providers/volcengine/video/createVideo.ts
//   - wenxin: providers/wenxin/createVideo.ts
//   - xai: providers/xai/createVideo.ts
//   - zhipu: providers/zhipu/createVideo.ts
var videoOverrides = map[string]*videoOverrideHandler{
	"fal": {
		capabilities: videoOverrideDefaultCapabilities,
		create:       createFalVideoOverride,
		query:        queryFalVideoOverride,
		poll:         pollFalVideoOverride,
	},
	"google": {
		capabilities: videoOverrideGoogleCapabilities,
		create:       createGoogleVideoOverride,
		query:        queryGoogleVideoOverride,
		poll:         pollGoogleVideoOverride,
	},
	"hunyuan": {
		capabilities: videoOverrideDefaultCapabilities,
		create:       createHunyuanVideoOverride,
		query:        queryHunyuanVideoOverride,
		poll:         pollHunyuanVideoOverride,
	},
	"minimax": {
		capabilities: videoOverrideDefaultCapabilities,
		create:       createMiniMaxVideoOverride,
		query:        queryMiniMaxVideoOverride,
		poll:         pollMiniMaxVideoOverride,
	},
	"qwen": {
		capabilities: videoOverrideDefaultCapabilities,
		create:       createQwenVideoOverride,
		query:        queryQwenVideoOverride,
		poll:         pollQwenVideoOverride,
	},
	"siliconcloud": {
		capabilities: videoOverrideDefaultCapabilities,
		create:       createSiliconCloudVideoOverride,
		query:        querySiliconCloudVideoOverride,
		poll:         pollSiliconCloudVideoOverride,
	},
	"volcengine": {
		capabilities:          videoOverrideVolcengineCapabilities,
		create:                createVolcengineVideoOverride,
		statusUnsupportedText: "provider \"volcengine\" video status polling is not supported; configure a callback URL (webhook)",
	},
	"wenxin": {
		capabilities: videoOverrideDefaultCapabilities,
		create:       createWenxinVideoOverride,
		query:        queryWenxinVideoOverride,
		poll:         pollWenxinVideoOverride,
	},
	"xai": {
		capabilities: videoOverrideDefaultCapabilities,
		create:       createXAIVideoOverride,
		query:        queryXAIVideoOverride,
		poll:         pollXAIVideoOverride,
	},
	"zhipu": {
		capabilities: videoOverrideDefaultCapabilities,
		create:       createZhipuVideoOverride,
		query:        queryZhipuVideoOverride,
		poll:         pollZhipuVideoOverride,
	},
}

type videoOverrideHandler struct {
	capabilities func(v *VideoRuntime, mappedModel string) VideoGenerationCapabilities
	// statusUnsupportedText, when set, makes QueryVideoStatus and
	// PollVideoStatus return video_unsupported before any network or credential
	// preparation. Volcengine has no baseline polling hook.
	statusUnsupportedText string
	create                func(
		v *VideoRuntime,
		ctx context.Context,
		req CreateVideoRequest,
		call *videoOverrideCall,
		model string,
		completionMode VideoGenerationCompletionMode,
		info runtimeErrorInfo,
	) (*CreateVideoResult, *Error)
	query func(
		v *VideoRuntime,
		ctx context.Context,
		req QueryVideoStatusRequest,
		call *videoOverrideCall,
		model string,
		info runtimeErrorInfo,
	) (*VideoStatusResponse, *Error)
	poll func(
		v *VideoRuntime,
		ctx context.Context,
		req PollVideoStatusRequest,
		call *videoOverrideCall,
		model string,
		info runtimeErrorInfo,
	) (*PollVideoStatusResult, *Error)
}

type videoOverrideCall struct {
	manifest   providers.Provider
	resolution *Resolution
	baseURL    string
	apiKey     string
	headers    http.Header
}

func (c *videoOverrideCall) requestHeaders(method string, extra map[string]string) http.Header {
	headers := make(http.Header)
	if c != nil && c.headers != nil {
		for key, values := range c.headers {
			copied := append([]string(nil), values...)
			headers[key] = copied
		}
	}
	if method != http.MethodGet && method != http.MethodHead && headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", "application/json")
	}
	if headers.Get("Accept") == "" {
		headers.Set("Accept", "application/json")
	}
	for _, name := range sortedKeys(extra) {
		if headers.Get(name) == "" {
			headers.Set(name, extra[name])
		}
	}
	return headers
}

type videoOverrideState struct {
	falQueueBaseURL string
	falModelsAPIURL string
	loadFalSchema   FalInputSchemaLoader
	referenceLimits ImageReferenceLimits
	schemaCacheMu   sync.Mutex
	schemaCache     map[string]falInputSchemaCacheEntry
}

func newVideoOverrideState(options VideoOptions) videoOverrideState {
	queueBaseURL := strings.TrimSpace(options.FalQueueBaseURL)
	if queueBaseURL == "" {
		queueBaseURL = FalQueueBaseURL
	}
	modelsAPIURL := strings.TrimSpace(options.FalModelsAPIURL)
	if modelsAPIURL == "" {
		modelsAPIURL = FalModelsAPIURL
	}
	return videoOverrideState{
		falQueueBaseURL: queueBaseURL,
		falModelsAPIURL: modelsAPIURL,
		loadFalSchema:   options.LoadFalInputSchema,
		referenceLimits: options.ReferenceLimits.withDefaults(),
		schemaCache:     make(map[string]falInputSchemaCacheEntry),
	}
}

func (v *VideoRuntime) videoOverride(providerID string) (*videoOverrideHandler, bool) {
	if v == nil {
		return nil, false
	}
	handler, ok := videoOverrides[strings.TrimSpace(providerID)]
	return handler, ok
}

func (v *VideoRuntime) capabilitiesForProvider(providerID, modelID string) VideoGenerationCapabilities {
	handler, ok := v.videoOverride(providerID)
	if !ok || handler.capabilities == nil {
		return VideoGenerationCapabilities{
			CompletionModes: []VideoGenerationCompletionMode{VideoGenerationCompletionModePolling},
		}
	}
	mapped := v.resolveMappedModelID(strings.TrimSpace(modelID))
	return handler.capabilities(v, mapped)
}

func videoOverrideDefaultCapabilities(
	_ *VideoRuntime,
	_ string,
) VideoGenerationCapabilities {
	return VideoGenerationCapabilities{
		CompletionModes: []VideoGenerationCompletionMode{VideoGenerationCompletionModePolling},
	}
}

func videoOverrideGoogleCapabilities(
	_ *VideoRuntime,
	mappedModel string,
) VideoGenerationCapabilities {
	if IsGeminiOmniVideoModel(mappedModel) {
		return VideoGenerationCapabilities{
			CompletionModes: []VideoGenerationCompletionMode{
				VideoGenerationCompletionModePolling,
				VideoGenerationCompletionModeWebhook,
			},
		}
	}
	return VideoGenerationCapabilities{
		CompletionModes: []VideoGenerationCompletionMode{VideoGenerationCompletionModePolling},
	}
}

func videoOverrideVolcengineCapabilities(
	_ *VideoRuntime,
	_ string,
) VideoGenerationCapabilities {
	return VideoGenerationCapabilities{
		CompletionModes: []VideoGenerationCompletionMode{VideoGenerationCompletionModeWebhook},
	}
}

// prepareVideoOverrideCall resolves credentials, base URL, auth headers,
// manifest/model headers, caller headers, and the SSRF guard for one override
// request. It never logs the resolved secrets.
func (v *VideoRuntime) prepareVideoOverrideCall(
	ctx context.Context,
	manifest providers.Provider,
	modelID string,
	credentials model.Credential,
	encryptedKeyVaults *string,
	extraHeaders map[string]string,
	userID string,
	workspaceID string,
	info *runtimeErrorInfo,
	secrets *[]string,
) (*videoOverrideCall, *Error) {
	_ = workspaceID
	modelID = strings.TrimSpace(modelID)
	info.provider = manifest.ID
	info.protocol = manifest.Protocol
	info.authScheme = manifest.AuthScheme

	var override *providers.ModelOverride
	if modelID != "" {
		if value, exists := manifest.ModelOverrides[modelID]; exists {
			copied := value
			override = &copied
		}
	}

	credentialRequest := model.CredentialRequest{
		Provider:           manifest.ID,
		Model:              modelID,
		UserID:             userID,
		EncryptedKeyVaults: encryptedKeyVaults,
	}
	cred, cause, prefix := resolveCredentialValues(
		ctx,
		v.credentials,
		v.logger,
		credentialRequest,
		credentials,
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
	needsCredential := manifest.AuthScheme == providers.AuthBearer ||
		manifest.AuthScheme == providers.AuthHeader
	if needsCredential && strings.TrimSpace(cred.APIKey) == "" {
		return nil, info.err(ErrorKindCredentialsMissing, "provider credentials are missing", nil)
	}

	resolution := &Resolution{
		Manifest:      manifest,
		Model:         modelID,
		Protocol:      manifest.Protocol,
		ModelOverride: override,
		AuthScheme:    manifest.AuthScheme,
	}
	baseURL := resolveBaseURL(resolution, strings.TrimSpace(cred.BaseURL), "")
	if baseURL == "" && manifest.ID == "fal" {
		baseURL = v.overrides.falQueueBaseURL
	}
	if baseURL == "" && manifest.ID == "fal" {
		baseURL = FalQueueBaseURL
	}
	if baseURL == "" {
		return nil, info.err(
			ErrorKindInvalidInput,
			"no base URL resolved for the selected provider",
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
	if v.ssrfClient == nil {
		return nil, info.err(ErrorKindInvalidInput, "SSRF guard is not configured", nil)
	}
	if err := v.ssrfClient.ValidateURL(ctx, baseURL); err != nil {
		if isCanceled(ctx, err) || (ctx != nil && ctx.Err() != nil) {
			return nil, canceledRequestError(*info, ctxErrOrSelf(ctx, err))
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

	headers := make(http.Header)
	applyHeaderMap(headers, manifest.ExtraHeaders)
	if override != nil {
		applyHeaderMap(headers, override.ExtraHeaders)
	}
	apiKey := strings.TrimSpace(cred.APIKey)
	if manifest.AuthScheme == providers.AuthNone {
		apiKey = ""
	}
	if apiKey != "" {
		switch manifest.AuthScheme {
		case providers.AuthBearer:
			headers.Set("Authorization", "Bearer "+apiKey)
		case providers.AuthHeader:
			headerName := manifest.AuthHeader
			if headerName == "" {
				headerName = "Authorization"
			}
			headers.Set(headerName, manifest.AuthPrefix+apiKey)
		}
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

	return &videoOverrideCall{
		manifest:   manifest,
		resolution: resolution,
		baseURL:    baseURL,
		apiKey:     apiKey,
		headers:    headers,
	}, nil
}

// doVideoOverrideHTTP executes one override HTTP request with SSRF validation,
// cancellation propagation, a bounded success body, and body closure. It
// returns the raw status and body; callers map non-2xx responses.
func (v *VideoRuntime) doVideoOverrideHTTP(
	ctx context.Context,
	call *videoOverrideCall,
	method string,
	rawURL string,
	requestBody any,
	extraHeaders map[string]string,
	info runtimeErrorInfo,
) (int, []byte, *Error) {
	var payload []byte
	if requestBody != nil {
		encoded, err := json.Marshal(requestBody)
		if err != nil {
			return 0, nil, info.err(ErrorKindInvalidInput, "failed to encode video request", err)
		}
		payload = encoded
	}
	headers := call.requestHeaders(method, extraHeaders)
	response, typedErr := v.executeVideoRequest(ctx, method, rawURL, payload, headers, info)
	if typedErr != nil {
		return 0, nil, typedErr
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		if response.Body == nil {
			return response.StatusCode, nil, nil
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		if readErr != nil {
			if isCanceled(ctx, readErr) || (ctx != nil && ctx.Err() != nil) {
				return 0, nil, canceledRequestError(info, ctxErrOrSelf(ctx, readErr))
			}
			return 0, nil, videoNetworkError(info, "failed to read video error response", readErr)
		}
		return response.StatusCode, body, nil
	}
	body, typedErr := v.readVideoResponseBody(ctx, response, info)
	if typedErr != nil {
		return 0, nil, typedErr
	}
	return response.StatusCode, body, nil
}

func videoOverrideHTTPError(
	call *videoOverrideCall,
	status int,
	body []byte,
	info runtimeErrorInfo,
	preferredMessage string,
) *Error {
	synthetic := &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
	protoErr := protocol.DecodeHTTPError(synthetic)
	if preferredMessage != "" {
		protoErr.Message = preferredMessage
	}
	if call == nil {
		return &Error{
			Kind:       ErrorKindUpstreamHTTP,
			Message:    redactText(protoErr.Message, info.secrets...),
			Provider:   info.provider,
			Model:      info.model,
			Protocol:   info.protocol,
			AuthScheme: info.authScheme,
			StatusCode: status,
			Code:       redactText(protoErr.Code, info.secrets...),
			Body:       redactBytes(body, info.secrets...),
		}
	}
	return mapVideoUpstreamError(call.manifest, call.resolution, info, protoErr, ErrorKindUpstreamHTTP)
}

func videoOverrideBizError(info runtimeErrorInfo, message, code string) *Error {
	if strings.TrimSpace(message) == "" {
		message = "provider video generation failed"
	}
	out := info.err(ErrorKindUpstreamBiz, message, nil)
	out.ErrorType = providers.ErrorProviderBiz
	out.Code = redactText(code, info.secrets...)
	return out
}

func decodeVideoOverrideObject(
	payload []byte,
	info runtimeErrorInfo,
	label string,
) (map[string]json.RawMessage, *Error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			fmt.Sprintf("Invalid %s response: empty response body", label),
			nil,
		)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, info.err(
			ErrorKindVideoResponseInvalid,
			fmt.Sprintf("Invalid %s response: malformed JSON", label),
			nil,
		)
	}
	return fields, nil
}

func decodeVideoOverrideArray(
	fields map[string]json.RawMessage,
	key string,
) []json.RawMessage {
	raw, exists := fields[key]
	if !exists {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil
	}
	return items
}

func decodeVideoOverrideObjectField(
	fields map[string]json.RawMessage,
	key string,
) map[string]json.RawMessage {
	raw, exists := fields[key]
	if !exists || !hasJSONValue(raw) {
		return nil
	}
	var nested map[string]json.RawMessage
	if err := json.Unmarshal(raw, &nested); err != nil {
		return nil
	}
	return nested
}

func decodeVideoOverrideBoolField(fields map[string]json.RawMessage, key string) (bool, bool) {
	raw, exists := fields[key]
	if !exists || !hasJSONValue(raw) {
		return false, false
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, false
	}
	return value, true
}

func decodeVideoOverrideNumberField(
	fields map[string]json.RawMessage,
	key string,
) (float64, bool) {
	raw, exists := fields[key]
	if !exists || !hasJSONValue(raw) {
		return 0, false
	}
	value, err := decodeJSONNumber(raw)
	if err != nil {
		return 0, false
	}
	return value, true
}

// videoStringPtrValue returns the value for a JS-truthy string check
// (`if (value)`).
func videoStringPtrValue(value *string) (string, bool) {
	if value == nil || *value == "" {
		return "", false
	}
	return *value, true
}

// videoStringDefined returns the value when the pointer was explicitly set
// (`value !== undefined`).
func videoStringDefined(value *string) (string, bool) {
	if value == nil {
		return "", false
	}
	return *value, true
}

func videoBoolDefined(value *bool) (bool, bool) {
	if value == nil {
		return false, false
	}
	return *value, true
}

func videoBoolTruthy(value *bool) bool {
	return value != nil && *value
}

// videoDurationTruthy mirrors `if (duration)` for a number.
func videoDurationTruthy(value *float64) (float64, bool) {
	if value == nil || *value == 0 {
		return 0, false
	}
	return *value, true
}

// videoSeedValue mirrors `typeof seed === 'number' && seed >= 0`.
func videoSeedValue(value *int64) (int64, bool) {
	if value == nil || *value < 0 {
		return 0, false
	}
	return *value, true
}

// videoPromptExtendTruthy mirrors `if (params.promptExtend)` for the untyped
// model-bank field.
func videoPromptExtendTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case float64:
		return typed != 0 && !math.IsNaN(typed)
	case int:
		return typed != 0
	case int64:
		return typed != 0
	default:
		return true
	}
}

// GetVideoReferenceImages mirrors getVideoReferenceImages
// (core/usageConverters/utils/computeVideoCost.ts:93-111).
func GetVideoReferenceImages(
	imageURL *string,
	imageURLs []string,
	endImageURL *string,
) []string {
	references := make([]string, 0, len(imageURLs))
	for _, value := range imageURLs {
		if value != "" {
			references = append(references, value)
		}
	}
	if len(references) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(references)+2)
	if imageURL != nil && *imageURL != "" {
		out = append(out, *imageURL)
	}
	out = append(out, references...)
	if endImageURL != nil && *endImageURL != "" {
		out = append(out, *endImageURL)
	}
	return out
}

func (v *VideoRuntime) validateVideoOverrideReferences(
	ctx context.Context,
	params RuntimeVideoGenParams,
	info runtimeErrorInfo,
) *Error {
	values := make([]string, 0, len(params.ImageURLs)+2)
	if params.ImageURL != nil {
		values = append(values, *params.ImageURL)
	}
	values = append(values, params.ImageURLs...)
	if params.EndImageURL != nil {
		values = append(values, *params.EndImageURL)
	}
	for _, value := range values {
		if typedErr := v.validateVideoReferenceURL(ctx, value, info); typedErr != nil {
			return typedErr
		}
	}
	return nil
}

// joinVideoURL appends a pre-escaped path to a validated base URL. Unlike
// url.JoinPath it preserves intentional percent escapes such as %2F.
func joinVideoURL(baseURL, rawPath string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("invalid video base URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("unsupported video base URL scheme")
	}
	if strings.ContainsAny(rawPath, "?#") {
		return "", errors.New("invalid video request path")
	}
	basePath := strings.TrimRight(parsed.EscapedPath(), "/")
	combined := basePath + "/" + strings.TrimLeft(rawPath, "/")
	decoded, err := url.PathUnescape(combined)
	if err != nil {
		return "", err
	}
	parsed.Path = decoded
	parsed.RawPath = combined
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	return parsed.String(), nil
}

// appendVideoQuery adds query parameters to an already-built URL.
func appendVideoQuery(rawURL string, values url.Values) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	for key, items := range values {
		for _, item := range items {
			query.Add(key, item)
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

// escapeVideoPathSegments splits a slash-delimited name, rejects traversal or
// empty segments, and percent-escapes every segment.
func escapeVideoPathSegments(value string) (string, error) {
	if value == "" || strings.ContainsAny(value, "\\?#") {
		return "", errors.New("invalid path")
	}
	segments := strings.Split(value, "/")
	escaped := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", errors.New("invalid path")
		}
		escaped = append(escaped, url.PathEscape(segment))
	}
	return strings.Join(escaped, "/"), nil
}
