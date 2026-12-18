package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// Built-in fal music endpoints.
// Baseline: packages/model-runtime/src/providers/fal/createMusic.ts:28-141.
const (
	falAceStepEndpoint        = "fal-ai/ace-step-1.5"
	falMiniMaxLegacyEndpoint  = "fal-ai/minimax-music"
	falMiniMaxV26Endpoint     = "fal-ai/minimax-music/v2.6"
	falMiniMaxMusic3Endpoint  = "minimax/music-3"
	falRequestPathSeparator   = "/requests/"
	falOpenAPIRefPrefix       = "#/components/schemas/"
	falOpenAPIContentTypeJSON = "application/json"
)

func hasMusicText(value string) bool {
	return strings.TrimSpace(value) != ""
}

// joinMusicText mirrors baseline joinText: filter non-empty trimmed parts and
// join them with ", ".
func joinMusicText(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if hasMusicText(part) {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, ", ")
}

// IsBuiltinFalMusicModel reports whether model has a built-in fal music input
// mapping. Baseline: isBuiltinFalMusicModel (createMusic.ts:143-144).
func IsBuiltinFalMusicModel(model string) bool {
	switch model {
	case falAceStepEndpoint, falMiniMaxLegacyEndpoint, falMiniMaxV26Endpoint, falMiniMaxMusic3Endpoint:
		return true
	default:
		return false
	}
}

// BuildFalMusicInput maps provider-neutral music params onto the fal endpoint
// input schema. Field names and limits follow each endpoint's OpenAPI schema.
// Baseline: buildFalMusicInput (createMusic.ts:26-159).
func BuildFalMusicInput(model string, params MusicGenerationParams) map[string]any {
	switch model {
	case falAceStepEndpoint:
		// https://fal.ai/models/fal-ai/ace-step-1.5/api
		input := map[string]any{
			// The caption carries both the description and the style tags.
			"prompt":      joinMusicText(params.Prompt, params.Style),
			"lyrics":      params.Lyrics,
			"num_outputs": 1,
		}
		if params.Instrumental {
			input["lyrics"] = AceStepInstrumentalLyrics
		}
		if params.Duration != 0 {
			input["duration"] = params.Duration
		}
		return input

	case falMiniMaxLegacyEndpoint:
		// https://fal.ai/models/fal-ai/minimax-music/api — the legacy
		// endpoint's `prompt` is the lyrics.
		prompt := params.Prompt
		if hasMusicText(params.Lyrics) {
			prompt = params.Lyrics
		}
		input := map[string]any{"prompt": prompt}
		if params.ReferenceAudioURL != "" {
			input["reference_audio_url"] = params.ReferenceAudioURL
		}
		return input

	case falMiniMaxV26Endpoint:
		// https://fal.ai/models/fal-ai/minimax-music/v2.6/api
		input := map[string]any{"prompt": joinMusicText(params.Prompt, params.Style)}
		if params.Instrumental {
			input["is_instrumental"] = true
		} else if hasMusicText(params.Lyrics) {
			input["lyrics"] = params.Lyrics
		} else {
			// fal requires lyrics for a vocal track; without any, let
			// MiniMax write them.
			input["lyrics_optimizer"] = true
		}
		if params.LyricsOptimizer && !params.Instrumental {
			input["lyrics_optimizer"] = true
		}
		audioSetting := map[string]any{}
		if params.Format != "" {
			audioSetting["format"] = params.Format
		}
		if params.SampleRate != 0 {
			audioSetting["sample_rate"] = params.SampleRate
		}
		if params.Bitrate != 0 {
			audioSetting["bitrate"] = params.Bitrate
		}
		if len(audioSetting) > 0 {
			input["audio_setting"] = audioSetting
		}
		return input

	case falMiniMaxMusic3Endpoint:
		// https://fal.ai/models/minimax/music-3/api
		input := map[string]any{
			"lyrics": params.Lyrics,
			"prompt": joinMusicText(params.Prompt, params.Style),
		}
		if params.Duration != 0 {
			input["duration"] = params.Duration
		}
		return input

	default:
		return buildGenericFalMusicInput(params)
	}
}

// buildGenericFalMusicInput is the generic mapping for any other fal audio
// endpoint, fitted to its schema by CoerceFalInput.
// Baseline: buildGenericFalMusicInput (createMusic.ts:147-159).
func buildGenericFalMusicInput(params MusicGenerationParams) map[string]any {
	input := map[string]any{"prompt": joinMusicText(params.Prompt, params.Style)}
	if hasMusicText(params.Lyrics) && !params.Instrumental {
		input["lyrics"] = params.Lyrics
	}
	if params.Instrumental {
		input["instrumental"] = true
	}
	if params.Duration != 0 {
		input["duration"] = params.Duration
	}
	if params.ReferenceAudioURL != "" {
		input["reference_audio_url"] = params.ReferenceAudioURL
	}
	return input
}

// GetFalMusicErrorMessage extracts the user-facing message from a fal error
// body: a bare string, detail as string, detail as validation-error array
// (`msg`), error as string, or the fallback.
// Baseline: getFalMusicErrorMessage (createMusic.ts:161-186).
func GetFalMusicErrorMessage(body any, fallback string) string {
	if text, ok := body.(string); ok && text != "" {
		return text
	}
	if object, ok := body.(map[string]any); ok {
		if detail, exists := object["detail"]; exists {
			switch value := detail.(type) {
			case string:
				return value
			case []any:
				messages := make([]string, 0, len(value))
				for _, item := range value {
					entry, ok := item.(map[string]any)
					if !ok {
						continue
					}
					if message, ok := entry["msg"].(string); ok {
						messages = append(messages, message)
					}
				}
				if len(messages) > 0 {
					return strings.Join(messages, "; ")
				}
			}
		}
		if message, ok := object["error"].(string); ok {
			return message
		}
	}
	return fallback
}

func hasContentPolicyViolation(body any) bool {
	object, ok := body.(map[string]any)
	if !ok {
		return false
	}
	detail, ok := object["detail"].([]any)
	if !ok {
		return false
	}
	for _, item := range detail {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if entry["type"] == "content_policy_violation" {
			return true
		}
	}
	return false
}

var falBalanceMessagePattern = regexp.MustCompile(`(?i)balance|credit|billing|locked|payment`)

// ToFalMusicErrorType maps a fal HTTP status and error body to a normalized
// runtime error type. Baseline: toFalMusicErrorType (createMusic.ts:188-226).
//
//   - 401: the key is wrong or revoked
//   - 403: the account is locked, which fal does when the balance is exhausted
//     ("Exhausted balance")
//   - 422 with `content_policy_violation`: the prompt or lyrics were rejected
func ToFalMusicErrorType(status int, body any) providers.ErrorType {
	switch {
	case status == 401:
		return providers.ErrorInvalidAPIKey
	case status == 403:
		message := GetFalMusicErrorMessage(body, "")
		if falBalanceMessagePattern.MatchString(message) || message == "" {
			return providers.ErrorInsufficientQuota
		}
		return providers.ErrorPermissionDenied
	case status == 404:
		return providers.ErrorModelNotFound
	case status == 429:
		return providers.ErrorRateLimitExceeded
	case status == 422 && hasContentPolicyViolation(body):
		return ErrorTypeContentModeration
	case status >= 500:
		return ErrorTypeProviderServiceUnavailable
	default:
		return providers.ErrorProviderBiz
	}
}

// ToFalMusicInferenceID builds the self-contained fal queue inference id
// `<endpoint>/requests/<request id>`.
// Baseline: toFalVideoInferenceId (createVideo.ts:51-52) used by createMusic.ts.
func ToFalMusicInferenceID(endpoint, requestID string) string {
	return endpoint + falRequestPathSeparator + requestID
}

// ParseFalMusicInferenceID splits a fal queue inference id into the full task
// endpoint and request id using the last `/requests/` separator.
// Baseline: parseFalVideoInferenceId (createVideo.ts:54-63).
func ParseFalMusicInferenceID(inferenceID string) (endpoint, requestID string, err error) {
	index := strings.LastIndex(inferenceID, falRequestPathSeparator)
	if index <= 0 {
		return "", "", fmt.Errorf("Invalid fal music inference id: %s", inferenceID)
	}
	endpoint = inferenceID[:index]
	requestID = inferenceID[index+len(falRequestPathSeparator):]
	if requestID == "" {
		return "", "", fmt.Errorf("Invalid fal music inference id: %s", inferenceID)
	}
	return endpoint, requestID, nil
}

// ToFalAppID returns `<owner>/<app>` of a fal endpoint id, e.g.
// `fal-ai/minimax-music` for `fal-ai/minimax-music/v2.6`. Base status and
// result endpoints live under this shorter app id only.
// Baseline: toFalAppId (createMusic.ts:277-279).
func ToFalAppID(endpoint string) string {
	parts := strings.Split(endpoint, "/")
	if len(parts) >= 2 {
		return parts[0] + "/" + parts[1]
	}
	return endpoint
}

// ParseFalMusicOutput maps a fal music result payload to tracks. fal returns
// one `audio` file, or (ACE-Step) every sample under `audios`.
// Baseline: parseFalMusicOutput (createMusic.ts:241-256).
func ParseFalMusicOutput(data any) []MusicTrack {
	output, _ := data.(map[string]any)
	if output == nil {
		return []MusicTrack{}
	}

	var duration *float64
	if value, ok := falNumberValue(output["duration"]); ok && value > 0 {
		duration = &value
	}

	files := make([]map[string]any, 0)
	if audios, ok := output["audios"].([]any); ok && len(audios) > 0 {
		for _, item := range audios {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			file, ok := entry["audio"].(map[string]any)
			if !ok {
				continue
			}
			if url, _ := file["url"].(string); url != "" {
				files = append(files, file)
			}
		}
	} else if audio, ok := output["audio"].(map[string]any); ok {
		if url, _ := audio["url"].(string); url != "" {
			files = append(files, audio)
		}
	}

	tracks := make([]MusicTrack, 0, len(files))
	for _, file := range files {
		url, _ := file["url"].(string)
		track := MusicTrack{AudioURL: url}
		if contentType, _ := file["content_type"].(string); strings.HasPrefix(contentType, "audio/") {
			track.ContentType = contentType
		}
		if duration != nil {
			track.Duration = *duration
		}
		tracks = append(tracks, track)
	}
	return tracks
}

// --- fal OpenAPI schema coercion ---

type falOpenAPIDocument struct {
	Components *struct {
		Schemas map[string]FalJSONSchema `json:"schemas"`
	} `json:"components"`
	Paths map[string]struct {
		Post *struct {
			RequestBody *struct {
				Content map[string]struct {
					Schema *FalJSONSchema `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
		} `json:"post"`
	} `json:"paths"`
}

func resolveFalRef(doc *falOpenAPIDocument, schema *FalJSONSchema, depth int) *FalJSONSchema {
	current := schema
	for current != nil && current.Ref != "" && depth < 10 {
		name := ""
		if strings.HasPrefix(current.Ref, falOpenAPIRefPrefix) {
			name = strings.TrimPrefix(current.Ref, falOpenAPIRefPrefix)
		}
		var target *FalJSONSchema
		if doc != nil && doc.Components != nil {
			if candidate, ok := doc.Components.Schemas[name]; ok {
				copyValue := candidate
				target = &copyValue
			}
		}
		siblings := *current
		siblings.Ref = ""
		if target == nil {
			return nil
		}
		merged := *target
		if siblings.Default != nil {
			merged.Default = siblings.Default
		}
		if siblings.Description != "" {
			merged.Description = siblings.Description
		}
		if len(siblings.AnyOf) > 0 {
			merged.AnyOf = siblings.AnyOf
		}
		if len(siblings.OneOf) > 0 {
			merged.OneOf = siblings.OneOf
		}
		if len(siblings.AllOf) > 0 {
			merged.AllOf = siblings.AllOf
		}
		if siblings.Enum != nil {
			merged.Enum = siblings.Enum
		}
		if siblings.Items != nil {
			merged.Items = siblings.Items
		}
		if siblings.Properties != nil {
			merged.Properties = siblings.Properties
		}
		if siblings.Required != nil {
			merged.Required = siblings.Required
		}
		if siblings.Type != "" {
			merged.Type = siblings.Type
		}
		if siblings.Maximum != nil {
			merged.Maximum = siblings.Maximum
		}
		if siblings.Minimum != nil {
			merged.Minimum = siblings.Minimum
		}
		if siblings.MaxItems != nil {
			merged.MaxItems = siblings.MaxItems
		}
		current = &merged
		depth++
	}
	return current
}

func inlineFalSchema(doc *falOpenAPIDocument, schema *FalJSONSchema, depth int) *FalJSONSchema {
	resolved := resolveFalRef(doc, schema, depth)
	if resolved == nil || depth > 4 {
		return resolved
	}
	out := *resolved
	inlineList := func(list []FalJSONSchema) []FalJSONSchema {
		if list == nil {
			return nil
		}
		result := make([]FalJSONSchema, 0, len(list))
		for _, item := range list {
			if inlined := inlineFalSchema(doc, &item, depth+1); inlined != nil {
				result = append(result, *inlined)
			}
		}
		return result
	}
	if resolved.AnyOf != nil {
		out.AnyOf = inlineList(resolved.AnyOf)
	}
	if resolved.OneOf != nil {
		out.OneOf = inlineList(resolved.OneOf)
	}
	if resolved.AllOf != nil {
		out.AllOf = inlineList(resolved.AllOf)
	}
	if resolved.Items != nil {
		out.Items = inlineFalSchema(doc, resolved.Items, depth+1)
	}
	return &out
}

// ExtractFalInputSchema extracts the request body schema of a fal endpoint
// from its queue OpenAPI document. The submit operation is POST /<endpoint>;
// other POST paths carry no body.
// Baseline: extractFalInputSchema (schema.ts:91-114).
func ExtractFalInputSchema(openapi any, endpointID string) *FalJSONSchema {
	if openapi == nil {
		return nil
	}
	payload, err := json.Marshal(openapi)
	if err != nil {
		return nil
	}
	var doc falOpenAPIDocument
	if err := json.Unmarshal(payload, &doc); err != nil {
		return nil
	}
	if len(doc.Paths) == 0 {
		return nil
	}

	paths := make([]string, 0, len(doc.Paths))
	for path, item := range doc.Paths {
		if item.Post == nil || item.Post.RequestBody == nil {
			continue
		}
		paths = append(paths, path)
	}
	if len(paths) == 0 {
		return nil
	}
	sort.SliceStable(paths, func(i, j int) bool {
		return paths[i] == "/"+endpointID
	})

	bodySchema := (*FalJSONSchema)(nil)
	content := doc.Paths[paths[0]].Post.RequestBody.Content
	if media, ok := content[falOpenAPIContentTypeJSON]; ok {
		bodySchema = media.Schema
	}
	input := resolveFalRef(&doc, bodySchema, 0)
	if input == nil || input.Properties == nil {
		return nil
	}
	properties := make(map[string]FalJSONSchema, len(input.Properties))
	for key, value := range input.Properties {
		inlined := inlineFalSchema(&doc, &value, 0)
		if inlined == nil {
			properties[key] = FalJSONSchema{}
			continue
		}
		properties[key] = *inlined
	}
	out := *input
	out.Properties = properties
	return &out
}

func falSchemaAlternatives(schema FalJSONSchema) []FalJSONSchema {
	result := []FalJSONSchema{schema}
	for _, group := range [][]FalJSONSchema{schema.AnyOf, schema.OneOf, schema.AllOf} {
		for _, item := range group {
			result = append(result, falSchemaAlternatives(item)...)
		}
	}
	return result
}

func falSchemaEnumOf(schema FalJSONSchema) []any {
	alternatives := falSchemaAlternatives(schema)
	values := make([]any, 0)
	seen := make(map[string]struct{})
	for _, item := range alternatives {
		for _, value := range item.Enum {
			key := fmt.Sprintf("%T:%v", value, value)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			values = append(values, value)
		}
	}
	return values
}

func falStringEnumOf(schema FalJSONSchema) []string {
	values := make([]string, 0)
	for _, value := range falSchemaEnumOf(schema) {
		if text, ok := value.(string); ok {
			values = append(values, text)
		}
	}
	return values
}

func falSchemaTypesOf(schema FalJSONSchema) map[string]struct{} {
	types := make(map[string]struct{})
	for _, item := range falSchemaAlternatives(schema) {
		if item.Type != "" {
			types[item.Type] = struct{}{}
		}
	}
	return types
}

var falLeadingNumberPattern = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?`)

// falParseDuration parses a fal enum duration value: "5", "10", "8s", or a
// number. Baseline: parseDuration (schema.ts:153-156).
func falParseDuration(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		trimmed := strings.TrimSpace(typed)
		match := falLeadingNumberPattern.FindString(trimmed)
		if match == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(match, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func falNumberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func falFormatNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// CoerceFalInput fits request values to the types the endpoint declares: fal
// takes many numeric options as string enums ("duration": "5" or "8s") and
// rejects fields its schema does not define.
// Baseline: coerceFalInput (schema.ts:356-380).
func CoerceFalInput(input map[string]any, schema *FalJSONSchema) map[string]any {
	if schema == nil || len(schema.Properties) == 0 {
		return input
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		property, exists := schema.Properties[key]
		if !exists {
			continue
		}
		number, isNumber := falNumberValue(value)
		if !isNumber {
			out[key] = value
			continue
		}
		if stringValues := falStringEnumOf(property); len(stringValues) > 0 {
			matched := ""
			found := false
			for _, item := range stringValues {
				if parsed, ok := falParseDuration(item); ok && parsed == number {
					matched = item
					found = true
					break
				}
			}
			if found {
				out[key] = matched
			} else {
				out[key] = falFormatNumber(number)
			}
			continue
		}
		types := falSchemaTypesOf(property)
		_, hasString := types["string"]
		_, hasNumber := types["number"]
		_, hasInteger := types["integer"]
		if hasString && !hasNumber && !hasInteger {
			out[key] = falFormatNumber(number)
			continue
		}
		out[key] = value
	}
	return out
}
