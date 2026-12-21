package core

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// OAuthHandoffTTL mirrors the baseline five-minute handoff expiry.
	OAuthHandoffTTL = 5 * time.Minute
	// OAuthHandoffClientMaxLength mirrors the oauth_handoffs.client varchar(50).
	OAuthHandoffClientMaxLength = 50
)

// Sentinel validation errors for OAuth handoff records.
var (
	ErrOAuthHandoffIDRequired      = errors.New("oauth handoff id is required")
	ErrOAuthHandoffClientRequired  = errors.New("oauth handoff client is required")
	ErrOAuthHandoffClientTooLong   = errors.New("oauth handoff client is too long")
	ErrOAuthHandoffPayloadRequired = errors.New("oauth handoff payload is required")
)

// ValidateOAuthHandoffCreate validates a new handoff record.
func ValidateOAuthHandoffCreate(id, client string, payload map[string]any) error {
	if err := ValidateOAuthHandoffLookup(id, client); err != nil {
		return err
	}
	if payload == nil {
		return ErrOAuthHandoffPayloadRequired
	}
	return nil
}

// ValidateOAuthHandoffLookup validates the (id, client) pair used by
// fetch/consume and exists lookups.
func ValidateOAuthHandoffLookup(id, client string) error {
	if strings.TrimSpace(id) == "" {
		return ErrOAuthHandoffIDRequired
	}
	if strings.TrimSpace(client) == "" {
		return ErrOAuthHandoffClientRequired
	}
	if utf8.RuneCountInString(client) > OAuthHandoffClientMaxLength {
		return ErrOAuthHandoffClientTooLong
	}
	return nil
}

// OAuthHandoffCutoff returns the inclusive expiration cutoff for now: rows
// created strictly after the cutoff are live. Matches the baseline
// `created_at > now - 5 minutes` predicate.
func OAuthHandoffCutoff(now time.Time) time.Time {
	return now.UTC().Add(-OAuthHandoffTTL)
}

// IsOAuthHandoffExpired reports whether createdAt is no longer consumable at
// now.
func IsOAuthHandoffExpired(createdAt, now time.Time) bool {
	return !createdAt.After(OAuthHandoffCutoff(now))
}
