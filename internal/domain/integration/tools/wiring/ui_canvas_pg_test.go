package wiring_test

import (
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func TestCanvasPortRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	seedWorkspace(t, wsTwo, daveID)
	seedAgent(t, agentOneID, aliceID, workspaceIDPtr(wsOne), "public")
	seedTopic(t, "topic_canvas_guide", "Canvas guide state", aliceID, workspaceIDPtr(wsOne), nil)

	blobs := newMemoryBlobStore()
	guide := &fakeCanvasGuideSource{
		guide: "# Canvas guide\nUse lobe components and index.html.",
		read:  true,
	}
	validator := &fakeCanvasValidator{rejectSubstring: "<lobe-unknown>"}
	fileRefs := &fakeCanvasFileRefResolver{
		data: []byte("image-bytes"), contentType: "image/png",
	}
	registry := uiRegistry(
		t,
		toolswiring.WithCanvasBlobStore(blobs),
		toolswiring.WithCanvasProjectValidator(validator),
		toolswiring.WithCanvasGuideSource(guide),
		toolswiring.WithCanvasFileRefResolver(fileRefs),
	)
	perms := []string{tools.PermissionCanvasRead, tools.PermissionCanvasWrite}
	alice := uiScope(aliceID, wsOne, agentOneID, "", perms...)
	bob := uiScope(bobID, wsOne, agentOneID, "", perms...)
	dave := uiScope(daveID, wsOne, agentOneID, "", perms...)
	noPermissions := uiScope(aliceID, wsOne, agentOneID, "")

	guideResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvasGuide",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	})
	if !strings.Contains(guideResult.Content, "Canvas guide") {
		t.Fatalf("guide content = %q", guideResult.Content)
	}
	if outputMap(t, guideResult)["guideRead"] != true {
		t.Fatalf("guide output = %#v", outputMap(t, guideResult))
	}

	createResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":       "Quarterly report",
			"description": "one-line summary",
			"files": []any{
				map[string]any{"path": "index.html", "content": "<h1>Report</h1>"},
				map[string]any{"path": "data/values.json", "content": `{"value":42}`},
				map[string]any{"path": "img/logo.png", "fileRef": "msg_1.image_1"},
			},
		}),
		Scope: alice,
	})
	canvasID := stringValue(outputMap(t, createResult)["canvasId"])
	if !strings.HasPrefix(canvasID, "cvs_") {
		t.Fatalf("canvas id = %q", canvasID)
	}
	if !strings.Contains(createResult.Content, "Saved canvas "+canvasID) ||
		!strings.Contains(createResult.Content, "(3 files)") {
		t.Fatalf("create content = %q", createResult.Content)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM works
		WHERE resource_type = 'canvas' AND resource_id = $1
			AND type = 'canvas' AND user_id = $2 AND workspace_id = $3
			AND origin_agent_id = $4`,
		canvasID, aliceID, wsOne, agentOneID); count != 1 {
		t.Fatalf("canvas work count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM work_versions v
		JOIN works w ON w.id = v.work_id
		WHERE w.resource_type = 'canvas' AND w.resource_id = $1
			AND v.version = 1 AND v.metadata -> 'canvas' ->> 'manifestKey' IS NOT NULL`,
		canvasID); count != 1 {
		t.Fatalf("canvas work version count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM files
		WHERE source = 'canvas' AND workspace_id = $1
			AND metadata ->> 'canvasId' = $2`, wsOne, canvasID); count != 3 {
		t.Fatalf("canvas file metadata count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM global_files WHERE creator = $1`, aliceID); count != 3 {
		t.Fatalf("canvas global file count = %d", count)
	}

	// readCanvas returns the manifest file list and selected text files.
	readResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvas",
		Arguments:  mustJSONArgs(t, map[string]any{"canvasId": canvasID}),
		Scope:      alice,
	})
	if !strings.Contains(readResult.Content, "<file path=\"index.html\">") ||
		!strings.Contains(readResult.Content, "<h1>Report</h1>") ||
		!strings.Contains(readResult.Content, `{"value":42}`) {
		t.Fatalf("read content = %q", readResult.Content)
	}
	readOutput := outputMap(t, readResult)
	if files, _ := readOutput["files"].([]any); len(files) != 3 {
		t.Fatalf("read files = %#v", readOutput["files"])
	}
	readOnlyPath := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"canvasId": canvasID, "paths": []any{"data/values.json"},
		}),
		Scope: alice,
	})
	if strings.Contains(readOnlyPath.Content, "<file path=\"index.html\">") ||
		!strings.Contains(readOnlyPath.Content, "<file path=\"data/values.json\">") {
		t.Fatalf("filtered read content = %q", readOnlyPath.Content)
	}

	listResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "listCanvases",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	})
	if !strings.Contains(listResult.Content, "Quarterly report") ||
		!strings.Contains(listResult.Content, canvasID) {
		t.Fatalf("list content = %q", listResult.Content)
	}
	// A teammate can read the public canvas.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvas",
		Arguments:  mustJSONArgs(t, map[string]any{"canvasId": canvasID}),
		Scope:      bob,
	})

	// updateCanvas exercises guide state, edits, writes, deletes and versions.
	aliceWithTopic := alice
	aliceWithTopic.TopicID = "topic_canvas_guide"
	updateResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "updateCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"canvasId":    canvasID,
			"title":       "Quarterly report v2",
			"description": "updated summary",
			"writes": []any{map[string]any{
				"path": "notes.md", "content": "new note",
			}},
			"edits": []any{map[string]any{
				"path": "data/values.json", "oldText": "42", "newText": "43",
			}},
			"deletes": []any{"img/logo.png"},
		}),
		Scope: aliceWithTopic,
	})
	if !strings.Contains(updateResult.Content, "Saved canvas "+canvasID) ||
		!strings.Contains(updateResult.Content, "(3 files)") {
		t.Fatalf("update content = %q", updateResult.Content)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM work_versions v
		JOIN works w ON w.id = v.work_id
		WHERE w.resource_type = 'canvas' AND w.resource_id = $1`, canvasID); count != 2 {
		t.Fatalf("canvas version count after update = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM files
		WHERE source = 'canvas' AND workspace_id = $1
			AND metadata ->> 'canvasId' = $2`, wsOne, canvasID); count != 3 {
		t.Fatalf("canvas file metadata count after update = %d", count)
	}
	updatedRead := executeToolOK(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvas",
		Arguments:  mustJSONArgs(t, map[string]any{"canvasId": canvasID}),
		Scope:      alice,
	})
	if !strings.Contains(updatedRead.Content, "<h1>Report</h1>") ||
		!strings.Contains(updatedRead.Content, "43") ||
		!strings.Contains(updatedRead.Content, "new note") ||
		strings.Contains(updatedRead.Content, "image-bytes") {
		t.Fatalf("updated read content = %q", updatedRead.Content)
	}

	// Rejected / invalid saves fail closed with issues or validation errors.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Rejected",
			"files": []any{
				map[string]any{"path": "index.html", "content": "<lobe-unknown>bad</lobe-unknown>"},
			},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments ||
		!strings.Contains(code.Message, "unknown component rejected") {
		t.Fatalf("validator rejection = %#v", code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "No entry",
			"files": []any{
				map[string]any{"path": "data.json", "content": "{}"},
			},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments ||
		!strings.Contains(code.Message, "index.html") {
		t.Fatalf("missing index rejection = %#v", code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Bad path",
			"files": []any{
				map[string]any{"path": "index.html", "content": "<h1>x</h1>"},
				map[string]any{"path": "../escape.js", "content": "x"},
			},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("bad path code = %#v", code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "updateCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"canvasId": canvasID,
			"edits": []any{map[string]any{
				"path": "data/values.json", "oldText": "missing", "newText": "x",
			}},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("missing edit code = %#v", code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "updateCanvas",
		Arguments:  mustJSONArgs(t, map[string]any{"canvasId": "cvs_missing"}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInvalidArguments ||
		!strings.Contains(code.Message, "was not found") {
		t.Fatalf("missing canvas update = %#v", code)
	}
	// Another workspace member cannot update a canvas they do not own.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "updateCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"canvasId": canvasID, "title": "Bob edit",
		}),
		Scope: bob,
	}); code.Code != tools.ErrorCodeInvalidArguments ||
		!strings.Contains(code.Message, "belongs to another member") {
		t.Fatalf("non-owner update = %#v", code)
	}

	// Permissions and workspace scope fail closed.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "No permission",
			"files": []any{map[string]any{"path": "index.html", "content": "<h1>x</h1>"}},
		}),
		Scope: noPermissions,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("missing write permission code = %s", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "listCanvases",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      dave,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("non-member list code = %s", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "updateCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"canvasId": canvasID, "title": "Viewer",
		}),
		Scope: uiScope(aliceID, wsOne, agentOneID, "", tools.PermissionCanvasRead),
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("missing write permission code = %s", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvas",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("missing canvasId code = %s", code.Code)
	}

	// Deferred protocol ports fail closed.
	noPortsRegistry := uiRegistry(t)
	if code := executeToolErrCode(t, noPortsRegistry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "No runtime",
			"files": []any{map[string]any{"path": "index.html", "content": "<h1>x</h1>"}},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("deferred canvas create code = %s, want unavailable", code.Code)
	}
	if code := executeToolErrCode(t, noPortsRegistry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "readCanvasGuide",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("deferred guide code = %s, want unavailable", code.Code)
	}
	noGuideRegistry := uiRegistry(
		t,
		toolswiring.WithCanvasBlobStore(blobs),
		toolswiring.WithCanvasProjectValidator(validator),
	)
	scoped := alice
	scoped.TopicID = "topic_requires_guide"
	if code := executeToolErrCode(t, noGuideRegistry, tools.Call{
		Identifier: tools.CanvasIdentifier,
		Action:     "createCanvas",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Guide state deferred",
			"files": []any{map[string]any{"path": "index.html", "content": "<h1>x</h1>"}},
		}),
		Scope: scoped,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("deferred guide state code = %s, want unavailable", code.Code)
	}
}
