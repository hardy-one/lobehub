package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

const (
	widgetScriptMaxBytes = 256 * 1024
	widgetChangeNoteMax  = 500
)

// WidgetRunRequest is the contract passed to a sandbox runner to execute one
// widget version. The runner is injected; a nil runner keeps dry-run
// unavailable instead of pretending a script executed.
type WidgetRunRequest struct {
	RunID       string
	WidgetID    string
	VersionID   string
	OperationID string
	Runtime     string
	Script      string
	OutputType  string
	Manifest    map[string]any
	View        map[string]any
}

// WidgetRunFailure is the classified script error returned by a runner.
type WidgetRunFailure struct {
	Code    string
	Message string
}

// WidgetRunOutcome is the sandbox runner's result for one preview/manual run.
type WidgetRunOutcome struct {
	Status     string
	DurationMs *int
	ExitCode   *int
	Output     map[string]any
	Stdout     *string
	Stderr     *string
	SandboxID  *string
	Error      *WidgetRunFailure
}

// WidgetRunExecutor is the sandbox runner port for widget dry runs and
// published refreshes. Sandbox provisioning and execution stay outside Go.
type WidgetRunExecutor interface {
	ExecuteWidgetRun(
		ctx context.Context,
		scope tools.Scope,
		request WidgetRunRequest,
	) (WidgetRunOutcome, error)
}

// WidgetPresetRecord is one authored preset available to the dashboard tool.
type WidgetPresetRecord struct {
	ID            string
	Category      string
	Title         string
	Description   string
	ParamsSummary string
	Runtime       string
	OutputType    string
	Script        string
	Manifest      map[string]any
	View          map[string]any
}

// WidgetPresetCatalog is the preset catalog port. The built-in presets live
// in packages/widget-spec (front-end/TS); a catalog adapter can populate this
// port later without inventing preset scripts in Go.
type WidgetPresetCatalog interface {
	ListWidgetPresets(
		ctx context.Context,
		scope tools.Scope,
		category string,
	) ([]WidgetPresetRecord, error)
	FindWidgetPreset(
		ctx context.Context,
		scope tools.Scope,
		id string,
	) (*WidgetPresetRecord, bool, error)
}

// DashboardAdapterOption customizes a DashboardAdapter.
type DashboardAdapterOption func(*DashboardAdapter)

// WithDashboardClock overrides the store clock.
func WithDashboardClock(now func() time.Time) DashboardAdapterOption {
	return func(a *DashboardAdapter) {
		if a != nil && now != nil {
			a.now = now
		}
	}
}

// WithWidgetRunExecutor injects the sandbox runner for widget dry runs.
func WithWidgetRunExecutor(executor WidgetRunExecutor) DashboardAdapterOption {
	return func(a *DashboardAdapter) {
		if a != nil {
			a.runner = executor
		}
	}
}

// WithWidgetPresetCatalog injects the widget preset catalog.
func WithWidgetPresetCatalog(catalog WidgetPresetCatalog) DashboardAdapterOption {
	return func(a *DashboardAdapter) {
		if a != nil {
			a.presets = catalog
		}
	}
}

// DashboardAdapter implements tools.DashboardPort over the workspace domain's
// PostgreSQL stores. Boards, widgets, draft versions and run records are real
// PG. Sandbox execution requires an injected WidgetRunExecutor; presets
// require an injected WidgetPresetCatalog; both fail closed when absent.
type DashboardAdapter struct {
	db      *sql.DB
	now     func() time.Time
	runner  WidgetRunExecutor
	presets WidgetPresetCatalog
}

var _ tools.DashboardPort = (*DashboardAdapter)(nil)

// NewDashboardAdapter builds the real dashboard tool port over db.
func NewDashboardAdapter(
	db *sql.DB,
	opts ...DashboardAdapterOption,
) *DashboardAdapter {
	adapter := &DashboardAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *DashboardAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: workspace database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func (a *DashboardAdapter) dashboardStore(scope tools.Scope) (*store.DashboardStore, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, err
	}
	return store.NewDashboardStore(a.db, store.DashboardStoreOptions{
		UserID: userID, WorkspaceID: workspaceID, Clock: a.now,
	}), nil
}

func mapDashboardToolError(err error) error {
	if err == nil {
		return nil
	}
	var toolErr *tools.Error
	if errors.As(err, &toolErr) {
		return err
	}
	switch {
	case errors.Is(err, store.ErrDashboardItemLimit):
		return tools.NewError(tools.ErrorCodeFailedPrecondition, "A dashboard holds at most 200 widgets")
	case errors.Is(err, store.ErrWidgetDryRunRequired):
		return tools.NewError(
			tools.ErrorCodeFailedPrecondition,
			"the draft has no usable dry run of this exact content yet; dry-run it before publishing",
		)
	case errors.Is(err, store.ErrDashboardLevelForbidden):
		return tools.NewError(
			tools.ErrorCodePermissionDenied,
			"Workspace-level dashboards are not available yet — create the dashboard inside a project instead",
		)
	case errors.Is(err, store.ErrWidgetPermissionDenied):
		return tools.NewError(tools.ErrorCodePermissionDenied, "Only the widget creator can change it")
	case errors.Is(err, store.ErrWidgetScopeMismatch):
		return tools.NewError(
			tools.ErrorCodeFailedPrecondition,
			"Widget belongs to a different workspace than the dashboard",
		)
	case errors.Is(err, store.ErrDashboardNotFound):
		return tools.NewError(tools.ErrorCodeNotFound, "Dashboard or widget not found")
	case errors.Is(err, store.ErrWidgetScopedNotFound):
		return tools.NewError(
			tools.ErrorCodeNotFound,
			"Widget not found in this conversation’s agent and project",
		)
	case errors.Is(err, store.ErrWidgetNotFound):
		return tools.NewError(tools.ErrorCodeNotFound, "Widget not found")
	case errors.Is(err, store.ErrWidgetVersionNotFound):
		return tools.NewError(tools.ErrorCodeNotFound, "Version not found")
	case errors.Is(err, store.ErrWidgetRunNotFound):
		return tools.NewError(tools.ErrorCodeNotFound, "Run not found")
	case errors.Is(err, store.ErrWidgetParentNotFound):
		return tools.NewError(tools.ErrorCodeNotFound, "Project or agent not found")
	case errors.Is(err, store.ErrDashboardInvalid), errors.Is(err, store.ErrWidgetInvalid),
		errors.Is(err, store.ErrInvalidInput):
		return fmt.Errorf("%w: %v", tools.ErrInvalidInput, err)
	default:
		return mapWorkspaceToolError(err)
	}
}

func widgetDraftFromRecord(
	widgetID string,
	version *store.WidgetVersionRecord,
	title string,
	reused bool,
) tools.DashboardWidgetDraft {
	return tools.DashboardWidgetDraft{
		WidgetID: widgetID, VersionID: version.ID,
		Version: int(version.Version), Status: version.Status,
		Title: title, Reused: reused,
	}
}

func (a *DashboardAdapter) dashboardsSummary(
	ctx context.Context,
	dashboardStore *store.DashboardStore,
	record store.DashboardRecord,
) (tools.DashboardSummary, error) {
	items, err := dashboardStore.ListDashboardItems(ctx, record.ID)
	if err != nil {
		return tools.DashboardSummary{}, err
	}
	widgets := make([]tools.DashboardWidgetRef, 0, len(items))
	for _, item := range items {
		widgets = append(widgets, tools.DashboardWidgetRef{
			ID: item.WidgetID, Title: item.Title,
		})
	}
	return tools.DashboardSummary{
		ID: record.ID, Title: record.Title, Description: record.Description,
		ProjectID: record.ProjectID, Widgets: widgets,
	}, nil
}

func dashboardOffered(record *store.DashboardRecord, scope tools.Scope) bool {
	if record == nil {
		return false
	}
	projectID := strings.TrimSpace(scope.ProjectID)
	if strings.TrimSpace(scope.WorkspaceID) == "" &&
		record.ProjectID == nil && record.AgentID == nil {
		return true
	}
	return projectID != "" && record.ProjectID != nil && *record.ProjectID == projectID
}

// ListDashboards implements tools.DashboardPort.
func (a *DashboardAdapter) ListDashboards(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.DashboardSummary, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return nil, err
	}
	records, err := dashboardStore.ListDashboards(ctx, scope.ProjectID, scope.AgentID)
	if err != nil {
		return nil, mapDashboardToolError(err)
	}
	summaries := make([]tools.DashboardSummary, 0, len(records))
	for _, record := range records {
		summary, err := a.dashboardsSummary(ctx, dashboardStore, record)
		if err != nil {
			return nil, mapDashboardToolError(err)
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

// ListWidgets implements tools.DashboardPort.
func (a *DashboardAdapter) ListWidgets(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.DashboardWidgetSummary, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return nil, err
	}
	records, err := dashboardStore.ListWidgets(ctx, scope.AgentID, scope.ProjectID)
	if err != nil {
		return nil, mapDashboardToolError(err)
	}
	widgets := make([]tools.DashboardWidgetSummary, 0, len(records))
	for _, record := range records {
		widgets = append(widgets, tools.DashboardWidgetSummary{
			ID: record.ID, Title: record.Title,
			DraftVersionID: record.DraftVersionID,
			HasDraft:       record.DraftVersionID != nil,
			Published:      record.PublishedVersionID != nil,
			LastRunStatus:  record.LastRunStatus,
		})
	}
	return widgets, nil
}

// ListWidgetPresets implements tools.DashboardPort.
func (a *DashboardAdapter) ListWidgetPresets(
	ctx context.Context,
	scope tools.Scope,
	category string,
) ([]tools.DashboardWidgetPreset, error) {
	if a == nil || a.presets == nil {
		return nil, fmt.Errorf(
			"%w: widget preset catalog is deferred (no preset adapter configured)",
			tools.ErrUnavailable,
		)
	}
	records, err := a.presets.ListWidgetPresets(ctx, scope, category)
	if err != nil {
		return nil, err
	}
	presets := make([]tools.DashboardWidgetPreset, 0, len(records))
	for _, record := range records {
		presets = append(presets, tools.DashboardWidgetPreset{
			ID: record.ID, Category: record.Category, Title: record.Title,
			Description: record.Description, ParamsSummary: record.ParamsSummary,
		})
	}
	return presets, nil
}

// CreateDashboard implements tools.DashboardPort.
func (a *DashboardAdapter) CreateDashboard(
	ctx context.Context,
	scope tools.Scope,
	title, description string,
) (tools.DashboardSummary, error) {
	if strings.TrimSpace(scope.WorkspaceID) != "" && strings.TrimSpace(scope.ProjectID) == "" {
		return tools.DashboardSummary{}, mapDashboardToolError(store.ErrDashboardLevelForbidden)
	}
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return tools.DashboardSummary{}, err
	}
	record, err := dashboardStore.CreateDashboard(ctx, store.DashboardCreateRecord{
		Title: title, Description: nonEmptyStringPointer(description),
		ProjectID: stringPointer(scope.ProjectID),
	})
	if err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	summary, err := a.dashboardsSummary(ctx, dashboardStore, *record)
	if err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	return summary, nil
}

// UpdateDashboard implements tools.DashboardPort.
func (a *DashboardAdapter) UpdateDashboard(
	ctx context.Context,
	scope tools.Scope,
	dashboardID string,
	patch tools.DashboardPatch,
) (tools.DashboardSummary, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return tools.DashboardSummary{}, err
	}
	record, err := dashboardStore.FindDashboard(ctx, dashboardID)
	if err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	if record == nil || record.UserID != scope.UserID || !dashboardOffered(record, scope) {
		return tools.DashboardSummary{}, tools.NewError(
			tools.ErrorCodeNotFound, "Dashboard not found or not editable",
		)
	}
	storePatch := store.DashboardNamePatch{Title: patch.Title}
	if patch.Description != nil {
		if *patch.Description == "" {
			storePatch.ClearDescription = true
		} else {
			storePatch.Description = patch.Description
		}
	}
	updated, err := dashboardStore.UpdateDashboard(ctx, dashboardID, storePatch)
	if err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	return tools.DashboardSummary{
		ID: updated.ID, Title: updated.Title, Description: updated.Description,
		ProjectID: updated.ProjectID, Widgets: []tools.DashboardWidgetRef{},
	}, nil
}

func validateWidgetContent(
	manifest map[string]any,
	outputType, runtime, script string,
	view map[string]any,
	changeNote *string,
) error {
	if strings.TrimSpace(script) == "" {
		return tools.NewError(tools.ErrorCodeInvalidArguments, "script is required for a widget draft")
	}
	if len(script) > widgetScriptMaxBytes {
		return tools.NewError(
			tools.ErrorCodeInvalidArguments,
			fmt.Sprintf("script must be at most %d characters", widgetScriptMaxBytes),
		)
	}
	switch strings.TrimSpace(runtime) {
	case "node", "python", "bash":
	default:
		return tools.NewError(tools.ErrorCodeInvalidArguments, "runtime must be node, python or bash")
	}
	switch strings.TrimSpace(outputType) {
	case "stat", "list", "series", "table", "data":
	default:
		return tools.NewError(
			tools.ErrorCodeInvalidArguments,
			"outputType must be stat, list, series, table or data",
		)
	}
	if changeNote != nil && utf8.RuneCountInString(*changeNote) > widgetChangeNoteMax {
		return tools.NewError(
			tools.ErrorCodeInvalidArguments,
			fmt.Sprintf("changeNote must be at most %d characters", widgetChangeNoteMax),
		)
	}
	_ = manifest
	_ = view
	return nil
}

// CreateWidgetDraft implements tools.DashboardPort.
func (a *DashboardAdapter) CreateWidgetDraft(
	ctx context.Context,
	scope tools.Scope,
	input tools.DashboardCreateWidgetDraftInput,
) (tools.DashboardWidgetDraft, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return tools.DashboardWidgetDraft{}, err
	}
	title := ""
	description := ""
	if input.Title != nil {
		title = strings.TrimSpace(*input.Title)
	}
	if input.Description != nil {
		description = strings.TrimSpace(*input.Description)
	}
	content := input.Content
	if input.PresetID != nil && strings.TrimSpace(*input.PresetID) != "" {
		if a.presets == nil {
			return tools.DashboardWidgetDraft{}, fmt.Errorf(
				"%w: widget preset catalog is deferred (no preset adapter configured)",
				tools.ErrUnavailable,
			)
		}
		preset, found, err := a.presets.FindWidgetPreset(ctx, scope, strings.TrimSpace(*input.PresetID))
		if err != nil {
			return tools.DashboardWidgetDraft{}, err
		}
		if !found || preset == nil {
			return tools.DashboardWidgetDraft{}, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("unknown preset %q; see listWidgetPresets", *input.PresetID),
			)
		}
		if title == "" {
			title = preset.Title
		}
		if description == "" {
			description = preset.Description
		}
		if content.Script == nil {
			script := preset.Script
			content.Script = &script
		}
		if content.Runtime == nil {
			runtime := preset.Runtime
			content.Runtime = &runtime
		}
		if content.OutputType == nil {
			outputType := preset.OutputType
			content.OutputType = &outputType
		}
		if content.Manifest == nil {
			content.Manifest = preset.Manifest
		}
		if content.View == nil {
			content.View = preset.View
		}
		if len(input.Params) > 0 && content.Manifest != nil {
			applied, err := applyWidgetPresetParams(content.Manifest, input.Params)
			if err != nil {
				return tools.DashboardWidgetDraft{}, err
			}
			content.Manifest = applied
		}
	}
	if title == "" {
		return tools.DashboardWidgetDraft{}, tools.NewError(
			tools.ErrorCodeInvalidArguments, "title is required",
		)
	}
	if content.Script == nil || content.Runtime == nil || content.OutputType == nil {
		return tools.DashboardWidgetDraft{}, tools.NewError(
			tools.ErrorCodeInvalidArguments,
			"Pass title, description, script, runtime and outputType, or a presetId to install",
		)
	}
	if err := validateWidgetContent(
		content.Manifest, *content.OutputType, *content.Runtime, *content.Script,
		content.View, nil,
	); err != nil {
		return tools.DashboardWidgetDraft{}, err
	}
	var draftRecord *store.WidgetVersionRecord
	err = dashboardStore.InTx(ctx, func(tx *store.DashboardStore) error {
		widget, err := tx.CreateWidget(ctx, store.WidgetCreateRecord{
			Title: title, Description: nonEmptyStringPointer(description),
			ProjectID: stringPointer(scope.ProjectID),
			AgentID:   stringPointer(scope.AgentID),
		})
		if err != nil {
			return err
		}
		draftRecord, _, err = tx.CreateWidgetVersion(ctx, widget.ID, a.versionSource(scope, store.WidgetVersionCreate{
			Runtime: *content.Runtime, Script: *content.Script,
			OutputType: *content.OutputType, Manifest: content.Manifest, View: content.View,
		}))
		return err
	})
	if err != nil {
		return tools.DashboardWidgetDraft{}, mapDashboardToolError(err)
	}
	return widgetDraftFromRecord(draftRecord.WidgetID, draftRecord, title, false), nil
}

var widgetParamDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func applyWidgetPresetParams(
	manifest map[string]any,
	values map[string]any,
) (map[string]any, error) {
	rawParams, ok := manifest["params"].([]any)
	if !ok || len(rawParams) == 0 {
		return manifest, nil
	}
	cloned := make(map[string]any, len(manifest))
	for key, value := range manifest {
		cloned[key] = value
	}
	params := make([]any, len(rawParams))
	copy(params, rawParams)
	for index, raw := range rawParams {
		param, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _ := param["name"].(string)
		value, exists := values[name]
		if !exists {
			continue
		}
		if issue := validateWidgetParamValue(param, value); issue != "" {
			return nil, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("Param %s %s", name, issue),
			)
		}
		clonedParam := make(map[string]any, len(param)+1)
		for key, existing := range param {
			clonedParam[key] = existing
		}
		clonedParam["value"] = value
		params[index] = clonedParam
	}
	cloned["params"] = params
	return cloned, nil
}

func validateWidgetParamValue(param map[string]any, value any) string {
	paramType, _ := param["type"].(string)
	switch paramType {
	case "number":
		if !isWidgetNumber(value) {
			return "must be a number"
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return "must be true or false"
		}
	case "date":
		text, ok := value.(string)
		if !ok || !widgetParamDatePattern.MatchString(text) {
			return "must be a YYYY-MM-DD date"
		}
	case "select":
		options, _ := param["options"].([]any)
		optionValues := make([]any, 0, len(options))
		for _, option := range options {
			if optionMap, ok := option.(map[string]any); ok {
				optionValues = append(optionValues, optionMap["value"])
			}
		}
		matched := false
		for _, candidate := range optionValues {
			if reflect.DeepEqual(candidate, value) {
				matched = true
				break
			}
		}
		if !matched {
			return "must be one of the options"
		}
	default:
		if _, ok := value.(string); !ok {
			return "must be text"
		}
	}
	return ""
}

func isWidgetNumber(value any) bool {
	switch numeric := value.(type) {
	case json.Number:
		converted, err := numeric.Float64()
		return err == nil && !math.IsNaN(converted) && !math.IsInf(converted, 0)
	case float64:
		return !math.IsNaN(numeric) && !math.IsInf(numeric, 0)
	case float32:
		return !math.IsNaN(float64(numeric)) && !math.IsInf(float64(numeric), 0)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	default:
		return false
	}
}

func (a *DashboardAdapter) versionSource(
	scope tools.Scope,
	input store.WidgetVersionCreate,
) store.WidgetVersionCreate {
	input.SourceType = "agent"
	input.SourceAgentID = stringPointer(scope.AgentID)
	input.SourceTopicID = stringPointer(scope.TopicID)
	input.SourceMessageID = stringPointer(scope.MessageID)
	input.SourceOperationID = stringPointer(scope.OperationID)
	return input
}

// UpdateWidgetDraft implements tools.DashboardPort.
func (a *DashboardAdapter) UpdateWidgetDraft(
	ctx context.Context,
	scope tools.Scope,
	input tools.DashboardUpdateWidgetDraftInput,
) (tools.DashboardWidgetDraft, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return tools.DashboardWidgetDraft{}, err
	}
	widget, err := dashboardStore.FindScopedWidget(
		ctx, input.WidgetID, scope.AgentID, scope.ProjectID,
	)
	if err != nil {
		return tools.DashboardWidgetDraft{}, mapDashboardToolError(err)
	}
	if widget == nil {
		return tools.DashboardWidgetDraft{}, mapDashboardToolError(store.ErrWidgetScopedNotFound)
	}
	if widget.UserID != scope.UserID {
		return tools.DashboardWidgetDraft{}, mapDashboardToolError(store.ErrWidgetPermissionDenied)
	}
	loadVersion := func(id *string) (*store.WidgetVersionRecord, error) {
		if id == nil || *id == "" {
			return nil, nil
		}
		version, err := dashboardStore.FindWidgetVersion(ctx, widget.ID, *id)
		if err != nil {
			return nil, err
		}
		return version, nil
	}
	var base *store.WidgetVersionRecord
	base, err = loadVersion(widget.DraftVersionID)
	if err != nil {
		return tools.DashboardWidgetDraft{}, mapDashboardToolError(err)
	}
	if base == nil {
		base, err = loadVersion(widget.PublishedVersionID)
		if err != nil {
			return tools.DashboardWidgetDraft{}, mapDashboardToolError(err)
		}
	}
	writeMeta := func() (*store.WidgetRecord, error) {
		patch := store.WidgetNamePatch{Title: input.Title}
		if input.Description != nil {
			if *input.Description == "" {
				patch.ClearDescription = true
			} else {
				patch.Description = input.Description
			}
		}
		if patch.Title == nil && patch.Description == nil && !patch.ClearDescription {
			return widget, nil
		}
		return dashboardStore.UpdateWidget(ctx, widget.ID, patch)
	}
	if !input.Content.HasAny() {
		if base == nil {
			return tools.DashboardWidgetDraft{}, tools.NewError(
				tools.ErrorCodeFailedPrecondition, "Widget has no version to keep",
			)
		}
		updated, err := writeMeta()
		if err != nil {
			return tools.DashboardWidgetDraft{}, mapDashboardToolError(err)
		}
		return widgetDraftFromRecord(widget.ID, base, updated.Title, false), nil
	}
	merged := store.WidgetVersionCreate{
		Runtime: "node", OutputType: "stat",
		Manifest: input.Content.Manifest, View: input.Content.View,
		ChangeNote: input.ChangeNote,
	}
	if base != nil {
		merged.Runtime = base.Runtime
		merged.OutputType = base.OutputType
		merged.Script = base.Script
		if input.Content.Manifest == nil {
			merged.Manifest = base.Manifest
		}
		if input.Content.View == nil {
			merged.View = base.View
		}
		parent := base.ID
		merged.ParentVersionID = &parent
	}
	if input.Content.Runtime != nil {
		merged.Runtime = *input.Content.Runtime
	}
	if input.Content.OutputType != nil {
		merged.OutputType = *input.Content.OutputType
	}
	if input.Content.Script != nil {
		merged.Script = *input.Content.Script
	}
	if err := validateWidgetContent(
		merged.Manifest, merged.OutputType, merged.Runtime, merged.Script,
		merged.View, merged.ChangeNote,
	); err != nil {
		return tools.DashboardWidgetDraft{}, err
	}
	version, reused, err := dashboardStore.CreateWidgetVersion(
		ctx, widget.ID, a.versionSource(scope, merged),
	)
	if err != nil {
		return tools.DashboardWidgetDraft{}, mapDashboardToolError(err)
	}
	updated, err := writeMeta()
	if err != nil {
		return tools.DashboardWidgetDraft{}, mapDashboardToolError(err)
	}
	return widgetDraftFromRecord(widget.ID, version, updated.Title, reused), nil
}

func (a *DashboardAdapter) requireScopedWidget(
	ctx context.Context,
	dashboardStore *store.DashboardStore,
	scope tools.Scope,
	widgetID string,
) (*store.WidgetRecord, error) {
	widget, err := dashboardStore.FindScopedWidget(
		ctx, widgetID, scope.AgentID, scope.ProjectID,
	)
	if err != nil {
		return nil, mapDashboardToolError(err)
	}
	if widget == nil {
		return nil, mapDashboardToolError(store.ErrWidgetScopedNotFound)
	}
	return widget, nil
}

// DryRunWidget implements tools.DashboardPort.
func (a *DashboardAdapter) DryRunWidget(
	ctx context.Context,
	scope tools.Scope,
	widgetID, versionID string,
) (tools.DashboardWidgetRun, error) {
	if a == nil || a.runner == nil {
		return tools.DashboardWidgetRun{}, fmt.Errorf(
			"%w: widget sandbox runner is deferred (no runner configured)",
			tools.ErrUnavailable,
		)
	}
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return tools.DashboardWidgetRun{}, err
	}
	widget, err := a.requireScopedWidget(ctx, dashboardStore, scope, widgetID)
	if err != nil {
		return tools.DashboardWidgetRun{}, err
	}
	if widget.UserID != scope.UserID {
		return tools.DashboardWidgetRun{}, mapDashboardToolError(store.ErrWidgetPermissionDenied)
	}
	version, err := dashboardStore.FindWidgetVersion(ctx, widgetID, versionID)
	if err != nil {
		return tools.DashboardWidgetRun{}, mapDashboardToolError(err)
	}
	if version == nil {
		return tools.DashboardWidgetRun{}, mapDashboardToolError(store.ErrWidgetVersionNotFound)
	}
	run, err := dashboardStore.StartWidgetRun(ctx, store.WidgetRunStart{
		WidgetID: widgetID, VersionID: versionID, Trigger: "preview",
		OperationID: nonEmptyStringPointer(scope.OperationID),
	})
	if err != nil {
		return tools.DashboardWidgetRun{}, mapDashboardToolError(err)
	}
	outcome, execErr := a.runner.ExecuteWidgetRun(ctx, scope, WidgetRunRequest{
		RunID: run.ID, WidgetID: widgetID, VersionID: versionID,
		OperationID: scope.OperationID, Runtime: version.Runtime,
		Script: version.Script, OutputType: version.OutputType,
		Manifest: version.Manifest, View: version.View,
	})
	if execErr != nil {
		_, _ = dashboardStore.FinishWidgetRun(ctx, run.ID, store.WidgetRunFinish{
			Status: "failed",
			Error: map[string]any{
				"code": "SANDBOX_ERROR", "message": "widget runner failed",
			},
		})
		return tools.DashboardWidgetRun{}, mapDashboardToolError(execErr)
	}
	finish := store.WidgetRunFinish{
		Status: outcome.Status, DurationMs: intToInt32(outcome.DurationMs),
		ExitCode: intToInt32(outcome.ExitCode), Output: outcome.Output,
		Stdout: outcome.Stdout, Stderr: outcome.Stderr, SandboxID: outcome.SandboxID,
	}
	if strings.TrimSpace(finish.Status) == "" {
		finish.Status = "failed"
	}
	if outcome.Error != nil {
		finish.Error = map[string]any{
			"code": outcome.Error.Code, "message": outcome.Error.Message,
		}
	}
	result, err := dashboardStore.FinishWidgetRun(ctx, run.ID, finish)
	if err != nil {
		return tools.DashboardWidgetRun{}, mapDashboardToolError(err)
	}
	return dashboardRunFromRecord(result.Run), nil
}

func intToInt32(value *int) *int32 {
	if value == nil {
		return nil
	}
	converted := int32(*value)
	return &converted
}

func formatDashboardTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func dashboardRunFromRecord(run *store.WidgetRunRecord) tools.DashboardWidgetRun {
	result := tools.DashboardWidgetRun{
		ID: run.ID, VersionID: run.VersionID, Trigger: run.Trigger,
		Status: run.Status, Output: run.Output, Stdout: run.Stdout, Stderr: run.Stderr,
	}
	if run.DurationMs != nil {
		value := float64(*run.DurationMs)
		result.DurationMs = &value
	}
	if run.ExitCode != nil {
		value := int(*run.ExitCode)
		result.ExitCode = &value
	}
	if !run.StartedAt.IsZero() {
		value := formatDashboardTime(run.StartedAt)
		result.StartedAt = &value
	}
	if run.FinishedAt != nil {
		value := formatDashboardTime(*run.FinishedAt)
		result.FinishedAt = &value
	}
	if len(run.Error) > 0 {
		code, _ := run.Error["code"].(string)
		message, _ := run.Error["message"].(string)
		result.Error = &tools.DashboardRunError{Code: code, Message: message}
	}
	return result
}

// RequestPublish implements tools.DashboardPort.
func (a *DashboardAdapter) RequestPublish(
	ctx context.Context,
	scope tools.Scope,
	widgetID, versionID string,
) (tools.DashboardPublishResult, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return tools.DashboardPublishResult{}, err
	}
	widget, err := a.requireScopedWidget(ctx, dashboardStore, scope, widgetID)
	if err != nil {
		return tools.DashboardPublishResult{}, err
	}
	if widget.UserID != scope.UserID {
		return tools.DashboardPublishResult{}, mapDashboardToolError(store.ErrWidgetPermissionDenied)
	}
	version, updatedWidget, err := dashboardStore.PublishWidgetVersion(ctx, widgetID, versionID)
	if err != nil {
		return tools.DashboardPublishResult{}, mapDashboardToolError(err)
	}
	result := tools.DashboardPublishResult{
		Version: int(version.Version), VersionID: version.ID,
		SchedulePattern: updatedWidget.SchedulePattern,
	}
	if a.runner != nil && updatedWidget.PublishedVersionID != nil {
		firstRun, runErr := a.runManual(ctx, scope, dashboardStore, updatedWidget, version)
		if runErr == nil && firstRun != nil {
			status := firstRun.Status
			result.FirstRunStatus = &status
		}
	}
	return result, nil
}

func (a *DashboardAdapter) runManual(
	ctx context.Context,
	scope tools.Scope,
	dashboardStore *store.DashboardStore,
	widget *store.WidgetRecord,
	version *store.WidgetVersionRecord,
) (*tools.DashboardWidgetRun, error) {
	run, err := dashboardStore.StartWidgetRun(ctx, store.WidgetRunStart{
		WidgetID: widget.ID, VersionID: version.ID, Trigger: "manual",
		OperationID: nonEmptyStringPointer(scope.OperationID),
	})
	if err != nil {
		return nil, err
	}
	outcome, execErr := a.runner.ExecuteWidgetRun(ctx, scope, WidgetRunRequest{
		RunID: run.ID, WidgetID: widget.ID, VersionID: version.ID,
		OperationID: scope.OperationID, Runtime: version.Runtime,
		Script: version.Script, OutputType: version.OutputType,
		Manifest: version.Manifest, View: version.View,
	})
	if execErr != nil {
		_, _ = dashboardStore.FinishWidgetRun(ctx, run.ID, store.WidgetRunFinish{
			Status: "failed",
			Error: map[string]any{
				"code": "SANDBOX_ERROR", "message": "widget runner failed",
			},
		})
		return nil, execErr
	}
	finish := store.WidgetRunFinish{
		Status: outcome.Status, DurationMs: intToInt32(outcome.DurationMs),
		ExitCode: intToInt32(outcome.ExitCode), Output: outcome.Output,
		Stdout: outcome.Stdout, Stderr: outcome.Stderr, SandboxID: outcome.SandboxID,
	}
	if strings.TrimSpace(finish.Status) == "" {
		finish.Status = "failed"
	}
	if outcome.Error != nil {
		finish.Error = map[string]any{
			"code": outcome.Error.Code, "message": outcome.Error.Message,
		}
	}
	finished, err := dashboardStore.FinishWidgetRun(ctx, run.ID, finish)
	if err != nil {
		return nil, err
	}
	mapped := dashboardRunFromRecord(finished.Run)
	return &mapped, nil
}

// AddWidgetToDashboard implements tools.DashboardPort.
func (a *DashboardAdapter) AddWidgetToDashboard(
	ctx context.Context,
	scope tools.Scope,
	dashboardID, widgetID string,
) (tools.DashboardSummary, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return tools.DashboardSummary{}, err
	}
	if _, err := a.requireScopedWidget(ctx, dashboardStore, scope, widgetID); err != nil {
		return tools.DashboardSummary{}, err
	}
	board, err := dashboardStore.FindDashboard(ctx, dashboardID)
	if err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	if board == nil || board.UserID != scope.UserID || !dashboardOffered(board, scope) {
		return tools.DashboardSummary{}, mapDashboardToolError(store.ErrDashboardNotFound)
	}
	if _, err := dashboardStore.AddDashboardItem(ctx, dashboardID, widgetID); err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	summary, err := a.dashboardsSummary(ctx, dashboardStore, *board)
	if err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	return summary, nil
}

// CreateDashboardWithWidget implements tools.DashboardPort.
func (a *DashboardAdapter) CreateDashboardWithWidget(
	ctx context.Context,
	scope tools.Scope,
	title, widgetID, description string,
) (tools.DashboardSummary, error) {
	if strings.TrimSpace(scope.WorkspaceID) != "" && strings.TrimSpace(scope.ProjectID) == "" {
		return tools.DashboardSummary{}, mapDashboardToolError(store.ErrDashboardLevelForbidden)
	}
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return tools.DashboardSummary{}, err
	}
	if _, err := a.requireScopedWidget(ctx, dashboardStore, scope, widgetID); err != nil {
		return tools.DashboardSummary{}, err
	}
	var board *store.DashboardRecord
	err = dashboardStore.InTx(ctx, func(tx *store.DashboardStore) error {
		created, err := tx.CreateDashboard(ctx, store.DashboardCreateRecord{
			Title: title, Description: nonEmptyStringPointer(description),
			ProjectID: stringPointer(scope.ProjectID),
		})
		if err != nil {
			return err
		}
		if _, err := tx.AddDashboardItem(ctx, created.ID, widgetID); err != nil {
			return err
		}
		board = created
		return nil
	})
	if err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	summary, err := a.dashboardsSummary(ctx, dashboardStore, *board)
	if err != nil {
		return tools.DashboardSummary{}, mapDashboardToolError(err)
	}
	return summary, nil
}

func nonEmptyStringPointer(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// GetRun implements tools.DashboardPort.
func (a *DashboardAdapter) GetRun(
	ctx context.Context,
	scope tools.Scope,
	widgetID, runID string,
) (*tools.DashboardWidgetRun, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return nil, err
	}
	if _, err := a.requireScopedWidget(ctx, dashboardStore, scope, widgetID); err != nil {
		return nil, err
	}
	run, err := dashboardStore.FindWidgetRun(ctx, widgetID, runID)
	if err != nil {
		return nil, mapDashboardToolError(err)
	}
	if run == nil {
		return nil, nil
	}
	mapped := dashboardRunFromRecord(run)
	return &mapped, nil
}

// ListRuns implements tools.DashboardPort.
func (a *DashboardAdapter) ListRuns(
	ctx context.Context,
	scope tools.Scope,
	widgetID string,
	limit int,
) ([]tools.DashboardWidgetRun, error) {
	dashboardStore, err := a.dashboardStore(scope)
	if err != nil {
		return nil, err
	}
	if _, err := a.requireScopedWidget(ctx, dashboardStore, scope, widgetID); err != nil {
		return nil, err
	}
	runs, err := dashboardStore.ListWidgetRuns(ctx, widgetID, limit)
	if err != nil {
		return nil, mapDashboardToolError(err)
	}
	mapped := make([]tools.DashboardWidgetRun, 0, len(runs))
	for index := range runs {
		mapped = append(mapped, dashboardRunFromRecord(&runs[index]))
	}
	return mapped, nil
}
