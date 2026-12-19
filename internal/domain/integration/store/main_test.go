package store_test

import (
	"os"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func TestMain(m *testing.M) {
	os.Exit(pgtest.Run(m, "lobe_native_integration_store_", "integration store"))
}
