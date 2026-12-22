package assembly

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

const expectedTier1ToolCount = 36

// buildToolRegistry composes the full Tier 1 builtin ToolRegistry over db.
//
// The first batch (6), second batch (15), content/interaction batch (9), and
// UI/artifact batch (6) adapters come from the existing tools/wiring
// composition roots. Tier 2/3 tools stay unregistered until a future
// AgentRuntime composition injects a real RunnerPort, DeviceRelayPort, HTTPPort
// and SSRFGuard; this assembly never fabricates an external runner or device
// tunnel.
func buildToolRegistry(
	db *sql.DB,
	now func() time.Time,
	runtimeOpts toolRuntimeOptions,
) (*tools.Registry, error) {
	if db == nil {
		return nil, errors.New("assembly: build tool registry: database is required")
	}
	if now == nil {
		now = time.Now
	}
	builtinOpts, err := buildBuiltinToolOptions(db, now, runtimeOpts)
	if err != nil {
		return nil, fmt.Errorf("assembly: build builtin tool options: %w", err)
	}
	builtin, err := toolswiring.NewBuiltinDependencies(db, builtinOpts...)
	if err != nil {
		return nil, fmt.Errorf("assembly: build builtin tool dependencies: %w", err)
	}
	secondOpts, err := buildSecondBatchToolOptions(db, now, runtimeOpts)
	if err != nil {
		return nil, fmt.Errorf("assembly: build second-batch tool options: %w", err)
	}
	second, err := toolswiring.NewSecondBatchDependencies(db, secondOpts...)
	if err != nil {
		return nil, fmt.Errorf("assembly: build second-batch tool dependencies: %w", err)
	}
	return composeToolRegistry(builtin, second)
}

func composeToolRegistry(
	builtin tools.BuiltinDependencies,
	second toolswiring.SecondBatchDependencies,
) (*tools.Registry, error) {
	deps := builtin
	deps.Work = second.Work
	deps.AgentBuilder = second.AgentBuilder
	deps.AgentDocuments = second.AgentDocuments
	deps.AgentManagement = second.AgentManagement
	deps.AgentSignal = second.AgentSignal
	deps.GroupAgentBuilder = second.GroupAgentBuilder
	deps.GroupManagement = second.GroupManagement
	deps.LobeAgent = second.LobeAgent
	deps.Skills = second.Skills
	deps.SkillStore = second.SkillStore
	deps.SkillMaintainer = second.SkillMaintainer
	deps.Project = second.Project
	if deps.UI == nil {
		return nil, errors.New("assembly: build tool registry: UI tool dependencies are required")
	}
	registry, err := tools.NewBuiltinRegistry(deps)
	if err != nil {
		return nil, fmt.Errorf("assembly: build tool registry: %w", err)
	}
	if err := validateTier1Registry(registry); err != nil {
		return nil, err
	}
	if activator, ok := deps.ContentInteraction.Activator.(*agentwiring.ActivatorAdapter); ok {
		activator.SetManifests(registry.List())
	}
	return registry, nil
}

func validateTier1Registry(registry *tools.Registry) error {
	if registry == nil {
		return errors.New("assembly: build tool registry: registry is nil")
	}
	expected := make([]string, 0, expectedTier1ToolCount)
	expected = append(expected, tools.BuiltinIdentifiers()...)
	expected = append(expected, tools.UIBuiltinIdentifiers()...)
	if got := len(registry.Identifiers()); got != expectedTier1ToolCount {
		return fmt.Errorf(
			"assembly: build tool registry: registered %d Tier 1 tools, want %d",
			got,
			expectedTier1ToolCount,
		)
	}
	for _, identifier := range expected {
		if !registry.Has(identifier) {
			return fmt.Errorf("assembly: build tool registry: missing Tier 1 tool %s", identifier)
		}
	}
	return nil
}
