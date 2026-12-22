package workflow

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type callLog[T any] struct {
	mu    sync.Mutex
	calls []T
	err   error
}

func (c *callLog[T]) record(v T) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, v)
	return c.err
}

func (c *callLog[T]) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

func (c *callLog[T]) setErr(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}

func (c *callLog[T]) last() (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero T
	if len(c.calls) == 0 {
		return zero, false
	}
	return c.calls[len(c.calls)-1], true
}

type fakeMemoryPort struct{ log callLog[MemoryUserMemoryArgs] }

func (f *fakeMemoryPort) Execute(_ context.Context, a MemoryUserMemoryArgs) error {
	return f.log.record(a)
}

type fakeTopicPort struct{ log callLog[TopicAutoSummaryArgs] }

func (f *fakeTopicPort) Execute(_ context.Context, a TopicAutoSummaryArgs) error {
	return f.log.record(a)
}

type fakeAgentEvalPort struct{ log callLog[AgentEvalRunArgs] }

func (f *fakeAgentEvalPort) Execute(_ context.Context, a AgentEvalRunArgs) error {
	return f.log.record(a)
}

type fakeAgentSignalPort struct{ log callLog[AgentSignalArgs] }

func (f *fakeAgentSignalPort) Execute(_ context.Context, a AgentSignalArgs) error {
	return f.log.record(a)
}

type fakeInboundPort struct{ log callLog[InboundWebhookArgs] }

func (f *fakeInboundPort) Execute(_ context.Context, a InboundWebhookArgs) error {
	return f.log.record(a)
}

type fakeExpertiseHistoryPort struct{ log callLog[ExpertiseHistoryArgs] }

func (f *fakeExpertiseHistoryPort) Execute(_ context.Context, a ExpertiseHistoryArgs) error {
	return f.log.record(a)
}

type fakeExpertiseRejectionPort struct {
	log callLog[ExpertiseRejectionArgs]
}

func (f *fakeExpertiseRejectionPort) Execute(_ context.Context, a ExpertiseRejectionArgs) error {
	return f.log.record(a)
}

type fakeOnboardingUnderstandingPort struct {
	log callLog[OnboardingUnderstandingArgs]
}

func (f *fakeOnboardingUnderstandingPort) Execute(_ context.Context, a OnboardingUnderstandingArgs) error {
	return f.log.record(a)
}

type fakeOnboardingRecommendationPort struct {
	log callLog[OnboardingTaskRecommendationArgs]
}

func (f *fakeOnboardingRecommendationPort) Execute(_ context.Context, a OnboardingTaskRecommendationArgs) error {
	return f.log.record(a)
}

type fakeGoalPort struct{ log callLog[GoalArgs] }

func (f *fakeGoalPort) Execute(_ context.Context, a GoalArgs) error {
	return f.log.record(a)
}

type fakeTaskPort struct{ log callLog[TaskArgs] }

func (f *fakeTaskPort) Execute(_ context.Context, a TaskArgs) error {
	return f.log.record(a)
}

type fakeVerifyPort struct{ log callLog[VerifyArgs] }

func (f *fakeVerifyPort) Execute(_ context.Context, a VerifyArgs) error {
	return f.log.record(a)
}

type fakeWidgetPort struct{ log callLog[WidgetArgs] }

func (f *fakeWidgetPort) Execute(_ context.Context, a WidgetArgs) error {
	return f.log.record(a)
}

type fakeTrashPort struct{ log callLog[TrashArgs] }

func (f *fakeTrashPort) Execute(_ context.Context, a TrashArgs) error {
	return f.log.record(a)
}

type fakePorts struct {
	memory                   fakeMemoryPort
	topic                    fakeTopicPort
	agentEval                fakeAgentEvalPort
	agentSignal              fakeAgentSignalPort
	inbound                  fakeInboundPort
	expertiseHistory         fakeExpertiseHistoryPort
	expertiseRejection       fakeExpertiseRejectionPort
	onboardingUnderstanding  fakeOnboardingUnderstandingPort
	onboardingRecommendation fakeOnboardingRecommendationPort
	goal                     fakeGoalPort
	task                     fakeTaskPort
	verify                   fakeVerifyPort
	widget                   fakeWidgetPort
	trash                    fakeTrashPort
}

func newFakePorts() *fakePorts { return &fakePorts{} }

func (f *fakePorts) ports() Ports {
	return Ports{
		MemoryUserMemory:             &f.memory,
		TopicAutoSummary:             &f.topic,
		AgentEvalRun:                 &f.agentEval,
		AgentSignal:                  &f.agentSignal,
		InboundWebhook:               &f.inbound,
		ExpertiseHistory:             &f.expertiseHistory,
		ExpertiseRejection:           &f.expertiseRejection,
		OnboardingUnderstanding:      &f.onboardingUnderstanding,
		OnboardingTaskRecommendation: &f.onboardingRecommendation,
		Goal:                         &f.goal,
		Task:                         &f.task,
		Verify:                       &f.verify,
		Widget:                       &f.widget,
		Trash:                        &f.trash,
	}
}

func waitFor(t interface {
	Helper()
	Fatalf(string, ...any)
}, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", desc)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
