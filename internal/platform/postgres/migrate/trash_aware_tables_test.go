package migrate_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
)

type trashState struct {
	name    string
	literal string
}

var trashStates = []trashState{
	{name: "null", literal: "NULL"},
	{name: "false", literal: "FALSE"},
	{name: "true", literal: "TRUE"},
}

type trashTableColumn struct {
	Name         string
	Formatted    string
	UDTName      string
	TypeCategory string
	NotNull      bool
	DefaultExpr  string
	Generated    string
	Identity     string
}

type trashInsert struct {
	state string
	id    string
	sql   string
}

func TestTrashAwareTablesThreeStateQueries(t *testing.T) {
	if len(trashAwareTables) != 24 {
		t.Fatalf("TRASH_AWARE_TABLES has %d entries, want 24", len(trashAwareTables))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	pool := newMigratedPool(t, "trash_exit", 5*time.Minute)

	realInsertTables := 0
	var fallbackNotes []string

	for _, tableName := range trashAwareTables {
		t.Run(tableName, func(t *testing.T) {
			specs, err := loadTrashTableColumns(ctx, pool, tableName)
			if err != nil {
				t.Fatalf("table=%s load real-schema columns: %v", tableName, err)
			}
			insertColumns, idColumn, err := trashInsertColumns(specs)
			if err != nil {
				t.Fatalf("table=%s prepare insert columns: %v", tableName, err)
			}

			publicRelation := pgx.Identifier{"public", tableName}.Sanitize()
			realInserts, err := buildTrashInserts(publicRelation, insertColumns, idColumn)
			if err != nil {
				t.Fatalf("table=%s build real insert statements: %v", tableName, err)
			}
			wantKept, wantFalseOnly := expectedTrashIDs(realInserts)

			insertErr, kept, falseOnly, err := verifyTrashReal(
				ctx, pool, tableName, publicRelation, realInserts,
			)
			if err != nil {
				t.Fatalf("table=%s verify real table: %v", tableName, err)
			}

			mode := "real insert"
			if insertErr != nil {
				mode = "CREATE TEMP TABLE LIKE fallback"
				tempRelation := pgx.Identifier{tableName}.Sanitize()
				tempInserts, buildErr := buildTrashInserts(tempRelation, insertColumns, idColumn)
				if buildErr != nil {
					t.Fatalf("table=%s build temp fallback insert statements: %v", tableName, buildErr)
				}
				kept, falseOnly, err = verifyTrashTempLike(ctx, pool, tableName, tempInserts)
				if err != nil {
					t.Fatalf("table=%s real insert failed (%v) and LIKE fallback failed: %v",
						tableName, insertErr, err)
				}
				note := fmt.Sprintf("%s: %v", tableName, insertErr)
				fallbackNotes = append(fallbackNotes, note)
				t.Logf("table=%s real insert failed; used CREATE TEMP TABLE (LIKE public.%s INCLUDING DEFAULTS) because: %v",
					tableName, tableName, insertErr)
			} else {
				realInsertTables++
			}

			assertSortedIDs(t, fmt.Sprintf("%s WHERE is_deleted IS NOT TRUE", tableName), kept, wantKept)
			assertSortedIDs(t, fmt.Sprintf("%s WHERE is_deleted = FALSE", tableName), falseOnly, wantFalseOnly)

			t.Logf(
				"table=%s mode=%q verified real schema: WHERE is_deleted IS NOT TRUE kept NULL+FALSE %v and excluded TRUE; WHERE is_deleted = FALSE returned %v (NULL omitted)",
				tableName, mode, kept, falseOnly,
			)
		})
	}

	t.Logf("trash-aware real-schema summary: %d/24 tables verified with real inserts, %d LIKE fallbacks",
		realInsertTables, len(fallbackNotes))
	if len(fallbackNotes) > 0 {
		t.Logf("LIKE fallback reasons: %s", strings.Join(fallbackNotes, "; "))
	}
}

func loadTrashTableColumns(
	ctx context.Context,
	pool *postgres.Pool,
	tableName string,
) ([]trashTableColumn, error) {
	const query = `
SELECT
	a.attname,
	pg_catalog.format_type(a.atttypid, a.atttypmod),
	t.typname,
	t.typcategory::text,
	a.attnotnull,
	COALESCE(pg_catalog.pg_get_expr(d.adbin, d.adrelid), ''),
	a.attgenerated::text,
	a.attidentity::text
FROM pg_catalog.pg_attribute AS a
INNER JOIN pg_catalog.pg_class AS c ON c.oid = a.attrelid
INNER JOIN pg_catalog.pg_namespace AS n ON n.oid = c.relnamespace
INNER JOIN pg_catalog.pg_type AS t ON t.oid = a.atttypid
LEFT JOIN pg_catalog.pg_attrdef AS d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
WHERE n.nspname = 'public'
	AND c.relname = $1
	AND a.attnum > 0
	AND NOT a.attisdropped
ORDER BY a.attnum`

	rows, err := pool.Query(ctx, query, tableName)
	if err != nil {
		return nil, fmt.Errorf("query columns: %w", err)
	}
	defer rows.Close()

	var columns []trashTableColumn
	for rows.Next() {
		var column trashTableColumn
		if err := rows.Scan(
			&column.Name,
			&column.Formatted,
			&column.UDTName,
			&column.TypeCategory,
			&column.NotNull,
			&column.DefaultExpr,
			&column.Generated,
			&column.Identity,
		); err != nil {
			return nil, fmt.Errorf("scan column: %w", err)
		}
		columns = append(columns, column)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate columns: %w", err)
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("table public.%s has no columns", tableName)
	}
	return columns, nil
}

func trashInsertColumns(
	specs []trashTableColumn,
) ([]trashTableColumn, trashTableColumn, error) {
	var columns []trashTableColumn
	var idColumn trashTableColumn
	hasID := false
	hasIsDeleted := false

	for _, spec := range specs {
		switch spec.Name {
		case "id":
			if spec.Generated != "" || spec.Identity != "" {
				return nil, trashTableColumn{}, fmt.Errorf("id column is generated (generated=%q identity=%q)",
					spec.Generated, spec.Identity)
			}
			idColumn = spec
			hasID = true
			columns = append(columns, spec)
			continue
		case "is_deleted":
			hasIsDeleted = true
			continue
		}

		if spec.NotNull && spec.DefaultExpr == "" && spec.Generated == "" && spec.Identity == "" {
			columns = append(columns, spec)
		}
	}

	if !hasID {
		return nil, trashTableColumn{}, fmt.Errorf("table has no id column")
	}
	if !hasIsDeleted {
		return nil, trashTableColumn{}, fmt.Errorf("table has no is_deleted column")
	}
	return columns, idColumn, nil
}

func buildTrashInserts(
	relation string,
	columns []trashTableColumn,
	idColumn trashTableColumn,
) ([]trashInsert, error) {
	quotedColumns := make([]string, 0, len(columns)+1)
	for _, column := range columns {
		quotedColumns = append(quotedColumns, pgx.Identifier{column.Name}.Sanitize())
	}
	quotedColumns = append(quotedColumns, pgx.Identifier{postgres.ColumnIsDeleted}.Sanitize())

	inserts := make([]trashInsert, 0, len(trashStates))
	for row, state := range trashStates {
		id, err := trashRowID(idColumn, state.name, row)
		if err != nil {
			return nil, err
		}

		values := make([]string, 0, len(columns)+1)
		for _, column := range columns {
			if column.Name == "id" {
				literal, err := trashIDLiteral(column, id)
				if err != nil {
					return nil, err
				}
				values = append(values, literal)
				continue
			}
			literal, err := trashValueLiteral(column, row, state.name)
			if err != nil {
				return nil, err
			}
			values = append(values, literal)
		}
		values = append(values, state.literal)

		statement := fmt.Sprintf(
			"INSERT INTO %s (%s) VALUES (%s)",
			relation,
			strings.Join(quotedColumns, ", "),
			strings.Join(values, ", "),
		)
		inserts = append(inserts, trashInsert{
			state: state.name,
			id:    id,
			sql:   statement,
		})
	}
	return inserts, nil
}

func trashRowID(idColumn trashTableColumn, state string, row int) (string, error) {
	switch idColumn.UDTName {
	case "uuid":
		return fmt.Sprintf("00000000-0000-0000-0000-%012d", row+1), nil
	default:
		if idColumn.TypeCategory == "S" {
			return "layer1_exit_trash_" + state, nil
		}
		return "", fmt.Errorf("unsupported id type %s (udt=%s category=%s)",
			idColumn.Formatted, idColumn.UDTName, idColumn.TypeCategory)
	}
}

func trashIDLiteral(idColumn trashTableColumn, id string) (string, error) {
	literal := quoteSQLLiteral(id)
	switch idColumn.UDTName {
	case "uuid":
		return literal + "::uuid", nil
	default:
		if idColumn.TypeCategory == "S" {
			return literal, nil
		}
		return "", fmt.Errorf("unsupported id literal type %s (udt=%s category=%s)",
			idColumn.Formatted, idColumn.UDTName, idColumn.TypeCategory)
	}
}

func trashValueLiteral(column trashTableColumn, row int, state string) (string, error) {
	switch column.UDTName {
	case "uuid":
		return fmt.Sprintf("'00000000-0000-0000-0000-%012d'::uuid", row+1), nil
	case "bool":
		return "FALSE", nil
	case "int2", "int4", "int8", "numeric", "float4", "float8":
		return strconv.Itoa(row + 1), nil
	case "timestamp", "timestamptz", "date", "time", "timetz":
		return "'2024-01-01 00:00:00+00'", nil
	case "json", "jsonb":
		return quoteSQLLiteral("{}") + "::" + column.Formatted, nil
	}

	if strings.HasSuffix(column.Formatted, "[]") {
		return quoteSQLLiteral("{}") + "::" + column.Formatted, nil
	}
	if column.TypeCategory == "S" {
		return quoteSQLLiteral("t1_exit_" + state), nil
	}
	return "", fmt.Errorf(
		"unsupported NOT NULL column type: column=%s type=%s udt=%s category=%s",
		column.Name, column.Formatted, column.UDTName, column.TypeCategory,
	)
}

func expectedTrashIDs(inserts []trashInsert) (kept, falseOnly []string) {
	byState := make(map[string]string, len(inserts))
	for _, insert := range inserts {
		byState[insert.state] = insert.id
	}
	kept = []string{byState["null"], byState["false"]}
	slices.Sort(kept)
	return kept, []string{byState["false"]}
}

func verifyTrashReal(
	ctx context.Context,
	pool *postgres.Pool,
	tableName string,
	publicRelation string,
	inserts []trashInsert,
) (insertErr error, kept, falseOnly []string, fatalErr error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		return nil, nil, nil, fmt.Errorf("set session_replication_role for %s: %w", tableName, err)
	}
	for _, insert := range inserts {
		if _, err := tx.Exec(ctx, insert.sql); err != nil {
			return fmt.Errorf("insert %s state %s: %w", tableName, insert.state, err), nil, nil, nil
		}
	}

	kept, falseOnly, err = queryTrashStateIDs(ctx, tx, publicRelation)
	if err != nil {
		return nil, nil, nil, err
	}
	return nil, kept, falseOnly, nil
}

func verifyTrashTempLike(
	ctx context.Context,
	pool *postgres.Pool,
	tableName string,
	inserts []trashInsert,
) (kept, falseOnly []string, err error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("begin fallback transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sourceRelation := pgx.Identifier{"public", tableName}.Sanitize()
	tempRelation := pgx.Identifier{tableName}.Sanitize()
	if _, err := tx.Exec(ctx, fmt.Sprintf(
		"CREATE TEMP TABLE %s (LIKE %s INCLUDING DEFAULTS)", tempRelation, sourceRelation,
	)); err != nil {
		return nil, nil, fmt.Errorf("create temp table for %s: %w", tableName, err)
	}
	for _, insert := range inserts {
		if _, err := tx.Exec(ctx, insert.sql); err != nil {
			return nil, nil, fmt.Errorf("insert temp %s state %s: %w", tableName, insert.state, err)
		}
	}
	return queryTrashStateIDs(ctx, tx, tempRelation)
}

func queryTrashStateIDs(
	ctx context.Context,
	q rowsQuerier,
	relation string,
) (kept, falseOnly []string, err error) {
	notDeleted, err := postgres.IsNotDeleted(postgres.ColumnIsDeleted)
	if err != nil {
		return nil, nil, fmt.Errorf("build IsNotDeleted predicate: %w", err)
	}
	kept, err = queryIDs(ctx, q, relation, notDeleted.SQL)
	if err != nil {
		return nil, nil, err
	}
	falseOnly, err = queryIDs(ctx, q, relation, "is_deleted = FALSE")
	if err != nil {
		return nil, nil, err
	}
	return kept, falseOnly, nil
}

func quoteSQLLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
