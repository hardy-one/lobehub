// Package wiring composes the first-batch builtin tools with their real
// domain/PostgreSQL adapters. The composition root fails closed when no
// database handle is supplied instead of registering unavailable tools.
package wiring

import (
	"database/sql"
	"fmt"
	"time"

	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
)

type options struct {
	knowledgeEmbedding knowledgewiring.EmbeddingProvider
	now                func() time.Time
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
	return tools.NewBuiltinTools(deps)
}

// NewRegistry creates the ToolRegistry with the six first-batch builtin tools
// over real domain adapters.
func NewRegistry(db *sql.DB, opts ...Option) (*tools.Registry, error) {
	deps, err := NewBuiltinDependencies(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewBuiltinRegistry(deps)
}
