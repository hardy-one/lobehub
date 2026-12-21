package workflow

import "context"

// Each workflow family owns one business execution port. Layer 4A-2 defines
// the contracts with injectable implementations (tests use fakes); real
// execution is wired by L4A-3/L4A-4. Missing ports return ErrPortNotConfigured
// so jobs fail loudly instead of being silently dropped.

type MemoryUserMemoryPort interface {
	Execute(ctx context.Context, args MemoryUserMemoryArgs) error
}

type TopicAutoSummaryPort interface {
	Execute(ctx context.Context, args TopicAutoSummaryArgs) error
}

type AgentEvalRunPort interface {
	Execute(ctx context.Context, args AgentEvalRunArgs) error
}

type AgentSignalPort interface {
	Execute(ctx context.Context, args AgentSignalArgs) error
}

type InboundWebhookPort interface {
	Execute(ctx context.Context, args InboundWebhookArgs) error
}

type ExpertiseHistoryPort interface {
	Execute(ctx context.Context, args ExpertiseHistoryArgs) error
}

type ExpertiseRejectionPort interface {
	Execute(ctx context.Context, args ExpertiseRejectionArgs) error
}

type OnboardingUnderstandingPort interface {
	Execute(ctx context.Context, args OnboardingUnderstandingArgs) error
}

type OnboardingTaskRecommendationPort interface {
	Execute(ctx context.Context, args OnboardingTaskRecommendationArgs) error
}

type GoalPort interface {
	Execute(ctx context.Context, args GoalArgs) error
}

type TaskPort interface {
	Execute(ctx context.Context, args TaskArgs) error
}

type VerifyPort interface {
	Execute(ctx context.Context, args VerifyArgs) error
}

type WidgetPort interface {
	Execute(ctx context.Context, args WidgetArgs) error
}

type TrashPort interface {
	Execute(ctx context.Context, args TrashArgs) error
}

// Ports bundles the business execution ports for every workflow family.
// Individual ports may be nil; jobs for that workflow then fail with
// ErrPortNotConfigured and follow the normal retry/dead-letter policy.
type Ports struct {
	MemoryUserMemory             MemoryUserMemoryPort
	TopicAutoSummary             TopicAutoSummaryPort
	AgentEvalRun                 AgentEvalRunPort
	AgentSignal                  AgentSignalPort
	InboundWebhook               InboundWebhookPort
	ExpertiseHistory             ExpertiseHistoryPort
	ExpertiseRejection           ExpertiseRejectionPort
	OnboardingUnderstanding      OnboardingUnderstandingPort
	OnboardingTaskRecommendation OnboardingTaskRecommendationPort
	Goal                         GoalPort
	Task                         TaskPort
	Verify                       VerifyPort
	Widget                       WidgetPort
	Trash                        TrashPort
}
