// Package context implements the pure, deterministic ContextEngine pipeline.
// Every processor reads only the supplied Input/PipelineContext values; no
// processor performs I/O, reads globals, or calls time.Now.
package context

import (
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// Canonical processor names in the spec §6.3 order.
const (
	ProcessorSystemRole            = "system_role"
	ProcessorAgentDocuments        = "agent_documents"
	ProcessorMemoryRecall          = "memory_recall"
	ProcessorKnowledgeRAG          = "knowledge_rag"
	ProcessorHistoryWindow         = "history_window"
	ProcessorCompressionTrigger    = "compression_trigger"
	ProcessorToolManifestInject    = "tool_manifest_inject"
	ProcessorMultimodalBlobResolve = "multimodal_blob_resolve"
)

// Deterministic defaults mirroring packages/agent-runtime tokenCounter.ts.
const (
	DefaultMaxWindowTokens       = 128_000
	DefaultThresholdRatio        = 0.5
	DefaultRecompressThreshold   = 0.65
	DefaultDriftMultiplier       = 1.25
	DefaultMinCompressibleTokens = 8_000
	DefaultKeepRecentTokens      = 8_000
	DefaultMinCompressibleRatio  = 0.15
	DefaultMaxKeepRecentRatio    = 0.15
	DefaultForceFinishPrompt     = "The execution budget has been reached. Do not call any tools. Provide a concise final response that summarizes the work completed and clearly states any remaining items."
)

// TokenCounter is the pure token-counting port. The production adapter can
// forward to the Rust lobe-token service; the default estimator is deterministic
// and requires no network or filesystem access.
type TokenCounter interface {
	CountText(text string) int
	CountMessage(message model.Message) int
	CountMessages(messages []model.Message) int
}

// DocumentBlock is an agent document resolved by the host before the pure
// pipeline runs.
type DocumentBlock struct {
	ID      string   `json:"id,omitempty"`
	Title   string   `json:"title,omitempty"`
	Path    string   `json:"path,omitempty"`
	Content string   `json:"content"`
	Notes   []string `json:"notes,omitempty"`
}

// MemoryBlock is one recalled user-memory item.
type MemoryBlock struct {
	ID      string `json:"id,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Content string `json:"content"`
}

// KnowledgeChunk is one retrieved RAG chunk.
type KnowledgeChunk struct {
	ID      string  `json:"id"`
	Source  string  `json:"source,omitempty"`
	Content string  `json:"content"`
	Score   float64 `json:"score,omitempty"`
}

// CompressionConfig controls HistoryWindow and CompressionTrigger. Zero values
// resolve to the deterministic defaults above. Pointers distinguish an explicit
// zero from an omitted override.
type CompressionConfig struct {
	Enabled                  *bool   `json:"enabled,omitempty"`
	MaxWindowTokens          int     `json:"maxWindowTokens,omitempty"`
	ThresholdRatio           float64 `json:"thresholdRatio,omitempty"`
	RecompressThresholdRatio float64 `json:"recompressThresholdRatio,omitempty"`
	DriftMultiplier          float64 `json:"driftMultiplier,omitempty"`
	MinCompressibleTokens    *int    `json:"minCompressibleTokens,omitempty"`
	KeepRecentTokens         *int    `json:"keepRecentTokens,omitempty"`
}

// IsEnabled reports whether compression is enabled (nil defaults to true).
func (c CompressionConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// Input is the complete, pre-resolved pure input to the ContextEngine.
type Input struct {
	SystemRole        string                        `json:"systemRole,omitempty"`
	AgentDocuments    []DocumentBlock               `json:"agentDocuments,omitempty"`
	Memories          []MemoryBlock                 `json:"memories,omitempty"`
	Knowledge         []KnowledgeChunk              `json:"knowledge,omitempty"`
	Messages          []model.Message               `json:"messages,omitempty"`
	ToolManifests     []model.ToolManifest          `json:"toolManifests,omitempty"`
	AllowedToolNames  []string                      `json:"allowedToolNames,omitempty"`
	DisabledPluginIDs []string                      `json:"disabledPluginIds,omitempty"`
	ResolvedBlobs     map[string]model.ResolvedBlob `json:"resolvedBlobs,omitempty"`
	Compression       CompressionConfig             `json:"compression,omitempty"`
	ForceFinish       bool                          `json:"forceFinish,omitempty"`
	ForceFinishReason string                        `json:"forceFinishReason,omitempty"`
	ForceFinishPrompt string                        `json:"forceFinishPrompt,omitempty"`
	// Tokenizer is an injected pure port. A nil value uses DefaultTokenCounter.
	Tokenizer TokenCounter `json:"-"`
}

// Processor is one composable pipeline stage.
type Processor interface {
	Name() string
	Process(ctx *PipelineContext) error
}

// StageTrace records one processor execution for deterministic replay.
type StageTrace struct {
	Name         string `json:"name"`
	Processed    bool   `json:"processed"`
	TokensBefore int    `json:"tokensBefore"`
	TokensAfter  int    `json:"tokensAfter"`
	Injected     int    `json:"injected,omitempty"`
	Trimmed      int    `json:"trimmed,omitempty"`
	Aborted      bool   `json:"aborted,omitempty"`
	AbortReason  string `json:"abortReason,omitempty"`
}

// CompressionDecision is the pure CompressionTrigger verdict.
type CompressionDecision struct {
	Required              bool   `json:"required"`
	Enabled               bool   `json:"enabled"`
	CurrentTokenCount     int    `json:"currentTokenCount"`
	AdjustedTokenCount    int    `json:"adjustedTokenCount"`
	Threshold             int    `json:"threshold"`
	MinCompressibleTokens int    `json:"minCompressibleTokens"`
	KeepRecentTokens      int    `json:"keepRecentTokens"`
	CompressibleTokens    int    `json:"compressibleTokens"`
	ExistingSummary       string `json:"existingSummary,omitempty"`
	TriggerReason         string `json:"triggerReason,omitempty"`
}

// CompressionInput is the pure request handed to a CompressionTransport
// implementation. No I/O occurs inside ContextEngine when this value is built.
type CompressionInput struct {
	ParentMessageID   string          `json:"parentMessageId,omitempty"`
	CurrentTokenCount int             `json:"currentTokenCount,omitempty"`
	Threshold         int             `json:"threshold,omitempty"`
	ExistingSummary   string          `json:"existingSummary,omitempty"`
	KeepRecentTokens  int             `json:"keepRecentTokens,omitempty"`
	Messages          []model.Message `json:"messages,omitempty"`
	CheapModelOnly    bool            `json:"cheapModelOnly,omitempty"`
}

// CompressionOutput is the transport result that the host feeds back into
// StepCompressionResult.
type CompressionOutput struct {
	ParentMessageID   string          `json:"parentMessageId,omitempty"`
	Messages          []model.Message `json:"messages,omitempty"`
	Summary           string          `json:"summary,omitempty"`
	CurrentTokenCount int             `json:"currentTokenCount,omitempty"`
	Skipped           bool            `json:"skipped,omitempty"`
	Error             string          `json:"error,omitempty"`
}

// PipelineContext is the mutable working state passed from processor to
// processor. It is never shared outside a single Engine.Process call.
type PipelineContext struct {
	Input         Input
	Messages      []model.Message
	Tools         []model.ToolManifest
	ResolvedBlobs map[string]model.ResolvedBlob
	Metadata      map[string]any
	Compression   CompressionDecision
	Abort         bool
	AbortReason   string
	Trace         []StageTrace

	stage              *StageTrace
	toolPromptInjected bool
}

// Output is the deterministic result of a full pipeline run.
type Output struct {
	Messages           []model.Message               `json:"messages,omitempty"`
	Tools              []model.ToolManifest          `json:"tools,omitempty"`
	ResolvedBlobs      map[string]model.ResolvedBlob `json:"resolvedBlobs,omitempty"`
	CurrentTokenCount  int                           `json:"currentTokenCount"`
	AdjustedTokenCount int                           `json:"adjustedTokenCount"`
	Compression        CompressionDecision           `json:"compression"`
	Trace              []StageTrace                  `json:"trace"`
	Aborted            bool                          `json:"aborted,omitempty"`
	AbortReason        string                        `json:"abortReason,omitempty"`
	Metadata           map[string]any                `json:"metadata,omitempty"`
}

// PipelineError wraps a processor failure with its stage name.
type PipelineError struct {
	Processor string
	Err       error
}

// Error implements error.
func (e *PipelineError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return fmt.Sprintf("context: processor %s failed", e.Processor)
	}
	return fmt.Sprintf("context: processor %s failed: %v", e.Processor, e.Err)
}

// Unwrap returns the underlying processor error.
func (e *PipelineError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Tokenizer returns the injected counter or the deterministic default.
func (c *PipelineContext) Tokenizer() TokenCounter {
	if c != nil && c.Input.Tokenizer != nil {
		return c.Input.Tokenizer
	}
	return DefaultTokenCounter{}
}

// SetMetadata stores a deterministic metadata value.
func (c *PipelineContext) SetMetadata(key string, value any) {
	if c.Metadata == nil {
		c.Metadata = make(map[string]any)
	}
	c.Metadata[key] = model.CloneAny(value)
}

// AbortPipeline stops the engine before subsequent processors run.
func (c *PipelineContext) AbortPipeline(reason string) {
	c.Abort = true
	c.AbortReason = reason
}

func (c *PipelineContext) beginStage(name string, tokens int) {
	c.stage = &StageTrace{Name: name, TokensBefore: tokens}
}

func (c *PipelineContext) finishStage(tokens int) {
	if c.stage == nil {
		return
	}
	c.stage.Processed = true
	c.stage.TokensAfter = tokens
	c.stage.Aborted = c.Abort
	c.stage.AbortReason = c.AbortReason
	c.Trace = append(c.Trace, *c.stage)
	c.stage = nil
}

func (c *PipelineContext) markInjected(count int) {
	if c.stage != nil && count > 0 {
		c.stage.Injected += count
	}
}

func (c *PipelineContext) markTrimmed(count int) {
	if c.stage != nil && count > 0 {
		c.stage.Trimmed += count
	}
}
