package queue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const (
	defaultAdminDSN   = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	testDBPrefix      = "lobe_native_queue_test_"
	baselineSchema    = "../../../db/schema.sql"
	riverMigrationSQL = "../../../db/migrations/00020_river.sql"
)

var (
	adminConn    *pgx.Conn
	adminDSN     string
	testDBName   string
	testDSN      string
	testPool     *pgxpool.Pool
	dbnameRegexp = regexp.MustCompile(`(?i)(\bdbname\s*=\s*)\S+`)
)

func TestMain(m *testing.M) {
	os.Exit(runTestMain(m))
}

func runTestMain(m *testing.M) (exitCode int) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	conn, dsn, err := connectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[queue test] %v\n", err)
		return 1
	}
	adminConn, adminDSN = conn, dsn
	defer func() { _ = adminConn.Close(context.Background()) }()

	var version string
	var versionNum int
	if err := adminConn.QueryRow(ctx,
		"SELECT version(), current_setting('server_version_num')::int").Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[queue test] query server version: %v\n", err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr, "[queue test] PostgreSQL 17+ required, got %s (server_version_num=%d)\n", version, versionNum)
		return 1
	}

	testDBName = fmt.Sprintf("%s%d", testDBPrefix, time.Now().UnixNano())
	if _, err := adminConn.Exec(ctx,
		"CREATE DATABASE "+pgx.Identifier{testDBName}.Sanitize()+" TEMPLATE template0"); err != nil {
		fmt.Fprintf(os.Stderr, "[queue test] create temporary database %s: %v\n", testDBName, err)
		return 1
	}
	fmt.Printf("[queue test] connected to %s\n", version)
	fmt.Printf("[queue test] created temporary database %s on %s\n", testDBName, sanitizeDSN(adminDSN))

	defer func() {
		if err := dropDatabase(testDBName); err != nil {
			fmt.Fprintf(os.Stderr, "[queue test] drop temporary database %s: %v\n", testDBName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[queue test] dropped temporary database %s\n", testDBName)
	}()

	testDSN, err = replaceDatabaseName(adminDSN, testDBName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[queue test] build test DSN: %v\n", err)
		return 1
	}

	poolCfg, err := pgxpool.ParseConfig(testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[queue test] parse test DSN: %v\n", err)
		return 1
	}
	poolCfg.MaxConns = 12
	poolCfg.ConnConfig.RuntimeParams["application_name"] = "lobehub-native-queue-test"
	testPool, err = pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[queue test] open test pool: %v\n", err)
		return 1
	}
	defer func() {
		if testPool != nil {
			testPool.Close()
		}
	}()

	if err := applyBaselineSchema(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "[queue test] apply baseline schema: %v\n", err)
		return 1
	}
	if err := applyRiverMigration(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "[queue test] apply River Goose migration: %v\n", err)
		return 1
	}

	exitCode = m.Run()
	return exitCode
}

func applyBaselineSchema(ctx context.Context) error {
	schema, err := os.ReadFile(baselineSchema)
	if err != nil {
		return fmt.Errorf("read %s: %w", baselineSchema, err)
	}
	// The pg_dump snapshot starts with set_config('search_path', '', false),
	// which would leave the pooled connection with an empty search_path for
	// later tests. Strip that session-level noise (the same cleanup the Go
	// migration chain applies to the baseline) and keep the default explicitly.
	schemaText := strings.ReplaceAll(
		string(schema),
		"SELECT pg_catalog.set_config('search_path', '', false);",
		"-- search_path left at default for platform tests",
	)
	schemaText += "\nRESET search_path;\n"

	start := time.Now()
	if _, err := testPool.Exec(ctx, schemaText); err != nil {
		return fmt.Errorf("exec %s: %w", baselineSchema, err)
	}
	fmt.Printf("[queue test] applied baseline schema %s (%d bytes) in %s\n",
		baselineSchema, len(schema), time.Since(start).Round(time.Millisecond))
	return nil
}

func applyRiverMigration(ctx context.Context) error {
	migration, err := os.ReadFile(riverMigrationSQL)
	if err != nil {
		return fmt.Errorf("read %s: %w", riverMigrationSQL, err)
	}
	sqlDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		return fmt.Errorf("open database/sql over pgx: %w", err)
	}
	defer func() { _ = sqlDB.Close() }()

	fsys := fstest.MapFS{"00020_river.sql": &fstest.MapFile{Data: migration}}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fsys)
	if err != nil {
		return fmt.Errorf("goose provider: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("goose up: %w", err)
	}
	versions := make([]int64, 0, len(results))
	for _, result := range results {
		versions = append(versions, result.Source.Version)
	}
	if len(versions) != 1 || versions[0] != 20 {
		return fmt.Errorf("expected goose to apply version 20, applied %v", versions)
	}
	fmt.Printf("[queue test] applied Goose migration %s: version %d (%s)\n",
		riverMigrationSQL, versions[0], results[0].Duration.Round(time.Millisecond))
	return nil
}

func connectAdmin(ctx context.Context) (*pgx.Conn, string, error) {
	if explicit := strings.TrimSpace(os.Getenv("LOBE_NATIVE_TEST_POSTGRES_DSN")); explicit != "" {
		conn, err := pgx.Connect(ctx, explicit)
		if err != nil {
			return nil, "", fmt.Errorf("connect to PostgreSQL (%s): %w", sanitizeDSN(explicit), err)
		}
		return conn, explicit, nil
	}

	conn, err := pgx.Connect(ctx, defaultAdminDSN)
	if err == nil {
		return conn, defaultAdminDSN, nil
	}
	firstErr := err

	if pw := os.Getenv("POSTGRES_PASSWORD"); pw != "" {
		dsn := withPassword(defaultAdminDSN, "postgres", pw)
		if conn, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
			return conn, dsn, nil
		}
	}

	// The local integration database container publishes 5432 through Docker,
	// so the host sees a bridge-network peer rather than its 127.0.0.1 trust
	// rule. Read the container secret without ever printing it.
	if pw := dockerPostgresPassword(ctx); pw != "" {
		dsn := withPassword(defaultAdminDSN, "postgres", pw)
		if conn, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
			fmt.Printf("[queue test] authenticated to lobe-postgres with its configured credentials\n")
			return conn, dsn, nil
		}
	}

	return nil, "", fmt.Errorf("connect to PostgreSQL (%s): %w", sanitizeDSN(defaultAdminDSN), firstErr)
}

func dockerPostgresPassword(ctx context.Context) string {
	inspectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(inspectCtx, "docker", "inspect", "lobe-postgres",
		"--format", "{{range .Config.Env}}{{println .}}{{end}}")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if value, ok := strings.CutPrefix(line, "POSTGRES_PASSWORD="); ok && value != "" {
			return value
		}
	}
	return ""
}

func withPassword(base, user, pw string) string {
	parsed, err := url.Parse(base)
	if err != nil {
		return base
	}
	parsed.User = url.UserPassword(user, pw)
	return parsed.String()
}

func dropDatabase(dbName string) error {
	if !strings.HasPrefix(dbName, testDBPrefix) {
		return fmt.Errorf("refusing to drop non-test database %q", dbName)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := adminConn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{dbName}.Sanitize()+" WITH (FORCE)")
	return err
}

func replaceDatabaseName(dsn, dbName string) (string, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return "", errors.New("empty DSN")
	}
	parsed, err := url.Parse(dsn)
	if err == nil && (parsed.Scheme == "postgres" || parsed.Scheme == "postgresql") {
		parsed.Path = "/" + dbName
		parsed.RawPath = ""
		return parsed.String(), nil
	}
	if dbnameRegexp.MatchString(dsn) {
		return dbnameRegexp.ReplaceAllString(dsn, "${1}"+dbName), nil
	}
	return dsn + " dbname=" + dbName, nil
}

func sanitizeDSN(dsn string) string {
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Scheme == "" {
		return "<keyword/value DSN>"
	}
	if parsed.User != nil {
		parsed.User = url.User(parsed.User.Username())
	}
	return parsed.String()
}

// resetRiver clears River state between tests sharing the temporary database.
func resetRiver(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	statements := []string{
		"TRUNCATE TABLE river_job RESTART IDENTITY",
		"TRUNCATE TABLE river_notification RESTART IDENTITY",
		"DELETE FROM river_queue",
		"DELETE FROM river_leader",
	}
	for _, statement := range statements {
		if _, err := testPool.Exec(ctx, statement); err != nil {
			t.Fatalf("reset River state (%s): %v", statement, err)
		}
	}
}

func resetOutbox(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := testPool.Exec(ctx, "TRUNCATE TABLE fts_search_sync_outbox"); err != nil {
		t.Fatalf("reset outbox: %v", err)
	}
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	return ctx
}
