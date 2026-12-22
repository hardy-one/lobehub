package store

import "time"

// AgentBotProviderStoreOptions configures a per-request AgentBotProviderStore.
type AgentBotProviderStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateAgentBotProviderInput is the writable payload for
// public.agent_bot_providers. CredentialsCiphertext must already be encrypted.
type CreateAgentBotProviderInput struct {
	AgentID               string
	Platform              string
	ApplicationID         string
	CredentialsCiphertext *string
	Enabled               bool
	Settings              map[string]any
}

// AgentBotProviderUpdate is the partial patch accepted by
// AgentBotProviderStore.Update.
type AgentBotProviderUpdate struct {
	Platform              Optional[string]
	ApplicationID         Optional[string]
	CredentialsCiphertext Optional[*string]
	Enabled               Optional[bool]
	Settings              Optional[map[string]any]
}

// AgentBotProviderQuery filters the scoped provider list.
type AgentBotProviderQuery struct {
	AgentID  *string
	Platform *string
}

// AgentBotProviderRecord is the safe projection of one agent_bot_providers
// row. The encrypted credentials column is intentionally omitted; HasCredentials
// reports presence and GetCredentialsCiphertext is the only reader.
type AgentBotProviderRecord struct {
	ID             string
	AgentID        string
	UserID         string
	WorkspaceID    *string
	Platform       string
	ApplicationID  string
	HasCredentials bool
	Enabled        bool
	Settings       map[string]any
	LastActiveAt   time.Time
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// SystemBotProviderUpsertInput is the write payload for the singleton
// per-platform public.system_bot_providers row.
type SystemBotProviderUpsertInput struct {
	Platform              string
	ApplicationID         *string
	CredentialsCiphertext string
	Enabled               bool
	Settings              map[string]any
	ConnectionMode        *string
}

// SystemBotProviderUpdate is the partial patch accepted by
// SystemBotProviderStore.Update.
type SystemBotProviderUpdate struct {
	ApplicationID         Optional[*string]
	CredentialsCiphertext Optional[string]
	Enabled               Optional[bool]
	Settings              Optional[map[string]any]
	ConnectionMode        Optional[*string]
}

// SystemBotProviderRecord is the safe projection of one system_bot_providers
// row; credentials are never selected.
type SystemBotProviderRecord struct {
	ID             string
	Platform       string
	Enabled        bool
	HasCredentials bool
	ApplicationID  *string
	Settings       map[string]any
	ConnectionMode *string
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// MessengerInstallationStoreOptions configures an installer-scoped
// MessengerInstallationStore.
type MessengerInstallationStoreOptions struct {
	InstallerUserID string
	Clock           func() time.Time
}

// UpsertMessengerInstallationInput is the installation payload. InstallerUserID
// is stamped from the store scope, not the caller payload.
type UpsertMessengerInstallationInput struct {
	Platform                  string
	TenantID                  string
	ApplicationID             string
	AccountID                 *string
	CredentialsCiphertext     string
	Metadata                  map[string]any
	TokenExpiresAt            *time.Time
	InstalledByPlatformUserID *string
}

// MessengerInstallationRecord is the safe projection of one
// messenger_installations row; credentials are never selected.
type MessengerInstallationRecord struct {
	ID                        string
	Platform                  string
	TenantID                  string
	ApplicationID             string
	AccountID                 *string
	HasCredentials            bool
	Metadata                  map[string]any
	TokenExpiresAt            *time.Time
	InstalledByUserID         *string
	InstalledByPlatformUserID *string
	RevokedAt                 *time.Time
	AccessedAt                time.Time
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// MessengerAccountLinkStoreOptions configures a per-user link store.
type MessengerAccountLinkStoreOptions struct {
	UserID string
	Clock  func() time.Time
}

// UpsertMessengerAccountLinkInput is the identity payload for a link. UserID
// is stamped from the store scope. WorkspaceID is the active routing scope
// derived from ActiveAgentID by the app layer.
type UpsertMessengerAccountLinkInput struct {
	Platform              string
	TenantID              string
	PlatformUserID        string
	PlatformUsername      *string
	ApplicationID         Optional[*string]
	CredentialsCiphertext *string
	ActiveAgentID         Optional[*string]
	WorkspaceID           *string
}

// MessengerAccountLinkRecord is the safe projection of one
// messenger_account_links row; credentials are never selected.
type MessengerAccountLinkRecord struct {
	ID               string
	UserID           string
	WorkspaceID      *string
	Platform         string
	TenantID         string
	PlatformUserID   string
	PlatformUsername *string
	ApplicationID    *string
	HasCredentials   bool
	ActiveAgentID    *string
	AccessedAt       time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// AgentInboxStoreOptions configures a per-request AgentInboxStore.
type AgentInboxStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateAgentInboxMessageInput is the writable payload for
// public.agent_inbox_messages. UserID and WorkspaceID come from the store
// scope.
type CreateAgentInboxMessageInput struct {
	AgentID    string
	AccountID  *string
	SourceType string
	SourceID   string
	Sender     string
	Title      *string
	Preview    *string
	ThreadKey  *string
	ReceivedAt time.Time
	TopicID    *string
}

// ListAgentInboxMessagesParams filters and paginates visible inbox rows.
// Before is a keyset cursor from the previous page.
type ListAgentInboxMessagesParams struct {
	AgentID         *string
	AccountID       *string
	ThreadKey       *string
	Before          *AgentInboxCursor
	Limit           int
	UnreadOnly      bool
	ReceivedAfter   *time.Time
	ReceivedBefore  *time.Time
	FromContains    *string
	SubjectContains *string
	QueryContains   *string
}

// AgentInboxCursor is the (received_at, id) keyset position for newest-first
// pagination.
type AgentInboxCursor struct {
	ID         string
	ReceivedAt time.Time
}

// AgentInboxMessageUpdate is the partial patch accepted by
// AgentInboxStore.Update.
type AgentInboxMessageUpdate struct {
	Title     Optional[*string]
	Preview   Optional[*string]
	ThreadKey Optional[*string]
	TopicID   Optional[*string]
	ReadAt    Optional[*time.Time]
}

// AgentInboxMessageRecord mirrors one public.agent_inbox_messages row.
type AgentInboxMessageRecord struct {
	ID             string
	AgentID        string
	UserID         string
	WorkspaceID    *string
	AccountID      *string
	SourceType     string
	SourceID       string
	Sender         string
	Title          *string
	Preview        *string
	ThreadKey      *string
	ReceivedAt     time.Time
	ReadAt         *time.Time
	TopicID        *string
	WakeClaimedAt  *time.Time
	WaitConsumedBy []string
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// AgentBotProviderRuntimeRecord carries the safe provider projection plus the
// encrypted credentials blob for post-authorization gateway runtime use.
type AgentBotProviderRuntimeRecord struct {
	AgentBotProviderRecord
	CredentialsCiphertext string
}

// SystemBotProviderRuntimeRecord carries the safe system provider projection
// plus the encrypted credentials blob for gateway runtime use.
type SystemBotProviderRuntimeRecord struct {
	SystemBotProviderRecord
	CredentialsCiphertext string
}

// MessengerInstallationRuntimeRecord carries the safe installation projection
// plus the encrypted credentials blob for gateway runtime use.
type MessengerInstallationRuntimeRecord struct {
	MessengerInstallationRecord
	CredentialsCiphertext string
}

// MessengerAccountLinkRuntimeRecord carries the safe link projection plus the
// encrypted credentials blob for server-only runtime use.
type MessengerAccountLinkRuntimeRecord struct {
	MessengerAccountLinkRecord
	CredentialsCiphertext string
}

// AgentMailCodeSender is one distinct verification code extracted from an
// inbound mail and its sender address.
type AgentMailCodeSender struct {
	Code string
	From string
}
