package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Scope binds one store instance to a verified caller. WorkspaceID empty means
// personal mode: rows are matched by user_id with workspace_id IS NULL. A
// non-empty WorkspaceID matches the workspace row regardless of creator,
// mirroring packages/database/src/utils/workspace.ts buildScopeWhere.
type Scope struct {
	UserID      string
	WorkspaceID string
}

// NewScope trims both fields; blank workspace ids collapse to personal mode.
func NewScope(userID, workspaceID string) Scope {
	return Scope{
		UserID:      strings.TrimSpace(userID),
		WorkspaceID: strings.TrimSpace(workspaceID),
	}
}

// Normalize trims both scope fields.
func (s Scope) Normalize() Scope {
	return NewScope(s.UserID, s.WorkspaceID)
}

// IsTeam reports whether the scope is a workspace scope.
func (s Scope) IsTeam() bool { return s.WorkspaceID != "" }

// Validate requires a non-empty user id.
func (s Scope) Validate() error {
	if strings.TrimSpace(s.UserID) == "" {
		return ErrScopeRequired
	}
	return nil
}

// workspaceValue returns the workspace id bound to writes (nil for personal).
func (s Scope) workspaceValue() any {
	if s.IsTeam() {
		return s.WorkspaceID
	}
	return nil
}

// condition builds the baseline buildWorkspaceWhere predicate for a table with
// user_id / workspace_id columns.
func (s Scope) condition(userCol, workspaceCol string, args *[]any) string {
	if s.IsTeam() {
		*args = append(*args, s.WorkspaceID)
		return fmt.Sprintf("%s = $%d", workspaceCol, len(*args))
	}
	*args = append(*args, s.UserID)
	return fmt.Sprintf("%s = $%d AND %s IS NULL", userCol, len(*args), workspaceCol)
}

// visibilityCondition adds the baseline visibility filter for workspace-scoped
// tables carrying a visibility column: every member sees public/NULL rows and
// their own private/owner rows.
func (s Scope) visibilityCondition(
	userCol, workspaceCol, visibilityCol string,
	args *[]any,
) string {
	if !s.IsTeam() {
		return s.condition(userCol, workspaceCol, args)
	}
	*args = append(*args, s.WorkspaceID)
	workspacePlaceholder := len(*args)
	*args = append(*args, s.UserID)
	userPlaceholder := len(*args)
	return fmt.Sprintf(
		"%s = $%d AND (%s IS NULL OR %s = 'public' OR (%s IN ('private', 'owner') AND %s = $%d))",
		workspaceCol,
		workspacePlaceholder,
		visibilityCol,
		visibilityCol,
		visibilityCol,
		userCol,
		userPlaceholder,
	)
}

// Optional carries presence for patch inputs: Set=false leaves the column
// untouched, Set=true with a nil Value clears it to SQL NULL.
type Optional[T any] struct {
	Set   bool
	Value T
}

// Some marks value as explicitly provided.
func Some[T any](value T) Optional[T] {
	return Optional[T]{Set: true, Value: value}
}

// None marks the field as omitted.
func None[T any]() Optional[T] {
	return Optional[T]{}
}

type storeConfig struct {
	now func() time.Time
}

// Option customizes a store instance.
type Option func(*storeConfig)

// WithClock injects a deterministic clock for created_at/updated_at writes.
func WithClock(clock func() time.Time) Option {
	return func(cfg *storeConfig) {
		if clock != nil {
			cfg.now = clock
		}
	}
}

func newStoreConfig(opts []Option) storeConfig {
	cfg := storeConfig{now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

func (cfg storeConfig) nowUTC() time.Time {
	return cfg.now().UTC().Truncate(time.Microsecond)
}

func requireDB(db *sql.DB) error {
	if db == nil {
		return ErrNilDB
	}
	return nil
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	text := value.String
	return &text
}

func nullableBool(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	flag := value.Bool
	return &flag
}

func nullableInt32(value sql.NullInt32) *int32 {
	if !value.Valid {
		return nil
	}
	number := value.Int32
	return &number
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	parsed := value.Time.UTC()
	return &parsed
}

func stringArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func boolArg(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}

func int32Arg(value *int32) any {
	if value == nil {
		return nil
	}
	return *value
}

func stringValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}
