package tools

import "fmt"

// BuiltinDependencies bundles the domain ports required by the first Tier 1
// builtin tool batch, plus optional Tier2 ports for the 11 Tier 2/3 and network
// tools. The composition root supplies adapters over the knowledge,
// conversation, workspace and integration domain services.
type BuiltinDependencies struct {
	KnowledgeBase KnowledgeBasePort
	Memory        MemoryPort
	Message       MessagePort
	Task          TaskPort
	Goal          GoalPort
	// Tier2 optionally enables the 11 Tier 2/3 and network tools. Leaving it
	// nil preserves the original six-tool Tier 1 registry exactly.
	Tier2 *Tier2Dependencies
}

// NewBuiltinTools builds the six first-batch Tier 1 tools and, when deps.Tier2
// is set, the 11 Tier 2/3 and network tools. It fails loudly when a required
// port is missing instead of registering an unusable shell.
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
	builtinTools := []Tool{
		NewCalculatorTool(),
		knowledgeBaseTool,
		memoryTool,
		messageTool,
		taskTool,
		goalTool,
	}
	if deps.Tier2 != nil {
		tier2Tools, err := NewTier2BuiltinTools(*deps.Tier2)
		if err != nil {
			return nil, err
		}
		builtinTools = append(builtinTools, tier2Tools...)
	}
	return builtinTools, nil
}

// NewBuiltinRegistry creates a registry containing the six first-batch Tier 1
// tools (and Tier 2/3 tools when deps.Tier2 is configured) wired to deps.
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
	}
}
