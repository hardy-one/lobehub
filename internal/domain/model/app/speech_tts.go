package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// ResolveTextToSpeechParams mirrors resolveTextToSpeechParams
// (packages/model-runtime/src/types/tts.ts:52-57): merge the deprecated
// top-level speed into the standard params; params.speed wins.
func ResolveTextToSpeechParams(payload TextToSpeechPayload) TTSParams {
	var params TTSParams
	if payload.Params != nil {
		params = *payload.Params
	}
	if params.Speed == nil && payload.Speed != nil {
		speed := *payload.Speed
		params.Speed = &speed
	}
	return params
}

// TextToSpeech runs one OpenAI-compatible POST /audio/speech request. Every
// failure is a typed *Error.
func (s *SpeechRuntime) TextToSpeech(
	ctx context.Context,
	payload TextToSpeechPayload,
) (*TextToSpeechResponse, error) {
	if s == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "speech runtime is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	providerID := strings.TrimSpace(payload.Provider)
	modelID := strings.TrimSpace(payload.Model)
	secrets := make([]string, 0, 2)
	if payload.Credentials.APIKey != "" {
		secrets = append(secrets, payload.Credentials.APIKey)
	}

	ctx, span := s.tracer.Start(
		ctx,
		"model.speech.text_to_speech",
		trace.WithAttributes(
			attribute.String("provider", providerID),
			attribute.String("model", modelID),
		),
	)
	defer span.End()
	setAttemptSpanAttributes(span, payload.Attempt)

	result, err := s.textToSpeech(ctx, payload, span, &secrets)
	if err != nil {
		recordSpanError(span, err, secrets...)
		return nil, err
	}
	span.SetStatus(codes.Ok, "")
	return result, nil
}

func (s *SpeechRuntime) textToSpeech(
	ctx context.Context,
	payload TextToSpeechPayload,
	span trace.Span,
	secrets *[]string,
) (*TextToSpeechResponse, *Error) {
	providerID := strings.TrimSpace(payload.Provider)
	modelID := strings.TrimSpace(payload.Model)
	info := runtimeErrorInfo{
		provider: providerID,
		model:    modelID,
		secrets:  append([]string(nil), (*secrets)...),
	}
	if providerID == "" {
		return nil, info.err(ErrorKindInvalidInput, "provider is required", nil)
	}
	if modelID == "" {
		return nil, info.err(ErrorKindInvalidInput, "model is required", nil)
	}

	manifest, ok := s.registry.Get(providerID)
	if !ok {
		return nil, info.err(
			ErrorKindUnknownProvider,
			fmt.Sprintf("unknown provider %q", providerID),
			nil,
		)
	}
	info.provider = manifest.ID
	info.authScheme = manifest.AuthScheme
	info.protocol = manifest.Protocol

	if gap, exists := ttsOverrideGapProviders[manifest.ID]; exists {
		return nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf(
				"provider %q text-to-speech path requires a dedicated override (%s) that is not implemented",
				manifest.ID,
				gap,
			),
			nil,
		)
	}
	if manifest.Protocol == providers.ProtocolAdapter {
		return nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf(
				"provider %q requires dedicated adapter %q, which is not implemented",
				manifest.ID,
				manifest.Adapter,
			),
			nil,
		)
	}
	if !isOpenAIFamily(manifest.Protocol) {
		return nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf(
				"provider %q protocol %q is not OpenAI-compatible for speech",
				manifest.ID,
				manifest.Protocol,
			),
			nil,
		)
	}
	if !manifest.Capabilities.TTS {
		return nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf("provider %q does not support text-to-speech", manifest.ID),
			nil,
		)
	}
	if payload.Input == "" {
		return nil, info.err(ErrorKindInvalidInput, "input is required", nil)
	}

	requestModel := strings.TrimSpace(payload.RequestModel)
	if requestModel == "" {
		requestModel = modelID
	}

	params := ResolveTextToSpeechParams(payload)
	format := string(DefaultTTSAudioFormat)
	if params.Format != nil {
		format = *params.Format
	}
	fishAudio := isFishAudioSpeechRoute(manifest.ID, modelID, requestModel)
	fishCatalogModel := ""
	if fishAudio {
		for _, candidate := range []string{requestModel, modelID} {
			if isFishAudioSpeechModel(candidate) {
				fishCatalogModel = toFishAudioCatalogModel(candidate)
				break
			}
		}
		if err := s.validateFishAudioSpeech(payload, params, fishCatalogModel, info); err != nil {
			return nil, err
		}
	}

	resolution, assembly, err := s.assembleSpeech(
		ctx,
		span,
		speechCallInput{
			Provider:           manifest.ID,
			Model:              modelID,
			RequestModel:       requestModel,
			Credentials:        payload.Credentials,
			EncryptedKeyVaults: payload.EncryptedKeyVaults,
			ExtraHeaders:       payload.ExtraHeaders,
			UserID:             payload.UserID,
			WorkspaceID:        payload.WorkspaceID,
			Attempt:            payload.Attempt,
		},
		manifest,
		&info,
		secrets,
	)
	if err != nil {
		return nil, err
	}

	omitVoice := fishAudio &&
		(payload.Voice == "" || payload.Voice == FishAudioDefaultVoiceID || payload.VoiceIsDefault)
	tokenBilled := payload.TokenBilled != nil && *payload.TokenBilled
	body, buildErr := buildTTSRequestBody(payload, params, requestModel, format, omitVoice, tokenBilled)
	if buildErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode speech request", buildErr)
	}
	endpoint, joinErr := protocol.JoinURL(assembly.BaseURL, "/audio/speech")
	if joinErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build speech request URL", nil)
	}
	headers := speechRequestHeaders(ctx, assembly, "application/json", "application/json")
	response, typedErr := s.executeSpeechRequest(ctx, endpoint, body, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		protoErr := protocol.DecodeHTTPError(response)
		return nil, mapProviderUpstreamError(manifest, resolution, info, protoErr, ErrorKindUpstreamHTTP)
	}
	payloadBytes, readErr := s.readSpeechResponseBody(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}

	var (
		audio        []byte
		streamed     bool
		tokenUsage   *ModelUsage
		responseMIME string
	)
	contentType := response.Header.Get("Content-Type")
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") {
		streamed = true
		parsedAudio, parsedUsage, streamErr := s.parseSpeechEventStream(
			payloadBytes,
			manifest,
			resolution,
			info,
		)
		if streamErr != nil {
			return nil, streamErr
		}
		audio = parsedAudio
		tokenUsage = parsedUsage
		responseMIME = TTSAudioMIME(format)
	} else {
		if len(payloadBytes) == 0 {
			return nil, info.err(
				ErrorKindSpeechResponseInvalid,
				"Invalid speech response: empty response body",
				nil,
			)
		}
		audio = payloadBytes
		responseMIME = normalizeSpeechContentType(contentType)
		if responseMIME == "" {
			responseMIME = TTSAudioMIME(format)
		}
	}

	instructions := ""
	if params.Instructions != nil {
		instructions = *params.Instructions
	}
	isMiniMax := isMiniMaxSpeechModel(modelID) || isMiniMaxSpeechModel(requestModel)
	usage := buildTextToSpeechUsage(
		payload.Input,
		tokenBilled,
		fishAudio,
		instructions,
		isMiniMax,
		tokenUsage,
	)

	return &TextToSpeechResponse{
		Audio:    audio,
		Format:   TTSAudioFormat(format),
		MIME:     responseMIME,
		Streamed: streamed,
		Usage:    usage,
	}, nil
}

func buildTTSRequestBody(
	payload TextToSpeechPayload,
	params TTSParams,
	requestModel string,
	format string,
	omitVoice bool,
	tokenBilled bool,
) ([]byte, error) {
	body := map[string]any{
		"input":           payload.Input,
		"model":           requestModel,
		"response_format": format,
	}
	if !omitVoice {
		body["voice"] = payload.Voice
	}
	if params.Speed != nil {
		body["speed"] = *params.Speed
	}
	if params.Instructions != nil && *params.Instructions != "" {
		body["instructions"] = *params.Instructions
	}
	if tokenBilled {
		body["stream_format"] = "sse"
	}
	return json.Marshal(body)
}

func speechParamError(info runtimeErrorInfo, message string) *Error {
	out := info.err(ErrorKindInvalidInput, message, nil)
	out.ErrorType = providers.ErrorProviderBiz
	return out
}

func (s *SpeechRuntime) validateFishAudioSpeech(
	payload TextToSpeechPayload,
	params TTSParams,
	fishCatalogModel string,
	info runtimeErrorInfo,
) *Error {
	inputCharacters := countTextToSpeechCharacters(payload.Input)
	if inputCharacters > FishAudioMaxInputCharacters {
		return speechParamError(
			info,
			fmt.Sprintf(
				"Fish Audio speech input is %d characters; the limit is %d per request. Split the text into shorter requests.",
				inputCharacters,
				FishAudioMaxInputCharacters,
			),
		)
	}

	issues := []ttsParamIssue{}
	if schema := fishTTSSchemaFor(fishCatalogModel); schema != nil {
		issues = append(issues, validateTTSParamsAgainstSchema(*schema, params)...)
	}
	// `/audio/speech` has no sample-rate field, so a gateway could only drop it
	// silently.
	if params.SampleRate != nil {
		issues = append(issues, ttsParamIssue{
			key:    "sampleRate",
			reason: "is not supported through an OpenAI-compatible gateway; omit it",
		})
	}
	if len(issues) > 0 {
		label := fishCatalogModel
		if label == "" {
			label = payload.Model
		}
		parts := make([]string, 0, len(issues))
		for _, issue := range issues {
			parts = append(parts, fmt.Sprintf("params.%s %s", issue.key, issue.reason))
		}
		return speechParamError(
			info,
			fmt.Sprintf("Fish Audio %s: %s", label, strings.Join(parts, "; ")),
		)
	}

	return nil
}

type ttsParamIssue struct {
	key    string
	reason string
}

type ttsParamSchema struct {
	formats               []string
	sampleRates           []int
	speedMin              float64
	speedMax              float64
	allowInstructions     bool
	instructionsMaxLength int
}

var (
	fishBaseFormats     = []string{"mp3", "opus", "wav", "pcm"}
	fishSampleRateEnums = []int{8000, 16000, 24000, 32000, 44100, 48000}
	fishBaseSchema      = ttsParamSchema{
		formats:     fishBaseFormats,
		sampleRates: fishSampleRateEnums,
		speedMin:    0.5,
		speedMax:    2,
	}
	fishDirectedSchema = ttsParamSchema{
		formats:               fishBaseFormats,
		sampleRates:           fishSampleRateEnums,
		speedMin:              0.5,
		speedMax:              2,
		allowInstructions:     true,
		instructionsMaxLength: FishAudioMaxInstructionsLength,
	}
)

func fishTTSSchemaFor(catalogID string) *ttsParamSchema {
	normalized := strings.ToLower(strings.TrimSpace(catalogID))
	normalized = strings.TrimSuffix(normalized, "-free")
	switch normalized {
	case "s1":
		schema := fishBaseSchema
		return &schema
	case "s2-pro", "s2.1-pro", "drama-3":
		schema := fishDirectedSchema
		return &schema
	default:
		return nil
	}
}

func validateTTSParamsAgainstSchema(schema ttsParamSchema, params TTSParams) []ttsParamIssue {
	issues := make([]ttsParamIssue, 0, 4)
	if params.Format != nil {
		value := *params.Format
		if !stringInSlice(value, schema.formats) {
			issues = append(issues, ttsParamIssue{
				key:    "format",
				reason: "must be one of " + strings.Join(schema.formats, ", "),
			})
		}
	}
	if params.Instructions != nil {
		if !schema.allowInstructions {
			issues = append(issues, ttsParamIssue{
				key:    "instructions",
				reason: "not supported by this model",
			})
		} else if utf16Length(*params.Instructions) > schema.instructionsMaxLength {
			issues = append(issues, ttsParamIssue{
				key: "instructions",
				reason: fmt.Sprintf(
					"must be at most %d characters",
					schema.instructionsMaxLength,
				),
			})
		}
	}
	if params.SampleRate != nil {
		if !intInSlice(*params.SampleRate, schema.sampleRates) {
			values := make([]string, 0, len(schema.sampleRates))
			for _, rate := range schema.sampleRates {
				values = append(values, strconv.Itoa(rate))
			}
			issues = append(issues, ttsParamIssue{
				key:    "sampleRate",
				reason: "must be one of " + strings.Join(values, ", "),
			})
		}
	}
	if params.Speed != nil {
		value := *params.Speed
		if value < schema.speedMin || value > schema.speedMax {
			issues = append(issues, ttsParamIssue{
				key: "speed",
				reason: fmt.Sprintf(
					"must be between %s and %s",
					formatJSNumber(schema.speedMin),
					formatJSNumber(schema.speedMax),
				),
			})
		}
	}
	unsupported := []struct {
		key     string
		present bool
	}{
		{key: "emotion", present: params.Emotion != nil},
		{key: "pitch", present: params.Pitch != nil},
		{key: "volume", present: params.Volume != nil},
	}
	for _, entry := range unsupported {
		if entry.present {
			issues = append(issues, ttsParamIssue{
				key:    entry.key,
				reason: "not supported by this model",
			})
		}
	}
	return issues
}

func stringInSlice(value string, values []string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func intInSlice(value int, values []int) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func formatJSNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func utf16Length(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func isFishAudioSpeechModel(model string) bool {
	normalized := strings.ToLower(strings.TrimSpace(model))
	normalized = strings.TrimPrefix(normalized, "fish-audio/")
	switch normalized {
	case "s1", "s2-pro", "s2.1-pro", "s2.1-pro-free", "drama-3":
		return true
	default:
		return false
	}
}

func toFishAudioCatalogModel(model string) string {
	trimmed := strings.TrimSpace(model)
	if len(trimmed) >= len("fish-audio/") &&
		strings.EqualFold(trimmed[:len("fish-audio/")], "fish-audio/") {
		return trimmed[len("fish-audio/"):]
	}
	return trimmed
}

func isFishAudioSpeechRoute(provider string, models ...string) bool {
	for _, model := range models {
		if model == "" || !isFishAudioSpeechModel(model) {
			continue
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "fish-audio/") ||
			strings.EqualFold(provider, "fishaudio") {
			return true
		}
	}
	return false
}

func isMiniMaxSpeechModel(model string) bool {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if normalized == "" {
		return false
	}
	normalized = strings.TrimPrefix(normalized, "minimax/")
	return strings.HasPrefix(normalized, "speech-")
}

// CountTTSCharacters counts Unicode code points, mirroring
// countTextToSpeechCharacters ([...input].length) in
// packages/model-runtime/src/core/usageConverters/tts.ts:14-16.
func CountTTSCharacters(input string) int64 {
	return int64(utf8.RuneCountInString(input))
}

func countTextToSpeechCharacters(input string) int64 {
	return CountTTSCharacters(input)
}

// CountMiniMaxTTSCharacters counts a Han character as 2 and everything else
// as 1 (usageConverters/tts.ts:25-26).
func CountMiniMaxTTSCharacters(input string) int64 {
	var count int64
	for _, r := range input {
		if unicode.Is(unicode.Han, r) {
			count += 2
		} else {
			count++
		}
	}
	return count
}

func countMiniMaxSpeechCharacters(input string) int64 {
	return CountMiniMaxTTSCharacters(input)
}

// CountFishAudioBilledBytes counts UTF-8 bytes
// (usageConverters/tts.ts:47).
func CountFishAudioBilledBytes(text string) int64 {
	return int64(len(text))
}

func countFishAudioBilledBytes(text string) int64 {
	return CountFishAudioBilledBytes(text)
}

func fishAudioBilledText(input string, params TTSParams) string {
	if params.Instructions != nil && *params.Instructions != "" {
		return "[" + *params.Instructions + "] " + input
	}
	return input
}

func buildTextToSpeechUsage(
	input string,
	tokenBilled bool,
	fishAudio bool,
	instructions string,
	isMiniMax bool,
	tokenUsage *ModelUsage,
) *ModelUsage {
	billedCharacters := countTextToSpeechCharacters(input)
	if !tokenBilled {
		if fishAudio {
			params := TTSParams{}
			if instructions != "" {
				params.Instructions = &instructions
			}
			billedCharacters = countFishAudioBilledBytes(fishAudioBilledText(input, params))
		} else if isMiniMax {
			billedCharacters = countMiniMaxSpeechCharacters(input)
		}
	}
	usage := &ModelUsage{InputCharacters: int64Ptr(billedCharacters)}
	if tokenUsage != nil {
		if tokenUsage.InputCharacters != nil {
			usage.InputCharacters = tokenUsage.InputCharacters
		}
		if tokenUsage.InputTextTokens != nil {
			usage.InputTextTokens = tokenUsage.InputTextTokens
		}
		if tokenUsage.InputAudioTokens != nil {
			usage.InputAudioTokens = tokenUsage.InputAudioTokens
		}
		if tokenUsage.OutputTextTokens != nil {
			usage.OutputTextTokens = tokenUsage.OutputTextTokens
		}
		if tokenUsage.OutputAudioTokens != nil {
			usage.OutputAudioTokens = tokenUsage.OutputAudioTokens
		}
		if tokenUsage.TotalInputTokens != nil {
			usage.TotalInputTokens = tokenUsage.TotalInputTokens
		}
		if tokenUsage.TotalOutputTokens != nil {
			usage.TotalOutputTokens = tokenUsage.TotalOutputTokens
		}
		if tokenUsage.TotalTokens != nil {
			usage.TotalTokens = tokenUsage.TotalTokens
		}
	}
	return usage
}

func decodeSpeechUsageNumber(raw json.RawMessage) (float64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, false
	}
	var value float64
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return 0, false
	}
	return value, true
}

func convertOpenAISpeechTokenUsage(raw json.RawMessage) *ModelUsage {
	if !hasJSONValue(raw) {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil
	}
	inputFloat, ok := decodeSpeechUsageNumber(fields["input_tokens"])
	if !ok {
		return nil
	}
	outputFloat, ok := decodeSpeechUsageNumber(fields["output_tokens"])
	if !ok {
		return nil
	}
	inputTokens := int64(inputFloat)
	outputTokens := int64(outputFloat)
	totalTokens := inputTokens + outputTokens
	if totalFloat, hasTotal := decodeSpeechUsageNumber(fields["total_tokens"]); hasTotal {
		totalTokens = int64(totalFloat)
	}
	return &ModelUsage{
		InputTextTokens:   int64Ptr(inputTokens),
		OutputAudioTokens: int64Ptr(outputTokens),
		TotalInputTokens:  int64Ptr(inputTokens),
		TotalOutputTokens: int64Ptr(outputTokens),
		TotalTokens:       int64Ptr(totalTokens),
	}
}

type speechSSEEvent struct {
	Type  string          `json:"type"`
	Audio string          `json:"audio"`
	Usage json.RawMessage `json:"usage"`
	Error json.RawMessage `json:"error"`
}

func decodeSSEAudioChunk(encoded string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		default:
			return r
		}
	}, encoded)
	if cleaned == "" {
		return nil, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(cleaned, "="))
	}
	if err != nil {
		return nil, err
	}
	return decoded, nil
}

func decodeSpeechStreamError(event speechSSEEvent, rawLine string) *protocol.Error {
	protoErr := &protocol.Error{
		Category: protocol.ErrorCategoryStream,
		Message:  "Speech stream returned an error event",
		Body:     []byte(strings.TrimSpace(rawLine)),
	}
	raw := event.Error
	if !hasJSONValue(raw) {
		return protoErr
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return protoErr
	}
	if encoded, ok := obj["message"]; ok {
		var message string
		if json.Unmarshal(encoded, &message) == nil && message != "" {
			protoErr.Message += ": " + message
		}
	}
	if encoded, ok := obj["code"]; ok {
		var code string
		if json.Unmarshal(encoded, &code) == nil {
			protoErr.Code = code
		}
	}
	if encoded, ok := obj["type"]; ok {
		var typ string
		if json.Unmarshal(encoded, &typ) == nil {
			protoErr.Type = typ
		}
	}
	return protoErr
}

func (s *SpeechRuntime) parseSpeechEventStream(
	body []byte,
	manifest providers.Provider,
	resolution *Resolution,
	info runtimeErrorInfo,
) ([]byte, *ModelUsage, *Error) {
	chunks := make([][]byte, 0, 8)
	var tokenUsage *ModelUsage
	completed := false

	for _, line := range strings.Split(string(body), "\n") {
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(line[len("data:"):])
		if data == "" || data == "[DONE]" {
			continue
		}
		var event speechSSEEvent
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			// Malformed event lines are tolerated, matching the baseline.
			continue
		}
		switch {
		case event.Type == "speech.audio.delta" && event.Audio != "":
			chunk, decodeErr := decodeSSEAudioChunk(event.Audio)
			if decodeErr != nil {
				return nil, nil, info.err(
					ErrorKindSpeechResponseInvalid,
					"Speech stream returned malformed audio data",
					decodeErr,
				)
			}
			if len(chunk) > 0 {
				chunks = append(chunks, chunk)
			}
		case event.Type == "speech.audio.done":
			completed = true
			tokenUsage = convertOpenAISpeechTokenUsage(event.Usage)
		case event.Type == "error" || hasJSONValue(event.Error):
			protoErr := decodeSpeechStreamError(event, line)
			return nil, nil, mapProviderUpstreamError(
				manifest,
				resolution,
				info,
				protoErr,
				ErrorKindUpstreamStream,
			)
		}
	}

	// An empty or truncated stream must not settle as a successful (billable)
	// synthesis, matching textToSpeech.ts:115-118.
	if len(chunks) == 0 {
		return nil, nil, info.err(
			ErrorKindSpeechResponseInvalid,
			"Speech stream ended without audio",
			nil,
		)
	}
	if !completed {
		return nil, nil, info.err(
			ErrorKindSpeechResponseInvalid,
			"Speech stream ended before speech.audio.done",
			nil,
		)
	}
	total := 0
	for _, chunk := range chunks {
		total += len(chunk)
	}
	merged := make([]byte, 0, total)
	for _, chunk := range chunks {
		merged = append(merged, chunk...)
	}
	return merged, tokenUsage, nil
}
