package comfyui

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const (
	// DefaultPollInterval is the delay between /history/{prompt_id} polls while
	// a ComfyUI workflow executes.
	DefaultPollInterval = 500 * time.Millisecond
	// DefaultPollTimeout bounds one workflow execution wait.
	DefaultPollTimeout = 5 * time.Minute
)

// ClientOptions configures a ComfyUI Client.
type ClientOptions struct {
	Auth        AuthOptions
	AuthService *AuthService
	BaseURL     string
	// ExtraHeaders are merged onto every FetchAPI request after the auth
	// headers (caller overrides win). Protected reference-image downloads do
	// not receive them, so ComfyUI credentials are never forwarded to a
	// user-supplied reference host.
	ExtraHeaders     http.Header
	SSRFClient       *ssrf.Client
	HTTPClient       *http.Client
	RequestTimeout   time.Duration
	CacheTTL         time.Duration
	MaxResponseBytes int64
	MaxRedirects     int
	PollInterval     time.Duration
	PollTimeout      time.Duration
	ClientID         string
	Now              func() time.Time
	ErrorHandler     *ErrorHandler
}

// FetchOptions mirrors the SDK fetchApi options for direct ComfyUI routes.
type FetchOptions struct {
	Method      string
	Headers     map[string]string
	Body        []byte
	ContentType string
}

// FetchResponse carries the raw result of one ComfyUI request.
type FetchResponse struct {
	StatusCode int
	StatusText string
	Header     http.Header
	Body       []byte
}

// UploadImageOptions mirrors the SDK uploadImage config.
type UploadImageOptions struct {
	Overwrite bool
	Subfolder string
}

// UploadImageResult mirrors the SDK uploadImage result.info shape, where
// `filename` is an alias of the server's `name`.
type UploadImageResult struct {
	Filename  string `json:"filename"`
	Name      string `json:"name"`
	Subfolder string `json:"subfolder"`
	Type      string `json:"type"`
}

// SamplerInfo mirrors the ClientService getSamplerInfo return shape.
type SamplerInfo struct {
	SamplerName []string
	Scheduler   []string
}

// QueueResponse mirrors ComfyUI GET /queue.
type QueueResponse struct {
	QueueRunning [][]any `json:"queue_running"`
	QueuePending [][]any `json:"queue_pending"`
	Raw          map[string]any
}

// PromptResponse mirrors ComfyUI POST /prompt success responses.
type PromptResponse struct {
	PromptID   string         `json:"prompt_id"`
	Number     int            `json:"number"`
	NodeErrors map[string]any `json:"node_errors,omitempty"`
	Raw        map[string]any `json:"-"`
}

// Client mirrors ComfyUIClientService
// (apps/server/src/services/comfyui/core/comfyUIClientService.ts:1-357),
// replacing the @saintno/comfyui-sdk transport with a direct, SSRF-safe HTTP
// client. All requests are validated against the SSRF policy, redirects are
// re-validated hop by hop, response bodies are size-capped and errors are
// mapped through ErrorHandler.
type Client struct {
	baseURL          string
	auth             *AuthService
	executor         *requestExecutor
	connection       *ConnectionService
	cache            *TTLCacheManager
	errorHandler     *ErrorHandler
	extraHeaders     http.Header
	clientID         string
	pollInterval     time.Duration
	pollTimeout      time.Duration
	maxResponseBytes int64
}

// NewClient constructs a ComfyUI Client. The base URL defaults to
// COMFYUI_DEFAULT_URL or ComfyUIDefaults.BaseURL and is normalized; invalid
// auth or base URL errors are returned as mapped *RuntimeError values.
func NewClient(options ClientOptions) (*Client, error) {
	authService := options.AuthService
	if authService == nil {
		created, err := NewAuthService(options.Auth)
		if err != nil {
			return nil, NewErrorHandler().HandleError(err)
		}
		authService = created
	}

	rawBaseURL := strings.TrimSpace(options.BaseURL)
	if rawBaseURL == "" {
		rawBaseURL = strings.TrimSpace(os.Getenv("COMFYUI_DEFAULT_URL"))
	}
	if rawBaseURL == "" {
		rawBaseURL = ComfyUIDefaults.BaseURL
	}
	baseURL, err := NormalizeBaseURL(rawBaseURL)
	if err != nil {
		return nil, NewErrorHandler().HandleError(NewServicesError(
			"Invalid ComfyUI base URL: "+err.Error(),
			ServicesReasonInvalidConfig,
			map[string]any{"baseURL": rawBaseURL},
		))
	}

	timeout := options.RequestTimeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	maxBytes := options.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	maxRedirects := options.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = DefaultMaxRedirects
	}

	executor, err := newRequestExecutor(requestExecutorOptions{
		SSRFClient:       options.SSRFClient,
		HTTPClient:       options.HTTPClient,
		RequestTimeout:   timeout,
		MaxResponseBytes: maxBytes,
		MaxRedirects:     maxRedirects,
	})
	if err != nil {
		return nil, NewErrorHandler().HandleError(NewServicesErrorWithCause(
			"Failed to initialize ComfyUI HTTP transport",
			ServicesReasonConnectionFailed,
			nil,
			err,
		))
	}

	cacheTTL := options.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = DefaultCacheTTL
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	cacheOptions := make([]CacheOption, 0, 1)
	if options.Now != nil {
		cacheOptions = append(cacheOptions, WithCacheClock(options.Now))
	}

	handler := NewErrorHandler(authService.secretValues()...)
	if options.ErrorHandler != nil {
		handler = options.ErrorHandler.WithSecrets(authService.secretValues()...)
	}

	pollInterval := options.PollInterval
	if pollInterval <= 0 {
		pollInterval = DefaultPollInterval
	}
	pollTimeout := options.PollTimeout
	if pollTimeout <= 0 {
		pollTimeout = DefaultPollTimeout
	}
	clientID := strings.TrimSpace(options.ClientID)
	if clientID == "" {
		clientID = generateClientID()
	}

	return &Client{
		baseURL:          baseURL,
		auth:             authService,
		executor:         executor,
		connection:       newConnectionServiceWithExecutor(executor, 0, now),
		cache:            NewTTLCacheManager(cacheTTL, cacheOptions...),
		errorHandler:     handler,
		extraHeaders:     cloneHTTPHeader(options.ExtraHeaders),
		clientID:         clientID,
		pollInterval:     pollInterval,
		pollTimeout:      pollTimeout,
		maxResponseBytes: maxBytes,
	}, nil
}

// BaseURL returns the normalized ComfyUI base URL.
func (c *Client) BaseURL() string {
	if c == nil {
		return ""
	}
	return c.baseURL
}

// ClientID returns the stable client_id sent with POST /prompt.
func (c *Client) ClientID() string {
	if c == nil {
		return ""
	}
	return c.clientID
}

// ResolveURL appends a ComfyUI route to the normalized base URL.
func (c *Client) ResolveURL(route string) string {
	if c == nil {
		return route
	}
	if route == "" {
		return c.baseURL
	}
	if strings.HasPrefix(route, "/") || strings.HasPrefix(route, "?") {
		return c.baseURL + route
	}
	return c.baseURL + "/" + route
}

// GetAuthService exposes the configured AuthService.
func (c *Client) GetAuthService() *AuthService {
	if c == nil {
		return nil
	}
	return c.auth
}

// GetConnectionService exposes the configured ConnectionService.
func (c *Client) GetConnectionService() *ConnectionService {
	if c == nil {
		return nil
	}
	return c.connection
}

// GetAuthHeaders returns a copy of the authentication headers for image
// downloads, or nil when no auth is configured.
func (c *Client) GetAuthHeaders() map[string]string {
	if c == nil || c.auth == nil {
		return nil
	}
	return c.auth.GetAuthHeaders()
}

// GetConnectionStatus returns the cached connection validation status.
func (c *Client) GetConnectionStatus() ConnectionStatus {
	if c == nil || c.connection == nil {
		return ConnectionStatus{}
	}
	return c.connection.GetStatus()
}

// ValidateConnection validates the ComfyUI server with GET /system_stats.
func (c *Client) ValidateConnection(ctx context.Context) (bool, error) {
	if c == nil {
		return false, NewErrorHandler().HandleError(NewServicesError(
			"ComfyUI client is not initialized",
			ServicesReasonConnectionFailed,
			nil,
		))
	}
	ok, err := c.connection.validateConnection(
		ctx,
		c.baseURL,
		c.extraHeaders,
		c.auth.GetAuthHeaders(),
	)
	if err != nil {
		return false, c.errorHandler.HandleError(err)
	}
	return ok, nil
}

// FetchAPI mirrors the SDK's fetchApi: it merges authentication headers,
// applies the SSRF policy and returns the raw response (including non-2xx
// statuses) for callers to interpret.
func (c *Client) FetchAPI(
	ctx context.Context,
	route string,
	options *FetchOptions,
) (*FetchResponse, error) {
	if c == nil {
		return nil, NewErrorHandler().HandleError(NewServicesError(
			"ComfyUI client is not initialized",
			ServicesReasonConnectionFailed,
			nil,
		))
	}
	resolved := &FetchOptions{}
	if options != nil {
		*resolved = *options
	}
	method := strings.ToUpper(strings.TrimSpace(resolved.Method))
	if method == "" {
		method = http.MethodGet
	}

	headers := make(http.Header)
	for key, value := range resolved.Headers {
		headers.Set(key, value)
	}
	if resolved.ContentType != "" {
		headers.Set("Content-Type", resolved.ContentType)
	} else if resolved.Body != nil && headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", "application/json")
	}
	c.auth.ApplyToHTTPHeader(headers)
	for key, values := range c.extraHeaders {
		headers.Del(key)
		for _, value := range values {
			headers.Add(key, value)
		}
	}

	response, err := c.executor.do(ctx, method, c.ResolveURL(route), resolved.Body, headers)
	if err != nil {
		return nil, c.errorHandler.HandleError(err)
	}
	statusCode := response.StatusCode
	statusText := responseStatusText(response)
	responseHeader := response.Header.Clone()
	body, err := c.executor.readResponseBody(response)
	if err != nil {
		return nil, c.errorHandler.HandleError(err)
	}
	return &FetchResponse{
		StatusCode: statusCode,
		StatusText: statusText,
		Header:     responseHeader,
		Body:       body,
	}, nil
}

func (c *Client) doJSON(
	ctx context.Context,
	method, route string,
	body any,
	out any,
) error {
	var encoded []byte
	if body != nil {
		marshaled, err := json.Marshal(body)
		if err != nil {
			return c.errorHandler.HandleError(NewServicesErrorWithCause(
				"Failed to encode ComfyUI request",
				ServicesReasonInvalidArgs,
				nil,
				err,
			))
		}
		encoded = marshaled
	}

	response, err := c.FetchAPI(ctx, route, &FetchOptions{
		Method:      method,
		Body:        encoded,
		ContentType: "application/json",
	})
	if err != nil {
		return err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return c.errorHandler.ParseResponse(
			response.StatusCode,
			response.StatusText,
			response.Body,
		)
	}
	if out == nil {
		return nil
	}
	if len(bytes.TrimSpace(response.Body)) == 0 {
		return c.errorHandler.ParseResponse(
			response.StatusCode,
			response.StatusText,
			response.Body,
		)
	}
	if err := json.Unmarshal(response.Body, out); err != nil {
		return c.errorHandler.ParseResponse(
			response.StatusCode,
			response.StatusText,
			response.Body,
		)
	}
	return nil
}

// PollStatus mirrors the SDK pollStatus readiness/auth probe (GET /prompt).
func (c *Client) PollStatus(ctx context.Context) (map[string]any, error) {
	var payload map[string]any
	if err := c.doJSON(ctx, http.MethodGet, "/prompt", nil, &payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// GetQueue mirrors GET /queue.
func (c *Client) GetQueue(ctx context.Context) (*QueueResponse, error) {
	var raw map[string]any
	if err := c.doJSON(ctx, http.MethodGet, "/queue", nil, &raw); err != nil {
		return nil, err
	}
	result := &QueueResponse{Raw: raw}
	if running, ok := asSlice(raw["queue_running"]); ok {
		result.QueueRunning = toAnyMatrix(running)
	}
	if pending, ok := asSlice(raw["queue_pending"]); ok {
		result.QueuePending = toAnyMatrix(pending)
	}
	return result, nil
}

// GetSystemStats mirrors GET /system_stats.
func (c *Client) GetSystemStats(ctx context.Context) (map[string]any, error) {
	var decoded any
	if err := c.doJSON(ctx, http.MethodGet, "/system_stats", nil, &decoded); err != nil {
		return nil, err
	}
	stats, ok := decoded.(map[string]any)
	if !ok || stats == nil {
		return nil, c.errorHandler.HandleError(NewServicesError(
			"Invalid response from ComfyUI server",
			ServicesReasonInvalidResponse,
			map[string]any{"endpoint": "/system_stats"},
		))
	}
	return stats, nil
}

// GetNodeDefs mirrors ComfyUIClientService.getNodeDefs: the full /object_info
// response is cached for one minute; a non-empty nodeName filters the cached
// object to that node.
func (c *Client) GetNodeDefs(ctx context.Context, nodeName string) (map[string]any, error) {
	allNodeDefs, err := CacheGetContext(
		c.cache,
		ctx,
		"nodeDefs",
		func(ctx context.Context) (map[string]any, error) {
			var defs map[string]any
			if fetchErr := c.doJSON(ctx, http.MethodGet, "/object_info", nil, &defs); fetchErr != nil {
				return nil, fetchErr
			}
			if len(defs) == 0 {
				return nil, nil
			}
			return defs, nil
		},
	)
	if err != nil {
		return nil, c.errorHandler.HandleError(err)
	}
	if allNodeDefs == nil {
		return nil, nil
	}
	if nodeName != "" {
		return map[string]any{nodeName: allNodeDefs[nodeName]}, nil
	}
	return allNodeDefs, nil
}

func (c *Client) fetchNodeDefs(ctx context.Context, nodeName string) (map[string]any, error) {
	route := "/object_info"
	if nodeName != "" {
		route += "/" + url.PathEscape(nodeName)
	}
	var defs map[string]any
	if err := c.doJSON(ctx, http.MethodGet, route, nil, &defs); err != nil {
		return nil, err
	}
	if len(defs) == 0 {
		return nil, nil
	}
	return defs, nil
}

// GetCheckpoints mirrors ComfyUIClientService.getCheckpoints: results are
// cached for one minute.
func (c *Client) GetCheckpoints(ctx context.Context) ([]string, error) {
	checkpoints, err := CacheGetContext(
		c.cache,
		ctx,
		"checkpoints",
		func(ctx context.Context) ([]string, error) {
			defs, fetchErr := c.fetchNodeDefs(ctx, "CheckpointLoaderSimple")
			if fetchErr != nil {
				return nil, fetchErr
			}
			return extractNodeFileList(defs, "CheckpointLoaderSimple", "ckpt_name"), nil
		},
	)
	if err != nil {
		return nil, c.errorHandler.HandleError(err)
	}
	if checkpoints == nil {
		return []string{}, nil
	}
	return checkpoints, nil
}

// GetLoras mirrors ComfyUIClientService.getLoras: results are cached for one
// minute.
func (c *Client) GetLoras(ctx context.Context) ([]string, error) {
	loras, err := CacheGetContext(
		c.cache,
		ctx,
		"loras",
		func(ctx context.Context) ([]string, error) {
			defs, fetchErr := c.fetchNodeDefs(ctx, "LoraLoader")
			if fetchErr != nil {
				return nil, fetchErr
			}
			return extractNodeFileList(defs, "LoraLoader", "lora_name"), nil
		},
	)
	if err != nil {
		return nil, c.errorHandler.HandleError(err)
	}
	if loras == nil {
		return []string{}, nil
	}
	return loras, nil
}

// GetSamplerInfo mirrors ComfyUIClientService.getSamplerInfo: it reads the
// KSampler node definition and extracts sampler_name/scheduler values,
// supporting both string arrays and [name, {tooltip}] tuples.
func (c *Client) GetSamplerInfo(ctx context.Context) (*SamplerInfo, error) {
	defs, err := c.fetchNodeDefs(ctx, "KSampler")
	if err != nil {
		return nil, err
	}
	return &SamplerInfo{
		SamplerName: extractStringOptions(defs, "KSampler", "sampler_name"),
		Scheduler:   extractStringOptions(defs, "KSampler", "scheduler"),
	}, nil
}

// QueuePromptOptions controls the optional queue position fields accepted by
// ComfyUI POST /prompt.
type QueuePromptOptions struct {
	Front  bool
	Number *int
}

// QueuePrompt mirrors the SDK queuePrompt (POST /prompt). The workflow graph
// is sent under the "prompt" field keyed by client_id.
func (c *Client) QueuePrompt(
	ctx context.Context,
	workflow Graph,
	options ...QueuePromptOptions,
) (*PromptResponse, error) {
	body := map[string]any{
		"client_id": c.clientID,
		"prompt":    workflow,
	}
	if len(options) > 0 {
		opts := options[0]
		if opts.Front || (opts.Number != nil && *opts.Number == -1) {
			body["front"] = true
		} else if opts.Number != nil && *opts.Number != 0 {
			body["number"] = *opts.Number
		}
	}
	return c.queuePromptBody(ctx, body)
}

func (c *Client) queuePromptBody(ctx context.Context, body map[string]any) (*PromptResponse, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, c.errorHandler.HandleError(NewServicesErrorWithCause(
			"Failed to encode ComfyUI prompt",
			ServicesReasonInvalidArgs,
			nil,
			err,
		))
	}
	response, err := c.FetchAPI(ctx, "/prompt", &FetchOptions{
		Method:      http.MethodPost,
		Body:        encoded,
		ContentType: "application/json",
	})
	if err != nil {
		return nil, err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, c.errorHandler.ParsePromptError(response.StatusCode, response.Body)
	}

	var raw map[string]any
	if err := json.Unmarshal(response.Body, &raw); err != nil {
		return nil, c.errorHandler.ParsePromptError(0, response.Body)
	}
	if hasPromptErrorEnvelope(raw) {
		return nil, c.errorHandler.ParsePromptError(0, response.Body)
	}
	result := &PromptResponse{Raw: raw}
	if value, ok := asString(raw["prompt_id"]); ok {
		result.PromptID = value
	}
	if value, ok := asInt(raw["number"]); ok {
		result.Number = value
	}
	if nodeErrors, ok := asMap(raw["node_errors"]); ok {
		result.NodeErrors = nodeErrors
	}
	if result.PromptID == "" {
		return nil, c.errorHandler.HandleError(NewServicesError(
			"Invalid response from ComfyUI server: missing prompt_id",
			ServicesReasonInvalidResponse,
			map[string]any{"endpoint": "/prompt"},
		))
	}
	return result, nil
}

func hasPromptErrorEnvelope(raw map[string]any) bool {
	if raw == nil {
		return false
	}
	if value, exists := raw["error"]; exists && value != nil {
		if text, ok := asString(value); ok {
			if strings.TrimSpace(text) != "" {
				return true
			}
		} else {
			return true
		}
	}
	if nodeErrors, ok := asMap(raw["node_errors"]); ok && len(nodeErrors) > 0 {
		return true
	}
	return false
}

// UploadImage mirrors the SDK uploadImage endpoint (POST /upload/image,
// multipart fields image/subfolder/overwrite) and returns the server-assigned
// filename. Non-2xx responses are parsed through ErrorHandler.
func (c *Client) UploadImage(
	ctx context.Context,
	data []byte,
	fileName string,
	options *UploadImageOptions,
) (*UploadImageResult, error) {
	if len(data) == 0 {
		return nil, c.errorHandler.HandleError(NewServicesError(
			"Failed to upload image to ComfyUI server: empty image data",
			ServicesReasonUploadFailed,
			map[string]any{"fileName": fileName},
		))
	}

	opts := UploadImageOptions{}
	if options != nil {
		opts = *options
	}
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	part, err := writer.CreateFormFile("image", fileName)
	if err != nil {
		return nil, c.errorHandler.HandleError(NewServicesErrorWithCause(
			"Failed to encode ComfyUI image upload",
			ServicesReasonUploadFailed,
			map[string]any{"fileName": fileName},
			err,
		))
	}
	if _, err := part.Write(data); err != nil {
		return nil, c.errorHandler.HandleError(NewServicesErrorWithCause(
			"Failed to encode ComfyUI image upload",
			ServicesReasonUploadFailed,
			map[string]any{"fileName": fileName},
			err,
		))
	}
	if err := writer.WriteField("subfolder", opts.Subfolder); err != nil {
		return nil, c.errorHandler.HandleError(NewServicesErrorWithCause(
			"Failed to encode ComfyUI image upload",
			ServicesReasonUploadFailed,
			map[string]any{"fileName": fileName},
			err,
		))
	}
	if err := writer.WriteField("overwrite", strconv.FormatBool(opts.Overwrite)); err != nil {
		return nil, c.errorHandler.HandleError(NewServicesErrorWithCause(
			"Failed to encode ComfyUI image upload",
			ServicesReasonUploadFailed,
			map[string]any{"fileName": fileName},
			err,
		))
	}
	if err := writer.Close(); err != nil {
		return nil, c.errorHandler.HandleError(NewServicesErrorWithCause(
			"Failed to encode ComfyUI image upload",
			ServicesReasonUploadFailed,
			map[string]any{"fileName": fileName},
			err,
		))
	}

	response, err := c.FetchAPI(ctx, "/upload/image", &FetchOptions{
		Method:      http.MethodPost,
		Body:        buffer.Bytes(),
		ContentType: writer.FormDataContentType(),
	})
	if err != nil {
		return nil, err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, c.errorHandler.ParseResponse(
			response.StatusCode,
			response.StatusText,
			response.Body,
		)
	}

	var raw struct {
		Name      string `json:"name"`
		Filename  string `json:"filename"`
		Subfolder string `json:"subfolder"`
		Type      string `json:"type"`
	}
	if err := json.Unmarshal(response.Body, &raw); err != nil || raw.Name == "" {
		return nil, c.errorHandler.HandleError(NewServicesError(
			"Failed to upload image to ComfyUI server",
			ServicesReasonUploadFailed,
			map[string]any{"fileName": fileName},
		))
	}
	result := &UploadImageResult{
		Filename:  raw.Name,
		Name:      raw.Name,
		Subfolder: raw.Subfolder,
		Type:      raw.Type,
	}
	return result, nil
}

// ImageOutput mirrors one ComfyUI output image descriptor.
type ImageOutput struct {
	Filename  string `json:"filename"`
	Subfolder string `json:"subfolder,omitempty"`
	Type      string `json:"type,omitempty"`
}

func (c *Client) imagePath(info ImageOutput) string {
	return fmt.Sprintf(
		"/view?filename=%s&type=%s&subfolder=%s",
		url.QueryEscape(info.Filename),
		url.QueryEscape(info.Type),
		url.QueryEscape(info.Subfolder),
	)
}

// GetPathImage mirrors the SDK getPathImage:
// {baseURL}/view?filename=...&type=...&subfolder=...
func (c *Client) GetPathImage(info ImageOutput) string {
	return c.ResolveURL(c.imagePath(info))
}

// FetchImage downloads one /view output image using the configured auth
// headers and SSRF-safe transport.
func (c *Client) FetchImage(
	ctx context.Context,
	info ImageOutput,
) ([]byte, string, error) {
	response, err := c.FetchAPI(ctx, c.imagePath(info), &FetchOptions{
		Method: http.MethodGet,
	})
	if err != nil {
		return nil, "", err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, "", c.errorHandler.ParseImageError(response.StatusCode, response.Body)
	}
	return response.Body, response.Header.Get("Content-Type"), nil
}

// FetchProtected downloads a user-supplied reference image through the SSRF
// policy. It sends no ComfyUI credentials, caps the response at maxBytes and
// maps non-2xx/oversize/empty bodies to image-fetch errors.
func (c *Client) FetchProtected(
	ctx context.Context,
	rawURL string,
	maxBytes int64,
) ([]byte, string, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	headers := make(http.Header)
	headers.Set("User-Agent", "LobeHub")
	response, err := c.executor.do(ctx, http.MethodGet, rawURL, nil, headers)
	if err != nil {
		return nil, "", c.errorHandler.HandleError(err)
	}
	statusCode := response.StatusCode
	statusText := responseStatusText(response)
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		closeResponse(response)
		return nil, "", c.errorHandler.HandleError(NewServicesError(
			fmt.Sprintf("Failed to fetch image: %d %s", statusCode, statusText),
			ServicesReasonImageFetchFailed,
			map[string]any{
				"status":     statusCode,
				"statusText": statusText,
				"url":        rawURL,
			},
		))
	}
	contentType := response.Header.Get("Content-Type")
	body, err := readResponseBodyLimit(response, maxBytes)
	if err != nil {
		if servicesErr, ok := AsServicesError(err); ok &&
			servicesErr.Reason == ServicesReasonResponseTooLarge {
			return nil, "", c.errorHandler.HandleError(NewServicesError(
				fmt.Sprintf("Image exceeds the maximum size of %d bytes", maxBytes),
				ServicesReasonImageTooLarge,
				map[string]any{"limit": maxBytes, "url": rawURL},
			))
		}
		return nil, "", c.errorHandler.HandleError(err)
	}
	if len(body) == 0 {
		return nil, "", c.errorHandler.HandleError(NewServicesError(
			"Invalid image data",
			ServicesReasonImageFetchFailed,
			map[string]any{"url": rawURL},
		))
	}
	return body, contentType, nil
}

func responseStatusText(response *http.Response) string {
	if response == nil {
		return ""
	}
	prefix := strconv.Itoa(response.StatusCode) + " "
	if strings.HasPrefix(response.Status, prefix) {
		return strings.TrimPrefix(response.Status, prefix)
	}
	if response.Status != "" {
		return response.Status
	}
	return http.StatusText(response.StatusCode)
}

func extractNodeFileList(nodeDefs map[string]any, nodeName, field string) []string {
	values := nodeInputOption(nodeDefs, nodeName, field)
	list, ok := asSlice(values)
	if !ok {
		return []string{}
	}
	result := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := asString(item); ok {
			result = append(result, text)
		}
	}
	return result
}

func extractStringOptions(nodeDefs map[string]any, nodeName, field string) []string {
	values := nodeRequiredValue(nodeDefs, nodeName, field)
	list, ok := asSlice(values)
	if !ok {
		return []string{}
	}
	result := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := asString(item); ok {
			result = append(result, text)
			continue
		}
		if pair, ok := asSlice(item); ok && len(pair) > 0 {
			if text, ok := asString(pair[0]); ok {
				result = append(result, text)
			}
		}
	}
	return result
}

// nodeInputOption mirrors `loader.input.required[field][0]`: the first tuple
// element of a ComfyUI node input definition.
func nodeInputOption(nodeDefs map[string]any, nodeName, field string) any {
	values := nodeRequiredValue(nodeDefs, nodeName, field)
	list, ok := asSlice(values)
	if !ok || len(list) == 0 {
		return nil
	}
	return list[0]
}

func nodeRequiredValue(nodeDefs map[string]any, nodeName, field string) any {
	if nodeDefs == nil {
		return nil
	}
	node, ok := asMap(nodeDefs[nodeName])
	if !ok || node == nil {
		return nil
	}
	input, ok := asMap(node["input"])
	if !ok || input == nil {
		return nil
	}
	required, ok := asMap(input["required"])
	if !ok || required == nil {
		return nil
	}
	return required[field]
}

func toAnyMatrix(items []any) [][]any {
	result := make([][]any, 0, len(items))
	for _, item := range items {
		if row, ok := asSlice(item); ok {
			result = append(result, row)
		}
	}
	return result
}

func generateClientID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return fmt.Sprintf("comfyui-%d", time.Now().UnixNano())
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		bytes[0:4],
		bytes[4:6],
		bytes[6:8],
		bytes[8:10],
		bytes[10:16],
	)
}
