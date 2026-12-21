package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// ErrorKind classifies persistence failures without exposing SQL text or
// bound values.
type ErrorKind string

const (
	// ErrorKindInvalidInput marks NOT NULL, CHECK, type, length, and numeric
	// conversion violations plus caller-side validation failures.
	ErrorKindInvalidInput ErrorKind = "invalid input"
	// ErrorKindConflict marks unique and exclusion constraint violations.
	ErrorKindConflict ErrorKind = "conflict"
	// ErrorKindReference marks foreign-key violations and missing referenced rows.
	ErrorKindReference ErrorKind = "missing reference"
	// ErrorKindNotFound marks scoped lookups that matched no row.
	ErrorKindNotFound ErrorKind = "not found"
	// ErrorKindDatabase marks any other database failure.
	ErrorKindDatabase ErrorKind = "database failure"
)

var (
	// ErrNilDB is returned when a store has no database handle.
	ErrNilDB = errors.New("agent/store: nil database")
	// ErrInvalidInput matches validation failures and invalid database input
	// errors (NOT NULL, CHECK, type, length, numeric conversion).
	ErrInvalidInput = errors.New("agent/store: invalid input")
	// ErrConflict matches any unique/exclusion constraint violation.
	ErrConflict = errors.New("agent/store: conflict")
	// ErrAgentIDConflict matches the agents primary key.
	ErrAgentIDConflict = errors.New("agent/store: agent id already exists")
	// ErrAgentSlugConflict matches agents_slug_user_id_unique or
	// agents_slug_workspace_id_unique.
	ErrAgentSlugConflict = errors.New("agent/store: agent slug already exists in scope")
	// ErrAgentTransferInProgress matches a pending agent_history_jobs transfer
	// covering one of the requested agents.
	ErrAgentTransferInProgress = errors.New("agent/store: agent history transfer is in progress")
	// ErrAgentCopyInProgress matches a pending agent_history_jobs copy whose
	// source still reads the requested agents.
	ErrAgentCopyInProgress = errors.New("agent/store: agent history copy is in progress")
	// ErrAgentSharedTransfer matches an existing agent_shares row blocking a
	// transfer.
	ErrAgentSharedTransfer = errors.New("agent/store: agent has a share and cannot be transferred")
	// ErrAgentOwnedGroup matches a chat group membership that owns the agent's
	// lifecycle.
	ErrAgentOwnedGroup = errors.New("agent/store: agent belongs to a chat group")
	// ErrAgentForeignContent matches a transfer of cascaded rows authored by
	// someone other than the caller when the caller is not the primary owner.
	ErrAgentForeignContent = errors.New("agent/store: transfer carries other members' conversations")
	// ErrAgentWorktreeCleanupPending matches a purge blocked because a topic
	// owned worktree cleanup is still waiting on its device.
	ErrAgentWorktreeCleanupPending = errors.New("agent/store: owned worktree cleanup is waiting for its device")
	// ErrAgentFileObjectCleanup matches a purge whose stored-object deletion
	// failed; the transaction rolled back and can be retried.
	ErrAgentFileObjectCleanup = errors.New("agent/store: delete released file object")
	// ErrTransferRequestPending matches resource_transfer_requests_pending_resource_unique:
	// the agent already carries a live same-workspace handover request.
	ErrTransferRequestPending = errors.New("agent/store: agent already has a pending ownership transfer request")
	// ErrTransferRequestNotFound matches a request missing from the caller's
	// workspace or not addressed to the caller.
	ErrTransferRequestNotFound = errors.New("agent/store: ownership transfer request not found")
	// ErrTransferRequestNotPending matches a request that has already resolved.
	ErrTransferRequestNotPending = errors.New("agent/store: ownership transfer request is not pending")
	// ErrTransferRequestExpired matches a pending request past its TTL.
	ErrTransferRequestExpired = errors.New("agent/store: ownership transfer request expired")
	// ErrTransferRequestStale matches a request whose agent owner changed
	// since the request was created.
	ErrTransferRequestStale = errors.New("agent/store: ownership transfer request is stale")
	// ErrTransferRecipientIneligible matches an accept by a recipient who is no
	// longer an active workspace member.
	ErrTransferRecipientIneligible = errors.New("agent/store: transfer recipient is not an active workspace member")
	// ErrTransferRecipientViewer matches an accept by a recipient downgraded
	// to workspace viewer.
	ErrTransferRecipientViewer = errors.New("agent/store: transfer recipient cannot own resources")
	// ErrAccountRoutingConflict matches agent_accounts_provider_identifier_unique:
	// a live account already holds this routing key.
	ErrAccountRoutingConflict = errors.New("agent/store: agent account routing key already exists")
	// ErrAccountAgentConflict matches
	// agent_accounts_agent_kind_provider_identifier_unique: the same agent
	// already holds this live kind/provider/identifier combination.
	ErrAccountAgentConflict = errors.New("agent/store: agent already has a live account with this kind, provider and identifier")
	// ErrDocumentBindingConflict matches
	// agent_documents_agent_document_user_unique: the same agent already binds
	// this document for the caller.
	ErrDocumentBindingConflict = errors.New("agent/store: agent already binds this document")
	// ErrLabelNameConflict matches agent_labels_user_id_name_unique or
	// agent_labels_workspace_id_name_unique.
	ErrLabelNameConflict = errors.New("agent/store: agent label name already exists in this scope")
	// ErrLabelNotFound matches a label id missing from the caller's scope.
	ErrLabelNotFound = errors.New("agent/store: agent label not found in current scope")
	// ErrLabelArchived matches an archived label that cannot receive a new
	// assignment.
	ErrLabelArchived = errors.New("agent/store: agent label is archived")
	// ErrShareSlugConflict matches a custom share slug already held by another
	// share.
	ErrShareSlugConflict = errors.New("agent/store: agent share slug already exists")
	// ErrQuotaWindowConflict matches agent_quota_windows_natural_key_unique.
	ErrQuotaWindowConflict = errors.New("agent/store: quota window already exists")
	// ErrQuotaLedgerEventConflict matches
	// agent_quota_usage_ledger_external_event_unique outside the caller's scope.
	ErrQuotaLedgerEventConflict = errors.New("agent/store: quota usage ledger event already exists")
	// ErrCronJobExhausted matches a cron job whose finite execution limit has
	// reached zero and cannot be resumed without resetting counters.
	ErrCronJobExhausted = errors.New("agent/store: cron job execution limit is exhausted")
	// ErrHistoryJobAssociationConflict matches the per-job unique indexes on
	// agents, groups and topics.
	ErrHistoryJobAssociationConflict = errors.New("agent/store: agent history job association already exists")
	// ErrHistoryJobInvalidState matches an invalid history job status
	// transition or progress change.
	ErrHistoryJobInvalidState = errors.New("agent/store: agent history job state transition is not allowed")
	// ErrOperationConflict matches an agent_operations primary-key collision
	// whose existing row does not match the idempotent create request.
	ErrOperationConflict = errors.New("agent/store: agent operation already exists")
	// ErrOperationInvalidState matches an invalid operation transition, stale
	// expected status, or conflicting terminal replay.
	ErrOperationInvalidState = errors.New("agent/store: agent operation state transition is not allowed")
	// ErrInterventionIdentityConflict matches a batch identity collision or
	// any intervention unique index that makes the sealed snapshot ambiguous.
	ErrInterventionIdentityConflict = errors.New("agent/store: agent intervention identity conflicts with an existing batch")
	// ErrInterventionInvalidState matches an invalid intervention transition
	// or a stale expected version.
	ErrInterventionInvalidState = errors.New("agent/store: agent intervention state transition is not allowed")
	// ErrInterventionResolutionConflict matches reuse of a
	// resolution_request_id for a different decision.
	ErrInterventionResolutionConflict = errors.New("agent/store: agent intervention resolution request conflicts with an earlier request")
	// ErrEvalIDConflict matches a primary-key collision in an agent_eval_*
	// table whose existing row is outside the caller's scope or differs from an
	// idempotent create request.
	ErrEvalIDConflict = errors.New("agent/store: agent eval resource id already exists")
	// ErrEvalIdentifierConflict matches the scoped unique identifier indexes on
	// benchmarks, datasets and environments.
	ErrEvalIdentifierConflict = errors.New("agent/store: agent eval identifier already exists in this scope")
	// ErrEvalAssociationConflict matches duplicate experiment-benchmark and
	// run-topic associations.
	ErrEvalAssociationConflict = errors.New("agent/store: agent eval association already exists")
	// ErrEvalInvalidState matches an illegal run or run-topic transition, an
	// active-run guard, or a stale expected status.
	ErrEvalInvalidState = errors.New("agent/store: agent eval state transition is not allowed")
	// ErrEvalFixedDataset matches mutation of cases in a fixed Lobe Bench
	// dataset after its cases have been created.
	ErrEvalFixedDataset = errors.New("agent/store: fixed Lobe Bench dataset cases cannot be changed")
	// ErrReferenceViolation matches foreign-key violations and referenced rows
	// missing or outside the caller's scope.
	ErrReferenceViolation = errors.New("agent/store: missing reference")
	// ErrNotFound matches a scoped lookup or mutation that matched no row.
	ErrNotFound = errors.New("agent/store: not found")
	// ErrScopeMismatch is returned when a workspace-only operation runs
	// without a workspace scope.
	ErrScopeMismatch = errors.New("agent/store: workspace scope required")
	// ErrNotMember is returned when the actor holds no active workspace
	// membership for the workspace.
	ErrNotMember = errors.New("agent/store: not an active workspace member")
	// ErrDatabase matches unclassified database errors.
	ErrDatabase = errors.New("agent/store: database error")
)

// Error is the typed error returned by agent store operations. Error()
// includes the operation, classification, SQLSTATE and constraint name only —
// never SQL text, bound values, or raw driver messages.
type Error struct {
	Op         string
	Kind       ErrorKind
	SQLState   string
	Constraint string
	Sentinels  []error
	cause      error
}

// Error implements error.
func (e *Error) Error() string {
	switch {
	case e.Constraint != "":
		return fmt.Sprintf("agent/store: %s: %s (constraint %s)", e.Op, e.Kind, e.Constraint)
	case e.SQLState != "":
		return fmt.Sprintf("agent/store: %s: %s (SQLSTATE %s)", e.Op, e.Kind, e.SQLState)
	default:
		return fmt.Sprintf("agent/store: %s: %s", e.Op, e.Kind)
	}
}

// Is lets errors.Is match the classification and more specific sentinels.
func (e *Error) Is(target error) bool {
	for _, sentinel := range e.Sentinels {
		if errors.Is(sentinel, target) {
			return true
		}
	}
	return false
}

// Unwrap exposes the sentinels for errors.Is/errors.As.
func (e *Error) Unwrap() error {
	switch len(e.Sentinels) {
	case 0:
		return e.cause
	case 1:
		return e.Sentinels[0]
	default:
		return errors.Join(e.Sentinels...)
	}
}

// Cause returns the original driver error for diagnostics. Do not log it to
// untrusted surfaces.
func (e *Error) Cause() error {
	return e.cause
}

func mapDBError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("agent/store: %s: %w", op, err)
	}
	if ctx != nil && ctx.Err() != nil {
		return fmt.Errorf("agent/store: %s: %w", op, ctx.Err())
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		storeErr := &Error{
			Op:         op,
			SQLState:   pgErr.Code,
			Constraint: pgErr.ConstraintName,
			cause:      err,
		}
		switch pgErr.Code {
		case "23505", "23P01":
			storeErr.Kind = ErrorKindConflict
			storeErr.Sentinels = conflictSentinels(pgErr.ConstraintName)
		case "23503":
			storeErr.Kind = ErrorKindReference
			storeErr.Sentinels = []error{ErrReferenceViolation}
		case "23502", "23514", "22001", "22003", "22P02", "22007", "22008", "22012":
			storeErr.Kind = ErrorKindInvalidInput
			storeErr.Sentinels = []error{ErrInvalidInput}
		default:
			storeErr.Kind = ErrorKindDatabase
			storeErr.Sentinels = []error{ErrDatabase}
		}
		return storeErr
	}

	return &Error{
		Op:        op,
		Kind:      ErrorKindDatabase,
		Sentinels: []error{ErrDatabase},
		cause:     err,
	}
}

func conflictSentinels(constraint string) []error {
	sentinels := []error{ErrConflict}
	switch constraint {
	case "agents_pkey":
		sentinels = append(sentinels, ErrAgentIDConflict)
	case "agents_slug_user_id_unique", "agents_slug_workspace_id_unique":
		sentinels = append(sentinels, ErrAgentSlugConflict)
	case "resource_transfer_requests_pending_resource_unique":
		sentinels = append(sentinels, ErrTransferRequestPending)
	case "agent_accounts_provider_identifier_unique":
		sentinels = append(sentinels, ErrAccountRoutingConflict)
	case "agent_accounts_agent_kind_provider_identifier_unique":
		sentinels = append(sentinels, ErrAccountAgentConflict)
	case "agent_documents_agent_document_user_unique":
		sentinels = append(sentinels, ErrDocumentBindingConflict)
	case "agent_labels_user_id_name_unique", "agent_labels_workspace_id_name_unique":
		sentinels = append(sentinels, ErrLabelNameConflict)
	case "agent_label_assignments_label_id_agent_id_unique":
		sentinels = append(sentinels, ErrConflict)
	case "agent_quota_windows_natural_key_unique":
		sentinels = append(sentinels, ErrQuotaWindowConflict)
	case "agent_quota_usage_ledger_external_event_unique":
		sentinels = append(sentinels, ErrQuotaLedgerEventConflict)
	case "agent_history_job_agents_job_id_agent_id_unique",
		"agent_history_job_groups_job_id_group_id_unique",
		"agent_history_job_topics_job_id_topic_id_unique":
		sentinels = append(sentinels, ErrHistoryJobAssociationConflict)
	case "agent_operations_pkey":
		sentinels = append(sentinels, ErrOperationConflict)
	case "agent_interventions_operation_batch_tool_call_unique",
		"agent_interventions_operation_batch_item_unique",
		"agent_interventions_owner_activity_item_unique",
		"agent_interventions_review_token_hash_unique":
		sentinels = append(sentinels, ErrInterventionIdentityConflict)
	case "agent_intervention_resolutions_request_unique":
		sentinels = append(sentinels, ErrInterventionResolutionConflict)
	case "agent_eval_benchmarks_pkey", "agent_eval_datasets_pkey",
		"agent_eval_environments_pkey", "agent_eval_experiments_pkey",
		"agent_eval_runs_pkey", "agent_eval_test_cases_pkey",
		"agent_eval_memories_pkey":
		sentinels = append(sentinels, ErrEvalIDConflict)
	case "agent_eval_benchmarks_identifier_user_id_unique",
		"agent_eval_benchmarks_identifier_workspace_id_unique",
		"agent_eval_datasets_identifier_user_id_unique",
		"agent_eval_datasets_identifier_workspace_id_unique",
		"agent_eval_environments_identifier_user_id_unique",
		"agent_eval_environments_identifier_workspace_id_unique":
		sentinels = append(sentinels, ErrEvalIdentifierConflict)
	case "agent_eval_experiment_benchmarks_experiment_id_benchmark_id_pk",
		"agent_eval_run_topics_run_id_topic_id_pk":
		sentinels = append(sentinels, ErrEvalAssociationConflict)
	}
	return sentinels
}

func invalidInputError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrInvalidInput},
		cause:     fmt.Errorf("%s", detail),
	}
}

func conflictError(op string, sentinels ...error) error {
	all := make([]error, 0, len(sentinels)+1)
	all = append(all, ErrConflict)
	all = append(all, sentinels...)
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: all,
	}
}

func stateError(op string, sentinel error) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: []error{sentinel},
	}
}

func notFoundError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindNotFound,
		Sentinels: []error{ErrNotFound},
		cause:     fmt.Errorf("%s", detail),
	}
}

func referenceError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation},
		cause:     fmt.Errorf("%s", detail),
	}
}
