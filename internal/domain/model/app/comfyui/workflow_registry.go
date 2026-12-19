package comfyui

// WorkflowBuilder is the signature of the five baseline workflow builders.
type WorkflowBuilder func(modelFileName string, params *WorkflowBuildParams, ctx *WorkflowContext) (*PromptBuilder, error)

// VariantWorkflowMap mirrors VARIANT_WORKFLOW_MAP
// (apps/server/src/services/comfyui/config/workflowRegistry.ts:22-37).
var VariantWorkflowMap = map[string]WorkflowBuilder{
	// FLUX variants
	"dev":     BuildFluxDevWorkflow,
	"schnell": BuildFluxSchnellWorkflow,
	"kontext": BuildFluxKontextWorkflow,
	"krea":    BuildFluxDevWorkflow,

	// SD3 variants
	"sd35":          BuildSD35Workflow,
	"sd35-inclclip": BuildSimpleSDWorkflow,

	// SD1/SDXL variants
	"sd15-t2i":  BuildSimpleSDWorkflow,
	"sdxl-t2i":  BuildSimpleSDWorkflow,
	"sdxl-i2i":  BuildSimpleSDWorkflow,
	"custom-sd": BuildSimpleSDWorkflow,
}

// ArchitectureDefaultMap mirrors ARCHITECTURE_DEFAULT_MAP
// (workflowRegistry.ts:42-47).
var ArchitectureDefaultMap = map[Architecture]WorkflowBuilder{
	ArchitectureFLUX: BuildFluxDevWorkflow,
	ArchitectureSD3:  BuildSD35Workflow,
	ArchitectureSD1:  BuildSimpleSDWorkflow,
	ArchitectureSDXL: BuildSimpleSDWorkflow,
}

// GetWorkflowBuilder mirrors getWorkflowBuilder (workflowRegistry.ts:57-68):
// variant mapping wins, then the architecture default.
func GetWorkflowBuilder(architecture Architecture, variant string) WorkflowBuilder {
	if variant != "" {
		if builder, ok := VariantWorkflowMap[variant]; ok {
			return builder
		}
	}
	return ArchitectureDefaultMap[architecture]
}
