package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	"github.com/hardy-one/lobehub-native/internal/workflow"
)

const (
	defaultPageSize = 50
	defaultAttempt  = 1
)

// RunnerConfig wires the eval execution loop over its ports.
type RunnerConfig struct {
	Stores   StoreFactory
	Topics   TopicProvisioner
	Scorer   *Scorer
	Judge    JudgePort
	Cases    CaseExecutor
	External ExternalEvalAdapter
	Workflow *workflow.Engine
	Now      func() time.Time
	PageSize int
}

// Runner implements workflow.AgentEvalRunPort. Every action re-reads the run
// and is safe to retry: deterministic attempt topic IDs and terminal-state
// checks make duplicate deliveries no-ops.
type Runner struct {
	stores   StoreFactory
	topics   TopicProvisioner
	scorer   *Scorer
	cases    CaseExecutor
	external ExternalEvalAdapter
	workflow *workflow.Engine
	now      func() time.Time
	pageSize int
}

// NewRunner validates ports and builds the eval workflow runner.
func NewRunner(cfg RunnerConfig) (*Runner, error) {
	if cfg.Stores == nil {
		return nil, errors.New("eval: store factory is required")
	}
	if cfg.Topics == nil {
		return nil, errors.New("eval: topic provisioner is required")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	scorer := cfg.Scorer
	if scorer == nil {
		scorer = NewScorer(cfg.Judge)
	}
	pageSize := cfg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	return &Runner{
		stores:   cfg.Stores,
		topics:   cfg.Topics,
		scorer:   scorer,
		cases:    cfg.Cases,
		external: cfg.External,
		workflow: cfg.Workflow,
		now:      now,
		pageSize: pageSize,
	}, nil
}

// Execute dispatches one agent-eval-run action.
func (r *Runner) Execute(ctx context.Context, args workflow.AgentEvalRunArgs) error {
	if r == nil {
		return workflow.ErrPortNotConfigured
	}
	if strings.TrimSpace(args.RunID) == "" || strings.TrimSpace(args.UserID) == "" {
		return cancelError("eval: runId and userId are required")
	}
	scope := RunScope{UserID: strings.TrimSpace(args.UserID), WorkspaceID: strings.TrimSpace(args.WorkspaceID)}
	evalStore := r.stores(scope)
	switch args.Action {
	case workflow.ActionAgentEvalRunBenchmark:
		return r.runBenchmark(ctx, evalStore, scope, args)
	case workflow.ActionAgentEvalPaginateTestCases:
		return r.paginateTestCases(ctx, evalStore, args)
	case workflow.ActionAgentEvalExecuteTestCase:
		return r.executeTestCase(ctx, evalStore, args)
	case workflow.ActionAgentEvalRunAgentTrajectory, workflow.ActionAgentEvalRunThreadTrajectory:
		return r.runTrajectory(ctx, evalStore, scope, args)
	case workflow.ActionAgentEvalResumeAgentTrajectory, workflow.ActionAgentEvalResumeThreadTrajectory:
		return r.resumeTrajectory(ctx, evalStore, scope, args)
	case workflow.ActionAgentEvalOnTrajectoryComplete, workflow.ActionAgentEvalOnThreadComplete:
		return r.onTrajectoryComplete(ctx, evalStore, args)
	case workflow.ActionAgentEvalFinalizeRun:
		return r.finalizeRun(ctx, evalStore, args)
	default:
		return cancelError("eval: unknown agent-eval-run action " + args.Action)
	}
}

func (r *Runner) runBenchmark(
	ctx context.Context,
	evalStore Store,
	scope RunScope,
	args workflow.AgentEvalRunArgs,
) error {
	run, err := loadRun(ctx, evalStore, args.RunID)
	if err != nil {
		return err
	}
	if run.Status == core.EvalRunStatusAborted {
		return nil
	}
	if core.IsTerminalEvalRunStatus(run.Status) && !args.Force {
		return nil
	}
	config := parseRunConfig(run.Config)
	selected, err := r.selectedCases(ctx, evalStore, run, config)
	if err != nil {
		return err
	}
	generation := generationOf(args.ExecutionID)
	pending, err := r.pendingAttempts(ctx, evalStore, run.ID, selected, config.K, generation)
	if err != nil {
		return err
	}
	existingTopics, err := loadRunTopics(ctx, evalStore, run.ID)
	if err != nil {
		return err
	}
	metrics := AggregateRunMetrics(existingTopics, config.K, len(selected))
	metrics.PendingCases = pendingCaseCount(pending)
	if args.DryRun {
		return updateRunMetricsOnly(ctx, evalStore, run, metrics)
	}
	if len(selected) == 0 {
		if config.ExecutionMode == "external" {
			return r.setRunStatus(ctx, evalStore, run, core.EvalRunStatusExternal, metrics)
		}
		return r.setRunStatus(ctx, evalStore, run, core.EvalRunStatusFailed, metrics)
	}
	if config.ExecutionMode == "external" {
		return r.setRunStatus(ctx, evalStore, run, core.EvalRunStatusExternal, metrics)
	}
	if err := r.startRun(ctx, evalStore, run, metrics); err != nil {
		return err
	}
	if len(pending) == 0 {
		topics, topicsErr := loadRunTopics(ctx, evalStore, run.ID)
		if topicsErr != nil {
			return topicsErr
		}
		return r.enqueue(ctx, workflow.AgentEvalRunArgs{
			Action:      workflow.ActionAgentEvalFinalizeRun,
			RunID:       run.ID,
			UserID:      args.UserID,
			WorkspaceID: args.WorkspaceID,
			ExecutionID: finalizeExecutionID(generation, topics),
		})
	}
	return r.enqueue(ctx, workflow.AgentEvalRunArgs{
		Action:      workflow.ActionAgentEvalPaginateTestCases,
		RunID:       run.ID,
		UserID:      args.UserID,
		WorkspaceID: args.WorkspaceID,
		ExecutionID: generation,
		TestCaseIDs: encodePendingAttempts(pending),
		Cursor:      "0",
	})
}

func (r *Runner) paginateTestCases(
	ctx context.Context,
	evalStore Store,
	args workflow.AgentEvalRunArgs,
) error {
	run, err := loadRun(ctx, evalStore, args.RunID)
	if err != nil {
		return err
	}
	if run.Status == core.EvalRunStatusAborted {
		return nil
	}
	config := parseRunConfig(run.Config)
	generation := generationOf(args.ExecutionID)
	var pending []pendingAttempt
	if len(args.TestCaseIDs) > 0 {
		pending = decodePendingAttempts(args.TestCaseIDs)
	} else {
		selected, selectedErr := r.selectedCases(ctx, evalStore, run, config)
		if selectedErr != nil {
			return selectedErr
		}
		var pendingErr error
		pending, pendingErr = r.pendingAttempts(ctx, evalStore, run.ID, selected, config.K, generation)
		if pendingErr != nil {
			return pendingErr
		}
	}
	offset := 0
	if strings.TrimSpace(args.Cursor) != "" {
		parsed, parseErr := strconv.Atoi(strings.TrimSpace(args.Cursor))
		if parseErr != nil || parsed < 0 {
			return cancelError("eval: invalid pagination cursor")
		}
		offset = parsed
	}
	if offset >= len(pending) {
		if len(pending) == 0 && offset == 0 {
			topics, topicsErr := loadRunTopics(ctx, evalStore, run.ID)
			if topicsErr != nil {
				return topicsErr
			}
			return r.enqueue(ctx, workflow.AgentEvalRunArgs{
				Action:      workflow.ActionAgentEvalFinalizeRun,
				RunID:       run.ID,
				UserID:      args.UserID,
				WorkspaceID: args.WorkspaceID,
				ExecutionID: finalizeExecutionID(generation, topics),
			})
		}
		return nil
	}
	end := offset + r.pageSize
	if end > len(pending) {
		end = len(pending)
	}
	for _, item := range pending[offset:end] {
		if err := r.enqueue(ctx, workflow.AgentEvalRunArgs{
			Action:      workflow.ActionAgentEvalExecuteTestCase,
			RunID:       run.ID,
			UserID:      args.UserID,
			WorkspaceID: args.WorkspaceID,
			TestCaseID:  item.TestCaseID,
			ExecutionID: attemptExecutionID(generation, item.Attempt),
		}); err != nil {
			return err
		}
	}
	if end < len(pending) {
		return r.enqueue(ctx, workflow.AgentEvalRunArgs{
			Action:      workflow.ActionAgentEvalPaginateTestCases,
			RunID:       run.ID,
			UserID:      args.UserID,
			WorkspaceID: args.WorkspaceID,
			ExecutionID: generation,
			TestCaseIDs: encodePendingAttempts(pending),
			Cursor:      strconv.Itoa(end),
		})
	}
	return nil
}

func (r *Runner) executeTestCase(
	ctx context.Context,
	evalStore Store,
	args workflow.AgentEvalRunArgs,
) error {
	run, err := loadRun(ctx, evalStore, args.RunID)
	if err != nil {
		return err
	}
	if run.Status == core.EvalRunStatusAborted {
		return nil
	}
	config := parseRunConfig(run.Config)
	generation, attempt, err := parseAttemptExecutionID(args.ExecutionID)
	if err != nil {
		return cancelError(err.Error())
	}
	if attempt < 1 || attempt > config.K {
		return nil
	}
	testCase, err := evalStore.GetTestCase(ctx, args.TestCaseID)
	if err != nil {
		return classifyStoreError("load test case", err)
	}
	if testCase.DatasetID != run.DatasetID {
		return cancelError("eval: test case does not belong to the run dataset")
	}
	topicID := attemptTopicID(run.ID, testCase.ID, generation, attempt)
	scope := scopeOf(args)
	scope.AgentID = pointerValue(run.TargetAgentID)
	runTopic, err := ensureAttemptRunTopic(ctx, evalStore, r.topics, run, testCase.ID, topicID, attempt, generation, scope)
	if err != nil {
		return err
	}
	if runTopic != nil && terminalTopicStatus(topicStatus(runTopic)) {
		action := workflow.ActionAgentEvalOnTrajectoryComplete
		if config.K > 1 {
			action = workflow.ActionAgentEvalOnThreadComplete
		}
		return r.enqueue(ctx, workflow.AgentEvalRunArgs{
			Action:      action,
			RunID:       run.ID,
			UserID:      args.UserID,
			WorkspaceID: args.WorkspaceID,
			TestCaseID:  testCase.ID,
			ExecutionID: attemptExecutionID(generation, attempt),
			TopicID:     topicID,
		})
	}
	action := workflow.ActionAgentEvalRunAgentTrajectory
	if config.K > 1 {
		action = workflow.ActionAgentEvalRunThreadTrajectory
	}
	return r.enqueue(ctx, workflow.AgentEvalRunArgs{
		Action:      action,
		RunID:       run.ID,
		UserID:      args.UserID,
		WorkspaceID: args.WorkspaceID,
		TestCaseID:  testCase.ID,
		ExecutionID: attemptExecutionID(generation, attempt),
		TopicID:     topicID,
		CaseID:      attemptIDFor(testCase.ID, attempt),
	})
}

type pendingAttempt struct {
	TestCaseID string
	Attempt    int
	TopicID    string
}

func (r *Runner) selectedCases(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	config runConfig,
) ([]*store.AgentEvalTestCaseRecord, error) {
	all := make([]*store.AgentEvalTestCaseRecord, 0)
	for offset := 0; ; {
		items, total, err := evalStore.ListTestCases(ctx, store.ListAgentEvalTestCasesParams{
			DatasetID:      run.DatasetID,
			IncludeRetired: false,
			Limit:          200,
			Offset:         offset,
		})
		if err != nil {
			return nil, classifyStoreError("list test cases", err)
		}
		all = append(all, items...)
		offset += len(items)
		if len(items) == 0 || offset >= total {
			break
		}
	}
	selected := make([]*store.AgentEvalTestCaseRecord, 0, len(all))
	for _, item := range all {
		caseKey := stringFromMap(mapFromAny(item.Metadata), "caseId", "")
		if selectionIncludes(config.CaseSelection, item.ID, caseKey) {
			selected = append(selected, item)
		}
	}
	return selected, nil
}

func (r *Runner) pendingAttempts(
	ctx context.Context,
	evalStore Store,
	runID string,
	selected []*store.AgentEvalTestCaseRecord,
	k int,
	generation string,
) ([]pendingAttempt, error) {
	pending := make([]pendingAttempt, 0)
	for _, testCase := range selected {
		for attempt := 1; attempt <= k; attempt++ {
			topicID := attemptTopicID(runID, testCase.ID, generation, attempt)
			existing, err := evalStore.GetRunTopic(ctx, runID, topicID)
			if err == nil {
				if terminalTopicStatus(topicStatus(existing)) {
					continue
				}
			} else if !errors.Is(err, store.ErrNotFound) {
				return nil, classifyStoreError("get run topic", err)
			}
			pending = append(pending, pendingAttempt{
				TestCaseID: testCase.ID,
				Attempt:    attempt,
				TopicID:    topicID,
			})
		}
	}
	return pending, nil
}

func pendingCaseCount(pending []pendingAttempt) int {
	seen := make(map[string]struct{}, len(pending))
	for _, item := range pending {
		seen[item.TestCaseID] = struct{}{}
	}
	return len(seen)
}

func ensureAttemptRunTopic(
	ctx context.Context,
	evalStore Store,
	provisioner TopicProvisioner,
	run *store.AgentEvalRunRecord,
	testCaseID, topicID string,
	attempt int,
	generation string,
	scope RunScope,
) (*store.AgentEvalRunTopicRecord, error) {
	existing, err := evalStore.GetRunTopic(ctx, run.ID, topicID)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, classifyStoreError("get run topic", err)
	}
	title := fmt.Sprintf("Eval %s attempt %d", testCaseID, attempt)
	if err := provisioner.EnsureEvalTopic(ctx, scope, topicID, title, map[string]any{
		"eval":           true,
		"evalRunId":      run.ID,
		"evalCaseId":     testCaseID,
		"evalAttempt":    attempt,
		"evalGeneration": generation,
	}); err != nil {
		return nil, err
	}
	created, err := evalStore.CreateRunTopic(ctx, store.CreateAgentEvalRunTopicInput{
		RunID:      run.ID,
		TopicID:    topicID,
		TestCaseID: testCaseID,
		Status:     core.EvalRunTopicStatusPending,
		EvalResult: map[string]any{
			"attempt":    attempt,
			"generation": generation,
		},
	})
	if err != nil {
		if errors.Is(err, store.ErrEvalAssociationConflict) {
			loaded, loadErr := evalStore.GetRunTopic(ctx, run.ID, topicID)
			if loadErr != nil {
				return nil, classifyStoreError("load run topic", loadErr)
			}
			return loaded, nil
		}
		return nil, classifyStoreError("create run topic", err)
	}
	return created, nil
}

func (r *Runner) enqueue(ctx context.Context, args workflow.AgentEvalRunArgs) error {
	if r.workflow == nil {
		return errors.New("eval: workflow engine is not configured")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	res, err := r.workflow.Enqueue(ctx, args, nil)
	_ = res
	return err
}

func loadRun(ctx context.Context, evalStore Store, runID string) (*store.AgentEvalRunRecord, error) {
	run, err := evalStore.GetRun(ctx, runID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, cancelError("eval: run not found")
		}
		return nil, classifyStoreError("load run", err)
	}
	return run, nil
}

func loadRunTopics(ctx context.Context, evalStore Store, runID string) ([]*store.AgentEvalRunTopicRecord, error) {
	topics := make([]*store.AgentEvalRunTopicRecord, 0)
	for offset := 0; ; {
		items, total, err := evalStore.ListRunTopics(ctx, store.ListAgentEvalRunTopicsParams{
			RunID:  &runID,
			Limit:  200,
			Offset: offset,
		})
		if err != nil {
			return nil, classifyStoreError("list run topics", err)
		}
		topics = append(topics, items...)
		offset += len(items)
		if len(items) == 0 || offset >= total {
			break
		}
	}
	return topics, nil
}

func attemptTopicID(runID, testCaseID, generation string, attempt int) string {
	raw := fmt.Sprintf("lobehub:eval-topic:%s:%s:%s:%d", runID, testCaseID, generation, attempt)
	sum := sha256.Sum256([]byte(raw))
	return "tpc_eval_" + hex.EncodeToString(sum[:10])
}

func attemptIDFor(testCaseID string, attempt int) string {
	return fmt.Sprintf("%s:attempt-%d", testCaseID, attempt)
}

func attemptExecutionID(generation string, attempt int) string {
	return fmt.Sprintf("%s|%d", generation, attempt)
}

func parseAttemptExecutionID(value string) (string, int, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "g0", defaultAttempt, nil
	}
	generation, rawAttempt, found := strings.Cut(trimmed, "|")
	if !found {
		return trimmed, defaultAttempt, nil
	}
	attempt, err := strconv.Atoi(rawAttempt)
	if err != nil || attempt < 1 {
		return "", 0, fmt.Errorf("eval: invalid attempt encoding %q", value)
	}
	if strings.TrimSpace(generation) == "" {
		generation = "g0"
	}
	return generation, attempt, nil
}

func generationOf(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "g0"
	}
	if generation, _, found := strings.Cut(trimmed, "|"); found {
		if trimmedGeneration := strings.TrimSpace(generation); trimmedGeneration != "" {
			return trimmedGeneration
		}
	}
	return trimmed
}

func encodePendingAttempts(pending []pendingAttempt) []string {
	encoded := make([]string, 0, len(pending))
	for _, item := range pending {
		encoded = append(encoded, item.TestCaseID+"@"+strconv.Itoa(item.Attempt))
	}
	return encoded
}

func decodePendingAttempts(encoded []string) []pendingAttempt {
	pending := make([]pendingAttempt, 0, len(encoded))
	for _, item := range encoded {
		testCaseID, rawAttempt, found := strings.Cut(item, "@")
		if !found {
			continue
		}
		attempt, err := strconv.Atoi(rawAttempt)
		if err != nil || attempt < 1 {
			continue
		}
		pending = append(pending, pendingAttempt{TestCaseID: testCaseID, Attempt: attempt})
	}
	return pending
}

func finalizeExecutionID(generation string, topics []*store.AgentEvalRunTopicRecord) string {
	passed, failed, errored, timedOut, external, judgeError := 0, 0, 0, 0, 0, 0
	for _, topic := range topics {
		switch topicStatus(topic) {
		case core.EvalRunTopicStatusPassed:
			passed++
		case core.EvalRunTopicStatusFailed:
			failed++
		case core.EvalRunTopicStatusError:
			errored++
		case core.EvalRunTopicStatusTimeout:
			timedOut++
		case core.EvalRunTopicStatusExternal:
			external++
		case core.EvalRunTopicStatusJudgeError:
			judgeError++
		}
	}
	return fmt.Sprintf("%s:fin:p%d-f%d-e%d-t%d-x%d-j%d",
		generation, passed, failed, errored, timedOut, external, judgeError)
}

func topicStatus(record *store.AgentEvalRunTopicRecord) string {
	if record == nil || record.Status == nil {
		return core.EvalRunTopicStatusPending
	}
	return strings.TrimSpace(*record.Status)
}

func terminalTopicStatus(status string) bool {
	return status != "" && status != core.EvalRunTopicStatusPending && status != core.EvalRunTopicStatusRunning
}

func scopeOf(args workflow.AgentEvalRunArgs) RunScope {
	return RunScope{
		UserID:      strings.TrimSpace(args.UserID),
		WorkspaceID: strings.TrimSpace(args.WorkspaceID),
		AgentID:     strings.TrimSpace(args.TargetAgentID),
	}
}

func cancelError(message string) error {
	return queue.JobCancel(errors.New(message))
}

func classifyStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		return cancelError("eval: " + operation + ": not found")
	case errors.Is(err, store.ErrEvalInvalidState):
		return cancelError("eval: " + operation + ": invalid state transition")
	case errors.Is(err, store.ErrEvalIDConflict),
		errors.Is(err, store.ErrEvalIdentifierConflict),
		errors.Is(err, store.ErrEvalAssociationConflict):
		return cancelError("eval: " + operation + ": conflict")
	default:
		return fmt.Errorf("eval: %s: %w", operation, err)
	}
}

func updateRunMetricsOnly(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	metrics RunMetrics,
) error {
	_, _, err := evalStore.UpdateRunStatus(ctx, run.ID, store.UpdateAgentEvalRunStatusInput{
		Status:  run.Status,
		Metrics: store.SetOptional(any(metrics)),
	})
	if err != nil {
		return classifyStoreError("update run metrics", err)
	}
	return nil
}

func (r *Runner) startRun(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	metrics RunMetrics,
) error {
	if run.Status == core.EvalRunStatusRunning {
		if metrics.TotalCases > 0 {
			return updateRunMetricsOnly(ctx, evalStore, run, metrics)
		}
		return nil
	}
	startedAt := r.now().UTC()
	if run.StartedAt != nil {
		startedAt = *run.StartedAt
	}
	if core.IsTerminalEvalRunStatus(run.Status) {
		_, _, err := evalStore.UpdateRunStatus(ctx, run.ID, store.UpdateAgentEvalRunStatusInput{
			Status: core.EvalRunStatusPending,
		})
		if err != nil {
			return classifyStoreError("reopen run", err)
		}
	}
	_, _, err := evalStore.UpdateRunStatus(ctx, run.ID, store.UpdateAgentEvalRunStatusInput{
		Status:    core.EvalRunStatusRunning,
		Metrics:   store.SetOptional(any(metrics)),
		StartedAt: &startedAt,
	})
	if err != nil {
		return classifyStoreError("start run", err)
	}
	return nil
}

func (r *Runner) setRunStatus(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	status string,
	metrics RunMetrics,
) error {
	current := run.Status
	for step := 0; current != status; step++ {
		if step > 4 {
			return fmt.Errorf("eval: cannot transition run from %s to %s", run.Status, status)
		}
		next := nextRunStatus(current, status)
		if next == "" {
			return fmt.Errorf("eval: invalid run transition %s -> %s", current, status)
		}
		if _, _, err := evalStore.UpdateRunStatus(ctx, run.ID, store.UpdateAgentEvalRunStatusInput{
			Status: next,
		}); err != nil {
			return classifyStoreError("set run status", err)
		}
		current = next
	}
	normalized := *run
	normalized.Status = status
	return updateRunMetricsOnly(ctx, evalStore, &normalized, metrics)
}

func nextRunStatus(from, target string) string {
	if from == target {
		return target
	}
	switch from {
	case core.EvalRunStatusIdle:
		return core.EvalRunStatusPending
	case core.EvalRunStatusPending:
		switch target {
		case core.EvalRunStatusRunning, core.EvalRunStatusFailed, core.EvalRunStatusAborted:
			return target
		default:
			return core.EvalRunStatusRunning
		}
	case core.EvalRunStatusRunning:
		if target == core.EvalRunStatusPending {
			return ""
		}
		return target
	default:
		// Terminal runs only reopen through pending.
		return core.EvalRunStatusPending
	}
}

var _ workflow.AgentEvalRunPort = (*Runner)(nil)
