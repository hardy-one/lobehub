package core

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Profile and credential validation limits mirror the baseline public.users
// schema and tRPC profile procedures.
const (
	// UsernameMaxLength matches the baseline updateUsername zod limit.
	UsernameMaxLength = 64
	// FullNameMaxLength matches the baseline updateFullName zod limit.
	FullNameMaxLength = 64
	// InterestMaxLength matches users.interests varchar(64)[].
	InterestMaxLength = 64
)

// Sentinel validation errors for profile fields. Callers map them to
// InvalidArgument without exposing internal detail.
var (
	ErrUsernameRequired = errors.New("identity/core: username is required")
	ErrUsernameTooLong  = errors.New("identity/core: username is too long")
	ErrUsernameInvalid  = errors.New("identity/core: username contains invalid characters")
	ErrFullNameTooLong  = errors.New("identity/core: full name is too long")
	ErrInterestTooLong  = errors.New("identity/core: interest is too long")
)

// usernamePattern matches JavaScript's /^\w+$/ used by the baseline
// updateUsername procedure (ASCII word characters only).
var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// NormalizeUsername trims and validates a username against the baseline
// updateUsername rules: trimmed, 1..64 characters, [A-Za-z0-9_]+.
func NormalizeUsername(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", ErrUsernameRequired
	}
	if utf8.RuneCountInString(trimmed) > UsernameMaxLength {
		return "", ErrUsernameTooLong
	}
	if !usernamePattern.MatchString(trimmed) {
		return "", ErrUsernameInvalid
	}
	return trimmed, nil
}

// NormalizeUniqueIdentityValue mirrors UserModel.normalizeUniqueUserFields for
// email/phone: a whitespace-only value becomes SQL NULL; any other value is
// preserved verbatim (including surrounding whitespace) to match the baseline.
func NormalizeUniqueIdentityValue(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	copied := value
	return &copied
}

// NormalizeFullName trims and validates a full name using the baseline
// updateFullName zod rule (trim, max 64).
func NormalizeFullName(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if utf8.RuneCountInString(trimmed) > FullNameMaxLength {
		return "", ErrFullNameTooLong
	}
	return trimmed, nil
}

// ValidateInterests rejects entries longer than the schema varchar(64) limit.
func ValidateInterests(values []string) error {
	for _, value := range values {
		if utf8.RuneCountInString(value) > InterestMaxLength {
			return ErrInterestTooLong
		}
	}
	return nil
}

// IsUserActive mirrors the baseline ban semantics used by edge authn:
// a missing user is inactive; an unbanned user is active; a banned user is
// inactive while ban_expires is NULL or in the future, and active after it
// passes.
func IsUserActive(exists bool, banned *bool, banExpires *time.Time, now time.Time) bool {
	if !exists {
		return false
	}
	if banned == nil || !*banned {
		return true
	}
	if banExpires == nil || banExpires.After(now) {
		return false
	}
	return true
}

// IsAuthSessionExpired reports whether a session is expired at now.
// A session is active only while expires_at is strictly after now, matching
// the baseline `expiresAt > new Date()` / `now.Before(expiresAt)` checks.
func IsAuthSessionExpired(expiresAt, now time.Time) bool {
	return !expiresAt.After(now)
}

// IsVerificationExpired reports whether a verification row is expired at now.
// Equality counts as expired so a credential is never valid at its expiry
// instant.
func IsVerificationExpired(expiresAt, now time.Time) bool {
	return !expiresAt.After(now)
}

// IsTwoFactorEnabled interprets the nullable users.two_factor_enabled flag:
// only an explicit true enables two-factor authentication.
func IsTwoFactorEnabled(value *bool) bool {
	return value != nil && *value
}

// VerificationOwnedBy reports whether a public.verifications row belongs to
// the given user. The table has no user_id column, so ownership is derived
// from the baseline identifier/value shapes:
//   - value equals the caller's user id (reset password, delete account,
//     trusted-device and OTP rows),
//   - identifier contains the caller's user id or email (email-OTP identifiers
//     are `<type>-otp-<email>`), or
//   - value is a JSON object carrying the caller's email (magic-link rows).
//
// Empty user ids never own a row.
func VerificationOwnedBy(identifier, value, userID, email string) bool {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false
	}
	if value == userID {
		return true
	}
	if containsCaseInsensitive(identifier, userID) {
		return true
	}
	email = strings.TrimSpace(email)
	if email == "" {
		return false
	}
	if containsCaseInsensitive(identifier, email) {
		return true
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(value), &payload); err != nil {
		return false
	}
	rawEmail, ok := payload["email"].(string)
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(rawEmail), email)
}

func containsCaseInsensitive(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}
