package store

import "time"

// DeviceStoreOptions configures a per-request DeviceStore.
type DeviceStoreOptions struct {
	// UserID is the authenticated caller. Personal reads require
	// user_id = UserID AND workspace_id IS NULL; workspace writes stamp it as
	// the enrolling member.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank value selects personal mode, matching normalizeWorkspaceId.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// RegisterDeviceInput is the writable payload for personal and workspace
// registration. Nil optional columns keep their existing values on conflict.
type RegisterDeviceInput struct {
	DeviceID           string
	IdentitySource     string
	Hostname           *string
	Platform           *string
	Architecture       *string
	Metadata           map[string]string
	SharedFromDeviceID *string
	Visibility         *string
}

// DeviceUpdate is the partial patch accepted by DeviceStore.Update.
type DeviceUpdate struct {
	FriendlyName Optional[*string]
	DefaultCWD   Optional[*string]
	WorkingDirs  Optional[any]
}

// DeviceRecord mirrors one public.devices row (db/schema.sql:2155-2174).
type DeviceRecord struct {
	ID                 string
	UserID             string
	DeviceID           string
	IdentitySource     string
	Hostname           *string
	Platform           *string
	FriendlyName       *string
	DefaultCWD         *string
	RecentCWDs         []string
	FirstSeenAt        time.Time
	LastSeenAt         time.Time
	AccessedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	WorkspaceID        *string
	WorkingDirs        any
	Visibility         string
	SharedFromDeviceID *string
	Architecture       *string
	Metadata           map[string]any
}

// DeviceExecGrantStoreOptions configures a workspace-scoped grant store.
type DeviceExecGrantStoreOptions struct {
	WorkspaceID string
	Clock       func() time.Time
}

// GrantDeviceExecInput is the write payload for creating/replacing a grant.
type GrantDeviceExecInput struct {
	DeviceID  string
	GranteeID string
	GrantedBy string
	Note      *string
	ExpiresAt *time.Time
}

// DeviceExecGrantRecord mirrors one public.device_exec_grants row.
type DeviceExecGrantRecord struct {
	ID          string
	WorkspaceID string
	DeviceID    string
	GranteeID   string
	GrantedBy   string
	Note        *string
	ExpiresAt   *time.Time
	RevokedAt   *time.Time
	RevokedBy   *string
	LastUsedAt  *time.Time
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ManagedDeviceExecGrantRecord carries one active grant with the device and
// user context needed by the cross-device list
// (baseline DeviceExecGrantModel.listActiveWithContext).
type ManagedDeviceExecGrantRecord struct {
	Grant              DeviceExecGrantRecord
	EnrollerUserID     string
	DeviceFriendlyName *string
	DeviceHostname     *string
	DeviceVisibility   string
	GranteeUsername    *string
	GranteeFullName    *string
	GranteeAvatar      *string
	GranterUsername    *string
	GranterFullName    *string
	GranterAvatar      *string
}

// ConnectorStoreOptions configures a per-request ConnectorStore.
type ConnectorStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateConnectorInput is the write payload for a base (agent_id IS NULL)
// user_connectors row. CredentialsCiphertext must already be encrypted by the
// caller's keyvault port.
type CreateConnectorInput struct {
	Identifier            string
	Name                  string
	SourceType            string
	MCPServerURL          *string
	MCPConnectionType     *string
	MCPStdioConfig        map[string]any
	Status                string
	IsEnabled             bool
	OIDCConfig            map[string]any
	CredentialsCiphertext *string
	TokenExpiresAt        *time.Time
	Metadata              map[string]any
	Visibility            string
}

// ConnectorUpdate is the partial patch accepted by ConnectorStore.Update.
// Omitted fields stay unchanged; Set with a nil pointer/map clears to SQL NULL.
type ConnectorUpdate struct {
	Name                  Optional[string]
	MCPServerURL          Optional[*string]
	MCPConnectionType     Optional[*string]
	MCPStdioConfig        Optional[map[string]any]
	OIDCConfig            Optional[map[string]any]
	CredentialsCiphertext Optional[*string]
	TokenExpiresAt        Optional[*time.Time]
	Metadata              Optional[map[string]any]
	IsEnabled             Optional[bool]
	Status                Optional[string]
	Visibility            Optional[string]
}

// ConnectorRecord is the safe projection of one public.user_connectors row.
// The encrypted credentials column is intentionally omitted; HasCredentials
// reports presence and GetCredentialsCiphertext is the only reader.
type ConnectorRecord struct {
	ID                string
	UserID            string
	WorkspaceID       *string
	AgentID           *string
	Identifier        string
	Name              string
	SourceType        string
	MCPServerURL      *string
	MCPConnectionType *string
	MCPStdioConfig    map[string]any
	Status            string
	IsEnabled         bool
	OIDCConfig        map[string]any
	HasCredentials    bool
	TokenExpiresAt    *time.Time
	Metadata          map[string]any
	Visibility        string
	AccessedAt        time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// InboundWebhookStoreOptions configures a per-request InboundWebhookStore.
type InboundWebhookStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateInboundWebhookInput is the writable payload for public.inbound_webhooks.
type CreateInboundWebhookInput struct {
	Kind              string
	AgentID           string
	Name              *string
	Status            string
	TopicID           *string
	Instructions      *string
	SecretCiphertext  *string
	Verification      map[string]any
	Config            map[string]any
	State             map[string]any
	ConnectorID       *string
	DedupeKey         *string
	NextMaintenanceAt *time.Time
}

// QueryInboundWebhooksParams filters the scoped webhook list.
type QueryInboundWebhooksParams struct {
	AgentID       *string
	ConnectorID   *string
	TopicID       *string
	Kind          string
	IncludeHidden bool
}

// InboundWebhookUpdate is the partial patch accepted by
// InboundWebhookStore.Update.
type InboundWebhookUpdate struct {
	Name         Optional[*string]
	Instructions Optional[*string]
	Status       Optional[string]
	Config       Optional[map[string]any]
	TopicID      Optional[*string]
}

// InboundWebhookRecord is the safe projection of one public.inbound_webhooks
// row. The encrypted secret column is intentionally omitted; HasSecret reports
// presence and GetSecretCiphertext is the only reader.
type InboundWebhookRecord struct {
	ID                  string
	UserID              string
	WorkspaceID         *string
	Kind                string
	Name                *string
	Status              string
	AgentID             string
	TopicID             *string
	Instructions        *string
	HasSecret           bool
	Verification        map[string]any
	Config              map[string]any
	State               map[string]any
	ConnectorID         *string
	DedupeKey           *string
	NextMaintenanceAt   *time.Time
	MaintenanceFailures int64
	LastDeliveryAt      *time.Time
	LastError           *string
	WakeCount           int64
	WakeWindowStartedAt time.Time
	AccessedAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}
