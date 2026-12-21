package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

const searchAssignableMemberMaxLimit = 100

// RemovedWorkspaceMemberRecord is one soft-deleted membership joined with its
// user profile and audit attribution (baseline listRemovedMembers).
type RemovedWorkspaceMemberRecord struct {
	WorkspaceID string
	UserID      string
	Role        string
	Avatar      *string
	Email       *string
	FullName    *string
	Username    *string
	Title       *string
	RemovedAt   time.Time
	Reason      string
	RemovedBy   *string
}

// AssignableWorkspaceMemberRecord is one active member who may own a task.
type AssignableWorkspaceMemberRecord struct {
	UserID   string
	Role     string
	Nickname *string
}

// SearchAssignableMembersResult is one bounded assignee page plus the total
// match count before the limit.
type SearchAssignableMembersResult struct {
	Items []AssignableWorkspaceMemberRecord
	Total int64
}

// ListRemovedMembers lists soft-deleted memberships newest first with the
// user's profile and the audit entry that explains who removed them (or that
// they left). Owner/admin only.
func (s *WorkspaceMemberStore) ListRemovedMembers(
	ctx context.Context,
	workspaceID string,
) ([]RemovedWorkspaceMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list removed workspace members", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := requireActiveManager(ctx, s.db, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize list removed workspace members", ctx, err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT wm.workspace_id, wm.user_id, wm.role, u.avatar, u.email,
			u.full_name, u.username, wm.title, wm.deleted_at
		FROM workspace_members wm
		INNER JOIN users u ON u.id = wm.user_id
		WHERE wm.workspace_id = $1 AND wm.deleted_at IS NOT NULL
		ORDER BY wm.deleted_at DESC, wm.user_id ASC`, targetWorkspaceID)
	if err != nil {
		return nil, mapDBError("list removed workspace members", ctx, err)
	}
	removed := make([]RemovedWorkspaceMemberRecord, 0)
	userIDs := make([]string, 0)
	for rows.Next() {
		var (
			rec                     RemovedWorkspaceMemberRecord
			avatar, email, fullName sql.NullString
			username, title         sql.NullString
			removedAt               sql.NullTime
		)
		if err := rows.Scan(
			&rec.WorkspaceID, &rec.UserID, &rec.Role, &avatar, &email,
			&fullName, &username, &title, &removedAt,
		); err != nil {
			_ = rows.Close()
			return nil, mapDBError("scan removed workspace member", ctx, err)
		}
		rec.Avatar = nullableString(avatar)
		rec.Email = nullableString(email)
		rec.FullName = nullableString(fullName)
		rec.Username = nullableString(username)
		rec.Title = nullableString(title)
		if removedAt.Valid {
			rec.RemovedAt = removedAt.Time
		}
		removed = append(removed, rec)
		userIDs = append(userIDs, rec.UserID)
	}
	if err := rows.Close(); err != nil {
		return nil, mapDBError("close removed workspace members", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate removed workspace members", ctx, err)
	}
	if len(removed) == 0 {
		return removed, nil
	}

	auditRows, err := s.db.QueryContext(ctx, `
		SELECT action, user_id, resource_id, created_at
		FROM workspace_audit_logs
		WHERE workspace_id = $1
			AND action IN ('member.removed', 'member.left')
			AND resource_id = ANY($2)
		ORDER BY created_at DESC, id DESC`, targetWorkspaceID, userIDs)
	if err != nil {
		return nil, mapDBError("load member removal audit", ctx, err)
	}
	type auditEntry struct {
		action    string
		actorID   *string
		createdAt time.Time
	}
	latest := make(map[string]auditEntry)
	for auditRows.Next() {
		var (
			action     string
			actorID    sql.NullString
			resourceID sql.NullString
			createdAt  time.Time
		)
		if err := auditRows.Scan(&action, &actorID, &resourceID, &createdAt); err != nil {
			_ = auditRows.Close()
			return nil, mapDBError("scan member removal audit", ctx, err)
		}
		if !resourceID.Valid || resourceID.String == "" {
			continue
		}
		if _, exists := latest[resourceID.String]; exists {
			continue
		}
		latest[resourceID.String] = auditEntry{
			action:    action,
			actorID:   nullableString(actorID),
			createdAt: createdAt,
		}
	}
	if err := auditRows.Close(); err != nil {
		return nil, mapDBError("close member removal audit", ctx, err)
	}
	if err := auditRows.Err(); err != nil {
		return nil, mapDBError("iterate member removal audit", ctx, err)
	}
	for i := range removed {
		entry, ok := latest[removed[i].UserID]
		if !ok {
			continue
		}
		// The audit row is written after the removal commits, so it can
		// trail deleted_at by a moment but never precede it. Entries from an
		// earlier removal cycle are ignored.
		if entry.createdAt.Before(removed[i].RemovedAt.Add(-time.Second)) {
			continue
		}
		if entry.action == "member.left" {
			removed[i].Reason = "left"
		} else {
			removed[i].Reason = "removed"
			removed[i].RemovedBy = entry.actorID
		}
	}
	return removed, nil
}

// SearchAssignableMembers returns active members whose role may own a task,
// optionally narrowed by query and capped by limit (baseline
// WorkspaceMemberModel.searchAssignableMembers).
func (s *WorkspaceMemberStore) SearchAssignableMembers(
	ctx context.Context,
	workspaceID string,
	query string,
	limit int32,
) (*SearchAssignableMembersResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("search assignable workspace members", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize search assignable members", ctx, err)
	}
	if limit < 0 || limit > searchAssignableMemberMaxLimit {
		return nil, fmt.Errorf("%w: limit must be between 0 and %d", ErrInvalidInput, searchAssignableMemberMaxLimit)
	}
	if limit == 0 {
		limit = 50
	}
	args := []any{targetWorkspaceID, []string{core.RoleOwner, core.RoleAdmin, core.RoleMember}}
	where := `
		wm.workspace_id = $1
		AND wm.deleted_at IS NULL
		AND wm.role = ANY($2)`
	if q := strings.TrimSpace(query); q != "" {
		pattern := "%" + escapeLikePattern(q) + "%"
		args = append(args, q, pattern)
		where += `
			AND (
				lower(u.id) = lower($3)
				OR COALESCE(NULLIF(btrim(wm.config->>'nickname'), ''), '') ILIKE $4
				OR COALESCE(u.full_name, '') ILIKE $4
				OR COALESCE(u.username, '') ILIKE $4
				OR COALESCE(u.email, '') ILIKE $4
			)`
	}
	var total int64
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM workspace_members wm
		INNER JOIN users u ON u.id = wm.user_id
		WHERE `+where, args...).Scan(&total); err != nil {
		return nil, mapDBError("count assignable workspace members", ctx, err)
	}
	args = append(args, limit)
	limitArg := len(args)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT wm.user_id, wm.role, NULLIF(btrim(wm.config->>'nickname'), '')
		FROM workspace_members wm
		INNER JOIN users u ON u.id = wm.user_id
		WHERE %s
		ORDER BY COALESCE(NULLIF(btrim(wm.config->>'nickname'), ''), u.full_name) ASC NULLS LAST,
			u.username ASC NULLS LAST,
			wm.user_id ASC
		LIMIT $%d`, where, limitArg), args...)
	if err != nil {
		return nil, mapDBError("search assignable workspace members", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]AssignableWorkspaceMemberRecord, 0)
	for rows.Next() {
		var (
			rec      AssignableWorkspaceMemberRecord
			nickname sql.NullString
		)
		if err := rows.Scan(&rec.UserID, &rec.Role, &nickname); err != nil {
			return nil, mapDBError("scan assignable workspace member", ctx, err)
		}
		rec.Nickname = nullableString(nickname)
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate assignable workspace members", ctx, err)
	}
	return &SearchAssignableMembersResult{Items: items, Total: total}, nil
}
