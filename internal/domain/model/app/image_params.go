package app

import (
	"errors"
	"strings"
)

// gifEditUnsupportedMessage is the baseline error text from
// packages/model-runtime/src/core/openaiCompatible/imageOutputParams.ts:29-30.
const gifEditUnsupportedMessage = "Animated GIF output does not support reference images. " +
	"Remove the reference images or choose another output format."

// imageOutputParamFields renames baseline camelCase output controls to the
// snake_case Images API fields.
// Baseline: packages/model-runtime/src/core/openaiCompatible/imageOutputParams.ts:12-16.
var imageOutputParamFields = [][2]string{
	{"frameCount", "frame_count"},
	{"frameDurationMs", "frame_duration_ms"},
	{"outputFormat", "output_format"},
}

// outputFormatMimeTypes maps Images API output_format values to MIME types.
// Baseline: packages/model-runtime/src/core/openaiCompatible/imageOutputParams.ts:20-25.
var outputFormatMimeTypes = map[string]string{
	"gif":  "image/gif",
	"jpeg": "image/jpeg",
	"png":  "image/png",
	"webp": "image/webp",
}

// resolveImageOutputMimeType returns the MIME type for a base64 image result:
// response output_format first, then requested output_format, then image/png.
// Baseline: imageOutputParams.ts:57-65.
func resolveImageOutputMimeType(responseFormat, requestedFormat string) string {
	if mime, ok := outputFormatMimeTypes[responseFormat]; ok {
		return mime
	}
	if mime, ok := outputFormatMimeTypes[requestedFormat]; ok {
		return mime
	}
	return "image/png"
}

// extractImageReferences implements the baseline imageUrl/imageUrls conflict
// rule and single-image normalization: imageUrl is a string, imageUrls is an
// array, both map to the single API `image` input. A single non-blank imageUrl
// becomes a one-element edit list; an empty or whitespace-only imageUrl does
// not trigger the edit path.
// Baseline: packages/model-runtime/src/core/openaiCompatible/createImage.ts:42-68.
func extractImageReferences(params ImageParams) ([]string, bool, error) {
	imageURLTruthy := params.ImageURL != nil && *params.ImageURL != ""
	if imageURLTruthy && len(params.ImageURLs) > 0 {
		return nil, false, errors.New("Pass reference images in either imageUrl or imageUrls, not both.")
	}
	if len(params.ImageURLs) > 0 {
		return append([]string(nil), params.ImageURLs...), true, nil
	}
	if params.ImageURL != nil && strings.TrimSpace(*params.ImageURL) != "" {
		return []string{*params.ImageURL}, true, nil
	}
	return nil, false, nil
}

// buildImageUserInput mirrors Object.entries(params) mapping in
// createImage.ts:50-58: every present documented field keeps its baseline
// camelCase key, plus raw Extras. imageUrl/imageUrls are handled separately as
// the `image` input.
func buildImageUserInput(params ImageParams) map[string]any {
	user := make(map[string]any, 24)
	if params.Prompt != "" {
		user["prompt"] = params.Prompt
	}
	putString := func(key string, value *string) {
		if value != nil {
			user[key] = *value
		}
	}
	putInt := func(key string, value *int) {
		if value != nil {
			user[key] = *value
		}
	}
	putFloat := func(key string, value *float64) {
		if value != nil {
			user[key] = *value
		}
	}
	putBool := func(key string, value *bool) {
		if value != nil {
			user[key] = *value
		}
	}

	putString("negativePrompt", params.NegativePrompt)
	putInt("width", params.Width)
	putInt("height", params.Height)
	putString("size", params.Size)
	putString("aspectRatio", params.AspectRatio)
	putString("resolution", params.Resolution)
	putFloat("cfg", params.CFG)
	putFloat("strength", params.Strength)
	putInt("steps", params.Steps)
	putString("quality", params.Quality)
	putString("outputFormat", params.OutputFormat)
	putString("imageTask", params.ImageTask)
	putInt("layerCount", params.LayerCount)
	putInt("frameCount", params.FrameCount)
	putInt("frameDurationMs", params.FrameDurationMs)
	if params.PromptExtend != nil {
		user["promptExtend"] = params.PromptExtend
	}
	putBool("watermark", params.Watermark)
	putString("thinkingLevel", params.ThinkingLevel)
	putBool("webSearch", params.WebSearch)
	if params.Seed != nil {
		user["seed"] = *params.Seed
	}
	putString("samplerName", params.SamplerName)
	putString("scheduler", params.Scheduler)
	if params.ResponseFormat != nil {
		user["response_format"] = *params.ResponseFormat
	}
	putInt("n", params.N)
	putString("input_fidelity", params.InputFidelity)
	for key, value := range params.Extra {
		user[key] = value
	}
	return user
}

// applyImageOutputParams renames output controls and enforces GIF rules in
// place. Baseline: imageOutputParams.ts:33-55.
func applyImageOutputParams(user map[string]any, isImageEdit bool) error {
	for _, pair := range imageOutputParamFields {
		if value, ok := user[pair[0]]; ok {
			user[pair[1]] = value
			delete(user, pair[0])
		}
	}

	if user["output_format"] == "gif" {
		if isImageEdit {
			return errors.New(gifEditUnsupportedMessage)
		}
		// Frames share one pixel budget; the API chooses a size that fits.
		delete(user, "size")
		return nil
	}

	delete(user, "frame_count")
	delete(user, "frame_duration_ms")
	return nil
}

// cleanImageUserInput removes nil and empty-string values, matching
// packages/model-runtime/src/utils/object.ts cleanObject. Non-empty arrays and
// zero numbers/booleans are kept.
func cleanImageUserInput(user map[string]any) {
	for key, value := range user {
		if value == nil {
			delete(user, key)
			continue
		}
		if text, ok := value.(string); ok && text == "" {
			delete(user, key)
		}
	}
}

// buildImageAPIFields builds the final JSON/multipart fields for the Images
// API: parameter rename, GIF validation, `size: auto` removal, DALL·E
// response_format default, gpt-image-1 edit input_fidelity default, and
// cleanObject semantics.
// Baseline: createImage.ts:64-109.
func buildImageAPIFields(
	params ImageParams,
	routingModel string,
	requestModel string,
	isImageEdit bool,
) (map[string]any, string, error) {
	user := buildImageUserInput(params)

	if err := applyImageOutputParams(user, isImageEdit); err != nil {
		return nil, "", err
	}

	requestedOutputFormat, _ := user["output_format"].(string)
	if size, ok := user["size"].(string); ok && size == "auto" {
		delete(user, "size")
	}

	fields := make(map[string]any, len(user)+4)
	fields["model"] = requestModel
	if strings.Contains(routingModel, "dall-e") {
		fields["response_format"] = "b64_json"
	}
	if supportsInputFidelity(routingModel) && isImageEdit {
		fields["input_fidelity"] = "high"
	}
	for key, value := range user {
		fields[key] = value
	}
	cleanImageUserInput(fields)
	return fields, requestedOutputFormat, nil
}

// supportsInputFidelity mirrors the baseline gpt-image-1 family check: match
// gpt-image-1, dated snapshots, and the .5 variant, excluding mini.
// Baseline: createImage.ts:94-96.
func supportsInputFidelity(routingModel string) bool {
	if strings.Contains(routingModel, "mini") {
		return false
	}
	return routingModel == "gpt-image-1" ||
		strings.HasPrefix(routingModel, "gpt-image-1-") ||
		strings.HasPrefix(routingModel, "gpt-image-1.")
}
