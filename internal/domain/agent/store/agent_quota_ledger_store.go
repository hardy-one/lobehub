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

// QuotaCalibrationInput is the insert payload for
// public.agent_quota_calibrations.
type QuotaCalibrationInput struct {
	AccountID                string
	LimitType                string
	ScopeKey                 string
	CapacityUSD              float64
	CapacityTokensEquivalent *int64
	ModelMix                 map[string]float64
	SampleCount              int
	Confidence               *float64
	Method                   *string
	WindowSeconds            *int
	CalibratedAt             *time.Time
	Metadata                 map[string]any
}

// QuotaCalibrationRecord mirrors one public.agent_quota_calibrations row.
type QuotaCalibrationRecord struct {
	ID                       string
	AccountID                string
	UserID                   string
	WorkspaceID              *string
	LimitType                string
	ScopeKey                 string
	CapacityUSD              float64
	CapacityTokensEquivalent *int64
	ModelMix                 map[string]float64
	SampleCount              int
	Confidence               *float64
	Method                   *string
	WindowSeconds            *int
	CalibratedAt             time.Time
	Metadata                 map[string]any
	CreatedAt                time.Time
}

// ListQuotaCalibrationsParams filters and paginates calibrations for one
// account.
type ListQuotaCalibrationsParams struct {
	AccountID      string
	LimitType      *string
	ScopeKey       *string
	CalibratedFrom *time.Time
	CalibratedTo   *time.Time
	Limit          int
	Offset         int
}

// LatestQuotaCalibrationParams selects the newest calibration for a bucket.
type LatestQuotaCalibrationParams struct {
	AccountID string
	LimitType string
	ScopeKey  string
}

// QuotaUsageLedgerInput is the append payload for
// public.agent_quota_usage_ledger.
type QuotaUsageLedgerInput struct {
	AccountID        *string
	Provider         string
	Model            *string
	OccurredAt       time.Time
	InputTokens      *int
	OutputTokens     *int
	CacheReadTokens  *int
	CacheWriteTokens *int
	ReasoningTokens  *int
	CostUSD          *float64
	CostSource       *string
	MessageID        *string
	OperationID      *string
	TopicID          *string
	AgentID          *string
	ExternalEventID  *string
	Metadata         map[string]any
}

// QuotaUsageLedgerRecord mirrors one public.agent_quota_usage_ledger row.
type QuotaUsageLedgerRecord struct {
	ID               string
	AccountID        *string
	UserID           string
	WorkspaceID      *string
	Provider         string
	Model            *string
	OccurredAt       time.Time
	InputTokens      *int
	OutputTokens     *int
	CacheReadTokens  *int
	CacheWriteTokens *int
	ReasoningTokens  *int
	CostUSD          *float64
	CostSource       *string
	MessageID        *string
	OperationID      *string
	TopicID          *string
	AgentID          *string
	ExternalEventID  *string
	Metadata         map[string]any
	CreatedAt        time.Time
}

// ListQuotaUsageLedgerParams filters and paginates usage ledger rows.
type ListQuotaUsageLedgerParams struct {
	AccountID    *string
	Provider     *string
	Model        *string
	AgentID      *string
	TopicID      *string
	MessageID    *string
	OperationID  *string
	OccurredFrom *time.Time
	OccurredTo   *time.Time
	Limit        int
	Offset       int
}

// QuotaUsageSummaryParams selects the ledger rows aggregated by
// SummarizeUsage.
type QuotaUsageSummaryParams struct {
	AccountID    *string
	Provider     *string
	OccurredFrom *time.Time
	OccurredTo   *time.Time
}

// QuotaUsageSummary aggregates explicitly reported usage. It performs no
// pricing, debiting, or provider calls.
type QuotaUsageSummary struct {
	EntryCount       int64
	TotalCostUSD     float64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
}

const quotaCalibrationColumns = `c.id::text, c.account_id::text, c.user_id, c.workspace_id,
	c.limit_type, c.scope_key, c.capacity_usd::double precision,
	c.capacity_tokens_equivalent, c.model_mix, c.sample_count,
	c.confidence::double precision, c.method, c.window_seconds,
	c.calibrated_at, c.metadata, c.created_at`

const quotaCalibrationReturningColumns = `id::text, account_id::text, user_id, workspace_id,
	limit_type, scope_key, capacity_usd::double precision,
	capacity_tokens_equivalent, model_mix, sample_count,
	confidence::double precision, method, window_seconds,
	calibrated_at, metadata, created_at`

func scanQuotaCalibration(row rowScanner) (*QuotaCalibrationRecord, error) {
	var (
		rec            QuotaCalibrationRecord
		workspaceID    sql.NullString
		capacityTokens sql.NullInt64
		modelMixRaw    []byte
		confidence     sql.NullFloat64
		method         sql.NullString
		windowSeconds  sql.NullInt64
		metadataRaw    []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.AccountID, &rec.UserID, &workspaceID,
		&rec.LimitType, &rec.ScopeKey, &rec.CapacityUSD,
		&capacityTokens, &modelMixRaw, &rec.SampleCount,
		&confidence, &method, &windowSeconds,
		&rec.CalibratedAt, &metadataRaw, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.CapacityTokensEquivalent = nullableInt64(capacityTokens)
	modelMix, err := decodeFloatMap(modelMixRaw)
	if err != nil {
		return nil, err
	}
	rec.ModelMix = modelMix
	rec.Confidence = nullableFloat64(confidence)
	rec.Method = nullableString(method)
	rec.WindowSeconds = nullableInt(windowSeconds)
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	return &rec, nil
}

// CreateCalibration appends one learned capacity calibration.
func (s *AgentQuotaStore) CreateCalibration(
	ctx context.Context,
	input QuotaCalibrationInput,
) (*QuotaCalibrationRecord, error) {
	const op = "create quota calibration"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	limitType := strings.TrimSpace(input.LimitType)
	scopeKey := strings.TrimSpace(input.ScopeKey)
	if err := core.ValidateQuotaCalibration(
		limitType, input.CapacityUSD, input.SampleCount,
		input.CapacityTokensEquivalent, input.Confidence, input.WindowSeconds, input.ModelMix,
	); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if input.AccountID == "" {
		return nil, invalidInputError(op, "account id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	accountID, err := s.requireVisibleAccount(ctx, tx, op, input.AccountID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	calibratedAt := now
	if input.CalibratedAt != nil {
		calibratedAt = input.CalibratedAt.UTC()
	}
	modelMixArg, err := encodeJSONValueArg(input.ModelMix)
	if err != nil {
		return nil, invalidInputError(op, "model mix must be valid JSON")
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError(op, "metadata must be a JSON object")
	}
	b := &queryBuilder{}
	args := []string{
		b.add(accountID) + "::uuid",
		b.add(s.userID),
		b.add(nullableStringArg(s.workspaceIDPtr())),
		b.add(limitType),
		b.add(scopeKey),
		b.add(quotaNumericValue(input.CapacityUSD)) + "::numeric",
		b.add(nullableInt64Value(input.CapacityTokensEquivalent)),
		b.add(modelMixArg),
		b.add(input.SampleCount),
		b.add(quotaNumericArg(input.Confidence)) + "::numeric",
		b.add(nullableStringArg(input.Method)),
		b.add(nullableIntValue(input.WindowSeconds)),
		b.add(calibratedAt),
		b.add(metadataArg),
		b.add(now),
	}
	query := `INSERT INTO agent_quota_calibrations AS c (
		account_id, user_id, workspace_id, limit_type, scope_key, capacity_usd,
		capacity_tokens_equivalent, model_mix, sample_count, confidence, method,
		window_seconds, calibrated_at, metadata, created_at
	) VALUES (` + strings.Join(args, ", ") + `) RETURNING ` + quotaCalibrationReturningColumns
	rec, err := scanQuotaCalibration(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// LatestCalibration returns the newest calibration for a bucket, or nil when
// the bucket has no calibration yet.
func (s *AgentQuotaStore) LatestCalibration(
	ctx context.Context,
	params LatestQuotaCalibrationParams,
) (*QuotaCalibrationRecord, error) {
	const op = "get latest quota calibration"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	accountID, err := normalizeUUID(params.AccountID)
	if err != nil {
		return nil, invalidInputError(op, "account id must be a valid uuid")
	}
	if _, err := s.requireVisibleAccount(ctx, s.db, op, accountID); err != nil {
		return nil, err
	}
	limitType := strings.TrimSpace(params.LimitType)
	if err := core.ValidateQuotaLimitType(limitType); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	b := &queryBuilder{}
	conditions := []string{
		"c.account_id = " + b.add(accountID) + "::uuid",
		scopedRowCondition(b, "c", s.userID, s.workspaceID),
		"c.limit_type = " + b.add(limitType),
		"c.scope_key = " + b.add(strings.TrimSpace(params.ScopeKey)),
	}
	query := `SELECT ` + quotaCalibrationColumns + ` FROM agent_quota_calibrations c
		WHERE ` + strings.Join(conditions, " AND ") + `
		ORDER BY c.calibrated_at DESC, c.id DESC LIMIT 1`
	rec, err := scanQuotaCalibration(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// ListCalibrations lists scoped calibrations for one visible account.
func (s *AgentQuotaStore) ListCalibrations(
	ctx context.Context,
	params ListQuotaCalibrationsParams,
) ([]*QuotaCalibrationRecord, int, error) {
	const op = "list quota calibrations"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	accountID, err := normalizeUUID(params.AccountID)
	if err != nil {
		return nil, 0, invalidInputError(op, "account id must be a valid uuid")
	}
	if _, err := s.requireVisibleAccount(ctx, s.db, op, accountID); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"c.account_id = " + b.add(accountID) + "::uuid",
		scopedRowCondition(b, "c", s.userID, s.workspaceID),
	}
	if params.LimitType != nil && strings.TrimSpace(*params.LimitType) != "" {
		conditions = append(conditions, "c.limit_type = "+b.add(strings.TrimSpace(*params.LimitType)))
	}
	if params.ScopeKey != nil {
		conditions = append(conditions, "c.scope_key = "+b.add(strings.TrimSpace(*params.ScopeKey)))
	}
	if params.CalibratedFrom != nil {
		conditions = append(conditions, "c.calibrated_at >= "+b.add(params.CalibratedFrom.UTC()))
	}
	if params.CalibratedTo != nil {
		conditions = append(conditions, "c.calibrated_at <= "+b.add(params.CalibratedTo.UTC()))
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_quota_calibrations c WHERE `+where, b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	query := `SELECT ` + quotaCalibrationColumns + ` FROM agent_quota_calibrations c WHERE ` +
		where + ` ORDER BY c.calibrated_at DESC, c.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*QuotaCalibrationRecord, 0)
	for rows.Next() {
		rec, scanErr := scanQuotaCalibration(rows)
		if scanErr != nil {
			return nil, 0, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	return items, total, nil
}

const quotaUsageLedgerColumns = `l.id::text, l.account_id::text, l.user_id, l.workspace_id,
	l.provider, l.model, l.occurred_at, l.input_tokens, l.output_tokens,
	l.cache_read_tokens, l.cache_write_tokens, l.reasoning_tokens,
	l.cost_usd::double precision, l.cost_source, l.message_id, l.operation_id,
	l.topic_id, l.agent_id, l.external_event_id, l.metadata, l.created_at`

const quotaUsageLedgerReturningColumns = `id::text, account_id::text, user_id, workspace_id,
	provider, model, occurred_at, input_tokens, output_tokens,
	cache_read_tokens, cache_write_tokens, reasoning_tokens,
	cost_usd::double precision, cost_source, message_id, operation_id,
	topic_id, agent_id, external_event_id, metadata, created_at`

func scanQuotaUsageLedger(row rowScanner) (*QuotaUsageLedgerRecord, error) {
	var (
		rec              QuotaUsageLedgerRecord
		accountID        sql.NullString
		workspaceID      sql.NullString
		model            sql.NullString
		inputTokens      sql.NullInt64
		outputTokens     sql.NullInt64
		cacheReadTokens  sql.NullInt64
		cacheWriteTokens sql.NullInt64
		reasoningTokens  sql.NullInt64
		costUSD          sql.NullFloat64
		costSource       sql.NullString
		messageID        sql.NullString
		operationID      sql.NullString
		topicID          sql.NullString
		agentID          sql.NullString
		externalEventID  sql.NullString
		metadataRaw      []byte
	)
	if err := row.Scan(
		&rec.ID, &accountID, &rec.UserID, &workspaceID,
		&rec.Provider, &model, &rec.OccurredAt, &inputTokens, &outputTokens,
		&cacheReadTokens, &cacheWriteTokens, &reasoningTokens,
		&costUSD, &costSource, &messageID, &operationID,
		&topicID, &agentID, &externalEventID, &metadataRaw, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.AccountID = nullableString(accountID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Model = nullableString(model)
	rec.InputTokens = nullableInt(inputTokens)
	rec.OutputTokens = nullableInt(outputTokens)
	rec.CacheReadTokens = nullableInt(cacheReadTokens)
	rec.CacheWriteTokens = nullableInt(cacheWriteTokens)
	rec.ReasoningTokens = nullableInt(reasoningTokens)
	rec.CostUSD = nullableFloat64(costUSD)
	rec.CostSource = nullableString(costSource)
	rec.MessageID = nullableString(messageID)
	rec.OperationID = nullableString(operationID)
	rec.TopicID = nullableString(topicID)
	rec.AgentID = nullableString(agentID)
	rec.ExternalEventID = nullableString(externalEventID)
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	return &rec, nil
}

func normalizeOptionalID(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func (s *AgentQuotaStore) visibleLinkExpr(
	b *queryBuilder,
	table, alias, idColumn string,
	id *string,
) string {
	value := normalizeOptionalID(id)
	if value == nil {
		return "NULL"
	}
	idPlaceholder := b.add(*value)
	var condition string
	switch table {
	case "agents":
		condition = agentScopeCondition(b, s.userID, s.workspaceID, alias)
	case "messages":
		condition = scopedRowCondition(b, alias, s.userID, s.workspaceID) +
			" AND " + scopedLiveCondition(alias)
	case "topics":
		condition = scopedVisibilityCondition(b, alias, s.userID, s.workspaceID) +
			" AND " + scopedLiveCondition(alias)
	case "agent_operations":
		condition = scopedRowCondition(b, alias, s.userID, s.workspaceID)
	default:
		return "NULL"
	}
	return fmt.Sprintf(
		"(SELECT %s.%s FROM %s %s WHERE %s.%s = %s AND %s)",
		alias, idColumn, table, alias, alias, idColumn, idPlaceholder, condition,
	)
}

// CreateUsageLedger appends one idempotent usage row. Provenance links to
// out-of-scope agents/topics/messages/operations are stored as NULL.
func (s *AgentQuotaStore) CreateUsageLedger(
	ctx context.Context,
	input QuotaUsageLedgerInput,
) (*QuotaUsageLedgerRecord, bool, error) {
	const op = "create quota usage ledger"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	provider := strings.TrimSpace(input.Provider)
	occurredAt := input.OccurredAt.UTC()
	if err := core.ValidateQuotaUsageLedger(
		provider, occurredAt, input.InputTokens, input.OutputTokens,
		input.CacheReadTokens, input.CacheWriteTokens, input.ReasoningTokens, input.CostUSD,
	); err != nil {
		return nil, false, invalidInputError(op, err.Error())
	}
	var accountArg any
	if input.AccountID != nil && strings.TrimSpace(*input.AccountID) != "" {
		accountID, err := normalizeUUID(*input.AccountID)
		if err != nil {
			return nil, false, invalidInputError(op, "account id must be a valid uuid")
		}
		if _, err := s.requireVisibleAccount(ctx, s.db, op, accountID); err != nil {
			return nil, false, err
		}
		accountArg = accountID
	}
	eventID := normalizeOptionalID(input.ExternalEventID)
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, false, invalidInputError(op, "metadata must be a JSON object")
	}
	now := s.now().UTC()
	b := &queryBuilder{}
	values := []string{
		b.add(accountArg) + "::uuid",
		b.add(s.userID),
		b.add(nullableStringArg(s.workspaceIDPtr())),
		b.add(provider),
		b.add(nullableStringArg(input.Model)),
		b.add(occurredAt),
		b.add(nullableIntValue(input.InputTokens)),
		b.add(nullableIntValue(input.OutputTokens)),
		b.add(nullableIntValue(input.CacheReadTokens)),
		b.add(nullableIntValue(input.CacheWriteTokens)),
		b.add(nullableIntValue(input.ReasoningTokens)),
		b.add(quotaNumericArg(input.CostUSD)) + "::numeric",
		b.add(nullableStringArg(input.CostSource)),
		s.visibleLinkExpr(b, "messages", "m", "id", input.MessageID),
		s.visibleLinkExpr(b, "agent_operations", "op", "id", input.OperationID),
		s.visibleLinkExpr(b, "topics", "t", "id", input.TopicID),
		s.visibleLinkExpr(b, "agents", "a", "id", input.AgentID),
		b.add(nullableStringArg(eventID)),
		b.add(metadataArg),
		b.add(now),
	}
	query := `INSERT INTO agent_quota_usage_ledger AS l (
		account_id, user_id, workspace_id, provider, model, occurred_at,
		input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
		reasoning_tokens, cost_usd, cost_source, message_id, operation_id,
		topic_id, agent_id, external_event_id, metadata, created_at
	) VALUES (` + strings.Join(values, ", ") + `)
	ON CONFLICT (external_event_id) WHERE external_event_id IS NOT NULL DO NOTHING
	RETURNING ` + quotaUsageLedgerReturningColumns
	rec, err := scanQuotaUsageLedger(s.db.QueryRowContext(ctx, query, b.args...))
	if err == nil {
		return rec, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, mapDBError(op, ctx, err)
	}
	if eventID == nil {
		return nil, false, &Error{
			Op:        op,
			Kind:      ErrorKindDatabase,
			Sentinels: []error{ErrDatabase},
		}
	}
	existingBuilder := &queryBuilder{}
	conditions := []string{
		"l.external_event_id = " + existingBuilder.add(*eventID),
		scopedRowCondition(existingBuilder, "l", s.userID, s.workspaceID),
	}
	existingQuery := `SELECT ` + quotaUsageLedgerColumns + `
		FROM agent_quota_usage_ledger l
		WHERE ` + strings.Join(conditions, " AND ") + ` LIMIT 1`
	existing, selectErr := scanQuotaUsageLedger(
		s.db.QueryRowContext(ctx, existingQuery, existingBuilder.args...),
	)
	if errors.Is(selectErr, sql.ErrNoRows) {
		return nil, false, conflictError(op, ErrQuotaLedgerEventConflict)
	}
	if selectErr != nil {
		return nil, false, mapDBError(op, ctx, selectErr)
	}
	return existing, false, nil
}

func (s *AgentQuotaStore) usageLedgerConditions(
	ctx context.Context,
	b *queryBuilder,
	params ListQuotaUsageLedgerParams,
) ([]string, error) {
	conditions := []string{
		scopedRowCondition(b, "l", s.userID, s.workspaceID),
		s.ledgerAccountVisibilityCondition(b, "l"),
	}
	if params.AccountID != nil {
		trimmed := strings.TrimSpace(*params.AccountID)
		if trimmed == "" {
			conditions = append(conditions, "l.account_id IS NULL")
		} else {
			accountID, err := normalizeUUID(trimmed)
			if err != nil {
				return nil, invalidInputError("list quota usage ledger", "account id must be a valid uuid")
			}
			if _, err := s.requireVisibleAccount(ctx, s.db, "list quota usage ledger", accountID); err != nil {
				return nil, err
			}
			conditions = append(conditions, "l.account_id = "+b.add(accountID)+"::uuid")
		}
	}
	if params.Provider != nil && strings.TrimSpace(*params.Provider) != "" {
		conditions = append(conditions, "l.provider = "+b.add(strings.TrimSpace(*params.Provider)))
	}
	for _, filter := range []struct {
		column string
		value  *string
	}{
		{"l.model", params.Model},
		{"l.agent_id", params.AgentID},
		{"l.topic_id", params.TopicID},
		{"l.message_id", params.MessageID},
		{"l.operation_id", params.OperationID},
	} {
		if filter.value != nil && strings.TrimSpace(*filter.value) != "" {
			conditions = append(conditions, filter.column+" = "+b.add(strings.TrimSpace(*filter.value)))
		}
	}
	if params.OccurredFrom != nil {
		conditions = append(conditions, "l.occurred_at >= "+b.add(params.OccurredFrom.UTC()))
	}
	if params.OccurredTo != nil {
		conditions = append(conditions, "l.occurred_at <= "+b.add(params.OccurredTo.UTC()))
	}
	return conditions, nil
}

// ledgerAccountVisibilityCondition ensures a workspace member cannot see usage
// rows attached to another member's private provider account, and that
// unattributed rows stay creator-scoped in workspace mode.
func (s *AgentQuotaStore) ledgerAccountVisibilityCondition(b *queryBuilder, alias string) string {
	accountCondition := scopedVisibilityCondition(b, "apa", s.userID, s.workspaceID)
	if s.workspaceID == "" {
		return fmt.Sprintf(
			`(%s.account_id IS NULL OR EXISTS (
				SELECT 1 FROM agent_provider_accounts apa
				WHERE apa.id = %s.account_id AND %s))`,
			alias, alias, accountCondition,
		)
	}
	user := b.add(s.userID)
	return fmt.Sprintf(
		`((%s.account_id IS NULL AND %s.user_id = %s) OR EXISTS (
			SELECT 1 FROM agent_provider_accounts apa
			WHERE apa.id = %s.account_id AND %s))`,
		alias, alias, user, alias, accountCondition,
	)
}

// ListUsageLedger lists scoped usage rows, oldest occurred first.
func (s *AgentQuotaStore) ListUsageLedger(
	ctx context.Context,
	params ListQuotaUsageLedgerParams,
) ([]*QuotaUsageLedgerRecord, int, error) {
	const op = "list quota usage ledger"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions, err := s.usageLedgerConditions(ctx, b, params)
	if err != nil {
		return nil, 0, err
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_quota_usage_ledger l WHERE `+where, b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	query := `SELECT ` + quotaUsageLedgerColumns + ` FROM agent_quota_usage_ledger l WHERE ` +
		where + ` ORDER BY l.occurred_at ASC, l.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*QuotaUsageLedgerRecord, 0)
	for rows.Next() {
		rec, scanErr := scanQuotaUsageLedger(rows)
		if scanErr != nil {
			return nil, 0, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	return items, total, nil
}

// SummarizeUsage aggregates reported ledger cost and tokens in the caller's
// scope. It is a pure summary over stored rows.
func (s *AgentQuotaStore) SummarizeUsage(
	ctx context.Context,
	params QuotaUsageSummaryParams,
) (*QuotaUsageSummary, error) {
	const op = "summarize quota usage"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		scopedRowCondition(b, "l", s.userID, s.workspaceID),
		s.ledgerAccountVisibilityCondition(b, "l"),
	}
	if params.AccountID != nil {
		trimmed := strings.TrimSpace(*params.AccountID)
		if trimmed == "" {
			conditions = append(conditions, "l.account_id IS NULL")
		} else {
			accountID, err := normalizeUUID(trimmed)
			if err != nil {
				return nil, invalidInputError(op, "account id must be a valid uuid")
			}
			if _, err := s.requireVisibleAccount(ctx, s.db, op, accountID); err != nil {
				return nil, err
			}
			conditions = append(conditions, "l.account_id = "+b.add(accountID)+"::uuid")
		}
	}
	if params.Provider != nil && strings.TrimSpace(*params.Provider) != "" {
		conditions = append(conditions, "l.provider = "+b.add(strings.TrimSpace(*params.Provider)))
	}
	if params.OccurredFrom != nil {
		conditions = append(conditions, "l.occurred_at >= "+b.add(params.OccurredFrom.UTC()))
	}
	if params.OccurredTo != nil {
		conditions = append(conditions, "l.occurred_at <= "+b.add(params.OccurredTo.UTC()))
	}
	query := `SELECT
		count(*),
		COALESCE(SUM(l.cost_usd), 0)::double precision,
		COALESCE(SUM(l.input_tokens), 0)::bigint,
		COALESCE(SUM(l.output_tokens), 0)::bigint,
		COALESCE(SUM(l.cache_read_tokens), 0)::bigint,
		COALESCE(SUM(l.cache_write_tokens), 0)::bigint,
		COALESCE(SUM(l.reasoning_tokens), 0)::bigint
		FROM agent_quota_usage_ledger l
		WHERE ` + strings.Join(conditions, " AND ")
	summary := &QuotaUsageSummary{}
	if err := s.db.QueryRowContext(ctx, query, b.args...).Scan(
		&summary.EntryCount, &summary.TotalCostUSD,
		&summary.InputTokens, &summary.OutputTokens,
		&summary.CacheReadTokens, &summary.CacheWriteTokens, &summary.ReasoningTokens,
	); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return summary, nil
}
