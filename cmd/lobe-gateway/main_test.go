package main

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestRunFailsFastOnInvalidConfiguration(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("REDIS_URL", "")
	t.Setenv("KEY_VAULTS_SECRET", "")
	err := run(context.Background(), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "configuration") {
		t.Fatalf("run error = %v, want configuration failure", err)
	}
}
