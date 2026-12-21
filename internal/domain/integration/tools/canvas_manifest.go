package tools

func canvasManifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionCanvasRead}
	writePerm := []string{PermissionCanvasWrite}

	canvasIDSchema := map[string]any{
		"type":        "string",
		"description": "Canvas id returned by createCanvas or listCanvases.",
	}
	fileWriteSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"content": map[string]any{
				"type":        "string",
				"description": "Full file content. Base64 when encoding is \"base64\". Omit when fileRef is given.",
			},
			"encoding": map[string]any{
				"type":        "string",
				"enum":        []string{"utf8", "base64"},
				"description": "Use \"base64\" for small generated binary assets. Defaults to utf8.",
			},
			"fileRef": map[string]any{
				"type": "string",
				"description": "Copy an existing file into the project instead of writing content: a file id " +
					"from <file id=\"...\"> or a media ref from <image ref=\"...\"> in this conversation.",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Project-relative path, e.g. \"index.html\" or \"img/logo.png\".",
			},
		},
		"required": []string{"path"},
	}

	return Manifest{
		Identifier:    CanvasIdentifier,
		Name:          "Canvas",
		Description:   "Default for reports, analyses, comparisons and data dashboards: a versioned page built from LobeHub components",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name: "readCanvasGuide",
				Description: "Return the Canvas rules and the full component reference. Call once per conversation " +
					"before createCanvas or updateCanvas; they are refused until you have.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           map[string]any{},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name: "createCanvas",
				Description: "Create a Canvas from project files. The project needs index.html. Files are validated " +
					"against the component reference; a rejected save lists each problem as file:line and creates nothing.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"description": map[string]any{
							"type":        "string",
							"description": "One-line summary shown on the card, e.g. the conclusion.",
						},
						"files": map[string]any{
							"type":        "array",
							"items":       fileWriteSchema,
							"description": "Project files.",
						},
						"title": map[string]any{
							"type":        "string",
							"description": "Short title shown on the card.",
						},
					},
					"required": []string{"title", "files"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "updateCanvas",
				Description: "Change an existing Canvas. Edits replace exact text (oldText must appear exactly once " +
					"in the file), writes replace or add whole files, deletes remove files. Applied together as one " +
					"new version; a rejected save changes nothing.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"canvasId":    canvasIDSchema,
						"deletes":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Paths to delete."},
						"description": map[string]any{"type": "string", "description": "New one-line summary."},
						"edits": map[string]any{
							"type":        "array",
							"description": "Exact-text replacements.",
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"properties": map[string]any{
									"newText": map[string]any{"type": "string"},
									"oldText": map[string]any{
										"type":        "string",
										"description": "Text to replace; must appear exactly once.",
									},
									"path": map[string]any{"type": "string"},
								},
								"required": []string{"path", "oldText", "newText"},
							},
						},
						"title":  map[string]any{"type": "string", "description": "New title."},
						"writes": map[string]any{"type": "array", "items": fileWriteSchema, "description": "Whole files to add or replace."},
					},
					"required": []string{"canvasId"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name:        "readCanvas",
				Description: "Read a Canvas's file list and the contents of its text files. Pass paths to read only some files.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"canvasId": canvasIDSchema,
						"paths": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "Files to read. Defaults to every text file.",
						},
					},
					"required": []string{"canvasId"},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name:        "listCanvases",
				Description: "List the Canvases this agent has made, newest first.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           map[string]any{},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
		},
	}
}
