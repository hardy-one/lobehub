package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// DefaultPassThreshold mirrors the baseline eval rubric default.
const DefaultPassThreshold = 0.6

// Rubric is one normalized evaluation rubric.
type Rubric struct {
	ID        string
	Name      string
	Type      string
	Weight    float64
	Threshold float64
	Config    map[string]any
	Extractor map[string]any
}

// ScoreInput carries everything needed to grade one attempt.
type ScoreInput struct {
	Input      string
	Expected   string
	Actual     string
	Rubrics    []Rubric
	EvalMode   string
	EvalConfig map[string]any
	JudgeModel string
	JudgeProv  string
}

// RubricScore is one rubric's verdict.
type RubricScore struct {
	RubricID   string        `json:"rubricId"`
	Passed     bool          `json:"passed"`
	Score      float64       `json:"score"`
	Reason     string        `json:"reason,omitempty"`
	JudgeError string        `json:"judgeError,omitempty"`
	Verdicts   []RuleVerdict `json:"verdicts,omitempty"`
}

// ScoreResult is the overall grading verdict for one attempt.
type ScoreResult struct {
	Passed       bool
	Score        float64
	Reason       string
	JudgeError   string
	RubricScores []RubricScore
}

// Scorer evaluates attempts deterministically and delegates model-backed
// rubrics to an injected JudgePort. It never performs network I/O itself.
type Scorer struct {
	Judge JudgePort
}

// NewScorer builds a scorer over an optional judge port.
func NewScorer(judge JudgePort) *Scorer {
	return &Scorer{Judge: judge}
}

// Evaluate resolves the effective rubric and grades actual against expected.
func (s *Scorer) Evaluate(ctx context.Context, input ScoreInput) (ScoreResult, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ScoreResult{}, err
		}
	}
	passThreshold := floatFromMap(input.EvalConfig, "passThreshold", DefaultPassThreshold)
	effective := resolveRubrics(input)
	if len(effective) == 0 {
		if input.Expected == "" {
			return ScoreResult{
				JudgeError: "No rubrics configured",
				Reason:     "No rubrics configured",
			}, nil
		}
		effective = []Rubric{{
			ID:     "default-contains",
			Name:   "Default Contains",
			Type:   "contains",
			Weight: 1,
		}}
	}

	result := ScoreResult{RubricScores: make([]RubricScore, 0, len(effective))}
	var totalWeight, weightedScore float64
	var judgeErrors []string
	gateFailed := false
	for _, rubric := range effective {
		score := s.gradeRubric(ctx, rubric, input)
		result.RubricScores = append(result.RubricScores, score)
		if score.JudgeError != "" {
			judgeErrors = append(judgeErrors, score.RubricID+": "+score.JudgeError)
		}
		if rubric.Type == "rule-checklist" && !score.Passed {
			gateFailed = true
		}
		weight := rubric.Weight
		if weight <= 0 {
			weight = 1
		}
		totalWeight += weight
		weightedScore += score.Score * weight
	}
	if totalWeight > 0 {
		result.Score = weightedScore / totalWeight
	}
	result.JudgeError = strings.Join(judgeErrors, "\n")
	result.Passed = result.JudgeError == "" && result.Score >= passThreshold && !gateFailed
	switch {
	case result.JudgeError != "":
		result.Reason = result.JudgeError
	case gateFailed:
		result.Reason = "a checklist rule was not satisfied"
	case !result.Passed:
		result.Reason = fmt.Sprintf("score %.3f is below pass threshold %.3f", result.Score, passThreshold)
	}
	return result, nil
}

func resolveRubrics(input ScoreInput) []Rubric {
	if strings.TrimSpace(input.EvalMode) != "" {
		config := cloneMap(input.EvalConfig)
		if _, exists := config["criteria"]; !exists {
			if prompt, ok := config["judgePrompt"].(string); ok && prompt != "" {
				config["criteria"] = prompt
			}
		}
		return []Rubric{{
			ID:     "eval-mode-" + input.EvalMode,
			Name:   input.EvalMode,
			Type:   input.EvalMode,
			Weight: 1,
			Config: config,
		}}
	}
	return input.Rubrics
}

func (s *Scorer) gradeRubric(ctx context.Context, rubric Rubric, input ScoreInput) RubricScore {
	actual := applyExtractor(input.Actual, rubric.Extractor)
	score := RubricScore{RubricID: rubric.ID}
	switch rubric.Type {
	case "equals":
		passed := normalizeText(actual, false) == normalizeText(input.Expected, false)
		score.Passed = passed
		score.Score = boolScore(passed)
	case "contains":
		passed := strings.Contains(normalizeText(actual, false), normalizeText(input.Expected, false))
		score.Passed = passed
		score.Score = boolScore(passed)
	case "starts-with":
		passed := strings.HasPrefix(normalizeText(actual, false), normalizeText(input.Expected, false))
		score.Passed = passed
		score.Score = boolScore(passed)
	case "ends-with":
		passed := strings.HasSuffix(normalizeText(actual, false), normalizeText(input.Expected, false))
		score.Passed = passed
		score.Score = boolScore(passed)
	case "regex":
		pattern := stringFromMap(rubric.Config, "pattern", input.Expected)
		expression, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			score.Reason = "invalid regex: " + err.Error()
			return score
		}
		score.Passed = expression.MatchString(actual)
		score.Score = boolScore(score.Passed)
	case "any-of":
		values := stringSliceFromMap(rubric.Config, "values")
		caseSensitive := boolFromMap(rubric.Config, "caseSensitive", false)
		normalizedActual := normalizeText(actual, caseSensitive)
		for _, candidate := range values {
			if normalizeText(candidate, caseSensitive) == normalizedActual {
				score.Passed = true
				break
			}
		}
		score.Score = boolScore(score.Passed)
	case "numeric":
		return gradeNumeric(rubric, input, actual)
	case "levenshtein", "similar":
		similarity := textSimilarity(normalizeText(actual, false), normalizeText(input.Expected, false))
		threshold := floatFromMap(rubric.Config, "threshold", rubric.Threshold)
		if threshold == 0 {
			threshold = 0.8
		}
		score.Score = similarity
		score.Passed = similarity >= threshold
		score.Reason = fmt.Sprintf("similarity=%.3f", similarity)
	case "json-schema":
		issue := validateJSONSchema(actual, mapFromAny(rubric.Config["schema"]))
		if issue != "" {
			score.Reason = issue
			return score
		}
		score.Passed = true
		score.Score = 1
	case "rule-checklist":
		return s.gradeChecklist(ctx, rubric, input, actual)
	case "llm-rubric", "answer-relevance":
		return s.gradeJudge(ctx, rubric, input, actual, rubric.Type)
	default:
		score.Reason = "Unsupported rubric type: " + rubric.Type
	}
	return score
}

func (s *Scorer) gradeJudge(
	ctx context.Context,
	rubric Rubric,
	input ScoreInput,
	actual, strategy string,
) RubricScore {
	score := RubricScore{RubricID: rubric.ID}
	if s == nil || s.Judge == nil {
		score.JudgeError = "LLM judge is not configured"
		return score
	}
	criteria := stringFromMap(rubric.Config, "criteria", "")
	if criteria == "" {
		criteria = stringFromMap(rubric.Config, "judgePrompt", "")
	}
	if criteria == "" {
		score.JudgeError = "judge criteria is empty"
		return score
	}
	result, err := s.Judge.Judge(ctx, JudgeRequest{
		RubricID: rubric.ID,
		Strategy: strategy,
		Criteria: criteria,
		System:   stringFromMap(rubric.Config, "systemRole", ""),
		Input:    input.Input,
		Expected: input.Expected,
		Actual:   actual,
		Provider: input.JudgeProv,
		Model:    input.JudgeModel,
	})
	if err != nil {
		score.JudgeError = err.Error()
		return score
	}
	score.Score = clamp01(result.Score)
	score.Passed = result.Passed
	score.Reason = result.Reason
	return score
}

func (s *Scorer) gradeChecklist(
	ctx context.Context,
	rubric Rubric,
	input ScoreInput,
	actual string,
) RubricScore {
	score := RubricScore{RubricID: rubric.ID}
	rules := checklistRules(stringFromMap(rubric.Config, "criteria", ""))
	if len(rules) == 0 {
		score.JudgeError = "rule checklist has no rules"
		return score
	}
	if s == nil || s.Judge == nil {
		score.JudgeError = "LLM judge is not configured"
		return score
	}
	result, err := s.Judge.Judge(ctx, JudgeRequest{
		RubricID: rubric.ID,
		Strategy: "rule-checklist",
		Criteria: strings.Join(rules, "\n"),
		System:   stringFromMap(rubric.Config, "systemRole", ""),
		Input:    input.Input,
		Expected: input.Expected,
		Actual:   actual,
		Provider: input.JudgeProv,
		Model:    input.JudgeModel,
	})
	if err != nil {
		score.JudgeError = err.Error()
		return score
	}
	if len(result.Verdicts) != len(rules) {
		score.JudgeError = fmt.Sprintf(
			"judge returned %d verdicts for %d rules", len(result.Verdicts), len(rules),
		)
		return score
	}
	satisfied := 0
	verdicts := make([]RuleVerdict, 0, len(rules))
	for index, rule := range rules {
		verdict := result.Verdicts[index]
		verdict.Index = index + 1
		verdict.Verdict = strings.ToLower(strings.TrimSpace(verdict.Verdict))
		verdicts = append(verdicts, verdict)
		if verdict.Verdict == "satisfied" {
			satisfied++
			continue
		}
		if verdict.Verdict != "violated" && verdict.Verdict != "unverifiable" {
			score.JudgeError = fmt.Sprintf("invalid verdict %q for rule %d", verdict.Verdict, index+1)
			score.Verdicts = verdicts
			return score
		}
		_ = rule
	}
	score.Verdicts = verdicts
	score.Score = float64(satisfied) / float64(len(rules))
	score.Passed = satisfied == len(rules)
	if !score.Passed {
		score.Reason = fmt.Sprintf("%d of %d rules satisfied", satisfied, len(rules))
	}
	return score
}

var checklistPrefix = regexp.MustCompile(`(?i)^\s*(?:[-*]\s*)?(must not|must|rule)\s*:\s*(.+)$`)

func checklistRules(criteria string) []string {
	lines := strings.Split(criteria, "\n")
	rules := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if match := checklistPrefix.FindStringSubmatch(trimmed); match != nil {
			rules = append(rules, strings.TrimSpace(match[1])+": "+strings.TrimSpace(match[2]))
			continue
		}
		rules = append(rules, trimmed)
	}
	return rules
}

func gradeNumeric(rubric Rubric, input ScoreInput, actual string) RubricScore {
	score := RubricScore{RubricID: rubric.ID}
	actualValue, ok := parseFirstNumber(actual)
	if !ok {
		score.Reason = fmt.Sprintf("could not parse number from %q", actual)
		return score
	}
	expectedValue := 0.0
	if input.Expected != "" {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(input.Expected), 64)
		if err != nil || math.IsNaN(parsed) {
			score.Reason = fmt.Sprintf("could not parse expected number %q", input.Expected)
			return score
		}
		expectedValue = parsed
	} else {
		expectedValue = floatFromMap(rubric.Config, "value", 0)
	}
	tolerance := floatFromMap(rubric.Config, "tolerance", 0.01)
	score.Passed = math.Abs(actualValue-expectedValue) <= tolerance
	score.Score = boolScore(score.Passed)
	if score.Passed {
		score.Score = 1
	}
	return score
}

var numberPattern = regexp.MustCompile(`-?\d+(?:\.\d+)?`)

func parseFirstNumber(value string) (float64, bool) {
	match := numberPattern.FindString(value)
	if match == "" {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(match, 64)
	return parsed, err == nil
}

func applyExtractor(actual string, extractor map[string]any) string {
	if len(extractor) == 0 {
		return actual
	}
	kind := stringFromMap(extractor, "type", "")
	switch kind {
	case "last-line":
		lines := strings.Split(strings.TrimSpace(actual), "\n")
		return strings.TrimSpace(lines[len(lines)-1])
	case "delimiter":
		delimiter := stringFromMap(extractor, "delimiter", "")
		if delimiter == "" {
			return actual
		}
		parts := strings.Split(actual, delimiter)
		position := stringFromMap(extractor, "position", "last")
		if position == "first" {
			return strings.TrimSpace(parts[0])
		}
		return strings.TrimSpace(parts[len(parts)-1])
	case "regex":
		pattern := stringFromMap(extractor, "pattern", "")
		if pattern == "" {
			return actual
		}
		expression, err := regexp.Compile(pattern)
		if err != nil {
			return actual
		}
		match := expression.FindStringSubmatch(actual)
		if len(match) == 0 {
			return actual
		}
		group := intFromMap(extractor, "group", 0)
		if group < 0 || group >= len(match) {
			return match[0]
		}
		return match[group]
	default:
		return actual
	}
}

func normalizeText(value string, caseSensitive bool) string {
	trimmed := strings.TrimSpace(value)
	if caseSensitive {
		return trimmed
	}
	return strings.ToLower(trimmed)
}

func textSimilarity(left, right string) float64 {
	leftRunes := []rune(left)
	rightRunes := []rune(right)
	maxLength := len(leftRunes)
	if len(rightRunes) > maxLength {
		maxLength = len(rightRunes)
	}
	if maxLength == 0 {
		return 1
	}
	return 1 - float64(levenshtein(leftRunes, rightRunes))/float64(maxLength)
}

func levenshtein(left, right []rune) int {
	previous := make([]int, len(right)+1)
	current := make([]int, len(right)+1)
	for index := range previous {
		previous[index] = index
	}
	for leftIndex, leftRune := range left {
		current[0] = leftIndex + 1
		for rightIndex, rightRune := range right {
			cost := 1
			if leftRune == rightRune {
				cost = 0
			}
			current[rightIndex+1] = minInt(
				current[rightIndex]+1,
				previous[rightIndex+1]+1,
				previous[rightIndex]+cost,
			)
		}
		previous, current = current, previous
	}
	return previous[len(right)]
}

func minInt(values ...int) int {
	result := values[0]
	for _, value := range values[1:] {
		if value < result {
			result = value
		}
	}
	return result
}

func validateJSONSchema(actual string, schema map[string]any) string {
	if len(schema) == 0 {
		return "schema is required"
	}
	trimmed := strings.TrimSpace(actual)
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	var value any
	if err := json.Unmarshal([]byte(strings.TrimSpace(trimmed)), &value); err != nil {
		return "actual output is not valid JSON"
	}
	return validateJSONSchemaValue(value, schema, "$")
}

func validateJSONSchemaValue(value any, schema map[string]any, path string) string {
	if expectedType := stringFromMap(schema, "type", ""); expectedType != "" {
		if !matchesJSONType(value, expectedType) {
			return fmt.Sprintf("%s: expected %s", path, expectedType)
		}
	}
	if enumValues, ok := schema["enum"].([]any); ok {
		found := false
		for _, candidate := range enumValues {
			if fmt.Sprint(candidate) == fmt.Sprint(value) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Sprintf("%s: value is not in enum", path)
		}
	}
	if constValue, exists := schema["const"]; exists && fmt.Sprint(constValue) != fmt.Sprint(value) {
		return fmt.Sprintf("%s: value does not match const", path)
	}
	switch typed := value.(type) {
	case map[string]any:
		if required, ok := schema["required"].([]any); ok {
			for _, item := range required {
				name, _ := item.(string)
				if _, present := typed[name]; !present {
					return fmt.Sprintf("%s.%s: is required", path, name)
				}
			}
		}
		properties := mapFromAny(schema["properties"])
		if additional, ok := schema["additionalProperties"].(bool); ok && !additional {
			for name := range typed {
				if _, declared := properties[name]; !declared {
					return fmt.Sprintf("%s.%s: additional property is not allowed", path, name)
				}
			}
		}
		for name, propertySchema := range properties {
			if child, present := typed[name]; present {
				if issue := validateJSONSchemaValue(child, mapFromAny(propertySchema), path+"."+name); issue != "" {
					return issue
				}
			}
		}
	case []any:
		if items := mapFromAny(schema["items"]); len(items) > 0 {
			for index, item := range typed {
				if issue := validateJSONSchemaValue(item, items, fmt.Sprintf("%s[%d]", path, index)); issue != "" {
					return issue
				}
			}
		}
	case float64:
		if minimum, ok := schema["minimum"].(float64); ok && typed < minimum {
			return fmt.Sprintf("%s: below minimum", path)
		}
		if maximum, ok := schema["maximum"].(float64); ok && typed > maximum {
			return fmt.Sprintf("%s: above maximum", path)
		}
	case string:
		if minLength, ok := schema["minLength"].(float64); ok && float64(len([]rune(typed))) < minLength {
			return fmt.Sprintf("%s: shorter than minLength", path)
		}
		if maxLength, ok := schema["maxLength"].(float64); ok && float64(len([]rune(typed))) > maxLength {
			return fmt.Sprintf("%s: longer than maxLength", path)
		}
	}
	return ""
}

func matchesJSONType(value any, expectedType string) bool {
	switch expectedType {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		_, ok := value.(float64)
		return ok
	case "integer":
		number, ok := value.(float64)
		return ok && math.Trunc(number) == number
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	default:
		return true
	}
}

func boolScore(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

func clamp01(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func stringFromMap(values map[string]any, key, fallback string) string {
	if raw, ok := values[key]; ok {
		if text, ok := raw.(string); ok {
			return strings.TrimSpace(text)
		}
	}
	return fallback
}

func floatFromMap(values map[string]any, key string, fallback float64) float64 {
	if values == nil {
		return fallback
	}
	switch raw := values[key].(type) {
	case float64:
		return raw
	case float32:
		return float64(raw)
	case int:
		return float64(raw)
	case int64:
		return float64(raw)
	case json.Number:
		if parsed, err := raw.Float64(); err == nil {
			return parsed
		}
	}
	return fallback
}

func boolFromMap(values map[string]any, key string, fallback bool) bool {
	if raw, ok := values[key].(bool); ok {
		return raw
	}
	return fallback
}

func intFromMap(values map[string]any, key string, fallback int) int {
	switch raw := values[key].(type) {
	case int:
		return raw
	case int64:
		return int(raw)
	case float64:
		return int(raw)
	case json.Number:
		if parsed, err := raw.Int64(); err == nil {
			return int(parsed)
		}
	}
	return fallback
}

func stringSliceFromMap(values map[string]any, key string) []string {
	raw, ok := values[key]
	if !ok {
		return nil
	}
	return cleanStringSlice(raw)
}

func cleanStringSlice(raw any) []string {
	items := make([]string, 0)
	switch typed := raw.(type) {
	case []string:
		for _, item := range typed {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				items = append(items, trimmed)
			}
		}
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(text); trimmed != "" {
					items = append(items, trimmed)
				}
			}
		}
	}
	return items
}

func mapFromAny(raw any) map[string]any {
	switch typed := raw.(type) {
	case map[string]any:
		return typed
	case nil:
		return nil
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		var decoded map[string]any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			return nil
		}
		return decoded
	}
}

func cloneMap(source map[string]any) map[string]any {
	if source == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

func mergeMaps(base, override map[string]any) map[string]any {
	out := cloneMap(base)
	for key, value := range override {
		out[key] = value
	}
	return out
}

// ErrJudgeUnavailable is returned by judge ports that are not configured.
var ErrJudgeUnavailable = errors.New("eval: judge is unavailable")
