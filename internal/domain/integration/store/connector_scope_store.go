package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
)

// ConnectorRunTarget mirrors connectorRunScope's runtime target.
type ConnectorRunTarget struct {
	AgentID string
	TopicID string
}

// ConnectorToolSetRecord is one resolved connector row and the tool-name
// prefix (toolIdentifier) the run names its tools under.
type ConnectorToolSetRecord struct {
	Connector      *ConnectorRecord
	ToolIdentifier string
}

// ConfigurableConnectorRecord mirrors listConfigurableConnectors: the
// credential-free connector fields an agent configuration may name.
type ConfigurableConnectorRecord struct {
	ID                       string
	Identifier               string
	AgentID                  *string
	SourceType               string
	Status                   string
	IsEnabled                bool
	MigratedFromCustomPlugin bool
	CreatedAt                time.Time
}

// IdentifierClaimResult mirrors the baseline move/visibility claim result: a
// moved row or the holder that kept the identifier.
type IdentifierClaimResult struct {
	Moved  bool
	Holder *ConnectorRecord
}

// ConnectorScopeStore implements the baseline connectorScope,
// connectorPrivateBindings, connectorIdentifierClaim and connectorMetadataGuard
// rules over public.user_connectors and public.user_connector_tools.
type ConnectorScopeStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewConnectorScopeStore creates a per-request connector scope store.
func NewConnectorScopeStore(db *sql.DB, opts ConnectorStoreOptions) *ConnectorScopeStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ConnectorScopeStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func prefixed(alias, column string) string {
	if alias == "" {
		return column
	}
	return alias + "." + column
}

func ordinaryConnectorCondition(alias string) string {
	return fmt.Sprintf("COALESCE(%s ->> 'agentEval', '') = ''", prefixed(alias, "metadata"))
}

// connectorAccessScopeConditions mirrors connectorAccessScope: personal scope
// is (user_id, workspace_id IS NULL); workspace scope is visibility-aware and
// excludes evaluation connections.
func connectorAccessScopeConditions(
	b *queryBuilder,
	alias, userID, workspaceID string,
) []string {
	conditions := []string{ordinaryConnectorCondition(alias)}
	if workspaceID == "" {
		return append(conditions,
			prefixed(alias, "user_id")+" = "+b.add(userID),
			prefixed(alias, "workspace_id")+" IS NULL",
		)
	}
	return append(conditions,
		prefixed(alias, "workspace_id")+" = "+b.add(workspaceID),
		"("+prefixed(alias, "visibility")+" IS NULL OR "+
			prefixed(alias, "visibility")+" = 'public' OR ("+
			prefixed(alias, "visibility")+" IN ('private', 'owner') AND "+
			prefixed(alias, "user_id")+" = "+b.add(userID)+"))",
	)
}

func sameBaseVisibilityConditions(
	b *queryBuilder,
	alias, userID, workspaceID string,
	visibility *string,
) []string {
	if workspaceID == "" {
		return nil
	}
	if visibility != nil && *visibility == core.ConnectorVisibilityPrivate {
		return []string{
			prefixed(alias, "visibility") + " = 'private'",
			prefixed(alias, "user_id") + " = " + b.add(userID),
		}
	}
	return []string{prefixed(alias, "visibility") + " = 'public'"}
}

func connectorOwnersPrivateConditions(
	b *queryBuilder,
	alias, userID, workspaceID, agentID string,
) []string {
	return []string{
		prefixed(alias, "user_id") + " = " + b.add(userID),
		"(" + prefixed(alias, "workspace_id") + " = " + b.add(workspaceID) +
			" AND " + prefixed(alias, "visibility") + " = 'private' OR " +
			prefixed(alias, "workspace_id") + " IS NULL)",
		"EXISTS (SELECT 1 FROM agents a WHERE a.id = " + b.add(agentID) +
			" AND a.workspace_id = " + b.add(workspaceID) +
			" AND a.user_id = " + b.add(userID) +
			" AND a.visibility = 'private' AND a.is_deleted IS NOT TRUE)",
	}
}

// connectorRunScopeConditions mirrors connectorRunScope: a personal run sees
// the caller's personal rows; a workspace run sees the shared rows, and a
// private agent's owner inside the agent's own direct topic also sees the
// owner's private workspace rows and personal rows.
func connectorRunScopeConditions(
	b *queryBuilder,
	alias, userID, workspaceID, agentID, topicID string,
) []string {
	if workspaceID == "" {
		conditions := []string{
			prefixed(alias, "user_id") + " = " + b.add(userID),
			prefixed(alias, "workspace_id") + " IS NULL",
			ordinaryConnectorCondition(alias),
		}
		return conditions
	}

	shared := prefixed(alias, "workspace_id") + " = " + b.add(workspaceID) +
		" AND " + prefixed(alias, "visibility") + " = 'public'"
	if agentID == "" || topicID == "" {
		return []string{shared, ordinaryConnectorCondition(alias)}
	}

	ownersPrivate := connectorOwnersPrivateConditions(b, alias, userID, workspaceID, agentID)
	ownDirectTopic := "EXISTS (SELECT 1 FROM topics t WHERE t.id = " + b.add(topicID) +
		" AND t.agent_id = " + b.add(agentID) +
		" AND t.user_id = " + b.add(userID) +
		" AND t.workspace_id = " + b.add(workspaceID) +
		" AND t.group_id IS NULL AND t.sender_id IS NULL" +
		" AND (t.trigger IS NULL OR t.trigger NOT IN ('channel', 'agent_share', 'bot')))"
	noShareLink := "NOT EXISTS (SELECT 1 FROM topic_shares s WHERE s.topic_id = " +
		b.add(topicID) + " AND s.visibility <> 'private')"

	privateBranch := "(" + strings.Join(ownersPrivate, " AND ") + " AND " +
		ownDirectTopic + " AND " + noShareLink + ")"
	return []string{
		"(" + shared + " OR " + privateBranch + ")",
		ordinaryConnectorCondition(alias),
	}
}

// connectorAgentConfigScopeConditions mirrors connectorAgentConfigScope: the
// connectors an agent configuration may name, without a topic proof.
func connectorAgentConfigScopeConditions(
	b *queryBuilder,
	alias, userID, workspaceID, agentID string,
) []string {
	if workspaceID == "" {
		return []string{
			prefixed(alias, "user_id") + " = " + b.add(userID),
			prefixed(alias, "workspace_id") + " IS NULL",
			ordinaryConnectorCondition(alias),
		}
	}
	shared := prefixed(alias, "workspace_id") + " = " + b.add(workspaceID) +
		" AND " + prefixed(alias, "visibility") + " = 'public'"
	if agentID == "" {
		return []string{shared, ordinaryConnectorCondition(alias)}
	}
	ownersPrivate := connectorOwnersPrivateConditions(b, alias, userID, workspaceID, agentID)
	return []string{
		"(" + shared + " OR (" + strings.Join(ownersPrivate, " AND ") + "))",
		ordinaryConnectorCondition(alias),
	}
}

// connectorAgentNarrowingConditions mirrors agentNarrowing: agent-owned rows,
// rows mounted by the agent (or free base rows), and nothing else.
func connectorAgentNarrowingConditions(b *queryBuilder, alias, agentID string) []string {
	mountedBy := "COALESCE(" + prefixed(alias, "metadata") + " ->> 'mountedByAgentId', '')"
	if agentID == "" {
		return []string{
			prefixed(alias, "agent_id") + " IS NULL",
			mountedBy + " = ''",
		}
	}
	return []string{
		"(" + prefixed(alias, "agent_id") + " = " + b.add(agentID) +
			" OR (" + prefixed(alias, "agent_id") + " IS NULL AND (" +
			mountedBy + " = " + b.add(agentID) + " OR " + mountedBy + " = '')))",
	}
}

func (s *ConnectorScopeStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	return nil
}

// ValidateAgentUsable reports whether agentID is a usable agent in the
// caller's personal or workspace scope. Missing or out-of-scope agents return
// ErrReferenceViolation.
func (s *ConnectorScopeStore) ValidateAgentUsable(ctx context.Context, agentID string) error {
	if err := s.requireReady("validate agent scope", ctx); err != nil {
		return err
	}
	return validateAgentUsable(ctx, s.db, "validate agent scope", s.userID, s.workspaceID, agentID)
}

// GetVisibleByID returns one connector row visible in the caller's scope
// (including agent-owned rows). Missing or out-of-scope rows return ErrNotFound.
func (s *ConnectorScopeStore) GetVisibleByID(ctx context.Context, id string) (*ConnectorRecord, error) {
	if err := s.requireReady("get visible connector", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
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
		return nil, mapDBError("get visible connector", ctx, err)
	}
	return rec, nil
}

// GetRunVisibleByID returns one connector row reachable by the run target
// (agent-aware run scope plus agent-owned/mounted/free narrowing). Missing or
// out-of-scope rows return ErrNotFound.
func (s *ConnectorScopeStore) GetRunVisibleByID(
	ctx context.Context,
	target ConnectorRunTarget,
	id string,
) (*ConnectorRecord, error) {
	if err := s.requireReady("get run visible connector", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := connectorRunScopeConditions(
		b, "", s.userID, s.workspaceID, strings.TrimSpace(target.AgentID), strings.TrimSpace(target.TopicID),
	)
	conditions = append(conditions,
		connectorAgentNarrowingConditions(b, "", strings.TrimSpace(target.AgentID))...,
	)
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
		return nil, mapDBError("get run visible connector", ctx, err)
	}
	return rec, nil
}

// GetVisibleCredentialsCiphertext returns the encrypted credentials blob for
// one visible connector row. The caller is responsible for decrypting it
// through the keyvault port and must never project it into responses.
func (s *ConnectorScopeStore) GetVisibleCredentialsCiphertext(
	ctx context.Context,
	id string,
) (string, bool, error) {
	if err := s.requireReady("get visible connector credentials", ctx); err != nil {
		return "", false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return "", false, err
	}
	b := &queryBuilder{}
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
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
		return "", false, mapDBError("get visible connector credentials", ctx, err)
	}
	if !ciphertext.Valid || ciphertext.String == "" {
		return "", false, nil
	}
	return ciphertext.String, true, nil
}

// UpdateVisibleStatus updates the connection status of one visible connector
// row (base or agent-owned) and returns its projection.
func (s *ConnectorScopeStore) UpdateVisibleStatus(
	ctx context.Context,
	id, status string,
) (*ConnectorRecord, error) {
	if err := s.requireReady("update visible connector status", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	statusArg := b.add(status)
	updatedArg := b.add(s.now())
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors SET status = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		statusArg, updatedArg, strings.Join(conditions, " AND "), connectorColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update visible connector status", ctx, err)
	}
	return rec, nil
}

// CountPrivateConnectorBindings mirrors countPrivateConnectorBindings: how
// many private workspace connectors serve agentID (owned or mounted). A
// personal scope has no private connectors and returns zero.
func (s *ConnectorScopeStore) CountPrivateConnectorBindings(
	ctx context.Context,
	agentID string,
) (int64, error) {
	if err := s.requireReady("count private connector bindings", ctx); err != nil {
		return 0, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return 0, invalidInputError("count private connector bindings", "agent id is required")
	}
	if s.workspaceID == "" {
		return 0, nil
	}
	var count int64
	err := s.db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM user_connectors
		WHERE workspace_id = $1
			AND visibility = 'private'
			AND (agent_id = $2 OR metadata ->> 'mountedByAgentId' = $2)`,
		s.workspaceID, agentID,
	).Scan(&count)
	if err != nil {
		return 0, mapDBError("count private connector bindings", ctx, err)
	}
	return count, nil
}

func (s *ConnectorScopeStore) findBaseHolders(
	ctx context.Context,
	q dbTX,
	b *queryBuilder,
	identifier string,
	visibility *string,
	lock bool,
) ([]*ConnectorRecord, error) {
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions,
		"agent_id IS NULL",
		"identifier = "+b.add(identifier),
	)
	conditions = append(conditions,
		sameBaseVisibilityConditions(b, "", s.userID, s.workspaceID, visibility)...)
	query := fmt.Sprintf(`
		SELECT %s FROM user_connectors WHERE %s
		ORDER BY created_at ASC, id ASC`,
		connectorColumns, strings.Join(conditions, " AND "))
	if lock {
		query += " FOR UPDATE"
	}
	rows, err := q.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("find connector base holders", ctx, err)
	}
	defer rows.Close()
	holders := make([]*ConnectorRecord, 0)
	for rows.Next() {
		rec, err := scanConnector(rows)
		if err != nil {
			return nil, mapDBError("find connector base holders", ctx, err)
		}
		holders = append(holders, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("find connector base holders", ctx, err)
	}
	return holders, nil
}

// QueryBaseHolders mirrors queryBaseHolders: base rows of this scope holding
// identifier in the requested visibility (default public in a workspace).
func (s *ConnectorScopeStore) QueryBaseHolders(
	ctx context.Context,
	identifier string,
	visibility *string,
) ([]*ConnectorRecord, error) {
	if err := s.requireReady("query connector base holders", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	return s.findBaseHolders(ctx, s.db, b, identifier, visibility, false)
}

// ClaimBaseIdentifier mirrors claimBaseIdentifier: under the identifier
// advisory lock, judge every base holder of the identifier in the row's
// visibility, delete the holders canReplace allows and return the first
// holder that may not be replaced (nil when the identifier is free).
func (s *ConnectorScopeStore) ClaimBaseIdentifier(
	ctx context.Context,
	identifier string,
	visibility *string,
	canReplace func(*ConnectorRecord) bool,
) (*ConnectorRecord, error) {
	if err := s.requireReady("claim connector base identifier", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("claim connector base identifier", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.lockBaseIdentifier(ctx, tx, identifier); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	holders, err := s.findBaseHolders(ctx, tx, b, identifier, visibility, true)
	if err != nil {
		return nil, err
	}
	var keeper *ConnectorRecord
	for _, holder := range holders {
		if canReplace == nil || !canReplace(holder) {
			keeper = holder
			break
		}
	}
	if keeper != nil {
		return keeper, nil
	}
	if len(holders) > 0 {
		deleteBuilder := &queryBuilder{}
		conditions := connectorAccessScopeConditions(
			deleteBuilder, "", s.userID, s.workspaceID,
		)
		placeholders := make([]string, 0, len(holders))
		for _, holder := range holders {
			placeholders = append(placeholders, deleteBuilder.add(holder.ID))
		}
		conditions = append(conditions,
			"id::text IN ("+strings.Join(placeholders, ", ")+")")
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			DELETE FROM user_connectors WHERE %s`,
			strings.Join(conditions, " AND ")),
			deleteBuilder.args...,
		); err != nil {
			return nil, mapDBError("release connector base holders", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("claim connector base identifier", ctx, err)
	}
	return nil, nil
}

func (s *ConnectorScopeStore) lockBaseIdentifier(
	ctx context.Context,
	tx *sql.Tx,
	identifier string,
) error {
	key := core.BaseIdentifierLockKey(s.userID, s.workspaceID, identifier)
	if _, err := tx.ExecContext(ctx,
		"SELECT pg_advisory_xact_lock(hashtext($1))", key,
	); err != nil {
		return mapDBError("lock connector base identifier", ctx, err)
	}
	return nil
}

// MoveToBaseUnlessIdentifierHeld mirrors moveToBaseUnlessIdentifierHeld.
func (s *ConnectorScopeStore) MoveToBaseUnlessIdentifierHeld(
	ctx context.Context,
	id, identifier string,
) (*IdentifierClaimResult, error) {
	if err := s.requireReady("move connector to base", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("move connector to base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.lockBaseIdentifier(ctx, tx, identifier); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	var movingVisibility string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT visibility FROM user_connectors WHERE %s LIMIT 1`,
		strings.Join(conditions, " AND ")),
		b.args...,
	).Scan(&movingVisibility)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("move connector to base", ctx, err)
	}

	holderBuilder := &queryBuilder{}
	holders, err := s.findBaseHolders(
		ctx, tx, holderBuilder, identifier, &movingVisibility, true,
	)
	if err != nil {
		return nil, err
	}
	for _, holder := range holders {
		if holder.ID == normalized {
			if err := tx.Commit(); err != nil {
				return nil, mapDBError("move connector to base", ctx, err)
			}
			return &IdentifierClaimResult{Moved: true}, nil
		}
	}
	if len(holders) > 0 {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("move connector to base", ctx, err)
		}
		return &IdentifierClaimResult{Holder: holders[0]}, nil
	}

	updateBuilder := &queryBuilder{}
	updatedArg := updateBuilder.add(s.now())
	updateConditions := connectorAccessScopeConditions(
		updateBuilder, "", s.userID, s.workspaceID,
	)
	updateConditions = append(updateConditions,
		"id = "+updateBuilder.add(normalized)+"::uuid",
		"identifier = "+updateBuilder.add(identifier),
	)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors SET agent_id = NULL, updated_at = %s WHERE %s`,
		updatedArg, strings.Join(updateConditions, " AND ")),
		updateBuilder.args...,
	); err != nil {
		return nil, mapDBError("move connector to base", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("move connector to base", ctx, err)
	}
	return &IdentifierClaimResult{Moved: true}, nil
}

// ChangeBaseVisibilityUnlessHeld mirrors changeBaseVisibilityUnlessHeld.
func (s *ConnectorScopeStore) ChangeBaseVisibilityUnlessHeld(
	ctx context.Context,
	id, identifier, visibility string,
) (*IdentifierClaimResult, error) {
	if err := s.requireReady("change connector visibility", ctx); err != nil {
		return nil, err
	}
	if err := core.ValidateConnectorVisibility(visibility); err != nil {
		return nil, invalidInputError("change connector visibility", err.Error())
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("change connector visibility", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.lockBaseIdentifier(ctx, tx, identifier); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	holders, err := s.findBaseHolders(ctx, tx, b, identifier, &visibility, true)
	if err != nil {
		return nil, err
	}
	for _, holder := range holders {
		if holder.ID != normalized {
			if err := tx.Commit(); err != nil {
				return nil, mapDBError("change connector visibility", ctx, err)
			}
			return &IdentifierClaimResult{Holder: holder}, nil
		}
	}

	updateBuilder := &queryBuilder{}
	visibilityArg := updateBuilder.add(visibility)
	updatedArg := updateBuilder.add(s.now())
	conditions := connectorAccessScopeConditions(
		updateBuilder, "", s.userID, s.workspaceID,
	)
	conditions = append(conditions,
		"id = "+updateBuilder.add(normalized)+"::uuid",
		"identifier = "+updateBuilder.add(identifier),
		"agent_id IS NULL",
	)
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors SET updated_at = %s, visibility = %s WHERE %s`,
		updatedArg, visibilityArg, strings.Join(conditions, " AND ")),
		updateBuilder.args...,
	)
	if err != nil {
		return nil, mapDBError("change connector visibility", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, mapDBError("change connector visibility", ctx, err)
	}
	if affected == 0 {
		return nil, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("change connector visibility", ctx, err)
	}
	return &IdentifierClaimResult{Moved: true}, nil
}

func connectorToRankRow(rec *ConnectorRecord) core.ConnectorRankRow {
	mountedBy := ""
	if rec.Metadata != nil {
		if value, ok := rec.Metadata["mountedByAgentId"].(string); ok {
			mountedBy = value
		}
	}
	migrated := false
	if rec.Metadata != nil {
		if value, ok := rec.Metadata["migratedFromCustomPlugin"].(bool); ok && value {
			migrated = true
		}
		if value, ok := rec.Metadata["migratedFromLegacyPlugin"].(bool); ok && value {
			migrated = true
		}
	}
	return core.ConnectorRankRow{
		ID:                       rec.ID,
		Identifier:               rec.Identifier,
		AgentID:                  rec.AgentID,
		WorkspaceID:              rec.WorkspaceID,
		Visibility:               rec.Visibility,
		MountedByAgentID:         mountedBy,
		HasCallableEndpoint:      core.HasCallableMcpEndpoint(rec.MCPServerURL, rec.MCPConnectionType),
		IsEnabled:                rec.IsEnabled,
		SourceType:               rec.SourceType,
		Status:                   rec.Status,
		CreatedAt:                rec.CreatedAt,
		MigratedFromCustomPlugin: migrated,
	}
}

func inCondition(b *queryBuilder, column string, values []string) string {
	placeholders := make([]string, 0, len(values))
	for _, value := range values {
		placeholders = append(placeholders, b.add(value))
	}
	return column + " IN (" + strings.Join(placeholders, ", ") + ")"
}

func notInCondition(b *queryBuilder, column string, values []string) string {
	placeholders := make([]string, 0, len(values))
	for _, value := range values {
		placeholders = append(placeholders, b.add(value))
	}
	return column + " NOT IN (" + strings.Join(placeholders, ", ") + ")"
}

func (s *ConnectorScopeStore) queryResolvedRows(
	ctx context.Context,
	target ConnectorRunTarget,
	identifiers, excluded []string,
) ([]*ConnectorRecord, error) {
	b := &queryBuilder{}
	conditions := connectorRunScopeConditions(
		b, "", s.userID, s.workspaceID, target.AgentID, target.TopicID,
	)
	conditions = append(conditions,
		connectorAgentNarrowingConditions(b, "", target.AgentID)...)
	if len(identifiers) > 0 {
		conditions = append(conditions, inCondition(b, "identifier", identifiers))
	}
	if len(excluded) > 0 {
		conditions = append(conditions, notInCondition(b, "identifier", excluded))
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_connectors WHERE %s
		ORDER BY identifier ASC, id ASC`,
		connectorColumns, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("resolve connector rows", ctx, err)
	}
	defer rows.Close()
	records := make([]*ConnectorRecord, 0)
	for rows.Next() {
		rec, err := scanConnector(rows)
		if err != nil {
			return nil, mapDBError("resolve connector rows", ctx, err)
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("resolve connector rows", ctx, err)
	}
	return records, nil
}

func (s *ConnectorScopeStore) queryReservedToolIdentifiers(
	ctx context.Context,
	target ConnectorRunTarget,
	rows []*ConnectorRecord,
) (map[string]struct{}, error) {
	prefixes := make([]string, 0)
	seen := make(map[string]struct{})
	rankRows := make([]core.ConnectorRankRow, 0, len(rows))
	for _, row := range rows {
		rank := connectorToRankRow(row)
		rankRows = append(rankRows, rank)
		if !core.IsOwnConnectorRow(rank.AgentID, rank.Visibility, rank.WorkspaceID, s.workspaceID) {
			continue
		}
		short := core.ConnectorShortToolIdentifier(rank)
		if _, ok := seen[short]; ok {
			continue
		}
		seen[short] = struct{}{}
		prefixes = append(prefixes, short)
	}
	reserved := make(map[string]struct{})
	if len(prefixes) == 0 {
		return reserved, nil
	}
	b := &queryBuilder{}
	conditions := connectorRunScopeConditions(
		b, "", s.userID, s.workspaceID, target.AgentID, target.TopicID,
	)
	conditions = append(conditions,
		connectorAgentNarrowingConditions(b, "", target.AgentID)...)
	conditions = append(conditions, inCondition(b, "identifier", prefixes))
	dbRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT identifier FROM user_connectors WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("query reserved connector identifiers", ctx, err)
	}
	defer dbRows.Close()
	for dbRows.Next() {
		var identifier string
		if err := dbRows.Scan(&identifier); err != nil {
			return nil, mapDBError("query reserved connector identifiers", ctx, err)
		}
		reserved[identifier] = struct{}{}
	}
	if err := dbRows.Err(); err != nil {
		return nil, mapDBError("query reserved connector identifiers", ctx, err)
	}
	return reserved, nil
}

// ResolveToolSets mirrors resolveToolSets: the run's connector rows as tool
// sets, each with its collision-free tool identifier.
func (s *ConnectorScopeStore) ResolveToolSets(
	ctx context.Context,
	target ConnectorRunTarget,
	identifiers, excluded []string,
) ([]*ConnectorToolSetRecord, error) {
	if err := s.requireReady("resolve connector tool sets", ctx); err != nil {
		return nil, err
	}
	records, err := s.queryResolvedRows(ctx, target, identifiers, excluded)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []*ConnectorToolSetRecord{}, nil
	}
	reserved, err := s.queryReservedToolIdentifiers(ctx, target, records)
	if err != nil {
		return nil, err
	}
	rankRows := make([]core.ConnectorRankRow, 0, len(records))
	for _, rec := range records {
		rankRows = append(rankRows, connectorToRankRow(rec))
	}
	selections := core.PickConnectorToolSets(rankRows, target.AgentID, s.workspaceID, reserved)
	out := make([]*ConnectorToolSetRecord, 0, len(selections))
	for _, selection := range selections {
		out = append(out, &ConnectorToolSetRecord{
			Connector:      records[selection.Index],
			ToolIdentifier: selection.ToolIdentifier,
		})
	}
	return out, nil
}

// ResolveByIdentifiers mirrors resolveByIdentifiers: at most one connector per
// identifier in run priority order.
func (s *ConnectorScopeStore) ResolveByIdentifiers(
	ctx context.Context,
	target ConnectorRunTarget,
	identifiers []string,
) ([]*ConnectorRecord, error) {
	if err := s.requireReady("resolve connectors", ctx); err != nil {
		return nil, err
	}
	if len(identifiers) == 0 {
		return []*ConnectorRecord{}, nil
	}
	records, err := s.queryResolvedRows(ctx, target, identifiers, nil)
	if err != nil {
		return nil, err
	}
	rankRows := make([]core.ConnectorRankRow, 0, len(records))
	for _, rec := range records {
		rankRows = append(rankRows, connectorToRankRow(rec))
	}
	picked := core.PickConnectorByPriority(rankRows, target.AgentID, s.workspaceID)
	out := make([]*ConnectorRecord, 0, len(picked))
	for _, index := range picked {
		out = append(out, records[index])
	}
	return out, nil
}

// QueryAvailableForAgent mirrors queryAvailableForAgent: the connectors an
// agent configuration may name, ranked without credentials.
func (s *ConnectorScopeStore) QueryAvailableForAgent(
	ctx context.Context,
	agentID string,
) ([]*ConfigurableConnectorRecord, error) {
	if err := s.requireReady("query configurable connectors", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := connectorAgentConfigScopeConditions(
		b, "", s.userID, s.workspaceID, agentID,
	)
	conditions = append(conditions,
		connectorAgentNarrowingConditions(b, "", agentID)...)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_connectors WHERE %s
		ORDER BY identifier ASC, id ASC`,
		connectorColumns, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("query configurable connectors", ctx, err)
	}
	defer rows.Close()
	records := make([]*ConnectorRecord, 0)
	for rows.Next() {
		rec, err := scanConnector(rows)
		if err != nil {
			return nil, mapDBError("query configurable connectors", ctx, err)
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("query configurable connectors", ctx, err)
	}
	rankRows := make([]core.ConnectorRankRow, 0, len(records))
	for _, rec := range records {
		rankRows = append(rankRows, connectorToRankRow(rec))
	}
	picked := core.PickConfigurableConnectorIndices(rankRows, agentID, s.workspaceID)
	out := make([]*ConfigurableConnectorRecord, 0, len(picked))
	for _, index := range picked {
		rec := records[index]
		out = append(out, &ConfigurableConnectorRecord{
			ID:                       rec.ID,
			Identifier:               rec.Identifier,
			AgentID:                  rec.AgentID,
			SourceType:               rec.SourceType,
			Status:                   rec.Status,
			IsEnabled:                rec.IsEnabled,
			MigratedFromCustomPlugin: rankRows[index].MigratedFromCustomPlugin,
			CreatedAt:                rec.CreatedAt,
		})
	}
	return out, nil
}

func encodeMetadataArg(op string, value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, invalidInputError(op, "metadata must be a JSON object")
	}
	return string(encoded), nil
}

// DeleteIfMetadataContains mirrors deleteIfMetadataContains: delete the row
// only while its metadata still contains match.
func (s *ConnectorScopeStore) DeleteIfMetadataContains(
	ctx context.Context,
	id string,
	match map[string]any,
) (bool, error) {
	if err := s.requireReady("delete connector if metadata contains", ctx); err != nil {
		return false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return false, err
	}
	matchArg, err := encodeMetadataArg("delete connector if metadata contains", match)
	if err != nil {
		return false, err
	}
	if matchArg == nil {
		return false, invalidInputError("delete connector if metadata contains", "match metadata is required")
	}
	b := &queryBuilder{}
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions,
		"id = "+b.add(normalized)+"::uuid",
		"metadata @> "+b.add(matchArg)+"::jsonb",
	)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM user_connectors WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return false, mapDBError("delete connector if metadata contains", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("delete connector if metadata contains", ctx, err)
	}
	return affected > 0, nil
}

// UpdateMetadataIfContains mirrors updateMetadataIfContains: replace metadata
// only while it still contains match and carries no evaluation marker.
func (s *ConnectorScopeStore) UpdateMetadataIfContains(
	ctx context.Context,
	id string,
	match, metadata map[string]any,
) (bool, error) {
	if err := s.requireReady("update connector metadata if contains", ctx); err != nil {
		return false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return false, err
	}
	matchArg, err := encodeMetadataArg("update connector metadata if contains", match)
	if err != nil {
		return false, err
	}
	if matchArg == nil {
		return true, invalidInputError("update connector metadata if contains", "match metadata is required")
	}
	metadataArg, err := encodeMetadataArg(
		"update connector metadata if contains",
		core.WithoutEvalConnectorMarker(metadata),
	)
	if err != nil {
		return false, err
	}
	b := &queryBuilder{}
	metadataAdd := b.add(metadataArg)
	updatedAdd := b.add(s.now())
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions,
		"id = "+b.add(normalized)+"::uuid",
		"metadata @> "+b.add(matchArg)+"::jsonb",
		"NOT COALESCE(jsonb_exists(metadata, 'agentEval'), false)",
	)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors SET metadata = %s::jsonb, updated_at = %s WHERE %s`,
		metadataAdd, updatedAdd, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return false, mapDBError("update connector metadata if contains", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("update connector metadata if contains", ctx, err)
	}
	return affected > 0, nil
}
