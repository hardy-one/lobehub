package context

import (
	"math"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// CompressionTriggerProcessor decides whether history compression is required
// after the assembled context and projected tool manifests are counted.
type CompressionTriggerProcessor struct{}

// Name implements Processor.
func (CompressionTriggerProcessor) Name() string { return ProcessorCompressionTrigger }

// Process implements Processor.
func (CompressionTriggerProcessor) Process(ctx *PipelineContext) error {
	tokenizer := ctx.Tokenizer()
	existingSummary, hasSummary := findExistingSummary(ctx.Messages)
	budget := resolveCompressionBudget(ctx.Input.Compression, hasSummary)

	currentTokens := currentRequestTokens(ctx)
	adjusted := int(math.Ceil(float64(currentTokens) * budget.driftMultiplier))
	compressible := computeCompressibleTokens(tokenizer, ctx.Messages, budget.keepRecentTokens)
	adjustedCompressible := int(math.Ceil(float64(compressible) * budget.driftMultiplier))

	decision := CompressionDecision{
		Enabled:               budget.enabled,
		CurrentTokenCount:     currentTokens,
		AdjustedTokenCount:    adjusted,
		Threshold:             budget.threshold,
		MinCompressibleTokens: budget.minCompressibleTokens,
		KeepRecentTokens:      budget.keepRecentTokens,
		CompressibleTokens:    compressible,
		ExistingSummary:       existingSummary,
	}
	switch {
	case !budget.enabled:
		decision.TriggerReason = "disabled"
	case adjusted <= budget.threshold:
		decision.TriggerReason = "below_threshold"
	case adjustedCompressible < budget.minCompressibleTokens:
		decision.TriggerReason = "insufficient_compressible_history"
	default:
		decision.Required = true
		decision.TriggerReason = "threshold_exceeded"
	}

	ctx.Compression = decision
	return nil
}

func computeCompressibleTokens(
	tokenizer TokenCounter,
	messages []model.Message,
	keepRecentTokens int,
) int {
	systemCount := leadingSystemCount(messages)
	history := messages[systemCount:]
	if len(history) == 0 {
		return 0
	}

	counts := countMessageSlice(tokenizer, history)
	latestUser := latestUserIndex(history)
	compressedCount := 0
	singleCompressedIndex := -1
	for index, message := range history {
		if message.Role == model.RoleCompressedGroup {
			compressedCount++
			if compressedCount == 1 {
				singleCompressedIndex = index
			}
		}
	}

	rowIndexes := make([]int, 0, len(history))
	rows := make([]model.Message, 0, len(history))
	rowCounts := make([]int, 0, len(history))
	for index, message := range history {
		if message.Role == model.RoleCompressedGroup {
			continue
		}
		rowIndexes = append(rowIndexes, index)
		rows = append(rows, message)
		rowCounts = append(rowCounts, counts[index])
	}

	cut := findSafeCutIndex(rows, rowCounts, keepRecentTokens)
	keptTailTokens := 0
	for rowIndex := cut; rowIndex < len(rows); rowIndex++ {
		if rowIndexes[rowIndex] == latestUser {
			continue
		}
		keptTailTokens += rowCounts[rowIndex]
	}

	eligibleTokens := 0
	for index := 0; index < len(history); index++ {
		if index == latestUser {
			continue
		}
		if compressedCount == 1 && index == singleCompressedIndex {
			continue
		}
		eligibleTokens += counts[index]
	}

	compressible := eligibleTokens - keptTailTokens
	if compressible < 0 {
		return 0
	}
	return compressible
}
