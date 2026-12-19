package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/authn/store"
)

func pgWorkspaceAccess(t *testing.T) *store.WorkspaceAccess {
	t.Helper()
	wa, err := store.NewWorkspaceAccess(testDB)
	if err != nil {
		t.Fatalf("NewWorkspaceAccess: %v", err)
	}
	return wa
}

func insertWorkspaceMember(t *testing.T, workspaceID, userID string, deletedAt *time.Time) {
	t.Helper()
	var deletedArg any
	if deletedAt != nil {
		deletedArg = deletedAt.UTC()
	}
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, deleted_at) VALUES ($1, $2, $3)`,
		workspaceID, userID, deletedArg)
}

func TestWorkspaceAccessMembershipPGMatrix(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave", "frank", "ws_1"} {
		insertUser(t, user)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertWorkspace(t, "ws_cascade", "frank")

	deletedAt := time.Date(2029, 3, 4, 5, 6, 7, 0, time.UTC)
	insertWorkspaceMember(t, "ws_1", "alice", nil)
	insertWorkspaceMember(t, "ws_1", "bob", &deletedAt)
	insertWorkspaceMember(t, "ws_2", "carol", nil)
	insertWorkspaceMember(t, "ws_2", "dave", nil)
	insertWorkspaceMember(t, "ws_cascade", "frank", nil)

	wa := pgWorkspaceAccess(t)
	ctx := testContext(t)
	check := func(userID, workspaceID string, want bool) {
		t.Helper()
		got, err := wa.HasActiveWorkspaceMembership(ctx, userID, workspaceID)
		if err != nil {
			t.Fatalf("HasActiveWorkspaceMembership(%q, %q): %v", userID, workspaceID, err)
		}
		if got != want {
			t.Fatalf("HasActiveWorkspaceMembership(%q, %q) = %v, want %v", userID, workspaceID, got, want)
		}
	}

	// Active member vs soft-deleted member in the same workspace.
	check("alice", "ws_1", true)
	check("bob", "ws_1", false)
	// Multiple active members in one workspace.
	check("carol", "ws_2", true)
	check("dave", "ws_2", true)
	// Cross-workspace and missing member.
	check("alice", "ws_2", false)
	check("carol", "ws_1", false)
	check("nobody", "ws_1", false)
	// Missing workspace row.
	check("alice", "ws_missing", false)
	// Parameter order: userID and workspaceID are not interchangeable.
	check("ws_1", "alice", false)
	check("alice", "ws_1", true)

	// Deleting the workspace cascades the membership row; existence join and
	// FK keep the result false.
	execSQL(t, `DELETE FROM workspaces WHERE id = $1`, "ws_cascade")
	check("frank", "ws_cascade", false)

	// Soft-delete is evaluated live: restoring deleted_at makes it active again.
	execSQL(t, `UPDATE workspace_members SET deleted_at = NULL WHERE workspace_id = $1 AND user_id = $2`,
		"ws_1", "bob")
	check("bob", "ws_1", true)

	// Blank/whitespace parameters fail closed without touching the database.
	for _, tc := range []struct{ userID, workspaceID string }{
		{"", "ws_1"},
		{"alice", ""},
		{"   ", "ws_1"},
		{"alice", "\t\n"},
	} {
		got, err := wa.HasActiveWorkspaceMembership(ctx, tc.userID, tc.workspaceID)
		if err != nil || got {
			t.Fatalf("blank (%q, %q) = (%v, %v), want (false, nil)", tc.userID, tc.workspaceID, got, err)
		}
	}

	// SQL injection shaped IDs stay parameters and cannot match or mutate.
	injectionIDs := []string{
		"alice' OR '1'='1",
		"ws_1' OR '1'='1",
		"'; DROP TABLE workspace_members; --",
		"alice' --",
	}
	for _, id := range injectionIDs {
		if got, err := wa.HasActiveWorkspaceMembership(ctx, id, "ws_1"); err != nil || got {
			t.Fatalf("injection user %q = (%v, %v), want (false, nil)", id, got, err)
		}
		if got, err := wa.HasActiveWorkspaceMembership(ctx, "alice", id); err != nil || got {
			t.Fatalf("injection workspace %q = (%v, %v), want (false, nil)", id, got, err)
		}
	}
	check("alice", "ws_1", true)

	// Context cancellation and deadline propagation.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := wa.HasActiveWorkspaceMembership(canceledCtx, "alice", "ws_1")
	if got || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled = (%v, %v), want context.Canceled", got, err)
	}
	if strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "ws_1") {
		t.Fatalf("canceled error leaked ids: %v", err)
	}
	deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer deadlineCancel()
	got, err = wa.HasActiveWorkspaceMembership(deadlineCtx, "alice", "ws_1")
	if got || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline = (%v, %v), want context.DeadlineExceeded", got, err)
	}
}

func TestWorkspaceAccessCanUseWorkspaceAPIKeysPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")

	wa := pgWorkspaceAccess(t)
	ctx := testContext(t)
	for _, workspaceID := range []string{"ws_1", "ws_missing", "", "   ", "ws_1' OR '1'='1"} {
		allowed, err := wa.CanUseWorkspaceAPIKeys(ctx, workspaceID)
		if err != nil || !allowed {
			t.Fatalf("CanUseWorkspaceAPIKeys(%q) = (%v, %v), want (true, nil)", workspaceID, allowed, err)
		}
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if allowed, err := wa.CanUseWorkspaceAPIKeys(canceledCtx, "ws_1"); err != nil || !allowed {
		t.Fatalf("canceled CanUseWorkspaceAPIKeys = (%v, %v), want (true, nil)", allowed, err)
	}
}

func TestWorkspaceAccessDatabaseErrorSanitizedPG(t *testing.T) {
	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	wa, err := store.NewWorkspaceAccess(closedDB)
	if err != nil {
		t.Fatalf("NewWorkspaceAccess: %v", err)
	}

	got, err := wa.HasActiveWorkspaceMembership(testContext(t), "user_secret", "ws_secret")
	if got || err == nil {
		t.Fatalf("closed db = (%v, %v), want error", got, err)
	}
	if !strings.Contains(err.Error(), "query active workspace membership") {
		t.Fatalf("error = %v, want operation context", err)
	}
	errorText := err.Error()
	for _, sensitive := range []string{testDSN, "postgres://", "postgresql://", "user_secret", "ws_secret"} {
		if strings.Contains(errorText, sensitive) {
			t.Fatalf("error leaked %q: %v", sensitive, err)
		}
	}
}

func TestWorkspaceAccessConcurrencyAndPoolCleanupPG(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertWorkspaceMember(t, "ws_1", "alice", nil)
	insertWorkspaceMember(t, "ws_1", "bob", timePtr(time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)))
	insertWorkspaceMember(t, "ws_2", "carol", nil)

	wa := pgWorkspaceAccess(t)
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
				switch (worker + i) % 3 {
				case 0:
					got, err := wa.HasActiveWorkspaceMembership(ctx, "alice", "ws_1")
					if err != nil || !got {
						errs <- fmt.Errorf("worker %d active = (%v, %v)", worker, got, err)
						return
					}
				case 1:
					got, err := wa.HasActiveWorkspaceMembership(ctx, "bob", "ws_1")
					if err != nil || got {
						errs <- fmt.Errorf("worker %d soft-deleted = (%v, %v)", worker, got, err)
						return
					}
				default:
					got, err := wa.HasActiveWorkspaceMembership(ctx, "alice", "ws_2")
					if err != nil || got {
						errs <- fmt.Errorf("worker %d cross = (%v, %v)", worker, got, err)
						return
					}
				}
				if allowed, err := wa.CanUseWorkspaceAPIKeys(ctx, "ws_1"); err != nil || !allowed {
					errs <- fmt.Errorf("worker %d entitlement = (%v, %v)", worker, allowed, err)
					return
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

	for i := 0; i < 100; i++ {
		got, err := wa.HasActiveWorkspaceMembership(ctx, "carol", "ws_2")
		if err != nil || !got {
			t.Fatalf("repeat membership %d = (%v, %v)", i, got, err)
		}
		if allowed, err := wa.CanUseWorkspaceAPIKeys(ctx, "ws_2"); err != nil || !allowed {
			t.Fatalf("repeat entitlement %d = (%v, %v)", i, allowed, err)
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

type callRecordingWorkspaceAccess struct {
	*store.WorkspaceAccess
	calls []string
}

func (w *callRecordingWorkspaceAccess) reset() {
	w.calls = nil
}

func (w *callRecordingWorkspaceAccess) HasActiveWorkspaceMembership(
	ctx context.Context,
	userID, workspaceID string,
) (bool, error) {
	w.calls = append(w.calls, "membership")
	return w.WorkspaceAccess.HasActiveWorkspaceMembership(ctx, userID, workspaceID)
}

func (w *callRecordingWorkspaceAccess) CanUseWorkspaceAPIKeys(
	ctx context.Context,
	workspaceID string,
) (bool, error) {
	w.calls = append(w.calls, "entitlement")
	return w.WorkspaceAccess.CanUseWorkspaceAPIKeys(ctx, workspaceID)
}

func TestAPIKeyVerifierWorkspaceAccessE2EPG(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	deletedAt := time.Date(2029, 3, 4, 5, 6, 7, 0, time.UTC)
	insertWorkspaceMember(t, "ws_1", "alice", nil)
	insertWorkspaceMember(t, "ws_1", "bob", &deletedAt)
	insertWorkspaceMember(t, "ws_2", "carol", nil)

	fixedNow := time.Date(2030, 6, 7, 8, 9, 10, 0, time.UTC)
	past := fixedNow.Add(-time.Hour)
	future := fixedNow.Add(time.Hour)
	personalScopes := []string{"file:read"}
	workspaceScopes := []string{"file:read", "chat:write"}

	kPersonal := currentFormatKey(301)
	kWorkspace := currentFormatKey(302)
	kWorkspaceScoped := currentFormatKey(303)
	kWorkspaceFallback := currentFormatKey(304)
	kMismatch := currentFormatKey(305)
	kNoMember := currentFormatKey(306)
	kSoftDeleted := currentFormatKey(307)
	kCrossWorkspace := currentFormatKey(308)
	kDisabled := currentFormatKey(309)
	kExpired := currentFormatKey(310)

	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_personal", Name: "Personal", KeyHash: store.HashAPIKeyWithSecret(kPersonal, testActiveSecret),
		Enabled: true, Scopes: &personalScopes, UserID: "alice",
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_workspace", Name: "Workspace", KeyHash: store.HashAPIKeyWithSecret(kWorkspace, testActiveSecret),
		Enabled: true, ExpiresAt: timePtr(future), UserID: "alice", WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_workspace_scoped", Name: "Workspace Scoped",
		KeyHash: store.HashAPIKeyWithSecret(kWorkspaceScoped, testActiveSecret),
		Enabled: true, Scopes: &workspaceScopes, UserID: "alice", WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_workspace_fallback", Name: "Workspace Fallback",
		KeyHash: store.HashAPIKeyWithSecret(kWorkspaceFallback, testFallbackSecret),
		Enabled: true, UserID: "alice", WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_mismatch", Name: "Mismatch", KeyHash: store.HashAPIKeyWithSecret(kMismatch, testActiveSecret),
		Enabled: true, UserID: "alice", WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_no_member", Name: "No member", KeyHash: store.HashAPIKeyWithSecret(kNoMember, testActiveSecret),
		Enabled: true, UserID: "bob", WorkspaceID: stringPtr("ws_2"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_soft_deleted", Name: "Soft deleted",
		KeyHash: store.HashAPIKeyWithSecret(kSoftDeleted, testActiveSecret),
		Enabled: true, UserID: "bob", WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_cross_workspace", Name: "Cross workspace",
		KeyHash: store.HashAPIKeyWithSecret(kCrossWorkspace, testActiveSecret),
		Enabled: true, UserID: "alice", WorkspaceID: stringPtr("ws_2"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_disabled", Name: "Disabled", KeyHash: store.HashAPIKeyWithSecret(kDisabled, testActiveSecret),
		Enabled: false, UserID: "alice", WorkspaceID: stringPtr("ws_1"),
	})
	insertAPIKeyRow(t, apiKeyFixture{
		ID: "key_expired", Name: "Expired", KeyHash: store.HashAPIKeyWithSecret(kExpired, testActiveSecret),
		Enabled: true, ExpiresAt: timePtr(past), UserID: "alice", WorkspaceID: stringPtr("ws_1"),
	})

	s := pgStore(t, store.WithHashSecrets(testActiveSecret, testFallbackSecret))
	traced := &callRecordingWorkspaceAccess{WorkspaceAccess: pgWorkspaceAccess(t)}
	lastUsed := newRecordingLastUsed()
	verifier := &authn.APIKeyVerifier{
		Store:     s,
		LastUsed:  lastUsed,
		Workspace: traced,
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

	assertNoLastUsed := func(t *testing.T) {
		t.Helper()
		select {
		case unexpected := <-lastUsed.ch:
			t.Fatalf("unexpected lastUsed update for rejected attempt: %q", unexpected)
		default:
		}
	}

	// Personal key: no workspace gate calls, actor carries user and scopes.
	traced.reset()
	result, err := verify(kPersonal, nil)
	if err != nil {
		t.Fatalf("personal Verify: %v", err)
	}
	if result.UserID != "alice" || result.WorkspaceID != "" ||
		result.Actor.UserID() != "alice" || result.Actor.WorkspaceID() != "" {
		t.Fatalf("personal result = %+v", result)
	}
	if len(result.Scopes) != 1 || result.Scopes[0] != "file:read" ||
		!authn.HasAPIKeyScope(result.Actor.APIKeyScopes(), "file:read") {
		t.Fatalf("personal scopes = %#v actor=%#v", result.Scopes, result.Actor.APIKeyScopes())
	}
	if len(traced.calls) != 0 {
		t.Fatalf("personal key workspace calls = %v, want none", traced.calls)
	}
	lastUsed.waitFor(t, "key_personal")

	// Personal key with a workspace header is forbidden before workspace access.
	traced.reset()
	if _, err := verify(kPersonal, map[string]string{authn.HeaderWorkspaceID: "ws_1"}); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("personal key with header error = %v, want ErrForbidden", err)
	}
	if len(traced.calls) != 0 {
		t.Fatalf("personal key with header workspace calls = %v, want none", traced.calls)
	}
	assertNoLastUsed(t)

	// Workspace key with matching header and active membership: membership then
	// constant-true entitlement, actor bound to workspace, async last-used.
	traced.reset()
	result, err = verify(kWorkspace, map[string]string{authn.HeaderWorkspaceID: "ws_1"})
	if err != nil {
		t.Fatalf("workspace Verify: %v", err)
	}
	if result.UserID != "alice" || result.WorkspaceID != "ws_1" ||
		result.Actor.UserID() != "alice" || result.Actor.WorkspaceID() != "ws_1" {
		t.Fatalf("workspace result = %+v", result)
	}
	if result.Scopes != nil || result.Actor.APIKeyScopes() != nil {
		t.Fatalf("full-access workspace scopes widened: %#v", result.Scopes)
	}
	if strings.Join(traced.calls, ",") != "membership,entitlement" {
		t.Fatalf("workspace calls = %v, want [membership entitlement]", traced.calls)
	}
	lastUsed.waitFor(t, "key_workspace")
	assertNoLastUsed(t)

	// Workspace key without header still binds to the key's workspace.
	traced.reset()
	result, err = verify(kWorkspace, nil)
	if err != nil || result.WorkspaceID != "ws_1" || result.Actor.WorkspaceID() != "ws_1" {
		t.Fatalf("workspace Verify without header = (%+v, %v)", result, err)
	}
	if strings.Join(traced.calls, ",") != "membership,entitlement" {
		t.Fatalf("workspace no-header calls = %v", traced.calls)
	}
	lastUsed.waitFor(t, "key_workspace")

	// Restricted workspace scopes propagate to result and actor.
	traced.reset()
	result, err = verify(kWorkspaceScoped, map[string]string{authn.HeaderWorkspaceID: "ws_1"})
	if err != nil {
		t.Fatalf("scoped workspace Verify: %v", err)
	}
	if result.WorkspaceID != "ws_1" || len(result.Scopes) != 2 ||
		result.Scopes[0] != "file:read" || result.Scopes[1] != "chat:write" {
		t.Fatalf("scoped workspace result = %+v", result)
	}
	if !authn.HasAPIKeyScope(result.Actor.APIKeyScopes(), "file:read") ||
		!authn.HasAPIKeyScope(result.Actor.APIKeyScopes(), "chat:write") ||
		authn.HasAPIKeyScope(result.Actor.APIKeyScopes(), "file:write") {
		t.Fatalf("scoped workspace actor scopes = %#v", result.Actor.APIKeyScopes())
	}
	lastUsed.waitFor(t, "key_workspace_scoped")

	// Fallback-secret workspace key also verifies through the real SQL path.
	traced.reset()
	result, err = verify(kWorkspaceFallback, map[string]string{authn.HeaderWorkspaceID: "ws_1"})
	if err != nil || result.APIKeyID != "key_workspace_fallback" || result.WorkspaceID != "ws_1" {
		t.Fatalf("fallback workspace Verify = (%+v, %v)", result, err)
	}
	lastUsed.waitFor(t, "key_workspace_fallback")

	// Key/header mismatch rejected before membership lookup.
	traced.reset()
	if _, err := verify(kMismatch, map[string]string{authn.HeaderWorkspaceID: "ws_2"}); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("mismatch error = %v, want ErrForbidden", err)
	}
	if len(traced.calls) != 0 {
		t.Fatalf("mismatch calls = %v, want none", traced.calls)
	}
	assertNoLastUsed(t)

	// Active-member failures: no member, soft-deleted member, cross-workspace.
	for _, tc := range []struct {
		name        string
		key         string
		workspaceID string
	}{
		{name: "no membership", key: kNoMember, workspaceID: "ws_2"},
		{name: "soft deleted membership", key: kSoftDeleted, workspaceID: "ws_1"},
		{name: "cross workspace membership", key: kCrossWorkspace, workspaceID: "ws_2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			traced.reset()
			if _, err := verify(tc.key, map[string]string{authn.HeaderWorkspaceID: tc.workspaceID}); !errors.Is(err, authn.ErrForbidden) {
				t.Fatalf("Verify error = %v, want ErrForbidden", err)
			}
			if strings.Join(traced.calls, ",") != "membership" {
				t.Fatalf("calls = %v, want [membership] only", traced.calls)
			}
			assertNoLastUsed(t)
		})
	}

	// Disabled and expired workspace keys are still intercepted by the verifier
	// before any workspace access call.
	traced.reset()
	if _, err := verify(kDisabled, map[string]string{authn.HeaderWorkspaceID: "ws_1"}); !errors.Is(err, authn.ErrInvalidCredential) {
		t.Fatalf("disabled error = %v, want ErrInvalidCredential", err)
	}
	if len(traced.calls) != 0 {
		t.Fatalf("disabled calls = %v, want none", traced.calls)
	}
	assertNoLastUsed(t)

	traced.reset()
	if _, err := verify(kExpired, map[string]string{authn.HeaderWorkspaceID: "ws_1"}); !errors.Is(err, authn.ErrExpired) {
		t.Fatalf("expired error = %v, want ErrExpired", err)
	}
	if len(traced.calls) != 0 {
		t.Fatalf("expired calls = %v, want none", traced.calls)
	}
	assertNoLastUsed(t)

	// Direct constant entitlement remains true through the port.
	if allowed, err := traced.WorkspaceAccess.CanUseWorkspaceAPIKeys(testContext(t), "ws_1"); err != nil || !allowed {
		t.Fatalf("direct entitlement = (%v, %v), want (true, nil)", allowed, err)
	}
}
