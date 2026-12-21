package store_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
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
	defaultAdminDSN         = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	storeTestDBPrefix       = "lobe_native_model_tracing_store_"
	storeTestDBTimeout      = 60 * time.Second
	storeTestMigrateTimeout = 5 * time.Minute
)

var (
	storeAdminConn     *pgx.Conn
	storeAdminDSN      string
	storeTestRunPrefix string
	storeTestDBName    string
	storeTestPool      *pgxpool.Pool
	storeTestSQLDB     *sql.DB
	dbnamePattern      = regexp.MustCompile(`(?i)(\bdbname\s*=\s*)\S+`)
)

func TestMain(m *testing.M) {
	os.Exit(runStoreTestMain(m))
}

func runStoreTestMain(m *testing.M) (exitCode int) {
	ctx := context.Background()

	conn, dsn, err := storeConnectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[tracing store test] %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close(context.Background()) }()
	storeAdminConn, storeAdminDSN = conn, dsn

	var version string
	var versionNum int
	if err := conn.QueryRow(ctx,
		"SELECT version(), current_setting('server_version_num')::int").Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[tracing store test] query server version: %v\n", err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr, "[tracing store test] PostgreSQL 17+ required, got %s (server_version_num=%d)\n", version, versionNum)
		return 1
	}

	var token [4]byte
	if _, err := rand.Read(token[:]); err != nil {
		fmt.Fprintf(os.Stderr, "[tracing store test] generate run token: %v\n", err)
		return 1
	}
	storeTestRunPrefix = fmt.Sprintf("%s%d_%s_", storeTestDBPrefix, os.Getpid(), hex.EncodeToString(token[:]))
	storeTestDBName = storeTestRunPrefix + "main"

	createCtx, cancel := context.WithTimeout(ctx, storeTestDBTimeout)
	defer cancel()
	if _, err := conn.Exec(createCtx,
		"CREATE DATABASE "+pgx.Identifier{storeTestDBName}.Sanitize()+" TEMPLATE template0 ENCODING 'UTF8'"); err != nil {
		fmt.Fprintf(os.Stderr, "[tracing store test] create temporary database %s: %v\n", storeTestDBName, err)
		return 1
	}
	fmt.Printf("[tracing store test] created temporary database %s on %s\n", storeTestDBName, version)

	defer func() {
		if storeTestSQLDB != nil {
			_ = storeTestSQLDB.Close()
		}
		if storeTestPool != nil {
			storeTestPool.Close()
		}
		dropCtx, dropCancel := context.WithTimeout(context.Background(), storeTestDBTimeout)
		defer dropCancel()
		if _, err := conn.Exec(dropCtx,
			"DROP DATABASE IF EXISTS "+pgx.Identifier{storeTestDBName}.Sanitize()+" WITH (FORCE)"); err != nil {
			fmt.Fprintf(os.Stderr, "[tracing store test] drop temporary database %s: %v\n", storeTestDBName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[tracing store test] dropped temporary database %s\n", storeTestDBName)

		var leftovers []string
		rows, err := conn.Query(context.Background(),
			"SELECT datname FROM pg_database WHERE left(datname, length($1)) = $1 ORDER BY 1", storeTestRunPrefix)
		if err == nil {
			for rows.Next() {
				var name string
				if scanErr := rows.Scan(&name); scanErr == nil {
					leftovers = append(leftovers, name)
				}
			}
			rows.Close()
		}
		if len(leftovers) > 0 {
			fmt.Fprintf(os.Stderr, "[tracing store test] temporary databases left behind: %s\n", strings.Join(leftovers, ", "))
			exitCode = 1
		}
	}()

	testDSN, err := storeReplaceDatabaseName(storeAdminDSN, storeTestDBName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[tracing store test] build test DSN: %v\n", err)
		return 1
	}

	sqlDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[tracing store test] open database/sql: %v\n", err)
		return 1
	}
	sqlDB.SetMaxOpenConns(8)
	sqlDB.SetMaxIdleConns(2)

	migrateCtx, migrateCancel := context.WithTimeout(ctx, storeTestMigrateTimeout)
	if err := migrate.Up(migrateCtx, sqlDB); err != nil {
		migrateCancel()
		_ = sqlDB.Close()
		fmt.Fprintf(os.Stderr, "[tracing store test] apply Goose migrations: %v\n", err)
		return 1
	}
	migrateCancel()
	_ = sqlDB.Close()
	fmt.Printf("[tracing store test] applied all Goose migrations to %s\n", storeTestDBName)

	pool, err := pgxpool.New(ctx, testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[tracing store test] create pgxpool: %v\n", err)
		return 1
	}
	storeTestPool = pool

	sqlPool, err := sql.Open("pgx", testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[tracing store test] open database/sql: %v\n", err)
		return 1
	}
	sqlPool.SetMaxOpenConns(8)
	sqlPool.SetMaxIdleConns(2)
	storeTestSQLDB = sqlPool

	return m.Run()
}

func resetStoreTracing(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := storeTestPool.Exec(ctx, "DELETE FROM llm_generation_tracing"); err != nil {
		t.Fatalf("delete llm_generation_tracing: %v", err)
	}
	if _, err := storeTestPool.Exec(ctx, "DELETE FROM workspaces"); err != nil {
		t.Fatalf("delete workspaces: %v", err)
	}
	if _, err := storeTestPool.Exec(ctx, "DELETE FROM users"); err != nil {
		t.Fatalf("delete users: %v", err)
	}
}

func insertStoreWorkspace(t *testing.T, id string) {
	t.Helper()
	ctx := context.Background()
	if _, err := storeTestPool.Exec(ctx,
		`INSERT INTO users (id) VALUES ('owner') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatalf("insert workspace owner user: %v", err)
	}
	_, err := storeTestPool.Exec(context.Background(),
		`INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, 'owner')`, id, id, id)
	if err != nil {
		t.Fatalf("insert workspace %s: %v", id, err)
	}
}

func storeConnectAdmin(ctx context.Context) (*pgx.Conn, string, error) {
	if explicit := strings.TrimSpace(os.Getenv("LOBE_NATIVE_TEST_POSTGRES_DSN")); explicit != "" {
		conn, err := pgx.Connect(ctx, explicit)
		if err != nil {
			return nil, "", fmt.Errorf("connect to PostgreSQL (%s): %w", storeDescribeDSN(explicit), err)
		}
		return conn, explicit, nil
	}

	conn, err := pgx.Connect(ctx, defaultAdminDSN)
	if err == nil {
		return conn, defaultAdminDSN, nil
	}
	firstErr := err

	if pw := os.Getenv("POSTGRES_PASSWORD"); pw != "" {
		dsn := storeWithPassword(defaultAdminDSN, "postgres", pw)
		if conn, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
			return conn, dsn, nil
		}
	}

	if pw := storeDockerPostgresPassword(ctx); pw != "" {
		dsn := storeWithPassword(defaultAdminDSN, "postgres", pw)
		if conn, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
			return conn, dsn, nil
		}
	}

	return nil, "", fmt.Errorf("connect to PostgreSQL (%s): %w", storeDescribeDSN(defaultAdminDSN), firstErr)
}

func storeWithPassword(base, user, pw string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	u.User = url.UserPassword(user, pw)
	return u.String()
}

func storeDockerPostgresPassword(ctx context.Context) string {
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

func storeReplaceDatabaseName(dsn, dbName string) (string, error) {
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

func storeDescribeDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		return "<keyword/value DSN>"
	}
	if u.User != nil {
		u.User = url.User(u.User.Username())
	}
	return u.String()
}
