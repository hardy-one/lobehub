// Package wiring composes the first-batch builtin tools with their real
// domain/PostgreSQL adapters. The composition root fails closed when no
// database handle is supplied instead of registering unavailable tools.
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

// NewBuiltinDependencies builds real domain adapters over db. It returns an
// error when db is nil so callers never receive partially wired tools.
func NewBuiltinDependencies(
	db *sql.DB,
	opts ...Option,
) (tools.BuiltinDependencies, error) {
	if db == nil {
		return tools.BuiltinDependencies{}, fmt.Errorf(
			"builtin tools wiring: database is required",
		)
	}
	config := options{now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(&config)
		}
	}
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
