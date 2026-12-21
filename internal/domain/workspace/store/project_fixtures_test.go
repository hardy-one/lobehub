package store_test

import (
	"context"
	"testing"
	"time"
)

func mustExecProjectSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture SQL: %v\nquery: %s", err, query)
	}
}

func seedProjectWorkspace(t *testing.T, id, ownerID string, at time.Time) {
	t.Helper()
	seedWorkspace(t, id, ownerID, "Project Workspace "+id, "proj-ws-"+id, at)
}

func seedProjectDevice(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	visibility string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	mustExecProjectSQL(t, `
		INSERT INTO devices (id, user_id, device_id, identity_source, workspace_id, visibility)
		VALUES ($1::uuid, $2, $3, 'test', $4, $5)`,
		id, userID, "dev-"+id[:8], nullablePtr(workspaceID), visibility,
	)
}

func seedProjectAgent(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	visibility string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	mustExecProjectSQL(t, `
		INSERT INTO agents (id, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4)`,
		id, userID, nullablePtr(workspaceID), visibility,
	)
}

func seedProjectEnvironment(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	projectID *string,
	visibility string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "private"
	}
	mustExecProjectSQL(t, `
		INSERT INTO environments (
			id, user_id, workspace_id, project_id, name, configuration, visibility
		) VALUES ($1::uuid, $2, $3, $4, $5, '{}'::jsonb, $6)`,
		id, userID, nullablePtr(workspaceID), nullablePtr(projectID),
		"env-"+id[:8], visibility,
	)
}

func seedProjectInstance(
	t *testing.T,
	id string,
	environmentID string,
	deviceID string,
	workingDirectory string,
) {
	t.Helper()
	mustExecProjectSQL(t, `
		INSERT INTO environment_instances (
			id, environment_id, name, kind, device_id, working_directory,
			configuration_snapshot
		) VALUES ($1::uuid, $2::uuid, $3, 'device', $4::uuid, $5, '{}'::jsonb)`,
		id, environmentID, "instance-"+id[:8], deviceID, workingDirectory,
	)
}

func nullablePtr(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func strPtrProject(value string) *string { return &value }

func projectTime(offset time.Duration) time.Time {
	return time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC).Add(offset)
}

type mutableProjectClock struct {
	now time.Time
}

func (c *mutableProjectClock) Now() time.Time          { return c.now }
func (c *mutableProjectClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func boolPtrProject(value bool) *bool    { return &value }
func int32PtrProject(value int32) *int32 { return &value }
