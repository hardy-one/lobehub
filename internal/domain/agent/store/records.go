package store

import (
	"context"
	"time"
)

// FileObjectDeleter removes the stored object backing a released file row.
// Implementations receive the row's stored URL and decide whether it maps to
// a managed object key. Returning an error aborts the purge transaction so it
// can be retried without orphaning the object.
type FileObjectDeleter interface {
	DeleteFileObject(ctx context.Context, storedURL string) error
}

// AgentStoreOptions configures a per-request AgentStore.
type AgentStoreOptions struct {
	// UserID is the authenticated caller. Personal reads require
	// user_id = UserID AND workspace_id IS NULL; workspace reads/writes stamp
	// it as the acting member for visibility checks.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank value selects personal mode, matching normalizeWorkspaceId.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
	// ObjectDeleter removes stored objects for files released by purge.
	// Nil keeps the DB-only behavior.
	ObjectDeleter FileObjectDeleter
}

// CreateAgentInput is the insert payload for public.agents. Visibility
// defaults to public; nil optional fields persist SQL NULL unless noted.
type CreateAgentInput struct {
	ID               string
	Slug             *string
	Title            *string
	Description      *string
	Tags             []string
	Avatar           *string
	BackgroundColor  *string
	Plugins          any
	ChatConfig       any
	FewShots         any
	Model            *string
	Params           any
	Provider         *string
	SystemRole       *string
	TTS              any
	ClientID         *string
	OpeningMessage   *string
	OpeningQuestions []string
	Virtual          bool
	MarketIdentifier *string
	EditorData       any
	Pinned           *bool
	SessionGroupID   *string
	AgencyConfig     any
	Visibility       string
	Name             *string
	Metadata         any
	Profile          any
	SocietyID        *string
}

// AgentUpdate is the partial patch accepted by AgentStore.Update. Omitted
// fields stay unchanged; Set with a nil pointer/slice/value clears the column
// to SQL NULL (except opening_questions, whose empty list is written).
type AgentUpdate struct {
	Title            Optional[*string]
	Name             Optional[*string]
	Description      Optional[*string]
	Tags             Optional[[]string]
	Avatar           Optional[*string]
	BackgroundColor  Optional[*string]
	Plugins          Optional[any]
	ChatConfig       Optional[any]
	FewShots         Optional[any]
	Model            Optional[*string]
	Params           Optional[any]
	Provider         Optional[*string]
	SystemRole       Optional[*string]
	TTS              Optional[any]
	OpeningMessage   Optional[*string]
	OpeningQuestions Optional[[]string]
	AgencyConfig     Optional[any]
	Metadata         Optional[any]
	Profile          Optional[any]
	EditorData       Optional[any]
	Pinned           Optional[*bool]
}

// Empty reports whether the patch carries no field updates.
func (u AgentUpdate) Empty() bool {
	return !u.Title.Set && !u.Name.Set && !u.Description.Set && !u.Tags.Set &&
		!u.Avatar.Set && !u.BackgroundColor.Set && !u.Plugins.Set &&
		!u.ChatConfig.Set && !u.FewShots.Set && !u.Model.Set && !u.Params.Set &&
		!u.Provider.Set && !u.SystemRole.Set && !u.TTS.Set && !u.OpeningMessage.Set &&
		!u.OpeningQuestions.Set && !u.AgencyConfig.Set && !u.Metadata.Set &&
		!u.Profile.Set && !u.EditorData.Set && !u.Pinned.Set
}

// AgentRankRecord is one row of the agent usage ranking.
type AgentRankRecord struct {
	ID              string
	Slug            *string
	Title           *string
	Name            *string
	Avatar          *string
	BackgroundColor *string
	Count           int
}

// AgentDeleteImpactRecord mirrors AgentModel.getDeleteImpact.
type AgentDeleteImpactRecord struct {
	ForeignTopicCount int
	HasForeignContent bool
}

// AgentGroupMembershipRef mirrors one chat-group membership returned by the
// transfer impact query. Group identity fields are nil when the group is not
// visible to the caller.
type AgentGroupMembershipRef struct {
	AgentID              string
	GroupID              *string
	GroupTitle           *string
	GroupAvatar          *string
	GroupBackgroundColor *string
	GroupVisible         bool
}

// AgentGroupMembershipImpact splits memberships by transfer outcome.
type AgentGroupMembershipImpact struct {
	Blocked []AgentGroupMembershipRef
	Leaving []AgentGroupMembershipRef
}

// OwnershipTransferRequestRecord mirrors the subset of
// public.resource_transfer_requests used by same-workspace agent handovers.
type OwnershipTransferRequestRecord struct {
	ID              string
	ResourceID      string
	WorkspaceID     string
	InitiatorID     *string
	RecipientID     *string
	PreviousOwnerID *string
	Status          string
	ExpiresAt       time.Time
	CreatedAt       time.Time
}

// ListAgentsParams filters and paginates the scoped agent list. Limit<=0 means
// no limit; Offset is applied only when positive.
type ListAgentsParams struct {
	Keyword        *string
	Tag            *string
	IncludeInbox   bool
	IncludeVirtual bool
	Limit          int
	Offset         int
}

// AgentRecord mirrors one public.agents row (db/schema.sql:1278-1321).
type AgentRecord struct {
	ID               string
	Slug             *string
	Title            *string
	Description      *string
	Tags             []string
	Avatar           *string
	BackgroundColor  *string
	Plugins          any
	UserID           string
	ChatConfig       any
	FewShots         any
	Model            *string
	Params           any
	Provider         *string
	SystemRole       *string
	TTS              any
	CreatedAt        time.Time
	UpdatedAt        time.Time
	AccessedAt       time.Time
	ClientID         *string
	OpeningMessage   *string
	OpeningQuestions []string
	Virtual          bool
	MarketIdentifier *string
	EditorData       any
	Pinned           *bool
	SessionGroupID   *string
	AgencyConfig     any
	WorkspaceID      *string
	Visibility       string
	Name             *string
	Metadata         any
	Profile          any
	SocietyID        *string
	DeletedAt        *time.Time
	IsDeleted        *bool
}

// AgentAccountStoreOptions configures a per-request AgentAccountStore.
type AgentAccountStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateAgentAccountInput is the insert payload for public.agent_accounts.
// Capabilities must be provided (the baseline column is NOT NULL); nil
// metadata/settings default to the empty JSON object.
type CreateAgentAccountInput struct {
	AgentID      string
	Kind         string
	Provider     string
	Identifier   string
	DisplayName  *string
	Status       string
	Capabilities map[string]any
	Metadata     map[string]any
	Settings     map[string]any
}

// AgentAccountUpdate patches non-secret account fields. DisplayName is
// tri-state; capabilities/metadata/settings replace the stored JSON value when
// Set.
type AgentAccountUpdate struct {
	DisplayName  Optional[*string]
	Capabilities Optional[map[string]any]
	Metadata     Optional[map[string]any]
	Settings     Optional[map[string]any]
}

// Empty reports whether the patch carries no field updates.
func (u AgentAccountUpdate) Empty() bool {
	return !u.DisplayName.Set && !u.Capabilities.Set && !u.Metadata.Set && !u.Settings.Set
}

// ListAgentAccountsParams filters and paginates scoped agent accounts.
type ListAgentAccountsParams struct {
	AgentID  *string
	Kind     string
	Provider *string
	LiveOnly bool
	Limit    int
	Offset   int
}

// AgentAccountRecord is the safe projection of one public.agent_accounts row
// (db/schema.sql:354-373). The encrypted credentials column is intentionally
// omitted; HasCredential reports presence and GetCredentialCiphertext is the
// only reader.
type AgentAccountRecord struct {
	ID             string
	AgentID        string
	UserID         string
	WorkspaceID    *string
	Kind           string
	Identifier     string
	DisplayName    *string
	Provider       string
	Status         string
	Capabilities   map[string]any
	HasCredential  bool
	CredentialHint map[string]any
	Metadata       map[string]any
	Settings       map[string]any
	RevokedAt      *time.Time
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
