package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// A2UI catalog facts mirror @lobehub/a2ui/constants. Rendering stays in the
// SPA; Go only records the protocol constants in the persisted surface record.
const (
	A2UICatalogID = "https://lobehub.com/a2ui/catalog/v1"
	A2UIVersion   = "1.0"
)

// A2UIRenderInput is one renderUI call.
type A2UIRenderInput struct {
	Operations []map[string]any
}

// A2UICardDocsInput is one readCardDocs call.
type A2UICardDocsInput struct {
	Components []string
}

// A2UISandbox is the immutable sandbox description of a live surface.
type A2UISandbox struct {
	AllowedNetworkDomains []string
	Command               []string
	CredentialKeys        []string
	EntryFile             string
	Files                 map[string]string
	TimeoutMs             *float64
}

// A2UILiveSurfaceInput is one createLiveSurface call.
type A2UILiveSurfaceInput struct {
	Title        string
	Operations   []map[string]any
	OutputSchema map[string]any
	Presentation string
	Sandbox      A2UISandbox
}

// A2UIRepairLiveSurfaceInput is one repairLiveSurfaceScript call.
type A2UIRepairLiveSurfaceInput struct {
	SurfaceID string
	Sandbox   A2UISandbox
}

// A2UIRenderOutcome is the processor's verdict on a static card. OK=false
// carries the validation errors the model should fix.
type A2UIRenderOutcome struct {
	OK      bool
	Content string
	Surface map[string]any
	Errors  []string
}

// A2UILiveSurface is the snapshot returned by the live-surface delegate.
type A2UILiveSurface struct {
	ID           string
	Title        string
	Fallback     string
	Operations   []map[string]any
	LatestData   map[string]any
	Presentation string
}

// A2UILiveSurfaceFailure is a dry-run failure meant for the model (for
// example a script error or an output-schema mismatch). Infrastructure errors
// are returned as Go errors and stay classified/sanitized by the Registry.
type A2UILiveSurfaceFailure struct {
	Code    string
	Message string
	Details []string
	Stderr  string
}

// A2UILiveSurfaceOutcome is the live-surface delegate's result.
type A2UILiveSurfaceOutcome struct {
	OK      bool
	RunID   string
	Surface A2UILiveSurface
	Failure *A2UILiveSurfaceFailure
}

// A2UIPort is the domain port consumed by the A2UI tool. Implementations own
// catalog validation, card docs and the sandbox-backed live-surface workflow;
// the Go tool never pretends a card was validated when the port is absent.
type A2UIPort interface {
	RenderUI(ctx context.Context, scope Scope, input A2UIRenderInput) (A2UIRenderOutcome, error)
	ReadCardDocs(ctx context.Context, scope Scope, input A2UICardDocsInput) (string, error)
	CreateLiveSurface(ctx context.Context, scope Scope, input A2UILiveSurfaceInput) (A2UILiveSurfaceOutcome, error)
	RepairLiveSurfaceScript(ctx context.Context, scope Scope, input A2UIRepairLiveSurfaceInput) (A2UILiveSurfaceOutcome, error)
}

// A2UITool implements the in-process Tier 1 lobe-a2ui tool.
type A2UITool struct {
	port A2UIPort
}

// NewA2UITool builds the tool over port.
func NewA2UITool(port A2UIPort) (*A2UITool, error) {
	if port == nil {
		return nil, fmt.Errorf("a2ui tool requires an A2UIPort")
	}
	return &A2UITool{port: port}, nil
}

// Manifest returns the A2UI manifest aligned with packages/builtin-tool-a2ui.
func (*A2UITool) Manifest() Manifest { return a2uiManifest() }

// Execute dispatches one A2UI action.
func (t *A2UITool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "a2ui service is not configured")
	}
	switch inv.Action {
	case "renderUI":
		return t.renderUI(ctx, inv)
	case "readCardDocs":
		return t.readCardDocs(ctx, inv)
	case "createLiveSurface":
		return t.createLiveSurface(ctx, inv)
	case "repairLiveSurfaceScript":
		return t.repairLiveSurfaceScript(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown a2ui action %q", inv.Action))
	}
}

func (t *A2UITool) renderUI(ctx context.Context, inv Invocation) (ToolOutput, error) {
	raw, exists := inv.Arguments["operations"]
	if !exists {
		return ToolOutput{}, actionError("renderUI", "operations", "is required")
	}
	operations, err := parseA2UIOperations(raw)
	if err != nil {
		return ToolOutput{}, actionError("renderUI", "operations", err.Error())
	}
	outcome, err := t.port.RenderUI(ctx, inv.Scope, A2UIRenderInput{Operations: operations})
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		message := outcome.Content
		if message == "" {
			message = "The card was not drawn. Fix these and call renderUI again:\n- " +
				strings.Join(outcome.Errors, "\n- ")
		}
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, message)
	}
	content := outcome.Content
	if content == "" {
		content = "Card drawn and shown to the user."
	}
	return ToolOutput{
		Content: content,
		Output:  map[string]any{"surface": outcome.Surface},
	}, nil
}

func (t *A2UITool) readCardDocs(ctx context.Context, inv Invocation) (ToolOutput, error) {
	components := stringSliceArg(inv.Arguments, "components")
	if len(components) == 0 {
		return ToolOutput{
			Content: "Name the components or functions to read, from the index.",
		}, nil
	}
	if len(components) > 8 {
		components = components[:8]
	}
	content, err := t.port.ReadCardDocs(ctx, inv.Scope, A2UICardDocsInput{Components: components})
	if err != nil {
		return ToolOutput{}, err
	}
	if strings.TrimSpace(content) == "" {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "card documentation is unavailable")
	}
	return ToolOutput{
		Content: content,
	}, nil
}

func (t *A2UITool) createLiveSurface(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title, err := requiredStringArg(inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, actionError("createLiveSurface", "title", "is required")
	}
	rawOperations, exists := inv.Arguments["operations"]
	if !exists {
		return ToolOutput{}, actionError("createLiveSurface", "operations", "is required")
	}
	operations, err := parseA2UIOperations(rawOperations)
	if err != nil {
		return ToolOutput{}, actionError("createLiveSurface", "operations", err.Error())
	}
	outputSchema := objectMapArg(inv.Arguments, "outputSchema")
	if outputSchema == nil {
		return ToolOutput{}, actionError("createLiveSurface", "outputSchema", "must be an object")
	}
	sandboxRaw := objectMapArg(inv.Arguments, "sandbox")
	sandbox, err := parseA2UISandbox(sandboxRaw)
	if err != nil {
		return ToolOutput{}, actionError("createLiveSurface", "sandbox", err.Error())
	}
	presentation := ""
	if value := optionalStringArg(inv.Arguments, "presentation"); value != nil {
		if *value != "inline" && *value != "full" {
			return ToolOutput{}, actionError("createLiveSurface", "presentation", "must be inline or full")
		}
		presentation = *value
	}

	outcome, err := t.port.CreateLiveSurface(ctx, inv.Scope, A2UILiveSurfaceInput{
		Title:        strings.TrimSpace(title),
		Operations:   operations,
		OutputSchema: outputSchema,
		Presentation: presentation,
		Sandbox:      sandbox,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, a2uiLiveSurfaceError("LiveSurface dry-run failed", outcome.Failure)
	}
	surface := outcome.Surface
	record := map[string]any{
		"catalogId":  A2UICatalogID,
		"fallback":   surface.Fallback,
		"operations": a2uiSurfaceOperations(surface),
		"surfaceId":  surface.ID,
		"title":      surface.Title,
		"version":    A2UIVersion,
	}
	if surface.Presentation != "" {
		record["presentation"] = surface.Presentation
	}
	content := fmt.Sprintf(
		"Live report \"%s\" created (surfaceId: %s, runId: %s). %s",
		surface.Title, surface.ID, outcome.RunID, surface.Fallback,
	)
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"liveSurfaceId": surface.ID,
			"surface":       record,
		},
	}, nil
}

func (t *A2UITool) repairLiveSurfaceScript(ctx context.Context, inv Invocation) (ToolOutput, error) {
	surfaceID, err := requiredStringArg(inv.Arguments, "surfaceId")
	if err != nil {
		return ToolOutput{}, actionError("repairLiveSurfaceScript", "surfaceId", "is required")
	}
	sandbox, err := parseA2UISandbox(objectMapArg(inv.Arguments, "sandbox"))
	if err != nil {
		return ToolOutput{}, actionError("repairLiveSurfaceScript", "sandbox", err.Error())
	}
	outcome, err := t.port.RepairLiveSurfaceScript(ctx, inv.Scope, A2UIRepairLiveSurfaceInput{
		SurfaceID: strings.TrimSpace(surfaceID),
		Sandbox:   sandbox,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, a2uiLiveSurfaceError("Script repair dry-run failed", outcome.Failure)
	}
	surface := outcome.Surface
	content := fmt.Sprintf(
		"Repaired script for LiveSurface \"%s\" (%s); verified run %s passed all checks.",
		surface.Title, surface.ID, outcome.RunID,
	)
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"liveSurfaceId": surface.ID,
			"runId":         outcome.RunID,
		},
	}, nil
}

func a2uiSurfaceOperations(surface A2UILiveSurface) []map[string]any {
	operations := make([]map[string]any, 0, len(surface.Operations)+1)
	operations = append(operations, surface.Operations...)
	if surface.LatestData != nil {
		operations = append(operations, map[string]any{
			"updateDataModel": map[string]any{
				"path":      "/",
				"surfaceId": surface.ID,
				"value":     surface.LatestData,
			},
			"version": A2UIVersion,
		})
	}
	return operations
}

func a2uiLiveSurfaceError(prefix string, failure *A2UILiveSurfaceFailure) *Error {
	if failure == nil {
		return NewError(ErrorCodeFailedPrecondition, prefix)
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "%s (%s): %s", prefix, failure.Code, failure.Message)
	if len(failure.Details) > 0 {
		builder.WriteString("\nDetails:\n")
		for _, line := range failure.Details {
			fmt.Fprintf(&builder, "- %s\n", line)
		}
	}
	if failure.Stderr != "" {
		builder.WriteString("\nstderr:\n")
		builder.WriteString(failure.Stderr)
	}
	return NewError(ErrorCodeFailedPrecondition, strings.TrimRight(builder.String(), "\n"))
}

func parseA2UIOperations(raw any) ([]map[string]any, error) {
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("must be an array of objects")
	}
	operations := make([]map[string]any, 0, len(list))
	for index, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("[%d] must be an object", index)
		}
		operations = append(operations, obj)
	}
	return operations, nil
}

func parseA2UISandbox(raw map[string]any) (A2UISandbox, error) {
	if raw == nil {
		return A2UISandbox{}, errors.New("must be an object")
	}
	entryFile, err := requiredStringArg(raw, "entryFile")
	if err != nil {
		return A2UISandbox{}, errors.New("entryFile is required")
	}
	command := stringSliceArg(raw, "command")
	if len(command) == 0 {
		return A2UISandbox{}, errors.New("command must be a non-empty array of strings")
	}
	filesRaw := objectMapArg(raw, "files")
	if filesRaw == nil {
		return A2UISandbox{}, errors.New("files must be an object")
	}
	files := make(map[string]string, len(filesRaw))
	for path, value := range filesRaw {
		content, ok := value.(string)
		if !ok {
			return A2UISandbox{}, fmt.Errorf("files[%q] must be a string", path)
		}
		files[path] = content
	}
	return A2UISandbox{
		AllowedNetworkDomains: stringSliceArg(raw, "allowedNetworkDomains"),
		Command:               command,
		CredentialKeys:        stringSliceArg(raw, "credentialKeys"),
		EntryFile:             entryFile,
		Files:                 files,
		TimeoutMs:             optionalNumberArg(raw, "timeoutMs"),
	}, nil
}
