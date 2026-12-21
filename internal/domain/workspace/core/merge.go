package core

import (
	"sort"
	"strings"
)

// DeepMergeJSON merges patch into base following the baseline task JSONB
// update semantics (packages/utils/src/merge.ts plus the config patch rules):
//   - nested objects merge recursively,
//   - arrays replace wholesale rather than merging by index,
//   - a null/undefined value deletes the key from the merged object.
//
// The function never mutates base or patch and always returns a fresh map.
func DeepMergeJSON(base, patch map[string]any) map[string]any {
	result := cloneJSONObject(base)
	if result == nil {
		result = map[string]any{}
	}
	for key, value := range patch {
		if value == nil {
			delete(result, key)
			continue
		}
		if patchObject, ok := value.(map[string]any); ok {
			existing, _ := result[key].(map[string]any)
			result[key] = DeepMergeJSON(existing, patchObject)
			continue
		}
		result[key] = cloneJSONValue(value)
	}
	return result
}

func cloneJSONObject(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = cloneJSONValue(value)
	}
	return out
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneJSONObject(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneJSONValue(item)
		}
		return out
	case []string:
		out := make([]string, len(typed))
		copy(out, typed)
		return out
	default:
		return value
	}
}

// GoalConfigRuntimeKeys are the coordinator/runtime-owned config namespaces a
// user edit must not overwrite or drop (baseline GoalModel.update). They are
// always carried over from the current row when present and non-null.
var GoalConfigRuntimeKeys = []string{
	"managerState",
	"planningCheckpoint",
	"planningProtocol",
	"quotaRetryWakeAt",
	"rolloutState",
	"supervisorState",
	"sweepBackoff",
	"understanding",
}

// MergeGoalConfig applies the baseline GoalModel.update config semantics: the
// client's top-level config patch wins, except coordinator/runtime-owned keys
// and the batch recipe `rollout.spec` which always come from the current row.
func MergeGoalConfig(current, patch map[string]any) map[string]any {
	if patch == nil {
		return nil
	}
	merged := cloneJSONObject(patch)
	for _, key := range GoalConfigRuntimeKeys {
		if value, ok := current[key]; ok && value != nil {
			merged[key] = cloneJSONValue(value)
		} else {
			delete(merged, key)
		}
	}
	if currentRolloutRaw, ok := current["rollout"]; ok {
		currentRollout, _ := currentRolloutRaw.(map[string]any)
		mergedRollout, _ := merged["rollout"].(map[string]any)
		if mergedRollout == nil {
			mergedRollout = cloneJSONObject(currentRollout)
			if mergedRollout == nil {
				mergedRollout = map[string]any{}
			}
		}
		if spec, ok := currentRollout["spec"]; ok && spec != nil {
			mergedRollout["spec"] = cloneJSONValue(spec)
		}
		merged["rollout"] = mergedRollout
	}
	return merged
}

// ClearTaskReposSelection mirrors withStaleReposCleared's config derivation in
// packages/database/src/models/task/utils.ts. A change of assignee agent drops
// the repo selection (repos and the repo's working directory) while keeping the
// device pin, unless the write explicitly states config.execution.
//
// It returns the patch-form execution map (nulls mean "inherit" under the deep
// merge) and true only when the current config carries a repo selection.
func ClearTaskReposSelection(currentConfig map[string]any) (map[string]any, bool) {
	execution, _ := currentConfig["execution"].(map[string]any)
	if execution == nil {
		return nil, false
	}
	repos := executionRepos(execution["repos"])
	if len(repos) == 0 {
		return nil, false
	}
	patch := map[string]any{
		"repos":                  nil,
		"workingDirectory":       nil,
		"workingDirectoryConfig": nil,
	}
	if bound, ok := execution["boundDeviceId"]; ok && bound != nil {
		patch["boundDeviceId"] = cloneJSONValue(bound)
	}
	return map[string]any{"execution": patch}, true
}

func executionRepos(raw any) []string {
	switch typed := raw.(type) {
	case []string:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if value, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(value); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
		return out
	default:
		return nil
	}
}

// WorkLegacyTypes are the Work types visible to clients that never opted into
// the newer types (baseline resolveAllowedWorkTypes without any opt-in).
var WorkLegacyTypes = []string{"document", "external", "task"}

// ResolveAllowedWorkTypes returns the Work types a read request may surface.
// `goal_report` is never listed (owner-only through the goal graph).
func ResolveAllowedWorkTypes(includeFile, includeArtboard, includeLiveReport bool) []string {
	allowed := append([]string(nil), WorkLegacyTypes...)
	if includeFile {
		allowed = append(allowed, "canvas", "file", "collection")
	}
	if includeArtboard {
		allowed = append(allowed, "artboard")
	}
	if includeLiveReport {
		allowed = append(allowed, "live_report")
	}
	sort.Strings(allowed)
	return allowed
}

// IsAllowedWorkType reports whether type may be listed for the given opt-ins.
func IsAllowedWorkType(workType string, includeFile, includeArtboard, includeLiveReport bool) bool {
	for _, allowed := range ResolveAllowedWorkTypes(includeFile, includeArtboard, includeLiveReport) {
		if allowed == workType {
			return true
		}
	}
	return false
}
