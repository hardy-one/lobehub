package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
)

const connectorColumns = `id::text, user_id, workspace_id, agent_id, identifier,
	name, source_type, mcp_server_url, mcp_connection_type, mcp_stdio_config,
	status, is_enabled, oidc_config, (credentials IS NOT NULL) AS has_credentials,
	token_expires_at, metadata, visibility, accessed_at, created_at, updated_at`

// ConnectorStore is the PostgreSQL store for base (agent_id IS NULL)
// public.user_connectors rows. It is immutable after construction and safe for
// concurrent use; construct one per request so UserID and WorkspaceID never
// leak across requests.
type ConnectorStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewConnectorStore creates a per-request connector store.
func NewConnectorStore(db *sql.DB, opts ConnectorStoreOptions) *ConnectorStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ConnectorStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func scanConnector(row rowScanner) (*ConnectorRecord, error) {
	var (
		rec            ConnectorRecord
		workspaceID    sql.NullString
		agentID        sql.NullString
		mcpServerURL   sql.NullString
		connType       sql.NullString
		mcpStdioRaw    []byte
		oidcRaw        []byte
		tokenExpiresAt sql.NullTime
		metadataRaw    []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.UserID,
		&workspaceID,
		&agentID,
		&rec.Identifier,
		&rec.Name,
		&rec.SourceType,
		&mcpServerURL,
		&connType,
		&mcpStdioRaw,
		&rec.Status,
		&rec.IsEnabled,
		&oidcRaw,
		&rec.HasCredentials,
		&tokenExpiresAt,
		&metadataRaw,
		&rec.Visibility,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.AgentID = nullableString(agentID)
	rec.MCPServerURL = nullableString(mcpServerURL)
	rec.MCPConnectionType = nullableString(connType)
	rec.TokenExpiresAt = nullableTime(tokenExpiresAt)

	mcpStdio, err := decodeJSONObject(mcpStdioRaw)
	if err != nil {
		return nil, err
	}
	rec.MCPStdioConfig = mcpStdio
	oidc, err := decodeJSONObject(oidcRaw)
	if err != nil {
		return nil, err
	}
	rec.OIDCConfig = oidc
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	return &rec, nil
}

// baseScopeConditions returns the scoped predicates for base connectors
// (agent_id IS NULL). Personal mode is user_id + workspace_id IS NULL;
// workspace mode is visibility-aware (public plus own private).
func (s *ConnectorStore) baseScopeConditions(b *queryBuilder) []string {
	conditions := []string{"agent_id IS NULL"}
	if s.workspaceID == "" {
		return append(conditions, fmt.Sprintf(
			"user_id = %s AND workspace_id IS NULL", b.add(s.userID)))
	}
	workspace := b.add(s.workspaceID)
	user := b.add(s.userID)
	return append(conditions, fmt.Sprintf(
		`workspace_id = %s AND (visibility IS NULL OR visibility = 'public'
			OR (visibility IN ('private', 'owner') AND user_id = %s))`,
		workspace, user))
}

// Create inserts one base connector row and returns its safe projection.
func (s *ConnectorStore) Create(
	ctx context.Context,
	input CreateConnectorInput,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create connector", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("create connector", "user id is required")
	}
	visibility := input.Visibility
	if visibility == "" {
		visibility = core.ConnectorVisibilityPublic
	}
	status := input.Status
	if status == "" {
		status = core.ConnectorStatusDisconnected
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	stdioArg, err := encodeJSONObjectArg(input.MCPStdioConfig)
	if err != nil {
		return nil, invalidInputError("create connector", err.Error())
	}
	oidcArg, err := encodeJSONObjectArg(input.OIDCConfig)
	if err != nil {
		return nil, invalidInputError("create connector", err.Error())
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("create connector", err.Error())
	}
	now := s.now()

	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO user_connectors (
			user_id, workspace_id, agent_id, identifier, name, source_type,
			mcp_server_url, mcp_connection_type, mcp_stdio_config, status,
			is_enabled, oidc_config, credentials, token_expires_at, metadata,
			visibility, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, NULL, $3, $4, $5, $6, $7, $8::jsonb, $9,
			$10, $11::jsonb, $12, $13, $14::jsonb, $15, $16, $16, $16
		)
		RETURNING %s`, connectorColumns),
		s.userID,
		workspaceArg,
		input.Identifier,
		input.Name,
		input.SourceType,
		nullableStringArg(input.MCPServerURL),
		nullableStringArg(input.MCPConnectionType),
		stdioArg,
		status,
		input.IsEnabled,
		oidcArg,
		nullableStringArg(input.CredentialsCiphertext),
		nullableTimeArg(input.TokenExpiresAt),
		metadataArg,
		visibility,
		now,
	))
	if err != nil {
		return nil, mapDBError("create connector", ctx, err)
	}
	return rec, nil
}

// List returns visible base connectors in caller scope ordered by created_at
// ASC, id ASC.
func (s *ConnectorStore) List(ctx context.Context) ([]*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list connectors", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.baseScopeConditions(b)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_connectors
		WHERE %s
		ORDER BY created_at ASC, id ASC`,
		connectorColumns, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("list connectors", ctx, err)
	}
	defer rows.Close()
	items := make([]*ConnectorRecord, 0)
	for rows.Next() {
		rec, err := scanConnector(rows)
		if err != nil {
			return nil, mapDBError("list connectors", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list connectors", ctx, err)
	}
	return items, nil
}

// GetByID returns one visible base connector by id or ErrNotFound.
func (s *ConnectorStore) GetByID(ctx context.Context, id string) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get connector", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.baseScopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_connectors WHERE %s LIMIT 1`,
		connectorColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get connector", ctx, err)
	}
	return rec, nil
}

// FindBaseByIdentifier supports the baseline idempotent create and visibility
// conflict checks. A non-empty excludeID skips that row. Returns ErrNotFound
// when no row matches.
func (s *ConnectorStore) FindBaseByIdentifier(
	ctx context.Context,
	identifier string,
	visibility *string,
	excludeID string,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find connector by identifier", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.baseScopeConditions(b)
	conditions = append(conditions, "identifier = "+b.add(identifier))
	if s.workspaceID != "" && visibility != nil && *visibility != "" {
		conditions = append(conditions, "visibility = "+b.add(*visibility))
	}
	if excludeID != "" {
		normalized, err := normalizeID(excludeID)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, "id <> "+b.add(normalized)+"::uuid")
	}
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_connectors WHERE %s
		ORDER BY created_at ASC, id ASC LIMIT 1`,
		connectorColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("find connector by identifier", ctx, err)
	}
	return rec, nil
}

// Update applies a partial patch to one visible base connector.
func (s *ConnectorStore) Update(
	ctx context.Context,
	id string,
	update ConnectorUpdate,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update connector", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 12)
	if update.Name.Set {
		sets = append(sets, "name = "+b.add(update.Name.Value))
	}
	if update.MCPServerURL.Set {
		sets = append(sets, "mcp_server_url = "+b.add(nullableStringArg(update.MCPServerURL.Value)))
	}
	if update.MCPConnectionType.Set {
		sets = append(sets, "mcp_connection_type = "+b.add(nullableStringArg(update.MCPConnectionType.Value)))
	}
	if update.MCPStdioConfig.Set {
		raw, err := encodeJSONObjectArg(update.MCPStdioConfig.Value)
		if err != nil {
			return nil, invalidInputError("update connector", err.Error())
		}
		sets = append(sets, "mcp_stdio_config = "+b.add(raw)+"::jsonb")
	}
	if update.OIDCConfig.Set {
		raw, err := encodeJSONObjectArg(update.OIDCConfig.Value)
		if err != nil {
			return nil, invalidInputError("update connector", err.Error())
		}
		sets = append(sets, "oidc_config = "+b.add(raw)+"::jsonb")
	}
	if update.CredentialsCiphertext.Set {
		sets = append(sets, "credentials = "+b.add(nullableStringArg(update.CredentialsCiphertext.Value)))
	}
	if update.TokenExpiresAt.Set {
		sets = append(sets, "token_expires_at = "+b.add(nullableTimeArg(update.TokenExpiresAt.Value)))
	}
	if update.Metadata.Set {
		raw, err := encodeJSONObjectArg(update.Metadata.Value)
		if err != nil {
			return nil, invalidInputError("update connector", err.Error())
		}
		sets = append(sets, "metadata = "+b.add(raw)+"::jsonb")
	}
	if update.IsEnabled.Set {
		sets = append(sets, "is_enabled = "+b.add(update.IsEnabled.Value))
	}
	if update.Status.Set {
		sets = append(sets, "status = "+b.add(update.Status.Value))
	}
	if update.Visibility.Set {
		sets = append(sets, "visibility = "+b.add(update.Visibility.Value))
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))

	conditions := s.baseScopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), connectorColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update connector", ctx, err)
	}
	return rec, nil
}

// UpdateStatus updates only the connection status of one visible base
// connector.
func (s *ConnectorStore) UpdateStatus(
	ctx context.Context,
	id, status string,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update connector status", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	statusArg := b.add(status)
	updatedAtArg := b.add(s.now())
	conditions := s.baseScopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors SET status = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		statusArg, updatedAtArg, strings.Join(conditions, " AND "), connectorColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update connector status", ctx, err)
	}
	return rec, nil
}

// GetCredentialsCiphertext returns the encrypted credentials blob for one
// visible base connector. It is the only reader of the column and must never
// be called by API projections.
func (s *ConnectorStore) GetCredentialsCiphertext(
	ctx context.Context,
	id string,
) (string, bool, error) {
	if s == nil || s.db == nil {
		return "", false, ErrNilDB
	}
	if err := contextError("get connector credentials", ctx); err != nil {
		return "", false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return "", false, err
	}
	b := &queryBuilder{}
	conditions := s.baseScopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	var ciphertext sql.NullString
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT credentials FROM user_connectors WHERE %s LIMIT 1`,
		strings.Join(conditions, " AND ")),
		b.args...,
	).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, mapDBError("get connector credentials", ctx, err)
	}
	if !ciphertext.Valid || ciphertext.String == "" {
		return "", false, nil
	}
	return ciphertext.String, true, nil
}

// Delete hard-deletes one visible base connector.
func (s *ConnectorStore) Delete(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("delete connector", ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return err
	}
	b := &queryBuilder{}
	conditions := s.baseScopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM user_connectors WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return mapDBError("delete connector", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError("delete connector", ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}
