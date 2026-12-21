// Package wiring composes the builtin tools with their real domain/PostgreSQL
// adapters. The composition root fails closed when no database handle is
// supplied instead of registering unavailable tools.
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

type options struct {
	knowledgeEmbedding knowledgewiring.EmbeddingProvider
	now                func() time.Time

	agentMarket   agentwiring.MarketToolSearcher
	agentRuntime  agentwiring.AgentCallRuntime
	groupRuntime  agentwiring.GroupDispatchRuntime
	skillRunner   integrationwiring.SkillRunner
	skillMarket   integrationwiring.SkillMarket
	lobeRuntime   LobeRuntimePorts
	liteXMLEditor agentwiring.LiteXMLNodeEditor
}

// Option customizes the builtin tools composition root.
type Option func(*options)

// WithKnowledgeEmbedding injects the embedding provider used by the
// knowledge-base search vector path. Nil leaves the vector path unconfigured;
// BM25 document search still runs.
func WithKnowledgeEmbedding(provider knowledgewiring.EmbeddingProvider) Option {
	return func(config *options) {
		config.knowledgeEmbedding = provider
	}
}

// WithClock overrides the clock used by all real domain adapters.
func WithClock(now func() time.Time) Option {
	return func(config *options) {
		if now != nil {
			config.now = now
		}
	}
}

func buildConfig(opts []Option) options {
	config := options{now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(&config)
		}
	}
	return config
}

// NewBuiltinDependencies builds real domain adapters over db. It returns an
// error when db is nil so callers never receive partially wired tools.
//
// The first-batch dependencies and the content/interaction/verification
// dependencies are both populated. NewRegistry/NewBuiltinTools keep their
// original six-tool behavior; use NewCombinedRegistry to register the first
// batch together with the content batch.
func NewBuiltinDependencies(
	db *sql.DB,
	opts ...Option,
) (tools.BuiltinDependencies, error) {
	if db == nil {
		return tools.BuiltinDependencies{}, fmt.Errorf(
			"builtin tools wiring: database is required",
		)
	}
	config := buildConfig(opts)
	deps := tools.BuiltinDependencies{
		KnowledgeBase: knowledgewiring.NewKnowledgeBaseAdapter(
			db,
			knowledgewiring.WithKnowledgeBaseEmbedding(config.knowledgeEmbedding),
			knowledgewiring.WithKnowledgeBaseClock(config.now),
		),
		Memory: knowledgewiring.NewMemoryAdapter(
			db,
			knowledgewiring.WithMemoryClock(config.now),
		),
		Message: conversationwiring.NewMessageAdapter(
			db,
			conversationwiring.WithMessageClock(config.now),
		),
		Task: workspacewiring.NewTaskAdapter(
			db,
			workspacewiring.WithTaskClock(config.now),
		),
		Goal: workspacewiring.NewGoalAdapter(
			db,
			workspacewiring.WithGoalClock(config.now),
		),
	}
	if deps.KnowledgeBase == nil || deps.Memory == nil || deps.Message == nil ||
		deps.Task == nil || deps.Goal == nil {
		return tools.BuiltinDependencies{}, fmt.Errorf(
			"builtin tools wiring: one or more domain adapters are unavailable",
		)
	}
	contentDeps, activator, err := buildContentInteractionDependencies(db, config)
	if err != nil {
		return tools.BuiltinDependencies{}, err
	}
	firstBatchTools, err := newFirstBatchBuiltinTools(deps)
	if err != nil {
		return tools.BuiltinDependencies{}, err
	}
	extraManifests := make([]tools.Manifest, 0, len(firstBatchTools))
	for _, tool := range firstBatchTools {
		extraManifests = append(extraManifests, tool.Manifest())
	}
	if err := setContentInteractionManifests(activator, contentDeps, extraManifests...); err != nil {
		return tools.BuiltinDependencies{}, err
	}
	deps.ContentInteraction = contentDeps
	return deps, nil
}

func buildContentInteractionDependencies(
	db *sql.DB,
	config options,
) (tools.ContentInteractionDependencies, *agentwiring.ActivatorAdapter, error) {
	if db == nil {
		return tools.ContentInteractionDependencies{}, nil, fmt.Errorf(
			"builtin tools wiring: database is required",
		)
	}
	activator := agentwiring.NewActivatorAdapter(db)
	deps := tools.ContentInteractionDependencies{
		Notebook: knowledgewiring.NewNotebookAdapter(
			db,
			knowledgewiring.WithNotebookClock(config.now),
		),
		PageAgent: knowledgewiring.NewPageAgentAdapter(
			db,
			knowledgewiring.WithPageAgentClock(config.now),
		),
		Brief: workspacewiring.NewBriefAdapter(
			db,
			workspacewiring.WithBriefClock(config.now),
		),
		Verify: agentwiring.NewVerifyAdapter(
			db,
			agentwiring.WithVerifyClock(config.now),
		),
		AcceptanceEvidence: agentwiring.NewAcceptanceEvidenceAdapter(
			db,
			agentwiring.WithAcceptanceEvidenceClock(config.now),
		),
		SelfIteration: agentwiring.NewSelfIterationAdapter(
			db,
			agentwiring.WithSelfIterationClock(config.now),
		),
		Activator: activator,
		Creds:     agentwiring.NewCredsAdapter(db),
		UserInteraction: agentwiring.NewUserInteractionAdapter(
			db,
			agentwiring.WithUserInteractionClock(config.now),
		),
	}
	if deps.Notebook == nil || deps.PageAgent == nil || deps.Brief == nil ||
		deps.Verify == nil || deps.AcceptanceEvidence == nil ||
		deps.SelfIteration == nil || deps.Activator == nil ||
		deps.Creds == nil || deps.UserInteraction == nil {
		return tools.ContentInteractionDependencies{}, nil, fmt.Errorf(
			"builtin tools wiring: one or more content interaction adapters are unavailable",
		)
	}
	return deps, activator, nil
}

func contentInteractionManifests(
	deps tools.ContentInteractionDependencies,
) ([]tools.Manifest, error) {
	contentTools, err := tools.NewContentInteractionTools(deps)
	if err != nil {
		return nil, err
	}
	manifests := make([]tools.Manifest, 0, len(contentTools))
	for _, tool := range contentTools {
		manifests = append(manifests, tool.Manifest())
	}
	return manifests, nil
}

func setContentInteractionManifests(
	activator *agentwiring.ActivatorAdapter,
	deps tools.ContentInteractionDependencies,
	extra ...tools.Manifest,
) error {
	manifests, err := contentInteractionManifests(deps)
	if err != nil {
		return err
	}
	manifests = append(manifests, extra...)
	activator.SetManifests(manifests)
	return nil
}

// NewContentInteractionDependencies builds the nine content/interaction/
// verification real adapters and validates their tool wiring.
func NewContentInteractionDependencies(
	db *sql.DB,
	opts ...Option,
) (tools.ContentInteractionDependencies, error) {
	if db == nil {
		return tools.ContentInteractionDependencies{}, fmt.Errorf(
			"builtin tools wiring: database is required",
		)
	}
	config := buildConfig(opts)
	deps, activator, err := buildContentInteractionDependencies(db, config)
	if err != nil {
		return tools.ContentInteractionDependencies{}, err
	}
	if err := setContentInteractionManifests(activator, deps); err != nil {
		return tools.ContentInteractionDependencies{}, err
	}
	return deps, nil
}

// NewBuiltinTools creates the six first-batch builtin tools over real domain
// adapters.
func NewBuiltinTools(db *sql.DB, opts ...Option) ([]tools.Tool, error) {
	deps, err := NewBuiltinDependencies(db, opts...)
	if err != nil {
		return nil, err
	}
	return newFirstBatchBuiltinTools(deps)
}

// NewRegistry creates the ToolRegistry with the six first-batch builtin tools
// over real domain adapters.
func NewRegistry(db *sql.DB, opts ...Option) (*tools.Registry, error) {
	builtinTools, err := NewBuiltinTools(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewRegistry(builtinTools...)
}

// NewContentInteractionTools creates the nine content/interaction/
// verification builtin tools over real domain adapters.
func NewContentInteractionTools(db *sql.DB, opts ...Option) ([]tools.Tool, error) {
	if db == nil {
		return nil, fmt.Errorf("builtin tools wiring: database is required")
	}
	config := buildConfig(opts)
	deps, activator, err := buildContentInteractionDependencies(db, config)
	if err != nil {
		return nil, err
	}
	builtins, err := tools.NewContentInteractionTools(deps)
	if err != nil {
		return nil, err
	}
	manifests := make([]tools.Manifest, 0, len(builtins))
	for _, tool := range builtins {
		manifests = append(manifests, tool.Manifest())
	}
	activator.SetManifests(manifests)
	return builtins, nil
}

// NewContentInteractionRegistry creates a registry containing the nine
// content/interaction/verification tools over real domain adapters.
func NewContentInteractionRegistry(db *sql.DB, opts ...Option) (*tools.Registry, error) {
	builtinTools, err := NewContentInteractionTools(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewRegistry(builtinTools...)
}

// NewCombinedRegistry creates a registry containing the first-batch six tools
// plus the nine content/interaction/verification tools over real adapters.
func NewCombinedRegistry(db *sql.DB, opts ...Option) (*tools.Registry, error) {
	if db == nil {
		return nil, fmt.Errorf("builtin tools wiring: database is required")
	}
	deps, err := NewBuiltinDependencies(db, opts...)
	if err != nil {
		return nil, err
	}
	firstBatch, err := newFirstBatchBuiltinTools(deps)
	if err != nil {
		return nil, err
	}
	contentTools, err := tools.NewContentInteractionTools(deps.ContentInteraction)
	if err != nil {
		return nil, err
	}
	if activator, ok := deps.ContentInteraction.Activator.(*agentwiring.ActivatorAdapter); ok {
		manifests := make([]tools.Manifest, 0, len(firstBatch)+len(contentTools))
		for _, tool := range firstBatch {
			manifests = append(manifests, tool.Manifest())
		}
		for _, tool := range contentTools {
			manifests = append(manifests, tool.Manifest())
		}
		activator.SetManifests(manifests)
	}
	combined := make([]tools.Tool, 0, len(firstBatch)+len(contentTools))
	combined = append(combined, firstBatch...)
	combined = append(combined, contentTools...)
	return tools.NewRegistry(combined...)
}

func newFirstBatchBuiltinTools(deps tools.BuiltinDependencies) ([]tools.Tool, error) {
	knowledgeBaseTool, err := tools.NewKnowledgeBaseTool(deps.KnowledgeBase)
	if err != nil {
		return nil, err
	}
	memoryTool, err := tools.NewMemoryTool(deps.Memory)
	if err != nil {
		return nil, err
	}
	messageTool, err := tools.NewMessageTool(deps.Message)
	if err != nil {
		return nil, err
	}
	taskTool, err := tools.NewTaskTool(deps.Task)
	if err != nil {
		return nil, err
	}
	goalTool, err := tools.NewGoalTool(deps.Goal)
	if err != nil {
		return nil, err
	}
	return []tools.Tool{
		tools.NewCalculatorTool(),
		knowledgeBaseTool,
		memoryTool,
		messageTool,
		taskTool,
		goalTool,
	}, nil
}
