package wiring_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

const (
	projectOneID   = "prj_tools_one"
	taskOneID      = "task_tools_one"
	taskIdentifier = "PRJ-1"
	topicOneID     = "topic_tools_one"
)

func queryString(t *testing.T, query string, args ...any) string {
	t.Helper()
	var value string
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("query scalar: %v\nquery: %s", err, query)
	}
	return value
}

func TestArtboardPortRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	addWorkspaceMember(t, wsOne, carolID, "viewer")
	seedWorkspace(t, wsTwo, daveID)
	seedProject(t, projectOneID, "Tools Project", aliceID, workspaceIDPtr(wsOne))
	seedAgent(t, agentOneID, aliceID, workspaceIDPtr(wsOne), "public")
	seedTask(t, taskOneID, taskIdentifier, aliceID, workspaceIDPtr(wsOne), workspaceIDPtr(projectOneID))
	seedTopic(t, topicOneID, "Artboard topic", aliceID, workspaceIDPtr(wsOne), workspaceIDPtr(projectOneID))

	blobs := newMemoryBlobStore()
	registry := uiRegistry(t, toolswiring.WithArtboardBlobStore(blobs))
	perms := []string{tools.PermissionArtboardRead, tools.PermissionArtboardWrite}
	alice := uiScope(aliceID, wsOne, agentOneID, projectOneID, perms...)
	alice.TopicID = topicOneID
	bob := uiScope(bobID, wsOne, agentOneID, projectOneID, perms...)
	carol := uiScope(carolID, wsOne, agentOneID, projectOneID, perms...)
	dave := uiScope(daveID, wsOne, agentOneID, projectOneID, perms...)

	createResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":       "Checkout",
			"description": "Checkout flow",
			"taskId":      taskIdentifier,
			"files": map[string]any{
				"writes": []any{map[string]any{
					"path": "pages/a.html", "content": "<html>old</html>",
				}},
			},
			"ops": []any{
				map[string]any{
					"type": "addPage", "page": map[string]any{"name": "Checkout"},
					"ref": "page",
				},
				map[string]any{
					"type": "addRound",
					"round": map[string]any{
						"title": "Flow", "batchId": "batch-1",
					},
					"ref": "round",
				},
				map[string]any{
					"type":  "addGroup",
					"group": map[string]any{"title": "Journey", "kind": "journey"},
					"ref":   "journey",
				},
				map[string]any{
					"type": "addBoard",
					"board": map[string]any{
						"title": "Home", "x": 0, "y": 0, "w": 640, "h": 400,
						"groupId": "journey",
						"source":  map[string]any{"kind": "file", "path": "pages/a.html"},
					},
					"ref": "home",
				},
				map[string]any{
					"type": "addBoard",
					"board": map[string]any{
						"title": "Decision", "x": 700, "y": 0,
						"type": "decision", "groupId": "journey",
					},
					"ref": "decision",
				},
				map[string]any{
					"type": "addEdge",
					"edge": map[string]any{
						"from": "home", "to": "decision", "label": "next",
						"condition": "ok", "isDefault": true,
					},
				},
				map[string]any{
					"type": "setCheck", "boardId": "home", "expected": "checks out",
				},
			},
		}),
		Scope: alice,
	})
	created := outputMap(t, createResult)
	artboardID := stringValue(created["artboardId"])
	if artboardID == "" || numberValue(created["boardCount"]) != 2 ||
		numberValue(created["groupCount"]) != 1 || numberValue(created["revision"]) != 1 ||
		stringValue(created["phase"]) != "discuss" {
		t.Fatalf("create output = %#v", created)
	}
	if !strings.Contains(createResult.Content, `for task PRJ-1`) {
		t.Fatalf("create content = %q", createResult.Content)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM artboards WHERE id = $1
		AND task_id = $2 AND project_id = $3 AND topic_id = $4`,
		artboardID, taskOneID, projectOneID, topicOneID); count != 1 {
		t.Fatalf("artboard row count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM artboard_pages WHERE artboard_id = $1`, artboardID); count != 1 {
		t.Fatalf("artboard page count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM artboard_rounds r
		JOIN artboard_pages p ON p.id = r.page_id WHERE p.artboard_id = $1`, artboardID); count != 1 {
		t.Fatalf("artboard round count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM artboard_groups WHERE artboard_id = $1`, artboardID); count != 1 {
		t.Fatalf("artboard group count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM artboard_boards WHERE artboard_id = $1`, artboardID); count != 2 {
		t.Fatalf("artboard board count = %d", count)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM artboard_edges WHERE artboard_id = $1`, artboardID); count != 1 {
		t.Fatalf("artboard edge count = %d", count)
	}
	homeBoardID := queryString(t, `SELECT id::text FROM artboard_boards
		WHERE artboard_id = $1 AND title = 'Home'`, artboardID)
	pageID := queryString(t, `SELECT id FROM artboard_pages WHERE artboard_id = $1`, artboardID)
	if count := queryCount(t, `SELECT COUNT(*) FROM files
		WHERE source = 'artboard' AND workspace_id = $1
		AND metadata ->> 'artboardId' = $2 AND metadata ->> 'path' = 'pages/a.html'`,
		wsOne, artboardID); count != 1 {
		t.Fatalf("artboard file metadata count = %d", count)
	}
	if _, ok := blobs.data["artboards/"+artboardID+"/files/pages/a.html"]; !ok {
		t.Fatalf("artboard blob missing; keys = %#v", blobs.data)
	}

	// A task can link only one artboard.
	code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Duplicate", "taskId": taskIdentifier}),
		Scope:      alice,
	})
	if code.Code != tools.ErrorCodeConflict {
		t.Fatalf("duplicate task artboard code = %s, want conflict", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Missing task", "taskId": "PRJ-404"}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("missing task code = %s, want not_found", code.Code)
	}

	// readArtboard returns pages, rounds, groups, boards, edges and files.
	readResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "readArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID}),
		Scope:      alice,
	})
	for _, want := range []string{
		`Artboard ` + artboardID + ` "Checkout"`, "Boards:", "Home", "Decision",
		"Edges:", "file pages/a.html", "Files:", "Your open questions:",
	} {
		if !strings.Contains(readResult.Content, want) {
			t.Fatalf("read content missing %q:\n%s", want, readResult.Content)
		}
	}
	if state := outputMap(t, readResult); numberValue(state["revision"]) != 1 ||
		numberValue(state["boardCount"]) != 2 || numberValue(state["groupCount"]) != 1 {
		t.Fatalf("read state = %#v", state)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "readArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"id": "art_missing"}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("read missing artboard code = %s, want not_found", code.Code)
	}

	// updateArtboard applies page/board ops, increments revision and records changes.
	updateResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"id":       artboardID,
			"revision": 1,
			"ops": []any{
				map[string]any{
					"type": "updatePage", "id": pageID,
					"patch": map[string]any{"name": "Checkout v2"},
				},
				map[string]any{
					"type": "updateBoard", "id": homeBoardID,
					"patch": map[string]any{
						"title": "Home v2", "x": 10, "y": 20, "w": 500,
					},
				},
			},
		}),
		Scope: alice,
	})
	if state := outputMap(t, updateResult); numberValue(state["revision"]) != 2 {
		t.Fatalf("update state = %#v", state)
	}
	if count := queryCount(t, `SELECT COUNT(*) FROM artboard_boards
		WHERE id = $1::uuid AND title = 'Home v2'`, homeBoardID); count != 1 {
		t.Fatalf("updated board row count = %d", count)
	}
	if title := queryString(t, `SELECT name FROM artboard_pages WHERE id = $1`, pageID); title != "Checkout v2" {
		t.Fatalf("updated page name = %q", title)
	}

	// Stale revision is conflict; unknown op target and unknown artboard fail cleanly.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID, "revision": 1}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeConflict {
		t.Fatalf("stale revision code = %s, want conflict", code.Code)
	} else if !strings.Contains(code.Message, "Call readArtboard for the latest revision") {
		t.Fatalf("stale revision message = %q", code.Message)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"id": artboardID, "revision": 2,
			"ops": []any{map[string]any{"type": "updateBoard", "id": "missing", "patch": map[string]any{"title": "x"}}},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("unknown op target code = %s, want not_found", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"id": "art_missing", "revision": 1}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("update missing artboard code = %s, want not_found", code.Code)
	}
	if count := queryCount(t, `SELECT revision FROM artboards WHERE id = $1`, artboardID); count != 2 {
		t.Fatalf("revision after failed update = %d, want 2", count)
	}

	// listArtboards scopes by project / topic.
	listResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "listArtboards",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	})
	if !strings.Contains(listResult.Content, artboardID) {
		t.Fatalf("list by project content = %q", listResult.Content)
	}
	topicScope := uiScope(aliceID, wsOne, agentOneID, "", perms...)
	topicScope.TopicID = topicOneID
	topicList := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "listArtboards",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      topicScope,
	})
	if !strings.Contains(topicList.Content, artboardID) {
		t.Fatalf("list by topic content = %q", topicList.Content)
	}

	// writeArtboardFiles writes/edits and readArtboardFile reads back.
	writeResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "writeArtboardFiles",
		Arguments: mustJSONArgs(t, map[string]any{
			"id": artboardID,
			"writes": []any{map[string]any{
				"path": "shared/b.css", "content": "body{color:red}",
			}},
			"edits": []any{map[string]any{
				"path": "pages/a.html", "oldText": "old", "newText": "new",
			}},
		}),
		Scope: alice,
	})
	if paths, _ := outputMap(t, writeResult)["paths"].([]any); len(paths) != 2 {
		t.Fatalf("write files paths = %#v", outputMap(t, writeResult)["paths"])
	}
	readFileResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "readArtboardFile",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID, "path": "pages/a.html"}),
		Scope:      alice,
	})
	if readFileResult.Content != "<html>new</html>" {
		t.Fatalf("readArtboardFile content = %q", readFileResult.Content)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "readArtboardFile",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID, "path": "missing.html"}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("read missing file code = %s, want not_found", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "writeArtboardFiles",
		Arguments: mustJSONArgs(t, map[string]any{
			"id": artboardID,
			"edits": []any{map[string]any{
				"path": "pages/a.html", "oldText": "nope", "newText": "new",
			}},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("invalid edit code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "writeArtboardFiles",
		Arguments: mustJSONArgs(t, map[string]any{
			"id": artboardID,
			"writes": []any{map[string]any{
				"path": "../escape.html", "content": "x",
			}},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("path traversal code = %s, want invalid_arguments", code.Code)
	}

	// Comments: ask, list, reply, resolve.
	askResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "askArtboardQuestion",
		Arguments: mustJSONArgs(t, map[string]any{
			"id": artboardID, "boardId": homeBoardID, "content": "Ship it?",
		}),
		Scope: alice,
	})
	commentID := stringValue(outputMap(t, askResult)["commentId"])
	if commentID == "" {
		t.Fatalf("ask output = %#v", outputMap(t, askResult))
	}
	listComments := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "listArtboardComments",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID}),
		Scope:      alice,
	})
	if numberValue(outputMap(t, listComments)["threadCount"]) != 1 ||
		!strings.Contains(listComments.Content, "Ship it?") {
		t.Fatalf("list comments = %q / %#v", listComments.Content, outputMap(t, listComments))
	}
	replyResult := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "replyArtboardComment",
		Arguments:  mustJSONArgs(t, map[string]any{"commentId": commentID, "content": "Yes"}),
		Scope:      alice,
	})
	if stringValue(outputMap(t, replyResult)["commentId"]) == "" {
		t.Fatalf("reply output = %#v", outputMap(t, replyResult))
	}
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "resolveArtboardComment",
		Arguments:  mustJSONArgs(t, map[string]any{"commentId": commentID}),
		Scope:      alice,
	})
	listResolved := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "listArtboardComments",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID}),
		Scope:      alice,
	})
	if numberValue(outputMap(t, listResolved)["threadCount"]) != 0 {
		t.Fatalf("resolved thread count = %#v", outputMap(t, listResolved))
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "askArtboardQuestion",
		Arguments: mustJSONArgs(t, map[string]any{
			"id": artboardID, "content": "No agent",
		}),
		Scope: uiScope(aliceID, wsOne, "", projectOneID, perms...),
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("ask without agent code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "askArtboardQuestion",
		Arguments: mustJSONArgs(t, map[string]any{
			"id": artboardID, "boardId": "00000000-0000-4000-8000-000000000001",
			"content": "Bad anchor",
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeNotFound {
		t.Fatalf("bad anchor code = %s, want not_found", code.Code)
	}

	// Workspace permissions: member bob can read/write, viewer carol reads only,
	// and non-member dave is denied.
	executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "readArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID}),
		Scope:      carol,
	})
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"title": "Viewer board"}),
		Scope:      carol,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("viewer create code = %s, want permission_denied", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID, "revision": 2}),
		Scope:      carol,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("viewer update code = %s, want permission_denied", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "readArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID}),
		Scope:      dave,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("non-member read code = %s, want permission_denied", code.Code)
	}
	// A workspace member (editor) can update the board.
	bobUpdate := executeToolOK(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"id": artboardID, "revision": 2,
			"ops": []any{map[string]any{
				"type": "addPage", "page": map[string]any{"name": "Bob Page"},
			}},
		}),
		Scope: bob,
	})
	if numberValue(outputMap(t, bobUpdate)["revision"]) != 3 {
		t.Fatalf("bob update state = %#v", outputMap(t, bobUpdate))
	}

	// Finalized journey keeps its shown files locked.
	execSQL(t, `UPDATE artboards SET phase = 'finalized' WHERE id = $1`, artboardID)
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "writeArtboardFiles",
		Arguments: mustJSONArgs(t, map[string]any{
			"id":      artboardID,
			"deletes": []any{"pages/a.html"},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeFailedPrecondition {
		t.Fatalf("finalized journey delete code = %s, want failed_precondition", code.Code)
	}

	// File operations fail closed without a blob store.
	noBlobRegistry := uiRegistry(t)
	if code := executeToolErrCode(t, noBlobRegistry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "readArtboardFile",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID, "path": "pages/a.html"}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("missing blob store read code = %s, want unavailable", code.Code)
	}
	if code := executeToolErrCode(t, noBlobRegistry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments: mustJSONArgs(t, map[string]any{
			"title": "Needs blob",
			"files": map[string]any{"writes": []any{map[string]any{
				"path": "pages/b.html", "content": "<html></html>",
			}}},
		}),
		Scope: alice,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("missing blob store create code = %s, want unavailable", code.Code)
	}

	// Parameter validation from the registry schema.
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "createArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("missing title code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.ArtboardIdentifier,
		Action:     "updateArtboard",
		Arguments:  mustJSONArgs(t, map[string]any{"id": artboardID}),
		Scope:      alice,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("missing revision code = %s, want invalid_arguments", code.Code)
	}
}
