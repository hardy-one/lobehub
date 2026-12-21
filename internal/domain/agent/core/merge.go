package core

// DeepMergeJSON mirrors the baseline `merge` helper used by
// AgentModel.updateConfig: plain objects merge recursively, arrays and
// non-object values replace the existing value wholesale, and an explicit null
// overrides the stored value. Undefined values cannot exist in JSON; protobuf
// callers express params deletions through an explicit key list.
func DeepMergeJSON(target, patch any) any {
	patchMap, patchIsMap := patch.(map[string]any)
	if !patchIsMap {
		return cloneJSONValue(patch)
	}
	result := map[string]any{}
	if targetMap, ok := target.(map[string]any); ok {
		for key, value := range targetMap {
			result[key] = cloneJSONValue(value)
		}
	}
	for key, patchValue := range patchMap {
		if patchValue == nil {
			result[key] = nil
			continue
		}
		existing, exists := result[key]
		if !exists {
			result[key] = cloneJSONValue(patchValue)
			continue
		}
		switch existing.(type) {
		case []any, []string:
			result[key] = cloneJSONValue(patchValue)
			continue
		}
		if existingMap, ok := existing.(map[string]any); ok {
			if _, patchIsObject := patchValue.(map[string]any); patchIsObject {
				result[key] = DeepMergeJSON(existingMap, patchValue)
				continue
			}
		}
		result[key] = cloneJSONValue(patchValue)
	}
	return result
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		cloned := make(map[string]any, len(typed))
		for key, item := range typed {
			cloned[key] = cloneJSONValue(item)
		}
		return cloned
	case []any:
		cloned := make([]any, len(typed))
		for index, item := range typed {
			cloned[index] = cloneJSONValue(item)
		}
		return cloned
	case []string:
		cloned := make([]string, len(typed))
		copy(cloned, typed)
		return cloned
	default:
		return value
	}
}

// SanitizeAgentAPIConfig mirrors packages/database/src/utils/sanitizeAgentApiConfig.ts:
// keep only the non-secret reference fields of a heterogeneous provider's
// apiConfig and drop every other client-supplied key. A malformed apiConfig is
// removed entirely, matching the baseline `undefined` (omitted) JSON value.
func SanitizeAgentAPIConfig(agencyConfig map[string]any) map[string]any {
	if agencyConfig == nil {
		return nil
	}
	providerRaw, hasProvider := agencyConfig["heterogeneousProvider"]
	if !hasProvider {
		return agencyConfig
	}
	provider, ok := providerRaw.(map[string]any)
	if !ok {
		return agencyConfig
	}
	if _, hasAPIConfig := provider["apiConfig"]; !hasAPIConfig {
		return agencyConfig
	}

	cleanedProvider := cloneJSONValue(provider).(map[string]any)
	raw, ok := provider["apiConfig"].(map[string]any)
	if !ok {
		delete(cleanedProvider, "apiConfig")
	} else {
		model, modelOK := raw["model"].(string)
		switch {
		case !modelOK:
			delete(cleanedProvider, "apiConfig")
		case raw["source"] == "server-default":
			cleanedProvider["apiConfig"] = map[string]any{
				"model":  model,
				"source": "server-default",
			}
		default:
			providerID, providerOK := raw["providerId"].(string)
			if !providerOK {
				delete(cleanedProvider, "apiConfig")
				break
			}
			apiConfig := map[string]any{
				"model":      model,
				"providerId": providerID,
			}
			if smallFastModel, exists := raw["smallFastModel"]; exists {
				if smallFastModel == nil {
					apiConfig["smallFastModel"] = nil
				} else if value, isString := smallFastModel.(string); isString {
					apiConfig["smallFastModel"] = value
				}
			}
			cleanedProvider["apiConfig"] = apiConfig
		}
	}

	cloned := cloneJSONValue(agencyConfig).(map[string]any)
	cloned["heterogeneousProvider"] = cleanedProvider
	return cloned
}

var heterogeneousAgentModelIDs = map[string]struct{}{
	"amp":         {},
	"claude-code": {},
	"codebuddy":   {},
	"codex":       {},
	"cursor":      {},
	"kimi-code":   {},
	"opencode":    {},
	"pi":          {},
	"qoder":       {},
}

// IsHeterogeneousAgentModelID mirrors isHeterogeneousAgentModelId: a bare
// legacy model value that routes an agent through the external-CLI path.
func IsHeterogeneousAgentModelID(model string) bool {
	_, ok := heterogeneousAgentModelIDs[model]
	return ok
}
