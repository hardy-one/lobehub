package tools

import "fmt"

// BuiltinDependencies bundles the domain ports required by the first Tier 1
// builtin tool batch. The composition root supplies adapters over the
// knowledge, conversation, workspace and integration domain services.
type BuiltinDependencies struct {
	KnowledgeBase KnowledgeBasePort
	Memory        MemoryPort
	Message       MessagePort
	Task          TaskPort
	Goal          GoalPort
	// ContentInteraction holds the ports for the content/interaction/verification
	// Tier 1 batch. All fields are required by NewBuiltinTools.
	ContentInteraction ContentInteractionDependencies
}

// NewBuiltinTools builds the six first-batch Tier 1 tools. It fails loudly
// when a required port is missing instead of registering an unusable shell.
func NewBuiltinTools(deps BuiltinDependencies) ([]Tool, error) {
	if deps.KnowledgeBase == nil {
		return nil, fmt.Errorf("builtin tools: KnowledgeBasePort is required")
	}
	if deps.Memory == nil {
		return nil, fmt.Errorf("builtin tools: MemoryPort is required")
	}
	if deps.Message == nil {
		return nil, fmt.Errorf("builtin tools: MessagePort is required")
	}
	if deps.Task == nil {
		return nil, fmt.Errorf("builtin tools: TaskPort is required")
	}
	if deps.Goal == nil {
		return nil, fmt.Errorf("builtin tools: GoalPort is required")
	}
	knowledgeBaseTool, err := NewKnowledgeBaseTool(deps.KnowledgeBase)
	if err != nil {
		return nil, err
	}
	memoryTool, err := NewMemoryTool(deps.Memory)
	if err != nil {
		return nil, err
	}
	messageTool, err := NewMessageTool(deps.Message)
	if err != nil {
		return nil, err
	}
	taskTool, err := NewTaskTool(deps.Task)
	if err != nil {
		return nil, err
	}
	goalTool, err := NewGoalTool(deps.Goal)
	if err != nil {
		return nil, err
	}
	contentTools, err := NewContentInteractionTools(deps.ContentInteraction)
	if err != nil {
		return nil, err
	}
	base := []Tool{
		NewCalculatorTool(),
		knowledgeBaseTool,
		memoryTool,
		messageTool,
		taskTool,
		goalTool,
	}
	return append(base, contentTools...), nil
}

// NewBuiltinRegistry creates a registry containing the six first-batch Tier 1
// tools wired to deps.
func NewBuiltinRegistry(deps BuiltinDependencies) (*Registry, error) {
	tools, err := NewBuiltinTools(deps)
	if err != nil {
		return nil, err
	}
	return NewRegistry(tools...)
}

// BuiltinIdentifiers lists the canonical identifiers of the six tools in this
// batch, in sorted order.
func BuiltinIdentifiers() []string {
	return []string{
		GoalIdentifier,
		CalculatorIdentifier,
		KnowledgeBaseIdentifier,
		MessageIdentifier,
		TaskIdentifier,
		MemoryIdentifier,
		NotebookIdentifier,
		PageAgentIdentifier,
		BriefIdentifier,
		VerifyIdentifier,
		AcceptanceEvidenceIdentifier,
		SelfIterationIdentifier,
		ActivatorIdentifier,
		CredsIdentifier,
		UserInteractionIdentifier,
	}
}
