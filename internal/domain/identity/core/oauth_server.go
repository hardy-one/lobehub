package core

import (
	"errors"
	"strings"
	"time"
)

// OAuth/OIDC authorization-server persistence rules. These mirror the
// baseline oidc-provider adapter semantics (src/libs/oidc-provider/adapter.ts)
// without performing any I/O.
const (
	// OAuthAuthorizationCodePrefix marks opaque authorization codes issued by
	// the native authorization-server store.
	OAuthAuthorizationCodePrefix = "lob_ac_"
	// OAuthAccessTokenPrefix marks opaque access tokens.
	OAuthAccessTokenPrefix = "lob_at_"
	// OAuthRefreshTokenPrefix marks opaque refresh tokens.
	OAuthRefreshTokenPrefix = "lob_rt_"
	// OAuthDeviceCodePrefix marks opaque device codes.
	OAuthDeviceCodePrefix = "lob_dc_"
	// OAuthInteractionPrefix marks opaque interaction capabilities.
	OAuthInteractionPrefix = "lob_int_"
	// OAuthSessionPrefix marks opaque provider session capabilities.
	OAuthSessionPrefix = "lob_ses_"
	// OAuthGrantPrefix marks generated grant identifiers.
	OAuthGrantPrefix = "lob_gr_"

	// OAuthIDMaxLength is the varchar(255) limit shared by the id, client_id,
	// grant_id and user_code columns of the oidc_* artifact tables.
	OAuthIDMaxLength = 255

	// OAuthRefreshTokenGracePeriod mirrors REFRESH_TOKEN_GRACE_PERIOD_SECONDS
	// (180s) in the baseline adapter: a consumed refresh token remains usable
	// inside this retry window; reuse after it is treated as replay.
	OAuthRefreshTokenGracePeriod = 180 * time.Second
)

// Sentinel validation errors for OAuth authorization-server inputs. Their
// messages are caller-safe and are mapped to InvalidArgument by the app layer.
var (
	ErrOAuthClientIDRequired   = errors.New("client_id is required")
	ErrOAuthClientIDTooLong    = errors.New("client_id is too long")
	ErrOAuthGrantIDTooLong     = errors.New("grant_id is too long")
	ErrOAuthGrantIDRequired    = errors.New("grant id is required")
	ErrOAuthCodeRequired       = errors.New("code is required")
	ErrOAuthTokenRequired      = errors.New("token is required")
	ErrOAuthInteractionIDReq   = errors.New("interaction_id is required")
	ErrOAuthSessionIDRequired  = errors.New("session_id is required")
	ErrOAuthDeviceCodeRequired = errors.New("device_code is required")
	ErrOAuthUserCodeRequired   = errors.New("user_code is required")
	ErrOAuthExpiresAtRequired  = errors.New("expires_at is required")
	ErrOAuthExpiresAtNotFuture = errors.New("expires_at must be in the future")
	ErrOAuthScopesRequired     = errors.New("scopes are required")
	ErrOAuthScopeBlank         = errors.New("scope must not be blank")
)

// OAuthDeviceCodeStatus is the derived lifecycle state of a device code.
type OAuthDeviceCodeStatus string

const (
	OAuthDeviceCodeStatusPending  OAuthDeviceCodeStatus = "pending"
	OAuthDeviceCodeStatusApproved OAuthDeviceCodeStatus = "approved"
	OAuthDeviceCodeStatusDenied   OAuthDeviceCodeStatus = "denied"
	OAuthDeviceCodeStatusConsumed OAuthDeviceCodeStatus = "consumed"
	OAuthDeviceCodeStatusExpired  OAuthDeviceCodeStatus = "expired"
)

// ValidateOAuthClientID trims and validates a client identifier.
func ValidateOAuthClientID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrOAuthClientIDRequired
	}
	if len([]rune(trimmed)) > OAuthIDMaxLength {
		return "", ErrOAuthClientIDTooLong
	}
	return trimmed, nil
}

// ValidateOAuthGrantID validates an optional grant identifier: blank means no
// grant, otherwise it is trimmed and must fit the varchar(255) column.
func ValidateOAuthGrantID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if len([]rune(trimmed)) > OAuthIDMaxLength {
		return "", ErrOAuthGrantIDTooLong
	}
	return trimmed, nil
}

// ValidateOAuthGrantLookupID trims and requires a grant identifier.
func ValidateOAuthGrantLookupID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrOAuthGrantIDRequired
	}
	if len([]rune(trimmed)) > OAuthIDMaxLength {
		return "", ErrOAuthGrantIDTooLong
	}
	return trimmed, nil
}

// ValidateOAuthCode validates a presented authorization or device code.
func ValidateOAuthCode(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrOAuthCodeRequired
	}
	return trimmed, nil
}

// ValidateOAuthToken validates a presented access or refresh token.
func ValidateOAuthToken(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrOAuthTokenRequired
	}
	return trimmed, nil
}

// ValidateOAuthInteractionID validates a presented interaction capability.
func ValidateOAuthInteractionID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrOAuthInteractionIDReq
	}
	return trimmed, nil
}

// ValidateOAuthSessionID validates a presented session capability.
func ValidateOAuthSessionID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrOAuthSessionIDRequired
	}
	return trimmed, nil
}

// ValidateOAuthDeviceCode validates a presented device code.
func ValidateOAuthDeviceCode(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrOAuthDeviceCodeRequired
	}
	return trimmed, nil
}

// ValidateOAuthUserCode validates a presented device user code.
func ValidateOAuthUserCode(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrOAuthUserCodeRequired
	}
	return trimmed, nil
}

// ValidateOAuthExpiresAt requires an expiry timestamp strictly after now.
// Equal timestamps are expired (expires_at <= now).
func ValidateOAuthExpiresAt(expiresAt, now time.Time) error {
	if expiresAt.IsZero() {
		return ErrOAuthExpiresAtRequired
	}
	if !expiresAt.After(now) {
		return ErrOAuthExpiresAtNotFuture
	}
	return nil
}

// ValidateOAuthOptionalExpiresAt applies ValidateOAuthExpiresAt only when a
// timestamp is present.
func ValidateOAuthOptionalExpiresAt(expiresAt *time.Time, now time.Time) error {
	if expiresAt == nil {
		return nil
	}
	return ValidateOAuthExpiresAt(*expiresAt, now)
}

// NormalizeAndValidateOAuthConsentScopes trims, rejects blank entries and
// de-duplicates consent scopes while preserving their first-seen order. An
// empty list is rejected (consent must name at least one scope).
func NormalizeAndValidateOAuthConsentScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, ErrOAuthScopesRequired
	}
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		trimmed := strings.TrimSpace(scope)
		if trimmed == "" {
			return nil, ErrOAuthScopeBlank
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil, ErrOAuthScopesRequired
	}
	return out, nil
}

// IsOAuthExpired reports whether expiresAt is no longer valid at now. The
// boundary matches the baseline adapter: expires_at <= now is expired.
func IsOAuthExpired(expiresAt, now time.Time) bool {
	return !expiresAt.After(now)
}

// OAuthRefreshTokenGraceEndsAt returns the inclusive end of the retry grace
// window after a refresh token's first consumption.
func OAuthRefreshTokenGraceEndsAt(consumedAt time.Time) time.Time {
	return consumedAt.Add(OAuthRefreshTokenGracePeriod)
}

// IsOAuthRefreshTokenWithinGrace reports whether a consumed refresh token is
// still inside the baseline retry window (now <= consumedAt + 180s).
func IsOAuthRefreshTokenWithinGrace(consumedAt *time.Time, now time.Time) bool {
	if consumedAt == nil {
		return false
	}
	return !now.After(OAuthRefreshTokenGraceEndsAt(*consumedAt))
}

// IsOAuthRefreshTokenActive applies baseline adapter.find semantics for the
// RefreshToken model: unexpired and either never consumed or consumed within
// the 180-second grace period.
func IsOAuthRefreshTokenActive(expiresAt time.Time, consumedAt *time.Time, now time.Time) bool {
	if IsOAuthExpired(expiresAt, now) {
		return false
	}
	return consumedAt == nil || IsOAuthRefreshTokenWithinGrace(consumedAt, now)
}

// DeriveOAuthDeviceCodeStatus derives the device-code lifecycle state from the
// schema columns (no extra status column exists). Expiry takes precedence:
//
//	expires_at <= now                          => expired
//	consumed_at IS NOT NULL, user_id IS NULL   => denied
//	consumed_at IS NOT NULL, user_id NOT NULL  => consumed
//	user_id IS NOT NULL                        => approved
//	otherwise                                  => pending
func DeriveOAuthDeviceCodeStatus(
	expiresAt time.Time,
	userID *string,
	consumedAt *time.Time,
	now time.Time,
) OAuthDeviceCodeStatus {
	if IsOAuthExpired(expiresAt, now) {
		return OAuthDeviceCodeStatusExpired
	}
	bound := userID != nil && strings.TrimSpace(*userID) != ""
	if consumedAt != nil {
		if bound {
			return OAuthDeviceCodeStatusConsumed
		}
		return OAuthDeviceCodeStatusDenied
	}
	if bound {
		return OAuthDeviceCodeStatusApproved
	}
	return OAuthDeviceCodeStatusPending
}
