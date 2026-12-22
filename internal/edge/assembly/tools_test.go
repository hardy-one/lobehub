package assembly

import (
	"database/sql"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func TestBuildToolRegistryRequiresDatabase(t *testing.T) {
	registry, err := buildToolRegistry(nil, time.Now, toolRuntimeOptions{})
	if err == nil {
		t.Fatalf("buildToolRegistry(nil) = %v, want fail-closed error", registry)
	}
}

func TestComposeToolRegistryRejectsPartialDependencies(t *testing.T) {
	registry, err := composeToolRegistry(
		tools.BuiltinDependencies{},
		toolswiring.SecondBatchDependencies{},
	)
	if err == nil {
		t.Fatalf("composeToolRegistry(empty) = %v, want fail-closed error", registry)
	}

	builtin, err := toolswiring.NewBuiltinDependencies(
		&sql.DB{},
		toolswiring.WithClock(time.Now),
		toolswiring.WithUI(),
	)
	if err != nil {
		t.Fatalf("NewBuiltinDependencies: %v", err)
	}
	second, err := toolswiring.NewSecondBatchDependencies(&sql.DB{}, toolswiring.WithClock(time.Now))
	if err != nil {
		t.Fatalf("NewSecondBatchDependencies: %v", err)
	}
	second.Project = nil
	registry, err = composeToolRegistry(builtin, second)
	if err == nil {
		t.Fatalf("composeToolRegistry(missing Project) = %v, want fail-closed error", registry)
	}
}

func TestNilRuntimeToolRegistry(t *testing.T) {
	var runtime *Runtime
	if registry := runtime.ToolRegistry(); registry != nil {
		t.Fatalf("nil Runtime.ToolRegistry() = %v, want nil", registry)
	}
}
