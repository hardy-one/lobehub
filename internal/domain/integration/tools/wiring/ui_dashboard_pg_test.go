package wiring_test

import (
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
)

const projectTwoID = "prj_tools_two"

func TestDashboardPortRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	addWorkspaceMember(t, wsOne, carolID, "viewer")
	seedWorkspace(t, wsTwo, daveID)
	seedProject(t, projectOneID, "Tools Project", aliceID, workspaceIDPtr(wsOne))
	seedProject(t, projectTwoID, "Other Project", aliceID, workspaceIDPtr(wsOne))
	seedAgent(t, agentOneID, aliceID, workspaceIDPtr(wsOne), "public")

	runner := &fakeWidgetRunExecutor{}
	presets := &fakeWidgetPresetCatalog{presets: []workspacewiring.WidgetPresetRecord{
		{
			ID: "countdown", Category: "time", Title: "Countdown",
			Description: "Days until a date", ParamsSummary: "DATE, TIMEZONE",
			Runtime: "node", OutputType: "data", Script: "console.log('preset')",
			Manifest: map[string]any{
				"schedule": map[string]any{"pattern": "0 * * * *"},
				"params": []any{map[string]any{
					"name": "DATE", "type": "date", "required": true,
				}},
			},
			View: map[string]any{"limit": 3},
		},
	}}
	registry := uiRegistry(
		t,
		toolswiring.WithWidgetRunExecutor(runner),
		toolswiring.WithWidgetPresetCatalog(presets),
	)
	perms := []string{tools.PermissionDashboardRead, tools.PermissionDashboardWrite}
	alice := uiScope(aliceID, wsOne, agentOneID, projectOneID, perms...)
	bob := uiScope(bobID, wsOne, agentOneID, projectOneID, perms...)
	carol := uiScope(carolID, wsOne, agentOneID, projectOneID, perms...)
	dave := uiScope(daveID, wsOne, agentOneID, projectOneID, perms...)

	// Create and list a dashboard.
	createDashboard := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createDashboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Ops board", "description": "Daily ops",
		}),
		Scope: alice,
	})
	dashboardID := stringValue(outputMap(t, createDashboard)["dashboardId"])
	if dashboardID == "" {
		t.Fatalf("createDashboard output = %#v", outputMap(t, createDashboard))
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM dashboards
		WHERE id = $1::uuid AND user_id = $2 AND workspace_id = $3
			AND project_id = $4 AND title = 'Ops board'`,
		dashboardID, aliceID, wsOne, projectOneID); count != 1 {
		t.Fatalf("dashboard row count = %d", count)
	}
	listResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "listDashboards",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	})
	if !strings.Contains(listResult.Content, "Ops board") ||
		!strings.Contains(listResult.Content, dashboardID) {
		t.Fatalf("listDashboards content = %q", listResult.Content)
	}
	// Other project scope does not list this board.
	otherProject := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "listDashboards",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      uiScope(aliceID, wsOne, agentOneID, projectTwoID, perms...),
	})
	if strings.Contains(otherProject.Content, "Ops board") {
		t.Fatalf("project scope leaked board: %q", otherProject.Content)
	}

	// Create a widget draft, inspect it, rename it via meta-only update.
	createDraft := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Build status", "description": "CI state",
			"script": "console.log('ok')", "runtime": "node", "outputType": "data",
			"manifest": map[string]any{"network": map[string]any{"allow": []any{}}},
			"view":     map[string]any{"limit": 5},
		}),
		Scope: alice,
	})
	draftOutput := outputMap(t, createDraft)
	widgetID := stringValue(draftOutput["widgetId"])
	versionOneID := stringValue(draftOutput["versionId"])
	if widgetID == "" || versionOneID == "" || numberValue(draftOutput["version"]) != 1 {
		t.Fatalf("createWidgetDraft output = %#v", draftOutput)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widgets
		WHERE id = $1::uuid AND user_id = $2 AND workspace_id = $3
			AND project_id = $4 AND agent_id = $5 AND draft_version_id = $6::uuid`,
		widgetID, aliceID, wsOne, projectOneID, agentOneID, versionOneID); count != 1 {
		t.Fatalf("widget row count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widget_versions
		WHERE id = $1::uuid AND widget_id = $2::uuid AND version = 1
			AND status = 'draft' AND runtime = 'node' AND output_type = 'data'
			AND source_type = 'agent' AND source_agent_id = $3`,
		versionOneID, widgetID, agentOneID); count != 1 {
		t.Fatalf("widget version row count = %d", count)
	}
	listWithWidget := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "listDashboards",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	})
	if !strings.Contains(listWithWidget.Content, "Build status") ||
		!strings.Contains(listWithWidget.Content, versionOneID) {
		t.Fatalf("listDashboards after draft = %q", listWithWidget.Content)
	}
	renameDraft := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"widgetId": widgetID, "title": "Build status v2",
		}),
		Scope: alice,
	})
	if !strings.Contains(renameDraft.Content, "Updated widget "+widgetID) {
		t.Fatalf("meta-only update content = %q", renameDraft.Content)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widget_versions WHERE widget_id = $1::uuid`, widgetID); count != 1 {
		t.Fatalf("version count after meta-only update = %d", count)
	}
	if title := queryString(t, `SELECT title FROM widgets WHERE id = $1::uuid`, widgetID); title != "Build status v2" {
		t.Fatalf("widget title = %q", title)
	}

	// Content update creates draft v2.
	updateDraft := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"widgetId": widgetID, "script": "console.log('ok2')", "changeNote": "fix script",
		}),
		Scope: alice,
	})
	versionTwoID := stringValue(outputMap(t, updateDraft)["versionId"])
	if numberValue(outputMap(t, updateDraft)["version"]) != 2 || versionTwoID == "" ||
		versionTwoID == versionOneID {
		t.Fatalf("updateDraft output = %#v", outputMap(t, updateDraft))
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widget_versions
		WHERE id = $1::uuid AND version = 2 AND status = 'draft'
			AND parent_version_id = $2::uuid AND change_note = 'fix script'`,
		versionTwoID, versionOneID); count != 1 {
		t.Fatalf("draft v2 row count = %d", count)
	}
	reuseDraft := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"widgetId": widgetID, "script": "console.log('ok2')",
		}),
		Scope: alice,
	})
	if stringValue(outputMap(t, reuseDraft)["versionId"]) != versionTwoID ||
		!strings.Contains(reuseDraft.Content, "identical") {
		t.Fatalf("reused draft = %q / %#v", reuseDraft.Content, outputMap(t, reuseDraft))
	}

	// Dry-run approval gate and real run persistence.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "dryRunWidget",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID, "versionId": versionTwoID}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInterventionRequired {
		t.Fatalf("dry run without approval code = %s", code.Code)
	}
	dryRun := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "dryRunWidget",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID, "versionId": versionTwoID}),
		Scope:      alice,
		Approved:   true,
	})
	runID := stringValue(outputMap(t, dryRun)["runId"])
	if runID == "" || stringValue(outputMap(t, dryRun)["status"]) != "succeeded" {
		t.Fatalf("dryRun output = %#v", outputMap(t, dryRun))
	}
	if runner.callCount() != 1 {
		t.Fatalf("runner calls = %d, want 1", runner.callCount())
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widget_runs
		WHERE id = $1::uuid AND widget_id = $2::uuid AND version_id = $3::uuid
			AND trigger = 'preview' AND status = 'succeeded' AND exit_code = 0
			AND duration_ms = 12 AND sandbox_id = 'sbx_test'
			AND output ->> 'type' = 'data'`,
		runID, widgetID, versionTwoID); count != 1 {
		t.Fatalf("preview run row count = %d", count)
	}
	runsList := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "getWidgetRuns",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID, "limit": 5}),
		Scope:      alice,
	})
	if !strings.Contains(runsList.Content, runID) ||
		!strings.Contains(runsList.Content, "succeeded") {
		t.Fatalf("getWidgetRuns content = %q", runsList.Content)
	}
	runDetail := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "getWidgetRuns",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID, "runId": runID}),
		Scope:      alice,
	})
	if !strings.Contains(runDetail.Content, "run "+runID) ||
		!strings.Contains(runDetail.Content, "output (data)") {
		t.Fatalf("getWidgetRuns detail = %q", runDetail.Content)
	}

	// Publishing requires approval and a successful dry run of the content.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "requestPublish",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID, "versionId": versionTwoID}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInterventionRequired {
		t.Fatalf("publish without approval code = %s", code.Code)
	}
	publish := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "requestPublish",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID, "versionId": versionTwoID}),
		Scope:      alice,
		Approved:   true,
	})
	if numberValue(outputMap(t, publish)["version"]) != 2 ||
		!strings.Contains(publish.Content, "First live run: succeeded") {
		t.Fatalf("publish content = %q / %#v", publish.Content, outputMap(t, publish))
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widget_versions
		WHERE id = $1::uuid AND status = 'published' AND published_at IS NOT NULL`,
		versionTwoID); count != 1 {
		t.Fatalf("published version count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widgets
		WHERE id = $1::uuid AND published_version_id = $2::uuid AND draft_version_id IS NULL`,
		widgetID, versionTwoID); count != 1 {
		t.Fatalf("published widget count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widget_runs
		WHERE widget_id = $1::uuid AND trigger = 'manual' AND status = 'succeeded'`, widgetID); count != 1 {
		t.Fatalf("manual run count = %d", count)
	}
	// A new draft cannot publish before its exact content passes a dry run.
	updateThree := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"widgetId": widgetID, "script": "console.log('ok3')",
		}),
		Scope: alice,
	})
	versionThreeID := stringValue(outputMap(t, updateThree)["versionId"])
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "requestPublish",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID, "versionId": versionThreeID}),
		Scope:      alice,
		Approved:   true,
	}); code.Code != tools.ErrorCodeFailedPrecondition ||
		!strings.Contains(code.Message, "dry-run") {
		t.Fatalf("publish without dry run = %#v", code)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widgets
		WHERE id = $1::uuid AND published_version_id = $2::uuid`,
		widgetID, versionTwoID); count != 1 {
		t.Fatalf("widget published pointer changed after failed publish")
	}

	// Preset catalog list and creation.
	presetList := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "listWidgetPresets",
		Arguments:  mustJSONArgs(t, map[string]any{"category": "time"}),
		Scope:      alice,
	})
	if !strings.Contains(presetList.Content, "countdown") ||
		!strings.Contains(presetList.Content, "Countdown") {
		t.Fatalf("listWidgetPresets content = %q", presetList.Content)
	}
	emptyPresetList := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "listWidgetPresets",
		Arguments:  mustJSONArgs(t, map[string]any{"category": "dev"}),
		Scope:      alice,
	})
	if !strings.Contains(emptyPresetList.Content, "No presets") {
		t.Fatalf("empty preset list content = %q", emptyPresetList.Content)
	}
	presetDraft := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"presetId": "countdown", "title": "Countdown", "description": "Days left",
			"params": map[string]any{"DATE": "2027-01-01"},
		}),
		Scope: alice,
	})
	presetWidgetID := stringValue(outputMap(t, presetDraft)["widgetId"])
	presetVersionID := stringValue(outputMap(t, presetDraft)["versionId"])
	if presetWidgetID == "" || presetVersionID == "" ||
		!strings.Contains(presetDraft.Content, "from preset countdown") {
		t.Fatalf("preset draft = %q / %#v", presetDraft.Content, outputMap(t, presetDraft))
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM widget_versions
		WHERE id = $1::uuid AND script = 'console.log(''preset'')'
			AND runtime = 'node' AND output_type = 'data'
			AND manifest -> 'params' -> 0 ->> 'value' = '2027-01-01'`,
		presetVersionID); count != 1 {
		t.Fatalf("preset version row count = %d", count)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"presetId": "countdown", "title": "Bad param", "description": "x",
			"params": map[string]any{"DATE": "not-a-date"},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("invalid preset param code = %s", code.Code)
	}

	// Place widgets on existing and new dashboards.
	place := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "addWidgetToDashboard",
		Arguments:  mustJSONArgs(t, map[string]any{"dashboardId": dashboardID, "widgetId": widgetID}),
		Scope:      alice,
	})
	if outputMap(t, place)["createdDashboard"] != false {
		t.Fatalf("place output = %#v", outputMap(t, place))
	}
	// Re-placing the same widget is idempotent.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "addWidgetToDashboard",
		Arguments:  mustJSONArgs(t, map[string]any{"dashboardId": dashboardID, "widgetId": widgetID}),
		Scope:      alice,
	})
	if count := queryCount(t, `SELECT COUNT(*) FROM dashboard_items
		WHERE dashboard_id = $1::uuid AND widget_id = $2::uuid`, dashboardID, widgetID); count != 1 {
		t.Fatalf("dashboard item count after re-place = %d", count)
	}
	newBoard := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "addWidgetToDashboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"newDashboardTitle": "New board", "newDashboardDescription": "Second",
			"widgetId": presetWidgetID,
		}),
		Scope: alice,
	})
	newBoardID := stringValue(outputMap(t, newBoard)["dashboardId"])
	if newBoardID == "" || outputMap(t, newBoard)["createdDashboard"] != true {
		t.Fatalf("new board output = %#v", outputMap(t, newBoard))
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM dashboards WHERE id = $1::uuid`, newBoardID); count != 1 {
		t.Fatalf("new dashboard row count = %d", count)
	}
	// Unknown widget creates no dashboard.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "addWidgetToDashboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"newDashboardTitle": "Should not exist",
			"widgetId":          "00000000-0000-4000-8000-000000000001",
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("unknown widget place code = %s, want not_found", code.Code)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM dashboards WHERE title = 'Should not exist'`); count != 0 {
		t.Fatalf("failed createDashboardWithWidget left %d dashboards", count)
	}

	// updateDashboard renames and an empty description clears it.
	updatedBoard := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "updateDashboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"dashboardId": dashboardID, "title": "Ops board v2", "description": "",
		}),
		Scope: alice,
	})
	if !strings.Contains(updatedBoard.Content, "Ops board v2") {
		t.Fatalf("updateDashboard content = %q", updatedBoard.Content)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM dashboards
		WHERE id = $1::uuid AND title = 'Ops board v2' AND description IS NULL`,
		dashboardID); count != 1 {
		t.Fatalf("updated dashboard row count = %d", count)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "updateDashboard",
		Arguments:  mustJSONArgs(t, map[string]any{"dashboardId": "00000000-0000-4000-8000-000000000001", "title": "x"}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("missing dashboard update code = %s, want not_found", code.Code)
	}
	finalList := executeToolOK(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "listDashboards",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	})
	if !strings.Contains(finalList.Content, "Build status v2") ||
		!strings.Contains(finalList.Content, "Countdown") {
		t.Fatalf("final listDashboards = %q", finalList.Content)
	}

	// Validation, scope and permission failures.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createDashboard",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "No project", "description": "x"}),
		Scope:      uiScope(aliceID, wsOne, agentOneID, "", perms...),
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("workspace root dashboard code = %s (%s), want permission_denied", code.Code, code.Message)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createDashboard",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Viewer board", "description": "x"}),
		Scope:      carol,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("viewer create dashboard code = %s", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createDashboard",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Non-member board", "description": "x"}),
		Scope:      dave,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("non-member create dashboard code = %s", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Bad runtime", "description": "x",
			"script": "print(1)", "runtime": "ruby", "outputType": "data",
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("bad runtime code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"presetId": "unknown-preset", "title": "x", "description": "x",
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("unknown preset code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"widgetId": widgetID, "title": "Bob edit",
		}),
		Scope: bob,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("non-owner widget edit code = %s, want permission_denied", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"widgetId": "00000000-0000-4000-8000-000000000001", "title": "Missing",
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("missing widget update code = %s, want not_found", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "dryRunWidget",
		Arguments: mustJSONArgs(t, map[string]any{
			"widgetId": widgetID, "versionId": "00000000-0000-4000-8000-000000000001",
		}),
		Scope: alice, Approved: true,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("missing version dry run code = %s, want not_found", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createDashboard",
		Arguments:  mustJSONArgs(t, map[string]any{"description": "x"}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("missing title code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "dryRunWidget",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID}),
		Scope:      alice, Approved: true,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("missing versionId code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "addWidgetToDashboard",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("missing dashboard target code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "No permission", "description": "x", "script": "x",
			"runtime": "node", "outputType": "data",
		}),
		Scope: uiScope(aliceID, wsOne, agentOneID, projectOneID, tools.PermissionDashboardRead),
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("missing write permission code = %s", code.Code)
	}

	// Deferred sandbox/preset ports fail closed.
	noPortsRegistry := uiRegistry(t)
	if code := executeToolErrCode(t, noPortsRegistry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "listWidgetPresets",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("deferred preset list code = %s, want unavailable", code.Code)
	}
	if code := executeToolErrCode(t, noPortsRegistry, tools.Call{
		Identifier: tools.DashboardIdentifier,
		Action:     "dryRunWidget",
		Arguments:  mustJSONArgs(t, map[string]any{"widgetId": widgetID, "versionId": versionTwoID}),
		Scope:      alice, Approved: true,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("deferred runner code = %s, want unavailable", code.Code)
	}
}
