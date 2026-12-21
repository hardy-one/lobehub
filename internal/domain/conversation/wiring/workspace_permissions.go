package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	conversationapp "github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
)

// loadWorkspaceMembershipAndCodes resolves the caller's active membership and
// effective workspace permission codes (built-in role matrix unioned with
// active global DB grants), mirroring RbacModel.getUserPermissions +
// getWorkspaceScopedPermissionMatches.
func loadWorkspaceMembershipAndCodes(
	ctx context.Context,
	db *sql.DB,
	userID string,
	workspaceID string,
	now time.Time,
) (identity.WorkspaceMembership, []string, error) {
	if db == nil {
		return identity.WorkspaceMembership{}, nil, store.ErrNilDB
	}
	var rawRole, primaryOwner string
	err := db.QueryRowContext(ctx, `
		SELECT wm.role::text, w.primary_owner_id
		FROM workspace_members AS wm
		INNER JOIN workspaces AS w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
		LIMIT 1`, workspaceID, userID).Scan(&rawRole, &primaryOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.WorkspaceMembership{State: identity.MembershipStateNonMember}, nil, nil
	}
	if err != nil {
		return identity.WorkspaceMembership{}, nil, fmt.Errorf(
			"conversation/wiring: load workspace membership: %w", err,
		)
	}
	membership := identity.WorkspaceMembership{
		State:          identity.MembershipStateActive,
		RawRole:        rawRole,
		IsPrimaryOwner: primaryOwner == userID,
	}
	rows, err := db.QueryContext(ctx, `
		SELECT code FROM (
			SELECT DISTINCT p.code::text AS code
			FROM rbac_user_roles AS ur
			INNER JOIN rbac_roles AS r ON r.id = ur.role_id
			INNER JOIN rbac_role_permissions AS rp ON rp.role_id = r.id
			INNER JOIN rbac_permissions AS p ON p.id = rp.permission_id
			WHERE ur.user_id = $1::text
			  AND ur.workspace_id IS NULL
			  AND r.is_active = true
			  AND p.is_active = true
			  AND (ur.expires_at IS NULL OR ur.expires_at > $2::timestamptz)
		) AS effective_codes
		ORDER BY code COLLATE "C"`, userID, now)
	if err != nil {
		return identity.WorkspaceMembership{}, nil, fmt.Errorf(
			"conversation/wiring: load permission codes: %w", err,
		)
	}
	defer func() { _ = rows.Close() }()
	grants := make([]identity.PermissionGrant, 0)
	for rows.Next() {
		var code string
		if scanErr := rows.Scan(&code); scanErr != nil {
			return identity.WorkspaceMembership{}, nil, fmt.Errorf(
				"conversation/wiring: scan permission code: %w", scanErr,
			)
		}
		grants = append(grants, identity.PermissionGrant{
			Code:             code,
			RoleActive:       true,
			PermissionActive: true,
		})
	}
	if err := rows.Err(); err != nil {
		return identity.WorkspaceMembership{}, nil, fmt.Errorf(
			"conversation/wiring: iterate permission codes: %w", err,
		)
	}
	codes := identity.ResolveWorkspacePermissionCodes(
		rawRole, membership.IsPrimaryOwner, grants, now,
	)
	return membership, codes, nil
}

// TopicCommentPermissionGuardOptions configures a per-request comment
// moderation permission guard.
type TopicCommentPermissionGuardOptions struct {
	UserID      string
	WorkspaceID string
	Clock       func() time.Time
}

// TopicCommentPermissionGuard resolves topic_comment:delete:all and
// topic_comment:restore:all for the caller's active workspace membership.
type TopicCommentPermissionGuard struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

var _ conversationapp.TopicCommentPermissionGuard = (*TopicCommentPermissionGuard)(nil)

// NewTopicCommentPermissionGuard builds a per-request comment permission guard.
func NewTopicCommentPermissionGuard(
	db *sql.DB,
	opts TopicCommentPermissionGuardOptions,
) *TopicCommentPermissionGuard {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TopicCommentPermissionGuard{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: strings.TrimSpace(opts.WorkspaceID),
		now:         now,
	}
}

// TopicCommentPermissions resolves the caller's moderation capabilities. Any
// non-member (or non-workspace actor) receives no capabilities.
func (g *TopicCommentPermissionGuard) TopicCommentPermissions(
	ctx context.Context,
) (conversationapp.TopicCommentPermissions, error) {
	if g == nil || g.db == nil {
		return conversationapp.TopicCommentPermissions{}, store.ErrNilDB
	}
	if g.userID == "" || g.workspaceID == "" {
		return conversationapp.TopicCommentPermissions{}, nil
	}
	membership, codes, err := loadWorkspaceMembershipAndCodes(
		ctx, g.db, g.userID, g.workspaceID, g.now(),
	)
	if err != nil {
		return conversationapp.TopicCommentPermissions{}, err
	}
	if membership.State != identity.MembershipStateActive {
		return conversationapp.TopicCommentPermissions{}, nil
	}
	granted := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		granted[code] = struct{}{}
	}
	_, canModerate := granted["topic_comment:delete:all"]
	_, canRestore := granted["topic_comment:restore:all"]
	return conversationapp.TopicCommentPermissions{
		ModerateDelete: canModerate,
		RestoreAny:     canRestore,
	}, nil
}
