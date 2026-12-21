package wiring

import (
	"database/sql"
	"fmt"
	"time"

	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	integrationwiring "github.com/hardy-one/lobehub-native/internal/domain/integration/wiring"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
)

// SecondBatchDependencies bundles the real domain adapters injected into the
// second Tier 1 tool batch (LOBE-801).
type SecondBatchDependencies struct {
	Work              tools.WorkPort
	AgentBuilder      tools.AgentBuilderPort
	AgentDocuments    tools.AgentDocumentsPort
	AgentManagement   tools.AgentManagementPort
	AgentSignal       tools.AgentSignalPort
	GroupAgentBuilder tools.GroupAgentBuilderPort
	GroupManagement   tools.GroupManagementPort
	LobeAgent         tools.LobeAgentPort
	Skills            tools.SkillsPort
	SkillStore        tools.SkillStorePort
	SkillMaintainer   tools.SkillMaintainerPort
	Project           tools.ProjectPort
}

func applyOptions(opts ...Option) options {
	config := options{now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(&config)
		}
	}
	return config
}

// NewSecondBatchDependencies builds the real domain adapters for the second
// tool batch. A nil database fails closed instead of returning partial ports.
func NewSecondBatchDependencies(
	db *sql.DB,
	opts ...Option,
) (SecondBatchDependencies, error) {
	if db == nil {
		return SecondBatchDependencies{}, fmt.Errorf(
			"builtin tools wiring: database is required",
		)
	}
	config := applyOptions(opts...)
	clock := config.now

	work := workspacewiring.NewWorkAdapter(db, workspacewiring.WithWorkClock(clock))
	project, err := workspacewiring.NewProjectAdapter(
		db,
		workspacewiring.WithProjectClock(clock),
		workspacewiring.WithProjectDevices(integrationwiring.NewDeviceAdapter(db, integrationwiring.WithDeviceClock(clock))),
		workspacewiring.WithProjectTopics(conversationwiring.NewProjectTopicAdapter(db)),
	)
	if err != nil {
		return SecondBatchDependencies{}, err
	}

	pluginResolver := integrationwiring.NewPluginAdapter(db, clock)
	agentConfigOptions := []agentwiring.AgentConfigOption{
		agentwiring.WithAgentClock(clock),
		agentwiring.WithAgentProviderCatalog(providerCatalogBridge{db: db}),
		agentwiring.WithAgentPluginResolver(pluginResolver),
		agentwiring.WithAgentMarketSearcher(config.agentMarket),
		agentwiring.WithAgentCallRuntime(config.agentRuntime),
	}
	agentBuilder, err := agentwiring.NewAgentBuilderAdapter(db, agentConfigOptions...)
	if err != nil {
		return SecondBatchDependencies{}, err
	}
	agentManagement, err := agentwiring.NewAgentManagementAdapter(db, agentConfigOptions...)
	if err != nil {
		return SecondBatchDependencies{}, err
	}
	agentDocuments := agentwiring.NewAgentDocumentsAdapter(
		db,
		agentwiring.WithAgentDocumentsClock(clock),
		agentwiring.WithLiteXMLNodeEditor(config.liteXMLEditor),
	)
	groupAgentBuilder, err := agentwiring.NewGroupAgentBuilderAdapter(db, agentConfigOptions...)
	if err != nil {
		return SecondBatchDependencies{}, err
	}
	groupManagement := agentwiring.NewGroupManagementAdapter(
		db,
		agentwiring.WithGroupManagementClock(clock),
		agentwiring.WithGroupDispatchRuntime(config.groupRuntime),
	)

	skills := integrationwiring.NewSkillsAdapter(
		db,
		integrationwiring.WithSkillsClock(clock),
		integrationwiring.WithSkillRunner(config.skillRunner),
	)
	skillStore := integrationwiring.NewSkillStoreAdapter(config.skillMarket)
	skillMaintainer := integrationwiring.NewSkillMaintainerAdapter(
		db,
		integrationwiring.WithSkillMaintainerClock(clock),
		integrationwiring.WithSkillDocumentPort(agentwiring.NewSkillDocumentAdapter(db, clock)),
	)
	memory := knowledgewiring.NewMemoryAdapter(db, knowledgewiring.WithMemoryClock(clock))
	proposals := agentwiring.NewAgentSignalProposalAdapter(db, clock)
	agentSignal := newAgentSignalAdapter(skills, memory, proposals)
	lobeAgent := newLobeAgentAdapter(db, config.lobeRuntime, clock)

	deps := SecondBatchDependencies{
		Work:              work,
		AgentBuilder:      agentBuilder,
		AgentDocuments:    agentDocuments,
		AgentManagement:   agentManagement,
		AgentSignal:       agentSignal,
		GroupAgentBuilder: groupAgentBuilder,
		GroupManagement:   groupManagement,
		LobeAgent:         lobeAgent,
		Skills:            skills,
		SkillStore:        skillStore,
		SkillMaintainer:   skillMaintainer,
		Project:           project,
	}
	if deps.Work == nil || deps.AgentBuilder == nil || deps.AgentDocuments == nil ||
		deps.AgentManagement == nil || deps.AgentSignal == nil ||
		deps.GroupAgentBuilder == nil || deps.GroupManagement == nil ||
		deps.LobeAgent == nil || deps.Skills == nil || deps.SkillStore == nil ||
		deps.SkillMaintainer == nil || deps.Project == nil {
		return SecondBatchDependencies{}, fmt.Errorf(
			"builtin tools wiring: one or more second-batch domain adapters are unavailable",
		)
	}
	return deps, nil
}

func newSecondBatchBuiltinTools(deps SecondBatchDependencies) ([]tools.Tool, error) {
	workTool, err := tools.NewWorkTool(deps.Work)
	if err != nil {
		return nil, err
	}
	agentBuilderTool, err := tools.NewAgentBuilderTool(deps.AgentBuilder)
	if err != nil {
		return nil, err
	}
	agentDocumentsTool, err := tools.NewAgentDocumentsTool(deps.AgentDocuments)
	if err != nil {
		return nil, err
	}
	agentManagementTool, err := tools.NewAgentManagementTool(deps.AgentManagement)
	if err != nil {
		return nil, err
	}
	agentSignalTools, err := tools.NewAgentSignalTools(deps.AgentSignal)
	if err != nil {
		return nil, err
	}
	groupAgentBuilderTool, err := tools.NewGroupAgentBuilderTool(deps.GroupAgentBuilder)
	if err != nil {
		return nil, err
	}
	groupManagementTool, err := tools.NewGroupManagementTool(deps.GroupManagement)
	if err != nil {
		return nil, err
	}
	lobeAgentTool, err := tools.NewLobeAgentTool(deps.LobeAgent)
	if err != nil {
		return nil, err
	}
	skillsTool, err := tools.NewSkillsTool(deps.Skills)
	if err != nil {
		return nil, err
	}
	skillStoreTool, err := tools.NewSkillStoreTool(deps.SkillStore)
	if err != nil {
		return nil, err
	}
	skillMaintainerTool, err := tools.NewSkillMaintainerTool(deps.SkillMaintainer)
	if err != nil {
		return nil, err
	}
	projectTool, err := tools.NewProjectTool(deps.Project)
	if err != nil {
		return nil, err
	}
	out := []tools.Tool{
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
	out = append(out, agentSignalTools...)
	return out, nil
}

// NewSecondBatchBuiltinTools creates the 15 second-batch builtin tools over
// real domain adapters (the 12 packages plus four agent-signal modes).
func NewSecondBatchBuiltinTools(
	db *sql.DB,
	opts ...Option,
) ([]tools.Tool, error) {
	deps, err := NewSecondBatchDependencies(db, opts...)
	if err != nil {
		return nil, err
	}
	return newSecondBatchBuiltinTools(deps)
}

// NewSecondBatchRegistry creates a registry with the 15 second-batch tools.
func NewSecondBatchRegistry(
	db *sql.DB,
	opts ...Option,
) (*tools.Registry, error) {
	builtinTools, err := NewSecondBatchBuiltinTools(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewRegistry(builtinTools...)
}

// NewAllBuiltinTools creates the first six and the second 15 builtin tools
// over real domain adapters (21 canonical tools).
func NewAllBuiltinTools(
	db *sql.DB,
	opts ...Option,
) ([]tools.Tool, error) {
	first, err := NewBuiltinTools(db, opts...)
	if err != nil {
		return nil, err
	}
	second, err := NewSecondBatchBuiltinTools(db, opts...)
	if err != nil {
		return nil, err
	}
	return append(first, second...), nil
}

// NewAllRegistry creates a registry with all 21 first/second-batch tools.
func NewAllRegistry(
	db *sql.DB,
	opts ...Option,
) (*tools.Registry, error) {
	builtinTools, err := NewAllBuiltinTools(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewRegistry(builtinTools...)
}
