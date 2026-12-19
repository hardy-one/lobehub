package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	// ErrorTypeProviderNoImageGenerated and
	// ErrorTypeProviderContentPolicyViolation mirror the baseline Google image
	// AgentRuntimeErrorType values.
	ErrorTypeProviderNoImageGenerated       providers.ErrorType = "provider_no_image_generated"
	ErrorTypeProviderContentPolicyViolation providers.ErrorType = "provider_content_policy_violation"
	googleImageMaxCount                                         = 10
	googleImageContentPolicyTextSignal                          = "1"
	googleImageContentPolicyViolationReason                     = "google_image_content_policy_violation"
	googleImageTextOnlyReason                                   = "google_image_text_only_response"
	googleImageLayersTask                                       = "layers"
)

var googleImageGenerationSystemPrompt = strings.Join([]string{
	"<image_generation_contract>",
	"You are an image generation API endpoint, not a conversational assistant.",
	"",
	"Use the wrapped <user_request> as the image prompt.",
	"Return an image whenever possible. Do not answer conversationally.",
	"",
	"If the user request is conversational, ambiguous, or not a direct image prompt:",
	"- Do not answer the question in text.",
	"- Create a relevant visual interpretation of the request instead.",
	"- For model identity or capability questions, generate a simple visual metaphor for an AI image model.",
	"",
	"If no image can be returned:",
	"- If policy, moderation, or safety prevents generation, return text only: 1",
	"- If another concrete reason prevents generation, return that reason as concise user-safe text.",
	"",
	"Output rules:",
	"- Return the image.",
	"- If an image is returned, do not include captions or explanatory text.",
	"- Do not explain, apologize, ask follow-up questions, or wrap anything in Markdown.",
	"</image_generation_contract>",
}, "\n")

var googleImageGenerationUserPromptContract = strings.Join([]string{
	"<image_generation_request>",
	"<instruction>Generate an image whenever possible. If policy or safety blocks generation, return text only: 1.</instruction>",
}, "\n")

var googleImageLayersSystemPrompt = strings.Join([]string{
	"<layer_decomposition_contract>",
	"You are an image layer decomposition API endpoint, not a conversational assistant.",
	"",
	"Decompose the input image into separate full-canvas layers that keep every element at its exact original pixel position and scale:",
	"- Layer 0 (first image): the background with all foreground elements removed and the hidden areas filled in.",
	"- Layers 1 to N (one image each): a single foreground subject, prop, graphic or text element on a transparent background.",
	"Return the images in bottom-to-top order so that stacking them rebuilds the input image: exactly as many as the <layer_count> element asks for (the background included), or between 3 and 7 when the request has no <layer_count>.",
	"Use the wrapped <user_request> to decide which elements become their own layers.",
	"",
	"If no layers can be returned:",
	"- If policy, moderation, or safety prevents generation, return text only: 1",
	"- If another concrete reason prevents generation, return that reason as concise user-safe text.",
	"",
	"Output rules:",
	"- Return only the layer images, without captions or explanatory text.",
	"</layer_decomposition_contract>",
}, "\n")

var googleImageLayersUserPromptContract = strings.Join([]string{
	"<image_generation_request>",
	"<instruction>Decompose the input image into separate full-canvas layers: the inpainted background first, then one transparent layer per foreground element. If policy or safety blocks generation, return text only: 1.</instruction>",
}, "\n")

var googleImageContentPolicyFinishReasons = map[string]struct{}{
	"BLOCKLIST":                {},
	"IMAGE_PROHIBITED_CONTENT": {},
	"IMAGE_RECITATION":         {},
	"IMAGE_SAFETY":             {},
	"MODEL_ARMOR":              {},
	"PROHIBITED_CONTENT":       {},
	"RECITATION":               {},
	"SAFETY":                   {},
	"SPII":                     {},
}

var googleImageContentPolicyBlockReasons = map[string]struct{}{
	"BLOCKLIST":          {},
	"IMAGE_SAFETY":       {},
	"JAILBREAK":          {},
	"MODEL_ARMOR":        {},
	"PROHIBITED_CONTENT": {},
	"SAFETY":             {},
}

type googleImagenResponse struct {
	Predictions []struct {
		BytesBase64Encoded string `json:"bytesBase64Encoded"`
		MimeType           string `json:"mimeType"`
		Image              struct {
			ImageBytes string `json:"imageBytes"`
		} `json:"image"`
	} `json:"predictions"`
	GeneratedImages []struct {
		Image struct {
			ImageBytes string `json:"imageBytes"`
		} `json:"image"`
	} `json:"generatedImages"`
}

func normalizeGoogleModelID(model string) string {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if normalized == "" {
		return ""
	}
	if strings.HasPrefix(normalized, "google/") {
		normalized = normalized[len("google/"):]
	}
	if index := strings.LastIndex(normalized, "/models/"); index >= 0 {
		normalized = normalized[index+len("/models/"):]
	}
	if strings.HasPrefix(normalized, "models/") {
		normalized = normalized[len("models/"):]
	}
	return normalized
}

func googlePredictEndpoint(baseURL, modelID string) (string, error) {
	model := strings.TrimSpace(modelID)
	if model == "" {
		return "", fmt.Errorf("gemini: model is required")
	}
	if strings.Contains(model, "..") || strings.ContainsAny(model, "?&") {
		return "", fmt.Errorf("gemini: invalid model %q", model)
	}
	modelPath := model
	if !strings.HasPrefix(modelPath, "models/") && !strings.HasPrefix(modelPath, "tunedModels/") {
		modelPath = "models/" + modelPath
	}
	return baseURL + "/v1beta/" + modelPath + ":predict", nil
}

func googleImageParamError(info runtimeErrorInfo, message string) *Error {
	out := info.err(ErrorKindInvalidInput, message, nil)
	out.ErrorType = providers.ErrorProviderBiz
	return out
}

func googleImageResponseError(
	info runtimeErrorInfo,
	errorType providers.ErrorType,
	message string,
	providerReason string,
	reasonCode string,
	header map[string][]string,
	payload []byte,
) *Error {
	out := newImageOverrideError(
		info,
		ErrorKindImageResponseInvalid,
		errorType,
		message,
		0,
		"",
		"",
		imageOverrideRequestID(header),
		payload,
	)
	out.ProviderReason = providerReason
	out.ReasonCode = reasonCode
	return out
}

func buildGoogleImageUserPrompt(prompt string, isLayers bool, layerCount *int) string {
	lines := make([]string, 0, 6)
	if isLayers {
		lines = append(lines, googleImageLayersUserPromptContract)
	} else {
		lines = append(lines, googleImageGenerationUserPromptContract)
	}
	if layerCount != nil {
		lines = append(lines, fmt.Sprintf("<layer_count>%d</layer_count>", *layerCount))
	}
	escaped := strings.ReplaceAll(prompt, "&", "&amp;")
	escaped = strings.ReplaceAll(escaped, "<", "&lt;")
	escaped = strings.ReplaceAll(escaped, ">", "&gt;")
	lines = append(lines,
		"<user_request>",
		escaped,
		"</user_request>",
		"</image_generation_request>",
	)
	return strings.Join(lines, "\n")
}

func googleImageContentPolicyReason(response *googleGenerateContentResponse) string {
	if response == nil {
		return ""
	}
	if len(response.Candidates) > 0 {
		if _, ok := googleImageContentPolicyFinishReasons[response.Candidates[0].FinishReason]; ok {
			return response.Candidates[0].FinishReason
		}
	}
	if response.PromptFeedback != nil {
		if _, ok := googleImageContentPolicyBlockReasons[response.PromptFeedback.BlockReason]; ok {
			return response.PromptFeedback.BlockReason
		}
	}
	return ""
}

func googleImageDataURI(inline *googleInlineData) string {
	if inline == nil {
		return ""
	}
	mimeType := inline.MimeType
	if mimeType == "" {
		mimeType = "image/png"
	}
	return "data:" + mimeType + ";base64," + inline.Data
}

func extractGoogleImageResponse(
	response *googleGenerateContentResponse,
	isLayers bool,
	info runtimeErrorInfo,
	header map[string][]string,
	payload []byte,
) (*CreateImageResponse, *Error) {
	if reason := googleImageContentPolicyReason(response); reason != "" {
		return nil, googleImageResponseError(
			info,
			ErrorTypeProviderContentPolicyViolation,
			"Google image generation was blocked by content policy.",
			reason,
			googleImageContentPolicyViolationReason,
			header,
			payload,
		)
	}
	var candidate *googleCandidate
	if response != nil && len(response.Candidates) > 0 {
		candidate = &response.Candidates[0]
	}
	if candidate == nil || candidate.FinishReason == "NO_IMAGE" {
		return nil, googleImageResponseError(
			info,
			ErrorTypeProviderNoImageGenerated,
			"No image generated",
			"",
			"",
			header,
			payload,
		)
	}
	if candidate.Content == nil || candidate.Content.Parts == nil {
		return nil, googleImageResponseError(
			info,
			ErrorTypeProviderNoImageGenerated,
			"No image generated",
			"",
			"",
			header,
			payload,
		)
	}
	imageParts := make([]*googlePart, 0, len(candidate.Content.Parts))
	for index := range candidate.Content.Parts {
		part := &candidate.Content.Parts[index]
		if part.InlineData != nil && part.InlineData.Data != "" {
			imageParts = append(imageParts, part)
		}
	}
	isThought := func(part *googlePart) bool {
		return part != nil && part.Thought != nil && *part.Thought
	}
	if isLayers {
		layerParts := make([]*googlePart, 0, len(imageParts))
		for _, part := range imageParts {
			if !isThought(part) {
				layerParts = append(layerParts, part)
			}
		}
		if len(layerParts) > 0 {
			layers := make([]ImageLayer, 0, len(layerParts))
			for _, part := range layerParts {
				layers = append(layers, ImageLayer{ImageURL: googleImageDataURI(part.InlineData)})
			}
			return &CreateImageResponse{
				ImageURL: layers[0].ImageURL,
				Layers:   layers,
			}, nil
		}
	} else {
		var imagePart *googlePart
		for _, part := range imageParts {
			if !isThought(part) {
				imagePart = part
				break
			}
		}
		if imagePart == nil && len(imageParts) > 0 {
			imagePart = imageParts[len(imageParts)-1]
		}
		if imagePart != nil && imagePart.InlineData != nil {
			return &CreateImageResponse{ImageURL: googleImageDataURI(imagePart.InlineData)}, nil
		}
	}

	texts := make([]string, 0, len(candidate.Content.Parts))
	for index := range candidate.Content.Parts {
		part := &candidate.Content.Parts[index]
		if part.Text == nil {
			continue
		}
		if trimmed := strings.TrimSpace(*part.Text); trimmed != "" {
			texts = append(texts, trimmed)
		}
	}
	textFromParts := strings.Join(texts, "\n")
	if textFromParts != "" {
		if strings.TrimSpace(textFromParts) == googleImageContentPolicyTextSignal {
			return nil, googleImageResponseError(
				info,
				ErrorTypeProviderContentPolicyViolation,
				"Google image generation was blocked by text policy refusal.",
				"TEXT_POLICY_REFUSAL",
				googleImageContentPolicyViolationReason,
				header,
				payload,
			)
		}
		return nil, googleImageResponseError(
			info,
			ErrorTypeProviderNoImageGenerated,
			textFromParts,
			"",
			googleImageTextOnlyReason,
			header,
			payload,
		)
	}
	return nil, googleImageResponseError(
		info,
		ErrorTypeProviderNoImageGenerated,
		"No image data found in response",
		"",
		"",
		header,
		payload,
	)
}

// googleImageTarget abstracts the per-provider request endpoint and auth for
// the shared Google/Vertex image request implementation.
type googleImageTarget struct {
	vertex   bool
	endpoint func(requestModel string, imagen bool) (string, error)
	auth     func(ctx context.Context, headers http.Header, info *runtimeErrorInfo) *Error
}

func googleProviderImageTarget(cfg *imageOverrideConfig) *googleImageTarget {
	return &googleImageTarget{
		endpoint: func(requestModel string, imagen bool) (string, error) {
			if imagen {
				return googlePredictEndpoint(cfg.baseURL, requestModel)
			}
			return googleGenerateContentEndpoint(cfg.baseURL, requestModel)
		},
	}
}

func (g *ImageGenerator) createGoogleImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	cfg, err := g.setupImageOverride(ctx, span, req, manifest, &info, secrets, normalizeGoogleBaseURL)
	if err != nil {
		return nil, err
	}
	routingModel := strings.TrimSpace(req.Model)
	requestModel := g.resolveImageMappedModelID(routingModel)
	if override := strings.TrimSpace(req.RequestModel); override != "" {
		requestModel = override
	}
	target := googleProviderImageTarget(cfg)
	if !strings.HasSuffix(routingModel, ":image") {
		return g.generateGoogleImagenImage(ctx, info, cfg, manifest, req.Params, requestModel, target)
	}
	return g.generateGoogleChatImage(ctx, info, cfg, manifest, req.Params, requestModel, target)
}

func (g *ImageGenerator) generateGoogleImagenImage(
	ctx context.Context,
	info runtimeErrorInfo,
	cfg *imageOverrideConfig,
	manifest providers.Provider,
	params ImageParams,
	requestModel string,
	target *googleImageTarget,
) (*CreateImageResponse, *Error) {
	if target == nil {
		target = googleProviderImageTarget(cfg)
	}
	endpoint, err := target.endpoint(requestModel, true)
	if err != nil {
		out := info.err(ErrorKindInvalidInput, err.Error(), nil)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	parameters := map[string]any{"sampleCount": 1}
	if params.AspectRatio != nil {
		parameters["aspectRatio"] = *params.AspectRatio
	}
	body := map[string]any{
		"instances":  []map[string]any{{"prompt": params.Prompt}},
		"parameters": parameters,
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	headers := cfg.requestHeaders(ctx, "application/json")
	if target.auth != nil {
		if authErr := target.auth(ctx, headers, &info); authErr != nil {
			return nil, authErr
		}
	}
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", lobeUserAgent)
	}
	response, reqErr := g.executeImageOverrideRequest(ctx, "POST", endpoint, encoded, headers, info)
	if reqErr != nil {
		return nil, reqErr
	}
	status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		return nil, mapGoogleHTTPError(info, status, httpStatusMessage(status), header, payload)
	}
	var parsed googleImagenResponse
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return nil, googleImageResponseError(
			info,
			ErrorTypeProviderNoImageGenerated,
			"No image generated",
			"",
			"",
			header,
			payload,
		)
	}
	imageBytes := ""
	if len(parsed.Predictions) > 0 {
		imageBytes = parsed.Predictions[0].BytesBase64Encoded
		if imageBytes == "" {
			imageBytes = parsed.Predictions[0].Image.ImageBytes
		}
	}
	if imageBytes == "" && len(parsed.GeneratedImages) > 0 {
		imageBytes = parsed.GeneratedImages[0].Image.ImageBytes
	}
	if imageBytes == "" {
		return nil, googleImageResponseError(
			info,
			ErrorTypeProviderNoImageGenerated,
			"No image generated",
			"",
			"",
			header,
			payload,
		)
	}
	return &CreateImageResponse{ImageURL: "data:image/png;base64," + imageBytes}, nil
}

func (g *ImageGenerator) generateGoogleChatImage(
	ctx context.Context,
	info runtimeErrorInfo,
	cfg *imageOverrideConfig,
	manifest providers.Provider,
	params ImageParams,
	requestModel string,
	target *googleImageTarget,
) (*CreateImageResponse, *Error) {
	if target == nil {
		target = googleProviderImageTarget(cfg)
	}
	actualModel := strings.Replace(requestModel, ":image", "", 1)
	isLayers := params.ImageTask != nil && *params.ImageTask == googleImageLayersTask
	imageURLTruthy := params.ImageURL != nil && *params.ImageURL != ""
	if imageURLTruthy && len(params.ImageURLs) > 0 {
		return nil, googleImageParamError(
			info,
			"Cannot provide both imageUrl and imageUrls parameters simultaneously",
		)
	}
	if isLayers && !imageURLTruthy && len(params.ImageURLs) == 0 {
		return nil, googleImageParamError(info, "Layer decomposition requires a reference image")
	}

	parts := []any{
		map[string]any{"text": buildGoogleImageUserPrompt(params.Prompt, isLayers, params.LayerCount)},
	}
	budget := &referenceBudget{limits: g.limits}
	if imageURLTruthy {
		inline, refErr := imageReferenceInlineData(
			ctx,
			*params.ImageURL,
			g.limits,
			budget,
			g.ssrfClient,
		)
		if refErr != nil {
			return nil, wrapImageReferenceError(info, refErr)
		}
		parts = append(parts, map[string]any{"inlineData": inline})
	}
	if len(params.ImageURLs) > 0 {
		if len(params.ImageURLs) > googleImageMaxCount {
			return nil, googleImageParamError(
				info,
				fmt.Sprintf("Too many images provided. Maximum %d images allowed", googleImageMaxCount),
			)
		}
		for _, raw := range params.ImageURLs {
			inline, refErr := imageReferenceInlineData(
				ctx,
				raw,
				g.limits,
				budget,
				g.ssrfClient,
			)
			if refErr != nil {
				return nil, wrapImageReferenceError(info, refErr)
			}
			parts = append(parts, map[string]any{"inlineData": inline})
		}
	}

	imageConfig := map[string]any{}
	if params.AspectRatio != nil && *params.AspectRatio != "" && *params.AspectRatio != "auto" {
		imageConfig["aspectRatio"] = *params.AspectRatio
	}
	if params.Resolution != nil && *params.Resolution != "" {
		imageConfig["imageSize"] = *params.Resolution
	}
	// Vertex AI asks layer decomposition for a PNG background; the Gemini
	// Developer API rejects imageOutputOptions.
	if isLayers && target.vertex {
		imageConfig["imageOutputOptions"] = map[string]any{"mimeType": "image/png"}
	}
	modelID := normalizeGoogleModelID(actualModel)
	isNanoBananaPro := modelID == "gemini-3-pro-image" || modelID == "gemini-3-pro-image-preview"
	thinkingLevel := ""
	if !isNanoBananaPro && params.ThinkingLevel != nil {
		thinkingLevel = *params.ThinkingLevel
	}
	systemInstruction := googleImageGenerationSystemPrompt
	if isLayers {
		systemInstruction = googleImageLayersSystemPrompt
	}
	generationConfig := map[string]any{
		"responseModalities": []string{"TEXT", "IMAGE"},
	}
	if len(imageConfig) > 0 {
		generationConfig["imageConfig"] = imageConfig
	}
	if thinkingLevel != "" {
		generationConfig["thinkingConfig"] = map[string]any{"thinkingLevel": thinkingLevel}
	}
	body := map[string]any{
		"contents": []map[string]any{
			{"parts": parts, "role": "user"},
		},
		"systemInstruction": map[string]any{
			"parts": []map[string]any{{"text": systemInstruction}},
		},
		"generationConfig": generationConfig,
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode image request", encodeErr)
	}
	endpoint, endpointErr := target.endpoint(actualModel, false)
	if endpointErr != nil {
		out := info.err(ErrorKindInvalidInput, endpointErr.Error(), nil)
		out.ErrorType = providers.ErrorProviderBiz
		return nil, out
	}
	headers := cfg.requestHeaders(ctx, "application/json")
	if target.auth != nil {
		if authErr := target.auth(ctx, headers, &info); authErr != nil {
			return nil, authErr
		}
	}
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", lobeUserAgent)
	}
	response, reqErr := g.executeImageOverrideRequest(ctx, "POST", endpoint, encoded, headers, info)
	if reqErr != nil {
		return nil, reqErr
	}
	status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	if status < 200 || status >= 300 {
		return nil, mapGoogleHTTPError(info, status, httpStatusMessage(status), header, payload)
	}
	var parsed googleGenerateContentResponse
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return nil, googleImageResponseError(
			info,
			providers.ErrorProviderBiz,
			"Google returned an invalid image response",
			"",
			"",
			header,
			payload,
		)
	}
	result, extractErr := extractGoogleImageResponse(&parsed, isLayers, info, header, payload)
	if extractErr != nil {
		return nil, extractErr
	}
	if parsed.UsageMetadata != nil {
		result.ModelUsage = convertGoogleAIUsage(parsed.UsageMetadata)
	}
	return result, nil
}
