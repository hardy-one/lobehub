package assembly_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/runtimebridge"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	integrationwiring "github.com/hardy-one/lobehub-native/internal/domain/integration/wiring"
	"github.com/hardy-one/lobehub-native/internal/edge/assembly"
)

type assemblyFakeInvoker struct {
	starts  int
	invokes int
}

func (f *assemblyFakeInvoker) Start(
	_ context.Context,
	request runtimebridge.InvokeRequest,
) (runtimebridge.InvokeReceipt, error) {
	f.starts++
	return runtimebridge.InvokeReceipt{
		OperationID: request.OperationID, TopicID: request.TopicID, Status: "running",
	}, nil
}

func (f *assemblyFakeInvoker) Invoke(
	_ context.Context,
	request runtimebridge.InvokeRequest,
) (runtimebridge.InvokeResult, error) {
	f.invokes++
	return runtimebridge.InvokeResult{
		OperationID: request.OperationID, TopicID: request.TopicID,
		Status: "completed", Content: "done",
	}, nil
}

func TestRuntimeWiresTier1RuntimePorts(t *testing.T) {
	ctx := context.Background()
	invoker := &assemblyFakeInvoker{}
	catalog, err := integrationwiring.NewLocalMarketCatalog(integrationwiring.LocalMarketCatalogConfig{
		Tools: []tools.MarketToolItem{
			{Identifier: "github", Name: "GitHub", Description: "GitHub tools", Tags: []string{"devtools"}},
		},
	})
	if err != nil {
		t.Fatalf("NewLocalMarketCatalog: %v", err)
	}
	runtime, _ := newTestRuntime(
		t,
		loadTestConfig(t, nil),
		assembly.WithAgentInvoker(invoker),
		assembly.WithMarketCatalog(catalog),
		assembly.WithLocalBlobDir(t.TempDir()),
	)
	if runtime.AgentInvoker() != invoker {
		t.Fatalf("Runtime.AgentInvoker() did not return the injected invoker")
	}
	registry := runtime.ToolRegistry()

	token := time.Now().UnixNano()
	userID := fmt.Sprintf("user_rt_%d", token)
	workspaceID := fmt.Sprintf("ws_rt_%d", token)
	agentID := fmt.Sprintf("agent_rt_%d", token)
	topicID := fmt.Sprintf("topic_rt_%d", token)
	if _, err := testDB.ExecContext(ctx, `INSERT INTO users (id) VALUES ($1)`, userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ($1, $1::text, 'Runtime Tools', $2)`, workspaceID, userID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO workspace_members (workspace_id, user_id, role)
		VALUES ($1, $2, 'owner')`, workspaceID, userID); err != nil {
		t.Fatalf("insert member: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO agents (id, slug, title, user_id, workspace_id, visibility, model, provider)
		VALUES ($1, $1::text, 'Runtime Agent', $2, $3, 'public', 'gpt-test', 'openai')`,
		agentID, userID, workspaceID); err != nil {
		t.Fatalf("insert agent: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO topics (id, user_id, workspace_id, agent_id, title, visibility)
		VALUES ($1, $2, $3, $4, 'Runtime Topic', 'public')`,
		topicID, userID, workspaceID, agentID); err != nil {
		t.Fatalf("insert topic: %v", err)
	}

	callResult, err := registry.Execute(ctx, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "callAgent",
		Arguments: marshalToolArgs(t, map[string]any{
			"agentId": agentID, "instruction": "check the build",
		}),
		Scope: tools.Scope{
			UserID:      userID,
			WorkspaceID: workspaceID,
			AgentID:     agentID,
			Permissions: []string{tools.PermissionAgentManagementCall},
		},
	})
	if err != nil || !callResult.Success || invoker.invokes != 1 {
		t.Fatalf("callAgent result = %#v err=%v invokes=%d", callResult, err, invoker.invokes)
	}

	searchResult, err := registry.Execute(ctx, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "searchMarketTools",
		Arguments:  marshalToolArgs(t, map[string]any{"query": "git"}),
		Scope: tools.Scope{
			UserID:      userID,
			WorkspaceID: workspaceID,
			Permissions: []string{tools.PermissionAgentManagementRead},
		},
	})
	if err != nil || !searchResult.Success || !strings.Contains(searchResult.Content, "Found 1") {
		t.Fatalf("searchMarketTools result = %#v err=%v", searchResult, err)
	}

	canvasScope := tools.Scope{
		UserID:      userID,
		WorkspaceID: workspaceID,
		AgentID:     agentID,
		TopicID:     topicID,
		Permissions: []string{tools.PermissionCanvasRead, tools.PermissionCanvasWrite},
	}
	guideResult, err := registry.Execute(ctx, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvasGuide",
		Arguments:  marshalToolArgs(t, map[string]any{}),
		Scope:      canvasScope,
	})
	if err != nil || !guideResult.Success || !strings.Contains(guideResult.Content, "Canvas guide") {
		t.Fatalf("readCanvasGuide result = %#v err=%v", guideResult, err)
	}
	createResult, err := registry.Execute(ctx, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: marshalToolArgs(t, map[string]any{
			"title": "Runtime canvas",
			"files": []any{map[string]any{"path": "index.html", "content": "<h1>ok</h1>"}},
		}),
		Scope: canvasScope,
	})
	if err != nil || !createResult.Success || !strings.Contains(createResult.Content, "Saved canvas") {
		t.Fatalf("createCanvas result = %#v err=%v", createResult, err)
	}
}
