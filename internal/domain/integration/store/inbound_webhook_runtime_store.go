package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

var (
	webhookDeliveryErrorValues = []string{
		"connection_refused", "timeout", "tls_error", "http_4xx", "http_5xx",
		"challenge_failed", "delivery_suspended",
	}
	webhookRunErrorValues = []string{"wake_cap", "insufficient_budget"}
)

func webhookKindInList(kinds []string, kind string) bool {
	for _, candidate := range kinds {
		if candidate == kind {
			return true
		}
	}
	return false
}

// Update applies a partial patch to one scoped webhook.
func (s *InboundWebhookStore) Update(
	ctx context.Context,
	id string,
	update InboundWebhookUpdate,
) (*InboundWebhookRecord, error) {
	return s.updateWithExpected(ctx, id, update, nil, false)
}

// UpdateWithExpectedConfig applies a partial patch with a config
// compare-and-set expectation. A visible row whose config differs returns
// ErrWebhookConfigConflict; a missing/out-of-scope/bad-kind row returns
// ErrNotFound.
func (s *InboundWebhookStore) UpdateWithExpectedConfig(
	ctx context.Context,
	id string,
	update InboundWebhookUpdate,
	expected map[string]any,
) (*InboundWebhookRecord, error) {
	return s.updateWithExpected(ctx, id, update, &expected, true)
}

// InboundWebhookMaintenanceUpdate is the partial maintenance/runtime status
// patch accepted by UpdateIfStatus. Nil/absent fields stay unchanged.
type InboundWebhookMaintenanceUpdate struct {
	Name                *string
	Instructions        *string
	Status              *string
	NextMaintenanceAt   *time.Time
	MaintenanceFailures *int64
	LastDeliveryAt      *time.Time
	LastError           *string
	StatePatch          map[string]any
}

// UpdateIfStatus applies a status-guarded runtime update mirroring
// InboundWebhookModel.updateIfStatus: only rows currently in one of statuses
// are updated, optional state is merged with JSONB || limited to kinds that
// accept it, and missing/non-matching rows return ErrNotFound.
func (s *InboundWebhookStore) UpdateIfStatus(
	ctx context.Context,
	id string,
	update InboundWebhookMaintenanceUpdate,
	statuses []string,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update inbound webhook status", ctx); err != nil {
		return nil, err
	}
	if len(statuses) == 0 {
		return nil, invalidInputError("update inbound webhook status", "at least one status is required")
	}
	normalizedStatuses := make([]string, 0, len(statuses))
	for _, status := range statuses {
		status = strings.TrimSpace(status)
		if !core.IsValidWebhookStatus(status) {
			return nil, invalidInputError("update inbound webhook status", "invalid allowed status")
		}
		normalizedStatuses = append(normalizedStatuses, status)
	}
	normalizedID, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 8)
	if update.Name != nil {
		if err := core.ValidateWebhookName(update.Name); err != nil {
			return nil, invalidInputError("update inbound webhook status", err.Error())
		}
		sets = append(sets, "name = "+b.add(nullableStringArg(update.Name)))
	}
	if update.Instructions != nil {
		if err := core.ValidateWebhookInstructions(update.Instructions); err != nil {
			return nil, invalidInputError("update inbound webhook status", err.Error())
		}
		sets = append(sets, "instructions = "+b.add(nullableStringArg(update.Instructions)))
	}
	if update.Status != nil {
		if !core.IsValidWebhookStatus(*update.Status) {
			return nil, invalidInputError("update inbound webhook status", "invalid status")
		}
		sets = append(sets, "status = "+b.add(*update.Status))
	}
	if update.NextMaintenanceAt != nil {
		sets = append(sets, "next_maintenance_at = "+b.add(*update.NextMaintenanceAt))
	}
	if update.MaintenanceFailures != nil {
		if *update.MaintenanceFailures < 0 {
			return nil, invalidInputError("update inbound webhook status", "maintenance failures must be non-negative")
		}
		sets = append(sets, "maintenance_failures = "+b.add(*update.MaintenanceFailures))
	}
	if update.LastDeliveryAt != nil {
		sets = append(sets, "last_delivery_at = "+b.add(*update.LastDeliveryAt))
	}
	if update.LastError != nil {
		if *update.LastError != "" && !core.IsValidInboundWebhookError(*update.LastError) {
			return nil, invalidInputError("update inbound webhook status", "invalid last error")
		}
		if *update.LastError == "" {
			sets = append(sets, "last_error = NULL")
		} else {
			sets = append(sets, "last_error = "+b.add(*update.LastError))
		}
	}
	var stateKinds []string
	if update.StatePatch != nil && len(update.StatePatch) > 0 {
		kinds, normalized, parseErr := core.ParseWebhookStateForKinds(update.StatePatch)
		if parseErr != nil {
			return nil, invalidInputError("update inbound webhook status", parseErr.Error())
		}
		raw, encodeErr := encodeJSONObjectArg(normalized)
		if encodeErr != nil {
			return nil, invalidInputError("update inbound webhook status", encodeErr.Error())
		}
		stateKinds = kinds
		sets = append(sets, "state = state || "+b.add(raw)+"::jsonb")
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))

	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalizedID)+"::uuid")
	statusPlaceholders := make([]string, 0, len(normalizedStatuses))
	for _, status := range normalizedStatuses {
		statusPlaceholders = append(statusPlaceholders, b.add(status))
	}
	conditions = append(conditions, "status IN ("+strings.Join(statusPlaceholders, ", ")+")")
	if len(stateKinds) > 0 {
		kindPlaceholders := make([]string, 0, len(stateKinds))
		for _, kind := range stateKinds {
			kindPlaceholders = append(kindPlaceholders, b.add(kind))
		}
		conditions = append(conditions, "kind IN ("+strings.Join(kindPlaceholders, ", ")+")")
	}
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
		return nil, mapDBError("update inbound webhook status", ctx, err)
	}
	return rec, nil
}

// RecordDelivery records a real event delivery: non-event control envelopes
// are a no-op. A delivery-error status is recovered to active while clearing
// only delivery failures (auth/run errors survive), mirroring
// InboundWebhookModel.recordDelivery.
func (s *InboundWebhookStore) RecordDelivery(
	ctx context.Context,
	id string,
	isEvent bool,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("record inbound webhook delivery", ctx); err != nil {
		return nil, err
	}
	if !isEvent {
		return s.FindByID(ctx, id)
	}
	normalizedID, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	nowArg := b.add(s.now())
	errorPlaceholders := make([]string, 0, len(webhookDeliveryErrorValues))
	for _, value := range webhookDeliveryErrorValues {
		errorPlaceholders = append(errorPlaceholders, b.add(value))
	}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalizedID)+"::uuid")
	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE inbound_webhooks
		SET last_delivery_at = %s,
			status = CASE WHEN status = 'error' AND last_error IN (%s) THEN 'active' ELSE status END,
			last_error = CASE WHEN status = 'error' AND last_error IN (%s) THEN NULL ELSE last_error END,
			updated_at = %s
		WHERE %s
		RETURNING %s`,
		nowArg,
		strings.Join(errorPlaceholders, ", "),
		strings.Join(errorPlaceholders, ", "),
		nowArg,
		strings.Join(conditions, " AND "),
		inboundWebhookColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("record inbound webhook delivery", ctx, err)
	}
	return rec, nil
}

// RecordRunStarted records that a wake started a run, clearing only the run
// quota/credit errors (wake_cap/insufficient_budget).
func (s *InboundWebhookStore) RecordRunStarted(
	ctx context.Context,
	id string,
) (*InboundWebhookRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("record inbound webhook run started", ctx); err != nil {
		return nil, err
	}
	normalizedID, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	errorPlaceholders := make([]string, 0, len(webhookRunErrorValues))
	for _, value := range webhookRunErrorValues {
		errorPlaceholders = append(errorPlaceholders, b.add(value))
	}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalizedID)+"::uuid")
	conditions = append(conditions, "last_error IN ("+strings.Join(errorPlaceholders, ", ")+")")
	rec, err := scanInboundWebhook(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE inbound_webhooks
		SET last_error = NULL, updated_at = %s
		WHERE %s
		RETURNING %s`,
		b.add(s.now()), strings.Join(conditions, " AND "), inboundWebhookColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		// No matching error row: distinguish missing row from a row whose
		// error is already cleared/other by returning the current projection.
		current, findErr := s.FindByID(ctx, id)
		if findErr != nil {
			return nil, findErr
		}
		return current, nil
	}
	if err != nil {
		return nil, mapDBError("record inbound webhook run started", ctx, err)
	}
	return rec, nil
}

// InboundWebhookDeliveryThread is one active thread target.
type InboundWebhookDeliveryThread struct {
	ThreadID string
	Title    *string
}

// InboundWebhookDeliveryChannel is one channel with its active threads.
type InboundWebhookDeliveryChannel struct {
	ChannelID string
	Title     string
	Threads   []InboundWebhookDeliveryThread
}

// InboundWebhookDirectChannel is the caller's direct channel bound to the agent.
type InboundWebhookDirectChannel struct {
	ChannelID *string
	Title     *string
}

// InboundWebhookDeliveryTargets is the caller-visible target list.
type InboundWebhookDeliveryTargets struct {
	Available     bool
	Channels      []InboundWebhookDeliveryChannel
	DirectChannel *InboundWebhookDirectChannel
}

// ListDeliveryTargets lists channels and threads the caller may deliver to for
// one usable agent in the caller's scope, mirroring listAgentDeliveryTargets
// against the frozen channels/channel_members/channel_threads schema.
func (s *InboundWebhookStore) ListDeliveryTargets(
	ctx context.Context,
	agentID string,
) (*InboundWebhookDeliveryTargets, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list inbound webhook delivery targets", ctx); err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, invalidInputError("list inbound webhook delivery targets", "agent id is required")
	}
	if err := validateAgentUsable(ctx, s.db, "list inbound webhook delivery targets", s.userID, s.workspaceID, agentID); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"c.is_deleted IS NOT TRUE",
		"c.status = 'active'",
	}
	if s.workspaceID == "" {
		conditions = append(conditions,
			"c.workspace_id IS NULL",
			"c.user_id = "+b.add(s.userID),
		)
	} else {
		conditions = append(conditions, "c.workspace_id = "+b.add(s.workspaceID))
	}
	conditions = append(conditions,
		"EXISTS (SELECT 1 FROM channel_members cm WHERE cm.channel_id = c.id AND cm.actor_type = 'user' AND cm.user_id = "+b.add(s.userID)+" AND cm.status = 'active')",
		"(c.agent_id = "+b.add(agentID)+" OR EXISTS (SELECT 1 FROM channel_members am WHERE am.channel_id = c.id AND am.actor_type = 'agent' AND am.agent_id = "+b.add(agentID)+" AND am.status = 'active' AND COALESCE((am.config->>'muted')::boolean, false) = false))",
	)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT c.id, c.title
		FROM channels c
		WHERE %s
		ORDER BY c.created_at ASC, c.id ASC`, strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return nil, mapDBError("list inbound webhook delivery targets", ctx, err)
	}
	defer rows.Close()
	result := &InboundWebhookDeliveryTargets{
		Available: true,
		Channels:  make([]InboundWebhookDeliveryChannel, 0),
	}
	for rows.Next() {
		var channel InboundWebhookDeliveryChannel
		if err := rows.Scan(&channel.ChannelID, &channel.Title); err != nil {
			return nil, mapDBError("scan inbound webhook delivery target", ctx, err)
		}
		threadRows, threadErr := s.db.QueryContext(ctx, `
			SELECT ct.id, LEFT(cmsg.content, 80)
			FROM channel_threads ct
			LEFT JOIN channel_messages cmsg
				ON cmsg.channel_id = ct.channel_id AND cmsg.id = ct.root_message_id
			WHERE ct.channel_id = $1 AND ct.status = 'active' AND ct.is_deleted IS NOT TRUE
			ORDER BY ct.created_at ASC, ct.id ASC`, channel.ChannelID)
		if threadErr != nil {
			return nil, mapDBError("list inbound webhook delivery threads", ctx, threadErr)
		}
		channel.Threads = make([]InboundWebhookDeliveryThread, 0)
		for threadRows.Next() {
			var thread InboundWebhookDeliveryThread
			var title sql.NullString
			if scanErr := threadRows.Scan(&thread.ThreadID, &title); scanErr != nil {
				_ = threadRows.Close()
				return nil, mapDBError("scan inbound webhook delivery thread", ctx, scanErr)
			}
			thread.Title = nullableString(title)
			channel.Threads = append(channel.Threads, thread)
		}
		if threadErr = threadRows.Err(); threadErr != nil {
			_ = threadRows.Close()
			return nil, mapDBError("iterate inbound webhook delivery threads", ctx, threadErr)
		}
		_ = threadRows.Close()
		result.Channels = append(result.Channels, channel)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate inbound webhook delivery targets", ctx, err)
	}
	return result, nil
}

// WorkspaceAuditInput is the append payload for one workspace audit event.
type WorkspaceAuditInput struct {
	WorkspaceID  string
	UserID       string
	Action       string
	ResourceType *string
	ResourceID   *string
	Metadata     map[string]any
	IPAddress    *string
}

// AppendWorkspaceAudit writes one immutable workspace_audit_logs row inside
// the integration store boundary. Calls without a workspace are a no-op.
func AppendWorkspaceAudit(
	ctx context.Context,
	db *sql.DB,
	input WorkspaceAuditInput,
	now func() time.Time,
) error {
	if strings.TrimSpace(input.WorkspaceID) == "" {
		return nil
	}
	if db == nil {
		return ErrNilDB
	}
	if err := contextError("append workspace audit log", ctx); err != nil {
		return err
	}
	action := strings.TrimSpace(input.Action)
	if action == "" {
		return invalidInputError("append workspace audit log", "action is required")
	}
	id, err := kernel.NewNanoID(16)
	if err != nil {
		return fmt.Errorf("integration/store: generate audit log id: %w", err)
	}
	metadata := input.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	encodedMetadata, err := encodeJSONObjectArg(metadata)
	if err != nil {
		return invalidInputError("append workspace audit log", err.Error())
	}
	if now == nil {
		now = time.Now
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO workspace_audit_logs (
			id, workspace_id, user_id, action, resource_type, resource_id,
			metadata, ip_address, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9)`,
		id,
		strings.TrimSpace(input.WorkspaceID),
		nullableStringArg(nonEmptyString(input.UserID)),
		action,
		nullableStringArg(normalizeOptionalAuditText(input.ResourceType)),
		nullableStringArg(normalizeOptionalAuditText(input.ResourceID)),
		encodedMetadata,
		nullableStringArg(normalizeOptionalAuditText(input.IPAddress)),
		now().UTC(),
	)
	if err != nil {
		return mapDBError("append workspace audit log", ctx, err)
	}
	return nil
}

func nonEmptyString(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func normalizeOptionalAuditText(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	if len(trimmed) > 255 {
		trimmed = trimmed[:255]
	}
	return &trimmed
}
