package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeCanvasPort struct {
	scope       Scope
	lastAction  string
	guide       string
	hasRead     bool
	createInput CanvasCreateInput
	updateInput CanvasUpdateInput
	readInput   CanvasReadInput
	saveOutcome CanvasSaveOutcome
	readOutcome *CanvasReadOutcome
	listOutcome []CanvasSummary
	err         error
}

func (f *fakeCanvasPort) record(action string, scope Scope) error {
	f.lastAction = action
	f.scope = scope
	return f.err
}

func (f *fakeCanvasPort) ReadGuide(_ context.Context, scope Scope) (string, error) {
	if err := f.record("readCanvasGuide", scope); err != nil {
		return "", err
	}
	return f.guide, nil
}

func (f *fakeCanvasPort) HasReadGuide(_ context.Context, scope Scope) (bool, error) {
	f.scope = scope
	return f.hasRead, f.err
}

func (f *fakeCanvasPort) Create(_ context.Context, scope Scope, input CanvasCreateInput) (CanvasSaveOutcome, error) {
	f.createInput = input
	if err := f.record("createCanvas", scope); err != nil {
		return CanvasSaveOutcome{}, err
	}
	return f.saveOutcome, nil
}

func (f *fakeCanvasPort) Update(_ context.Context, scope Scope, input CanvasUpdateInput) (CanvasSaveOutcome, error) {
	f.updateInput = input
	if err := f.record("updateCanvas", scope); err != nil {
		return CanvasSaveOutcome{}, err
	}
	return f.saveOutcome, nil
}

func (f *fakeCanvasPort) Read(_ context.Context, scope Scope, input CanvasReadInput) (*CanvasReadOutcome, error) {
	f.readInput = input
	if err := f.record("readCanvas", scope); err != nil {
		return nil, err
	}
	return f.readOutcome, nil
}

func (f *fakeCanvasPort) List(_ context.Context, scope Scope) ([]CanvasSummary, error) {
	if err := f.record("listCanvases", scope); err != nil {
		return nil, err
	}
	return f.listOutcome, nil
}

func canvasScope(permissions ...string) Scope {
	if len(permissions) == 0 {
		permissions = []string{PermissionCanvasRead, PermissionCanvasWrite}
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

func newCanvasRegistry(t *testing.T, port *fakeCanvasPort) *Registry {
	t.Helper()
	tool, err := NewCanvasTool(port)
	if err != nil {
		t.Fatalf("NewCanvasTool: %v", err)
	}
	return newToolRegistry(t, tool)
}

func TestCanvasGuideAndCreateFlow(t *testing.T) {
	port := &fakeCanvasPort{
		guide:   "# Canvas guide",
		hasRead: true,
		saveOutcome: CanvasSaveOutcome{
			OK:        true,
			CanvasID:  "cv_1",
			Title:     "Revenue report",
			FileCount: 2,
			Metadata:  map[string]any{"fileCount": 2},
		},
	}
	registry := newCanvasRegistry(t, port)

	guide := executeOK(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "readCanvasGuide",
		Scope:      canvasScope(PermissionCanvasRead),
	})
	if guide.Content != "# Canvas guide" || outputMap(t, guide)["guideRead"] != true {
		t.Fatalf("guide = %#v", guide)
	}

	created := executeOK(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustArgs(t, map[string]any{
			"title":       "Revenue report",
			"description": "Q4 revenue",
			"files": []any{
				map[string]any{"path": "index.html", "content": "<html></html>"},
				map[string]any{"path": "img/logo.png", "encoding": "base64", "content": "YQ=="},
			},
		}),
		Scope: canvasScope(),
	})
	input := port.createInput
	if input.Title != "Revenue report" || input.Description == nil || *input.Description != "Q4 revenue" {
		t.Fatalf("create input = %#v", input)
	}
	if len(input.Files) != 2 || input.Files[1].Encoding != "base64" {
		t.Fatalf("files = %#v", input.Files)
	}
	if input.Files[0].Path != "index.html" {
		// Files are converted in order; keep the first write explicit.
		t.Fatalf("first file = %#v", input.Files[0])
	}
	if port.scope.OperationID != "op-1" || port.scope.TopicID != "topic-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if !strings.Contains(created.Content, `Saved canvas cv_1 "Revenue report" (2 files).`) ||
		!strings.Contains(created.Content, `Use updateCanvas with canvasId "cv_1" for changes.`) {
		t.Fatalf("content = %q", created.Content)
	}
	output := outputMap(t, created)
	if output["canvasId"] != "cv_1" || output["title"] != "Revenue report" {
		t.Fatalf("output = %#v", output)
	}
}

func TestCanvasRequiresGuideBeforeSaving(t *testing.T) {
	port := &fakeCanvasPort{hasRead: false}
	registry := newCanvasRegistry(t, port)

	for _, action := range []string{"createCanvas", "updateCanvas"} {
		args := map[string]any{"canvasId": "cv_1"}
		if action == "createCanvas" {
			args = map[string]any{"title": "Report", "files": []any{map[string]any{"path": "index.html", "content": "x"}}}
		}
		toolErr := executeErr(t, registry, Call{
			Identifier: CanvasIdentifier,
			Action:     action,
			Arguments:  mustArgs(t, args),
			Scope:      canvasScope(),
		})
		if toolErr.Code != ErrorCodeFailedPrecondition ||
			!strings.Contains(toolErr.Message, "Call readCanvasGuide first") {
			t.Fatalf("%s guide gate = %#v", action, toolErr)
		}
	}
}

func TestCanvasUpdateAndSaveFailureIssues(t *testing.T) {
	port := &fakeCanvasPort{
		hasRead: true,
		saveOutcome: CanvasSaveOutcome{
			OK:        true,
			CanvasID:  "cv_1",
			Title:     "Report",
			FileCount: 1,
		},
	}
	registry := newCanvasRegistry(t, port)
	updated := executeOK(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "updateCanvas",
		Arguments: mustArgs(t, map[string]any{
			"canvasId":    "cv_1",
			"title":       "New title",
			"description": "New description",
			"deletes":     []any{"old.html"},
			"edits": []any{map[string]any{
				"path": "index.html", "oldText": "old", "newText": "new",
			}},
			"writes": []any{map[string]any{"path": "index.html", "content": "x", "encoding": "utf8"}},
		}),
		Scope: canvasScope(),
	})
	input := port.updateInput
	if input.CanvasID != "cv_1" || input.Title == nil || *input.Title != "New title" ||
		input.Description == nil || *input.Description != "New description" ||
		len(input.Deletes) != 1 || len(input.Edits) != 1 || len(input.Writes) != 1 {
		t.Fatalf("update input = %#v", input)
	}
	if !strings.Contains(updated.Content, `Saved canvas cv_1 "Report" (1 files).`) {
		t.Fatalf("content = %q", updated.Content)
	}

	line := 12
	port.saveOutcome = CanvasSaveOutcome{
		OK:    false,
		Error: "validation failed",
		Issues: []CanvasIssue{
			{File: "index.html", Line: &line, Rule: "unknown-tag", Message: "Unknown tag <foo>"},
			{Rule: "missing-entry", Message: "index.html is required"},
		},
	}
	toolErr := executeErr(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "updateCanvas",
		Arguments:  mustArgs(t, map[string]any{"canvasId": "cv_1"}),
		Scope:      canvasScope(),
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("save failure code = %q", toolErr.Code)
	}
	for _, fragment := range []string{
		"The canvas was not saved. validation failed",
		"- index.html:12 [unknown-tag] Unknown tag <foo>",
		"- project [missing-entry] index.html is required",
		"Fix these and save again; the previous version is unchanged.",
	} {
		if !strings.Contains(toolErr.Message, fragment) {
			t.Fatalf("save failure missing %q: %s", fragment, toolErr.Message)
		}
	}
}

func TestCanvasReadAndList(t *testing.T) {
	title := "Report"
	description := "Q4"
	port := &fakeCanvasPort{
		readOutcome: &CanvasReadOutcome{
			CanvasID:    "cv_1",
			Title:       &title,
			Description: &description,
			Files:       []CanvasFileSummary{{Path: "index.html", Size: 120}},
			Texts:       []CanvasTextFile{{Path: "index.html", Content: "<html></html>"}},
		},
		listOutcome: []CanvasSummary{{CanvasID: "cv_1", Title: &title, Description: &description, UpdatedAt: "2026-12-21"}},
	}
	registry := newCanvasRegistry(t, port)
	read := executeOK(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "readCanvas",
		Arguments:  mustArgs(t, map[string]any{"canvasId": "cv_1", "paths": []any{"index.html"}}),
		Scope:      canvasScope(PermissionCanvasRead),
	})
	for _, fragment := range []string{
		"Canvas cv_1: Report",
		"- index.html (120 bytes)",
		`<file path="index.html">`,
		"<html></html>",
	} {
		if !strings.Contains(read.Content, fragment) {
			t.Fatalf("read missing %q: %s", fragment, read.Content)
		}
	}
	if len(port.readInput.Paths) != 1 || port.readInput.Paths[0] != "index.html" {
		t.Fatalf("read input = %#v", port.readInput)
	}

	port.readOutcome = nil
	toolErr := executeErr(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "readCanvas",
		Arguments:  mustArgs(t, map[string]any{"canvasId": "cv_missing"}),
		Scope:      canvasScope(PermissionCanvasRead),
	})
	if toolErr.Code != ErrorCodeNotFound || !strings.Contains(toolErr.Message, "Call listCanvases") {
		t.Fatalf("missing canvas = %#v", toolErr)
	}

	list := executeOK(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "listCanvases",
		Scope:      canvasScope(PermissionCanvasRead),
	})
	if !strings.Contains(list.Content, "- cv_1: Report — Q4 (updated 2026-12-21)") {
		t.Fatalf("list content = %q", list.Content)
	}
	port.listOutcome = []CanvasSummary{}
	list = executeOK(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "listCanvases",
		Scope:      canvasScope(PermissionCanvasRead),
	})
	if list.Content != "No canvases yet." {
		t.Fatalf("empty list = %q", list.Content)
	}
}

func TestCanvasValidationPermissionsAndErrors(t *testing.T) {
	port := &fakeCanvasPort{hasRead: true}
	registry := newCanvasRegistry(t, port)

	invalidCalls := []Call{
		{Action: "createCanvas", Arguments: mustArgs(t, map[string]any{"files": []any{}})},
		{Action: "createCanvas", Arguments: mustArgs(t, map[string]any{"title": "x"})},
		{Action: "createCanvas", Arguments: mustArgs(t, map[string]any{"title": "x", "files": []any{map[string]any{"content": "x"}}})},
		{Action: "createCanvas", Arguments: mustArgs(t, map[string]any{"title": "x", "files": []any{map[string]any{"path": "a", "encoding": "hex"}}})},
		{Action: "updateCanvas", Arguments: mustArgs(t, map[string]any{})},
		{Action: "updateCanvas", Arguments: mustArgs(t, map[string]any{"canvasId": "cv_1", "edits": []any{map[string]any{"oldText": "a", "newText": "b"}}})},
		{Action: "readCanvas", Arguments: mustArgs(t, map[string]any{})},
		{Action: "readCanvas", Arguments: mustArgs(t, map[string]any{"canvasId": "cv_1", "paths": "index.html"})},
	}
	for index, call := range invalidCalls {
		call.Identifier = CanvasIdentifier
		call.Scope = canvasScope()
		toolErr := executeErr(t, registry, call)
		if toolErr.Code != ErrorCodeInvalidArguments {
			t.Fatalf("invalid call %d: code = %q (%s)", index, toolErr.Code, toolErr.Message)
		}
	}

	readOnly := Call{
		Identifier: CanvasIdentifier,
		Action:     "createCanvas",
		Arguments:  mustArgs(t, map[string]any{"title": "x", "files": []any{map[string]any{"path": "index.html"}}}),
		Scope:      canvasScope(PermissionCanvasRead),
	}
	if toolErr := executeErr(t, registry, readOnly); toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("write permission = %q", toolErr.Code)
	}
	writeOnly := Call{
		Identifier: CanvasIdentifier,
		Action:     "listCanvases",
		Scope:      canvasScope(PermissionCanvasWrite),
	}
	if toolErr := executeErr(t, registry, writeOnly); toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("read permission = %q", toolErr.Code)
	}
	unauthenticated := writeOnly
	unauthenticated.Scope = Scope{Permissions: []string{PermissionCanvasRead}}
	if toolErr := executeErr(t, registry, unauthenticated); toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated = %q", toolErr.Code)
	}

	port.err = errors.New("canvas store: connection reset by peer 10.0.0.2")
	toolErr := executeErr(t, registry, Call{
		Identifier: CanvasIdentifier,
		Action:     "listCanvases",
		Scope:      canvasScope(PermissionCanvasRead),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("sanitized error = %#v", toolErr)
	}
}

func TestCanvasManifest(t *testing.T) {
	tool, err := NewCanvasTool(&fakeCanvasPort{})
	if err != nil {
		t.Fatalf("NewCanvasTool: %v", err)
	}
	manifest := tool.Manifest()
	if manifest.Identifier != CanvasIdentifier || !manifest.RequiresActor || len(manifest.Actions) != 5 {
		t.Fatalf("manifest = %#v", manifest)
	}
	if _, err := json.Marshal(manifest); err != nil {
		t.Fatalf("manifest not serializable: %v", err)
	}
}
