package store_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func projectOpsStoreOptions(
	userID string,
	workspaceID string,
	clock func() time.Time,
) store.ProjectOpsStoreOptions {
	var pin *string
	if workspaceID != "" {
		pin = &workspaceID
	}
	return store.ProjectOpsStoreOptions{
		UserID:      userID,
		WorkspaceID: pin,
		Clock:       clock,
	}
}

func reviewStoreForTest(
	userID string,
	workspaceID string,
	clock func() time.Time,
) *store.ProjectCompletionReviewStore {
	return store.NewProjectCompletionReviewStore(
		testDB, projectOpsStoreOptions(userID, workspaceID, clock),
	)
}

func siteStoreForTest(
	userID string,
	workspaceID string,
	clock func() time.Time,
) *store.ProjectSiteStore {
	return store.NewProjectSiteStore(testDB, projectOpsStoreOptions(userID, workspaceID, clock))
}

func agentStoreForTest(
	userID string,
	workspaceID string,
	clock func() time.Time,
) *store.ProjectAgentStore {
	return store.NewProjectAgentStore(testDB, projectOpsStoreOptions(userID, workspaceID, clock))
}

func chatGroupStoreForTest(
	userID string,
	workspaceID string,
	clock func() time.Time,
) *store.ProjectChatGroupStore {
	return store.NewProjectChatGroupStore(
		testDB, projectOpsStoreOptions(userID, workspaceID, clock),
	)
}

func seedProjectOpsProject(
	t *testing.T,
	id string,
	workspaceID *string,
	userID string,
	visibility string,
	status string,
	coordinatorAgentID *string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	if status == "" {
		status = "backlog"
	}
	mustExecProjectSQL(t, `
		INSERT INTO projects (
			id, slug, name, user_id, workspace_id, visibility, status,
			coordinator_agent_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, "slug-"+id, "Project "+id, userID, nullablePtr(workspaceID),
		visibility, status, nullablePtr(coordinatorAgentID),
	)
}

func updateProjectOpsStatus(
	t *testing.T,
	projectID string,
	status string,
	completedReviewID *string,
	completedAt *time.Time,
) {
	t.Helper()
	mustExecProjectSQL(t, `
		UPDATE projects
		SET status = $1, completed_review_id = $2, completed_at = $3
		WHERE id = $4`,
		status, nullablePtr(completedReviewID), completedAt, projectID,
	)
}

func insertProjectOpsAcceptance(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	projectID *string,
	visibility string,
	subjectType string,
	subjectID string,
) {
	t.Helper()
	mustExecProjectSQL(t, `
		INSERT INTO acceptances (
			id, user_id, workspace_id, project_id, visibility,
			subject_type, subject_id, status
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, 'delivered')`,
		id, userID, nullablePtr(workspaceID), nullablePtr(projectID),
		visibility, subjectType, subjectID,
	)
}

func seedProjectOpsAgent(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	visibility string,
	title string,
	deleted bool,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	var deletedAt any
	if deleted {
		deletedAt = projectTime(time.Second)
	}
	mustExecProjectSQL(t, `
		INSERT INTO agents (
			id, user_id, workspace_id, visibility, title, name,
			deleted_at, is_deleted
		) VALUES ($1, $2, $3, $4, $5, $5, $6, $7)`,
		id, userID, nullablePtr(workspaceID), visibility, title, deletedAt, deleted,
	)
}

func seedProjectOpsChatGroup(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	visibility string,
	title string,
	deleted bool,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	var deletedAt any
	if deleted {
		deletedAt = projectTime(time.Second)
	}
	mustExecProjectSQL(t, `
		INSERT INTO chat_groups (
			id, user_id, workspace_id, visibility, title,
			deleted_at, is_deleted
		) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, userID, nullablePtr(workspaceID), visibility, title, deletedAt, deleted,
	)
}

func seedProjectOpsProjectMember(
	t *testing.T,
	projectID string,
	workspaceID string,
	userID string,
	role string,
) {
	t.Helper()
	mustExecProjectSQL(t, `
		INSERT INTO project_members (project_id, workspace_id, user_id, role)
		VALUES ($1, $2, $3, $4)`,
		projectID, workspaceID, userID, role,
	)
}
