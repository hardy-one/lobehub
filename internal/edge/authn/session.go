package authn

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	// DefaultAuthCookiePrefix is the Better Auth default cookie prefix.
	DefaultAuthCookiePrefix = "better-auth"
	// SessionCookieSuffix is the Better Auth session cookie suffix.
	SessionCookieSuffix = ".session_token"
	// SecureCookiePrefix is prepended on HTTPS deployments.
	SecureCookiePrefix = "__Secure-"
)

// SessionCookieConfig describes the Better Auth session cookie name rules.
// The Node baseline relies on Better Auth defaults (or AUTH_COOKIE_PREFIX) and
// prepends __Secure- on HTTPS, so the Go side mirrors those rules rather than
// hardcoding one cookie name.
type SessionCookieConfig struct {
	// Prefix is AUTH_COOKIE_PREFIX; empty means "better-auth".
	Prefix string
	// Secure selects the __Secure- prefix used on HTTPS deployments.
	Secure bool
	// OverrideName pins an exact cookie name for deployments with a custom
	// Better Auth setup. When set, Prefix/Secure do not alter it.
	OverrideName string
}

// Validate checks cookie-name configuration for characters that HTTP cookie
// names cannot contain.
func (c SessionCookieConfig) Validate() error {
	if c.OverrideName != "" {
		return validateCookieName(c.OverrideName)
	}
	prefix := c.Prefix
	if prefix == "" {
		prefix = DefaultAuthCookiePrefix
	}
	if strings.TrimSpace(prefix) != prefix || prefix == "" {
		return fmt.Errorf("%w: invalid auth cookie prefix %q", ErrMisconfigured, c.Prefix)
	}
	return validateCookieName(prefix)
}

func validateCookieName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: empty cookie name", ErrMisconfigured)
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		// RFC 6265 cookie-name token subset sufficient for Better Auth names.
		if ch <= 0x20 || ch >= 0x7f || strings.ContainsRune("()<>@,;:\\\"/[]?={}", rune(ch)) {
			return fmt.Errorf("%w: invalid cookie name %q", ErrMisconfigured, name)
		}
	}
	return nil
}

// Name returns the session cookie name after applying prefix and Secure rules.
func (c SessionCookieConfig) Name() (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	if c.OverrideName != "" {
		return c.OverrideName, nil
	}
	prefix := c.Prefix
	if prefix == "" {
		prefix = DefaultAuthCookiePrefix
	}
	name := prefix + SessionCookieSuffix
	if c.Secure {
		name = SecureCookiePrefix + name
	}
	if err := validateCookieName(name); err != nil {
		return "", err
	}
	return name, nil
}

// UserStatus mirrors the fields used by assertOIDCUserActive / session checks.
type UserStatus struct {
	Exists       bool
	Banned       bool
	BanExpiresAt *time.Time
}

// IsActive reports whether the user exists and is not currently banned.
func (s UserStatus) IsActive(now time.Time) bool {
	if !s.Exists {
		return false
	}
	if !s.Banned {
		return true
	}
	if s.BanExpiresAt == nil || s.BanExpiresAt.After(now) {
		return false
	}
	return true
}

// ActiveUserChecker is a port for runtime user-status checks.
type ActiveUserChecker interface {
	IsUserActive(ctx context.Context, userID string) (bool, error)
}

// SessionRecord is the result of a Better Auth session lookup. Expiry and user
// status are re-checked by the verifier.
type SessionRecord struct {
	ID          string
	UserID      string
	WorkspaceID string
	ExpiresAt   time.Time
	User        UserStatus
}

// SessionStore is the injectable session lookup port (replaces
// auth.api.getSession against the database).
type SessionStore interface {
	GetSession(ctx context.Context, cookieValue string) (*SessionRecord, error)
}

// SessionVerifier authenticates a Browser Session Cookie.
type SessionVerifier struct {
	Store   SessionStore
	Cookies SessionCookieConfig
	Clock   func() time.Time
}

// SessionResult is the strongly typed browser-session verification result.
type SessionResult struct {
	Actor       *kernel.ActorContext
	SessionID   string
	UserID      string
	WorkspaceID string
	ExpiresAt   time.Time
}

func (v *SessionVerifier) now() time.Time {
	if v.Clock != nil {
		return v.Clock()
	}
	return time.Now()
}

// Verify extracts the Better Auth session cookie, loads the session through
// the port, validates expiry and user status, and builds an immutable
// kernel.ActorContext.
func (v *SessionVerifier) Verify(ctx context.Context, req Request, edge EdgeInfo) (*SessionResult, error) {
	if v.Store == nil {
		return nil, fmt.Errorf("%w: session store is not configured", ErrMisconfigured)
	}
	cookieName, err := v.Cookies.Name()
	if err != nil {
		return nil, err
	}
	sessionToken, ok := req.Cookie(cookieName)
	if !ok {
		return nil, fmt.Errorf("%w: session cookie %q is missing", ErrUnauthenticated, cookieName)
	}
	record, err := v.Store.GetSession(ctx, sessionToken)
	if err != nil {
		return nil, fmt.Errorf("%w: session lookup failed: %v", ErrUnauthenticated, err)
	}
	if record == nil || strings.TrimSpace(record.UserID) == "" {
		return nil, fmt.Errorf("%w: session not found", ErrUnauthenticated)
	}
	now := v.now()
	if record.ExpiresAt.IsZero() || !now.Before(record.ExpiresAt) {
		return nil, fmt.Errorf("%w: session expired", ErrExpired)
	}
	if !record.User.IsActive(now) {
		return nil, fmt.Errorf("%w: session user is inactive", ErrUserInactive)
	}
	// X-Workspace-Id is only a selector; the session/workspace layer still
	// enforces membership downstream, matching createLambdaContext.
	workspaceID := req.HeaderValue(HeaderWorkspaceID)
	principal, err := kernel.NewBrowserSessionPrincipal(strings.TrimSpace(record.UserID), workspaceID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	actor, err := NewActor(principal, edge)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	return &SessionResult{
		Actor:       actor,
		SessionID:   record.ID,
		UserID:      record.UserID,
		WorkspaceID: workspaceID,
		ExpiresAt:   record.ExpiresAt,
	}, nil
}

// IsNotFound reports whether a session store error should be normalized to
// unauthenticated.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrUnauthenticated)
}
