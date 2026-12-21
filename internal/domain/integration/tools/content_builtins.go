package tools

import "fmt"

// NewContentInteractionTools builds the nine content/interaction/verification
// Tier 1 tools. It fails loudly when a required port is missing instead of
// registering an unusable shell.
func NewContentInteractionTools(deps ContentInteractionDependencies) ([]Tool, error) {
	if deps.Notebook == nil {
		return nil, fmt.Errorf("content/interaction tools: NotebookPort is required")
	}
	if deps.PageAgent == nil {
		return nil, fmt.Errorf("content/interaction tools: PageAgentPort is required")
	}
	if deps.Brief == nil {
		return nil, fmt.Errorf("content/interaction tools: BriefPort is required")
	}
	if deps.Verify == nil {
		return nil, fmt.Errorf("content/interaction tools: VerifyPort is required")
	}
	if deps.AcceptanceEvidence == nil {
		return nil, fmt.Errorf("content/interaction tools: AcceptanceEvidencePort is required")
	}
	if deps.SelfIteration == nil {
		return nil, fmt.Errorf("content/interaction tools: SelfIterationPort is required")
	}
	if deps.Activator == nil {
		return nil, fmt.Errorf("content/interaction tools: ActivatorPort is required")
	}
	if deps.Creds == nil {
		return nil, fmt.Errorf("content/interaction tools: CredsPort is required")
	}
	if deps.UserInteraction == nil {
		return nil, fmt.Errorf("content/interaction tools: UserInteractionPort is required")
	}
	notebookTool, err := NewNotebookTool(deps.Notebook)
	if err != nil {
		return nil, err
	}
	pageAgentTool, err := NewPageAgentTool(deps.PageAgent)
	if err != nil {
		return nil, err
	}
	briefTool, err := NewBriefTool(deps.Brief)
	if err != nil {
		return nil, err
	}
	verifyTool, err := NewVerifyTool(deps.Verify)
	if err != nil {
		return nil, err
	}
	acceptanceEvidenceTool, err := NewAcceptanceEvidenceTool(deps.AcceptanceEvidence)
	if err != nil {
		return nil, err
	}
	selfIterationTool, err := NewSelfIterationTool(deps.SelfIteration)
	if err != nil {
		return nil, err
	}
	activatorTool, err := NewActivatorTool(deps.Activator)
	if err != nil {
		return nil, err
	}
	credsTool, err := NewCredsTool(deps.Creds)
	if err != nil {
		return nil, err
	}
	userInteractionTool, err := NewUserInteractionTool(deps.UserInteraction)
	if err != nil {
		return nil, err
	}
	return []Tool{
		notebookTool,
		pageAgentTool,
		briefTool,
		verifyTool,
		acceptanceEvidenceTool,
		selfIterationTool,
		activatorTool,
		credsTool,
		userInteractionTool,
	}, nil
}

// ContentInteractionIdentifiers lists the canonical identifiers of the
// content/interaction/verification batch.
func ContentInteractionIdentifiers() []string {
	return []string{
		AcceptanceEvidenceIdentifier,
		ActivatorIdentifier,
		BriefIdentifier,
		CredsIdentifier,
		NotebookIdentifier,
		PageAgentIdentifier,
		SelfIterationIdentifier,
		UserInteractionIdentifier,
		VerifyIdentifier,
	}
}
