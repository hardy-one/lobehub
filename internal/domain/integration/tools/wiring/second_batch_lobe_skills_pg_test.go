package wiring_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func TestLobeAgentToolRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedUser(t, aliceID)
	seedAgent(t, "agt_lobe", aliceID, ptrString(wsOne), "public")
	seedSecondBatchTopic(t, "tpc_lobe", aliceID, ptrString(wsOne), "")
	seedSecondBatchTopic(t, "tpc_lobe_empty", aliceID, ptrString(wsOne), "")

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     "agt_lobe",
		TopicID:     "tpc_lobe",
		Permissions: []string{tools.PermissionLobeAgentRead, tools.PermissionLobeAgentWrite},
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "createTodos",
		Arguments:  mustJSONArgs(t, map[string]any{"adds": []string{}}),
		Scope:      scope,
		Approved:   true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "createPlan",
		Arguments: mustJSONArgs(t, map[string]any{
			"goal":        "Ship feature",
			"description": "Plan description",
			"context":     "Step 1\nStep 2",
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInterventionRequired)

	planResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "createPlan",
		Arguments: mustJSONArgs(t, map[string]any{
			"goal":        "Ship feature",
			"description": "Plan description",
			"context":     "Step 1\nStep 2",
		}),
		Scope:    scope,
		Approved: true,
	})
	planID, _ := decodeOutput(t, planResult.Output)["id"].(string)
	if planID == "" {
		t.Fatalf("createPlan output = %v", planResult.Output)
	}
	if got := queryCount(t, `SELECT count(*) FROM documents WHERE id = $1 AND file_type = 'agent/plan' AND source = 'lobe-agent:tpc_lobe'`, planID); got != 1 {
		t.Fatalf("plan document rows = %d, want 1", got)
	}
	if got := queryCount(t, `SELECT count(*) FROM topic_documents WHERE document_id = $1 AND topic_id = 'tpc_lobe'`, planID); got != 1 {
		t.Fatalf("topic document association rows = %d, want 1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "updatePlan",
		Arguments: mustJSONArgs(t, map[string]any{
			"planId":      planID,
			"description": "Updated description",
			"context":     "Step 1 updated",
			"completed":   true,
		}),
		Scope: scope,
	})
	if got := queryCount(t, `
		SELECT count(*) FROM documents
		WHERE id = $1
			AND description = 'Updated description'
			AND content = 'Step 1 updated'
			AND metadata->>'completed' = 'true'`, planID); got != 1 {
		t.Fatalf("updated plan rows = %d, want 1", got)
	}

	todosResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "createTodos",
		Arguments:  mustJSONArgs(t, map[string]any{"adds": []string{"Task A", "Task B"}}),
		Scope:      scope,
		Approved:   true,
	})
	todos, _ := decodeOutput(t, todosResult.Output)["todos"].(map[string]any)
	if items, _ := todos["items"].([]any); len(items) != 2 {
		t.Fatalf("createTodos items = %v, want 2", todos["items"])
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "updateTodos",
		Arguments: mustJSONArgs(t, map[string]any{
			"operations": []map[string]any{
				{"type": "complete", "index": 0},
				{"type": "add", "text": "Task C"},
				{"type": "update", "index": 1, "newText": "Task B2", "status": "processing"},
			},
		}),
		Scope: scope,
	})
	if got := queryCount(t, `
		SELECT jsonb_array_length(metadata->'todos'->'items')
		FROM documents WHERE id = $1`, planID); got != 3 {
		t.Fatalf("todo items after update = %d, want 3", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "clearTodos",
		Arguments:  mustJSONArgs(t, map[string]any{"mode": "completed"}),
		Scope:      scope,
		Approved:   true,
	})
	if got := queryCount(t, `SELECT jsonb_array_length(metadata->'todos'->'items') FROM documents WHERE id = $1`, planID); got != 2 {
		t.Fatalf("todo items after clearing completed = %d, want 2", got)
	}
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "clearTodos",
		Arguments:  mustJSONArgs(t, map[string]any{"mode": "all"}),
		Scope:      scope,
		Approved:   true,
	})
	if got := queryCount(t, `SELECT jsonb_array_length(metadata->'todos'->'items') FROM documents WHERE id = $1`, planID); got != 0 {
		t.Fatalf("todo items after clearing all = %d, want 0", got)
	}

	// Runtime-dependent actions fail closed instead of faking outcomes.
	for _, call := range []tools.Call{
		{
			Identifier: tools.LobeAgentIdentifier,
			Action:     "analyzeMedia",
			Arguments:  mustJSONArgs(t, map[string]any{"question": "What?", "urls": []string{"https://example.com/a.png"}}),
			Scope:      scope,
		},
		{
			Identifier: tools.LobeAgentIdentifier,
			Action:     "callSubAgent",
			Arguments:  mustJSONArgs(t, map[string]any{"description": "Sub", "instruction": "Do the work"}),
			Scope:      scope,
		},
		{
			Identifier: tools.LobeAgentIdentifier,
			Action:     "cancelSubAgent",
			Arguments:  mustJSONArgs(t, map[string]any{"subAgentId": "sub_1"}),
			Scope:      scope,
		},
		{
			Identifier: tools.LobeAgentIdentifier,
			Action:     "vent",
			Arguments: mustJSONArgs(t, map[string]any{
				"category": "platform_bug",
				"severity": "high",
				"summary":  "Something broke",
				"details":  "Details",
			}),
			Scope: scope,
		},
	} {
		_, callErr := registry.Execute(context.Background(), call)
		requireToolErrorCode(t, callErr, tools.ErrorCodeUnavailable)
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "askUserQuestion",
		Arguments: mustJSONArgs(t, map[string]any{
			"questions": []map[string]any{{
				"header":      "Header",
				"question":    "Question?",
				"multiSelect": false,
				"options": []map[string]any{
					{"label": "A", "description": "Option A"},
					{"label": "B", "description": "Option B"},
				},
			}},
		}),
		Scope:    scope,
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	// Plan creation requires the current topic; todos require an existing plan.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "createPlan",
		Arguments:  mustJSONArgs(t, map[string]any{"goal": "G", "description": "D", "context": "C"}),
		Scope: tools.Scope{
			UserID:      aliceID,
			WorkspaceID: wsOne,
			AgentID:     "agt_lobe",
			Permissions: scope.Permissions,
		},
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "createTodos",
		Arguments:  mustJSONArgs(t, map[string]any{"adds": []string{"No plan"}}),
		Scope: tools.Scope{
			UserID:      aliceID,
			WorkspaceID: wsOne,
			AgentID:     "agt_lobe",
			TopicID:     "tpc_lobe_empty",
			Permissions: scope.Permissions,
		},
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
}

func TestSkillsToolsRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "viewer")
	seedUser(t, aliceID)
	seedUser(t, bobID)
	seedAgent(t, "agt_skills", aliceID, ptrString(wsOne), "public")

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     "agt_skills",
		Permissions: []string{
			tools.PermissionSkillsRead,
			tools.PermissionSkillsWrite,
			tools.PermissionSkillsExecute,
		},
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "createSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":        "Bad Name",
			"description": "Invalid",
			"body":        "Body",
			"note":        "Note",
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	createResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "createSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":        "my-skill",
			"description": "Skill description",
			"body":        "# My Skill\n\nInstructions",
			"note":        "Initial version",
			"files": []map[string]any{
				{"path": "guide.md", "content": "Guide content"},
			},
		}),
		Scope: scope,
	})
	skillID, _ := decodeOutput(t, createResult.Output)["id"].(string)
	if skillID == "" {
		t.Fatalf("createSkill output = %v", createResult.Output)
	}
	if got := queryCount(t, `SELECT count(*) FROM agent_skills WHERE id = $1 AND owner_agent_id = 'agt_skills' AND latest_version = 1`, skillID); got != 1 {
		t.Fatalf("created skill rows = %d, want 1", got)
	}

	listResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "listSkills",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	if skills, _ := decodeOutput(t, listResult.Output)["skills"].([]any); len(skills) != 1 {
		t.Fatalf("listSkills = %v, want 1", skills)
	}

	detailResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "getSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"id": skillID}),
		Scope:      scope,
	})
	detailOutput := decodeOutput(t, detailResult.Output)
	if detailOutput["name"] != "my-skill" || !strings.Contains(detailResult.Content, "My Skill") {
		t.Fatalf("getSkill output = %v content=%q", detailOutput, detailResult.Content)
	}

	refResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "readReference",
		Arguments:  mustJSONArgs(t, map[string]any{"id": skillID, "path": "guide.md"}),
		Scope:      scope,
	})
	if refResult.Content != "Guide content" {
		t.Fatalf("readReference content = %q, want Guide content", refResult.Content)
	}
	if refOutput := decodeOutput(t, refResult.Output); refOutput["fileType"] != "text/markdown" {
		t.Fatalf("readReference fileType = %v", refOutput["fileType"])
	}

	activateResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "activateSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"name": "my-skill"}),
		Scope:      scope,
	})
	if !strings.Contains(activateResult.Content, "My Skill") {
		t.Fatalf("activateSkill content = %q", activateResult.Content)
	}

	updateResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "updateSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"id":          skillID,
			"body":        "# My Skill v2\n\nUpdated",
			"description": "Updated description",
			"changeType":  "correct",
			"note":        "Second version",
		}),
		Scope: scope,
	})
	if version, _ := decodeOutput(t, updateResult.Output)["version"].(float64); int(version) != 2 {
		t.Fatalf("updateSkill version = %v, want 2", version)
	}
	if got := queryCount(t, `SELECT count(*) FROM agent_skills WHERE id = $1 AND latest_version = 2`, skillID); got != 1 {
		t.Fatalf("skill latest_version rows = %d, want 1", got)
	}

	// Command execution and exports are deferred to an injected sandbox runner.
	for _, call := range []tools.Call{
		{
			Identifier: tools.SkillsIdentifier,
			Action:     "runCommand",
			Arguments:  mustJSONArgs(t, map[string]any{"command": "ls"}),
			Scope:      scope,
			Approved:   true,
		},
		{
			Identifier: tools.SkillsIdentifier,
			Action:     "execScript",
			Arguments:  mustJSONArgs(t, map[string]any{"description": "Script", "command": "./run.sh"}),
			Scope:      scope,
			Approved:   true,
		},
		{
			Identifier: tools.SkillsIdentifier,
			Action:     "getCommandOutput",
			Arguments:  mustJSONArgs(t, map[string]any{"shell_id": "shell_1"}),
			Scope:      scope,
		},
		{
			Identifier: tools.SkillsIdentifier,
			Action:     "exportFile",
			Arguments:  mustJSONArgs(t, map[string]any{"path": "/tmp/a.txt", "filename": "a.txt"}),
			Scope:      scope,
		},
	} {
		_, callErr := registry.Execute(context.Background(), call)
		requireToolErrorCode(t, callErr, tools.ErrorCodeUnavailable)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "getSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"id": "skl_missing"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillsIdentifier,
		Action:     "createSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":        "viewer-skill",
			"description": "Blocked",
			"body":        "Body",
			"note":        "Note",
		}),
		Scope: tools.Scope{
			UserID:      bobID,
			WorkspaceID: wsOne,
			AgentID:     "agt_skills",
			Permissions: scope.Permissions,
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
}

func TestSkillStoreAndMaintainerRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedUser(t, aliceID)
	seedAgent(t, "agt_maintainer", aliceID, ptrString(wsOne), "public")

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	storeScope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		Permissions: []string{tools.PermissionSkillStoreRead, tools.PermissionSkillStoreWrite},
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "importSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"type": "url", "url": "not-a-url"}),
		Scope:      storeScope,
		Approved:   true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "searchSkill",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      storeScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "importFromMarket",
		Arguments:  mustJSONArgs(t, map[string]any{"identifier": "remote-skill"}),
		Scope:      storeScope,
		Approved:   true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "importSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"type": "url", "url": "https://example.com/skill.zip"}),
		Scope:      storeScope,
		Approved:   true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "searchSkill",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      tools.Scope{Permissions: storeScope.Permissions},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnauthenticated)

	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     "agt_maintainer",
		Permissions: []string{
			tools.PermissionSkillMaintainerRead,
			tools.PermissionSkillMaintainerWrite,
			tools.PermissionAgentDocumentsWrite,
		},
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillMaintainerIdentifier,
		Action:     "createSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":         "Bad Name",
			"title":        "Bad",
			"description":  "Bad",
			"bodyMarkdown": "## Self-update",
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	createResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillMaintainerIdentifier,
		Action:     "createSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":         "maint-skill",
			"title":        "Maint Skill",
			"description":  "Maintainer managed skill",
			"bodyMarkdown": "# Maint Skill\n\n## Self-update\nUpdate this skill.",
		}),
		Scope: scope,
	})
	skillMap, _ := decodeOutput(t, createResult.Output)["skill"].(map[string]any)
	skillID, _ := skillMap["id"].(string)
	if skillID == "" {
		t.Fatalf("skill-maintainer createSkill output = %v", createResult.Output)
	}

	listResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillMaintainerIdentifier,
		Action:     "listSkills",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	if skills, _ := decodeOutput(t, listResult.Output)["skills"].([]any); len(skills) != 1 {
		t.Fatalf("skill-maintainer listSkills = %v, want 1", skills)
	}

	getResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillMaintainerIdentifier,
		Action:     "getSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"name": "maint-skill", "includeContent": true}),
		Scope:      scope,
	})
	if got, _ := decodeOutput(t, getResult.Output)["skill"].(map[string]any)["name"].(string); got != "maint-skill" {
		t.Fatalf("getSkill name = %q, want maint-skill", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillMaintainerIdentifier,
		Action:     "replaceSkillIndex",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":         "maint-skill",
			"bodyMarkdown": "# Maint Skill v2\n\n## Self-update\nUpdated.",
			"description":  "Updated description",
			"reason":       "Refresh the index",
		}),
		Scope: scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agent_skills WHERE id = $1 AND latest_version = 2`, skillID); got != 1 {
		t.Fatalf("skill-maintainer replaced version rows = %d, want 1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillMaintainerIdentifier,
		Action:     "renameSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":     "maint-skill",
			"newName":  "maint-skill-v2",
			"newTitle": "Maint Skill v2",
		}),
		Scope: scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agent_skills WHERE id = $1 AND name = 'maint-skill-v2'`, skillID); got != 1 {
		t.Fatalf("renamed skill rows = %d, want 1", got)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.SkillMaintainerIdentifier,
		Action:     "getSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"name": "missing-skill"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	// Converting a source agent document into a skill marks and trashes it.
	docScope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     "agt_maintainer",
		Permissions: []string{tools.PermissionAgentDocumentsWrite, tools.PermissionSkillMaintainerWrite},
	}
	createDocResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createDocument",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":   "Source Doc",
			"content": "Source content",
		}),
		Scope: docScope,
	})
	sourceDocID, _ := decodeOutput(t, createDocResult.Output)["agentDocumentId"].(string)
	if sourceDocID == "" {
		t.Fatal("createDocument returned no agentDocumentId")
	}
	convertResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillMaintainerIdentifier,
		Action:     "createSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":                  "converted-skill",
			"title":                 "Converted Skill",
			"description":           "Converted from document",
			"bodyMarkdown":          "# Converted\n\nBody without self-update",
			"sourceAgentDocumentId": sourceDocID,
		}),
		Scope: scope,
	})
	convertedSkill, _ := decodeOutput(t, convertResult.Output)["skill"].(map[string]any)
	convertedSkillID, _ := convertedSkill["id"].(string)
	if convertedSkillID == "" {
		t.Fatalf("converted skill output = %v", convertResult.Output)
	}
	if got := queryCount(t, `
		SELECT count(*) FROM agent_documents ad
		JOIN documents d ON d.id = ad.document_id
		WHERE ad.id = $1::uuid
			AND ad.deleted_at IS NOT NULL
			AND d.metadata->'agentSignal'->>'convertedToSkillId' = $2`,
		sourceDocID, convertedSkillID); got != 1 {
		t.Fatalf("converted source document rows = %d, want 1", got)
	}
}
