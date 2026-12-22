package migrate_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate"
)

const (
	baselinePublicTables                    = 266
	baselineHardyTables                     = 2
	riverMigrationVersion             int64 = 20
	workspaceAuditMigrationVersion    int64 = 21
	workflowSchedulerMigrationVersion int64 = 22
	agentRuntimeMigrationVersion      int64 = 23
	riverTableCount                         = 5
	workflowTableCount                      = 3
	agentRuntimeTableCount                  = 3
	expectedPublicTables                    = baselinePublicTables + riverTableCount + workflowTableCount + agentRuntimeTableCount
	expectedHardyTables                     = baselineHardyTables
)

// expectedMigrationVersions is the full migration chain: the squashed baseline
// versions plus later Goose migrations (00020 River queue, 00021 workspace
// audit append-only trigger, 00022 workflow scheduler state, 00023 agent
// runtime execution state).
func expectedMigrationVersions() []int64 {
	versions := slices.Clone(migrate.BaselineVersions)
	return append(versions,
		riverMigrationVersion,
		workspaceAuditMigrationVersion,
		workflowSchedulerMigrationVersion,
		agentRuntimeMigrationVersion,
	)
}

// TRASH_AWARE_TABLES from packages/database/src/utils/workspace.ts (24 tables).
var trashAwareTables = []string{
	"agent_cron_jobs",
	"agent_skills",
	"agents",
	"channel_threads",
	"channels",
	"chat_groups",
	"dashboards",
	"documents",
	"files",
	"generation_batches",
	"generation_topics",
	"generations",
	"goals",
	"knowledge_bases",
	"messages",
	"metrics",
	"projects",
	"session_groups",
	"tasks",
	"threads",
	"topics",
	"user_memories",
	"widgets",
	"works",
}

func testContext(t *testing.T, timeout time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	return ctx
}

func TestUpFreshDatabase(t *testing.T) {
	ctx := testContext(t, 5*time.Minute)
	dsn := newTestDatabase(t, "fresh")
	db := openSQL(t, dsn)

	if err := migrate.Up(ctx, db); err != nil {
		t.Fatalf("first Up on empty database: %v", err)
	}

	publicCount, hardyCount := businessTableCounts(t, ctx, db)
	if publicCount != expectedPublicTables || hardyCount != expectedHardyTables {
		t.Fatalf("business tables = public %d / hardy %d, want %d / %d (%d total)",
			publicCount, hardyCount, expectedPublicTables, expectedHardyTables, expectedPublicTables+expectedHardyTables)
	}
	assertTrashAwareColumns(t, ctx, db)
	assertGooseVersions(t, ctx, db)
	assertExtensionState(t, ctx, db)
	assertWorkspaceAuditAppendOnly(t, ctx, db)

	before := snapshotRelations(t, ctx, db)
	gooseRowsBefore := countRows(t, ctx, db, "goose_db_version")

	if err := migrate.Up(ctx, db); err != nil {
		t.Fatalf("second Up on migrated database (must be a no-op): %v", err)
	}
	if after := snapshotRelations(t, ctx, db); !maps.Equal(before, after) {
		t.Fatalf("second Up changed relations:\n before=%v\n after=%v", before, after)
	}
	if got := countRows(t, ctx, db, "goose_db_version"); got != gooseRowsBefore {
		t.Fatalf("goose_db_version rows after second Up = %d, want %d", got, gooseRowsBefore)
	}
	assertGooseVersions(t, ctx, db)

	res, err := migrate.UpWithOptions(ctx, db, migrate.Options{})
	if err != nil {
		t.Fatalf("UpWithOptions no-op: %v", err)
	}
	if res.LegacyBridge || len(res.Stamped) != 0 || len(res.Applied) != 0 {
		t.Fatalf("UpWithOptions no-op result = %+v, want zero result", res)
	}

	res, err = migrate.UpWithOptions(ctx, db, migrate.Options{LegacyBridge: migrate.LegacyBridgeDisabled})
	if err != nil {
		t.Fatalf("UpWithOptions with LegacyBridgeDisabled on migrated database: %v", err)
	}
	if len(res.Applied) != 0 {
		t.Fatalf("LegacyBridgeDisabled applied %v on an up-to-date database, want none", res.Applied)
	}

	t.Logf("fresh database: %d public + %d hardy business tables, goose versions %v applied, repeat Up was a no-op",
		publicCount, hardyCount, expectedMigrationVersions())
}

func TestUpLegacyDrizzleBridge(t *testing.T) {
	ctx := testContext(t, 15*time.Minute)
	dsn := newTestDatabase(t, "legacy")
	pg := connectPGX(t, ctx, dsn)

	upstreamExp := readLegacyExpectation(t, "packages/database/migrations")
	forkExp := readLegacyExpectation(t, "packages/database/migrations-fork")
	t.Logf("pinned Drizzle chains: upstream %d records (latest hash %s), fork %d records (latest hash %s)",
		upstreamExp.count, upstreamExp.lastHash, forkExp.count, forkExp.lastHash)

	applyLegacyChain(t, ctx, dsn, "packages/database/migrations", "__drizzle_migrations")
	applyLegacyChain(t, ctx, dsn, "packages/database/migrations-fork", "__lobehub_fork_migrations")

	if got := queryInt(t, ctx, pg, `SELECT count(*) FROM drizzle."__drizzle_migrations"`); got != upstreamExp.count {
		t.Fatalf("legacy upstream records = %d, want %d", got, upstreamExp.count)
	}
	if got := queryInt(t, ctx, pg, `SELECT count(*) FROM drizzle."__lobehub_fork_migrations"`); got != forkExp.count {
		t.Fatalf("legacy fork records = %d, want %d", got, forkExp.count)
	}

	db := openSQL(t, dsn)
	before := snapshotRelations(t, ctx, db)
	if len(before) == 0 {
		t.Fatal("legacy database has no relations before bridge; simulation did not apply the Drizzle chains")
	}

	res, err := migrate.UpWithOptions(ctx, db, migrate.Options{})
	if err != nil {
		t.Fatalf("UpWithOptions on legacy Drizzle database: %v", err)
	}
	if !res.LegacyBridge {
		t.Fatalf("LegacyBridge = false, want true (baseline must be stamped, not replayed)")
	}
	if !slices.Equal(res.Stamped, migrate.BaselineVersions) {
		t.Fatalf("Stamped = %v, want %v", res.Stamped, migrate.BaselineVersions)
	}
	wantApplied := []int64{riverMigrationVersion, workspaceAuditMigrationVersion, workflowSchedulerMigrationVersion, agentRuntimeMigrationVersion}
	if !slices.Equal(res.Applied, wantApplied) {
		t.Fatalf("Applied = %v, want %v (baseline is stamped, pending post-baseline migrations apply)",
			res.Applied, wantApplied)
	}

	publicCount, hardyCount := businessTableCounts(t, ctx, db)
	if publicCount != expectedPublicTables || hardyCount != expectedHardyTables {
		t.Fatalf("business tables after bridge = public %d / hardy %d, want %d / %d",
			publicCount, hardyCount, expectedPublicTables, expectedHardyTables)
	}
	assertWorkspaceAuditAppendOnly(t, ctx, db)
	assertTrashAwareColumns(t, ctx, db)
	assertGooseVersions(t, ctx, db)
	assertExtensionState(t, ctx, db)

	after := snapshotRelations(t, ctx, db)
	assertBridgePreservedBaselineRelations(t, before, after)

	if got := queryInt(t, ctx, pg, `SELECT count(*) FROM drizzle."__drizzle_migrations"`); got != upstreamExp.count {
		t.Fatalf("upstream Drizzle records after bridge = %d, want %d", got, upstreamExp.count)
	}
	if got := queryInt(t, ctx, pg, `SELECT count(*) FROM drizzle."__lobehub_fork_migrations"`); got != forkExp.count {
		t.Fatalf("fork Drizzle records after bridge = %d, want %d", got, forkExp.count)
	}

	gooseRows := countRows(t, ctx, db, "goose_db_version")
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatalf("Up after bridge (must be a no-op): %v", err)
	}
	if got := countRows(t, ctx, db, "goose_db_version"); got != gooseRows {
		t.Fatalf("goose_db_version rows after post-bridge Up = %d, want %d (idempotent)", got, gooseRows)
	}
	if publicCount != expectedPublicTables || hardyCount != expectedHardyTables {
		t.Fatalf("business tables after post-bridge Up = public %d / hardy %d, want %d / %d",
			publicCount, hardyCount, expectedPublicTables, expectedHardyTables)
	}

	t.Logf("legacy database bridged: %d existing relations kept identical (same OIDs), goose versions %v stamped/applied, %d public + %d hardy tables intact",
		len(before), expectedMigrationVersions(), publicCount, hardyCount)
}

func TestLegacyDrizzleBridgeRejectsIncompleteHistory(t *testing.T) {
	upstreamExp := readLegacyExpectation(t, "packages/database/migrations")
	forkExp := readLegacyExpectation(t, "packages/database/migrations-fork")

	const (
		upstreamTable = "__drizzle_migrations"
		forkTable     = "__lobehub_fork_migrations"
	)

	cases := []struct {
		name        string
		seed        func(t *testing.T, ctx context.Context, pg *pgx.Conn)
		wantContain string
	}{
		{
			name: "missing fork record table",
			seed: func(t *testing.T, ctx context.Context, pg *pgx.Conn) {
				seedDrizzleRecords(t, ctx, pg, upstreamTable, upstreamExp.count, upstreamExp.lastHash, 0)
			},
			wantContain: "__lobehub_fork_migrations",
		},
		{
			name: "missing upstream record table",
			seed: func(t *testing.T, ctx context.Context, pg *pgx.Conn) {
				seedDrizzleRecords(t, ctx, pg, forkTable, forkExp.count, forkExp.lastHash, 0)
			},
			wantContain: "__drizzle_migrations",
		},
		{
			name: "both record tables empty",
			seed: func(t *testing.T, ctx context.Context, pg *pgx.Conn) {
				seedDrizzleRecords(t, ctx, pg, upstreamTable, 0, "", 0)
				seedDrizzleRecords(t, ctx, pg, forkTable, 0, "", 0)
			},
			wantContain: fmt.Sprintf("has 0 records, expected %d", upstreamExp.count),
		},
		{
			name: "upstream record count short",
			seed: func(t *testing.T, ctx context.Context, pg *pgx.Conn) {
				seedDrizzleRecords(t, ctx, pg, upstreamTable, upstreamExp.count-1, upstreamExp.lastHash, 0)
				seedDrizzleRecords(t, ctx, pg, forkTable, forkExp.count, forkExp.lastHash, 0)
			},
			wantContain: fmt.Sprintf("has %d records, expected %d", upstreamExp.count-1, upstreamExp.count),
		},
		{
			name: "fork record count short",
			seed: func(t *testing.T, ctx context.Context, pg *pgx.Conn) {
				seedDrizzleRecords(t, ctx, pg, upstreamTable, upstreamExp.count, upstreamExp.lastHash, 0)
				seedDrizzleRecords(t, ctx, pg, forkTable, forkExp.count-1, forkExp.lastHash, 0)
			},
			wantContain: fmt.Sprintf("has %d records, expected %d", forkExp.count-1, forkExp.count),
		},
		{
			name: "upstream record with blank hash",
			seed: func(t *testing.T, ctx context.Context, pg *pgx.Conn) {
				seedDrizzleRecords(t, ctx, pg, upstreamTable, upstreamExp.count, upstreamExp.lastHash, 7)
				seedDrizzleRecords(t, ctx, pg, forkTable, forkExp.count, forkExp.lastHash, 0)
			},
			wantContain: "without a hash",
		},
		{
			name: "upstream latest hash mismatch",
			seed: func(t *testing.T, ctx context.Context, pg *pgx.Conn) {
				seedDrizzleRecords(t, ctx, pg, upstreamTable, upstreamExp.count, strings.Repeat("0", 64), 0)
				seedDrizzleRecords(t, ctx, pg, forkTable, forkExp.count, forkExp.lastHash, 0)
			},
			wantContain: "latest hash",
		},
		{
			name: "fork latest hash mismatch",
			seed: func(t *testing.T, ctx context.Context, pg *pgx.Conn) {
				seedDrizzleRecords(t, ctx, pg, upstreamTable, upstreamExp.count, upstreamExp.lastHash, 0)
				seedDrizzleRecords(t, ctx, pg, forkTable, forkExp.count, strings.Repeat("f", 64), 0)
			},
			wantContain: "latest hash",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := testContext(t, 2*time.Minute)
			dsn := newTestDatabase(t, "reject_"+strings.ReplaceAll(tc.name, " ", "_"))
			pg := connectPGX(t, ctx, dsn)
			tc.seed(t, ctx, pg)

			db := openSQL(t, dsn)
			_, err := migrate.UpWithOptions(ctx, db, migrate.Options{})
			if err == nil {
				t.Fatal("UpWithOptions accepted an incomplete legacy history, want rejection")
			}
			if !errors.Is(err, migrate.ErrLegacyBridge) {
				t.Fatalf("error %v does not wrap migrate.ErrLegacyBridge", err)
			}
			if !strings.Contains(err.Error(), tc.wantContain) {
				t.Fatalf("error %q does not mention %q", err.Error(), tc.wantContain)
			}

			var gooseTableExists bool
			if scanErr := db.QueryRowContext(ctx,
				"SELECT to_regclass('goose_db_version') IS NOT NULL").Scan(&gooseTableExists); scanErr != nil {
				t.Fatalf("check goose_db_version: %v", scanErr)
			}
			if gooseTableExists {
				t.Fatal("goose_db_version exists after rejection; the legacy database must not be stamped")
			}
			var publicTables int
			if scanErr := db.QueryRowContext(ctx,
				`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`,
			).Scan(&publicTables); scanErr != nil {
				t.Fatalf("count public tables: %v", scanErr)
			}
			if publicTables != 0 {
				t.Fatalf("public tables = %d after rejection, want 0 (no DDL may run before validation passes)", publicTables)
			}
			t.Logf("rejected as expected: %v", err)
		})
	}
}

func TestLegacyBridgeRequiredRejectsFreshDatabase(t *testing.T) {
	ctx := testContext(t, time.Minute)
	dsn := newTestDatabase(t, "required")
	db := openSQL(t, dsn)

	_, err := migrate.UpWithOptions(ctx, db, migrate.Options{LegacyBridge: migrate.LegacyBridgeRequired})
	if err == nil || !errors.Is(err, migrate.ErrLegacyBridge) {
		t.Fatalf("error = %v, want one wrapping migrate.ErrLegacyBridge", err)
	}
	var gooseTableExists bool
	if scanErr := db.QueryRowContext(ctx,
		"SELECT to_regclass('goose_db_version') IS NOT NULL").Scan(&gooseTableExists); scanErr != nil {
		t.Fatalf("check goose_db_version: %v", scanErr)
	}
	if gooseTableExists {
		t.Fatal("goose_db_version exists after LegacyBridgeRequired rejection")
	}
	var publicTables int
	if scanErr := db.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`,
	).Scan(&publicTables); scanErr != nil {
		t.Fatalf("count public tables: %v", scanErr)
	}
	if publicTables != 0 {
		t.Fatalf("public tables = %d after rejection, want 0", publicTables)
	}
	t.Logf("required mode on fresh database rejected as expected: %v", err)
}

func businessTableCounts(t *testing.T, ctx context.Context, db *sql.DB) (publicCount, hardyCount int) {
	t.Helper()
	query := `SELECT count(*) FILTER (WHERE table_schema = 'public'),
       count(*) FILTER (WHERE table_schema = 'hardy')
FROM information_schema.tables
WHERE table_type = 'BASE TABLE'
  AND ((table_schema = 'public' AND table_name <> 'goose_db_version') OR table_schema = 'hardy')`
	if err := db.QueryRowContext(ctx, query).Scan(&publicCount, &hardyCount); err != nil {
		t.Fatalf("count business tables: %v", err)
	}
	return publicCount, hardyCount
}

func assertTrashAwareColumns(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
SELECT table_name, data_type, is_nullable, coalesce(column_default, '')
FROM information_schema.columns
WHERE table_schema = 'public' AND column_name = 'is_deleted'`)
	if err != nil {
		t.Fatalf("query is_deleted columns: %v", err)
	}
	defer rows.Close()

	type col struct {
		dataType   string
		nullable   string
		hasDefault bool
	}
	found := map[string]col{}
	for rows.Next() {
		var (
			table, dataType, nullable, defaultValue string
		)
		if err := rows.Scan(&table, &dataType, &nullable, &defaultValue); err != nil {
			t.Fatalf("scan is_deleted column: %v", err)
		}
		found[table] = col{dataType: dataType, nullable: nullable, hasDefault: defaultValue != ""}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate is_deleted columns: %v", err)
	}

	if len(found) != len(trashAwareTables) {
		t.Fatalf("tables with is_deleted = %d, want %d", len(found), len(trashAwareTables))
	}
	for _, table := range trashAwareTables {
		column, ok := found[table]
		if !ok {
			t.Errorf("trash-aware table %s has no is_deleted column", table)
			continue
		}
		if column.dataType != "boolean" || column.nullable != "YES" || column.hasDefault {
			t.Errorf("%s.is_deleted = %s nullable=%s hasDefault=%v, want boolean nullable with no default",
				table, column.dataType, column.nullable, column.hasDefault)
		}
	}
}

func assertGooseVersions(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	rows, err := db.QueryContext(ctx,
		"SELECT version_id, is_applied FROM goose_db_version WHERE version_id > 0 ORDER BY version_id")
	if err != nil {
		t.Fatalf("query goose_db_version: %v", err)
	}
	defer rows.Close()

	var versions []int64
	for rows.Next() {
		var (
			version   int64
			isApplied bool
		)
		if err := rows.Scan(&version, &isApplied); err != nil {
			t.Fatalf("scan goose_db_version: %v", err)
		}
		if !isApplied {
			t.Errorf("goose version %d is recorded as not applied", version)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate goose_db_version: %v", err)
	}
	expected := expectedMigrationVersions()
	if !slices.Equal(versions, expected) {
		t.Fatalf("goose applied versions = %v, want %v", versions, expected)
	}
	if got := countRows(t, ctx, db, "goose_db_version"); got != len(expected)+1 {
		t.Fatalf("goose_db_version rows = %d, want %d (version 0 plus every applied migration)",
			got, len(expected)+1)
	}
}

func assertWorkspaceAuditAppendOnly(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	var triggerCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM pg_trigger t
		INNER JOIN pg_class c ON c.oid = t.tgrelid
		WHERE c.relname = 'workspace_audit_logs'
			AND t.tgname = 'workspace_audit_logs_append_only'
			AND NOT t.tgisinternal`).Scan(&triggerCount); err != nil {
		t.Fatalf("query workspace audit append-only trigger: %v", err)
	}
	if triggerCount != 1 {
		t.Fatalf("workspace_audit_logs_append_only trigger count = %d, want 1", triggerCount)
	}
}

func assertExtensionState(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	var vectorInstalled bool
	if err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vector')").Scan(&vectorInstalled); err != nil {
		t.Fatalf("check vector extension: %v", err)
	}
	if !vectorInstalled {
		t.Fatal("vector extension is not installed after baseline")
	}

	var pgSearchAvailable bool
	if err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'pg_search')").Scan(&pgSearchAvailable); err != nil {
		t.Fatalf("check pg_search availability: %v", err)
	}
	var pgSearchInstalled bool
	if err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search')").Scan(&pgSearchInstalled); err != nil {
		t.Fatalf("check pg_search extension: %v", err)
	}
	var bm25Indexes int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM pg_indexes WHERE schemaname = 'public' AND indexdef LIKE 'CREATE INDEX %USING bm25 %'`,
	).Scan(&bm25Indexes); err != nil {
		t.Fatalf("count bm25 indexes: %v", err)
	}

	switch {
	case pgSearchAvailable:
		if !pgSearchInstalled {
			t.Error("pg_search is available but was not installed by the baseline")
		}
		if bm25Indexes != 15 {
			t.Errorf("bm25 indexes = %d, want 15 with pg_search installed", bm25Indexes)
		}
	case pgSearchInstalled:
		if bm25Indexes != 15 {
			t.Errorf("bm25 indexes = %d, want 15 with pg_search installed", bm25Indexes)
		}
	default:
		if bm25Indexes != 0 {
			t.Errorf("bm25 indexes = %d, want 0 without pg_search", bm25Indexes)
		}
	}
}

func countRows(t *testing.T, ctx context.Context, db *sql.DB, table string) int {
	t.Helper()
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil {
		t.Fatalf("count rows in %s: %v", table, err)
	}
	return count
}

func queryInt(t *testing.T, ctx context.Context, conn *pgx.Conn, query string, args ...any) int {
	t.Helper()
	var value int64
	if err := conn.QueryRow(ctx, query, args...).Scan(&value); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return int(value)
}

// snapshotRelations captures OIDs for every relation in public + hardy except
// goose bookkeeping. Equal snapshots prove the bridge/stamp path did not
// recreate any object.
func snapshotRelations(t *testing.T, ctx context.Context, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
SELECT n.nspname || '.' || c.relname, c.relkind::text, c.oid::text
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname IN ('public', 'hardy')
  AND c.relkind IN ('r', 'i', 'S', 'p', 'v', 'm')
  AND c.relname NOT LIKE 'goose_db_version%'`)
	if err != nil {
		t.Fatalf("snapshot relations: %v", err)
	}
	defer rows.Close()

	snapshot := map[string]string{}
	for rows.Next() {
		var (
			name, kind, oid string
		)
		if err := rows.Scan(&name, &kind, &oid); err != nil {
			t.Fatalf("scan relation: %v", err)
		}
		snapshot[name] = kind + ":" + oid
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate relations: %v", err)
	}
	return snapshot
}

// assertBridgePreservedBaselineRelations proves the legacy bridge kept every
// pre-existing relation (same OID) and only added objects from the River
// migration (00020) that runs after the baseline versions are stamped.
func assertBridgePreservedBaselineRelations(t *testing.T, before, after map[string]string) {
	t.Helper()
	for name, oid := range before {
		afterOID, ok := after[name]
		if !ok {
			t.Errorf("bridge removed existing relation %s (%s)", name, oid)
			continue
		}
		if afterOID != oid {
			t.Errorf("bridge recreated existing relation %s (%s -> %s)", name, oid, afterOID)
		}
	}
	for name := range after {
		if _, ok := before[name]; ok {
			continue
		}
		if !strings.HasPrefix(name, "public.river_") &&
			!strings.HasPrefix(name, "public.workflow_") &&
			!strings.HasPrefix(name, "public.operation_") {
			t.Errorf("bridge added unexpected non-River/non-workflow/non-agent-runtime relation %s", name)
		}
	}
}

func relationDiff(before, after map[string]string) string {
	var diffs []string
	for name, oid := range before {
		if afterOID, ok := after[name]; !ok {
			diffs = append(diffs, fmt.Sprintf("removed %s (%s)", name, oid))
		} else if afterOID != oid {
			diffs = append(diffs, fmt.Sprintf("recreated %s (%s -> %s)", name, oid, afterOID))
		}
	}
	for name, oid := range after {
		if _, ok := before[name]; !ok {
			diffs = append(diffs, fmt.Sprintf("added %s (%s)", name, oid))
		}
	}
	slices.Sort(diffs)
	if len(diffs) > 10 {
		diffs = append(diffs[:10], fmt.Sprintf("... %d more", len(diffs)-10))
	}
	return strings.Join(diffs, "; ")
}

// seedDrizzleRecords builds a synthetic legacy Drizzle record table. Used only
// for rejection cases: validation must fail before any DDL or stamping.
func seedDrizzleRecords(t *testing.T, ctx context.Context, pg *pgx.Conn, table string, count int, lastHash string, blankHashID int) {
	t.Helper()
	if _, err := pg.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS drizzle"); err != nil {
		t.Fatalf("create drizzle schema: %v", err)
	}
	quoted := pgx.Identifier{table}.Sanitize()
	if _, err := pg.Exec(ctx, fmt.Sprintf(
		"CREATE TABLE IF NOT EXISTS drizzle.%s (id serial PRIMARY KEY, hash text NOT NULL, created_at bigint)", quoted)); err != nil {
		t.Fatalf("create drizzle.%s: %v", table, err)
	}
	if count > 0 {
		if _, err := pg.Exec(ctx, fmt.Sprintf(
			"INSERT INTO drizzle.%s (hash, created_at) SELECT 'seed-' || g, g FROM generate_series(1, $1) g", quoted), count); err != nil {
			t.Fatalf("seed drizzle.%s rows: %v", table, err)
		}
		if lastHash != "" {
			if _, err := pg.Exec(ctx, fmt.Sprintf(
				"UPDATE drizzle.%s SET hash = $1 WHERE id = (SELECT max(id) FROM drizzle.%s)", quoted, quoted), lastHash); err != nil {
				t.Fatalf("set latest hash on drizzle.%s: %v", table, err)
			}
		}
	}
	if blankHashID > 0 {
		if _, err := pg.Exec(ctx, fmt.Sprintf(
			"UPDATE drizzle.%s SET hash = '' WHERE id = $1", quoted), blankHashID); err != nil {
			t.Fatalf("blank hash on drizzle.%s: %v", table, err)
		}
	}
}
