package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
)

// UsageStore reads assistant usage rows from public.messages in one caller
// scope. Usage is a derived projection; there is no dedicated usage table.
type UsageStore struct {
	db    *sql.DB
	scope Scope
	now   func() time.Time
}

// NewUsageStore builds a usage store bound to scope.
func NewUsageStore(db *sql.DB, scope Scope, opts ...Option) *UsageStore {
	cfg := newStoreConfig(opts)
	return &UsageStore{db: db, scope: scope.Normalize(), now: cfg.now}
}

// ListRecords mirrors UsageRecordService.findByDateRange: assistant messages
// in the inclusive range, excluding copied transcripts and trashed parent
// topics, newest first.
func (s *UsageStore) ListRecords(
	ctx context.Context,
	rng core.UsageRange,
	agentID string,
) ([]core.UsageRecord, error) {
	if err := requireDB(s.db); err != nil {
		return nil, err
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if err := s.scope.Validate(); err != nil {
		return nil, err
	}

	args := make([]any, 0, 6)
	conditions := []string{
		"m.is_deleted IS NOT TRUE",
		"m.role = 'assistant'",
		"COALESCE(m.metadata ->> 'copied', '') <> 'true'",
		"(m.topic_id IS NULL OR EXISTS (SELECT 1 FROM topics t WHERE t.id = m.topic_id AND t.is_deleted IS NOT TRUE))",
		s.scope.condition("m.user_id", "m.workspace_id", &args),
	}
	if trimmed := strings.TrimSpace(agentID); trimmed != "" {
		args = append(args, trimmed)
		conditions = append(conditions, fmt.Sprintf("m.agent_id = $%d", len(args)))
	}
	if rng.Start != nil {
		args = append(args, rng.Start.UTC())
		conditions = append(conditions, fmt.Sprintf("m.created_at >= $%d", len(args)))
	}
	if rng.End != nil {
		args = append(args, rng.End.UTC())
		conditions = append(conditions, fmt.Sprintf("m.created_at <= $%d", len(args)))
	}

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT m.id, m.user_id, m.provider, m.model, m.usage, m.metadata, m.created_at
		FROM messages m
		WHERE %s
		ORDER BY m.created_at DESC`, strings.Join(conditions, " AND ")), args...)
	if err != nil {
		return nil, mapDBError("list usage records", err)
	}
	defer rows.Close()

	records := make([]core.UsageRecord, 0)
	for rows.Next() {
		record, scanErr := scanUsageRecord(rows)
		if scanErr != nil {
			return nil, mapDBError("scan usage record", scanErr)
		}
		records = append(records, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate usage records", err)
	}
	return records, nil
}

func scanUsageRecord(row rowScanner) (*core.UsageRecord, error) {
	var (
		record      core.UsageRecord
		provider    sql.NullString
		model       sql.NullString
		usageRaw    []byte
		metadataRaw []byte
	)
	if err := row.Scan(
		&record.ID, &record.UserID, &provider, &model, &usageRaw, &metadataRaw,
		&record.CreatedAt,
	); err != nil {
		return nil, err
	}
	usage, err := decodeJSONObject(usageRaw)
	if err != nil {
		return nil, fmt.Errorf("decode message usage: %w", err)
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, fmt.Errorf("decode message metadata: %w", err)
	}

	// Prefer the dedicated usage column, then metadata.usage (baseline
	// `spend.usage ?? metadata?.usage`).
	if usage == nil && metadata != nil {
		if nested, ok := metadata["usage"].(map[string]any); ok {
			usage = nested
		}
	}
	var performance map[string]any
	if metadata != nil {
		performance, _ = metadata["performance"].(map[string]any)
	}

	inputTokens := firstNumber(usage, "totalInputTokens", metadata, "totalInputTokens")
	outputTokens := firstNumber(usage, "totalOutputTokens", metadata, "totalOutputTokens")
	totalTokens := inputTokens + outputTokens
	credits := numberOrZero(usage, "credits")
	spend := firstNumber(usage, "cost", metadata, "cost")
	tps := firstNumber(performance, "tps", metadata, "tps")
	ttft := firstNumber(performance, "ttft", metadata, "ttft")

	record.Provider = nullableString(provider)
	record.Model = nullableString(model)
	record.Type = "chat"
	record.Spend = spend
	record.Credits = floatPtr(credits)
	record.TotalInputTokens = int64Ptr(int64(inputTokens))
	record.TotalOutputTokens = int64Ptr(int64(outputTokens))
	record.TotalTokens = int64Ptr(int64(totalTokens))
	record.TPS = floatPtr(tps)
	record.TTFT = floatPtr(ttft)
	record.CreatedAt = record.CreatedAt.UTC()
	record.UpdatedAt = record.CreatedAt
	return &record, nil
}

func firstNumber(
	primary map[string]any,
	primaryKey string,
	fallback map[string]any,
	fallbackKey string,
) float64 {
	if primary != nil {
		if value, ok := primary[primaryKey]; ok && value != nil {
			if parsed, isNumber := numberFromAny(value); isNumber {
				return parsed
			}
		}
	}
	if fallback != nil {
		if value, ok := fallback[fallbackKey]; ok && value != nil {
			if parsed, isNumber := numberFromAny(value); isNumber {
				return parsed
			}
		}
	}
	return 0
}

func numberOrZero(values map[string]any, key string) float64 {
	if values == nil {
		return 0
	}
	value, ok := values[key]
	if !ok || value == nil {
		return 0
	}
	parsed, _ := numberFromAny(value)
	return parsed
}

func numberFromAny(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(typed, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func floatPtr(value float64) *float64 {
	return &value
}

func int64Ptr(value int64) *int64 {
	return &value
}
