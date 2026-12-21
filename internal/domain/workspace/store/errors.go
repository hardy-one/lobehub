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
	// conversion violations.
	ErrorKindInvalidInput ErrorKind = "invalid input"
	// ErrorKindConflict marks unique and exclusion constraint violations.
	ErrorKindConflict ErrorKind = "conflict"
	// ErrorKindReference marks foreign-key violations.
	ErrorKindReference ErrorKind = "missing reference"
	// ErrorKindDatabase marks any other database failure.
	ErrorKindDatabase ErrorKind = "database failure"
)

var (
	// ErrNilDB is returned when a store has no database handle.
	ErrNilDB = errors.New("workspace/store: nil database")
	// ErrInvalidInput matches validation and invalid database input errors.
	ErrInvalidInput = errors.New("workspace/store: invalid input")
	// ErrConflict matches any unique/exclusion constraint violation.
	ErrConflict = errors.New("workspace/store: conflict")
	// ErrSlugConflict matches a duplicate workspaces.slug value.
	ErrSlugConflict = errors.New("workspace/store: workspace slug already exists")
	// ErrWorkspaceIDConflict matches a duplicate workspace primary key.
	ErrWorkspaceIDConflict = errors.New("workspace/store: workspace id already exists")
	// ErrActiveOwnerConflict matches workspace_members_unique_active_owner_idx.
	ErrActiveOwnerConflict = errors.New("workspace/store: workspace already has an active owner")
	// ErrMemberConflict matches a duplicate workspace_members primary key.
	ErrMemberConflict = errors.New("workspace/store: workspace member already exists")
	// ErrTeamIdentifierConflict matches workspace_teams_workspace_identifier_unique.
	ErrTeamIdentifierConflict = errors.New("workspace/store: team identifier already exists")
	// ErrTeamIDConflict matches a duplicate workspace_teams primary key or
	// (id, workspace_id) pair.
	ErrTeamIDConflict = errors.New("workspace/store: workspace team id already exists")
	// ErrTeamMemberConflict matches a duplicate workspace_team_members row.
	ErrTeamMemberConflict = errors.New("workspace/store: workspace team member already exists")
	// ErrInvitationIDConflict matches a duplicate workspace_invitations primary key.
	ErrInvitationIDConflict = errors.New("workspace/store: workspace invitation id already exists")
	// ErrInvitationTokenConflict matches workspace_invitations_token_unique.
	ErrInvitationTokenConflict = errors.New("workspace/store: workspace invitation token already exists")
	// ErrUserSettingsIDConflict matches a duplicate workspace_user_settings id.
	ErrUserSettingsIDConflict = errors.New("workspace/store: workspace user settings id already exists")
	// ErrUserSettingsConflict matches workspace_user_settings_workspace_id_user_id_unique.
	ErrUserSettingsConflict = errors.New("workspace/store: workspace user settings already exist")
	// ErrReferenceViolation matches foreign-key violations.
	ErrReferenceViolation = errors.New("workspace/store: missing reference")
	// ErrDatabase matches unclassified database errors.
	ErrDatabase = errors.New("workspace/store: database error")

	// ErrNotFound is returned when a required workspace or member is missing.
	ErrNotFound = errors.New("workspace/store: not found")
	// ErrPermissionDenied is returned when the actor lacks the required
	// workspace role or active membership.
	ErrPermissionDenied = errors.New("workspace/store: permission denied")
	// ErrScopeMismatch is returned when an operation targets a workspace other
	// than the one configured on the store.
	ErrScopeMismatch = errors.New("workspace/store: workspace outside configured scope")
	// ErrInvalidRole is returned for unsupported or non-assignable roles.
	ErrInvalidRole = errors.New("workspace/store: invalid workspace member role")
	// ErrSamePrimaryOwner is returned when transferring ownership to the
	// current primary owner.
	ErrSamePrimaryOwner = errors.New("workspace/store: new owner must be a different user")
	// ErrTargetNotMember is returned when an ownership transfer targets a user
	// without an active membership.
	ErrTargetNotMember = errors.New("workspace/store: target user is not an active member")
	// ErrTargetNotAdmin is returned when an ownership transfer targets a
	// member who is neither Admin nor a legacy Owner label.
	ErrTargetNotAdmin = errors.New("workspace/store: target user must be an admin")
	// ErrOwnerCannotBeRemoved is returned when a member removal targets the
	// primary owner.
	ErrOwnerCannotBeRemoved = errors.New("workspace/store: primary owner cannot be removed")
	// ErrOwnerCannotLeave is returned when the primary owner attempts to leave;
	// ownership must be transferred first.
	ErrOwnerCannotLeave = errors.New("workspace/store: primary owner cannot leave; transfer ownership first")
	// ErrOwnerCannotBeDemoted is returned when a role update targets the
	// primary owner.
	ErrOwnerCannotBeDemoted = errors.New("workspace/store: primary owner role changes only through ownership transfer")
	// ErrCannotRemoveSelf is returned when a manager targets their own
	// membership through RemoveMember; leaving uses LeaveWorkspace.
	ErrCannotRemoveSelf = errors.New("workspace/store: cannot remove yourself; leave the workspace instead")
	// ErrInvitationNotPending is returned when accepting an invitation whose
	// status is no longer pending.
	ErrInvitationNotPending = errors.New("workspace/store: workspace invitation is not pending")
	// ErrInvitationExpired is returned when accepting an invitation past its
	// expires_at instant.
	ErrInvitationExpired = errors.New("workspace/store: workspace invitation has expired")
	// ErrInvitationEmailMismatch is returned when the authenticated user's
	// email does not match the email addressed by a single-use invitation.
	ErrInvitationEmailMismatch = errors.New("workspace/store: workspace invitation is addressed to another user")
	// ErrInvalidInvitationStatus is returned for unsupported invitation status
	// transitions.
	ErrInvalidInvitationStatus = errors.New("workspace/store: invalid workspace invitation status")
	// ErrPendingAgentTransfer is returned when deleting a workspace while a
	// pending transfer agent-history job still references it.
	ErrPendingAgentTransfer = errors.New("workspace/store: workspace has a pending agent transfer")
)

// Error is the typed error returned by store operations. Error() includes the
// operation, classification, SQLSTATE, and constraint name only — never SQL
// text, bound values, or raw driver messages.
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
		return fmt.Sprintf("workspace/store: %s: %s (constraint %s)", e.Op, e.Kind, e.Constraint)
	case e.SQLState != "":
		return fmt.Sprintf("workspace/store: %s: %s (SQLSTATE %s)", e.Op, e.Kind, e.SQLState)
	default:
		return fmt.Sprintf("workspace/store: %s: %s", e.Op, e.Kind)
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

func contextError(op string, ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("workspace/store: %s: %w", op, err)
	}
	return nil
}

func mapDBError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("workspace/store: %s: %w", op, err)
	}
	if ctx != nil && ctx.Err() != nil {
		return fmt.Errorf("workspace/store: %s: %w", op, ctx.Err())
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
		case "23505":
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
	case "workspaces_slug_idx":
		sentinels = append(sentinels, ErrSlugConflict)
	case "workspaces_pkey":
		sentinels = append(sentinels, ErrWorkspaceIDConflict)
	case "workspace_members_workspace_id_user_id_pk":
		sentinels = append(sentinels, ErrMemberConflict)
	case "workspace_members_unique_active_owner_idx":
		sentinels = append(sentinels, ErrActiveOwnerConflict)
	case "workspace_teams_workspace_identifier_unique":
		sentinels = append(sentinels, ErrTeamIdentifierConflict)
	case "workspace_teams_pkey", "workspace_teams_id_workspace_unique":
		sentinels = append(sentinels, ErrTeamIDConflict)
	case "workspace_team_members_pkey", "workspace_team_members_team_user_unique":
		sentinels = append(sentinels, ErrTeamMemberConflict)
	case "workspace_invitations_pkey":
		sentinels = append(sentinels, ErrInvitationIDConflict)
	case "workspace_invitations_token_unique":
		sentinels = append(sentinels, ErrInvitationTokenConflict)
	case "workspace_user_settings_pkey":
		sentinels = append(sentinels, ErrUserSettingsIDConflict)
	case "workspace_user_settings_workspace_id_user_id_unique":
		sentinels = append(sentinels, ErrUserSettingsConflict)
	}
	return sentinels
}
