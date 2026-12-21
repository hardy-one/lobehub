package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidateOAuthHandoffCreate(t *testing.T) {
	if err := ValidateOAuthHandoffCreate("id", "desktop", map[string]any{"code": "c"}); err != nil {
		t.Fatalf("valid handoff err = %v", err)
	}
	if err := ValidateOAuthHandoffCreate(" ", "desktop", map[string]any{}); !errors.Is(err, ErrOAuthHandoffIDRequired) {
		t.Fatalf("empty id err = %v", err)
	}
	if err := ValidateOAuthHandoffCreate("id", "", map[string]any{}); !errors.Is(err, ErrOAuthHandoffClientRequired) {
		t.Fatalf("empty client err = %v", err)
	}
	if err := ValidateOAuthHandoffCreate("id", strings.Repeat("c", OAuthHandoffClientMaxLength+1), map[string]any{}); !errors.Is(err, ErrOAuthHandoffClientTooLong) {
		t.Fatalf("long client err = %v", err)
	}
	if err := ValidateOAuthHandoffCreate("id", "desktop", nil); !errors.Is(err, ErrOAuthHandoffPayloadRequired) {
		t.Fatalf("nil payload err = %v", err)
	}
	if err := ValidateOAuthHandoffLookup("", "desktop"); !errors.Is(err, ErrOAuthHandoffIDRequired) {
		t.Fatalf("empty lookup id err = %v", err)
	}
	if err := ValidateOAuthHandoffLookup("id", ""); !errors.Is(err, ErrOAuthHandoffClientRequired) {
		t.Fatalf("empty lookup client err = %v", err)
	}
}

func TestOAuthHandoffExpiry(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	if IsOAuthHandoffExpired(now.Add(-OAuthHandoffTTL+time.Second), now) {
		t.Fatal("handoff inside TTL must not be expired")
	}
	if !IsOAuthHandoffExpired(now.Add(-OAuthHandoffTTL), now) {
		t.Fatal("handoff exactly at TTL cutoff must be expired")
	}
	if !IsOAuthHandoffExpired(now.Add(-OAuthHandoffTTL-time.Second), now) {
		t.Fatal("handoff past TTL must be expired")
	}
}
