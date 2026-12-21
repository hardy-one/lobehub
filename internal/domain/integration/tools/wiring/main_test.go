package wiring_test

import (
	"os"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func TestMain(m *testing.M) {
	os.Exit(pgtest.Run(
		m,
		"lobe_native_integration_tools_wiring_",
		"integration tools wiring",
	))
}
