package tools

func a2uiManifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionA2UIRead}
	writePerm := []string{PermissionA2UIWrite}

	sandboxSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"allowedNetworkDomains": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Explicit network domain allowlist the script needs (e.g. [\"api.github.com\"]).",
			},
			"command": map[string]any{
				"type":        "array",
				"minItems":    1,
				"items":       map[string]any{"type": "string"},
				"description": "Argv array run inside /workspace/script (e.g. [\"python3\", \"fetch.py\"]).",
			},
			"credentialKeys": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Authorized environment variable names required by the script.",
			},
			"entryFile": map[string]any{
				"type":        "string",
				"description": "Relative path of the primary script file inside files.",
			},
			"files": map[string]any{
				"type":                 "object",
				"additionalProperties": map[string]any{"type": "string"},
				"description":          "Map of relative script file paths to source contents.",
			},
			"timeoutMs": map[string]any{
				"type":        "number",
				"description": "Optional execution timeout in milliseconds (1000..120000, default 30000).",
			},
		},
		"required": []string{"entryFile", "files", "command"},
	}

	return Manifest{
		Identifier:    A2UIIdentifier,
		Name:          "Cards",
		Description:   "Answer with visual cards: reports, comparisons, schedules, charts, tables and forms",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name: "renderUI",
				Description: "Draw a card in the conversation from A2UI 1.0 messages for one surface: " +
					"createSurface, updateComponents (flat components with ids, one with id \"root\") and " +
					"optionally updateDataModel. Mostly for showing information visually (reports, " +
					"comparisons, schedules, profiles, metrics, charts, tables); also for multi-field input. " +
					"Design the layout for the content. Not for prose. Invalid cards come back with errors to fix.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"operations": map[string]any{
							"type":  "array",
							"items": map[string]any{"type": "object"},
							"description": "The A2UI messages, in order. Each is an object with \"version\": \"1.0\" " +
								"and one of createSurface, updateComponents, updateDataModel, all naming the same surfaceId.",
						},
					},
					"required": []string{"operations"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "readCardDocs",
				Description: "Read the full schema and a small example of the A2UI components or functions a " +
					"card will use, by name from the card guide index. Call it before using a component " +
					"whose props you are unsure of.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"components": map[string]any{
							"type":     "array",
							"minItems": 1,
							"maxItems": 8,
							"items":    map[string]any{"type": "string"},
							"description": "Component or function names from the index, e.g. " +
								"[\"Chart\", \"Table\", \"formatNumber\"].",
						},
					},
					"required": []string{"components"},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name: "createLiveSurface",
				Description: "Create a live, refreshable A2UI report backed by a sandbox script. The UI skeleton " +
					"(operations) and outputSchema are immutable after creation: bind every dynamic value with " +
					"{\"@path\": \"/...\"}, omit inline updateDataModel, and write the JSON dataModel to " +
					"$A2UI_OUTPUT_PATH (/workspace/output/data.json). Runs a dry-run first and returns errors to fix if it fails.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"operations": map[string]any{
							"type":  "array",
							"items": map[string]any{"type": "object"},
							"description": "Immutable A2UI 1.0 createSurface + updateComponents messages " +
								"(must NOT contain updateDataModel).",
						},
						"outputSchema": map[string]any{
							"type":        "object",
							"description": "Immutable JSON Schema describing the top-level JSON object written to data.json.",
						},
						"presentation": map[string]any{
							"type": "string",
							"enum": []string{"inline", "full"},
						},
						"sandbox": sandboxSchema,
						"title": map[string]any{
							"type":        "string",
							"description": "Short human-readable report title.",
						},
					},
					"required": []string{"title", "operations", "outputSchema", "sandbox"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "repairLiveSurfaceScript",
				Description: "Repair ONLY the sandbox fetch script of an existing LiveSurface when upstream data " +
					"sources fail. The UI skeleton and outputSchema stay immutable; the repaired script is " +
					"dry-run verified against the original outputSchema before saving.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"sandbox": sandboxSchema,
						"surfaceId": map[string]any{
							"type":        "string",
							"description": "Existing LiveSurface id to repair.",
						},
					},
					"required": []string{"surfaceId", "sandbox"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
		},
	}
}
