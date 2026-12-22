package context

import (
	"errors"
	"fmt"
	"math"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// Engine runs a fixed, ordered list of pure processors.
type Engine struct {
	processors []Processor
}

// NewEngine validates and composes processors.
func NewEngine(processors ...Processor) (*Engine, error) {
	if len(processors) == 0 {
		return nil, errors.New("context: pipeline must contain at least one processor")
	}
	seen := make(map[string]struct{}, len(processors))
	ordered := make([]Processor, 0, len(processors))
	for index, processor := range processors {
		if processor == nil {
			return nil, fmt.Errorf("context: processor at index %d is nil", index)
		}
		name := processor.Name()
		if name == "" {
			return nil, fmt.Errorf("context: processor at index %d has an empty name", index)
		}
		if _, duplicate := seen[name]; duplicate {
			return nil, fmt.Errorf("context: duplicate processor name %q", name)
		}
		seen[name] = struct{}{}
		ordered = append(ordered, processor)
	}
	return &Engine{processors: ordered}, nil
}

// DefaultProcessors returns the spec §6.3 pipeline order.
func DefaultProcessors() []Processor {
	return []Processor{
		SystemRoleProcessor{},
		AgentDocumentsProcessor{},
		MemoryRecallProcessor{},
		KnowledgeRAGProcessor{},
		HistoryWindowProcessor{},
		CompressionTriggerProcessor{},
		ToolManifestInjectProcessor{},
		MultimodalBlobResolveProcessor{},
	}
}

// NewDefaultEngine composes the eight pure spec §6.3 processors in order.
func NewDefaultEngine() *Engine {
	engine, err := NewEngine(DefaultProcessors()...)
	if err != nil {
		panic(err) // impossible for the static default pipeline
	}
	return engine
}

// Processors returns a copy of the configured processor list.
func (e *Engine) Processors() []Processor {
	if e == nil {
		return nil
	}
	result := make([]Processor, len(e.processors))
	copy(result, e.processors)
	return result
}

// ProcessorNames returns the ordered processor names.
func (e *Engine) ProcessorNames() []string {
	if e == nil {
		return nil
	}
	names := make([]string, len(e.processors))
	for index, processor := range e.processors {
		names[index] = processor.Name()
	}
	return names
}

// Process deterministically runs the pipeline. The input is never mutated.
func (e *Engine) Process(input Input) (Output, error) {
	if e == nil || len(e.processors) == 0 {
		return Output{}, errors.New("context: engine has no processors")
	}

	cloned := cloneInput(input)
	if cloned.Tokenizer == nil {
		cloned.Tokenizer = DefaultTokenCounter{}
	}

	ctx := &PipelineContext{
		Input:         cloned,
		Messages:      model.CloneMessages(cloned.Messages),
		ResolvedBlobs: cloneResolvedBlobs(cloned.ResolvedBlobs),
		Compression: CompressionDecision{
			Enabled: cloned.Compression.IsEnabled(),
		},
	}

	for _, processor := range e.processors {
		if ctx.Abort {
			break
		}
		before := currentRequestTokens(ctx)
		ctx.beginStage(processor.Name(), before)
		if err := processor.Process(ctx); err != nil {
			return Output{}, &PipelineError{Processor: processor.Name(), Err: err}
		}
		ctx.finishStage(currentRequestTokens(ctx))
	}

	currentTokens := currentRequestTokens(ctx)
	return Output{
		Messages:           model.CloneMessages(ctx.Messages),
		Tools:              model.CloneToolManifests(ctx.Tools),
		ResolvedBlobs:      cloneResolvedBlobs(ctx.ResolvedBlobs),
		CurrentTokenCount:  currentTokens,
		AdjustedTokenCount: adjustedTokenCount(ctx, currentTokens),
		Compression:        ctx.Compression,
		Trace:              append([]StageTrace(nil), ctx.Trace...),
		Aborted:            ctx.Abort,
		AbortReason:        ctx.AbortReason,
		Metadata:           model.CloneMetadata(ctx.Metadata),
	}, nil
}

func currentRequestTokens(ctx *PipelineContext) int {
	tokenizer := ctx.Tokenizer()
	total := countMessages(tokenizer, ctx.Messages)
	if !ctx.toolPromptInjected {
		total += projectedToolTokens(tokenizer, ctx.Input)
	}
	return total
}

func adjustedTokenCount(ctx *PipelineContext, currentTokens int) int {
	_, existingSummary := findExistingSummary(ctx.Messages)
	budget := resolveCompressionBudget(ctx.Input.Compression, existingSummary)
	return int(math.Ceil(float64(currentTokens) * budget.driftMultiplier))
}

func cloneResolvedBlobs(source map[string]model.ResolvedBlob) map[string]model.ResolvedBlob {
	if len(source) == 0 {
		return nil
	}
	cloned := make(map[string]model.ResolvedBlob, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneInput(input Input) Input {
	cloned := input
	if input.AgentDocuments != nil {
		cloned.AgentDocuments = make([]DocumentBlock, len(input.AgentDocuments))
		for index, document := range input.AgentDocuments {
			cloned.AgentDocuments[index] = document
			if document.Notes != nil {
				cloned.AgentDocuments[index].Notes = append([]string(nil), document.Notes...)
			}
		}
	}
	if input.Memories != nil {
		cloned.Memories = append([]MemoryBlock(nil), input.Memories...)
	}
	if input.Knowledge != nil {
		cloned.Knowledge = append([]KnowledgeChunk(nil), input.Knowledge...)
	}
	cloned.Messages = model.CloneMessages(input.Messages)
	cloned.ToolManifests = model.CloneToolManifests(input.ToolManifests)
	if input.AllowedToolNames != nil {
		cloned.AllowedToolNames = append([]string(nil), input.AllowedToolNames...)
	}
	if input.DisabledPluginIDs != nil {
		cloned.DisabledPluginIDs = append([]string(nil), input.DisabledPluginIDs...)
	}
	cloned.ResolvedBlobs = cloneResolvedBlobs(input.ResolvedBlobs)
	cloned.Compression = cloneCompressionConfig(input.Compression)
	return cloned
}

func cloneCompressionConfig(config CompressionConfig) CompressionConfig {
	cloned := config
	if config.Enabled != nil {
		value := *config.Enabled
		cloned.Enabled = &value
	}
	if config.MinCompressibleTokens != nil {
		value := *config.MinCompressibleTokens
		cloned.MinCompressibleTokens = &value
	}
	if config.KeepRecentTokens != nil {
		value := *config.KeepRecentTokens
		cloned.KeepRecentTokens = &value
	}
	return cloned
}
