package wiring_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func seedChatGroupRow(t *testing.T, id, ownerID string, workspaceID *string, visibility string) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	execSQL(t, `INSERT INTO chat_groups (id, title, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5)`,
		id, "Group "+id, ownerID, nullableStringPtr(workspaceID), visibility)
}

func seedChatGroupMember(
	t *testing.T,
	groupID, agentID, ownerID string,
	workspaceID *string,
	role string,
	order int,
) {
	t.Helper()
	execSQL(t, `INSERT INTO chat_groups_agents (
			chat_group_id, agent_id, user_id, enabled, "order", role, workspace_id
		) VALUES ($1, $2, $3, true, $4, $5, $6)`,
		groupID, agentID, ownerID, order, role, nullableStringPtr(workspaceID))
}

func TestGroupAgentBuilderToolRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "viewer")
	seedUser(t, aliceID)
	seedUser(t, bobID)
	seedProviderModel(t, "openai", "gpt-4.1", aliceID, ptrString(wsOne))
	seedInstalledPlugin(t, "plugin-group", aliceID, ptrString(wsOne))
	seedAgent(t, "agt_invite", aliceID, ptrString(wsOne), "public")

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		Permissions: []string{
			tools.PermissionGroupAgentBuilderRead,
			tools.PermissionGroupAgentBuilderWrite,
		},
	}

	// createGroup is intervention-gated.
	createGroupArgs := map[string]any{
		"title":       "Team",
		"description": "Group description",
		"prompt":      "Shared prompt",
		"supervisor": map[string]any{
			"title":       "Supervisor",
			"description": "Group supervisor",
			"systemRole":  "Run the group",
			"model":       "gpt-4.1",
			"provider":    "openai",
		},
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "createGroup",
		Arguments:  mustJSONArgs(t, createGroupArgs),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInterventionRequired)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "createGroup",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
		Approved:   true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	createResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "createGroup",
		Arguments:  mustJSONArgs(t, createGroupArgs),
		Scope:      scope,
		Approved:   true,
	})
	createOutput := decodeOutput(t, createResult.Output)
	groupID, _ := createOutput["groupId"].(string)
	supervisor, _ := createOutput["supervisor"].(map[string]any)
	supervisorID, _ := supervisor["id"].(string)
	if groupID == "" || supervisorID == "" {
		t.Fatalf("createGroup output = %v", createOutput)
	}
	if got := queryCount(t, `SELECT count(*) FROM chat_groups_agents WHERE chat_group_id = $1 AND role = 'supervisor'`, groupID); got != 1 {
		t.Fatalf("supervisor membership rows = %d, want 1", got)
	}

	groupScope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		GroupID:     groupID,
		Permissions: scope.Permissions,
	}

	infoResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "getAgentInfo",
		Arguments:  mustJSONArgs(t, map[string]any{"groupId": groupID, "agentId": supervisorID}),
		Scope:      groupScope,
	})
	infoOutput := decodeOutput(t, infoResult.Output)
	if infoOutput["role"] != "supervisor" || infoOutput["title"] != "Supervisor" {
		t.Fatalf("getAgentInfo output = %v", infoOutput)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "searchAgent",
		Arguments:  mustJSONArgs(t, map[string]any{"query": "Supervisor", "limit": 10}),
		Scope:      groupScope,
	})

	createAgentResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "createAgent",
		Arguments: mustJSONArgs(t, map[string]any{
			"groupId":     groupID,
			"title":       "Member One",
			"systemRole":  "Help with tasks",
			"description": "First member",
			"tools":       []string{"plugin-group"},
		}),
		Scope:    groupScope,
		Approved: true,
	})
	if agentID, _ := decodeOutput(t, createAgentResult.Output)["id"].(string); agentID == "" {
		t.Fatal("group createAgent returned no id")
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "batchCreateAgents",
		Arguments: mustJSONArgs(t, map[string]any{
			"groupId": groupID,
			"agents": []map[string]any{
				{"avatar": "🤖", "title": "Member Two", "systemRole": "Role two", "description": "Second"},
				{"avatar": "🤖", "title": "Member Three", "systemRole": "Role three", "description": "Third"},
			},
		}),
		Scope:    groupScope,
		Approved: true,
	})
	if got := queryCount(t, `SELECT count(*) FROM chat_groups_agents WHERE chat_group_id = $1`, groupID); got != 4 {
		t.Fatalf("group members after batch = %d, want 4", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "inviteAgent",
		Arguments:  mustJSONArgs(t, map[string]any{"groupId": groupID, "agentId": "agt_invite"}),
		Scope:      groupScope,
	})
	if got := queryCount(t, `SELECT count(*) FROM chat_groups_agents WHERE chat_group_id = $1 AND agent_id = 'agt_invite'`, groupID); got != 1 {
		t.Fatalf("invited member rows = %d, want 1", got)
	}
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "removeAgent",
		Arguments:  mustJSONArgs(t, map[string]any{"groupId": groupID, "agentId": "agt_invite"}),
		Scope:      groupScope,
	})
	if got := queryCount(t, `SELECT count(*) FROM chat_groups_agents WHERE chat_group_id = $1 AND agent_id = 'agt_invite'`, groupID); got != 0 {
		t.Fatalf("removed member rows = %d, want 0", got)
	}

	modelsResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "getAvailableModels",
		Arguments:  mustJSONArgs(t, map[string]any{"providerId": "openai"}),
		Scope:      groupScope,
	})
	if providers, _ := decodeOutput(t, modelsResult.Output)["providers"].([]any); len(providers) != 1 {
		t.Fatalf("group models providers = %v, want 1", providers)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "installPlugin",
		Arguments:  mustJSONArgs(t, map[string]any{"identifier": "plugin-group", "source": "market"}),
		Scope:      groupScope,
		Approved:   true,
	})
	if got := queryCount(t, `SELECT count(*) FROM agents WHERE id = $1 AND plugins::text LIKE '%plugin-group%'`, supervisorID); got != 1 {
		t.Fatalf("supervisor plugin rows = %d, want 1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "updateConfig",
		Arguments: mustJSONArgs(t, map[string]any{
			"config": map[string]any{"model": "gpt-4.2", "systemRole": "Supervisor v2"},
			"meta":   map[string]any{"title": "Supervisor v2"},
		}),
		Scope: groupScope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agents WHERE id = $1 AND title = 'Supervisor v2' AND model = 'gpt-4.2'`, supervisorID); got != 1 {
		t.Fatalf("updated supervisor rows = %d, want 1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "updateAgentPrompt",
		Arguments: mustJSONArgs(t, map[string]any{
			"groupId": groupID,
			"agentId": supervisorID,
			"prompt":  "Prompt v2",
		}),
		Scope: groupScope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agents WHERE id = $1 AND system_role = 'Prompt v2'`, supervisorID); got != 1 {
		t.Fatalf("updated supervisor prompt rows = %d, want 1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "updateGroup",
		Arguments: mustJSONArgs(t, map[string]any{
			"groupId": groupID,
			"config":  map[string]any{"openingMessage": "New welcome"},
			"meta":    map[string]any{"title": "Team v2", "description": "Updated desc"},
		}),
		Scope: groupScope,
	})
	if got := queryCount(t, `SELECT count(*) FROM chat_groups WHERE id = $1 AND title = 'Team v2' AND config->>'openingMessage' = 'New welcome'`, groupID); got != 1 {
		t.Fatalf("updated group rows = %d, want 1", got)
	}
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "updateGroupPrompt",
		Arguments:  mustJSONArgs(t, map[string]any{"groupId": groupID, "prompt": "Shared v2", "streaming": true}),
		Scope:      groupScope,
	})
	if got := queryCount(t, `SELECT count(*) FROM chat_groups WHERE id = $1 AND content = 'Shared v2'`, groupID); got != 1 {
		t.Fatalf("updated group prompt rows = %d, want 1", got)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "searchMarketTools",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      groupScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	// Workspace viewers cannot edit a group.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "updateGroup",
		Arguments:  mustJSONArgs(t, map[string]any{"groupId": groupID, "meta": map[string]any{"title": "Viewer edit"}}),
		Scope: tools.Scope{
			UserID:      bobID,
			WorkspaceID: wsOne,
			Permissions: scope.Permissions,
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "getAgentInfo",
		Arguments:  mustJSONArgs(t, map[string]any{"groupId": "cg_missing", "agentId": supervisorID}),
		Scope:      groupScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
}

type fakeGroupRuntime struct {
	spoken     int
	broadcasts int
	tasks      int
	batchTasks int
}

func (f *fakeGroupRuntime) Speak(
	_ context.Context, scope tools.Scope, input tools.GroupSpeakInput,
) (tools.GroupOrchestrationReceipt, error) {
	f.spoken++
	return tools.GroupOrchestrationReceipt{AgentID: input.AgentID, Status: "pending"}, nil
}

func (f *fakeGroupRuntime) Broadcast(
	_ context.Context, _ tools.Scope, input tools.GroupBroadcastInput,
) (tools.GroupOrchestrationReceipt, error) {
	f.broadcasts++
	return tools.GroupOrchestrationReceipt{AgentIDs: input.AgentIDs, Status: "pending"}, nil
}

func (f *fakeGroupRuntime) ExecuteAgentTask(
	_ context.Context, _ tools.Scope, input tools.GroupExecuteTaskInput,
) (tools.GroupOrchestrationReceipt, error) {
	f.tasks++
	return tools.GroupOrchestrationReceipt{AgentID: input.AgentID, Status: "pending", TaskID: "tsk_one"}, nil
}

func (f *fakeGroupRuntime) ExecuteAgentTasks(
	_ context.Context, _ tools.Scope, input tools.GroupExecuteTasksInput,
) (tools.GroupOrchestrationReceipt, error) {
	f.batchTasks++
	return tools.GroupOrchestrationReceipt{Status: "pending"}, nil
}

func TestGroupManagementToolRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedUser(t, aliceID)
	seedAgent(t, "agt_gm_one", aliceID, ptrString(wsOne), "public")
	seedAgent(t, "agt_gm_two", aliceID, ptrString(wsOne), "public")
	seedAgent(t, "agt_gm_other", aliceID, ptrString(wsOne), "public")
	seedChatGroupRow(t, "cg_gm", aliceID, ptrString(wsOne), "public")
	seedChatGroupMember(t, "cg_gm", "agt_gm_one", aliceID, ptrString(wsOne), "assistant", 0)
	seedChatGroupMember(t, "cg_gm", "agt_gm_two", aliceID, ptrString(wsOne), "assistant", 1)

	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		GroupID:     "cg_gm",
		Permissions: []string{
			tools.PermissionGroupManagementOrch,
			tools.PermissionGroupManagementExec,
		},
	}

	registryNoRuntime, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	_, err = registryNoRuntime.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "speak",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	_, err = registryNoRuntime.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "speak",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": "agt_gm_one"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	_, err = registryNoRuntime.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "executeAgentTask",
		Arguments: mustJSONArgs(t, map[string]any{
			"agentId":     "agt_gm_one",
			"title":       "Task",
			"instruction": "Do it",
		}),
		Scope:    scope,
		Approved: true,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	fake := &fakeGroupRuntime{}
	registry, err := toolswiring.NewAllRegistry(
		pgtest.DB,
		toolswiring.WithGroupDispatchRuntime(fake),
	)
	if err != nil {
		t.Fatalf("NewAllRegistry with runtime: %v", err)
	}
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "speak",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": "agt_gm_one", "instruction": "Say hi"}),
		Scope:      scope,
	})
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "broadcast",
		Arguments:  mustJSONArgs(t, map[string]any{"agentIds": []string{"agt_gm_one", "agt_gm_two"}}),
		Scope:      scope,
	})
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "executeAgentTask",
		Arguments: mustJSONArgs(t, map[string]any{
			"agentId":     "agt_gm_one",
			"title":       "Task",
			"instruction": "Do it",
		}),
		Scope:    scope,
		Approved: true,
	})
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "executeAgentTasks",
		Arguments: mustJSONArgs(t, map[string]any{
			"tasks": []map[string]any{
				{"agentId": "agt_gm_one", "title": "T1", "instruction": "I1"},
				{"agentId": "agt_gm_two", "title": "T2", "instruction": "I2"},
			},
		}),
		Scope:    scope,
		Approved: true,
	})
	if fake.spoken != 1 || fake.broadcasts != 1 || fake.tasks != 1 || fake.batchTasks != 1 {
		t.Fatalf("fake runtime calls = %+v", fake)
	}

	// A group member must be on the roster.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "speak",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": "agt_gm_other"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "speak",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": "agt_gm_one"}),
		Scope: tools.Scope{
			UserID:      aliceID,
			WorkspaceID: wsOne,
			GroupID:     "cg_missing",
			Permissions: scope.Permissions,
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	// Vote persists a pending group-management signal with the validated
	// roster and options; members may be implicit (all enabled members).
	voteResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "vote",
		Arguments: mustJSONArgs(t, map[string]any{
			"question": "Ship?",
			"options": []map[string]any{
				{"id": "yes", "label": "Yes"},
				{"id": "no", "label": "No", "description": "Not yet"},
			},
			"requireReasoning": false,
		}),
		Scope: scope,
	})
	voteOutput := decodeOutput(t, voteResult.Output)
	voteID, _ := voteOutput["voteId"].(string)
	if voteID == "" || voteOutput["type"] != "vote" || voteOutput["status"] != "pending" {
		t.Fatalf("vote output = %v", voteOutput)
	}
	if got := queryCount(t, `SELECT count(*) FROM signals
		WHERE id = $1::uuid AND source = 'group-management' AND type = 'vote'
			AND status = 'pending' AND scope_key = 'group-management:vote:cg_gm'
			AND payload->>'question' = 'Ship?'
			AND jsonb_array_length(payload->'options') = 2
			AND payload->'voterAgentIds' ? 'agt_gm_one'
			AND payload->'voterAgentIds' ? 'agt_gm_two'
			AND payload->>'requireReasoning' = 'false'`, voteID); got != 1 {
		t.Fatalf("vote signal rows = %d, want 1", got)
	}
	// Explicit voters must be enabled group members.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupManagementIdentifier,
		Action:     "vote",
		Arguments: mustJSONArgs(t, map[string]any{
			"question":      "Ship?",
			"options":       []map[string]any{{"id": "yes", "label": "Yes"}},
			"voterAgentIds": []string{"agt_gm_other"},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
}

func TestAgentSignalToolsRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedUser(t, aliceID)
	seedAgent(t, "agt_signal", aliceID, ptrString(wsOne), "public")
	seedSecondBatchTopic(t, "tpc_signal", aliceID, ptrString(wsOne), "")

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     "agt_signal",
		OperationID: "op_signal_review",
		Permissions: []string{
			tools.PermissionAgentSignalRead,
			tools.PermissionAgentSignalWrite,
		},
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "getManagedSkill",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "listManagedSkills",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})

	body := "# Signal Skill\n\n## Self-update\nUpdate this skill when needed."
	createSkillResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "createSkillIfAbsent",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey": "skill-idem-1",
			"name":           "signal-skill",
			"title":          "Signal Skill",
			"description":    "Managed by Agent Signal",
			"bodyMarkdown":   body,
		}),
		Scope: scope,
	})
	createSkillOutput := decodeOutput(t, createSkillResult.Output)
	skillID, _ := createSkillOutput["resourceId"].(string)
	if skillID == "" || createSkillOutput["status"] != "created" {
		t.Fatalf("createSkillIfAbsent output = %v", createSkillOutput)
	}
	if got := queryCount(t, `SELECT count(*) FROM agent_skills WHERE id = $1 AND owner_agent_id = 'agt_signal' AND latest_version = 1`, skillID); got != 1 {
		t.Fatalf("created managed skill rows = %d, want 1", got)
	}

	secondCreate := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "createSkillIfAbsent",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey": "skill-idem-2",
			"name":           "signal-skill",
			"bodyMarkdown":   body,
		}),
		Scope: scope,
	})
	if got, _ := decodeOutput(t, secondCreate.Output)["status"].(string); got != "exists" {
		t.Fatalf("repeat createSkillIfAbsent status = %q, want exists", got)
	}
	if got := queryCount(t, `SELECT count(*) FROM agent_skills WHERE owner_agent_id = 'agt_signal' AND name = 'signal-skill'`); got != 1 {
		t.Fatalf("managed skill count after repeat = %d, want 1", got)
	}

	getSkillResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "getManagedSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"skillDocumentId": skillID}),
		Scope:      scope,
	})
	if got, _ := decodeOutput(t, getSkillResult.Output)["name"].(string); got != "signal-skill" {
		t.Fatalf("getManagedSkill name = %q, want signal-skill", got)
	}

	hash := sha256.Sum256([]byte(body))
	contentHash := "sha256:" + hex.EncodeToString(hash[:])
	replaceResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "replaceSkillContentCAS",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey":  "skill-cas-1",
			"skillDocumentId": skillID,
			"bodyMarkdown":    "# Signal Skill\n\n## Self-update\nUpdated body.",
			"summary":         "Refine the skill",
			"baseSnapshot":    map[string]any{"contentHash": contentHash, "version": 1},
		}),
		Scope: scope,
	})
	if got, _ := decodeOutput(t, replaceResult.Output)["status"].(string); got != "updated" {
		t.Fatalf("replaceSkillContentCAS status = %q, want updated", got)
	}
	if got := queryCount(t, `SELECT count(*) FROM agent_skills WHERE id = $1 AND latest_version = 2`, skillID); got != 1 {
		t.Fatalf("skill latest_version after CAS = %d, want 2", got)
	}

	staleResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "replaceSkillContentCAS",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey":  "skill-cas-2",
			"skillDocumentId": skillID,
			"bodyMarkdown":    "# Signal Skill\n\nStale.",
			"summary":         "Stale update",
			"baseSnapshot":    map[string]any{"contentHash": contentHash, "version": 1},
		}),
		Scope: scope,
	})
	if got, _ := decodeOutput(t, staleResult.Output)["status"].(string); got != "skipped_stale" {
		t.Fatalf("stale CAS status = %q, want skipped_stale", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "writeMemory",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey": "mem-idem-1",
			"content":        "User prefers concise replies",
			"summary":        "Concise replies",
			"evidenceRefs":   []map[string]any{{"id": "msg_1", "type": "message"}},
		}),
		Scope: scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM user_memories WHERE user_id = $1 AND memory_category = 'agent-signal'`, aliceID); got != 1 {
		t.Fatalf("agent-signal memory rows = %d, want 1", got)
	}

	// Self-review proposal lifecycle persists in public.briefs.
	createProposalResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "createSelfReviewProposal",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey": "prop-idem-1",
			"proposalKey":    "pk-1",
			"summary":        "Refine the skill",
			"actions": []map[string]any{{
				"actionType":   "refine_skill",
				"rationale":    "New evidence",
				"target":       map[string]any{"skillDocumentId": skillID},
				"evidenceRefs": []any{},
			}},
		}),
		Scope: scope,
	})
	proposalID, _ := decodeOutput(t, createProposalResult.Output)["proposalId"].(string)
	if proposalID == "" {
		t.Fatalf("createSelfReviewProposal output = %v", createProposalResult.Output)
	}
	if got := queryCount(t, `SELECT count(*) FROM briefs WHERE id = $1 AND trigger = 'agent-signal:nightly-review'`, proposalID); got != 1 {
		t.Fatalf("proposal brief rows = %d, want 1", got)
	}

	digestResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "listSelfReviewProposals",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	if active, _ := decodeOutput(t, digestResult.Output)["active"].([]any); len(active) != 1 {
		t.Fatalf("active proposals = %v, want 1", active)
	}

	readResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "readSelfReviewProposal",
		Arguments:  mustJSONArgs(t, map[string]any{"proposalId": proposalID}),
		Scope:      scope,
	})
	if got, _ := decodeOutput(t, readResult.Output)["proposalKey"].(string); got != "pk-1" {
		t.Fatalf("readSelfReviewProposal proposalKey = %q, want pk-1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "refreshSelfReviewProposal",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey": "prop-idem-2",
			"proposalId":     proposalID,
			"summary":        "Refreshed summary",
		}),
		Scope: scope,
	})
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "supersedeSelfReviewProposal",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey": "prop-idem-3",
			"proposalId":     proposalID,
			"supersededBy":   "pk-2",
		}),
		Scope: scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM briefs WHERE id = $1 AND metadata->'agentSignal'->'nightlySelfReview'->'selfReviewProposal'->>'status' = 'superseded'`, proposalID); got != 1 {
		t.Fatalf("superseded proposal rows = %d, want 1", got)
	}

	secondProposalResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "createSelfReviewProposal",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey": "prop-idem-4",
			"proposalKey":    "pk-2",
			"summary":        "Second proposal",
			"actions": []map[string]any{{
				"actionType":   "refine_prompt",
				"rationale":    "Better prompt",
				"target":       map[string]any{"agentId": "agt_signal"},
				"evidenceRefs": []any{},
			}},
		}),
		Scope: scope,
	})
	secondProposalID, _ := decodeOutput(t, secondProposalResult.Output)["proposalId"].(string)
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "closeSelfReviewProposal",
		Arguments: mustJSONArgs(t, map[string]any{
			"idempotencyKey": "prop-idem-5",
			"proposalId":     secondProposalID,
			"reason":         "No longer relevant",
		}),
		Scope: scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM briefs WHERE id = $1 AND metadata->'agentSignal'->'nightlySelfReview'->'selfReviewProposal'->>'status' = 'dismissed'`, secondProposalID); got != 1 {
		t.Fatalf("dismissed proposal rows = %d, want 1", got)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "getManagedSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"skillDocumentId": "skl_missing"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	// Review mode requires the operation marker.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentSignalReviewIdentifier,
		Action:     "listManagedSkills",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope: tools.Scope{
			UserID:      aliceID,
			WorkspaceID: wsOne,
			AgentID:     "agt_signal",
			Permissions: scope.Permissions,
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
}
