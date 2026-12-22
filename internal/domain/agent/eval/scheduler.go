package eval

import (
	"context"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/workflow"
)

// Scheduler enqueues agent-eval-run workflows through the River engine.
type Scheduler struct {
	engine *workflow.Engine
}

// NewScheduler builds a scheduler over the workflow engine.
func NewScheduler(engine *workflow.Engine) *Scheduler {
	return &Scheduler{engine: engine}
}

// StartOptions controls one run trigger.
type StartOptions struct {
	DryRun      bool
	Force       bool
	ExecutionID string
}

// StartRun enqueues the run-benchmark entry action.
func (s *Scheduler) StartRun(
	ctx context.Context,
	scope RunScope,
	runID string,
	opts StartOptions,
) (workflow.EnqueueResult, error) {
	if s == nil || s.engine == nil {
		return workflow.EnqueueResult{}, errors.New("eval: scheduler workflow engine is not configured")
	}
	executionID := strings.TrimSpace(opts.ExecutionID)
	if executionID == "" {
		executionID = "g0"
	}
	return s.engine.Enqueue(ctx, workflow.AgentEvalRunArgs{
		Action:      workflow.ActionAgentEvalRunBenchmark,
		RunID:       strings.TrimSpace(runID),
		UserID:      strings.TrimSpace(scope.UserID),
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
		DryRun:      opts.DryRun,
		Force:       opts.Force,
		ExecutionID: executionID,
	}, nil)
}

// ResumeRun enqueues the resume action for one externally-waiting case.
func (s *Scheduler) ResumeRun(
	ctx context.Context,
	scope RunScope,
	runID, testCaseID, topicID string,
	attempt int,
	generation string,
) (workflow.EnqueueResult, error) {
	if s == nil || s.engine == nil {
		return workflow.EnqueueResult{}, errors.New("eval: scheduler workflow engine is not configured")
	}
	if attempt < 1 {
		attempt = 1
	}
	action := workflow.ActionAgentEvalResumeAgentTrajectory
	if attempt > 1 {
		action = workflow.ActionAgentEvalResumeThreadTrajectory
	}
	if strings.TrimSpace(generation) == "" {
		generation = "g0"
	}
	return s.engine.Enqueue(ctx, workflow.AgentEvalRunArgs{
		Action:      action,
		RunID:       strings.TrimSpace(runID),
		UserID:      strings.TrimSpace(scope.UserID),
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
		TestCaseID:  strings.TrimSpace(testCaseID),
		TopicID:     strings.TrimSpace(topicID),
		ExecutionID: attemptExecutionID(generation, attempt),
	}, nil)
}
