package store

import "time"

// AgentMailStoreOptions configures a per-request AgentMailStore.
type AgentMailStoreOptions struct {
	// UserID is the authenticated caller. Personal reads require
	// user_id = UserID AND workspace_id IS NULL; workspace reads match
	// workspace_id and the owning agent's visibility.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// AgentMailAddress is one mail header address stored in jsonb arrays. The JSON
// tags match the baseline packages/types/src/agentMail.ts shape so rows remain
// byte-compatible with the Node implementation.
type AgentMailAddress struct {
	Address string  `json:"address"`
	Name    *string `json:"name,omitempty"`
}

// AgentMailAttachment is a provider-held attachment descriptor stored in the
// attachments jsonb array.
type AgentMailAttachment struct {
	ContentType *string `json:"contentType,omitempty"`
	Filename    *string `json:"filename,omitempty"`
	Index       int32   `json:"index"`
	Size        *int64  `json:"size,omitempty"`
}

// RecordAgentMailInput is the writable payload for public.agent_mails.
type RecordAgentMailInput struct {
	AgentID           string
	AccountID         string
	SignalID          *string
	Direction         string
	Provider          string
	ProviderMessageID string
	MessageID         *string
	InReplyTo         *string
	References        []string
	ThreadKey         *string
	FromAddress       string
	FromName          *string
	To                []AgentMailAddress
	Cc                []AgentMailAddress
	ReplyTo           []AgentMailAddress
	Subject           *string
	Text              string
	Attachments       []AgentMailAttachment
	Codes             []string
	DeliveredAt       time.Time
}

// AgentMailRecord mirrors one public.agent_mails row.
type AgentMailRecord struct {
	ID                string
	AgentID           string
	UserID            string
	WorkspaceID       *string
	AccountID         string
	SignalID          *string
	Direction         string
	Provider          string
	ProviderMessageID string
	MessageID         *string
	InReplyTo         *string
	References        []string
	ThreadKey         *string
	FromAddress       string
	FromName          *string
	To                []AgentMailAddress
	Cc                []AgentMailAddress
	ReplyTo           []AgentMailAddress
	Subject           *string
	Text              string
	Attachments       []AgentMailAttachment
	Codes             []string
	DeliveredAt       time.Time
	AccessedAt        time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// AgentMailCursor is the (delivered_at, id) keyset cursor for newest-first
// paging.
type AgentMailCursor struct {
	ID          string
	DeliveredAt time.Time
}

// ListAgentMailsParams filters the scoped newest-first mail list.
type ListAgentMailsParams struct {
	AgentID         *string
	AccountID       *string
	Direction       *string
	Provider        *string
	ThreadKey       *string
	Before          *AgentMailCursor
	Limit           int
	DeliveredAfter  *time.Time
	DeliveredBefore *time.Time
	FromContains    *string
	SubjectContains *string
	QueryContains   *string
}

// ListAgentMailboxesParams filters the scoped mail-capable agent_accounts list.
type ListAgentMailboxesParams struct {
	AgentID *string
}

// AgentMailboxRecord is a mail-capable agent_accounts row with counts derived
// from its agent_mails rows. No encrypted account fields are read.
type AgentMailboxRecord struct {
	ID              string
	AgentID         string
	Provider        string
	Identifier      string
	DisplayName     *string
	Status          string
	MessageCount    int64
	ThreadCount     int64
	LastDeliveredAt *time.Time
}
