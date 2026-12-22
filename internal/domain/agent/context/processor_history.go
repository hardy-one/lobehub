package context

import "github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"

// HistoryWindowProcessor trims the oldest conversation history so the system
// prompt, retained history, and projected tool manifests fit the model window.
type HistoryWindowProcessor struct{}

// Name implements Processor.
func (HistoryWindowProcessor) Name() string { return ProcessorHistoryWindow }

// Process implements Processor.
func (HistoryWindowProcessor) Process(ctx *PipelineContext) error {
	tokenizer := ctx.Tokenizer()
	maxWindow := ctx.Input.Compression.MaxWindowTokens
	if maxWindow <= 0 {
		maxWindow = DefaultMaxWindowTokens
	}

	systemCount := leadingSystemCount(ctx.Messages)
	systemTokens := countMessages(tokenizer, ctx.Messages[:systemCount])
	toolTokens := projectedToolTokens(tokenizer, ctx.Input)
	available := maxWindow - systemTokens - toolTokens
	if available < 0 {
		available = 0
	}

	history := ctx.Messages[systemCount:]
	if len(history) == 0 {
		return nil
	}
	counts := countMessageSlice(tokenizer, history)
	total := sumCounts(counts, 0, len(history))
	if total <= available {
		return nil
	}

	cut := findSafeCutIndex(history, counts, available)
	// Never drop the latest user message: retaining the active turn is more
	// valuable than fitting the window. CompressionTrigger will see the
	// remaining over-budget request and schedule compression.
	latestUser := latestUserIndex(history)
	if latestUser >= 0 && cut > latestUser {
		cut = latestUser
	}
	if cut >= len(history) {
		groups := groupMessages(history)
		if len(groups) > 0 {
			cut = groups[len(groups)-1].start
		}
	}

	kept := history[cut:]
	trimmed := len(history) - len(kept)
	ctx.Messages = rebuildMessages(ctx.Messages[:systemCount], kept)
	ctx.markTrimmed(trimmed)
	if countMessages(tokenizer, ctx.Messages) > maxWindow {
		ctx.SetMetadata("historyWindowOverBudget", true)
	}
	return nil
}

func rebuildMessages(system, history []model.Message) []model.Message {
	rebuilt := make([]model.Message, 0, len(system)+len(history))
	rebuilt = append(rebuilt, system...)
	rebuilt = append(rebuilt, history...)
	return rebuilt
}
