// Package pgtest provisions an isolated PostgreSQL 17+ temporary database for
// gateway tests. It only ever creates/drops databases under its unique
// lobe_native_gateway_* run prefix and never touches existing databases.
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
	// DB is the migrated database shared by the package's tests.
	DB *sql.DB
	// DSN is the connection string for DB, suitable for runtime assembly tests.
	DSN string
)

// Run creates the temporary database, applies the full migration chain, runs
// m, drops only the database it created, and reports any same-run residue.
func Run(m *testing.M, prefix, label string) (exitCode int) {
	ctx := context.Background()
	conn, dsn, err := connectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] %v\n", label, err)
		return 1
	}
	defer func() { _ = conn.Close(context.Background()) }()

	var versionNum int
	if err := conn.QueryRow(ctx,
		"SELECT current_setting('server_version_num')::int",
	).Scan(&versionNum); err != nil || versionNum < 170000 {
		fmt.Fprintf(os.Stderr, "[%s test] PostgreSQL 17+ is required (version_num=%d, err=%v)\n",
			label, versionNum, err)
		return 1
	}

	var token [4]byte
	if _, err := rand.Read(token[:]); err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] generate token: %v\n", label, err)
		return 1
	}
	runPrefix := fmt.Sprintf("%s%d_%s_", prefix, os.Getpid(), hex.EncodeToString(token[:]))
	dbName := runPrefix + "main"
	createCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if _, err := conn.Exec(createCtx,
		"CREATE DATABASE "+pgx.Identifier{dbName}.Sanitize()+" TEMPLATE template0 ENCODING 'UTF8'",
	); err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] create %s: %v\n", label, dbName, err)
		return 1
	}
	fmt.Printf("[%s test] created temporary database %s\n", label, dbName)

	defer func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer dropCancel()
		if _, err := conn.Exec(dropCtx,
			"DROP DATABASE IF EXISTS "+pgx.Identifier{dbName}.Sanitize()+" WITH (FORCE)",
		); err != nil {
			fmt.Fprintf(os.Stderr, "[%s test] drop %s: %v\n", label, dbName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[%s test] dropped temporary database %s\n", label, dbName)
		var leftovers []string
		rows, queryErr := conn.Query(context.Background(),
			"SELECT datname FROM pg_database WHERE left(datname, length($1)) = $1 ORDER BY 1",
			runPrefix)
		if queryErr == nil {
			for rows.Next() {
				var name string
				if rows.Scan(&name) == nil {
					leftovers = append(leftovers, name)
				}
			}
			rows.Close()
		}
		if len(leftovers) > 0 {
			fmt.Fprintf(os.Stderr, "[%s test] leftover temporary databases: %s\n",
				label, strings.Join(leftovers, ", "))
			if exitCode == 0 {
				exitCode = 1
			}
		}
	}()

	testDSN, err := replaceDatabaseName(dsn, dbName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] build test DSN: %v\n", label, err)
		return 1
	}
	DSN = testDSN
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
		fmt.Fprintf(os.Stderr, "[%s test] apply migrations: %v\n", label, err)
		return 1
	}
	migrateCancel()
	fmt.Printf("[%s test] applied all migrations to %s\n", label, dbName)

	exitCode = m.Run()
	if err := DB.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "[%s test] close database: %v\n", label, err)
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
		if retry, retryErr := pgx.Connect(ctx, withPassword(defaultAdminDSN, "postgres", pw)); retryErr == nil {
			return retry, withPassword(defaultAdminDSN, "postgres", pw), nil
		}
	}
	if pw := dockerPostgresPassword(ctx); pw != "" {
		if retry, retryErr := pgx.Connect(ctx, withPassword(defaultAdminDSN, "postgres", pw)); retryErr == nil {
			return retry, withPassword(defaultAdminDSN, "postgres", pw), nil
		}
	}
	return nil, "", fmt.Errorf("connect to PostgreSQL (%s): %w", describeDSN(defaultAdminDSN), firstErr)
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
		if value, ok := strings.CutPrefix(line, "POSTGRES_PASSWORD="); ok {
			return value
		}
	}
	return ""
}

func withPassword(base, user, pw string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	u.User = url.UserPassword(user, pw)
	return u.String()
}

func replaceDatabaseName(dsn, dbName string) (string, error) {
	dsn = strings.TrimSpace(dsn)
	if u, err := url.Parse(dsn); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		u.Path = "/" + dbName
		u.RawPath = ""
		return u.String(), nil
	}
	if dbnamePattern.MatchString(dsn) {
		return dbnamePattern.ReplaceAllString(dsn, "${1}"+dbName), nil
	}
	if dsn == "" {
		return "", fmt.Errorf("empty DSN")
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
