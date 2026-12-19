// Package store implements the PostgreSQL-backed ports declared by
// internal/edge/authn. It currently provides the scoped API key lookup store,
// its last_used_at updater, and the workspace membership/entitlement access
// port; session, ticket and OIDC stores are deliberately left for later tasks
// (see README.md).
//
// All queries are parameterized and this package never logs or embeds plaintext
// API keys, hash secrets or computed key hashes in errors.
package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

var (
	// ErrNilDB is returned when a store is constructed without a *sql.DB.
	ErrNilDB = errors.New("authn/store: nil database")
	// ErrNilStore is returned by methods called on a nil *APIKeyStore.
	ErrNilStore = errors.New("authn/store: nil API key store")
)

// apiKeySelectColumns is the fixed projection mapped onto authn.APIKeyRecord.
// It mirrors the columns read by ApiKeyModel.findByKey
// (packages/database/src/models/apiKey.ts:13-25) without returning the
// encrypted key or other unused columns.
const apiKeySelectColumns = `id, name, user_id, workspace_id, enabled, expires_at, scopes`

const apiKeyUpdateLastUsedQuery = `UPDATE api_keys SET last_used_at = $2 WHERE id = $1`

// Option configures an APIKeyStore at construction time. Options may validate
// their input and fail construction by returning an error.
type Option func(*APIKeyStore) error

// APIKeyStore implements authn.APIKeyStore and authn.LastUsedUpdater against
// the public.api_keys table. It is immutable after construction and safe for
// concurrent use; all state is either explicit configuration or the db pool.
type APIKeyStore struct {
	db     *sql.DB
	prefix string
	clock  func() time.Time

	secretsConfigured bool
	secrets           HashSecrets
}

var (
	_ authn.APIKeyStore     = (*APIKeyStore)(nil)
	_ authn.LastUsedUpdater = (*APIKeyStore)(nil)
)

// NewAPIKeyStore builds the SQL-backed API key store.
//
// By default it validates key shape with authn.DefaultAPIKeyPrefix
// ("sk-lh-"), uses time.Now as the clock and resolves KEY_VAULTS_SECRET /
// KEY_VAULTS_FALLBACK_SECRET from the environment at lookup time, matching the
// Node baseline. Explicit options can inject a custom prefix, clock or hash
// secrets.
//
// Configuration validation performed at construction:
//   - db must be non-nil (ErrNilDB).
//   - WithHashSecrets requires a non-empty active secret
//     (ErrMissingKeyVaultsSecret); the fallback may be empty and is subject to
//     the baseline trim/dedup rule at lookup time.
//
// The default environment path intentionally defers the missing-secret error to
// FindByKey (after format validation), matching ApiKeyModel.findByKey which
// calls validateApiKeyFormat before getApiKeyHashes.
func NewAPIKeyStore(db *sql.DB, options ...Option) (*APIKeyStore, error) {
	if db == nil {
		return nil, ErrNilDB
	}

	store := &APIKeyStore{
		db:     db,
		prefix: authn.DefaultAPIKeyPrefix,
		clock:  time.Now,
	}
	for _, option := range options {
		if option == nil {
			continue
		}
		if err := option(store); err != nil {
			return nil, err
		}
	}
	if store.prefix == "" {
		store.prefix = authn.DefaultAPIKeyPrefix
	}
	if store.clock == nil {
		store.clock = time.Now
	}
	return store, nil
}

// WithClock injects the clock used for last_used_at updates. A nil clock keeps
// time.Now.
func WithClock(clock func() time.Time) Option {
	return func(store *APIKeyStore) error {
		if clock != nil {
			store.clock = clock
		}
		return nil
	}
}

// WithPrefix overrides the API key prefix used by authn.ValidateAPIKeyFormat.
// An empty prefix restores the default ("sk-lh-").
func WithPrefix(prefix string) Option {
	return func(store *APIKeyStore) error {
		if prefix == "" {
			store.prefix = authn.DefaultAPIKeyPrefix
			return nil
		}
		store.prefix = prefix
		return nil
	}
}

// WithHashSecrets injects the active and optional fallback HMAC secrets instead
// of reading KEY_VAULTS_SECRET / KEY_VAULTS_FALLBACK_SECRET from the
// environment. The active secret must be non-empty. Fallback handling at lookup
// time is identical to the baseline rule (blank or equal-to-active is ignored;
// otherwise the raw value is used second).
func WithHashSecrets(activeSecret, fallbackSecret string) Option {
	return func(store *APIKeyStore) error {
		if activeSecret == "" {
			return ErrMissingKeyVaultsSecret
		}
		store.secrets = HashSecrets{Active: activeSecret, Fallback: fallbackSecret}
		store.secretsConfigured = true
		return nil
	}
}

func (s *APIKeyStore) hashSecrets() HashSecrets {
	if s.secretsConfigured {
		return s.secrets
	}
	return HashSecretsFromEnv()
}

func (s *APIKeyStore) effectivePrefix() string {
	if s.prefix == "" {
		return authn.DefaultAPIKeyPrefix
	}
	return s.prefix
}

func (s *APIKeyStore) now() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

// FindByKey looks up the API key row matching key.
//
// Exact baseline order (packages/database/src/models/apiKey.ts:13-25):
//  1. Validate format with validateApiKeyFormat; an invalid key returns
//     (nil, nil) without touching the database or resolving secrets.
//  2. Compute candidate hashes with getApiKeyHashes semantics.
//  3. Query api_keys WHERE key_hash IN ($1[, $2]) LIMIT 1 using bind
//     parameters only (never interpolated values).
//
// Not found returns (nil, nil). Database, context and row-decoding errors are
// returned wrapped with %w so errors.Is/errors.As keep working; errors never
// include the key, secrets or hashes.
//
// Field mapping:
//   - ID, Name, UserID, Enabled scan the columns of the same name; a SQL NULL
//     enabled maps to false.
//   - WorkspaceID is nil for SQL NULL, otherwise a pointer to the stored value
//     (including an empty string).
//   - ExpiresAt is nil for SQL NULL, otherwise converted to UTC.
//   - Scopes is nil for SQL NULL (and JSON null) = full access; JSON [] decodes
//     to a non-nil empty slice (restricted with no scopes); any other JSON
//     array is preserved in order.
func (s *APIKeyStore) FindByKey(ctx context.Context, key string) (*authn.APIKeyRecord, error) {
	if s == nil {
		return nil, ErrNilStore
	}
	if s.db == nil {
		return nil, ErrNilDB
	}

	if !authn.ValidateAPIKeyFormat(key, s.effectivePrefix()) {
		return nil, nil
	}

	hashes, err := APIKeyHashCandidates(key, s.hashSecrets())
	if err != nil {
		return nil, err
	}

	query := buildFindByKeyQuery(len(hashes))
	args := make([]any, len(hashes))
	for i, hash := range hashes {
		args[i] = hash
	}

	row := s.db.QueryRowContext(ctx, query, args...)

	var (
		id          string
		name        string
		userID      string
		workspaceID sql.NullString
		enabled     sql.NullBool
		expiresAt   sql.NullTime
		scopesRaw   []byte
	)
	if err := row.Scan(&id, &name, &userID, &workspaceID, &enabled, &expiresAt, &scopesRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("authn/store: query api key: %w", err)
	}

	record := &authn.APIKeyRecord{
		ID:      id,
		Name:    name,
		UserID:  userID,
		Enabled: enabled.Valid && enabled.Bool,
	}
	if workspaceID.Valid {
		value := workspaceID.String
		record.WorkspaceID = &value
	}
	if expiresAt.Valid {
		value := expiresAt.Time.UTC()
		record.ExpiresAt = &value
	}
	scopes, err := decodeScopes(scopesRaw)
	if err != nil {
		return nil, err
	}
	record.Scopes = scopes
	return record, nil
}

// UpdateLastUsed sets last_used_at for the given row to the injected clock
// value (UTC). It mirrors the baseline update lastUsedAt = new Date()
// (packages/database/src/models/apiKey.ts:211-216) except that the port is
// global by id rather than user-scoped; caller-side ownership checks belong to
// the caller that supplies the id.
//
// Like the baseline it does not treat zero affected rows as an error; only a
// SQL/context error is returned. The query is parameterized and the error never
// contains secrets or key material.
func (s *APIKeyStore) UpdateLastUsed(ctx context.Context, apiKeyID string) error {
	if s == nil {
		return ErrNilStore
	}
	if s.db == nil {
		return ErrNilDB
	}

	now := s.now().UTC()
	if _, err := s.db.ExecContext(ctx, apiKeyUpdateLastUsedQuery, apiKeyID, now); err != nil {
		return fmt.Errorf("authn/store: update api key last used: %w", err)
	}
	return nil
}

// buildFindByKeyQuery renders the fixed column projection and integer bind
// placeholders. Only this package's fixed fragments and generated integers are
// interpolated; candidate hashes are always bind arguments.
func buildFindByKeyQuery(candidateCount int) string {
	placeholders := make([]string, candidateCount)
	for i := range placeholders {
		placeholders[i] = "$" + strconv.Itoa(i+1)
	}
	return "SELECT " + apiKeySelectColumns +
		" FROM api_keys WHERE key_hash IN (" + strings.Join(placeholders, ", ") + ") LIMIT 1"
}

// decodeScopes converts the jsonb scopes column into authn.APIKeyRecord.Scopes.
// SQL NULL and JSON null both mean full access (nil), JSON [] keeps a non-nil
// empty slice so the verifier does not widen a restricted key, and malformed or
// non-string-array JSON is a decoding error.
func decodeScopes(raw []byte) (*[]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}

	var decoded []string
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return nil, fmt.Errorf("authn/store: decode api key scopes: %w", err)
	}
	if decoded == nil {
		decoded = make([]string, 0)
	}
	return &decoded, nil
}
