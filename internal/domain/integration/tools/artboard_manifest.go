package tools

// ArtboardOpTypes lists the operations an artboard edit may contain.
var ArtboardOpTypes = []string{
	"addPage",
	"updatePage",
	"removePage",
	"addRound",
	"updateRound",
	"addGroup",
	"updateGroup",
	"removeGroup",
	"addBoard",
	"updateBoard",
	"removeBoard",
	"addEdge",
	"removeEdge",
	"setCheck",
}

func artboardManifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionArtboardRead}
	writePerm := []string{PermissionArtboardWrite}

	sourceSchema := map[string]any{
		"type":        "object",
		"description": "What the board shows: {kind:\"file\", path} of a file of this artboard, an .html page or an image (png/jpg/webp/gif/svg). Write the file in the same call (files) or before it. A decision board has no source.",
		"properties": map[string]any{
			"kind": map[string]any{"type": "string", "enum": []string{"file"}},
			"path": map[string]any{"type": "string"},
		},
		"required": []string{"kind", "path"},
	}

	filesProperties := map[string]any{
		"deletes": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Paths to delete. Boards showing a deleted file show it as missing.",
		},
		"edits": map[string]any{
			"type":        "array",
			"description": "Exact-text edits: oldText must appear once in the file.",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"newText": map[string]any{"type": "string"},
					"oldText": map[string]any{"type": "string"},
					"path":    map[string]any{"type": "string"},
				},
				"required": []string{"path", "oldText", "newText"},
			},
		},
		"writes": map[string]any{
			"type": "array",
			"description": "Whole files: {path, content} for text (html, css, js, json, svg), {path, fileRef} to copy " +
				"an image from <file id> or <image ref> in this conversation, or {path, fromCanvas: {canvasId, version?}} " +
				"to copy a Canvas page in (its assets land next to it).",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"content": map[string]any{"type": "string"},
					"fileRef": map[string]any{"type": "string"},
					"fromCanvas": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"canvasId": map[string]any{"type": "string"},
							"version":  map[string]any{"type": "integer"},
						},
						"required": []string{"canvasId"},
					},
					"path": map[string]any{"type": "string"},
				},
				"required": []string{"path"},
			},
		},
	}
	filesSchema := map[string]any{
		"type":        "object",
		"description": "Files of the artboard, applied before the ops. Paths are relative, like pages/checkout/a.html or shared/base.css.",
		"properties":  filesProperties,
	}

	boardSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"expected":    map[string]any{"type": "string"},
			"groupId":     map[string]any{"type": "string"},
			"h":           map[string]any{"type": "number"},
			"pageId":      map[string]any{"type": "string"},
			"recommended": map[string]any{"type": "boolean"},
			"roundId":     map[string]any{"type": "string"},
			"source":      sourceSchema,
			"title":       map[string]any{"type": "string"},
			"type":        map[string]any{"type": "string", "enum": []string{"html", "image", "video", "decision"}},
			"w":           map[string]any{"type": "number"},
			"x":           map[string]any{"type": "number"},
			"y":           map[string]any{"type": "number"},
		},
	}

	opSchema := map[string]any{
		"type": "object",
		"description": "One change. Fields per type: " +
			"addPage {page:{name}}; updatePage {id, patch:{name}}; removePage {id} (only when empty, never the last page); " +
			"addRound {round:{title, pageId?, batchId?}} opens one choice question; updateRound {id, patch:{title}}; " +
			"addGroup {group:{title, kind: journey|options|references|other, desc?, pageId?}}; updateGroup {id, patch:{title?, kind?, desc?}}; " +
			"removeGroup {id} (only when empty); addBoard {board:{title, x, y, w?, h?, groupId?, roundId?, pageId?, type?, source?, recommended?, expected?}}; " +
			"updateBoard {id, patch:{title?, x?, y?, w?, h?, groupId?, roundId?, source?, recommended?, expected?}}; " +
			"removeBoard {id}; addEdge {edge:{from, to, label?, condition?, isDefault?}}; removeEdge {id}; setCheck {boardId, expected}. " +
			"pageId defaults to the first page. Add ops may set ref; later ops in the same call use that ref wherever an id is expected.",
		"properties": map[string]any{
			"board":    boardSchema,
			"boardId":  map[string]any{"type": "string"},
			"edge":     map[string]any{"type": "object"},
			"expected": map[string]any{"type": "string"},
			"group":    map[string]any{"type": "object"},
			"id":       map[string]any{"type": "string"},
			"page":     map[string]any{"type": "object"},
			"patch": map[string]any{
				"type":       "object",
				"properties": map[string]any{"source": sourceSchema},
			},
			"ref":   map[string]any{"type": "string"},
			"round": map[string]any{"type": "object"},
			"type":  map[string]any{"type": "string", "enum": ArtboardOpTypes},
		},
		"required": []string{"type"},
	}

	idSchema := map[string]any{
		"type":        "string",
		"description": "Artboard id returned by createArtboard or listArtboards.",
	}

	return Manifest{
		Identifier:    ArtboardIdentifier,
		Name:          "Artboard",
		Description:   "Lay out design screens, flows and option rounds on the project artboard",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name: "createArtboard",
				Description: "Create an artboard for a requirement: the HTML pages and images it shows (files), " +
					"groups of boards, edges for the user journey, and rounds of options for the user to choose from. " +
					"It belongs to this conversation, and to the current project when there is one. Pass taskId only " +
					"to link an existing task; otherwise no task is created until the artboard is finalized.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"description": map[string]any{
							"type":        "string",
							"description": "One line shown on the board card.",
						},
						"files": filesSchema,
						"ops": map[string]any{
							"type":        "array",
							"items":       opSchema,
							"description": "Initial content, built with the same ops as updateArtboard.",
						},
						"taskId": map[string]any{
							"type":        "string",
							"description": "Existing task to link, by id or identifier such as PRJ-12.",
						},
						"title": map[string]any{
							"type":        "string",
							"description": "Board title, usually the requirement.",
						},
					},
					"required": []string{"title"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "updateArtboard",
				Description: "Apply file changes and ops to an artboard. Either everything applies or nothing does. " +
					"Pass the revision you last read; a stale revision is refused, so call readArtboard and retry.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"files":    filesSchema,
						"id":       idSchema,
						"ops":      map[string]any{"type": "array", "items": opSchema},
						"revision": map[string]any{"type": "integer", "description": "Revision from the last read or write."},
					},
					"required": []string{"id", "revision"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "readArtboard",
				Description: "Read an artboard: its pages, rounds with the user’s submitted choices, groups, boards " +
					"with the file each shows, edges, your open questions, the revision, the phase, and its files.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           map[string]any{"id": idSchema},
					"required":             []string{"id"},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name: "writeArtboardFiles",
				Description: "Write, edit or delete files of an artboard without touching the layout; needs no revision. " +
					"Use it to fill in the boards one per call after laying them out, and to fix a page after a comment.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"deletes": filesProperties["deletes"],
						"edits":   filesProperties["edits"],
						"id":      idSchema,
						"writes":  filesProperties["writes"],
					},
					"required": []string{"id"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name:        "readArtboardFile",
				Description: "Read one file of an artboard, to edit it with exact text.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"id":   idSchema,
						"path": map[string]any{"type": "string", "description": "File path, as listed by readArtboard."},
					},
					"required": []string{"id", "path"},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name:        "listArtboards",
				Description: "List the artboards of the current project, or of this conversation outside a project.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           map[string]any{},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name: "listArtboardComments",
				Description: "List the unresolved comment threads on an artboard, with their replies and what each " +
					"one is attached to. Threads returned here count as read by you.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           map[string]any{"id": idSchema},
					"required":             []string{"id"},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name:        "replyArtboardComment",
				Description: "Reply in a comment thread on an artboard.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"commentId": map[string]any{
							"type":        "string",
							"description": "Id of the thread, or of any comment in it.",
						},
						"content": map[string]any{"type": "string", "description": "Plain text."},
					},
					"required": []string{"commentId", "content"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name:        "resolveArtboardComment",
				Description: "Mark a comment thread resolved once what it asks for is done, or once your question in it is answered.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"commentId": map[string]any{
							"type":        "string",
							"description": "Id of the first comment of the thread.",
						},
					},
					"required": []string{"commentId"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "askArtboardQuestion",
				Description: "Ask the user a question on the artboard as a new comment thread, attached to a board, " +
					"a group or a page. The board cannot be finalized while the thread is unresolved.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"boardId": map[string]any{"type": "string", "description": "Board the question is about."},
						"content": map[string]any{
							"type":        "string",
							"description": "The question in plain text, with your suggestion.",
						},
						"groupId": map[string]any{"type": "string", "description": "Group the question is about."},
						"id":      idSchema,
						"pageId": map[string]any{
							"type":        "string",
							"description": "Page the question is about; defaults to the first page.",
						},
					},
					"required": []string{"id", "content"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
		},
	}
}
