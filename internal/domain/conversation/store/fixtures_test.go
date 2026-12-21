package store_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func resetDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE users, workspaces RESTART IDENTITY CASCADE`)
}

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
}

func ptr(value string) *string { return &value }

func intPtr(value int) *int { return &value }

func boolPtr(value bool) *bool { return &value }

func floatPtr(value float64) *float64 { return &value }

func int64Ptr(value int64) *int64 { return &value }

func timePtr(value time.Time) *time.Time { return &value }

func fixedClock(at time.Time) func() time.Time {
	return func() time.Time { return at }
}

func insertUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id) VALUES ($1)`, id)
}

func insertWorkspace(t *testing.T, id, primaryOwnerID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, id, id, primaryOwnerID)
}

func insertChannelTestWorkspaceMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func insertSession(t *testing.T, id, userID string, workspaceID *string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO sessions (id, slug, title, user_id, workspace_id)
		VALUES ($1, $2, $3, $4, $5)`, id, id, id, userID, ws)
}

func insertAgent(t *testing.T, id, userID string, workspaceID *string, visibility string) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO agents (id, slug, title, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, id, id, userID, ws, visibility)
}

func insertChatGroup(t *testing.T, id, userID string, workspaceID *string, visibility string) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO chat_groups (id, title, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5)`, id, id, userID, ws, visibility)
}

const testProjectDirectoryID = "11111111-1111-4111-8111-111111111111"

func insertProject(t *testing.T, id, userID string, workspaceID *string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO projects (id, slug, name, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5, 'public')`, id, id, id, userID, ws)
}

func insertProjectDirectory(t *testing.T, id, projectID string, workspaceID *string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO project_working_directories (id, project_id, workspace_id, path, name)
		VALUES ($1::text::uuid, $2, $3, $4, $5)`, id, projectID, ws, "/tmp/"+id, id)
}

func insertMessageForTopic(t *testing.T, id, topicID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id)
		VALUES ($1, 'user', 'hello', $2, $3)`, id, userID, topicID)
}

func insertThreadForTopic(t *testing.T, id, topicID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO threads (id, type, topic_id, user_id)
		VALUES ($1, 'continuation', $2, $3)`, id, topicID, userID)
}

type topicFixture struct {
	ID                        string
	SessionID                 *string
	UserID                    string
	Favorite                  *bool
	Title                     *string
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
	ClientID                  *string
	AccessedAt                time.Time
	HistorySummary            *string
	Metadata                  map[string]any
	GroupID                   *string
	Content                   *string
	EditorData                any
	AgentID                   *string
	Trigger                   *string
	Mode                      *string
	Description               *string
	Status                    *string
	CompletedAt               *time.Time
	TotalCost                 *float64
	TotalInputTokens          *int64
	TotalOutputTokens         *int64
	TotalTokens               *int64
	Cost                      map[string]any
	Usage                     map[string]any
	Model                     *string
	Provider                  *string
	SenderID                  *string
	WorkspaceID               *string
	DeletedAt                 *time.Time
	IsDeleted                 *bool
	ProjectID                 *string
	ProjectWorkingDirectoryID *string
	Visibility                *string
}

func jsonFixtureArg(t *testing.T, value any) any {
	t.Helper()
	if value == nil {
		return nil
	}
	if rv := reflect.ValueOf(value); rv.Kind() == reflect.Map && rv.IsNil() {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal fixture json: %v", err)
	}
	return string(encoded)
}

func insertTopicRow(t *testing.T, fixture topicFixture) {
	t.Helper()
	if fixture.CreatedAt.IsZero() {
		fixture.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if fixture.UpdatedAt.IsZero() {
		fixture.UpdatedAt = fixture.CreatedAt
	}
	if fixture.AccessedAt.IsZero() {
		fixture.AccessedAt = fixture.CreatedAt
	}
	var (
		sessionID  any
		title      any
		clientID   any
		history    any
		metadata   any
		groupID    any
		content    any
		editor     any
		agentID    any
		trigger    any
		mode       any
		desc       any
		status     any
		completed  any
		cost       any
		usage      any
		model      any
		provider   any
		senderID   any
		workspace  any
		deletedAt  any
		projectID  any
		projectWD  any
		visibility any
		favorite   any
		isDeleted  any
		totalCost  any
		inputs     any
		outputs    any
		tokens     any
	)
	if fixture.SessionID != nil {
		sessionID = *fixture.SessionID
	}
	if fixture.Title != nil {
		title = *fixture.Title
	}
	if fixture.ClientID != nil {
		clientID = *fixture.ClientID
	}
	if fixture.HistorySummary != nil {
		history = *fixture.HistorySummary
	}
	metadata = jsonFixtureArg(t, fixture.Metadata)
	if fixture.GroupID != nil {
		groupID = *fixture.GroupID
	}
	if fixture.Content != nil {
		content = *fixture.Content
	}
	editor = jsonFixtureArg(t, fixture.EditorData)
	if fixture.AgentID != nil {
		agentID = *fixture.AgentID
	}
	if fixture.Trigger != nil {
		trigger = *fixture.Trigger
	}
	if fixture.Mode != nil {
		mode = *fixture.Mode
	}
	if fixture.Description != nil {
		desc = *fixture.Description
	}
	if fixture.Status != nil {
		status = *fixture.Status
	}
	if fixture.CompletedAt != nil {
		completed = *fixture.CompletedAt
	}
	cost = jsonFixtureArg(t, fixture.Cost)
	usage = jsonFixtureArg(t, fixture.Usage)
	if fixture.Model != nil {
		model = *fixture.Model
	}
	if fixture.Provider != nil {
		provider = *fixture.Provider
	}
	if fixture.SenderID != nil {
		senderID = *fixture.SenderID
	}
	if fixture.WorkspaceID != nil {
		workspace = *fixture.WorkspaceID
	}
	if fixture.DeletedAt != nil {
		deletedAt = *fixture.DeletedAt
	}
	if fixture.IsDeleted != nil {
		isDeleted = *fixture.IsDeleted
	}
	if fixture.ProjectID != nil {
		projectID = *fixture.ProjectID
	}
	if fixture.ProjectWorkingDirectoryID != nil {
		projectWD = *fixture.ProjectWorkingDirectoryID
	}
	if fixture.Visibility != nil {
		visibility = *fixture.Visibility
	}
	if fixture.Favorite != nil {
		favorite = *fixture.Favorite
	}
	if fixture.TotalCost != nil {
		totalCost = *fixture.TotalCost
	}
	if fixture.TotalInputTokens != nil {
		inputs = *fixture.TotalInputTokens
	}
	if fixture.TotalOutputTokens != nil {
		outputs = *fixture.TotalOutputTokens
	}
	if fixture.TotalTokens != nil {
		tokens = *fixture.TotalTokens
	}

	execSQL(t, `INSERT INTO topics (
		id, session_id, user_id, favorite, title, created_at, updated_at,
		client_id, accessed_at, history_summary, metadata, group_id, content,
		editor_data, agent_id, trigger, mode, description, status, completed_at,
		total_cost, total_input_tokens, total_output_tokens, total_tokens,
		cost, usage, model, provider, sender_id, workspace_id, deleted_at,
		is_deleted, project_id, project_working_directory_id, visibility
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7,
		$8, $9, $10, $11::jsonb, $12, $13,
		$14::jsonb, $15, $16, $17, $18, $19, $20,
		$21, $22, $23, $24,
		$25::jsonb, $26::jsonb, $27, $28, $29, $30, $31,
		$32, $33, $34::text::uuid, $35
	)`,
		fixture.ID,
		sessionID,
		fixture.UserID,
		favorite,
		title,
		fixture.CreatedAt,
		fixture.UpdatedAt,
		clientID,
		fixture.AccessedAt,
		history,
		metadata,
		groupID,
		content,
		editor,
		agentID,
		trigger,
		mode,
		desc,
		status,
		completed,
		totalCost,
		inputs,
		outputs,
		tokens,
		cost,
		usage,
		model,
		provider,
		senderID,
		workspace,
		deletedAt,
		isDeleted,
		projectID,
		projectWD,
		visibility,
	)
}

func topicIDs(records []*store.TopicRecord) []string {
	ids := make([]string, len(records))
	for i, record := range records {
		ids[i] = record.ID
	}
	return ids
}
