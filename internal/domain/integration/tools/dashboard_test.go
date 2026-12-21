package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeDashboardPort struct {
	scope      Scope
	lastAction string

	dashboards []DashboardSummary
	widgets    []DashboardWidgetSummary
	presets    []DashboardWidgetPreset

	patch            DashboardPatch
	createDraftInput DashboardCreateWidgetDraftInput
	updateDraftInput DashboardUpdateWidgetDraftInput
	dashboardID      string
	widgetID         string
	versionID        string
	runID            string
	runLimit         int
	title            string
	description      string
	presetCategory   string

	createDashboardOutcome DashboardSummary
	updateDashboardOutcome DashboardSummary
	draftOutcome           DashboardWidgetDraft
	runOutcome             DashboardWidgetRun
	publishOutcome         DashboardPublishResult
	addOutcome             DashboardSummary
	createWithOutcome      DashboardSummary
	getRunOutcome          *DashboardWidgetRun
	listRunsOutcome        []DashboardWidgetRun
	err                    error
}

func (f *fakeDashboardPort) record(action string, scope Scope) error {
	f.lastAction = action
	f.scope = scope
	return f.err
}

func (f *fakeDashboardPort) ListDashboards(_ context.Context, scope Scope) ([]DashboardSummary, error) {
	if err := f.record("listDashboards", scope); err != nil {
		return nil, err
	}
	return f.dashboards, nil
}

func (f *fakeDashboardPort) ListWidgets(_ context.Context, scope Scope) ([]DashboardWidgetSummary, error) {
	if err := f.record("listWidgets", scope); err != nil {
		return nil, err
	}
	return f.widgets, nil
}

func (f *fakeDashboardPort) ListWidgetPresets(_ context.Context, scope Scope, category string) ([]DashboardWidgetPreset, error) {
	f.presetCategory = category
	if err := f.record("listWidgetPresets", scope); err != nil {
		return nil, err
	}
	return f.presets, nil
}

func (f *fakeDashboardPort) CreateDashboard(_ context.Context, scope Scope, title, description string) (DashboardSummary, error) {
	f.title = title
	f.description = description
	if err := f.record("createDashboard", scope); err != nil {
		return DashboardSummary{}, err
	}
	return f.createDashboardOutcome, nil
}

func (f *fakeDashboardPort) UpdateDashboard(_ context.Context, scope Scope, dashboardID string, patch DashboardPatch) (DashboardSummary, error) {
	f.dashboardID = dashboardID
	f.patch = patch
	if err := f.record("updateDashboard", scope); err != nil {
		return DashboardSummary{}, err
	}
	return f.updateDashboardOutcome, nil
}

func (f *fakeDashboardPort) CreateWidgetDraft(_ context.Context, scope Scope, input DashboardCreateWidgetDraftInput) (DashboardWidgetDraft, error) {
	f.createDraftInput = input
	if err := f.record("createWidgetDraft", scope); err != nil {
		return DashboardWidgetDraft{}, err
	}
	return f.draftOutcome, nil
}

func (f *fakeDashboardPort) UpdateWidgetDraft(_ context.Context, scope Scope, input DashboardUpdateWidgetDraftInput) (DashboardWidgetDraft, error) {
	f.updateDraftInput = input
	if err := f.record("updateWidgetDraft", scope); err != nil {
		return DashboardWidgetDraft{}, err
	}
	return f.draftOutcome, nil
}

func (f *fakeDashboardPort) DryRunWidget(_ context.Context, scope Scope, widgetID, versionID string) (DashboardWidgetRun, error) {
	f.widgetID = widgetID
	f.versionID = versionID
	if err := f.record("dryRunWidget", scope); err != nil {
		return DashboardWidgetRun{}, err
	}
	return f.runOutcome, nil
}

func (f *fakeDashboardPort) RequestPublish(_ context.Context, scope Scope, widgetID, versionID string) (DashboardPublishResult, error) {
	f.widgetID = widgetID
	f.versionID = versionID
	if err := f.record("requestPublish", scope); err != nil {
		return DashboardPublishResult{}, err
	}
	return f.publishOutcome, nil
}

func (f *fakeDashboardPort) AddWidgetToDashboard(_ context.Context, scope Scope, dashboardID, widgetID string) (DashboardSummary, error) {
	f.dashboardID = dashboardID
	f.widgetID = widgetID
	if err := f.record("addWidgetToDashboard", scope); err != nil {
		return DashboardSummary{}, err
	}
	return f.addOutcome, nil
}

func (f *fakeDashboardPort) CreateDashboardWithWidget(_ context.Context, scope Scope, title, widgetID, description string) (DashboardSummary, error) {
	f.title = title
	f.description = description
	f.widgetID = widgetID
	if err := f.record("createDashboardWithWidget", scope); err != nil {
		return DashboardSummary{}, err
	}
	return f.createWithOutcome, nil
}

func (f *fakeDashboardPort) GetRun(_ context.Context, scope Scope, widgetID, runID string) (*DashboardWidgetRun, error) {
	f.widgetID = widgetID
	f.runID = runID
	if err := f.record("getRun", scope); err != nil {
		return nil, err
	}
	return f.getRunOutcome, nil
}

func (f *fakeDashboardPort) ListRuns(_ context.Context, scope Scope, widgetID string, limit int) ([]DashboardWidgetRun, error) {
	f.widgetID = widgetID
	f.runLimit = limit
	if err := f.record("listRuns", scope); err != nil {
		return nil, err
	}
	return f.listRunsOutcome, nil
}

func dashboardScope(permissions ...string) Scope {
	if len(permissions) == 0 {
		permissions = []string{PermissionDashboardRead, PermissionDashboardWrite}
	}
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		OperationID: "op-1",
		Permissions: permissions,
	}
}

func newDashboardRegistry(t *testing.T, port *fakeDashboardPort) *Registry {
	t.Helper()
	tool, err := NewDashboardTool(port)
	if err != nil {
		t.Fatalf("NewDashboardTool: %v", err)
	}
	return newToolRegistry(t, tool)
}

func TestDashboardManifestAndLegacyAlias(t *testing.T) {
	tool, err := NewDashboardTool(&fakeDashboardPort{})
	if err != nil {
		t.Fatalf("NewDashboardTool: %v", err)
	}
	manifest := tool.Manifest()
	if manifest.Identifier != DashboardIdentifier || !manifest.RequiresActor || manifest.Type != "builtin" {
		t.Fatalf("manifest = %#v", manifest)
	}
	if len(manifest.Aliases) != 1 || manifest.Aliases[0] != LegacyDashboardIdentifier {
		t.Fatalf("aliases = %#v", manifest.Aliases)
	}
	if len(manifest.Actions) != 10 {
		t.Fatalf("actions = %d, want 10", len(manifest.Actions))
	}
	dryRun, ok := manifest.Action("dryRunWidget")
	if !ok || dryRun.Intervention.Mode != InterventionAlways ||
		dryRun.Intervention.Type != "dashboard_dry_run_audit" {
		t.Fatalf("dryRun intervention = %#v", dryRun.Intervention)
	}
	publish, ok := manifest.Action("requestPublish")
	if !ok || publish.Intervention.Mode != InterventionAlways ||
		publish.Intervention.Type != "dashboard_publish" {
		t.Fatalf("publish intervention = %#v", publish.Intervention)
	}
	if _, err := json.Marshal(manifest); err != nil {
		t.Fatalf("manifest not serializable: %v", err)
	}

	registry := newToolRegistry(t, tool)
	if !registry.Has(LegacyDashboardIdentifier) {
		t.Fatal("legacy dashboard alias not registered")
	}
	if _, resolved, ok := registry.Lookup(LegacyDashboardIdentifier); !ok ||
		resolved.Identifier != DashboardIdentifier {
		t.Fatal("legacy alias did not resolve to canonical dashboard")
	}
}

func TestDashboardListDashboardsAndPresets(t *testing.T) {
	projectID := "prj_1"
	description := "Launch monitoring"
	draftID := "v2"
	runStatus := "succeeded"
	port := &fakeDashboardPort{
		dashboards: []DashboardSummary{{
			ID: "d1", Title: "Launch", Description: &description, ProjectID: &projectID,
			Widgets: []DashboardWidgetRef{{ID: "w1", Title: "Stars"}},
		}},
		widgets: []DashboardWidgetSummary{{
			ID: "w1", Title: "Stars", Published: true, HasDraft: true,
			DraftVersionID: &draftID, LastRunStatus: &runStatus,
		}},
		presets: []DashboardWidgetPreset{{
			ID: "weatherNow", Category: "weather", Title: "Weather now",
			Description: "Current weather", ParamsSummary: `CITY (string, required)`,
		}},
	}
	registry := newDashboardRegistry(t, port)

	listed := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "listDashboards",
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	for _, fragment := range []string{
		`Dashboards (1):`,
		`- "Launch" (d1) [project] — Launch monitoring: "Stars" (w1)`,
		`Widgets owned by this agent (1):`,
		`- "Stars" (w1): published, draft version id v2, last run succeeded`,
	} {
		if !strings.Contains(listed.Content, fragment) {
			t.Fatalf("list missing %q:\n%s", fragment, listed.Content)
		}
	}
	if port.scope.UserID != "user-1" || port.scope.OperationID != "op-1" {
		t.Fatalf("scope = %#v", port.scope)
	}

	presets := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "listWidgetPresets",
		Arguments:  mustArgs(t, map[string]any{"category": "weather"}),
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if port.presetCategory != "weather" {
		t.Fatalf("category = %q", port.presetCategory)
	}
	if !strings.Contains(presets.Content, `- weatherNow [weather] Weather now: Current weather`) ||
		!strings.Contains(presets.Content, `  params: CITY (string, required)`) {
		t.Fatalf("presets content = %q", presets.Content)
	}

	port.dashboards = nil
	port.widgets = nil
	port.presets = nil
	listed = executeOK(t, registry, Call{
		Identifier: LegacyDashboardIdentifier,
		Action:     "listDashboards",
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if !strings.Contains(listed.Content, "- none yet (addWidgetToDashboard with newDashboardTitle creates one)") ||
		!strings.Contains(listed.Content, "- none yet") {
		t.Fatalf("empty list = %q", listed.Content)
	}
	if listed.ToolIdentifier != DashboardIdentifier {
		t.Fatalf("alias ToolIdentifier = %q", listed.ToolIdentifier)
	}
	presets = executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "listWidgetPresets",
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if presets.Content != "No presets in this category." {
		t.Fatalf("empty presets = %q", presets.Content)
	}
}

func TestDashboardCreateAndUpdateDashboard(t *testing.T) {
	projectID := "prj_1"
	desc := "Launch monitoring"
	port := &fakeDashboardPort{
		createDashboardOutcome: DashboardSummary{
			ID: "d1", Title: "Launch", Description: &desc, ProjectID: &projectID,
		},
		updateDashboardOutcome: DashboardSummary{
			ID: "d1", Title: "Launch v2", Description: nil, ProjectID: &projectID,
		},
	}
	registry := newDashboardRegistry(t, port)

	created := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "createDashboard",
		Arguments:  mustArgs(t, map[string]any{"title": "  Launch  ", "description": "  Launch monitoring  "}),
		Scope:      dashboardScope(),
	})
	if port.title != "Launch" || port.description != "Launch monitoring" {
		t.Fatalf("create args = %q / %q", port.title, port.description)
	}
	if !strings.Contains(created.Content, `Created dashboard "Launch" (d1) in this project.`) {
		t.Fatalf("create content = %q", created.Content)
	}

	updated := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "updateDashboard",
		Arguments:  mustArgs(t, map[string]any{"dashboardId": "d1", "title": "Launch v2", "description": ""}),
		Scope:      dashboardScope(),
	})
	if port.dashboardID != "d1" || port.patch.Title == nil || *port.patch.Title != "Launch v2" ||
		port.patch.Description == nil || *port.patch.Description != "" {
		t.Fatalf("patch = %#v", port.patch)
	}
	if !strings.Contains(updated.Content, `Updated the title and description of dashboard "Launch v2" (d1).`) {
		t.Fatalf("update content = %q", updated.Content)
	}
	output := outputMap(t, updated)
	if output["description"] != nil || output["dashboardId"] != "d1" {
		t.Fatalf("update output = %#v", output)
	}
}

func TestDashboardWidgetDraftLifecycle(t *testing.T) {
	port := &fakeDashboardPort{
		presets: []DashboardWidgetPreset{{ID: "weatherNow", Category: "weather", Title: "Weather now"}},
		draftOutcome: DashboardWidgetDraft{
			WidgetID: "w1", Title: "Weather now", Version: 1, VersionID: "v1", Status: "draft",
		},
	}
	registry := newDashboardRegistry(t, port)

	created := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments: mustArgs(t, map[string]any{
			"title":       "Open bugs",
			"description": "Open bug count",
			"script":      "console.log('{}')",
			"runtime":     "node",
			"outputType":  "stat",
			"manifest":    map[string]any{"timeoutMs": 30000},
			"view":        map[string]any{"chart": "line"},
		}),
		Scope: dashboardScope(),
	})
	input := port.createDraftInput
	if input.Title == nil || *input.Title != "Open bugs" || input.Description == nil ||
		*input.Description != "Open bug count" || input.Content.Script == nil ||
		*input.Content.Script != "console.log('{}')" || input.Content.Runtime == nil ||
		*input.Content.Runtime != "node" || input.Content.OutputType == nil ||
		*input.Content.OutputType != "stat" || input.Content.Manifest == nil || input.Content.View == nil {
		t.Fatalf("create draft input = %#v", input)
	}
	if !strings.Contains(created.Content, `Created widget "Weather now" (w1) with draft v1 (draft), version id v1.`) {
		t.Fatalf("create draft content = %q", created.Content)
	}

	port.draftOutcome = DashboardWidgetDraft{
		WidgetID: "w2", Title: "Weather now", Version: 1, VersionID: "v1", Status: "draft",
	}
	fromPreset := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments:  mustArgs(t, map[string]any{"presetId": "weatherNow", "params": map[string]any{"CITY": "Hangzhou"}}),
		Scope:      dashboardScope(),
	})
	if port.createDraftInput.PresetID == nil || *port.createDraftInput.PresetID != "weatherNow" ||
		port.createDraftInput.Params["CITY"] != "Hangzhou" {
		t.Fatalf("preset draft input = %#v", port.createDraftInput)
	}
	if !strings.Contains(fromPreset.Content, " from preset weatherNow with draft v1") {
		t.Fatalf("preset content = %q", fromPreset.Content)
	}

	missing := executeErr(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments:  mustArgs(t, map[string]any{"title": "Only title"}),
		Scope:      dashboardScope(),
	})
	if missing.Code != ErrorCodeInvalidArguments {
		t.Fatalf("missing fields = %#v", missing)
	}
	unknown := executeErr(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "createWidgetDraft",
		Arguments:  mustArgs(t, map[string]any{"presetId": "nope"}),
		Scope:      dashboardScope(),
	})
	if unknown.Code != ErrorCodeInvalidArguments || !strings.Contains(unknown.Message, "unknown preset") {
		t.Fatalf("unknown preset = %#v", unknown)
	}

	port.draftOutcome = DashboardWidgetDraft{
		WidgetID: "w1", Version: 2, VersionID: "v2", Status: "draft", Reused: false,
	}
	saved := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments: mustArgs(t, map[string]any{
			"widgetId": "w1", "script": "console.log('2')", "changeNote": "fix",
		}),
		Scope: dashboardScope(),
	})
	if port.updateDraftInput.WidgetID != "w1" || port.updateDraftInput.ChangeNote == nil ||
		*port.updateDraftInput.ChangeNote != "fix" || port.updateDraftInput.Content.Script == nil ||
		*port.updateDraftInput.Content.Script != "console.log('2')" {
		t.Fatalf("update draft input = %#v", port.updateDraftInput)
	}
	if !strings.Contains(saved.Content, "Saved draft v2 (draft) (version id v2) for widget w1. Call dryRunWidget to execute it.") {
		t.Fatalf("saved content = %q", saved.Content)
	}

	port.draftOutcome = DashboardWidgetDraft{
		WidgetID: "w1", Version: 2, VersionID: "v2", Status: "draft", Reused: true,
	}
	reused := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "script": "console.log('2')"}),
		Scope:      dashboardScope(),
	})
	if !strings.Contains(reused.Content, "The content is identical to v2 (draft); no new draft was needed.") {
		t.Fatalf("reused content = %q", reused.Content)
	}

	metaOnly := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "updateWidgetDraft",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "title": "Renamed"}),
		Scope:      dashboardScope(),
	})
	if !strings.Contains(metaOnly.Content, "Updated widget w1's title/description. Script unchanged (current v2 (draft)).") {
		t.Fatalf("meta-only content = %q", metaOnly.Content)
	}
}

func TestDashboardDryRunApprovalAndFormatting(t *testing.T) {
	started := "2026-12-21T10:00:00Z"
	duration := 42.0
	exitCode := 0
	stdout := ""
	port := &fakeDashboardPort{
		runOutcome: DashboardWidgetRun{
			ID: "r1", VersionID: "v1", Status: "succeeded", Trigger: "preview",
			DurationMs: &duration, StartedAt: &started, ExitCode: &exitCode, Stdout: &stdout,
			Output: map[string]any{"type": "stat", "value": 12},
		},
	}
	registry := newDashboardRegistry(t, port)
	call := Call{
		Identifier: DashboardIdentifier,
		Action:     "dryRunWidget",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "versionId": "v1"}),
		Scope:      dashboardScope(),
	}
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInterventionRequired {
		t.Fatalf("unapproved code = %q", toolErr.Code)
	}
	if toolErr.Intervention == nil || toolErr.Intervention.Mode != InterventionAlways ||
		toolErr.Intervention.Type != "dashboard_dry_run_audit" {
		t.Fatalf("intervention metadata = %#v", toolErr.Intervention)
	}
	if port.lastAction != "" {
		t.Fatalf("port ran without approval: %q", port.lastAction)
	}

	call.Approved = true
	result := executeOK(t, registry, call)
	if port.widgetID != "w1" || port.versionID != "v1" {
		t.Fatalf("dry run args = %q %q", port.widgetID, port.versionID)
	}
	for _, fragment := range []string{
		"Dry run succeeded: run r1 · preview · succeeded · 42ms · 2026-12-21T10:00:00Z",
		`output (stat):`,
		`"value": 12`,
		"The draft works. Check the numbers are plausible, then call requestPublish.",
	} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("success content missing %q:\n%s", fragment, result.Content)
		}
	}
	output := outputMap(t, result)
	if output["runId"] != "r1" || output["status"] != "succeeded" || output["error"] != nil {
		t.Fatalf("output = %#v", output)
	}

	failedExit := 1
	stderr := "ReferenceError: city is not defined\n"
	port.runOutcome = DashboardWidgetRun{
		ID: "r2", VersionID: "v1", Status: "failed", Trigger: "preview",
		ExitCode: &failedExit, Stderr: &stderr,
		Error: &DashboardRunError{Code: "NON_ZERO_EXIT", Message: "script failed"},
	}
	failed := executeOK(t, registry, call)
	for _, fragment := range []string{
		"Dry run failed: run r2 · preview · failed",
		"error: [NON_ZERO_EXIT] script failed",
		"hint: The script failed; read stderr, fix the script and dry-run again.",
		"exit code: 1",
		"stderr:\nReferenceError: city is not defined",
		"Fix the script with updateWidgetDraft and dry-run again.",
	} {
		if !strings.Contains(failed.Content, fragment) {
			t.Fatalf("failed content missing %q:\n%s", fragment, failed.Content)
		}
	}
	failedOutput := outputMap(t, failed)
	if failedOutput["error"].(map[string]any)["code"] != "NON_ZERO_EXIT" {
		t.Fatalf("failed error state = %#v", failedOutput["error"])
	}

	port.runOutcome = DashboardWidgetRun{ID: "r3", Status: "partial"}
	partial := executeOK(t, registry, call)
	if !strings.Contains(partial.Content, "reported an incomplete result (meta.complete: false)") {
		t.Fatalf("partial content = %q", partial.Content)
	}
}

func TestDashboardPublishApprovalAndFormatting(t *testing.T) {
	schedule := "0 * * * *"
	firstRun := "failed"
	port := &fakeDashboardPort{
		publishOutcome: DashboardPublishResult{
			Version: 2, VersionID: "v2", SchedulePattern: &schedule, FirstRunStatus: &firstRun,
		},
	}
	registry := newDashboardRegistry(t, port)
	call := Call{
		Identifier: DashboardIdentifier,
		Action:     "requestPublish",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "versionId": "v2"}),
		Scope:      dashboardScope(),
	}
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInterventionRequired || toolErr.Intervention == nil ||
		toolErr.Intervention.Type != "dashboard_publish" {
		t.Fatalf("unapproved publish = %#v", toolErr)
	}
	if port.lastAction != "" {
		t.Fatalf("publish ran without approval")
	}

	call.Approved = true
	result := executeOK(t, registry, call)
	want := `The user approved: widget w1 v2 is live and refreshes on "0 * * * *". ` +
		`First live run: failed — inspect it with getWidgetRuns.`
	if result.Content != want {
		t.Fatalf("publish content = %q, want %q", result.Content, want)
	}
	output := outputMap(t, result)
	if output["version"] != 2 || output["versionId"] != "v2" || output["widgetId"] != "w1" ||
		output["schedulePattern"] != "0 * * * *" {
		t.Fatalf("publish output = %#v", output)
	}

	port.publishOutcome = DashboardPublishResult{Version: 3, VersionID: "v3"}
	manual := executeOK(t, registry, call)
	if manual.Content != "The user approved: widget w1 v3 is live (manual refresh only)." {
		t.Fatalf("manual publish content = %q", manual.Content)
	}
}

func TestDashboardAddWidgetUpdateDashboardAndRuns(t *testing.T) {
	projectID := "prj_1"
	port := &fakeDashboardPort{
		addOutcome:             DashboardSummary{ID: "d1", Title: "Launch", ProjectID: &projectID},
		createWithOutcome:      DashboardSummary{ID: "d2", Title: "New board", ProjectID: &projectID},
		updateDashboardOutcome: DashboardSummary{ID: "d1", Title: "Renamed", ProjectID: &projectID},
		listRunsOutcome: []DashboardWidgetRun{{
			ID: "r1", Status: "succeeded", Trigger: "schedule",
		}},
		getRunOutcome: &DashboardWidgetRun{
			ID: "r1", Status: "succeeded", Trigger: "schedule",
			Output: map[string]any{"type": "stat", "value": 1},
		},
	}
	registry := newDashboardRegistry(t, port)

	placed := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "addWidgetToDashboard",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "dashboardId": "d1"}),
		Scope:      dashboardScope(),
	})
	if port.dashboardID != "d1" || port.widgetID != "w1" ||
		!strings.Contains(placed.Content, `Placed widget w1 on "Launch".`) {
		t.Fatalf("add existing = %q, args = %q/%q", placed.Content, port.dashboardID, port.widgetID)
	}
	created := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "addWidgetToDashboard",
		Arguments: mustArgs(t, map[string]any{
			"widgetId": "w1", "newDashboardTitle": "  New board  ",
			"newDashboardDescription": "  Why  ",
		}),
		Scope: dashboardScope(),
	})
	if port.title != "New board" || port.description != "Why" ||
		!strings.Contains(created.Content, `Created dashboard "New board" (d2) and placed widget w1 on "New board".`) {
		t.Fatalf("add new = %q, args = %q/%q", created.Content, port.title, port.description)
	}
	if outputMap(t, created)["createdDashboard"] != true {
		t.Fatalf("createdDashboard state = %#v", outputMap(t, created))
	}

	renamed := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "updateDashboard",
		Arguments:  mustArgs(t, map[string]any{"dashboardId": "d1", "title": "Renamed"}),
		Scope:      dashboardScope(),
	})
	if renamed.Content != `Updated the title of dashboard "Renamed" (d1).` {
		t.Fatalf("rename content = %q", renamed.Content)
	}
	if port.patch.Title == nil || *port.patch.Title != "Renamed" || port.patch.Description != nil {
		t.Fatalf("rename patch = %#v", port.patch)
	}

	runs := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "getWidgetRuns",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "limit": 999}),
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if port.runLimit != dashboardMaxRunLimit {
		t.Fatalf("limit = %d, want %d", port.runLimit, dashboardMaxRunLimit)
	}
	executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "getWidgetRuns",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "limit": 10.9}),
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if port.runLimit != 10 {
		t.Fatalf("truncated limit = %d, want 10", port.runLimit)
	}
	if !strings.Contains(runs.Content, "Last 1 runs of widget w1 (newest first):") ||
		!strings.Contains(runs.Content, "- run r1 · schedule · succeeded") {
		t.Fatalf("runs content = %q", runs.Content)
	}

	detail := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "getWidgetRuns",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "runId": "r1"}),
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if port.runID != "r1" || !strings.Contains(detail.Content, `output (stat):`) {
		t.Fatalf("run detail = %q", detail.Content)
	}

	port.listRunsOutcome = nil
	empty := executeOK(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "getWidgetRuns",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1"}),
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if empty.Content != "Widget w1 has not run yet." {
		t.Fatalf("empty runs = %q", empty.Content)
	}
	port.getRunOutcome = nil
	notFound := executeErr(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "getWidgetRuns",
		Arguments:  mustArgs(t, map[string]any{"widgetId": "w1", "runId": "missing"}),
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if notFound.Code != ErrorCodeNotFound {
		t.Fatalf("missing run = %#v", notFound)
	}
}

func TestDashboardValidationPermissionsAndErrors(t *testing.T) {
	port := &fakeDashboardPort{}
	registry := newDashboardRegistry(t, port)
	longTitle := strings.Repeat("x", dashboardTitleMaxLength+1)
	longDesc := strings.Repeat("x", dashboardDescriptionMaxLength+1)

	invalidCalls := []Call{
		{Action: "listWidgetPresets", Arguments: mustArgs(t, map[string]any{"category": "nope"})},
		{Action: "createDashboard", Arguments: mustArgs(t, map[string]any{"title": "x"})},
		{Action: "createDashboard", Arguments: mustArgs(t, map[string]any{"title": longTitle, "description": "d"})},
		{Action: "createDashboard", Arguments: mustArgs(t, map[string]any{"title": "t", "description": longDesc})},
		{Action: "updateDashboard", Arguments: mustArgs(t, map[string]any{"dashboardId": "d1"})},
		{Action: "updateDashboard", Arguments: mustArgs(t, map[string]any{"dashboardId": "d1", "title": "  "})},
		{Action: "addWidgetToDashboard", Arguments: mustArgs(t, map[string]any{"widgetId": "w1"})},
		{Action: "addWidgetToDashboard", Arguments: mustArgs(t, map[string]any{"widgetId": "w1", "newDashboardTitle": longTitle})},
		{Action: "updateWidgetDraft", Arguments: mustArgs(t, map[string]any{})},
		{Action: "dryRunWidget", Arguments: mustArgs(t, map[string]any{"widgetId": "w1"})},
		{Action: "requestPublish", Arguments: mustArgs(t, map[string]any{"widgetId": "w1"})},
		{Action: "getWidgetRuns", Arguments: mustArgs(t, map[string]any{})},
	}
	for index, call := range invalidCalls {
		call.Identifier = DashboardIdentifier
		call.Scope = dashboardScope()
		call.Approved = true
		toolErr := executeErr(t, registry, call)
		if toolErr.Code != ErrorCodeInvalidArguments {
			t.Fatalf("invalid call %d (%s): code = %q (%s)", index, call.Action, toolErr.Code, toolErr.Message)
		}
	}

	readOnly := Call{
		Identifier: DashboardIdentifier,
		Action:     "createDashboard",
		Arguments:  mustArgs(t, map[string]any{"title": "Launch", "description": "d"}),
		Scope:      dashboardScope(PermissionDashboardRead),
	}
	if toolErr := executeErr(t, registry, readOnly); toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("write permission = %q", toolErr.Code)
	}
	writeOnly := Call{
		Identifier: DashboardIdentifier,
		Action:     "listDashboards",
		Scope:      dashboardScope(PermissionDashboardWrite),
	}
	if toolErr := executeErr(t, registry, writeOnly); toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("read permission = %q", toolErr.Code)
	}
	unauthenticated := writeOnly
	unauthenticated.Scope = Scope{Permissions: []string{PermissionDashboardRead}}
	if toolErr := executeErr(t, registry, unauthenticated); toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated = %q", toolErr.Code)
	}

	port.err = errors.New("dashboard store: pq: relation does not exist")
	toolErr := executeErr(t, registry, Call{
		Identifier: DashboardIdentifier,
		Action:     "listDashboards",
		Scope:      dashboardScope(PermissionDashboardRead),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("sanitized error = %#v", toolErr)
	}
}
