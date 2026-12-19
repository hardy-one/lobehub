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
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate"
)

const (
	defaultAdminDSN = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	testDBPrefix    = "lobe_native_conversation_store_"
)

var (
	adminConn     *pgx.Conn
	adminDSN      string
	testRunPrefix string
	testDBName    string
	testDSN       string
	testDB        *sql.DB

	dbnamePattern = regexp.MustCompile(`(?i)(\bdbname\s*=\s*)\S+`)
)

func TestMain(m *testing.M) {
	os.Exit(runTestMain(m))
}

func runTestMain(m *testing.M) (exitCode int) {
	ctx := context.Background()

	conn, dsn, err := connectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[conversation store test] %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close(context.Background()) }()
	adminConn, adminDSN = conn, dsn

	var version string
	var versionNum int
	if err := conn.QueryRow(ctx,
		"SELECT version(), current_setting('server_version_num')::int").Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[conversation store test] query server version: %v\n", err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr,
			"[conversation store test] PostgreSQL 17+ required, got %s (server_version_num=%d)\n",
			version, versionNum)
		return 1
	}

	var token [4]byte
	if _, err := rand.Read(token[:]); err != nil {
		fmt.Fprintf(os.Stderr, "[conversation store test] generate run token: %v\n", err)
		return 1
	}
	testRunPrefix = fmt.Sprintf("%s%d_%s_", testDBPrefix, os.Getpid(), hex.EncodeToString(token[:]))
	testDBName = testRunPrefix + "main"

	createCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if _, err := conn.Exec(createCtx,
		"CREATE DATABASE "+pgx.Identifier{testDBName}.Sanitize()+" TEMPLATE template0 ENCODING 'UTF8'"); err != nil {
		fmt.Fprintf(os.Stderr, "[conversation store test] create temporary database %s: %v\n", testDBName, err)
		return 1
	}
	fmt.Printf("[conversation store test] created temporary database %s on %s\n", testDBName, version)

	defer func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer dropCancel()
		if _, err := conn.Exec(dropCtx,
			"DROP DATABASE IF EXISTS "+pgx.Identifier{testDBName}.Sanitize()+" WITH (FORCE)"); err != nil {
			fmt.Fprintf(os.Stderr, "[conversation store test] drop temporary database %s: %v\n", testDBName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[conversation store test] dropped temporary database %s\n", testDBName)

		var leftovers []string
		rows, err := conn.Query(context.Background(),
			"SELECT datname FROM pg_database WHERE left(datname, length($1)) = $1 ORDER BY 1",
			testRunPrefix)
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
			fmt.Fprintf(os.Stderr, "[conversation store test] temporary databases left behind: %s\n",
				strings.Join(leftovers, ", "))
			exitCode = 1
		}
	}()

	testDSN, err = replaceDatabaseName(adminDSN, testDBName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[conversation store test] build test DSN: %v\n", err)
		return 1
	}

	testDB, err = sql.Open("pgx", testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[conversation store test] open database/sql: %v\n", err)
		return 1
	}
	testDB.SetMaxOpenConns(8)
	testDB.SetMaxIdleConns(2)

	migrateCtx, migrateCancel := context.WithTimeout(ctx, 5*time.Minute)
	if err := migrate.Up(migrateCtx, testDB); err != nil {
		migrateCancel()
		_ = testDB.Close()
		fmt.Fprintf(os.Stderr, "[conversation store test] apply Goose migrations: %v\n", err)
		return 1
	}
	migrateCancel()
	fmt.Printf("[conversation store test] applied all Goose migrations to %s\n", testDBName)

	exitCode = m.Run()
	if closeErr := testDB.Close(); closeErr != nil {
		fmt.Fprintf(os.Stderr, "[conversation store test] close database: %v\n", closeErr)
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
