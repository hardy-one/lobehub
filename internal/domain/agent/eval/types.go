// Package eval implements the Agent/RAG evaluation execution loop on top of
// the L3 eval persistence store and the L4A River workflow scheduler. It owns
// deterministic scoring, experiment triggering, benchmark import, memory
// extraction and an injectable external-eval adapter; model/provider and
// sandbox I/O stay behind ports.
package eval

import (
	"context"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// RunScope is the verified user/workspace pair a run executes under.
type RunScope struct {
	UserID      string
	WorkspaceID string
	AgentID     string
}

// Store is the subset of store.AgentEvalStore consumed by the execution loop.
// It is an interface so the workflow port can be unit-tested with fakes while
// production and PG tests use *store.AgentEvalStore.
type Store interface {
	GetRun(ctx context.Context, id string) (*store.AgentEvalRunRecord, error)
	UpdateRun(ctx context.Context, id string, input store.UpdateAgentEvalRunInput) (*store.AgentEvalRunRecord, error)
	UpdateRunStatus(ctx context.Context, id string, input store.UpdateAgentEvalRunStatusInput) (*store.AgentEvalRunRecord, bool, error)
	GetDataset(ctx context.Context, id string) (*store.AgentEvalDatasetRecord, error)
	GetBenchmark(ctx context.Context, id string) (*store.AgentEvalBenchmarkRecord, error)
	CreateBenchmark(ctx context.Context, input store.CreateAgentEvalBenchmarkInput) (*store.AgentEvalBenchmarkRecord, error)
	UpdateBenchmark(ctx context.Context, id string, input store.UpdateAgentEvalBenchmarkInput) (*store.AgentEvalBenchmarkRecord, error)
	CreateDataset(ctx context.Context, input store.CreateAgentEvalDatasetInput) (*store.AgentEvalDatasetRecord, error)
	UpdateDataset(ctx context.Context, id string, input store.UpdateAgentEvalDatasetInput) (*store.AgentEvalDatasetRecord, error)
	GetEnvironment(ctx context.Context, id string) (*store.AgentEvalEnvironmentRecord, error)
	CreateEnvironment(ctx context.Context, input store.CreateAgentEvalEnvironmentInput) (*store.AgentEvalEnvironmentRecord, error)
	UpdateEnvironment(ctx context.Context, id string, input store.UpdateAgentEvalEnvironmentInput) (*store.AgentEvalEnvironmentRecord, error)
	GetTestCase(ctx context.Context, id string) (*store.AgentEvalTestCaseRecord, error)
	ListTestCases(ctx context.Context, params store.ListAgentEvalTestCasesParams) ([]*store.AgentEvalTestCaseRecord, int, error)
	CreateTestCase(ctx context.Context, input store.CreateAgentEvalTestCaseInput) (*store.AgentEvalTestCaseRecord, error)
	UpdateTestCase(ctx context.Context, id string, input store.UpdateAgentEvalTestCaseInput) (*store.AgentEvalTestCaseRecord, error)
	ListRunTopics(ctx context.Context, params store.ListAgentEvalRunTopicsParams) ([]*store.AgentEvalRunTopicRecord, int, error)
	GetRunTopic(ctx context.Context, runID, topicID string) (*store.AgentEvalRunTopicRecord, error)
	CreateRunTopic(ctx context.Context, input store.CreateAgentEvalRunTopicInput) (*store.AgentEvalRunTopicRecord, error)
	UpdateRunTopic(ctx context.Context, runID, topicID string, input store.UpdateAgentEvalRunTopicInput) (*store.AgentEvalRunTopicRecord, bool, error)
	DeleteRunTopic(ctx context.Context, runID, topicID string) error
	ListMemories(ctx context.Context, params store.ListAgentEvalMemoriesParams) ([]*store.AgentEvalMemoryRecord, int, error)
	CreateMemory(ctx context.Context, input store.CreateAgentEvalMemoryInput) (*store.AgentEvalMemoryRecord, error)
}

// CaseExecutionRequest is one attempt of one eval test case.
type CaseExecutionRequest struct {
	Scope       RunScope
	RunID       string
	TestCaseID  string
	Attempt     int
	Generation  string
	Thread      bool
	Phase       string
	TopicID     string
	AgentID     string
	Instruction string
	Input       string
	Expected    string
	Model       string
	Provider    string
	MaxSteps    int
	Timeout     time.Duration
	EvalMode    string
	EvalConfig  map[string]any
	Environment map[string]any
}

// MemoryDraft is one agent-written memory produced by a case attempt.
type MemoryDraft struct {
	Layer          string
	Title          string
	Summary        string
	Details        string
	MemoryCategory string
	MemoryType     string
	Tags           []string
	Payload        map[string]any
	RemovedReason  string
}

// CaseExecutionResult is the outcome of one attempt.
type CaseExecutionResult struct {
	TopicID    string
	Content    string
	Reasoning  string
	Status     string
	Error      string
	ErrorPhase string
	Usage      model.Usage
	Steps      int
	ToolCalls  int
	LLMCalls   int
	DurationMs int64
	Memories   []MemoryDraft
}

// CaseExecutor runs one eval attempt through the AgentRuntime (or a fake in
// tests). It must honor ctx cancellation so a run abort stops in-flight work.
type CaseExecutor interface {
	ExecuteCase(ctx context.Context, request CaseExecutionRequest) (CaseExecutionResult, error)
}

// TopicProvisioner ensures the topic row referenced by a run-topic exists and
// is owned by the run scope. Implementations must be idempotent by topic id.
type TopicProvisioner interface {
	EnsureEvalTopic(
		ctx context.Context,
		scope RunScope,
		topicID string,
		title string,
		metadata map[string]any,
	) error
}

// RuleVerdict is one LLM-judge verdict for a must/must-not checklist rule.
type RuleVerdict struct {
	Index   int    `json:"index"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

// JudgeRequest is one LLM-judge grading call.
type JudgeRequest struct {
	RubricID string
	Strategy string
	Criteria string
	System   string
	Input    string
	Expected string
	Actual   string
	Provider string
	Model    string
}

// JudgeResult is the judge's verdict.
type JudgeResult struct {
	Score    float64
	Passed   bool
	Reason   string
	Verdicts []RuleVerdict
}

// JudgePort grades rubrics that require a model (llm-rubric, rule-checklist,
// answer-relevance). Without an injected port those rubrics fail closed as
// judge errors.
type JudgePort interface {
	Judge(ctx context.Context, request JudgeRequest) (JudgeResult, error)
}

// ExternalEvalRequest is one submission to an external evaluation adapter.
type ExternalEvalRequest struct {
	RunID      string
	TestCaseID string
	Attempt    int
	Input      string
	Expected   string
	Actual     string
	EvalMode   string
	Rubrics    []Rubric
	EvalConfig map[string]any
}

// ExternalEvalPollRequest asks for the current verdict of a submission.
type ExternalEvalPollRequest struct {
	RunID      string
	TestCaseID string
	Attempt    int
	ExternalID string
}

// ExternalEvalResult is the adapter's verdict. Status is pending, completed
// or failed. Pending keeps the case waiting; failed maps to an error case.
type ExternalEvalResult struct {
	ExternalID string
	Status     string
	Score      *float64
	Passed     *bool
	Reason     string
	Details    map[string]any
}

// ExternalEvalAdapter bridges external eval scoring. The local fake marks
// cases pending on submit and scores deterministically on poll.
type ExternalEvalAdapter interface {
	Submit(ctx context.Context, request ExternalEvalRequest) (ExternalEvalResult, error)
	Poll(ctx context.Context, request ExternalEvalPollRequest) (ExternalEvalResult, error)
}

// BenchmarkPackage is the JSON benchmark/dataset import payload. IDs are
// optional: when absent deterministic IDs are derived from the identifiers
// so repeated imports are idempotent.
type BenchmarkPackage struct {
	SchemaVersion int                     `json:"schemaVersion,omitempty"`
	Benchmark     *BenchmarkPackageItem   `json:"benchmark,omitempty"`
	Dataset       BenchmarkPackageDataset `json:"dataset"`
	Environments  []EnvironmentPackage    `json:"environments,omitempty"`
	Cases         []BenchmarkPackageCase  `json:"cases"`
}

// BenchmarkPackageItem describes the benchmark metadata in an import payload.
type BenchmarkPackageItem struct {
	ID           string           `json:"id,omitempty"`
	Identifier   string           `json:"identifier"`
	Name         string           `json:"name"`
	Description  string           `json:"description,omitempty"`
	Rubrics      []map[string]any `json:"rubrics,omitempty"`
	ReferenceURL string           `json:"referenceUrl,omitempty"`
	Metadata     map[string]any   `json:"metadata,omitempty"`
}

// BenchmarkPackageDataset describes the dataset metadata in an import payload.
type BenchmarkPackageDataset struct {
	ID          string         `json:"id,omitempty"`
	Identifier  string         `json:"identifier"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	EvalMode    string         `json:"evalMode,omitempty"`
	EvalConfig  map[string]any `json:"evalConfig,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

// EnvironmentPackage describes one reusable case environment.
type EnvironmentPackage struct {
	ID          string         `json:"id,omitempty"`
	Identifier  string         `json:"identifier,omitempty"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Config      map[string]any `json:"config,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

// BenchmarkPackageCase describes one test case in an import payload.
type BenchmarkPackageCase struct {
	ID            string         `json:"id,omitempty"`
	CaseID        string         `json:"caseId,omitempty"`
	EnvironmentID string         `json:"environmentId,omitempty"`
	Content       map[string]any `json:"content"`
	EvalMode      string         `json:"evalMode,omitempty"`
	EvalConfig    map[string]any `json:"evalConfig,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	SortOrder     *int           `json:"sortOrder,omitempty"`
}

// ImportResult summarizes a benchmark package import.
type ImportResult struct {
	BenchmarkID    string   `json:"benchmarkId,omitempty"`
	DatasetID      string   `json:"datasetId"`
	EnvironmentIDs []string `json:"environmentIds,omitempty"`
	CreatedCases   int      `json:"createdCases"`
	UpdatedCases   int      `json:"updatedCases"`
	SkippedCases   int      `json:"skippedCases"`
	Replaced       bool     `json:"replaced"`
}
