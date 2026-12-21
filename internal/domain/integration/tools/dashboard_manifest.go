package tools

var (
	DashboardRuntimes         = []string{"node", "python", "bash"}
	DashboardOutputTypes      = []string{"stat", "list", "series", "table", "data"}
	DashboardPresetCategories = []string{
		"time", "weather", "dev", "life", "finance", "content", "business",
	}
)

func dashboardManifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionDashboardRead}
	writePerm := []string{PermissionDashboardWrite}
	dryRunPolicy := InterventionPolicy{
		Mode:   InterventionAlways,
		Type:   "dashboard_dry_run_audit",
		Reason: "Running a widget draft can use credentials or reach the network; the user must approve it.",
	}
	publishPolicy := InterventionPolicy{
		Mode:   InterventionAlways,
		Type:   "dashboard_publish",
		Reason: "Publishing makes the widget run on its schedule for the user.",
	}

	widgetID := map[string]any{
		"type":        "string",
		"description": "Widget id (uuid) returned by createWidgetDraft or listDashboards.",
	}
	versionID := map[string]any{
		"type": "string",
		"description": "Version id (uuid) of the exact draft, as returned by createWidgetDraft / " +
			"updateWidgetDraft (listDashboards shows the current draft id of existing widgets). " +
			"The user reviews and approves exactly this version.",
	}
	scriptSchema := map[string]any{
		"type": "string",
		"description": "The complete script. It must print exactly one JSON document matching outputType " +
			"to stdout; logs go to stderr. Never embed secrets — read them from environment variables " +
			"declared in manifest.env.",
	}
	runtimeSchema := map[string]any{
		"type":        "string",
		"enum":        DashboardRuntimes,
		"description": "node (global fetch, no npm packages), python (standard library only) or bash.",
	}
	outputTypeSchema := map[string]any{
		"type": "string",
		"enum": DashboardOutputTypes,
		"description": "Shape of the JSON the script prints: stat (one number), list (items), series " +
			"(time series), table (columns + rows), data (free-form JSON drawn by view.layout — for " +
			"rich cards such as weather).",
	}

	manifestSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"description":          "What the script needs to run and how the platform treats its output.",
		"properties": map[string]any{
			"env": map[string]any{
				"type": "array",
				"description": "Secrets / variables the script reads from its environment. Each is injected " +
					"from a connected account (connector) at run time and redacted from logs. For a LobeHub " +
					"Market connector the value is a placeholder that only works sent as the configured header " +
					"(default Authorization: Bearer) to the provider API host, which must be in network.allow.",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"connector":   map[string]any{"type": "string", "description": "Connector providing the value, e.g. \"github\", \"linear\"."},
						"description": map[string]any{"type": "string"},
						"field": map[string]any{
							"type": "string",
							"description": "For a connector holding several headers: which header to inject, e.g. " +
								"\"X-Api-Key\" (case-insensitive). Required then; ignored for single-secret connectors.",
						},
						"inject": map[string]any{
							"type":                 "object",
							"additionalProperties": false,
							"description": "LobeHub Market connectors only (github, linear, notion, vercel, …): " +
								"their variable holds a placeholder and the sandbox sets the real token as `header` " +
								"on requests to `host`. Defaults per provider (github → Authorization: Bearer on " +
								"api.github.com); set it only for another host or header. Every host must be in network.allow.",
							"properties": map[string]any{
								"header": map[string]any{"type": "string", "description": "Defaults to \"Authorization\"."},
								"host": map[string]any{
									"description": "API host (or list), exact or \"*.domain\".",
									"oneOf": []any{
										map[string]any{"type": "string"},
										map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
									},
								},
								"prefix": map[string]any{
									"type":        "string",
									"description": "Prepended to the token; defaults to \"Bearer \" for Authorization.",
								},
							},
							"required": []string{"host"},
						},
						"name":     map[string]any{"type": "string", "description": "Variable name, e.g. GITHUB_TOKEN."},
						"required": map[string]any{"type": "boolean"},
					},
					"required": []string{"name"},
				},
			},
			"metric": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"description":          "Record a stat's value on every published run for a long-term trend line. valuePath defaults to 'value'.",
				"properties": map[string]any{
					"key":       map[string]any{"type": "string"},
					"kind":      map[string]any{"type": "string", "enum": []string{"gauge", "counter"}},
					"unit":      map[string]any{"type": "string"},
					"valuePath": map[string]any{"type": "string"},
				},
				"required": []string{"key"},
			},
			"network": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"description":          "Hostnames the script calls. Without it the sandbox has no network.",
				"properties": map[string]any{
					"allow": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required": []string{"allow"},
			},
			"params": map[string]any{
				"type": "array",
				"description": "Settings a person fills in (city, target date, repository) that the script reads " +
					"from its environment as text. Never secrets — credentials go in env. Set value for this " +
					"widget; default is the fallback.",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"default":     map[string]any{"type": []string{"string", "number", "boolean"}},
						"description": map[string]any{"type": "string"},
						"label":       map[string]any{"type": "string", "description": "Human label, e.g. \"City\"."},
						"name": map[string]any{
							"type":        "string",
							"description": "UPPER_SNAKE_CASE env name, e.g. CITY.",
						},
						"options": map[string]any{
							"type":        "array",
							"description": "Choices of a select param.",
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"properties": map[string]any{
									"label": map[string]any{"type": "string"},
									"value": map[string]any{"type": "string"},
								},
								"required": []string{"value"},
							},
						},
						"required": map[string]any{"type": "boolean"},
						"type": map[string]any{
							"type": "string",
							"enum": []string{"string", "number", "boolean", "date", "select"},
						},
						"value": map[string]any{
							"type":        []string{"string", "number", "boolean"},
							"description": "This widget's value (a date as YYYY-MM-DD).",
						},
					},
					"required": []string{"name", "type"},
				},
			},
			"schedule": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"description":          "Suggested refresh cadence, applied when the widget is published, e.g. {\"pattern\":\"0 * * * *\"}.",
				"properties": map[string]any{
					"pattern":  map[string]any{"type": "string", "description": "5-field cron pattern."},
					"timezone": map[string]any{"type": "string", "description": "IANA timezone, e.g. Asia/Shanghai."},
				},
				"required": []string{"pattern"},
			},
			"timeoutMs": map[string]any{
				"type":        "number",
				"description": "Script time limit in ms. Default 30000, max 120000.",
			},
		},
	}

	viewSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"description":          "How the card looks.",
		"properties": map[string]any{
			"chart": map[string]any{"type": "string", "enum": []string{"line", "bar", "area"}},
			"columns": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Table column keys to show, in order.",
			},
			"html": map[string]any{
				"type": "string",
				"description": "A self-contained HTML document (inline CSS / JS / SVG / canvas) that draws the " +
					"whole card in a sandboxed frame — for visuals the layout nodes cannot express, such as an " +
					"illustrated scene or an animation. It reads the output from window.widgetData and cannot " +
					"load anything from the network. Takes precedence over layout.",
			},
			"layout": map[string]any{
				"type": "object",
				"description": "Declarative card template (a tree of stack / grid / text / icon / image / " +
					"progress / ring / dots / sparkline / badge / divider / spacer / repeat nodes) whose " +
					"values bind to the output by path. Required for outputType data; replaces the default " +
					"rendering for the other types.",
			},
			"limit": map[string]any{"type": "number", "description": "Maximum list / table rows on the card."},
			"surface": map[string]any{
				"type": []string{"string", "object"},
				"description": "Card background: a surface name (default, sky, cloudy, rain, storm, snow, night, " +
					"sunset, forest, ocean, sand, rose, slate) or a binding {\"bind\":\"data.x\",\"map\":{…}} " +
					"that picks one from the data.",
			},
		},
	}

	describeProps := map[string]any{
		"manifest": manifestSchema,
		"view":     viewSchema,
	}

	return Manifest{
		Identifier:    DashboardIdentifier,
		Aliases:       []string{LegacyDashboardIdentifier},
		Name:          "Dashboards",
		Description:   "Build live monitoring widgets from sandboxed scripts, preview them with real data and put them on dashboards",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name: "listDashboards",
				Description: "List the user's dashboards (in a project conversation, the project's dashboards " +
					"first, then the home ones) with the widgets placed on them, plus the widgets this agent " +
					"already owns (with publish and last-run status). Call before creating a widget to avoid " +
					"duplicates and to pick a dashboard.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           map[string]any{},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name: "listWidgetPresets",
				Description: "Ready-made widgets (weather, countdown, year progress, GitHub repository, Hacker " +
					"News, …) with their settings. Check it before writing a widget from scratch: install a " +
					"match with createWidgetDraft({presetId, params}).",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"category": map[string]any{
							"type":        "string",
							"enum":        DashboardPresetCategories,
							"description": "Only presets of this category.",
						},
					},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
			{
				Name: "createDashboard",
				Description: "Create an empty dashboard (in a project conversation it belongs to the project) " +
					"and return its id. Check listDashboards first so you do not duplicate an existing board; " +
					"to create a board for one widget, addWidgetToDashboard with newDashboardTitle does both " +
					"in one step.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"description": map[string]any{
							"type": "string",
							"description": "What the dashboard monitors and why, shown under its title, e.g. " +
								"\"Launch monitoring for iBench 0.1: hourly engagement of the announcement post and " +
								"daily GitHub stars since open-sourcing on 2026-10-29.\" At most 2000 characters.",
						},
						"title": map[string]any{
							"type":        "string",
							"description": "Dashboard title, e.g. \"iBench launch\". At most 200 characters.",
						},
					},
					"required": []string{"title", "description"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "createWidgetDraft",
				Description: "Create a monitoring widget and save its first draft. Nothing runs and nothing goes " +
					"live; call dryRunWidget next. The widget is owned by the current agent (and project, in a " +
					"project conversation). Pass presetId to install a preset from listWidgetPresets: its " +
					"script, manifest and view are used, params fills its settings, and any other field you " +
					"pass overrides the preset.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"params": map[string]any{
							"type":                 "object",
							"additionalProperties": map[string]any{"type": []string{"string", "number", "boolean"}},
							"description":          "With presetId: values for the preset's params by name, e.g. {\"CITY\":\"Hangzhou\"}.",
						},
						"presetId": map[string]any{
							"type":        "string",
							"description": "Id of a preset from listWidgetPresets to install.",
						},
						"description": map[string]any{
							"type":        "string",
							"description": "Metric definition (口径) shown on the card: data source, filters, time window and unit.",
						},
						"manifest":   describeProps["manifest"],
						"outputType": outputTypeSchema,
						"runtime":    runtimeSchema,
						"script":     scriptSchema,
						"title":      map[string]any{"type": "string", "description": "Short card title, e.g. \"Open bug issues\"."},
						"view":       describeProps["view"],
					},
					"required": []string{},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "updateWidgetDraft",
				Description: "Save a new draft of an existing widget. Omitted content fields keep the current " +
					"draft's values, so send only what changes. title / description update the widget itself. " +
					"Call dryRunWidget afterwards.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"changeNote": map[string]any{
							"type":        "string",
							"description": "One line on what changed in this draft, shown in version history.",
						},
						"description": map[string]any{
							"type":        "string",
							"description": "New metric definition (口径) when the logic changed.",
						},
						"manifest":   describeProps["manifest"],
						"outputType": outputTypeSchema,
						"runtime":    runtimeSchema,
						"script":     scriptSchema,
						"title":      map[string]any{"type": "string"},
						"view":       describeProps["view"],
						"widgetId":   widgetID,
					},
					"required": []string{"widgetId"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "dryRunWidget",
				Description: "Execute one exact draft version once in the sandbox and return its real output, " +
					"stdout/stderr and error. Never affects the live widget. A draft that declares connector " +
					"credentials (manifest.env) or network hosts (manifest.network.allow) runs only after the " +
					"user approves it. Fix the script with updateWidgetDraft and dry-run the new version again " +
					"until it succeeds.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"versionId": versionID,
						"widgetId":  widgetID,
					},
					"required": []string{"widgetId", "versionId"},
				},
				Permissions:  writePerm,
				Intervention: dryRunPolicy,
			},
			{
				Name: "requestPublish",
				Description: "Ask the user to publish one exact draft version so it runs on its schedule. The " +
					"user must confirm in the UI and exactly the versionId you pass goes live; it must have " +
					"succeeded in a dry run with exactly this content.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"summary": map[string]any{
							"type":        "string",
							"description": "One sentence for the confirmation card: what goes live and why.",
						},
						"versionId": versionID,
						"widgetId":  widgetID,
					},
					"required": []string{"widgetId", "versionId"},
				},
				Permissions:  writePerm,
				Intervention: publishPolicy,
			},
			{
				Name: "addWidgetToDashboard",
				Description: "Place a widget on a dashboard. Pass dashboardId from listDashboards, or " +
					"newDashboardTitle (with newDashboardDescription) to create a dashboard first (in a " +
					"project conversation it belongs to the project). Placing an unpublished widget is allowed.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"dashboardId": map[string]any{"type": "string", "description": "Existing dashboard id (uuid)."},
						"newDashboardDescription": map[string]any{
							"type": "string",
							"description": "Description of the new dashboard, shown under its title: what it monitors " +
								"and why. Only used with newDashboardTitle. At most 2000 characters.",
						},
						"newDashboardTitle": map[string]any{
							"type": "string",
							"description": "Create a new dashboard with this name and place the widget on it. " +
								"Titles over 200 characters are rejected.",
						},
						"widgetId": widgetID,
					},
					"required": []string{"widgetId"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "updateDashboard",
				Description: "Rename a dashboard or rewrite its description. Pass only what changes; an empty " +
					"description clears it. Only dashboards listDashboards shows are editable.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"dashboardId": map[string]any{
							"type":        "string",
							"description": "Dashboard id (uuid) from listDashboards or addWidgetToDashboard.",
						},
						"description": map[string]any{
							"type":        "string",
							"description": "New dashboard description: what the board monitors and why. At most 2000 characters.",
						},
						"title": map[string]any{
							"type":        "string",
							"description": "New dashboard title. At most 200 characters.",
						},
					},
					"required": []string{"dashboardId"},
				},
				Permissions:  writePerm,
				Intervention: never,
			},
			{
				Name: "getWidgetRuns",
				Description: "Recent runs of a widget (scheduled, manual and preview), newest first. Pass runId " +
					"to get that run's full output and logs.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"limit": map[string]any{
							"type":        "number",
							"description": "How many runs to list (1-50, default 10).",
						},
						"runId": map[string]any{
							"type":        "string",
							"description": "A run id to inspect in full.",
						},
						"widgetId": widgetID,
					},
					"required": []string{"widgetId"},
				},
				Permissions:  readPerm,
				Intervention: never,
			},
		},
	}
}
