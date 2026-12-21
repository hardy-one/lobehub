// Package pgtest provisions an isolated PostgreSQL 17+ temporary database for
// agent domain tests. Each test package uses a distinct prefix under
// lobe_native_agent_* and drops its database (and checks for leftovers)
// on exit.
package pgtest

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
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate"
)

const defaultAdminDSN = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"

var (
	dbnamePattern = regexp.MustCompile(`(?i)(\bdbname\s*=\s*)\S+`)

	// DB is the migrated temporary database shared by tests in the package
	// whose TestMain called Run.
	DB *sql.DB
	// TestDSN is the DSN of the migrated temporary database. It is available
	// to tests that need a pgxpool connection to the same database (River,
	// runtime executor).
	TestDSN string
)

// Run creates a temporary database named <prefix><pid>_<token>_main, applies
// all Goose migrations, runs m, closes the pool, drops the database and fails
// on any leftover database with the same run prefix.
func Run(m *testing.M, prefix, label string) (exitCode int) {
	ctx := context.Background()

	conn, dsn, err := connectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] %v\n", label, err)
		return 1
	}
	defer func() { _ = conn.Close(context.Background()) }()

	var version string
	var versionNum int
	if err := conn.QueryRow(ctx,
		"SELECT version(), current_setting('server_version_num')::int",
	).Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] query server version: %v\n", label, err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr,
			"[%s test] PostgreSQL 17+ required, got %s (server_version_num=%d)\n",
			label, version, versionNum)
		return 1
	}

	var token [4]byte
	if _, err := rand.Read(token[:]); err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] generate run token: %v\n", label, err)
		return 1
	}
	runPrefix := fmt.Sprintf("%s%d_%s_", prefix, os.Getpid(), hex.EncodeToString(token[:]))
	testDBName := runPrefix + "main"

	createCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if _, err := conn.Exec(createCtx,
		"CREATE DATABASE "+pgx.Identifier{testDBName}.Sanitize()+" TEMPLATE template0 ENCODING 'UTF8'",
	); err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] create temporary database %s: %v\n", label, testDBName, err)
		return 1
	}
	fmt.Printf("[%s test] created temporary database %s on %s\n", label, testDBName, version)

	defer func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer dropCancel()
		if _, err := conn.Exec(dropCtx,
			"DROP DATABASE IF EXISTS "+pgx.Identifier{testDBName}.Sanitize()+" WITH (FORCE)",
		); err != nil {
			fmt.Fprintf(os.Stderr, "[%s test] drop temporary database %s: %v\n", label, testDBName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[%s test] dropped temporary database %s\n", label, testDBName)

		var leftovers []string
		rows, err := conn.Query(context.Background(),
			"SELECT datname FROM pg_database WHERE left(datname, length($1)) = $1 ORDER BY 1",
			runPrefix)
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
			fmt.Fprintf(os.Stderr, "[%s test] temporary databases left behind: %s\n",
				label, strings.Join(leftovers, ", "))
			exitCode = 1
		}
	}()

	testDSN, err := replaceDatabaseName(dsn, testDBName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] build test DSN: %v\n", label, err)
		return 1
	}
	TestDSN = testDSN

	DB, err = sql.Open("pgx", testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] open database/sql: %v\n", label, err)
		return 1
	}
	DB.SetMaxOpenConns(8)
	DB.SetMaxIdleConns(2)

	migrateCtx, migrateCancel := context.WithTimeout(ctx, 5*time.Minute)
	if err := migrate.Up(migrateCtx, DB); err != nil {
		migrateCancel()
		_ = DB.Close()
		fmt.Fprintf(os.Stderr, "[%s test] apply Goose migrations: %v\n", label, err)
		return 1
	}
	migrateCancel()
	fmt.Printf("[%s test] applied all Goose migrations to %s\n", label, testDBName)

	exitCode = m.Run()
	if closeErr := DB.Close(); closeErr != nil {
		fmt.Fprintf(os.Stderr, "[%s test] close database: %v\n", label, closeErr)
		if exitCode == 0 {
			exitCode = 1
		}
	}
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

	if pw := dockerPostgresPassword(ctx); pw != "" {
		dsn := withPassword(defaultAdminDSN, "postgres", pw)
		if conn, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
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
