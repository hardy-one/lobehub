package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func resetDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		api_keys,
		workspace_members,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
}

func insertUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id) VALUES ($1)`, id)
}

func insertWorkspace(t *testing.T, id, primaryOwnerID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, id, id, primaryOwnerID)
}

func currentFormatKey(n int) string {
	return "sk-lh-" + fmt.Sprintf("%058d", n)
}

func legacyFormatKey(n int) string {
	return "sk-lh-" + fmt.Sprintf("%016d", n)
}

func stringPtr(value string) *string { return &value }

func timePtr(value time.Time) *time.Time { return &value }

type apiKeyFixture struct {
	ID          string
	Name        string
	Key         string
	KeyHash     string // empty inserts SQL NULL
	Enabled     bool
	Scopes      *[]string // nil inserts SQL NULL; non-nil marshals JSON array
	ExpiresAt   *time.Time
	LastUsedAt  *time.Time
	UserID      string
	WorkspaceID *string
}

func insertAPIKeyRow(t *testing.T, fixture apiKeyFixture) {
	t.Helper()
	name := fixture.Name
	if name == "" {
		name = fixture.ID
	}
	key := fixture.Key
	if key == "" {
		key = "enc_" + fixture.ID
	}

	var keyHashArg any
	if fixture.KeyHash != "" {
		keyHashArg = fixture.KeyHash
	}

	var scopesArg any
	if fixture.Scopes != nil {
		encoded, err := json.Marshal(*fixture.Scopes)
		if err != nil {
			t.Fatalf("marshal scopes fixture: %v", err)
		}
		scopesArg = string(encoded)
	}

	var expiresArg any
	if fixture.ExpiresAt != nil {
		expiresArg = fixture.ExpiresAt.UTC()
	}
	var lastUsedArg any
	if fixture.LastUsedAt != nil {
		lastUsedArg = fixture.LastUsedAt.UTC()
	}
	var workspaceArg any
	if fixture.WorkspaceID != nil {
		workspaceArg = *fixture.WorkspaceID
	}

	execSQL(t, `INSERT INTO api_keys
		(id, name, key, key_hash, enabled, scopes, expires_at, last_used_at, user_id, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		fixture.ID,
		name,
		key,
		keyHashArg,
		fixture.Enabled,
		scopesArg,
		expiresArg,
		lastUsedArg,
		fixture.UserID,
		workspaceArg,
	)
}

type apiKeyRowSnapshot struct {
	ID          string
	Name        string
	Key         string
	KeyHash     sql.NullString
	Enabled     sql.NullBool
	Scopes      []byte
	ExpiresAt   sql.NullTime
	LastUsedAt  sql.NullTime
	UserID      string
	WorkspaceID sql.NullString
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func fetchAPIKeyRow(t *testing.T, id string) apiKeyRowSnapshot {
	t.Helper()
	var row apiKeyRowSnapshot
	err := testDB.QueryRowContext(context.Background(), `SELECT
		id, name, key, key_hash, enabled, scopes, expires_at, last_used_at,
		user_id, workspace_id, accessed_at, created_at, updated_at
		FROM api_keys WHERE id = $1`, id).Scan(
		&row.ID,
		&row.Name,
		&row.Key,
		&row.KeyHash,
		&row.Enabled,
		&row.Scopes,
		&row.ExpiresAt,
		&row.LastUsedAt,
		&row.UserID,
		&row.WorkspaceID,
		&row.AccessedAt,
		&row.CreatedAt,
		&row.UpdatedAt,
	)
	if err != nil {
		t.Fatalf("fetch api key row %s: %v", id, err)
	}
	return row
}

func assertRowUnchangedExceptLastUsed(t *testing.T, before, after apiKeyRowSnapshot) {
	t.Helper()
	if before.ID != after.ID || before.Name != after.Name || before.Key != after.Key {
		t.Fatalf("row identity changed: before=%+v after=%+v", before, after)
	}
	if before.KeyHash != after.KeyHash {
		t.Fatalf("key_hash changed: %+v -> %+v", before.KeyHash, after.KeyHash)
	}
	if before.Enabled != after.Enabled {
		t.Fatalf("enabled changed: %+v -> %+v", before.Enabled, after.Enabled)
	}
	if string(before.Scopes) != string(after.Scopes) {
		t.Fatalf("scopes changed: %q -> %q", before.Scopes, after.Scopes)
	}
	if before.ExpiresAt != after.ExpiresAt {
		t.Fatalf("expires_at changed: %+v -> %+v", before.ExpiresAt, after.ExpiresAt)
	}
	if before.UserID != after.UserID || before.WorkspaceID != after.WorkspaceID {
		t.Fatalf("ownership changed: before=%+v after=%+v", before, after)
	}
	if !before.AccessedAt.Equal(after.AccessedAt) ||
		!before.CreatedAt.Equal(after.CreatedAt) ||
		!before.UpdatedAt.Equal(after.UpdatedAt) {
		t.Fatalf("audit timestamps changed: before=%+v after=%+v", before, after)
	}
}

func assertRowsEqual(t *testing.T, before, after apiKeyRowSnapshot) {
	t.Helper()
	assertRowUnchangedExceptLastUsed(t, before, after)
	if before.LastUsedAt != after.LastUsedAt {
		t.Fatalf("last_used_at changed: %+v -> %+v", before.LastUsedAt, after.LastUsedAt)
	}
}
