package eval

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/workflow"
)

const (
	defaultCaseTimeout = 120 * time.Second
	outputPreviewLimit = 500
)

func (r *Runner) runTrajectory(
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
	config := parseRunConfig(run.Config)
	generation, attempt, err := parseAttemptExecutionID(args.ExecutionID)
	if err != nil {
		return cancelError(err.Error())
	}
	topicID := strings.TrimSpace(args.TopicID)
	if topicID == "" {
		topicID = attemptTopicID(run.ID, args.TestCaseID, generation, attempt)
	}
	request := CaseExecutionRequest{
		Scope:      scope,
		RunID:      run.ID,
		TestCaseID: args.TestCaseID,
		Attempt:    attempt,
		Generation: generation,
		Thread:     config.K > 1,
		TopicID:    topicID,
		AgentID:    pointerValue(run.TargetAgentID),
	}
	scope.AgentID = request.AgentID
	runTopic, err := ensureAttemptRunTopic(
		ctx, evalStore, r.topics, run, args.TestCaseID, topicID, attempt, generation, scope,
	)
	if err != nil {
		return err
	}
	if terminalTopicStatus(topicStatus(runTopic)) {
		return r.enqueueCompletion(ctx, run, request)
	}
	if err := markRunTopicRunning(ctx, evalStore, run.ID, topicID); err != nil {
		return err
	}
	resolved, err := r.resolveCase(ctx, evalStore, run, args.TestCaseID)
	if err != nil {
		return err
	}
	request.Instruction = resolved.Input
	request.Input = resolved.Input
	request.Expected = resolved.Expected
	request.Model = config.Model
	request.Provider = config.Provider
	request.MaxSteps = config.MaxSteps
	request.Timeout = config.Timeout
	if request.Timeout <= 0 {
		request.Timeout = defaultCaseTimeout
	}
	request.EvalMode = resolved.EvalMode
	request.EvalConfig = resolved.EvalConfig
	request.Environment = resolved.Environment

	if config.ExecutionMode == "external" {
		return r.submitExternalAttempt(ctx, evalStore, run, resolved, request, "")
	}
	if r.cases == nil {
		return r.finishWithFailure(
			ctx, evalStore, run, request, core.EvalRunTopicStatusError,
			"case executor is not configured", nil,
		)
	}

	executionCtx, cancel := context.WithTimeout(ctx, request.Timeout)
	defer cancel()
	result, execErr := r.cases.ExecuteCase(executionCtx, request)

	latest, loadErr := evalStore.GetRun(ctx, run.ID)
	if loadErr == nil && latest.Status == core.EvalRunStatusAborted {
		return r.recordAbortedAttempt(ctx, evalStore, run, request)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if execErr != nil {
		status := core.EvalRunTopicStatusError
		if errors.Is(execErr, context.DeadlineExceeded) ||
			errors.Is(executionCtx.Err(), context.DeadlineExceeded) {
			status = core.EvalRunTopicStatusTimeout
		}
		return r.finishWithFailure(ctx, evalStore, run, request, status, execErr.Error(), nil)
	}
	if result.TopicID != "" && result.TopicID != topicID {
		return cancelError("eval: case executor returned a different topic id")
	}
	if result.Status == core.EvalRunTopicStatusError || result.Status == core.EvalRunTopicStatusTimeout {
		message := result.Error
		if message == "" {
			message = "case execution failed"
		}
		return r.finishWithFailure(ctx, evalStore, run, request, result.Status, message, nil)
	}
	if strings.TrimSpace(result.Content) == "" {
		return r.finishWithFailure(
			ctx, evalStore, run, request, core.EvalRunTopicStatusFailed,
			"No assistant output",
			map[string]any{"emptyAnswer": true, "score": 0.0},
		)
	}
	if resolved.EvalMode == "external" {
		return r.submitExternalAttempt(ctx, evalStore, run, resolved, request, result.Content)
	}
	return r.gradeAndStoreAttempt(ctx, evalStore, run, resolved, config, request, result)
}

func (r *Runner) gradeAndStoreAttempt(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	resolved resolvedCase,
	config runConfig,
	request CaseExecutionRequest,
	result CaseExecutionResult,
) error {
	scored, err := r.scorer.Evaluate(ctx, ScoreInput{
		Input:      resolved.Input,
		Expected:   resolved.Expected,
		Actual:     result.Content,
		Rubrics:    resolved.Rubrics,
		EvalMode:   resolved.EvalMode,
		EvalConfig: withPassThreshold(resolved.EvalConfig, config.PassThreshold),
		JudgeModel: config.JudgeModel,
		JudgeProv:  config.JudgeProvider,
	})
	if err != nil {
		return err
	}
	evalResult := buildEvalResult(request, result, scored)
	status := core.EvalRunTopicStatusFailed
	var scorePtr *float64
	var passedPtr *bool
	if scored.JudgeError != "" {
		status = core.EvalRunTopicStatusJudgeError
		evalResult["judgeError"] = scored.JudgeError
	} else {
		if scored.Passed {
			status = core.EvalRunTopicStatusPassed
		}
		score := scored.Score
		passed := scored.Passed
		scorePtr = &score
		passedPtr = &passed
	}
	request.Phase = "graded"
	snapshot, memErr := r.extractMemories(ctx, evalStore, run, resolved, request, result)
	if memErr != nil {
		return memErr
	}
	if snapshot != nil {
		evalResult["memory"] = snapshot
	}
	if err := writeRunTopicFinal(
		ctx, evalStore, run.ID, request.TestCaseID, request.TopicID,
		status, scorePtr, passedPtr, evalResult,
	); err != nil {
		return err
	}
	return r.enqueueCompletion(ctx, run, request)
}

func (r *Runner) finishWithFailure(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	request CaseExecutionRequest,
	status, message string,
	extra map[string]any,
) error {
	evalResult := map[string]any{
		"attempt": request.Attempt,
		"error":   message,
	}
	for key, value := range extra {
		evalResult[key] = value
	}
	var scorePtr *float64
	if scoreValue, ok := extra["score"].(float64); ok {
		scorePtr = &scoreValue
	}
	var passedPtr *bool
	if status == core.EvalRunTopicStatusFailed {
		passedPtr = boolPointer(false)
	}
	request.Phase = "failed-" + status
	if err := writeRunTopicFinal(
		ctx, evalStore, run.ID, request.TestCaseID, request.TopicID,
		status, scorePtr, passedPtr, evalResult,
	); err != nil {
		return err
	}
	return r.enqueueCompletion(ctx, run, request)
}

func (r *Runner) recordAbortedAttempt(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	request CaseExecutionRequest,
) error {
	evalResult := map[string]any{
		"attempt":   request.Attempt,
		"cancelled": true,
		"error":     "run aborted",
	}
	err := writeRunTopicFinal(
		ctx, evalStore, run.ID, request.TestCaseID, request.TopicID,
		core.EvalRunTopicStatusError, nil, boolPointer(false), evalResult,
	)
	if err != nil && !errors.Is(err, store.ErrEvalInvalidState) {
		return err
	}
	return nil
}

func (r *Runner) submitExternalAttempt(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	resolved resolvedCase,
	request CaseExecutionRequest,
	actual string,
) error {
	if r.external == nil {
		request.Phase = "external-unconfigured"
		evalResult := map[string]any{
			"attempt":    request.Attempt,
			"judgeError": "external evaluation adapter is not configured",
		}
		if err := writeRunTopicFinal(
			ctx, evalStore, run.ID, request.TestCaseID, request.TopicID,
			core.EvalRunTopicStatusJudgeError, nil, nil, evalResult,
		); err != nil {
			return err
		}
		return r.enqueueCompletion(ctx, run, request)
	}
	submitted, err := r.external.Submit(ctx, ExternalEvalRequest{
		RunID:      run.ID,
		TestCaseID: request.TestCaseID,
		Attempt:    request.Attempt,
		Input:      resolved.Input,
		Expected:   resolved.Expected,
		Actual:     actual,
		EvalMode:   resolved.EvalMode,
		Rubrics:    resolved.Rubrics,
		EvalConfig: resolved.EvalConfig,
	})
	if err != nil {
		return err
	}
	baseResult := map[string]any{
		"attempt":              request.Attempt,
		"externalId":           submitted.ExternalID,
		"awaitingExternalEval": true,
	}
	if actual != "" {
		baseResult["outputPreview"] = truncateText(actual, outputPreviewLimit)
	}
	switch submitted.Status {
	case "pending", "":
		request.Phase = "external-pending"
		if err := writeRunTopicFinal(
			ctx, evalStore, run.ID, request.TestCaseID, request.TopicID,
			core.EvalRunTopicStatusExternal, nil, nil, baseResult,
		); err != nil {
			return err
		}
		return r.enqueueCompletion(ctx, run, request)
	case "failed":
		request.Phase = "external-failed"
		message := submitted.Reason
		if message == "" {
			message = "external evaluation failed"
		}
		baseResult["awaitingExternalEval"] = false
		baseResult["error"] = message
		if err := writeRunTopicFinal(
			ctx, evalStore, run.ID, request.TestCaseID, request.TopicID,
			core.EvalRunTopicStatusError, nil, boolPointer(false), baseResult,
		); err != nil {
			return err
		}
		return r.enqueueCompletion(ctx, run, request)
	default:
		request.Phase = "external-submitted"
		return r.applyExternalVerdict(ctx, evalStore, run, request, submitted, baseResult)
	}
}

func (r *Runner) resumeTrajectory(
	ctx context.Context,
	evalStore Store,
	_ RunScope,
	args workflow.AgentEvalRunArgs,
) error {
	run, err := loadRun(ctx, evalStore, args.RunID)
	if err != nil {
		return err
	}
	if run.Status == core.EvalRunStatusAborted {
		return nil
	}
	generation, attempt, err := parseAttemptExecutionID(args.ExecutionID)
	if err != nil {
		return cancelError(err.Error())
	}
	topicID := strings.TrimSpace(args.TopicID)
	if topicID == "" {
		topicID = attemptTopicID(run.ID, args.TestCaseID, generation, attempt)
	}
	runTopic, err := evalStore.GetRunTopic(ctx, run.ID, topicID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return classifyStoreError("load run topic", err)
	}
	request := CaseExecutionRequest{
		RunID:      run.ID,
		TestCaseID: args.TestCaseID,
		Attempt:    attempt,
		Generation: generation,
		TopicID:    topicID,
		Phase:      "resumed",
	}
	if topicStatus(runTopic) != core.EvalRunTopicStatusExternal {
		return r.enqueueCompletion(ctx, run, request)
	}
	evalResult := ensureResultMap(mapFromAny(runTopic.EvalResult))
	externalID := stringFromMap(evalResult, "externalId", "")
	if r.external == nil || externalID == "" {
		request.Phase = "resume-unconfigured"
		evalResult["awaitingExternalEval"] = false
		evalResult["judgeError"] = "external evaluation adapter is not configured"
		if err := writeRunTopicFinal(
			ctx, evalStore, run.ID, request.TestCaseID, topicID,
			core.EvalRunTopicStatusJudgeError, nil, nil, evalResult,
		); err != nil {
			return err
		}
		return r.enqueueCompletion(ctx, run, request)
	}
	polled, err := r.external.Poll(ctx, ExternalEvalPollRequest{
		RunID:      run.ID,
		TestCaseID: args.TestCaseID,
		Attempt:    attempt,
		ExternalID: externalID,
	})
	if err != nil {
		return err
	}
	switch polled.Status {
	case "pending", "":
		return nil
	case "failed":
		request.Phase = "resume-failed"
		message := polled.Reason
		if message == "" {
			message = "external evaluation failed"
		}
		evalResult["awaitingExternalEval"] = false
		evalResult["error"] = message
		if err := writeRunTopicFinal(
			ctx, evalStore, run.ID, request.TestCaseID, topicID,
			core.EvalRunTopicStatusError, nil, boolPointer(false), evalResult,
		); err != nil {
			return err
		}
		return r.enqueueCompletion(ctx, run, request)
	default:
		request.Phase = "resume-polled"
		return r.applyExternalVerdict(ctx, evalStore, run, request, polled, evalResult)
	}
}

func (r *Runner) applyExternalVerdict(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	request CaseExecutionRequest,
	verdict ExternalEvalResult,
	evalResult map[string]any,
) error {
	evalResult = ensureResultMap(evalResult)
	evalResult["awaitingExternalEval"] = false
	evalResult["externalStatus"] = verdict.Status
	if verdict.Reason != "" {
		evalResult["reason"] = verdict.Reason
	}
	if verdict.Details != nil {
		evalResult["externalDetails"] = verdict.Details
		if rubricScores, exists := verdict.Details["rubricScores"]; exists {
			evalResult["rubricScores"] = rubricScores
		}
	}
	score := 0.0
	if verdict.Score != nil {
		score = *verdict.Score
	}
	passed := score >= DefaultPassThreshold
	if verdict.Passed != nil {
		passed = *verdict.Passed
	}
	status := core.EvalRunTopicStatusFailed
	if passed {
		status = core.EvalRunTopicStatusPassed
	}
	if request.Phase == "" {
		request.Phase = "external"
	}
	request.Phase = request.Phase + "-verdict-" + verdict.Status
	if err := writeRunTopicFinal(
		ctx, evalStore, run.ID, request.TestCaseID, request.TopicID,
		status, &score, &passed, evalResult,
	); err != nil {
		return err
	}
	return r.enqueueCompletion(ctx, run, request)
}

func (r *Runner) enqueueCompletion(
	ctx context.Context,
	run *store.AgentEvalRunRecord,
	request CaseExecutionRequest,
) error {
	action := workflow.ActionAgentEvalOnTrajectoryComplete
	if request.Thread {
		action = workflow.ActionAgentEvalOnThreadComplete
	}
	generation := request.Generation
	if generation == "" {
		generation = "g0"
	}
	phase := strings.TrimSpace(request.Phase)
	if phase == "" {
		phase = "done"
	}
	return r.enqueue(ctx, workflow.AgentEvalRunArgs{
		Action:      action,
		RunID:       run.ID,
		UserID:      run.UserID,
		WorkspaceID: pointerValue(run.WorkspaceID),
		TestCaseID:  request.TestCaseID,
		OperationID: attemptIDFor(request.TestCaseID, request.Attempt),
		TopicID:     request.TopicID,
		ExecutionID: attemptExecutionID(generation, request.Attempt) + "|" + phase,
	})
}

func (r *Runner) extractMemories(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	resolved resolvedCase,
	request CaseExecutionRequest,
	result CaseExecutionResult,
) (*EvalMemorySnapshot, error) {
	fixture := mapFromAny(resolved.Environment["memory"])
	attemptID := attemptIDFor(request.TestCaseID, request.Attempt)
	return ExtractAttemptMemories(
		ctx,
		evalStore,
		run.ID,
		request.TopicID,
		attemptID,
		fixture,
		result.Memories,
		r.now().UTC(),
	)
}

func buildEvalResult(
	request CaseExecutionRequest,
	result CaseExecutionResult,
	scored ScoreResult,
) map[string]any {
	cost := float64(result.Usage.CostMicroUSD) / 1e6
	totalTokens := result.Usage.TotalTokens
	if totalTokens == 0 {
		totalTokens = result.Usage.PromptTokens + result.Usage.CompletionTokens
	}
	steps := result.Steps
	toolCalls := result.ToolCalls
	if toolCalls == 0 {
		toolCalls = result.Usage.ToolCalls
	}
	llmCalls := result.LLMCalls
	if llmCalls == 0 {
		llmCalls = result.Usage.LLMCalls
	}
	evalResult := map[string]any{
		"attempt":          request.Attempt,
		"score":            scored.Score,
		"passed":           scored.Passed,
		"rubricScores":     scored.RubricScores,
		"cost":             cost,
		"totalCost":        cost,
		"tokens":           totalTokens,
		"totalTokens":      totalTokens,
		"steps":            steps,
		"toolCalls":        toolCalls,
		"llmCalls":         llmCalls,
		"duration":         result.DurationMs,
		"totalDuration":    result.DurationMs,
		"outputPreview":    truncateText(result.Content, outputPreviewLimit),
		"completionReason": result.Status,
	}
	if scored.Reason != "" {
		evalResult["reason"] = scored.Reason
	}
	if scored.JudgeError != "" {
		evalResult["judgeError"] = scored.JudgeError
	}
	if result.Error != "" {
		evalResult["error"] = result.Error
	}
	return evalResult
}

func withPassThreshold(config map[string]any, threshold float64) map[string]any {
	out := cloneMap(config)
	if _, exists := out["passThreshold"]; !exists && threshold > 0 {
		out["passThreshold"] = threshold
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func truncateText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func markRunTopicRunning(ctx context.Context, evalStore Store, runID, topicID string) error {
	current, err := evalStore.GetRunTopic(ctx, runID, topicID)
	if err != nil {
		return classifyStoreError("load run topic", err)
	}
	if topicStatus(current) != core.EvalRunTopicStatusPending {
		return nil
	}
	running := core.EvalRunTopicStatusRunning
	expected := core.EvalRunTopicStatusPending
	if _, _, err := evalStore.UpdateRunTopic(ctx, runID, topicID, store.UpdateAgentEvalRunTopicInput{
		Status:         &running,
		ExpectedStatus: &expected,
	}); err != nil {
		return classifyStoreError("mark run topic running", err)
	}
	return nil
}

func writeRunTopicFinal(
	ctx context.Context,
	evalStore Store,
	runID, testCaseID, topicID, status string,
	score *float64,
	passed *bool,
	evalResult map[string]any,
) error {
	evalResult = ensureResultMap(evalResult)
	current, err := evalStore.GetRunTopic(ctx, runID, topicID)
	if errors.Is(err, store.ErrNotFound) {
		_, createErr := evalStore.CreateRunTopic(ctx, store.CreateAgentEvalRunTopicInput{
			RunID:      runID,
			TopicID:    topicID,
			TestCaseID: testCaseID,
			Status:     status,
			Score:      score,
			Passed:     passed,
			EvalResult: evalResult,
		})
		if createErr != nil {
			return classifyStoreError("create run topic", createErr)
		}
		return nil
	}
	if err != nil {
		return classifyStoreError("load run topic", err)
	}
	currentStatus := topicStatus(current)
	if currentStatus == status && terminalTopicStatus(currentStatus) {
		return nil
	}
	if terminalTopicStatus(currentStatus) {
		if err := evalStore.DeleteRunTopic(ctx, runID, topicID); err != nil {
			return classifyStoreError("reset run topic", err)
		}
		_, createErr := evalStore.CreateRunTopic(ctx, store.CreateAgentEvalRunTopicInput{
			RunID:      runID,
			TopicID:    topicID,
			TestCaseID: current.TestCaseID,
			Status:     status,
			Score:      score,
			Passed:     passed,
			EvalResult: evalResult,
		})
		if createErr != nil {
			return classifyStoreError("recreate run topic", createErr)
		}
		return nil
	}
	input := store.UpdateAgentEvalRunTopicInput{
		Status:         &status,
		ExpectedStatus: &currentStatus,
		EvalResult:     store.SetOptional[any](evalResult),
	}
	if score != nil {
		input.Score = store.SetOptional(score)
	} else {
		input.Score = store.ClearOptional[*float64]()
	}
	if passed != nil {
		input.Passed = store.SetOptional(passed)
	} else {
		input.Passed = store.ClearOptional[*bool]()
	}
	if _, _, err := evalStore.UpdateRunTopic(ctx, runID, topicID, input); err != nil {
		return classifyStoreError("update run topic", err)
	}
	return nil
}

func (r *Runner) resolveCase(
	ctx context.Context,
	evalStore Store,
	run *store.AgentEvalRunRecord,
	testCaseID string,
) (resolvedCase, error) {
	testCase, err := evalStore.GetTestCase(ctx, testCaseID)
	if err != nil {
		return resolvedCase{}, classifyStoreError("load test case", err)
	}
	if testCase.DatasetID != run.DatasetID {
		return resolvedCase{}, cancelError("eval: test case does not belong to the run dataset")
	}
	dataset, err := evalStore.GetDataset(ctx, run.DatasetID)
	if err != nil {
		return resolvedCase{}, classifyStoreError("load dataset", err)
	}
	var benchmark *store.AgentEvalBenchmarkRecord
	if dataset.BenchmarkID != nil && strings.TrimSpace(*dataset.BenchmarkID) != "" {
		loaded, loadErr := evalStore.GetBenchmark(ctx, *dataset.BenchmarkID)
		if loadErr != nil && !errors.Is(loadErr, store.ErrNotFound) {
			return resolvedCase{}, classifyStoreError("load benchmark", loadErr)
		}
		benchmark = loaded
	}
	var environment *store.AgentEvalEnvironmentRecord
	if testCase.EnvironmentID != nil && strings.TrimSpace(*testCase.EnvironmentID) != "" {
		loaded, loadErr := evalStore.GetEnvironment(ctx, *testCase.EnvironmentID)
		if loadErr != nil && !errors.Is(loadErr, store.ErrNotFound) {
			return resolvedCase{}, classifyStoreError("load environment", loadErr)
		}
		environment = loaded
	}
	return resolveCase(testCase, dataset, environment, benchmark), nil
}

func (r *Runner) onTrajectoryComplete(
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
	selected, err := r.selectedCases(ctx, evalStore, run, config)
	if err != nil {
		return err
	}
	generation := generationOf(args.ExecutionID)
	pending, err := r.pendingAttempts(ctx, evalStore, run.ID, selected, config.K, generation)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return nil
	}
	topics, err := loadRunTopics(ctx, evalStore, run.ID)
	if err != nil {
		return err
	}
	return r.enqueue(ctx, workflow.AgentEvalRunArgs{
		Action:      workflow.ActionAgentEvalFinalizeRun,
		RunID:       run.ID,
		UserID:      args.UserID,
		WorkspaceID: args.WorkspaceID,
		ExecutionID: finalizeExecutionID(generation, topics),
	})
}

func (r *Runner) finalizeRun(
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
	selected, err := r.selectedCases(ctx, evalStore, run, config)
	if err != nil {
		return err
	}
	topics, err := loadRunTopics(ctx, evalStore, run.ID)
	if err != nil {
		return err
	}
	metrics := AggregateRunMetrics(topics, config.K, len(selected))
	if metrics.PendingCases > 0 {
		return updateRunMetricsOnly(ctx, evalStore, run, metrics)
	}
	status := RunStatusFromMetrics(metrics)
	if status == "" {
		return nil
	}
	return r.setRunStatus(ctx, evalStore, run, status, metrics)
}

// ResumeRun enqueues resume actions for every externally-waiting case of a
// run. Callers invoke it after an external evaluator reports readiness.
func (r *Runner) ResumeRun(ctx context.Context, scope RunScope, runID string) (int, error) {
	evalStore := r.stores(scope)
	run, err := loadRun(ctx, evalStore, runID)
	if err != nil {
		return 0, err
	}
	if run.Status == core.EvalRunStatusAborted {
		return 0, nil
	}
	topics, err := loadRunTopics(ctx, evalStore, runID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, topic := range topics {
		if topicStatus(topic) != core.EvalRunTopicStatusExternal {
			continue
		}
		attempt := attemptFromResult(topic.EvalResult)
		generation := generationFromResult(topic.EvalResult)
		action := workflow.ActionAgentEvalResumeAgentTrajectory
		if attempt > 1 {
			action = workflow.ActionAgentEvalResumeThreadTrajectory
		}
		if err := r.enqueue(ctx, workflow.AgentEvalRunArgs{
			Action:      action,
			RunID:       run.ID,
			UserID:      scope.UserID,
			WorkspaceID: scope.WorkspaceID,
			TestCaseID:  topic.TestCaseID,
			TopicID:     topic.TopicID,
			ExecutionID: attemptExecutionID(generation, attempt),
		}); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func attemptFromResult(evalResult any) int {
	values := mapFromAny(evalResult)
	attempt := intFromMap(values, "attempt", 1)
	if attempt < 1 {
		return 1
	}
	return attempt
}

func generationFromResult(evalResult any) string {
	values := mapFromAny(evalResult)
	generation := stringFromMap(values, "generation", "g0")
	if generation == "" {
		return "g0"
	}
	return generation
}

func ensureResultMap(values map[string]any) map[string]any {
	if values == nil {
		return map[string]any{}
	}
	return values
}

func boolPointer(value bool) *bool {
	return &value
}
