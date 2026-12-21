package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// CountTopicsParams mirrors the optional filters accepted by baseline
// topic.countTopics / TopicModel.count. StartDate, EndDate and Range are
// parsed as RFC 3339 timestamps or YYYY-MM-DD dates; unparseable values are
// ignored, matching dayjs(date).isValid() guards in the baseline.
type CountTopicsParams struct {
	AgentID     *string
	ContainerID *string
	StartDate   *string
	EndDate     *string
	// Range mirrors Zod's [start, end] tuple. An empty slice or nil means no
	// range filter; any other length is rejected by the API layer.
	Range []string
}

// TopicRankItem mirrors TopicRankItem in @lobechat/types.
type TopicRankItem struct {
	ID      string
	Title   *string
	AgentID *string
	Count   int64
}

// RecentTopicAgent is the agent summary attached to a recent topic.
type RecentTopicAgent struct {
	ID              string
	Title           *string
	Avatar          *string
	BackgroundColor *string
}

// RecentTopicGroupMember is one member avatar in a recent group topic.
type RecentTopicGroupMember struct {
	Avatar          *string
	BackgroundColor *string
}

// RecentTopicGroup mirrors RecentTopicGroup in @lobechat/types.
type RecentTopicGroup struct {
	ID      string
	Title   *string
	Members []RecentTopicGroupMember
}

// RecentTopic mirrors RecentTopic in @lobechat/types.
type RecentTopic struct {
	ID        string
	Title     *string
	Type      string
	UpdatedAt time.Time
	Agent     *RecentTopicAgent
	Group     *RecentTopicGroup
}

// TopicKeywordScope mirrors TopicKeywordScope in
// packages/database/src/models/topic/types.ts. GroupID wins over AgentID,
// which wins over ContainerSet; an unset container matches topics without a
// session or group, while ContainerSet=false applies no scope filter.
type TopicKeywordScope struct {
	AgentID      *string
	GroupID      *string
	ContainerID  *string
	ContainerSet bool
	OnlyMine     bool
}

// TranscriptMessage mirrors one row returned by
// MessageModel.queryTopicTranscript.
type TranscriptMessage struct {
	ID             string
	Role           string
	Content        *string
	AgentID        *string
	Error          any
	Metadata       map[string]any
	Model          *string
	Provider       *string
	Reasoning      any
	Tools          any
	Usage          map[string]any
	MessageGroupID *string
	ParentID       *string
	ThreadID       *string
	ToolCallID     *string
	PluginError    any
	CreatedAt      time.Time
}

// TranscriptResult is one page of a topic transcript plus its total.
type TranscriptResult struct {
	Items []TranscriptMessage
	Total int64
}

// ResolvedConversationContext is the minimal agent/session identity resolved
// from a caller-supplied agent or session id (baseline resolveContext).
type ResolvedConversationContext struct {
	AgentID   *string
	SessionID *string
}

// AgentOperationRecord is the subset of public.agent_operations needed by the
// topic operation read and settle guards.
type AgentOperationRecord struct {
	ID          string
	UserID      string
	WorkspaceID *string
	TopicID     *string
	Status      string
	Model       *string
	Provider    *string
}

// BatchMoveTopicsResult mirrors the baseline topic.batchMoveTopics response:
// moved topic ids plus the goal ids whose handoff followed the moved topics.
type BatchMoveTopicsResult struct {
	MovedTopicIDs []string
	MovedGoalIDs  []string
}

// UpdateModelPinInput mirrors topic.updateTopicModel input.
type UpdateModelPinInput struct {
	Model        string
	Provider     string
	HeteroEffort *string
	HeteroSpeed  *string
	ReasoningRaw any
	HasReasoning bool
}

// CancelRateLimitResult mirrors TopicModel.cancelRateLimitContinuation:
// Status is cancelled, unchanged or busy; Metadata is the new metadata when
// cancelled.
type CancelRateLimitResult struct {
	Status   string
	Metadata map[string]any
}

// SettleRunningOperationResult mirrors TopicModel.settleRunningOperation plus
// the router's ownership pre-check.
type SettleRunningOperationResult struct {
	Status             string // missing, settled, corrected, conflict, in_flight, not_owner
	ActiveOperationID  *string
	OperationStatus    *string
	AssistantMessageID *string
	ThreadID           *string
	OrchestrationRole  *string
	Hooks              any
}

// WorktreeCleanupResultInput mirrors OwnedWorktreeCleanupResult.
type WorktreeCleanupResultInput struct {
	Outcome            string
	Branch             *string
	DirtyFiles         *int
	Error              *string
	Outdated           bool
	UnpushedSubmodules *int
}

// WorktreeRestoreResult mirrors OwnedWorktreeRestoreResult.
type WorktreeRestoreResult struct {
	Branch  *string
	Error   *string
	Outcome string
	// Outdated mirrors the server-only flag a device returns when it predates
	// owned-worktree RPCs.
	Outdated bool
}

// parseTopicDateFilter parses RFC 3339 timestamps and YYYY-MM-DD dates. Date
// only values parse as UTC midnight, matching dayjs(new Date('YYYY-MM-DD')).
func parseTopicDateFilter(value string) (time.Time, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return parsed, true
	}
	if parsed, err := time.Parse("2006-01-02", trimmed); err == nil {
		return parsed.UTC(), true
	}
	if parsed, err := time.Parse("2006-01-02 15:04:05", trimmed); err == nil {
		return parsed.UTC(), true
	}
	return time.Time{}, false
}

func topicDateEndBound(raw string) (time.Time, bool) {
	parsed, ok := parseTopicDateFilter(raw)
	if !ok {
		return time.Time{}, false
	}
	if len(strings.TrimSpace(raw)) == len("2006-01-02") {
		return parsed.AddDate(0, 0, 1), true
	}
	return parsed, true
}

// cloneMetadataMap returns a shallow copy of a JSON object map.
func cloneMetadataMap(metadata map[string]any) map[string]any {
	if metadata == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(metadata))
	for key, value := range metadata {
		out[key] = value
	}
	return out
}

func stringField(object map[string]any, key string) (string, bool) {
	if object == nil {
		return "", false
	}
	value, ok := object[key]
	if !ok {
		return "", false
	}
	str, ok := value.(string)
	return str, ok
}

func objectField(object map[string]any, key string) (map[string]any, bool) {
	if object == nil {
		return nil, false
	}
	value, ok := object[key]
	if !ok {
		return nil, false
	}
	obj, ok := value.(map[string]any)
	return obj, ok
}

func encodeJSONArg(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func decodeJSONAny(raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func nullStringArg(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

// jsTruthy mirrors JavaScript truthiness for jq-like metadata values.
func jsTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case float64:
		return typed != 0
	case int64:
		return typed != 0
	case int:
		return typed != 0
	default:
		return true
	}
}
