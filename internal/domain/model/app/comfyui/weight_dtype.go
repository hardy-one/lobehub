package comfyui

// SelectOptimalWeightDtype mirrors selectOptimalWeightDtype
// (apps/server/src/services/comfyui/utils/weightDType.ts:10-16): it returns
// the resolved model's recommendedDtype or "default".
func SelectOptimalWeightDtype(modelName string) string {
	config := ResolveModel(modelName)
	if config == nil {
		return string(DtypeDefault)
	}
	return string(config.EffectiveDtype())
}
