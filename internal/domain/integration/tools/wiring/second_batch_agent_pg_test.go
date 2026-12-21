package wiring_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func TestAgentBuilderAndManagementRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "viewer")
	seedUser(t, aliceID)
	seedUser(t, bobID)
	seedProviderModel(t, "openai", "gpt-4.1", aliceID, ptrString(wsOne))
	seedInstalledPlugin(t, "plugin-alpha", aliceID, ptrString(wsOne))

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	managementScope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		Permissions: []string{
			tools.PermissionAgentManagementRead,
			tools.PermissionAgentManagementWrite,
			tools.PermissionAgentManagementCall,
		},
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "createAgent",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      managementScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	createResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "createAgent",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":       "Assistant",
			"description": "First agent",
			"systemRole":  "Be helpful",
			"model":       "gpt-4.1",
			"provider":    "openai",
		}),
		Scope: managementScope,
	})
	agentID, _ := decodeOutput(t, createResult.Output)["id"].(string)
	if agentID == "" {
		t.Fatal("createAgent returned empty id")
	}

	builderScope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     agentID,
		Permissions: []string{
			tools.PermissionAgentBuilderRead,
			tools.PermissionAgentBuilderWrite,
		},
	}
	modelsResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentBuilderIdentifier,
		Action:     "getAvailableModels",
		Arguments:  mustJSONArgs(t, map[string]any{"providerId": "openai"}),
		Scope:      builderScope,
	})
	providers, _ := decodeOutput(t, modelsResult.Output)["providers"].([]any)
	if len(providers) != 1 {
		t.Fatalf("providers = %v, want 1", providers)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentBuilderIdentifier,
		Action:     "updateConfig",
		Arguments: mustJSONArgs(t, map[string]any{
			"config": map[string]any{
				"model":          "gpt-4.2",
				"provider":       "openai",
				"systemRole":     "New prompt",
				"openingMessage": "Hi",
			},
			"meta": map[string]any{
				"title":       "Renamed Assistant",
				"description": "Second description",
				"tags":        []string{"tag-a"},
			},
			"togglePlugin": map[string]any{
				"pluginId": "plugin-alpha",
				"enabled":  true,
			},
		}),
		Scope: builderScope,
	})
	var title, model, plugins string
	if err := pgtest.DB.QueryRowContext(context.Background(), `
		SELECT title, model, COALESCE(plugins::text, '')
		FROM agents WHERE id = $1`, agentID,
	).Scan(&title, &model, &plugins); err != nil {
		t.Fatalf("query updated agent: %v", err)
	}
	if title != "Renamed Assistant" || model != "gpt-4.2" || !strings.Contains(plugins, "plugin-alpha") {
		t.Fatalf("updated agent title=%q model=%q plugins=%s", title, model, plugins)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentBuilderIdentifier,
		Action:     "updatePrompt",
		Arguments:  mustJSONArgs(t, map[string]any{"prompt": "You are concise."}),
		Scope:      builderScope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agents WHERE id = $1 AND system_role = 'You are concise.'`, agentID); got != 1 {
		t.Fatalf("updated system_role rows = %d, want 1", got)
	}

	detailResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "getAgentDetail",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": agentID}),
		Scope:      managementScope,
	})
	if got, _ := decodeOutput(t, detailResult.Output)["title"].(string); got != "Renamed Assistant" {
		t.Fatalf("getAgentDetail title = %q, want Renamed Assistant", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "updateAgent",
		Arguments: mustJSONArgs(t, map[string]any{
			"agentId": agentID,
			"config":  map[string]any{"model": "gpt-4.3"},
			"meta":    map[string]any{"title": "Updated Assistant"},
		}),
		Scope: managementScope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agents WHERE id = $1 AND title = 'Updated Assistant' AND model = 'gpt-4.3'`, agentID); got != 1 {
		t.Fatalf("updateAgent rows = %d, want 1", got)
	}

	searchResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "searchAgent",
		Arguments: mustJSONArgs(t, map[string]any{
			"keyword": "Updated",
			"source":  "user",
			"limit":   10,
			"offset":  0,
		}),
		Scope: managementScope,
	})
	if agents, _ := decodeOutput(t, searchResult.Output)["agents"].([]any); len(agents) != 1 {
		t.Fatalf("searchAgent agents = %v, want 1", agents)
	}

	duplicateResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "duplicateAgent",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": agentID, "newTitle": "Copy"}),
		Scope:      managementScope,
	})
	if duplicateID, _ := decodeOutput(t, duplicateResult.Output)["id"].(string); duplicateID == "" {
		t.Fatal("duplicateAgent returned empty id")
	}

	installResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "installPlugin",
		Arguments: mustJSONArgs(t, map[string]any{
			"agentId":    agentID,
			"identifier": "plugin-beta",
			"source":     "official",
		}),
		Scope:    managementScope,
		Approved: true,
	})
	if install, _ := decodeOutput(t, installResult.Output)["install"].(map[string]any); install["installed"] != true {
		t.Fatalf("installPlugin output = %v, want installed", install)
	}
	if got := queryCount(t, `SELECT count(*) FROM user_installed_plugins WHERE identifier = 'plugin-beta' AND user_id = $1`, aliceID); got != 1 {
		t.Fatalf("installed plugin rows = %d, want 1", got)
	}
	if got := queryCount(t, `SELECT count(*) FROM agents WHERE id = $1 AND plugins::text LIKE '%plugin-beta%'`, agentID); got != 1 {
		t.Fatalf("agent plugin rows = %d, want 1", got)
	}

	// External marketplace and AgentRuntime actions fail closed as unavailable.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentBuilderIdentifier,
		Action:     "searchMarketTools",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      builderScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "searchMarketTools",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      managementScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "callAgent",
		Arguments: mustJSONArgs(t, map[string]any{
			"agentId":     agentID,
			"instruction": "Do something",
		}),
		Scope: tools.Scope{
			UserID:      aliceID,
			WorkspaceID: wsOne,
			AgentID:     agentID,
			Permissions: []string{tools.PermissionAgentManagementCall},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	// Workspace viewers cannot create agents.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "createAgent",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Blocked"}),
		Scope: tools.Scope{
			UserID:      bobID,
			WorkspaceID: wsOne,
			Permissions: []string{tools.PermissionAgentManagementWrite},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "getAgentDetail",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": "agt_missing"}),
		Scope:      managementScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	// Deleting an agent is intervention-gated; approve it explicitly.
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "deleteAgent",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": agentID}),
		Scope:      managementScope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInterventionRequired)

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "deleteAgent",
		Arguments:  mustJSONArgs(t, map[string]any{"agentId": agentID}),
		Scope:      managementScope,
		Approved:   true,
	})
	if got := queryCount(t, `SELECT count(*) FROM agents WHERE id = $1 AND is_deleted IS TRUE`, agentID); got != 1 {
		t.Fatalf("deleted agent rows = %d, want 1", got)
	}
}

func TestAgentDocumentsToolRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "viewer")
	seedUser(t, aliceID)
	seedUser(t, bobID)
	seedAgent(t, "agt_docs_owner", aliceID, ptrString(wsOne), "public")
	seedSecondBatchTopic(t, "tpc_docs_topic", aliceID, ptrString(wsOne), "")

	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		AgentID:     "agt_docs_owner",
		TopicID:     "tpc_docs_topic",
		Permissions: []string{
			tools.PermissionAgentDocumentsRead,
			tools.PermissionAgentDocumentsWrite,
		},
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Missing content"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	createResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createDocument",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":   "Notes",
			"content": "# Hello\nbody",
		}),
		Scope: scope,
	})
	documentID, _ := decodeOutput(t, createResult.Output)["agentDocumentId"].(string)
	if documentID == "" {
		t.Fatal("createDocument returned empty agentDocumentId")
	}
	if got := queryCount(t, `SELECT count(*) FROM agent_documents WHERE id = $1::uuid`, documentID); got != 1 {
		t.Fatalf("agent_documents rows = %d, want 1", got)
	}

	listResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "listDocuments",
		Arguments:  mustJSONArgs(t, map[string]any{"limit": 10, "offset": 0}),
		Scope:      scope,
	})
	if docs, _ := decodeOutput(t, listResult.Output)["documents"].([]any); len(docs) != 1 {
		t.Fatalf("listDocuments = %v, want 1", docs)
	}

	readResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "readDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": documentID, "format": "markdown"}),
		Scope:      scope,
	})
	if !strings.Contains(readResult.Content, "# Hello") {
		t.Fatalf("readDocument content = %q", readResult.Content)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "replaceDocumentContent",
		Arguments:  mustJSONArgs(t, map[string]any{"id": documentID, "content": "Updated body"}),
		Scope:      scope,
	})
	readResult = executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "readDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": documentID}),
		Scope:      scope,
	})
	if !strings.Contains(readResult.Content, "Updated body") {
		t.Fatalf("replaceDocumentContent not reflected: %q", readResult.Content)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "renameDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": documentID, "newTitle": "Renamed Notes"}),
		Scope:      scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM documents WHERE title = 'Renamed Notes'`); got != 1 {
		t.Fatalf("renamed document rows = %d, want 1", got)
	}

	folderResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createFolder",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Projects"}),
		Scope:      scope,
	})
	folderDocumentID, _ := decodeOutput(t, folderResult.Output)["documentId"].(string)
	if folderDocumentID == "" {
		t.Fatal("createFolder returned empty documentId")
	}
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createFolder",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Projects"}),
		Scope:      scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM documents WHERE file_type = 'custom/folder' AND title = 'Projects'`); got != 1 {
		t.Fatalf("folder documents = %d, want 1", got)
	}

	copyResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "copyDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": documentID, "newTitle": "Notes Copy"}),
		Scope:      scope,
	})
	copyID, _ := decodeOutput(t, copyResult.Output)["agentDocumentId"].(string)
	if copyID == "" {
		t.Fatal("copyDocument returned empty id")
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "moveDocuments",
		Arguments:  mustJSONArgs(t, map[string]any{"ids": []string{copyID}, "parentId": folderDocumentID}),
		Scope:      scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agent_documents ad JOIN documents d ON d.id = ad.document_id WHERE ad.id = $1::uuid AND d.parent_id = $2`, copyID, folderDocumentID); got != 1 {
		t.Fatalf("moved document rows = %d, want 1", got)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "updateLoadRule",
		Arguments:  mustJSONArgs(t, map[string]any{"id": documentID, "rule": map[string]any{"maxTokens": 1000, "priority": 2}}),
		Scope:      scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agent_documents WHERE id = $1::uuid AND policy->'loadRule'->>'maxTokens' = '1000'`, documentID); got != 1 {
		t.Fatalf("load rule rows = %d, want 1", got)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "modifyNodes",
		Arguments: mustJSONArgs(t, map[string]any{
			"id":         documentID,
			"operations": []map[string]any{{"action": "remove", "id": "node-1"}},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeUnavailable)

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "removeDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": folderDocumentID, "withChildren": true}),
		Scope:      scope,
	})
	if got := queryCount(t, `SELECT count(*) FROM agent_documents WHERE deleted_at IS NOT NULL`); got != 2 {
		t.Fatalf("soft-deleted documents = %d, want 2 (folder + child)", got)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "readDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"id": "00000000-0000-0000-0000-000000000000"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createDocument",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Blocked", "content": "x"}),
		Scope: tools.Scope{
			UserID:      bobID,
			WorkspaceID: wsOne,
			AgentID:     "agt_docs_owner",
			Permissions: []string{tools.PermissionAgentDocumentsWrite},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)

	// currentTopic filtering runs in SQL before pagination: a newer
	// agent-scoped document must not consume the limit page.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createDocument",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Topic One", "content": "first", "scope": "currentTopic",
		}),
		Scope: scope,
	})
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createDocument",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Topic Two", "content": "second", "scope": "currentTopic",
		}),
		Scope: scope,
	})
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "createDocument",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Agent Only", "content": "agent", "scope": "agent",
		}),
		Scope: scope,
	})
	topicList := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "listDocuments",
		Arguments:  mustJSONArgs(t, map[string]any{"limit": 1, "scope": "currentTopic"}),
		Scope:      scope,
	})
	topicDocs, _ := decodeOutput(t, topicList.Output)["documents"].([]any)
	if len(topicDocs) != 1 || topicDocs[0].(map[string]any)["title"] != "Topic Two" {
		t.Fatalf("currentTopic listDocuments = %v, want Topic Two", topicDocs)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AgentDocumentsIdentifier,
		Action:     "listDocuments",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope: tools.Scope{
			UserID:      aliceID,
			WorkspaceID: wsOne,
			Permissions: []string{tools.PermissionAgentDocumentsRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
}
