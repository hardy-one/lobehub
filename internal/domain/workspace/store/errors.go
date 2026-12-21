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
	// ErrProjectIDConflict matches a duplicate projects.id primary key.
	ErrProjectIDConflict = errors.New("workspace/store: project id already exists")
	// ErrProjectSlugConflict matches projects_slug_user_id_unique /
	// projects_slug_workspace_id_unique.
	ErrProjectSlugConflict = errors.New("workspace/store: project slug already exists")
	// ErrProjectIdentifierConflict matches projects_identifier_user_id_unique /
	// projects_identifier_workspace_id_unique.
	ErrProjectIdentifierConflict = errors.New("workspace/store: project identifier already exists")
	// ErrProjectMemberConflict matches project_members_project_user_unique.
	ErrProjectMemberConflict = errors.New("workspace/store: project member already exists")
	// ErrProjectMemberIDConflict matches project_members_pkey.
	ErrProjectMemberIDConflict = errors.New("workspace/store: project member id already exists")
	// ErrProjectWorkingDirectoryIDConflict matches project_working_directories_pkey.
	ErrProjectWorkingDirectoryIDConflict = errors.New("workspace/store: project working directory id already exists")
	// ErrProjectWorkingDirectoryConflict matches
	// project_working_directories_project_device_path_unique.
	ErrProjectWorkingDirectoryConflict = errors.New("workspace/store: project working directory location already exists")
	// ErrProjectWorkingDirectoryPrimaryConflict matches
	// project_working_directories_project_primary_unique.
	ErrProjectWorkingDirectoryPrimaryConflict = errors.New("workspace/store: project already has a primary working directory")
	// ErrProjectEnvironmentIDConflict matches project_environments_pkey.
	ErrProjectEnvironmentIDConflict = errors.New("workspace/store: project environment id already exists")
	// ErrProjectEnvironmentConflict matches
	// project_environments_project_environment_unique.
	ErrProjectEnvironmentConflict = errors.New("workspace/store: project environment already linked")
	// ErrProjectEnvironmentDefaultConflict matches
	// project_environments_project_default_unique.
	ErrProjectEnvironmentDefaultConflict = errors.New("workspace/store: project already has a default environment")
	// ErrInvalidProjectStatus is returned for unsupported project status values.
	ErrInvalidProjectStatus = errors.New("workspace/store: invalid project status")
	// ErrProjectStatusTransition is returned when a direct project status update
	// is not allowed from the current state and completion review state.
	ErrProjectStatusTransition = errors.New("workspace/store: project status transition not allowed")
	// ErrProjectMemberRequiresWorkspace is returned when a project member
	// override is written for a personal (workspace-less) project.
	ErrProjectMemberRequiresWorkspace = errors.New("workspace/store: project members require a workspace project")
	// ErrProjectTaskMoveDisabled mirrors the baseline project.moveTask refusal:
	// moving tasks between projects is temporarily disabled.
	ErrProjectTaskMoveDisabled = errors.New("workspace/store: moving tasks between projects is disabled")
	// ErrProjectNotFound is returned when a project is absent, trashed, private
	// to another user, or outside the caller's workspace/personal scope.
	ErrProjectNotFound = errors.New("workspace/store: project not found")
	// ErrProjectCompletionReviewNotFound is returned when a completion review
	// is absent in a visible project.
	ErrProjectCompletionReviewNotFound = errors.New("workspace/store: project completion review not found")
	// ErrProjectCompletionReviewConflict matches project_completion_reviews
	// primary key and (project_id, round) unique index.
	ErrProjectCompletionReviewConflict = errors.New("workspace/store: project completion review already exists")
	// ErrProjectCompletionState is returned when a completion decision targets
	// a project that is not awaiting review.
	ErrProjectCompletionState = errors.New("workspace/store: project is not awaiting completion review")
	// ErrProjectCompletionNotRequestable is returned when a project status
	// cannot enter reviewing.
	ErrProjectCompletionNotRequestable = errors.New("workspace/store: project cannot request completion review")
	// ErrProjectCompletionNotReopenable is returned when a project lacks the
	// completed/archived state and completion review required to reopen.
	ErrProjectCompletionNotReopenable = errors.New("workspace/store: project cannot be reopened")
	// ErrProjectSiteNotFound is returned when a site is absent in a visible
	// project.
	ErrProjectSiteNotFound = errors.New("workspace/store: project site not found")
	// ErrProjectSiteConflict matches project_sites_pkey.
	ErrProjectSiteConflict = errors.New("workspace/store: project site already exists")
	// ErrProjectAgentNotFound is returned when a project agent binding is absent
	// or its agent is not visible in the project's scope.
	ErrProjectAgentNotFound = errors.New("workspace/store: project agent binding not found")
	// ErrProjectAgentConflict matches project_agents_pkey and
	// (project_id, agent_id) uniqueness.
	ErrProjectAgentConflict = errors.New("workspace/store: project agent binding already exists")
	// ErrProjectAgentCoordinator is returned when a caller tries to add, update
	// or remove the project's coordinator agent binding.
	ErrProjectAgentCoordinator = errors.New("workspace/store: project coordinator agent is managed by the project")
	// ErrProjectAgentAgentNotFound is returned when the agent to bind is absent
	// or invisible in the project's scope.
	ErrProjectAgentAgentNotFound = errors.New("workspace/store: agent not found in project scope")
	// ErrProjectAgentSharedResource is returned when a public workspace project
	// tries to bind a non-public agent.
	ErrProjectAgentSharedResource = errors.New("workspace/store: shared project requires a public agent")
	// ErrProjectChatGroupNotFound is returned when a project chat group binding
	// is absent or its chat group is not visible in the project's scope.
	ErrProjectChatGroupNotFound = errors.New("workspace/store: project chat group binding not found")
	// ErrProjectChatGroupConflict matches project_chat_groups_pkey and
	// (project_id, chat_group_id) uniqueness.
	ErrProjectChatGroupConflict = errors.New("workspace/store: project chat group binding already exists")
	// ErrProjectChatGroupChatGroupNotFound is returned when the chat group to
	// bind is absent or invisible in the project's scope.
	ErrProjectChatGroupChatGroupNotFound = errors.New("workspace/store: chat group not found in project scope")
	// ErrProjectChatGroupSharedResource is returned when a public workspace
	// project tries to bind a non-public chat group.
	ErrProjectChatGroupSharedResource = errors.New("workspace/store: shared project requires a public chat group")

	// ErrTaskNotFound is returned when a task is absent, trashed, or hidden by
	// the caller's workspace/visibility scope.
	ErrTaskNotFound = errors.New("workspace/store: task not found")
	// ErrTaskConflict matches duplicate task ids or identifiers in one scope.
	ErrTaskConflict = errors.New("workspace/store: task already exists")
	// ErrTaskProjectNotFound is returned when a task's project is absent or
	// invisible in caller scope.
	ErrTaskProjectNotFound = errors.New("workspace/store: task project not found")
	// ErrTaskArchiveBlocked is returned when archiving would hide a running or
	// still-schedulable task.
	ErrTaskArchiveBlocked = errors.New("workspace/store: task cannot be archived while running or schedulable")
	// ErrTaskLabelNotFound is returned when a label id is absent or outside the
	// workspace/user label registry.
	ErrTaskLabelNotFound = errors.New("workspace/store: task label not found")
	// ErrTaskLabelConflict matches duplicate label names in one registry scope.
	ErrTaskLabelConflict = errors.New("workspace/store: task label name already exists")
	// ErrTaskLabelInvalid covers malformed labels, groups used as parents of
	// groups, and group labels passed to task attachment.
	ErrTaskLabelInvalid = errors.New("workspace/store: invalid task label")
	// ErrTaskLabelGroupConflict is returned when a task already carries a label
	// from the same group and the operation does not replace it.
	ErrTaskLabelGroupConflict = errors.New("workspace/store: task already carries a label from this group")
	// ErrTaskDependencyInvalid covers self dependencies and invalid dependency
	// types.
	ErrTaskDependencyInvalid = errors.New("workspace/store: invalid task dependency")
	// ErrTaskDependencyConflict matches task_deps_unique_idx.
	ErrTaskDependencyConflict = errors.New("workspace/store: task dependency already exists")
	// ErrTaskDependencyCycle is returned when a new dependency would close a
	// cycle in the task dependency graph.
	ErrTaskDependencyCycle = errors.New("workspace/store: task dependency would create a cycle")
	// ErrTaskDependencyCrossProject is returned when the two tasks belong to
	// different projects (or one is unfiled and the other is not).
	ErrTaskDependencyCrossProject = errors.New("workspace/store: task dependency cannot cross project boundaries")
	// ErrTaskExternalLinkConflict matches the unique task and scoped external
	// id indexes on task_external_links.
	ErrTaskExternalLinkConflict = errors.New("workspace/store: task external link already exists")
	// ErrTaskExternalLinkNotFound is returned when a task has no external link.
	ErrTaskExternalLinkNotFound = errors.New("workspace/store: task external link not found")
	// ErrTaskDocumentNotFound is returned when the referenced document is
	// absent or outside caller scope.
	ErrTaskDocumentNotFound = errors.New("workspace/store: task document not found")
	// ErrTaskTopicNotFound is returned when the referenced topic is absent or
	// outside caller scope.
	ErrTaskTopicNotFound = errors.New("workspace/store: task topic not found")
	// ErrTaskAgentNotFound is returned when a referenced agent is absent,
	// trashed, private to another member, or outside caller scope.
	ErrTaskAgentNotFound = errors.New("workspace/store: task agent not found")
	// ErrTaskBriefNotFound is returned when a referenced brief is absent or
	// outside the caller's user/workspace scope.
	ErrTaskBriefNotFound = errors.New("workspace/store: task brief not found")
	// ErrTaskCommentNotFound is returned when a comment is absent, belongs to
	// another task, or is hidden by task/child visibility scope.
	ErrTaskCommentNotFound = errors.New("workspace/store: task comment not found")
	// ErrTaskCommentConflict matches duplicate task_comments ids.
	ErrTaskCommentConflict = errors.New("workspace/store: task comment already exists")
	// ErrTaskActivityNotFound is returned when an activity row is absent,
	// belongs to another task, or is hidden by task/child visibility scope.
	ErrTaskActivityNotFound = errors.New("workspace/store: task activity not found")
	// ErrTaskActivityConflict matches duplicate task_activities ids.
	ErrTaskActivityConflict = errors.New("workspace/store: task activity already exists")
	// ErrTaskAssigneeNotFound is returned when an assignee user is absent,
	// not an active member of the workspace, or cannot manage tasks.
	ErrTaskAssigneeNotFound = errors.New("workspace/store: task assignee not found")
	// ErrTaskTreeMoveInvalid wraps a refused whole-tree project move; the
	// wrapped reason mirrors TaskProjectMoveRefusal (has_parent, filed_task,
	// filed_subtask, external_dependency).
	ErrTaskTreeMoveInvalid = errors.New("workspace/store: task tree cannot move to the project")
	// ErrTaskTakeoverHiddenSubtasks is returned when a takeover cannot see a
	// private descendant of the subtree.
	ErrTaskTakeoverHiddenSubtasks = errors.New("workspace/store: task subtree has hidden subtasks")
	// ErrTaskTakeoverRunning is returned when a takeover would move a running
	// task or subtask.
	ErrTaskTakeoverRunning = errors.New("workspace/store: task subtree is running")

	// ErrGoalNotFound is returned when a goal is absent, trashed, or hidden by
	// the caller's workspace/visibility scope.
	ErrGoalNotFound = errors.New("workspace/store: goal not found")
	// ErrGoalConflict matches duplicate goal ids.
	ErrGoalConflict = errors.New("workspace/store: goal already exists")
	// ErrGoalArchived is returned when a write would change an archived goal's
	// status before it is restored.
	ErrGoalArchived = errors.New("workspace/store: goal is archived; restore it first")
	// ErrGoalArchiveBlocked is returned when archiving a goal that is not in a
	// completed or canceled state.
	ErrGoalArchiveBlocked = errors.New("workspace/store: only a completed or canceled goal can be archived")
	// ErrGoalProjectNotFound is returned when a goal's project is absent or
	// invisible in caller scope.
	ErrGoalProjectNotFound = errors.New("workspace/store: goal project not found")
	// ErrGoalNodeNotFound is returned when a graph node is absent or outside
	// the managed goal.
	ErrGoalNodeNotFound = errors.New("workspace/store: goal node not found")
	// ErrGoalNodeConflict matches duplicate task bindings on goal_nodes.
	ErrGoalNodeConflict = errors.New("workspace/store: goal node already exists")
	// ErrGoalNodeDeleteBlocked is returned when removing a node is not allowed
	// for the goal's status or the node is bound to a task.
	ErrGoalNodeDeleteBlocked = errors.New("workspace/store: goal node cannot be removed")
	// ErrGoalEdgeNotFound is returned when an edge or referenced node is absent.
	ErrGoalEdgeNotFound = errors.New("workspace/store: goal edge not found")
	// ErrGoalEdgeConflict matches goal_edges_source_target_kind_unique.
	ErrGoalEdgeConflict = errors.New("workspace/store: goal edge already exists")
	// ErrGoalEdgeInvalid covers invalid edge kinds and container-edge rule
	// violations.
	ErrGoalEdgeInvalid = errors.New("workspace/store: invalid goal edge")
	// ErrGoalEdgeDeleteBlocked is returned when removing an edge is attempted on
	// a non-draft goal.
	ErrGoalEdgeDeleteBlocked = errors.New("workspace/store: only a draft goal can remove edges")
	// ErrGoalDecisionNotFound is returned when a decision or its node is absent.
	ErrGoalDecisionNotFound = errors.New("workspace/store: goal decision not found")
	// ErrGoalDecisionConflict matches goal_node_decisions_node_id_unique.
	ErrGoalDecisionConflict = errors.New("workspace/store: goal decision already exists")
	// ErrGoalDecisionInvalid covers bad authority, status or node kind.
	ErrGoalDecisionInvalid = errors.New("workspace/store: invalid goal decision")
	// ErrGoalWorkVersionNotFound is returned when the node or referenced Work
	// version is absent or invisible in caller scope.
	ErrGoalWorkVersionNotFound = errors.New("workspace/store: goal work version not found")
	// ErrGoalWorkVersionConflict matches the unique node/version/relation link.
	ErrGoalWorkVersionConflict = errors.New("workspace/store: goal node work version already linked")
	// ErrGoalShareNotFound is returned when a goal has no share row.
	ErrGoalShareNotFound = errors.New("workspace/store: goal share not found")
	// ErrGoalShareConflict matches goal_shares_goal_id_unique.
	ErrGoalShareConflict = errors.New("workspace/store: goal share already exists")
	// ErrGoalSharePrivate is returned when a non-owner reads a private share.
	ErrGoalSharePrivate = errors.New("workspace/store: this share is private")
	// ErrGoalSubscriptionNotFound is returned when a subscription row is absent.
	ErrGoalSubscriptionNotFound = errors.New("workspace/store: goal subscription not found")
	// ErrGoalSubscriptionConflict matches the unique subscription bindings.
	ErrGoalSubscriptionConflict = errors.New("workspace/store: goal subscription already exists")
	// ErrGoalSubscriptionRevision is returned when the binding revision fence
	// no longer matches.
	ErrGoalSubscriptionRevision = errors.New("workspace/store: goal subscription binding revision changed")
	// ErrGoalSubscriptionSourceNotFound is returned when a widget, version or
	// metric reference is absent or invisible in caller scope.
	ErrGoalSubscriptionSourceNotFound = errors.New("workspace/store: goal subscription source not found")
	// ErrGoalTraceNotFound is returned when a goal has no trace row.
	ErrGoalTraceNotFound = errors.New("workspace/store: goal trace not found")
	// ErrWorkNotFound is returned when a Work is absent, trashed, private to
	// another user, or outside the caller's workspace/personal scope.
	ErrWorkNotFound = errors.New("workspace/store: work not found")
	// ErrWorkIDConflict matches a duplicate works.id primary key.
	ErrWorkIDConflict = errors.New("workspace/store: work id already exists")
	// ErrWorkResourceConflict matches works_resource_user_scope_unique /
	// works_resource_workspace_scope_unique.
	ErrWorkResourceConflict = errors.New("workspace/store: work resource already registered")
	// ErrWorkVersionNotFound is returned when a Work version row is absent
	// inside a visible Work.
	ErrWorkVersionNotFound = errors.New("workspace/store: work version not found")
	// ErrWorkVersionConflict matches work_versions_pkey,
	// work_versions_work_id_version_unique or
	// work_versions_work_id_tool_call_id_unique.
	ErrWorkVersionConflict = errors.New("workspace/store: work version already exists")
	// ErrWorkVersionCurrent is returned when deleting the Work's current
	// version; publish another version first.
	ErrWorkVersionCurrent = errors.New("workspace/store: current work version cannot be deleted")
	// ErrWorkProjectNotFound is returned when a project is absent, trashed,
	// private to another user, or outside caller scope.
	ErrWorkProjectNotFound = errors.New("workspace/store: work project not found")
	// ErrWorkKnowledgeBaseNotFound is returned when a knowledge base is
	// absent, trashed, outside caller scope, or dedicated to an agent/project.
	ErrWorkKnowledgeBaseNotFound = errors.New("workspace/store: work knowledge base not found")
	// ErrWorkSharedResource is returned when a shared workspace project tries
	// to bind a non-public resource.
	ErrWorkSharedResource = errors.New("workspace/store: shared project requires a public resource")
	// ErrWorkReferenced is returned when purging a Work still referenced by a
	// goal node work version or an agent delivery.
	ErrWorkReferenced = errors.New("workspace/store: work is referenced by a goal or delivery")
	// ErrProjectWorkNotFound is returned when a project Work binding is absent
	// in the visible project.
	ErrProjectWorkNotFound = errors.New("workspace/store: project work binding not found")
	// ErrProjectWorkConflict matches project_works_pkey.
	ErrProjectWorkConflict = errors.New("workspace/store: project work binding already exists")
	// ErrProjectKnowledgeBaseNotFound is returned when a project knowledge
	// base binding is absent in the visible project.
	ErrProjectKnowledgeBaseNotFound = errors.New("workspace/store: project knowledge base binding not found")
	// ErrProjectKnowledgeBaseConflict matches project_knowledge_bases_pkey.
	ErrProjectKnowledgeBaseConflict = errors.New("workspace/store: project knowledge base binding already exists")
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
	case "workspace_audit_logs_pkey":
		sentinels = append(sentinels, ErrAuditLogConflict)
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
	case "projects_pkey":
		sentinels = append(sentinels, ErrProjectIDConflict)
	case "projects_slug_user_id_unique", "projects_slug_workspace_id_unique":
		sentinels = append(sentinels, ErrProjectSlugConflict)
	case "projects_identifier_user_id_unique", "projects_identifier_workspace_id_unique":
		sentinels = append(sentinels, ErrProjectIdentifierConflict)
	case "project_members_project_user_unique":
		sentinels = append(sentinels, ErrProjectMemberConflict)
	case "project_members_pkey":
		sentinels = append(sentinels, ErrProjectMemberIDConflict)
	case "project_working_directories_pkey":
		sentinels = append(sentinels, ErrProjectWorkingDirectoryIDConflict)
	case "project_working_directories_project_device_path_unique":
		sentinels = append(sentinels, ErrProjectWorkingDirectoryConflict)
	case "project_working_directories_project_primary_unique":
		sentinels = append(sentinels, ErrProjectWorkingDirectoryPrimaryConflict)
	case "project_environments_pkey":
		sentinels = append(sentinels, ErrProjectEnvironmentIDConflict)
	case "project_environments_project_environment_unique":
		sentinels = append(sentinels, ErrProjectEnvironmentConflict)
	case "project_environments_project_default_unique":
		sentinels = append(sentinels, ErrProjectEnvironmentDefaultConflict)
	case "project_completion_reviews_pkey", "project_completion_reviews_project_id_round_unique":
		sentinels = append(sentinels, ErrProjectCompletionReviewConflict)
	case "project_sites_pkey":
		sentinels = append(sentinels, ErrProjectSiteConflict)
	case "project_agents_pkey", "project_agents_project_id_agent_id_unique":
		sentinels = append(sentinels, ErrProjectAgentConflict)
	case "project_chat_groups_pkey", "project_chat_groups_project_id_chat_group_id_unique":
		sentinels = append(sentinels, ErrProjectChatGroupConflict)
	case "tasks_pkey":
		sentinels = append(sentinels, ErrTaskConflict)
	case "tasks_identifier_idx", "tasks_identifier_workspace_id_unique":
		sentinels = append(sentinels, ErrTaskConflict)
	case "task_labels_user_id_name_unique", "task_labels_workspace_id_name_unique":
		sentinels = append(sentinels, ErrTaskLabelConflict)
	case "task_deps_unique_idx":
		sentinels = append(sentinels, ErrTaskDependencyConflict)
	case "task_comments_pkey":
		sentinels = append(sentinels, ErrTaskCommentConflict)
	case "task_activities_pkey":
		sentinels = append(sentinels, ErrTaskActivityConflict)
	case "task_external_links_task_id_unique",
		"task_external_links_personal_unique",
		"task_external_links_workspace_unique":
		sentinels = append(sentinels, ErrTaskExternalLinkConflict)
	case "goals_pkey":
		sentinels = append(sentinels, ErrGoalConflict)
	case "goal_nodes_task_id_unique":
		sentinels = append(sentinels, ErrGoalNodeConflict)
	case "goal_nodes_goal_id_id_unique", "goal_nodes_pkey":
		sentinels = append(sentinels, ErrGoalNodeConflict)
	case "goal_edges_source_target_kind_unique":
		sentinels = append(sentinels, ErrGoalEdgeConflict)
	case "goal_node_decisions_node_id_unique", "goal_node_decisions_pkey":
		sentinels = append(sentinels, ErrGoalDecisionConflict)
	case "goal_node_work_versions_node_version_relation_unique", "goal_node_work_versions_pkey":
		sentinels = append(sentinels, ErrGoalWorkVersionConflict)
	case "goal_shares_goal_id_unique", "goal_shares_pkey":
		sentinels = append(sentinels, ErrGoalShareConflict)
	case "goal_subscriptions_goal_widget_metric_unique",
		"goal_subscriptions_goal_widget_result_unique",
		"goal_subscriptions_pkey":
		sentinels = append(sentinels, ErrGoalSubscriptionConflict)
	case "works_pkey":
		sentinels = append(sentinels, ErrWorkIDConflict)
	case "works_resource_user_scope_unique", "works_resource_workspace_scope_unique":
		sentinels = append(sentinels, ErrWorkResourceConflict)
	case "work_versions_pkey":
		sentinels = append(sentinels, ErrWorkVersionConflict)
	case "work_versions_work_id_version_unique", "work_versions_work_id_tool_call_id_unique":
		sentinels = append(sentinels, ErrWorkVersionConflict)
	case "project_works_pkey", "project_works_project_id_work_id_unique":
		sentinels = append(sentinels, ErrProjectWorkConflict)
	case "project_knowledge_bases_pkey",
		"project_knowledge_bases_project_id_knowledge_base_id_unique":
		sentinels = append(sentinels, ErrProjectKnowledgeBaseConflict)
	}
	return sentinels
}
