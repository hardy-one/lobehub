package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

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

// workspaceScope mirrors buildWorkspaceWhere for a table carrying user_id,
// workspace_id, visibility and is_deleted (public.topics, agents, chat_groups):
//
//   - personal mode: user_id = caller AND workspace_id IS NULL;
//   - workspace mode: workspace_id = ws AND (visibility IS NULL OR
//     visibility = 'public' OR (visibility IN ('private','owner') AND
//     user_id = caller));
//   - not trashed: is_deleted IS NOT TRUE unless includeTrashed.
func (b *queryBuilder) workspaceScope(
	userID string,
	workspaceID string,
	includeTrashed bool,
) string {
	if workspaceID == "" {
		cond := fmt.Sprintf("user_id = %s AND workspace_id IS NULL", b.add(userID))
		if !includeTrashed {
			cond += " AND is_deleted IS NOT TRUE"
		}
		return "(" + cond + ")"
	}
	workspace := b.add(workspaceID)
	user := b.add(userID)
	cond := fmt.Sprintf(
		`workspace_id = %s AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = %s))`,
		workspace, user,
	)
	if !includeTrashed {
		cond += " AND is_deleted IS NOT TRUE"
	}
	return "(" + cond + ")"
}

// sessionScope mirrors buildWorkspaceWhere for sessions (which has no
// visibility or soft-delete columns).
func (b *queryBuilder) sessionScope(userID string, workspaceID string) string {
	if workspaceID == "" {
		return fmt.Sprintf("(user_id = %s AND workspace_id IS NULL)", b.add(userID))
	}
	return fmt.Sprintf("(workspace_id = %s)", b.add(workspaceID))
}

// ownershipSQL mirrors TopicModelContext.ownership:
// workspaceScope(includeTrashed=false) AND (sender_id IS NULL unless the store
// opted in with IncludeShareVisitor).
func (s *TopicStore) ownershipSQL(b *queryBuilder) string {
	scope := b.workspaceScope(s.userID, s.workspaceID, false)
	if s.includeShareVisitor {
		return scope
	}
	return "(" + scope + " AND sender_id IS NULL)"
}

// trashScopeSQL mirrors TopicModelContext.trashScope:
// workspaceScope(includeTrashed=true) AND (sender_id IS NULL unless opted in).
func (s *TopicStore) trashScopeSQL(b *queryBuilder) string {
	scope := b.workspaceScope(s.userID, s.workspaceID, true)
	if s.includeShareVisitor {
		return scope
	}
	return "(" + scope + " AND sender_id IS NULL)"
}

// mineSQL mirrors TopicModelContext.mine (workspaceScope + user_id) combined
// with notShareVisitor, as used by creator-restricted sweeps.
func (s *TopicStore) mineSQL(b *queryBuilder) string {
	scope := b.workspaceScope(s.userID, s.workspaceID, false)
	cond := fmt.Sprintf("(%s AND user_id = %s)", scope, b.add(s.userID))
	if s.includeShareVisitor {
		return cond
	}
	return "(" + cond + " AND sender_id IS NULL)"
}

func (s *TopicStore) sweepScopeSQL(b *queryBuilder, restrictToCreator bool) string {
	if restrictToCreator {
		return s.mineSQL(b)
	}
	return s.ownershipSQL(b)
}

type dbTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type topicReferences struct {
	SessionID *string
	AgentID   *string
	GroupID   *string
}

// validateReferences performs the minimal association check for topic writes:
// a referenced session, agent or group must exist inside the caller's scope.
// The raw Drizzle TopicModel relies on foreign keys only; the server routers
// resolve targets and reject cross-scope references before reaching the model,
// so this check keeps cross-tenant associations from being written through the
// store while staying independent of RBAC/workspace role tables. Missing
// references return ErrReferenceViolation. Projects and project directories are
// left to their foreign keys (they have no visibility column on the directory
// table); see README gaps.
func (s *TopicStore) validateReferences(
	ctx context.Context,
	q dbTX,
	op string,
	refs topicReferences,
) error {
	if refs.SessionID != nil {
		b := &queryBuilder{}
		id := b.add(*refs.SessionID)
		scope := b.sessionScope(s.userID, s.workspaceID)
		query := fmt.Sprintf(`SELECT 1 FROM sessions WHERE id = %s AND %s`, id, scope)
		var found int
		err := q.QueryRowContext(ctx, query, b.args...).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return referenceError(op, "session reference is missing or outside scope")
		}
		if err != nil {
			return mapDBError(op+" validate session reference", ctx, err)
		}
	}
	if refs.AgentID != nil {
		b := &queryBuilder{}
		id := b.add(*refs.AgentID)
		scope := b.workspaceScope(s.userID, s.workspaceID, false)
		query := fmt.Sprintf(`SELECT 1 FROM agents WHERE id = %s AND %s`, id, scope)
		var found int
		err := q.QueryRowContext(ctx, query, b.args...).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return referenceError(op, "agent reference is missing or outside scope")
		}
		if err != nil {
			return mapDBError(op+" validate agent reference", ctx, err)
		}
	}
	if refs.GroupID != nil {
		b := &queryBuilder{}
		id := b.add(*refs.GroupID)
		scope := b.workspaceScope(s.userID, s.workspaceID, false)
		query := fmt.Sprintf(`SELECT 1 FROM chat_groups WHERE id = %s AND %s`, id, scope)
		var found int
		err := q.QueryRowContext(ctx, query, b.args...).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return referenceError(op, "group reference is missing or outside scope")
		}
		if err != nil {
			return mapDBError(op+" validate group reference", ctx, err)
		}
	}
	return nil
}
