package store

import "time"

// UserProfileRecord mirrors one row of public.users. Nullable columns are
// represented as pointers; JSONB object columns decode to maps and text[]
// interests decodes to a slice (nil for SQL NULL, empty non-nil for {}).
type UserProfileRecord struct {
	ID                  string
	Username            *string
	Email               *string
	Avatar              *string
	Phone               *string
	FirstName           *string
	LastName            *string
	FullName            *string
	IsOnboarded         *bool
	ClerkCreatedAt      *time.Time
	Preference          map[string]any
	CreatedAt           time.Time
	UpdatedAt           time.Time
	EmailVerifiedAt     *time.Time
	AccessedAt          time.Time
	EmailVerified       bool
	Role                *string
	Banned              *bool
	BanReason           *string
	BanExpires          *time.Time
	TwoFactorEnabled    *bool
	PhoneNumberVerified *bool
	NormalizedEmail     *string
	LastActiveAt        time.Time
	Interests           []string
	Onboarding          map[string]any
	AgentOnboarding     map[string]any
}

// UserProfileCreateParams describes an explicit profile insert. Columns left
// nil are omitted from the INSERT so schema defaults (e.g. is_onboarded=false,
// email_verified=false) still apply.
type UserProfileCreateParams struct {
	Username            *string
	Email               *string
	Avatar              *string
	Phone               *string
	FirstName           *string
	LastName            *string
	FullName            *string
	IsOnboarded         *bool
	ClerkCreatedAt      *time.Time
	Preference          map[string]any
	EmailVerifiedAt     *time.Time
	EmailVerified       *bool
	Role                *string
	Banned              *bool
	BanReason           *string
	BanExpires          *time.Time
	TwoFactorEnabled    *bool
	PhoneNumberVerified *bool
	NormalizedEmail     *string
	LastActiveAt        *time.Time
	Interests           *[]string
	Onboarding          map[string]any
	AgentOnboarding     map[string]any
}

// UserProfileUpdateParams is a partial public.users update. Optional fields
// are tri-state: unset leaves the column unchanged, set with nil stores SQL
// NULL, and set with a value stores it. EmailVerified and LastActiveAt map to
// NOT NULL columns and are only updated when non-nil.
type UserProfileUpdateParams struct {
	Username            Optional[*string]
	Email               Optional[*string]
	Avatar              Optional[*string]
	Phone               Optional[*string]
	FirstName           Optional[*string]
	LastName            Optional[*string]
	FullName            Optional[*string]
	IsOnboarded         Optional[*bool]
	ClerkCreatedAt      Optional[*time.Time]
	Preference          Optional[*map[string]any]
	EmailVerifiedAt     Optional[*time.Time]
	EmailVerified       *bool
	Role                Optional[*string]
	Banned              Optional[*bool]
	BanReason           Optional[*string]
	BanExpires          Optional[*time.Time]
	TwoFactorEnabled    Optional[*bool]
	PhoneNumberVerified Optional[*bool]
	NormalizedEmail     Optional[*string]
	LastActiveAt        *time.Time
	Interests           Optional[*[]string]
	Onboarding          Optional[*map[string]any]
	AgentOnboarding     Optional[*map[string]any]
}

// UserAccountRecord mirrors public.accounts metadata. Provider tokens and the
// Better Auth password hash are deliberately absent; Has* reports whether
// each nullable column is populated.
type UserAccountRecord struct {
	ID                    string
	UserID                string
	AccountID             string
	ProviderID            string
	Scope                 *string
	HasAccessToken        bool
	HasRefreshToken       bool
	HasIDToken            bool
	HasPasswordHash       bool
	AccessTokenExpiresAt  *time.Time
	RefreshTokenExpiresAt *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// CreateUserAccountParams inserts a Better Auth provider account. Sensitive
// values are written only to their baseline columns.
type CreateUserAccountParams struct {
	ID                    string
	AccountID             string
	ProviderID            string
	Scope                 *string
	AccessToken           *string
	RefreshToken          *string
	IDToken               *string
	PasswordHash          *string
	AccessTokenExpiresAt  *time.Time
	RefreshTokenExpiresAt *time.Time
}

// UpdateUserAccountParams patches nullable account columns.
type UpdateUserAccountParams struct {
	Scope                 Optional[*string]
	AccessToken           Optional[*string]
	RefreshToken          Optional[*string]
	IDToken               Optional[*string]
	PasswordHash          Optional[*string]
	AccessTokenExpiresAt  Optional[*time.Time]
	RefreshTokenExpiresAt Optional[*time.Time]
}

// AuthSessionRecord mirrors public.auth_sessions metadata. The session token
// is deliberately absent.
type AuthSessionRecord struct {
	ID             string
	UserID         string
	ExpiresAt      time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	IPAddress      *string
	UserAgent      *string
	ImpersonatedBy *string
}

// CreateAuthSessionParams inserts one session for the scoped user.
type CreateAuthSessionParams struct {
	ID             string
	Token          string
	ExpiresAt      time.Time
	IPAddress      *string
	UserAgent      *string
	ImpersonatedBy *string
}

// UpdateAuthSessionParams patches one session. Token and ExpiresAt map to NOT
// NULL columns and are only updated when non-nil.
type UpdateAuthSessionParams struct {
	Token          *string
	ExpiresAt      *time.Time
	IPAddress      Optional[*string]
	UserAgent      Optional[*string]
	ImpersonatedBy Optional[*string]
}

// AuthSessionLookup is the token-addressed lookup result used by session
// verifiers. It carries the joined user ban state but never echoes the token.
type AuthSessionLookup struct {
	Session          AuthSessionRecord
	UserExists       bool
	UserBanned       *bool
	UserBanExpiresAt *time.Time
}

// VerificationRecord mirrors one public.verifications row. Value is kept for
// internal consume/ownership checks; callers must never return it.
type VerificationRecord struct {
	ID         string
	Identifier string
	Value      string
	ExpiresAt  time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// CreateVerificationParams inserts one verification row.
type CreateVerificationParams struct {
	ID         string
	Identifier string
	Value      string
	ExpiresAt  time.Time
}

// UpdateVerificationParams patches one verification row. Identifier and Value
// map to NOT NULL columns.
type UpdateVerificationParams struct {
	Identifier *string
	Value      *string
	ExpiresAt  *time.Time
}

// ListVerificationsOptions filters and paginates verifications. When
// OwnerUserID or OwnerEmail is set, rows are filtered by the same ownership
// heuristic used by core.VerificationOwnedBy (identifier/value contains the
// user id or email, or value equals the user id).
type ListVerificationsOptions struct {
	Identifier  string
	OwnerUserID string
	OwnerEmail  string
	Page        AuthPageOptions
}

// PasskeyRecord mirrors public.passkey (quoted camelCase columns in
// PostgreSQL). No WebAuthn challenge fields exist in the baseline table.
type PasskeyRecord struct {
	ID           string
	UserID       string
	CredentialID string
	PublicKey    string
	Counter      *int32
	DeviceType   *string
	BackedUp     *bool
	Transports   *string
	AAGUID       *string
	Name         *string
	CreatedAt    *time.Time
}

// CreatePasskeyParams registers one passkey row.
type CreatePasskeyParams struct {
	ID           string
	CredentialID string
	PublicKey    string
	Counter      *int32
	DeviceType   *string
	BackedUp     *bool
	Transports   *string
	AAGUID       *string
	Name         *string
}

// UpdatePasskeyParams patches mutable passkey metadata. CredentialID and
// PublicKey are immutable after registration.
type UpdatePasskeyParams struct {
	Name       Optional[*string]
	Counter    Optional[*int32]
	DeviceType Optional[*string]
	BackedUp   Optional[*bool]
	Transports Optional[*string]
	AAGUID     Optional[*string]
}

// TwoFactorRecord mirrors the persisted two-factor configuration state without
// returning the secret or backup codes.
type TwoFactorRecord struct {
	Configured     bool
	Enabled        bool
	ID             string
	UserID         string
	HasSecret      bool
	HasBackupCodes bool
}

// SetTwoFactorParams replaces the caller's two_factor row.
type SetTwoFactorParams struct {
	Secret      string
	BackupCodes string
}
