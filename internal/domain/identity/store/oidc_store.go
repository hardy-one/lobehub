package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
	platformcrypto "github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const (
	// OIDCClientIDPrefix mirrors OidcClientModel.generateClientId.
	OIDCClientIDPrefix = "lca_"
	// OIDCClientIDSize is the nanoid body length after lca_.
	OIDCClientIDSize = 24
	// OIDCClientSecretPrefix mirrors OidcClientModel.generateClientSecret.
	OIDCClientSecretPrefix = "lcs_"

	oidcClientSecretBytes   = 32
	oidcClientSelectColumns = `id, name, description, (client_secret IS NOT NULL AND client_secret <> '') AS has_secret, array_to_json(redirect_uris)::text, array_to_json(grants)::text, array_to_json(response_types)::text, array_to_json(scopes)::text, token_endpoint_auth_method, application_type, client_uri, logo_uri, policy_uri, tos_uri, is_first_party, user_id, workspace_id, enabled, last_used_at, accessed_at, created_at, updated_at`
	oidcClientInsertColumns = `id, name, description, client_secret, redirect_uris, grants, response_types, scopes, token_endpoint_auth_method, application_type, client_uri, logo_uri, policy_uri, tos_uri, is_first_party, user_id, workspace_id, enabled, accessed_at, created_at, updated_at`
)

// OIDCClientStoreOptions configures a per-actor OIDC client store. A nil or
// blank WorkspaceID selects personal scope (workspace_id IS NULL); a non-nil
// value selects that workspace. No caller identity is accepted in data
// structures; it comes solely from these options.
type OIDCClientStoreOptions struct {
	UserID          string
	WorkspaceID     *string
	Clock           func() time.Time
	GateKeeper      *platformcrypto.KeyVaultsGateKeeper
	IDGenerator     func() (string, error)
	SecretGenerator func() (string, error)
}

// OIDCClientRecord mirrors public.oidc_clients without selecting or exposing
// the encrypted client_secret column.
type OIDCClientRecord struct {
	ID                      string
	Name                    string
	Description             *string
	HasSecret               bool
	RedirectURIs            []string
	Grants                  []string
	ResponseTypes           []string
	Scopes                  []string
	TokenEndpointAuthMethod *string
	ApplicationType         *string
	ClientURI               *string
	LogoURI                 *string
	PolicyURI               *string
	TosURI                  *string
	IsFirstParty            bool
	UserID                  *string
	WorkspaceID             *string
	Enabled                 *bool
	LastUsedAt              *time.Time
	AccessedAt              time.Time
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// OIDCClientCreateParams is the fully validated create payload. The app layer
// selects defaults, grants, response types and the auth method; the store owns
// identity/secret generation, encryption and persistence.
type OIDCClientCreateParams struct {
	ID                      string
	Name                    string
	Description             *string
	LogoURI                 *string
	RedirectURIs            []string
	Grants                  []string
	ResponseTypes           []string
	Scopes                  []string
	TokenEndpointAuthMethod *string
	ApplicationType         *string
	IsFirstParty            bool
	IssueSecret             bool
}

// OIDCClientCreateResult returns the public record and, when issued, the
// plaintext secret exactly once. The stored column is always encrypted.
type OIDCClientCreateResult struct {
	Client *OIDCClientRecord
	Secret *string
}

// OIDCClientUpdateParams is a partial update. Nil Name means absent;
// Description/LogoURI are tri-state; nil redirect/scopes pointers mean absent.
type OIDCClientUpdateParams struct {
	Name         *string
	Description  Optional[*string]
	LogoURI      Optional[*string]
	RedirectURIs *[]string
	Scopes       *[]string
}

// OIDCClientStore is the PostgreSQL store for public.oidc_clients.
type OIDCClientStore struct {
	db              *sql.DB
	userID          string
	workspaceID     string
	now             func() time.Time
	gateKeeper      *platformcrypto.KeyVaultsGateKeeper
	idGenerator     func() (string, error)
	secretGenerator func() (string, error)
}

// NewOIDCClientStore creates a per-actor store. A nil db is accepted; every
// operation then returns ErrNilDB.
func NewOIDCClientStore(db *sql.DB, opts OIDCClientStoreOptions) *OIDCClientStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &OIDCClientStore{
		db:              db,
		userID:          strings.TrimSpace(opts.UserID),
		workspaceID:     normalizeStoreWorkspace(opts.WorkspaceID),
		now:             now,
		gateKeeper:      opts.GateKeeper,
		idGenerator:     opts.IDGenerator,
		secretGenerator: opts.SecretGenerator,
	}
}

func (s *OIDCClientStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if _, err := requireStoreDataUserID(s.userID); err != nil {
		return err
	}
	return nil
}

func (s *OIDCClientStore) scope(alias string, start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf("%s.user_id = $%d AND %s.workspace_id IS NULL", alias, start, alias),
			[]any{s.userID}
	}
	return fmt.Sprintf("%s.workspace_id = $%d", alias, start), []any{s.workspaceID}
}

func (s *OIDCClientStore) utcNow() time.Time {
	return s.now().UTC()
}

func (s *OIDCClientStore) defaultClientID() (string, error) {
	if s.idGenerator != nil {
		return s.idGenerator()
	}
	body, err := kernel.NewNanoID(OIDCClientIDSize)
	if err != nil {
		return "", err
	}
	return OIDCClientIDPrefix + body, nil
}

func (s *OIDCClientStore) generateSecret() (string, error) {
	if s.secretGenerator != nil {
		return s.secretGenerator()
	}
	var raw [oidcClientSecretBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return OIDCClientSecretPrefix + base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func (s *OIDCClientStore) encryptSecret(secret string) (string, error) {
	gateKeeper := s.gateKeeper
	if gateKeeper == nil {
		var err error
		gateKeeper, err = platformcrypto.NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			return "", fmt.Errorf("identity/store: initialize oidc client secret encryption: %w", err)
		}
	}
	encrypted, err := gateKeeper.Encrypt(secret)
	if err != nil {
		return "", fmt.Errorf("identity/store: encrypt oidc client secret: %w", err)
	}
	return encrypted, nil
}

func decodeJSONTextList(column string, raw sql.NullString) ([]string, error) {
	if !raw.Valid {
		return []string{}, nil
	}
	values, err := decodeJSONStringList([]byte(raw.String))
	if err != nil {
		return nil, fmt.Errorf("identity/store: decode oidc column %s: %w", column, err)
	}
	if values == nil {
		values = []string{}
	}
	return values, nil
}

func scanOIDCClient(scanner rowScanner) (*OIDCClientRecord, error) {
	var (
		rec             OIDCClientRecord
		description     sql.NullString
		redirectRaw     sql.NullString
		grantsRaw       sql.NullString
		responseRaw     sql.NullString
		scopesRaw       sql.NullString
		authMethod      sql.NullString
		applicationType sql.NullString
		clientURI       sql.NullString
		logoURI         sql.NullString
		policyURI       sql.NullString
		tosURI          sql.NullString
		isFirstParty    sql.NullBool
		userID          sql.NullString
		workspaceID     sql.NullString
		enabled         sql.NullBool
		lastUsedAt      sql.NullTime
	)
	if err := scanner.Scan(
		&rec.ID, &rec.Name, &description, &rec.HasSecret,
		&redirectRaw, &grantsRaw, &responseRaw, &scopesRaw,
		&authMethod, &applicationType, &clientURI, &logoURI,
		&policyURI, &tosURI, &isFirstParty, &userID, &workspaceID,
		&enabled, &lastUsedAt, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	var err error
	if rec.RedirectURIs, err = decodeJSONTextList("redirect_uris", redirectRaw); err != nil {
		return nil, err
	}
	if rec.Grants, err = decodeJSONTextList("grants", grantsRaw); err != nil {
		return nil, err
	}
	if rec.ResponseTypes, err = decodeJSONTextList("response_types", responseRaw); err != nil {
		return nil, err
	}
	if rec.Scopes, err = decodeJSONTextList("scopes", scopesRaw); err != nil {
		return nil, err
	}
	rec.Description = nullableStringValue(description)
	rec.TokenEndpointAuthMethod = nullableStringValue(authMethod)
	rec.ApplicationType = nullableStringValue(applicationType)
	rec.ClientURI = nullableStringValue(clientURI)
	rec.LogoURI = nullableStringValue(logoURI)
	rec.PolicyURI = nullableStringValue(policyURI)
	rec.TosURI = nullableStringValue(tosURI)
	rec.IsFirstParty = isFirstParty.Valid && isFirstParty.Bool
	rec.UserID = nullableStringValue(userID)
	rec.WorkspaceID = nullableStringValue(workspaceID)
	rec.Enabled = nullableBoolValue(enabled)
	rec.LastUsedAt = nullableTimeValue(lastUsedAt)
	rec.AccessedAt = rec.AccessedAt.UTC()
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	return &rec, nil
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// Create inserts one OIDC client in the configured actor scope. When
// IssueSecret is true, the secret is encrypted before persistence and returned
// once in plaintext.
func (s *OIDCClientStore) Create(ctx context.Context, params OIDCClientCreateParams) (*OIDCClientCreateResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("create oidc client", ctx); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(params.ID)
	if id == "" {
		generated, err := s.defaultClientID()
		if err != nil {
			return nil, fmt.Errorf("identity/store: generate oidc client id: %w", err)
		}
		id = generated
	}
	name, err := requireStoreDataText(params.Name, "name")
	if err != nil {
		return nil, err
	}

	var (
		secretArg any
		secret    *string
	)
	if params.IssueSecret {
		plaintext, genErr := s.generateSecret()
		if genErr != nil {
			return nil, fmt.Errorf("identity/store: generate oidc client secret: %w", genErr)
		}
		encrypted, encErr := s.encryptSecret(plaintext)
		if encErr != nil {
			return nil, encErr
		}
		secretArg = encrypted
		copied := plaintext
		secret = &copied
	}

	now := s.utcNow()
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	rec, err := scanOIDCClient(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_clients (
			%s
		) VALUES (
			$1, $2, $3, $4, $5::text[], $6::text[], $7::text[], $8::text[],
			$9, $10, NULL, $11, NULL, NULL, $12, $13, $14, true, $15, $15, $15
		) RETURNING %s`, oidcClientInsertColumns, oidcClientSelectColumns),
		id, name, ptrValue(params.Description), secretArg,
		nonNilStrings(params.RedirectURIs), nonNilStrings(params.Grants),
		nonNilStrings(params.ResponseTypes), nonNilStrings(params.Scopes),
		ptrValue(params.TokenEndpointAuthMethod), ptrValue(params.ApplicationType),
		ptrValue(params.LogoURI), params.IsFirstParty, s.userID, workspaceArg, now))
	if err != nil {
		return nil, mapStoreDataError("create oidc client", ctx, err)
	}
	return &OIDCClientCreateResult{Client: rec, Secret: secret}, nil
}

// List returns visible clients ordered by created_at DESC, id DESC.
func (s *OIDCClientStore) List(ctx context.Context) ([]OIDCClientRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("list oidc clients", ctx); err != nil {
		return nil, err
	}
	scopeSQL, args := s.scope("oidc_clients", 1)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_clients
		WHERE %s
		ORDER BY created_at DESC, id DESC`, oidcClientSelectColumns, scopeSQL), args...)
	if err != nil {
		return nil, mapStoreDataError("list oidc clients", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	records := make([]OIDCClientRecord, 0)
	for rows.Next() {
		rec, scanErr := scanOIDCClient(rows)
		if scanErr != nil {
			return nil, mapStoreDataError("scan oidc client", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapStoreDataError("iterate oidc clients", ctx, err)
	}
	return records, nil
}

// FindByID returns one visible client or (nil, nil).
func (s *OIDCClientStore) FindByID(ctx context.Context, id string) (*OIDCClientRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("get oidc client", ctx); err != nil {
		return nil, err
	}
	id, err := requireStoreDataText(id, "id")
	if err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.scope("oidc_clients", 2)
	args := append([]any{id}, scopeArgs...)
	rec, err := scanOIDCClient(s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_clients WHERE id = $1 AND %s`, oidcClientSelectColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapStoreDataError("get oidc client", ctx, err)
	}
	return rec, nil
}

// Update applies a partial update to one visible client. Redirect URIs are
// only written for web clients; device clients keep their empty array.
func (s *OIDCClientStore) Update(ctx context.Context, id string, params OIDCClientUpdateParams) (*OIDCClientRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("update oidc client", ctx); err != nil {
		return nil, err
	}
	id, err := requireStoreDataText(id, "id")
	if err != nil {
		return nil, err
	}

	args := []any{id}
	scopeSQL, scopeArgs := s.scope("oidc_clients", 2)
	args = append(args, scopeArgs...)
	sets := make([]string, 0, 7)
	addValue := func(expression string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf(expression, len(args)))
	}
	if params.Name != nil {
		name, nameErr := requireStoreDataText(*params.Name, "name")
		if nameErr != nil {
			return nil, nameErr
		}
		addValue("name = $%d", name)
	}
	if params.Description.Set {
		addValue("description = $%d", ptrValue(params.Description.Value))
	}
	if params.LogoURI.Set {
		addValue("logo_uri = $%d", ptrValue(params.LogoURI.Value))
	}
	if params.RedirectURIs != nil {
		addValue("redirect_uris = CASE WHEN application_type = 'web' THEN $%d::text[] ELSE redirect_uris END",
			nonNilStrings(*params.RedirectURIs))
	}
	if params.Scopes != nil {
		addValue("scopes = $%d::text[]", nonNilStrings(*params.Scopes))
	}
	if len(sets) == 0 {
		return nil, ErrDataEmptyUpdate
	}
	addValue("updated_at = $%d", s.utcNow())

	rec, err := scanOIDCClient(s.db.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_clients
		SET %s
		WHERE id = $1 AND %s
		RETURNING %s`, strings.Join(sets, ", "), scopeSQL, oidcClientSelectColumns), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapStoreDataError("update oidc client", ctx, err)
	}
	return rec, nil
}

// SetEnabled toggles one visible client and returns its updated record, or
// (nil, nil) when absent/out of scope.
func (s *OIDCClientStore) SetEnabled(ctx context.Context, id string, enabled bool) (*OIDCClientRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("set oidc client enabled", ctx); err != nil {
		return nil, err
	}
	id, err := requireStoreDataText(id, "id")
	if err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.scope("oidc_clients", 3)
	args := []any{id, enabled}
	args = append(args, scopeArgs...)
	updatePlaceholder := len(args) + 1
	args = append(args, s.utcNow())

	rec, err := scanOIDCClient(s.db.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_clients
		SET enabled = $2, updated_at = $%d
		WHERE id = $1 AND %s
		RETURNING %s`, updatePlaceholder, scopeSQL, oidcClientSelectColumns), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapStoreDataError("set oidc client enabled", ctx, err)
	}
	return rec, nil
}

// RotateSecret issues and persists a new encrypted secret for one visible
// confidential client. Public clients and missing clients return found=false.
func (s *OIDCClientStore) RotateSecret(ctx context.Context, id string) (string, bool, error) {
	if err := s.ready(); err != nil {
		return "", false, err
	}
	if err := dataContextError("rotate oidc client secret", ctx); err != nil {
		return "", false, err
	}
	id, err := requireStoreDataText(id, "id")
	if err != nil {
		return "", false, err
	}
	secret, err := s.generateSecret()
	if err != nil {
		return "", false, fmt.Errorf("identity/store: generate oidc client secret: %w", err)
	}
	encrypted, err := s.encryptSecret(secret)
	if err != nil {
		return "", false, err
	}
	scopeSQL, scopeArgs := s.scope("oidc_clients", 3)
	args := []any{id, encrypted}
	args = append(args, scopeArgs...)
	updatePlaceholder := len(args) + 1
	args = append(args, s.utcNow())

	var updatedID string
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_clients
		SET client_secret = $2, updated_at = $%d
		WHERE id = $1 AND %s AND token_endpoint_auth_method LIKE 'client_secret%%'
		RETURNING id`, updatePlaceholder, scopeSQL), args...).Scan(&updatedID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, mapStoreDataError("rotate oidc client secret", ctx, err)
	}
	return secret, true, nil
}

// Delete removes one visible client and its grants/tokens/consents/device
// codes in one transaction. Missing or out-of-scope clients return false.
func (s *OIDCClientStore) Delete(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("delete oidc client", ctx); err != nil {
		return false, err
	}
	id, err := requireStoreDataText(id, "id")
	if err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapStoreDataError("begin delete oidc client", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.scope("oidc_clients", 2)
	args := append([]any{id}, scopeArgs...)
	var lockedID string
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT id FROM oidc_clients
		WHERE id = $1 AND %s FOR UPDATE`, scopeSQL), args...).Scan(&lockedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, mapStoreDataError("lock oidc client for delete", ctx, err)
	}

	for _, table := range []string{
		"oidc_grants",
		"oidc_refresh_tokens",
		"oidc_access_tokens",
		"oidc_authorization_codes",
		"oidc_device_codes",
		"oidc_consents",
	} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE client_id = $1", id); err != nil {
			return false, mapStoreDataError("delete oidc client children", ctx, err)
		}
	}
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM oidc_clients
		WHERE id = $1 AND %s`, scopeSQL), args...)
	if err != nil {
		return false, mapStoreDataError("delete oidc client", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("delete oidc client", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapStoreDataError("commit delete oidc client", ctx, err)
	}
	return affected > 0, nil
}
