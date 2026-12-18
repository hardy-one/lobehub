package migrate_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
	"github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate"
)

func newMigratedPool(t *testing.T, label string, timeout time.Duration) *postgres.Pool {
	t.Helper()

	ctx := testContext(t, timeout)
	dsn := newTestDatabase(t, label)
	db := openSQL(t, dsn)
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatalf("migrate temporary database %s: %v", label, err)
	}

	pool, err := postgres.NewPool(ctx, postgres.Config{
		DSN:             dsn,
		MaxConns:        8,
		MinConns:        1,
		ApplicationName: "lobehub-native-layer1-exit-test",
	})
	if err != nil {
		t.Fatalf("open migrated database %s: %v", label, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

type rowsQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func queryIDs(
	ctx context.Context,
	q rowsQuerier,
	relation string,
	predicate string,
	args ...any,
) ([]string, error) {
	query := fmt.Sprintf(`SELECT id::text FROM %s WHERE %s ORDER BY id::text COLLATE "C"`, relation, predicate)
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query %s with %s: %w", relation, predicate, err)
	}
	defer rows.Close()

	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan id from %s: %w", relation, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ids from %s: %w", relation, err)
	}
	return ids, nil
}

func assertSortedIDs(t *testing.T, label string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s ids = %v, want %v", label, got, want)
	}
}

func stringPointer(value string) *string {
	return &value
}

func boolPointer(value bool) *bool {
	return &value
}
