package store_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/authn/store"
)

func pgStore(t *testing.T, options ...store.Option) *store.APIKeyStore {
	t.Helper()
	s, err := store.NewAPIKeyStore(testDB, options...)
	if err != nil {
		t.Fatalf("NewAPIKeyStore: %v", err)
	}
	return s
}

func requireRecord(t *testing.T, s *store.APIKeyStore, key string) *authn.APIKeyRecord {
	t.Helper()
	rec, err := s.FindByKey(testContext(t), key)
	if err != nil {
		t.Fatalf("FindByKey(%s): %v", key, err)
	}
	if rec == nil {
		t.Fatalf("FindByKey(%s) = nil, want record", key)
	}
	return rec
}

func requireNoRecord(t *testing.T, s *store.APIKeyStore, key string) {
	t.Helper()
	rec, err := s.FindByKey(testContext(t), key)
	if err != nil {
		t.Fatalf("FindByKey(%s): %v", key, err)
	}
	if rec != nil {
		t.Fatalf("FindByKey(%s) = %+v, want nil", key, rec)
	}
}

func TestAPIKeyStoreFindByKeyPGMatrix(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	fixedNow := time.Date(2030, 6, 7, 8, 9, 10, 0, time.UTC)
	past := fixedNow.Add(-time.Hour)
	future := fixedNow.Add(time.Hour)
	past2 := fixedNow.Add(-2 * time.Hour)
	future2 := fixedNow.Add(2 * time.Hour)

	emptyScopes := []string{}
	starScopes := []string{"*"}
	restrictedScopes := []string{"file:read", "chat:write"}
	disabledScopes := []string{"read"}

	kFull := currentFormatKey(1)
	kLegacy := legacyFormatKey(2)
	kDisabled := currentFormatKey(3)
	kExpired := currentFormatKey(4)
	kFallback := currentFormatKey(5)
	kNullHash := currentFormatKey(6)
	kRestricted := currentFormatKey(7)
	kUnknown := currentFormatKey(8)

	activeHash := store.HashAPIKeyWithSecret(kFull, testActiveSecret)
	legacyHash := store.HashAPIKeyWithSecret(kLegacy, testActiveSecret)
	disabledHash := store.HashAPIKeyWithSecret(kDisabled, testActiveSecret)
	expiredHash := store.HashAPIKeyWithSecret(kExpired, testActiveSecret)
	fallbackHash := store.HashAPIKeyWithSecret(kFallback, testFallbackSecret)
	restrictedHash := store.HashAPIKeyWithSecret(kRestricted, testActiveSecret)
	if store.HashAPIKeyWithSecret(kFallback, testActiveSecret) == fallbackHash {
		t.Fatal("fallback hash unexpectedly equals active hash")
	}

	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_full", Name: "Full key", KeyHash: activeHash, Enabled: true,
		UserID: "alice",
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_legacy", Name: "Legacy key", KeyHash: legacyHash, Enabled: true,
		Scopes: &starScopes, ExpiresAt: timePtr(future), UserID: "bob",
		WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_disabled", Name: "Disabled key", KeyHash: disabledHash, Enabled: false,
		Scopes: &disabledScopes, ExpiresAt: timePtr(future2), UserID: "alice",
		WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_expired", Name: "Expired key", KeyHash: expiredHash, Enabled: true,
		Scopes: &emptyScopes, ExpiresAt: timePtr(past), UserID: "bob",
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_fallback", Name: "Fallback key", KeyHash: fallbackHash, Enabled: true,
		Scopes: &starScopes, ExpiresAt: timePtr(future2), UserID: "alice",
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_null_hash", Name: "Null hash key", KeyHash: "", Enabled: true,
		Scopes: &restrictedScopes, UserID: "alice",
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_restricted", Name: "Restricted key", KeyHash: restrictedHash, Enabled: true,
		Scopes: &restrictedScopes, ExpiresAt: timePtr(past2), UserID: "bob",
		WorkspaceID: stringPtr("ws_1"),
	})
	// A valid key that was never issued.
	insertAPIKeyRow(t, apiKeyFixture{ID: "key_unrelated", Name: "Unrelated", KeyHash: store.HashAPIKeyWithSecret(currentFormatKey(99), testActiveSecret), Enabled: true, UserID: "alice"})

	// Duplicate non-NULL key_hash must be rejected by the unique constraint.
	dupErr := testDB.QueryRowContext(context.Background(), `INSERT INTO api_keys
		(id, name, key, key_hash, enabled, user_id) VALUES ($1, $2, $3, $4, true, $5) RETURNING id`,
		"key_dup", "Dup", "enc_dup", activeHash, "alice").Scan(new(string))
	var pgErr *pgconn.PgError
	if dupErr == nil || !errors.As(dupErr, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("duplicate key_hash insert error = %v, want SQLSTATE 23505", dupErr)
	}

	s := pgStore(t, store.WithHashSecrets(testActiveSecret, testFallbackSecret))

	// Full current-format key: NULL workspace/scopes/expiry, enabled true.
	full := requireRecord(t, s, kFull)
	if full.ID != "key_full" || full.Name != "Full key" || full.UserID != "alice" ||
		!full.Enabled || full.WorkspaceID != nil || full.ExpiresAt != nil || full.Scopes != nil {
		t.Fatalf("full record = %+v", full)
	}

	// Legacy 16-char suffix resolves via the same HMAC; scopes/workspace/expiry map.
	legacy := requireRecord(t, s, kLegacy)
	if legacy.ID != "key_legacy" || legacy.UserID != "bob" || !legacy.Enabled {
		t.Fatalf("legacy record = %+v", legacy)
	}
	if legacy.WorkspaceID == nil || *legacy.WorkspaceID != "ws_1" {
		t.Fatalf("legacy workspace = %v", legacy.WorkspaceID)
	}
	if legacy.ExpiresAt == nil || !legacy.ExpiresAt.Equal(future) || legacy.ExpiresAt.Location() != time.UTC {
		t.Fatalf("legacy expires = %v (loc %v), want %v UTC", legacy.ExpiresAt, legacy.ExpiresAt.Location(), future)
	}
	if legacy.Scopes == nil || len(*legacy.Scopes) != 1 || (*legacy.Scopes)[0] != "*" {
		t.Fatalf("legacy scopes = %#v", legacy.Scopes)
	}

	// Disabled and expired rows are returned; the verifier rejects them.
	disabled := requireRecord(t, s, kDisabled)
	if disabled.ID != "key_disabled" || disabled.Enabled {
		t.Fatalf("disabled record = %+v", disabled)
	}
	if disabled.Scopes == nil || len(*disabled.Scopes) != 1 || (*disabled.Scopes)[0] != "read" {
		t.Fatalf("disabled scopes = %#v", disabled.Scopes)
	}
	expired := requireRecord(t, s, kExpired)
	if expired.ID != "key_expired" || !expired.Enabled || expired.ExpiresAt == nil || !expired.ExpiresAt.Equal(past) {
		t.Fatalf("expired record = %+v", expired)
	}
	if expired.Scopes == nil || len(*expired.Scopes) != 0 {
		t.Fatalf("expired scopes = %#v, want non-nil empty", expired.Scopes)
	}

	// Key stored under the rotation fallback secret.
	fallback := requireRecord(t, s, kFallback)
	if fallback.ID != "key_fallback" || fallback.Name != "Fallback key" {
		t.Fatalf("fallback record = %+v", fallback)
	}

	// Restricted scopes preserve order and values.
	restricted := requireRecord(t, s, kRestricted)
	if restricted.Scopes == nil || len(*restricted.Scopes) != 2 ||
		(*restricted.Scopes)[0] != "file:read" || (*restricted.Scopes)[1] != "chat:write" {
		t.Fatalf("restricted scopes = %#v", restricted.Scopes)
	}
	if restricted.WorkspaceID == nil || *restricted.WorkspaceID != "ws_1" {
		t.Fatalf("restricted workspace = %v", restricted.WorkspaceID)
	}

	// Misses: unknown valid key, NULL key_hash row, and invalid formats.
	requireNoRecord(t, s, kUnknown)
	requireNoRecord(t, s, kNullHash)
	requireNoRecord(t, s, "bad-key")
	requireNoRecord(t, s, strings.ToUpper(kFull))
	requireNoRecord(t, s, " "+kFull)
}

func TestAPIKeyStoreEnvSecretsPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	kActive := currentFormatKey(11)
	kFallback := currentFormatKey(12)
	kWhitespaceActive := currentFormatKey(13)

	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_active", KeyHash: store.HashAPIKeyWithSecret(kActive, testActiveSecret),
		Enabled: true, UserID: "alice",
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_fallback", KeyHash: store.HashAPIKeyWithSecret(kFallback, testFallbackSecret),
		Enabled: true, UserID: "alice",
	})

	// Default store reads env per lookup: active then fallback both work.
	t.Setenv(store.EnvKeyVaultsSecret, testActiveSecret)
	t.Setenv(store.EnvKeyVaultsFallbackSecret, testFallbackSecret)
	s := pgStore(t)
	if rec := requireRecord(t, s, kActive); rec.ID != "key_active" {
		t.Fatalf("active record = %+v", rec)
	}
	if rec := requireRecord(t, s, kFallback); rec.ID != "key_fallback" {
		t.Fatalf("fallback record = %+v", rec)
	}

	// Fallback equal to active is deduplicated, so fallback-only row misses.
	t.Setenv(store.EnvKeyVaultsFallbackSecret, testActiveSecret)
	if rec := requireRecord(t, s, kActive); rec.ID != "key_active" {
		t.Fatalf("dedup active record = %+v", rec)
	}
	requireNoRecord(t, s, kFallback)

	// Missing active secret fails closed on valid keys but invalid format still
	// returns nil before secret resolution.
	t.Setenv(store.EnvKeyVaultsSecret, "")
	t.Setenv(store.EnvKeyVaultsFallbackSecret, testFallbackSecret)
	rec, err := s.FindByKey(testContext(t), kActive)
	if !errors.Is(err, store.ErrMissingKeyVaultsSecret) || rec != nil {
		t.Fatalf("missing active FindByKey = (%+v, %v), want ErrMissingKeyVaultsSecret", rec, err)
	}
	if strings.Contains(err.Error(), kActive) || strings.Contains(err.Error(), testFallbackSecret) {
		t.Fatalf("error leaked key or secret: %v", err)
	}
	if rec, err := s.FindByKey(testContext(t), "invalid-key"); err != nil || rec != nil {
		t.Fatalf("invalid key with missing secret = (%+v, %v), want nil,nil", rec, err)
	}

	// Whitespace-only active is truthy in Node and used raw.
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_ws_active", KeyHash: store.HashAPIKeyWithSecret(kWhitespaceActive, "   "),
		Enabled: true, UserID: "alice",
	})
	t.Setenv(store.EnvKeyVaultsSecret, "   ")
	t.Setenv(store.EnvKeyVaultsFallbackSecret, testFallbackSecret)
	if rec := requireRecord(t, s, kWhitespaceActive); rec.ID != "key_ws_active" {
		t.Fatalf("whitespace active record = %+v", rec)
	}
	if rec := requireRecord(t, s, kFallback); rec.ID != "key_fallback" {
		t.Fatalf("fallback with whitespace active record = %+v", rec)
	}

	// Injected options work independently of an empty environment.
	t.Setenv(store.EnvKeyVaultsSecret, "")
	t.Setenv(store.EnvKeyVaultsFallbackSecret, "")
	injected := pgStore(t, store.WithHashSecrets(testActiveSecret, testFallbackSecret))
	if rec := requireRecord(t, injected, kActive); rec.ID != "key_active" {
		t.Fatalf("injected active record = %+v", rec)
	}
	if rec := requireRecord(t, injected, kFallback); rec.ID != "key_fallback" {
		t.Fatalf("injected fallback record = %+v", rec)
	}
}

func TestAPIKeyStoreUpdateLastUsedPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")

	kTarget := currentFormatKey(21)
	kOther := currentFormatKey(22)
	oldLastUsed := time.Date(2029, 1, 2, 3, 4, 5, 0, time.UTC)
	expires := time.Date(2035, 1, 2, 3, 4, 5, 0, time.UTC)
	restricted := []string{"file:read"}

	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_target", Name: "Target", KeyHash: store.HashAPIKeyWithSecret(kTarget, testActiveSecret),
		Enabled: true, Scopes: &restricted, ExpiresAt: timePtr(expires),
		UserID: "alice", WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_other", Name: "Other", KeyHash: store.HashAPIKeyWithSecret(kOther, testActiveSecret),
		Enabled: true, LastUsedAt: timePtr(oldLastUsed), UserID: "alice",
	})

	beforeTarget := fetchAPIKeyRow(t, "key_target")
	beforeOther := fetchAPIKeyRow(t, "key_other")

	fixed := time.Date(2031, 5, 6, 7, 8, 9, 123456000, time.FixedZone("UTC+8", 8*3600))
	wantUTC := fixed.UTC()
	s := pgStore(t,
		store.WithHashSecrets(testActiveSecret, ""),
		store.WithClock(func() time.Time { return fixed }),
	)

	if err := s.UpdateLastUsed(testContext(t), "key_target"); err != nil {
		t.Fatalf("UpdateLastUsed: %v", err)
	}

	afterTarget := fetchAPIKeyRow(t, "key_target")
	afterOther := fetchAPIKeyRow(t, "key_other")
	assertRowUnchangedExceptLastUsed(t, beforeTarget, afterTarget)
	if !afterTarget.LastUsedAt.Valid || !afterTarget.LastUsedAt.Time.Equal(wantUTC) {
		t.Fatalf("target last_used_at = %+v, want %v", afterTarget.LastUsedAt, wantUTC)
	}
	assertRowsEqual(t, beforeOther, afterOther)

	// Zero affected rows (unknown id) is not an error and touches no row.
	if err := s.UpdateLastUsed(testContext(t), "missing_id"); err != nil {
		t.Fatalf("UpdateLastUsed missing id: %v", err)
	}
	assertRowsEqual(t, afterTarget, fetchAPIKeyRow(t, "key_target"))
	assertRowsEqual(t, afterOther, fetchAPIKeyRow(t, "key_other"))

	// Canceled context propagates and does not update.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	err := s.UpdateLastUsed(canceledCtx, "key_target")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("UpdateLastUsed canceled error = %v, want context.Canceled", err)
	}
	assertRowsEqual(t, afterTarget, fetchAPIKeyRow(t, "key_target"))

	if _, err := s.FindByKey(canceledCtx, kTarget); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindByKey canceled error = %v, want context.Canceled", err)
	}
	if strings.Contains(err.Error(), testActiveSecret) || strings.Contains(err.Error(), kTarget) {
		t.Fatalf("error leaked secrets: %v", err)
	}
}

func TestAPIKeyStoreConcurrencyAndPoolCleanupPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	const rowCount = 4
	keys := make([]string, rowCount)
	ids := make([]string, rowCount)
	restricted := []string{"file:read"}
	for i := 0; i < rowCount; i++ {
		keys[i] = currentFormatKey(100 + i)
		ids[i] = fmt.Sprintf("key_concurrent_%d", i)
		var scopes *[]string
		if i%2 == 1 {
			scopes = &restricted
		}
		insertAPIKeyRow(t, apiKeyFixture{
			ID: ids[i], Name: ids[i], KeyHash: store.HashAPIKeyWithSecret(keys[i], testActiveSecret),
			Enabled: true, Scopes: scopes, UserID: "alice",
		})
	}
	unknownKey := currentFormatKey(999)
	fixed := time.Date(2032, 1, 1, 0, 0, 0, 0, time.UTC)

	shared := pgStore(t,
		store.WithHashSecrets(testActiveSecret, testFallbackSecret),
		store.WithClock(func() time.Time { return fixed }),
	)

	ctx := testContext(t)
	const workers = 8
	const iterations = 25
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				idx := (worker + i) % rowCount
				rec, err := shared.FindByKey(ctx, keys[idx])
				if err != nil {
					errs <- fmt.Errorf("worker %d FindByKey row %d: %w", worker, idx, err)
					return
				}
				if rec == nil || rec.ID != ids[idx] {
					errs <- fmt.Errorf("worker %d FindByKey row %d = %+v", worker, idx, rec)
					return
				}
				if rec.WorkspaceID != nil || !rec.Enabled {
					errs <- fmt.Errorf("worker %d record mapping = %+v", worker, rec)
					return
				}
				if idx%2 == 1 {
					if rec.Scopes == nil || len(*rec.Scopes) != 1 || (*rec.Scopes)[0] != "file:read" {
						errs <- fmt.Errorf("worker %d scopes = %#v", worker, rec.Scopes)
						return
					}
				} else if rec.Scopes != nil {
					errs <- fmt.Errorf("worker %d null scopes = %#v", worker, rec.Scopes)
					return
				}
				miss, err := shared.FindByKey(ctx, unknownKey)
				if err != nil {
					errs <- fmt.Errorf("worker %d unknown lookup: %w", worker, err)
					return
				}
				if miss != nil {
					errs <- fmt.Errorf("worker %d unknown lookup = %+v", worker, miss)
					return
				}
				if i%5 == 0 {
					if err := shared.UpdateLastUsed(ctx, ids[idx]); err != nil {
						errs <- fmt.Errorf("worker %d UpdateLastUsed: %w", worker, err)
						return
					}
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if t.Failed() {
		t.FailNow()
	}

	// Repeated queries/updates must not leak connections.
	for i := 0; i < 100; i++ {
		rec, err := shared.FindByKey(ctx, keys[0])
		if err != nil || rec == nil || rec.ID != ids[0] {
			t.Fatalf("repeat FindByKey %d = (%+v, %v)", i, rec, err)
		}
		if err := shared.UpdateLastUsed(ctx, ids[0]); err != nil {
			t.Fatalf("repeat UpdateLastUsed %d: %v", i, err)
		}
	}
	stats := testDB.Stats()
	if stats.InUse != 0 {
		t.Fatalf("pool InUse = %d after all queries, want 0", stats.InUse)
	}
	if stats.OpenConnections > 8 {
		t.Fatalf("OpenConnections = %d, want <= 8", stats.OpenConnections)
	}
}

type fakeWorkspaceAccess struct {
	active  bool
	allowed bool
	err     error
	calls   int
}

func (f *fakeWorkspaceAccess) HasActiveWorkspaceMembership(context.Context, string, string) (bool, error) {
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	return f.active, nil
}

func (f *fakeWorkspaceAccess) CanUseWorkspaceAPIKeys(context.Context, string) (bool, error) {
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	return f.allowed, nil
}

type recordingLastUsed struct {
	ch     chan string
	mu     sync.Mutex
	gotIDs []string
}

func newRecordingLastUsed() *recordingLastUsed {
	return &recordingLastUsed{ch: make(chan string, 16)}
}

func (r *recordingLastUsed) UpdateLastUsed(_ context.Context, apiKeyID string) error {
	r.mu.Lock()
	r.gotIDs = append(r.gotIDs, apiKeyID)
	r.mu.Unlock()
	select {
	case r.ch <- apiKeyID:
	default:
	}
	return nil
}

func (r *recordingLastUsed) waitFor(t *testing.T, wantID string) {
	t.Helper()
	select {
	case got := <-r.ch:
		if got != wantID {
			t.Fatalf("lastUsed id = %q, want %q", got, wantID)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for lastUsed(%q)", wantID)
	}
}

func TestAPIKeyVerifierWithRealStorePG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")

	fixedNow := time.Date(2030, 6, 7, 8, 9, 10, 0, time.UTC)
	past := fixedNow.Add(-time.Hour)
	future := fixedNow.Add(time.Hour)
	restricted := []string{"file:read"}
	empty := []string{}

	kSuccess := currentFormatKey(201)
	kDisabled := currentFormatKey(202)
	kExpired := currentFormatKey(203)
	kFuture := currentFormatKey(204)
	kRestricted := currentFormatKey(205)
	kEmptyScopes := currentFormatKey(206)
	kWorkspace := currentFormatKey(207)
	kFuture2 := currentFormatKey(208)

	insertAPIKeyRow(t, apiKeyFixture{ID: "key_success", Name: "Success", KeyHash: store.HashAPIKeyWithSecret(kSuccess, testActiveSecret), Enabled: true, UserID: "alice"})
	insertAPIKeyRow(t, apiKeyFixture{ID: "key_disabled", KeyHash: store.HashAPIKeyWithSecret(kDisabled, testActiveSecret), Enabled: false, UserID: "alice"})
	insertAPIKeyRow(t, apiKeyFixture{ID: "key_expired", KeyHash: store.HashAPIKeyWithSecret(kExpired, testActiveSecret), Enabled: true, ExpiresAt: timePtr(past), UserID: "alice"})
	insertAPIKeyRow(t, apiKeyFixture{ID: "key_future", KeyHash: store.HashAPIKeyWithSecret(kFuture, testActiveSecret), Enabled: true, ExpiresAt: timePtr(future), UserID: "alice"})
	insertAPIKeyRow(t, apiKeyFixture{ID: "key_restricted", KeyHash: store.HashAPIKeyWithSecret(kRestricted, testActiveSecret), Enabled: true, Scopes: &restricted, UserID: "alice"})
	insertAPIKeyRow(t, apiKeyFixture{ID: "key_empty_scopes", KeyHash: store.HashAPIKeyWithSecret(kEmptyScopes, testActiveSecret), Enabled: true, Scopes: &empty, UserID: "alice"})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_workspace", KeyHash: store.HashAPIKeyWithSecret(kWorkspace, testActiveSecret),
		Enabled: true, UserID: "alice", WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{ID: "key_future2", KeyHash: store.HashAPIKeyWithSecret(kFuture2, testActiveSecret), Enabled: true, ExpiresAt: timePtr(future), UserID: "alice"})

	s := pgStore(t, store.WithHashSecrets(testActiveSecret, ""))
	workspace := &fakeWorkspaceAccess{active: true, allowed: true}
	lastUsed := newRecordingLastUsed()
	verifier := &authn.APIKeyVerifier{
		Store:     s,
		LastUsed:  lastUsed,
		Workspace: workspace,
		Clock:     func() time.Time { return fixedNow },
	}

	verify := func(key string, headers map[string]string) (*authn.APIKeyResult, error) {
		if headers == nil {
			headers = map[string]string{}
		}
		headers[authn.HeaderAPIKey] = key
		req := authn.Request{
			Method: "POST",
			Path:   "/trpc/topic.list",
			Header: httpHeader(headers),
		}
		return verifier.Verify(testContext(t), authn.TransportTRPC, req, authn.EdgeInfo{})
	}

	// Personal full-access success.
	result, err := verify(kSuccess, nil)
	if err != nil {
		t.Fatalf("Verify success: %v", err)
	}
	if result.UserID != "alice" || result.APIKeyID != "key_success" || result.APIKeyName != "Success" || result.WorkspaceID != "" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Scopes != nil || result.Actor.APIKeyScopes() != nil {
		t.Fatalf("null scopes widened: result=%#v actor=%#v", result.Scopes, result.Actor.APIKeyScopes())
	}
	lastUsed.waitFor(t, "key_success")

	// Disabled key is returned by the store but rejected by the verifier.
	disabledRec := requireRecord(t, s, kDisabled)
	if disabledRec.Enabled {
		t.Fatalf("disabled store record = %+v", disabledRec)
	}
	if _, err := verify(kDisabled, nil); !errors.Is(err, authn.ErrInvalidCredential) {
		t.Fatalf("disabled Verify error = %v, want ErrInvalidCredential", err)
	}

	// Expired key: store returns it, verifier rejects with ErrExpired.
	expiredRec := requireRecord(t, s, kExpired)
	if expiredRec.ExpiresAt == nil || !expiredRec.ExpiresAt.Equal(past) {
		t.Fatalf("expired store record = %+v", expiredRec)
	}
	if _, err := verify(kExpired, nil); !errors.Is(err, authn.ErrExpired) {
		t.Fatalf("expired Verify error = %v, want ErrExpired", err)
	}

	// Future expiry and restricted scopes pass and preserve scopes.
	if result, err := verify(kFuture, nil); err != nil || result.APIKeyID != "key_future" {
		t.Fatalf("future key = (%+v, %v)", result, err)
	}
	lastUsed.waitFor(t, "key_future")

	result, err = verify(kRestricted, nil)
	if err != nil {
		t.Fatalf("restricted Verify: %v", err)
	}
	if len(result.Scopes) != 1 || result.Scopes[0] != "file:read" {
		t.Fatalf("restricted scopes = %#v", result.Scopes)
	}
	if !authn.HasAPIKeyScope(result.Actor.APIKeyScopes(), "file:read") ||
		authn.HasAPIKeyScope(result.Actor.APIKeyScopes(), "file:write") {
		t.Fatalf("restricted actor scopes = %#v", result.Actor.APIKeyScopes())
	}
	lastUsed.waitFor(t, "key_restricted")

	// Restricted empty scope list stays non-nil and satisfies nothing.
	result, err = verify(kEmptyScopes, nil)
	if err != nil {
		t.Fatalf("empty scopes Verify: %v", err)
	}
	if result.Scopes == nil || len(result.Scopes) != 0 || result.Actor.APIKeyScopes() == nil || len(result.Actor.APIKeyScopes()) != 0 {
		t.Fatalf("empty scopes widened: result=%#v actor=%#v", result.Scopes, result.Actor.APIKeyScopes())
	}
	if authn.HasAPIKeyScope(result.Actor.APIKeyScopes(), "file:read") {
		t.Fatal("empty restricted scopes must satisfy no permission")
	}
	lastUsed.waitFor(t, "key_empty_scopes")

	// Workspace key requires matching header and active membership/entitlement.
	result, err = verify(kWorkspace, map[string]string{authn.HeaderWorkspaceID: "ws_1"})
	if err != nil {
		t.Fatalf("workspace Verify: %v", err)
	}
	if result.WorkspaceID != "ws_1" || result.Actor.WorkspaceID() != "ws_1" {
		t.Fatalf("workspace result = %+v", result)
	}
	if workspace.calls != 2 {
		t.Fatalf("workspace port calls = %d, want 2", workspace.calls)
	}
	lastUsed.waitFor(t, "key_workspace")

	workspace.active = false
	if _, err := verify(kWorkspace, map[string]string{authn.HeaderWorkspaceID: "ws_1"}); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("inactive workspace Verify error = %v, want ErrForbidden", err)
	}
	workspace.active = true
	workspace.allowed = false
	if _, err := verify(kWorkspace, map[string]string{authn.HeaderWorkspaceID: "ws_1"}); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("unentitled workspace Verify error = %v, want ErrForbidden", err)
	}

	// A key with no scopes is still valid; confirm no last-used update occurred
	// for the rejected attempts above (channel has only successful IDs).
	select {
	case unexpected := <-lastUsed.ch:
		t.Fatalf("unexpected lastUsed update for rejected attempt: %q", unexpected)
	default:
	}
}

func httpHeader(values map[string]string) http.Header {
	header := make(http.Header, len(values))
	for key, value := range values {
		header.Set(key, value)
	}
	return header
}
