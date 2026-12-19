package comfyui

const unknownWorkflowPrefix = "LobeChat/%year%-%month%-%day%/Unknown"

// WorkflowDefaultType mirrors WORKFLOW_DEFAULT_TYPE
// (utils/workflowUtils.ts:10-16).
var WorkflowDefaultType = map[string]string{
	"buildFluxDevWorkflow":     "DEV",
	"buildFluxSchnellWorkflow": "SCHNELL",
	"buildFluxKontextWorkflow": "KONTEXT",
	"buildSD35Workflow":        "SD35",
	"buildSimpleSDWorkflow":    "SD15",
}

// VariantTypeOverride mirrors VARIANT_TYPE_OVERRIDE
// (utils/workflowUtils.ts:21-37).
var VariantTypeOverride = map[string]string{
	"krea":          "KREA",
	"sd35":          "SD35",
	"sd35-inclclip": "SD35",
	"sdxl-t2i":      "SDXL",
	"sdxl-i2i":      "SDXL",
	"custom-sd":     "CUSTOM",
	"FLUX":          "DEV",
	"SD3":           "SD35",
	"SD1":           "SD15",
	"SDXL":          "SDXL",
}

// GetWorkflowFilenamePrefix mirrors getWorkflowFilenamePrefix
// (workflowUtils.ts:47-71).
func GetWorkflowFilenamePrefix(workflowName, variant string) string {
	filenameType := ""
	if override, ok := VariantTypeOverride[variant]; ok {
		filenameType = override
	} else {
		filenameType = WorkflowDefaultType[workflowName]
	}

	if filenameType == "" {
		return unknownWorkflowPrefix
	}

	if prefix, ok := FluxModelConfig.FilenamePrefixes[filenameType]; ok {
		return prefix
	}
	if prefix, ok := SDModelConfig.FilenamePrefixes[filenameType]; ok {
		return prefix
	}
	return unknownWorkflowPrefix
}
