package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeArtboardPort struct {
	scope       Scope
	lastAction  string
	createInput ArtboardCreateInput
	updateInput ArtboardUpdateInput
	writeInput  ArtboardWriteFilesInput
	askInput    ArtboardAskQuestionInput
	id          string
	path        string
	commentID   string
	content     string

	writeOutcome    ArtboardWriteOutcome
	readOutcome     ArtboardReadOutcome
	filesOutcome    ArtboardFilesOutcome
	fileOutcome     ArtboardFileOutcome
	listOutcome     ArtboardListOutcome
	commentsOutcome ArtboardCommentsOutcome
	commentOutcome  ArtboardCommentOutcome
	err             error
}

func (f *fakeArtboardPort) record(action string, scope Scope) error {
	f.lastAction = action
	f.scope = scope
	return f.err
}

func (f *fakeArtboardPort) Create(_ context.Context, scope Scope, input ArtboardCreateInput) (ArtboardWriteOutcome, error) {
	f.createInput = input
	if err := f.record("createArtboard", scope); err != nil {
		return ArtboardWriteOutcome{}, err
	}
	return f.writeOutcome, nil
}

func (f *fakeArtboardPort) Update(_ context.Context, scope Scope, input ArtboardUpdateInput) (ArtboardWriteOutcome, error) {
	f.updateInput = input
	if err := f.record("updateArtboard", scope); err != nil {
		return ArtboardWriteOutcome{}, err
	}
	return f.writeOutcome, nil
}

func (f *fakeArtboardPort) Read(_ context.Context, scope Scope, id string) (ArtboardReadOutcome, error) {
	f.id = id
	if err := f.record("readArtboard", scope); err != nil {
		return ArtboardReadOutcome{}, err
	}
	return f.readOutcome, nil
}

func (f *fakeArtboardPort) WriteFiles(_ context.Context, scope Scope, input ArtboardWriteFilesInput) (ArtboardFilesOutcome, error) {
	f.writeInput = input
	if err := f.record("writeArtboardFiles", scope); err != nil {
		return ArtboardFilesOutcome{}, err
	}
	return f.filesOutcome, nil
}

func (f *fakeArtboardPort) ReadFile(_ context.Context, scope Scope, id, path string) (ArtboardFileOutcome, error) {
	f.id = id
	f.path = path
	if err := f.record("readArtboardFile", scope); err != nil {
		return ArtboardFileOutcome{}, err
	}
	return f.fileOutcome, nil
}

func (f *fakeArtboardPort) List(_ context.Context, scope Scope) (ArtboardListOutcome, error) {
	if err := f.record("listArtboards", scope); err != nil {
		return ArtboardListOutcome{}, err
	}
	return f.listOutcome, nil
}

func (f *fakeArtboardPort) ListComments(_ context.Context, scope Scope, id string) (ArtboardCommentsOutcome, error) {
	f.id = id
	if err := f.record("listArtboardComments", scope); err != nil {
		return ArtboardCommentsOutcome{}, err
	}
	return f.commentsOutcome, nil
}

func (f *fakeArtboardPort) ReplyComment(_ context.Context, scope Scope, commentID, content string) (ArtboardCommentOutcome, error) {
	f.commentID = commentID
	f.content = content
	if err := f.record("replyArtboardComment", scope); err != nil {
		return ArtboardCommentOutcome{}, err
	}
	return f.commentOutcome, nil
}

func (f *fakeArtboardPort) ResolveComment(_ context.Context, scope Scope, commentID string) (ArtboardCommentOutcome, error) {
	f.commentID = commentID
	if err := f.record("resolveArtboardComment", scope); err != nil {
		return ArtboardCommentOutcome{}, err
	}
	return f.commentOutcome, nil
}

func (f *fakeArtboardPort) AskQuestion(_ context.Context, scope Scope, input ArtboardAskQuestionInput) (ArtboardCommentOutcome, error) {
	f.askInput = input
	if err := f.record("askArtboardQuestion", scope); err != nil {
		return ArtboardCommentOutcome{}, err
	}
	return f.commentOutcome, nil
}

func artboardScope(permissions ...string) Scope {
	if len(permissions) == 0 {
		permissions = []string{PermissionArtboardRead, PermissionArtboardWrite}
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

func artboardSnapshot() ArtboardSnapshot {
	return ArtboardSnapshot{
		Content: ArtboardContent{
			Pages: []ArtboardPage{{ID: "p1", Name: "Checkout"}},
			Rounds: []ArtboardRound{{
				ID: "r1", PageID: "p1", Title: "Layout", Status: "open",
				RecommendedBoardID: "b1", BatchID: "batch-1",
			}},
			Groups: []ArtboardGroup{{ID: "g1", PageID: "p1", Kind: "options", Title: "Options", Desc: "Pick one"}},
			Boards: []ArtboardBoard{
				{
					ID: "b1", PageID: "p1", GroupID: "g1", RoundID: "r1", Title: "Option A",
					Rect:   ArtboardRect{X: 0, Y: 0, W: 640, H: 400},
					Source: &ArtboardSource{Kind: "file", Path: "pages/a.html"},
					Type:   "html", Expected: "checks out",
				},
				{
					ID: "b2", PageID: "p1", Title: "Branch",
					Rect: ArtboardRect{X: 680, Y: 0, W: 320, H: 200}, Type: "decision",
				},
			},
			Edges: []ArtboardEdge{{
				ID: "e1", From: "b1", To: "b2", Label: "Continue", Condition: "a", IsDefault: true,
			}},
			Questions: []ArtboardQuestion{{ID: "q1", BoardID: "b1", Content: "Ship it?"}},
		},
		Description: "Checkout flow",
		ID:          "ab_1",
		Phase:       "draft",
		ProjectID:   "prj_1",
		Revision:    3,
		Title:       "Checkout",
	}
}

func newArtboardRegistry(t *testing.T, port *fakeArtboardPort) *Registry {
	t.Helper()
	tool, err := NewArtboardTool(port)
	if err != nil {
		t.Fatalf("NewArtboardTool: %v", err)
	}
	return newToolRegistry(t, tool)
}

func TestArtboardCreateSucceedsAndForwardsInputs(t *testing.T) {
	port := &fakeArtboardPort{
		writeOutcome: ArtboardWriteOutcome{
			OK:         true,
			Artboard:   artboardSnapshot(),
			ChangedIDs: []string{"p1", "b1"},
			Task:       &ArtboardTaskRef{Identifier: "PRJ-12"},
		},
	}
	registry := newArtboardRegistry(t, port)
	result := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments: mustArgs(t, map[string]any{
			"title":       "Checkout",
			"description": "Checkout flow",
			"taskId":      "task_1",
			"files": map[string]any{
				"deletes": []any{"old.html"},
				"edits": []any{map[string]any{
					"path": "pages/a.html", "oldText": "old", "newText": "new",
				}},
				"writes": []any{
					map[string]any{"path": "pages/a.html", "content": "<html></html>"},
					map[string]any{"path": "img/photo.jpg", "fileRef": "msg_1.image_1"},
					map[string]any{"path": "pages/b.html", "fromCanvas": map[string]any{
						"canvasId": "cv_1", "version": 2,
					}},
				},
			},
			"ops": []any{map[string]any{"type": "addPage", "page": map[string]any{"name": "Checkout"}}},
		}),
		Scope: artboardScope(),
	})
	input := port.createInput
	if input.Title != "Checkout" || input.Description != "Checkout flow" || input.TaskID != "task_1" {
		t.Fatalf("create input = %#v", input)
	}
	if input.Files == nil || len(input.Files.Deletes) != 1 || len(input.Files.Edits) != 1 ||
		len(input.Files.Writes) != 3 {
		t.Fatalf("files = %#v", input.Files)
	}
	if input.Files.Writes[2].FromCanvas == nil ||
		input.Files.Writes[2].FromCanvas.CanvasID != "cv_1" ||
		input.Files.Writes[2].FromCanvas.Version == nil ||
		*input.Files.Writes[2].FromCanvas.Version != 2 {
		t.Fatalf("fromCanvas = %#v", input.Files.Writes[2].FromCanvas)
	}
	if len(input.Ops) != 1 || input.Ops[0]["type"] != "addPage" {
		t.Fatalf("ops = %#v", input.Ops)
	}
	if port.scope.UserID != "user-1" || port.scope.TopicID != "topic-1" || port.scope.OperationID != "op-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if !strings.Contains(result.Content, `Created artboard ab_1 "Checkout" for task PRJ-12 · revision 3 · 1 groups · 2 boards.`) {
		t.Fatalf("content = %q", result.Content)
	}
	output := outputMap(t, result)
	if output["artboardId"] != "ab_1" || output["boardCount"] != 2 ||
		output["groupCount"] != 1 || output["revision"] != 3 || output["phase"] != "draft" {
		t.Fatalf("output = %#v", output)
	}
}

func TestArtboardDomainFailuresMapCodesAndHints(t *testing.T) {
	port := &fakeArtboardPort{
		writeOutcome: ArtboardWriteOutcome{
			OK:      false,
			Failure: &ArtboardFailure{Code: "conflict", Message: "revision is stale"},
		},
	}
	registry := newArtboardRegistry(t, port)
	toolErr := executeErr(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1", "revision": 2}),
		Scope:      artboardScope(),
	})
	if toolErr.Code != ErrorCodeConflict ||
		!strings.Contains(toolErr.Message, "Call readArtboard for the latest revision") {
		t.Fatalf("conflict error = %#v", toolErr)
	}
	if port.updateInput.ID != "ab_1" || port.updateInput.Revision != 2 {
		t.Fatalf("update input = %#v", port.updateInput)
	}

	port.writeOutcome = ArtboardWriteOutcome{
		OK:      false,
		Failure: &ArtboardFailure{Code: "locked", Message: "journey is finalized"},
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments:  mustArgs(t, map[string]any{"title": "Checkout"}),
		Scope:      artboardScope(),
	})
	if toolErr.Code != ErrorCodeFailedPrecondition ||
		!strings.Contains(toolErr.Message, "Change other groups instead") {
		t.Fatalf("locked error = %#v", toolErr)
	}
}

func TestArtboardReadAllActions(t *testing.T) {
	port := &fakeArtboardPort{
		readOutcome: ArtboardReadOutcome{
			OK:       true,
			Artboard: artboardSnapshot(),
			Files:    []ArtboardFile{{Path: "pages/a.html", Size: 128}},
		},
		listOutcome: ArtboardListOutcome{
			OK:        true,
			Artboards: []ArtboardListEntry{{ID: "ab_1", Title: "Checkout", TaskID: "T-1", Phase: "draft", Revision: 3}},
		},
		commentsOutcome: ArtboardCommentsOutcome{
			OK: true,
			Threads: []ArtboardCommentThread{{
				ID: "c1", BoardID: "b1", Content: "Is this final?", AuthorAgentID: "agent-1",
				Replies: []ArtboardComment{{ID: "c2", Content: "Yes", AuthorAgentID: ""}},
			}},
		},
		fileOutcome: ArtboardFileOutcome{OK: true, Path: "img/a.png", Content: nil},
	}
	registry := newArtboardRegistry(t, port)

	read := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "readArtboard",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1"}),
		Scope:      artboardScope(),
	})
	for _, fragment := range []string{
		`Artboard ab_1 "Checkout" · revision 3 · draft`,
		`- r1 on p1 "Layout" · open · batch batch-1 · recommended b1 · chosen none`,
		`- g1 on p1 [options] Options — Pick one`,
		`- b1 on p1 in g1 round r1 "Option A" at (0, 0) 640×400 file pages/a.html (missing: write it) check: checks out`,
		`- b2 on p1 "Branch" at (680, 0) 320×200 decision`,
		`- e1 b1 → b2 "Continue" if: a (default)`,
		`- q1 on board b1: Ship it?`,
		`- pages/a.html 128 B`,
	} {
		if !strings.Contains(read.Content, fragment) {
			t.Fatalf("read content missing %q:\n%s", fragment, read.Content)
		}
	}

	list := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "listArtboards",
		Scope:      artboardScope(PermissionArtboardRead),
	})
	if !strings.Contains(list.Content, `- ab_1 "Checkout" · task T-1 · draft · revision 3`) {
		t.Fatalf("list content = %q", list.Content)
	}
	port.listOutcome = ArtboardListOutcome{OK: true}
	list = executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "listArtboards",
		Scope:      artboardScope(PermissionArtboardRead),
	})
	if list.Content != "No artboards in this project yet." {
		t.Fatalf("empty list content = %q", list.Content)
	}

	comments := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "listArtboardComments",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1"}),
		Scope:      artboardScope(PermissionArtboardRead),
	})
	if !strings.Contains(comments.Content, `- c1 on board b1 · agent: Is this final?`) ||
		!strings.Contains(comments.Content, `  - c2 · user: Yes`) {
		t.Fatalf("comments content = %q", comments.Content)
	}

	file := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "readArtboardFile",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1", "path": "img/a.png"}),
		Scope:      artboardScope(PermissionArtboardRead),
	})
	if file.Content != "img/a.png is binary; it has no text to show." {
		t.Fatalf("binary content = %q", file.Content)
	}
	text := "hello"
	port.fileOutcome = ArtboardFileOutcome{OK: true, Path: "pages/a.html", Content: &text}
	file = executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "readArtboardFile",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1", "path": "pages/a.html"}),
		Scope:      artboardScope(PermissionArtboardRead),
	})
	if file.Content != "hello" {
		t.Fatalf("text content = %q", file.Content)
	}
}

func TestArtboardWriteUpdateCommentsAndAsk(t *testing.T) {
	port := &fakeArtboardPort{
		writeOutcome: ArtboardWriteOutcome{
			OK:         true,
			Artboard:   artboardSnapshot(),
			ChangedIDs: []string{"b1", "e1"},
		},
		filesOutcome:   ArtboardFilesOutcome{OK: true, Paths: []string{"pages/a.html"}},
		commentOutcome: ArtboardCommentOutcome{OK: true, CommentID: "c9"},
	}
	registry := newArtboardRegistry(t, port)

	updated := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1", "revision": 3}),
		Scope:      artboardScope(),
	})
	if !strings.Contains(updated.Content, "Changed: b1, e1.") {
		t.Fatalf("update content = %q", updated.Content)
	}
	port.writeOutcome.ChangedIDs = nil
	updated = executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1", "revision": 3}),
		Scope:      artboardScope(),
	})
	if !strings.Contains(updated.Content, "Changed: nothing.") {
		t.Fatalf("no-op update content = %q", updated.Content)
	}

	files := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "writeArtboardFiles",
		Arguments: mustArgs(t, map[string]any{
			"id":      "ab_1",
			"deletes": []any{"old.html"},
			"writes":  []any{map[string]any{"path": "pages/a.html", "content": "x"}},
		}),
		Scope: artboardScope(),
	})
	if files.Content != "Saved 1 file on artboard ab_1: pages/a.html." {
		t.Fatalf("write content = %q", files.Content)
	}
	if port.writeInput.Files == nil || len(port.writeInput.Files.Deletes) != 1 ||
		len(port.writeInput.Files.Writes) != 1 {
		t.Fatalf("write input = %#v", port.writeInput)
	}
	port.filesOutcome = ArtboardFilesOutcome{OK: true, Paths: []string{"a", "b"}}
	files = executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "writeArtboardFiles",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1"}),
		Scope:      artboardScope(),
	})
	if files.Content != "Saved 2 files on artboard ab_1: a, b." {
		t.Fatalf("write content = %q", files.Content)
	}
	port.filesOutcome = ArtboardFilesOutcome{OK: true}
	files = executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "writeArtboardFiles",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1"}),
		Scope:      artboardScope(),
	})
	if files.Content != "Saved no new content on artboard ab_1." {
		t.Fatalf("empty write content = %q", files.Content)
	}

	reply := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "replyArtboardComment",
		Arguments:  mustArgs(t, map[string]any{"commentId": "c1", "content": "done"}),
		Scope:      artboardScope(),
	})
	if reply.Content != "Replied in thread c1 as comment c9." || port.content != "done" {
		t.Fatalf("reply = %q, port = %q", reply.Content, port.content)
	}

	resolved := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "resolveArtboardComment",
		Arguments:  mustArgs(t, map[string]any{"commentId": "c1"}),
		Scope:      artboardScope(),
	})
	if resolved.Content != "Resolved thread c9." {
		t.Fatalf("resolve content = %q", resolved.Content)
	}

	asked := executeOK(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "askArtboardQuestion",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1", "content": "Ship it?", "boardId": "b1"}),
		Scope:      artboardScope(),
	})
	if !strings.Contains(asked.Content, "Asked as thread c9 on artboard ab_1") {
		t.Fatalf("ask content = %q", asked.Content)
	}
	if port.askInput.BoardID != "b1" || port.askInput.Content != "Ship it?" || port.askInput.ID != "ab_1" {
		t.Fatalf("ask input = %#v", port.askInput)
	}
}

func TestArtboardValidationPermissionsAndErrors(t *testing.T) {
	port := &fakeArtboardPort{}
	registry := newArtboardRegistry(t, port)

	invalidCalls := []Call{
		{Action: "createArtboard", Arguments: mustArgs(t, map[string]any{})},
		{Action: "createArtboard", Arguments: mustArgs(t, map[string]any{"title": "x", "ops": []any{map[string]any{"type": "nope"}}})},
		{Action: "createArtboard", Arguments: mustArgs(t, map[string]any{"title": "x", "files": map[string]any{"writes": []any{map[string]any{"content": "x"}}}})},
		{Action: "updateArtboard", Arguments: mustArgs(t, map[string]any{"id": "ab_1"})},
		{Action: "updateArtboard", Arguments: mustArgs(t, map[string]any{"revision": 1})},
		{Action: "readArtboard", Arguments: mustArgs(t, map[string]any{})},
		{Action: "writeArtboardFiles", Arguments: mustArgs(t, map[string]any{})},
		{Action: "readArtboardFile", Arguments: mustArgs(t, map[string]any{"id": "ab_1"})},
		{Action: "listArtboardComments", Arguments: mustArgs(t, map[string]any{})},
		{Action: "replyArtboardComment", Arguments: mustArgs(t, map[string]any{"commentId": "c1"})},
		{Action: "resolveArtboardComment", Arguments: mustArgs(t, map[string]any{})},
		{Action: "askArtboardQuestion", Arguments: mustArgs(t, map[string]any{"id": "ab_1"})},
	}
	for index, call := range invalidCalls {
		call.Identifier = ArtboardIdentifier
		call.Scope = artboardScope()
		toolErr := executeErr(t, registry, call)
		if toolErr.Code != ErrorCodeInvalidArguments {
			t.Fatalf("invalid call %d: code = %q (%s)", index, toolErr.Code, toolErr.Message)
		}
	}

	readOnly := Call{
		Identifier: ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments:  mustArgs(t, map[string]any{"title": "Checkout"}),
		Scope:      artboardScope(PermissionArtboardRead),
	}
	if toolErr := executeErr(t, registry, readOnly); toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("write permission = %q", toolErr.Code)
	}
	writeOnly := Call{
		Identifier: ArtboardIdentifier,
		Action:     "readArtboard",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1"}),
		Scope:      artboardScope(PermissionArtboardWrite),
	}
	if toolErr := executeErr(t, registry, writeOnly); toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("read permission = %q", toolErr.Code)
	}
	unauthenticated := writeOnly
	unauthenticated.Scope = Scope{Permissions: []string{PermissionArtboardRead}}
	if toolErr := executeErr(t, registry, unauthenticated); toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated = %q", toolErr.Code)
	}

	port.err = errors.New("artboard store: pq: duplicate key")
	toolErr := executeErr(t, registry, Call{
		Identifier: ArtboardIdentifier,
		Action:     "readArtboard",
		Arguments:  mustArgs(t, map[string]any{"id": "ab_1"}),
		Scope:      artboardScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("sanitized error = %#v", toolErr)
	}
}

func TestArtboardManifest(t *testing.T) {
	tool, err := NewArtboardTool(&fakeArtboardPort{})
	if err != nil {
		t.Fatalf("NewArtboardTool: %v", err)
	}
	manifest := tool.Manifest()
	if manifest.Identifier != ArtboardIdentifier || !manifest.RequiresActor || len(manifest.Actions) != 10 {
		t.Fatalf("manifest = %#v", manifest)
	}
	for _, action := range manifest.Actions {
		if action.Intervention.Normalized().Mode != InterventionNever {
			t.Fatalf("%s intervention = %#v", action.Name, action.Intervention)
		}
	}
	if _, err := json.Marshal(manifest); err != nil {
		t.Fatalf("manifest not serializable: %v", err)
	}
}
