package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
)

const (
	oauthUserArtifactColumns = `id, user_id, client_id, grant_id, data, expires_at,
		consumed_at, accessed_at, created_at, updated_at`
	oauthGrantColumns = `id, user_id, client_id, data, expires_at, consumed_at,
		accessed_at, created_at, updated_at`
	oauthConsentColumns = `user_id, client_id, array_to_json(scopes)::text AS scopes,
		expires_at, accessed_at, created_at, updated_at`
	oauthInteractionColumns = `id, data, expires_at, accessed_at, created_at, updated_at`
	oauthSessionColumns     = `id, user_id, data, expires_at, accessed_at, created_at, updated_at`
	oauthDeviceCodeColumns  = `id, user_id, client_id, grant_id, data, expires_at,
		consumed_at, accessed_at, created_at, updated_at`

	oauthTokenRandomBytes = 32
	oauthUserCodeLength   = 8
	oauthUserCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

// OAuthServerStoreOptions configures a per-actor OAuth/OIDC
// authorization-server store. UserID is required; WorkspaceID nil/blank
// selects personal scope (client workspace_id IS NULL, owned by UserID or
// first-party), a value selects that workspace.
type OAuthServerStoreOptions struct {
	UserID            string
	WorkspaceID       *string
	Clock             func() time.Time
	HashSecrets       *HashSecrets
	TokenGenerator    func(prefix string) (string, error)
	UserCodeGenerator func() (string, error)
}

// OAuthServerStore is the PostgreSQL persistence layer for the eight
// baseline oidc-provider artifact tables: oidc_authorization_codes,
// oidc_access_tokens, oidc_refresh_tokens, oidc_grants, oidc_consents,
// oidc_interactions, oidc_sessions and oidc_device_codes.
type OAuthServerStore struct {
	db                *sql.DB
	userID            string
	workspaceID       string
	now               func() time.Time
	hashSecrets       *HashSecrets
	tokenGenerator    func(prefix string) (string, error)
	userCodeGenerator func() (string, error)
}

// NewOAuthServerStore creates a per-actor store. A nil db is accepted; every
// operation then returns ErrNilDB.
func NewOAuthServerStore(db *sql.DB, opts OAuthServerStoreOptions) *OAuthServerStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	var secrets *HashSecrets
	if opts.HashSecrets != nil {
		copied := *opts.HashSecrets
		secrets = &copied
	}
	return &OAuthServerStore{
		db:                db,
		userID:            strings.TrimSpace(opts.UserID),
		workspaceID:       normalizeStoreWorkspace(opts.WorkspaceID),
		now:               now,
		hashSecrets:       secrets,
		tokenGenerator:    opts.TokenGenerator,
		userCodeGenerator: opts.UserCodeGenerator,
	}
}

func (s *OAuthServerStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if _, err := requireStoreDataUserID(s.userID); err != nil {
		return err
	}
	return nil
}

func (s *OAuthServerStore) utcNow() time.Time {
	return s.now().UTC()
}

func (s *OAuthServerStore) currentSecrets() HashSecrets {
	if s.hashSecrets != nil {
		return *s.hashSecrets
	}
	return HashSecretsFromEnv()
}

func (s *OAuthServerStore) hashSecret(plaintext string) (string, error) {
	return APIKeyHash(plaintext, s.currentSecrets())
}

func (s *OAuthServerStore) hashCandidates(plaintext string) ([]string, error) {
	return APIKeyHashCandidates(plaintext, s.currentSecrets())
}

func (s *OAuthServerStore) newOpaqueToken(prefix string) (string, string, error) {
	var (
		plaintext string
		err       error
	)
	if s.tokenGenerator != nil {
		plaintext, err = s.tokenGenerator(prefix)
	} else {
		var raw [oauthTokenRandomBytes]byte
		if _, readErr := rand.Read(raw[:]); readErr != nil {
			return "", "", fmt.Errorf("identity/store: generate oauth secret randomness: %w", readErr)
		}
		plaintext = prefix + base64.RawURLEncoding.EncodeToString(raw[:])
	}
	if err != nil {
		return "", "", fmt.Errorf("identity/store: generate oauth secret: %w", err)
	}
	if strings.TrimSpace(plaintext) == "" {
		return "", "", fmt.Errorf("%w: generated oauth secret is empty", ErrDataInvalidArgument)
	}
	hashed, err := s.hashSecret(plaintext)
	if err != nil {
		return "", "", err
	}
	return plaintext, hashed, nil
}

func (s *OAuthServerStore) newUserCode() (string, string, error) {
	var (
		plaintext string
		err       error
	)
	if s.userCodeGenerator != nil {
		plaintext, err = s.userCodeGenerator()
		if err != nil {
			return "", "", fmt.Errorf("identity/store: generate oauth user code: %w", err)
		}
	} else {
		plaintext, err = generateOAuthUserCode()
		if err != nil {
			return "", "", err
		}
	}
	plaintext = strings.TrimSpace(plaintext)
	if plaintext == "" {
		return "", "", fmt.Errorf("%w: generated oauth user code is empty", ErrDataInvalidArgument)
	}
	hashed, err := s.hashSecret(plaintext)
	if err != nil {
		return "", "", err
	}
	return plaintext, hashed, nil
}

// generateOAuthUserCode mirrors human-entered device user codes: eight
// characters from a 32-symbol alphabet (no 0/O/1/I), grouped XXXX-XXXX.
func generateOAuthUserCode() (string, error) {
	var raw [oauthUserCodeLength]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("identity/store: generate oauth user code randomness: %w", err)
	}
	chars := make([]byte, 0, oauthUserCodeLength+1)
	for i, b := range raw {
		if i == 4 {
			chars = append(chars, '-')
		}
		chars = append(chars, oauthUserCodeAlphabet[int(b)%len(oauthUserCodeAlphabet)])
	}
	return string(chars), nil
}

func normalizeOAuthRequired(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("%w: %s is required", ErrDataInvalidArgument, field)
	}
	return trimmed, nil
}

func normalizeOAuthOptionalID(value string) (*string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, nil
	}
	if len([]rune(trimmed)) > core.OAuthIDMaxLength {
		return nil, fmt.Errorf("%w: grant_id is too long", ErrDataInvalidArgument)
	}
	copied := trimmed
	return &copied, nil
}

func normalizeOAuthTokenID(value, field string) (string, error) {
	trimmed, err := normalizeOAuthRequired(value, field)
	if err != nil {
		return "", err
	}
	if len([]rune(trimmed)) > core.OAuthIDMaxLength {
		return "", fmt.Errorf("%w: %s is too long", ErrDataInvalidArgument, field)
	}
	return trimmed, nil
}

func futureOAuthExpiry(expiresAt, now time.Time) (time.Time, error) {
	utc := expiresAt.UTC()
	if expiresAt.IsZero() {
		return time.Time{}, fmt.Errorf("%w: expires_at is required", ErrDataInvalidArgument)
	}
	if !utc.After(now) {
		return time.Time{}, fmt.Errorf("%w: expires_at must be in the future", ErrDataInvalidArgument)
	}
	return utc, nil
}

func optionalFutureOAuthExpiry(expiresAt *time.Time, now time.Time) (*time.Time, error) {
	if expiresAt == nil {
		return nil, nil
	}
	normalized, err := futureOAuthExpiry(*expiresAt, now)
	if err != nil {
		return nil, err
	}
	return &normalized, nil
}

func encodeOAuthData(value map[string]any) (string, error) {
	if value == nil {
		value = map[string]any{}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("%w: encode artifact data: %v", ErrDataInvalidArgument, err)
	}
	return string(encoded), nil
}

func normalizeOAuthConsentScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, fmt.Errorf("%w: scopes are required", ErrDataInvalidArgument)
	}
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		trimmed := strings.TrimSpace(scope)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: scope must not be blank", ErrDataInvalidArgument)
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out, nil
}

func decodeOAuthData(raw []byte) map[string]any {
	value := decodeJSONObject(raw)
	if value == nil {
		return map[string]any{}
	}
	return value
}

// oauthStoreExecutor is implemented by *sql.DB and *sql.Tx.
type oauthStoreExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// clientScopePredicate renders the client ownership/workspace predicate for
// alias. In personal scope the client must be a personal client owned by the
// actor or marked first-party; in workspace scope it must belong to the active
// workspace. start is the first positional placeholder to allocate.
func (s *OAuthServerStore) clientScopePredicate(alias string, start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf(`%s.workspace_id IS NULL AND (%s.user_id = $%d OR %s.is_first_party = true)`,
			alias, alias, start, alias), []any{s.userID}
	}
	return fmt.Sprintf(`%s.workspace_id = $%d`, alias, start), []any{s.workspaceID}
}

// artifactClientScope renders the EXISTS predicate tying an artifact's
// client_id column to a client visible in the actor scope. userPlaceholder is
// the positional placeholder holding s.userID; workspace scope allocates its
// own placeholder at nextPlaceholder.
func (s *OAuthServerStore) artifactClientScope(
	clientColumn string,
	userPlaceholder int,
	nextPlaceholder int,
) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf(`EXISTS (SELECT 1 FROM oidc_clients c WHERE c.id = %s
			AND c.workspace_id IS NULL AND (c.user_id = $%d OR c.is_first_party = true))`,
			clientColumn, userPlaceholder), nil
	}
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM oidc_clients c WHERE c.id = %s
		AND c.workspace_id = $%d)`, clientColumn, nextPlaceholder), []any{s.workspaceID}
}

// ensureOAuthClient verifies the client exists in actor scope. When
// requireUsable is true the client must also be enabled and, for confidential
// clients, have an issued secret; a disabled confidential client without a
// secret is as unusable as a disabled one (baseline adapter.find).
func (s *OAuthServerStore) ensureOAuthClient(
	ctx context.Context,
	exec oauthStoreExecutor,
	clientID string,
	requireUsable bool,
) error {
	clientID, err := normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return err
	}
	scopeSQL, scopeArgs := s.clientScopePredicate("c", 2)
	query := fmt.Sprintf(`SELECT c.enabled,
		(c.client_secret IS NOT NULL AND c.client_secret <> '') AS has_secret,
		COALESCE(c.token_endpoint_auth_method, '')
		FROM oidc_clients c WHERE c.id = $1 AND %s`, scopeSQL)
	args := append([]any{clientID}, scopeArgs...)
	var (
		enabled    sql.NullBool
		hasSecret  bool
		authMethod string
	)
	if err := exec.QueryRowContext(ctx, query, args...).Scan(&enabled, &hasSecret, &authMethod); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("identity/store: check oauth client: %w", ErrOAuthClientUnavailable)
		}
		return mapStoreDataError("check oauth client", ctx, err)
	}
	if !requireUsable {
		return nil
	}
	if enabled.Valid && !enabled.Bool {
		return fmt.Errorf("identity/store: check oauth client: %w", ErrOAuthClientDisabled)
	}
	if strings.HasPrefix(authMethod, "client_secret") && !hasSecret {
		return fmt.Errorf("identity/store: check oauth client: %w", ErrOAuthClientUnavailable)
	}
	return nil
}

// RequireClientAccess verifies clientID is visible in actor scope regardless
// of enabled state. It is used for management reads such as grant filters.
func (s *OAuthServerStore) RequireClientAccess(ctx context.Context, clientID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if err := dataContextError("check oauth client access", ctx); err != nil {
		return err
	}
	return s.ensureOAuthClient(ctx, s.db, clientID, false)
}

func oauthExpired(expiresAt, now time.Time) bool {
	return core.IsOAuthExpired(expiresAt.UTC(), now)
}

func scanNullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	utc := value.Time.UTC()
	return &utc
}

func scanNullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

// deleteOAuthArtifactsByGrantID removes code/token/device artifacts of the
// grant inside the current transaction, pinned to the actor user and scope
// (baseline adapter.revokeByGrantId). The Grant row itself is not touched.
func (s *OAuthServerStore) deleteOAuthArtifactsByGrantID(
	ctx context.Context,
	tx *sql.Tx,
	grantID string,
) error {
	tables := []string{
		"oidc_access_tokens",
		"oidc_authorization_codes",
		"oidc_refresh_tokens",
		"oidc_device_codes",
	}
	for _, table := range tables {
		scopeSQL, extraArgs := s.artifactClientScope("client_id", 2, 3)
		args := []any{grantID, s.userID}
		args = append(args, extraArgs...)
		userPredicate := `user_id = $2`
		if table == "oidc_device_codes" {
			// Pending device codes are unbound (user_id IS NULL) until
			// approval, so grant revocation must also remove them.
			userPredicate = `(user_id = $2 OR user_id IS NULL)`
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s
			WHERE grant_id = $1 AND %s AND %s`, table, userPredicate, scopeSQL), args...); err != nil {
			return mapStoreDataError("revoke oauth grant artifacts", ctx, err)
		}
	}
	return nil
}
