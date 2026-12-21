package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ChannelStoreOptions configures a per-request ChannelStore.
type ChannelStoreOptions struct {
	// UserID is the authenticated caller. Every channel operation requires the
	// caller to be an active user member of the channel inside the caller's
	// personal (WorkspaceID empty) or workspace scope.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank; nil or
	// blank selects personal scope (channels.workspace_id IS NULL).
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// ChannelRecord mirrors one row of public.channels.
type ChannelRecord struct {
	ID                string
	UserID            *string
	WorkspaceID       *string
	ProjectID         *string
	AgentID           *string
	Title             string
	Sequence          int
	Visibility        string
	Metadata          map[string]any
	CreatedAt         time.Time
	UpdatedAt         time.Time
	DeletedAt         *time.Time
	IsDeleted         *bool
	Status            string
	Config            map[string]any
	PeerUserID        *string
	AgentPairKey      *string
	AgentPairOriginID *string
	Avatar            *string
	Version           int64
}

// SoftDeleted reports whether the row carries is_deleted IS TRUE.
func (r *ChannelRecord) SoftDeleted() bool {
	return r != nil && r.IsDeleted != nil && *r.IsDeleted
}

// CreateChannelInput is the writable payload for ChannelStore.Create.
// UserID, WorkspaceID, id generation (chn_<12>), sequence, version, timestamps
// and the soft-delete pair are owned by the store.
type CreateChannelInput struct {
	ID                string
	ProjectID         *string
	AgentID           *string
	Title             string
	Visibility        *string
	Metadata          map[string]any
	Config            map[string]any
	PeerUserID        *string
	AgentPairKey      *string
	AgentPairOriginID *string
	Avatar            *string
	Status            *string
}

// ChannelUpdate is the partial update payload for ChannelStore.Update.
type ChannelUpdate struct {
	Title             Optional[string]
	Visibility        Optional[string]
	Status            Optional[string]
	ProjectID         Optional[*string]
	AgentID           Optional[*string]
	PeerUserID        Optional[*string]
	AgentPairKey      Optional[*string]
	AgentPairOriginID Optional[*string]
	Avatar            Optional[*string]
	Metadata          Optional[map[string]any]
	Config            Optional[map[string]any]
}

// QueryChannelsParams configures ChannelStore.Query.
type QueryChannelsParams struct {
	Visibility *string
	Status     *string
	ProjectID  *string
	AgentID    *string
	MemberRole *string
	Current    int
	PageSize   int
}

// QueryChannelsResult is a paginated channel list.
type QueryChannelsResult struct {
	Items []*ChannelRecord
	Total int64
}

// ChannelMemberRecord mirrors one row of public.channel_members.
type ChannelMemberRecord struct {
	ID               string
	ChannelID        string
	ActorType        string
	UserID           *string
	Role             *string
	LastReadSequence *int
	AgentID          *string
	Name             *string
	Description      string
	Config           map[string]any
	Metadata         map[string]any
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Status           string
	PinnedAt         *time.Time
	SectionID        *string
	Pinned           bool
	Hidden           bool
	SectionSort      *int
	Version          int64
	Remark           *string
	Nickname         *string
}

// AddChannelMemberInput is the writable payload for ChannelStore.AddMember.
type AddChannelMemberInput struct {
	ChannelID   string
	ActorType   string
	UserID      *string
	Role        *string
	AgentID     *string
	Name        *string
	Description string
	Config      map[string]any
	Metadata    map[string]any
	Status      *string
}

// ChannelMemberUpdate is the partial update payload for UpdateMember.
type ChannelMemberUpdate struct {
	Role             Optional[*string]
	Status           Optional[string]
	Name             Optional[*string]
	Description      Optional[string]
	Config           Optional[map[string]any]
	Metadata         Optional[map[string]any]
	LastReadSequence Optional[*int]
	PinnedAt         Optional[*time.Time]
	SectionID        Optional[*string]
	Pinned           Optional[bool]
	Hidden           Optional[bool]
	SectionSort      Optional[*int]
	Remark           Optional[*string]
	Nickname         Optional[*string]
}

// QueryChannelMembersParams configures ChannelStore.QueryMembers.
type QueryChannelMembersParams struct {
	ChannelID string
	ActorType *string
	Role      *string
	Status    *string
	Current   int
	PageSize  int
}

// QueryChannelMembersResult is a paginated member list.
type QueryChannelMembersResult struct {
	Items []*ChannelMemberRecord
	Total int64
}

// ChannelMessageRecord mirrors one row of public.channel_messages.
type ChannelMessageRecord struct {
	ID                 string
	ChannelID          string
	ThreadID           *string
	Sequence           int
	Kind               string
	Content            string
	UserID             *string
	AgentID            *string
	Mentions           []string
	RequestKey         string
	ReplyToID          *string
	RoutingStatus      string
	RoutingSource      *string
	RoutingReason      *string
	RoutingAttempt     int
	RecipientMemberIDs []string
	Metadata           map[string]any
	CreatedAt          time.Time
	Version            int64
}

// CreateChannelMessageInput is the writable payload for CreateMessage.
type CreateChannelMessageInput struct {
	ID                 string
	ThreadID           *string
	Content            string
	Kind               *string
	Mentions           []string
	RequestKey         string
	ReplyToID          *string
	RoutingStatus      *string
	RoutingSource      *string
	RoutingReason      *string
	RoutingAttempt     *int
	RecipientMemberIDs []string
	Metadata           map[string]any
}

// ChannelMessageUpdate is the partial update payload for UpdateMessage.
type ChannelMessageUpdate struct {
	Content            Optional[*string]
	Kind               Optional[string]
	Mentions           Optional[[]string]
	RecipientMemberIDs Optional[[]string]
	Metadata           Optional[map[string]any]
}

// QueryChannelMessagesParams configures ChannelStore.QueryMessages.
type QueryChannelMessagesParams struct {
	ChannelID      string
	ThreadID       *string
	Kind           *string
	UserID         *string
	AgentID        *string
	RoutingStatus  *string
	BeforeSequence *int
	Limit          int
}

// QueryChannelMessagesResult is a message list with total matching rows.
type QueryChannelMessagesResult struct {
	Items []*ChannelMessageRecord
	Total int64
}

// ChannelThreadRecord mirrors one row of public.channel_threads.
type ChannelThreadRecord struct {
	ID                string
	ChannelID         string
	RootMessageID     string
	RootSequence      int
	FollowerMemberIDs []string
	Metadata          map[string]any
	CreatedAt         time.Time
	DeletedAt         *time.Time
	IsDeleted         *bool
	Status            string
	Version           int64
	CreatedByUserID   *string
}

// SoftDeleted reports whether the row carries is_deleted IS TRUE.
func (r *ChannelThreadRecord) SoftDeleted() bool {
	return r != nil && r.IsDeleted != nil && *r.IsDeleted
}

// CreateChannelThreadInput is the writable payload for CreateThread.
type CreateChannelThreadInput struct {
	ID                string
	RootMessageID     string
	FollowerMemberIDs []string
	Metadata          map[string]any
	Status            *string
}

// ChannelThreadUpdate is the partial update payload for UpdateThread.
type ChannelThreadUpdate struct {
	Status            Optional[string]
	FollowerMemberIDs Optional[[]string]
	Metadata          Optional[map[string]any]
}

// QueryChannelThreadsParams configures ChannelStore.QueryThreads.
type QueryChannelThreadsParams struct {
	ChannelID       string
	Status          *string
	CreatedByUserID *string
	Current         int
	PageSize        int
}

// QueryChannelThreadsResult is a paginated thread list.
type QueryChannelThreadsResult struct {
	Items []*ChannelThreadRecord
	Total int64
}

// ChannelReactionRecord mirrors one row of public.channel_message_reactions.
type ChannelReactionRecord struct {
	ID        string
	ChannelID string
	MessageID string
	MemberID  string
	Emoji     string
	CreatedAt time.Time
}

// ChannelPinRecord mirrors one row of public.channel_message_pins.
type ChannelPinRecord struct {
	ID               string
	ChannelID        string
	MessageID        string
	PinnedByMemberID *string
	PinnedAt         time.Time
}

// ChannelFavoriteRecord mirrors one row of public.channel_message_favorites.
type ChannelFavoriteRecord struct {
	ID        string
	UserID    string
	MessageID *string
	ChannelID *string
	Snapshot  map[string]any
	CreatedAt time.Time
}

// QueryChannelFavoritesParams configures ChannelStore.QueryFavorites.
type QueryChannelFavoritesParams struct {
	ChannelID *string
	Current   int
	PageSize  int
}

// QueryChannelFavoritesResult is a paginated favorite list.
type QueryChannelFavoritesResult struct {
	Items []*ChannelFavoriteRecord
	Total int64
}

const (
	DefaultChannelQueryPageSize  = 50
	DefaultMemberQueryPageSize   = 50
	DefaultMessageQueryLimit     = 50
	DefaultChannelThreadPageSize = 50
	DefaultFavoriteQueryPageSize = 50
)

const channelColumns = `id, user_id, workspace_id, project_id, agent_id,
	title, sequence, visibility, metadata, created_at, updated_at, deleted_at,
	is_deleted, status, config, peer_user_id, agent_pair_key,
	agent_pair_origin_id, avatar, version`

const channelMemberColumns = `id::text, channel_id, actor_type, user_id, role,
	last_read_sequence, agent_id, name, description, config, metadata, created_at,
	updated_at, status, pinned_at, section_id::text, pinned, hidden, section_sort,
	version, remark, nickname`

const channelMessageColumns = `id::text, channel_id, thread_id::text, sequence,
	kind, content, user_id, agent_id, mentions, request_key, reply_to_id::text,
	routing_status, routing_source, routing_reason, routing_attempt,
	recipient_member_ids, metadata, created_at, version`

const channelThreadColumns = `id, channel_id, root_message_id::text,
	root_sequence, follower_member_ids, metadata, created_at, deleted_at,
	is_deleted, status, version, created_by_user_id`

const channelReactionColumns = `id::text, channel_id, message_id::text,
	member_id::text, emoji, created_at`

const channelPinColumns = `id::text, channel_id, message_id::text,
	pinned_by_member_id::text, pinned_at`

const channelFavoriteColumns = `id::text, user_id, message_id::text,
	channel_id, snapshot, created_at`

func scanChannel(row rowScanner) (*ChannelRecord, error) {
	var (
		rec                                     ChannelRecord
		userID, workspaceID, projectID, agentID sql.NullString
		metadataRaw, configRaw                  []byte
		deletedAt                               sql.NullTime
		isDeleted                               sql.NullBool
		peerUserID, agentPairKey                sql.NullString
		agentPairOriginID, avatar               sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &userID, &workspaceID, &projectID, &agentID,
		&rec.Title, &rec.Sequence, &rec.Visibility, &metadataRaw,
		&rec.CreatedAt, &rec.UpdatedAt, &deletedAt,
		&isDeleted, &rec.Status, &configRaw, &peerUserID, &agentPairKey,
		&agentPairOriginID, &avatar, &rec.Version,
	); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	config, err := decodeJSONObject(configRaw)
	if err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ProjectID = nullableString(projectID)
	rec.AgentID = nullableString(agentID)
	rec.Metadata = metadata
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	rec.Config = config
	rec.PeerUserID = nullableString(peerUserID)
	rec.AgentPairKey = nullableString(agentPairKey)
	rec.AgentPairOriginID = nullableString(agentPairOriginID)
	rec.Avatar = nullableString(avatar)
	return &rec, nil
}

func scanChannelMember(row rowScanner) (*ChannelMemberRecord, error) {
	var (
		rec                         ChannelMemberRecord
		userID, role, agentID, name sql.NullString
		lastReadSequence            sql.NullInt64
		configRaw, metadataRaw      []byte
		pinnedAt                    sql.NullTime
		sectionID                   sql.NullString
		sectionSort                 sql.NullInt64
		remark, nickname            sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.ChannelID, &rec.ActorType, &userID, &role,
		&lastReadSequence, &agentID, &name, &rec.Description, &configRaw,
		&metadataRaw, &rec.CreatedAt, &rec.UpdatedAt, &rec.Status, &pinnedAt,
		&sectionID, &rec.Pinned, &rec.Hidden, &sectionSort, &rec.Version,
		&remark, &nickname,
	); err != nil {
		return nil, err
	}
	config, err := decodeJSONObject(configRaw)
	if err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.Role = nullableString(role)
	rec.LastReadSequence = nullableIntValue(lastReadSequence)
	rec.AgentID = nullableString(agentID)
	rec.Name = nullableString(name)
	rec.Config = config
	rec.Metadata = metadata
	rec.PinnedAt = nullableTime(pinnedAt)
	rec.SectionID = nullableString(sectionID)
	rec.SectionSort = nullableIntValue(sectionSort)
	rec.Remark = nullableString(remark)
	rec.Nickname = nullableString(nickname)
	return &rec, nil
}

func scanChannelMessage(row rowScanner) (*ChannelMessageRecord, error) {
	var (
		rec             ChannelMessageRecord
		threadID        sql.NullString
		userID, agentID sql.NullString
		mentionsRaw     []byte
		replyToID       sql.NullString
		routingSource   sql.NullString
		routingReason   sql.NullString
		recipientsRaw   []byte
		metadataRaw     []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.ChannelID, &threadID, &rec.Sequence, &rec.Kind,
		&rec.Content, &userID, &agentID, &mentionsRaw, &rec.RequestKey,
		&replyToID, &rec.RoutingStatus, &routingSource, &routingReason,
		&rec.RoutingAttempt, &recipientsRaw, &metadataRaw, &rec.CreatedAt,
		&rec.Version,
	); err != nil {
		return nil, err
	}
	mentions, err := decodeJSONStringSlice(mentionsRaw)
	if err != nil {
		return nil, err
	}
	recipients, err := decodeJSONStringSlice(recipientsRaw)
	if err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.ThreadID = nullableString(threadID)
	rec.UserID = nullableString(userID)
	rec.AgentID = nullableString(agentID)
	rec.Mentions = mentions
	rec.ReplyToID = nullableString(replyToID)
	rec.RoutingSource = nullableString(routingSource)
	rec.RoutingReason = nullableString(routingReason)
	rec.RecipientMemberIDs = recipients
	rec.Metadata = metadata
	return &rec, nil
}

func scanChannelThread(row rowScanner) (*ChannelThreadRecord, error) {
	var (
		rec          ChannelThreadRecord
		followersRaw []byte
		metadataRaw  []byte
		deletedAt    sql.NullTime
		isDeleted    sql.NullBool
		createdBy    sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.ChannelID, &rec.RootMessageID, &rec.RootSequence,
		&followersRaw, &metadataRaw, &rec.CreatedAt, &deletedAt, &isDeleted,
		&rec.Status, &rec.Version, &createdBy,
	); err != nil {
		return nil, err
	}
	followers, err := decodeJSONStringSlice(followersRaw)
	if err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.FollowerMemberIDs = followers
	rec.Metadata = metadata
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	rec.CreatedByUserID = nullableString(createdBy)
	return &rec, nil
}

func scanChannelReaction(row rowScanner) (*ChannelReactionRecord, error) {
	var rec ChannelReactionRecord
	if err := row.Scan(&rec.ID, &rec.ChannelID, &rec.MessageID, &rec.MemberID, &rec.Emoji, &rec.CreatedAt); err != nil {
		return nil, err
	}
	return &rec, nil
}

func scanChannelPin(row rowScanner) (*ChannelPinRecord, error) {
	var rec ChannelPinRecord
	var pinnedBy sql.NullString
	if err := row.Scan(&rec.ID, &rec.ChannelID, &rec.MessageID, &pinnedBy, &rec.PinnedAt); err != nil {
		return nil, err
	}
	rec.PinnedByMemberID = nullableString(pinnedBy)
	return &rec, nil
}

func scanChannelFavorite(row rowScanner) (*ChannelFavoriteRecord, error) {
	var rec ChannelFavoriteRecord
	var messageID, channelID sql.NullString
	var snapshotRaw []byte
	if err := row.Scan(&rec.ID, &rec.UserID, &messageID, &channelID, &snapshotRaw, &rec.CreatedAt); err != nil {
		return nil, err
	}
	snapshot, err := decodeJSONObject(snapshotRaw)
	if err != nil {
		return nil, err
	}
	rec.MessageID = nullableString(messageID)
	rec.ChannelID = nullableString(channelID)
	rec.Snapshot = snapshot
	return &rec, nil
}

func nullableIntValue(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	v := int(value.Int64)
	return &v
}

func nullableIntArgPtr(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func encodeJSONStringSliceArg(values []string) (any, error) {
	if values == nil {
		values = []string{}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("encode json string slice: %w", err)
	}
	return string(encoded), nil
}

func decodeJSONStringSlice(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return []string{}, nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("decode json string slice: %w", err)
	}
	if values == nil {
		values = []string{}
	}
	return values, nil
}

func normalizeChannelRef(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func normalizeChannelList(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
