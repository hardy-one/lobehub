package migrate_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	defaultAdminDSN = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	testDBPrefix    = "lobe_native_mig_test_"
)

var (
	adminConn           *pgx.Conn
	adminDSN            string
	repoRoot            string
	testRunDBPrefix     string
	testDBCreateCounter atomic.Uint64
)

func TestMain(m *testing.M) {
	os.Exit(runTestMain(m))
}

func runTestMain(m *testing.M) (exitCode int) {
	ctx := context.Background()

	root, err := findRepoRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[migrate test] %v\n", err)
		return 1
	}
	repoRoot = root

	conn, dsn, err := connectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[migrate test] %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close(ctx) }()
	adminConn, adminDSN = conn, dsn

	var version string
	var versionNum int
	if err := conn.QueryRow(ctx,
		"SELECT version(), current_setting('server_version_num')::int").Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[migrate test] query server version: %v\n", err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr, "[migrate test] PostgreSQL 17+ required, got %s (server_version_num=%d)\n", version, versionNum)
		return 1
	}

	runToken, err := newTestDatabaseRunToken()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[migrate test] %v\n", err)
		return 1
	}
	testRunDBPrefix = fmt.Sprintf("%s%d_%s_", testDBPrefix, os.Getpid(), runToken)

	exitCode = m.Run()

	var leftovers []string
	rows, err := conn.Query(context.Background(),
		"SELECT datname FROM pg_database WHERE left(datname, length($1)) = $1 ORDER BY 1", testRunDBPrefix)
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
		fmt.Fprintf(os.Stderr, "[migrate test] temporary databases left behind: %s\n", strings.Join(leftovers, ", "))
		return 1
	}
	return exitCode
}

func newTestDatabaseRunToken() (string, error) {
	var token [4]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", fmt.Errorf("generate test database run token: %w", err)
	}
	return hex.EncodeToString(token[:]), nil
}

func findRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "db", "migrations", "00002_baseline.sql")); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not locate repository root from working directory")
		}
		dir = parent
	}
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
	// the container's 127.0.0.1 trust rule. Use its configured password without
	// printing it.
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

var dbnamePattern = regexp.MustCompile(`(?i)(\bdbname\s*=\s*)\S+`)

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

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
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

func newTestDatabase(t *testing.T, label string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if testRunDBPrefix == "" {
		t.Fatal("test database run prefix is not initialized")
	}
	name := nextTestDatabaseName(t, label)
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := adminConn.Exec(ctx, "CREATE DATABASE "+quoted+" TEMPLATE template0 ENCODING 'UTF8'"); err != nil {
		t.Fatalf("create temporary database %s: %v", name, err)
	}
	t.Cleanup(func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer dropCancel()
		if _, err := adminConn.Exec(dropCtx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)"); err != nil {
			t.Errorf("drop temporary database %s: %v", name, err)
			return
		}
		t.Logf("dropped temporary database %s", name)
	})

	dsn, err := replaceDatabaseName(adminDSN, name)
	if err != nil {
		t.Fatalf("build DSN for %s: %v", name, err)
	}
	t.Logf("created temporary database %s", name)
	return dsn
}

func nextTestDatabaseName(t *testing.T, label string) string {
	t.Helper()

	suffix := fmt.Sprintf("_%d", testDBCreateCounter.Add(1))
	maxLabelLen := 63 - len(testRunDBPrefix) - len(suffix)
	if maxLabelLen < 1 {
		t.Fatalf("test database prefix %q is too long for PostgreSQL identifiers", testRunDBPrefix)
	}
	sanitized := sanitizeTestDatabaseLabel(label)
	if len(sanitized) > maxLabelLen {
		sanitized = sanitized[:maxLabelLen]
	}
	return testRunDBPrefix + sanitized + suffix
}

func sanitizeTestDatabaseLabel(label string) string {
	var builder strings.Builder
	for _, char := range strings.ToLower(label) {
		switch {
		case char >= 'a' && char <= 'z':
			builder.WriteRune(char)
		case char >= '0' && char <= '9':
			builder.WriteRune(char)
		default:
			builder.WriteByte('_')
		}
	}
	if builder.Len() == 0 {
		return "db"
	}
	return builder.String()
}

func openSQL(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping database: %v", err)
	}
	return db
}

func connectPGX(t *testing.T, ctx context.Context, dsn string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect with pgx: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// applyLegacyChain renders one Drizzle chain with the N-0.4 script and executes
// it on the target database, reproducing a database migrated by the legacy
// Drizzle chains (including their drizzle.* record tables).
func applyLegacyChain(t *testing.T, ctx context.Context, dsn, folder, table string) {
	t.Helper()
	script := filepath.Join(repoRoot, "scripts", "native-db", "drizzle_chain_sql.py")
	cmd := exec.CommandContext(ctx, "python3", script,
		"--folder", filepath.Join(repoRoot, folder),
		"--table", table)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			t.Fatalf("render legacy chain %s: %v\n%s", folder, err, exitErr.Stderr)
		}
		t.Fatalf("render legacy chain %s: %v", folder, err)
	}

	conn := connectPGX(t, ctx, dsn)
	if _, err := conn.PgConn().Exec(ctx, string(out)).ReadAll(); err != nil {
		t.Fatalf("apply legacy chain %s to %s: %v", folder, table, err)
	}
	t.Logf("applied legacy chain %s (%d bytes of SQL) to %s", folder, len(out), table)
}

type legacyExpectation struct {
	count    int
	lastHash string
}

// readLegacyExpectation derives the expected record count and latest hash from
// the repository's journal + SQL files, independently of the runner constants.
func readLegacyExpectation(t *testing.T, folder string) legacyExpectation {
	t.Helper()
	journalPath := filepath.Join(repoRoot, folder, "meta", "_journal.json")
	raw, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatalf("read %s: %v", journalPath, err)
	}
	var journal struct {
		Entries []struct {
			Tag  string `json:"tag"`
			When int64  `json:"when"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &journal); err != nil {
		t.Fatalf("parse %s: %v", journalPath, err)
	}
	if len(journal.Entries) == 0 {
		t.Fatalf("%s has no entries", journalPath)
	}
	last := journal.Entries[len(journal.Entries)-1]
	sqlBytes, err := os.ReadFile(filepath.Join(repoRoot, folder, last.Tag+".sql"))
	if err != nil {
		t.Fatalf("read latest migration %s: %v", last.Tag, err)
	}
	return legacyExpectation{count: len(journal.Entries), lastHash: sha256Hex(sqlBytes)}
}
