package context

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// DefaultTokenCounter is the deterministic pure estimator used when no
// lobe-token adapter is injected. It approximates 4 Unicode code points per
// token and adds fixed per-message / per-tool overhead so relative budgets are
// stable across runs.
type DefaultTokenCounter struct{}

// CountText estimates the token count of text.
func (DefaultTokenCounter) CountText(text string) int {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	runes := utf8.RuneCountInString(text)
	tokens := (runes + 3) / 4
	if tokens < 1 {
		return 1
	}
	return tokens
}

// CountContentPart estimates the tokens of one multimodal content part.
func (c DefaultTokenCounter) CountContentPart(part model.ContentPart) int {
	tokens := 2
	tokens += c.CountText(part.Text)
	tokens += c.CountText(part.ResolvedURL)
	if part.Blob != nil {
		tokens += c.CountText(part.Blob.Name)
		tokens += c.CountText(part.Blob.MimeType)
	}
	return tokens
}

// CountMessage estimates the tokens of one chat message, including tool-call
// arguments and multimodal parts.
func (c DefaultTokenCounter) CountMessage(message model.Message) int {
	tokens := 4
	tokens += c.CountText(message.Content)
	tokens += c.CountText(message.ToolCallID)
	tokens += c.CountText(message.Name)
	for _, part := range message.ContentParts {
		tokens += c.CountContentPart(part)
	}
	for _, call := range message.ToolCalls {
		tokens += 4
		tokens += c.CountText(call.ID)
		tokens += c.CountText(call.Identifier)
		tokens += c.CountText(call.APIName)
		tokens += c.CountText(call.Arguments)
	}
	return tokens
}

// CountMessages sums CountMessage over messages.
func (c DefaultTokenCounter) CountMessages(messages []model.Message) int {
	total := 0
	for _, message := range messages {
		total += c.CountMessage(message)
	}
	return total
}

func countMessages(tokenizer TokenCounter, messages []model.Message) int {
	if tokenizer == nil {
		tokenizer = DefaultTokenCounter{}
	}
	return tokenizer.CountMessages(messages)
}

func countMessageSlice(tokenizer TokenCounter, messages []model.Message) []int {
	if tokenizer == nil {
		tokenizer = DefaultTokenCounter{}
	}
	counts := make([]int, len(messages))
	for index, message := range messages {
		counts[index] = tokenizer.CountMessage(message)
	}
	return counts
}

func sumCounts(counts []int, start, end int) int {
	if start < 0 {
		start = 0
	}
	if end > len(counts) {
		end = len(counts)
	}
	total := 0
	for index := start; index < end; index++ {
		total += counts[index]
	}
	return total
}

type compressionBudget struct {
	enabled               bool
	maxWindowTokens       int
	threshold             int
	thresholdRatio        float64
	driftMultiplier       float64
	minCompressibleTokens int
	keepRecentTokens      int
}

func resolveCompressionBudget(config CompressionConfig, existingSummary bool) compressionBudget {
	maxWindow := config.MaxWindowTokens
	if maxWindow <= 0 {
		maxWindow = DefaultMaxWindowTokens
	}

	initialRatio := config.ThresholdRatio
	if initialRatio <= 0 {
		initialRatio = DefaultThresholdRatio
	}
	ratio := initialRatio
	if existingSummary {
		if config.RecompressThresholdRatio > 0 {
			ratio = config.RecompressThresholdRatio
		} else if ratio < DefaultRecompressThreshold {
			ratio = DefaultRecompressThreshold
		}
	}

	threshold := int(math.Floor(float64(maxWindow) * ratio))
	if threshold < 1 && maxWindow > 0 {
		threshold = 1
	}

	minCompressible := 0
	if config.MinCompressibleTokens != nil {
		if *config.MinCompressibleTokens > 0 {
			minCompressible = *config.MinCompressibleTokens
		}
	} else {
		scaledFloor := int(math.Floor(float64(threshold) * DefaultMinCompressibleRatio))
		if scaledFloor < DefaultMinCompressibleTokens {
			scaledFloor = DefaultMinCompressibleTokens
		}
		halfThreshold := int(math.Floor(float64(threshold) * 0.5))
		minCompressible = scaledFloor
		if minCompressible > halfThreshold {
			minCompressible = halfThreshold
		}
		if minCompressible < 0 {
			minCompressible = 0
		}
	}

	requestedKeep := DefaultKeepRecentTokens
	if config.KeepRecentTokens != nil {
		requestedKeep = *config.KeepRecentTokens
	}
	if requestedKeep < 0 {
		requestedKeep = 0
	}
	keepCap := int(math.Floor(float64(threshold) * DefaultMaxKeepRecentRatio))
	if keepCap < 0 {
		keepCap = 0
	}
	keepRecent := requestedKeep
	if keepRecent > keepCap {
		keepRecent = keepCap
	}

	drift := config.DriftMultiplier
	if drift <= 0 {
		drift = DefaultDriftMultiplier
	}

	return compressionBudget{
		enabled:               config.IsEnabled(),
		maxWindowTokens:       maxWindow,
		threshold:             threshold,
		thresholdRatio:        ratio,
		driftMultiplier:       drift,
		minCompressibleTokens: minCompressible,
		keepRecentTokens:      keepRecent,
	}
}

type messageGroup struct {
	start int
	end   int
}

// groupMessages keeps an assistant tool-call message together with its
// contiguous tool results so history trimming never splits a call from its
// result.
func groupMessages(messages []model.Message) []messageGroup {
	groups := make([]messageGroup, 0, len(messages))
	for index := 0; index < len(messages); {
		start := index
		if messages[index].Role == model.RoleAssistant && len(messages[index].ToolCalls) > 0 {
			end := index + 1
			for end < len(messages) && messages[end].Role == model.RoleTool {
				end++
			}
			groups = append(groups, messageGroup{start: start, end: end})
			index = end
			continue
		}
		groups = append(groups, messageGroup{start: start, end: index + 1})
		index++
	}
	return groups
}

// findSafeCutIndex returns the earliest index of a contiguous suffix of whole
// groups whose token sum fits in keepTokens. It returns len(messages) when the
// newest group alone exceeds the budget.
func findSafeCutIndex(messages []model.Message, counts []int, keepTokens int) int {
	if keepTokens <= 0 || len(messages) == 0 {
		return len(messages)
	}
	groups := groupMessages(messages)
	used := 0
	cut := len(messages)
	for index := len(groups) - 1; index >= 0; index-- {
		group := groups[index]
		groupTokens := sumCounts(counts, group.start, group.end)
		if used+groupTokens > keepTokens {
			break
		}
		used += groupTokens
		cut = group.start
	}
	return cut
}

func leadingSystemCount(messages []model.Message) int {
	count := 0
	for count < len(messages) && messages[count].Role == model.RoleSystem {
		count++
	}
	return count
}

func latestUserIndex(messages []model.Message) int {
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role == model.RoleUser {
			return index
		}
	}
	return -1
}

func findExistingSummary(messages []model.Message) (string, bool) {
	summaries := make([]string, 0, 1)
	for _, message := range messages {
		if message.Role == model.RoleCompressedGroup && strings.TrimSpace(message.Content) != "" {
			summaries = append(summaries, message.Content)
		}
	}
	if len(summaries) > 0 {
		return strings.Join(summaries, "\n\n"), true
	}
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Role != model.RoleSystem {
			continue
		}
		if marker, ok := message.Metadata["compressionSummary"]; ok && truthy(marker) &&
			strings.TrimSpace(message.Content) != "" {
			return message.Content, true
		}
	}
	return "", false
}

func truthy(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.TrimSpace(typed) != "" && strings.TrimSpace(typed) != "false"
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	default:
		return value != nil
	}
}
