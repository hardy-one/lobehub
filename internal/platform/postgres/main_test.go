package postgres_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
)

const (
	defaultAdminDSN = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	testDBPrefix    = "lobe_native_test_postgres_"
)

var (
	testDBName string
	testDSN    string
	testPool   *postgres.Pool
)

var dbnamePattern = regexp.MustCompile(`(?i)(\bdbname\s*=\s*)\S+`)

func TestMain(m *testing.M) {
	os.Exit(runTestMain(m))
}

func runTestMain(m *testing.M) (exitCode int) {
	ctx := context.Background()

	adminConn, adminDSN, err := connectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[postgres test] %v\n", err)
		return 1
	}
	defer adminConn.Close(ctx)

	var version string
	var versionNum int
	if err := adminConn.QueryRow(ctx,
		"SELECT version(), current_setting('server_version_num')::int").Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[postgres test] query server version: %v\n", err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr, "[postgres test] PostgreSQL 17+ required, got %s (server_version_num=%d)\n", version, versionNum)
		return 1
	}

	testDBName = fmt.Sprintf("%s%d_%d", testDBPrefix, os.Getpid(), time.Now().UnixNano())
	if _, err := adminConn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{testDBName}.Sanitize()); err != nil {
		fmt.Fprintf(os.Stderr, "[postgres test] create temporary database %s: %v\n", testDBName, err)
		return 1
	}
	fmt.Printf("[postgres test] created temporary database %s on %s\n", testDBName, version)

	defer func() {
		if err := dropDatabase(adminConn, testDBName); err != nil {
			fmt.Fprintf(os.Stderr, "[postgres test] drop temporary database %s: %v\n", testDBName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[postgres test] dropped temporary database %s\n", testDBName)
	}()

	testDSN, err = replaceDatabaseName(adminDSN, testDBName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[postgres test] build test DSN: %v\n", err)
		return 1
	}

	testPool, err = postgres.NewPool(ctx, postgres.Config{
		DSN:             testDSN,
		MaxConns:        8,
		MinConns:        1,
		ApplicationName: "lobehub-native-postgres-test",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[postgres test] open test pool: %v\n", err)
		return 1
	}
	defer testPool.Close()

	if err := createFixtures(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "[postgres test] create fixtures: %v\n", err)
		return 1
	}

	exitCode = m.Run()
	return exitCode
}

func connectAdmin(ctx context.Context) (*pgx.Conn, string, error) {
	if explicit := strings.TrimSpace(os.Getenv("LOBE_NATIVE_TEST_POSTGRES_DSN")); explicit != "" {
		conn, err := pgx.Connect(ctx, explicit)
		if err != nil {
			return nil, "", fmt.Errorf("connect to PostgreSQL (%s): %w", describeDSN(explicit), err)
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

	// Local integration database: the container publishes 5432 through Docker,
	// so the host connection arrives from the bridge network and does not match
	// the container's 127.0.0.1 trust rule. Use its configured secret without
	// ever printing it.
	if pw := dockerPostgresPassword(ctx); pw != "" {
		dsn := withPassword(defaultAdminDSN, "postgres", pw)
		conn, retryErr := pgx.Connect(ctx, dsn)
		if retryErr == nil {
			fmt.Printf("[postgres test] authenticated to lobe-postgres with its configured credentials\n")
			return conn, dsn, nil
		}
	}

	return nil, "", fmt.Errorf("connect to PostgreSQL (%s): %w", describeDSN(defaultAdminDSN), firstErr)
}

func withPassword(base, user, pw string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	u.User = url.UserPassword(user, pw)
	return u.String()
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

func dropDatabase(adminConn *pgx.Conn, dbName string) error {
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
	u, err := url.Parse(dsn)
	if err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		u.Path = "/" + dbName
		u.RawPath = ""
		return u.String(), nil
	}
	if dbnamePattern.MatchString(dsn) {
		return dbnamePattern.ReplaceAllString(dsn, "${1}"+dbName), nil
	}
	return dsn + " dbname=" + dbName, nil
}

func describeDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		return "<keyword/value DSN>"
	}
	if u.User != nil {
		u.User = url.User(u.User.Username())
	}
	return u.String()
}

func createFixtures(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE workspaces (id text PRIMARY KEY)`,
		`CREATE TABLE workspace_members (
			workspace_id text NOT NULL,
			user_id text NOT NULL,
			deleted_at timestamptz,
			PRIMARY KEY (workspace_id, user_id)
		)`,
		`CREATE TABLE fixture_items (
			id text PRIMARY KEY,
			workspace_id text,
			user_id text NOT NULL,
			visibility text,
			is_deleted boolean
		)`,
		`CREATE TABLE tx_probe (
			id text PRIMARY KEY
		)`,
	}
	for _, stmt := range statements {
		if _, err := testPool.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("%v (statement: %s)", err, strings.Join(strings.Fields(stmt), " "))
		}
	}
	return nil
}

func resetFixtures(t *testing.T) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(),
		"TRUNCATE tx_probe, fixture_items, workspace_members, workspaces"); err != nil {
		t.Fatalf("truncate fixtures: %v", err)
	}
}
