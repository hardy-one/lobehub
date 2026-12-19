// Package gemini implements the Google Generative Language streaming protocol
// adapter.
package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

const (
	// DefaultBaseURL is the default Google Generative Language API base URL.
	DefaultBaseURL = "https://generativelanguage.googleapis.com"
	// MagicThoughtSignature bypasses Gemini thought-signature validation for
	// history replayed without provider signatures, matching the baseline
	// runtime's cross-provider fallback.
	MagicThoughtSignature = "skip_thought_signature_validator"

	defaultAPIVersion = "v1beta"
)

var geminiVersionPattern = regexp.MustCompile(`(?i)gemini-(\d+)(?:\.(\d+))?`)

// Protocol builds Gemini streamGenerateContent requests and decodes their
// streaming responses.
type Protocol struct {
	baseURL         string
	apiKey          string
	headers         http.Header
	apiVersion      string
	modelPathPrefix string
}

// New constructs a Gemini protocol adapter.
func New(cfg protocol.ClientConfig) *Protocol {
	var headers http.Header
	if cfg.Headers != nil {
		headers = cfg.Headers.Clone()
	}
	apiVersion := strings.TrimSpace(cfg.APIVersion)
	if apiVersion == "" {
		apiVersion = defaultAPIVersion
	}

	return &Protocol{
		baseURL:         normalizeBaseURL(cfg.BaseURL, apiVersion),
		apiKey:          cfg.APIKey,
		headers:         headers,
		apiVersion:      apiVersion,
		modelPathPrefix: strings.Trim(strings.TrimSpace(cfg.ModelPathPrefix), "/"),
	}
}

var (
	_ protocol.Decoder         = (*Protocol)(nil)
	_ protocol.RequestBuilder  = (*Protocol)(nil)
	_ protocol.ResponseDecoder = (*Protocol)(nil)
)

func normalizeBaseURL(raw, apiVersion string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultBaseURL
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return trimmed
	}

	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(path, "/"+apiVersion) {
		path = strings.TrimSuffix(path, "/"+apiVersion)
	}
	parsed.Path = path
	parsed.RawPath = ""
	return parsed.String()
}

func streamURL(baseURL, apiVersion, modelPathPrefix, model string) (string, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return "", &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "gemini: model is required",
		}
	}
	if strings.Contains(model, "..") || strings.ContainsAny(model, "?&") {
		return "", &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  fmt.Sprintf("gemini: invalid model %q", model),
		}
	}

	modelPath := model
	if modelPathPrefix != "" {
		if !strings.HasPrefix(modelPath, "projects/") &&
			!strings.HasPrefix(modelPath, "publishers/") {
			modelPath = strings.TrimPrefix(modelPath, "models/")
			modelPath = modelPathPrefix + "/models/" + modelPath
		}
	} else if !strings.HasPrefix(modelPath, "models/") &&
		!strings.HasPrefix(modelPath, "tunedModels/") {
		modelPath = "models/" + modelPath
	}

	endpoint, err := protocol.JoinURL(
		baseURL,
		apiVersion+"/"+modelPath+":streamGenerateContent",
	)
	if err != nil {
		return "", err
	}

	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("gemini: parse endpoint: %w", err)
	}
	query := parsed.Query()
	query.Set("alt", "sse")
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

type generateContentRequest struct {
	Contents          []content         `json:"contents"`
	SystemInstruction *content          `json:"systemInstruction,omitempty"`
	Tools             []tool            `json:"tools,omitempty"`
	GenerationConfig  *generationConfig `json:"generationConfig,omitempty"`
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type part struct {
	Text             string            `json:"text,omitempty"`
	ThoughtSignature string            `json:"thoughtSignature,omitempty"`
	FunctionCall     *functionCall     `json:"functionCall,omitempty"`
	FunctionResponse *functionResponse `json:"functionResponse,omitempty"`
}

type functionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type functionResponse struct {
	ID       string                 `json:"id,omitempty"`
	Name     string                 `json:"name"`
	Response functionResponseResult `json:"response"`
}

type functionResponseResult struct {
	Result string `json:"result"`
}

type tool struct {
	FunctionDeclarations []functionDeclaration `json:"functionDeclarations"`
}

type functionDeclaration struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parametersJsonSchema"`
}

type generationConfig struct {
	MaxOutputTokens *int     `json:"maxOutputTokens,omitempty"`
	Temperature     *float64 `json:"temperature,omitempty"`
}

// BuildRequest constructs a POST
// /v1beta/models/{model}:streamGenerateContent?alt=sse request.
func (p *Protocol) BuildRequest(ctx context.Context, req protocol.Request) (*http.Request, error) {
	if p == nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "gemini: nil protocol",
		}
	}

	endpoint, err := streamURL(p.baseURL, p.apiVersion, p.modelPathPrefix, req.Model)
	if err != nil {
		return nil, err
	}
	body, err := buildBody(req)
	if err != nil {
		return nil, err
	}

	headers := make(http.Header)
	if p.apiKey != "" {
		headers.Set("x-goog-api-key", p.apiKey)
	}
	for key, values := range p.headers {
		headers.Del(key)
		for _, value := range values {
			headers.Add(key, value)
		}
	}

	return protocol.NewJSONRequest(
		ctx,
		http.MethodPost,
		endpoint,
		body,
		"",
		headers,
	)
}

func buildBody(req protocol.Request) (generateContentRequest, error) {
	includeIDs := supportsFunctionCallID(req.Model)

	systemParts := make([]string, 0)
	toolNames := make(map[string]string)
	for _, message := range req.Messages {
		switch message.Role {
		case protocol.RoleSystem, protocol.RoleDeveloper:
			if strings.TrimSpace(message.Content) != "" {
				systemParts = append(systemParts, message.Content)
			}
		case protocol.RoleAssistant:
			for _, call := range message.ToolCalls {
				if call.ID != "" && call.Function.Name != "" {
					toolNames[call.ID] = call.Function.Name
				}
			}
		}
	}

	var systemInstruction *content
	if len(systemParts) > 0 {
		systemInstruction = &content{
			Role:  "user",
			Parts: []part{{Text: strings.Join(systemParts, "\n\n")}},
		}
	}

	contents := make([]content, 0, len(req.Messages))
	for _, message := range req.Messages {
		switch message.Role {
		case protocol.RoleSystem, protocol.RoleDeveloper:
			continue
		case protocol.RoleTool:
			name := toolNames[message.ToolCallID]
			if name == "" {
				if strings.TrimSpace(message.Content) == "" {
					continue
				}
				contents = append(contents, content{
					Role: "user",
					Parts: []part{{
						Text:             message.Content,
						ThoughtSignature: MagicThoughtSignature,
					}},
				})
				continue
			}

			response := functionResponse{
				Name:     name,
				Response: functionResponseResult{Result: message.Content},
			}
			if includeIDs && message.ToolCallID != "" {
				response.ID = message.ToolCallID
			}
			toolContent := content{
				Role:  "user",
				Parts: []part{{FunctionResponse: &response}},
			}
			if last := len(contents) - 1; last >= 0 && allFunctionResponses(contents[last]) {
				contents[last].Parts = append(contents[last].Parts, toolContent.Parts...)
				continue
			}
			contents = append(contents, toolContent)
		case protocol.RoleAssistant:
			parts := make([]part, 0, len(message.ToolCalls)+1)
			if strings.TrimSpace(message.Content) != "" {
				parts = append(parts, part{
					Text:             message.Content,
					ThoughtSignature: MagicThoughtSignature,
				})
			}
			for _, call := range message.ToolCalls {
				callPayload := functionCall{
					Name: call.Function.Name,
					Args: normalizeToolArgs(call.Function.Arguments),
				}
				if includeIDs && call.ID != "" {
					callPayload.ID = call.ID
				}
				parts = append(parts, part{
					FunctionCall:     &callPayload,
					ThoughtSignature: MagicThoughtSignature,
				})
			}
			if len(parts) == 0 {
				continue
			}
			contents = append(contents, content{Role: "model", Parts: parts})
		default:
			if strings.TrimSpace(message.Content) == "" {
				continue
			}
			contents = append(contents, content{
				Role: "user",
				Parts: []part{{
					Text:             message.Content,
					ThoughtSignature: MagicThoughtSignature,
				}},
			})
		}
	}

	tools, err := buildTools(req.Tools)
	if err != nil {
		return generateContentRequest{}, err
	}

	var config *generationConfig
	if req.MaxTokens != nil || req.Temperature != nil {
		config = &generationConfig{
			MaxOutputTokens: req.MaxTokens,
			Temperature:     req.Temperature,
		}
	}

	return generateContentRequest{
		Contents:          contents,
		SystemInstruction: systemInstruction,
		Tools:             tools,
		GenerationConfig:  config,
	}, nil
}

func allFunctionResponses(item content) bool {
	if item.Role != "user" || len(item.Parts) == 0 {
		return false
	}
	for _, entry := range item.Parts {
		if entry.FunctionResponse == nil {
			return false
		}
	}
	return true
}

func normalizeToolArgs(arguments string) json.RawMessage {
	trimmed := strings.TrimSpace(arguments)
	if trimmed == "" {
		return json.RawMessage("{}")
	}

	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return json.RawMessage("{}")
	}

	switch typed := value.(type) {
	case map[string]any:
		return marshalObject(typed)
	case []any:
		if len(typed) > 0 {
			if first, ok := typed[0].(map[string]any); ok {
				return marshalObject(first)
			}
		}
	}
	return json.RawMessage("{}")
}

func marshalObject(value map[string]any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage("{}")
	}
	return json.RawMessage(encoded)
}

func buildTools(tools []protocol.Tool) ([]tool, error) {
	if len(tools) == 0 {
		return nil, nil
	}

	seen := make(map[string]struct{}, len(tools))
	declarations := make([]functionDeclaration, 0, len(tools))
	for _, entry := range tools {
		name := entry.Function.Name
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}

		schema, err := normalizeToolSchema(name, entry.Function.Parameters)
		if err != nil {
			return nil, err
		}
		declarations = append(declarations, functionDeclaration{
			Name:        name,
			Description: entry.Function.Description,
			Parameters:  schema,
		})
	}

	if len(declarations) == 0 {
		return nil, nil
	}
	return []tool{{FunctionDeclarations: declarations}}, nil
}

func normalizeToolSchema(name string, raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return defaultToolSchema(), nil
	}
	if !json.Valid(trimmed) {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  fmt.Sprintf("gemini: tool %q has an invalid JSON schema", name),
		}
	}

	var parsed struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil || len(parsed.Properties) == 0 {
		return defaultToolSchema(), nil
	}
	return append(json.RawMessage(nil), trimmed...), nil
}

func defaultToolSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"dummy":{"type":"string"}}}`)
}

func supportsFunctionCallID(model string) bool {
	match := geminiVersionPattern.FindStringSubmatch(model)
	if len(match) < 2 {
		return false
	}
	major, err := strconv.Atoi(match[1])
	if err != nil {
		return false
	}
	minor := 0
	if len(match) > 2 && match[2] != "" {
		minor, err = strconv.Atoi(match[2])
		if err != nil {
			return false
		}
	}
	return major > 3 || (major == 3 && minor >= 5)
}

// DecodeResponse maps non-2xx responses to protocol.Error and decodes a
// successful streamGenerateContent SSE stream.
func (p *Protocol) DecodeResponse(
	ctx context.Context,
	resp *http.Response,
	emit protocol.EmitFunc,
) error {
	return protocol.DecodeResponse(ctx, resp, p, emit)
}

// Decode reads a Gemini SSE stream and emits normalized events.
func (*Protocol) Decode(
	ctx context.Context,
	r io.Reader,
	emit protocol.EmitFunc,
) error {
	if r == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "gemini: nil stream",
		}
	}
	if emit == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "gemini: nil event sink",
		}
	}

	state := streamState{}
	sse := protocol.NewSSEReader(r)
	sawData := false
	var lastUsage *usageMetadata

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		sseEvent, err := sse.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return incompleteError(sawData)
			}
			return fmt.Errorf("gemini: read SSE stream: %w", err)
		}
		if sseEvent.Done {
			return incompleteError(sawData)
		}

		data := strings.TrimSpace(sseEvent.Data)
		if data == "" {
			continue
		}
		sawData = true

		var chunk generateContentResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return fmt.Errorf("gemini: decode stream chunk: %w", err)
		}

		if chunk.Error != nil {
			streamErr := decodeStreamError(chunk.Error)
			if err := emitEvent(ctx, emit, *streamErr); err != nil {
				return err
			}
			return nil
		}
		if chunk.UsageMetadata != nil {
			lastUsage = chunk.UsageMetadata
		}
		if chunk.PromptFeedback != nil && chunk.PromptFeedback.BlockReason != "" {
			blocked := blockedReasonError(chunk.PromptFeedback.BlockReason)
			if err := emitEvent(ctx, emit, *blocked); err != nil {
				return err
			}
			return nil
		}

		stop, err := state.decodeChunk(ctx, &chunk, lastUsage, emit)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
}

func incompleteError(sawData bool) error {
	if !sawData {
		return &protocol.Error{
			Category: protocol.ErrorCategoryStream,
			Code:     "empty_stream",
			Message:  "gemini: stream is empty",
		}
	}
	return &protocol.Error{
		Category: protocol.ErrorCategoryStream,
		Code:     "truncated_stream",
		Message:  "gemini: stream ended before a finish reason",
	}
}

type streamState struct {
	nextToolIndex int
}

type generateContentResponse struct {
	Candidates     []candidate     `json:"candidates"`
	PromptFeedback *promptFeedback `json:"promptFeedback"`
	UsageMetadata  *usageMetadata  `json:"usageMetadata"`
	Error          *errorPayload   `json:"error"`
}

type candidate struct {
	Content      *responseContent `json:"content"`
	FinishReason string           `json:"finishReason"`
}

type responseContent struct {
	Role  string         `json:"role"`
	Parts []responsePart `json:"parts"`
}

type responsePart struct {
	Text         *string               `json:"text"`
	Thought      bool                  `json:"thought"`
	FunctionCall *functionCallResponse `json:"functionCall"`
}

type functionCallResponse struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type promptFeedback struct {
	BlockReason string `json:"blockReason"`
}

type usageMetadata struct {
	PromptTokenCount        *int64 `json:"promptTokenCount"`
	CandidatesTokenCount    *int64 `json:"candidatesTokenCount"`
	TotalTokenCount         *int64 `json:"totalTokenCount"`
	CachedContentTokenCount *int64 `json:"cachedContentTokenCount"`
	ThoughtsTokenCount      *int64 `json:"thoughtsTokenCount"`
	ToolUsePromptTokenCount *int64 `json:"toolUsePromptTokenCount"`
}

type errorPayload struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
	Status  string          `json:"status"`
}

func (s *streamState) decodeChunk(
	ctx context.Context,
	chunk *generateContentResponse,
	lastUsage *usageMetadata,
	emit protocol.EmitFunc,
) (bool, error) {
	if chunk == nil || len(chunk.Candidates) == 0 {
		return false, nil
	}

	candidate := chunk.Candidates[0]
	if candidate.FinishReason != "" && isBlockedFinishReason(candidate.FinishReason) {
		if err := emitUsage(ctx, emit, lastUsage); err != nil {
			return false, err
		}
		if err := emitEvent(ctx, emit, *blockedReasonError(candidate.FinishReason)); err != nil {
			return false, err
		}
		return true, nil
	}

	if candidate.Content != nil {
		for _, entry := range candidate.Content.Parts {
			if entry.Text != nil && *entry.Text != "" {
				if entry.Thought {
					if err := emitEvent(ctx, emit, protocol.ReasoningDelta{Text: *entry.Text}); err != nil {
						return false, err
					}
				} else {
					if err := emitEvent(ctx, emit, protocol.TextDelta{Text: *entry.Text}); err != nil {
						return false, err
					}
				}
			}

			if entry.FunctionCall != nil {
				toolIndex := s.nextToolIndex
				s.nextToolIndex++

				name := entry.FunctionCall.Name
				id := entry.FunctionCall.ID
				if id == "" {
					id = generatedToolCallID(name, toolIndex)
				}
				if err := emitEvent(ctx, emit, protocol.ToolCallDelta{
					Index:     toolIndex,
					ID:        id,
					Name:      name,
					Arguments: toolArgsString(entry.FunctionCall.Args),
					Type:      "function",
				}); err != nil {
					return false, err
				}
			}
		}
	}

	if candidate.FinishReason == "" {
		return false, nil
	}

	if err := emitUsage(ctx, emit, lastUsage); err != nil {
		return false, err
	}
	if err := emitEvent(ctx, emit, protocol.Done{
		FinishReason: normalizeFinishReason(candidate.FinishReason),
	}); err != nil {
		return false, err
	}
	return true, nil
}

func emitUsage(
	ctx context.Context,
	emit protocol.EmitFunc,
	usage *usageMetadata,
) error {
	if usage == nil {
		return nil
	}
	return emitEvent(ctx, emit, convertUsage(usage))
}

func convertUsage(usage *usageMetadata) protocol.Usage {
	promptTokens := derefInt64(usage.PromptTokenCount) + derefInt64(usage.ToolUsePromptTokenCount)
	reasoningTokens := derefInt64(usage.ThoughtsTokenCount)
	completionTokens := derefInt64(usage.CandidatesTokenCount) + reasoningTokens

	totalTokens := derefInt64(usage.TotalTokenCount)
	if usage.TotalTokenCount == nil || totalTokens == 0 {
		totalTokens = promptTokens + completionTokens
	}

	return protocol.Usage{
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      totalTokens,
		CachedTokens:     derefInt64(usage.CachedContentTokenCount),
		ReasoningTokens:  reasoningTokens,
	}
}

func toolArgsString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, trimmed); err != nil {
		return ""
	}
	return compact.String()
}

func generatedToolCallID(name string, index int) string {
	if name == "" {
		name = "unknown_tool_call"
	}
	return fmt.Sprintf("%s_%d", name, index)
}

func normalizeFinishReason(reason string) string {
	switch strings.ToUpper(strings.TrimSpace(reason)) {
	case "STOP", "FINISH_REASON_UNSPECIFIED":
		return "stop"
	case "MAX_TOKENS":
		return "length"
	case "MALFORMED_FUNCTION_CALL":
		return "malformed_function_call"
	default:
		return strings.ToLower(strings.TrimSpace(reason))
	}
}

func isBlockedFinishReason(reason string) bool {
	_, ok := blockReasonMessages[strings.ToUpper(strings.TrimSpace(reason))]
	return ok
}

func blockedReasonError(reason string) *protocol.Error {
	code := strings.ToUpper(strings.TrimSpace(reason))
	return &protocol.Error{
		Category: protocol.ErrorCategoryContentFilter,
		Code:     code,
		Message:  blockReasonMessage(code),
	}
}

func blockReasonMessage(reason string) string {
	reason = strings.ToUpper(strings.TrimSpace(reason))
	if message, ok := blockReasonMessages[reason]; ok {
		return message
	}
	return "The content was blocked (" + reason + "). Please adjust it and try again."
}

var blockReasonMessages = map[string]string{
	"BLOCKLIST":                "The content includes blocked terms. Please rephrase and try again.",
	"IMAGE_SAFETY":             "The generated image was blocked for safety reasons. Please try modifying your request.",
	"IMAGE_PROHIBITED_CONTENT": "The generated image was blocked due to prohibited content. Please modify your request and try again.",
	"LANGUAGE":                 "The requested language isn't supported. Please try again in a supported language.",
	"OTHER":                    "The content was blocked for an unknown reason. Please rephrase and try again.",
	"PROHIBITED_CONTENT":       "The content may contain prohibited content. Please adjust it and try again.",
	"RECITATION":               "The content was blocked due to recitation risk. Please use more original wording and try again.",
	"SAFETY":                   "The content was blocked for safety reasons. Please adjust it and try again.",
	"SPII":                     "The content may include sensitive personal information (SPII). Please remove sensitive details and try again.",
}

func decodeStreamError(payload *errorPayload) *protocol.Error {
	code := rawScalarString(payload.Code)
	message := payload.Message
	if message == "" {
		message = "gemini: provider reported an error mid-stream"
	}
	normalized := protocol.NewStreamError(code, payload.Status, message)
	if statusCode, err := strconv.Atoi(code); err == nil {
		normalized.StatusCode = statusCode
	}
	return normalized
}

func derefInt64(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func rawScalarString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err == nil {
		return text
	}
	return string(trimmed)
}

func emitEvent(ctx context.Context, emit protocol.EmitFunc, event protocol.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return emit(event)
}
