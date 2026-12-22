package wiring_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
	integrationwiring "github.com/hardy-one/lobehub-native/internal/domain/integration/wiring"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
)

type fakeA2UISandbox struct {
	calls     int
	lastInput tools.A2UILiveSurfaceInput
}

func (s *fakeA2UISandbox) CreateLiveSurface(
	_ context.Context,
	_ tools.Scope,
	input tools.A2UILiveSurfaceInput,
) (tools.A2UILiveSurfaceOutcome, error) {
	s.calls++
	s.lastInput = input
	return tools.A2UILiveSurfaceOutcome{
		OK:    true,
		RunID: "lsr_local_1",
		Surface: tools.A2UILiveSurface{
			ID: "ls_local", Title: input.Title, Fallback: "Live report: 1",
			Operations: input.Operations,
		},
	}, nil
}

func (s *fakeA2UISandbox) RepairLiveSurfaceScript(
	_ context.Context,
	_ tools.Scope,
	input tools.A2UIRepairLiveSurfaceInput,
) (tools.A2UILiveSurfaceOutcome, error) {
	return tools.A2UILiveSurfaceOutcome{
		OK:      true,
		RunID:   "lsr_local_2",
		Surface: tools.A2UILiveSurface{ID: input.SurfaceID, Title: "Repaired", Fallback: "ok"},
	}, nil
}

type fakeAUVDispatcher struct {
	calls   int
	lastArg tools.AUVCommandInput
	result  tools.AUVCommandResult
	err     error
}

func (d *fakeAUVDispatcher) RunCommand(
	_ context.Context,
	_ tools.Scope,
	input tools.AUVCommandInput,
) (tools.AUVCommandResult, error) {
	d.calls++
	d.lastArg = input
	if d.err != nil {
		return tools.AUVCommandResult{}, d.err
	}
	return d.result, nil
}

func validA2UIOps() []any {
	return []any{
		map[string]any{"version": "1.0", "createSurface": map[string]any{"surfaceId": "s1"}},
		map[string]any{"version": "1.0", "updateComponents": map[string]any{
			"surfaceId":  "s1",
			"components": []any{map[string]any{"id": "root", "component": "Text", "text": "hello"}},
		}},
	}
}

func TestLocalA2UIAndInjectedComputerUsePorts(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedAgent(t, agentOneID, aliceID, workspaceIDPtr(wsOne), "public")
	a2uiScope := uiScope(aliceID, wsOne, agentOneID, "",
		tools.PermissionA2UIRead, tools.PermissionA2UIWrite)
	auvScope := uiScope(aliceID, wsOne, agentOneID, "", tools.PermissionComputerUseExecute)

	// Static render and docs work with no sandbox; live surfaces stay fail-closed.
	defaultRegistry := uiRegistry(t)
	rendered := executeToolOK(t, defaultRegistry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "renderUI",
		Arguments:  mustJSONArgs(t, map[string]any{"operations": validA2UIOps()}),
		Scope:      a2uiScope,
	})
	if !strings.Contains(rendered.Content, "Card drawn") {
		t.Fatalf("default local renderUI content = %q", rendered.Content)
	}
	docs := executeToolOK(t, defaultRegistry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "readCardDocs",
		Arguments:  mustJSONArgs(t, map[string]any{"components": []any{"Chart"}}),
		Scope:      a2uiScope,
	})
	if !strings.Contains(docs.Content, "Chart") {
		t.Fatalf("readCardDocs content = %q", docs.Content)
	}
	if code := executeToolErrCode(t, defaultRegistry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "renderUI",
		Arguments: mustJSONArgs(t, map[string]any{"operations": []any{
			map[string]any{"version": "1.0", "updateComponents": map[string]any{
				"surfaceId": "missing", "components": []any{map[string]any{"id": "x", "component": "Text"}},
			}},
		}}),
		Scope: a2uiScope,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("invalid local A2UI code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, defaultRegistry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "createLiveSurface",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":        "Live",
			"operations":   validA2UIOps(),
			"outputSchema": map[string]any{"type": "object"},
			"sandbox": map[string]any{
				"entryFile": "fetch.mjs",
				"command":   []any{"node", "fetch.mjs"},
				"files":     map[string]any{"fetch.mjs": "console.log(1)"},
			},
		}),
		Scope: a2uiScope,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("live surface without sandbox code = %s, want unavailable", code.Code)
	}

	// Injected sandbox and device dispatcher enable live surfaces and AUV.
	sandbox := &fakeA2UISandbox{}
	dispatcher := &fakeAUVDispatcher{result: tools.AUVCommandResult{
		Argv: []string{"invoke", "display.list"}, ExitCode: 0, Output: map[string]any{"displays": 1},
	}}
	injected := uiRegistry(t,
		toolswiring.WithA2UISandbox(sandbox),
		toolswiring.WithAUVDispatcher(dispatcher),
	)
	live := executeToolOK(t, injected, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "createLiveSurface",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":        "Weekly report",
			"operations":   validA2UIOps(),
			"outputSchema": map[string]any{"type": "object"},
			"sandbox": map[string]any{
				"entryFile": "fetch.mjs",
				"command":   []any{"node", "fetch.mjs"},
				"files":     map[string]any{"fetch.mjs": "console.log(1)"},
			},
		}),
		Scope: a2uiScope,
	})
	if sandbox.calls != 1 || !strings.Contains(live.Content, "Live report") ||
		outputMap(t, live)["liveSurfaceId"] != "ls_local" {
		t.Fatalf("live surface result = %q / %#v calls=%d", live.Content, outputMap(t, live), sandbox.calls)
	}
	runner := executeToolOK(t, injected, tools.Call{
		Identifier: tools.AUVIdentifier,
		Action:     "runCommand",
		Arguments:  mustJSONArgs(t, map[string]any{"argv": []any{"invoke", "display.list"}, "reasoning": "list"}),
		Scope:      auvScope,
		Approved:   true,
	})
	if dispatcher.calls != 1 || !strings.Contains(runner.Content, "display.list") {
		t.Fatalf("AUV result = %q calls=%d", runner.Content, dispatcher.calls)
	}
	dispatcher.result.ExitCode = 2
	dispatcher.result.Stderr = "device busy"
	if _, err := injected.Execute(context.Background(), tools.Call{
		Identifier: tools.AUVIdentifier,
		Action:     "runCommand",
		Arguments:  mustJSONArgs(t, map[string]any{"argv": []any{"invoke", "display.list"}}),
		Scope:      auvScope,
		Approved:   true,
	}); err == nil {
		t.Fatalf("AUV nonzero exit succeeded")
	}
}

func TestLocalMarketCatalogSearchAndImport(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	catalog, err := integrationwiring.NewLocalMarketCatalog(
		integrationwiring.LocalMarketCatalogConfig{
			Tools: []tools.MarketToolItem{
				{Identifier: "github", Name: "GitHub", Description: "GitHub tools", Tags: []string{"devtools"}},
				{Identifier: "notion", Name: "Notion", Description: "Notion tools", Tags: []string{"productivity"}},
			},
			Skills: []integrationwiring.LocalMarketSkill{
				{
					Identifier: "code-review", Name: "Code Review", Description: "Review code",
					Summary: "Structured review", Category: "dev", InstallCount: 10,
					Content: "# Code Review\nReview the diff carefully.", Version: "1.0.0",
					SourceURL: "https://example.test/skills/code-review.zip",
				},
				{
					Identifier: "release-notes", Name: "Release Notes", Description: "Write notes",
					Category: "dev", InstallCount: 3,
					Content: "# Release Notes\nWrite notes.",
				},
			},
		},
		integrationwiring.WithLocalMarketDatabase(pgtest.DB),
	)
	if err != nil {
		t.Fatalf("NewLocalMarketCatalog: %v", err)
	}
	registry, err := toolswiring.NewAllRegistry(
		pgtest.DB,
		toolswiring.WithClock(func() time.Time { return time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC) }),
		toolswiring.WithAgentMarketToolSearcher(catalog),
		toolswiring.WithSkillMarket(catalog),
	)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := uiScope(aliceID, wsOne, agentOneID, "",
		tools.PermissionAgentManagementRead,
		tools.PermissionSkillStoreRead,
		tools.PermissionSkillStoreWrite,
	)

	searchTools := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AgentManagementIdentifier,
		Action:     "searchMarketTools",
		Arguments:  mustJSONArgs(t, map[string]any{"query": "git", "pageSize": 5}),
		Scope:      scope,
	})
	if !strings.Contains(searchTools.Content, "Found 1") ||
		outputMap(t, searchTools)["totalCount"] != float64(1) {
		t.Fatalf("searchMarketTools content = %q", searchTools.Content)
	}
	searchSkills := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "searchSkill",
		Arguments:  mustJSONArgs(t, map[string]any{"query": "code", "sort": "installCount", "order": "desc"}),
		Scope:      scope,
	})
	if !strings.Contains(searchSkills.Content, "Found 1") ||
		outputMap(t, searchSkills)["total"] != float64(1) {
		t.Fatalf("searchSkill content = %q", searchSkills.Content)
	}

	imported := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "importFromMarket",
		Arguments:  mustJSONArgs(t, map[string]any{"identifier": "code-review"}),
		Scope:      scope,
		Approved:   true,
	})
	if !strings.Contains(imported.Content, "Imported skill") {
		t.Fatalf("importFromMarket content = %q", imported.Content)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM agent_skills
		WHERE identifier = 'code-review' AND source = 'market' AND workspace_id = $1`, wsOne); count != 1 {
		t.Fatalf("imported skill rows = %d, want 1", count)
	}
	again := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "importFromMarket",
		Arguments:  mustJSONArgs(t, map[string]any{"identifier": "code-review"}),
		Scope:      scope,
		Approved:   true,
	})
	if !strings.Contains(again.Content, "Imported skill") {
		t.Fatalf("re-import content = %q", again.Content)
	}

	importURL := executeToolOK(t, registry, tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "importSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"type": "url", "url": "https://example.test/skills/code-review.zip",
		}),
		Scope:    scope,
		Approved: true,
	})
	if !strings.Contains(importURL.Content, "Imported skill") {
		t.Fatalf("importSkill content = %q", importURL.Content)
	}
	// Unknown URLs fail closed instead of fetching the network.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.SkillStoreIdentifier,
		Action:     "importSkill",
		Arguments: mustJSONArgs(t, map[string]any{
			"type": "url", "url": "https://example.test/skills/unknown.zip",
		}),
		Scope:    scope,
		Approved: true,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("unknown URL import code = %s, want unavailable", code.Code)
	}
}

func TestCredsLocalOAuthConnector(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	connector, err := agentwiring.NewLocalOAuthConnector(pgtest.DB, agentwiring.LocalOAuthConnectorConfig{
		AuthorizeURLs: map[string]string{"github": "https://github.com/login/oauth/authorize"},
		ClientIDs:     map[string]string{"github": "client-123"},
		Scopes:        map[string]string{"github": "read:user"},
	}, func() time.Time { return time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatalf("NewLocalOAuthConnector: %v", err)
	}
	registry, err := toolswiring.NewCombinedRegistry(
		pgtest.DB,
		toolswiring.WithUI(),
		toolswiring.WithCredsOAuthConnector(connector),
	)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := uiScope(aliceID, wsOne, agentOneID, "", tools.PermissionCredsConnect)
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "initiateOAuthConnect",
		Arguments:  mustJSONArgs(t, map[string]any{"provider": "github"}),
		Scope:      scope,
	})
	// The authorize result appears in the output map as a full URL.
	result := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "initiateOAuthConnect",
		Arguments:  mustJSONArgs(t, map[string]any{"provider": "github"}),
		Scope:      scope,
	})
	output := outputMap(t, result)
	authorizeURL, _ := output["authorizeUrl"].(string)
	if !strings.HasPrefix(authorizeURL, "https://github.com/login/oauth/authorize?") ||
		!strings.Contains(authorizeURL, "client_id=client-123") ||
		!strings.Contains(authorizeURL, "response_type=code") ||
		!strings.Contains(authorizeURL, "state=") ||
		!strings.Contains(authorizeURL, "scope=read%3Auser") {
		t.Fatalf("authorizeUrl = %q", authorizeURL)
	}

	// Connected providers report already connected from user_connectors.
	execSQL(t, `INSERT INTO user_connectors (
		user_id, identifier, name, source_type, status, is_enabled, credentials, workspace_id, visibility
	) VALUES ($1, 'github', 'GitHub', 'oauth', 'active', true, 'cipher', $2, 'private')`, aliceID, wsOne)
	connected := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "initiateOAuthConnect",
		Arguments:  mustJSONArgs(t, map[string]any{"provider": "github"}),
		Scope:      scope,
	})
	if !strings.Contains(connected.Content, "already connected") {
		t.Fatalf("connected content = %q", connected.Content)
	}

	// Another user does not inherit the connection.
	other := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CredsIdentifier,
		Action:     "initiateOAuthConnect",
		Arguments:  mustJSONArgs(t, map[string]any{"provider": "github"}),
		Scope:      uiScope(bobID, wsOne, agentOneID, "", tools.PermissionCredsConnect),
	})
	if strings.Contains(other.Content, "already connected") {
		t.Fatalf("bob inherited alice's connector: %q", other.Content)
	}
	// Unconfigured provider fails closed.
	if _, err := connector.AuthorizeURL(context.Background(),
		uiScope(aliceID, wsOne, agentOneID, ""), "linear", "https://app.example/cb"); !errors.Is(err, tools.ErrUnavailable) {
		t.Fatalf("unconfigured provider err = %v", err)
	}
}

func TestLocalCanvasStorageGuideAndValidator(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedAgent(t, agentOneID, aliceID, workspaceIDPtr(wsOne), "public")
	seedTopic(t, "topic_local_canvas", "Local canvas", aliceID, workspaceIDPtr(wsOne), nil)
	seedTopic(t, "topic_unread_canvas", "Unread canvas", aliceID, workspaceIDPtr(wsOne), nil)

	dir := t.TempDir()
	blobs, err := workspacewiring.NewLocalFileBlobStore(dir)
	if err != nil {
		t.Fatalf("NewLocalFileBlobStore: %v", err)
	}
	if err := blobs.Put(context.Background(), "k1", []byte("hello"), "text/plain"); err != nil {
		t.Fatalf("blob Put: %v", err)
	}
	data, err := blobs.Get(context.Background(), "k1")
	if err != nil || string(data) != "hello" {
		t.Fatalf("blob Get = %q err=%v", data, err)
	}
	if err := blobs.Delete(context.Background(), []string{"k1"}); err != nil {
		t.Fatalf("blob Delete: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil {
		t.Fatalf("read dir: %v", err)
	} else if len(entries) == 0 {
		t.Fatalf("local blob store wrote no files")
	}

	guide, err := workspacewiring.NewBuiltinCanvasGuideSource(pgtest.DB, nil)
	if err != nil {
		t.Fatalf("NewBuiltinCanvasGuideSource: %v", err)
	}
	registry := uiRegistry(t,
		toolswiring.WithCanvasBlobStore(blobs),
		toolswiring.WithCanvasGuideSource(guide),
		toolswiring.WithCanvasProjectValidator(workspacewiring.NewBasicCanvasProjectValidator()),
	)
	perms := []string{tools.PermissionCanvasRead, tools.PermissionCanvasWrite}
	readScope := uiScope(aliceID, wsOne, agentOneID, "", perms...)
	readScope.TopicID = "topic_local_canvas"
	unreadScope := uiScope(aliceID, wsOne, agentOneID, "", perms...)
	unreadScope.TopicID = "topic_unread_canvas"

	// The guide must be read before canvas creation in a topic.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Too early",
			"files": []any{map[string]any{"path": "index.html", "content": "<h1>x</h1>"}},
		}),
		Scope: unreadScope,
	}); code.Code != tools.ErrorCodeFailedPrecondition {
		t.Fatalf("createCanvas before guide read code = %s, want failed_precondition", code.Code)
	}
	guideResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvasGuide",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      readScope,
	})
	if !strings.Contains(guideResult.Content, "Canvas guide") {
		t.Fatalf("canvas guide content = %q", guideResult.Content)
	}
	created := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Local report",
			"files": []any{
				map[string]any{"path": "index.html", "content": "<h1>Report</h1>"},
				map[string]any{"path": "data/values.json", "content": `{"value":42}`},
			},
		}),
		Scope: readScope,
	})
	canvasID := stringValue(outputMap(t, created)["canvasId"])
	if !strings.HasPrefix(canvasID, "cvs_") {
		t.Fatalf("canvas id = %q", canvasID)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("canvas blobs were not written: entries=%d err=%v", len(entries), err)
	}
	// Remote resources and missing index.html are rejected locally.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Remote",
			"files": []any{map[string]any{
				"path": "index.html", "content": `<script src="https://cdn.example/x.js"></script>`,
			}},
		}),
		Scope: readScope,
	}); code.Code == "" || code.Code == tools.ErrorCodeInternal {
		t.Fatalf("remote resource create code = %#v", code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "No index",
			"files": []any{map[string]any{"path": "data/a.json", "content": `{}`}},
		}),
		Scope: readScope,
	}); code.Code == "" || code.Code == tools.ErrorCodeInternal {
		t.Fatalf("missing index create code = %#v", code)
	}
}
