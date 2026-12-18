package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrEmptyDSN is returned when Config.DSN is blank.
	ErrEmptyDSN = errors.New("postgres: DSN is empty")
	// ErrInvalidPoolConfig is returned when pool sizing or durations are invalid.
	ErrInvalidPoolConfig = errors.New("postgres: invalid pool config")
	// ErrNilPool is returned when a Pool operation has no underlying pool.
	ErrNilPool = errors.New("postgres: nil pool")
)

const (
	// DefaultConnectTimeout bounds dialing and the startup ping when neither
	// the DSN nor Config specifies a value.
	DefaultConnectTimeout = 5 * time.Second
	// DefaultHealthCheckTimeout bounds Pool.Health when
	// Config.HealthCheckTimeout is zero.
	DefaultHealthCheckTimeout = 2 * time.Second
	// DefaultApplicationName identifies connections opened by this package.
	DefaultApplicationName = "lobehub-native"
)

// Config configures a pgxpool. DSN is required. Zero values keep the
// pgxpool/DSN defaults, except ConnectTimeout, HealthCheckTimeout and
// ApplicationName, which receive the package defaults documented above.
type Config struct {
	// DSN is a PostgreSQL URL or keyword/value connection string.
	DSN string
	// MaxConns overrides pgxpool.Config.MaxConns when positive.
	MaxConns int32
	// MinConns overrides pgxpool.Config.MinConns when positive.
	MinConns int32
	// MaxConnLifetime overrides pgxpool.Config.MaxConnLifetime when positive.
	MaxConnLifetime time.Duration
	// MaxConnIdleTime overrides pgxpool.Config.MaxConnIdleTime when positive.
	MaxConnIdleTime time.Duration
	// HealthCheckPeriod overrides pgxpool.Config.HealthCheckPeriod when positive.
	HealthCheckPeriod time.Duration
	// ConnectTimeout overrides the connection timeout when positive.
	ConnectTimeout time.Duration
	// HealthCheckTimeout bounds Pool.Health when positive; defaults to
	// DefaultHealthCheckTimeout.
	HealthCheckTimeout time.Duration
	// ApplicationName sets the PostgreSQL application_name when non-empty;
	// defaults to DefaultApplicationName when the DSN does not set it.
	ApplicationName string
}

// Pool wraps a pgxpool.Pool with health-check helpers. Every pgxpool method
// (Exec, Query, QueryRow, BeginTx, Acquire, Ping, Config, Stat, Close, ...) is
// promoted from the embedded pool.
type Pool struct {
	*pgxpool.Pool
	healthCheckTimeout time.Duration
}

// NewPool parses cfg.DSN, applies the configuration overrides, creates the
// pool and verifies connectivity with a startup Ping. The pool is closed if
// the ping fails, so callers never receive a broken handle.
func NewPool(ctx context.Context, cfg Config) (*Pool, error) {
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		return nil, ErrEmptyDSN
	}
	if cfg.MaxConns < 0 || cfg.MinConns < 0 ||
		cfg.MaxConnLifetime < 0 || cfg.MaxConnIdleTime < 0 ||
		cfg.HealthCheckPeriod < 0 || cfg.ConnectTimeout < 0 || cfg.HealthCheckTimeout < 0 {
		return nil, fmt.Errorf("%w: counts and durations must not be negative", ErrInvalidPoolConfig)
	}

	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse DSN: %w", err)
	}

	if cfg.MaxConns > 0 {
		poolCfg.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns > 0 {
		poolCfg.MinConns = cfg.MinConns
	}
	if cfg.MaxConnLifetime > 0 {
		poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	}
	if cfg.MaxConnIdleTime > 0 {
		poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	}
	if cfg.HealthCheckPeriod > 0 {
		poolCfg.HealthCheckPeriod = cfg.HealthCheckPeriod
	}
	if cfg.ConnectTimeout > 0 {
		poolCfg.ConnConfig.ConnectTimeout = cfg.ConnectTimeout
	} else if poolCfg.ConnConfig.ConnectTimeout <= 0 {
		poolCfg.ConnConfig.ConnectTimeout = DefaultConnectTimeout
	}
	if poolCfg.MinConns > poolCfg.MaxConns {
		return nil, fmt.Errorf("%w: min_conns (%d) exceeds max_conns (%d)", ErrInvalidPoolConfig, poolCfg.MinConns, poolCfg.MaxConns)
	}
	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = make(map[string]string)
	}
	if cfg.ApplicationName != "" {
		poolCfg.ConnConfig.RuntimeParams["application_name"] = cfg.ApplicationName
	} else if poolCfg.ConnConfig.RuntimeParams["application_name"] == "" {
		poolCfg.ConnConfig.RuntimeParams["application_name"] = DefaultApplicationName
	}

	rawPool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: create pool: %w", err)
	}

	healthCheckTimeout := cfg.HealthCheckTimeout
	if healthCheckTimeout <= 0 {
		healthCheckTimeout = DefaultHealthCheckTimeout
	}
	pool := &Pool{Pool: rawPool, healthCheckTimeout: healthCheckTimeout}

	pingCtx, cancel := context.WithTimeout(ctx, poolCfg.ConnConfig.ConnectTimeout)
	defer cancel()
	if err := pool.Pool.Ping(pingCtx); err != nil {
		pool.Pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}
	return pool, nil
}

// Health verifies that the pool can still reach PostgreSQL, bounding the ping
// with the configured health-check timeout or the caller's earlier deadline.
func (p *Pool) Health(ctx context.Context) error {
	if p == nil || p.Pool == nil {
		return ErrNilPool
	}
	timeout := p.healthCheckTimeout
	if timeout <= 0 {
		timeout = DefaultHealthCheckTimeout
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := p.Pool.Ping(checkCtx); err != nil {
		return fmt.Errorf("postgres: health check: %w", err)
	}
	return nil
}
