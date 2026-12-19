package store

import (
	"errors"
	"time"
)

var (
	// ErrInvalidAPIKeyArgument is returned for malformed API key inputs.
	ErrInvalidAPIKeyArgument = errors.New("identity/store: invalid api key argument")
	// ErrEmptyAPIKeyUpdate is returned when an update patch has no fields.
	ErrEmptyAPIKeyUpdate = errors.New("identity/store: empty api key update")
)

// APIKeyRecord mirrors the non-sensitive metadata columns of public.api_keys.
// The encrypted `key` column and `key_hash` are deliberately omitted so store
// callers and errors can never surface them.
type APIKeyRecord struct {
	ID          string
	Name        string
	UserID      string
	WorkspaceID *string
	Enabled     bool
	// Scopes nil means SQL NULL (full access, legacy); a non-nil empty slice is
	// a restricted key with no scopes and must not be widened to full access.
	Scopes     *[]string
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// Creator is populated by List (users.full_name || username || email).
	Creator *string
}

// CreatedAPIKey is returned once by Create and carries the plaintext key.
type CreatedAPIKey struct {
	APIKeyRecord
	Key string
}

// CreateAPIKeyParams describes one API key issuance. Scopes nil stores SQL NULL
// (full access); non-nil (including empty) stores the JSON array.
type CreateAPIKeyParams struct {
	ID        string
	Name      string
	ExpiresAt *time.Time
	Scopes    *[]string
}

// UpdateAPIKeyParams is a partial update. ExpiresAt and Scopes use the
// tri-state Optional wrapper: unset leaves the column unchanged, Set with a nil
// value clears it to SQL NULL, and Set with a value replaces it.
type UpdateAPIKeyParams struct {
	Name      *string
	Enabled   *bool
	ExpiresAt Optional[*time.Time]
	Scopes    Optional[*[]string]
}

// DeletedAPIKey is the minimal row returned by DeleteAll.
type DeletedAPIKey struct {
	ID     string
	Name   string
	Scopes *[]string
}

// InboxAgentRecord is the agents projection used to authorize minting an agent
// inbox API key (createAgentInboxKey baseline).
type InboxAgentRecord struct {
	ID           string
	Title        *string
	UserID       string
	WorkspaceID  *string
	AgencyConfig []byte
}
