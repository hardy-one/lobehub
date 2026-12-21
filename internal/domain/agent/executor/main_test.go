package executor_test

import (
	"os"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestMain(m *testing.M) {
	os.Exit(pgtest.Run(m, "lobe_native_agent_executor_", "agent executor"))
}
