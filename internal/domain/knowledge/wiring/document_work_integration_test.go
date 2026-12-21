package wiring_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

type wiringWorkRow struct {
	ID               string
	Type             string
	ResourceType     string
	ResourceID       string
	Title            string
	Description      string
	Identifier       string
	ToolName         string
	ToolIdentifier   string
	OriginTopicID    string
	OriginAgentID    string
	UserID           string
	WorkspaceID      string
	Visibility       string
	CurrentVersionID string
}

func loadWiringWork(t *testing.T, documentID string) *wiringWorkRow {
	t.Helper()
	var row wiringWorkRow
	err := testDB.QueryRowContext(context.Background(), `
		SELECT id, type, resource_type, resource_id,
		       COALESCE(title, ''), COALESCE(description, ''),
		       COALESCE(identifier, ''), tool_name, tool_identifier,
		       COALESCE(origin_topic_id, ''), COALESCE(origin_agent_id, ''),
		       user_id, COALESCE(workspace_id, ''), visibility,
		       COALESCE(current_version_id::text, '')
		FROM works
		WHERE resource_type = 'document' AND resource_id = $1
		LIMIT 1`, documentID).Scan(
		&row.ID, &row.Type, &row.ResourceType, &row.ResourceID,
		&row.Title, &row.Description, &row.Identifier,
		&row.ToolName, &row.ToolIdentifier, &row.OriginTopicID,
		&row.OriginAgentID, &row.UserID, &row.WorkspaceID,
		&row.Visibility, &row.CurrentVersionID,
	)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		t.Fatalf("load work %q: %v", documentID, err)
	}
	return &row
}

type wiringWorkVersionRow struct {
	WorkID         string
	Version        int32
	ChangeType     string
	ToolName       string
	ToolIdentifier string
	RootOperation  string
	TopicID        string
	AgentID        string
	Title          string
	Description    string
	Identifier     string
	Content        sql.NullString
}

func loadLatestWiringWorkVersion(t *testing.T, workID string) *wiringWorkVersionRow {
	t.Helper()
	var row wiringWorkVersionRow
	err := testDB.QueryRowContext(context.Background(), `
		SELECT work_id, version, change_type, tool_name, tool_identifier,
		       COALESCE(root_operation_id, ''), COALESCE(topic_id, ''),
		       COALESCE(agent_id, ''), COALESCE(title, ''),
		       COALESCE(description, ''), COALESCE(identifier, ''), content
		FROM work_versions
		WHERE work_id = $1
		ORDER BY version DESC
		LIMIT 1`, workID).Scan(
		&row.WorkID, &row.Version, &row.ChangeType, &row.ToolName,
		&row.ToolIdentifier, &row.RootOperation, &row.TopicID,
		&row.AgentID, &row.Title, &row.Description, &row.Identifier, &row.Content,
	)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		t.Fatalf("load latest work version %q: %v", workID, err)
	}
	return &row
}

func countWiringWorkVersions(t *testing.T, workID string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM work_versions WHERE work_id = $1`, workID).Scan(&count); err != nil {
		t.Fatalf("count work versions: %v", err)
	}
	return count
}

func insertWiringAgentOperation(
	t *testing.T,
	id, userID, workspaceID, status, agentID, topicID, parentID string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_operations
		(id, user_id, workspace_id, status, agent_id, topic_id, parent_operation_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id,
		userID,
		nullableStringArg(workspaceID),
		status,
		nullableStringArg(agentID),
		nullableStringArg(topicID),
		nullableStringArg(parentID),
	)
}

type recordingResourceEventPublisher struct {
	events []app.ResourceEvent
}

func (p *recordingResourceEventPublisher) PublishResourceEvent(
	_ context.Context,
	event app.ResourceEvent,
) error {
	p.events = append(p.events, event)
	return nil
}

func TestDocumentWorkRegistrarRealPG(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role)
		VALUES ('ws_1', 'alice', 'owner')`)
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug) VALUES
		('agt_1', 'alice', 'Agent 1', 'agt-1'),
		('agt_2', 'alice', 'Agent 2', 'agt-2')`)
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id) VALUES ('tpc_1', 'alice', 'ws_1')`)
	insertDocument(t, documentFixture{
		ID:          "docs_work",
		UserID:      "alice",
		WorkspaceID: "ws_1",
		FileType:    "custom/document",
		Title:       "Doc Title",
		Filename:    "Doc Filename",
		Content:     ptr("Body"),
		Visibility:  "public",
	})
	execSQL(t, `UPDATE documents SET description = $1 WHERE id = $2`,
		"  Hello \n  world  ", "docs_work")
	longContent := strings.Repeat("b", 130)
	insertDocument(t, documentFixture{
		ID:         "docs_work_long",
		UserID:     "alice",
		FileType:   "custom/document",
		Title:      "Long Doc",
		Filename:   "Long Doc",
		Content:    &longContent,
		Visibility: "public",
	})
	insertWiringAgentOperation(t, "op_root", "alice", "ws_1", "running", "agt_1", "tpc_1", "")
	insertWiringAgentOperation(t, "op_child", "alice", "ws_1", "running", "agt_1", "tpc_1", "op_root")
	insertWiringAgentOperation(t, "op_done", "alice", "ws_1", "succeeded", "agt_1", "tpc_1", "op_root")
	insertWiringAgentOperation(t, "op_personal", "alice", "", "running", "agt_2", "", "")
	execSQL(t, `INSERT INTO topics (id, user_id, sender_id)
		VALUES ('tpc_visitor', 'alice', 'visitor_1')`)
	insertWiringAgentOperation(t, "op_visitor", "alice", "ws_1", "running", "agt_1", "tpc_visitor", "")

	ctx := testContext(t)
	registrar := wiring.NewDocumentWorkRegistrar(testDB)
	wsActor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	err := registrar.RegisterDocumentWork(ctx, app.DocumentWorkRegistrationParams{
		Actor:          wsActor,
		DocumentID:     "docs_work",
		OperationID:    "op_child",
		ChangeType:     "updated",
		ToolName:       "updateDocument",
		ToolIdentifier: "lobehub-document",
	})
	requireNoError(t, err)

	work := loadWiringWork(t, "docs_work")
	if work == nil {
		t.Fatal("document Work was not created")
	}
	if work.ID == "" || work.Type != "document" || work.ResourceType != "document" ||
		work.ResourceID != "docs_work" || work.Title != "Doc Title" ||
		work.Description != "Hello world" || work.Identifier != "Doc Filename" ||
		work.ToolName != "updateDocument" ||
		work.ToolIdentifier != "lobehub-document" ||
		work.OriginTopicID != "tpc_1" || work.OriginAgentID != "agt_1" ||
		work.UserID != "alice" || work.WorkspaceID != "ws_1" ||
		work.Visibility != "public" || work.CurrentVersionID == "" {
		t.Fatalf("work row = %+v", work)
	}
	version := loadLatestWiringWorkVersion(t, work.ID)
	if version == nil || version.WorkID != work.ID || version.Version != 1 ||
		version.ChangeType != "updated" || version.ToolName != "updateDocument" ||
		version.ToolIdentifier != "lobehub-document" ||
		version.RootOperation != "op_root" || version.TopicID != "tpc_1" ||
		version.AgentID != "agt_1" || version.Title != "Doc Title" ||
		version.Description != "Hello world" ||
		version.Identifier != "Doc Filename" || version.Content.Valid {
		t.Fatalf("work version = %+v", version)
	}

	// A second registration reuses the Work identity and appends version 2.
	requireNoError(t, registrar.RegisterDocumentWork(ctx, app.DocumentWorkRegistrationParams{
		Actor:          wsActor,
		DocumentID:     "docs_work",
		OperationID:    "op_root",
		ChangeType:     "created",
		ToolName:       "createDocument",
		ToolIdentifier: "lobehub-document",
	}))
	work = loadWiringWork(t, "docs_work")
	if work == nil {
		t.Fatal("document Work disappeared")
	}
	if count := countWiringWorkVersions(t, work.ID); count != 2 {
		t.Fatalf("work versions = %d, want 2", count)
	}
	version = loadLatestWiringWorkVersion(t, work.ID)
	if version == nil || version.Version != 2 || version.ChangeType != "created" ||
		version.ToolName != "createDocument" || version.RootOperation != "op_root" ||
		work.CurrentVersionID == "" {
		t.Fatalf("second work version = %+v work=%+v", version, work)
	}
	var versionID string
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT id::text FROM work_versions WHERE work_id = $1 ORDER BY version DESC LIMIT 1`,
		work.ID).Scan(&versionID); err != nil {
		t.Fatalf("load version id: %v", err)
	}
	if work.CurrentVersionID != versionID {
		t.Fatalf("current_version_id = %q, want %q", work.CurrentVersionID, versionID)
	}

	// Non-running, missing and visitor-topic operations do not register Work.
	for _, operationID := range []string{"op_done", "op_missing", "op_visitor"} {
		if err := registrar.RegisterDocumentWork(ctx, app.DocumentWorkRegistrationParams{
			Actor:          wsActor,
			DocumentID:     "docs_work",
			OperationID:    operationID,
			ChangeType:     "updated",
			ToolName:       "updateDocument",
			ToolIdentifier: "lobehub-document",
		}); err != nil {
			t.Fatalf("ineligible operation %q error = %v", operationID, err)
		}
	}
	if count := countWiringWorkVersions(t, work.ID); count != 2 {
		t.Fatalf("work versions after ineligible operations = %d, want 2", count)
	}

	// Another workspace cannot resolve the operation or the document.
	requireNoError(t, registrar.RegisterDocumentWork(ctx, app.DocumentWorkRegistrationParams{
		Actor:          app.Actor{UserID: "bob", WorkspaceID: "ws_2"},
		DocumentID:     "docs_work",
		OperationID:    "op_child",
		ChangeType:     "updated",
		ToolName:       "updateDocument",
		ToolIdentifier: "lobehub-document",
	}))
	if count := countWiringWorkVersions(t, work.ID); count != 2 {
		t.Fatalf("work versions after cross-workspace call = %d, want 2", count)
	}

	// Personal document: description falls back to the 120-char preview of content.
	requireNoError(t, registrar.RegisterDocumentWork(ctx, app.DocumentWorkRegistrationParams{
		Actor:          app.Actor{UserID: "alice"},
		DocumentID:     "docs_work_long",
		OperationID:    "op_personal",
		ChangeType:     "created",
		ToolName:       "createDocument",
		ToolIdentifier: "lobehub-document",
	}))
	personalWork := loadWiringWork(t, "docs_work_long")
	if personalWork == nil {
		t.Fatal("personal document Work was not created")
	}
	if personalWork.WorkspaceID != "" || personalWork.UserID != "alice" ||
		personalWork.OriginAgentID != "agt_2" || personalWork.OriginTopicID != "" {
		t.Fatalf("personal work row = %+v", personalWork)
	}
	wantPreview := strings.Repeat("b", 120) + "..."
	if personalWork.Description != wantPreview {
		t.Fatalf("personal work description = %q, want %q", personalWork.Description, wantPreview)
	}
}

func TestDocumentWriteContextRunsWorkAndResourceEventHooks(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role)
		VALUES ('ws_1', 'alice', 'owner')`)
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug)
		VALUES ('agt_1', 'alice', 'Agent 1', 'agt-1')`)
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id) VALUES ('tpc_hook', 'alice', 'ws_1')`)
	insertDocument(t, documentFixture{
		ID:          "docs_hook",
		UserID:      "alice",
		WorkspaceID: "ws_1",
		FileType:    "custom/document",
		Title:       "Hook Doc",
		Filename:    "Hook Doc",
		Content:     ptr("old"),
		Visibility:  "public",
		EditorData:  editorDataWithText("v1"),
	})
	insertWiringAgentOperation(t, "op_hook", "alice", "ws_1", "running", "agt_1", "tpc_hook", "")

	actor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	publisher := &recordingResourceEventPublisher{}
	wctx := wiring.NewDocumentWriteContext(
		testDB,
		actor,
		wiring.WithEditLockChecker(wiring.AllowAllDocumentEditLock{}),
		wiring.WithResourceEventPublisher(publisher),
	)
	ctx := testContext(t)
	newTitle := "Hook Doc Updated"
	result, err := app.UpdateDocumentFromInput(ctx, wctx, app.UpdateDocumentInput{
		ID:          "docs_hook",
		Content:     ptr("new"),
		OperationID: "op_hook",
		Title:       &newTitle,
	})
	requireNoError(t, err)
	if !result.Changed || !result.HistoryAppended {
		t.Fatalf("hook update result = %+v", result)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("resource events = %+v, want 1", publisher.events)
	}
	event := publisher.events[0]
	if event.ActorID != "alice" || event.ResourceType != "document" ||
		event.ResourceID != "docs_hook" || event.Type != "doc.updated" {
		t.Fatalf("resource event = %+v", event)
	}
	work := loadWiringWork(t, "docs_hook")
	if work == nil || work.Title != "Hook Doc Updated" ||
		work.ToolName != "updateDocument" {
		t.Fatalf("hook work = %+v", work)
	}
	version := loadLatestWiringWorkVersion(t, work.ID)
	if version == nil || version.Version != 1 || version.ChangeType != "updated" ||
		version.ToolName != "updateDocument" || version.RootOperation != "op_hook" {
		t.Fatalf("hook work version = %+v", version)
	}

	// A no-op update neither publishes an event nor registers another version.
	_, err = app.UpdateDocumentFromInput(ctx, wctx, app.UpdateDocumentInput{ID: "docs_hook"})
	requireNoError(t, err)
	if len(publisher.events) != 1 {
		t.Fatalf("no-op published events: %+v", publisher.events)
	}
	if count := countWiringWorkVersions(t, work.ID); count != 1 {
		t.Fatalf("no-op work versions = %d, want 1", count)
	}

	// Create path credits the new document to the operation as well.
	created, err := app.CreateDocumentFromInput(ctx, wctx, app.CreateDocumentInput{
		Content:     ptr("created body"),
		OperationID: "op_hook",
		Title:       "Created Hook Doc",
	})
	requireNoError(t, err)
	createdWork := loadWiringWork(t, created.ID)
	if createdWork == nil || createdWork.ToolName != "createDocument" {
		t.Fatalf("created document work = %+v", createdWork)
	}
	createdVersion := loadLatestWiringWorkVersion(t, createdWork.ID)
	if createdVersion == nil || createdVersion.ChangeType != "created" ||
		createdVersion.ToolName != "createDocument" ||
		createdVersion.RootOperation != "op_hook" {
		t.Fatalf("created work version = %+v", createdVersion)
	}

	// Personal scope never publishes workspace resource events.
	personalCtx := wiring.NewDocumentWriteContext(
		testDB,
		app.Actor{UserID: "alice"},
		wiring.WithEditLockChecker(wiring.AllowAllDocumentEditLock{}),
		wiring.WithResourceEventPublisher(publisher),
	)
	personalDoc, err := app.CreateDocumentFromInput(ctx, personalCtx, app.CreateDocumentInput{
		Content: ptr("personal body"),
		Title:   "Personal",
	})
	requireNoError(t, err)
	_, err = app.UpdateDocumentFromInput(ctx, personalCtx, app.UpdateDocumentInput{
		ID:      personalDoc.ID,
		Content: ptr("personal changed"),
	})
	requireNoError(t, err)
	if len(publisher.events) != 1 {
		t.Fatalf("personal update published events: %+v", publisher.events)
	}
}
