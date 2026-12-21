package store

import (
	"database/sql"
	"strings"
	"time"
)

// AgentEvalStoreOptions configures a per-request eval store. Personal reads and
// writes require user_id = UserID AND workspace_id IS NULL; workspace reads and
// writes require workspace_id = WorkspaceID. System rows (user_id IS NULL AND
// workspace_id IS NULL) are readable in either scope and mutable in neither.
type AgentEvalStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// AgentEvalStore is the PostgreSQL store for all public.agent_eval_* tables.
type AgentEvalStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentEvalStore creates a per-request eval store.
func NewAgentEvalStore(db *sql.DB, opts AgentEvalStoreOptions) *AgentEvalStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentEvalStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

type AgentEvalBenchmarkRecord struct {
	ID           string
	Identifier   string
	Name         string
	Description  *string
	Rubrics      any
	ReferenceURL *string
	Metadata     map[string]any
	IsSystem     bool
	AccessedAt   time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	UserID       *string
	WorkspaceID  *string
}

type CreateAgentEvalBenchmarkInput struct {
	ID           string
	Identifier   string
	Name         string
	Description  *string
	Rubrics      any
	ReferenceURL *string
	Metadata     map[string]any
	IsSystem     bool
}

type UpdateAgentEvalBenchmarkInput struct {
	Name         *string
	Description  Optional[*string]
	Rubrics      any
	ReferenceURL Optional[*string]
	Metadata     Optional[map[string]any]
}

func (u UpdateAgentEvalBenchmarkInput) Empty() bool {
	return u.Name == nil && !u.Description.Set && u.Rubrics == nil &&
		!u.ReferenceURL.Set && !u.Metadata.Set
}

type ListAgentEvalBenchmarksParams struct {
	IncludeSystem bool
	Keyword       *string
	Limit         int
	Offset        int
}

type AgentEvalDatasetRecord struct {
	ID                 string
	BenchmarkID        *string
	Identifier         string
	UserID             *string
	Name               string
	Description        *string
	EvalMode           *string
	EvalConfig         map[string]any
	Metadata           map[string]any
	AccessedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	SourceExperimentID *string
	WorkspaceID        *string
}

type CreateAgentEvalDatasetInput struct {
	ID                 string
	BenchmarkID        *string
	SourceExperimentID *string
	Identifier         string
	Name               string
	Description        *string
	EvalMode           *string
	EvalConfig         map[string]any
	Metadata           map[string]any
}

type UpdateAgentEvalDatasetInput struct {
	BenchmarkID        Optional[*string]
	SourceExperimentID Optional[*string]
	Name               *string
	Description        Optional[*string]
	EvalMode           Optional[*string]
	EvalConfig         Optional[map[string]any]
	Metadata           Optional[map[string]any]
}

func (u UpdateAgentEvalDatasetInput) Empty() bool {
	return !u.BenchmarkID.Set && !u.SourceExperimentID.Set && u.Name == nil &&
		!u.Description.Set && !u.EvalMode.Set && !u.EvalConfig.Set && !u.Metadata.Set
}

type ListAgentEvalDatasetsParams struct {
	BenchmarkID        *string
	SourceExperimentID *string
	Keyword            *string
	IncludeSystem      bool
	Limit              int
	Offset             int
}

type AgentEvalEnvironmentRecord struct {
	ID          string
	UserID      *string
	WorkspaceID *string
	Identifier  *string
	Name        string
	Description *string
	Config      any
	Metadata    map[string]any
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type CreateAgentEvalEnvironmentInput struct {
	ID          string
	Identifier  *string
	Name        string
	Description *string
	Config      any
	Metadata    map[string]any
}

type UpdateAgentEvalEnvironmentInput struct {
	Name        *string
	Description Optional[*string]
	Identifier  Optional[*string]
	Config      any
	Metadata    Optional[map[string]any]
}

func (u UpdateAgentEvalEnvironmentInput) Empty() bool {
	return u.Name == nil && !u.Description.Set && !u.Identifier.Set &&
		u.Config == nil && !u.Metadata.Set
}

type ListAgentEvalEnvironmentsParams struct {
	Keyword       *string
	IncludeSystem bool
	Limit         int
	Offset        int
}

type AgentEvalExperimentRecord struct {
	ID          string
	UserID      string
	Name        string
	Description *string
	Metadata    map[string]any
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	WorkspaceID *string
}

type AgentEvalExperimentBenchmarkRecord struct {
	ExperimentID string
	BenchmarkID  string
	UserID       string
	CreatedAt    time.Time
	WorkspaceID  *string
}

type CreateAgentEvalExperimentInput struct {
	ID           string
	Name         string
	Description  *string
	Metadata     map[string]any
	BenchmarkIDs []string
}

type UpdateAgentEvalExperimentInput struct {
	Name         *string
	Description  Optional[*string]
	Metadata     Optional[map[string]any]
	BenchmarkIDs Optional[[]string]
}

func (u UpdateAgentEvalExperimentInput) Empty() bool {
	return u.Name == nil && !u.Description.Set && !u.Metadata.Set && !u.BenchmarkIDs.Set
}

type ListAgentEvalExperimentsParams struct {
	Keyword *string
	Limit   int
	Offset  int
}

type AgentEvalRunRecord struct {
	ID            string
	DatasetID     string
	TargetAgentID *string
	UserID        string
	Name          *string
	Status        string
	Config        any
	Metrics       any
	StartedAt     *time.Time
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	ExperimentID  *string
	ParentRunID   *string
	WorkspaceID   *string
}

type CreateAgentEvalRunInput struct {
	ID            string
	DatasetID     string
	TargetAgentID *string
	Name          *string
	Status        string
	Config        any
	ExperimentID  *string
	ParentRunID   *string
}

type UpdateAgentEvalRunInput struct {
	Name          Optional[*string]
	DatasetID     *string
	TargetAgentID Optional[*string]
	ExperimentID  Optional[*string]
	Config        Optional[any]
}

func (u UpdateAgentEvalRunInput) Empty() bool {
	return !u.Name.Set && u.DatasetID == nil && !u.TargetAgentID.Set &&
		!u.ExperimentID.Set && !u.Config.Set
}

type UpdateAgentEvalRunStatusInput struct {
	Status         string
	ExpectedStatus *string
	Metrics        Optional[any]
	StartedAt      *time.Time
}

type ListAgentEvalRunsParams struct {
	DatasetID     *string
	ExperimentID  *string
	BenchmarkID   *string
	TargetAgentID *string
	Status        *string
	Keyword       *string
	Limit         int
	Offset        int
}

type AgentEvalRunTopicRecord struct {
	UserID      string
	WorkspaceID *string
	RunID       string
	TopicID     string
	TestCaseID  string
	Status      *string
	Score       *float64
	Passed      *bool
	EvalResult  any
	CreatedAt   time.Time
}

type CreateAgentEvalRunTopicInput struct {
	RunID      string
	TopicID    string
	TestCaseID string
	Status     string
	Score      *float64
	Passed     *bool
	EvalResult any
}

type UpdateAgentEvalRunTopicInput struct {
	Status         *string
	ExpectedStatus *string
	Score          Optional[*float64]
	Passed         Optional[*bool]
	EvalResult     Optional[any]
}

func (u UpdateAgentEvalRunTopicInput) Empty() bool {
	return u.Status == nil && u.ExpectedStatus == nil && !u.Score.Set &&
		!u.Passed.Set && !u.EvalResult.Set
}

type ListAgentEvalRunTopicsParams struct {
	RunID      *string
	TestCaseID *string
	TopicID    *string
	Status     *string
	Limit      int
	Offset     int
}

type AgentEvalTestCaseRecord struct {
	ID            string
	UserID        *string
	WorkspaceID   *string
	DatasetID     string
	EnvironmentID *string
	Content       any
	EvalMode      *string
	EvalConfig    map[string]any
	Metadata      map[string]any
	SortOrder     *int
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type CreateAgentEvalTestCaseInput struct {
	ID            string
	DatasetID     string
	EnvironmentID *string
	Content       any
	EvalMode      *string
	EvalConfig    map[string]any
	Metadata      map[string]any
	SortOrder     *int
}

type UpdateAgentEvalTestCaseInput struct {
	EnvironmentID Optional[*string]
	Content       any
	EvalMode      Optional[*string]
	EvalConfig    Optional[map[string]any]
	Metadata      Optional[map[string]any]
	SortOrder     Optional[*int]
}

func (u UpdateAgentEvalTestCaseInput) Empty() bool {
	return !u.EnvironmentID.Set && u.Content == nil && !u.EvalMode.Set &&
		!u.EvalConfig.Set && !u.Metadata.Set && !u.SortOrder.Set
}

type ListAgentEvalTestCasesParams struct {
	DatasetID      string
	IncludeRetired bool
	Keyword        *string
	Limit          int
	Offset         int
}

type AgentEvalMemoryRecord struct {
	ID             string
	UserID         string
	WorkspaceID    *string
	RunID          string
	TopicID        *string
	ThreadID       *string
	AttemptID      string
	Layer          string
	Source         string
	FixtureHash    *string
	Title          *string
	Summary        *string
	Details        *string
	MemoryCategory *string
	MemoryType     *string
	Tags           []string
	Payload        any
	Embedding      []float64
	CapturedAt     time.Time
	RemovedReason  *string
	Metadata       map[string]any
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type CreateAgentEvalMemoryInput struct {
	ID             string
	RunID          string
	TopicID        *string
	ThreadID       *string
	AttemptID      string
	Layer          string
	Source         string
	FixtureHash    *string
	Title          *string
	Summary        *string
	Details        *string
	MemoryCategory *string
	MemoryType     *string
	Tags           []string
	Payload        any
	Embedding      []float64
	CapturedAt     time.Time
	RemovedReason  *string
	Metadata       map[string]any
}

type UpdateAgentEvalMemoryInput struct {
	FixtureHash    Optional[*string]
	Title          Optional[*string]
	Summary        Optional[*string]
	Details        Optional[*string]
	MemoryCategory Optional[*string]
	MemoryType     Optional[*string]
	Tags           Optional[[]string]
	Payload        Optional[any]
	Embedding      Optional[[]float64]
	RemovedReason  Optional[*string]
	Metadata       Optional[map[string]any]
}

func (u UpdateAgentEvalMemoryInput) Empty() bool {
	return !u.FixtureHash.Set && !u.Title.Set && !u.Summary.Set && !u.Details.Set &&
		!u.MemoryCategory.Set && !u.MemoryType.Set && !u.Tags.Set && !u.Payload.Set &&
		!u.Embedding.Set && !u.RemovedReason.Set && !u.Metadata.Set
}

type ListAgentEvalMemoriesParams struct {
	RunID          *string
	TopicID        *string
	ThreadID       *string
	AttemptID      *string
	Layer          *string
	Source         *string
	IncludeRemoved bool
	Keyword        *string
	Limit          int
	Offset         int
}
