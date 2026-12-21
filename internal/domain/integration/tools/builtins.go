package tools

import (
	"fmt"
	"sort"
)

// BuiltinDependencies bundles the domain ports required by the Tier 1 builtin
// tool batches, plus optional UI and Tier2 ports for their respective tools.
// The composition root supplies adapters over the knowledge, conversation,
// workspace, agent, project, skill and integration services.
type BuiltinDependencies struct {
	KnowledgeBase     KnowledgeBasePort
	Memory            MemoryPort
	Message           MessagePort
	Task              TaskPort
	Goal              GoalPort
	Work              WorkPort
	AgentBuilder      AgentBuilderPort
	AgentDocuments    AgentDocumentsPort
	AgentManagement   AgentManagementPort
	AgentSignal       AgentSignalPort
	GroupAgentBuilder GroupAgentBuilderPort
	GroupManagement   GroupManagementPort
	LobeAgent         LobeAgentPort
	Skills            SkillsPort
	SkillStore        SkillStorePort
	SkillMaintainer   SkillMaintainerPort
	Project           ProjectPort

	// ContentInteraction holds the ports for the content/interaction/verification
	// Tier 1 batch. All fields are required by NewBuiltinTools.
	ContentInteraction ContentInteractionDependencies

	// UI enables the fourth Tier 1 batch (UI/artifact protocol tools). It is
	// optional; when non-nil every port inside it is required.
	UI *BuiltinUIDependencies

	// Tier2 optionally enables the 11 Tier 2/3 and network tools. Leaving it nil
	// preserves the required Tier 1 registry without Tier 2/3 tools.
	Tier2 *Tier2Dependencies
}

// NewBuiltinTools builds all registered Tier 1 tools, plus the six UI/artifact
// protocol tools when deps.UI is set and the 11 Tier 2/3 and network tools when
// deps.Tier2 is set. It fails loudly when a required port is missing instead of
// registering an unusable shell.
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
	if deps.Work == nil {
		return nil, fmt.Errorf("builtin tools: WorkPort is required")
	}
	if deps.AgentBuilder == nil {
		return nil, fmt.Errorf("builtin tools: AgentBuilderPort is required")
	}
	if deps.AgentDocuments == nil {
		return nil, fmt.Errorf("builtin tools: AgentDocumentsPort is required")
	}
	if deps.AgentManagement == nil {
		return nil, fmt.Errorf("builtin tools: AgentManagementPort is required")
	}
	if deps.AgentSignal == nil {
		return nil, fmt.Errorf("builtin tools: AgentSignalPort is required")
	}
	if deps.GroupAgentBuilder == nil {
		return nil, fmt.Errorf("builtin tools: GroupAgentBuilderPort is required")
	}
	if deps.GroupManagement == nil {
		return nil, fmt.Errorf("builtin tools: GroupManagementPort is required")
	}
	if deps.LobeAgent == nil {
		return nil, fmt.Errorf("builtin tools: LobeAgentPort is required")
	}
	if deps.Skills == nil {
		return nil, fmt.Errorf("builtin tools: SkillsPort is required")
	}
	if deps.SkillStore == nil {
		return nil, fmt.Errorf("builtin tools: SkillStorePort is required")
	}
	if deps.SkillMaintainer == nil {
		return nil, fmt.Errorf("builtin tools: SkillMaintainerPort is required")
	}
	if deps.Project == nil {
		return nil, fmt.Errorf("builtin tools: ProjectPort is required")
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
	workTool, err := NewWorkTool(deps.Work)
	if err != nil {
		return nil, err
	}
	agentBuilderTool, err := NewAgentBuilderTool(deps.AgentBuilder)
	if err != nil {
		return nil, err
	}
	agentDocumentsTool, err := NewAgentDocumentsTool(deps.AgentDocuments)
	if err != nil {
		return nil, err
	}
	agentManagementTool, err := NewAgentManagementTool(deps.AgentManagement)
	if err != nil {
		return nil, err
	}
	agentSignalTools, err := NewAgentSignalTools(deps.AgentSignal)
	if err != nil {
		return nil, err
	}
	groupAgentBuilderTool, err := NewGroupAgentBuilderTool(deps.GroupAgentBuilder)
	if err != nil {
		return nil, err
	}
	groupManagementTool, err := NewGroupManagementTool(deps.GroupManagement)
	if err != nil {
		return nil, err
	}
	lobeAgentTool, err := NewLobeAgentTool(deps.LobeAgent)
	if err != nil {
		return nil, err
	}
	skillsTool, err := NewSkillsTool(deps.Skills)
	if err != nil {
		return nil, err
	}
	skillStoreTool, err := NewSkillStoreTool(deps.SkillStore)
	if err != nil {
		return nil, err
	}
	skillMaintainerTool, err := NewSkillMaintainerTool(deps.SkillMaintainer)
	if err != nil {
		return nil, err
	}
	projectTool, err := NewProjectTool(deps.Project)
	if err != nil {
		return nil, err
	}
	contentTools, err := NewContentInteractionTools(deps.ContentInteraction)
	if err != nil {
		return nil, err
	}
	tools := []Tool{
		NewCalculatorTool(),
		knowledgeBaseTool,
		memoryTool,
		messageTool,
		taskTool,
		goalTool,
		workTool,
		agentBuilderTool,
		agentDocumentsTool,
		agentManagementTool,
		groupAgentBuilderTool,
		groupManagementTool,
		lobeAgentTool,
		skillsTool,
		skillStoreTool,
		skillMaintainerTool,
		projectTool,
	}
	tools = append(tools, agentSignalTools...)
	tools = append(tools, contentTools...)
	if deps.UI != nil {
		uiTools, err := NewUIBuiltinTools(*deps.UI)
		if err != nil {
			return nil, err
		}
		tools = append(tools, uiTools...)
	}
	if deps.Tier2 != nil {
		tier2Tools, err := NewTier2BuiltinTools(*deps.Tier2)
		if err != nil {
			return nil, err
		}
		tools = append(tools, tier2Tools...)
	}
	return tools, nil
}

// NewBuiltinRegistry creates a registry containing every registered Tier 1
// tool wired to deps, plus UI/artifact and Tier 2/3 tools when configured.
func NewBuiltinRegistry(deps BuiltinDependencies) (*Registry, error) {
	tools, err := NewBuiltinTools(deps)
	if err != nil {
		return nil, err
	}
	return NewRegistry(tools...)
}

// BuiltinIdentifiers lists the canonical identifiers of the first three
// required Tier 1 batches in sorted order. UI/artifact and Tier 2/3 tools are
// listed by UIBuiltinIdentifiers and Tier2Identifiers.
func BuiltinIdentifiers() []string {
	identifiers := []string{
		CalculatorIdentifier,
		KnowledgeBaseIdentifier,
		MemoryIdentifier,
		MessageIdentifier,
		TaskIdentifier,
		GoalIdentifier,
		WorkIdentifier,
		AgentBuilderIdentifier,
		AgentDocumentsIdentifier,
		AgentManagementIdentifier,
		AgentSignalReviewIdentifier,
		AgentSignalReflectionIdentifier,
		AgentSignalFeedbackIdentifier,
		AgentSignalSkillMgrIdentifier,
		GroupAgentBuilderIdentifier,
		GroupManagementIdentifier,
		LobeAgentIdentifier,
		SkillsIdentifier,
		SkillStoreIdentifier,
		SkillMaintainerIdentifier,
		ProjectIdentifier,
	}
	identifiers = append(identifiers, ContentInteractionIdentifiers()...)
	sort.Strings(identifiers)
	return identifiers
}
