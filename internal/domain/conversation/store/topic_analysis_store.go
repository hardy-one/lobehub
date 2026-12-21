package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// TopicAnalysisStoreOptions configures a scoped TopicAnalysisStore.
type TopicAnalysisStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// TopicAnalysisStore persists and queries public.topic_analyses. It mirrors
// packages/database/src/models/topicAnalysis.ts (TopicAnalysisModel) with the
// same snapshot fence, per-(topic, taxonomy_version) upsert, review merge and
// cursor pagination semantics.
type TopicAnalysisStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewTopicAnalysisStore builds a per-request analysis store.
func NewTopicAnalysisStore(db *sql.DB, opts TopicAnalysisStoreOptions) *TopicAnalysisStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	return &TopicAnalysisStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: workspaceID,
		now:         now,
	}
}

// TopicUsageSnapshot is the topic's own consumption at analysis time.
type TopicUsageSnapshot struct {
	AssistantMessages int64
	LLMCalls          *int64
	ToolCalls         int64
	TopicModel        *string
	TopicProvider     *string
	TotalCost         *float64
	TotalInputTokens  *int64
	TotalOutputTokens *int64
	TotalTokens       *int64
	UserMessages      int64
}

// TopicAnalysisResult is the classification written by Save.
type TopicAnalysisResult struct {
	TaxonomyVersion   string
	Category          string
	SecondaryCategory *string
	Intent            *string
	Outcome           *string
	Labels            map[string]any
	Metadata          map[string]any
	Model             *string
	Provider          *string
}

// SaveTopicAnalysisParams mirrors SaveTopicAnalysisParams in the baseline.
type SaveTopicAnalysisParams struct {
	TopicID              string
	LastMessageID        string
	LastMessageUpdatedAt time.Time
	Result               TopicAnalysisResult
	Usage                *TopicUsageSnapshot
}

// TopicAnalysisRecord mirrors one row of public.topic_analyses.
type TopicAnalysisRecord struct {
	ID                   string
	TopicID              string
	UserID               string
	WorkspaceID          *string
	TaxonomyVersion      string
	Category             string
	SecondaryCategory    *string
	Intent               *string
	Outcome              *string
	Labels               map[string]any
	Metadata             map[string]any
	Model                *string
	Provider             *string
	TopicModel           *string
	TopicProvider        *string
	TotalTokens          *int64
	TotalInputTokens     *int64
	TotalOutputTokens    *int64
	TotalCost            *float64
	LLMCalls             *int64
	ToolCalls            *int64
	UserMessages         *int64
	AssistantMessages    *int64
	LastMessageID        *string
	LastMessageUpdatedAt *time.Time
	AccessedAt           time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
	Review               map[string]any
}

// ListReviewedTopicAnalysesParams mirrors the baseline listReviewed input.
type ListReviewedTopicAnalysesParams struct {
	TaxonomyVersion string
	Source          *string
	Limit           int
	Cursor          *string
}

// ListReviewedTopicAnalysesResult is one page of reviewed analyses.
type ListReviewedTopicAnalysesResult struct {
	Items      []*TopicAnalysisRecord
	NextCursor *string
}

type TopicAnalysisReviewSource string

const (
	TopicAnalysisReviewSourceHuman TopicAnalysisReviewSource = "human"
	TopicAnalysisReviewSourceJudge TopicAnalysisReviewSource = "judge"
)

const topicAnalysisColumns = `id, topic_id, user_id, workspace_id, taxonomy_version,
	category, secondary_category, intent, outcome, labels, metadata, model, provider,
	topic_model, topic_provider, total_tokens, total_input_tokens, total_output_tokens,
	total_cost::double precision AS total_cost, llm_calls, tool_calls, user_messages,
	assistant_messages, last_message_id, last_message_updated_at, accessed_at,
	created_at, updated_at, review`

func scanTopicAnalysis(row rowScanner) (*TopicAnalysisRecord, error) {
	var (
		rec                  TopicAnalysisRecord
		workspaceID          sql.NullString
		secondaryCategory    sql.NullString
		intent               sql.NullString
		outcome              sql.NullString
		labelsRaw            []byte
		metadataRaw          []byte
		model                sql.NullString
		provider             sql.NullString
		topicModel           sql.NullString
		topicProvider        sql.NullString
		totalTokens          sql.NullInt64
		totalInputTokens     sql.NullInt64
		totalOutputTokens    sql.NullInt64
		totalCost            sql.NullFloat64
		llmCalls             sql.NullInt64
		toolCalls            sql.NullInt64
		userMessages         sql.NullInt64
		assistantMessages    sql.NullInt64
		lastMessageID        sql.NullString
		lastMessageUpdatedAt sql.NullTime
		reviewRaw            []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.TopicID, &rec.UserID, &workspaceID, &rec.TaxonomyVersion,
		&rec.Category, &secondaryCategory, &intent, &outcome, &labelsRaw, &metadataRaw,
		&model, &provider, &topicModel, &topicProvider, &totalTokens, &totalInputTokens,
		&totalOutputTokens, &totalCost, &llmCalls, &toolCalls, &userMessages,
		&assistantMessages, &lastMessageID, &lastMessageUpdatedAt, &rec.AccessedAt,
		&rec.CreatedAt, &rec.UpdatedAt, &reviewRaw,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.SecondaryCategory = nullableString(secondaryCategory)
	rec.Intent = nullableString(intent)
	rec.Outcome = nullableString(outcome)
	rec.Model = nullableString(model)
	rec.Provider = nullableString(provider)
	rec.TopicModel = nullableString(topicModel)
	rec.TopicProvider = nullableString(topicProvider)
	rec.TotalTokens = nullableInt(totalTokens)
	rec.TotalInputTokens = nullableInt(totalInputTokens)
	rec.TotalOutputTokens = nullableInt(totalOutputTokens)
	if totalCost.Valid {
		value := totalCost.Float64
		rec.TotalCost = &value
	}
	rec.LLMCalls = nullableInt(llmCalls)
	rec.ToolCalls = nullableInt(toolCalls)
	rec.UserMessages = nullableInt(userMessages)
	rec.AssistantMessages = nullableInt(assistantMessages)
	rec.LastMessageID = nullableString(lastMessageID)
	rec.LastMessageUpdatedAt = nullableTime(lastMessageUpdatedAt)
	labels, err := decodeJSONObject(labelsRaw)
	if err != nil {
		return nil, err
	}
	rec.Labels = labels
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	review, err := decodeJSONObject(reviewRaw)
	if err != nil {
		return nil, err
	}
	rec.Review = review
	return &rec, nil
}

const topicSummaryEligibleMessageSQL = `messages.content IS NOT NULL
	AND messages.content <> ''
	AND messages.role IN ('assistant', 'user')
	AND messages.is_deleted IS NOT TRUE`

// topicAnalysisSnapshotCurrentSQL renders the baseline isSnapshotCurrent fence:
// the analyzed message is unchanged in the topic and no newer eligible message
// exists. Args are appended to b in deterministic order.
func topicAnalysisSnapshotCurrentSQL(
	b *queryBuilder,
	topicID string,
	lastMessageID string,
	lastMessageUpdatedAt time.Time,
) string {
	topicExpr := b.add(topicID)
	messageIDExpr := b.add(lastMessageID)
	updatedAtExpr := b.add(lastMessageUpdatedAt)
	newerIDExpr := b.add(lastMessageID)
	newerUpdatedAtExpr := b.add(lastMessageUpdatedAt)
	return fmt.Sprintf(`(
		EXISTS (
			SELECT 1 FROM messages
			WHERE messages.topic_id = %s
				AND %s
				AND messages.id = %s
				AND messages.updated_at = %s
		)
		AND NOT EXISTS (
			SELECT 1 FROM messages
			WHERE messages.topic_id = %s
				AND %s
				AND (
					messages.updated_at > %s
					OR (messages.updated_at = %s AND messages.id > %s)
				)
		)
	)`, topicExpr, topicSummaryEligibleMessageSQL, messageIDExpr, updatedAtExpr,
		topicExpr, topicSummaryEligibleMessageSQL, newerUpdatedAtExpr, newerUpdatedAtExpr, newerIDExpr)
}

// SnapshotTopicUsage mirrors TopicAnalysisModel.snapshotTopicUsage: the
// topic's rolled-up token/cost totals plus live message counts by role. Callers
// pass a topic they already resolved for the caller; returns nil when the topic
// no longer exists.
func (s *TopicAnalysisStore) SnapshotTopicUsage(
	ctx context.Context,
	topicID string,
) (*TopicUsageSnapshot, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("snapshot topic usage", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	topicExpr := b.add(topicID)
	var (
		topicModel    sql.NullString
		topicProvider sql.NullString
		totalCost     sql.NullFloat64
		inputTokens   sql.NullInt64
		outputTokens  sql.NullInt64
		totalTokens   sql.NullInt64
		llmCalls      sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT model, provider, total_cost::double precision,
			total_input_tokens, total_output_tokens, total_tokens,
			NULLIF(usage -> 'llm' ->> 'apiCalls', '')::int
		FROM topics WHERE id = %s LIMIT 1`, topicExpr,
	), b.args...).Scan(
		&topicModel, &topicProvider, &totalCost, &inputTokens, &outputTokens,
		&totalTokens, &llmCalls,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("snapshot topic usage", ctx, err)
	}
	snapshot := &TopicUsageSnapshot{
		LLMCalls:          nullableInt(llmCalls),
		TopicModel:        nullableString(topicModel),
		TopicProvider:     nullableString(topicProvider),
		TotalInputTokens:  nullableInt(inputTokens),
		TotalOutputTokens: nullableInt(outputTokens),
		TotalTokens:       nullableInt(totalTokens),
	}
	if totalCost.Valid {
		value := totalCost.Float64
		snapshot.TotalCost = &value
	}

	countBuilder := &queryBuilder{}
	countTopic := countBuilder.add(topicID)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT role, count(*) FROM messages
		WHERE messages.topic_id = %s AND messages.is_deleted IS NOT TRUE
		GROUP BY role`, countTopic,
	), countBuilder.args...)
	if err != nil {
		return nil, mapDBError("snapshot topic usage roles", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var role sql.NullString
		var count int64
		if err := rows.Scan(&role, &count); err != nil {
			return nil, mapDBError("scan topic usage role", ctx, err)
		}
		switch role.String {
		case "assistant":
			snapshot.AssistantMessages = count
		case "user":
			snapshot.UserMessages = count
		case "tool":
			snapshot.ToolCalls = count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic usage roles", ctx, err)
	}
	return snapshot, nil
}

// Save inserts or replaces the analysis for (topic, taxonomy version) while
// the analyzed message snapshot is still current. Returns nil when the fence
// rejects the write. Unlike the baseline, the target topic must also belong to
// the store's caller scope (native hardening).
func (s *TopicAnalysisStore) Save(
	ctx context.Context,
	params SaveTopicAnalysisParams,
) (*TopicAnalysisRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("save topic analysis", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("save topic analysis", "user id is required")
	}
	if strings.TrimSpace(params.TopicID) == "" ||
		strings.TrimSpace(params.LastMessageID) == "" ||
		strings.TrimSpace(params.Result.TaxonomyVersion) == "" ||
		strings.TrimSpace(params.Result.Category) == "" ||
		params.LastMessageUpdatedAt.IsZero() {
		return nil, invalidInputError("save topic analysis", "missing required analysis fields")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin save topic analysis transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	fenceBuilder := &queryBuilder{}
	fence := topicAnalysisSnapshotCurrentSQL(
		fenceBuilder, params.TopicID, params.LastMessageID, params.LastMessageUpdatedAt,
	)
	topicCheck := &queryBuilder{}
	topicExpr := topicCheck.add(params.TopicID)
	topicScope := topicCheck.topicOwnershipSQL(s.userID, s.workspaceID, false)
	fence = rebindPlaceholders(fence, len(topicCheck.args))
	checkArgs := append(append([]any{}, topicCheck.args...), fenceBuilder.args...)
	var current int
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM topics WHERE id = %s AND %s AND %s LIMIT 1`,
		topicExpr, topicScope, fence,
	), checkArgs...).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("check topic analysis snapshot", ctx, err)
	}

	usage := params.Usage
	if usage == nil {
		usage = &TopicUsageSnapshot{}
	}
	result := params.Result
	labelsArg, err := encodeJSONObjectArg(result.Labels)
	if err != nil {
		return nil, invalidInputError("save topic analysis", err.Error())
	}
	metadataArg, err := encodeJSONObjectArg(result.Metadata)
	if err != nil {
		return nil, invalidInputError("save topic analysis", err.Error())
	}

	workspaceValue := any(nil)
	if s.workspaceID != "" {
		workspaceValue = s.workspaceID
	}
	b := &queryBuilder{}
	placeholders := make([]string, 24)
	values := []any{
		params.TopicID, s.userID, workspaceValue,
		result.TaxonomyVersion, result.Category, nullableStringArg(result.SecondaryCategory),
		nullableStringArg(result.Intent), nullableStringArg(result.Outcome),
		labelsArg, metadataArg, nullableStringArg(result.Model), nullableStringArg(result.Provider),
		nullableStringArg(usage.TopicModel), nullableStringArg(usage.TopicProvider),
		nullableIntArg(usage.TotalTokens), nullableIntArg(usage.TotalInputTokens),
		nullableIntArg(usage.TotalOutputTokens), nullableFloatArg(usage.TotalCost),
		nullableIntArg(usage.LLMCalls), nonNullIntArg(usage.ToolCalls),
		nonNullIntArg(usage.UserMessages), nonNullIntArg(usage.AssistantMessages),
		params.LastMessageID, params.LastMessageUpdatedAt,
	}
	for i, value := range values {
		placeholders[i] = b.add(value)
	}
	updatedAtPlaceholder := b.add(s.now())
	conflictFenceBuilder := &queryBuilder{}
	conflictFence := topicAnalysisSnapshotCurrentSQL(
		conflictFenceBuilder, params.TopicID, params.LastMessageID, params.LastMessageUpdatedAt,
	)
	conflictFence = rebindPlaceholders(conflictFence, len(values)+1)
	b.args = append(b.args, conflictFenceBuilder.args...)

	query := fmt.Sprintf(`
		INSERT INTO topic_analyses (
			topic_id, user_id, workspace_id, taxonomy_version, category, secondary_category,
			intent, outcome, labels, metadata, model, provider, topic_model, topic_provider,
			total_tokens, total_input_tokens, total_output_tokens, total_cost, llm_calls,
			tool_calls, user_messages, assistant_messages, last_message_id,
			last_message_updated_at
		) VALUES (
			%s, %s, %s, %s, %s, %s,
			%s, %s, %s::jsonb, %s::jsonb, %s, %s, %s, %s,
			%s, %s, %s, %s, %s,
			%s, %s, %s, %s,
			%s
		)
		ON CONFLICT (topic_id, taxonomy_version) DO UPDATE SET
			category = EXCLUDED.category,
			secondary_category = EXCLUDED.secondary_category,
			intent = EXCLUDED.intent,
			outcome = EXCLUDED.outcome,
			labels = EXCLUDED.labels,
			metadata = EXCLUDED.metadata,
			model = EXCLUDED.model,
			provider = EXCLUDED.provider,
			topic_model = EXCLUDED.topic_model,
			topic_provider = EXCLUDED.topic_provider,
			total_tokens = EXCLUDED.total_tokens,
			total_input_tokens = EXCLUDED.total_input_tokens,
			total_output_tokens = EXCLUDED.total_output_tokens,
			total_cost = EXCLUDED.total_cost,
			llm_calls = EXCLUDED.llm_calls,
			tool_calls = EXCLUDED.tool_calls,
			user_messages = EXCLUDED.user_messages,
			assistant_messages = EXCLUDED.assistant_messages,
			last_message_id = EXCLUDED.last_message_id,
			last_message_updated_at = EXCLUDED.last_message_updated_at,
			updated_at = %s
		WHERE %s
		RETURNING %s`,
		placeholders[0], placeholders[1], placeholders[2], placeholders[3], placeholders[4], placeholders[5],
		placeholders[6], placeholders[7], placeholders[8], placeholders[9], placeholders[10], placeholders[11], placeholders[12], placeholders[13],
		placeholders[14], placeholders[15], placeholders[16], placeholders[17], placeholders[18],
		placeholders[19], placeholders[20], placeholders[21], placeholders[22], placeholders[23],
		updatedAtPlaceholder, conflictFence, topicAnalysisColumns,
	)
	rec, err := scanTopicAnalysis(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("save topic analysis", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit save topic analysis", ctx, err)
	}
	return rec, nil
}

// FindByTopic returns the caller-scoped analysis for (topic, taxonomy
// version), or nil when none matches the user/workspace scope.
func (s *TopicAnalysisStore) FindByTopic(
	ctx context.Context,
	topicID string,
	taxonomyVersion string,
) (*TopicAnalysisRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find topic analysis", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" || strings.TrimSpace(taxonomyVersion) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	conditions := []string{
		"topic_id = " + b.add(topicID),
		"taxonomy_version = " + b.add(taxonomyVersion),
	}
	if strings.TrimSpace(s.userID) != "" {
		conditions = append(conditions, "user_id = "+b.add(s.userID))
	} else {
		conditions = append(conditions, "user_id IS NULL")
	}
	if s.workspaceID != "" {
		conditions = append(conditions, "workspace_id = "+b.add(s.workspaceID))
	} else {
		conditions = append(conditions, "workspace_id IS NULL")
	}
	rec, err := scanTopicAnalysis(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM topic_analyses WHERE %s LIMIT 1`,
		topicAnalysisColumns, strings.Join(conditions, " AND "),
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find topic analysis", ctx, err)
	}
	return rec, nil
}

// FindByTopicVersion mirrors the baseline system-wide static
// TopicAnalysisModel.findByTopicVersion (no owner or workspace scope;
// authorization is the caller's job).
func (s *TopicAnalysisStore) FindByTopicVersion(
	ctx context.Context,
	topicID string,
	taxonomyVersion string,
) (*TopicAnalysisRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find topic analysis by version", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" || strings.TrimSpace(taxonomyVersion) == "" {
		return nil, nil
	}
	rec, err := scanTopicAnalysis(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM topic_analyses WHERE topic_id = $1 AND taxonomy_version = $2 LIMIT 1`,
		topicAnalysisColumns,
	), topicID, taxonomyVersion))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find topic analysis by version", ctx, err)
	}
	return rec, nil
}

// SetReview writes or clears one review source without touching the analysis
// fields or updated_at. Removing the last review clears the column to NULL.
// Returns nil when the topic has no analysis under that taxonomy version.
func (s *TopicAnalysisStore) SetReview(
	ctx context.Context,
	topicID string,
	taxonomyVersion string,
	source TopicAnalysisReviewSource,
	review map[string]any,
) (*TopicAnalysisRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("set topic analysis review", ctx); err != nil {
		return nil, err
	}
	if source != TopicAnalysisReviewSourceHuman && source != TopicAnalysisReviewSourceJudge {
		return nil, invalidInputError("set topic analysis review", "source must be human or judge")
	}
	if strings.TrimSpace(topicID) == "" || strings.TrimSpace(taxonomyVersion) == "" {
		return nil, invalidInputError("set topic analysis review", "topic id and taxonomy version are required")
	}
	b := &queryBuilder{}
	sourcePlaceholder := b.add(string(source))
	var reviewExpr string
	if review == nil {
		reviewExpr = fmt.Sprintf(`NULLIF(review - %s::text, '{}'::jsonb)`, sourcePlaceholder)
	} else {
		reviewJSON, err := encodeJSONArg(review)
		if err != nil {
			return nil, invalidInputError("set topic analysis review", err.Error())
		}
		reviewPlaceholder := b.add(reviewJSON)
		reviewExpr = fmt.Sprintf(
			`COALESCE(review, '{}'::jsonb) || jsonb_build_object(%s::text, %s::jsonb)`,
			sourcePlaceholder, reviewPlaceholder,
		)
	}
	topicPlaceholder := b.add(topicID)
	versionPlaceholder := b.add(taxonomyVersion)
	rec, err := scanTopicAnalysis(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE topic_analyses SET review = %s, updated_at = updated_at
		WHERE topic_id = %s AND taxonomy_version = %s
		RETURNING %s`, reviewExpr, topicPlaceholder, versionPlaceholder, topicAnalysisColumns),
		b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("set topic analysis review", ctx, err)
	}
	return rec, nil
}

const topicAnalysisUUIDPattern = `^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`

var topicAnalysisUUIDRegexp = regexp.MustCompile(topicAnalysisUUIDPattern)

// EncodeReviewedTopicAnalysisCursor encodes the (reviewedAt, id) keyset
// position as an opaque cursor.
func EncodeReviewedTopicAnalysisCursor(reviewedAt, id string) string {
	return reviewedAt + "_" + id
}

// DecodeReviewedTopicAnalysisCursor decodes a cursor produced by
// ListReviewed; ok is false for malformed cursors.
func DecodeReviewedTopicAnalysisCursor(cursor string) (reviewedAt string, id string, ok bool) {
	parts := strings.Split(cursor, "_")
	if len(parts) != 2 || parts[0] == "" || !topicAnalysisUUIDRegexp.MatchString(parts[1]) {
		return "", "", false
	}
	if _, err := time.Parse(time.RFC3339Nano, parts[0]); err != nil {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// ListReviewed returns one taxonomy version's reviewed analyses, newest review
// first, scoped to the store's user/workspace.
func (s *TopicAnalysisStore) ListReviewed(
	ctx context.Context,
	params ListReviewedTopicAnalysesParams,
) (ListReviewedTopicAnalysesResult, error) {
	if s == nil || s.db == nil {
		return ListReviewedTopicAnalysesResult{}, ErrNilDB
	}
	workspaceValue := any(nil)
	if s.workspaceID != "" {
		workspaceValue = s.workspaceID
	}
	return listReviewedTopicAnalyses(ctx, s.db, params, &topicAnalysisScope{
		userID:      s.userID,
		workspaceID: workspaceValue,
	})
}

// ListReviewedTopicAnalyses mirrors the baseline system-wide static
// TopicAnalysisModel.listReviewed (no owner or workspace scope).
func ListReviewedTopicAnalyses(
	ctx context.Context,
	db *sql.DB,
	params ListReviewedTopicAnalysesParams,
) (ListReviewedTopicAnalysesResult, error) {
	if db == nil {
		return ListReviewedTopicAnalysesResult{}, ErrNilDB
	}
	return listReviewedTopicAnalyses(ctx, db, params, nil)
}

type topicAnalysisScope struct {
	userID      string
	workspaceID any
}

func listReviewedTopicAnalyses(
	ctx context.Context,
	db *sql.DB,
	params ListReviewedTopicAnalysesParams,
	scope *topicAnalysisScope,
) (ListReviewedTopicAnalysesResult, error) {
	if err := contextError("list reviewed topic analyses", ctx); err != nil {
		return ListReviewedTopicAnalysesResult{}, err
	}
	if strings.TrimSpace(params.TaxonomyVersion) == "" {
		return ListReviewedTopicAnalysesResult{}, invalidInputError(
			"list reviewed topic analyses", "taxonomy version is required",
		)
	}
	if params.Limit <= 0 {
		return ListReviewedTopicAnalysesResult{}, invalidInputError(
			"list reviewed topic analyses", "limit must be positive",
		)
	}
	b := &queryBuilder{}
	versionPlaceholder := b.add(params.TaxonomyVersion)
	conditions := []string{"taxonomy_version = " + versionPlaceholder}
	var reviewedAtExpr string
	if params.Source != nil && strings.TrimSpace(*params.Source) != "" {
		source := strings.TrimSpace(*params.Source)
		sourcePlaceholder := b.add(source)
		reviewedAtExpr = fmt.Sprintf(`review -> %s::text ->> 'reviewedAt'`, sourcePlaceholder)
		conditions = append(conditions, fmt.Sprintf(
			`COALESCE(jsonb_exists(review, %s::text), false)`, sourcePlaceholder,
		))
	} else {
		reviewedAtExpr = `greatest(review -> 'human' ->> 'reviewedAt', review -> 'judge' ->> 'reviewedAt')`
		conditions = append(conditions, "review IS NOT NULL")
	}
	if scope != nil {
		conditions = append(conditions, "user_id = "+b.add(scope.userID))
		if scope.workspaceID != nil {
			conditions = append(conditions, "workspace_id = "+b.add(scope.workspaceID))
		} else {
			conditions = append(conditions, "workspace_id IS NULL")
		}
	}
	if params.Cursor != nil && strings.TrimSpace(*params.Cursor) != "" {
		afterReviewedAt, afterID, ok := DecodeReviewedTopicAnalysisCursor(*params.Cursor)
		if !ok {
			return ListReviewedTopicAnalysesResult{}, invalidInputError(
				"list reviewed topic analyses", "invalid reviewed analysis cursor",
			)
		}
		afterAtPlaceholder := b.add(afterReviewedAt)
		afterIDPlaceholder := b.add(afterID)
		conditions = append(conditions, fmt.Sprintf(
			`(%s < %s OR (%s = %s AND id < %s::uuid))`,
			reviewedAtExpr, afterAtPlaceholder, reviewedAtExpr, afterAtPlaceholder,
			afterIDPlaceholder,
		))
	}
	limitPlaceholder := b.add(params.Limit + 1)
	query := fmt.Sprintf(`
		SELECT %s, %s AS reviewed_at
		FROM topic_analyses
		WHERE %s
		ORDER BY %s DESC, id DESC
		LIMIT %s`,
		topicAnalysisColumns, reviewedAtExpr, strings.Join(conditions, " AND "),
		reviewedAtExpr, limitPlaceholder,
	)
	rows, err := db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return ListReviewedTopicAnalysesResult{}, mapDBError("list reviewed topic analyses", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*TopicAnalysisRecord, 0, params.Limit)
	reviewedAtValues := make([]string, 0, params.Limit)
	for rows.Next() {
		rec, scanErr := scanTopicAnalysisWithReviewedAt(rows)
		if scanErr != nil {
			return ListReviewedTopicAnalysesResult{}, mapDBError("scan reviewed topic analysis", ctx, scanErr)
		}
		items = append(items, rec.record)
		reviewedAtValues = append(reviewedAtValues, rec.reviewedAt)
	}
	if err := rows.Err(); err != nil {
		return ListReviewedTopicAnalysesResult{}, mapDBError("iterate reviewed topic analyses", ctx, err)
	}
	var nextCursor *string
	if len(items) > params.Limit {
		items = items[:params.Limit]
		last := items[len(items)-1]
		cursor := EncodeReviewedTopicAnalysisCursor(
			reviewedAtValues[len(items)-1], last.ID,
		)
		nextCursor = &cursor
	}
	return ListReviewedTopicAnalysesResult{Items: items, NextCursor: nextCursor}, nil
}

type scannedTopicAnalysis struct {
	record     *TopicAnalysisRecord
	reviewedAt string
}

func scanTopicAnalysisWithReviewedAt(row rowScanner) (*scannedTopicAnalysis, error) {
	// Reuse scanTopicAnalysis by scanning one extra trailing column manually.
	// database/sql scans into a fixed destination list, so mirror the columns
	// plus reviewed_at here.
	var (
		rec                  TopicAnalysisRecord
		workspaceID          sql.NullString
		secondaryCategory    sql.NullString
		intent               sql.NullString
		outcome              sql.NullString
		labelsRaw            []byte
		metadataRaw          []byte
		model                sql.NullString
		provider             sql.NullString
		topicModel           sql.NullString
		topicProvider        sql.NullString
		totalTokens          sql.NullInt64
		totalInputTokens     sql.NullInt64
		totalOutputTokens    sql.NullInt64
		totalCost            sql.NullFloat64
		llmCalls             sql.NullInt64
		toolCalls            sql.NullInt64
		userMessages         sql.NullInt64
		assistantMessages    sql.NullInt64
		lastMessageID        sql.NullString
		lastMessageUpdatedAt sql.NullTime
		reviewRaw            []byte
		reviewedAt           sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.TopicID, &rec.UserID, &workspaceID, &rec.TaxonomyVersion,
		&rec.Category, &secondaryCategory, &intent, &outcome, &labelsRaw, &metadataRaw,
		&model, &provider, &topicModel, &topicProvider, &totalTokens, &totalInputTokens,
		&totalOutputTokens, &totalCost, &llmCalls, &toolCalls, &userMessages,
		&assistantMessages, &lastMessageID, &lastMessageUpdatedAt, &rec.AccessedAt,
		&rec.CreatedAt, &rec.UpdatedAt, &reviewRaw, &reviewedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.SecondaryCategory = nullableString(secondaryCategory)
	rec.Intent = nullableString(intent)
	rec.Outcome = nullableString(outcome)
	rec.Model = nullableString(model)
	rec.Provider = nullableString(provider)
	rec.TopicModel = nullableString(topicModel)
	rec.TopicProvider = nullableString(topicProvider)
	rec.TotalTokens = nullableInt(totalTokens)
	rec.TotalInputTokens = nullableInt(totalInputTokens)
	rec.TotalOutputTokens = nullableInt(totalOutputTokens)
	if totalCost.Valid {
		value := totalCost.Float64
		rec.TotalCost = &value
	}
	rec.LLMCalls = nullableInt(llmCalls)
	rec.ToolCalls = nullableInt(toolCalls)
	rec.UserMessages = nullableInt(userMessages)
	rec.AssistantMessages = nullableInt(assistantMessages)
	rec.LastMessageID = nullableString(lastMessageID)
	rec.LastMessageUpdatedAt = nullableTime(lastMessageUpdatedAt)
	labels, err := decodeJSONObject(labelsRaw)
	if err != nil {
		return nil, err
	}
	rec.Labels = labels
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	review, err := decodeJSONObject(reviewRaw)
	if err != nil {
		return nil, err
	}
	rec.Review = review
	return &scannedTopicAnalysis{record: &rec, reviewedAt: reviewedAt.String}, nil
}

func nonNullIntArg(value int64) any { return value }

func rebindPlaceholders(query string, offset int) string {
	if offset == 0 {
		return query
	}
	re := regexp.MustCompile(`\$(\d+)`)
	return re.ReplaceAllStringFunc(query, func(match string) string {
		var index int
		_, _ = fmt.Sscanf(match, "$%d", &index)
		return fmt.Sprintf("$%d", index+offset)
	})
}
