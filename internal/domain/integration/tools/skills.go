package tools

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

const (
	skillsDefaultCommandTimeout = 60_000
	skillsMaxCommandTimeout     = 600_000
)

var skillNamePattern = regexp.MustCompile(`^[a-z0-9-]{1,80}$`)

// SkillsPort is the domain port consumed by the skills tool. Skill execution,
// command runners, file export and authoring persistence stay behind it.
type SkillsPort interface {
	ActivateSkill(ctx context.Context, scope Scope, name string) (ActivatedSkill, error)
	ReadReference(ctx context.Context, scope Scope, id, path string) (SkillReference, error)
	RunCommand(ctx context.Context, scope Scope, input SkillRunCommandInput) (SkillCommandResult, error)
	GetCommandOutput(ctx context.Context, scope Scope, shellID string) (SkillCommandResult, error)
	ExecScript(ctx context.Context, scope Scope, command, description string) (SkillCommandResult, error)
	ExportFile(ctx context.Context, scope Scope, path, filename string) (SkillExportResult, error)
	ListSkills(ctx context.Context, scope Scope) ([]AgentSkillSummary, error)
	GetSkill(ctx context.Context, scope Scope, id, name string) (AgentSkillDetail, error)
	CreateSkill(ctx context.Context, scope Scope, input AgentSkillCreateInput) (AgentSkillWriteResult, error)
	UpdateSkill(ctx context.Context, scope Scope, input AgentSkillUpdateInput) (AgentSkillWriteResult, error)
}

// ActivatedSkill is the activated skill projection.
type ActivatedSkill struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Title        string `json:"title,omitempty"`
	Description  string `json:"description,omitempty"`
	Source       string `json:"source,omitempty"`
	HasResources bool   `json:"hasResources"`
	Content      string `json:"-"`
}

// SkillReference is a skill reference file projection.
type SkillReference struct {
	ID       string `json:"id,omitempty"`
	Path     string `json:"path"`
	FullPath string `json:"fullPath,omitempty"`
	Encoding string `json:"encoding"`
	FileType string `json:"fileType"`
	Size     int    `json:"size"`
	Content  string `json:"-"`
}

// SkillRunCommandInput is the runCommand payload.
type SkillRunCommandInput struct {
	Command     string `json:"command"`
	Description string `json:"description,omitempty"`
	Timeout     int    `json:"timeout"`
}

// SkillCommandResult is one command execution result.
type SkillCommandResult struct {
	Command                    string         `json:"command,omitempty"`
	ExecutionEnv               string         `json:"executionEnv,omitempty"`
	ExitCode                   *int           `json:"exitCode,omitempty"`
	Output                     string         `json:"output,omitempty"`
	OutputFiles                map[string]any `json:"outputFiles,omitempty"`
	ShellID                    string         `json:"shellId,omitempty"`
	SessionExpiredAndRecreated bool           `json:"sessionExpiredAndRecreated,omitempty"`
	Stderr                     string         `json:"stderr,omitempty"`
}

// SkillExportResult is the exportFile projection.
type SkillExportResult struct {
	FileID   string `json:"fileId,omitempty"`
	Filename string `json:"filename"`
	MimeType string `json:"mimeType,omitempty"`
	Size     int64  `json:"size,omitempty"`
	URL      string `json:"url,omitempty"`
}

// AgentSkillSummary is one agent skill list item.
type AgentSkillSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     int    `json:"version"`
}

// AgentSkillFile is a supporting file beside SKILL.md.
type AgentSkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// AgentSkillDetail is the full skill projection.
type AgentSkillDetail struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Version     int              `json:"version"`
	Body        string           `json:"body"`
	Files       []AgentSkillFile `json:"files"`
	Versions    []map[string]any `json:"versions,omitempty"`
}

// AgentSkillCreateInput is the createSkill payload.
type AgentSkillCreateInput struct {
	Name        string
	Description string
	Body        string
	Note        string
	Files       []AgentSkillFile
}

// AgentSkillUpdateInput is the updateSkill payload.
type AgentSkillUpdateInput struct {
	ID          string
	Name        string
	BaseVersion *int
	Body        *string
	ChangeType  string
	Description *string
	Note        string
	RemoveFiles []string
	UpsertFiles []AgentSkillFile
}

// AgentSkillWriteResult is the create/update projection.
type AgentSkillWriteResult struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Version int      `json:"version"`
	Files   []string `json:"files"`
	URL     string   `json:"url,omitempty"`
}

// SkillsTool implements builtin-skills with the legacy lobe-skills alias.
type SkillsTool struct {
	port SkillsPort
}

// NewSkillsTool constructs the tool over port.
func NewSkillsTool(port SkillsPort) (*SkillsTool, error) {
	if port == nil {
		return nil, fmt.Errorf("skills tool requires a SkillsPort")
	}
	return &SkillsTool{port: port}, nil
}

// Manifest returns the builtin-skills manifest.
func (*SkillsTool) Manifest() Manifest {
	fileSchema := batchClosedObject(map[string]any{
		"content": map[string]any{"type": "string"},
		"path":    map[string]any{"type": "string"},
	}, "path", "content")
	runPolicy := InterventionPolicy{
		Mode:   InterventionRequired,
		Type:   "command_execution",
		Reason: "Running a command can modify files or call external services.",
	}
	execPolicy := InterventionPolicy{
		Mode:   InterventionRequired,
		Type:   "skill_script_execution",
		Reason: "Running a skill script can modify files or call external services.",
	}
	return Manifest{
		Identifier:    SkillsIdentifier,
		Aliases:       []string{LegacySkillsIdentifier},
		Name:          "Skills",
		Description:   "Activate and use reusable skill packages, run skill commands, and author this agent's own skills.",
		Avatar:        "🛠️",
		SystemRole:    "Use the skills tool to activate reusable instructions and to author or update this agent's skills.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("activateSkill", "Activate a skill by name and load its instructions.", []string{PermissionSkillsRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{"name": map[string]any{"type": "string"}}, "name")),
			batchAction("readReference", "Read a reference file attached to a skill.", []string{PermissionSkillsRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"id":   map[string]any{"type": "string"},
					"path": map[string]any{"type": "string"},
				}, "id", "path")),
			batchAction("exportFile", "Export a generated file from the skill environment.", []string{PermissionSkillsExecute}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"filename": map[string]any{"type": "string"},
					"path":     map[string]any{"type": "string"},
				}, "path", "filename")),
			batchAction("runCommand", "Execute a shell command.", []string{PermissionSkillsExecute}, runPolicy,
				batchObject(map[string]any{
					"command":     map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"timeout":     map[string]any{"type": "number"},
				}, "command")),
			batchAction("getCommandOutput", "Read output from a still-running command.", []string{PermissionSkillsExecute}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{"shell_id": map[string]any{"type": "string"}}, "shell_id")),
			batchAction("execScript", "Execute a command bundled with the activated skill.", []string{PermissionSkillsExecute}, execPolicy,
				batchObject(map[string]any{
					"command":     map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
				}, "description", "command")),
			batchAction("listSkills", "List this agent's own skills.", []string{PermissionSkillsRead}, InterventionPolicy{Mode: InterventionNever},
				batchClosedObject(map[string]any{})),
			batchAction("getSkill", "Read one of this agent's skills.", []string{PermissionSkillsRead}, InterventionPolicy{Mode: InterventionNever},
				batchClosedObject(map[string]any{
					"id":   map[string]any{"type": "string"},
					"name": map[string]any{"type": "string"},
				})),
			batchAction("createSkill", "Create a new skill for this agent and publish version 1.", []string{PermissionSkillsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchClosedObject(map[string]any{
					"body":        map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"files":       batchArray(fileSchema, 0, 0),
					"name":        map[string]any{"type": "string"},
					"note":        map[string]any{"type": "string"},
				}, "name", "description", "body", "note")),
			batchAction("updateSkill", "Publish the next version of one of this agent's skills.", []string{PermissionSkillsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchClosedObject(map[string]any{
					"id":          map[string]any{"type": "string"},
					"name":        map[string]any{"type": "string"},
					"baseVersion": map[string]any{"type": "integer"},
					"body":        map[string]any{"type": "string"},
					"changeType":  batchEnum("generalize", "example", "correct"),
					"description": map[string]any{"type": "string"},
					"files": batchClosedObject(map[string]any{
						"remove": batchArray(map[string]any{"type": "string"}, 0, 0),
						"upsert": batchArray(fileSchema, 0, 0),
					}),
					"note": map[string]any{"type": "string"},
				}, "note")),
		},
	}
}

// Execute dispatches a skills action.
func (t *SkillsTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "skills service is not configured")
	}
	switch inv.Action {
	case "activateSkill":
		return t.activateSkill(ctx, inv)
	case "readReference":
		return t.readReference(ctx, inv)
	case "runCommand":
		return t.runCommand(ctx, inv)
	case "getCommandOutput":
		return t.getCommandOutput(ctx, inv)
	case "execScript":
		return t.execScript(ctx, inv)
	case "exportFile":
		return t.exportFile(ctx, inv)
	case "listSkills":
		return t.listSkills(ctx, inv)
	case "getSkill":
		return t.getSkill(ctx, inv)
	case "createSkill":
		return t.createSkill(ctx, inv)
	case "updateSkill":
		return t.updateSkill(ctx, inv)
	default:
		return ToolOutput{}, batchUnknownAction("skills", inv.Action)
	}
}

func (t *SkillsTool) activateSkill(ctx context.Context, inv Invocation) (ToolOutput, error) {
	name, err := batchRequireString(inv.Action, inv.Arguments, "name")
	if err != nil {
		return ToolOutput{}, err
	}
	skill, err := t.port.ActivateSkill(ctx, inv.Scope, name)
	if err != nil {
		return ToolOutput{}, err
	}
	content := skill.Content
	if content == "" {
		content = fmt.Sprintf("Activated skill %s.", firstNonEmpty(skill.Title, skill.Name, name))
	}
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"description": skill.Description, "hasResources": skill.HasResources, "id": skill.ID,
			"name": skill.Name, "source": skill.Source, "title": skill.Title, "success": true,
		},
	}, nil
}

func (t *SkillsTool) readReference(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := batchRequireString(inv.Action, inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, err
	}
	path, err := batchRequireString(inv.Action, inv.Arguments, "path")
	if err != nil {
		return ToolOutput{}, err
	}
	ref, err := t.port.ReadReference(ctx, inv.Scope, id, path)
	if err != nil {
		return ToolOutput{}, err
	}
	content := ref.Content
	if content == "" {
		content = fmt.Sprintf("Read reference %s.", path)
	}
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"encoding": ref.Encoding, "fileType": ref.FileType, "fullPath": ref.FullPath,
			"path": ref.Path, "size": ref.Size, "success": true,
		},
	}, nil
}

func (t *SkillsTool) runCommand(ctx context.Context, inv Invocation) (ToolOutput, error) {
	command, err := batchRequireString(inv.Action, inv.Arguments, "command")
	if err != nil {
		return ToolOutput{}, err
	}
	timeout := skillsDefaultCommandTimeout
	if value := optionalIntArg(inv.Arguments, "timeout"); value != nil {
		if *value <= 0 || *value > skillsMaxCommandTimeout {
			return ToolOutput{}, actionError(inv.Action, "timeout", "must be between 1 and 600000 milliseconds")
		}
		timeout = *value
	}
	result, err := t.port.RunCommand(ctx, inv.Scope, SkillRunCommandInput{
		Command:     command,
		Description: stringArg(inv.Arguments, "description"),
		Timeout:     timeout,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return skillCommandOutput("runCommand", result, command), nil
}

func (t *SkillsTool) getCommandOutput(ctx context.Context, inv Invocation) (ToolOutput, error) {
	shellID, err := batchRequireString(inv.Action, inv.Arguments, "shell_id")
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.GetCommandOutput(ctx, inv.Scope, shellID)
	if err != nil {
		return ToolOutput{}, err
	}
	return skillCommandOutput("getCommandOutput", result, ""), nil
}

func (t *SkillsTool) execScript(ctx context.Context, inv Invocation) (ToolOutput, error) {
	description, err := batchRequireString(inv.Action, inv.Arguments, "description")
	if err != nil {
		return ToolOutput{}, err
	}
	command, err := batchRequireString(inv.Action, inv.Arguments, "command")
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.ExecScript(ctx, inv.Scope, command, description)
	if err != nil {
		return ToolOutput{}, err
	}
	return skillCommandOutput("execScript", result, command), nil
}

func (t *SkillsTool) exportFile(ctx context.Context, inv Invocation) (ToolOutput, error) {
	path, err := batchRequireString(inv.Action, inv.Arguments, "path")
	if err != nil {
		return ToolOutput{}, err
	}
	filename, err := batchRequireString(inv.Action, inv.Arguments, "filename")
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.ExportFile(ctx, inv.Scope, path, filename)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{
		"fileId": result.FileID, "filename": firstNonEmpty(result.Filename, filename),
		"mimeType": result.MimeType, "size": result.Size, "url": result.URL,
	}, fmt.Sprintf("Exported %s.", firstNonEmpty(result.Filename, filename))), nil
}

func (t *SkillsTool) listSkills(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := requireAgentScope(inv.Scope, "list authored skills"); err != nil {
		return ToolOutput{}, err
	}
	skills, err := t.port.ListSkills(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"skills": skills}, fmt.Sprintf("Listed %d skill(s).", len(skills))), nil
}

func (t *SkillsTool) getSkill(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := requireAgentScope(inv.Scope, "read an authored skill"); err != nil {
		return ToolOutput{}, err
	}
	id := stringArg(inv.Arguments, "id")
	name := stringArg(inv.Arguments, "name")
	if strings.TrimSpace(id) == "" && strings.TrimSpace(name) == "" {
		return ToolOutput{}, actionError(inv.Action, "id", "or name is required")
	}
	skill, err := t.port.GetSkill(ctx, inv.Scope, id, name)
	if err != nil {
		return ToolOutput{}, err
	}
	content, err := jsonMarshal(skill)
	if err != nil {
		content = skill.Name
	}
	return batchPortOutput(map[string]any{
		"body": skill.Body, "description": skill.Description, "files": skill.Files,
		"id": skill.ID, "name": skill.Name, "version": skill.Version, "versions": skill.Versions,
	}, content), nil
}

func (t *SkillsTool) createSkill(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := requireAgentScope(inv.Scope, "create a skill"); err != nil {
		return ToolOutput{}, err
	}
	name, err := batchRequireString(inv.Action, inv.Arguments, "name")
	if err != nil {
		return ToolOutput{}, err
	}
	if !skillNamePattern.MatchString(name) {
		return ToolOutput{}, actionError(inv.Action, "name", "must use lowercase letters, digits and hyphens (max 80)")
	}
	description, err := batchRequireString(inv.Action, inv.Arguments, "description")
	if err != nil {
		return ToolOutput{}, err
	}
	body, err := batchRequireString(inv.Action, inv.Arguments, "body")
	if err != nil {
		return ToolOutput{}, err
	}
	note, err := batchRequireString(inv.Action, inv.Arguments, "note")
	if err != nil {
		return ToolOutput{}, err
	}
	files, err := parseAgentSkillFiles(inv.Action, "files", inv.Arguments["files"])
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.CreateSkill(ctx, inv.Scope, AgentSkillCreateInput{
		Name: name, Description: description, Body: body, Note: note, Files: files,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{
		"files": result.Files, "id": result.ID, "name": result.Name, "url": result.URL, "version": result.Version,
	}, fmt.Sprintf("Created skill %q (version %d).", result.Name, result.Version)), nil
}

func (t *SkillsTool) updateSkill(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := requireAgentScope(inv.Scope, "update a skill"); err != nil {
		return ToolOutput{}, err
	}
	id := stringArg(inv.Arguments, "id")
	name := stringArg(inv.Arguments, "name")
	if strings.TrimSpace(id) == "" && strings.TrimSpace(name) == "" {
		return ToolOutput{}, actionError(inv.Action, "id", "or name is required")
	}
	note, err := batchRequireString(inv.Action, inv.Arguments, "note")
	if err != nil {
		return ToolOutput{}, err
	}
	baseVersion, err := batchOptionalInt(inv.Action, inv.Arguments, "baseVersion")
	if err != nil {
		return ToolOutput{}, err
	}
	if baseVersion != nil && *baseVersion < 1 {
		return ToolOutput{}, actionError(inv.Action, "baseVersion", "must be at least 1")
	}
	changeType := stringArg(inv.Arguments, "changeType")
	if changeType != "" && changeType != "generalize" && changeType != "example" && changeType != "correct" {
		return ToolOutput{}, actionError(inv.Action, "changeType", `must be "generalize", "example" or "correct"`)
	}
	var upsert []AgentSkillFile
	var remove []string
	if rawFiles, ok := inv.Arguments["files"].(map[string]any); ok {
		upsert, err = parseAgentSkillFiles(inv.Action, "files.upsert", rawFiles["upsert"])
		if err != nil {
			return ToolOutput{}, err
		}
		remove = cleanNonEmptyStrings(stringSliceArg(rawFiles, "remove"))
	}
	body := optionalStringArg(inv.Arguments, "body")
	description := optionalStringArg(inv.Arguments, "description")
	if body == nil && description == nil && len(upsert) == 0 && len(remove) == 0 {
		return ToolOutput{}, actionError(inv.Action, "note", "nothing to update: pass body, description or files")
	}
	input := AgentSkillUpdateInput{
		ID: id, Name: name, BaseVersion: baseVersion, Body: body, ChangeType: changeType,
		Description: description, Note: note, RemoveFiles: remove, UpsertFiles: upsert,
	}
	result, err := t.port.UpdateSkill(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{
		"files": result.Files, "id": result.ID, "name": result.Name, "url": result.URL, "version": result.Version,
	}, fmt.Sprintf("Updated skill %q to version %d.", result.Name, result.Version)), nil
}

func parseAgentSkillFiles(action, field string, raw any) ([]AgentSkillFile, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, actionError(action, field, "must be an array")
	}
	files := make([]AgentSkillFile, 0, len(items))
	for index, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, actionError(action, fmt.Sprintf("%s[%d]", field, index), "must be an object")
		}
		path := strings.TrimSpace(stringArg(obj, "path"))
		if path == "" || path == "SKILL.md" || strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
			return nil, actionError(action, fmt.Sprintf("%s[%d].path", field, index), "must be a relative supporting file path")
		}
		files = append(files, AgentSkillFile{Path: path, Content: stringArg(obj, "content")})
	}
	return files, nil
}

func skillCommandOutput(action string, result SkillCommandResult, command string) ToolOutput {
	state := map[string]any{
		"command":                    firstNonEmpty(result.Command, command),
		"executionEnv":               result.ExecutionEnv,
		"output":                     result.Output,
		"sessionExpiredAndRecreated": result.SessionExpiredAndRecreated,
		"stderr":                     result.Stderr,
	}
	if result.ExitCode != nil {
		state["exitCode"] = *result.ExitCode
	}
	if len(result.OutputFiles) > 0 {
		state["outputFiles"] = result.OutputFiles
	}
	if result.ShellID != "" {
		state["shellId"] = result.ShellID
	}
	content := result.Output
	if strings.TrimSpace(content) == "" {
		content = fmt.Sprintf("%s completed.", action)
	}
	if result.Stderr != "" {
		content = strings.TrimRight(content, "\n") + "\n" + result.Stderr
	}
	return batchPortOutput(state, content)
}
