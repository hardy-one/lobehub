package store_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func setAPIKeyTestSecret(t *testing.T) string {
	t.Helper()
	secret := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	t.Setenv(store.EnvKeyVaultsSecret, secret)
	t.Setenv(store.EnvKeyVaultsFallbackSecret, "")
	return secret
}

func TestAPIKeyStorePersonalLifecycleAndHashes(t *testing.T) {
	secret := setAPIKeyTestSecret(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	insertUser(t, "user_2")
	execSQL(t, `UPDATE users SET full_name = 'Full Name', username = 'uname', email = 'u@example.com' WHERE id = 'user_1'`)

	current := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return current }
	apiKeys := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{UserID: "user_1", Clock: clock})
	ctx := testContext(t)

	// Full access (nil scopes), no expiry.
	created1, err := apiKeys.Create(ctx, store.CreateAPIKeyParams{Name: "Full access"})
	if err != nil {
		t.Fatalf("Create full access: %v", err)
	}
	if len(created1.Key) != 64 || !strings.HasPrefix(created1.Key, store.APIKeyPrefix) {
		t.Fatalf("plaintext key shape invalid: len=%d", len(created1.Key))
	}
	if created1.ID == "" || len(created1.ID) != 16 {
		t.Fatalf("id shape invalid: %q", created1.ID)
	}
	if !created1.Enabled || created1.Scopes != nil || created1.WorkspaceID != nil || created1.ExpiresAt != nil {
		t.Fatalf("unexpected created record: %+v", created1.APIKeyRecord)
	}
	if !created1.CreatedAt.Equal(current) || !created1.UpdatedAt.Equal(current) || !created1.AccessedAt.Equal(current) {
		t.Fatalf("timestamps = %v/%v/%v, want %v", created1.CreatedAt, created1.UpdatedAt, created1.AccessedAt, current)
	}

	var storedKey, storedHash string
	var storedScopes sql.NullString
	if err := testDB.QueryRowContext(ctx, `SELECT key, key_hash, scopes::text FROM api_keys WHERE id = $1`, created1.ID).Scan(&storedKey, &storedHash, &storedScopes); err != nil {
		t.Fatalf("query stored key row: %v", err)
	}
	if storedKey == created1.Key || strings.Contains(storedKey, created1.Key) {
		t.Fatal("plaintext key must not be stored")
	}
	if !strings.Contains(storedKey, ":") {
		t.Fatalf("stored key is not KeyVaults encrypted format: %q", storedKey)
	}
	if storedHash != store.HashAPIKeyWithSecret(created1.Key, secret) {
		t.Fatal("stored key_hash mismatch")
	}
	if storedScopes.Valid {
		t.Fatalf("scopes should be SQL NULL, got %q", storedScopes.String)
	}

	// Restricted scopes with future expiry.
	current = current.Add(time.Minute)
	restricted := []string{"file:read", "chat:write"}
	future := current.Add(24 * time.Hour)
	created2, err := apiKeys.Create(ctx, store.CreateAPIKeyParams{Name: "Restricted", ExpiresAt: &future, Scopes: &restricted})
	if err != nil {
		t.Fatalf("Create restricted: %v", err)
	}
	if created2.Scopes == nil || len(*created2.Scopes) != 2 || (*created2.Scopes)[0] != "file:read" {
		t.Fatalf("scopes = %#v", created2.Scopes)
	}
	if created2.ExpiresAt == nil || !created2.ExpiresAt.Equal(future) {
		t.Fatalf("expires_at = %v, want %v", created2.ExpiresAt, future)
	}

	// Non-nil empty scopes stay a restricted empty list (not full access).
	current = current.Add(time.Minute)
	emptyScopes := []string{}
	created3, err := apiKeys.Create(ctx, store.CreateAPIKeyParams{Name: "Empty scopes", Scopes: &emptyScopes})
	if err != nil {
		t.Fatalf("Create empty scopes: %v", err)
	}

	// List returns metadata ordered by updated_at DESC with creator profile.
	list, err := apiKeys.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 3 || list[0].ID != created3.ID || list[1].ID != created2.ID || list[2].ID != created1.ID {
		t.Fatalf("list order/ids = %+v", list)
	}
	if list[0].Creator == nil || *list[0].Creator != "Full Name" {
		t.Fatalf("creator = %v", list[0].Creator)
	}
	if list[0].Scopes == nil || len(*list[0].Scopes) != 0 {
		t.Fatalf("empty restricted scopes lost: %#v", list[0].Scopes)
	}
	if list[2].Scopes != nil {
		t.Fatalf("SQL NULL scopes should map nil: %#v", list[2].Scopes)
	}

	// FindByID, FindByKey, ValidateKey and cross-user isolation.
	found, err := apiKeys.FindByID(ctx, created1.ID)
	if err != nil || found == nil || found.Name != "Full access" {
		t.Fatalf("FindByID = %+v, err=%v", found, err)
	}
	byKey, err := apiKeys.FindByKey(ctx, created1.Key)
	if err != nil || byKey == nil || byKey.ID != created1.ID {
		t.Fatalf("FindByKey = %+v, err=%v", byKey, err)
	}
	if byKey.Scopes != nil {
		t.Fatalf("FindByKey full access scopes = %#v", byKey.Scopes)
	}
	for _, malformed := range []string{"", "bad-key", strings.ToUpper(created1.Key), created1.Key + "x"} {
		if rec, err := apiKeys.FindByKey(ctx, malformed); err != nil || rec != nil {
			t.Fatalf("malformed key %q => %+v, %v", malformed, rec, err)
		}
	}
	if rec, err := apiKeys.FindByKey(ctx, store.APIKeyPrefix+strings.Repeat("q", 58)); err != nil || rec != nil {
		t.Fatalf("unknown valid key => %+v, %v", rec, err)
	}
	if valid, err := apiKeys.ValidateKey(ctx, created1.Key); err != nil || !valid {
		t.Fatalf("ValidateKey full access = %v, %v", valid, err)
	}
	if valid, err := apiKeys.ValidateKey(ctx, created2.Key); err != nil || !valid {
		t.Fatalf("ValidateKey restricted = %v, %v", valid, err)
	}

	other := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{UserID: "user_2", Clock: clock})
	if otherList, err := other.List(ctx); err != nil || len(otherList) != 0 {
		t.Fatalf("other user list = %+v, err=%v", otherList, err)
	}
	if rec, err := other.FindByID(ctx, created1.ID); err != nil || rec != nil {
		t.Fatalf("cross-user FindByID = %+v, %v", rec, err)
	}
	if rec, err := other.FindByKey(ctx, created1.Key); err != nil || rec != nil {
		t.Fatalf("cross-user FindByKey = %+v, %v", rec, err)
	}
	if valid, err := other.ValidateKey(ctx, created1.Key); err != nil || valid {
		t.Fatalf("cross-user ValidateKey = %v, %v", valid, err)
	}
	if affected, err := other.Delete(ctx, created1.ID); err != nil || affected != 0 {
		t.Fatalf("cross-user Delete = %d, %v", affected, err)
	}

	// Fallback secret rotation lookup.
	rotated := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{
		UserID:      "user_1",
		Clock:       clock,
		HashSecrets: &store.HashSecrets{Active: "rotated-secret", Fallback: secret},
	})
	if rec, err := rotated.FindByKey(ctx, created1.Key); err != nil || rec == nil || rec.ID != created1.ID {
		t.Fatalf("fallback rotation FindByKey = %+v, %v", rec, err)
	}

	// Expiry and enabled checks.
	past := current.Add(-time.Minute)
	expired, err := apiKeys.Create(ctx, store.CreateAPIKeyParams{Name: "Expired", ExpiresAt: &past})
	if err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	if valid, err := apiKeys.ValidateKey(ctx, expired.Key); err != nil || valid {
		t.Fatalf("expired ValidateKey = %v, %v", valid, err)
	}
	if rec, err := apiKeys.FindByKey(ctx, expired.Key); err != nil || rec == nil {
		t.Fatalf("expired FindByKey should still return row: %+v, %v", rec, err)
	}

	// Update: name, enabled, scopes set/clear, expiry set/clear, updated_at bump.
	current = current.Add(time.Hour)
	disabled := false
	newName := "Renamed"
	newScopes := []string{"device:operate"}
	newExpiry := current.Add(2 * time.Hour)
	updated, err := apiKeys.Update(ctx, created1.ID, store.UpdateAPIKeyParams{
		Name:      &newName,
		Enabled:   &disabled,
		ExpiresAt: store.SetOptional(&newExpiry),
		Scopes:    store.SetOptional(&newScopes),
	})
	if err != nil || updated == nil {
		t.Fatalf("Update = %+v, err=%v", updated, err)
	}
	if updated.Name != "Renamed" || updated.Enabled || updated.ExpiresAt == nil || !updated.ExpiresAt.Equal(newExpiry) ||
		updated.Scopes == nil || len(*updated.Scopes) != 1 || (*updated.Scopes)[0] != "device:operate" {
		t.Fatalf("updated record = %+v", updated)
	}
	if !updated.UpdatedAt.Equal(current) || !updated.CreatedAt.Equal(created1.CreatedAt) {
		t.Fatalf("updated_at bump mismatch: created=%v updated=%v now=%v", updated.CreatedAt, updated.UpdatedAt, current)
	}
	if valid, err := apiKeys.ValidateKey(ctx, created1.Key); err != nil || valid {
		t.Fatalf("disabled ValidateKey = %v, %v", valid, err)
	}
	enabled := true
	cleared, err := apiKeys.Update(ctx, created1.ID, store.UpdateAPIKeyParams{
		Enabled:   &enabled,
		ExpiresAt: store.ClearOptional[*time.Time](),
		Scopes:    store.ClearOptional[*[]string](),
	})
	if err != nil || cleared == nil || !cleared.Enabled || cleared.ExpiresAt != nil || cleared.Scopes != nil {
		t.Fatalf("clear update = %+v, err=%v", cleared, err)
	}
	if valid, err := apiKeys.ValidateKey(ctx, created1.Key); err != nil || !valid {
		t.Fatalf("re-enabled ValidateKey = %v, %v", valid, err)
	}
	if _, err := apiKeys.Update(ctx, created1.ID, store.UpdateAPIKeyParams{}); !errors.Is(err, store.ErrEmptyAPIKeyUpdate) {
		t.Fatalf("empty patch error = %v", err)
	}
	if rec, err := apiKeys.Update(ctx, "missing", store.UpdateAPIKeyParams{Name: &newName}); err != nil || rec != nil {
		t.Fatalf("missing update = %+v, %v", rec, err)
	}

	// Delete + validate false.
	if affected, err := apiKeys.Delete(ctx, created2.ID); err != nil || affected != 1 {
		t.Fatalf("Delete = %d, %v", affected, err)
	}
	if valid, err := apiKeys.ValidateKey(ctx, created2.Key); err != nil || valid {
		t.Fatalf("deleted ValidateKey = %v, %v", valid, err)
	}
	if affected, err := apiKeys.Delete(ctx, created2.ID); err != nil || affected != 0 {
		t.Fatalf("second Delete = %d, %v", affected, err)
	}

	// DeleteAll removes only the caller's own personal keys.
	otherCreated, err := other.Create(ctx, store.CreateAPIKeyParams{Name: "Other user key"})
	if err != nil {
		t.Fatalf("Create other: %v", err)
	}
	deleted, err := apiKeys.DeleteAll(ctx)
	if err != nil {
		t.Fatalf("DeleteAll: %v", err)
	}
	if len(deleted) != 3 {
		t.Fatalf("DeleteAll count = %d, want 3 (%+v)", len(deleted), deleted)
	}
	scopesByID := map[string]*[]string{}
	for _, item := range deleted {
		scopesByID[item.ID] = item.Scopes
	}
	if scopesByID[created1.ID] != nil {
		t.Fatalf("deleted full access scopes = %#v, want nil", scopesByID[created1.ID])
	}
	if scopesByID[created3.ID] == nil || len(*scopesByID[created3.ID]) != 0 {
		t.Fatalf("deleted empty scopes = %#v", scopesByID[created3.ID])
	}
	if list, err := apiKeys.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("caller keys remain after DeleteAll: %+v, %v", list, err)
	}
	if rec, err := other.FindByKey(ctx, otherCreated.Key); err != nil || rec == nil {
		t.Fatalf("DeleteAll removed another user's key: %+v, %v", rec, err)
	}
}

func TestAPIKeyStoreErrorRedactionAndNilDB(t *testing.T) {
	secret := setAPIKeyTestSecret(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	ctx := testContext(t)

	plaintext := store.APIKeyPrefix + strings.Repeat("z", 58)
	expectedHash := store.HashAPIKeyWithSecret(plaintext, secret)
	first := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{
		UserID:       "user_1",
		KeyGenerator: func() (string, error) { return plaintext, nil },
		IDGenerator:  func() (string, error) { return "id_first", nil },
	})
	if _, err := first.Create(ctx, store.CreateAPIKeyParams{Name: "First"}); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	duplicate := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{
		UserID:       "user_1",
		KeyGenerator: func() (string, error) { return plaintext, nil },
		IDGenerator:  func() (string, error) { return "id_second", nil },
	})
	_, err := duplicate.Create(ctx, store.CreateAPIKeyParams{Name: "Duplicate"})
	if err == nil {
		t.Fatal("expected unique key_hash violation")
	}
	for _, forbidden := range []string{plaintext, expectedHash, secret} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("error leaked sensitive value: %q", err.Error())
		}
	}

	nilStore := store.NewAPIKeyStore(nil, store.APIKeyStoreOptions{UserID: "user_1"})
	if _, err := nilStore.List(ctx); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db List error = %v", err)
	}
	if _, err := nilStore.Create(ctx, store.CreateAPIKeyParams{Name: "x"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Create error = %v", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := first.FindByID(canceled, "id_first"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindByID error = %v", err)
	}
	if _, err := first.List(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled List error = %v", err)
	}
}

func TestAPIKeyStoreWorkspaceScopeAndAdmin(t *testing.T) {
	setAPIKeyTestSecret(t)
	resetDatabase(t)
	for _, id := range []string{"owner_1", "admin_1", "member_1", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspace(t, "ws_2", "outsider")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "admin_1", "admin", false)
	insertWorkspaceMember(t, "ws_1", "member_1", "member", false)
	insertWorkspaceMember(t, "ws_1", "outsider", "admin", true)
	insertWorkspaceMember(t, "ws_2", "outsider", "owner", false)
	ws1 := strPtr("ws_1")
	ws2 := strPtr("ws_2")
	ctx := testContext(t)

	ownerStore := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{UserID: "owner_1", WorkspaceID: ws1})
	ownerKey, err := ownerStore.Create(ctx, store.CreateAPIKeyParams{Name: "Owner workspace key"})
	if err != nil {
		t.Fatalf("owner Create: %v", err)
	}
	personalStore := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{UserID: "owner_1"})
	personalKey, err := personalStore.Create(ctx, store.CreateAPIKeyParams{Name: "Owner personal key"})
	if err != nil {
		t.Fatalf("personal Create: %v", err)
	}
	memberStore := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{UserID: "member_1", WorkspaceID: ws1})
	memberKey, err := memberStore.Create(ctx, store.CreateAPIKeyParams{Name: "Member workspace key"})
	if err != nil {
		t.Fatalf("member Create: %v", err)
	}
	outsiderStore := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{UserID: "outsider", WorkspaceID: ws2})
	outsiderKey, err := outsiderStore.Create(ctx, store.CreateAPIKeyParams{Name: "Other workspace key"})
	if err != nil {
		t.Fatalf("outsider Create: %v", err)
	}

	// Non-admin member sees only their own key in the workspace.
	memberList, err := memberStore.List(ctx)
	if err != nil || len(memberList) != 1 || memberList[0].ID != memberKey.ID {
		t.Fatalf("member list = %+v, err=%v", memberList, err)
	}
	if memberList[0].WorkspaceID == nil || *memberList[0].WorkspaceID != "ws_1" {
		t.Fatalf("member key workspace = %v", memberList[0].WorkspaceID)
	}
	if rec, err := memberStore.FindByID(ctx, ownerKey.ID); err != nil || rec != nil {
		t.Fatalf("member FindByID owner key = %+v, %v", rec, err)
	}
	if rec, err := memberStore.FindByKey(ctx, ownerKey.Key); err != nil || rec != nil {
		t.Fatalf("member FindByKey owner key = %+v, %v", rec, err)
	}
	if affected, err := memberStore.Delete(ctx, ownerKey.ID); err != nil || affected != 0 {
		t.Fatalf("member Delete owner key = %d, %v", affected, err)
	}
	if rec, err := memberStore.Update(ctx, ownerKey.ID, store.UpdateAPIKeyParams{Name: strPtr("Hacked")}); err != nil || rec != nil {
		t.Fatalf("member Update owner key = %+v, %v", rec, err)
	}
	// Workspace keys and personal keys are isolated from each other.
	if rec, err := personalStore.FindByID(ctx, ownerKey.ID); err != nil || rec != nil {
		t.Fatalf("personal store sees workspace key: %+v, %v", rec, err)
	}
	if rec, err := ownerStore.FindByID(ctx, personalKey.ID); err != nil || rec != nil {
		t.Fatalf("workspace store sees personal key: %+v, %v", rec, err)
	}
	if list, err := personalStore.List(ctx); err != nil || len(list) != 1 || list[0].ID != personalKey.ID {
		t.Fatalf("personal list = %+v, err=%v", list, err)
	}

	// Admin/owner manage-all visibility inside the workspace only.
	adminStore := store.NewAPIKeyStore(testDB, store.APIKeyStoreOptions{UserID: "admin_1", WorkspaceID: ws1, CanManageAll: true})
	adminList, err := adminStore.List(ctx)
	if err != nil || len(adminList) != 2 {
		t.Fatalf("admin manage-all list = %+v, err=%v", adminList, err)
	}
	seen := map[string]bool{}
	for _, item := range adminList {
		seen[item.ID] = true
	}
	if !seen[ownerKey.ID] || !seen[memberKey.ID] {
		t.Fatalf("admin list missing workspace keys: %v", seen)
	}
	if rec, err := adminStore.FindByKey(ctx, ownerKey.Key); err != nil || rec == nil || rec.ID != ownerKey.ID {
		t.Fatalf("admin FindByKey owner = %+v, %v", rec, err)
	}
	if rec, err := adminStore.FindByID(ctx, outsiderKey.ID); err != nil || rec != nil {
		t.Fatalf("admin cross-workspace FindByID = %+v, %v", rec, err)
	}
	// DeleteAll stays mine-only even with CanManageAll.
	adminKey, err := adminStore.Create(ctx, store.CreateAPIKeyParams{Name: "Admin key"})
	if err != nil {
		t.Fatalf("admin Create: %v", err)
	}
	deleted, err := adminStore.DeleteAll(ctx)
	if err != nil || len(deleted) != 1 || deleted[0].ID != adminKey.ID {
		t.Fatalf("admin DeleteAll = %+v, err=%v", deleted, err)
	}
	if rec, err := ownerStore.FindByID(ctx, ownerKey.ID); err != nil || rec == nil {
		t.Fatalf("admin DeleteAll removed owner key: %+v, %v", rec, err)
	}
	if rec, err := adminStore.FindByID(ctx, ownerKey.ID); err != nil || rec == nil {
		t.Fatalf("owner key not visible after admin DeleteAll: %+v, %v", rec, err)
	}

	// HasWorkspaceAdminAccess.
	adminCheck := []struct {
		user string
		want bool
	}{
		{"owner_1", true},
		{"admin_1", true},
		{"member_1", false},
		{"outsider", false},
		{"missing", false},
	}
	for _, tc := range adminCheck {
		got, err := store.HasWorkspaceAdminAccess(ctx, testDB, tc.user, "ws_1")
		if err != nil || got != tc.want {
			t.Fatalf("HasWorkspaceAdminAccess(%s) = %v, %v; want %v", tc.user, got, err, tc.want)
		}
	}
	if got, err := store.HasWorkspaceAdminAccess(ctx, nil, "owner_1", "ws_1"); !errors.Is(err, store.ErrNilDB) || got {
		t.Fatalf("nil db admin access = %v, %v", got, err)
	}
}
