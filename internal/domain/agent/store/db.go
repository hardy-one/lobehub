package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Optional distinguishes an omitted patch field from a provided value,
// including an explicit SQL NULL for pointer, slice and map fields.
type Optional[T any] struct {
	Set   bool
	Value T
}

// SetOptional marks value as provided in a patch.
func SetOptional[T any](value T) Optional[T] {
	return Optional[T]{Set: true, Value: value}
}

// ClearOptional marks a patch field as explicitly provided with SQL NULL.
func ClearOptional[T any]() Optional[T] {
	return Optional[T]{Set: true}
}

type dbTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// queryBuilder tracks positional arguments in the order they are appended so
// every predicate fragment uses the correct $n placeholder. Argument values are
// always bound; only fixed SQL fragments and placeholder numbers are formatted.
type queryBuilder struct {
	args []any
}

func (b *queryBuilder) add(value any) string {
	b.args = append(b.args, value)
	return fmt.Sprintf("$%d", len(b.args))
}

func contextError(op string, ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("agent/store: %s: %w", op, err)
	}
	return nil
}

// normalizeWorkspaceID mirrors packages/database/src/utils/workspace.ts
// normalizeWorkspaceId: blank values collapse to personal mode.
func normalizeWorkspaceID(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

// normalizeUUID validates and canonicalizes a uuid::text identifier.
func normalizeUUID(value string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return "", invalidInputError("parse id", "id must be a valid uuid")
	}
	return parsed.String(), nil
}

func nullableStringArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableBoolArg(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

func nullableBool(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	copied := value.Bool
	return &copied
}

func nullableInt(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	copied := int(value.Int64)
	return &copied
}

func nullableInt64(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	copied := value.Int64
	return &copied
}

func nullableFloat64(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	copied := value.Float64
	return &copied
}

func nullableTimeArg(value *time.Time) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	copied := value.Time
	return &copied
}

func encodeJSONObjectArg(value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode json object: %w", err)
	}
	return string(encoded), nil
}

func encodeJSONValueArg(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode json value: %w", err)
	}
	return string(encoded), nil
}

func decodeJSONObject(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode json object: %w", err)
	}
	object, _ := value.(map[string]any)
	return object, nil
}

func decodeJSONValue(raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode json value: %w", err)
	}
	return value, nil
}

func decodeJSONObjectRequired(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode json object: %w", err)
	}
	return value, nil
}

func decodeFloatMap(raw []byte) (map[string]float64, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value map[string]float64
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode float map: %w", err)
	}
	return value, nil
}

func decodeStringList(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("decode string list: %w", err)
	}
	return values, nil
}

// scopedRowCondition returns the workspace-aware ownership predicate for a
// table carrying user_id and workspace_id. Personal mode requires the caller's
// user_id and a NULL workspace; workspace mode matches the workspace only.
func scopedRowCondition(b *queryBuilder, alias, userID, workspaceID string) string {
	if workspaceID == "" {
		return fmt.Sprintf(
			"%s.user_id = %s AND %s.workspace_id IS NULL",
			alias, b.add(userID), alias,
		)
	}
	return fmt.Sprintf("%s.workspace_id = %s", alias, b.add(workspaceID))
}

// scopedVisibilityCondition mirrors buildWorkspaceWhere for tables carrying a
// visibility column: workspace rows are visible when public/NULL or owned by
// the caller (private/owner); personal rows are always caller-scoped.
func scopedVisibilityCondition(b *queryBuilder, alias, userID, workspaceID string) string {
	if workspaceID == "" {
		return fmt.Sprintf(
			"%s.user_id = %s AND %s.workspace_id IS NULL",
			alias, b.add(userID), alias,
		)
	}
	workspace := b.add(workspaceID)
	user := b.add(userID)
	return fmt.Sprintf(
		`%s.workspace_id = %s AND (%s.visibility IS NULL OR %s.visibility = 'public'
			OR (%s.visibility IN ('private', 'owner') AND %s.user_id = %s))`,
		alias, workspace, alias, alias, alias, alias, user,
	)
}

// scopedLiveCondition excludes recycle-bin rows from ordinary reads.
func scopedLiveCondition(alias string) string {
	return alias + ".is_deleted IS NOT TRUE"
}

// MembershipStore reads active workspace membership roles from
// public.workspace_members. It holds no per-request scope and is safe for
// concurrent use.
type MembershipStore struct {
	db *sql.DB
}

// NewMembershipStore creates a membership reader over db.
func NewMembershipStore(db *sql.DB) *MembershipStore {
	return &MembershipStore{db: db}
}

// ActiveRole returns the caller's role in an active (not soft-deleted)
// workspace membership, or ErrNotMember when no active membership exists.
func (s *MembershipStore) ActiveRole(ctx context.Context, workspaceID, userID string) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	if err := contextError("read active workspace role", ctx); err != nil {
		return "", err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" || userID == "" {
		return "", invalidInputError("read active workspace role", "workspace id and user id are required")
	}
	var role string
	err := s.db.QueryRowContext(ctx, `
		SELECT role
		FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL`,
		workspaceID, userID,
	).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotMember
	}
	if err != nil {
		return "", mapDBError("read active workspace role", ctx, err)
	}
	return role, nil
}

// IsActiveMember reports whether userID holds an active membership in the
// workspace.
func (s *MembershipStore) IsActiveMember(ctx context.Context, workspaceID, userID string) (bool, error) {
	_, err := s.ActiveRole(ctx, workspaceID, userID)
	if errors.Is(err, ErrNotMember) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
