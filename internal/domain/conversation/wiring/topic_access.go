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
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

// TopicAccessGuardOptions configures a per-request TopicAccessGuard.
type TopicAccessGuardOptions struct {
	UserID      string
	WorkspaceID string
	Clock       func() time.Time
}

// TopicAccessGuard implements conversation/app.TopicAccessGuard over
// PostgreSQL: workspace topic visibility / agent / agentGroup resource
// permissions reuse the identity PermissionEvaluator + loader, and restricted
// knowledge base content checks reuse knowledge/wiring.KnowledgeBaseAccess.
type TopicAccessGuard struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
	evaluator   identity.PermissionEvaluator
}

var _ conversationapp.TopicAccessGuard = (*TopicAccessGuard)(nil)

// NewTopicAccessGuard builds a per-request topic access guard.
func NewTopicAccessGuard(db *sql.DB, opts TopicAccessGuardOptions) *TopicAccessGuard {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TopicAccessGuard{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: strings.TrimSpace(opts.WorkspaceID),
		now:         now,
		evaluator:   identity.NewPermissionEvaluator(),
	}
}

type topicResourceTarget struct {
	resourceType identity.ResourceType
	resourceID   string
}

// CanViewTopic mirrors canViewTopic in
// apps/server/src/routers/lambda/_helpers/conversationResourceGuard.ts:
// personal topics pass; a foreign workspace fails closed; a set topic
// visibility decides when private/public (private only for its creator);
// otherwise the owning agent/group (and an agent's virtual parent groups, or
// the legacy session's agent) must grant `view` through the identity
// permission evaluator.
func (g *TopicAccessGuard) CanViewTopic(
	ctx context.Context,
	topic *store.TopicRecord,
) (bool, error) {
	if topic == nil {
		return false, nil
	}
	if topic.WorkspaceID == nil || strings.TrimSpace(*topic.WorkspaceID) == "" {
		return true, nil
	}
	topicWorkspace := strings.TrimSpace(*topic.WorkspaceID)
	if g.workspaceID == "" || topicWorkspace != g.workspaceID {
		return false, nil
	}
	if topic.Visibility != nil {
		switch strings.TrimSpace(*topic.Visibility) {
		case "private":
			return topic.UserID == g.userID, nil
		case "public":
			return true, nil
		}
	}

	targets, err := g.resolveTopicTargets(ctx, topic)
	if err != nil {
		return false, err
	}
	for _, target := range targets {
		allowed, decisionErr := g.canViewResource(ctx, target)
		if decisionErr != nil {
			return false, decisionErr
		}
		if !allowed {
			return false, nil
		}
	}
	return true, nil
}

func (g *TopicAccessGuard) resolveTopicTargets(
	ctx context.Context,
	topic *store.TopicRecord,
) ([]topicResourceTarget, error) {
	if g.db == nil {
		return nil, store.ErrNilDB
	}
	targets := make([]topicResourceTarget, 0, 3)
	seen := make(map[string]struct{}, 3)
	add := func(resourceType identity.ResourceType, id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		key := string(resourceType) + ":" + id
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		targets = append(targets, topicResourceTarget{resourceType: resourceType, resourceID: id})
	}

	hasGroup := topic.GroupID != nil && strings.TrimSpace(*topic.GroupID) != ""
	hasAgent := topic.AgentID != nil && strings.TrimSpace(*topic.AgentID) != ""
	if hasGroup {
		add(identity.ResourceAgentGroup, *topic.GroupID)
	}
	if hasAgent {
		add(identity.ResourceAgent, *topic.AgentID)
	}
	if !hasGroup && !hasAgent && topic.SessionID != nil && strings.TrimSpace(*topic.SessionID) != "" {
		rows, err := g.db.QueryContext(ctx, `
			SELECT DISTINCT agent_id FROM agents_to_sessions WHERE session_id = $1
			ORDER BY agent_id`, strings.TrimSpace(*topic.SessionID))
		if err != nil {
			return nil, fmt.Errorf("conversation/wiring: resolve topic session agent: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var agentID string
			if scanErr := rows.Scan(&agentID); scanErr != nil {
				return nil, fmt.Errorf("conversation/wiring: scan topic session agent: %w", scanErr)
			}
			add(identity.ResourceAgent, agentID)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("conversation/wiring: iterate topic session agents: %w", err)
		}
	}

	agentIDs := make([]string, 0, 1)
	for _, target := range targets {
		if target.resourceType == identity.ResourceAgent {
			agentIDs = append(agentIDs, target.resourceID)
		}
	}
	for _, agentID := range agentIDs {
		rows, err := g.db.QueryContext(ctx, `
			SELECT DISTINCT cga.chat_group_id
			FROM chat_groups_agents cga
			INNER JOIN agents a ON a.id = cga.agent_id
			WHERE cga.agent_id = $1
			  AND cga.workspace_id = $2
			  AND a.virtual = true
			  AND a.is_deleted IS NOT TRUE
			ORDER BY cga.chat_group_id`, agentID, g.workspaceID)
		if err != nil {
			return nil, fmt.Errorf("conversation/wiring: resolve topic parent groups: %w", err)
		}
		for rows.Next() {
			var groupID string
			if scanErr := rows.Scan(&groupID); scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("conversation/wiring: scan topic parent group: %w", scanErr)
			}
			add(identity.ResourceAgentGroup, groupID)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("conversation/wiring: iterate topic parent groups: %w", err)
		}
		_ = rows.Close()
	}
	return targets, nil
}

func (g *TopicAccessGuard) canViewResource(
	ctx context.Context,
	target topicResourceTarget,
) (bool, error) {
	meta, found, err := g.loadResourceMeta(ctx, target)
	if err != nil {
		return false, err
	}
	if !found || meta.Deleted {
		// getResourceMeta returns null for missing/trashed rows and the guard skips it.
		return true, nil
	}
	if meta.WorkspaceID != g.workspaceID {
		return true, nil
	}
	membership, codes, err := g.loadMembershipAndCodes(ctx)
	if err != nil {
		return false, err
	}
	general, err := g.loadGeneralAccess(ctx, target)
	if err != nil {
		return false, err
	}
	grant, err := g.loadCollaboratorGrant(ctx, target)
	if err != nil {
		return false, err
	}
	decision := g.evaluator.Evaluate(identity.PermissionRequest{
		Actor: identity.Actor{UserID: g.userID, PermissionCodes: codes},
		Workspace: identity.WorkspaceContext{
			WorkspaceID: g.workspaceID,
			Membership:  membership,
		},
		Resource:          meta.ResourceMeta,
		Action:            identity.ActionView,
		GeneralAccess:     general,
		CollaboratorGrant: grant,
	})
	return decision.Allowed, nil
}

type topicResourceMeta struct {
	identity.ResourceMeta
	Deleted bool
}

func (g *TopicAccessGuard) loadResourceMeta(
	ctx context.Context,
	target topicResourceTarget,
) (topicResourceMeta, bool, error) {
	var (
		meta        topicResourceMeta
		ownerID     string
		workspaceID sql.NullString
		visibility  string
		isDeleted   sql.NullBool
		deletedAt   sql.NullTime
	)
	var err error
	switch target.resourceType {
	case identity.ResourceAgent:
		var (
			slug    sql.NullString
			virtual sql.NullBool
		)
		err = g.db.QueryRowContext(ctx, `
			SELECT user_id, workspace_id, COALESCE(visibility, '')::text,
			       slug, virtual, is_deleted, deleted_at
			FROM agents WHERE id = $1 LIMIT 1`, target.resourceID).
			Scan(&ownerID, &workspaceID, &visibility, &slug, &virtual, &isDeleted, &deletedAt)
		if err == nil {
			meta.Slug = slug.String
			meta.Virtual = virtual.Valid && virtual.Bool
		}
	case identity.ResourceAgentGroup:
		err = g.db.QueryRowContext(ctx, `
			SELECT user_id, workspace_id, COALESCE(visibility, '')::text,
			       is_deleted, deleted_at
			FROM chat_groups WHERE id = $1 LIMIT 1`, target.resourceID).
			Scan(&ownerID, &workspaceID, &visibility, &isDeleted, &deletedAt)
	default:
		return meta, false, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return meta, false, nil
	}
	if err != nil {
		return meta, false, fmt.Errorf("conversation/wiring: load %s meta: %w", target.resourceType, err)
	}
	meta.Type = target.resourceType
	meta.ID = target.resourceID
	meta.OwnerID = ownerID
	meta.WorkspaceID = workspaceID.String
	meta.Visibility = identity.ResourceVisibility(visibility)
	meta.Deleted = (isDeleted.Valid && isDeleted.Bool) || deletedAt.Valid
	return meta, true, nil
}

func (g *TopicAccessGuard) loadMembershipAndCodes(
	ctx context.Context,
) (identity.WorkspaceMembership, []string, error) {
	var rawRole, primaryOwner string
	err := g.db.QueryRowContext(ctx, `
		SELECT wm.role::text, w.primary_owner_id
		FROM workspace_members AS wm
		INNER JOIN workspaces AS w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
		LIMIT 1`, g.workspaceID, g.userID).Scan(&rawRole, &primaryOwner)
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
		IsPrimaryOwner: primaryOwner == g.userID,
	}
	rows, err := g.db.QueryContext(ctx, `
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
		ORDER BY code COLLATE "C"`, g.userID, g.now())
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
		rawRole, membership.IsPrimaryOwner, grants, g.now(),
	)
	return membership, codes, nil
}

func (g *TopicAccessGuard) loadGeneralAccess(
	ctx context.Context,
	target topicResourceTarget,
) (*identity.AccessLevel, error) {
	var level string
	err := g.db.QueryRowContext(ctx, `
		SELECT access_level::text FROM resource_permissions
		WHERE workspace_id = $1 AND resource_type = $2
		  AND resource_id = $3 AND user_id IS NULL
		LIMIT 1`, g.workspaceID, string(target.resourceType), target.resourceID).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("conversation/wiring: load general access: %w", err)
	}
	access := identity.AccessLevel(level)
	return &access, nil
}

func (g *TopicAccessGuard) loadCollaboratorGrant(
	ctx context.Context,
	target topicResourceTarget,
) (*identity.AccessLevel, error) {
	var level string
	err := g.db.QueryRowContext(ctx, `
		SELECT access_level::text FROM resource_permissions
		WHERE workspace_id = $1 AND resource_type = $2
		  AND resource_id = $3 AND user_id = $4
		LIMIT 1`, g.workspaceID, string(target.resourceType), target.resourceID, g.userID).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("conversation/wiring: load collaborator grant: %w", err)
	}
	access := identity.AccessLevel(level)
	return &access, nil
}

// AssertContentsAllowed mirrors assertContentsNotInRestrictedKnowledgeBase for
// the documents/files referenced by a topic. Personal scope passes through
// inside KnowledgeBaseAccess.
func (g *TopicAccessGuard) AssertContentsAllowed(ctx context.Context, ids []string) error {
	if g.workspaceID == "" || len(ids) == 0 {
		return nil
	}
	access := knowledgewiring.NewKnowledgeBaseAccess(
		g.db, knowledgewiring.WithKnowledgeBaseAccessClock(g.now),
	)
	err := access.AssertContentsNotInRestrictedKnowledgeBaseForScope(
		ctx, g.userID, g.workspaceID, ids,
	)
	if err == nil {
		return nil
	}
	if knowledgewiring.IsForbiddenError(err) {
		return conversationapp.NewTopicContentForbiddenError(err.Error())
	}
	return err
}
