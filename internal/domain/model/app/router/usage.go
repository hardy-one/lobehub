package router

import (
	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

// AddTokenUsage returns the per-field sum of two token usage values.
func AddTokenUsage(left, right model.TokenUsage) model.TokenUsage {
	return model.TokenUsage{
		PromptTokens:     left.PromptTokens + right.PromptTokens,
		CompletionTokens: left.CompletionTokens + right.CompletionTokens,
		TotalTokens:      left.TotalTokens + right.TotalTokens,
		CachedTokens:     left.CachedTokens + right.CachedTokens,
		CacheWriteTokens: left.CacheWriteTokens + right.CacheWriteTokens,
		ReasoningTokens:  left.ReasoningTokens + right.ReasoningTokens,
	}
}

// AggregateUsage sums usage across attempts, including failed and discarded
// attempts, so callers can attribute every billable provider call.
func AggregateUsage(attempts []AttemptRecord) model.TokenUsage {
	var total model.TokenUsage
	for _, attempt := range attempts {
		if attempt.Usage != nil {
			total = AddTokenUsage(total, *attempt.Usage)
		}
	}
	return total
}

func addTokenUsage(total *model.TokenUsage, usage *model.TokenUsage) {
	if total == nil || usage == nil {
		return
	}
	*total = AddTokenUsage(*total, *usage)
}

func tokenUsageFromProtocol(usage *protocol.Usage) *model.TokenUsage {
	if usage == nil {
		return nil
	}
	return &model.TokenUsage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
		CachedTokens:     usage.CachedTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		ReasoningTokens:  usage.ReasoningTokens,
	}
}

func cloneTokenUsage(usage *model.TokenUsage) *model.TokenUsage {
	if usage == nil {
		return nil
	}
	out := *usage
	return &out
}
