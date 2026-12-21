package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// normalizeIDList trims, validates and de-duplicates an identifier batch while
// preserving the caller's order.
func normalizeIDList(op string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, invalidInputError(op, "at least one id is required")
	}
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, invalidInputError(op, "ids must not contain a blank value")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	return unique, nil
}

// addInClause appends one placeholder per value and returns "column IN (...)".
func addInClause(b *queryBuilder, column string, values []string) string {
	placeholders := make([]string, len(values))
	for index, value := range values {
		placeholders[index] = b.add(value)
	}
	return column + " IN (" + strings.Join(placeholders, ", ") + ")"
}

func (s *AgentStore) beginTx(ctx context.Context, op string) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return tx, nil
}

func rollbackTx(tx *sql.Tx) {
	if tx != nil {
		_ = tx.Rollback()
	}
}

// rowExists reports whether query returns at least one row.
func rowExists(ctx context.Context, db dbTX, op, query string, args ...any) (bool, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	exists := rows.Next()
	if err := rows.Err(); err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return exists, nil
}

// queryStringColumn collects a single text column from query.
func queryStringColumn(ctx context.Context, db dbTX, op, query string, args ...any) ([]string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	values := make([]string, 0)
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return values, nil
}

func execMapped(ctx context.Context, db dbTX, op, query string, args ...any) error {
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

// scopeConditionsOn builds the shared personal/workspace scope predicate with
// an optional table prefix. withVisibility controls whether workspace rows are
// visibility-filtered (false for tables without a visibility column).
func (s *AgentStore) scopeConditionsOn(
	b *queryBuilder,
	prefix string,
	includeTrashed bool,
	withVisibility bool,
) []string {
	conditions := make([]string, 0, 4)
	if s.workspaceID == "" {
		conditions = append(conditions,
			prefix+"user_id = "+b.add(s.userID),
			prefix+"workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions, prefix+"workspace_id = "+b.add(s.workspaceID))
		if withVisibility {
			user := b.add(s.userID)
			conditions = append(conditions, fmt.Sprintf(
				"(%svisibility IS NULL OR %svisibility = 'public' OR (%svisibility IN ('private', 'owner') AND %suser_id = %s))",
				prefix, prefix, prefix, prefix, user,
			))
		}
	}
	if !includeTrashed {
		conditions = append(conditions, prefix+"is_deleted IS NOT TRUE")
	}
	return conditions
}

// trashRootScopeConditions matches trash_items rows in the caller's scope:
// personal rows belong to the caller with workspace_id NULL; workspace rows
// belong to the workspace regardless of who deleted them.
func (s *AgentStore) trashRootScopeConditions(b *queryBuilder, prefix string) []string {
	if s.workspaceID == "" {
		return []string{
			prefix + "user_id = " + b.add(s.userID),
			prefix + "workspace_id IS NULL",
		}
	}
	return []string{prefix + "workspace_id = " + b.add(s.workspaceID)}
}
