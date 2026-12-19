package store_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/edge/authn/store"
)

const (
	testActiveSecret   = "active-secret"
	testFallbackSecret = "fallback-secret"
)

// legacyKey is prefix "sk-lh-" plus 16 lowercase alnum chars (22 total).
var legacyKey = "sk-lh-" + strings.Repeat("a", 16)

// currentKey is prefix "sk-lh-" plus 58 lowercase alnum chars (64 total).
var currentKey = "sk-lh-" + strings.Repeat("b", 58)

func expectedHMAC(apiKey, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(apiKey))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestHashAPIKeyWithSecretKnownVectors(t *testing.T) {
	if got, want := store.HashAPIKeyWithSecret(legacyKey, testActiveSecret),
		"ffd3c6ef0dcfc9f5886fd75edb54726ae7a60cf6a1273362c23ab8fa94ce69b1"; got != want {
		t.Fatalf("legacy key HMAC = %s, want %s", got, want)
	}
	if got, want := store.HashAPIKeyWithSecret(currentKey, testActiveSecret),
		"c349b99baa84c197108eab01953ada0157d9acc27d105737525b709fa1e3cda1"; got != want {
		t.Fatalf("current key HMAC = %s, want %s", got, want)
	}
	if got, want := store.HashAPIKeyWithSecret("sk-lh-test-key", testActiveSecret),
		"0ff117c71f6b702950e1da75d154335bb7bd02555a4aad44c06195e27a447bc8"; got != want {
		t.Fatalf("simple key HMAC = %s, want %s", got, want)
	}
}

func TestAPIKeyHashCandidatesMatrix(t *testing.T) {
	key := currentKey
	tests := []struct {
		name     string
		secrets  store.HashSecrets
		want     []string
		wantErr  error
		wantLen  int
		checkRaw string
	}{
		{
			name:    "no active secret errors",
			secrets: store.HashSecrets{},
			wantErr: store.ErrMissingKeyVaultsSecret,
		},
		{
			name:    "fallback without active errors",
			secrets: store.HashSecrets{Fallback: testFallbackSecret},
			wantErr: store.ErrMissingKeyVaultsSecret,
		},
		{
			name:    "active only",
			secrets: store.HashSecrets{Active: testActiveSecret},
			want:    []string{expectedHMAC(key, testActiveSecret)},
		},
		{
			name:    "active then fallback",
			secrets: store.HashSecrets{Active: testActiveSecret, Fallback: testFallbackSecret},
			want: []string{
				expectedHMAC(key, testActiveSecret),
				expectedHMAC(key, testFallbackSecret),
			},
		},
		{
			name:    "fallback equal active deduplicated",
			secrets: store.HashSecrets{Active: testActiveSecret, Fallback: testActiveSecret},
			want:    []string{expectedHMAC(key, testActiveSecret)},
		},
		{
			name:    "blank fallback ignored",
			secrets: store.HashSecrets{Active: testActiveSecret, Fallback: "   \t\n"},
			want:    []string{expectedHMAC(key, testActiveSecret)},
		},
		{
			name:    "fallback kept raw without trimming",
			secrets: store.HashSecrets{Active: testActiveSecret, Fallback: "  fallback-secret  "},
			want: []string{
				expectedHMAC(key, testActiveSecret),
				expectedHMAC(key, "  fallback-secret  "),
			},
		},
		{
			name:    "whitespace active is truthy like Node",
			secrets: store.HashSecrets{Active: "   ", Fallback: testFallbackSecret},
			want: []string{
				expectedHMAC(key, "   "),
				expectedHMAC(key, testFallbackSecret),
			},
		},
		{
			name:    "legacy 16 suffix uses same HMAC candidates",
			secrets: store.HashSecrets{Active: testActiveSecret, Fallback: testFallbackSecret},
			want: []string{
				expectedHMAC(legacyKey, testActiveSecret),
				expectedHMAC(legacyKey, testFallbackSecret),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			testKey := key
			if strings.Contains(tc.name, "legacy") {
				testKey = legacyKey
			}
			got, err := store.APIKeyHashCandidates(testKey, tc.secrets)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				if len(got) != 0 {
					t.Fatalf("candidates = %v, want none", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("candidates = %v, want %v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("candidate[%d] = %s, want %s", i, got[i], tc.want[i])
				}
			}
			// No plain SHA-256 (no-secret) candidate may be emitted.
			plain := sha256.Sum256([]byte(testKey))
			plainHex := hex.EncodeToString(plain[:])
			for _, candidate := range got {
				if candidate == plainHex {
					t.Fatalf("candidate %s is plain SHA-256 without secret", candidate)
				}
			}
			// The candidates must not be the raw key or secret.
			for _, candidate := range got {
				if candidate == testKey || candidate == tc.secrets.Active || candidate == tc.secrets.Fallback {
					t.Fatalf("candidate leaked raw material: %s", candidate)
				}
			}
		})
	}
}

func TestHashSecretsFromEnv(t *testing.T) {
	t.Setenv(store.EnvKeyVaultsSecret, "")
	t.Setenv(store.EnvKeyVaultsFallbackSecret, "")
	if got := store.HashSecretsFromEnv(); got.Active != "" || got.Fallback != "" {
		t.Fatalf("empty env = %+v", got)
	}

	t.Setenv(store.EnvKeyVaultsSecret, testActiveSecret)
	t.Setenv(store.EnvKeyVaultsFallbackSecret, testFallbackSecret)
	if got := store.HashSecretsFromEnv(); got.Active != testActiveSecret || got.Fallback != testFallbackSecret {
		t.Fatalf("env = %+v", got)
	}

	// Values are raw: surrounding whitespace is preserved for both.
	t.Setenv(store.EnvKeyVaultsSecret, " active ")
	t.Setenv(store.EnvKeyVaultsFallbackSecret, " fallback ")
	if got := store.HashSecretsFromEnv(); got.Active != " active " || got.Fallback != " fallback " {
		t.Fatalf("raw env = %+v", got)
	}
}

func TestFindByKeyEnvSecretRules(t *testing.T) {
	key := currentKey
	expectedActive := []string{expectedHMAC(key, testActiveSecret), expectedHMAC(key, testFallbackSecret)}
	expectedSingle := []string{expectedHMAC(key, testActiveSecret)}

	tests := []struct {
		name       string
		active     string
		fallback   string
		wantErr    error
		wantHashes []string
	}{
		{
			name:       "active only",
			active:     testActiveSecret,
			fallback:   "",
			wantHashes: expectedSingle,
		},
		{
			name:       "active plus fallback order",
			active:     testActiveSecret,
			fallback:   testFallbackSecret,
			wantHashes: expectedActive,
		},
		{
			name:       "fallback equal active dedup",
			active:     testActiveSecret,
			fallback:   testActiveSecret,
			wantHashes: expectedSingle,
		},
		{
			name:       "blank fallback ignored",
			active:     testActiveSecret,
			fallback:   " \t ",
			wantHashes: expectedSingle,
		},
		{
			name:       "missing active",
			active:     "",
			fallback:   testFallbackSecret,
			wantErr:    store.ErrMissingKeyVaultsSecret,
			wantHashes: nil,
		},
		{
			name:       "whitespace active accepted raw",
			active:     "   ",
			fallback:   testFallbackSecret,
			wantHashes: []string{expectedHMAC(key, "   "), expectedHMAC(key, testFallbackSecret)},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(store.EnvKeyVaultsSecret, tc.active)
			t.Setenv(store.EnvKeyVaultsFallbackSecret, tc.fallback)

			state := &fakeDBState{queryFn: rowsResult()}
			s, err := store.NewAPIKeyStore(newFakeDB(t, state))
			if err != nil {
				t.Fatalf("NewAPIKeyStore: %v", err)
			}
			rec, err := s.FindByKey(context.Background(), key)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				if rec != nil {
					t.Fatalf("record = %+v, want nil", rec)
				}
				if len(state.recordedQueries()) != 0 {
					t.Fatalf("query should not run without secret: %+v", state.recordedQueries())
				}
				if err != nil && (strings.Contains(err.Error(), key) || strings.Contains(err.Error(), tc.fallback)) {
					t.Fatalf("error leaked key or fallback: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("FindByKey: %v", err)
			}
			if rec != nil {
				t.Fatalf("record = %+v, want nil", rec)
			}
			queries := state.recordedQueries()
			if len(queries) != 1 {
				t.Fatalf("queries = %d, want 1", len(queries))
			}
			if len(queries[0].args) != len(tc.wantHashes) {
				t.Fatalf("query args = %v, want %d hashes", queries[0].args, len(tc.wantHashes))
			}
			for i, want := range tc.wantHashes {
				if got, _ := queries[0].args[i].(string); got != want {
					t.Fatalf("arg[%d] = %q, want %q", i, got, want)
				}
			}
		})
	}
}

func TestFindByKeyMissingSecretAfterFormatCheck(t *testing.T) {
	t.Setenv(store.EnvKeyVaultsSecret, "")
	t.Setenv(store.EnvKeyVaultsFallbackSecret, testFallbackSecret)

	state := &fakeDBState{queryFn: rowsResult()}
	s, err := store.NewAPIKeyStore(newFakeDB(t, state))
	if err != nil {
		t.Fatalf("NewAPIKeyStore: %v", err)
	}

	// Invalid format returns nil before secret resolution (baseline order).
	for _, key := range []string{"", "bad-key", " " + currentKey, currentKey + " "} {
		rec, err := s.FindByKey(context.Background(), key)
		if err != nil || rec != nil {
			t.Fatalf("FindByKey(%q) = (%+v, %v), want (nil, nil)", key, rec, err)
		}
	}
	if len(state.recordedQueries()) != 0 {
		t.Fatalf("invalid keys must not query")
	}

	// Valid format reaches hash calculation and fails without active secret.
	rec, err := s.FindByKey(context.Background(), currentKey)
	if !errors.Is(err, store.ErrMissingKeyVaultsSecret) || rec != nil {
		t.Fatalf("FindByKey valid without secret = (%+v, %v)", rec, err)
	}
	if strings.Contains(err.Error(), currentKey) || strings.Contains(err.Error(), testFallbackSecret) {
		t.Fatalf("error leaked key or secret: %v", err)
	}
	if len(state.recordedQueries()) != 0 {
		t.Fatalf("missing secret must not query")
	}
}

func TestNewAPIKeyStoreOptionValidation(t *testing.T) {
	if _, err := store.NewAPIKeyStore(nil); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}

	db := newFakeDB(t, &fakeDBState{})
	_, err := store.NewAPIKeyStore(db, store.WithHashSecrets("", testFallbackSecret))
	if !errors.Is(err, store.ErrMissingKeyVaultsSecret) {
		t.Fatalf("empty active error = %v, want ErrMissingKeyVaultsSecret", err)
	}
	if strings.Contains(err.Error(), testFallbackSecret) {
		t.Fatalf("configuration error leaked fallback secret: %v", err)
	}

	// WithHashSecrets bypasses the environment entirely.
	t.Setenv(store.EnvKeyVaultsSecret, "")
	t.Setenv(store.EnvKeyVaultsFallbackSecret, "")
	state := &fakeDBState{queryFn: rowsResult()}
	s, err := store.NewAPIKeyStore(
		newFakeDB(t, state),
		store.WithHashSecrets(testActiveSecret, testFallbackSecret),
		store.WithPrefix("sk-custom-"),
	)
	if err != nil {
		t.Fatalf("NewAPIKeyStore with options: %v", err)
	}
	customKey := "sk-custom-" + strings.Repeat("z", 16)
	if _, err := s.FindByKey(context.Background(), customKey); err != nil {
		t.Fatalf("FindByKey custom prefix: %v", err)
	}
	queries := state.recordedQueries()
	if len(queries) != 1 {
		t.Fatalf("queries = %d, want 1", len(queries))
	}
	if got, _ := queries[0].args[0].(string); got != expectedHMAC(customKey, testActiveSecret) {
		t.Fatalf("arg[0] = %q, want active hash", got)
	}
	if got, _ := queries[0].args[1].(string); got != expectedHMAC(customKey, testFallbackSecret) {
		t.Fatalf("arg[1] = %q, want fallback hash", got)
	}

	// Default prefix rejects a custom-prefixed key.
	state2 := &fakeDBState{queryFn: rowsResult()}
	s2, err := store.NewAPIKeyStore(newFakeDB(t, state2), store.WithHashSecrets(testActiveSecret, ""))
	if err != nil {
		t.Fatalf("NewAPIKeyStore: %v", err)
	}
	if rec, err := s2.FindByKey(context.Background(), customKey); err != nil || rec != nil {
		t.Fatalf("custom prefix on default store = (%+v, %v), want nil,nil", rec, err)
	}
	if len(state2.recordedQueries()) != 0 {
		t.Fatalf("default store should reject custom prefix without query")
	}
}
