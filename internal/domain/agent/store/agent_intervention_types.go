package store

import (
	"database/sql"
	"time"
)

// AgentInterventionStoreOptions configures a per-request intervention store.
type AgentInterventionStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateAgentInterventionItemInput describes one item in a sealed batch.
type CreateAgentInterventionItemInput struct {
	AllowedActions      []string
	CanonicalToolKey    *string
	InteractionKind     string
	Provider            *string
	RequestRevisionHash string
	ReviewContext       map[string]any
	ReviewTokenHash     string
	Risk                map[string]any
	SanitizedRequest    map[string]any
	Surface             string
	ToolCallID          string
	ToolMessageID       *string
}

// CreateAgentInterventionBatchInput is the atomic batch insert payload for
// public.agent_interventions.
type CreateAgentInterventionBatchInput struct {
	ActivityKey             string
	ApprovalMode            *string
	BatchID                 string
	Deadline                time.Time
	Items                   []CreateAgentInterventionItemInput
	OperationID             string
	Provider                *string
	Source                  string
	StepIndex               int
	SystemActionEligibility string
}

// AgentInterventionRecord mirrors one public.agent_interventions row.
type AgentInterventionRecord struct {
	ID                      string
	OperationID             string
	ToolCallID              string
	ToolMessageID           *string
	UserID                  string
	WorkspaceID             *string
	Source                  string
	Provider                *string
	InteractionKind         string
	Surface                 string
	SystemActionEligibility string
	ApprovalMode            *string
	BatchID                 string
	ActivityKey             string
	StepIndex               int
	ItemIndex               int
	ItemCount               int
	Sealed                  bool
	CanonicalToolKey        *string
	RequestRevisionHash     string
	AllowedActions          []string
	Risk                    map[string]any
	ReviewTokenHash         string
	ReviewContext           map[string]any
	SanitizedRequest        map[string]any
	Deadline                time.Time
	Status                  string
	ResolutionID            *string
	ResolvingAt             *time.Time
	PublishedAt             *time.Time
	ResolvedAt              *time.Time
	ProducerAckAt           *time.Time
	Version                 int
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// ListAgentInterventionsParams filters and paginates scoped interventions.
type ListAgentInterventionsParams struct {
	OperationID     *string
	BatchID         *string
	Status          *string
	Source          *string
	InteractionKind *string
	ToolCallID      *string
	ResolutionID    *string
	CreatedFrom     *time.Time
	CreatedTo       *time.Time
	DeadlineFrom    *time.Time
	DeadlineTo      *time.Time
	Limit           int
	Offset          int
}

// ResolveAgentInterventionBatchInput is the atomic decision payload.
type ResolveAgentInterventionBatchInput struct {
	Action                        map[string]any
	BatchID                       string
	ExpectedItemCount             int
	ExpectedRequestRevisionHashes map[string]string
	ExpectedVersions              map[string]int
	OperationID                   string
	ResolutionRequestID           string
	Scope                         string
	SelectedInterventionIDs       []string
}

// AgentInterventionResolutionRecord mirrors one
// public.agent_intervention_resolutions row.
type AgentInterventionResolutionRecord struct {
	ID                            string
	ResolutionRequestID           string
	OperationID                   string
	BatchID                       string
	Source                        string
	UserID                        string
	WorkspaceID                   *string
	ActorID                       string
	Scope                         string
	SelectedInterventionIDs       []string
	ExpectedVersions              map[string]int
	ExpectedRequestRevisionHashes map[string]string
	ExpectedItemCount             int
	Action                        map[string]any
	CustomExecutionInputHash      *string
	CustomExecutionState          *string
	CustomExecutionAttempt        *int
	CustomExecutionLeaseToken     *string
	CustomExecutionLeaseExpiresAt *time.Time
	CustomExecutionResult         map[string]any
	RememberToolKey               *string
	RememberEffectStatus          *string
	OriginalArguments             *string
	EditedArguments               *string
	OriginalRequestRevisionHash   *string
	EditedRequestRevisionHash     *string
	ArgumentEffectStatus          *string
	Status                        string
	ResolvingAt                   time.Time
	PublishedAt                   *time.Time
	ContinuationStartedAt         *time.Time
	ProducerAckAt                 *time.Time
	TerminalAt                    *time.Time
	RolledBackAt                  *time.Time
	Version                       int
	CreatedAt                     time.Time
	UpdatedAt                     time.Time
}

// ListAgentInterventionResolutionsParams filters and paginates resolutions.
type ListAgentInterventionResolutionsParams struct {
	OperationID         *string
	BatchID             *string
	Status              *string
	Source              *string
	ActorID             *string
	ResolutionRequestID *string
	CreatedFrom         *time.Time
	CreatedTo           *time.Time
	Limit               int
	Offset              int
}

// AgentInterventionStore is the PostgreSQL store for
// public.agent_interventions and public.agent_intervention_resolutions.
type AgentInterventionStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}
