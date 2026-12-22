package workflow

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate"
)

const (
	defaultAdminDSN = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	testDBPrefix    = "lobe_native_workflow_test_"
)

var (
	adminConn   *pgx.Conn
	adminDSN    string
	testDBName  string
	testDSN     string
	testPool    *pgxpool.Pool
	testSQLDB   *sql.DB
	dbnameRegEx = regexp.MustCompile(`(?i)(\bdbname\s*=\s*)\S+`)
)

func TestMain(m *testing.M) {
	os.Exit(runTestMain(m))
}

func runTestMain(m *testing.M) (exitCode int) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	conn, dsn, err := connectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[workflow test] %v\n", err)
		return 1
	}
	adminConn, adminDSN = conn, dsn
	defer func() { _ = adminConn.Close(context.Background()) }()

	var version string
	var versionNum int
	if err := adminConn.QueryRow(ctx,
		"SELECT version(), current_setting('server_version_num')::int").Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[workflow test] query server version: %v\n", err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr, "[workflow test] PostgreSQL 17+ required, got %s\n", version)
		return 1
	}

	testDBName = fmt.Sprintf("%s%d_%d", testDBPrefix, os.Getpid(), time.Now().UnixNano())
	if _, err := adminConn.Exec(ctx,
		"CREATE DATABASE "+pgx.Identifier{testDBName}.Sanitize()+" TEMPLATE template0"); err != nil {
		fmt.Fprintf(os.Stderr, "[workflow test] create temporary database %s: %v\n", testDBName, err)
		return 1
	}
	fmt.Printf("[workflow test] created temporary database %s on %s\n", testDBName, sanitizeDSN(adminDSN))

	defer func() {
		if testSQLDB != nil {
			_ = testSQLDB.Close()
		}
		if testPool != nil {
			testPool.Close()
		}
		if err := dropDatabase(testDBName); err != nil {
			fmt.Fprintf(os.Stderr, "[workflow test] drop temporary database %s: %v\n", testDBName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[workflow test] dropped temporary database %s\n", testDBName)
		rows, err := adminConn.Query(context.Background(),
			"SELECT datname FROM pg_database WHERE left(datname, length($1)) = $1 ORDER BY 1", testDBPrefix)
		if err == nil {
			var leftovers []string
			for rows.Next() {
				var name string
				if rows.Scan(&name) == nil {
					leftovers = append(leftovers, name)
				}
			}
			rows.Close()
			if len(leftovers) > 0 {
				fmt.Fprintf(os.Stderr, "[workflow test] temporary databases left behind: %s\n",
					strings.Join(leftovers, ", "))
				exitCode = 1
			}
		}
	}()

	testDSN, err = replaceDatabaseName(adminDSN, testDBName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[workflow test] build test DSN: %v\n", err)
		return 1
	}
	testSQLDB, err = sql.Open("pgx", testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[workflow test] open database/sql: %v\n", err)
		return 1
	}
	testSQLDB.SetMaxOpenConns(8)
	testSQLDB.SetMaxIdleConns(2)
	migrateCtx, migrateCancel := context.WithTimeout(ctx, 5*time.Minute)
	if err := migrate.Up(migrateCtx, testSQLDB); err != nil {
		migrateCancel()
		fmt.Fprintf(os.Stderr, "[workflow test] apply Goose migrations: %v\n", err)
		return 1
	}
	migrateCancel()
	fmt.Printf("[workflow test] applied all Goose migrations to %s\n", testDBName)

	poolCfg, err := pgxpool.ParseConfig(testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[workflow test] parse DSN: %v\n", err)
		return 1
	}
	poolCfg.MaxConns = 20
	poolCfg.ConnConfig.RuntimeParams["application_name"] = "lobehub-native-workflow-test"
	testPool, err = pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[workflow test] open pool: %v\n", err)
		return 1
	}
	exitCode = m.Run()
	return exitCode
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
		if c, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
			return c, dsn, nil
		}
	}
	if pw := dockerPostgresPassword(ctx); pw != "" {
		dsn := withPassword(defaultAdminDSN, "postgres", pw)
		if c, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
			fmt.Printf("[workflow test] authenticated to lobe-postgres with its configured credentials\n")
			return c, dsn, nil
		}
	}
	return nil, "", fmt.Errorf("connect to PostgreSQL (%s): %w", sanitizeDSN(defaultAdminDSN), firstErr)
}

func dockerPostgresPassword(ctx context.Context) string {
	inspectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(inspectCtx, "docker", "inspect", "lobe-postgres",
		"--format", "{{range .Config.Env}}{{println .}}{{end}}").Output()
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
		return "", fmt.Errorf("empty DSN")
	}
	parsed, err := url.Parse(dsn)
	if err == nil && (parsed.Scheme == "postgres" || parsed.Scheme == "postgresql") {
		parsed.Path = "/" + dbName
		parsed.RawPath = ""
		return parsed.String(), nil
	}
	if dbnameRegEx.MatchString(dsn) {
		return dbnameRegEx.ReplaceAllString(dsn, "${1}"+dbName), nil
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

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func resetWorkflowTables(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, stmt := range []string{
		"TRUNCATE TABLE workflow_dead_letters RESTART IDENTITY CASCADE",
		"TRUNCATE TABLE workflow_cron_ticks",
		"TRUNCATE TABLE workflow_runs CASCADE",
		"TRUNCATE TABLE river_job RESTART IDENTITY",
		"TRUNCATE TABLE river_notification RESTART IDENTITY",
		"DELETE FROM river_queue",
		"DELETE FROM river_leader",
	} {
		if _, err := testPool.Exec(ctx, stmt); err != nil {
			t.Fatalf("reset workflow tables (%s): %v", stmt, err)
		}
	}
}
