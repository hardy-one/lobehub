package createimagecomfyui

import (
	"context"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
)

const comfyUIDefaultBaseURLEnv = "COMFYUI_DEFAULT_URL"

func (h *Handler) defaultServiceFactory(_ context.Context, req ServiceRequest) (ImageService, error) {
	secrets := h.secretsForRequest(req)
	errorHandler := comfyui.NewErrorHandler(secrets...)

	client, err := comfyui.NewClient(comfyui.ClientOptions{
		Auth:             req.Auth,
		BaseURL:          req.Auth.BaseURL,
		ExtraHeaders:     cloneHeader(h.extraHeaders),
		SSRFClient:       h.ssrfClient,
		HTTPClient:       h.httpClient,
		RequestTimeout:   h.requestTimeout,
		MaxResponseBytes: h.maxResponse,
		PollInterval:     h.pollInterval,
		PollTimeout:      h.pollTimeout,
		Now:              h.now,
		ErrorHandler:     errorHandler,
	})
	if err != nil {
		return nil, err
	}

	resolver := comfyui.NewModelResolverService(client, comfyui.ModelResolverOptions{Now: h.now})
	builder := comfyui.NewWorkflowBuilderService(comfyui.WorkflowContext{ModelResolver: resolver})
	imageService := comfyui.NewImageService(client, resolver, builder, comfyui.ImageServiceOptions{
		ErrorHandler:      errorHandler,
		MaxReferenceBytes: h.maxReference,
		MaxOutputBytes:    h.maxResponse,
		Now:               h.now,
	})
	return imageService, nil
}

func (h *Handler) secretsForRequest(req ServiceRequest) []string {
	keyVaults := h.keyVaultsSecrets()
	values := []string{
		keyVaults.Active,
		keyVaults.Fallback,
		req.Auth.APIKey,
		req.Auth.Password,
	}
	if req.Auth.Username != "" && req.Auth.Password != "" {
		values = append(values, comfyui.BasicAuthHeader(req.Auth.Username, req.Auth.Password))
	}
	if req.Auth.APIKey != "" {
		values = append(values, "Bearer "+req.Auth.APIKey)
	}
	for _, value := range req.Auth.CustomHeaders {
		values = append(values, value)
	}

	baseURL := effectiveBaseURL(req.Auth.BaseURL)
	values = append(values, baseURL)
	if parsed, err := url.Parse(baseURL); err == nil && parsed.Host != "" {
		values = append(values, parsed.Host)
	}

	referenceURL := req.Params.ImageURLValue()
	if referenceURL != "" && !strings.HasPrefix(referenceURL, "data:") {
		values = append(values, referenceURL)
		if parsed, err := url.Parse(referenceURL); err == nil && parsed.Host != "" {
			values = append(values, parsed.Host)
		}
	}
	return normalizeSecrets(values)
}

func effectiveBaseURL(raw string) string {
	base := strings.TrimSpace(raw)
	if base == "" {
		base = strings.TrimSpace(os.Getenv(comfyUIDefaultBaseURLEnv))
	}
	if base == "" {
		base = strings.TrimSpace(comfyui.ComfyUIDefaults.BaseURL)
	}
	return base
}

func normalizeSecrets(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	// Redact longer values first so "Bearer <token>" is replaced before the
	// bare token can leave a dangling prefix.
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}
