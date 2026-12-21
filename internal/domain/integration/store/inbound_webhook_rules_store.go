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

// InboundWebhookLimits configures the create quotas enforced by
// CreateWithLimits. Zero fields fall back to the baseline defaults
// (perMember=50, topic=10, user=50).
type InboundWebhookLimits struct {
	PerMember int
	Topic     int
	User      int
}

// DefaultInboundWebhookLimits mirrors InboundWebhookModel.createWithLimits.
var DefaultInboundWebhookLimits = InboundWebhookLimits{PerMember: 50, Topic: 10, User: 50}

func (l InboundWebhookLimits) withDefaults() InboundWebhookLimits {
	if l.PerMember <= 0 {
		l.PerMember = core.DefaultWebhookCreateLimitPerMember
	}
	if l.Topic <= 0 {
		l.Topic = core.DefaultWebhookCreateLimitTopic
	}
	if l.User <= 0 {
		l.User = core.DefaultWebhookCreateLimitUser
	}
	return l
}

type normalizedInboundWebhookData struct {
	Config       map[string]any
	State        map[string]any
	Verification map[string]any
}

func normalizeCreateInboundWebhookInput(
	input CreateInboundWebhookInput,
) (CreateInboundWebhookInput, normalizedInboundWebhookData, error) {
	if strings.TrimSpace(input.AgentID) == "" || strings.TrimSpace(input.Kind) == "" ||
		strings.TrimSpace(input.Status) == "" {
		return input, normalizedInboundWebhookData{},
			invalidInputError("create inbound webhook", "agent, kind and status are required")
	}
	input.Kind = strings.TrimSpace(input.Kind)
	input.Status = strings.TrimSpace(input.Status)
	if !core.IsValidWebhookKind(input.Kind) {
		return input, normalizedInboundWebhookData{},
			invalidInputError("create inbound webhook", "kind must be generic or mcp_events")
	}
	if !core.IsValidWebhookStatus(input.Status) {
		return input, normalizedInboundWebhookData{},
			invalidInputError("create inbound webhook", "status must be a known webhook status")
	}
	if input.TopicID != nil && strings.TrimSpace(*input.TopicID) == "" {
		input.TopicID = nil
	}
	if input.ConnectorID != nil && strings.TrimSpace(*input.ConnectorID) == "" {
		input.ConnectorID = nil
	}
	data, err := core.NormalizeWebhookData(input.Kind, input.Config, input.State, input.Verification)
	if err != nil {
		return input, normalizedInboundWebhookData{},
			invalidInputError("create inbound webhook", err.Error())
	}
	return input, normalizedInboundWebhookData{
		Config:       data.Config,
		State:        data.State,
		Verification: data.Verification,
	}, nil
}

func prepareWebhookConfigPatch(config map[string]any) ([]string, string, error) {
	kinds, normalized, err := core.ParseWebhookConfigForKinds(config)
	if err != nil {
		return nil, "", invalidInputError("update inbound webhook", err.Error())
	}
	raw, err := encodeJSONObjectArg(normalized)
	if err != nil {
		return nil, "", invalidInputError("update inbound webhook", err.Error())
	}
	return kinds, raw.(string), nil
}

func (s *InboundWebhookStore) createWithExecutor(
	ctx context.Context,
	q dbTX,
	input CreateInboundWebhookInput,
	data normalizedInboundWebhookData,
) (*InboundWebhookRecord, error) {
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	verificationArg, err := encodeJSONObjectArg(data.Verification)
	if err != nil {
		return nil, invalidInputError("create inbound webhook", err.Error())
	}
	configArg, err := encodeJSONObjectArg(data.Config)
	if err != nil {
		return nil, invalidInputError("create inbound webhook", err.Error())
	}
	stateArg, err := encodeJSONObjectArg(data.State)
	if err != nil {
		return nil, invalidInputError("create inbound webhook", err.Error())
	}
	now := s.now()
	rec, err := scanInboundWebhook(q.QueryRowContext(ctx, fmt.Sprintf(`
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
		nullableStringArg(input.TopicID),
		nullableStringArg(input.Instructions),
		nullableStringArg(input.SecretCiphertext),
		verificationArg,
		configArg,
		stateArg,
		nullableStringArg(input.ConnectorID),
		nullableStringArg(input.DedupeKey),
		nullableTimeArg(input.NextMaintenanceAt),
		now,
	))
	if err != nil {
		return nil, mapDBError("create inbound webhook", ctx, err)
	}
	return rec, nil
}

func (s *InboundWebhookStore) validateCreateReferences(
	ctx context.Context,
	q dbTX,
	op string,
	input CreateInboundWebhookInput,
) error {
	if err := s.validateAgentInScope(ctx, q, op, input.AgentID); err != nil {
		return err
	}
	if input.TopicID != nil {
		if err := s.validateTopicInScope(ctx, q, op, *input.TopicID, input.AgentID, s.userID); err != nil {
			return err
		}
	}
	if input.ConnectorID != nil {
		if err := s.validateConnectorInScope(ctx, q, op, *input.ConnectorID); err != nil {
			return err
		}
	}
	return nil
}

func (s *InboundWebhookStore) createValidated(
	ctx context.Context,
	input CreateInboundWebhookInput,
) (CreateInboundWebhookInput, normalizedInboundWebhookData, error) {
	if s == nil || s.db == nil {
		return input, normalizedInboundWebhookData{}, ErrNilDB
	}
	if err := contextError("create inbound webhook", ctx); err != nil {
		return input, normalizedInboundWebhookData{}, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return input, normalizedInboundWebhookData{},
			invalidInputError("create inbound webhook", "user id is required")
	}
	return normalizeCreateInboundWebhookInput(input)
}

// CreateWithLimits inserts one inbound webhook under the baseline creation
// quotas: parent rows are locked to serialize concurrent creates, all kinds
// and lifecycle states count, and generic webhooks get a per-agent unique
// identifier settled under the same locks.
func (s *InboundWebhookStore) CreateWithLimits(
	ctx context.Context,
	input CreateInboundWebhookInput,
	limits InboundWebhookLimits,
) (*InboundWebhookRecord, error) {
	normalizedInput, data, err := s.createValidated(ctx, input)
	if err != nil {
		return nil, err
	}
	limits = limits.withDefaults()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create inbound webhook transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.validateCreateReferences(ctx, tx, "create inbound webhook", normalizedInput); err != nil {
		return nil, err
	}

	if err := lockWebhookQuotaParent(ctx, tx, "SELECT 1 FROM users WHERE id = $1 FOR UPDATE", s.userID); err != nil {
		return nil, mapDBError("lock webhook creator", ctx, err)
	}
	if s.workspaceID != "" {
		if err := lockWebhookQuotaParent(ctx, tx, "SELECT 1 FROM workspaces WHERE id = $1 FOR UPDATE", s.workspaceID); err != nil {
			return nil, mapDBError("lock webhook workspace", ctx, err)
		}
		workspaceCount, err := countWebhookRows(ctx, tx,
			"SELECT count(*) FROM inbound_webhooks WHERE workspace_id = $1", s.workspaceID)
		if err != nil {
			return nil, mapDBError("count workspace webhooks", ctx, err)
		}
		members, err := activeWorkspaceMemberCount(ctx, tx, s.workspaceID)
		if err != nil {
			return nil, mapDBError("count workspace members", ctx, err)
		}
		if members < 1 {
			members = 1
		}
		if workspaceCount >= limits.PerMember*members {
			return nil, fmt.Errorf("integration/store: create inbound webhook: %w", ErrWebhookLimitWorkspace)
		}
	}
	if normalizedInput.TopicID != nil {
		if err := lockWebhookQuotaParent(ctx, tx,
			"SELECT 1 FROM topics WHERE id = $1 FOR UPDATE", *normalizedInput.TopicID); err != nil {
			return nil, mapDBError("lock webhook topic", ctx, err)
		}
	}

	b := &queryBuilder{}
	conditions := []string{
		"user_id = " + b.add(s.userID),
	}
	if s.workspaceID != "" {
		conditions = append(conditions, "workspace_id = "+b.add(s.workspaceID))
	} else {
		conditions = append(conditions, "workspace_id IS NULL")
	}
	userCount, err := countWebhookRows(ctx, tx,
		"SELECT count(*) FROM inbound_webhooks WHERE "+strings.Join(conditions, " AND "), b.args...)
	if err != nil {
		return nil, mapDBError("count creator webhooks", ctx, err)
	}
	if userCount >= limits.User {
		return nil, fmt.Errorf("integration/store: create inbound webhook: %w", ErrWebhookLimitUser)
	}
	if normalizedInput.TopicID != nil {
		topicCount, err := countWebhookRows(ctx, tx,
			"SELECT count(*) FROM inbound_webhooks WHERE topic_id = $1", *normalizedInput.TopicID)
		if err != nil {
			return nil, mapDBError("count topic webhooks", ctx, err)
		}
		if topicCount >= limits.Topic {
			return nil, fmt.Errorf("integration/store: create inbound webhook: %w", ErrWebhookLimitTopic)
		}
	}

	if normalizedInput.Kind == core.WebhookKindGeneric {
		finalized, err := s.finalizeGenericIdentifier(ctx, tx, normalizedInput, data.Config)
		if err != nil {
			return nil, err
		}
		data.Config = finalized
	}

	rec, err := s.createWithExecutor(ctx, tx, normalizedInput, data)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create inbound webhook", ctx, err)
	}
	return rec, nil
}

func lockWebhookQuotaParent(ctx context.Context, tx *sql.Tx, query string, arg string) error {
	var locked int
	err := tx.QueryRowContext(ctx, query, arg).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func countWebhookRows(ctx context.Context, q dbTX, query string, args ...any) (int, error) {
	var count int
	if err := q.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func activeWorkspaceMemberCount(ctx context.Context, q dbTX, workspaceID string) (int, error) {
	return countWebhookRows(ctx, q, `
		SELECT count(*) FROM workspace_members
		WHERE workspace_id = $1 AND deleted_at IS NULL`, workspaceID)
}

func (s *InboundWebhookStore) finalizeGenericIdentifier(
	ctx context.Context,
	tx *sql.Tx,
	input CreateInboundWebhookInput,
	config map[string]any,
) (map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, config FROM inbound_webhooks
		WHERE agent_id = $1 AND kind = 'generic'`, input.AgentID)
	if err != nil {
		return nil, mapDBError("list generic webhook identifiers", ctx, err)
	}
	taken := make(map[string]struct{})
	for rows.Next() {
		var (
			id     string
			rawCfg []byte
		)
		if err := rows.Scan(&id, &rawCfg); err != nil {
			rows.Close()
			return nil, mapDBError("scan generic webhook identifier", ctx, err)
		}
		existing, err := decodeJSONObject(rawCfg)
		if err != nil {
			rows.Close()
			return nil, mapDBError("decode generic webhook config", ctx, err)
		}
		taken[core.GenericWebhookIdentifierOf(existing, id)] = struct{}{}
	}
	if err := rows.Close(); err != nil {
		return nil, mapDBError("close generic webhook identifiers", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate generic webhook identifiers", ctx, err)
	}
	base, _ := config["identifier"].(string)
	if base == "" {
		base = core.GenericWebhookIdentifierFromName(input.Name)
	}
	unique := core.UniqueGenericWebhookIdentifier(base, taken)
	finalized := core.CloneWebhookMap(config)
	finalized["identifier"] = unique
	return finalized, nil
}

// ValidateTopicReference validates that a generic webhook's pinned reuse topic
// still belongs to the webhook's agent and owner inside the store scope.
func (s *InboundWebhookStore) ValidateTopicReference(
	ctx context.Context,
	agentID, ownerUserID, topicID string,
) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("validate webhook pinned topic", ctx); err != nil {
		return err
	}
	return s.validateTopicInScope(ctx, s.db, "validate webhook pinned topic",
		strings.TrimSpace(topicID), agentID, ownerUserID)
}

// ValidateChannelDelivery checks a delivery target against the frozen
// channels/channel_members/channel_threads schema. The channel must be live and
// active in the row's personal/workspace scope, the creator must be an active
// user member, the agent an active unmuted agent member (or the channel's bound
// direct agent), and an optional thread must be live and active in that
// channel. Failures map to ErrWebhookChannelUnavailable without leaking
// whether a foreign row exists.
func (s *InboundWebhookStore) ValidateChannelDelivery(
	ctx context.Context,
	agentID, channelID string,
	threadID *string,
) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("validate webhook channel delivery", ctx); err != nil {
		return err
	}
	channelID = strings.TrimSpace(channelID)
	agentID = strings.TrimSpace(agentID)
	if channelID == "" || agentID == "" {
		return fmt.Errorf("channel or agent is empty: %w", ErrWebhookChannelUnavailable)
	}
	var (
		workspaceID sql.NullString
		status      string
		isDeleted   sql.NullBool
		channelAcct sql.NullString
	)
	scopeClause := "workspace_id IS NULL"
	args := []any{channelID}
	if s.workspaceID != "" {
		scopeClause = "workspace_id = $2"
		args = append(args, s.workspaceID)
	}
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT workspace_id, status, is_deleted, agent_id
		FROM channels
		WHERE id = $1 AND %s
		LIMIT 1`, scopeClause), args...).Scan(&workspaceID, &status, &isDeleted, &channelAcct)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("channel missing or outside scope: %w", ErrWebhookChannelUnavailable)
	}
	if err != nil {
		return mapDBError("validate webhook channel", ctx, err)
	}
	if isDeleted.Valid && isDeleted.Bool {
		return fmt.Errorf("channel deleted: %w", ErrWebhookChannelUnavailable)
	}
	if status != "active" {
		return fmt.Errorf("channel not active: %w", ErrWebhookChannelUnavailable)
	}
	var memberFound int
	err = s.db.QueryRowContext(ctx, `
		SELECT 1 FROM channel_members
		WHERE channel_id = $1 AND actor_type = 'user' AND user_id = $2 AND status = 'active'
		LIMIT 1`, channelID, s.userID).Scan(&memberFound)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("creator not a channel member: %w", ErrWebhookChannelUnavailable)
	}
	if err != nil {
		return mapDBError("validate webhook channel user member", ctx, err)
	}

	var (
		agentStatus string
		agentConfig []byte
	)
	err = s.db.QueryRowContext(ctx, `
		SELECT status, config FROM channel_members
		WHERE channel_id = $1 AND actor_type = 'agent' AND agent_id = $2
		ORDER BY created_at ASC LIMIT 1`, channelID, agentID).Scan(&agentStatus, &agentConfig)
	if errors.Is(err, sql.ErrNoRows) {
		if !channelAcct.Valid || channelAcct.String != agentID {
			return fmt.Errorf("agent not a channel member: %w", ErrWebhookChannelUnavailable)
		}
	} else if err != nil {
		return mapDBError("validate webhook channel agent member", ctx, err)
	} else {
		if agentStatus != "active" {
			return fmt.Errorf("agent membership not active: %w", ErrWebhookChannelUnavailable)
		}
		if len(agentConfig) > 0 {
			var config map[string]any
			if decodeErr := json.Unmarshal(agentConfig, &config); decodeErr == nil {
				if muted, ok := config["muted"].(bool); ok && muted {
					return fmt.Errorf("agent muted in channel: %w", ErrWebhookChannelUnavailable)
				}
			}
		}
	}

	if threadID != nil {
		trimmedThread := strings.TrimSpace(*threadID)
		if trimmedThread == "" {
			return fmt.Errorf("thread id is empty: %w", ErrWebhookChannelUnavailable)
		}
		var (
			threadStatus    string
			threadIsDeleted sql.NullBool
		)
		err = s.db.QueryRowContext(ctx, `
			SELECT status, is_deleted FROM channel_threads
			WHERE id = $1 AND channel_id = $2
			LIMIT 1`, trimmedThread, channelID).Scan(&threadStatus, &threadIsDeleted)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("thread missing: %w", ErrWebhookChannelUnavailable)
		}
		if err != nil {
			return mapDBError("validate webhook channel thread", ctx, err)
		}
		if threadIsDeleted.Valid && threadIsDeleted.Bool {
			return fmt.Errorf("thread deleted: %w", ErrWebhookChannelUnavailable)
		}
		if threadStatus != "active" {
			return fmt.Errorf("thread not active: %w", ErrWebhookChannelUnavailable)
		}
	}
	return nil
}

// InboundWebhookStateExpectation is one compare-and-set condition for
// MergeStateIf. Absent compares the JSON key as SQL NULL; otherwise Value is
// compared as JSONB (nil means explicit JSON null).
type InboundWebhookStateExpectation struct {
	Key    string
	Absent bool
	Value  any
}

// MergeState merges patch keys into the row's state (JSONB ||) for kinds whose
// state schema accepts the patch, mirroring InboundWebhookModel.mergeState.
func (s *InboundWebhookStore) MergeState(
	ctx context.Context,
	id string,
	patch map[string]any,
) (*InboundWebhookRecord, error) {
	return s.MergeStateIf(ctx, id, patch, nil)
}

// MergeStateIf merges patch keys only when every expectation currently holds,
// scoped to the caller's personal/workspace boundary. It returns (nil, nil)
// when the row is missing/out of scope, the kind does not accept the patch, or
// a comparison failed. Unknown/invalid state payloads return ErrInvalidInput.
func (s *InboundWebhookStore) MergeStateIf(
	ctx context.Context,
	id string,
	patch map[string]any,
	expected []InboundWebhookStateExpectation,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("merge inbound webhook state", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	patchKinds, normalizedPatch, err := core.ParseWebhookStateForKinds(patch)
	if err != nil {
		return nil, invalidInputError("merge inbound webhook state", err.Error())
	}
	kinds := patchKinds
	normalizedExpected := map[string]any(nil)
	if len(expected) > 0 {
		expectedKinds, normalizedValues, err := normalizeStateExpectationsForKinds(expected)
		if err != nil {
			return nil, err
		}
		normalizedExpected = normalizedValues
		kinds = intersectWebhookKinds(kinds, expectedKinds)
		if len(kinds) == 0 {
			return nil, nil
		}
	}
	patchArg, err := encodeJSONObjectArg(normalizedPatch)
	if err != nil {
		return nil, invalidInputError("merge inbound webhook state", err.Error())
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalizedID)+"::uuid")
	kindPlaceholders := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		kindPlaceholders = append(kindPlaceholders, b.add(kind))
	}
	conditions = append(conditions, "kind IN ("+strings.Join(kindPlaceholders, ", ")+")")
	for _, expectation := range expected {
		key := strings.TrimSpace(expectation.Key)
		keyExpr := b.add(key)
		if expectation.Absent {
			conditions = append(conditions,
				"(state -> "+keyExpr+"::text) IS NOT DISTINCT FROM NULL")
			continue
		}
		value := expectation.Value
		if normalized, ok := normalizedExpected[key]; ok {
			value = normalized
		}
		raw, marshalErr := json.Marshal(value)
		if marshalErr != nil {
			return nil, invalidInputError("merge inbound webhook state", "invalid expected state value")
		}
		conditions = append(conditions,
			"(state -> "+keyExpr+"::text) IS NOT DISTINCT FROM "+b.add(string(raw))+"::jsonb")
	}
	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE inbound_webhooks
		SET state = state || %s::jsonb
		WHERE %s
		RETURNING %s`,
		b.add(patchArg), strings.Join(conditions, " AND "), inboundWebhookColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("merge inbound webhook state", ctx, err)
	}
	return rec, nil
}

func normalizeStateExpectationsForKinds(
	expected []InboundWebhookStateExpectation,
) ([]string, map[string]any, error) {
	kinds := []string{core.WebhookKindMCPEvents, core.WebhookKindGeneric}
	normalizedExpected := make(map[string]any, len(expected))
	seen := make(map[string]struct{}, len(expected))
	for _, expectation := range expected {
		key := strings.TrimSpace(expectation.Key)
		if key == "" {
			return nil, nil, invalidInputError("merge inbound webhook state", "expected state key is required")
		}
		if _, duplicate := seen[key]; duplicate {
			return nil, nil, invalidInputError("merge inbound webhook state", "duplicate expected state key")
		}
		seen[key] = struct{}{}
		accepted := make([]string, 0, 2)
		var normalizedValue any
		for _, kind := range []string{core.WebhookKindMCPEvents, core.WebhookKindGeneric} {
			if expectation.Absent {
				if core.IsWebhookStateKeyAllowed(kind, key) {
					accepted = append(accepted, kind)
				}
				continue
			}
			value, err := core.NormalizeWebhookStateField(kind, key, expectation.Value)
			if err == nil {
				accepted = append(accepted, kind)
				if normalizedValue == nil {
					normalizedValue = value
				}
			}
		}
		if len(accepted) == 0 {
			return nil, nil, invalidInputError("merge inbound webhook state", "invalid expected state field")
		}
		kinds = intersectWebhookKinds(kinds, accepted)
		if len(kinds) == 0 {
			return nil, nil, invalidInputError("merge inbound webhook state", "invalid expected state field")
		}
		if !expectation.Absent {
			normalizedExpected[key] = normalizedValue
		}
	}
	return kinds, normalizedExpected, nil
}

func intersectWebhookKinds(left, right []string) []string {
	if len(right) == 0 {
		return left
	}
	set := make(map[string]struct{}, len(right))
	for _, kind := range right {
		set[kind] = struct{}{}
	}
	result := make([]string, 0, len(left))
	for _, kind := range left {
		if _, ok := set[kind]; ok {
			result = append(result, kind)
		}
	}
	return result
}

// ReserveWake atomically reserves one run in the webhook's window, resetting
// the window once it expires (baseline reserveWake). It returns (nil, nil)
// when the quota is exhausted or the row is outside scope.
func (s *InboundWebhookStore) ReserveWake(
	ctx context.Context,
	id string,
	limit int,
	window time.Duration,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("reserve inbound webhook wake", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || window <= 0 {
		return nil, invalidInputError("reserve inbound webhook wake", "limit and window must be positive")
	}
	now := s.now()
	cutoff := now.Add(-window)
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalizedID)+"::uuid")
	cutoffArg := b.add(cutoff)
	nowArg := b.add(now)
	limitArg := b.add(limit)
	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE inbound_webhooks
		SET wake_count = CASE WHEN wake_window_started_at <= %s THEN 1 ELSE wake_count + 1 END,
			wake_window_started_at = CASE WHEN wake_window_started_at <= %s THEN %s ELSE wake_window_started_at END
		WHERE %s AND (wake_window_started_at <= %s OR wake_count < %s)
		RETURNING %s`,
		cutoffArg, cutoffArg, nowArg, strings.Join(conditions, " AND "), cutoffArg, limitArg,
		inboundWebhookColumns), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("reserve inbound webhook wake", ctx, err)
	}
	return rec, nil
}

// ReleaseWake returns one reservation when execution never started, fenced by
// the exact window it counted in (baseline releaseWake). It never goes below
// zero and returns (nil, nil) when no matching row exists.
func (s *InboundWebhookStore) ReleaseWake(
	ctx context.Context,
	id, window string,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("release inbound webhook wake", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(window) == "" {
		return nil, invalidInputError("release inbound webhook wake", "wake window is required")
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalizedID)+"::uuid")
	conditions = append(conditions, "wake_window_started_at = "+b.add(window)+"::timestamptz")
	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE inbound_webhooks
		SET wake_count = GREATEST(0, wake_count - 1)
		WHERE %s
		RETURNING %s`,
		strings.Join(conditions, " AND "), inboundWebhookColumns), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("release inbound webhook wake", ctx, err)
	}
	return rec, nil
}
