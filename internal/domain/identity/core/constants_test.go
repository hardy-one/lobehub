package core_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
)

func TestMaxResourceCollaboratorsPerAddMatchesBaseline(t *testing.T) {
	// packages/const/src/workspace.ts:18 MAX_RESOURCE_COLLABORATORS_PER_ADD = 100.
	if core.MaxResourceCollaboratorsPerAdd != 100 {
		t.Fatalf("MaxResourceCollaboratorsPerAdd = %d, want 100", core.MaxResourceCollaboratorsPerAdd)
	}
}
