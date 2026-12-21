package wiring_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func decodeOutput(t *testing.T, output any) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(output)
	if err != nil {
		t.Fatalf("marshal tool output: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal tool output: %v", err)
	}
	return decoded
}

func TestNewSecondBatchFailClosedAndRegistersAll(t *testing.T) {
	resetTables(t)

	for name, fn := range map[string]func() error{
		"NewSecondBatchDependencies": func() error {
			_, err := toolswiring.NewSecondBatchDependencies(nil)
			return err
		},
		"NewSecondBatchBuiltinTools": func() error {
			_, err := toolswiring.NewSecondBatchBuiltinTools(nil)
			return err
		},
		"NewSecondBatchRegistry": func() error {
			_, err := toolswiring.NewSecondBatchRegistry(nil)
			return err
		},
		"NewAllBuiltinTools": func() error {
			_, err := toolswiring.NewAllBuiltinTools(nil)
			return err
		},
		"NewAllRegistry": func() error {
			_, err := toolswiring.NewAllRegistry(nil)
			return err
		},
	} {
		if err := fn(); err == nil {
			t.Fatalf("%s(nil) succeeded, want fail-closed error", name)
		}
	}

	first, err := toolswiring.NewRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	if got := len(first.Identifiers()); got != 6 {
		t.Fatalf("first-batch registry identifiers = %d, want 6", got)
	}
	second, err := toolswiring.NewSecondBatchRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewSecondBatchRegistry: %v", err)
	}
	if got := len(second.Identifiers()); got != 15 {
		t.Fatalf("second-batch registry identifiers = %d, want 15", got)
	}
	all, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	if got := len(all.Identifiers()); got != 21 {
		t.Fatalf("all registry identifiers = %d, want 21", got)
	}
	for _, identifier := range []string{
		tools.WorkIdentifier,
		tools.AgentBuilderIdentifier,
		tools.AgentDocumentsIdentifier,
		tools.AgentManagementIdentifier,
		tools.AgentSignalReviewIdentifier,
		tools.AgentSignalReflectionIdentifier,
		tools.AgentSignalFeedbackIdentifier,
		tools.AgentSignalSkillMgrIdentifier,
		tools.GroupAgentBuilderIdentifier,
		tools.GroupManagementIdentifier,
		tools.LobeAgentIdentifier,
		tools.SkillsIdentifier,
		tools.SkillStoreIdentifier,
		tools.SkillMaintainerIdentifier,
		tools.ProjectIdentifier,
	} {
		if !all.Has(identifier) {
			t.Fatalf("all registry missing %s", identifier)
		}
	}
	if _, _, ok := all.Lookup("lobe-skills"); !ok {
		t.Fatal("all registry missing legacy lobe-skills alias")
	}
}

func TestWorkToolRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedWorkspace(t, wsTwo, carolID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	seedUser(t, aliceID)
	seedSecondBatchTopic(t, "tpc_work_one", aliceID, ptrString(wsOne), "")

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		TopicID:     "tpc_work_one",
		Permissions: []string{tools.PermissionWorkWrite},
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "createWork",
		Arguments:  mustJSONArgs(t, map[string]any{"type": "collection", "title": "No items"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "createWork",
		Arguments: mustJSONArgs(t, map[string]any{
			"type":        "collection",
			"title":       "Gallery",
			"description": "A curated collection",
			"coverImage":  "file_1",
			"items": []map[string]any{
				{"image": "file_1", "caption": "one"},
				{"image": "file_2", "caption": "two"},
			},
		}),
		Scope: scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM works WHERE user_id = $1 AND type = 'collection'`, aliceID); got != 1 {
		t.Fatalf("collection works = %d, want 1", got)
	}
	if got := queryCount(t, `SELECT count(*) FROM work_versions WHERE work_id = (SELECT id FROM works WHERE user_id = $1 AND type = 'collection') AND change_type = 'created'`, aliceID); got != 1 {
		t.Fatalf("collection created versions = %d, want 1", got)
	}
	var collectionID string
	if err := pgtest.DB.QueryRowContext(context.Background(),
		`SELECT id FROM works WHERE user_id = $1 AND type = 'collection'`, aliceID,
	).Scan(&collectionID); err != nil {
		t.Fatalf("query collection id: %v", err)
	}

	// Link works are idempotent per user + topic + url: re-creating appends a
	// version instead of duplicating the card.
	linkArgs := map[string]any{
		"type":  "link",
		"title": "Spec",
		"url":   "https://example.com/spec",
	}
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "createWork",
		Arguments:  mustJSONArgs(t, linkArgs),
		Scope:      scope,
	})
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "createWork",
		Arguments:  mustJSONArgs(t, linkArgs),
		Scope:      scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM works WHERE user_id = $1 AND type = 'link'`, aliceID); got != 1 {
		t.Fatalf("link works = %d, want 1", got)
	}
	if got := queryCount(t, `SELECT count(*) FROM work_versions WHERE work_id = (SELECT id FROM works WHERE user_id = $1 AND type = 'link')`, aliceID); got != 2 {
		t.Fatalf("link versions = %d, want 2", got)
	}
	var linkID string
	if err := pgtest.DB.QueryRowContext(context.Background(),
		`SELECT id FROM works WHERE user_id = $1 AND type = 'link'`, aliceID,
	).Scan(&linkID); err != nil {
		t.Fatalf("query link id: %v", err)
	}

	// Update collection title and description.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "updateWork",
		Arguments: mustJSONArgs(t, map[string]any{
			"workId":      collectionID,
			"title":       "Gallery v2",
			"description": "Updated",
		}),
		Scope: scope,
	})
	var title string
	if err := pgtest.DB.QueryRowContext(context.Background(),
		`SELECT title FROM works WHERE id = $1`, collectionID,
	).Scan(&title); err != nil {
		t.Fatalf("query updated title: %v", err)
	}
	if title != "Gallery v2" {
		t.Fatalf("updated title = %q, want Gallery v2", title)
	}
	if got := queryCount(t, `SELECT count(*) FROM work_versions WHERE work_id = $1`, collectionID); got != 2 {
		t.Fatalf("collection versions after update = %d, want 2", got)
	}

	// Another member cannot see or mutate a private work.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "updateWork",
		Arguments: mustJSONArgs(t, map[string]any{
			"workId": collectionID,
			"title":  "Hijack",
		}),
		Scope: tools.Scope{
			UserID:      bobID,
			WorkspaceID: wsOne,
			TopicID:     "tpc_work_one",
			Permissions: []string{tools.PermissionWorkWrite},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	// A user outside the workspace is denied by the workspace membership guard.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "createWork",
		Arguments: mustJSONArgs(t, map[string]any{
			"type":  "link",
			"title": "Outside",
			"url":   "https://example.com/outside",
		}),
		Scope: tools.Scope{
			UserID:      aliceID,
			WorkspaceID: wsTwo,
			Permissions: []string{tools.PermissionWorkWrite},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)

	// An agent delivery referencing the work blocks deletion until released.
	seedAgent(t, "agt_work_delivery", aliceID, ptrString(wsOne), "public")
	execSQL(t, `INSERT INTO agent_deliveries (
			id, agent_id, user_id, subject_type, subject_id, outcome
		) VALUES ('99999999-9999-4999-8999-999999999999'::uuid,
			'agt_work_delivery', $1, 'task', 'tsk_work_delivery', 'unknown')`, aliceID)
	execSQL(t, `INSERT INTO agent_delivery_works (delivery_id, work_id, workspace_id, role)
		VALUES ('99999999-9999-4999-8999-999999999999'::uuid, $1, $2, 'primary')`, linkID, wsOne)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "deleteWork",
		Arguments:  mustJSONArgs(t, map[string]any{"workId": linkID}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeConflict)
	if got := queryCount(t, `SELECT count(*) FROM works WHERE id = $1 AND is_deleted IS NOT TRUE`, linkID); got != 1 {
		t.Fatalf("referenced work deleted: rows = %d", got)
	}
	execSQL(t, `DELETE FROM agent_deliveries WHERE id = '99999999-9999-4999-8999-999999999999'::uuid`)

	// Delete the link work and verify a follow-up update reports NotFound.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "deleteWork",
		Arguments:  mustJSONArgs(t, map[string]any{"workId": linkID}),
		Scope:      scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM works WHERE id = $1 AND is_deleted IS TRUE`, linkID); got != 1 {
		t.Fatalf("deleted link rows = %d, want 1", got)
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.WorkIdentifier,
		Action:     "updateWork",
		Arguments:  mustJSONArgs(t, map[string]any{"workId": linkID, "title": "Gone"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
}

func TestProjectToolRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "viewer")
	seedUser(t, aliceID)
	seedUser(t, bobID)
	seedSecondBatchProject(t, "prj_tools_one", aliceID, ptrString(wsOne), "public")
	seedSecondBatchTopic(t, "tpc_project", aliceID, ptrString(wsOne), "prj_tools_one")
	const workspaceDevice = "11111111-1111-4111-8111-111111111111"
	const personalDevice = "22222222-2222-4222-8222-222222222222"
	seedDevices(t, workspaceDevice, "dev_ws_one", aliceID, ptrString(wsOne))
	seedDevices(t, personalDevice, "dev_personal_one", aliceID, nil)

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		ProjectID:   "prj_tools_one",
		TopicID:     "tpc_project",
		Permissions: []string{tools.PermissionProjectRead, tools.PermissionProjectWrite},
	}

	listResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "listRunners",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	listOutput := decodeOutput(t, listResult.Output)
	if runners, _ := listOutput["runners"].([]any); len(runners) != 1 {
		t.Fatalf("initial runners = %v, want sandbox only", listOutput["runners"])
	}
	if devices, _ := listOutput["devices"].([]any); len(devices) != 2 {
		t.Fatalf("selectable devices = %d, want 2", len(devices))
	}

	envResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "getEnvironment",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	if env, _ := decodeOutput(t, envResult.Output)["environment"].(map[string]any); len(env) == 0 {
		t.Fatalf("getEnvironment returned empty environment")
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "updateEnvironment",
		Arguments: mustJSONArgs(t, map[string]any{
			"addRepositories": []map[string]any{
				{"url": "https://github.com/acme/repo", "ref": "main"},
			},
			"setupCommand": "npm install",
			"notes":        "Run the tests",
		}),
		Scope:    scope,
		Approved: true,
	})
	if got := queryCount(t, `
		SELECT count(*) FROM environments
		WHERE project_id = $1
			AND configuration->'sources'->0->>'url' = 'https://github.com/acme/repo'`,
		"prj_tools_one"); got != 1 {
		t.Fatalf("environment repository rows = %d, want 1", got)
	}

	addResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "addRunner",
		Arguments: mustJSONArgs(t, map[string]any{
			"deviceId": workspaceDevice,
			"path":     "/work/repo",
		}),
		Scope:    scope,
		Approved: true,
	})
	runnerID, _ := decodeOutput(t, addResult.Output)["runner"].(map[string]any)["id"].(string)
	if runnerID == "" {
		t.Fatal("addRunner returned no runner id")
	}
	if got := queryCount(t, `SELECT count(*) FROM project_working_directories WHERE project_id = $1 AND device_id = $2::uuid`,
		"prj_tools_one", workspaceDevice); got != 1 {
		t.Fatalf("project working directories = %d, want 1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "reorderRunners",
		Arguments:  mustJSONArgs(t, map[string]any{"runnerIds": []string{runnerID, "sandbox"}}),
		Scope:      scope,
		Approved:   true,
	})

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "switchRunner",
		Arguments:  mustJSONArgs(t, map[string]any{"runnerId": runnerID}),
		Scope:      scope,
		Approved:   true,
	})
	var pending string
	if err := pgtest.DB.QueryRowContext(context.Background(),
		`SELECT metadata->>'pendingProjectWorkingDirectoryId' FROM topics WHERE id = 'tpc_project'`,
	).Scan(&pending); err != nil {
		t.Fatalf("query topic pending working directory: %v", err)
	}
	if pending != runnerID {
		t.Fatalf("pendingProjectWorkingDirectoryId = %q, want %q", pending, runnerID)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "switchToPersonalDevice",
		Arguments: mustJSONArgs(t, map[string]any{
			"deviceId": personalDevice,
			"path":     "/personal/repo",
		}),
		Scope:    scope,
		Approved: true,
	})
	if got := queryCount(t, `
		SELECT count(*) FROM topics
		WHERE id = 'tpc_project'
			AND metadata->'pendingPersonalDeviceMove'->>'deviceId' = $1
			AND metadata->'pendingPersonalDeviceMove'->>'path' = '/personal/repo'`,
		personalDevice); got != 1 {
		t.Fatalf("pending personal device metadata rows = %d, want 1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "removeRunner",
		Arguments:  mustJSONArgs(t, map[string]any{"runnerId": runnerID}),
		Scope:      scope,
		Approved:   true,
	})
	if got := queryCount(t, `SELECT count(*) FROM project_working_directories WHERE project_id = $1`, "prj_tools_one"); got != 0 {
		t.Fatalf("remaining project working directories = %d, want 0", got)
	}

	// Viewers cannot mutate the project even with the declared scope permission.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "updateEnvironment",
		Arguments: mustJSONArgs(t, map[string]any{
			"notes": "viewer edit",
		}),
		Scope: tools.Scope{
			UserID:      bobID,
			WorkspaceID: wsOne,
			ProjectID:   "prj_tools_one",
			Permissions: []string{tools.PermissionProjectRead, tools.PermissionProjectWrite},
		},
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)

	// Unknown project reports NotFound.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "listRunners",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope: tools.Scope{
			UserID:      aliceID,
			WorkspaceID: wsOne,
			ProjectID:   "prj_missing",
			Permissions: []string{tools.PermissionProjectRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	// Non-absolute runner paths are rejected by the tool schema/executor.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.ProjectIdentifier,
		Action:     "addRunner",
		Arguments: mustJSONArgs(t, map[string]any{
			"deviceId": workspaceDevice,
			"path":     "relative/path",
		}),
		Scope:    scope,
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)
}
