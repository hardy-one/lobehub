package core

import "strings"

// ReasoningEffortLevels mirrors REASONING_EFFORT_LEVELS in
// packages/model-bank/src/types/reasoningEffort.ts, in canonical low → high
// order.
var ReasoningEffortLevels = []string{
	"none",
	"no_think",
	"minimal",
	"low",
	"medium",
	"high",
	"xhigh",
	"max",
}

// legacyEffortLevelOrder preserves the declaration order of LEGACY_EFFORT_LEVELS
// in packages/model-bank/src/types/legacyReasoningEffort.ts.
var legacyEffortLevelOrder = []string{
	"codexMaxReasoningEffort",
	"deepseekV4GAReasoningEffort",
	"deepseekV4ReasoningEffort",
	"effort",
	"glm5_2ReasoningEffort",
	"glm5_3ReasoningEffort",
	"gpt5_1ReasoningEffort",
	"gpt5_2ProReasoningEffort",
	"gpt5_2ReasoningEffort",
	"gpt5_6ReasoningEffort",
	"gpt5ReasoningEffort",
	"gpt6ReasoningEffort",
	"grok4_3ReasoningEffort",
	"grok4_5ReasoningEffort",
	"grok4_6ReasoningEffort",
	"grok4_7ReasoningEffort",
	"grok4_20ReasoningEffort",
	"hy3ReasoningEffort",
	"kimiK3ReasoningEffort",
	"opus47Effort",
	"qwen38ReasoningEffort",
	"reasoningEffort",
	"ring2_6ReasoningEffort",
	"step3_5ReasoningEffort",
	"thinkingLevel",
	"thinkingLevel2",
	"thinkingLevel3",
	"thinkingLevel4",
	"thinkingLevel5",
}

// LegacyEffortLevels mirrors LEGACY_EFFORT_LEVELS: each legacy extend-param key
// mapped to the levels it offered.
var LegacyEffortLevels = map[string][]string{
	"codexMaxReasoningEffort":     {"low", "medium", "high", "xhigh"},
	"deepseekV4GAReasoningEffort": {"none", "low", "high", "max"},
	"deepseekV4ReasoningEffort":   {"none", "high", "max"},
	"effort":                      {"low", "medium", "high", "max"},
	"glm5_2ReasoningEffort":       {"high", "max"},
	"glm5_3ReasoningEffort":       {"low", "high", "max"},
	"gpt5_1ReasoningEffort":       {"none", "low", "medium", "high"},
	"gpt5_2ProReasoningEffort":    {"medium", "high", "xhigh"},
	"gpt5_2ReasoningEffort":       {"none", "low", "medium", "high", "xhigh"},
	"gpt5_6ReasoningEffort":       {"none", "low", "medium", "high", "xhigh", "max"},
	"gpt5ReasoningEffort":         {"minimal", "low", "medium", "high"},
	"gpt6ReasoningEffort":         {"low", "medium", "high", "xhigh", "max"},
	"grok4_3ReasoningEffort":      {"none", "low", "medium", "high"},
	"grok4_5ReasoningEffort":      {"low", "medium", "high"},
	"grok4_6ReasoningEffort":      {"low", "medium", "high", "xhigh"},
	"grok4_7ReasoningEffort":      {"low", "medium", "high", "xhigh"},
	"grok4_20ReasoningEffort":     {"low", "medium", "high", "xhigh"},
	"hy3ReasoningEffort":          {"no_think", "low", "high"},
	"kimiK3ReasoningEffort":       {"low", "high", "max"},
	"opus47Effort":                {"low", "medium", "high", "xhigh", "max"},
	"qwen38ReasoningEffort":       {"none", "low", "medium", "xhigh"},
	"reasoningEffort":             {"low", "medium", "high"},
	"ring2_6ReasoningEffort":      {"high", "xhigh"},
	"step3_5ReasoningEffort":      {"low", "high"},
	"thinkingLevel":               {"minimal", "low", "medium", "high"},
	"thinkingLevel2":              {"low", "high"},
	"thinkingLevel3":              {"low", "medium", "high"},
	"thinkingLevel4":              {"minimal", "high"},
	"thinkingLevel5":              {"low", "medium", "high", "xhigh"},
}

var legacyControlsThinking = map[string]struct{}{
	"deepseekV4GAReasoningEffort": {},
	"deepseekV4ReasoningEffort":   {},
	"glm5_3ReasoningEffort":       {},
	"qwen38ReasoningEffort":       {},
}

// LegacyReasoningEffortKeys mirrors LEGACY_REASONING_EFFORT_KEYS: every legacy
// key except the generic reasoningEffort itself.
var LegacyReasoningEffortKeys = func() []string {
	keys := make([]string, 0, len(legacyEffortLevelOrder)-1)
	for _, key := range legacyEffortLevelOrder {
		if key != "reasoningEffort" {
			keys = append(keys, key)
		}
	}
	return keys
}()

// SortReasoningEffortLevels mirrors sortReasoningEffortLevels: canonical order,
// duplicates dropped.
func SortReasoningEffortLevels(levels []string) []string {
	present := make(map[string]struct{}, len(levels))
	for _, level := range levels {
		present[level] = struct{}{}
	}
	out := make([]string, 0, len(present))
	for _, level := range ReasoningEffortLevels {
		if _, ok := present[level]; ok {
			out = append(out, level)
		}
	}
	return out
}

// CreateReasoningEffortSettings mirrors createReasoningEffortSettings.
func CreateReasoningEffortSettings(levels []string, controlsThinking bool) map[string]any {
	settings := map[string]any{"levels": SortReasoningEffortLevels(levels)}
	if controlsThinking {
		settings["controlsThinking"] = true
	}
	return settings
}

func isStringLevel(levels []string, value any) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	for _, level := range levels {
		if level == text {
			return true
		}
	}
	return false
}

func isOfferedLegacyValue(key string, value any) bool {
	levels, ok := LegacyEffortLevels[key]
	if !ok {
		return false
	}
	return isStringLevel(levels, value)
}

// ResolveLegacyEffortKey mirrors resolveLegacyEffortKey: the row's own
// extendParams win, then the pre-migration card key by provider/model, then by
// bare model id when unambiguous.
func ResolveLegacyEffortKey(extendParams any, model, provider string) string {
	var params []any
	switch typed := extendParams.(type) {
	case []any:
		params = typed
	case []string:
		for _, item := range typed {
			params = append(params, item)
		}
	}
	for _, param := range params {
		if key, ok := param.(string); ok {
			if _, exists := LegacyEffortLevels[key]; exists {
				return key
			}
		}
	}
	if model == "" {
		return ""
	}
	if provider != "" {
		if key, ok := LegacyCardEffortKeys[provider+"/"+model]; ok {
			return key
		}
	}
	bare := model
	if idx := strings.LastIndex(model, "/"); idx >= 0 {
		bare = model[idx+1:]
	}
	byID := make(map[string]string)
	ambiguous := make(map[string]struct{})
	for cardKey, effortKey := range LegacyCardEffortKeys {
		idx := strings.LastIndex(cardKey, "/")
		if idx < 0 {
			continue
		}
		id := cardKey[idx+1:]
		if existing, ok := byID[id]; ok && existing != effortKey {
			ambiguous[id] = struct{}{}
			continue
		}
		byID[id] = effortKey
	}
	if _, isAmbiguous := ambiguous[bare]; isAmbiguous {
		return ""
	}
	return byID[bare]
}

// StripLegacyEffortKeys mirrors stripLegacyEffortKeys: when a write sets
// reasoningEffort, the legacy effort keys are removed so the new pick is the
// only effort value left.
func StripLegacyEffortKeys(config map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	if _, ok := config["reasoningEffort"]; !ok {
		return config
	}
	next := make(map[string]any, len(config))
	for key, value := range config {
		next[key] = value
	}
	for _, key := range LegacyReasoningEffortKeys {
		delete(next, key)
	}
	return next
}

// MigrateReasoningConfig mirrors migrateReasoningConfig. It returns the
// rewritten config and whether conflicting legacy/generic values were left for
// manual review.
func MigrateReasoningConfig(config map[string]any, effortKey string) (map[string]any, bool) {
	if config == nil {
		return nil, false
	}
	present := make([]string, 0, 1)
	for _, key := range LegacyReasoningEffortKeys {
		if _, ok := config[key]; ok {
			present = append(present, key)
		}
	}
	if len(present) == 0 {
		return nil, false
	}

	next := make(map[string]any, len(config))
	for key, value := range config {
		next[key] = value
	}
	for _, key := range present {
		delete(next, key)
	}

	if _, known := LegacyEffortLevels[effortKey]; known {
		if value, ok := config[effortKey]; ok {
			if isOfferedLegacyValue(effortKey, value) {
				next["reasoningEffort"] = value
			} else if effortKey != "reasoningEffort" {
				delete(next, "reasoningEffort")
			}
			return next, false
		}
	}

	values := make(map[string]struct{}, len(present)+1)
	for _, key := range present {
		if value, ok := config[key]; ok && isOfferedLegacyValue(key, value) {
			values[value.(string)] = struct{}{}
		}
	}
	if value, ok := next["reasoningEffort"]; ok {
		if text, isString := value.(string); isString {
			values[text] = struct{}{}
		}
	}
	if len(values) > 1 {
		return nil, true
	}
	for value := range values {
		next["reasoningEffort"] = value
	}
	return next, false
}

// TranslateLegacyReasoningConfig mirrors translateLegacyReasoningConfig: a
// released client still sending legacy effort keys has the pick moved to
// reasoningEffort; disagreeing values that cannot be told apart are dropped.
func TranslateLegacyReasoningConfig(input map[string]any, model, provider string) map[string]any {
	if input == nil {
		return nil
	}
	present := make([]string, 0, 1)
	for _, key := range LegacyReasoningEffortKeys {
		if _, ok := input[key]; ok {
			present = append(present, key)
		}
	}
	if len(present) == 0 {
		return input
	}

	modelKey := ResolveLegacyEffortKey(nil, model, provider)
	effortKey := ""
	if modelKey != "" {
		if _, ok := input[modelKey]; ok {
			effortKey = modelKey
		}
	}
	if effortKey == "" && len(present) == 1 {
		effortKey = present[0]
	}

	if next, conflict := MigrateReasoningConfig(input, effortKey); !conflict {
		return next
	}
	next := make(map[string]any, len(input))
	for key, value := range input {
		next[key] = value
	}
	for _, key := range present {
		delete(next, key)
	}
	return next
}

// MigrateModelSettings mirrors migrateModelSettings: moves a model's legacy
// effort extend param into settings.reasoningEffort. It returns nil when there
// is nothing to change.
func MigrateModelSettings(settings map[string]any, cardDeclaresEffort bool) map[string]any {
	if settings == nil {
		return nil
	}
	rawParams, ok := settings["extendParams"]
	if !ok {
		return nil
	}
	var extendParams []any
	switch typed := rawParams.(type) {
	case []any:
		extendParams = typed
	case []string:
		for _, item := range typed {
			extendParams = append(extendParams, item)
		}
	default:
		return nil
	}

	legacy := make([]string, 0, 1)
	for _, param := range extendParams {
		if key, isString := param.(string); isString {
			if _, known := LegacyEffortLevels[key]; known {
				legacy = append(legacy, key)
			}
		}
	}
	if len(legacy) == 0 {
		return nil
	}

	next := make(map[string]any, len(settings))
	for key, value := range settings {
		next[key] = value
	}
	rest := make([]any, 0, len(extendParams))
	for _, param := range extendParams {
		key, isString := param.(string)
		if isString && containsString(legacy, key) {
			continue
		}
		rest = append(rest, param)
	}
	if len(rest) > 0 {
		next["extendParams"] = rest
	} else {
		delete(next, "extendParams")
	}

	if !cardDeclaresEffort {
		if _, exists := next["reasoningEffort"]; !exists {
			_, controlsThinking := legacyControlsThinking[legacy[0]]
			next["reasoningEffort"] = CreateReasoningEffortSettings(
				LegacyEffortLevels[legacy[0]], controlsThinking)
		}
	}
	return next
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
