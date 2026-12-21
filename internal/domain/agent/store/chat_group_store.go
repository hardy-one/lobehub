package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const chatGroupColumns = `id, title, description, config, client_id, user_id, pinned,
	accessed_at, created_at, updated_at, group_id, avatar, background_color,
	content, editor_data, market_identifier, workspace_id, visibility,
	deleted_at, is_deleted`

const chatGroupMemberColumns = `chat_group_id, agent_id, user_id, enabled,
	"order", role, accessed_at, created_at, updated_at, workspace_id`

// ChatGroupStoreOptions configures a per-request ChatGroupStore.
type ChatGroupStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateChatGroupInput is the writable payload for public.chat_groups.
type CreateChatGroupInput struct {
	Title           string
	Description     *string
	Config          map[string]any
	Avatar          *string
	BackgroundColor *string
	Content         *string
	Visibility      string
}

// ChatGroupUpdate patches mutable chat group fields.
type ChatGroupUpdate struct {
	Title           Optional[*string]
	Description     Optional[*string]
	Config          Optional[map[string]any]
	Avatar          Optional[*string]
	BackgroundColor Optional[*string]
	Content         Optional[*string]
	Visibility      Optional[string]
}

// ChatGroupRecord mirrors one row of public.chat_groups.
type ChatGroupRecord struct {
	ID               string
	Title            *string
	Description      *string
	Config           map[string]any
	ClientID         *string
	UserID           string
	Pinned           bool
	AccessedAt       time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
	GroupID          *string
	Avatar           *string
	BackgroundColor  *string
	Content          *string
	EditorData       any
	MarketIdentifier *string
	WorkspaceID      *string
	Visibility       string
	DeletedAt        *time.Time
	IsDeleted        *bool
}

// ChatGroupMemberRecord mirrors one row of public.chat_groups_agents.
type ChatGroupMemberRecord struct {
	ChatGroupID string
	AgentID     string
	UserID      string
	Enabled     bool
	Order       int32
	Role        string
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	WorkspaceID *string
}

// AddChatGroupMemberInput is the payload for adding an agent to a group.
type AddChatGroupMemberInput struct {
	AgentID string
	Role    string
	Order   *int32
}

// ChatGroupStore is the PostgreSQL store for public.chat_groups and
// public.chat_groups_agents.
type ChatGroupStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewChatGroupStore creates a per-request chat group store.
func NewChatGroupStore(db *sql.DB, opts ChatGroupStoreOptions) *ChatGroupStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ChatGroupStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *ChatGroupStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func (s *ChatGroupStore) workspaceArg() any {
	if s.workspaceID == "" {
		return nil
	}
	return s.workspaceID
}

func (s *ChatGroupStore) groupVisibilityCondition(b *queryBuilder, alias string) string {
	col := func(name string) string {
		if alias == "" {
			return name
		}
		return alias + "." + name
	}
	if s.workspaceID == "" {
		return fmt.Sprintf("%s = %s AND %s IS NULL", col("user_id"), b.add(s.userID), col("workspace_id"))
	}
	return fmt.Sprintf(
		"%s = %s AND (%s IS NULL OR %s = 'public' OR (%s IN ('private', 'owner') AND %s = %s))",
		col("workspace_id"), b.add(s.workspaceID),
		col("visibility"), col("visibility"),
		col("visibility"), col("user_id"), b.add(s.userID),
	)
}

func (s *ChatGroupStore) agentVisibilityCondition(b *queryBuilder, alias string) string {
	col := func(name string) string {
		if alias == "" {
			return name
		}
		return alias + "." + name
	}
	if s.workspaceID == "" {
		return fmt.Sprintf("%s = %s AND %s IS NULL", col("user_id"), b.add(s.userID), col("workspace_id"))
	}
	return fmt.Sprintf(
		"%s = %s AND (%s IS NULL OR %s = 'public' OR (%s IN ('private', 'owner') AND %s = %s))",
		col("workspace_id"), b.add(s.workspaceID),
		col("visibility"), col("visibility"),
		col("visibility"), col("user_id"), b.add(s.userID),
	)
}

func (s *ChatGroupStore) requireGroupEditor(
	ctx context.Context,
	group *ChatGroupRecord,
) error {
	if s.workspaceID == "" {
		if group.UserID != s.userID {
			return ErrNotFound
		}
		return nil
	}
	role, err := NewMembershipStore(s.db).ActiveRole(ctx, s.workspaceID, s.userID)
	if err != nil {
		if errors.Is(err, ErrNotMember) {
			return ErrNotMember
		}
		return err
	}
	if !core.CanWriteWorkspace(role) {
		return ErrNotMember
	}
	if group.UserID != s.userID && role != core.WorkspaceRoleOwner && role != core.WorkspaceRoleAdmin {
		return ErrNotMember
	}
	return nil
}

func (s *ChatGroupStore) requireMember(ctx context.Context) error {
	if s.workspaceID == "" {
		return nil
	}
	if _, err := NewMembershipStore(s.db).ActiveRole(ctx, s.workspaceID, s.userID); err != nil {
		if errors.Is(err, ErrNotMember) {
			return ErrNotMember
		}
		return err
	}
	return nil
}

func (s *ChatGroupStore) requireAgentVisible(ctx context.Context, agentID string) error {
	b := &queryBuilder{}
	conditions := []string{
		"id = " + b.add(agentID),
		"is_deleted IS NOT TRUE",
		"deleted_at IS NULL",
		s.agentVisibilityCondition(b, ""),
	}
	exists, err := rowExists(ctx, s.db, "check group agent", "SELECT 1 FROM agents WHERE "+strings.Join(conditions, " AND "), b.args...)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func scanChatGroup(row rowScanner) (*ChatGroupRecord, error) {
	var (
		rec             ChatGroupRecord
		title           sql.NullString
		description     sql.NullString
		configRaw       []byte
		clientID        sql.NullString
		groupID         sql.NullString
		avatar          sql.NullString
		backgroundColor sql.NullString
		content         sql.NullString
		editorRaw       []byte
		marketID        sql.NullString
		workspaceID     sql.NullString
		deletedAt       sql.NullTime
		isDeleted       sql.NullBool
	)
	if err := row.Scan(
		&rec.ID, &title, &description, &configRaw, &clientID, &rec.UserID, &rec.Pinned,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt, &groupID, &avatar,
		&backgroundColor, &content, &editorRaw, &marketID, &workspaceID,
		&rec.Visibility, &deletedAt, &isDeleted,
	); err != nil {
		return nil, err
	}
	rec.Title = nullableString(title)
	rec.Description = nullableString(description)
	rec.ClientID = nullableString(clientID)
	rec.GroupID = nullableString(groupID)
	rec.Avatar = nullableString(avatar)
	rec.BackgroundColor = nullableString(backgroundColor)
	rec.Content = nullableString(content)
	rec.MarketIdentifier = nullableString(marketID)
	rec.WorkspaceID = nullableString(workspaceID)
	if deletedAt.Valid {
		value := deletedAt.Time
		rec.DeletedAt = &value
	}
	if isDeleted.Valid {
		value := isDeleted.Bool
		rec.IsDeleted = &value
	}
	if len(configRaw) > 0 {
		decoded, err := decodeJSONObject(configRaw)
		if err != nil {
			return nil, err
		}
		rec.Config = decoded
	}
	if len(editorRaw) > 0 {
		decoded, err := decodeJSONValue(editorRaw)
		if err != nil {
			return nil, err
		}
		rec.EditorData = decoded
	}
	return &rec, nil
}

func scanChatGroupMember(row rowScanner) (*ChatGroupMemberRecord, error) {
	var (
		rec         ChatGroupMemberRecord
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&rec.ChatGroupID, &rec.AgentID, &rec.UserID, &rec.Enabled, &rec.Order,
		&rec.Role, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt, &workspaceID,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

// Create inserts one chat group in the caller's scope.
func (s *ChatGroupStore) Create(
	ctx context.Context,
	input CreateChatGroupInput,
) (*ChatGroupRecord, error) {
	const op = "create chat group"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if err := s.requireMember(ctx); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, invalidInputError(op, "title is required")
	}
	visibility := strings.TrimSpace(input.Visibility)
	if visibility == "" {
		visibility = "public"
	}
	if visibility != "public" && visibility != "private" && visibility != "owner" {
		return nil, invalidInputError(op, "visibility must be public or private")
	}
	if s.workspaceID != "" {
		role, err := NewMembershipStore(s.db).ActiveRole(ctx, s.workspaceID, s.userID)
		if err != nil {
			if errors.Is(err, ErrNotMember) {
				return nil, ErrNotMember
			}
			return nil, err
		}
		if !core.CanWriteWorkspace(role) {
			return nil, ErrNotMember
		}
	}
	id, err := kernel.NewPrefixedID(kernel.NamespaceChatGroups)
	if err != nil {
		return nil, err
	}
	configArg, err := encodeJSONValueArg(input.Config)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	now := s.now()
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		INSERT INTO chat_groups (
			id, title, description, config, user_id, pinned, accessed_at,
			created_at, updated_at, avatar, background_color, content,
			workspace_id, visibility
		) VALUES (%s, %s, %s, %s::jsonb, %s, false, %s, %s, %s, %s, %s, %s, %s, %s)
		RETURNING %s`,
		b.add(id.String()), b.add(title), b.add(nullableStringArg(input.Description)),
		b.add(configArg), b.add(s.userID), b.add(now), b.add(now), b.add(now),
		b.add(nullableStringArg(input.Avatar)), b.add(nullableStringArg(input.BackgroundColor)),
		b.add(nullableStringArg(input.Content)), b.add(s.workspaceArg()), b.add(visibility),
		chatGroupColumns,
	)
	rec, err := scanChatGroup(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Get returns one live visible chat group.
func (s *ChatGroupStore) Get(ctx context.Context, groupID string) (*ChatGroupRecord, error) {
	const op = "get chat group"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if err := s.requireMember(ctx); err != nil {
		return nil, err
	}
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return nil, invalidInputError(op, "group id is required")
	}
	b := &queryBuilder{}
	conditions := []string{
		"id = " + b.add(groupID),
		"deleted_at IS NULL",
		"is_deleted IS NOT TRUE",
		s.groupVisibilityCondition(b, ""),
	}
	rec, err := scanChatGroup(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM chat_groups WHERE %s LIMIT 1`,
		chatGroupColumns, strings.Join(conditions, " AND "),
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Update patches one visible editable chat group.
func (s *ChatGroupStore) Update(
	ctx context.Context,
	groupID string,
	update ChatGroupUpdate,
) (*ChatGroupRecord, error) {
	const op = "update chat group"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	group, err := s.Get(ctx, groupID)
	if err != nil {
		return nil, err
	}
	if err := s.requireGroupEditor(ctx, group); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := []string{"updated_at = " + b.add(s.now())}
	if update.Title.Set {
		value := ""
		if update.Title.Value != nil {
			value = strings.TrimSpace(*update.Title.Value)
		}
		if value == "" {
			return nil, invalidInputError(op, "title must not be empty")
		}
		sets = append(sets, "title = "+b.add(value))
	}
	if update.Description.Set {
		sets = append(sets, "description = "+b.add(nullableStringArg(update.Description.Value)))
	}
	if update.Config.Set {
		encoded, encodeErr := encodeJSONValueArg(update.Config.Value)
		if encodeErr != nil {
			return nil, invalidInputError(op, encodeErr.Error())
		}
		sets = append(sets, "config = "+b.add(encoded)+"::jsonb")
	}
	if update.Avatar.Set {
		sets = append(sets, "avatar = "+b.add(nullableStringArg(update.Avatar.Value)))
	}
	if update.BackgroundColor.Set {
		sets = append(sets, "background_color = "+b.add(nullableStringArg(update.BackgroundColor.Value)))
	}
	if update.Content.Set {
		sets = append(sets, "content = "+b.add(nullableStringArg(update.Content.Value)))
	}
	if update.Visibility.Set {
		visibility := strings.TrimSpace(update.Visibility.Value)
		if visibility != "public" && visibility != "private" && visibility != "owner" {
			return nil, invalidInputError(op, "visibility must be public or private")
		}
		sets = append(sets, "visibility = "+b.add(visibility))
	}
	query := fmt.Sprintf(`UPDATE chat_groups SET %s WHERE id = %s RETURNING %s`,
		strings.Join(sets, ", "), b.add(group.ID), chatGroupColumns)
	rec, err := scanChatGroup(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// ListMembers returns the visible roster of one visible group in display order.
func (s *ChatGroupStore) ListMembers(
	ctx context.Context,
	groupID string,
) ([]ChatGroupMemberRecord, error) {
	const op = "list chat group members"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if _, err := s.Get(ctx, groupID); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"cga.chat_group_id = " + b.add(groupID),
		"EXISTS (SELECT 1 FROM agents a WHERE a.id = cga.agent_id AND a.deleted_at IS NULL AND a.is_deleted IS NOT TRUE AND " +
			s.agentVisibilityCondition(b, "a") + ")",
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM chat_groups_agents cga
		WHERE %s
		ORDER BY cga."order" ASC, cga.created_at ASC, cga.agent_id ASC`,
		chatGroupMemberColumns, strings.Join(conditions, " AND "),
	), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	members := make([]ChatGroupMemberRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChatGroupMember(rows)
		if scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		members = append(members, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return members, nil
}

// GetMember returns one visible group member.
func (s *ChatGroupStore) GetMember(
	ctx context.Context,
	groupID, agentID string,
) (*ChatGroupMemberRecord, error) {
	const op = "get chat group member"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if _, err := s.Get(ctx, groupID); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"cga.chat_group_id = " + b.add(groupID),
		"cga.agent_id = " + b.add(agentID),
		"EXISTS (SELECT 1 FROM agents a WHERE a.id = cga.agent_id AND a.deleted_at IS NULL AND a.is_deleted IS NOT TRUE AND " +
			s.agentVisibilityCondition(b, "a") + ")",
	}
	rec, err := scanChatGroupMember(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM chat_groups_agents cga WHERE %s LIMIT 1`,
		chatGroupMemberColumns, strings.Join(conditions, " AND "),
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// AddMember adds an existing visible agent to a group, or updates its role and
// order when it is already a member.
func (s *ChatGroupStore) AddMember(
	ctx context.Context,
	groupID string,
	input AddChatGroupMemberInput,
) (*ChatGroupMemberRecord, error) {
	const op = "add chat group member"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	group, err := s.Get(ctx, groupID)
	if err != nil {
		return nil, err
	}
	if err := s.requireGroupEditor(ctx, group); err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(input.AgentID)
	if agentID == "" {
		return nil, invalidInputError(op, "agent id is required")
	}
	if err := s.requireAgentVisible(ctx, agentID); err != nil {
		return nil, err
	}
	var slug sql.NullString
	var virtual bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT slug, virtual FROM agents WHERE id = $1`, agentID,
	).Scan(&slug, &virtual); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, mapDBError(op, ctx, err)
	}
	if slug.Valid && core.IsBuiltinAgentSlug(slug.String) {
		return nil, invalidInputError(op, "a builtin agent cannot join a chat group")
	}
	if virtual {
		var otherGroup string
		err := s.db.QueryRowContext(ctx, `
			SELECT chat_group_id FROM chat_groups_agents
			WHERE agent_id = $1 AND chat_group_id <> $2 LIMIT 1`,
			agentID, groupID,
		).Scan(&otherGroup)
		if err == nil {
			return nil, invalidInputError(op, "a group-owned agent cannot join another group")
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, mapDBError(op, ctx, err)
		}
	}
	role := strings.TrimSpace(input.Role)
	if role == "" {
		role = "assistant"
	}
	now := s.now()
	orderValue := int32(0)
	if input.Order != nil {
		orderValue = *input.Order
	} else {
		var maxOrder sql.NullInt64
		if err := s.db.QueryRowContext(ctx, `
			SELECT MAX("order") FROM chat_groups_agents WHERE chat_group_id = $1`,
			groupID,
		).Scan(&maxOrder); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		if maxOrder.Valid {
			orderValue = int32(maxOrder.Int64) + 1
		}
	}
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		INSERT INTO chat_groups_agents (
			chat_group_id, agent_id, user_id, enabled, "order", role,
			accessed_at, created_at, updated_at, workspace_id
		) VALUES (%s, %s, %s, true, %s, %s, %s, %s, %s, %s)
		ON CONFLICT (chat_group_id, agent_id) DO UPDATE
		SET role = EXCLUDED.role, "order" = EXCLUDED."order",
			enabled = true, updated_at = EXCLUDED.updated_at
		RETURNING %s`,
		b.add(groupID), b.add(agentID), b.add(s.userID), b.add(orderValue),
		b.add(role), b.add(now), b.add(now), b.add(now), b.add(s.workspaceArg()),
		chatGroupMemberColumns,
	)
	rec, err := scanChatGroupMember(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// RemoveMember removes a non-supervisor member from a group.
func (s *ChatGroupStore) RemoveMember(
	ctx context.Context,
	groupID, agentID string,
) (bool, error) {
	const op = "remove chat group member"
	if err := s.requireReady(op, ctx); err != nil {
		return false, err
	}
	group, err := s.Get(ctx, groupID)
	if err != nil {
		return false, err
	}
	if err := s.requireGroupEditor(ctx, group); err != nil {
		return false, err
	}
	member, err := s.GetMember(ctx, groupID, agentID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if member.Role == "supervisor" {
		return false, invalidInputError(op, "the group supervisor cannot be removed")
	}
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM chat_groups_agents WHERE chat_group_id = $1 AND agent_id = $2`,
		groupID, agentID,
	)
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return affected > 0, nil
}
