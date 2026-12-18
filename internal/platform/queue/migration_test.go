package queue

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

func riverTables(ctx context.Context, t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public'
		  AND table_name LIKE 'river\_%'
		ORDER BY table_name`)
	if err != nil {
		t.Fatalf("list river tables: %v", err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan river table: %v", err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read river tables: %v", err)
	}
	return tables
}

func riverMigrationVersions(ctx context.Context, t *testing.T, pool *pgxpool.Pool) []int64 {
	t.Helper()
	rows, err := pool.Query(ctx, `
		SELECT version
		FROM river_migration
		WHERE line = 'main'
		ORDER BY version`)
	if err != nil {
		t.Fatalf("query river_migration: %v", err)
	}
	defer rows.Close()
	var versions []int64
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			t.Fatalf("scan river_migration version: %v", err)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read river_migration versions: %v", err)
	}
	return versions
}

func TestRiverMigrationMatchesOfficialMigrator(t *testing.T) {
	ctx := testContext(t)

	// The Goose migration stamps River's own bookkeeping table, so the
	// official migrator sees every version as applied and schedules no DDL.
	migrator, err := rivermigrate.New(riverpgxv5.New(testPool), nil)
	if err != nil {
		t.Fatalf("new official migrator: %v", err)
	}
	existing, err := migrator.ExistingVersions(ctx)
	if err != nil {
		t.Fatalf("existing versions: %v", err)
	}
	if len(existing) != 8 {
		t.Fatalf("official migrator existing versions = %d, want 8", len(existing))
	}
	for i, migration := range existing {
		if migration.Version != i+1 {
			t.Fatalf("existing version %d = %d, want %d", i, migration.Version, i+1)
		}
	}
	noop, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		t.Fatalf("official migrator up on goose-migrated schema: %v", err)
	}
	if len(noop.Versions) != 0 {
		t.Fatalf("official migrator applied %d migrations on top of 00020_river.sql, want 0", len(noop.Versions))
	}

	// Build a second database with only the official River migrator so the
	// exported DDL can be compared object for object.
	officialName := fmt.Sprintf("%s%d", testDBPrefix, time.Now().UnixNano())
	if _, err := adminConn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{officialName}.Sanitize()+" TEMPLATE template0"); err != nil {
		t.Fatalf("create official migration database: %v", err)
	}
	t.Cleanup(func() {
		if err := dropDatabase(officialName); err != nil {
			t.Errorf("drop official migration database %s: %v", officialName, err)
		}
	})
	officialDSN, err := replaceDatabaseName(adminDSN, officialName)
	if err != nil {
		t.Fatalf("build official DSN: %v", err)
	}
	officialPool, err := pgxpool.New(ctx, officialDSN)
	if err != nil {
		t.Fatalf("open official pool: %v", err)
	}
	t.Cleanup(officialPool.Close)

	officialMigrator, err := rivermigrate.New(riverpgxv5.New(officialPool), nil)
	if err != nil {
		t.Fatalf("new official migrator for reference database: %v", err)
	}
	applied, err := officialMigrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		t.Fatalf("official migrate reference database: %v", err)
	}
	if len(applied.Versions) != 8 {
		t.Fatalf("official migrator applied %d versions, want 8", len(applied.Versions))
	}
	for i, migration := range applied.Versions {
		if migration.Version != i+1 {
			t.Fatalf("applied version %d = %d, want %d", i, migration.Version, i+1)
		}
	}

	gooseCatalog, err := captureCatalog(ctx, testPool)
	if err != nil {
		t.Fatalf("catalog snapshot for goose database: %v", err)
	}
	officialCatalog, err := captureCatalog(ctx, officialPool)
	if err != nil {
		t.Fatalf("catalog snapshot for official database: %v", err)
	}
	compareCatalog(t, gooseCatalog, officialCatalog)

	gooseVersions := riverMigrationVersions(ctx, t, testPool)
	officialVersions := riverMigrationVersions(ctx, t, officialPool)
	if !reflect.DeepEqual(gooseVersions, officialVersions) {
		t.Fatalf("river_migration versions differ: goose=%v official=%v", gooseVersions, officialVersions)
	}
	t.Logf("[migration-equivalence] goose 00020_river.sql matches official River migrations 1..8: tables=%v, columns=%d, constraints=%d, indexes=%d, versions=%v",
		gooseCatalog.Relations, len(gooseCatalog.Columns), len(gooseCatalog.Constraints), len(gooseCatalog.Indexes), gooseVersions)
}

type catalogSnapshot struct {
	Relations   []string
	Columns     []string
	Constraints []string
	Indexes     []string
	EnumLabels  []string
	Functions   []string
}

func captureCatalog(ctx context.Context, pool *pgxpool.Pool) (catalogSnapshot, error) {
	var snapshot catalogSnapshot
	queries := []struct {
		name string
		sql  string
		dest *[]string
	}{
		{
			name: "relations",
			sql: `
				SELECT c.relname || '|' || c.relkind::text || '|' || c.relpersistence::text
				FROM pg_class c
				JOIN pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname = 'public' AND c.relname LIKE 'river\_%'
				ORDER BY c.relname, c.relkind`,
			dest: &snapshot.Relations,
		},
		{
			name: "columns",
			sql: `
				SELECT table_name || '|' || column_name || '|' || udt_name || '|' || is_nullable || '|' ||
				       COALESCE(column_default, '') || '|' || COALESCE(character_maximum_length, 0)
				FROM information_schema.columns
				WHERE table_schema = 'public' AND table_name LIKE 'river\_%'
				ORDER BY table_name, ordinal_position`,
			dest: &snapshot.Columns,
		},
		{
			name: "constraints",
			sql: `
				SELECT c.relname || '|' || con.conname || '|' || pg_get_constraintdef(con.oid)
				FROM pg_constraint con
				JOIN pg_class c ON c.oid = con.conrelid
				JOIN pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname = 'public' AND c.relname LIKE 'river\_%'
				ORDER BY c.relname, con.conname`,
			dest: &snapshot.Constraints,
		},
		{
			name: "indexes",
			sql: `
				SELECT idx.relname || '|' || pg_get_indexdef(i.indexrelid)
				FROM pg_index i
				JOIN pg_class idx ON idx.oid = i.indexrelid
				JOIN pg_class tbl ON tbl.oid = i.indrelid
				JOIN pg_namespace n ON n.oid = tbl.relnamespace
				WHERE n.nspname = 'public' AND tbl.relname LIKE 'river\_%'
				ORDER BY idx.relname`,
			dest: &snapshot.Indexes,
		},
		{
			name: "enum labels",
			sql: `
				SELECT e.enumlabel
				FROM pg_enum e
				JOIN pg_type t ON t.oid = e.enumtypid
				JOIN pg_namespace n ON n.oid = t.typnamespace
				WHERE n.nspname = 'public' AND t.typname = 'river_job_state'
				ORDER BY e.enumsortorder`,
			dest: &snapshot.EnumLabels,
		},
		{
			name: "functions",
			sql: `
				SELECT p.proname || '|' || pg_get_function_identity_arguments(p.oid) || '|' || pg_get_functiondef(p.oid)
				FROM pg_proc p
				JOIN pg_namespace n ON n.oid = p.pronamespace
				WHERE n.nspname = 'public' AND p.proname LIKE 'river\_%'
				ORDER BY p.proname, pg_get_function_identity_arguments(p.oid)`,
			dest: &snapshot.Functions,
		},
	}
	for _, query := range queries {
		rows, err := pool.Query(ctx, query.sql)
		if err != nil {
			return catalogSnapshot{}, fmt.Errorf("%s: %w", query.name, err)
		}
		for rows.Next() {
			var value string
			if err := rows.Scan(&value); err != nil {
				rows.Close()
				return catalogSnapshot{}, fmt.Errorf("scan %s: %w", query.name, err)
			}
			*query.dest = append(*query.dest, value)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return catalogSnapshot{}, fmt.Errorf("read %s: %w", query.name, err)
		}
		rows.Close()
	}
	return snapshot, nil
}

func compareCatalog(t *testing.T, goose, official catalogSnapshot) {
	t.Helper()
	fields := []struct {
		name     string
		goose    []string
		official []string
	}{
		{"relations", goose.Relations, official.Relations},
		{"columns", goose.Columns, official.Columns},
		{"constraints", goose.Constraints, official.Constraints},
		{"indexes", goose.Indexes, official.Indexes},
		{"enum labels", goose.EnumLabels, official.EnumLabels},
		{"functions", goose.Functions, official.Functions},
	}
	for _, field := range fields {
		if !reflect.DeepEqual(field.goose, field.official) {
			t.Errorf("%s differ between goose migration and official migrator:\n  goose:    %#v\n  official: %#v",
				field.name, field.goose, field.official)
		}
	}
}
