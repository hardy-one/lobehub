package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	// ColumnWorkspaceID is the tenant column on workspace-scoped tables.
	ColumnWorkspaceID = "workspace_id"
	// ColumnUserID is the owning user column on workspace-scoped tables.
	ColumnUserID = "user_id"
	// ColumnVisibility opts a table into the team visibility predicate.
	ColumnVisibility = "visibility"
	// ColumnIsDeleted is the recycle-bin flag on trash-aware tables.
	ColumnIsDeleted   = "is_deleted"
	visibilityPrivate = "private"
	visibilityPublic  = "public"
	visibilityOwner   = "owner"
)

// CallerAgentVisibility is the visibility of the agent that owns a tool
// execution. Only CallerAgentVisibilityPublic enables the public-agent
// tightening; empty/private/unresolved values keep the standard team filter.
type CallerAgentVisibility string

const (
	// CallerAgentVisibilityPrivate keeps the standard creator-scoped private
	// and owner rows visible to their creator.
	CallerAgentVisibilityPrivate CallerAgentVisibility = "private"
	// CallerAgentVisibilityPublic restricts team reads to NULL and public rows,
	// even when the creator is the caller.
	CallerAgentVisibilityPublic CallerAgentVisibility = "public"
)

var (
	// ErrEmptyUserID is returned when the scope or membership check has no user.
	ErrEmptyUserID = errors.New("postgres: user ID is empty")
	// ErrEmptyWorkspaceID is returned when a team scope or membership check
	// has no workspace ID.
	ErrEmptyWorkspaceID = errors.New("postgres: workspace ID is empty")
	// ErrInvalidColumn is returned for identifiers that could break out of SQL.
	ErrInvalidColumn = errors.New("postgres: invalid column identifier")
	// ErrNotActiveWorkspaceMember is returned when a user has no live
	// workspace_members row for the requested workspace.
	ErrNotActiveWorkspaceMember = errors.New("postgres: user is not an active workspace member")
	// ErrNilQueryRower is returned when membership checks receive a nil executor.
	ErrNilQueryRower = errors.New("postgres: nil query executor")
)

// QueryRower is the subset of pgxpool.Pool, pgx.Tx and pgx.Conn needed to
// verify workspace membership.
type QueryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Predicate is a parameterized SQL boolean expression. SQL already contains
// parenthesized grouping and uses $1..$n placeholders matching Args.
type Predicate struct {
	SQL  string
	Args []any
}

var placeholderPattern = regexp.MustCompile(`\$(\d+)`)

// WithOffset returns a copy of p whose placeholders start after offset
// existing bind parameters: $1 becomes $(offset+1), and so on. This lets the
// predicate be appended after caller-owned conditions.
func (p Predicate) WithOffset(offset int) Predicate {
	args := slices.Clone(p.Args)
	if offset <= 0 || p.SQL == "" {
		return Predicate{SQL: p.SQL, Args: args}
	}
	sql := placeholderPattern.ReplaceAllStringFunc(p.SQL, func(token string) string {
		n, err := strconv.Atoi(token[1:])
		if err != nil {
			return token
		}
		return "$" + strconv.Itoa(n+offset)
	})
	return Predicate{SQL: sql, Args: args}
}

// WorkspaceScope identifies the caller's tenant boundary.
type WorkspaceScope struct {
	UserID string
	// WorkspaceID is nil for a personal space. Blank strings (after trimming)
	// are also treated as personal, matching the baseline normalizeWorkspaceId.
	WorkspaceID *string
	// CallerAgentVisibility narrows team visibility when the caller is a
	// workspace-public agent. Personal scopes ignore it.
	CallerAgentVisibility CallerAgentVisibility
}

// WorkspaceColumns names the tenant columns of the target table. Empty
// WorkspaceID/UserID fall back to workspace_id/user_id. Empty optional fields
// leave the corresponding predicate out: pass IsDeleted only for recycle-bin
// tables and Visibility only for tables that actually have the column.
type WorkspaceColumns struct {
	WorkspaceID string
	UserID      string
	Visibility  string
	IsDeleted   string
}

// NormalizeWorkspaceID trims the ID and turns blank values into nil (personal
// space), mirroring packages/database/src/utils/workspace.ts.
func NormalizeWorkspaceID(workspaceID *string) *string {
	if workspaceID == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*workspaceID)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// IsNotDeleted builds the only valid active-row predicate for recycle-bin
// tables: `<column> IS NOT TRUE`. It rejects malformed identifiers and can
// never produce `= false`, which would drop every live row because live rows
// store NULL in is_deleted.
func IsNotDeleted(column string) (Predicate, error) {
	if strings.TrimSpace(column) == "" {
		column = ColumnIsDeleted
	}
	quoted, err := quoteColumn(column)
	if err != nil {
		return Predicate{}, err
	}
	return Predicate{SQL: quoted + " IS NOT TRUE"}, nil
}

// WorkspaceWhere builds the multi-tenant predicate from spec §5.3:
//
//   - Personal space (WorkspaceID nil or blank):
//     workspace_id IS NULL AND user_id = $user.
//   - Team space: workspace_id = $ws; when Visibility is set, rows with NULL
//     or 'public' visibility are visible to active members, while 'private'
//     and 'owner' rows are restricted to their creator:
//     (visibility IS NULL OR visibility = 'public' OR
//     (visibility IN ('private', 'owner') AND user_id = $user)).
//     When CallerAgentVisibility is public, only NULL and 'public' rows remain.
//   - When IsDeleted is set, is_deleted IS NOT TRUE is appended.
//
// The predicate is pure SQL; team callers must verify active membership with
// RequireActiveWorkspaceMembership or use ResolveWorkspaceWhere.
func WorkspaceWhere(scope WorkspaceScope, cols WorkspaceColumns) (Predicate, error) {
	if strings.TrimSpace(scope.UserID) == "" {
		return Predicate{}, ErrEmptyUserID
	}

	workspaceColumn, err := quoteColumn(defaultIdentifier(cols.WorkspaceID, ColumnWorkspaceID))
	if err != nil {
		return Predicate{}, err
	}
	userColumn, err := quoteColumn(defaultIdentifier(cols.UserID, ColumnUserID))
	if err != nil {
		return Predicate{}, err
	}

	var visibilityColumn string
	if cols.Visibility != "" {
		visibilityColumn, err = quoteColumn(cols.Visibility)
		if err != nil {
			return Predicate{}, err
		}
	}

	clause, args := buildWorkspaceClause(scope, workspaceColumn, userColumn, visibilityColumn)
	if cols.IsDeleted != "" {
		notDeleted, err := IsNotDeleted(cols.IsDeleted)
		if err != nil {
			return Predicate{}, err
		}
		clause += " AND " + notDeleted.SQL
	}
	return Predicate{SQL: "(" + clause + ")", Args: args}, nil
}

func buildWorkspaceClause(scope WorkspaceScope, workspaceColumn, userColumn, visibilityColumn string) (string, []any) {
	workspaceID := NormalizeWorkspaceID(scope.WorkspaceID)
	if workspaceID == nil {
		return fmt.Sprintf("%s IS NULL AND %s = $1", workspaceColumn, userColumn), []any{scope.UserID}
	}

	clause := fmt.Sprintf("%s = $1", workspaceColumn)
	args := []any{*workspaceID}
	if visibilityColumn != "" {
		if scope.CallerAgentVisibility == CallerAgentVisibilityPublic {
			clause += fmt.Sprintf(" AND (%s IS NULL OR %s = '%s')",
				visibilityColumn, visibilityColumn, visibilityPublic)
		} else {
			clause += fmt.Sprintf(
				" AND (%s IS NULL OR %s = '%s' OR (%s IN ('%s', '%s') AND %s = $2))",
				visibilityColumn, visibilityColumn, visibilityPublic,
				visibilityColumn, visibilityPrivate, visibilityOwner, userColumn,
			)
			args = append(args, scope.UserID)
		}
	}
	return clause, args
}

func defaultIdentifier(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

var (
	identifierPartPattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	simpleIdentifierPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
)

func quoteColumn(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: empty identifier", ErrInvalidColumn)
	}
	parts := strings.Split(raw, ".")
	if len(parts) > 3 {
		return "", fmt.Errorf("%w: %q", ErrInvalidColumn, raw)
	}
	quoted := make([]string, len(parts))
	for i, part := range parts {
		if !identifierPartPattern.MatchString(part) {
			return "", fmt.Errorf("%w: %q", ErrInvalidColumn, raw)
		}
		if simpleIdentifierPattern.MatchString(part) {
			quoted[i] = part
		} else {
			quoted[i] = pgx.Identifier{part}.Sanitize()
		}
	}
	return strings.Join(quoted, "."), nil
}

const activeMembershipSQL = `
SELECT EXISTS (
	SELECT 1
	FROM workspace_members AS wm
	INNER JOIN workspaces AS w ON w.id = wm.workspace_id
	WHERE wm.workspace_id = $1
		AND wm.user_id = $2
		AND wm.deleted_at IS NULL
)`

// HasActiveWorkspaceMembership reports whether userID has a non-deleted
// workspace_members row for workspaceID joined to an existing workspaces row.
func HasActiveWorkspaceMembership(ctx context.Context, q QueryRower, workspaceID, userID string) (bool, error) {
	if q == nil {
		return false, ErrNilQueryRower
	}
	if strings.TrimSpace(workspaceID) == "" {
		return false, ErrEmptyWorkspaceID
	}
	if strings.TrimSpace(userID) == "" {
		return false, ErrEmptyUserID
	}
	var active bool
	if err := q.QueryRow(ctx, activeMembershipSQL, workspaceID, userID).Scan(&active); err != nil {
		return false, fmt.Errorf("postgres: query active workspace membership: %w", err)
	}
	return active, nil
}

// RequireActiveWorkspaceMembership returns ErrNotActiveWorkspaceMember unless
// HasActiveWorkspaceMembership is true.
func RequireActiveWorkspaceMembership(ctx context.Context, q QueryRower, workspaceID, userID string) error {
	active, err := HasActiveWorkspaceMembership(ctx, q, workspaceID, userID)
	if err != nil {
		return err
	}
	if !active {
		return fmt.Errorf("%w: workspace=%q user=%q", ErrNotActiveWorkspaceMember, workspaceID, userID)
	}
	return nil
}

// ResolveWorkspaceWhere validates active membership for team scopes and then
// returns WorkspaceWhere's predicate. Personal scopes never query membership.
func ResolveWorkspaceWhere(ctx context.Context, q QueryRower, scope WorkspaceScope, cols WorkspaceColumns) (Predicate, error) {
	predicate, err := WorkspaceWhere(scope, cols)
	if err != nil {
		return Predicate{}, err
	}
	if workspaceID := NormalizeWorkspaceID(scope.WorkspaceID); workspaceID != nil {
		if err := RequireActiveWorkspaceMembership(ctx, q, *workspaceID, scope.UserID); err != nil {
			return Predicate{}, err
		}
	}
	return predicate, nil
}
