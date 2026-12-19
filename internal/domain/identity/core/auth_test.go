package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNormalizeUsername(t *testing.T) {
	valid := []struct {
		input string
		want  string
	}{
		{"  alice  ", "alice"},
		{"User_123", "User_123"},
		{strings.Repeat("a", UsernameMaxLength), strings.Repeat("a", UsernameMaxLength)},
	}
	for _, tc := range valid {
		got, err := NormalizeUsername(tc.input)
		if err != nil || got != tc.want {
			t.Fatalf("NormalizeUsername(%q) = %q, %v; want %q", tc.input, got, err, tc.want)
		}
	}

	if _, err := NormalizeUsername("   "); !errors.Is(err, ErrUsernameRequired) {
		t.Fatalf("blank username err = %v", err)
	}
	if _, err := NormalizeUsername(strings.Repeat("a", UsernameMaxLength+1)); !errors.Is(err, ErrUsernameTooLong) {
		t.Fatalf("long username err = %v", err)
	}
	for _, bad := range []string{"alice-bob", "alice bob", "a@b", "用户"} {
		if _, err := NormalizeUsername(bad); !errors.Is(err, ErrUsernameInvalid) {
			t.Fatalf("NormalizeUsername(%q) err = %v, want invalid", bad, err)
		}
	}
}

func TestNormalizeUniqueIdentityValue(t *testing.T) {
	if got := NormalizeUniqueIdentityValue("   "); got != nil {
		t.Fatalf("blank value = %q, want nil", *got)
	}
	for _, input := range []string{"a@example.com", " Alice@Example.com ", "123"} {
		got := NormalizeUniqueIdentityValue(input)
		if got == nil || *got != input {
			t.Fatalf("NormalizeUniqueIdentityValue(%q) = %v", input, got)
		}
	}
}

func TestNormalizeFullNameAndInterests(t *testing.T) {
	got, err := NormalizeFullName("  Alice Long  ")
	if err != nil || got != "Alice Long" {
		t.Fatalf("NormalizeFullName = %q, %v", got, err)
	}
	if _, err := NormalizeFullName(strings.Repeat("a", FullNameMaxLength+1)); !errors.Is(err, ErrFullNameTooLong) {
		t.Fatalf("long full name err = %v", err)
	}
	if err := ValidateInterests([]string{"reading", "music"}); err != nil {
		t.Fatalf("ValidateInterests valid: %v", err)
	}
	if err := ValidateInterests([]string{strings.Repeat("a", InterestMaxLength+1)}); !errors.Is(err, ErrInterestTooLong) {
		t.Fatalf("long interest err = %v", err)
	}
}

func TestIsUserActive(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	past := now.Add(-time.Second)
	future := now.Add(time.Second)
	yes, no := true, false

	if IsUserActive(false, nil, nil, now) {
		t.Fatal("missing user must be inactive")
	}
	if !IsUserActive(true, nil, nil, now) || !IsUserActive(true, &no, &future, now) {
		t.Fatal("unbanned user must be active regardless of ban_expires")
	}
	if IsUserActive(true, &yes, nil, now) {
		t.Fatal("banned user without expiry must be inactive")
	}
	if IsUserActive(true, &yes, &future, now) {
		t.Fatal("banned user with future ban_expires must be inactive")
	}
	if !IsUserActive(true, &yes, &now, now) {
		t.Fatal("ban expiring at now must be active per banExpires > now")
	}
	if !IsUserActive(true, &yes, &past, now) {
		t.Fatal("banned user with past ban_expires must be active")
	}
}

func TestSessionAndVerificationExpiryBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	if IsAuthSessionExpired(now.Add(time.Nanosecond), now) {
		t.Fatal("future session marked expired")
	}
	if !IsAuthSessionExpired(now, now) || !IsAuthSessionExpired(now.Add(-time.Second), now) {
		t.Fatal("session at/before now must be expired")
	}
	if IsVerificationExpired(now.Add(time.Nanosecond), now) {
		t.Fatal("future verification marked expired")
	}
	if !IsVerificationExpired(now, now) || !IsVerificationExpired(now.Add(-time.Second), now) {
		t.Fatal("verification at/before now must be expired")
	}
}

func TestIsTwoFactorEnabled(t *testing.T) {
	yes, no := true, false
	if IsTwoFactorEnabled(nil) || IsTwoFactorEnabled(&no) || !IsTwoFactorEnabled(&yes) {
		t.Fatal("two factor flag mapping mismatch")
	}
}

func TestVerificationOwnedBy(t *testing.T) {
	cases := []struct {
		name       string
		identifier string
		value      string
		userID     string
		email      string
		want       bool
	}{
		{name: "empty user never owns", identifier: "x", value: "", userID: "", email: "a@example.com", want: false},
		{name: "reset password value user id", identifier: "reset-password:tok", value: "user_1", userID: "user_1", email: "a@example.com", want: true},
		{name: "identifier contains user id", identifier: "2fa-otp-user_1", value: "hash:0", userID: "user_1", email: "a@example.com", want: true},
		{name: "email otp identifier contains email", identifier: "sign-in-otp-Alice@Example.com", value: "hash:0", userID: "user_1", email: "alice@example.com", want: true},
		{name: "magic link value json email", identifier: "magic-link-tok", value: `{"email":"alice@example.com","name":"A"}`, userID: "user_1", email: "alice@example.com", want: true},
		{name: "other user id not owned", identifier: "reset-password:tok", value: "user_2", userID: "user_1", email: "alice@example.com", want: false},
		{name: "other email not owned", identifier: "sign-in-otp-bob@example.com", value: "hash:0", userID: "user_1", email: "alice@example.com", want: false},
		{name: "malformed json value", identifier: "magic-link-tok", value: "not-json", userID: "user_1", email: "alice@example.com", want: false},
		{name: "json without email", identifier: "ooxml", value: `{"name":"x"}`, userID: "user_1", email: "alice@example.com", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := VerificationOwnedBy(tc.identifier, tc.value, tc.userID, tc.email); got != tc.want {
				t.Fatalf("VerificationOwnedBy = %v, want %v", got, tc.want)
			}
		})
	}
}
