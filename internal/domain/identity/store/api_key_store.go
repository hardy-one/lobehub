package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const apiKeyBaseColumns = `id, name, user_id, workspace_id, enabled, scopes, expires_at, last_used_at, accessed_at, created_at, updated_at`

// APIKeyStoreOptions configures a per-request APIKeyStore. UserID and
// WorkspaceID mirror ApiKeyModel's ownership scope (personal: user_id and
// workspace_id IS NULL; workspace: workspace_id, optionally narrowed to the
// caller's own rows unless CanManageAll is granted by the app layer).
type APIKeyStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
	// CanManageAll allows workspace-scoped list/read/update/delete of every
	// member's keys, matching ApiKeyModel's canManageAll for workspace admins.
	// DeleteAll always deletes only the caller's own keys.
	CanManageAll bool
	// Prefix overrides the default API key prefix ("sk-lh-").
	Prefix string
	// HashSecrets overrides KEY_VAULTS_SECRET / KEY_VAULTS_FALLBACK_SECRET.
	HashSecrets *HashSecrets
	// GateKeeper overrides the env-derived KeyVaults gatekeeper used to
	// encrypt the plaintext key column.
	GateKeeper *crypto.KeyVaultsGateKeeper
	// KeyGenerator and IDGenerator are test seams; nil uses GenerateAPIKey and
	// kernel.NewNanoID(16).
	KeyGenerator func() (string, error)
	IDGenerator  func() (string, error)
}

// APIKeyStore is the PostgreSQL store for public.api_keys lifecycle operations,
// aligned with ApiKeyModel (packages/database/src/models/apiKey.ts). It never
// returns or embeds the encrypted key column, the key hash or hash secrets in
// errors.
type APIKeyStore struct {
	db           *sql.DB
	userID       string
	workspaceID  string
	canManageAll bool
	now          func() time.Time
	prefix       string
	hashSecrets  *HashSecrets
	gateKeeper   *crypto.KeyVaultsGateKeeper
	keyGenerator func() (string, error)
	idGenerator  func() (string, error)
}

// NewAPIKeyStore creates a per-request API key store. A nil db is accepted so
// callers can build a store unconditionally; every operation then returns
// ErrNilDB.
func NewAPIKeyStore(db *sql.DB, opts APIKeyStoreOptions) *APIKeyStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	prefix := opts.Prefix
	if prefix == "" {
		prefix = APIKeyPrefix
	}
	var secrets *HashSecrets
	if opts.HashSecrets != nil {
		copied := *opts.HashSecrets
		secrets = &copied
	}
	return &APIKeyStore{
		db:           db,
		userID:       opts.UserID,
		workspaceID:  normalizeStoreWorkspace(opts.WorkspaceID),
		canManageAll: opts.CanManageAll,
		now:          now,
		prefix:       prefix,
		hashSecrets:  secrets,
		gateKeeper:   opts.GateKeeper,
		keyGenerator: opts.KeyGenerator,
		idGenerator:  opts.IDGenerator,
	}
}

func (s *APIKeyStore) currentSecrets() HashSecrets {
	if s.hashSecrets != nil {
		return *s.hashSecrets
	}
	return HashSecretsFromEnv()
}

func (s *APIKeyStore) effectivePrefix() string {
	if s.prefix == "" {
		return APIKeyPrefix
	}
	return s.prefix
}

// manageablePredicate mirrors ApiKeyModel.manageable: workspace-wide for
// admins (canManageAll), otherwise the caller's own rows in the active scope.
func (s *APIKeyStore) manageablePredicate(alias string, start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf("%s.user_id = $%d AND %s.workspace_id IS NULL", alias, start, alias),
			[]any{s.userID}
	}
	if s.canManageAll {
		return fmt.Sprintf("%s.workspace_id = $%d", alias, start), []any{s.workspaceID}
	}
	return fmt.Sprintf("%s.workspace_id = $%d AND %s.user_id = $%d", alias, start, alias, start+1),
		[]any{s.workspaceID, s.userID}
}

// minePredicate mirrors ApiKeyModel.mine: always pins user_id to the caller.
func (s *APIKeyStore) minePredicate(alias string, start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf("%s.user_id = $%d AND %s.workspace_id IS NULL", alias, start, alias),
			[]any{s.userID}
	}
	return fmt.Sprintf("%s.workspace_id = $%d AND %s.user_id = $%d", alias, start, alias, start+1),
		[]any{s.workspaceID, s.userID}
}

type apiKeyStoreError struct {
	operation string
	sqlState  string
	cause     error
}

func (e *apiKeyStoreError) Error() string {
	if e.sqlState != "" {
		return fmt.Sprintf("identity/store: %s failed (SQLSTATE %s)", e.operation, e.sqlState)
	}
	return "identity/store: " + e.operation + " failed"
}

func (e *apiKeyStoreError) Unwrap() error { return e.cause }

// apiKeyOperationError keeps driver/SQL details (which can include key hashes
// in unique-constraint detail messages) out of Error(), while preserving the
// cause chain for errors.Is and logs.
func apiKeyOperationError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("identity/store: %s: %w", operation, err)
	}
	state := ""
	var stateErr interface{ SQLState() string }
	if errors.As(err, &stateErr) {
		state = stateErr.SQLState()
	}
	return &apiKeyStoreError{operation: operation, sqlState: state, cause: err}
}

type apiKeyRowScanner interface {
	Scan(dest ...any) error
}

func scanAPIKeyRecord(scanner apiKeyRowScanner, withCreator bool) (*APIKeyRecord, error) {
	var (
		rec         APIKeyRecord
		workspaceID sql.NullString
		enabled     sql.NullBool
		scopesRaw   []byte
		expiresAt   sql.NullTime
		lastUsedAt  sql.NullTime
		accessedAt  time.Time
		createdAt   time.Time
		updatedAt   time.Time
		creator     sql.NullString
	)
	dest := []any{
		&rec.ID,
		&rec.Name,
		&rec.UserID,
		&workspaceID,
		&enabled,
		&scopesRaw,
		&expiresAt,
		&lastUsedAt,
		&accessedAt,
		&createdAt,
		&updatedAt,
	}
	if withCreator {
		dest = append(dest, &creator)
	}
	if err := scanner.Scan(dest...); err != nil {
		return nil, err
	}
	if workspaceID.Valid {
		value := workspaceID.String
		rec.WorkspaceID = &value
	}
	rec.Enabled = enabled.Valid && enabled.Bool
	scopes, err := decodeAPIKeyScopes(scopesRaw)
	if err != nil {
		return nil, err
	}
	rec.Scopes = scopes
	if expiresAt.Valid {
		value := expiresAt.Time.UTC()
		rec.ExpiresAt = &value
	}
	if lastUsedAt.Valid {
		value := lastUsedAt.Time.UTC()
		rec.LastUsedAt = &value
	}
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	if withCreator && creator.Valid {
		value := creator.String
		rec.Creator = &value
	}
	return &rec, nil
}

func decodeAPIKeyScopes(raw []byte) (*[]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var decoded []string
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
		return nil, fmt.Errorf("identity/store: decode api key scopes: %w", err)
	}
	if decoded == nil {
		decoded = make([]string, 0)
	}
	return &decoded, nil
}

func encodeAPIKeyScopes(scopes *[]string) (any, error) {
	if scopes == nil {
		return nil, nil
	}
	values := *scopes
	if values == nil {
		values = []string{}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("identity/store: encode api key scopes: %w", err)
	}
	return string(encoded), nil
}

func (s *APIKeyStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

// Create issues a new API key in caller scope. The generated plaintext key is
// returned once; the row stores only the HMAC-SHA-256 hash and the KeyVaults
// AES-GCM encrypted value.
func (s *APIKeyStore) Create(ctx context.Context, params CreateAPIKeyParams) (*CreatedAPIKey, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	prefix := s.effectivePrefix()

	generateKey := s.keyGenerator
	if generateKey == nil {
		generateKey = func() (string, error) { return GenerateAPIKey(prefix) }
	}
	key, err := generateKey()
	if err != nil {
		return nil, fmt.Errorf("identity/store: generate api key: %w", err)
	}
	if !ValidateAPIKeyFormat(key, prefix) {
		return nil, fmt.Errorf("%w: generated api key has invalid format", ErrInvalidAPIKeyArgument)
	}

	keyHash, err := APIKeyHash(key, s.currentSecrets())
	if err != nil {
		return nil, err
	}

	gateKeeper := s.gateKeeper
	if gateKeeper == nil {
		gateKeeper, err = crypto.NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			return nil, fmt.Errorf("identity/store: initialize api key encryption: %w", err)
		}
	}
	encryptedKey, err := gateKeeper.Encrypt(key)
	if err != nil {
		return nil, fmt.Errorf("identity/store: encrypt api key: %w", err)
	}

	id := params.ID
	if id == "" {
		if s.idGenerator != nil {
			id, err = s.idGenerator()
		} else {
			id, err = kernel.NewNanoID(16)
		}
		if err != nil {
			return nil, fmt.Errorf("identity/store: generate api key id: %w", err)
		}
	}
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id must not be empty", ErrInvalidAPIKeyArgument)
	}
	if params.Name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidAPIKeyArgument)
	}

	scopesArg, err := encodeAPIKeyScopes(params.Scopes)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	var expiresArg any
	if params.ExpiresAt != nil {
		expiresArg = params.ExpiresAt.UTC()
	}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}

	query := `INSERT INTO api_keys (
		id, name, key, key_hash, enabled, scopes, expires_at,
		user_id, workspace_id, accessed_at, created_at, updated_at
	) VALUES ($1, $2, $3, $4, true, $5, $6, $7, $8, $9, $9, $9)
	RETURNING ` + apiKeyBaseColumns
	rec, err := scanAPIKeyRecord(s.db.QueryRowContext(ctx, query,
		id, params.Name, encryptedKey, keyHash, scopesArg, expiresArg,
		s.userID, workspaceArg, now,
	), false)
	if err != nil {
		return nil, apiKeyOperationError("create api key", err)
	}
	return &CreatedAPIKey{APIKeyRecord: *rec, Key: key}, nil
}

// List returns metadata rows visible to the caller's scope ordered by
// updated_at DESC, joining the creator's display profile.
func (s *APIKeyStore) List(ctx context.Context) ([]APIKeyRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.manageablePredicate("a", 1)
	query := `SELECT
		a.id, a.name, a.user_id, a.workspace_id, a.enabled, a.scopes,
		a.expires_at, a.last_used_at, a.accessed_at, a.created_at, a.updated_at,
		COALESCE(NULLIF(u.full_name, ''), NULLIF(u.username, ''), NULLIF(u.email, ''))
		FROM api_keys a
		LEFT JOIN users u ON u.id = a.user_id
		WHERE ` + scopeSQL + `
		ORDER BY a.updated_at DESC`
	rows, err := s.db.QueryContext(ctx, query, scopeArgs...)
	if err != nil {
		return nil, apiKeyOperationError("list api keys", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]APIKeyRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAPIKeyRecord(rows, true)
		if scanErr != nil {
			return nil, apiKeyOperationError("scan api key row", scanErr)
		}
		out = append(out, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, apiKeyOperationError("iterate api key rows", err)
	}
	return out, nil
}

// FindByID returns one visible API key row by id, or (nil, nil) when absent.
func (s *APIKeyStore) FindByID(ctx context.Context, id string) (*APIKeyRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.manageablePredicate("api_keys", 2)
	args := append([]any{id}, scopeArgs...)
	query := `SELECT ` + apiKeyBaseColumns + `
		FROM api_keys WHERE api_keys.id = $1 AND (` + scopeSQL + `) LIMIT 1`
	rec, err := scanAPIKeyRecord(s.db.QueryRowContext(ctx, query, args...), false)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if isAPIKeyDecodeErr(err) {
			return nil, err
		}
		return nil, apiKeyOperationError("find api key by id", err)
	}
	return rec, nil
}

// FindByKey validates key format, computes active/fallback HMAC candidates and
// looks up a visible row. Invalid format returns (nil, nil) without touching
// secrets or the database.
func (s *APIKeyStore) FindByKey(ctx context.Context, key string) (*APIKeyRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if !ValidateAPIKeyFormat(key, s.effectivePrefix()) {
		return nil, nil
	}
	candidates, err := APIKeyHashCandidates(key, s.currentSecrets())
	if err != nil {
		return nil, err
	}
	placeholders := make([]string, len(candidates))
	args := make([]any, 0, len(candidates)+2)
	for i, candidate := range candidates {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args = append(args, candidate)
	}
	scopeSQL, scopeArgs := s.manageablePredicate("api_keys", len(candidates)+1)
	args = append(args, scopeArgs...)
	query := `SELECT ` + apiKeyBaseColumns + `
		FROM api_keys
		WHERE key_hash IN (` + strings.Join(placeholders, ", ") + `) AND (` + scopeSQL + `)
		LIMIT 1`
	rec, err := scanAPIKeyRecord(s.db.QueryRowContext(ctx, query, args...), false)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if isAPIKeyDecodeErr(err) {
			return nil, err
		}
		return nil, apiKeyOperationError("find api key by key", err)
	}
	return rec, nil
}

// ValidateKey mirrors ApiKeyModel.validateKey: a visible key that is enabled
// and not expired. Invalid format, unknown keys, disabled keys and expired keys
// return false without error.
func (s *APIKeyStore) ValidateKey(ctx context.Context, key string) (bool, error) {
	rec, err := s.FindByKey(ctx, key)
	if err != nil || rec == nil {
		return false, err
	}
	if !rec.Enabled {
		return false, nil
	}
	if rec.ExpiresAt != nil && s.now().After(*rec.ExpiresAt) {
		return false, nil
	}
	return true, nil
}

// Update applies a partial patch to a visible key and returns the updated
// metadata row. Nil record means the row is missing or outside caller scope;
// an empty patch returns ErrEmptyAPIKeyUpdate.
func (s *APIKeyStore) Update(ctx context.Context, id string, patch UpdateAPIKeyParams) (*APIKeyRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if patch.Name == nil && patch.Enabled == nil && !patch.ExpiresAt.Set && !patch.Scopes.Set {
		return nil, ErrEmptyAPIKeyUpdate
	}

	sets := make([]string, 0, 5)
	args := make([]any, 0, 8)
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if patch.Name != nil {
		add("name", *patch.Name)
	}
	if patch.Enabled != nil {
		add("enabled", *patch.Enabled)
	}
	if patch.ExpiresAt.Set {
		var expiresArg any
		if patch.ExpiresAt.Value != nil {
			expiresArg = patch.ExpiresAt.Value.UTC()
		}
		add("expires_at", expiresArg)
	}
	if patch.Scopes.Set {
		scopesArg, err := encodeAPIKeyScopes(patch.Scopes.Value)
		if err != nil {
			return nil, err
		}
		add("scopes", scopesArg)
	}
	add("updated_at", s.now().UTC())

	idPlaceholder := len(args) + 1
	args = append(args, id)
	scopeSQL, scopeArgs := s.manageablePredicate("api_keys", len(args)+1)
	args = append(args, scopeArgs...)

	query := fmt.Sprintf(`UPDATE api_keys SET %s
		WHERE api_keys.id = $%d AND (%s)
		RETURNING %s`,
		strings.Join(sets, ", "), idPlaceholder, scopeSQL, apiKeyBaseColumns)
	rec, err := scanAPIKeyRecord(s.db.QueryRowContext(ctx, query, args...), false)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if isAPIKeyDecodeErr(err) {
			return nil, err
		}
		return nil, apiKeyOperationError("update api key", err)
	}
	return rec, nil
}

// Delete permanently removes one visible key and returns the affected count.
func (s *APIKeyStore) Delete(ctx context.Context, id string) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	scopeSQL, scopeArgs := s.manageablePredicate("api_keys", 2)
	args := append([]any{id}, scopeArgs...)
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM api_keys WHERE api_keys.id = $1 AND (`+scopeSQL+`)`, args...)
	if err != nil {
		return 0, apiKeyOperationError("delete api key", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, apiKeyOperationError("delete api key affected rows", err)
	}
	return affected, nil
}

// DeleteAll removes every key owned by the caller (mine predicate) and returns
// the deleted rows' metadata. Other members' workspace keys are preserved even
// when CanManageAll is set. The returned rows never include key/hash.
func (s *APIKeyStore) DeleteAll(ctx context.Context) ([]DeletedAPIKey, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.minePredicate("api_keys", 1)
	query := `DELETE FROM api_keys WHERE ` + scopeSQL + ` RETURNING id, name, scopes`
	rows, err := s.db.QueryContext(ctx, query, scopeArgs...)
	if err != nil {
		return nil, apiKeyOperationError("delete all api keys", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]DeletedAPIKey, 0)
	for rows.Next() {
		var (
			item      DeletedAPIKey
			scopesRaw []byte
		)
		if scanErr := rows.Scan(&item.ID, &item.Name, &scopesRaw); scanErr != nil {
			return nil, apiKeyOperationError("scan deleted api key", scanErr)
		}
		scopes, decodeErr := decodeAPIKeyScopes(scopesRaw)
		if decodeErr != nil {
			return nil, decodeErr
		}
		item.Scopes = scopes
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, apiKeyOperationError("iterate deleted api keys", err)
	}
	return out, nil
}

// FindAgentForInboxKey reads the minimal agents projection used by
// createAgentInboxKey. Ownership/workspace/inbox checks belong to the app layer.
func (s *APIKeyStore) FindAgentForInboxKey(ctx context.Context, agentID string) (*InboxAgentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, nil
	}
	var (
		rec         InboxAgentRecord
		title       sql.NullString
		workspaceID sql.NullString
		agency      []byte
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, title, user_id, workspace_id, agency_config
		 FROM agents WHERE id = $1 LIMIT 1`, agentID,
	).Scan(&rec.ID, &title, &rec.UserID, &workspaceID, &agency)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, apiKeyOperationError("find agent for api key", err)
	}
	if title.Valid {
		value := title.String
		rec.Title = &value
	}
	if workspaceID.Valid {
		value := workspaceID.String
		rec.WorkspaceID = &value
	}
	rec.AgencyConfig = agency
	return &rec, nil
}

func isAPIKeyDecodeErr(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "identity/store: decode api key scopes")
}

// HasWorkspaceAdminAccess reports whether userID is an active owner/admin of
// workspaceID, used by the app layer to grant API key manage-all visibility.
func HasWorkspaceAdminAccess(ctx context.Context, db *sql.DB, userID, workspaceID string) (bool, error) {
	if db == nil {
		return false, ErrNilDB
	}
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(workspaceID) == "" {
		return false, nil
	}
	var role, primaryOwnerID string
	err := db.QueryRowContext(ctx, `SELECT wm.role, w.primary_owner_id
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
		LIMIT 1`, workspaceID, userID).Scan(&role, &primaryOwnerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, apiKeyOperationError("query workspace api key admin access", err)
	}
	return role == "owner" || role == "admin", nil
}
