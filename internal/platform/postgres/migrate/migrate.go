// Package migrate runs the single Goose SQL migration chain from db/migrations.
//
// Fresh PostgreSQL 17: Up applies 00001_extensions.sql and 00002_baseline.sql,
// which recreate the N-0.4 schema snapshot (268 business tables: 266 public +
// 2 hardy). Calling Up again is a no-op.
//
// Existing databases built by the legacy Drizzle chains are bridged: when both
// drizzle.__drizzle_migrations and drizzle.__lobehub_fork_migrations exist and
// match the pinned chain (record counts, non-empty hashes, latest hash), the
// baseline versions are stamped as applied in goose_db_version without replaying
// any DDL. A legacy-looking database whose records are missing or inconsistent
// is rejected with ErrLegacyBridge instead of being silently stamped.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"

	dbmigrations "github.com/hardy-one/lobehub-native/db/migrations"
)

// VersionTable is the goose bookkeeping table, created in the current schema.
const VersionTable = goose.DefaultTablename

// BaselineVersions lists the migration versions covered by the squashed
// baseline (00001_extensions.sql, 00002_baseline.sql). A legacy Drizzle
// database already contains their schema, so the bridge stamps exactly these
// versions and never replays their DDL. Future migrations added to db/migrations
// must use versions above these and apply normally after the bridge.
var BaselineVersions = []int64{1, 2}

// LegacyBridgeMode selects how Up reacts to Drizzle migration history.
type LegacyBridgeMode int

const (
	// LegacyBridgeAuto bridges when both Drizzle record tables exist and match
	// the pinned chain, treats a database without them as fresh, and rejects a
	// partial or inconsistent legacy state.
	LegacyBridgeAuto LegacyBridgeMode = iota
	// LegacyBridgeDisabled ignores Drizzle history and always runs pending
	// migrations. On an already populated legacy database the baseline DDL
	// fails on existing objects.
	LegacyBridgeDisabled
	// LegacyBridgeRequired demands a complete legacy Drizzle history; a
	// database without it is rejected before any DDL runs.
	LegacyBridgeRequired
)

// Options tunes UpWithOptions.
type Options struct {
	LegacyBridge LegacyBridgeMode
}

// Result reports what a call to UpWithOptions did.
type Result struct {
	// LegacyBridge is true when the baseline versions were stamped from
	// Drizzle history instead of executing the baseline DDL.
	LegacyBridge bool
	// Stamped lists the baseline versions recorded by the bridge.
	Stamped []int64
	// Applied lists the versions goose executed in this call (empty on no-op).
	Applied []int64
}

// Up applies every pending migration in db/migrations. A fresh database gets
// the full baseline; a database with a complete legacy Drizzle history is
// stamped instead of replayed; a second call is a no-op.
func Up(ctx context.Context, db *sql.DB) error {
	_, err := UpWithOptions(ctx, db, Options{})
	return err
}

// UpWithOptions is Up with an explicit legacy bridge mode and a report of what
// happened. See Options and Result.
func UpWithOptions(ctx context.Context, db *sql.DB, opts Options) (Result, error) {
	var result Result
	if db == nil {
		return result, errors.New("migrate: nil database handle")
	}

	bridge, err := detectLegacyDrizzle(ctx, db, opts.LegacyBridge)
	if err != nil {
		return result, err
	}
	if bridge {
		stamped, err := stampBaseline(ctx, db, BaselineVersions...)
		if err != nil {
			return result, err
		}
		result.LegacyBridge = true
		result.Stamped = stamped
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, dbmigrations.FS,
		goose.WithTableName(VersionTable))
	if err != nil {
		return result, fmt.Errorf("migrate: create goose provider: %w", err)
	}
	applied, err := provider.Up(ctx)
	if err != nil {
		return result, fmt.Errorf("migrate: apply migrations: %w", err)
	}
	for _, migration := range applied {
		result.Applied = append(result.Applied, migration.Source.Version)
	}
	return result, nil
}

// stampBaseline records the baseline versions as applied without running their
// SQL. It uses goose's own postgres store so the bookkeeping table matches what
// goose itself creates and reads.
func stampBaseline(ctx context.Context, db *sql.DB, versions ...int64) ([]int64, error) {
	store, err := database.NewStore(goose.DialectPostgres, VersionTable)
	if err != nil {
		return nil, fmt.Errorf("migrate: create goose store: %w", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("migrate: begin baseline stamp: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var tableExists bool
	if err := tx.QueryRowContext(ctx,
		"SELECT to_regclass($1) IS NOT NULL", VersionTable).Scan(&tableExists); err != nil {
		return nil, fmt.Errorf("migrate: check %s: %w", VersionTable, err)
	}
	if !tableExists {
		if err := store.CreateVersionTable(ctx, tx); err != nil {
			return nil, fmt.Errorf("migrate: create %s: %w", VersionTable, err)
		}
		if err := store.Insert(ctx, tx, database.InsertRequest{Version: 0}); err != nil {
			return nil, fmt.Errorf("migrate: record goose version 0: %w", err)
		}
	}

	var stamped []int64
	for _, version := range versions {
		existing, err := store.GetMigration(ctx, tx, version)
		if err != nil && !errors.Is(err, database.ErrVersionNotFound) {
			return nil, fmt.Errorf("migrate: read goose version %d: %w", version, err)
		}
		if existing != nil {
			continue
		}
		if err := store.Insert(ctx, tx, database.InsertRequest{Version: version}); err != nil {
			return nil, fmt.Errorf("migrate: stamp goose version %d: %w", version, err)
		}
		stamped = append(stamped, version)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("migrate: commit baseline stamp: %w", err)
	}
	return stamped, nil
}
