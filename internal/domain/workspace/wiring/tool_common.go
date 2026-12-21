package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func formatWorkspaceToolTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func workspaceStringPtr(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	copied := value
	return &copied
}

func workspaceStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func workspaceInt32Value(value *int32) int {
	if value == nil {
		return 0
	}
	return int(*value)
}

func workspaceScopeReady(scope tools.Scope) (string, *string, error) {
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return "", nil, tools.ErrPermissionDenied
	}
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if workspaceID == "" {
		return userID, nil, nil
	}
	return userID, &workspaceID, nil
}

func workspaceTaskOptions(scope tools.Scope, clock func() time.Time) (store.TaskStoreOptions, error) {
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return store.TaskStoreOptions{}, err
	}
	return store.TaskStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       clock,
	}, nil
}

func mapWorkspaceToolError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, store.ErrNilDB) {
		return fmt.Errorf("%w: workspace database is not configured", tools.ErrUnavailable)
	}
	switch {
	case errors.Is(err, store.ErrPermissionDenied), errors.Is(err, store.ErrScopeMismatch):
		return fmt.Errorf("%w: workspace operation is not permitted", tools.ErrPermissionDenied)
	case errors.Is(err, store.ErrDashboardLevelForbidden),
		errors.Is(err, store.ErrWidgetPermissionDenied):
		return fmt.Errorf("%w: workspace operation is not permitted", tools.ErrPermissionDenied)
	case errors.Is(err, store.ErrInvalidInput),
		errors.Is(err, store.ErrInvalidRole),
		errors.Is(err, store.ErrTaskLabelInvalid),
		errors.Is(err, store.ErrTaskDependencyInvalid),
		errors.Is(err, store.ErrTaskDependencyCrossProject),
		errors.Is(err, store.ErrGoalEdgeInvalid),
		errors.Is(err, store.ErrGoalDecisionInvalid),
		errors.Is(err, store.ErrDashboardInvalid),
		errors.Is(err, store.ErrWidgetInvalid):
		return fmt.Errorf("%w: invalid workspace input", tools.ErrInvalidInput)
	case errors.Is(err, store.ErrConflict),
		errors.Is(err, store.ErrTaskConflict),
		errors.Is(err, store.ErrTaskLabelConflict),
		errors.Is(err, store.ErrTaskLabelGroupConflict),
		errors.Is(err, store.ErrTaskDependencyConflict),
		errors.Is(err, store.ErrTaskCommentConflict),
		errors.Is(err, store.ErrTaskActivityConflict),
		errors.Is(err, store.ErrTaskExternalLinkConflict),
		errors.Is(err, store.ErrGoalConflict),
		errors.Is(err, store.ErrGoalNodeConflict),
		errors.Is(err, store.ErrGoalEdgeConflict),
		errors.Is(err, store.ErrGoalDecisionConflict),
		errors.Is(err, store.ErrGoalWorkVersionConflict),
		errors.Is(err, store.ErrGoalShareConflict),
		errors.Is(err, store.ErrGoalSubscriptionConflict),
		errors.Is(err, store.ErrWorkIDConflict),
		errors.Is(err, store.ErrWorkResourceConflict),
		errors.Is(err, store.ErrWorkVersionConflict),
		errors.Is(err, store.ErrWorkSharedResource),
		errors.Is(err, store.ErrWidgetScopeMismatch),
		errors.Is(err, store.ErrArtboardConflict):
		return fmt.Errorf("%w: workspace resource conflict", tools.ErrConflict)
	case errors.Is(err, store.ErrTaskArchiveBlocked),
		errors.Is(err, store.ErrTaskDependencyCycle),
		errors.Is(err, store.ErrGoalArchived),
		errors.Is(err, store.ErrGoalArchiveBlocked),
		errors.Is(err, store.ErrGoalNodeDeleteBlocked),
		errors.Is(err, store.ErrGoalEdgeDeleteBlocked),
		errors.Is(err, store.ErrGoalSubscriptionRevision),
		errors.Is(err, store.ErrWorkVersionCurrent),
		errors.Is(err, store.ErrArtboardLocked),
		errors.Is(err, store.ErrDashboardItemLimit),
		errors.Is(err, store.ErrWidgetDryRunRequired):
		return fmt.Errorf("%w: workspace operation is not available in the current state", tools.ErrFailedPrecondition)
	case errors.Is(err, store.ErrReferenceViolation),
		errors.Is(err, store.ErrTaskNotFound),
		errors.Is(err, store.ErrTaskProjectNotFound),
		errors.Is(err, store.ErrTaskLabelNotFound),
		errors.Is(err, store.ErrTaskAgentNotFound),
		errors.Is(err, store.ErrTaskBriefNotFound),
		errors.Is(err, store.ErrTaskCommentNotFound),
		errors.Is(err, store.ErrTaskActivityNotFound),
		errors.Is(err, store.ErrTaskDocumentNotFound),
		errors.Is(err, store.ErrTaskTopicNotFound),
		errors.Is(err, store.ErrTaskExternalLinkNotFound),
		errors.Is(err, store.ErrGoalNotFound),
		errors.Is(err, store.ErrGoalProjectNotFound),
		errors.Is(err, store.ErrGoalNodeNotFound),
		errors.Is(err, store.ErrGoalEdgeNotFound),
		errors.Is(err, store.ErrGoalDecisionNotFound),
		errors.Is(err, store.ErrGoalWorkVersionNotFound),
		errors.Is(err, store.ErrGoalShareNotFound),
		errors.Is(err, store.ErrGoalSubscriptionNotFound),
		errors.Is(err, store.ErrGoalSubscriptionSourceNotFound),
		errors.Is(err, store.ErrGoalTraceNotFound),
		errors.Is(err, store.ErrWorkNotFound),
		errors.Is(err, store.ErrWorkProjectNotFound),
		errors.Is(err, store.ErrWorkKnowledgeBaseNotFound),
		errors.Is(err, store.ErrWorkVersionNotFound),
		errors.Is(err, store.ErrArtboardNotFound),
		errors.Is(err, store.ErrArtboardCommentNotFound),
		errors.Is(err, store.ErrDashboardNotFound),
		errors.Is(err, store.ErrWidgetNotFound),
		errors.Is(err, store.ErrWidgetVersionNotFound),
		errors.Is(err, store.ErrWidgetRunNotFound),
		errors.Is(err, store.ErrWidgetScopedNotFound),
		errors.Is(err, store.ErrWidgetParentNotFound):
		return fmt.Errorf("%w: workspace resource not found", tools.ErrNotFound)
	case errors.Is(err, store.ErrArtboardInvalid),
		errors.Is(err, store.ErrArtboardCommentInvalid):
		return fmt.Errorf("%w: invalid workspace input", tools.ErrInvalidInput)
	default:
		return err
	}
}

// agentVisibleInScope checks the same agent ownership/visibility rule used by
// the workspace task and goal stores. Missing, deleted, or cross-scope agents
// are reported as not found without leaking their existence.
func agentVisibleInScope(
	ctx context.Context,
	db *sql.DB,
	scope tools.Scope,
	agentID string,
) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return tools.ErrNotFound
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return err
	}
	var one int
	if workspaceID != nil {
		err = db.QueryRowContext(ctx, `
			SELECT 1 FROM agents
			WHERE id = $1
				AND workspace_id = $2
				AND is_deleted IS NOT TRUE
				AND (visibility = 'public' OR user_id = $3)
			LIMIT 1`,
			agentID, *workspaceID, userID,
		).Scan(&one)
	} else {
		err = db.QueryRowContext(ctx, `
			SELECT 1 FROM agents
			WHERE id = $1
				AND workspace_id IS NULL
				AND user_id = $2
				AND is_deleted IS NOT TRUE
			LIMIT 1`,
			agentID, userID,
		).Scan(&one)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return tools.ErrNotFound
	}
	if err != nil {
		return err
	}
	return nil
}
