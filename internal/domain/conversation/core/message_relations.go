package core

import (
	"fmt"
	"math"
	"strings"
)

// OmitServerOwnedMessageMetadata mirrors omitServerOwnedMessageMetadata from
// packages/types/src/message/common/metadata.ts: client-supplied metadata
// never controls server-owned markers.
func OmitServerOwnedMessageMetadata(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}
	serverOwned := []string{
		"agentSender",
		"conversationMode",
		"contextReplay",
		"sentAt",
		"sourceDevice",
	}
	hasOwned := false
	for _, key := range serverOwned {
		if _, ok := metadata[key]; ok {
			hasOwned = true
			break
		}
	}
	if !hasOwned {
		return metadata
	}
	cleaned := make(map[string]any, len(metadata))
	for key, value := range metadata {
		switch key {
		case "agentSender", "conversationMode", "contextReplay", "sentAt", "sourceDevice":
			continue
		default:
			cleaned[key] = value
		}
	}
	return cleaned
}

// TopicMessageSearchSnippet mirrors MessageSearchSnippet returned by
// buildMessageSearchSnippet in packages/database/src/models/message/searchSnippet.ts.
type TopicMessageSearchSnippet struct {
	MatchCount int
	Snippet    string
}

// BuildTopicMessageSearchSnippet excerpts content around the first
// case-insensitive occurrence of keyword, collapsing whitespace to one line.
// radius defaults to 60 (the baseline value) when non-positive.
func BuildTopicMessageSearchSnippet(content, keyword string, radius int) TopicMessageSearchSnippet {
	if radius <= 0 {
		radius = 60
	}
	text := strings.Join(strings.Fields(content), " ")
	needle := strings.ToLower(strings.Join(strings.Fields(keyword), " "))
	haystack := strings.ToLower(text)

	matchCount := 0
	firstMatch := -1
	if needle != "" {
		for index := strings.Index(haystack, needle); index != -1; {
			if firstMatch == -1 {
				firstMatch = index
			}
			matchCount++
			next := index + len(needle)
			if next <= index {
				break
			}
			index = strings.Index(haystack[next:], needle)
			if index != -1 {
				index += next
			}
		}
	}
	start := 0
	if firstMatch != -1 {
		start = firstMatch - radius
		if start < 0 {
			start = 0
		}
	}
	end := radius * 2
	if firstMatch != -1 {
		end = firstMatch + len(needle) + radius
	}
	if end > len(text) {
		end = len(text)
	}
	if start > end {
		start = end
	}
	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	suffix := ""
	if end < len(text) {
		suffix = "…"
	}
	return TopicMessageSearchSnippet{
		MatchCount: matchCount,
		Snippet:    prefix + text[start:end] + suffix,
	}
}

// BuildMessageKeywordSnippet mirrors buildMessageSnippet in
// packages/database/src/models/message/search.ts (24 chars lead-in, 200 after).
func BuildMessageKeywordSnippet(content, keyword string, exact bool) string {
	const (
		snippetBefore = 24
		snippetAfter  = 200
	)
	haystack := content
	if !exact {
		haystack = strings.ToLower(content)
	}
	trimmed := strings.TrimSpace(keyword)
	needles := []string{trimmed}
	needles = append(needles, strings.Fields(trimmed)...)
	index := -1
	length := 0
	for _, needle := range needles {
		if needle == "" {
			continue
		}
		candidate := needle
		if !exact {
			candidate = strings.ToLower(needle)
		}
		if found := strings.Index(haystack, candidate); found != -1 {
			index = found
			length = len(needle)
			break
		}
	}
	start := 0
	if index != -1 {
		start = index - snippetBefore
		if start < 0 {
			start = 0
		}
	}
	end := snippetBefore + snippetAfter
	if index != -1 {
		end = index + length + snippetAfter
	}
	if end > len(content) {
		end = len(content)
	}
	if start > end {
		start = end
	}
	body := strings.Join(strings.Fields(content[start:end]), " ")
	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	suffix := ""
	if end < len(content) {
		suffix = "…"
	}
	return prefix + body + suffix
}

// TopicStatsHistogramBucket mirrors the histogram entries of
// TopicMessageStats (packages/database/src/models/message/analytics.ts).
type TopicStatsHistogramBucket struct {
	UserCount  int64
	TopicCount int64
}

// TopicMessageStats mirrors TopicMessageStats returned by topicMessageStats.
type TopicMessageStats struct {
	Topics        int64
	TotalMessages int64
	Mean          float64
	Median        float64
	P90           float64
	P99           float64
	Min           int64
	Max           int64
	Oneshot       int64
	OneshotRatio  float64
	Histogram     []TopicStatsHistogramBucket
}

func percentileCont(sorted []int64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return float64(sorted[0])
	}
	rank := q * float64(n-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return float64(sorted[lo])
	}
	return float64(sorted[lo]) + (float64(sorted[hi])-float64(sorted[lo]))*(rank-float64(lo))
}

// ComputeTopicMessageStats mirrors computeTopicMessageStats in
// packages/database/src/models/message/analytics.ts.
func ComputeTopicMessageStats(counts []int64) TopicMessageStats {
	if len(counts) == 0 {
		return TopicMessageStats{Histogram: []TopicStatsHistogramBucket{}}
	}
	sorted := append([]int64(nil), counts...)
	// Insertion-independent ascending sort.
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j-1] > sorted[j]; j-- {
			sorted[j-1], sorted[j] = sorted[j], sorted[j-1]
		}
	}
	var total int64
	var oneshot int64
	bucket := make(map[int64]int64)
	for _, value := range sorted {
		total += value
		if value == 1 {
			oneshot++
		}
		bucket[value]++
	}
	keys := make([]int64, 0, len(bucket))
	for key := range bucket {
		keys = append(keys, key)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j-1] > keys[j]; j-- {
			keys[j-1], keys[j] = keys[j], keys[j-1]
		}
	}
	histogram := make([]TopicStatsHistogramBucket, 0, len(keys))
	for _, key := range keys {
		histogram = append(histogram, TopicStatsHistogramBucket{
			UserCount:  key,
			TopicCount: bucket[key],
		})
	}
	topics := float64(len(sorted))
	return TopicMessageStats{
		Topics:        int64(len(sorted)),
		TotalMessages: total,
		Mean:          float64(total) / topics,
		Median:        percentileCont(sorted, 0.5),
		P90:           percentileCont(sorted, 0.9),
		P99:           percentileCont(sorted, 0.99),
		Min:           sorted[0],
		Max:           sorted[len(sorted)-1],
		Oneshot:       oneshot,
		OneshotRatio:  float64(oneshot) / topics,
		Histogram:     histogram,
	}
}

// HeatmapPointsForYearLevels returns the count-based heatmap level used by
// MessageModel.getHeatmaps: level = min(4, ceil(count / 5)), 0 for count 0.
func HeatmapLevel(count int64) int32 {
	if count <= 0 {
		return 0
	}
	level := (count + 4) / 5
	if level > 4 {
		level = 4
	}
	return int32(level)
}

// TokenHeatmapLevel scales a daily token count relative to the busiest day:
// 0 tokens -> 0, otherwise 1..4 (baseline getTokenHeatmaps).
func TokenHeatmapLevel(tokens, maxTokens int64) int32 {
	if tokens <= 0 || maxTokens <= 0 {
		return 0
	}
	level := int32(math.Ceil(float64(tokens) / float64(maxTokens) * 4))
	if level < 1 {
		level = 1
	}
	if level > 4 {
		level = 4
	}
	return level
}

// ExactTermPattern mirrors exactTermPattern in
// packages/database/src/models/message/search.ts for PostgreSQL `~`.
func ExactTermPattern(term string) string {
	var escaped strings.Builder
	for _, ch := range term {
		switch ch {
		case '$', '(', ')', '*', '+', '.', '?', '[', '\\', ']', '^', '{', '|', '}':
			escaped.WriteRune('\\')
		}
		escaped.WriteRune(ch)
	}
	left := ""
	if len(term) > 0 && isASCIIWord(term[0]) {
		left = "(^|[^A-Za-z0-9_])"
	}
	right := ""
	if len(term) > 0 && isASCIIWord(term[len(term)-1]) {
		right = "([^A-Za-z0-9_]|$)"
	}
	return fmt.Sprintf("%s%s%s", left, escaped.String(), right)
}

func isASCIIWord(value byte) bool {
	return (value >= '0' && value <= '9') ||
		(value >= 'a' && value <= 'z') ||
		(value >= 'A' && value <= 'Z') ||
		value == '_'
}

// SanitizeJSONNullBytes recursively removes NUL bytes from string values inside
// a decoded JSON payload. PostgreSQL jsonb rejects U+0000, so plugin state and
// metadata written through tool-message paths must be cleaned first.
func SanitizeJSONNullBytes(value any) any {
	switch typed := value.(type) {
	case nil:
		return nil
	case string:
		return SanitizeNullBytes(typed)
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[SanitizeNullBytes(key)] = SanitizeJSONNullBytes(item)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			copied[index] = SanitizeJSONNullBytes(item)
		}
		return copied
	default:
		return value
	}
}
