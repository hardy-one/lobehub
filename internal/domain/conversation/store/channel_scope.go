package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ChannelStore is the PostgreSQL store for public.channels,
// public.channel_members, public.channel_messages, public.channel_threads,
// public.channel_message_reactions, public.channel_message_pins and
// public.channel_message_favorites. It is immutable after construction and
// safe for concurrent use; construct one per request so UserID and WorkspaceID
// never leak across requests.
type ChannelStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewChannelStore creates a per-request channel store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewChannelStore(db *sql.DB, opts ChannelStoreOptions) *ChannelStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ChannelStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

// workspaceMembershipSQL fences workspace mode to active workspace_members
// rows so non-members cannot read or mutate workspace channels. Personal mode
// has no fence.
func (s *ChannelStore) workspaceMembershipSQL(b *queryBuilder) string {
	if s.workspaceID == "" {
		return ""
	}
	return fmt.Sprintf(
		"EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.workspace_id = %s AND wm.user_id = %s AND wm.deleted_at IS NULL)",
		b.add(s.workspaceID), b.add(s.userID),
	)
}

// requireWorkspaceWriteAccess requires an active workspace_members row with
// at least the member role for workspace-scoped writes (viewer cannot write).
// Personal mode passes through.
func (s *ChannelStore) requireWorkspaceWriteAccess(ctx context.Context, q dbTX, op string) error {
	if s.workspaceID == "" {
		return nil
	}
	b := &queryBuilder{}
	wsExpr := b.add(s.workspaceID)
	userExpr := b.add(s.userID)
	var role sql.NullString
	err := q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT role FROM workspace_members
		WHERE workspace_id = %s AND user_id = %s AND deleted_at IS NULL LIMIT 1`,
		wsExpr, userExpr), b.args...).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return channelForbiddenError(op, "caller is not an active workspace member")
	}
	if err != nil {
		return mapDBError(op+" resolve workspace role", ctx, err)
	}
	switch strings.ToLower(strings.TrimSpace(role.String)) {
	case "owner", "admin", "member":
		return nil
	default:
		return channelForbiddenError(op, "workspace viewer cannot modify channels")
	}
}

// validateWorkspaceMemberReference requires the target user to be an active
// member of the caller's workspace so channels never add workspace outsiders.
func (s *ChannelStore) validateWorkspaceMemberReference(ctx context.Context, q dbTX, op, userID string) error {
	if s.workspaceID == "" {
		return nil
	}
	b := &queryBuilder{}
	wsExpr := b.add(s.workspaceID)
	userExpr := b.add(userID)
	var found int
	err := q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT 1 FROM workspace_members
		WHERE workspace_id = %s AND user_id = %s AND deleted_at IS NULL LIMIT 1`,
		wsExpr, userExpr), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "user is not an active workspace member")
	}
	if err != nil {
		return mapDBError(op+" validate workspace member", ctx, err)
	}
	return nil
}

// channelBoundarySQL renders the personal/workspace scope boundary for a table
// carrying workspace_id and optional soft-delete columns. Personal scope
// (workspaceID empty) matches workspace_id IS NULL; workspace scope matches
// workspace_id = caller workspace plus an active workspace membership fence.
// Channel membership is enforced separately.
func (s *ChannelStore) channelBoundarySQL(b *queryBuilder, table string, includeDeleted bool) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	var cond string
	if s.workspaceID == "" {
		cond = prefix + "workspace_id IS NULL"
	} else {
		cond = prefix + "workspace_id = " + b.add(s.workspaceID) + " AND " + s.workspaceMembershipSQL(b)
	}
	if !includeDeleted {
		cond += " AND " + prefix + "is_deleted IS NOT TRUE"
	}
	return "(" + cond + ")"
}

// channelAccessSQL requires the caller's active user membership in addition to
// the personal/workspace boundary. Non-members are treated as if the channel
// does not exist (no existence leak).
func (s *ChannelStore) channelAccessSQL(b *queryBuilder, table string, includeDeleted bool) string {
	boundary := s.channelBoundarySQL(b, table, includeDeleted)
	member := fmt.Sprintf(
		"EXISTS (SELECT 1 FROM channel_members cm WHERE cm.channel_id = %s.id AND cm.actor_type = 'user' AND cm.user_id = %s AND cm.status = 'active')",
		table, b.add(s.userID),
	)
	return "(" + boundary + " AND " + member + ")"
}

// loadChannelAccess resolves one channel inside caller scope plus the caller's
// active user member row. It returns (nil, nil, nil) when the channel is
// missing, soft-deleted (unless includeDeleted), in another workspace/scope,
// or the caller is not an active member.
func (s *ChannelStore) loadChannelAccess(
	ctx context.Context,
	q dbTX,
	op, channelID string,
	includeDeleted bool,
) (*ChannelRecord, *ChannelMemberRecord, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(channelID)
	scope := s.channelBoundarySQL(b, "channels", includeDeleted)
	query := fmt.Sprintf(
		`SELECT %s FROM channels WHERE channels.id = %s AND %s LIMIT 1`,
		channelColumns, idExpr, scope,
	)
	rec, err := scanChannel(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, mapDBError(op, ctx, err)
	}

	mb := &queryBuilder{}
	channelExpr := mb.add(channelID)
	userExpr := mb.add(s.userID)
	memberQuery := fmt.Sprintf(
		`SELECT %s FROM channel_members WHERE channel_id = %s AND actor_type = 'user' AND user_id = %s AND status = 'active' LIMIT 1`,
		channelMemberColumns, channelExpr, userExpr,
	)
	member, err := scanChannelMember(q.QueryRowContext(ctx, memberQuery, mb.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, mapDBError(op+" load channel member", ctx, err)
	}
	return rec, member, nil
}

func (s *ChannelStore) requireChannelAccess(
	ctx context.Context,
	q dbTX,
	op, channelID string,
) (*ChannelRecord, *ChannelMemberRecord, error) {
	rec, member, err := s.loadChannelAccess(ctx, q, op, channelID, false)
	if err != nil {
		return nil, nil, err
	}
	if rec == nil || member == nil {
		return nil, nil, channelNotFoundError(op, ErrChannelNotFound, "channel is missing, deleted or outside caller scope")
	}
	return rec, member, nil
}

// bumpChannelVersion locks and advances the channel's sync version (and
// optionally its message sequence), returning the new sequence/version.
func (s *ChannelStore) bumpChannelVersion(
	ctx context.Context,
	q dbTX,
	op, channelID string,
	advanceSequence bool,
) (int, int64, error) {
	now := s.now()
	var query string
	if advanceSequence {
		query = `UPDATE channels SET sequence = sequence + 1, version = version + 1, updated_at = $2 WHERE id = $1 RETURNING sequence, version`
	} else {
		query = `UPDATE channels SET version = version + 1, updated_at = $2 WHERE id = $1 RETURNING sequence, version`
	}
	var sequence int
	var version int64
	err := q.QueryRowContext(ctx, query, channelID, now).Scan(&sequence, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, channelNotFoundError(op, ErrChannelNotFound, "channel disappeared while locking")
	}
	if err != nil {
		return 0, 0, mapDBError(op+" bump channel version", ctx, err)
	}
	return sequence, version, nil
}

func (s *ChannelStore) validateUserReference(ctx context.Context, q dbTX, op, userID string) error {
	b := &queryBuilder{}
	idExpr := b.add(userID)
	var found int
	err := q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT 1 FROM users WHERE id = %s`, idExpr), b.args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "user reference is missing")
	}
	if err != nil {
		return mapDBError(op+" validate user reference", ctx, err)
	}
	return nil
}

func (s *ChannelStore) validateAgentReference(ctx context.Context, q dbTX, op, agentID string) error {
	b := &queryBuilder{}
	idExpr := b.add(agentID)
	scope := b.workspaceScopeQualified("agents", s.userID, s.workspaceID, true, true, false)
	var found int
	err := q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT 1 FROM agents WHERE agents.id = %s AND %s`, idExpr, scope), b.args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "agent reference is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate agent reference", ctx, err)
	}
	return nil
}

func (s *ChannelStore) validateProjectReference(ctx context.Context, q dbTX, op, projectID string) error {
	b := &queryBuilder{}
	idExpr := b.add(projectID)
	scope := b.workspaceScopeQualified("projects", s.userID, s.workspaceID, true, true, false)
	var found int
	err := q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT 1 FROM projects WHERE projects.id = %s AND %s`, idExpr, scope), b.args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "project reference is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate project reference", ctx, err)
	}
	return nil
}

func (s *ChannelStore) validateChannelReference(ctx context.Context, q dbTX, op, channelID string) error {
	b := &queryBuilder{}
	idExpr := b.add(channelID)
	scope := s.channelBoundarySQL(b, "channels", false)
	var found int
	err := q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT 1 FROM channels WHERE channels.id = %s AND %s`, idExpr, scope), b.args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "channel reference is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate channel reference", ctx, err)
	}
	return nil
}

// validateChannelMemberIDs ensures every id names an existing member row of
// the same channel, preventing cross-channel references from being stored.
func (s *ChannelStore) validateChannelMemberIDs(
	ctx context.Context,
	q dbTX,
	op, channelID string,
	ids []string,
) error {
	if len(ids) == 0 {
		return nil
	}
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	query := fmt.Sprintf(
		`SELECT count(*) FROM channel_members WHERE channel_id = %s AND id::text IN (%s)`,
		channelExpr, strings.Join(placeholders, ", "),
	)
	var count int
	if err := q.QueryRowContext(ctx, query, b.args...).Scan(&count); err != nil {
		return mapDBError(op+" validate channel member references", ctx, err)
	}
	if count != len(ids) {
		return referenceError(op, "member reference is missing or belongs to another channel")
	}
	return nil
}
