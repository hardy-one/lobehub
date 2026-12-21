package wiring_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

const (
	contentTopicOne  = "tpc_content_one"
	contentTopicTwo  = "tpc_content_two"
	contentTaskOne   = "task_content_one"
	contentTaskTwo   = "task_content_two"
	contentAgentTwo  = "agt_content_two"
	contentOperation = "op_content_main"
	contentParentOp  = "op_content_parent"
	contentChildOp   = "op_content_child"
	contentDeviceOne = "dev_content_one"
	contentVerifyRun = "11111111-1111-4111-8111-111111111111"
	contentCriterion = "criterion-content-1"
	contentOutsider  = "user_content_outsider"
)

func resetContentTables(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		fts_search_sync_outbox,
		topic_documents,
		task_documents,
		briefs,
		verify_evidence,
		verify_check_results,
		verify_reports,
		verify_runs,
		acceptances,
		signals,
		signal_decisions,
		signal_decision_labels,
		agent_operations,
		agent_interventions,
		devices,
		device_exec_grants,
		embeddings,
		file_chunks,
		document_chunks,
		chunks,
		knowledge_base_files,
		documents,
		files,
		global_files,
		knowledge_bases,
		tasks,
		task_comments,
		task_activities,
		task_dependencies,
		task_label_links,
		task_labels,
		topics,
		resource_permissions,
		rbac_user_roles,
		rbac_role_permissions,
		rbac_roles,
		rbac_permissions,
		workspace_members,
		workspaces,
		agents,
		users
		RESTART IDENTITY CASCADE`)
}

func seedContentTopic(t *testing.T, id, userID, workspaceID string) {
	t.Helper()
	var workspace any
	if workspaceID != "" {
		workspace = workspaceID
	}
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, title, visibility)
		VALUES ($1, $2, $3, $4, 'public')`, id, userID, workspace, "Topic "+id)
}

func seedContentTask(t *testing.T, id, userID, workspaceID string) {
	t.Helper()
	var workspace any
	if workspaceID != "" {
		workspace = workspaceID
	}
	execSQL(t, `INSERT INTO tasks (
			id, identifier, seq, created_by_user_id, instruction, status,
			workspace_id, visibility, name
		) VALUES ($1, $2, 1, $3, 'Do content task work', 'backlog', $4, 'public', $5)`,
		id, strings.ToUpper(id), userID, workspace, "Task "+id)
}

func seedContentOperation(
	t *testing.T,
	id, userID, workspaceID, agentID, parentID, taskID, topicID string,
) {
	t.Helper()
	var workspace, agent, parent, task, topic any
	if workspaceID != "" {
		workspace = workspaceID
	}
	if agentID != "" {
		agent = agentID
	}
	if parentID != "" {
		parent = parentID
	}
	if taskID != "" {
		task = taskID
	}
	if topicID != "" {
		topic = topicID
	}
	execSQL(t, `INSERT INTO agent_operations (
			id, user_id, workspace_id, agent_id, parent_operation_id,
			task_id, topic_id, status, metadata
		) VALUES ($1, $2, $3, $4, $5, $6, $7, 'running', '{}'::jsonb)`,
		id, userID, workspace, agent, parent, task, topic)
}

func seedContentDevice(t *testing.T, userID, workspaceID, deviceID string) {
	t.Helper()
	var workspace any
	if workspaceID != "" {
		workspace = workspaceID
	}
	execSQL(t, `INSERT INTO devices (user_id, device_id, identity_source, workspace_id, visibility, hostname)
		VALUES ($1, $2, 'managed_cloud', $3, 'public', $4)`,
		userID, deviceID, workspace, "host-"+deviceID)
}

func contentOutputMap(t *testing.T, execution tools.Execution) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(execution.Output)
	if err != nil {
		t.Fatalf("marshal output: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}
	return out
}

func contentScope(userID, workspaceID string, permissions ...string) tools.Scope {
	return tools.Scope{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Permissions: permissions,
	}
}

func seedContentWorkspaceWorld(t *testing.T) {
	t.Helper()
	resetContentTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	addWorkspaceMember(t, wsOne, carolID, "viewer")
	seedWorkspace(t, wsTwo, daveID)
	ws := ptrString(wsOne)
	seedAgent(t, agentOneID, aliceID, ws, "public")
	seedAgent(t, contentAgentTwo, daveID, ptrString(wsTwo), "public")
	seedContentTopic(t, contentTopicOne, aliceID, wsOne)
	seedContentTopic(t, contentTopicTwo, daveID, wsTwo)
	seedContentTask(t, contentTaskOne, aliceID, wsOne)
	seedContentTask(t, contentTaskTwo, daveID, wsTwo)
}

func TestContentInteractionRegistryComposition(t *testing.T) {
	seedContentWorkspaceWorld(t)

	if _, err := toolswiring.NewContentInteractionTools(nil); err == nil {
		t.Fatal("NewContentInteractionTools(nil) succeeded, want fail-closed error")
	}
	if _, err := toolswiring.NewContentInteractionRegistry(nil); err == nil {
		t.Fatal("NewContentInteractionRegistry(nil) succeeded, want fail-closed error")
	}
	if _, err := toolswiring.NewContentInteractionDependencies(nil); err == nil {
		t.Fatal("NewContentInteractionDependencies(nil) succeeded, want fail-closed error")
	}

	deps, err := toolswiring.NewContentInteractionDependencies(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionDependencies(db): %v", err)
	}
	if deps.Notebook == nil || deps.PageAgent == nil || deps.Brief == nil ||
		deps.Verify == nil || deps.AcceptanceEvidence == nil ||
		deps.SelfIteration == nil || deps.Activator == nil ||
		deps.Creds == nil || deps.UserInteraction == nil {
		t.Fatalf("content dependencies incomplete: %#v", deps)
	}
	builtinDeps, err := toolswiring.NewBuiltinDependencies(pgtest.DB)
	if err != nil {
		t.Fatalf("NewBuiltinDependencies(db): %v", err)
	}
	if builtinDeps.ContentInteraction.Notebook == nil ||
		builtinDeps.ContentInteraction.Activator == nil {
		t.Fatal("NewBuiltinDependencies did not populate ContentInteraction")
	}

	contentTools, err := toolswiring.NewContentInteractionTools(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionTools: %v", err)
	}
	if len(contentTools) != 9 {
		t.Fatalf("content tools = %d, want 9", len(contentTools))
	}
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	wantContent := tools.ContentInteractionIdentifiers()
	got := registry.Identifiers()
	if len(got) != len(wantContent) {
		t.Fatalf("content registry identifiers = %v, want %v", got, wantContent)
	}
	for _, id := range wantContent {
		if !registry.Has(id) {
			t.Fatalf("content registry missing %s", id)
		}
	}
	combined, err := toolswiring.NewCombinedRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewCombinedRegistry: %v", err)
	}
	if len(combined.Identifiers()) != 15 {
		t.Fatalf("combined registry = %d tools, want 15", len(combined.Identifiers()))
	}
	if !combined.Has(tools.CalculatorIdentifier) || !combined.Has(tools.NotebookIdentifier) {
		t.Fatalf("combined registry missing first/content tool: %v", combined.Identifiers())
	}
}

func TestNotebookToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	baseScope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		TopicID:     contentTopicOne,
		TaskID:      contentTaskOne,
		Permissions: []string{tools.PermissionNotebookRead, tools.PermissionNotebookWrite},
	}

	created := executeToolOK(t, registry, tools.Call{
		Identifier: tools.NotebookIdentifier,
		Action:     "createDocument",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":       "Release Notes",
			"description": "Summary for release",
			"content":     "First line\nSecond line",
			"type":        "report",
		}),
		Scope: baseScope,
	})
	docMap := contentOutputMap(t, created)["document"].(map[string]any)
	docID, _ := docMap["id"].(string)
	if docID == "" || docMap["title"] != "Release Notes" || docMap["type"] != "report" ||
		docMap["sourceType"] != "ai" || docMap["description"] != "Summary for release" {
		t.Fatalf("created document = %#v", docMap)
	}
	if count := queryCount(t, `SELECT count(*) FROM topic_documents WHERE document_id = $1 AND topic_id = $2`, docID, contentTopicOne); count != 1 {
		t.Fatalf("topic association count = %d, want 1", count)
	}
	if count := queryCount(t, `SELECT count(*) FROM task_documents WHERE document_id = $1 AND task_id = $2`, docID, contentTaskOne); count != 1 {
		t.Fatalf("task association count = %d, want 1", count)
	}

	fetched := executeToolOK(t, registry, tools.Call{
		Identifier: tools.NotebookIdentifier,
		Action:     "getDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": docID}),
		Scope:      tools.Scope{UserID: aliceID, WorkspaceID: wsOne, Permissions: []string{tools.PermissionNotebookRead}},
	})
	if got := contentOutputMap(t, fetched)["document"].(map[string]any)["content"]; got != "First line\nSecond line" {
		t.Fatalf("fetched content = %#v", got)
	}

	updated := executeToolOK(t, registry, tools.Call{
		Identifier: tools.NotebookIdentifier,
		Action:     "updateDocument",
		Arguments: mustJSONArgs(t, map[string]any{
			"id":      docID,
			"title":   "Release Notes v2",
			"content": "Appended line",
			"append":  true,
		}),
		Scope: baseScope,
	})
	updatedDoc := contentOutputMap(t, updated)["document"].(map[string]any)
	if updatedDoc["title"] != "Release Notes v2" ||
		updatedDoc["content"] != "First line\nSecond line\n\nAppended line" {
		t.Fatalf("updated document = %#v", updatedDoc)
	}

	// Scope and permission boundaries around the notebook tool.
	requireToolErrorCode(t, func() error {
		_, err := registry.Execute(context.Background(), tools.Call{
			Identifier: tools.NotebookIdentifier,
			Action:     "getDocument",
			Arguments:  mustJSONArgs(t, map[string]any{"id": docID}),
			Scope:      tools.Scope{UserID: daveID, WorkspaceID: wsTwo, Permissions: []string{tools.PermissionNotebookRead}},
		})
		return err
	}(), tools.ErrorCodeNotFound)
	requireToolErrorCode(t, func() error {
		_, err := registry.Execute(context.Background(), tools.Call{
			Identifier: tools.NotebookIdentifier,
			Action:     "createDocument",
			Arguments: mustJSONArgs(t, map[string]any{
				"title": "No topic", "description": "d", "content": "body",
			}),
			Scope: tools.Scope{
				UserID: aliceID, WorkspaceID: wsOne,
				Permissions: []string{tools.PermissionNotebookWrite},
			},
		})
		return err
	}(), tools.ErrorCodeFailedPrecondition)
	requireToolErrorCode(t, func() error {
		_, err := registry.Execute(context.Background(), tools.Call{
			Identifier: tools.NotebookIdentifier,
			Action:     "getDocument",
			Arguments:  mustJSONArgs(t, map[string]any{"id": docID}),
			Scope:      tools.Scope{UserID: contentOutsider, WorkspaceID: wsOne, Permissions: []string{tools.PermissionNotebookRead}},
		})
		return err
	}(), tools.ErrorCodePermissionDenied)
	requireToolErrorCode(t, func() error {
		_, err := registry.Execute(context.Background(), tools.Call{
			Identifier: tools.NotebookIdentifier,
			Action:     "getDocument",
			Arguments:  mustJSONArgs(t, map[string]any{"id": docID}),
			Scope:      tools.Scope{UserID: aliceID, WorkspaceID: wsOne},
		})
		return err
	}(), tools.ErrorCodePermissionDenied)

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.NotebookIdentifier,
		Action:     "deleteDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": docID}),
		Scope:      baseScope,
	})
	if count := queryCount(t, `SELECT count(*) FROM documents WHERE id = $1`, docID); count != 0 {
		t.Fatalf("deleted document count = %d, want 0", count)
	}
	if count := queryCount(t, `SELECT count(*) FROM topic_documents WHERE document_id = $1`, docID); count != 0 {
		t.Fatalf("deleted topic association count = %d, want 0", count)
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.NotebookIdentifier,
		Action:     "getDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": docID}),
		Scope:      baseScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
}

func TestPageAgentToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	ws := ptrString(wsOne)
	seedDocument(t, "docs_content_page", "Old Page", "old body", aliceID, wsOne, "", "")
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		DocumentID:  "docs_content_page",
		Permissions: []string{tools.PermissionPageAgentWrite},
	}
	result := executeToolOK(t, registry, tools.Call{
		Identifier: tools.PageAgentIdentifier,
		Action:     "initPage",
		Arguments:  mustJSONArgs(t, map[string]any{"markdown": "# Fresh Title\n\nParagraph body\n\n- item one\n- item two"}),
		Scope:      scope,
	})
	if !strings.Contains(result.Content, `title set to "Fresh Title"`) {
		t.Fatalf("initPage content = %q", result.Content)
	}
	output := contentOutputMap(t, result)
	if output["documentId"] != "docs_content_page" || output["changed"] != true ||
		output["rootId"] != "root" {
		t.Fatalf("initPage output = %#v", output)
	}
	nodeCount, _ := output["nodeCount"].(float64)
	if nodeCount <= 0 {
		t.Fatalf("nodeCount = %#v, want > 0", output["nodeCount"])
	}
	var title, content, totalChars string
	if err := pgtest.DB.QueryRow(`
		SELECT title, COALESCE(content, ''), total_char_count::text
		FROM documents WHERE id = 'docs_content_page'`,
	).Scan(&title, &content, &totalChars); err != nil {
		t.Fatalf("query page document: %v", err)
	}
	if title != "Fresh Title" || !strings.Contains(content, "Paragraph body") ||
		strings.Contains(content, "# Fresh Title") {
		t.Fatalf("page document = title:%q content:%q", title, content)
	}
	if count := queryCount(t, `SELECT count(*) FROM documents WHERE id = 'docs_content_page' AND editor_data IS NOT NULL`); count != 1 {
		t.Fatal("page editor_data was not persisted")
	}
	_ = ws

	requireToolErrorCode(t, func() error {
		_, err := registry.Execute(context.Background(), tools.Call{
			Identifier: tools.PageAgentIdentifier,
			Action:     "initPage",
			Arguments:  mustJSONArgs(t, map[string]any{"markdown": "# X"}),
			Scope: tools.Scope{
				UserID: daveID, WorkspaceID: wsTwo, DocumentID: "docs_content_page",
				Permissions: []string{tools.PermissionPageAgentWrite},
			},
		})
		return err
	}(), tools.ErrorCodeNotFound)
	requireToolErrorCode(t, func() error {
		_, err := registry.Execute(context.Background(), tools.Call{
			Identifier: tools.PageAgentIdentifier,
			Action:     "initPage",
			Arguments:  mustJSONArgs(t, map[string]any{"markdown": "# X"}),
			Scope: tools.Scope{
				UserID: contentOutsider, WorkspaceID: wsOne, DocumentID: "docs_content_page",
				Permissions: []string{tools.PermissionPageAgentWrite},
			},
		})
		return err
	}(), tools.ErrorCodePermissionDenied)
	requireToolErrorCode(t, func() error {
		_, err := registry.Execute(context.Background(), tools.Call{
			Identifier: tools.PageAgentIdentifier,
			Action:     "initPage",
			Arguments:  mustJSONArgs(t, map[string]any{"markdown": "# X"}),
			Scope: tools.Scope{
				UserID: aliceID, WorkspaceID: wsOne,
				Permissions: []string{tools.PermissionPageAgentWrite},
			},
		})
		return err
	}(), tools.ErrorCodeFailedPrecondition)
	requireToolErrorCode(t, func() error {
		_, err := registry.Execute(context.Background(), tools.Call{
			Identifier: tools.PageAgentIdentifier,
			Action:     "initPage",
			Arguments:  mustJSONArgs(t, map[string]any{}),
			Scope:      scope,
		})
		return err
	}(), tools.ErrorCodeInvalidArguments)
}

func TestBriefToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     agentOneID,
		TaskID:      contentTaskOne,
		TopicID:     contentTopicOne,
		Permissions: []string{tools.PermissionBriefWrite},
	}
	created := executeToolOK(t, registry, tools.Call{
		Identifier: tools.BriefIdentifier,
		Action:     "createBrief",
		Arguments: mustJSONArgs(t, map[string]any{
			"type":     "decision",
			"title":    "Choose release track",
			"summary":  "Two valid options are available.",
			"priority": "urgent",
			"actions": []any{
				map[string]any{"key": "approve", "label": "Approve", "type": "resolve"},
				map[string]any{"key": "feedback", "label": "Feedback", "type": "comment"},
			},
			"draft":             map[string]any{"label": "Reply", "text": "Approved for release."},
			"recommendedAction": "approve",
			"suggestion":        "Pick approve to continue.",
			"refs": []any{map[string]any{
				"title": "Release build", "type": "link", "url": "https://example.com/build",
				"stats": []any{map[string]any{"label": "green", "tone": "ok"}},
			}},
		}),
		Scope: scope,
	})
	briefID, _ := contentOutputMap(t, created)["id"].(string)
	if !strings.HasPrefix(briefID, "brf_") {
		t.Fatalf("brief id = %q, want brf_ prefix", briefID)
	}
	var (
		briefType, priority, title, summary, workspace string
		taskID, agentID                                string
		actionsRaw, metadataRaw                        []byte
	)
	if err := pgtest.DB.QueryRow(`
		SELECT type, priority, title, summary, COALESCE(task_id, ''), COALESCE(agent_id, ''),
			COALESCE(workspace_id, ''), actions, metadata
		FROM briefs WHERE id = $1`, briefID,
	).Scan(&briefType, &priority, &title, &summary, &taskID, &agentID, &workspace, &actionsRaw, &metadataRaw); err != nil {
		t.Fatalf("query brief: %v", err)
	}
	if briefType != "decision" || priority != "urgent" || title != "Choose release track" ||
		taskID != contentTaskOne || agentID != agentOneID || workspace != wsOne {
		t.Fatalf("brief row = %s/%s/%s task:%s agent:%s ws:%s", briefType, priority, title, taskID, agentID, workspace)
	}
	var actions []map[string]any
	if err := json.Unmarshal(actionsRaw, &actions); err != nil || len(actions) != 2 {
		t.Fatalf("brief actions = %s (%v)", actionsRaw, err)
	}
	var metadata map[string]any
	if err := json.Unmarshal(metadataRaw, &metadata); err != nil {
		t.Fatalf("brief metadata: %v", err)
	}
	decision, _ := metadata["decision"].(map[string]any)
	if decision["recommendedAction"] != "approve" || decision["suggestion"] != "Pick approve to continue." {
		t.Fatalf("brief decision metadata = %#v", decision)
	}

	resultBrief := executeToolOK(t, registry, tools.Call{
		Identifier: tools.BriefIdentifier,
		Action:     "createBrief",
		Arguments: mustJSONArgs(t, map[string]any{
			"type":    "result",
			"title":   "Delivered",
			"summary": "All checks pass.",
			"actions": []any{map[string]any{"key": "ignored", "label": "Ignored", "type": "resolve"}},
		}),
		Scope: scope,
	})
	resultID, _ := contentOutputMap(t, resultBrief)["id"].(string)
	if count := queryCount(t, `SELECT count(*) FROM briefs WHERE id = $1 AND actions IS NULL`, resultID); count != 1 {
		t.Fatal("result brief must ignore custom actions")
	}

	// Checkpoint requires approval and pauses the task.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.BriefIdentifier,
		Action:     "requestCheckpoint",
		Arguments:  mustJSONArgs(t, map[string]any{"reason": "Please review."}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInterventionRequired)
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.BriefIdentifier,
		Action:     "requestCheckpoint",
		Arguments:  mustJSONArgs(t, map[string]any{"reason": "Please review."}),
		Scope:      scope,
		Approved:   true,
	})
	if count := queryCount(t, `SELECT count(*) FROM tasks WHERE id = $1 AND status = 'paused'`, contentTaskOne); count != 1 {
		t.Fatal("task was not paused by requestCheckpoint")
	}
	if count := queryCount(t, `SELECT count(*) FROM briefs WHERE task_id = $1 AND title = 'Checkpoint requested' AND priority = 'normal'`, contentTaskOne); count != 1 {
		t.Fatal("checkpoint brief was not created")
	}

	// Cross-scope task and role guards.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.BriefIdentifier,
		Action:     "createBrief",
		Arguments:  mustJSONArgs(t, map[string]any{"type": "insight", "title": "Cross", "summary": "Cross"}),
		Scope: tools.Scope{
			UserID: daveID, WorkspaceID: wsOne, TaskID: contentTaskTwo,
			Permissions: []string{tools.PermissionBriefWrite},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.BriefIdentifier,
		Action:     "requestCheckpoint",
		Arguments:  mustJSONArgs(t, map[string]any{"reason": "review"}),
		Scope: tools.Scope{
			UserID: carolID, WorkspaceID: wsOne, TaskID: contentTaskOne,
			Permissions: []string{tools.PermissionBriefWrite},
		},
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.BriefIdentifier,
		Action:     "createBrief",
		Arguments:  mustJSONArgs(t, map[string]any{"type": "insight", "title": " ", "summary": "x"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)
}

func TestSelfIterationToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	seedContentOperation(t, contentOperation, aliceID, wsOne, agentOneID, "", "", contentTopicOne)
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     agentOneID,
		TopicID:     contentTopicOne,
		OperationID: contentOperation,
		ToolCallID:  "call-1",
		Permissions: []string{tools.PermissionSelfIterationDeclare},
	}
	args := map[string]any{
		"action":     "refine",
		"kind":       "skill",
		"confidence": 0.9,
		"summary":    "Refine release workflow",
		"reason":     "Correction should be reusable.",
		"evidenceRefs": []any{
			map[string]any{"id": "msg-1", "type": "message", "summary": "feedback"},
		},
		"skillId": "skill-1",
	}
	result := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments:  mustJSONArgs(t, args),
		Scope:      scope,
	})
	var state map[string]any
	if err := json.Unmarshal([]byte(result.Content), &state); err != nil {
		t.Fatalf("decode self-iteration content: %v", err)
	}
	if state["accepted"] != true || state["strength"] != "strong" {
		t.Fatalf("self-iteration state = %#v", state)
	}
	sourceID, _ := state["sourceId"].(string)
	if !strings.HasPrefix(sourceID, "self-feedback-intent:") {
		t.Fatalf("sourceId = %q", sourceID)
	}
	var source, signalType, scopeKey, action, skillID string
	if err := pgtest.DB.QueryRow(`
		SELECT source, type, COALESCE(scope_key, ''), payload->>'action', payload->>'skillId'
		FROM signals WHERE external_id = $1`, sourceID,
	).Scan(&source, &signalType, &scopeKey, &action, &skillID); err != nil {
		t.Fatalf("query self-iteration signal: %v", err)
	}
	if source != "agent-signal" || signalType != "agent.self_feedback_intent.declared" ||
		scopeKey != "operation:"+contentOperation || action != "refine" || skillID != "skill-1" {
		t.Fatalf("signal row = %s/%s/%s/%s/%s", source, signalType, scopeKey, action, skillID)
	}

	// Same tool call id is idempotent (ON CONFLICT source/external_id).
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments:  mustJSONArgs(t, args),
		Scope:      scope,
	})
	if count := queryCount(t, `SELECT count(*) FROM signals`); count != 1 {
		t.Fatalf("deduped signal count = %d, want 1", count)
	}
	for _, callID := range []string{"call-2", "call-3"} {
		scoped := scope
		scoped.ToolCallID = callID
		executeToolOK(t, registry, tools.Call{
			Identifier: tools.SelfIterationIdentifier,
			Action:     "declareSelfFeedbackIntent",
			Arguments: mustJSONArgs(t, map[string]any{
				"action": "write", "kind": "memory", "confidence": 0.5,
				"summary": "memory " + callID, "reason": "observed",
			}),
			Scope: scoped,
		})
	}
	limitedScope := scope
	limitedScope.ToolCallID = "call-4"
	limited := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments: mustJSONArgs(t, map[string]any{
			"action": "write", "kind": "memory", "confidence": 0.5,
			"summary": "fourth", "reason": "observed",
		}),
		Scope: limitedScope,
	})
	if !strings.Contains(limited.Content, `"reason":"rate_limited"`) ||
		!strings.Contains(limited.Content, `"accepted":false`) {
		t.Fatalf("rate-limited content = %q", limited.Content)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments:  mustJSONArgs(t, args),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne, AgentID: contentAgentTwo,
			TopicID: contentTopicOne, OperationID: contentOperation,
			Permissions: []string{tools.PermissionSelfIterationDeclare},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments:  mustJSONArgs(t, args),
		Scope: tools.Scope{
			UserID: contentOutsider, WorkspaceID: wsOne, AgentID: agentOneID,
			TopicID: contentTopicOne, OperationID: contentOperation,
			Permissions: []string{tools.PermissionSelfIterationDeclare},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments:  mustJSONArgs(t, args),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne,
			Permissions: []string{tools.PermissionSelfIterationDeclare},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments:  mustJSONArgs(t, args),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne, AgentID: agentOneID,
			TopicID: contentTopicOne, OperationID: contentOperation,
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
}

func TestActivatorToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	seedContentOperation(t, contentOperation, aliceID, wsOne, agentOneID, "", "", contentTopicOne)
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		OperationID: contentOperation,
		Permissions: []string{tools.PermissionActivatorActivate},
	}
	call := tools.Call{
		Identifier: tools.ActivatorIdentifier,
		Action:     "activateTools",
		Arguments: mustJSONArgs(t, map[string]any{
			"identifiers": []any{"lobe-notebook____createDocument", "initPage"},
			"reason":      "Need notebook and page tools",
		}),
		Scope: scope,
	}
	_, err = registry.Execute(context.Background(), call)
	requireToolErrorCode(t, err, tools.ErrorCodeInterventionRequired)

	call.Approved = true
	result := executeToolOK(t, registry, call)
	output := contentOutputMap(t, result)
	activated := output["activatedTools"].([]any)
	if len(activated) != 2 {
		t.Fatalf("activatedTools = %#v", activated)
	}
	ids := make([]string, 0, 2)
	for _, item := range activated {
		entry := item.(map[string]any)
		ids = append(ids, entry["identifier"].(string))
	}
	if !containsStringValue(ids, tools.NotebookIdentifier) ||
		!containsStringValue(ids, tools.PageAgentIdentifier) {
		t.Fatalf("activated identifiers = %#v", ids)
	}
	var metadataRaw []byte
	if err := pgtest.DB.QueryRow(`
		SELECT metadata FROM agent_operations WHERE id = $1`, contentOperation,
	).Scan(&metadataRaw); err != nil {
		t.Fatalf("query operation metadata: %v", err)
	}
	var metadata map[string]any
	if err := json.Unmarshal(metadataRaw, &metadata); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	stored := metadata["activatedToolIds"].([]any)
	if len(stored) != 2 || !containsStringValue([]string{stored[0].(string), stored[1].(string)}, tools.NotebookIdentifier) {
		t.Fatalf("activatedToolIds metadata = %#v", stored)
	}

	again := executeToolOK(t, registry, call)
	if !strings.Contains(again.Content, "Already active:") {
		t.Fatalf("second activation content = %q", again.Content)
	}
	unknownCall := call
	unknownCall.Arguments = mustJSONArgs(t, map[string]any{
		"identifiers": []any{"nonexistent-tool"},
		"reason":      "Check unknown tool",
	})
	unknownResult := executeToolOK(t, registry, unknownCall)
	if !strings.Contains(unknownResult.Content, "Not found: nonexistent-tool") {
		t.Fatalf("unknown activation content = %q", unknownResult.Content)
	}

	missingOp := call
	missingOp.Scope = tools.Scope{
		UserID: aliceID, WorkspaceID: wsOne,
		Permissions: []string{tools.PermissionActivatorActivate},
	}
	_, err = registry.Execute(context.Background(), missingOp)
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
	crossScope := call
	crossScope.Scope = tools.Scope{
		UserID: daveID, WorkspaceID: wsTwo, OperationID: contentOperation,
		Permissions: []string{tools.PermissionActivatorActivate},
	}
	_, err = registry.Execute(context.Background(), crossScope)
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	noPerm := call
	noPerm.Scope = tools.Scope{UserID: aliceID, WorkspaceID: wsOne, OperationID: contentOperation}
	_, err = registry.Execute(context.Background(), noPerm)
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
}

func containsStringValue(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestCredsToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	seedContentOperation(t, contentOperation, aliceID, wsOne, agentOneID, "", "", contentTopicOne)
	seedContentDevice(t, aliceID, wsOne, contentDeviceOne)
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		OperationID: contentOperation,
		Permissions: []string{
			tools.PermissionCredsRead,
			tools.PermissionCredsAuthorize,
			tools.PermissionCredsConnect,
			tools.PermissionCredsInject,
			tools.PermissionCredsRequest,
		},
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "checkDeviceCredential",
		Arguments:  mustJSONArgs(t, map[string]any{"key": "openai"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	authorizeArgs := map[string]any{
		"credentialId": 42,
		"deviceId":     contentDeviceOne,
		"key":          "openai",
		"workspaceId":  wsOne,
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "authorizeDeviceCredential",
		Arguments:  mustJSONArgs(t, authorizeArgs),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInterventionRequired)
	approved := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "authorizeDeviceCredential",
		Arguments:  mustJSONArgs(t, authorizeArgs),
		Scope:      scope,
		Approved:   true,
	})
	if contentOutputMap(t, approved)["deviceId"] != contentDeviceOne {
		t.Fatalf("authorize output = %#v", approved.Output)
	}
	var metadataRaw []byte
	if err := pgtest.DB.QueryRow(`
		SELECT metadata FROM agent_operations WHERE id = $1`, contentOperation,
	).Scan(&metadataRaw); err != nil {
		t.Fatalf("query operation metadata: %v", err)
	}
	if !strings.Contains(string(metadataRaw), "managedCredentialApprovals") ||
		!strings.Contains(string(metadataRaw), contentDeviceOne) ||
		strings.Contains(string(metadataRaw), "SECRET_VALUE") {
		t.Fatalf("approval metadata unexpected: %s", metadataRaw)
	}
	// Idempotent approval does not duplicate entries.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "authorizeDeviceCredential",
		Arguments:  mustJSONArgs(t, authorizeArgs),
		Scope:      scope,
		Approved:   true,
	})
	var metadata map[string]any
	if err := json.Unmarshal(metadataRaw, &metadata); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	approvals := metadata["managedCredentialApprovals"].(map[string]any)
	if len(approvals) != 1 {
		t.Fatalf("approval entries = %d, want 1", len(approvals))
	}

	wrongDevice := map[string]any{
		"credentialId": 42, "deviceId": "dev_missing", "key": "openai", "workspaceId": wsOne,
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "authorizeDeviceCredential",
		Arguments:  mustJSONArgs(t, wrongDevice),
		Scope:      scope,
		Approved:   true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
	wrongWorkspace := map[string]any{
		"credentialId": 42, "deviceId": contentDeviceOne, "key": "openai", "workspaceId": wsTwo,
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "authorizeDeviceCredential",
		Arguments:  mustJSONArgs(t, wrongWorkspace),
		Scope:      scope,
		Approved:   true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "authorizeDeviceCredential",
		Arguments:  mustJSONArgs(t, map[string]any{"credentialId": 42, "deviceId": contentDeviceOne, "key": "openai"}),
		Scope:      scope,
		Approved:   true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "requestCredsInput",
		Arguments: mustJSONArgs(t, map[string]any{
			"key": "openai", "name": "OpenAI", "type": "kv-env", "fieldNames": []any{"OPENAI_API_KEY"},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInterventionRequired)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "requestCredsInput",
		Arguments: mustJSONArgs(t, map[string]any{
			"key": "openai", "name": "OpenAI", "type": "kv-env", "fieldNames": []any{"OPENAI_API_KEY"},
		}),
		Scope:    scope,
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "injectCredsToSandbox",
		Arguments:  mustJSONArgs(t, map[string]any{"keys": []any{"openai"}}),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne, TopicID: contentTopicOne,
			Permissions: []string{tools.PermissionCredsInject},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "initiateOAuthConnect",
		Arguments:  mustJSONArgs(t, map[string]any{"provider": "github"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "connectComposioService",
		Arguments:  mustJSONArgs(t, map[string]any{"service": "gmail"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)
}

func TestUserInteractionToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	seedContentOperation(t, contentOperation, aliceID, wsOne, agentOneID, "", "", contentTopicOne)
	seedContentOperation(t, "op_content_bob", bobID, wsOne, agentOneID, "", "", contentTopicOne)
	seedContentOperation(t, "op_content_dave", daveID, wsTwo, contentAgentTwo, "", "", contentTopicTwo)
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		OperationID: contentOperation,
		Permissions: []string{
			tools.PermissionUserInteractionAsk,
			tools.PermissionUserInteractionRespond,
			tools.PermissionUserInteractionRead,
		},
	}
	askArgs := map[string]any{
		"questions": []any{
			map[string]any{
				"header":   "Deployment",
				"question": "Which environment?",
				"options": []any{
					map[string]any{"label": "Staging", "description": "Preview environment"},
					map[string]any{"label": "Production", "description": "Live environment"},
				},
			},
		},
	}
	askCall := tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "askUserQuestion",
		Arguments:  mustJSONArgs(t, askArgs),
		Scope:      scope,
	}
	_, err = registry.Execute(context.Background(), askCall)
	requireToolErrorCode(t, err, tools.ErrorCodeInterventionRequired)
	askCall.Approved = true
	asked := executeToolOK(t, registry, askCall)
	askOutput := contentOutputMap(t, asked)
	requestID, _ := askOutput["requestId"].(string)
	if !strings.HasPrefix(requestID, "ask_") || askOutput["status"] != "pending" {
		t.Fatalf("ask output = %#v", askOutput)
	}
	if _, ok := askOutput["question"].(map[string]any); !ok {
		t.Fatalf("ask question missing: %#v", askOutput)
	}

	stateResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": requestID}),
		Scope:      scope,
	})
	if contentOutputMap(t, stateResult)["status"] != "pending" {
		t.Fatalf("pending state = %#v", stateResult.Output)
	}

	submitted := executeToolOK(t, registry, tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "submitUserResponse",
		Arguments: mustJSONArgs(t, map[string]any{
			"requestId": requestID,
			"response":  map[string]any{"choice": "Staging"},
		}),
		Scope: scope,
	})
	submitOutput := contentOutputMap(t, submitted)
	if submitOutput["status"] != "submitted" {
		t.Fatalf("submitted state = %#v", submitOutput)
	}
	response, _ := submitOutput["response"].(map[string]any)
	if response["choice"] != "Staging" {
		t.Fatalf("submitted response = %#v", response)
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "submitUserResponse",
		Arguments: mustJSONArgs(t, map[string]any{
			"requestId": requestID,
			"response":  map[string]any{"choice": "Production"},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)

	// Scope isolation: another operation/workspace cannot see the request.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": requestID}),
		Scope: tools.Scope{
			UserID: bobID, WorkspaceID: wsOne, OperationID: "op_content_bob",
			Permissions: []string{tools.PermissionUserInteractionRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": requestID}),
		Scope: tools.Scope{
			UserID: daveID, WorkspaceID: wsTwo, OperationID: "op_content_dave",
			Permissions: []string{tools.PermissionUserInteractionRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": "ask_missing"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": requestID}),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne,
			Permissions: []string{tools.PermissionUserInteractionRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)

	// Skip and cancel lifecycles on fresh requests.
	skipCall := askCall
	skipCall.Arguments = mustJSONArgs(t, askArgs)
	skipAsked := executeToolOK(t, registry, skipCall)
	skipID := contentOutputMap(t, skipAsked)["requestId"].(string)
	skipped := executeToolOK(t, registry, tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "skipUserResponse",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": skipID, "reason": "Not needed"}),
		Scope:      scope,
	})
	if contentOutputMap(t, skipped)["status"] != "skipped" ||
		contentOutputMap(t, skipped)["skipReason"] != "Not needed" {
		t.Fatalf("skipped state = %#v", skipped.Output)
	}
	cancelAsked := executeToolOK(t, registry, skipCall)
	cancelID := contentOutputMap(t, cancelAsked)["requestId"].(string)
	cancelled := executeToolOK(t, registry, tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "cancelUserResponse",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": cancelID}),
		Scope:      scope,
	})
	if contentOutputMap(t, cancelled)["status"] != "cancelled" {
		t.Fatalf("cancelled state = %#v", cancelled.Output)
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "cancelUserResponse",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": cancelID}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "askUserQuestion",
		Arguments: mustJSONArgs(t, map[string]any{
			"questions": []any{map[string]any{
				"header": "H", "question": "Q",
				"options": []any{map[string]any{"label": "Only", "description": "d"}},
			}},
		}),
		Scope:    scope,
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "askUserQuestion",
		Arguments:  mustJSONArgs(t, askArgs),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne, OperationID: contentOperation,
		},
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.UserInteractionIdentifier,
		Action:     "getInteractionState",
		Arguments:  mustJSONArgs(t, map[string]any{"requestId": requestID}),
		Scope: tools.Scope{
			UserID: contentOutsider, WorkspaceID: wsOne, OperationID: contentOperation,
			Permissions: []string{tools.PermissionUserInteractionRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
}
