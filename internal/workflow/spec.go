// Package workflow implements the durable workflow contracts backed by the
// River queue (spec §6.7): typed job arguments, trigger/idempotency policies,
// exponential retry backoff, dead-letter recording, run/lease tracking, orphan
// scanning, and globally-mutexed periodic Cron sweeps.
//
// The legacy Node backend mounted 14 workflow families under
// apps/server/src/router-hono/workflows (the 15th directory is `middlewares`,
// which holds QStash signature verification and is not a workflow; see
// docs/development/native-backend-baseline-decisions.md §4). Every mounted
// workflow is represented here as a strongly typed River job kind; individual
// HTTP endpoints from the legacy workflows are represented as actions on those
// job kinds (see README.md for the complete endpoint mapping).
package workflow

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// QueueName is the River queue used by every workflow job.
const QueueName = "workflows"

// WorkflowName identifies one durable workflow family.
type WorkflowName string

// The 14 workflow families mounted at /api/workflows in the frozen baseline.
const (
	WorkflowMemoryUserMemory             WorkflowName = "memory-user-memory"
	WorkflowTopicAutoSummary             WorkflowName = "topic-auto-summary"
	WorkflowAgentEvalRun                 WorkflowName = "agent-eval-run"
	WorkflowAgentSignal                  WorkflowName = "agent-signal"
	WorkflowInboundWebhook               WorkflowName = "inbound-webhook"
	WorkflowExpertiseHistory             WorkflowName = "expertise-history"
	WorkflowExpertiseRejection           WorkflowName = "expertise-rejection"
	WorkflowOnboardingUnderstanding      WorkflowName = "onboarding-understanding"
	WorkflowOnboardingTaskRecommendation WorkflowName = "onboarding-task-recommendation"
	WorkflowGoal                         WorkflowName = "goal"
	WorkflowTask                         WorkflowName = "task"
	WorkflowVerify                       WorkflowName = "verify"
	WorkflowWidget                       WorkflowName = "widget"
	WorkflowTrash                        WorkflowName = "trash"
)

// River job kinds. Each is a stable kind string stored in river_job.kind.
const (
	KindMemoryUserMemory             = "workflow_memory_user_memory"
	KindTopicAutoSummary             = "workflow_topic_auto_summary"
	KindAgentEvalRun                 = "workflow_agent_eval_run"
	KindAgentSignal                  = "workflow_agent_signal"
	KindInboundWebhook               = "workflow_inbound_webhook"
	KindExpertiseHistory             = "workflow_expertise_history"
	KindExpertiseRejection           = "workflow_expertise_rejection"
	KindOnboardingUnderstanding      = "workflow_onboarding_understanding"
	KindOnboardingTaskRecommendation = "workflow_onboarding_task_recommendation"
	KindGoal                         = "workflow_goal"
	KindTask                         = "workflow_task"
	KindVerify                       = "workflow_verify"
	KindWidget                       = "workflow_widget"
	KindTrash                        = "workflow_trash"
)

// TriggerKind describes how a workflow is started.
type TriggerKind string

const (
	// TriggerTransaction is enqueued in the same PostgreSQL transaction as the
	// business write that produced it (conversation/operation completion).
	TriggerTransaction TriggerKind = "transaction"
	// TriggerUserScheduler is started by a user action or scheduler.
	TriggerUserScheduler TriggerKind = "user_or_scheduler"
	// TriggerExternalEvent is started by an external event/webhook.
	TriggerExternalEvent TriggerKind = "external_event"
	// TriggerDomainEvent is started by a domain change event.
	TriggerDomainEvent TriggerKind = "domain_event"
	// TriggerOnboarding is started by a new-user onboarding node.
	TriggerOnboarding TriggerKind = "onboarding_node"
	// TriggerCron is driven by River's leader-elected periodic jobs.
	TriggerCron TriggerKind = "river_cron"
)

// CronSpec describes a River-native periodic workflow action.
type CronSpec struct {
	// Expression is a standard 5-field cron expression.
	Expression string
	// Action is the action enqueued on each tick.
	Action string
	// Slot is the tick deduplication window (the scheduled time is truncated to
	// this duration to build both the job unique key and the cron tick slot).
	Slot time.Duration
}

// Spec is the durable contract of one workflow family.
type Spec struct {
	Name    WorkflowName
	JobKind string
	Trigger TriggerKind
	Actions []string

	// IdempotencyScope documents how IdempotencyKey/ComputeKey is scoped
	// (topic, user, event, run, slot, ...).
	IdempotencyScope string
	// UniquePeriod optionally adds River's ByPeriod dimension to the unique key.
	// Zero means uniqueness is only over the computed idempotency key.
	UniquePeriod time.Duration

	MaxAttempts int
	Backoff     queue.Backoff
	DeadLetter  bool
	// ParentChild marks workflows that fan out child runs tracked by
	// workflow_runs.parent_run_id.
	ParentChild bool
	// Timeout overrides the per-attempt worker timeout.
	Timeout time.Duration
	// Cron is non-nil for workflows driven by River periodic jobs.
	Cron *CronSpec
}

// QueueNameOrDefault returns override when non-empty, else QueueName.
func QueueNameOrDefault(override string) string {
	if override != "" {
		return override
	}
	return QueueName
}

func backoff(base, max time.Duration) queue.Backoff {
	return queue.Backoff{Base: base, Max: max, Multiplier: 2}
}

var workflowSpecs = []Spec{
	{
		Name:             WorkflowMemoryUserMemory,
		JobKind:          KindMemoryUserMemory,
		Trigger:          TriggerTransaction,
		Actions:          memoryUserMemoryActions(),
		IdempotencyScope: "topic_id (process-topic) / user+batch (other actions)",
		MaxAttempts:      5,
		Backoff:          backoff(time.Second, 5*time.Minute),
		DeadLetter:       true,
		Timeout:          2 * time.Minute,
	},
	{
		Name:             WorkflowTopicAutoSummary,
		JobKind:          KindTopicAutoSummary,
		Trigger:          TriggerTransaction,
		Actions:          topicAutoSummaryActions(),
		IdempotencyScope: "topic_id (execute) / dispatch cursor",
		MaxAttempts:      3,
		Backoff:          backoff(2*time.Second, 2*time.Minute),
		DeadLetter:       true,
		Timeout:          2 * time.Minute,
	},
	{
		Name:             WorkflowAgentEvalRun,
		JobKind:          KindAgentEvalRun,
		Trigger:          TriggerUserScheduler,
		Actions:          agentEvalRunActions(),
		IdempotencyScope: "run_id + test_case_id + action (+ execution id)",
		MaxAttempts:      3,
		Backoff:          backoff(5*time.Second, 15*time.Minute),
		DeadLetter:       true,
		ParentChild:      true,
		Timeout:          5 * time.Minute,
	},
	{
		Name:             WorkflowAgentSignal,
		JobKind:          KindAgentSignal,
		Trigger:          TriggerExternalEvent,
		Actions:          agentSignalActions(),
		IdempotencyScope: "source event dedupe key",
		MaxAttempts:      5,
		Backoff:          backoff(2*time.Second, 10*time.Minute),
		DeadLetter:       true,
		Timeout:          2 * time.Minute,
	},
	{
		Name:             WorkflowInboundWebhook,
		JobKind:          KindInboundWebhook,
		Trigger:          TriggerExternalEvent,
		Actions:          inboundWebhookActions(),
		IdempotencyScope: "webhook_id (wake) / sweep slot",
		MaxAttempts:      5,
		Backoff:          backoff(time.Second, 2*time.Minute),
		DeadLetter:       true,
		Timeout:          time.Minute,
	},
	{
		Name:             WorkflowExpertiseHistory,
		JobKind:          KindExpertiseHistory,
		Trigger:          TriggerDomainEvent,
		Actions:          expertiseHistoryActions(),
		IdempotencyScope: "user+agent (run) / agent+topic_id (topic)",
		MaxAttempts:      3,
		Backoff:          backoff(time.Second, 5*time.Minute),
		DeadLetter:       true,
		Timeout:          3 * time.Minute,
	},
	{
		Name:             WorkflowExpertiseRejection,
		JobKind:          KindExpertiseRejection,
		Trigger:          TriggerDomainEvent,
		Actions:          expertiseRejectionActions(),
		IdempotencyScope: "workspace/user lesson catalog + acceptance/verify run",
		MaxAttempts:      3,
		Backoff:          backoff(time.Second, 5*time.Minute),
		DeadLetter:       true,
		Timeout:          3 * time.Minute,
	},
	{
		Name:             WorkflowOnboardingUnderstanding,
		JobKind:          KindOnboardingUnderstanding,
		Trigger:          TriggerOnboarding,
		Actions:          onboardingUnderstandingActions(),
		IdempotencyScope: "single user + action + session/fingerprint",
		MaxAttempts:      3,
		Backoff:          backoff(time.Second, 2*time.Minute),
		DeadLetter:       true,
		Timeout:          2 * time.Minute,
	},
	{
		Name:             WorkflowOnboardingTaskRecommendation,
		JobKind:          KindOnboardingTaskRecommendation,
		Trigger:          TriggerOnboarding,
		Actions:          onboardingTaskRecommendationActions(),
		IdempotencyScope: "single user + fingerprint",
		MaxAttempts:      3,
		Backoff:          backoff(time.Second, 2*time.Minute),
		DeadLetter:       true,
		Timeout:          2 * time.Minute,
	},
	{
		Name:             WorkflowGoal,
		JobKind:          KindGoal,
		Trigger:          TriggerUserScheduler,
		Actions:          goalActions(),
		IdempotencyScope: "goal_id + trigger (advance) / sweep slot",
		MaxAttempts:      3,
		Backoff:          backoff(2*time.Second, 10*time.Minute),
		DeadLetter:       true,
		ParentChild:      true,
		Timeout:          3 * time.Minute,
	},
	{
		Name:             WorkflowTask,
		JobKind:          KindTask,
		Trigger:          TriggerUserScheduler,
		Actions:          taskActions(),
		IdempotencyScope: "task_id + operation_id/topic_id/tick token + action",
		MaxAttempts:      3,
		Backoff:          backoff(2*time.Second, 10*time.Minute),
		DeadLetter:       true,
		ParentChild:      true,
		Timeout:          3 * time.Minute,
	},
	{
		Name:             WorkflowVerify,
		JobKind:          KindVerify,
		Trigger:          TriggerUserScheduler,
		Actions:          verifyActions(),
		IdempotencyScope: "parent operation id (callbacks) / sweep slot",
		MaxAttempts:      3,
		Backoff:          backoff(2*time.Second, 10*time.Minute),
		DeadLetter:       true,
		ParentChild:      true,
		Timeout:          3 * time.Minute,
	},
	{
		Name:             WorkflowWidget,
		JobKind:          KindWidget,
		Trigger:          TriggerCron,
		Actions:          widgetActions(),
		IdempotencyScope: "widget_id + slot / run_id + lease",
		MaxAttempts:      3,
		Backoff:          backoff(time.Second, time.Minute),
		DeadLetter:       true,
		ParentChild:      true,
		Timeout:          time.Minute,
		Cron: &CronSpec{
			Expression: "* * * * *",
			Action:     ActionWidgetTick,
			Slot:       time.Minute,
		},
	},
	{
		Name:             WorkflowTrash,
		JobKind:          KindTrash,
		Trigger:          TriggerCron,
		Actions:          trashActions(),
		IdempotencyScope: "sweep slot",
		MaxAttempts:      3,
		Backoff:          backoff(5*time.Second, 5*time.Minute),
		DeadLetter:       true,
		Timeout:          time.Minute,
		Cron: &CronSpec{
			Expression: "0 * * * *",
			Action:     ActionTrashPurge,
			Slot:       time.Hour,
		},
	},
}

func memoryUserMemoryActions() []string {
	return []string{
		ActionMemoryHourly,
		ActionMemoryConsolidation,
		ActionMemoryPersonaUpdate,
		ActionMemoryPersonalityUpdate,
		ActionMemoryProcessUsers,
		ActionMemoryProcessUserTopics,
		ActionMemoryProcessTopics,
		ActionMemoryProcessTopic,
	}
}

func topicAutoSummaryActions() []string {
	return []string{ActionTopicAutoSummaryDispatch, ActionTopicAutoSummaryExecute}
}

func agentEvalRunActions() []string {
	return []string{
		ActionAgentEvalRunBenchmark,
		ActionAgentEvalPaginateTestCases,
		ActionAgentEvalExecuteTestCase,
		ActionAgentEvalRunAgentTrajectory,
		ActionAgentEvalResumeAgentTrajectory,
		ActionAgentEvalRunThreadTrajectory,
		ActionAgentEvalResumeThreadTrajectory,
		ActionAgentEvalFinalizeRun,
		ActionAgentEvalOnTrajectoryComplete,
		ActionAgentEvalOnThreadComplete,
	}
}

func agentSignalActions() []string {
	return []string{
		ActionAgentSignalRun,
		ActionAgentSignalScheduleNightlyReview,
		ActionAgentSignalPruneSignals,
		ActionAgentSignalPaginateNightlyReviewUsers,
		ActionAgentSignalExecuteNightlyReviewUser,
	}
}

func inboundWebhookActions() []string {
	return []string{ActionInboundWebhookSweep, ActionInboundWebhookWake}
}

func expertiseHistoryActions() []string {
	return []string{ActionExpertiseHistoryRun, ActionExpertiseHistoryTopic}
}

func expertiseRejectionActions() []string {
	return []string{ActionExpertiseRejectionRun}
}

func onboardingUnderstandingActions() []string {
	return []string{
		ActionOnboardingUnderstandingProcessProviders,
		ActionOnboardingUnderstandingProcessCollected,
		ActionOnboardingUnderstandingProcessDetailedPersona,
	}
}

func onboardingTaskRecommendationActions() []string {
	return []string{ActionOnboardingTaskRecommendationProcess}
}

func goalActions() []string {
	return []string{ActionGoalAdvance, ActionGoalSweep}
}

func taskActions() []string {
	return []string{
		ActionTaskOnTopicComplete,
		ActionTaskOnCreatorComplete,
		ActionTaskHeartbeatTick,
		ActionTaskScheduleDispatch,
		ActionTaskScheduleExecute,
		ActionTaskScheduledTopicDispatch,
		ActionTaskWatchdog,
	}
}

func verifyActions() []string {
	return []string{
		ActionVerifyOnEvidenceComplete,
		ActionVerifyOnOperationComplete,
		ActionVerifyOnVerifierComplete,
		ActionVerifySweep,
	}
}

func widgetActions() []string {
	return []string{ActionWidgetTick, ActionWidgetRunWidget}
}

func trashActions() []string {
	return []string{ActionTrashPurge}
}

var (
	specByName map[WorkflowName]Spec
	specOrder  []WorkflowName
)

func init() {
	specByName = make(map[WorkflowName]Spec, len(workflowSpecs))
	specOrder = make([]WorkflowName, 0, len(workflowSpecs))
	for _, spec := range workflowSpecs {
		specByName[spec.Name] = spec
		specOrder = append(specOrder, spec.Name)
	}
}

// SpecFor returns the contract for name.
func SpecFor(name WorkflowName) (Spec, bool) {
	spec, ok := specByName[name]
	return spec, ok
}

// MustSpecFor is SpecFor for package initialization and tests; it panics on
// unknown names.
func MustSpecFor(name WorkflowName) Spec {
	spec, ok := SpecFor(name)
	if !ok {
		panic("workflow: unknown workflow " + string(name))
	}
	return spec
}

// AllSpecs returns every workflow contract in stable declaration order.
func AllSpecs() []Spec {
	out := make([]Spec, 0, len(specOrder))
	for _, name := range specOrder {
		out = append(out, specByName[name])
	}
	return out
}

// Names returns every workflow name in stable declaration order.
func Names() []WorkflowName {
	out := make([]WorkflowName, len(specOrder))
	copy(out, specOrder)
	return out
}

// CronSpecs returns the workflow contracts that declare a River periodic Cron.
func CronSpecs() []Spec {
	out := make([]Spec, 0, 2)
	for _, spec := range workflowSpecs {
		if spec.Cron != nil {
			out = append(out, spec)
		}
	}
	return out
}
