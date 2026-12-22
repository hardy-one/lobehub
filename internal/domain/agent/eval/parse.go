package eval

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// CaseSelection mirrors the baseline run case selection contract.
type CaseSelection struct {
	Mode    string   `json:"mode"`
	CaseIDs []string `json:"caseIds,omitempty"`
}

type runConfig struct {
	K              int
	MaxSteps       int
	Timeout        time.Duration
	MaxConcurrency int
	ExecutionMode  string
	PassThreshold  float64
	JudgeModel     string
	JudgeProvider  string
	Model          string
	Provider       string
	CaseSelection  *CaseSelection
}

func parseRunConfig(raw any) runConfig {
	values := mapFromAny(raw)
	config := runConfig{
		K:              intFromMap(values, "k", 1),
		MaxSteps:       intFromMap(values, "maxSteps", 0),
		Timeout:        time.Duration(intFromMap(values, "timeout", 0)) * time.Millisecond,
		MaxConcurrency: intFromMap(values, "maxConcurrency", 0),
		ExecutionMode:  stringFromMap(values, "executionMode", ""),
		PassThreshold:  floatFromMap(values, "passThreshold", DefaultPassThreshold),
		JudgeModel:     stringFromMap(values, "judgeModel", ""),
		JudgeProvider:  stringFromMap(values, "judgeProvider", ""),
		Model:          stringFromMap(values, "model", ""),
		Provider:       stringFromMap(values, "provider", ""),
	}
	if config.K <= 0 {
		config.K = 1
	}
	if config.ExecutionMode == "" {
		config.ExecutionMode = "internal"
	}
	if rawSelection := mapFromAny(values["caseSelection"]); rawSelection != nil {
		selection := &CaseSelection{
			Mode:    strings.TrimSpace(stringFromMap(rawSelection, "mode", "all")),
			CaseIDs: stringSliceFromMap(rawSelection, "caseIds"),
		}
		if selection.Mode != "all" && selection.Mode != "include" && selection.Mode != "exclude" {
			selection.Mode = "all"
		}
		if selection.Mode == "all" {
			selection.CaseIDs = nil
		}
		config.CaseSelection = selection
	}
	return config
}

type resolvedCase struct {
	TestCase    *store.AgentEvalTestCaseRecord
	Content     map[string]any
	Metadata    map[string]any
	EvalMode    string
	EvalConfig  map[string]any
	Environment map[string]any
	Input       string
	Expected    string
	CaseKey     string
	CaseID      string
	Rubrics     []Rubric
}

func resolveCase(
	testCase *store.AgentEvalTestCaseRecord,
	dataset *store.AgentEvalDatasetRecord,
	environment *store.AgentEvalEnvironmentRecord,
	benchmark *store.AgentEvalBenchmarkRecord,
) resolvedCase {
	content := mapFromAny(testCase.Content)
	metadata := cloneMap(testCase.Metadata)
	resolved := resolvedCase{
		TestCase:    testCase,
		Content:     content,
		Metadata:    metadata,
		EvalMode:    "",
		EvalConfig:  map[string]any{},
		Environment: map[string]any{},
		Input:       stringFromMap(content, "input", ""),
		Expected:    stringFromMap(content, "expected", ""),
		CaseKey:     strings.TrimSpace(stringFromMap(metadata, "caseId", "")),
		CaseID:      testCase.ID,
	}
	if resolved.CaseKey == "" {
		resolved.CaseKey = testCase.ID
	}
	if rawEnv := mapFromAny(content["environment"]); rawEnv != nil {
		resolved.Environment = mergeMaps(resolved.Environment, rawEnv)
	}
	if environment != nil {
		resolved.Environment = mergeMaps(resolved.Environment, mapFromAny(environment.Config))
	}
	if dataset != nil {
		resolved.EvalMode = strings.TrimSpace(pointerValue(dataset.EvalMode))
		if dataset.EvalConfig != nil {
			resolved.EvalConfig = cloneMap(dataset.EvalConfig)
		}
	}
	if testCase.EvalMode != nil && strings.TrimSpace(*testCase.EvalMode) != "" {
		resolved.EvalMode = strings.TrimSpace(*testCase.EvalMode)
	}
	if testCase.EvalConfig != nil {
		resolved.EvalConfig = mergeMaps(resolved.EvalConfig, testCase.EvalConfig)
	}
	if benchmark != nil {
		resolved.Rubrics = parseRubrics(benchmark.Rubrics)
	}
	return resolved
}

func parseRubrics(raw any) []Rubric {
	items := toMapSlice(raw)
	rubrics := make([]Rubric, 0, len(items))
	for index, item := range items {
		rubric := Rubric{
			ID:        stringFromMap(item, "id", fmt.Sprintf("rubric-%d", index+1)),
			Name:      stringFromMap(item, "name", stringFromMap(item, "type", "")),
			Type:      stringFromMap(item, "type", ""),
			Weight:    floatFromMap(item, "weight", 1),
			Threshold: floatFromMap(item, "threshold", 0),
			Config:    mapFromAny(item["config"]),
			Extractor: mapFromAny(item["extractor"]),
		}
		if rubric.Type == "" {
			continue
		}
		if rubric.Weight <= 0 {
			rubric.Weight = 1
		}
		rubrics = append(rubrics, rubric)
	}
	return rubrics
}

func selectionIncludes(selection *CaseSelection, testCaseID, caseKey string) bool {
	if selection == nil || selection.Mode == "" || selection.Mode == "all" {
		return true
	}
	found := false
	for _, id := range selection.CaseIDs {
		if id == testCaseID || (caseKey != "" && id == caseKey) {
			found = true
			break
		}
	}
	if selection.Mode == "include" {
		return found
	}
	if selection.Mode == "exclude" {
		return !found
	}
	return true
}

func pointerValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func toMapSlice(raw any) []map[string]any {
	switch typed := raw.(type) {
	case []map[string]any:
		return typed
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if mapped := mapFromAny(item); mapped != nil {
				out = append(out, mapped)
			}
		}
		return out
	default:
		if raw == nil {
			return nil
		}
		encoded, err := json.Marshal(raw)
		if err != nil {
			return nil
		}
		var decoded []map[string]any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			return nil
		}
		return decoded
	}
}

func rawJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}
