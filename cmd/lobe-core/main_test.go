package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

var configEnvNames = []string{
	"DATABASE_URL",
	"KEY_VAULTS_SECRET",
	"KEY_VAULTS_FALLBACK_SECRET",
	"LOBE_CORE_ADDR",
	"PORT",
	"HOST",
	"LOBE_CORE_SHUTDOWN_TIMEOUT",
	"LOBE_CORE_TRUSTED_PROXIES",
	"LOBE_CORE_TRACING_DIR",
	"ENABLE_LLM_GENERATION_TRACING_S3",
	"NODE_ENV",
	"ENABLE_OIDC",
	"JWKS_KEY",
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, name := range configEnvNames {
		t.Setenv(name, "")
	}
}

func TestRunReportsMissingConfiguration(t *testing.T) {
	clearConfigEnv(t)
	var output bytes.Buffer
	err := run(context.Background(), &output)
	if err == nil {
		t.Fatal("run succeeded without configuration")
	}
	for _, name := range []string{"DATABASE_URL", "KEY_VAULTS_SECRET"} {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("error %q does not name missing %s", err, name)
		}
	}
}

func TestRunRejectsInvalidDatabaseDSNWithoutLeaking(t *testing.T) {
	clearConfigEnv(t)
	const secret = "db-secret-must-not-leak"
	t.Setenv("DATABASE_URL", "postgres://user:"+secret+"@%zz/db")
	t.Setenv("KEY_VAULTS_SECRET", base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))

	var output bytes.Buffer
	err := run(context.Background(), &output)
	if err == nil {
		t.Fatal("run succeeded with an invalid database DSN")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(output.String(), secret) {
		t.Fatal("run output leaked the database secret")
	}
	if !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("error %q does not name DATABASE_URL", err)
	}
}
