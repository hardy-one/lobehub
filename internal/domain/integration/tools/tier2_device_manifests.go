package tools

// Tier 2/3 and network builtin tool identifiers (mirrors
// packages/builtin-tool-*/src/types.ts and manifest.ts).
const (
	RemoteDeviceIdentifier    = "lobe-remote-device"
	LocalSystemIdentifier     = "lobe-local-system"
	ClaudeCodeIdentifier      = "claude-code"
	AgentEmailIdentifier      = "builtin-agent-mail"
	McpEventsIdentifier       = "lobe-mcp-events"
	CloudSandboxIdentifier    = "lobe-cloud-sandbox"
	BrowserIdentifier         = "lobe-browser"
	ImageGenerationIdentifier = "lobe-image-generation"
	VideoGenerationIdentifier = "lobe-video-generation"
	WebBrowsingIdentifier     = "lobe-web-browsing"
	WebhookIdentifier         = "lobe-webhook"
)

// Permission names declared by the Tier 2/3 manifests.
const (
	PermissionRemoteDeviceRead     = "device:read"
	PermissionRemoteDeviceWrite    = "device:write"
	PermissionLocalSystemRead      = "local-system:read"
	PermissionLocalSystemWrite     = "local-system:write"
	PermissionClaudeCodeRead       = "claude-code:read"
	PermissionClaudeCodeWrite      = "claude-code:write"
	PermissionAgentEmailRead       = "agent-email:read"
	PermissionAgentEmailWrite      = "agent-email:write"
	PermissionMcpEventsRead        = "mcp-events:read"
	PermissionMcpEventsWrite       = "mcp-events:write"
	PermissionCloudSandboxRead     = "cloud-sandbox:read"
	PermissionCloudSandboxWrite    = "cloud-sandbox:write"
	PermissionBrowserRead          = "browser:read"
	PermissionBrowserControl       = "browser:control"
	PermissionImageGenerationRead  = "image-generation:read"
	PermissionImageGenerationWrite = "image-generation:write"
	PermissionVideoGenerationRead  = "video-generation:read"
	PermissionVideoGenerationWrite = "video-generation:write"
	PermissionWebBrowsingRead      = "web-browsing:read"
	PermissionWebhookRead          = "webhook:read"
	PermissionWebhookWrite         = "webhook:write"
)

func neverPolicy() InterventionPolicy { return InterventionPolicy{Mode: InterventionNever} }

func requiredPolicy(typ, reason string) InterventionPolicy {
	return InterventionPolicy{Mode: InterventionRequired, Type: typ, Reason: reason}
}

func alwaysPolicy(typ, reason string) InterventionPolicy {
	return InterventionPolicy{Mode: InterventionAlways, Type: typ, Reason: reason}
}

func schemaString(description string) map[string]any {
	prop := map[string]any{"type": "string"}
	if description != "" {
		prop["description"] = description
	}
	return prop
}

func schemaNullableString(description string) map[string]any {
	prop := map[string]any{"type": []string{"string", "null"}}
	if description != "" {
		prop["description"] = description
	}
	return prop
}

func schemaNumber(description string) map[string]any {
	prop := map[string]any{"type": "number"}
	if description != "" {
		prop["description"] = description
	}
	return prop
}

func schemaInteger(description string) map[string]any {
	prop := map[string]any{"type": "integer"}
	if description != "" {
		prop["description"] = description
	}
	return prop
}

func schemaBoolean(description string) map[string]any {
	prop := map[string]any{"type": "boolean"}
	if description != "" {
		prop["description"] = description
	}
	return prop
}

func schemaEnum(values []string, description string) map[string]any {
	prop := map[string]any{"type": "string", "enum": values}
	if description != "" {
		prop["description"] = description
	}
	return prop
}

func schemaArray(items map[string]any, description string) map[string]any {
	prop := map[string]any{"type": "array", "items": items}
	if description != "" {
		prop["description"] = description
	}
	return prop
}

func schemaObject(props map[string]any, required []string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func schemaStrictObject(props map[string]any, required []string) map[string]any {
	schema := schemaObject(props, required)
	schema["additionalProperties"] = false
	return schema
}

func schemaMapValue(description string) map[string]any {
	prop := map[string]any{"type": "object", "additionalProperties": true}
	if description != "" {
		prop["description"] = description
	}
	return prop
}

func remoteDeviceManifest() Manifest {
	never := neverPolicy()
	return Manifest{
		Identifier:    RemoteDeviceIdentifier,
		Name:          "Remote Device",
		Description:   "Discover and manage remote desktop device connections.",
		Avatar:        "🖥️",
		SystemRole:    "Use remote device tools to list online desktop devices and activate one for device-bound operations.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "listOnlineDevices",
				Description:  "List all online desktop devices belonging to the current user.",
				Permissions:  []string{PermissionRemoteDeviceRead},
				Intervention: never,
				Parameters:   schemaObject(map[string]any{}, nil),
			},
			{
				Name:         "activateDevice",
				Description:  "Activate a specific desktop device by its ID.",
				Permissions:  []string{PermissionRemoteDeviceWrite},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"deviceId": schemaString("The unique identifier of the device to activate."),
				}, []string{"deviceId"}),
			},
		},
	}
}

func localSystemManifest() Manifest {
	never := neverPolicy()
	pathAudit := requiredPolicy("pathScopeAudit", "Access outside the working directory requires user approval.")
	writeProps := map[string]any{
		"path":    schemaString("The file path to write to."),
		"content": schemaString("The content to write."),
	}
	readFileProps := map[string]any{
		"path": schemaString("The file path to read."),
		"loc": map[string]any{
			"type":        "array",
			"description": "Optional [startLine, endLine] range, 0-based and end-exclusive.",
			"items":       map[string]any{"type": "number"},
		},
	}
	return Manifest{
		Identifier:    LocalSystemIdentifier,
		Name:          "Local System",
		Description:   "Access and manage local files and run shell commands on the active desktop device.",
		Avatar:        "📁",
		SystemRole:    "Use local system tools to read, search, edit and organize files and run shell commands on the user's device.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "readFile",
				Description:  "Read text, document or image files, optionally within a line range.",
				Permissions:  []string{PermissionLocalSystemRead},
				Intervention: pathAudit,
				Parameters:   schemaObject(readFileProps, []string{"path"}),
			},
			{
				Name:         "searchFiles",
				Description:  "Search files within the workspace by keywords and optional filters.",
				Permissions:  []string{PermissionLocalSystemRead},
				Intervention: pathAudit,
				Parameters: schemaObject(map[string]any{
					"keywords":        schemaString("The search keywords string."),
					"contentContains": schemaString("The file content must contain this string."),
					"createdAfter":    schemaString("Files created after this ISO 8601 date-time."),
					"createdBefore":   schemaString("Files created before this ISO 8601 date-time."),
					"modifiedAfter":   schemaString("Files modified after this ISO 8601 date-time."),
					"modifiedBefore":  schemaString("Files modified before this ISO 8601 date-time."),
					"exclude":         schemaArray(schemaString(""), "Paths to exclude."),
					"fileTypes":       schemaArray(schemaString(""), "File types to include."),
					"scope":           schemaString("Working directory scope."),
					"limit":           schemaNumber("Maximum number of results."),
					"liveUpdate":      schemaBoolean("Whether to update results live."),
					"sortBy":          schemaEnum([]string{"name", "date", "size"}, "Sort field."),
					"sortDirection":   schemaEnum([]string{"asc", "desc"}, "Sort direction."),
				}, []string{"keywords"}),
			},
			{
				Name:         "moveFiles",
				Description:  "Move or rename multiple files or directories.",
				Permissions:  []string{PermissionLocalSystemWrite},
				Intervention: pathAudit,
				Parameters: schemaObject(map[string]any{
					"items": schemaArray(schemaObject(map[string]any{
						"oldPath": schemaString("Current absolute path."),
						"newPath": schemaString("Target absolute path."),
					}, []string{"oldPath", "newPath"}), "Move operations."),
				}, []string{"items"}),
			},
			{
				Name:         "writeFile",
				Description:  "Write content to a file, overwriting or creating it.",
				Permissions:  []string{PermissionLocalSystemWrite},
				Intervention: pathAudit,
				Parameters:   schemaObject(writeProps, []string{"path", "content"}),
			},
			{
				Name:         "editFile",
				Description:  "Perform exact string replacements in a file.",
				Permissions:  []string{PermissionLocalSystemWrite},
				Intervention: pathAudit,
				Parameters: schemaObject(map[string]any{
					"file_path":   schemaString("The absolute path to the file to modify."),
					"old_string":  schemaString("The exact text to replace."),
					"new_string":  schemaString("The replacement text."),
					"replace_all": schemaBoolean("Replace all occurrences when true."),
				}, []string{"file_path", "old_string", "new_string"}),
			},
			{
				Name:         "runCommand",
				Description:  "Start a terminal session to execute a shell command.",
				Permissions:  []string{PermissionLocalSystemWrite},
				Intervention: requiredPolicy("shellCommandApproval", "Running a shell command requires user approval."),
				Parameters: schemaObject(map[string]any{
					"command":           schemaString("The shell command to execute."),
					"description":       schemaString("Clear description of what this command does."),
					"credentialKey":     schemaString("Approved saved key-value environment key for managed cloud computers."),
					"env":               map[string]any{"type": "object", "additionalProperties": schemaString(""), "description": "Optional non-secret environment variables."},
					"run_in_background": schemaBoolean("Return immediately after starting a terminal session."),
					"timeout":           schemaNumber("Wait timeout in milliseconds (default 60000, max 600000)."),
				}, []string{"description", "command"}),
			},
			{
				Name:         "getCommandOutput",
				Description:  "Retrieve output from a running or completed background shell command.",
				Permissions:  []string{PermissionLocalSystemRead},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"shell_id": schemaString("The ID of the background shell."),
					"filter":   schemaString("Optional regex filter for output lines."),
					"timeout":  schemaNumber("Wait timeout in milliseconds (default 60000, max 600000)."),
				}, []string{"shell_id"}),
			},
			{
				Name:         "killCommand",
				Description:  "Kill a running background shell command by its ID.",
				Permissions:  []string{PermissionLocalSystemWrite},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"shell_id": schemaString("The ID of the background shell to kill."),
				}, []string{"shell_id"}),
			},
			{
				Name:         "grepContent",
				Description:  "Search file content with regular expressions.",
				Permissions:  []string{PermissionLocalSystemRead},
				Intervention: pathAudit,
				Parameters: schemaObject(map[string]any{
					"pattern":     schemaString("Regular expression pattern."),
					"-A":          schemaNumber("Lines after each match."),
					"-B":          schemaNumber("Lines before each match."),
					"-C":          schemaNumber("Lines before and after each match."),
					"-i":          schemaBoolean("Case-insensitive search."),
					"-n":          schemaBoolean("Show line numbers."),
					"glob":        schemaString("Glob pattern to filter files."),
					"head_limit":  schemaNumber("Limit output to first N results."),
					"multiline":   schemaBoolean("Enable multiline mode."),
					"output_mode": schemaEnum([]string{"content", "files_with_matches", "count"}, "Output mode."),
					"scope":       schemaString("Working directory scope."),
					"type":        schemaString("File type to search."),
				}, []string{"pattern"}),
			},
			{
				Name:         "globFiles",
				Description:  "Find files matching standard glob patterns.",
				Permissions:  []string{PermissionLocalSystemRead},
				Intervention: pathAudit,
				Parameters: schemaObject(map[string]any{
					"pattern": schemaString("The glob pattern to match files against."),
					"scope":   schemaString("Working directory scope."),
					"limit":   schemaNumber("Maximum number of matches."),
				}, []string{"pattern"}),
			},
		},
	}
}

func claudeCodeManifest() Manifest {
	never := neverPolicy()
	execApproval := requiredPolicy("claudeCodeExecution", "Claude Code execution or mutation actions require user approval.")
	questionApproval := requiredPolicy("userQuestion", "Answering a Claude Code clarifying question requires user input.")
	read := []string{PermissionClaudeCodeRead}
	write := []string{PermissionClaudeCodeWrite}

	taskStatus := schemaEnum([]string{"pending", "in_progress", "completed", "deleted"}, "Task status.")
	todoStatus := schemaEnum([]string{"pending", "in_progress", "completed"}, "Todo status.")

	return Manifest{
		Identifier:    ClaudeCodeIdentifier,
		Name:          "Claude Code",
		Description:   "Contract manifest for tools emitted by the Claude Code heterogeneous agent adapter.",
		Avatar:        "🤖",
		SystemRole:    "Claude Code emits tool_use blocks with these canonical action names; route execution to the injected external runner.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "Agent",
				Description:  "Spawn a subagent.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"description":   schemaString("Short description of the delegated work."),
					"prompt":        schemaString("Initial prompt for the subagent."),
					"subagent_type": schemaString("Subagent template type."),
				}, nil),
			},
			{
				Name:         "askUserQuestion",
				Description:  "Ask the user one to four clarifying questions.",
				Permissions:  read,
				Intervention: questionApproval,
				Parameters: schemaObject(map[string]any{
					"questions": map[string]any{
						"type":        "array",
						"minItems":    1,
						"maxItems":    4,
						"description": "Questions to present to the user.",
						"items": schemaObject(map[string]any{
							"header":      schemaString("Short question header."),
							"question":    schemaString("Question text."),
							"description": schemaString("Optional supporting description."),
							"multiSelect": schemaBoolean("Allow multiple selections."),
							"options": map[string]any{
								"type":        "array",
								"minItems":    2,
								"maxItems":    4,
								"description": "Available choices.",
								"items": schemaObject(map[string]any{
									"label":       schemaString("Visible option label."),
									"description": schemaString("Optional option description."),
									"id":          schemaString("Stable option value."),
									"recommended": schemaBoolean("Marks a recommended option."),
								}, []string{"label"}),
							},
						}, []string{"header", "question", "options"}),
					},
				}, []string{"questions"}),
			},
			{
				Name:         "Bash",
				Description:  "Run a shell command.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"command":           schemaString("Shell command to execute."),
					"description":       schemaString("Description of the command."),
					"timeout":           schemaNumber("Timeout in milliseconds."),
					"run_in_background": schemaBoolean("Run as a background command."),
				}, []string{"command"}),
			},
			{
				Name:         "Edit",
				Description:  "Edit an exact string replacement in a file.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"file_path":   schemaString("Absolute path to the file."),
					"old_string":  schemaString("Text to replace."),
					"new_string":  schemaString("Replacement text."),
					"replace_all": schemaBoolean("Replace all occurrences."),
				}, []string{"file_path", "old_string", "new_string"}),
			},
			{
				Name:         "EnterWorktree",
				Description:  "Create or enter an isolated git worktree.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"name": schemaString("New worktree name."),
					"path": schemaString("Existing worktree path."),
				}, nil),
			},
			{
				Name:         "ExitWorktree",
				Description:  "Leave an isolated git worktree.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"action":          schemaEnum([]string{"keep", "remove"}, "Keep or remove the worktree."),
					"discard_changes": schemaBoolean("Discard uncommitted changes when removing."),
				}, []string{"action"}),
			},
			{
				Name:         "Glob",
				Description:  "Find files matching a glob pattern.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"pattern": schemaString("Glob pattern."),
					"path":    schemaString("Base path."),
				}, []string{"pattern"}),
			},
			{
				Name:         "Grep",
				Description:  "Search file content with a regular expression.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"pattern":     schemaString("Regular expression."),
					"path":        schemaString("Search path."),
					"glob":        schemaString("File glob filter."),
					"output_mode": schemaEnum([]string{"content", "files_with_matches", "count"}, "Output mode."),
				}, []string{"pattern"}),
			},
			{
				Name:         "Monitor",
				Description:  "Start a long-running monitored command.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"command":     schemaString("Command to monitor."),
					"description": schemaString("One-line summary."),
					"persistent":  schemaBoolean("Keep the monitor across turns."),
					"timeout_ms":  schemaNumber("Wall-clock cap in milliseconds."),
				}, []string{"command"}),
			},
			{
				Name:         "Read",
				Description:  "Read a file.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"file_path": schemaString("Absolute path to read."),
					"offset":    schemaNumber("Start line offset."),
					"limit":     schemaNumber("Maximum lines to read."),
				}, []string{"file_path"}),
			},
			{
				Name:         "ScheduleWakeup",
				Description:  "Schedule a self-paced wakeup in [60, 3600] seconds.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"delaySeconds": schemaNumber("Delay in seconds, clamped to [60, 3600]."),
					"prompt":       schemaString("Prompt for the wakeup turn."),
					"reason":       schemaString("Short reason shown in telemetry."),
				}, nil),
			},
			{
				Name:         "SendMessage",
				Description:  "Message a peer agent.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"to":        schemaString("Recipient agent id."),
					"recipient": schemaString("Alias for recipient agent id."),
					"message":   schemaString("Message body."),
					"content":   schemaString("Alias for message body."),
					"summary":   schemaString("Short recap shown on the card."),
					"type":      schemaString("Delivery kind; usually message."),
				}, nil),
			},
			{
				Name:         "Skill",
				Description:  "Activate an installed skill.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"skill": schemaString("Skill name to activate."),
				}, nil),
			},
			{
				Name:         "TaskCreate",
				Description:  "Create one task in the Claude Code task list.",
				Permissions:  write,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"subject":     schemaString("Task subject."),
					"description": schemaString("Task description."),
					"activeForm":  schemaString("Present-continuous label."),
					"metadata":    schemaMapValue("Optional metadata."),
				}, []string{"subject", "description"}),
			},
			{
				Name:         "TaskGet",
				Description:  "Inspect one task by id.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"taskId": schemaString("Task id."),
				}, []string{"taskId"}),
			},
			{
				Name:         "TaskList",
				Description:  "List all tasks.",
				Permissions:  read,
				Intervention: never,
				Parameters:   schemaObject(map[string]any{}, nil),
			},
			{
				Name:         "TaskOutput",
				Description:  "Retrieve output from a running or completed background task.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"task_id":  schemaString("Background task id."),
					"shell_id": schemaString("Legacy background shell id alias."),
					"block":    schemaBoolean("Wait for completion."),
					"timeout":  schemaNumber("Wait timeout in milliseconds."),
				}, nil),
			},
			{
				Name:         "TaskStop",
				Description:  "Stop a background task.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"task_id":  schemaString("Task id."),
					"shell_id": schemaString("Legacy background shell id."),
				}, nil),
			},
			{
				Name:         "TaskUpdate",
				Description:  "Update or delete a task.",
				Permissions:  write,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"taskId":       schemaString("Task id."),
					"subject":      schemaString("Task subject."),
					"description":  schemaString("Task description."),
					"activeForm":   schemaString("Present-continuous label."),
					"owner":        schemaString("Task owner."),
					"status":       taskStatus,
					"addBlockedBy": schemaArray(schemaString(""), "Task ids this task is blocked by."),
					"addBlocks":    schemaArray(schemaString(""), "Task ids this task blocks."),
					"metadata":     schemaMapValue("Optional metadata."),
				}, []string{"taskId"}),
			},
			{
				Name:         "TodoWrite",
				Description:  "Update the session todo list.",
				Permissions:  write,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"todos": schemaArray(schemaObject(map[string]any{
						"activeForm": schemaString("Present-continuous form."),
						"content":    schemaString("Imperative description."),
						"status":     todoStatus,
					}, []string{"activeForm", "content", "status"}), "Todo items."),
				}, []string{"todos"}),
			},
			{
				Name:         "ToolSearch",
				Description:  "Load schemas for deferred tools.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"query":       schemaString("select:<name> or keyword query."),
					"max_results": schemaNumber("Maximum number of results."),
				}, []string{"query"}),
			},
			{
				Name:         "WebFetch",
				Description:  "Fetch a URL and ask the model to extract a prompt-relevant answer.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"url":    schemaString("Absolute http(s) URL to fetch."),
					"prompt": schemaString("Extraction prompt."),
				}, []string{"url"}),
			},
			{
				Name:         "WebSearch",
				Description:  "Search the web via Anthropic hosted search.",
				Permissions:  read,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"query":           schemaString("Search query."),
					"allowed_domains": schemaArray(schemaString(""), "Allowed domains."),
					"blocked_domains": schemaArray(schemaString(""), "Blocked domains."),
				}, []string{"query"}),
			},
			{
				Name:         "Write",
				Description:  "Write a file.",
				Permissions:  write,
				Intervention: execApproval,
				Parameters: schemaObject(map[string]any{
					"file_path": schemaString("Absolute path to write."),
					"content":   schemaString("File content."),
				}, []string{"file_path", "content"}),
			},
		},
	}
}

func cloudSandboxManifest() Manifest {
	never := neverPolicy()
	sandboxApproval := requiredPolicy("sandboxOperation", "Sandbox code execution or mutation requires user approval.")
	return Manifest{
		Identifier:    CloudSandboxIdentifier,
		Name:          "Cloud Sandbox",
		Description:   "Execute code, manage files and run shell commands in an isolated cloud environment.",
		Avatar:        "💻",
		SystemRole:    "Use cloud sandbox tools for computation, validation and file operations in a persistent isolated sandbox.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "executeCode",
				Description:  "Execute Python, JavaScript or TypeScript code in the sandbox.",
				Permissions:  []string{PermissionCloudSandboxWrite},
				Intervention: sandboxApproval,
				Parameters: schemaObject(map[string]any{
					"description": schemaString("Brief description of what the code does."),
					"language":    schemaEnum([]string{"python", "javascript", "typescript"}, "Programming language."),
					"code":        schemaString("Code to execute."),
				}, []string{"description", "language", "code"}),
			},
			{
				Name:         "listFiles",
				Description:  "List files and folders in a directory.",
				Permissions:  []string{PermissionCloudSandboxRead},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"directoryPath": schemaString("The directory path to list."),
				}, []string{"directoryPath"}),
			},
			{
				Name:         "readFile",
				Description:  "Read text or image files in the sandbox.",
				Permissions:  []string{PermissionCloudSandboxRead},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"path":      schemaString("The file path to read."),
					"startLine": schemaNumber("Start line number (1-based)."),
					"endLine":   schemaNumber("End line number (1-based, inclusive)."),
				}, []string{"path"}),
			},
			{
				Name:         "searchFiles",
				Description:  "Search files within the sandbox by keyword and filters.",
				Permissions:  []string{PermissionCloudSandboxRead},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"directory":      schemaString("Directory to search in."),
					"keyword":        schemaString("Filename keyword filter."),
					"fileType":       schemaString("File type or extension filter."),
					"modifiedAfter":  schemaString("Modified time lower bound."),
					"modifiedBefore": schemaString("Modified time upper bound."),
				}, []string{"directory"}),
			},
			{
				Name:         "moveFiles",
				Description:  "Move or rename multiple files or directories.",
				Permissions:  []string{PermissionCloudSandboxWrite},
				Intervention: sandboxApproval,
				Parameters: schemaObject(map[string]any{
					"operations": schemaArray(schemaObject(map[string]any{
						"source":      schemaString("Current path."),
						"destination": schemaString("Target path."),
					}, []string{"source", "destination"}), "Move operations."),
				}, []string{"operations"}),
			},
			{
				Name:         "writeFile",
				Description:  "Write content to a file in the sandbox.",
				Permissions:  []string{PermissionCloudSandboxWrite},
				Intervention: sandboxApproval,
				Parameters: schemaObject(map[string]any{
					"path":              schemaString("File path."),
					"content":           schemaString("File content."),
					"createDirectories": schemaBoolean("Create parent directories when missing."),
				}, []string{"path", "content"}),
			},
			{
				Name:         "editFile",
				Description:  "Perform exact string replacements in a sandbox file.",
				Permissions:  []string{PermissionCloudSandboxWrite},
				Intervention: sandboxApproval,
				Parameters: schemaObject(map[string]any{
					"path":    schemaString("Absolute path to edit."),
					"search":  schemaString("Exact text to search for."),
					"replace": schemaString("Replacement text."),
					"all":     schemaBoolean("Replace all occurrences."),
				}, []string{"path", "search", "replace"}),
			},
			{
				Name:         "runCommand",
				Description:  "Execute a shell command with optional background execution.",
				Permissions:  []string{PermissionCloudSandboxWrite},
				Intervention: sandboxApproval,
				Parameters: schemaObject(map[string]any{
					"description": schemaString("Brief description of the command."),
					"command":     schemaString("Shell command to execute."),
					"background":  schemaBoolean("Run in background and return commandId."),
					"timeout":     schemaNumber("Timeout in milliseconds (default 120000)."),
				}, []string{"description", "command"}),
			},
			{
				Name:         "getCommandOutput",
				Description:  "Retrieve new output from a background command.",
				Permissions:  []string{PermissionCloudSandboxRead},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"commandId": schemaString("Background command id."),
				}, []string{"commandId"}),
			},
			{
				Name:         "killCommand",
				Description:  "Kill a running background command.",
				Permissions:  []string{PermissionCloudSandboxWrite},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"commandId": schemaString("Background command id."),
				}, []string{"commandId"}),
			},
			{
				Name:         "grepContent",
				Description:  "Search file content with regular expression patterns.",
				Permissions:  []string{PermissionCloudSandboxRead},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"pattern":     schemaString("Regular expression pattern."),
					"directory":   schemaString("Directory to search in."),
					"filePattern": schemaString("File name glob filter."),
					"recursive":   schemaBoolean("Search recursively (default true)."),
				}, []string{"pattern", "directory"}),
			},
			{
				Name:         "globFiles",
				Description:  "Find files matching standard glob patterns.",
				Permissions:  []string{PermissionCloudSandboxRead},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"pattern":   schemaString("The glob pattern to match."),
					"directory": schemaString("Base directory."),
				}, []string{"pattern"}),
			},
			{
				Name:         "exportFile",
				Description:  "Export a sandbox file to cloud storage.",
				Permissions:  []string{PermissionCloudSandboxWrite},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"path": schemaString("The path of the file in the sandbox to export."),
				}, []string{"path"}),
			},
			{
				Name:         "analyzeStorage",
				Description:  "Analyze persistent drive usage by category and largest items.",
				Permissions:  []string{PermissionCloudSandboxRead},
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"top": schemaNumber("Largest items per category (default 20, max 50)."),
				}, nil),
			},
			{
				Name:         "deleteFiles",
				Description:  "Permanently delete files or folders on the persistent drive.",
				Permissions:  []string{PermissionCloudSandboxWrite},
				Intervention: alwaysPolicy("cloudSandboxDeleteAudit", "Deleting persistent files requires confirmation."),
				Parameters: schemaObject(map[string]any{
					"paths": map[string]any{
						"type":        "array",
						"description": "Absolute or working-directory relative paths to delete (at most 100).",
						"maxItems":    100,
						"items":       schemaString(""),
					},
					"regenerableOnly": schemaBoolean("Allow unattended deletion only when every path is regenerable."),
				}, []string{"paths"}),
			},
		},
	}
}

func browserManifest() Manifest {
	never := neverPolicy()
	read := []string{PermissionBrowserRead}
	control := []string{PermissionBrowserControl}
	return Manifest{
		Identifier:    BrowserIdentifier,
		Name:          "Browser",
		Description:   "Drive a browser on the device: navigate, inspect pages, click, fill forms and capture screenshots.",
		Avatar:        "🌐",
		SystemRole:    "Use browser tools to operate the in-app browser on the active desktop device or connected headless browser.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "navigate",
				Description:  "Open an absolute http(s) URL in the browser.",
				Permissions:  control,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"url": schemaString("Absolute http(s) URL to open."),
				}, []string{"url"}),
			},
			{
				Name:         "snapshot",
				Description:  "Capture an accessibility snapshot of the current page.",
				Permissions:  read,
				Intervention: never,
				Parameters:   schemaObject(map[string]any{}, nil),
			},
			{
				Name:         "click",
				Description:  "Click an element by snapshot ref or viewport coordinates.",
				Permissions:  control,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"ref": schemaString("Element ref from the latest snapshot."),
					"x":   schemaNumber("Viewport x coordinate."),
					"y":   schemaNumber("Viewport y coordinate."),
				}, nil),
			},
			{
				Name:         "fill",
				Description:  "Fill a text input, textarea, contenteditable or select.",
				Permissions:  control,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"ref":     schemaString("Element ref from the latest snapshot."),
					"text":    schemaString("Text to fill or option value/label."),
					"oldText": schemaString("Exact passage to replace in a code editor."),
					"submit":  schemaBoolean("Press Enter after filling."),
				}, []string{"ref", "text"}),
			},
			{
				Name:         "press",
				Description:  "Send a key or key combination to the focused element.",
				Permissions:  control,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"key": schemaString("Key or key combination."),
				}, []string{"key"}),
			},
			{
				Name:         "scroll",
				Description:  "Scroll the page vertically or horizontally.",
				Permissions:  control,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"dx": schemaNumber("Horizontal pixels to scroll."),
					"dy": schemaNumber("Vertical pixels to scroll; positive scrolls down."),
				}, []string{"dy"}),
			},
			{
				Name:         "setViewport",
				Description:  "Lay the page out at a fixed viewport size in CSS pixels.",
				Permissions:  control,
				Intervention: never,
				Parameters: schemaObject(map[string]any{
					"width": map[string]any{
						"type": "integer", "minimum": 320, "maximum": 3840,
						"description": "Viewport width in CSS pixels (320-3840).",
					},
					"height": map[string]any{
						"type": "integer", "minimum": 240, "maximum": 2160,
						"description": "Viewport height in CSS pixels (240-2160).",
					},
				}, nil),
			},
			{
				Name:         "screenshot",
				Description:  "Capture a screenshot of the current page.",
				Permissions:  read,
				Intervention: never,
				Parameters:   schemaObject(map[string]any{}, nil),
			},
			{
				Name:         "readPage",
				Description:  "Extract the readable text content of the current page.",
				Permissions:  read,
				Intervention: never,
				Parameters:   schemaObject(map[string]any{}, nil),
			},
		},
	}
}
