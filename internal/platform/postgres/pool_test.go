package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
)

func TestPoolConnectAndHealth(t *testing.T) {
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, postgres.Config{
		DSN:                testDSN,
		MaxConns:           4,
		MinConns:           1,
		MaxConnLifetime:    10 * time.Minute,
		MaxConnIdleTime:    5 * time.Minute,
		HealthCheckPeriod:  30 * time.Second,
		ConnectTimeout:     5 * time.Second,
		HealthCheckTimeout: 2 * time.Second,
		ApplicationName:    "lobehub-native-postgres-test",
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if err := pool.Health(ctx); err != nil {
		t.Fatalf("Health: %v", err)
	}

	var (
		dbName          string
		version         string
		applicationName string
	)
	if err := pool.QueryRow(ctx,
		"SELECT current_database(), version(), current_setting('application_name')").
		Scan(&dbName, &version, &applicationName); err != nil {
		t.Fatalf("query connection info: %v", err)
	}
	if dbName != testDBName {
		t.Fatalf("current_database = %q, want %q", dbName, testDBName)
	}
	if !strings.HasPrefix(version, "PostgreSQL 17") {
		t.Fatalf("server version = %q, want PostgreSQL 17", version)
	}
	if applicationName != "lobehub-native-postgres-test" {
		t.Fatalf("application_name = %q, want lobehub-native-postgres-test", applicationName)
	}
	t.Logf("connected: database=%s server=%s application_name=%s", dbName, version, applicationName)

	cfg := pool.Config()
	if cfg.MaxConns != 4 {
		t.Fatalf("MaxConns = %d, want 4", cfg.MaxConns)
	}
	if cfg.MinConns != 1 {
		t.Fatalf("MinConns = %d, want 1", cfg.MinConns)
	}
	if cfg.MaxConnLifetime != 10*time.Minute {
		t.Fatalf("MaxConnLifetime = %s, want 10m", cfg.MaxConnLifetime)
	}
	if cfg.MaxConnIdleTime != 5*time.Minute {
		t.Fatalf("MaxConnIdleTime = %s, want 5m", cfg.MaxConnIdleTime)
	}
	if cfg.HealthCheckPeriod != 30*time.Second {
		t.Fatalf("HealthCheckPeriod = %s, want 30s", cfg.HealthCheckPeriod)
	}
	if cfg.ConnConfig.ConnectTimeout != 5*time.Second {
		t.Fatalf("ConnectTimeout = %s, want 5s", cfg.ConnConfig.ConnectTimeout)
	}

	pool.Close()
	if err := pool.Health(ctx); err == nil {
		t.Fatal("Health after Close = nil, want error")
	} else {
		t.Logf("health after close failed as expected: %v", err)
	}
}

func TestPoolRejectsInvalidConfig(t *testing.T) {
	ctx := context.Background()

	t.Run("empty DSN", func(t *testing.T) {
		_, err := postgres.NewPool(ctx, postgres.Config{})
		if !errors.Is(err, postgres.ErrEmptyDSN) {
			t.Fatalf("err = %v, want ErrEmptyDSN", err)
		}
	})

	t.Run("negative max conns", func(t *testing.T) {
		_, err := postgres.NewPool(ctx, postgres.Config{DSN: testDSN, MaxConns: -1})
		if !errors.Is(err, postgres.ErrInvalidPoolConfig) {
			t.Fatalf("err = %v, want ErrInvalidPoolConfig", err)
		}
	})

	t.Run("min conns exceeds max conns", func(t *testing.T) {
		_, err := postgres.NewPool(ctx, postgres.Config{DSN: testDSN, MaxConns: 2, MinConns: 3})
		if !errors.Is(err, postgres.ErrInvalidPoolConfig) {
			t.Fatalf("err = %v, want ErrInvalidPoolConfig", err)
		}
	})

	t.Run("malformed DSN", func(t *testing.T) {
		_, err := postgres.NewPool(ctx, postgres.Config{DSN: "postgres://%zz"})
		if err == nil {
			t.Fatal("NewPool error = nil, want parse error")
		}
		t.Logf("malformed DSN rejected: %v", err)
	})
}

func TestPoolFailsWhenUnreachable(t *testing.T) {
	ctx := context.Background()
	start := time.Now()
	pool, err := postgres.NewPool(ctx, postgres.Config{
		DSN:            "postgres://postgres@127.0.0.1:1/postgres?sslmode=disable",
		ConnectTimeout: 500 * time.Millisecond,
	})
	if err == nil {
		pool.Close()
		t.Fatal("NewPool error = nil, want connection error")
	}
	if !strings.Contains(err.Error(), "ping") {
		t.Fatalf("NewPool error = %v, want startup ping error", err)
	}
	t.Logf("unreachable server rejected in %s: %v", time.Since(start).Round(time.Millisecond), err)
}
