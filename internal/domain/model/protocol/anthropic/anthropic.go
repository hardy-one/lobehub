// Package anthropic implements the Anthropic Messages API streaming protocol
// adapter.
package anthropic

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
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

const (
	// DefaultBaseURL is the default Anthropic API base URL.
	DefaultBaseURL = "https://api.anthropic.com"
	// DefaultVersion is the Anthropic API version header sent with requests.
	DefaultVersion = "2023-06-01"

	messagesPath          = "/v1/messages"
	defaultMaxTokens      = 64000
	smallContextMaxTokens = 4096
)

var smallContextWindowPatterns = []*regexp.Regexp{
	regexp.MustCompile(`claude-3-opus-20240229`),
	regexp.MustCompile(`claude-3-haiku-20240307`),
	regexp.MustCompile(`claude-v2(:1)?$`),
}

// Protocol builds Anthropic Messages requests and decodes their streaming
// responses.
type Protocol struct {
	baseURL string
	apiKey  string
	headers http.Header
}

// New constructs an Anthropic Messages protocol adapter.
func New(cfg protocol.ClientConfig) *Protocol {
	var headers http.Header
	if cfg.Headers != nil {
		headers = cfg.Headers.Clone()
	}

	return &Protocol{
		baseURL: normalizeBaseURL(cfg.BaseURL),
		apiKey:  cfg.APIKey,
		headers: headers,
	}
}

var (
	_ protocol.Decoder         = (*Protocol)(nil)
	_ protocol.RequestBuilder  = (*Protocol)(nil)
	_ protocol.ResponseDecoder = (*Protocol)(nil)
)

func normalizeBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultBaseURL
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return trimmed
	}

	path := strings.TrimRight(parsed.Path, "/")
	switch {
	case strings.HasSuffix(path, "/v1/messages"):
		path = strings.TrimSuffix(path, "/v1/messages")
	case strings.HasSuffix(path, "/v1"):
		path = strings.TrimSuffix(path, "/v1")
	}
	parsed.Path = path
	parsed.RawPath = ""
	return parsed.String()
}

type messagesRequest struct {
	Model       string            `json:"model"`
	MaxTokens   int               `json:"max_tokens"`
	Messages    []messageParam    `json:"messages"`
	System      []systemTextBlock `json:"system,omitempty"`
	Stream      bool              `json:"stream"`
	Temperature *float64          `json:"temperature,omitempty"`
	Tools       []toolParam       `json:"tools,omitempty"`
}

type systemTextBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type messageParam struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
}

type toolParam struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// BuildRequest constructs a POST /v1/messages request. System and developer
// messages are combined into the top-level system prompt; history messages are
// mapped to Anthropic text, tool_use, and tool_result blocks.
func (p *Protocol) BuildRequest(ctx context.Context, req protocol.Request) (*http.Request, error) {
	if p == nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "anthropic: nil protocol",
		}
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "anthropic: model is required",
		}
	}

	body, err := buildBody(req, model)
	if err != nil {
		return nil, err
	}

	endpoint, err := protocol.JoinURL(p.baseURL, messagesPath)
	if err != nil {
		return nil, err
	}

	headers := make(http.Header)
	if p.apiKey != "" {
		headers.Set("x-api-key", p.apiKey)
	}
	headers.Set("anthropic-version", DefaultVersion)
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

func buildBody(req protocol.Request, model string) (messagesRequest, error) {
	systemParts := make([]string, 0)
	for _, message := range req.Messages {
		if message.Role != protocol.RoleSystem && message.Role != protocol.RoleDeveloper {
			continue
		}
		if strings.TrimSpace(message.Content) != "" {
			systemParts = append(systemParts, message.Content)
		}
	}

	var system []systemTextBlock
	if len(systemParts) > 0 {
		system = []systemTextBlock{{
			Type: "text",
			Text: strings.Join(systemParts, "\n\n"),
		}}
	}

	tools, err := buildTools(req.Tools)
	if err != nil {
		return messagesRequest{}, err
	}

	return messagesRequest{
		Model:       model,
		MaxTokens:   resolveMaxTokens(req),
		Messages:    buildMessages(req.Messages),
		System:      system,
		Stream:      req.Stream,
		Temperature: req.Temperature,
		Tools:       tools,
	}, nil
}

func resolveMaxTokens(req protocol.Request) int {
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		return *req.MaxTokens
	}
	for _, pattern := range smallContextWindowPatterns {
		if pattern.MatchString(req.Model) {
			return smallContextMaxTokens
		}
	}
	return defaultMaxTokens
}

func buildMessages(messages []protocol.Message) []messageParam {
	validToolCallIDs := make(map[string]struct{})
	for _, message := range messages {
		if message.Role != protocol.RoleAssistant {
			continue
		}
		for _, call := range message.ToolCalls {
			if call.ID != "" {
				validToolCallIDs[call.ID] = struct{}{}
			}
		}
	}

	toolResults := make(map[string]contentBlock)
	for _, message := range messages {
		if message.Role != protocol.RoleTool || message.ToolCallID == "" {
			continue
		}
		if _, ok := validToolCallIDs[message.ToolCallID]; !ok {
			continue
		}
		toolResults[message.ToolCallID] = contentBlock{
			Type:      "tool_result",
			ToolUseID: message.ToolCallID,
			Content:   toolResultContent(message.Content),
		}
	}

	converted := make([]messageParam, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case protocol.RoleSystem, protocol.RoleDeveloper:
			continue
		case protocol.RoleTool:
			if _, ok := toolResults[message.ToolCallID]; ok {
				continue
			}
			if strings.TrimSpace(message.Content) == "" {
				continue
			}
			converted = append(converted, messageParam{
				Role:    "user",
				Content: message.Content,
			})
		case protocol.RoleAssistant:
			if len(message.ToolCalls) > 0 {
				paired := make([]protocol.ToolCall, 0, len(message.ToolCalls))
				for _, call := range message.ToolCalls {
					if call.ID == "" {
						continue
					}
					if _, ok := toolResults[call.ID]; ok {
						paired = append(paired, call)
					}
				}
				if len(paired) > 0 {
					blocks := make([]contentBlock, 0, len(paired)+1)
					if strings.TrimSpace(message.Content) != "" {
						blocks = append(blocks, contentBlock{Type: "text", Text: message.Content})
					}
					resultBlocks := make([]contentBlock, 0, len(paired))
					for _, call := range paired {
						blocks = append(blocks, contentBlock{
							Type:  "tool_use",
							ID:    call.ID,
							Name:  call.Function.Name,
							Input: normalizeToolInput(call.Function.Arguments),
						})
						resultBlocks = append(resultBlocks, toolResults[call.ID])
					}
					converted = append(
						converted,
						messageParam{
							Role:    "assistant",
							Content: blocks,
						},
						messageParam{
							Role:    "user",
							Content: resultBlocks,
						},
					)
					continue
				}
			}
			if strings.TrimSpace(message.Content) == "" {
				continue
			}
			converted = append(converted, messageParam{
				Role:    "assistant",
				Content: message.Content,
			})
		default:
			if strings.TrimSpace(message.Content) == "" {
				continue
			}
			converted = append(converted, messageParam{
				Role:    "user",
				Content: message.Content,
			})
		}
	}
	return converted
}

func toolResultContent(content string) string {
	if strings.TrimSpace(content) == "" {
		return "<empty_content>"
	}
	return content
}

func normalizeToolInput(arguments string) json.RawMessage {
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

func buildTools(tools []protocol.Tool) ([]toolParam, error) {
	if len(tools) == 0 {
		return nil, nil
	}

	converted := make([]toolParam, 0, len(tools))
	for _, tool := range tools {
		schema := bytes.TrimSpace(tool.Function.Parameters)
		switch {
		case len(schema) == 0 || bytes.Equal(schema, []byte("null")):
			schema = []byte(`{"type":"object","properties":{}}`)
		case !json.Valid(schema):
			return nil, &protocol.Error{
				Category: protocol.ErrorCategoryProtocol,
				Message:  fmt.Sprintf("anthropic: tool %q has an invalid JSON schema", tool.Function.Name),
			}
		}

		converted = append(converted, toolParam{
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
			InputSchema: append(json.RawMessage(nil), schema...),
		})
	}
	return converted, nil
}

// DecodeResponse maps non-2xx responses to protocol.Error and decodes a
// successful Messages API SSE stream.
func (p *Protocol) DecodeResponse(
	ctx context.Context,
	resp *http.Response,
	emit protocol.EmitFunc,
) error {
	return protocol.DecodeResponse(ctx, resp, p, emit)
}

// Decode reads a Messages API SSE stream and emits normalized events.
func (*Protocol) Decode(
	ctx context.Context,
	r io.Reader,
	emit protocol.EmitFunc,
) error {
	if r == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "anthropic: nil stream",
		}
	}
	if emit == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "anthropic: nil event sink",
		}
	}

	state := streamState{toolsByBlock: make(map[int]toolState)}
	sse := protocol.NewSSEReader(r)
	sawData := false

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		sseEvent, err := sse.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return state.incompleteError(sawData)
			}
			return fmt.Errorf("anthropic: read SSE stream: %w", err)
		}
		if sseEvent.Done {
			return state.incompleteError(sawData)
		}

		data := strings.TrimSpace(sseEvent.Data)
		if data == "" {
			continue
		}
		sawData = true

		stop, err := state.decodeEvent(ctx, []byte(data), sseEvent.Event, emit)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
}

type streamState struct {
	usage         usageState
	usageEmitted  bool
	toolsByBlock  map[int]toolState
	nextToolIndex int
	doneEmitted   bool
}

type toolState struct {
	index int
	id    string
	name  string
	typ   string
}

func (s *streamState) incompleteError(sawData bool) error {
	if !sawData {
		return &protocol.Error{
			Category: protocol.ErrorCategoryStream,
			Code:     "empty_stream",
			Message:  "anthropic: stream is empty",
		}
	}
	return &protocol.Error{
		Category: protocol.ErrorCategoryStream,
		Code:     "truncated_stream",
		Message:  "anthropic: stream ended before message_stop",
	}
}

type rawEvent struct {
	Type         string          `json:"type"`
	Message      json.RawMessage `json:"message"`
	Code         json.RawMessage `json:"code"`
	Index        *int            `json:"index"`
	ContentBlock json.RawMessage `json:"content_block"`
	Delta        json.RawMessage `json:"delta"`
	Usage        json.RawMessage `json:"usage"`
	Error        json.RawMessage `json:"error"`
}

func (s *streamState) decodeEvent(
	ctx context.Context,
	data []byte,
	sseType string,
	emit protocol.EmitFunc,
) (bool, error) {
	var event rawEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return false, fmt.Errorf("anthropic: decode stream event: %w", err)
	}

	eventType := event.Type
	if eventType == "" {
		eventType = sseType
	}
	if eventType == "" {
		return false, fmt.Errorf("anthropic: stream event is missing a type")
	}

	switch eventType {
	case "message_start":
		return false, s.decodeMessageStart(event)
	case "content_block_start":
		return false, s.decodeContentBlockStart(ctx, event, emit)
	case "content_block_delta":
		return false, s.decodeContentBlockDelta(ctx, event, emit)
	case "message_delta":
		return false, s.decodeMessageDelta(ctx, event, emit)
	case "message_stop":
		if err := s.finish(ctx, emit, "stop"); err != nil {
			return false, err
		}
		return true, nil
	case "error":
		return s.decodeErrorEvent(ctx, event, emit)
	default:
		return false, nil
	}
}

func (s *streamState) decodeMessageStart(event rawEvent) error {
	if len(bytes.TrimSpace(event.Message)) == 0 || bytes.Equal(bytes.TrimSpace(event.Message), []byte("null")) {
		return nil
	}

	var payload struct {
		Usage json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(event.Message, &payload); err != nil {
		return fmt.Errorf("anthropic: decode message_start: %w", err)
	}
	return s.mergeUsage(payload.Usage)
}

type contentBlockStart struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Thinking string `json:"thinking"`
	ID       string `json:"id"`
	Name     string `json:"name"`
}

func (s *streamState) decodeContentBlockStart(
	ctx context.Context,
	event rawEvent,
	emit protocol.EmitFunc,
) error {
	if event.Index == nil {
		return fmt.Errorf("anthropic: content_block_start is missing an index")
	}

	var block contentBlockStart
	if len(bytes.TrimSpace(event.ContentBlock)) > 0 {
		if err := json.Unmarshal(event.ContentBlock, &block); err != nil {
			return fmt.Errorf("anthropic: decode content_block_start: %w", err)
		}
	}
	if block.Type == "" {
		return fmt.Errorf("anthropic: content_block_start is missing a block type")
	}

	switch block.Type {
	case "text":
		if block.Text != "" {
			return emitEvent(ctx, emit, protocol.TextDelta{Text: block.Text})
		}
	case "thinking":
		if block.Thinking != "" {
			return emitEvent(ctx, emit, protocol.ReasoningDelta{Text: block.Thinking})
		}
	case "tool_use", "server_tool_use":
		toolIndex := s.nextToolIndex
		s.nextToolIndex++
		state := toolState{
			index: toolIndex,
			id:    block.ID,
			name:  block.Name,
			typ:   "function",
		}
		s.toolsByBlock[*event.Index] = state
		return emitEvent(ctx, emit, protocol.ToolCallDelta{
			Index: state.index,
			ID:    state.id,
			Name:  state.name,
			Type:  state.typ,
		})
	}
	return nil
}

type contentBlockDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Thinking    string `json:"thinking"`
	PartialJSON string `json:"partial_json"`
}

func (s *streamState) decodeContentBlockDelta(
	ctx context.Context,
	event rawEvent,
	emit protocol.EmitFunc,
) error {
	var delta contentBlockDelta
	if len(bytes.TrimSpace(event.Delta)) > 0 {
		if err := json.Unmarshal(event.Delta, &delta); err != nil {
			return fmt.Errorf("anthropic: decode content_block_delta: %w", err)
		}
	}
	if delta.Type == "" {
		return fmt.Errorf("anthropic: content_block_delta is missing a delta type")
	}

	switch delta.Type {
	case "text_delta":
		if delta.Text != "" {
			return emitEvent(ctx, emit, protocol.TextDelta{Text: delta.Text})
		}
	case "thinking_delta":
		if delta.Thinking != "" {
			return emitEvent(ctx, emit, protocol.ReasoningDelta{Text: delta.Thinking})
		}
	case "input_json_delta":
		if event.Index == nil {
			return fmt.Errorf("anthropic: input_json_delta is missing a content block index")
		}
		state, ok := s.toolsByBlock[*event.Index]
		if !ok {
			return fmt.Errorf(
				"anthropic: input_json_delta for unknown content block %d",
				*event.Index,
			)
		}
		if delta.PartialJSON == "" {
			return nil
		}
		return emitEvent(ctx, emit, protocol.ToolCallDelta{
			Index:     state.index,
			ID:        state.id,
			Name:      state.name,
			Arguments: delta.PartialJSON,
			Type:      state.typ,
		})
	}
	return nil
}

func (s *streamState) decodeMessageDelta(
	ctx context.Context,
	event rawEvent,
	emit protocol.EmitFunc,
) error {
	var delta struct {
		StopReason json.RawMessage `json:"stop_reason"`
	}
	if len(bytes.TrimSpace(event.Delta)) > 0 {
		if err := json.Unmarshal(event.Delta, &delta); err != nil {
			return fmt.Errorf("anthropic: decode message_delta: %w", err)
		}
	}
	if err := s.mergeUsage(event.Usage); err != nil {
		return err
	}

	stopReason, ok := optionalString(delta.StopReason)
	if !ok || stopReason == "" {
		return nil
	}
	return s.finish(ctx, emit, normalizeStopReason(stopReason))
}

func (s *streamState) finish(
	ctx context.Context,
	emit protocol.EmitFunc,
	finishReason string,
) error {
	if s.doneEmitted {
		return nil
	}
	if err := s.emitUsage(ctx, emit); err != nil {
		return err
	}
	if err := emitEvent(ctx, emit, protocol.Done{FinishReason: finishReason}); err != nil {
		return err
	}
	s.doneEmitted = true
	return nil
}

func (s *streamState) decodeErrorEvent(
	ctx context.Context,
	event rawEvent,
	emit protocol.EmitFunc,
) (bool, error) {
	var nested struct {
		Type    string          `json:"type"`
		Message string          `json:"message"`
		Code    json.RawMessage `json:"code"`
	}
	hasNested := len(bytes.TrimSpace(event.Error)) > 0 &&
		!bytes.Equal(bytes.TrimSpace(event.Error), []byte("null"))
	if hasNested {
		if err := json.Unmarshal(event.Error, &nested); err != nil {
			return false, fmt.Errorf("anthropic: decode stream error: %w", err)
		}
	}

	message := nested.Message
	if message == "" {
		if topLevel, ok := optionalString(event.Message); ok {
			message = topLevel
		}
	}
	code := rawScalarString(nested.Code)
	if code == "" {
		code = rawScalarString(event.Code)
	}

	normalized := protocol.NewStreamError(code, nested.Type, message)
	if err := emitEvent(ctx, emit, *normalized); err != nil {
		return false, err
	}
	return true, nil
}

func (s *streamState) mergeUsage(raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}

	var usage anthropicUsage
	if err := json.Unmarshal(trimmed, &usage); err != nil {
		return fmt.Errorf("anthropic: decode usage: %w", err)
	}
	s.usage.merge(usage)
	return nil
}

func (s *streamState) emitUsage(ctx context.Context, emit protocol.EmitFunc) error {
	if !s.usage.present || s.usageEmitted {
		return nil
	}
	if err := emitEvent(ctx, emit, s.usage.normalized()); err != nil {
		return err
	}
	s.usageEmitted = true
	return nil
}

type anthropicUsage struct {
	InputTokens              *int64 `json:"input_tokens"`
	OutputTokens             *int64 `json:"output_tokens"`
	CacheCreationInputTokens *int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     *int64 `json:"cache_read_input_tokens"`
}

type usageState struct {
	inputTokens   int64
	outputTokens  int64
	cacheCreation int64
	cacheRead     int64
	hasOutput     bool
	present       bool
}

func (u *usageState) merge(raw anthropicUsage) {
	if raw.InputTokens == nil &&
		raw.OutputTokens == nil &&
		raw.CacheCreationInputTokens == nil &&
		raw.CacheReadInputTokens == nil {
		return
	}
	u.present = true

	reportsInput := raw.InputTokens != nil ||
		raw.CacheCreationInputTokens != nil ||
		raw.CacheReadInputTokens != nil
	reportedInputTotal := derefInt64(raw.InputTokens) +
		derefInt64(raw.CacheCreationInputTokens) +
		derefInt64(raw.CacheReadInputTokens)

	if reportsInput && (reportedInputTotal > 0 || u.totalInput() == 0) {
		if raw.InputTokens != nil {
			u.inputTokens = *raw.InputTokens
		}
		if raw.CacheCreationInputTokens != nil {
			u.cacheCreation = *raw.CacheCreationInputTokens
		}
		if raw.CacheReadInputTokens != nil {
			u.cacheRead = *raw.CacheReadInputTokens
		}
	}

	if raw.OutputTokens != nil && (*raw.OutputTokens > 0 || !u.hasOutput) {
		u.outputTokens = *raw.OutputTokens
		u.hasOutput = true
	}
}

func (u *usageState) totalInput() int64 {
	return u.inputTokens + u.cacheCreation + u.cacheRead
}

func (u *usageState) normalized() protocol.Usage {
	promptTokens := u.totalInput()
	return protocol.Usage{
		PromptTokens:        promptTokens,
		CompletionTokens:    u.outputTokens,
		TotalTokens:         promptTokens + u.outputTokens,
		CachedTokens:        u.cacheRead,
		CacheCreationTokens: u.cacheCreation,
	}
}

func derefInt64(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func normalizeStopReason(reason string) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "end_turn", "stop_sequence":
		return "stop"
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	case "refusal":
		return "content_filter"
	default:
		return reason
	}
}

func optionalString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", false
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", false
	}
	return value, true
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
