package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

const agentAccountColumns = `a.id::text, a.agent_id, a.user_id, a.workspace_id,
	a.kind, a.identifier, a.display_name, a.provider, a.status, a.capabilities,
	(a.credentials IS NOT NULL) AS has_credential, a.credential_hint,
	a.metadata, a.settings, a.revoked_at, a.accessed_at, a.created_at, a.updated_at`

// AgentAccountStore is the PostgreSQL store for public.agent_accounts. It is
// immutable after construction and safe for concurrent use; construct one per
// request so UserID and WorkspaceID never leak across requests. Every read and
// write joins the owning agent's visibility so an account never becomes
// reachable through a private agent the caller cannot see.
type AgentAccountStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentAccountStore creates a per-request agent account store.
func NewAgentAccountStore(db *sql.DB, opts AgentAccountStoreOptions) *AgentAccountStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentAccountStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func scanAgentAccount(row rowScanner) (*AgentAccountRecord, error) {
	var (
		rec             AgentAccountRecord
		workspaceID     sql.NullString
		displayName     sql.NullString
		capabilitiesRaw []byte
		credentialHint  []byte
		metadataRaw     []byte
		settingsRaw     []byte
		revokedAt       sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.AgentID,
		&rec.UserID,
		&workspaceID,
		&rec.Kind,
		&rec.Identifier,
		&displayName,
		&rec.Provider,
		&rec.Status,
		&capabilitiesRaw,
		&rec.HasCredential,
		&credentialHint,
		&metadataRaw,
		&settingsRaw,
		&revokedAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.DisplayName = nullableString(displayName)
	rec.RevokedAt = nullableTime(revokedAt)
	capabilities, err := decodeJSONObject(capabilitiesRaw)
	if err != nil {
		return nil, err
	}
	rec.Capabilities = capabilities
	hint, err := decodeJSONObject(credentialHint)
	if err != nil {
		return nil, err
	}
	rec.CredentialHint = hint
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	settings, err := decodeJSONObject(settingsRaw)
	if err != nil {
		return nil, err
	}
	rec.Settings = settings
	return &rec, nil
}

func scanAgentAccountRows(rows *sql.Rows, op string, ctx context.Context) ([]*AgentAccountRecord, error) {
	defer rows.Close()
	items := make([]*AgentAccountRecord, 0)
	for rows.Next() {
		rec, err := scanAgentAccount(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

func (s *AgentAccountStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if strings.TrimSpace(s.userID) == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

// accountScopeConditions builds the baseline account ownership predicate:
// buildWorkspaceWhere(ctx, agent_accounts) AND the owning agent is usable by
// the caller (agentUsableBy -> usableAgentWhere, including is_deleted IS NOT
// TRUE on the agent). tableRef is `a` in SELECT/RETURNING contexts that alias
// agent_accounts AS a.
func (s *AgentAccountStore) accountScopeConditions(b *queryBuilder, tableRef string) []string {
	if s.workspaceID == "" {
		user := b.add(s.userID)
		return []string{
			tableRef + ".user_id = " + user,
			tableRef + ".workspace_id IS NULL",
			fmt.Sprintf(`EXISTS (SELECT 1 FROM agents ag
				WHERE ag.id = %s.agent_id AND ag.user_id = %s
					AND ag.workspace_id IS NULL AND ag.is_deleted IS NOT TRUE)`,
				tableRef, user),
		}
	}
	workspace := b.add(s.workspaceID)
	user := b.add(s.userID)
	return []string{
		tableRef + ".workspace_id = " + workspace,
		fmt.Sprintf(`EXISTS (SELECT 1 FROM agents ag
			WHERE ag.id = %s.agent_id AND ag.workspace_id = %s
				AND ag.is_deleted IS NOT TRUE
				AND (ag.visibility IS NULL OR ag.visibility = 'public'
					OR (ag.visibility IN ('private', 'owner') AND ag.user_id = %s)))`,
			tableRef, workspace, user),
	}
}

// CreateAccount inserts one agent account row and returns its safe projection.
func (s *AgentAccountStore) CreateAccount(
	ctx context.Context,
	input CreateAgentAccountInput,
) (*AgentAccountRecord, error) {
	if err := s.requireReady("create agent account", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.AgentID) == "" {
		return nil, invalidInputError("create agent account", "agent id is required")
	}
	if strings.TrimSpace(input.Kind) == "" {
		return nil, invalidInputError("create agent account", "kind is required")
	}
	if strings.TrimSpace(input.Provider) == "" {
		return nil, invalidInputError("create agent account", "provider is required")
	}
	if strings.TrimSpace(input.Identifier) == "" {
		return nil, invalidInputError("create agent account", "identifier is required")
	}
	status := input.Status
	if status == "" {
		status = core.AgentAccountStatusProvisioning
	}
	capabilitiesArg, err := encodeJSONObjectArg(input.Capabilities)
	if err != nil {
		return nil, invalidInputError("create agent account", err.Error())
	}
	metadata := input.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadataArg, err := encodeJSONObjectArg(metadata)
	if err != nil {
		return nil, invalidInputError("create agent account", err.Error())
	}
	settings := input.Settings
	if settings == nil {
		settings = map[string]any{}
	}
	settingsArg, err := encodeJSONObjectArg(settings)
	if err != nil {
		return nil, invalidInputError("create agent account", err.Error())
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()

	b := &queryBuilder{}
	columns := []string{
		"agent_id", "user_id", "workspace_id", "kind", "identifier", "display_name",
		"provider", "status", "capabilities", "metadata", "settings",
		"accessed_at", "created_at", "updated_at",
	}
	values := []string{
		b.add(input.AgentID),
		b.add(s.userID),
		b.add(workspaceArg),
		b.add(input.Kind),
		b.add(input.Identifier),
		b.add(nullableStringArg(input.DisplayName)),
		b.add(input.Provider),
		b.add(status),
		b.add(capabilitiesArg) + "::jsonb",
		b.add(metadataArg) + "::jsonb",
		b.add(settingsArg) + "::jsonb",
		b.add(now),
		b.add(now),
		b.add(now),
	}
	query := fmt.Sprintf(`
		INSERT INTO agent_accounts AS a (%s) VALUES (%s)
		RETURNING %s`,
		strings.Join(columns, ", "), strings.Join(values, ", "), agentAccountColumns)
	rec, err := scanAgentAccount(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError("create agent account", ctx, err)
	}
	return rec, nil
}

// buildAccountListWhere builds the scoped and filtered predicates shared by
// ListAccounts and CountAccounts.
func (s *AgentAccountStore) buildAccountListWhere(
	b *queryBuilder,
	params ListAgentAccountsParams,
) []string {
	conditions := s.accountScopeConditions(b, "a")
	if params.AgentID != nil {
		conditions = append(conditions, "a.agent_id = "+b.add(*params.AgentID))
	}
	if strings.TrimSpace(params.Kind) != "" {
		conditions = append(conditions, "a.kind = "+b.add(params.Kind))
	}
	if params.Provider != nil {
		conditions = append(conditions, "a.provider = "+b.add(*params.Provider))
	}
	if params.LiveOnly {
		conditions = append(conditions,
			"a.status IN ('active', 'provisioning')",
			"a.kind IN ('mail', 'wallet', 'service')")
	}
	return conditions
}

// ListAccounts returns visible accounts ordered by updated_at DESC, id ASC
// together with the total matching count.
func (s *AgentAccountStore) ListAccounts(
	ctx context.Context,
	params ListAgentAccountsParams,
) ([]*AgentAccountRecord, int, error) {
	if err := s.requireReady("list agent accounts", ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := s.buildAccountListWhere(b, params)
	where := strings.Join(conditions, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM agent_accounts a WHERE "+where, b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError("count agent accounts", ctx, err)
	}

	query := fmt.Sprintf(`
		SELECT %s FROM agent_accounts a
		WHERE %s
		ORDER BY a.updated_at DESC, a.id ASC`,
		agentAccountColumns, where)
	if params.Limit > 0 {
		query += " LIMIT " + b.add(params.Limit)
	}
	if params.Offset > 0 {
		query += " OFFSET " + b.add(params.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError("list agent accounts", ctx, err)
	}
	items, err := scanAgentAccountRows(rows, "list agent accounts", ctx)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetAccount returns one visible agent account by id or ErrNotFound.
func (s *AgentAccountStore) GetAccount(ctx context.Context, accountID string) (*AgentAccountRecord, error) {
	if err := s.requireReady("get agent account", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeUUID(accountID)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := append([]string{"a.id = " + b.add(normalizedID)}, s.accountScopeConditions(b, "a")...)
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_accounts a
		WHERE %s
		LIMIT 1`, agentAccountColumns, strings.Join(conditions, " AND ")), b.args...)
	rec, err := scanAgentAccount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get agent account", ctx, err)
	}
	return rec, nil
}

// UpdateAccount patches non-secret account fields on one visible account.
func (s *AgentAccountStore) UpdateAccount(
	ctx context.Context,
	accountID string,
	update AgentAccountUpdate,
) (*AgentAccountRecord, error) {
	if err := s.requireReady("update agent account", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeUUID(accountID)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 5)
	if update.DisplayName.Set {
		sets = append(sets, "display_name = "+b.add(nullableStringArg(update.DisplayName.Value)))
	}
	if update.Capabilities.Set {
		encoded, encodeErr := encodeJSONObjectArg(update.Capabilities.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update agent account", encodeErr.Error())
		}
		sets = append(sets, "capabilities = "+b.add(encoded)+"::jsonb")
	}
	if update.Metadata.Set {
		encoded, encodeErr := encodeJSONObjectArg(update.Metadata.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update agent account", encodeErr.Error())
		}
		sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
	}
	if update.Settings.Set {
		encoded, encodeErr := encodeJSONObjectArg(update.Settings.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update agent account", encodeErr.Error())
		}
		sets = append(sets, "settings = "+b.add(encoded)+"::jsonb")
	}
	if len(sets) == 0 {
		return nil, invalidInputError("update agent account", "no updatable fields provided")
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	conditions := append([]string{"a.id = " + b.add(normalizedID)}, s.accountScopeConditions(b, "a")...)
	query := fmt.Sprintf(`
		UPDATE agent_accounts AS a SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), agentAccountColumns)
	rec, err := scanAgentAccount(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update agent account", ctx, err)
	}
	return rec, nil
}

// SetCredential writes the encrypted credentials and non-secret hint on one
// visible account. Ciphertext must already be produced by the caller's
// keyvault port.
func (s *AgentAccountStore) SetCredential(
	ctx context.Context,
	accountID string,
	ciphertext string,
	hint map[string]any,
) (*AgentAccountRecord, error) {
	if err := s.requireReady("set agent account credential", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeUUID(accountID)
	if err != nil {
		return nil, err
	}
	hintArg, err := encodeJSONObjectArg(hint)
	if err != nil {
		return nil, invalidInputError("set agent account credential", err.Error())
	}
	b := &queryBuilder{}
	cipherArg := b.add(ciphertext)
	hintPlaceholder := b.add(hintArg)
	nowArg := b.add(s.now())
	conditions := append([]string{"a.id = " + b.add(normalizedID)}, s.accountScopeConditions(b, "a")...)
	query := fmt.Sprintf(`
		UPDATE agent_accounts AS a
		SET credentials = %s, credential_hint = %s::jsonb, updated_at = %s
		WHERE %s
		RETURNING %s`,
		cipherArg, hintPlaceholder, nowArg, strings.Join(conditions, " AND "), agentAccountColumns)
	rec, err := scanAgentAccount(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("set agent account credential", ctx, err)
	}
	return rec, nil
}

// RevokeAccount marks one visible account revoked, stamps revoked_at and
// (when purgeCredential is true) clears credentials and credential_hint.
func (s *AgentAccountStore) RevokeAccount(
	ctx context.Context,
	accountID string,
	purgeCredential bool,
) (*AgentAccountRecord, error) {
	if err := s.requireReady("revoke agent account", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeUUID(accountID)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	nowArg := b.add(s.now())
	set := "status = 'revoked', revoked_at = " + nowArg + ", updated_at = " + nowArg
	if purgeCredential {
		set += ", credentials = NULL, credential_hint = NULL"
	}
	conditions := append([]string{"a.id = " + b.add(normalizedID)}, s.accountScopeConditions(b, "a")...)
	query := fmt.Sprintf(`
		UPDATE agent_accounts AS a SET %s
		WHERE %s
		RETURNING %s`,
		set, strings.Join(conditions, " AND "), agentAccountColumns)
	rec, err := scanAgentAccount(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("revoke agent account", ctx, err)
	}
	return rec, nil
}

// GetCredentialCiphertext returns the stored ciphertext for one visible
// account, or nil when none is stored. This is the only read that reaches the
// credentials column; callers must never surface the result to API responses.
func (s *AgentAccountStore) GetCredentialCiphertext(
	ctx context.Context,
	accountID string,
) (*string, error) {
	if err := s.requireReady("read agent account credential", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeUUID(accountID)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := append([]string{"a.id = " + b.add(normalizedID)}, s.accountScopeConditions(b, "a")...)
	var ciphertext sql.NullString
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT a.credentials FROM agent_accounts a
		WHERE %s
		LIMIT 1`, strings.Join(conditions, " AND ")), b.args...).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("read agent account credential", ctx, err)
	}
	return nullableString(ciphertext), nil
}
