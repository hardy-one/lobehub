package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const inboundWebhookColumns = `id::text, user_id, workspace_id, kind, name, status,
	agent_id, topic_id, instructions,
	(secret IS NOT NULL AND secret <> '') AS has_secret,
	verification, config, state, connector_id::text, dedupe_key,
	next_maintenance_at, maintenance_failures, last_delivery_at, last_error,
	wake_count, wake_window_started_at, accessed_at, created_at, updated_at`

// InboundWebhookStore is the PostgreSQL store for public.inbound_webhooks. It
// is immutable after construction and safe for concurrent use; construct one
// per request so UserID and WorkspaceID never leak across requests.
type InboundWebhookStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewInboundWebhookStore creates a per-request inbound webhook store.
func NewInboundWebhookStore(db *sql.DB, opts InboundWebhookStoreOptions) *InboundWebhookStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &InboundWebhookStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func scanInboundWebhook(row rowScanner) (*InboundWebhookRecord, error) {
	var (
		rec             InboundWebhookRecord
		workspaceID     sql.NullString
		name            sql.NullString
		topicID         sql.NullString
		instructions    sql.NullString
		verificationRaw []byte
		configRaw       []byte
		stateRaw        []byte
		connectorID     sql.NullString
		dedupeKey       sql.NullString
		nextMaintenance sql.NullTime
		lastDeliveryAt  sql.NullTime
		lastError       sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.UserID,
		&workspaceID,
		&rec.Kind,
		&name,
		&rec.Status,
		&rec.AgentID,
		&topicID,
		&instructions,
		&rec.HasSecret,
		&verificationRaw,
		&configRaw,
		&stateRaw,
		&connectorID,
		&dedupeKey,
		&nextMaintenance,
		&rec.MaintenanceFailures,
		&lastDeliveryAt,
		&lastError,
		&rec.WakeCount,
		&rec.WakeWindowStartedAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Name = nullableString(name)
	rec.TopicID = nullableString(topicID)
	rec.Instructions = nullableString(instructions)
	rec.ConnectorID = nullableString(connectorID)
	rec.DedupeKey = nullableString(dedupeKey)
	rec.NextMaintenanceAt = nullableTime(nextMaintenance)
	rec.LastDeliveryAt = nullableTime(lastDeliveryAt)
	rec.LastError = nullableString(lastError)

	verification, err := decodeJSONObject(verificationRaw)
	if err != nil {
		return nil, err
	}
	rec.Verification = verification
	config, err := decodeJSONObject(configRaw)
	if err != nil {
		return nil, err
	}
	rec.Config = config
	state, err := decodeJSONObject(stateRaw)
	if err != nil {
		return nil, err
	}
	rec.State = state
	return &rec, nil
}

func (s *InboundWebhookStore) scopeConditions(b *queryBuilder) []string {
	if s.workspaceID == "" {
		return []string{fmt.Sprintf(
			"user_id = %s AND workspace_id IS NULL", b.add(s.userID))}
	}
	return []string{fmt.Sprintf("workspace_id = %s", b.add(s.workspaceID))}
}

func (s *InboundWebhookStore) agentInScopeSQL(b *queryBuilder, agentID string) string {
	conditions := []string{"id = " + b.add(agentID), "is_deleted IS NOT TRUE"}
	if s.workspaceID == "" {
		conditions = append(conditions,
			"user_id = "+b.add(s.userID),
			"workspace_id IS NULL",
		)
		return strings.Join(conditions, " AND ")
	}
	conditions = append(conditions,
		"workspace_id = "+b.add(s.workspaceID),
		fmt.Sprintf(
			"(visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = %s))",
			b.add(s.userID),
		),
	)
	return strings.Join(conditions, " AND ")
}

func (s *InboundWebhookStore) validateAgentInScope(
	ctx context.Context,
	q dbTX,
	op, agentID string,
) error {
	b := &queryBuilder{}
	query := "SELECT 1 FROM agents WHERE " + s.agentInScopeSQL(b, agentID)
	var found int
	err := q.QueryRowContext(ctx, query, b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "agent is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate agent reference", ctx, err)
	}
	return nil
}

func (s *InboundWebhookStore) validateTopicInScope(
	ctx context.Context,
	q dbTX,
	op, topicID, agentID, ownerUserID string,
) error {
	b := &queryBuilder{}
	conditions := []string{
		"id = " + b.add(topicID),
		"user_id = " + b.add(ownerUserID),
		"agent_id = " + b.add(agentID),
		"is_deleted IS NOT TRUE",
	}
	if s.workspaceID == "" {
		conditions = append(conditions, "workspace_id IS NULL")
	} else {
		conditions = append(conditions, "workspace_id = "+b.add(s.workspaceID))
	}
	query := "SELECT 1 FROM topics WHERE " + strings.Join(conditions, " AND ")
	var found int
	err := q.QueryRowContext(ctx, query, b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "topic is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate topic reference", ctx, err)
	}
	return nil
}

func (s *InboundWebhookStore) validateConnectorInScope(
	ctx context.Context,
	q dbTX,
	op, connectorID string,
) error {
	normalized, err := normalizeID(connectorID)
	if err != nil {
		return invalidInputError(op, "connector id must be a valid uuid")
	}
	b := &queryBuilder{}
	conditions := []string{"id = " + b.add(normalized) + "::uuid"}
	if s.workspaceID == "" {
		conditions = append(conditions,
			"user_id = "+b.add(s.userID),
			"workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			"workspace_id = "+b.add(s.workspaceID),
			fmt.Sprintf(
				"(visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = %s))",
				b.add(s.userID),
			),
		)
	}
	query := "SELECT 1 FROM user_connectors WHERE " + strings.Join(conditions, " AND ")
	var found int
	err = q.QueryRowContext(ctx, query, b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "connector is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate connector reference", ctx, err)
	}
	return nil
}

// Create inserts one inbound webhook row and returns its safe projection (the
// encrypted secret column is never selected).
func (s *InboundWebhookStore) Create(
	ctx context.Context,
	input CreateInboundWebhookInput,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create inbound webhook", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("create inbound webhook", "user id is required")
	}
	if strings.TrimSpace(input.AgentID) == "" || strings.TrimSpace(input.Kind) == "" ||
		strings.TrimSpace(input.Status) == "" {
		return nil, invalidInputError("create inbound webhook", "agent, kind and status are required")
	}
	if err := s.validateAgentInScope(ctx, s.db, "create inbound webhook", input.AgentID); err != nil {
		return nil, err
	}
	topicID := input.TopicID
	if topicID != nil && strings.TrimSpace(*topicID) == "" {
		topicID = nil
	}
	if topicID != nil {
		if err := s.validateTopicInScope(
			ctx, s.db, "create inbound webhook", *topicID, input.AgentID, s.userID,
		); err != nil {
			return nil, err
		}
	}
	connectorID := input.ConnectorID
	if connectorID != nil && strings.TrimSpace(*connectorID) == "" {
		connectorID = nil
	}
	if connectorID != nil {
		if err := s.validateConnectorInScope(
			ctx, s.db, "create inbound webhook", *connectorID,
		); err != nil {
			return nil, err
		}
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	verificationArg, err := encodeJSONObjectArg(orEmptyObject(input.Verification))
	if err != nil {
		return nil, invalidInputError("create inbound webhook", err.Error())
	}
	configArg, err := encodeJSONObjectArg(orEmptyObject(input.Config))
	if err != nil {
		return nil, invalidInputError("create inbound webhook", err.Error())
	}
	stateArg, err := encodeJSONObjectArg(orEmptyObject(input.State))
	if err != nil {
		return nil, invalidInputError("create inbound webhook", err.Error())
	}
	now := s.now()

	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO inbound_webhooks (
			user_id, workspace_id, kind, name, status, agent_id, topic_id,
			instructions, secret, verification, config, state, connector_id,
			dedupe_key, next_maintenance_at, maintenance_failures, last_delivery_at,
			last_error, wake_count, wake_window_started_at, accessed_at, created_at,
			updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11::jsonb,
			$12::jsonb, $13, $14, $15, 0, NULL, NULL, 0, $16, $16, $16, $16
		)
		RETURNING %s`, inboundWebhookColumns),
		s.userID,
		workspaceArg,
		input.Kind,
		nullableStringArg(input.Name),
		input.Status,
		input.AgentID,
		nullableStringArg(topicID),
		nullableStringArg(input.Instructions),
		nullableStringArg(input.SecretCiphertext),
		verificationArg,
		configArg,
		stateArg,
		nullableStringArg(connectorID),
		nullableStringArg(input.DedupeKey),
		nullableTimeArg(input.NextMaintenanceAt),
		now,
	))
	if err != nil {
		return nil, mapDBError("create inbound webhook", ctx, err)
	}
	return rec, nil
}

func orEmptyObject(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

// Query lists scoped webhooks newest first. Pending and deleting rows are
// hidden unless params.IncludeHidden is set.
func (s *InboundWebhookStore) Query(
	ctx context.Context,
	params QueryInboundWebhooksParams,
) ([]*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("query inbound webhooks", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	if strings.TrimSpace(params.Kind) != "" {
		conditions = append(conditions, "kind = "+b.add(params.Kind))
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions, "agent_id = "+b.add(*params.AgentID))
	}
	if params.ConnectorID != nil && strings.TrimSpace(*params.ConnectorID) != "" {
		normalized, err := normalizeID(*params.ConnectorID)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, "connector_id = "+b.add(normalized)+"::uuid")
	}
	if params.TopicID != nil && strings.TrimSpace(*params.TopicID) != "" {
		conditions = append(conditions, "topic_id = "+b.add(*params.TopicID))
	}
	if !params.IncludeHidden {
		conditions = append(conditions, `status IN ('active', 'error', 'terminated', 'paused')`)
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM inbound_webhooks
		WHERE %s
		ORDER BY created_at DESC, id ASC`,
		inboundWebhookColumns, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("query inbound webhooks", ctx, err)
	}
	defer rows.Close()
	items := make([]*InboundWebhookRecord, 0)
	for rows.Next() {
		rec, err := scanInboundWebhook(rows)
		if err != nil {
			return nil, mapDBError("query inbound webhooks", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("query inbound webhooks", ctx, err)
	}
	return items, nil
}

// FindByID returns one scoped webhook by id without its secret, or
// ErrNotFound.
func (s *InboundWebhookStore) FindByID(
	ctx context.Context,
	id string,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find inbound webhook", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM inbound_webhooks WHERE %s LIMIT 1`,
		inboundWebhookColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("find inbound webhook", ctx, err)
	}
	return rec, nil
}

// Update applies a partial patch to one scoped webhook.
func (s *InboundWebhookStore) Update(
	ctx context.Context,
	id string,
	update InboundWebhookUpdate,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update inbound webhook", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 6)
	if update.Name.Set {
		sets = append(sets, "name = "+b.add(nullableStringArg(update.Name.Value)))
	}
	if update.Instructions.Set {
		sets = append(sets, "instructions = "+b.add(nullableStringArg(update.Instructions.Value)))
	}
	if update.Status.Set {
		sets = append(sets, "status = "+b.add(update.Status.Value))
	}
	if update.Config.Set {
		if update.Config.Value == nil {
			return nil, invalidInputError("update inbound webhook", "config must be an object")
		}
		raw, err := encodeJSONObjectArg(update.Config.Value)
		if err != nil {
			return nil, invalidInputError("update inbound webhook", err.Error())
		}
		sets = append(sets, "config = "+b.add(raw)+"::jsonb")
	}
	if update.TopicID.Set {
		if update.TopicID.Value != nil && strings.TrimSpace(*update.TopicID.Value) != "" {
			var agentID, ownerUserID string
			lookup := &queryBuilder{}
			lookupConditions := s.scopeConditions(lookup)
			lookupConditions = append(lookupConditions, "id = "+lookup.add(normalized)+"::uuid")
			err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
				SELECT agent_id, user_id FROM inbound_webhooks WHERE %s LIMIT 1`,
				strings.Join(lookupConditions, " AND ")),
				lookup.args...,
			).Scan(&agentID, &ownerUserID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			if err != nil {
				return nil, mapDBError("validate inbound webhook topic reference", ctx, err)
			}
			if err := s.validateTopicInScope(
				ctx, s.db, "update inbound webhook", strings.TrimSpace(*update.TopicID.Value), agentID, ownerUserID,
			); err != nil {
				return nil, err
			}
		}
		sets = append(sets, "topic_id = "+b.add(nullableStringArg(update.TopicID.Value)))
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))

	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE inbound_webhooks SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), inboundWebhookColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update inbound webhook", ctx, err)
	}
	return rec, nil
}

// Delete hard-deletes one scoped webhook.
func (s *InboundWebhookStore) Delete(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("delete inbound webhook", ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM inbound_webhooks WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return mapDBError("delete inbound webhook", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError("delete inbound webhook", ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// RotateSecret replaces the encrypted secret of one scoped, non-deleting
// webhook and returns the updated safe projection.
func (s *InboundWebhookStore) RotateSecret(
	ctx context.Context,
	id, ciphertext string,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("rotate inbound webhook secret", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	secretArg := b.add(ciphertext)
	updatedAtArg := b.add(s.now())
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"id = "+b.add(normalized)+"::uuid",
		"status <> 'deleting'",
	)
	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE inbound_webhooks SET secret = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		secretArg, updatedAtArg, strings.Join(conditions, " AND "), inboundWebhookColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("rotate inbound webhook secret", ctx, err)
	}
	return rec, nil
}

// GetSecretCiphertext returns the encrypted secret blob for one scoped
// webhook. It is the only reader of the column and must never be called by API
// projections.
func (s *InboundWebhookStore) GetSecretCiphertext(
	ctx context.Context,
	id string,
) (string, bool, error) {
	if s == nil || s.db == nil {
		return "", false, ErrNilDB
	}
	if err := contextError("get inbound webhook secret", ctx); err != nil {
		return "", false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return "", false, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	var ciphertext sql.NullString
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT secret FROM inbound_webhooks WHERE %s LIMIT 1`,
		strings.Join(conditions, " AND ")),
		b.args...,
	).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, mapDBError("get inbound webhook secret", ctx, err)
	}
	if !ciphertext.Valid || ciphertext.String == "" {
		return "", false, nil
	}
	return ciphertext.String, true, nil
}
