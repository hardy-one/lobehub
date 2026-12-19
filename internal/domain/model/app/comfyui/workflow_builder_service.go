package comfyui

import "fmt"

// WorkflowBuilderService mirrors WorkflowBuilderService
// (apps/server/src/services/comfyui/core/workflowBuilderService.ts:34-79).
// It only routes to a builder; graph construction lives in the workflows_*.go
// files.
type WorkflowBuilderService struct {
	context WorkflowContext
}

// NewWorkflowBuilderService creates a builder service with a shared context.
func NewWorkflowBuilderService(ctx WorkflowContext) *WorkflowBuilderService {
	return &WorkflowBuilderService{context: ctx}
}

// BuildWorkflow mirrors WorkflowBuilderService.buildWorkflow.
func (s *WorkflowBuilderService) BuildWorkflow(
	modelID string,
	detectionResult WorkflowDetectionResult,
	modelFileName string,
	params *WorkflowBuildParams,
) (*PromptBuilder, error) {
	if !detectionResult.IsSupported {
		return nil, NewWorkflowError(
			fmt.Sprintf("Unsupported model architecture: %s", detectionResult.Architecture),
			WorkflowReasonUnsupportedModel,
			map[string]any{
				"architecture": string(detectionResult.Architecture),
				"modelId":      modelID,
				"variant":      detectionResult.Variant,
			},
		)
	}

	builder := GetWorkflowBuilder(detectionResult.Architecture, detectionResult.Variant)
	if builder == nil {
		return nil, NewWorkflowError(
			fmt.Sprintf(
				"No workflow builder found for architecture: %s, variant: %s",
				detectionResult.Architecture,
				detectionResult.Variant,
			),
			WorkflowReasonUnsupportedModel,
			map[string]any{
				"architecture": string(detectionResult.Architecture),
				"modelId":      modelID,
				"variant":      detectionResult.Variant,
			},
		)
	}

	contextWithVariant := s.context
	contextWithVariant.Variant = detectionResult.Variant
	return builder(modelFileName, params, &contextWithVariant)
}
