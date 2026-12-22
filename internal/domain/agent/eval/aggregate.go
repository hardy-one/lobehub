package eval

import (
	"math"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// RunMetrics is the persisted run.metrics projection produced by finalize-run.
type RunMetrics struct {
	AverageScore    float64            `json:"averageScore"`
	CompletedCases  int                `json:"completedCases"`
	Cost            *float64           `json:"cost,omitempty"`
	ErrorCases      int                `json:"errorCases"`
	ExternalCases   int                `json:"externalCases,omitempty"`
	FailedCases     int                `json:"failedCases"`
	JudgeErrorCases int                `json:"judgeErrorCases,omitempty"`
	LLMCalls        *int               `json:"llmCalls,omitempty"`
	PassAllK        *float64           `json:"passAllK,omitempty"`
	PassAtK         *float64           `json:"passAtK,omitempty"`
	PassRate        float64            `json:"passRate"`
	PassedCases     int                `json:"passedCases"`
	PendingCases    int                `json:"pendingCases,omitempty"`
	PerCaseCost     *float64           `json:"perCaseCost,omitempty"`
	PerCaseTokens   *int64             `json:"perCaseTokens,omitempty"`
	RubricScores    map[string]float64 `json:"rubricScores,omitempty"`
	Steps           *int               `json:"steps,omitempty"`
	TimeoutCases    int                `json:"timeoutCases"`
	Tokens          *int64             `json:"tokens,omitempty"`
	ToolCalls       *int               `json:"toolCalls,omitempty"`
	TotalCases      int                `json:"totalCases"`
	TotalCost       *float64           `json:"totalCost,omitempty"`
	TotalDuration   int64              `json:"totalDuration,omitempty"`
	TotalTokens     *int64             `json:"totalTokens,omitempty"`
}

type attemptSummary struct {
	Status     string
	Passed     *bool
	Score      *float64
	Cost       float64
	Tokens     int64
	Steps      int
	ToolCalls  int
	LLMCalls   int
	DurationMs int64
	Rubrics    map[string]float64
}

func summarizeAttempt(record *store.AgentEvalRunTopicRecord) attemptSummary {
	summary := attemptSummary{
		Status:  "pending",
		Passed:  record.Passed,
		Score:   record.Score,
		Rubrics: map[string]float64{},
	}
	if record.Status != nil && strings.TrimSpace(*record.Status) != "" {
		summary.Status = strings.TrimSpace(*record.Status)
	}
	result := mapFromAny(record.EvalResult)
	if result == nil {
		return summary
	}
	summary.Cost = floatFromMap(result, "cost", floatFromMap(result, "totalCost", 0))
	summary.Tokens = int64FromMap(result, "tokens", int64FromMap(result, "totalTokens", 0))
	summary.Steps = intFromMap(result, "steps", 0)
	summary.ToolCalls = intFromMap(result, "toolCalls", 0)
	summary.LLMCalls = intFromMap(result, "llmCalls", 0)
	summary.DurationMs = int64FromMap(result, "duration", int64FromMap(result, "totalDuration", 0))
	if rubricList := toMapSlice(result["rubricScores"]); len(rubricList) > 0 {
		for _, item := range rubricList {
			rubricID := stringFromMap(item, "rubricId", "")
			if rubricID == "" {
				continue
			}
			summary.Rubrics[rubricID] = floatFromMap(item, "score", 0)
		}
	}
	return summary
}

// AggregateRunMetrics groups attempts per test case and computes the metrics
// reported by finalize-run. expectedTotalCases is the number of selected cases
// (the denominator for a partial run), while CompletedCases counts the cases
// that already have a run topic.
func AggregateRunMetrics(
	runTopics []*store.AgentEvalRunTopicRecord,
	k int,
	expectedTotalCases int,
) RunMetrics {
	if k <= 0 {
		k = 1
	}
	grouped := map[string][]attemptSummary{}
	order := make([]string, 0, len(runTopics))
	for _, record := range runTopics {
		if record == nil {
			continue
		}
		if _, seen := grouped[record.TestCaseID]; !seen {
			order = append(order, record.TestCaseID)
		}
		grouped[record.TestCaseID] = append(grouped[record.TestCaseID], summarizeAttempt(record))
	}
	metrics := RunMetrics{
		CompletedCases: len(grouped),
		RubricScores:   map[string]float64{},
	}
	if expectedTotalCases <= 0 {
		metrics.TotalCases = len(grouped)
	} else {
		metrics.TotalCases = expectedTotalCases
	}
	var scoreSum float64
	judgedCases := 0
	var costSum, tokenSum float64
	var stepsSum, toolCallsSum, llmCallsSum int
	var durationSum int64
	rubricSums := map[string]float64{}
	rubricCounts := map[string]int{}
	passAtKCount := 0
	passAllKCount := 0
	passAtKEligible := 0

	for _, testCaseID := range order {
		attempts := grouped[testCaseID]
		status := effectiveCaseStatus(attempts)
		switch status {
		case "passed":
			metrics.PassedCases++
		case "failed":
			metrics.FailedCases++
		case "error":
			metrics.ErrorCases++
		case "timeout":
			metrics.TimeoutCases++
		case "external":
			metrics.ExternalCases++
		case "judge_error":
			metrics.JudgeErrorCases++
		case "pending":
			metrics.PendingCases++
		}

		var caseScoreSum float64
		judgedAttempts := 0
		for _, attempt := range attempts {
			costSum += attempt.Cost
			tokenSum += float64(attempt.Tokens)
			stepsSum += attempt.Steps
			toolCallsSum += attempt.ToolCalls
			llmCallsSum += attempt.LLMCalls
			durationSum += attempt.DurationMs
			if attempt.Status == "passed" || attempt.Status == "failed" {
				if attempt.Score != nil {
					caseScoreSum += *attempt.Score
					judgedAttempts++
				}
				for rubricID, score := range attempt.Rubrics {
					rubricSums[rubricID] += score
					rubricCounts[rubricID]++
				}
			}
		}
		if (status == "passed" || status == "failed") && judgedAttempts > 0 {
			scoreSum += caseScoreSum / float64(judgedAttempts)
			judgedCases++
		}
		if k > 1 {
			allJudged := true
			anyPassed := false
			allPassed := true
			for _, attempt := range attempts {
				if attempt.Status != "passed" && attempt.Status != "failed" {
					allJudged = false
					break
				}
				if attempt.Status == "passed" {
					anyPassed = true
				} else {
					allPassed = false
				}
			}
			if allJudged {
				passAtKEligible++
				if anyPassed {
					passAtKCount++
				}
				if allPassed {
					passAllKCount++
				}
			}
		}
	}

	if judgedCases > 0 {
		metrics.AverageScore = round6(scoreSum / float64(judgedCases))
	}
	if metrics.TotalCases > 0 {
		metrics.PassRate = round6(float64(metrics.PassedCases) / float64(metrics.TotalCases))
	}
	if costSum > 0 {
		cost := round6(costSum)
		metrics.Cost = &cost
		metrics.TotalCost = &cost
		if metrics.TotalCases > 0 {
			perCase := round6(costSum / float64(metrics.TotalCases))
			metrics.PerCaseCost = &perCase
		}
	}
	if tokenSum > 0 {
		tokens := int64(tokenSum)
		metrics.Tokens = &tokens
		metrics.TotalTokens = &tokens
		if metrics.TotalCases > 0 {
			perCase := int64(tokenSum / float64(metrics.TotalCases))
			metrics.PerCaseTokens = &perCase
		}
	}
	if stepsSum > 0 {
		metrics.Steps = &stepsSum
	}
	if toolCallsSum > 0 {
		metrics.ToolCalls = &toolCallsSum
	}
	if llmCallsSum > 0 {
		metrics.LLMCalls = &llmCallsSum
	}
	metrics.TotalDuration = durationSum
	for rubricID, count := range rubricCounts {
		if count > 0 {
			metrics.RubricScores[rubricID] = round6(rubricSums[rubricID] / float64(count))
		}
	}
	if len(metrics.RubricScores) == 0 {
		metrics.RubricScores = nil
	}
	if k > 1 && metrics.TotalCases > 0 {
		passAtK := round6(float64(passAtKCount) / float64(metrics.TotalCases))
		passAllK := round6(float64(passAllKCount) / float64(metrics.TotalCases))
		metrics.PassAtK = &passAtK
		metrics.PassAllK = &passAllK
		_ = passAtKEligible
	}
	return metrics
}

func effectiveCaseStatus(attempts []attemptSummary) string {
	if len(attempts) == 0 {
		return "pending"
	}
	hasPassed := false
	hasFailed := false
	hasPending := false
	hasError := false
	hasTimeout := false
	hasJudgeError := false
	hasExternal := false
	for _, attempt := range attempts {
		switch attempt.Status {
		case "passed":
			hasPassed = true
		case "failed":
			hasFailed = true
		case "error":
			hasError = true
		case "timeout":
			hasTimeout = true
		case "judge_error":
			hasJudgeError = true
		case "external":
			hasExternal = true
		case "completed":
			if attempt.Passed != nil && *attempt.Passed {
				hasPassed = true
			} else {
				hasFailed = true
			}
		default:
			hasPending = true
		}
	}
	switch {
	case hasError:
		return "error"
	case hasTimeout:
		return "timeout"
	case hasJudgeError:
		return "judge_error"
	case hasExternal:
		return "external"
	case hasPending && !hasPassed && !hasFailed:
		return "pending"
	case hasPassed:
		return "passed"
	case hasFailed:
		return "failed"
	default:
		return "pending"
	}
}

// RunStatusFromMetrics resolves the terminal run status from aggregated
// metrics following the baseline finalizeRun semantics: pending attempts keep
// the run running, any external case marks the run external, all errored or
// timed-out cases fail the run, and everything else completes.
func RunStatusFromMetrics(metrics RunMetrics) string {
	if metrics.PendingCases > 0 {
		return ""
	}
	if metrics.ExternalCases > 0 {
		return "external"
	}
	if metrics.TotalCases == 0 {
		return "failed"
	}
	if metrics.ErrorCases+metrics.TimeoutCases >= metrics.TotalCases {
		return "failed"
	}
	return "completed"
}

func round6(value float64) float64 {
	return math.Round(value*1e6) / 1e6
}

func int64FromMap(values map[string]any, key string, fallback int64) int64 {
	switch raw := values[key].(type) {
	case int64:
		return raw
	case int:
		return int64(raw)
	case float64:
		return int64(raw)
	}
	return fallback
}
