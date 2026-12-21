// Package model holds the pure, serializable value objects shared by the
// AgentRuntime state machine and the ContextEngine pipeline. It performs no
// I/O and has no dependency on any other internal package.
package model

import (
	"encoding/json"
	"strings"
)

// Role is a chat message role. The values mirror the runtime roles used by
// packages/agent-runtime and packages/context-engine.
type Role string

const (
	RoleSystem          Role = "system"
	RoleUser            Role = "user"
	RoleAssistant       Role = "assistant"
	RoleTool            Role = "tool"
	RoleCompressedGroup Role = "compressedGroup"
)

// IsValidRole reports whether role is one of the supported runtime roles.
func (r Role) IsValidRole() bool {
	switch r {
	case RoleSystem, RoleUser, RoleAssistant, RoleTool, RoleCompressedGroup:
		return true
	default:
		return false
	}
}

// ContentPartType identifies a multimodal content part.
type ContentPartType string

const (
	ContentPartText  ContentPartType = "text"
	ContentPartImage ContentPartType = "image"
	ContentPartFile  ContentPartType = "file"
)

// BlobRef identifies a stored blob without resolving it. Resolution is done
// outside the pure core and injected as a map keyed by BlobRef.Key().
type BlobRef struct {
	FileID     string `json:"fileId,omitempty"`
	ID         string `json:"id,omitempty"`
	URL        string `json:"url,omitempty"`
	StorageKey string `json:"storageKey,omitempty"`
	MimeType   string `json:"mimeType,omitempty"`
	Name       string `json:"name,omitempty"`
}

// Key returns the canonical lookup key for a blob reference. It prefers the
// stable file identity over an opaque storage key or URL.
func (b BlobRef) Key() string {
	switch {
	case b.FileID != "":
		return "file:" + b.FileID
	case b.ID != "":
		return "id:" + b.ID
	case b.StorageKey != "":
		return "key:" + b.StorageKey
	case b.URL != "":
		return "url:" + b.URL
	default:
		return ""
	}
}

// IsZero reports whether the reference carries no locator.
func (b BlobRef) IsZero() bool {
	return b.Key() == ""
}

// ResolvedBlob is a pre-resolved blob URL supplied to the pure pipeline.
type ResolvedBlob struct {
	Key      string `json:"key,omitempty"`
	FileID   string `json:"fileId,omitempty"`
	ID       string `json:"id,omitempty"`
	URL      string `json:"url,omitempty"`
	Resolved bool   `json:"resolved"`
	Error    string `json:"error,omitempty"`
}

// ContentPart is one piece of a message's multimodal content.
type ContentPart struct {
	Type        ContentPartType `json:"type"`
	Text        string          `json:"text,omitempty"`
	Blob        *BlobRef        `json:"blob,omitempty"`
	ResolvedURL string          `json:"resolvedUrl,omitempty"`
	Metadata    map[string]any  `json:"metadata,omitempty"`
}

// ToolCall is one tool invocation in the LobeHub payload shape.
type ToolCall struct {
	ID               string `json:"id"`
	Identifier       string `json:"identifier,omitempty"`
	APIName          string `json:"apiName,omitempty"`
	Arguments        string `json:"arguments,omitempty"`
	Type             string `json:"type,omitempty"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
}

// DisplayName returns the identifier-prefixed API name when both fields are
// present, mirroring the PLUGIN_SCHEMA_SEPARATOR shape in the TypeScript
// baseline. It is used for diagnostics and stable manifest rendering.
func (c ToolCall) DisplayName() string {
	if c.Identifier != "" && c.APIName != "" && c.Identifier != c.APIName {
		return c.Identifier + "____" + c.APIName
	}
	if c.APIName != "" {
		return c.APIName
	}
	return c.Identifier
}

// Message is the pure conversation message shared by runtime state and the
// context pipeline.
type Message struct {
	ID           string         `json:"id,omitempty"`
	Role         Role           `json:"role"`
	Content      string         `json:"content,omitempty"`
	ContentParts []ContentPart  `json:"contentParts,omitempty"`
	ToolCallID   string         `json:"toolCallId,omitempty"`
	ToolCalls    []ToolCall     `json:"toolCalls,omitempty"`
	ParentID     string         `json:"parentId,omitempty"`
	Name         string         `json:"name,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
}

// ToolManifest describes one model-callable tool.
type ToolManifest struct {
	Identifier           string          `json:"identifier"`
	APIName              string          `json:"apiName,omitempty"`
	Name                 string          `json:"name,omitempty"`
	Description          string          `json:"description,omitempty"`
	Parameters           json.RawMessage `json:"parameters,omitempty"`
	Source               string          `json:"source,omitempty"`
	RequiresApproval     bool            `json:"requiresApproval,omitempty"`
	MaxCallsPerOperation int             `json:"maxCallsPerOperation,omitempty"`
}

// FullName returns the stable manifest key. A manifest may be keyed by
// identifier alone or by identifier + apiName.
func (m ToolManifest) FullName() string {
	switch {
	case m.Identifier != "" && m.APIName != "":
		return m.Identifier + "____" + m.APIName
	case m.Identifier != "":
		return m.Identifier
	default:
		return m.APIName
	}
}

// SubAgentTask describes one child run dispatched by ExecSubAgents.
type SubAgentTask struct {
	ID              string `json:"id,omitempty"`
	TargetAgentID   string `json:"targetAgentId,omitempty"`
	Description     string `json:"description,omitempty"`
	Instruction     string `json:"instruction"`
	InheritMessages bool   `json:"inheritMessages,omitempty"`
	RunInClient     bool   `json:"runInClient,omitempty"`
	TimeoutMs       int64  `json:"timeoutMs,omitempty"`
}

// SelectOption is one choice in a human selection request.
type SelectOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Usage is the deterministic usage ledger mirrored from the TypeScript
// baseline. Cost is stored in micro-USD (1 USD = 1,000,000 units) to keep
// aggregation exact and golden replay stable.
type Usage struct {
	LLMCalls         int   `json:"llmCalls,omitempty"`
	PromptTokens     int64 `json:"promptTokens,omitempty"`
	CompletionTokens int64 `json:"completionTokens,omitempty"`
	TotalTokens      int64 `json:"totalTokens,omitempty"`
	CachedTokens     int64 `json:"cachedTokens,omitempty"`
	ReasoningTokens  int64 `json:"reasoningTokens,omitempty"`
	ToolCalls        int   `json:"toolCalls,omitempty"`
	SubAgentCalls    int   `json:"subAgentCalls,omitempty"`
	CostMicroUSD     int64 `json:"costMicroUsd,omitempty"`
}

// Add accumulates other into u.
func (u *Usage) Add(other Usage) {
	if u == nil {
		return
	}
	u.LLMCalls += other.LLMCalls
	u.PromptTokens += other.PromptTokens
	u.CompletionTokens += other.CompletionTokens
	u.TotalTokens += other.TotalTokens
	u.CachedTokens += other.CachedTokens
	u.ReasoningTokens += other.ReasoningTokens
	u.ToolCalls += other.ToolCalls
	u.SubAgentCalls += other.SubAgentCalls
	u.CostMicroUSD += other.CostMicroUSD
}

// CloneMessage deep-copies a message so callers can treat state as immutable.
func CloneMessage(message Message) Message {
	clone := message
	if message.ContentParts != nil {
		clone.ContentParts = make([]ContentPart, len(message.ContentParts))
		for index, part := range message.ContentParts {
			clone.ContentParts[index] = CloneContentPart(part)
		}
	}
	if message.ToolCalls != nil {
		clone.ToolCalls = CloneToolCalls(message.ToolCalls)
	}
	clone.Metadata = CloneMetadata(message.Metadata)
	return clone
}

// CloneMessages deep-copies a message slice.
func CloneMessages(messages []Message) []Message {
	if messages == nil {
		return nil
	}
	clone := make([]Message, len(messages))
	for index, message := range messages {
		clone[index] = CloneMessage(message)
	}
	return clone
}

// CloneContentPart deep-copies a content part.
func CloneContentPart(part ContentPart) ContentPart {
	clone := part
	if part.Blob != nil {
		blob := *part.Blob
		clone.Blob = &blob
	}
	clone.Metadata = CloneMetadata(part.Metadata)
	return clone
}

// CloneToolCall deep-copies a tool call.
func CloneToolCall(call ToolCall) ToolCall {
	return call
}

// CloneToolCalls deep-copies a tool call slice.
func CloneToolCalls(calls []ToolCall) []ToolCall {
	if calls == nil {
		return nil
	}
	clone := make([]ToolCall, len(calls))
	copy(clone, calls)
	return clone
}

// CloneToolManifests deep-copies tool manifests, including their raw schema
// JSON.
func CloneToolManifests(manifests []ToolManifest) []ToolManifest {
	if manifests == nil {
		return nil
	}
	clone := make([]ToolManifest, len(manifests))
	for index, manifest := range manifests {
		clone[index] = manifest
		if manifest.Parameters != nil {
			clone[index].Parameters = append(json.RawMessage(nil), manifest.Parameters...)
		}
	}
	return clone
}

// CloneSubAgentTasks deep-copies sub-agent task definitions.
func CloneSubAgentTasks(tasks []SubAgentTask) []SubAgentTask {
	if tasks == nil {
		return nil
	}
	clone := make([]SubAgentTask, len(tasks))
	copy(clone, tasks)
	return clone
}

// CloneSelectOptions deep-copies selection options.
func CloneSelectOptions(options []SelectOption) []SelectOption {
	if options == nil {
		return nil
	}
	clone := make([]SelectOption, len(options))
	copy(clone, options)
	return clone
}

// CloneMetadata deep-copies a JSON-like metadata map.
func CloneMetadata(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}
	clone := make(map[string]any, len(metadata))
	for key, value := range metadata {
		clone[key] = CloneAny(value)
	}
	return clone
}

// CloneAny deep-copies JSON-like metadata values.
func CloneAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return CloneMetadata(typed)
	case []any:
		clone := make([]any, len(typed))
		for index, item := range typed {
			clone[index] = CloneAny(item)
		}
		return clone
	case []string:
		clone := make([]string, len(typed))
		copy(clone, typed)
		return clone
	case map[string]string:
		clone := make(map[string]string, len(typed))
		for key, item := range typed {
			clone[key] = item
		}
		return clone
	default:
		return value
	}
}

// TrimmedDisplayName normalizes an empty display name to a stable placeholder.
func TrimmedDisplayName(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "unnamed"
	}
	return trimmed
}
