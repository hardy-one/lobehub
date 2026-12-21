package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	dashboardTitleMaxLength       = 200
	dashboardDescriptionMaxLength = 2000
	dashboardDefaultRunLimit      = 10
	dashboardMaxRunLimit          = 50
	dashboardLogExcerptChars      = 2000
	dashboardOutputExcerptChars   = 3000
)

// DashboardWidgetRef is one widget placed on a dashboard.
type DashboardWidgetRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// DashboardSummary is one dashboard with its placed widgets.
type DashboardSummary struct {
	Description *string              `json:"description"`
	ID          string               `json:"id"`
	ProjectID   *string              `json:"projectId"`
	Title       string               `json:"title"`
	Widgets     []DashboardWidgetRef `json:"widgets"`
}

// DashboardWidgetSummary is one widget owned by the current agent.
type DashboardWidgetSummary struct {
	DraftVersionID *string `json:"draftVersionId"`
	HasDraft       bool    `json:"hasDraft"`
	ID             string  `json:"id"`
	LastRunStatus  *string `json:"lastRunStatus"`
	Published      bool    `json:"published"`
	Title          string  `json:"title"`
}

// DashboardWidgetPreset is one installable preset summary.
type DashboardWidgetPreset struct {
	Category      string `json:"category"`
	Description   string `json:"description,omitempty"`
	ID            string `json:"id"`
	ParamsSummary string `json:"paramsSummary,omitempty"`
	Title         string `json:"title"`
}

// DashboardWidgetContent is the script + contract of one widget version.
// Omitted fields stay nil so updateWidgetDraft preserves the current draft.
type DashboardWidgetContent struct {
	Manifest   map[string]any
	OutputType *string
	Runtime    *string
	Script     *string
	View       map[string]any
}

// HasAny reports whether the patch touches the version content.
func (c DashboardWidgetContent) HasAny() bool {
	return c.Manifest != nil || c.OutputType != nil || c.Runtime != nil ||
		c.Script != nil || c.View != nil
}

// DashboardCreateWidgetDraftInput is the createWidgetDraft payload.
type DashboardCreateWidgetDraftInput struct {
	Content     DashboardWidgetContent
	Description *string
	Params      map[string]any
	PresetID    *string
	Title       *string
}

// DashboardUpdateWidgetDraftInput is the updateWidgetDraft payload.
type DashboardUpdateWidgetDraftInput struct {
	ChangeNote  *string
	Content     DashboardWidgetContent
	Description *string
	Title       *string
	WidgetID    string
}

// DashboardWidgetDraft is the created or saved draft identity.
type DashboardWidgetDraft struct {
	Reused    bool
	Status    string
	Title     string
	Version   int
	VersionID string
	WidgetID  string
}

// DashboardRunError is a classified script error.
type DashboardRunError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// DashboardWidgetRun is one dry-run or scheduled run record.
type DashboardWidgetRun struct {
	DurationMs *float64
	Error      *DashboardRunError
	ExitCode   *int
	FinishedAt *string
	ID         string
	Output     map[string]any
	StartedAt  *string
	Status     string
	Stderr     *string
	Stdout     *string
	Trigger    string
	VersionID  string
}

// DashboardPublishResult is the requestPublish result.
type DashboardPublishResult struct {
	FirstRunStatus  *string
	SchedulePattern *string
	Version         int
	VersionID       string
}

// DashboardPatch is the updateDashboard patch. A non-nil Description with an
// empty string clears the description, matching the baseline.
type DashboardPatch struct {
	Description *string
	Title       *string
}

// DashboardPort is the domain port consumed by the dashboard tool. It owns
// widget persistence, the preset catalog, sandboxed runs and connector/network
// access checks. Approval for dry runs and publishing is declared in the tool
// manifest.
type DashboardPort interface {
	ListDashboards(ctx context.Context, scope Scope) ([]DashboardSummary, error)
	ListWidgets(ctx context.Context, scope Scope) ([]DashboardWidgetSummary, error)
	ListWidgetPresets(ctx context.Context, scope Scope, category string) ([]DashboardWidgetPreset, error)
	CreateDashboard(ctx context.Context, scope Scope, title, description string) (DashboardSummary, error)
	UpdateDashboard(ctx context.Context, scope Scope, dashboardID string, patch DashboardPatch) (DashboardSummary, error)
	CreateWidgetDraft(ctx context.Context, scope Scope, input DashboardCreateWidgetDraftInput) (DashboardWidgetDraft, error)
	UpdateWidgetDraft(ctx context.Context, scope Scope, input DashboardUpdateWidgetDraftInput) (DashboardWidgetDraft, error)
	DryRunWidget(ctx context.Context, scope Scope, widgetID, versionID string) (DashboardWidgetRun, error)
	RequestPublish(ctx context.Context, scope Scope, widgetID, versionID string) (DashboardPublishResult, error)
	AddWidgetToDashboard(ctx context.Context, scope Scope, dashboardID, widgetID string) (DashboardSummary, error)
	CreateDashboardWithWidget(ctx context.Context, scope Scope, title, widgetID, description string) (DashboardSummary, error)
	GetRun(ctx context.Context, scope Scope, widgetID, runID string) (*DashboardWidgetRun, error)
	ListRuns(ctx context.Context, scope Scope, widgetID string, limit int) ([]DashboardWidgetRun, error)
}

// DashboardTool implements the in-process Tier 1 builtin-dashboard tool.
type DashboardTool struct {
	port DashboardPort
}

// NewDashboardTool builds the tool over port.
func NewDashboardTool(port DashboardPort) (*DashboardTool, error) {
	if port == nil {
		return nil, fmt.Errorf("dashboard tool requires a DashboardPort")
	}
	return &DashboardTool{port: port}, nil
}

// Manifest returns the dashboard manifest aligned with
// packages/builtin-tool-dashboard (including the legacy lobe-dashboard alias).
func (*DashboardTool) Manifest() Manifest { return dashboardManifest() }

// Execute dispatches one dashboard action.
func (t *DashboardTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "dashboard service is not configured")
	}
	switch inv.Action {
	case "listDashboards":
		return t.listDashboards(ctx, inv)
	case "listWidgetPresets":
		return t.listWidgetPresets(ctx, inv)
	case "createDashboard":
		return t.createDashboard(ctx, inv)
	case "createWidgetDraft":
		return t.createWidgetDraft(ctx, inv)
	case "updateWidgetDraft":
		return t.updateWidgetDraft(ctx, inv)
	case "dryRunWidget":
		return t.dryRunWidget(ctx, inv)
	case "requestPublish":
		return t.requestPublish(ctx, inv)
	case "addWidgetToDashboard":
		return t.addWidgetToDashboard(ctx, inv)
	case "updateDashboard":
		return t.updateDashboard(ctx, inv)
	case "getWidgetRuns":
		return t.getWidgetRuns(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown dashboard action %q", inv.Action))
	}
}

func (t *DashboardTool) listDashboards(ctx context.Context, inv Invocation) (ToolOutput, error) {
	dashboards, err := t.port.ListDashboards(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	widgets, err := t.port.ListWidgets(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	if dashboards == nil {
		dashboards = []DashboardSummary{}
	}
	if widgets == nil {
		widgets = []DashboardWidgetSummary{}
	}

	boardLines := make([]string, 0, len(dashboards))
	if len(dashboards) == 0 {
		boardLines = append(boardLines, "- none yet (addWidgetToDashboard with newDashboardTitle creates one)")
	}
	for _, board := range dashboards {
		placed := make([]string, 0, len(board.Widgets))
		for _, widget := range board.Widgets {
			placed = append(placed, fmt.Sprintf("\"%s\" (%s)", widget.Title, widget.ID))
		}
		level := ""
		if board.ProjectID != nil && *board.ProjectID != "" {
			level = " [project]"
		}
		description := " — no description"
		if board.Description != nil && *board.Description != "" {
			description = " — " + *board.Description
		}
		widgetText := "no widgets"
		if len(placed) > 0 {
			widgetText = strings.Join(placed, ", ")
		}
		boardLines = append(boardLines, fmt.Sprintf(
			"- \"%s\" (%s)%s%s: %s", board.Title, board.ID, level, description, widgetText,
		))
	}

	widgetLines := make([]string, 0, len(widgets))
	if len(widgets) == 0 {
		widgetLines = append(widgetLines, "- none yet")
	}
	for _, widget := range widgets {
		status := []string{"not published"}
		if widget.Published {
			status[0] = "published"
		}
		if widget.HasDraft {
			if widget.DraftVersionID != nil && *widget.DraftVersionID != "" {
				status = append(status, "draft version id "+*widget.DraftVersionID)
			} else {
				status = append(status, "has draft")
			}
		}
		if widget.LastRunStatus != nil && *widget.LastRunStatus != "" {
			status = append(status, "last run "+*widget.LastRunStatus)
		}
		widgetLines = append(widgetLines, fmt.Sprintf(
			"- \"%s\" (%s): %s", widget.Title, widget.ID, strings.Join(status, ", "),
		))
	}

	content := strings.Join([]string{
		fmt.Sprintf("Dashboards (%d):", len(dashboards)),
		strings.Join(boardLines, "\n"),
		"",
		fmt.Sprintf("Widgets owned by this agent (%d):", len(widgets)),
		strings.Join(widgetLines, "\n"),
	}, "\n")
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"dashboards": dashboards,
			"widgets":    widgets,
		},
	}, nil
}

func (t *DashboardTool) listWidgetPresets(ctx context.Context, inv Invocation) (ToolOutput, error) {
	category := strings.TrimSpace(stringArg(inv.Arguments, "category"))
	presets, err := t.port.ListWidgetPresets(ctx, inv.Scope, category)
	if err != nil {
		return ToolOutput{}, err
	}
	if presets == nil {
		presets = []DashboardWidgetPreset{}
	}
	if len(presets) == 0 {
		return ToolOutput{
			Content: "No presets in this category.",
			Output:  map[string]any{"presets": presets},
		}, nil
	}
	lines := []string{
		"Presets you can install with createWidgetDraft({presetId, params}); then dry-run, request publish and place it as usual:",
	}
	for _, preset := range presets {
		line := fmt.Sprintf("- %s [%s] %s", preset.ID, preset.Category, preset.Title)
		if preset.Description != "" {
			line += ": " + preset.Description
		}
		lines = append(lines, line)
		params := preset.ParamsSummary
		if params == "" {
			params = "none"
		}
		lines = append(lines, "  params: "+params)
	}
	return ToolOutput{
		Content: strings.Join(lines, "\n"),
		Output:  map[string]any{"presets": presets},
	}, nil
}

func (t *DashboardTool) createDashboard(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title := strings.TrimSpace(stringArg(inv.Arguments, "title"))
	if title == "" {
		return ToolOutput{}, actionError("createDashboard", "title", "is required")
	}
	description := strings.TrimSpace(stringArg(inv.Arguments, "description"))
	if err := validateDashboardMeta(title, description, "title", "description"); err != nil {
		return ToolOutput{}, actionError("createDashboard", "", err.Error())
	}
	board, err := t.port.CreateDashboard(ctx, inv.Scope, title, description)
	if err != nil {
		return ToolOutput{}, err
	}
	projectNote := ""
	if board.ProjectID != nil && *board.ProjectID != "" {
		projectNote = " in this project"
	}
	content := fmt.Sprintf(
		"Created dashboard \"%s\" (%s)%s. Place widgets on it with addWidgetToDashboard and dashboardId %s.",
		board.Title, board.ID, projectNote, board.ID,
	)
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"dashboardId": board.ID,
			"description": optionalStringValue(board.Description),
			"projectId":   optionalStringValue(board.ProjectID),
			"title":       board.Title,
		},
	}, nil
}

func (t *DashboardTool) createWidgetDraft(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title := optionalStringArg(inv.Arguments, "title")
	description := optionalStringArg(inv.Arguments, "description")
	presetID := optionalStringArg(inv.Arguments, "presetId")
	params := objectMapArg(inv.Arguments, "params")
	content, err := parseDashboardWidgetContent(inv.Arguments)
	if err != nil {
		return ToolOutput{}, actionError("createWidgetDraft", "", err.Error())
	}

	preset := ""
	if presetID != nil {
		preset = strings.TrimSpace(*presetID)
	}
	if preset == "" {
		if title == nil || description == nil ||
			content.Script == nil || strings.TrimSpace(*content.Script) == "" ||
			content.Runtime == nil || strings.TrimSpace(*content.Runtime) == "" ||
			content.OutputType == nil || strings.TrimSpace(*content.OutputType) == "" {
			return ToolOutput{}, actionError(
				"createWidgetDraft", "",
				"Pass title, description, script, runtime and outputType, or a presetId to install",
			)
		}
	} else {
		presets, err := t.port.ListWidgetPresets(ctx, inv.Scope, "")
		if err != nil {
			return ToolOutput{}, err
		}
		found := false
		for _, candidate := range presets {
			if candidate.ID == preset {
				found = true
				break
			}
		}
		if !found {
			return ToolOutput{}, actionError(
				"createWidgetDraft", "presetId",
				fmt.Sprintf("unknown preset %q; see listWidgetPresets", preset),
			)
		}
	}

	draft, err := t.port.CreateWidgetDraft(ctx, inv.Scope, DashboardCreateWidgetDraftInput{
		Content:     content,
		Description: description,
		Params:      params,
		PresetID:    presetID,
		Title:       title,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	presetNote := ""
	if preset != "" {
		presetNote = " from preset " + preset
	}
	contentText := fmt.Sprintf(
		"Created widget \"%s\" (%s)%s with draft v%d (%s), version id %s. Nothing runs yet — call dryRunWidget to execute it.",
		draft.Title, draft.WidgetID, presetNote, draft.Version, draft.Status, draft.VersionID,
	)
	return ToolOutput{
		Content: contentText,
		Output: map[string]any{
			"version":   draft.Version,
			"versionId": draft.VersionID,
			"widgetId":  draft.WidgetID,
		},
	}, nil
}

func (t *DashboardTool) updateWidgetDraft(ctx context.Context, inv Invocation) (ToolOutput, error) {
	widgetID, err := requiredStringArg(inv.Arguments, "widgetId")
	if err != nil {
		return ToolOutput{}, actionError("updateWidgetDraft", "widgetId", "is required")
	}
	content, err := parseDashboardWidgetContent(inv.Arguments)
	if err != nil {
		return ToolOutput{}, actionError("updateWidgetDraft", "", err.Error())
	}
	draft, err := t.port.UpdateWidgetDraft(ctx, inv.Scope, DashboardUpdateWidgetDraftInput{
		ChangeNote:  optionalStringArg(inv.Arguments, "changeNote"),
		Content:     content,
		Description: optionalStringArg(inv.Arguments, "description"),
		Title:       optionalStringArg(inv.Arguments, "title"),
		WidgetID:    widgetID,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	var contentText string
	switch {
	case !content.HasAny():
		contentText = fmt.Sprintf(
			"Updated widget %s's title/description. Script unchanged (current v%d (%s)).",
			widgetID, draft.Version, draft.Status,
		)
	case draft.Reused:
		contentText = fmt.Sprintf(
			"The content is identical to v%d (%s); no new draft was needed. Call dryRunWidget if it has not succeeded yet.",
			draft.Version, draft.Status,
		)
	default:
		contentText = fmt.Sprintf(
			"Saved draft v%d (%s) (version id %s) for widget %s. Call dryRunWidget to execute it.",
			draft.Version, draft.Status, draft.VersionID, widgetID,
		)
	}
	return ToolOutput{
		Content: contentText,
		Output: map[string]any{
			"version":   draft.Version,
			"versionId": draft.VersionID,
			"widgetId":  widgetID,
		},
	}, nil
}

func (t *DashboardTool) dryRunWidget(ctx context.Context, inv Invocation) (ToolOutput, error) {
	widgetID, err := requiredStringArg(inv.Arguments, "widgetId")
	if err != nil {
		return ToolOutput{}, actionError("dryRunWidget", "widgetId", "is required")
	}
	versionID, err := requiredStringArg(inv.Arguments, "versionId")
	if err != nil {
		return ToolOutput{}, actionError("dryRunWidget", "versionId", "is required")
	}
	run, err := t.port.DryRunWidget(ctx, inv.Scope, widgetID, versionID)
	if err != nil {
		return ToolOutput{}, err
	}
	next := "Fix the script with updateWidgetDraft and dry-run again."
	switch run.Status {
	case "succeeded":
		next = "The draft works. Check the numbers are plausible, then call requestPublish."
	case "partial":
		next = "The draft works but reported an incomplete result (meta.complete: false). " +
			"Make it complete if you can; otherwise tell the user what is missing before calling requestPublish."
	}
	content := strings.Join([]string{
		fmt.Sprintf("Dry run %s: %s", run.Status, formatDashboardRunHead(run)),
		formatDashboardRunDetail(run),
		next,
	}, "\n")
	var errorState any
	if run.Error != nil {
		errorState = map[string]any{"code": run.Error.Code, "message": run.Error.Message}
	}
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"durationMs": optionalFloatValue(run.DurationMs),
			"error":      errorState,
			"runId":      run.ID,
			"status":     run.Status,
			"versionId":  versionID,
			"widgetId":   widgetID,
		},
	}, nil
}

func (t *DashboardTool) requestPublish(ctx context.Context, inv Invocation) (ToolOutput, error) {
	widgetID, err := requiredStringArg(inv.Arguments, "widgetId")
	if err != nil {
		return ToolOutput{}, actionError("requestPublish", "widgetId", "is required")
	}
	versionID, err := requiredStringArg(inv.Arguments, "versionId")
	if err != nil {
		return ToolOutput{}, actionError("requestPublish", "versionId", "is required")
	}
	result, err := t.port.RequestPublish(ctx, inv.Scope, widgetID, versionID)
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf("The user approved: widget %s v%d is live", widgetID, result.Version)
	if result.SchedulePattern != nil && *result.SchedulePattern != "" {
		content += fmt.Sprintf(" and refreshes on \"%s\"", *result.SchedulePattern)
	} else {
		content += " (manual refresh only)"
	}
	content += "."
	if result.FirstRunStatus != nil && *result.FirstRunStatus != "" {
		status := *result.FirstRunStatus
		content += fmt.Sprintf(" First live run: %s", status)
		if status != "succeeded" && status != "partial" {
			content += " — inspect it with getWidgetRuns"
		}
		content += "."
	}
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"schedulePattern": optionalStringValue(result.SchedulePattern),
			"version":         result.Version,
			"versionId":       versionID,
			"widgetId":        widgetID,
		},
	}, nil
}

func (t *DashboardTool) addWidgetToDashboard(ctx context.Context, inv Invocation) (ToolOutput, error) {
	widgetID, err := requiredStringArg(inv.Arguments, "widgetId")
	if err != nil {
		return ToolOutput{}, actionError("addWidgetToDashboard", "widgetId", "is required")
	}
	dashboardID := strings.TrimSpace(stringArg(inv.Arguments, "dashboardId"))
	newTitle := strings.TrimSpace(stringArg(inv.Arguments, "newDashboardTitle"))
	newDescription := strings.TrimSpace(stringArg(inv.Arguments, "newDashboardDescription"))
	if dashboardID == "" && newTitle == "" {
		return ToolOutput{}, actionError(
			"addWidgetToDashboard", "",
			"Pass dashboardId (from listDashboards) or newDashboardTitle",
		)
	}
	if dashboardID == "" {
		if err := validateDashboardMeta(newTitle, newDescription, "newDashboardTitle", "newDashboardDescription"); err != nil {
			return ToolOutput{}, actionError("addWidgetToDashboard", "", err.Error())
		}
	}
	createdDashboard := dashboardID == ""
	var board DashboardSummary
	if createdDashboard {
		board, err = t.port.CreateDashboardWithWidget(ctx, inv.Scope, newTitle, widgetID, newDescription)
	} else {
		board, err = t.port.AddWidgetToDashboard(ctx, inv.Scope, dashboardID, widgetID)
	}
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf("Placed widget %s on \"%s\".", widgetID, board.Title)
	if createdDashboard {
		content = fmt.Sprintf("Created dashboard \"%s\" (%s) and placed widget %s on \"%s\".", board.Title, board.ID, widgetID, board.Title)
	}
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"createdDashboard": createdDashboard,
			"dashboardId":      board.ID,
			"dashboardTitle":   board.Title,
			"projectId":        optionalStringValue(board.ProjectID),
			"widgetId":         widgetID,
		},
	}, nil
}

func (t *DashboardTool) updateDashboard(ctx context.Context, inv Invocation) (ToolOutput, error) {
	dashboardID, err := requiredStringArg(inv.Arguments, "dashboardId")
	if err != nil {
		return ToolOutput{}, actionError("updateDashboard", "dashboardId", "is required")
	}
	titlePtr := optionalStringArg(inv.Arguments, "title")
	descriptionPtr := optionalStringArg(inv.Arguments, "description")
	if titlePtr == nil && descriptionPtr == nil {
		return ToolOutput{}, actionError("updateDashboard", "", "Pass title and/or description to change")
	}
	title := ""
	if titlePtr != nil {
		title = strings.TrimSpace(*titlePtr)
		if title == "" {
			return ToolOutput{}, actionError("updateDashboard", "title", "cannot be empty")
		}
	}
	description := ""
	if descriptionPtr != nil {
		description = strings.TrimSpace(*descriptionPtr)
	}
	if err := validateDashboardMeta(title, description, "title", "description"); err != nil {
		return ToolOutput{}, actionError("updateDashboard", "", err.Error())
	}
	patch := DashboardPatch{}
	if descriptionPtr != nil {
		trimmed := description
		patch.Description = &trimmed
	}
	if titlePtr != nil {
		patch.Title = &title
	}
	board, err := t.port.UpdateDashboard(ctx, inv.Scope, dashboardID, patch)
	if err != nil {
		return ToolOutput{}, err
	}
	changed := "title"
	switch {
	case titlePtr != nil && descriptionPtr != nil:
		changed = "title and description"
	case descriptionPtr != nil:
		changed = "description"
	}
	return ToolOutput{
		Content: fmt.Sprintf("Updated the %s of dashboard \"%s\" (%s).", changed, board.Title, dashboardID),
		Output: map[string]any{
			"dashboardId": dashboardID,
			"description": optionalStringValue(board.Description),
			"projectId":   optionalStringValue(board.ProjectID),
			"title":       board.Title,
		},
	}, nil
}

func (t *DashboardTool) getWidgetRuns(ctx context.Context, inv Invocation) (ToolOutput, error) {
	widgetID, err := requiredStringArg(inv.Arguments, "widgetId")
	if err != nil {
		return ToolOutput{}, actionError("getWidgetRuns", "widgetId", "is required")
	}
	if runID := strings.TrimSpace(stringArg(inv.Arguments, "runId")); runID != "" {
		run, err := t.port.GetRun(ctx, inv.Scope, widgetID, runID)
		if err != nil {
			return ToolOutput{}, err
		}
		if run == nil {
			return ToolOutput{}, NewError(ErrorCodeNotFound, "Run not found")
		}
		return ToolOutput{
			Content: strings.Join([]string{formatDashboardRunHead(*run), formatDashboardRunDetail(*run)}, "\n"),
			Output: map[string]any{
				"runs":     []map[string]any{dashboardRunState(*run)},
				"widgetId": widgetID,
			},
		}, nil
	}

	limit := dashboardDefaultRunLimit
	if value, ok := numberArg(inv.Arguments, "limit"); ok {
		limit = int(math.Trunc(value))
	}
	if limit < 1 {
		limit = 1
	}
	if limit > dashboardMaxRunLimit {
		limit = dashboardMaxRunLimit
	}
	runs, err := t.port.ListRuns(ctx, inv.Scope, widgetID, limit)
	if err != nil {
		return ToolOutput{}, err
	}
	states := make([]map[string]any, 0, len(runs))
	for _, run := range runs {
		states = append(states, dashboardRunState(run))
	}
	if len(runs) == 0 {
		return ToolOutput{
			Content: fmt.Sprintf("Widget %s has not run yet.", widgetID),
			Output:  map[string]any{"runs": states, "widgetId": widgetID},
		}, nil
	}
	lines := []string{fmt.Sprintf("Last %d runs of widget %s (newest first):", len(runs), widgetID)}
	for _, run := range runs {
		line := "- " + formatDashboardRunHead(run)
		if run.Error != nil {
			line += fmt.Sprintf(" — [%s] %s", run.Error.Code, run.Error.Message)
		}
		lines = append(lines, line)
	}
	lines = append(lines, "Pass runId for a run’s full output and logs.")
	return ToolOutput{
		Content: strings.Join(lines, "\n"),
		Output:  map[string]any{"runs": states, "widgetId": widgetID},
	}, nil
}

func dashboardRunState(run DashboardWidgetRun) map[string]any {
	var errorCode any
	if run.Error != nil {
		errorCode = run.Error.Code
	}
	return map[string]any{
		"durationMs": optionalFloatValue(run.DurationMs),
		"errorCode":  errorCode,
		"id":         run.ID,
		"startedAt":  optionalStringValue(run.StartedAt),
		"status":     run.Status,
		"trigger":    run.Trigger,
	}
}

func optionalStringValue(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func optionalFloatValue(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func formatDashboardRunHead(run DashboardWidgetRun) string {
	parts := []string{"run " + run.ID}
	if run.Trigger != "" {
		parts = append(parts, run.Trigger)
	}
	if run.Status != "" {
		parts = append(parts, run.Status)
	}
	if run.DurationMs != nil {
		parts = append(parts, fmt.Sprintf("%sms", formatArtboardNumber(*run.DurationMs)))
	}
	if run.StartedAt != nil && *run.StartedAt != "" {
		parts = append(parts, *run.StartedAt)
	}
	return strings.Join(parts, " · ")
}

func formatDashboardRunDetail(run DashboardWidgetRun) string {
	lines := make([]string, 0, 8)
	if run.Error != nil {
		lines = append(lines, fmt.Sprintf("error: [%s] %s", run.Error.Code, run.Error.Message))
		if hint := dashboardErrorHints[run.Error.Code]; hint != "" {
			lines = append(lines, "hint: "+hint)
		}
	}
	if run.ExitCode != nil {
		lines = append(lines, fmt.Sprintf("exit code: %d", *run.ExitCode))
	}
	if run.Output != nil {
		outputType, _ := run.Output["type"].(string)
		encoded, err := json.MarshalIndent(run.Output, "", "  ")
		if err == nil {
			lines = append(lines, fmt.Sprintf("output (%s):", outputType))
			lines = append(lines, dashboardHeadExcerpt(string(encoded), dashboardOutputExcerptChars))
		}
	}
	if run.Output == nil {
		stdout := dashboardTailExcerpt(run.Stdout, dashboardLogExcerptChars)
		if stdout == "" {
			lines = append(lines, "stdout: (empty)")
		} else {
			lines = append(lines, "stdout:\n"+stdout)
		}
	}
	if stderr := dashboardTailExcerpt(run.Stderr, dashboardLogExcerptChars); stderr != "" {
		lines = append(lines, "stderr:\n"+stderr)
	}
	return strings.Join(lines, "\n")
}

func dashboardTailExcerpt(text *string, max int) string {
	if text == nil || *text == "" {
		return ""
	}
	trimmed := strings.TrimRight(*text, " \t\r\n")
	runes := []rune(trimmed)
	if len(runes) <= max {
		return trimmed
	}
	return fmt.Sprintf("…(%d earlier chars omitted)\n%s", len(runes)-max, string(runes[len(runes)-max:]))
}

func dashboardHeadExcerpt(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return fmt.Sprintf("%s\n…(%d more chars)", string(runes[:max]), len(runes)-max)
}

func validateDashboardMeta(title, description, titleField, descriptionField string) error {
	if title != "" && utf8.RuneCountInString(title) > dashboardTitleMaxLength {
		return fmt.Errorf(
			"%s must be at most %d characters (got %d)",
			titleField, dashboardTitleMaxLength, utf8.RuneCountInString(title),
		)
	}
	if description != "" && utf8.RuneCountInString(description) > dashboardDescriptionMaxLength {
		return fmt.Errorf(
			"%s must be at most %d characters (got %d)",
			descriptionField, dashboardDescriptionMaxLength, utf8.RuneCountInString(description),
		)
	}
	return nil
}

func parseDashboardWidgetContent(args map[string]any) (DashboardWidgetContent, error) {
	content := DashboardWidgetContent{
		OutputType: optionalStringArg(args, "outputType"),
		Runtime:    optionalStringArg(args, "runtime"),
		Script:     optionalStringArg(args, "script"),
	}
	if raw, exists := args["manifest"]; exists && raw != nil {
		manifest, ok := raw.(map[string]any)
		if !ok {
			return DashboardWidgetContent{}, errors.New("manifest must be an object")
		}
		content.Manifest = manifest
	}
	if raw, exists := args["view"]; exists && raw != nil {
		view, ok := raw.(map[string]any)
		if !ok {
			return DashboardWidgetContent{}, errors.New("view must be an object")
		}
		content.View = view
	}
	return content, nil
}

var dashboardErrorHints = map[string]string{
	"CREDENTIALS_ERROR": "The platform could not read the connected credentials. Retry later; if it persists ask the user to reconnect the connector.",
	"EMPTY_OUTPUT":      "Print exactly one JSON document to stdout (logs belong on stderr).",
	"INVALID_JSON":      "stdout must contain only the JSON document — move every other print/echo to stderr.",
	"INVALID_OUTPUT":    "The JSON does not match the output contract for this outputType; compare field names and types with the contract.",
	"MISSING_ENV": "A declared variable could not be filled. If the message lists a connector's headers, set " +
		"manifest.env[].field to the right one; if it asks to add a host to manifest.network.allow, add exactly that host. " +
		"Only when it says to connect or reconnect a connector, tell the user which connector to connect for this agent " +
		"or workspace — never ask for the secret in chat.",
	"NON_ZERO_EXIT":          "The script failed; read stderr, fix the script and dry-run again.",
	"OUTPUT_TOO_LARGE":       "Trim the output: fewer rows / items / points (use view.limit for display).",
	"OUTPUT_TYPE_MISMATCH":   "The printed \"type\" differs from the widget outputType; align them.",
	"PARTIAL_OUTPUT":         "The script reported an incomplete result (meta.complete=false). Fine if intended; otherwise fix the failing source.",
	"SANDBOX_BAD_REQUEST":    "The sandbox rejected the request; check runtime and manifest.timeoutMs (max 120000).",
	"SANDBOX_BUSY":           "The account's sandbox slots stayed busy with other widget runs (already retried for a while). Not a script problem: wait a minute and dry-run again; do not change the script.",
	"SANDBOX_ERROR":          "The sandbox itself failed, not the script. Retry the dry run once.",
	"SANDBOX_NOT_CONFIGURED": "Script execution is not configured on this server. Tell the user; do not retry.",
	"SANDBOX_UNAUTHORIZED":   "The sandbox rejected the platform credentials. Tell the user; do not retry.",
	"TIMEOUT":                "The script exceeded its time limit; make it do less or raise manifest.timeoutMs.",
}
