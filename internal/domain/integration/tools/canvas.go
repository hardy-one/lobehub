package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// CanvasFileWrite is one whole-file write of a Canvas project.
type CanvasFileWrite struct {
	Content  string
	Encoding string
	FileRef  string
	Path     string
}

// CanvasFileEdit is one exact-text edit of a Canvas file.
type CanvasFileEdit struct {
	NewText string
	OldText string
	Path    string
}

// CanvasCreateInput is the createCanvas payload.
type CanvasCreateInput struct {
	Description *string
	Files       []CanvasFileWrite
	Title       string
}

// CanvasUpdateInput is the updateCanvas payload.
type CanvasUpdateInput struct {
	CanvasID    string
	Deletes     []string
	Description *string
	Edits       []CanvasFileEdit
	Title       *string
	Writes      []CanvasFileWrite
}

// CanvasReadInput is the readCanvas payload.
type CanvasReadInput struct {
	CanvasID string
	Paths    []string
}

// CanvasIssue is one validation problem in a rejected save.
type CanvasIssue struct {
	File    string
	Line    *int
	Message string
	Rule    string
}

// CanvasSaveOutcome is the create/update result.
type CanvasSaveOutcome struct {
	CanvasID    string
	Description *string
	Error       string
	FileCount   int
	Issues      []CanvasIssue
	Metadata    map[string]any
	OK          bool
	Title       string
}

// CanvasFileSummary is one file of a Canvas.
type CanvasFileSummary struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// CanvasTextFile is one text file returned by readCanvas.
type CanvasTextFile struct {
	Content string
	Path    string
}

// CanvasReadOutcome is the readCanvas result.
type CanvasReadOutcome struct {
	CanvasID    string
	Description *string
	Files       []CanvasFileSummary
	Texts       []CanvasTextFile
	Title       *string
}

// CanvasSummary is one entry of listCanvases.
type CanvasSummary struct {
	CanvasID    string  `json:"canvasId"`
	Description *string `json:"description"`
	Title       *string `json:"title"`
	UpdatedAt   string  `json:"updatedAt"`
}

// CanvasPort is the domain port consumed by the canvas tool. Implementations
// own the component reference, project validation, versioned files and the
// conversation-scoped "guide read" flag; the tool owns argument validation
// and model-facing result formatting.
type CanvasPort interface {
	ReadGuide(ctx context.Context, scope Scope) (string, error)
	HasReadGuide(ctx context.Context, scope Scope) (bool, error)
	Create(ctx context.Context, scope Scope, input CanvasCreateInput) (CanvasSaveOutcome, error)
	Update(ctx context.Context, scope Scope, input CanvasUpdateInput) (CanvasSaveOutcome, error)
	Read(ctx context.Context, scope Scope, input CanvasReadInput) (*CanvasReadOutcome, error)
	List(ctx context.Context, scope Scope) ([]CanvasSummary, error)
}

// CanvasTool implements the in-process Tier 1 lobe-canvas tool.
type CanvasTool struct {
	port CanvasPort
}

// NewCanvasTool builds the tool over port.
func NewCanvasTool(port CanvasPort) (*CanvasTool, error) {
	if port == nil {
		return nil, fmt.Errorf("canvas tool requires a CanvasPort")
	}
	return &CanvasTool{port: port}, nil
}

// Manifest returns the canvas manifest aligned with
// packages/builtin-tool-canvas.
func (*CanvasTool) Manifest() Manifest { return canvasManifest() }

// Execute dispatches one canvas action.
func (t *CanvasTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "canvas service is not configured")
	}
	switch inv.Action {
	case "readCanvasGuide":
		return t.readGuide(ctx, inv)
	case "createCanvas":
		return t.create(ctx, inv)
	case "updateCanvas":
		return t.update(ctx, inv)
	case "readCanvas":
		return t.read(ctx, inv)
	case "listCanvases":
		return t.list(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown canvas action %q", inv.Action))
	}
}

func (t *CanvasTool) readGuide(ctx context.Context, inv Invocation) (ToolOutput, error) {
	guide, err := t.port.ReadGuide(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	if strings.TrimSpace(guide) == "" {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "canvas guide is unavailable")
	}
	return ToolOutput{
		Content: guide,
		Output:  map[string]any{"guideRead": true},
	}, nil
}

func (t *CanvasTool) create(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title, err := requiredStringArg(inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, actionError("createCanvas", "title", "is required")
	}
	rawFiles, exists := inv.Arguments["files"]
	if !exists {
		return ToolOutput{}, actionError("createCanvas", "files", "is required")
	}
	files, err := parseCanvasFileWriteList(rawFiles)
	if err != nil {
		return ToolOutput{}, actionError("createCanvas", "files", err.Error())
	}
	if ok, err := t.requireGuide(ctx, inv.Scope); err != nil {
		return ToolOutput{}, err
	} else if !ok {
		return ToolOutput{}, canvasGuideRequiredError()
	}
	outcome, err := t.port.Create(ctx, inv.Scope, CanvasCreateInput{
		Description: optionalStringArg(inv.Arguments, "description"),
		Files:       files,
		Title:       title,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return finishCanvasSave(outcome)
}

func (t *CanvasTool) update(ctx context.Context, inv Invocation) (ToolOutput, error) {
	canvasID, err := requiredStringArg(inv.Arguments, "canvasId")
	if err != nil {
		return ToolOutput{}, actionError("updateCanvas", "canvasId", "is required")
	}
	var writes []CanvasFileWrite
	if raw, exists := inv.Arguments["writes"]; exists {
		writes, err = parseCanvasFileWriteList(raw)
		if err != nil {
			return ToolOutput{}, actionError("updateCanvas", "writes", err.Error())
		}
	}
	edits, err := parseCanvasFileEdits(inv.Arguments["edits"])
	if err != nil {
		return ToolOutput{}, actionError("updateCanvas", "edits", err.Error())
	}
	if ok, err := t.requireGuide(ctx, inv.Scope); err != nil {
		return ToolOutput{}, err
	} else if !ok {
		return ToolOutput{}, canvasGuideRequiredError()
	}
	outcome, err := t.port.Update(ctx, inv.Scope, CanvasUpdateInput{
		CanvasID:    canvasID,
		Deletes:     stringSliceArg(inv.Arguments, "deletes"),
		Description: optionalStringArg(inv.Arguments, "description"),
		Edits:       edits,
		Title:       optionalStringArg(inv.Arguments, "title"),
		Writes:      writes,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return finishCanvasSave(outcome)
}

func (t *CanvasTool) read(ctx context.Context, inv Invocation) (ToolOutput, error) {
	canvasID, err := requiredStringArg(inv.Arguments, "canvasId")
	if err != nil {
		return ToolOutput{}, actionError("readCanvas", "canvasId", "is required")
	}
	canvas, err := t.port.Read(ctx, inv.Scope, CanvasReadInput{
		CanvasID: canvasID,
		Paths:    stringSliceArg(inv.Arguments, "paths"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if canvas == nil {
		return ToolOutput{}, NewError(ErrorCodeNotFound, fmt.Sprintf(
			"Canvas \"%s\" was not found. Call listCanvases to see the available ones.", canvasID,
		))
	}
	title := "Untitled"
	if canvas.Title != nil && *canvas.Title != "" {
		title = *canvas.Title
	}
	files := make([]string, 0, len(canvas.Files))
	for _, file := range canvas.Files {
		files = append(files, fmt.Sprintf("- %s (%d bytes)", file.Path, file.Size))
	}
	texts := make([]string, 0, len(canvas.Texts))
	for _, file := range canvas.Texts {
		texts = append(texts, fmt.Sprintf("<file path=\"%s\">\n%s\n</file>", file.Path, file.Content))
	}
	content := fmt.Sprintf(
		"Canvas %s: %s\n\nFiles:\n%s\n\n%s",
		canvas.CanvasID, title, strings.Join(files, "\n"), strings.Join(texts, "\n\n"),
	)
	if canvas.Files == nil {
		canvas.Files = []CanvasFileSummary{}
	}
	return ToolOutput{
		Content: strings.TrimSpace(content),
		Output: map[string]any{
			"canvasId": canvas.CanvasID,
			"files":    canvas.Files,
		},
	}, nil
}

func (t *CanvasTool) list(ctx context.Context, inv Invocation) (ToolOutput, error) {
	canvases, err := t.port.List(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	if canvases == nil {
		canvases = []CanvasSummary{}
	}
	if len(canvases) == 0 {
		return ToolOutput{
			Content: "No canvases yet.",
			Output:  map[string]any{"canvases": canvases},
		}, nil
	}
	lines := make([]string, 0, len(canvases))
	for _, canvas := range canvases {
		title := "Untitled"
		if canvas.Title != nil && *canvas.Title != "" {
			title = *canvas.Title
		}
		line := fmt.Sprintf("- %s: %s", canvas.CanvasID, title)
		if canvas.Description != nil && *canvas.Description != "" {
			line += " — " + *canvas.Description
		}
		line += fmt.Sprintf(" (updated %s)", canvas.UpdatedAt)
		lines = append(lines, line)
	}
	return ToolOutput{
		Content: strings.Join(lines, "\n"),
		Output:  map[string]any{"canvases": canvases},
	}, nil
}

func (t *CanvasTool) requireGuide(ctx context.Context, scope Scope) (bool, error) {
	read, err := t.port.HasReadGuide(ctx, scope)
	if err != nil {
		return false, err
	}
	return read, nil
}

func canvasGuideRequiredError() *Error {
	return NewError(
		ErrorCodeFailedPrecondition,
		"Call readCanvasGuide first: it lists the components and rules a Canvas must follow. Then call this again.",
	)
}

func finishCanvasSave(outcome CanvasSaveOutcome) (ToolOutput, error) {
	if !outcome.OK {
		var builder strings.Builder
		builder.WriteString("The canvas was not saved.")
		if outcome.Error != "" {
			builder.WriteString(" ")
			builder.WriteString(outcome.Error)
		}
		if len(outcome.Issues) > 0 {
			builder.WriteString("\n")
			for index, issue := range outcome.Issues {
				if index > 0 {
					builder.WriteString("\n")
				}
				builder.WriteString(formatCanvasIssue(issue))
			}
		}
		builder.WriteString("\nFix these and save again; the previous version is unchanged.")
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, builder.String())
	}

	fileCount := outcome.FileCount
	if fileCount == 0 && outcome.Metadata != nil {
		if value, ok := asInt(outcome.Metadata["fileCount"]); ok {
			fileCount = value
		}
	}
	metadata := outcome.Metadata
	if metadata == nil {
		metadata = map[string]any{"fileCount": fileCount}
	}
	content := fmt.Sprintf(
		"Saved canvas %s \"%s\" (%d files). The user sees it as a card under your reply. "+
			"Use updateCanvas with canvasId \"%s\" for changes.",
		outcome.CanvasID, outcome.Title, fileCount, outcome.CanvasID,
	)
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"canvasId": outcome.CanvasID,
			"metadata": metadata,
			"title":    outcome.Title,
		},
	}, nil
}

func formatCanvasIssue(issue CanvasIssue) string {
	location := "project"
	if issue.File != "" {
		location = issue.File
		if issue.Line != nil && *issue.Line > 0 {
			location += ":" + intPtrOrNil(issue.Line)
		}
	}
	return fmt.Sprintf("- %s [%s] %s", location, issue.Rule, issue.Message)
}

func parseCanvasFileWriteList(raw any) ([]CanvasFileWrite, error) {
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("must be an array of file writes")
	}
	writes := make([]CanvasFileWrite, 0, len(list))
	for index, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("[%d] must be an object", index)
		}
		path := stringArg(obj, "path")
		if strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("[%d].path is required", index)
		}
		encoding := stringArg(obj, "encoding")
		if encoding != "" && encoding != "utf8" && encoding != "base64" {
			return nil, fmt.Errorf("[%d].encoding must be utf8 or base64", index)
		}
		writes = append(writes, CanvasFileWrite{
			Content:  stringArg(obj, "content"),
			Encoding: encoding,
			FileRef:  stringArg(obj, "fileRef"),
			Path:     path,
		})
	}
	return writes, nil
}

func parseCanvasFileEdits(raw any) ([]CanvasFileEdit, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("must be an array of edits")
	}
	edits := make([]CanvasFileEdit, 0, len(list))
	for index, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("[%d] must be an object", index)
		}
		path := stringArg(obj, "path")
		if strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("[%d].path is required", index)
		}
		edits = append(edits, CanvasFileEdit{
			NewText: stringArg(obj, "newText"),
			OldText: stringArg(obj, "oldText"),
			Path:    path,
		})
	}
	return edits, nil
}
