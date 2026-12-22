package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Actions exposed by each workflow family (mirrors the legacy endpoints).
const (
	ActionMemoryHourly            = "hourly"
	ActionMemoryConsolidation     = "consolidation"
	ActionMemoryPersonaUpdate     = "persona-update"
	ActionMemoryPersonalityUpdate = "personality-update"
	ActionMemoryProcessUsers      = "process-users"
	ActionMemoryProcessUserTopics = "process-user-topics"
	ActionMemoryProcessTopics     = "process-topics"
	ActionMemoryProcessTopic      = "process-topic"

	ActionTopicAutoSummaryDispatch = "dispatch"
	ActionTopicAutoSummaryExecute  = "execute"

	ActionAgentEvalRunBenchmark           = "run-benchmark"
	ActionAgentEvalPaginateTestCases      = "paginate-test-cases"
	ActionAgentEvalExecuteTestCase        = "execute-test-case"
	ActionAgentEvalRunAgentTrajectory     = "run-agent-trajectory"
	ActionAgentEvalResumeAgentTrajectory  = "resume-agent-trajectory"
	ActionAgentEvalRunThreadTrajectory    = "run-thread-trajectory"
	ActionAgentEvalResumeThreadTrajectory = "resume-thread-trajectory"
	ActionAgentEvalFinalizeRun            = "finalize-run"
	ActionAgentEvalOnTrajectoryComplete   = "on-trajectory-complete"
	ActionAgentEvalOnThreadComplete       = "on-thread-complete"

	ActionAgentSignalRun                        = "run"
	ActionAgentSignalScheduleNightlyReview      = "cron-hourly-nightly-self-review"
	ActionAgentSignalPruneSignals               = "prune-signals"
	ActionAgentSignalPaginateNightlyReviewUsers = "paginate-nightly-review-users"
	ActionAgentSignalExecuteNightlyReviewUser   = "execute-nightly-review-user"

	ActionInboundWebhookSweep = "sweep"
	ActionInboundWebhookWake  = "wake"

	ActionExpertiseHistoryRun   = "run"
	ActionExpertiseHistoryTopic = "topic"

	ActionExpertiseRejectionRun = "run"

	ActionOnboardingUnderstandingProcessProviders       = "process-providers"
	ActionOnboardingUnderstandingProcessCollected       = "process-collected"
	ActionOnboardingUnderstandingProcessDetailedPersona = "process-detailed-persona"

	ActionOnboardingTaskRecommendationProcess = "process"

	ActionGoalAdvance = "advance"
	ActionGoalSweep   = "sweep"

	ActionTaskOnTopicComplete        = "on-topic-complete"
	ActionTaskOnCreatorComplete      = "on-creator-complete"
	ActionTaskHeartbeatTick          = "heartbeat-tick"
	ActionTaskScheduleDispatch       = "schedule-dispatch"
	ActionTaskScheduleExecute        = "schedule-execute"
	ActionTaskScheduledTopicDispatch = "scheduled-topic-dispatch"
	ActionTaskWatchdog               = "watchdog"

	ActionVerifyOnEvidenceComplete  = "on-evidence-complete"
	ActionVerifyOnOperationComplete = "on-operation-complete"
	ActionVerifyOnVerifierComplete  = "on-verifier-complete"
	ActionVerifySweep               = "sweep"

	ActionWidgetTick      = "tick"
	ActionWidgetRunWidget = "run-widget"

	ActionTrashPurge = "purge"
)

// Args is implemented by every typed workflow job payload. River serialises
// the concrete struct; UniqueKey is the only field tagged river:"unique" and is
// populated from ComputeKey before insertion.
type Args interface {
	queueJobArgs
	WorkflowName() WorkflowName
	ActionName() string
	ComputeKey() string
	WithKey(key string) Args
	Validate() error
}

// queueJobArgs mirrors queue.JobArgs without importing the alias into every
// method signature (Kind() string is the only method required).
type queueJobArgs interface {
	Kind() string
}

func validateAction(workflow WorkflowName, action string) error {
	spec, ok := SpecFor(workflow)
	if !ok {
		return fmt.Errorf("workflow: unknown workflow %q", workflow)
	}
	for _, allowed := range spec.Actions {
		if action == allowed {
			return nil
		}
	}
	return fmt.Errorf("workflow %s: unsupported action %q", workflow, action)
}

func requireFields(workflow WorkflowName, action string, pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if strings.TrimSpace(pairs[i+1]) == "" {
			return fmt.Errorf("workflow %s %s: %s is required", workflow, action, pairs[i])
		}
	}
	return nil
}

func joinKey(parts ...string) string {
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			clean = append(clean, part)
		}
	}
	return strings.Join(clean, ":")
}

// MemoryUserMemoryArgs covers memory-user-memory actions.
type MemoryUserMemoryArgs struct {
	UniqueKey   string   `json:"uniqueKey" river:"unique"`
	Action      string   `json:"action"`
	UserID      string   `json:"userId,omitempty"`
	WorkspaceID string   `json:"workspaceId,omitempty"`
	TopicID     string   `json:"topicId,omitempty"`
	TopicIDs    []string `json:"topicIds,omitempty"`
	AgentID     string   `json:"agentId,omitempty"`
	BatchID     string   `json:"batchId,omitempty"`
	Cursor      string   `json:"cursor,omitempty"`
	DryRun      bool     `json:"dryRun,omitempty"`
	Force       bool     `json:"force,omitempty"`
	Limit       int      `json:"limit,omitempty"`
}

func (MemoryUserMemoryArgs) Kind() string { return KindMemoryUserMemory }
func (MemoryUserMemoryArgs) WorkflowName() WorkflowName {
	return WorkflowMemoryUserMemory
}
func (a MemoryUserMemoryArgs) ActionName() string { return a.Action }
func (a MemoryUserMemoryArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a MemoryUserMemoryArgs) ComputeKey() string {
	if a.Action == ActionMemoryProcessTopic {
		return joinKey("topic", a.TopicID)
	}
	return joinKey("memory", a.Action, a.UserID, a.WorkspaceID, a.BatchID, a.AgentID, a.Cursor)
}
func (a MemoryUserMemoryArgs) Validate() error {
	if err := validateAction(WorkflowMemoryUserMemory, a.Action); err != nil {
		return err
	}
	switch a.Action {
	case ActionMemoryProcessTopic:
		return requireFields(WorkflowMemoryUserMemory, a.Action, "topicId", a.TopicID)
	case ActionMemoryProcessTopics:
		return requireFields(WorkflowMemoryUserMemory, a.Action, "batchId", a.BatchID, "userId", a.UserID)
	case ActionMemoryPersonaUpdate, ActionMemoryPersonalityUpdate:
		return requireFields(WorkflowMemoryUserMemory, a.Action, "userId", a.UserID, "agentId", a.AgentID)
	default:
		return nil
	}
}

// TopicAutoSummaryArgs covers topic-auto-summary actions.
type TopicAutoSummaryArgs struct {
	UniqueKey       string `json:"uniqueKey" river:"unique"`
	Action          string `json:"action"`
	TopicID         string `json:"topicId,omitempty"`
	UserID          string `json:"userId,omitempty"`
	WorkspaceID     string `json:"workspaceId,omitempty"`
	Force           bool   `json:"force,omitempty"`
	DryRun          bool   `json:"dryRun,omitempty"`
	CursorID        string `json:"cursorId,omitempty"`
	CursorUpdatedAt string `json:"cursorUpdatedAt,omitempty"`
	IdleMinutes     int    `json:"idleMinutes,omitempty"`
	LookbackHours   int    `json:"lookbackHours,omitempty"`
	MaxTopics       int    `json:"maxTopics,omitempty"`
	PageSize        int    `json:"pageSize,omitempty"`
	Processed       int    `json:"processed,omitempty"`
}

func (TopicAutoSummaryArgs) Kind() string { return KindTopicAutoSummary }
func (TopicAutoSummaryArgs) WorkflowName() WorkflowName {
	return WorkflowTopicAutoSummary
}
func (a TopicAutoSummaryArgs) ActionName() string { return a.Action }
func (a TopicAutoSummaryArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a TopicAutoSummaryArgs) ComputeKey() string {
	if a.Action == ActionTopicAutoSummaryExecute {
		return joinKey("topic", a.TopicID)
	}
	return joinKey("dispatch", a.CursorID, a.CursorUpdatedAt)
}
func (a TopicAutoSummaryArgs) Validate() error {
	if err := validateAction(WorkflowTopicAutoSummary, a.Action); err != nil {
		return err
	}
	if a.Action == ActionTopicAutoSummaryExecute {
		return requireFields(WorkflowTopicAutoSummary, a.Action, "topicId", a.TopicID, "userId", a.UserID)
	}
	return nil
}

// AgentEvalRunArgs covers agent-eval-run actions.
type AgentEvalRunArgs struct {
	UniqueKey           string   `json:"uniqueKey" river:"unique"`
	Action              string   `json:"action"`
	RunID               string   `json:"runId,omitempty"`
	UserID              string   `json:"userId,omitempty"`
	WorkspaceID         string   `json:"workspaceId,omitempty"`
	TestCaseID          string   `json:"testCaseId,omitempty"`
	TestCaseIDs         []string `json:"testCaseIds,omitempty"`
	Cursor              string   `json:"cursor,omitempty"`
	DryRun              bool     `json:"dryRun,omitempty"`
	Force               bool     `json:"force,omitempty"`
	TopicID             string   `json:"topicId,omitempty"`
	ThreadID            string   `json:"threadId,omitempty"`
	OperationID         string   `json:"operationId,omitempty"`
	ExecutionID         string   `json:"executionId,omitempty"`
	ExpectedExecutionID string   `json:"expectedExecutionId,omitempty"`
	ParentMessageID     string   `json:"parentMessageId,omitempty"`
	AppContextTopicID   string   `json:"appContextTopicId,omitempty"`
	AppContextThreadID  string   `json:"appContextThreadId,omitempty"`
	Status              string   `json:"status,omitempty"`
	Reason              string   `json:"reason,omitempty"`
	ErrorMessage        string   `json:"errorMessage,omitempty"`
	TotalTokens         int      `json:"totalTokens,omitempty"`
	Steps               int      `json:"steps,omitempty"`
	ToolCalls           int      `json:"toolCalls,omitempty"`
	LLMCalls            int64    `json:"llmCalls,omitempty"`
	Cost                float64  `json:"cost,omitempty"`
	DurationMs          int64    `json:"durationMs,omitempty"`
	MaxSteps            int      `json:"maxSteps,omitempty"`
	TargetAgentID       string   `json:"targetAgentId,omitempty"`
	CaseID              string   `json:"caseId,omitempty"`
	EnvPrompt           string   `json:"envPrompt,omitempty"`
	Environment         []byte   `json:"environment,omitempty"`
}

func (AgentEvalRunArgs) Kind() string               { return KindAgentEvalRun }
func (AgentEvalRunArgs) WorkflowName() WorkflowName { return WorkflowAgentEvalRun }
func (a AgentEvalRunArgs) ActionName() string       { return a.Action }
func (a AgentEvalRunArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a AgentEvalRunArgs) ComputeKey() string {
	return joinKey("agent-eval", a.Action, a.RunID, a.TestCaseID, strings.Join(a.TestCaseIDs, ","), a.ExecutionID, a.Cursor)
}
func (a AgentEvalRunArgs) Validate() error {
	if err := validateAction(WorkflowAgentEvalRun, a.Action); err != nil {
		return err
	}
	switch a.Action {
	case ActionAgentEvalRunBenchmark, ActionAgentEvalPaginateTestCases, ActionAgentEvalFinalizeRun:
		return requireFields(WorkflowAgentEvalRun, a.Action, "runId", a.RunID, "userId", a.UserID)
	case ActionAgentEvalExecuteTestCase, ActionAgentEvalRunAgentTrajectory,
		ActionAgentEvalRunThreadTrajectory:
		return requireFields(WorkflowAgentEvalRun, a.Action,
			"runId", a.RunID, "userId", a.UserID, "testCaseId", a.TestCaseID)
	case ActionAgentEvalOnTrajectoryComplete, ActionAgentEvalOnThreadComplete:
		return requireFields(WorkflowAgentEvalRun, a.Action,
			"runId", a.RunID, "userId", a.UserID, "operationId", a.OperationID)
	case ActionAgentEvalResumeAgentTrajectory, ActionAgentEvalResumeThreadTrajectory:
		return requireFields(WorkflowAgentEvalRun, a.Action,
			"runId", a.RunID, "userId", a.UserID, "testCaseId", a.TestCaseID, "executionId", a.ExecutionID)
	default:
		return nil
	}
}

// AgentSignalArgs covers agent-signal actions.
type AgentSignalArgs struct {
	UniqueKey       string          `json:"uniqueKey" river:"unique"`
	Action          string          `json:"action"`
	UserID          string          `json:"userId,omitempty"`
	WorkspaceID     string          `json:"workspaceId,omitempty"`
	AgentID         string          `json:"agentId,omitempty"`
	SourceType      string          `json:"sourceType,omitempty"`
	SourceEventID   string          `json:"sourceEventId,omitempty"`
	DedupeKey       string          `json:"dedupeKey,omitempty"`
	SourceEvent     json.RawMessage `json:"sourceEvent,omitempty"`
	Cursor          string          `json:"cursor,omitempty"`
	Limit           int             `json:"limit,omitempty"`
	DryRun          bool            `json:"dryRun,omitempty"`
	NightlyReviewAt string          `json:"nightlyReviewAt,omitempty"`
}

func (AgentSignalArgs) Kind() string               { return KindAgentSignal }
func (AgentSignalArgs) WorkflowName() WorkflowName { return WorkflowAgentSignal }
func (a AgentSignalArgs) ActionName() string       { return a.Action }
func (a AgentSignalArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a AgentSignalArgs) ComputeKey() string {
	if strings.TrimSpace(a.DedupeKey) != "" {
		return joinKey("event", a.DedupeKey)
	}
	if a.SourceType != "" || a.SourceEventID != "" {
		return joinKey("event", a.SourceType, a.SourceEventID)
	}
	return joinKey("agent-signal", a.Action, a.UserID, a.Cursor, a.NightlyReviewAt)
}
func (a AgentSignalArgs) Validate() error {
	if err := validateAction(WorkflowAgentSignal, a.Action); err != nil {
		return err
	}
	switch a.Action {
	case ActionAgentSignalRun:
		return requireFields(WorkflowAgentSignal, a.Action, "userId", a.UserID)
	case ActionAgentSignalExecuteNightlyReviewUser:
		return requireFields(WorkflowAgentSignal, a.Action, "userId", a.UserID)
	default:
		return nil
	}
}

// InboundWebhookArgs covers inbound-webhook actions.
type InboundWebhookArgs struct {
	UniqueKey   string `json:"uniqueKey" river:"unique"`
	Action      string `json:"action"`
	WebhookID   string `json:"webhookId,omitempty"`
	Attempt     int    `json:"attempt,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	SweepSlot   string `json:"sweepSlot,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
}

func (InboundWebhookArgs) Kind() string               { return KindInboundWebhook }
func (InboundWebhookArgs) WorkflowName() WorkflowName { return WorkflowInboundWebhook }
func (a InboundWebhookArgs) ActionName() string       { return a.Action }
func (a InboundWebhookArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a InboundWebhookArgs) ComputeKey() string {
	if a.Action == ActionInboundWebhookWake {
		return joinKey("wake", a.WebhookID)
	}
	return joinKey("sweep", a.SweepSlot)
}
func (a InboundWebhookArgs) Validate() error {
	if err := validateAction(WorkflowInboundWebhook, a.Action); err != nil {
		return err
	}
	if a.Action == ActionInboundWebhookWake {
		return requireFields(WorkflowInboundWebhook, a.Action, "webhookId", a.WebhookID)
	}
	return nil
}

// ExpertiseHistoryArgs covers expertise-history actions.
type ExpertiseHistoryArgs struct {
	UniqueKey            string   `json:"uniqueKey" river:"unique"`
	Action               string   `json:"action"`
	UserID               string   `json:"userId,omitempty"`
	WorkspaceID          string   `json:"workspaceId,omitempty"`
	AgentID              string   `json:"agentId,omitempty"`
	TopicID              string   `json:"topicId,omitempty"`
	TopicIDs             []string `json:"topicIds,omitempty"`
	CursorTopicID        string   `json:"cursorTopicId,omitempty"`
	CursorLastActivityAt string   `json:"cursorLastActivityAt,omitempty"`
}

func (ExpertiseHistoryArgs) Kind() string               { return KindExpertiseHistory }
func (ExpertiseHistoryArgs) WorkflowName() WorkflowName { return WorkflowExpertiseHistory }
func (a ExpertiseHistoryArgs) ActionName() string       { return a.Action }
func (a ExpertiseHistoryArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a ExpertiseHistoryArgs) ComputeKey() string {
	if a.Action == ActionExpertiseHistoryTopic {
		return joinKey("topic", a.AgentID, a.TopicID)
	}
	return joinKey("history", a.UserID, a.WorkspaceID, a.AgentID, a.CursorTopicID)
}
func (a ExpertiseHistoryArgs) Validate() error {
	if err := validateAction(WorkflowExpertiseHistory, a.Action); err != nil {
		return err
	}
	switch a.Action {
	case ActionExpertiseHistoryRun:
		return requireFields(WorkflowExpertiseHistory, a.Action,
			"userId", a.UserID, "agentId", a.AgentID)
	case ActionExpertiseHistoryTopic:
		return requireFields(WorkflowExpertiseHistory, a.Action,
			"userId", a.UserID, "agentId", a.AgentID, "topicId", a.TopicID)
	default:
		return nil
	}
}

// ExpertiseRejectionArgs covers expertise-rejection actions.
type ExpertiseRejectionArgs struct {
	UniqueKey    string `json:"uniqueKey" river:"unique"`
	Action       string `json:"action"`
	AcceptanceID string `json:"acceptanceId,omitempty"`
	VerifyRunID  string `json:"verifyRunId,omitempty"`
	UserID       string `json:"userId,omitempty"`
	WorkspaceID  string `json:"workspaceId,omitempty"`
}

func (ExpertiseRejectionArgs) Kind() string               { return KindExpertiseRejection }
func (ExpertiseRejectionArgs) WorkflowName() WorkflowName { return WorkflowExpertiseRejection }
func (a ExpertiseRejectionArgs) ActionName() string       { return a.Action }
func (a ExpertiseRejectionArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a ExpertiseRejectionArgs) ComputeKey() string {
	catalog := a.WorkspaceID
	if catalog == "" {
		catalog = a.UserID
	}
	return joinKey("rejection", catalog, a.AcceptanceID, a.VerifyRunID)
}
func (a ExpertiseRejectionArgs) Validate() error {
	if err := validateAction(WorkflowExpertiseRejection, a.Action); err != nil {
		return err
	}
	return requireFields(WorkflowExpertiseRejection, a.Action,
		"acceptanceId", a.AcceptanceID, "verifyRunId", a.VerifyRunID, "userId", a.UserID)
}

// OnboardingUnderstandingArgs covers onboarding-understanding actions.
type OnboardingUnderstandingArgs struct {
	UniqueKey   string          `json:"uniqueKey" river:"unique"`
	Action      string          `json:"action"`
	UserID      string          `json:"userId,omitempty"`
	WorkspaceID string          `json:"workspaceId,omitempty"`
	SessionID   string          `json:"sessionId,omitempty"`
	Fingerprint string          `json:"fingerprint,omitempty"`
	Providers   []string        `json:"providers,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

func (OnboardingUnderstandingArgs) Kind() string { return KindOnboardingUnderstanding }
func (OnboardingUnderstandingArgs) WorkflowName() WorkflowName {
	return WorkflowOnboardingUnderstanding
}
func (a OnboardingUnderstandingArgs) ActionName() string { return a.Action }
func (a OnboardingUnderstandingArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a OnboardingUnderstandingArgs) ComputeKey() string {
	scope := a.Fingerprint
	if scope == "" {
		scope = a.SessionID
	}
	return joinKey("onboarding-understanding", a.UserID, a.Action, scope)
}
func (a OnboardingUnderstandingArgs) Validate() error {
	if err := validateAction(WorkflowOnboardingUnderstanding, a.Action); err != nil {
		return err
	}
	return requireFields(WorkflowOnboardingUnderstanding, a.Action, "userId", a.UserID)
}

// OnboardingTaskRecommendationArgs covers onboarding-task-recommendation.
type OnboardingTaskRecommendationArgs struct {
	UniqueKey   string `json:"uniqueKey" river:"unique"`
	Action      string `json:"action"`
	UserID      string `json:"userId,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

func (OnboardingTaskRecommendationArgs) Kind() string {
	return KindOnboardingTaskRecommendation
}
func (OnboardingTaskRecommendationArgs) WorkflowName() WorkflowName {
	return WorkflowOnboardingTaskRecommendation
}
func (a OnboardingTaskRecommendationArgs) ActionName() string { return a.Action }
func (a OnboardingTaskRecommendationArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a OnboardingTaskRecommendationArgs) ComputeKey() string {
	scope := a.Fingerprint
	if scope == "" {
		scope = a.SessionID
	}
	return joinKey("onboarding-task-recommendation", a.UserID, scope)
}
func (a OnboardingTaskRecommendationArgs) Validate() error {
	if err := validateAction(WorkflowOnboardingTaskRecommendation, a.Action); err != nil {
		return err
	}
	return requireFields(WorkflowOnboardingTaskRecommendation, a.Action,
		"userId", a.UserID, "fingerprint", a.Fingerprint)
}

// GoalArgs covers goal actions.
type GoalArgs struct {
	UniqueKey    string `json:"uniqueKey" river:"unique"`
	Action       string `json:"action"`
	GoalID       string `json:"goalId,omitempty"`
	UserID       string `json:"userId,omitempty"`
	WorkspaceID  string `json:"workspaceId,omitempty"`
	Trigger      string `json:"trigger,omitempty"`
	DryRun       bool   `json:"dryRun,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	StaleAfterMs int64  `json:"staleAfterMs,omitempty"`
	SweepSlot    string `json:"sweepSlot,omitempty"`
}

func (GoalArgs) Kind() string               { return KindGoal }
func (GoalArgs) WorkflowName() WorkflowName { return WorkflowGoal }
func (a GoalArgs) ActionName() string       { return a.Action }
func (a GoalArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a GoalArgs) ComputeKey() string {
	if a.Action == ActionGoalAdvance {
		return joinKey("goal", a.GoalID, a.Trigger)
	}
	return joinKey("sweep", a.SweepSlot)
}
func (a GoalArgs) Validate() error {
	if err := validateAction(WorkflowGoal, a.Action); err != nil {
		return err
	}
	if a.Action == ActionGoalAdvance {
		return requireFields(WorkflowGoal, a.Action, "goalId", a.GoalID, "userId", a.UserID)
	}
	return nil
}

// TaskArgs covers task actions.
type TaskArgs struct {
	UniqueKey        string `json:"uniqueKey" river:"unique"`
	Action           string `json:"action"`
	TaskID           string `json:"taskId,omitempty"`
	TaskIdentifier   string `json:"taskIdentifier,omitempty"`
	UserID           string `json:"userId,omitempty"`
	WorkspaceID      string `json:"workspaceId,omitempty"`
	TopicID          string `json:"topicId,omitempty"`
	OperationID      string `json:"operationId,omitempty"`
	Reason           string `json:"reason,omitempty"`
	RunTrigger       string `json:"runTrigger,omitempty"`
	TickToken        string `json:"tickToken,omitempty"`
	ExecutionID      string `json:"executionId,omitempty"`
	HookID           string `json:"hookId,omitempty"`
	HookType         string `json:"hookType,omitempty"`
	ErrorType        string `json:"errorType,omitempty"`
	ErrorCategory    string `json:"errorCategory,omitempty"`
	ErrorMessage     string `json:"errorMessage,omitempty"`
	LastAssistantMsg string `json:"lastAssistantMessage,omitempty"`
	DryRun           bool   `json:"dryRun,omitempty"`
	Limit            int    `json:"limit,omitempty"`
	SweepSlot        string `json:"sweepSlot,omitempty"`
}

func (TaskArgs) Kind() string               { return KindTask }
func (TaskArgs) WorkflowName() WorkflowName { return WorkflowTask }
func (a TaskArgs) ActionName() string       { return a.Action }
func (a TaskArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a TaskArgs) ComputeKey() string {
	subject := a.OperationID
	if subject == "" {
		subject = a.TickToken
	}
	if subject == "" {
		subject = a.TopicID
	}
	if subject == "" {
		subject = a.SweepSlot
	}
	return joinKey("task", a.Action, a.TaskID, subject)
}
func (a TaskArgs) Validate() error {
	if err := validateAction(WorkflowTask, a.Action); err != nil {
		return err
	}
	switch a.Action {
	case ActionTaskOnTopicComplete:
		return requireFields(WorkflowTask, a.Action,
			"taskId", a.TaskID, "userId", a.UserID, "operationId", a.OperationID)
	case ActionTaskHeartbeatTick:
		return requireFields(WorkflowTask, a.Action, "taskId", a.TaskID, "userId", a.UserID)
	case ActionTaskOnCreatorComplete:
		return requireFields(WorkflowTask, a.Action, "taskId", a.TaskID, "userId", a.UserID)
	default:
		return nil
	}
}

// VerifyArgs covers verify actions.
type VerifyArgs struct {
	UniqueKey         string `json:"uniqueKey" river:"unique"`
	Action            string `json:"action"`
	UserID            string `json:"userId,omitempty"`
	WorkspaceID       string `json:"workspaceId,omitempty"`
	ParentOperationID string `json:"parentOperationId,omitempty"`
	Deliverable       string `json:"deliverable,omitempty"`
	Goal              string `json:"goal,omitempty"`
	OperationID       string `json:"operationId,omitempty"`
	VerifierOpID      string `json:"verifierOperationId,omitempty"`
	RunID             string `json:"runId,omitempty"`
	EvidenceID        string `json:"evidenceId,omitempty"`
	Status            string `json:"status,omitempty"`
	Reason            string `json:"reason,omitempty"`
	DryRun            bool   `json:"dryRun,omitempty"`
	Limit             int    `json:"limit,omitempty"`
	SweepSlot         string `json:"sweepSlot,omitempty"`
}

func (VerifyArgs) Kind() string               { return KindVerify }
func (VerifyArgs) WorkflowName() WorkflowName { return WorkflowVerify }
func (a VerifyArgs) ActionName() string       { return a.Action }
func (a VerifyArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a VerifyArgs) ComputeKey() string {
	if a.Action == ActionVerifySweep {
		return joinKey("sweep", a.SweepSlot)
	}
	return joinKey("verify", a.Action, a.ParentOperationID, a.OperationID, a.RunID)
}
func (a VerifyArgs) Validate() error {
	if err := validateAction(WorkflowVerify, a.Action); err != nil {
		return err
	}
	switch a.Action {
	case ActionVerifyOnEvidenceComplete:
		return requireFields(WorkflowVerify, a.Action,
			"userId", a.UserID, "parentOperationId", a.ParentOperationID)
	case ActionVerifyOnOperationComplete, ActionVerifyOnVerifierComplete:
		return requireFields(WorkflowVerify, a.Action,
			"userId", a.UserID, "operationId", a.OperationID)
	default:
		return nil
	}
}

// WidgetArgs covers widget actions.
type WidgetArgs struct {
	UniqueKey      string `json:"uniqueKey" river:"unique"`
	Action         string `json:"action"`
	WidgetID       string `json:"widgetId,omitempty"`
	UserID         string `json:"userId,omitempty"`
	WorkspaceID    string `json:"workspaceId,omitempty"`
	RunID          string `json:"runId,omitempty"`
	Slot           string `json:"slot,omitempty"`
	LeaseStartedAt string `json:"leaseStartedAt,omitempty"`
	DryRun         bool   `json:"dryRun,omitempty"`
	Limit          int    `json:"limit,omitempty"`
}

func (WidgetArgs) Kind() string               { return KindWidget }
func (WidgetArgs) WorkflowName() WorkflowName { return WorkflowWidget }
func (a WidgetArgs) ActionName() string       { return a.Action }
func (a WidgetArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a WidgetArgs) ComputeKey() string {
	if a.Action == ActionWidgetRunWidget && a.RunID != "" {
		return joinKey("widget-run", a.RunID, a.LeaseStartedAt)
	}
	return joinKey("widget", a.WidgetID, a.Slot)
}
func (a WidgetArgs) Validate() error {
	if err := validateAction(WorkflowWidget, a.Action); err != nil {
		return err
	}
	switch a.Action {
	case ActionWidgetTick:
		return requireFields(WorkflowWidget, a.Action, "slot", a.Slot)
	case ActionWidgetRunWidget:
		return requireFields(WorkflowWidget, a.Action, "widgetId", a.WidgetID)
	default:
		return nil
	}
}

// TrashArgs covers trash actions.
type TrashArgs struct {
	UniqueKey string `json:"uniqueKey" river:"unique"`
	Action    string `json:"action"`
	Limit     int    `json:"limit,omitempty"`
	SweepSlot string `json:"sweepSlot,omitempty"`
	DryRun    bool   `json:"dryRun,omitempty"`
}

func (TrashArgs) Kind() string               { return KindTrash }
func (TrashArgs) WorkflowName() WorkflowName { return WorkflowTrash }
func (a TrashArgs) ActionName() string       { return a.Action }
func (a TrashArgs) WithKey(key string) Args {
	a.UniqueKey = key
	return a
}
func (a TrashArgs) ComputeKey() string {
	return joinKey("purge", a.SweepSlot)
}
func (a TrashArgs) Validate() error {
	return validateAction(WorkflowTrash, a.Action)
}

// DecodeArgs decodes a stored payload back into its typed Args value.
func DecodeArgs(kind string, payload []byte) (Args, error) {
	var target Args
	switch kind {
	case KindMemoryUserMemory:
		target = &MemoryUserMemoryArgs{}
	case KindTopicAutoSummary:
		target = &TopicAutoSummaryArgs{}
	case KindAgentEvalRun:
		target = &AgentEvalRunArgs{}
	case KindAgentSignal:
		target = &AgentSignalArgs{}
	case KindInboundWebhook:
		target = &InboundWebhookArgs{}
	case KindExpertiseHistory:
		target = &ExpertiseHistoryArgs{}
	case KindExpertiseRejection:
		target = &ExpertiseRejectionArgs{}
	case KindOnboardingUnderstanding:
		target = &OnboardingUnderstandingArgs{}
	case KindOnboardingTaskRecommendation:
		target = &OnboardingTaskRecommendationArgs{}
	case KindGoal:
		target = &GoalArgs{}
	case KindTask:
		target = &TaskArgs{}
	case KindVerify:
		target = &VerifyArgs{}
	case KindWidget:
		target = &WidgetArgs{}
	case KindTrash:
		target = &TrashArgs{}
	default:
		return nil, fmt.Errorf("workflow: unknown job kind %q", kind)
	}
	if len(payload) == 0 {
		return nil, errors.New("workflow: empty job payload")
	}
	if err := json.Unmarshal(payload, target); err != nil {
		return nil, fmt.Errorf("workflow: decode %s payload: %w", kind, err)
	}
	// Return the concrete value type (not pointer) to match the types workers
	// receive from River and to satisfy value-receiver Args methods uniformly.
	switch v := target.(type) {
	case *MemoryUserMemoryArgs:
		return *v, nil
	case *TopicAutoSummaryArgs:
		return *v, nil
	case *AgentEvalRunArgs:
		return *v, nil
	case *AgentSignalArgs:
		return *v, nil
	case *InboundWebhookArgs:
		return *v, nil
	case *ExpertiseHistoryArgs:
		return *v, nil
	case *ExpertiseRejectionArgs:
		return *v, nil
	case *OnboardingUnderstandingArgs:
		return *v, nil
	case *OnboardingTaskRecommendationArgs:
		return *v, nil
	case *GoalArgs:
		return *v, nil
	case *TaskArgs:
		return *v, nil
	case *VerifyArgs:
		return *v, nil
	case *WidgetArgs:
		return *v, nil
	case *TrashArgs:
		return *v, nil
	default:
		return nil, fmt.Errorf("workflow: unsupported decoded args %T", target)
	}
}
