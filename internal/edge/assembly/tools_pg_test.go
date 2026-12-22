package assembly_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

func marshalToolArgs(t *testing.T, args map[string]any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal tool arguments: %v", err)
	}
	return encoded
}

func TestRuntimeToolRegistryRealPG(t *testing.T) {
	ctx := context.Background()
	runtime, logs := newTestRuntime(t, loadTestConfig(t, nil))
	if !strings.Contains(logs.String(), "tier1_tools=36") {
		t.Fatalf("startup logs missing tier1_tools=36:\n%s", logs.String())
	}

	registry := runtime.ToolRegistry()
	if registry == nil {
		t.Fatal("Runtime.ToolRegistry() returned nil")
	}

	want := append([]string(nil), tools.BuiltinIdentifiers()...)
	want = append(want, tools.UIBuiltinIdentifiers()...)
	sort.Strings(want)
	got := registry.Identifiers()
	if len(got) != len(want) {
		t.Fatalf("Tier 1 tool count = %d, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Tier 1 identifiers = %v, want %v", got, want)
		}
	}

	for _, identifier := range tools.Tier2Identifiers() {
		if registry.Has(identifier) {
			t.Fatalf("Tier 2/3 tool %s registered without a real runner/device contract", identifier)
		}
	}

	t.Run("calculator executes without domain dependencies", func(t *testing.T) {
		result, err := registry.Execute(ctx, tools.Call{
			Identifier: tools.CalculatorIdentifier,
			Action:     "calculate",
			Arguments:  marshalToolArgs(t, map[string]any{"expression": "2 + 3 * 4"}),
			Scope: tools.Scope{
				Permissions: []string{tools.PermissionCalculatorUse},
			},
		})
		if err != nil || !result.Success || result.Content != "14" {
			t.Fatalf("calculator execute = %#v, %v", result, err)
		}
	})

	t.Run("first-batch memory adapter persists through real PG", func(t *testing.T) {
		userID := fmt.Sprintf("user_edge_tools_memory_%d", time.Now().UnixNano())
		if _, err := testDB.ExecContext(ctx, "INSERT INTO users (id) VALUES ($1)", userID); err != nil {
			t.Fatalf("insert memory user: %v", err)
		}
		result, err := registry.Execute(ctx, tools.Call{
			Identifier: tools.MemoryIdentifier,
			Action:     "addContextMemory",
			Arguments: marshalToolArgs(t, map[string]any{
				"title":          "Edge assembly ToolRegistry",
				"summary":        "Runtime exposes wired Tier 1 tools",
				"details":        "The real PostgreSQL adapter persisted this memory through Runtime.ToolRegistry().",
				"memoryCategory": "technical",
				"memoryType":     "fact",
				"tags":           []string{"edge-assembly", "tool-registry"},
				"withContext": map[string]any{
					"title":              "ToolRegistry wiring",
					"description":        "Tier 1 composition root",
					"type":               "service",
					"currentStatus":      "ongoing",
					"scoreImpact":        0.7,
					"scoreUrgency":       0.3,
					"labels":             []string{"wiring"},
					"associatedObjects":  []any{},
					"associatedSubjects": []any{},
				},
			}),
			Scope: tools.Scope{
				UserID:      userID,
				Permissions: []string{tools.PermissionMemoryWrite},
			},
		})
		if err != nil || !result.Success || result.ToolIdentifier != tools.MemoryIdentifier {
			t.Fatalf("memory execute = %#v, %v", result, err)
		}
		var count int
		if err := testDB.QueryRowContext(
			ctx,
			`SELECT count(*) FROM user_memories WHERE user_id = $1 AND title = $2`,
			userID,
			"Edge assembly ToolRegistry",
		).Scan(&count); err != nil {
			t.Fatalf("query user_memories: %v", err)
		}
		if count != 1 {
			t.Fatalf("user_memories count = %d, want 1", count)
		}
	})

	t.Run("second-batch work adapter persists through real PG", func(t *testing.T) {
		userID := fmt.Sprintf("user_edge_tools_work_%d", time.Now().UnixNano())
		if _, err := testDB.ExecContext(ctx, "INSERT INTO users (id) VALUES ($1)", userID); err != nil {
			t.Fatalf("insert work user: %v", err)
		}
		result, err := registry.Execute(ctx, tools.Call{
			Identifier: tools.WorkIdentifier,
			Action:     "createWork",
			Arguments: marshalToolArgs(t, map[string]any{
				"type":  "link",
				"title": "ToolRegistry assembly",
				"url":   "https://example.com/tool-registry-assembly",
			}),
			Scope: tools.Scope{
				UserID:      userID,
				Permissions: []string{tools.PermissionWorkWrite},
			},
		})
		if err != nil || !result.Success || result.ToolIdentifier != tools.WorkIdentifier {
			t.Fatalf("work execute = %#v, %v", result, err)
		}
		var count int
		if err := testDB.QueryRowContext(
			ctx,
			`SELECT count(*) FROM works WHERE user_id = $1 AND title = $2`,
			userID,
			"ToolRegistry assembly",
		).Scan(&count); err != nil {
			t.Fatalf("query works: %v", err)
		}
		if count != 1 {
			t.Fatalf("works count = %d, want 1", count)
		}
	})

	t.Run("content-batch notebook adapter persists through real PG", func(t *testing.T) {
		token := time.Now().UnixNano()
		userID := fmt.Sprintf("user_edge_tools_notebook_%d", token)
		workspaceID := fmt.Sprintf("ws_edge_tools_notebook_%d", token)
		topicID := fmt.Sprintf("tpc_edge_tools_notebook_%d", token)
		if _, err := testDB.ExecContext(ctx, "INSERT INTO users (id) VALUES ($1)", userID); err != nil {
			t.Fatalf("insert notebook user: %v", err)
		}
		if _, err := testDB.ExecContext(
			ctx,
			`INSERT INTO workspaces (id, slug, name, primary_owner_id)
			 VALUES ($1, $2, $3, $4)`,
			workspaceID,
			workspaceID,
			"Edge Tools Workspace",
			userID,
		); err != nil {
			t.Fatalf("insert notebook workspace: %v", err)
		}
		if _, err := testDB.ExecContext(
			ctx,
			`INSERT INTO workspace_members (workspace_id, user_id, role)
			 VALUES ($1, $2, 'owner')`,
			workspaceID,
			userID,
		); err != nil {
			t.Fatalf("insert notebook workspace member: %v", err)
		}
		if _, err := testDB.ExecContext(
			ctx,
			`INSERT INTO topics (id, user_id, workspace_id, title)
			 VALUES ($1, $2, $3, $4)`,
			topicID,
			userID,
			workspaceID,
			"Edge Tools Topic",
		); err != nil {
			t.Fatalf("insert notebook topic: %v", err)
		}
		result, err := registry.Execute(ctx, tools.Call{
			Identifier: tools.NotebookIdentifier,
			Action:     "createDocument",
			Arguments: marshalToolArgs(t, map[string]any{
				"title":       "Assembly notebook",
				"description": "Content adapter through ToolRegistry",
				"content":     "Wired by internal/edge/assembly.",
				"type":        "report",
			}),
			Scope: tools.Scope{
				UserID:      userID,
				WorkspaceID: workspaceID,
				TopicID:     topicID,
				Permissions: []string{tools.PermissionNotebookWrite},
			},
		})
		if err != nil || !result.Success || result.ToolIdentifier != tools.NotebookIdentifier {
			t.Fatalf("notebook execute = %#v, %v", result, err)
		}
		var count int
		if err := testDB.QueryRowContext(
			ctx,
			`SELECT count(*) FROM documents WHERE title = $1 AND user_id = $2`,
			"Assembly notebook",
			userID,
		).Scan(&count); err != nil {
			t.Fatalf("query documents: %v", err)
		}
		if count != 1 {
			t.Fatalf("documents count = %d, want 1", count)
		}
	})

	t.Run("local A2UI validates cards and live surface fails closed", func(t *testing.T) {
		result, err := registry.Execute(ctx, tools.Call{
			Identifier: tools.A2UIIdentifier,
			Action:     "renderUI",
			Arguments:  marshalToolArgs(t, map[string]any{"operations": []any{}}),
			Scope: tools.Scope{
				UserID:      "user_edge_tools_a2ui",
				Permissions: []string{tools.PermissionA2UIWrite},
			},
		})
		category := tools.ErrorCategory(err)
		if result.Success || category == nil || category.Code != tools.ErrorCodeInvalidArguments {
			t.Fatalf("invalid A2UI result = %#v, error = %v, want %s",
				result, err, tools.ErrorCodeInvalidArguments)
		}
		scope := tools.Scope{
			UserID:      "user_edge_tools_a2ui",
			Permissions: []string{tools.PermissionA2UIWrite},
		}
		rendered, err := registry.Execute(ctx, tools.Call{
			Identifier: tools.A2UIIdentifier,
			Action:     "renderUI",
			Arguments: marshalToolArgs(t, map[string]any{"operations": []any{
				map[string]any{"version": "1.0", "createSurface": map[string]any{"surfaceId": "s1"}},
				map[string]any{"version": "1.0", "updateComponents": map[string]any{
					"surfaceId":  "s1",
					"components": []any{map[string]any{"id": "root", "component": "Text", "text": "hi"}},
				}},
			}}),
			Scope: scope,
		})
		if err != nil || !rendered.Success {
			t.Fatalf("local A2UI render failed: %#v err=%v", rendered, err)
		}
		live, liveErr := registry.Execute(ctx, tools.Call{
			Identifier: tools.A2UIIdentifier,
			Action:     "createLiveSurface",
			Arguments: marshalToolArgs(t, map[string]any{
				"title": "Live",
				"operations": []any{
					map[string]any{"version": "1.0", "createSurface": map[string]any{"surfaceId": "s1"}},
					map[string]any{"version": "1.0", "updateComponents": map[string]any{
						"surfaceId":  "s1",
						"components": []any{map[string]any{"id": "root", "component": "Text", "text": "hi"}},
					}},
				},
				"outputSchema": map[string]any{"type": "object"},
				"sandbox": map[string]any{
					"entryFile": "fetch.mjs",
					"command":   []any{"node", "fetch.mjs"},
					"files":     map[string]any{"fetch.mjs": "console.log(1)"},
				},
			}),
			Scope: scope,
		})
		liveCategory := tools.ErrorCategory(liveErr)
		if live.Success || liveCategory == nil || liveCategory.Code != tools.ErrorCodeUnavailable {
			t.Fatalf("live A2UI result = %#v, error = %v, want %s",
				live, liveErr, tools.ErrorCodeUnavailable)
		}
	})

	t.Run("Tier 2 tool fails closed as unregistered", func(t *testing.T) {
		_, err := registry.Execute(ctx, tools.Call{
			Identifier: tools.WebBrowsingIdentifier,
			Action:     "search",
			Arguments:  marshalToolArgs(t, map[string]any{"query": "lobehub"}),
			Scope: tools.Scope{
				Permissions: []string{"*"},
			},
		})
		category := tools.ErrorCategory(err)
		if category == nil || category.Code != tools.ErrorCodeUnknownTool {
			t.Fatalf("unconfigured Tier 2 error = %v, want %s", err, tools.ErrorCodeUnknownTool)
		}
	})
}
