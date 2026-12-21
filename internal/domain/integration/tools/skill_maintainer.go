package tools

import (
	"context"
	"fmt"
	"strings"
)

// SkillMaintainerPort is the domain port consumed by the hidden
// skill-maintainer tool.
type SkillMaintainerPort interface {
	ListSkills(ctx context.Context, scope Scope) ([]map[string]any, error)
	GetSkill(ctx context.Context, scope Scope, agentDocumentID, name string, includeContent bool) (map[string]any, error)
	CreateSkill(ctx context.Context, scope Scope, input SkillMaintainerCreateInput) (map[string]any, error)
	ReplaceSkillIndex(ctx context.Context, scope Scope, input SkillMaintainerReplaceInput) (map[string]any, error)
	RenameSkill(ctx context.Context, scope Scope, input SkillMaintainerRenameInput) (map[string]any, error)
}

// SkillMaintainerCreateInput is the createSkill payload.
type SkillMaintainerCreateInput struct {
	AgentDocumentID       string
	BodyMarkdown          string
	Description           string
	Name                  string
	SourceAgentDocumentID string
	Title                 string
}

// SkillMaintainerReplaceInput is the replaceSkillIndex payload.
type SkillMaintainerReplaceInput struct {
	AgentDocumentID string
	BodyMarkdown    string
	Description     string
	Name            string
	Reason          string
}

// SkillMaintainerRenameInput is the renameSkill payload.
type SkillMaintainerRenameInput struct {
	AgentDocumentID string
	Name            string
	NewName         string
	NewTitle        string
	Reason          string
}

// SkillMaintainerTool implements lobe-skill-maintainer.
type SkillMaintainerTool struct {
	port SkillMaintainerPort
}

// NewSkillMaintainerTool constructs the tool over port.
func NewSkillMaintainerTool(port SkillMaintainerPort) (*SkillMaintainerTool, error) {
	if port == nil {
		return nil, fmt.Errorf("skill maintainer tool requires a SkillMaintainerPort")
	}
	return &SkillMaintainerTool{port: port}, nil
}

// Manifest returns the lobe-skill-maintainer manifest.
func (*SkillMaintainerTool) Manifest() Manifest {
	target := map[string]any{
		"agentDocumentId": map[string]any{"description": "Managed skill bundle id.", "type": "string"},
		"name":            map[string]any{"description": "Stable managed skill bundle name.", "type": "string"},
	}
	body := map[string]any{
		"description": "Markdown body for SKILL.md without YAML frontmatter. It must include a ## Self-update section on create.",
		"type":        "string",
	}
	return Manifest{
		Identifier:    SkillMaintainerIdentifier,
		Name:          "Skill Maintainer",
		Description:   "Run hidden Agent Signal maintenance actions for document-backed skill management.",
		SystemRole:    "Maintain skills through hidden list/get/create/replace/rename operations only.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("listSkills", "List managed skills for the current agent.", []string{PermissionSkillMaintainerRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{})),
			batchAction("getSkill", "Read one managed skill bundle and its SKILL.md index.", []string{PermissionSkillMaintainerRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentDocumentId": target["agentDocumentId"],
					"includeContent":  map[string]any{"type": "boolean"},
					"name":            target["name"],
				})),
			batchAction("createSkill", "Create a managed skill bundle and SKILL.md index.", []string{PermissionSkillMaintainerWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"bodyMarkdown":          body,
					"description":           map[string]any{"type": "string"},
					"name":                  target["name"],
					"sourceAgentDocumentId": map[string]any{"type": "string"},
					"title":                 map[string]any{"type": "string"},
				}, "name", "title", "description", "bodyMarkdown")),
			batchAction("replaceSkillIndex", "Replace the SKILL.md index content for a managed skill.", []string{PermissionSkillMaintainerWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentDocumentId": target["agentDocumentId"],
					"bodyMarkdown":    body,
					"description":     map[string]any{"type": "string"},
					"name":            target["name"],
					"reason":          map[string]any{"type": "string"},
				}, "bodyMarkdown")),
			batchAction("renameSkill", "Rename a managed skill bundle and synchronize frontmatter.", []string{PermissionSkillMaintainerWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentDocumentId": target["agentDocumentId"],
					"name":            target["name"],
					"newName":         map[string]any{"type": "string"},
					"newTitle":        map[string]any{"type": "string"},
					"reason":          map[string]any{"type": "string"},
				})),
		},
	}
}

// Execute dispatches a skill-maintainer action.
func (t *SkillMaintainerTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "skill maintainer service is not configured")
	}
	if err := requireAgentScope(inv.Scope, "maintain skills"); err != nil {
		return ToolOutput{}, err
	}
	switch inv.Action {
	case "listSkills":
		skills, err := t.port.ListSkills(ctx, inv.Scope)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"skills": skills}, fmt.Sprintf("Listed %d managed skill(s).", len(skills))), nil
	case "getSkill":
		args := inv.Arguments
		skill, err := t.port.GetSkill(ctx, inv.Scope, stringArg(args, "agentDocumentId"), stringArg(args, "name"),
			boolArg(args, "includeContent"))
		if err != nil {
			return ToolOutput{}, err
		}
		if len(skill) == 0 {
			return ToolOutput{}, NewError(ErrorCodeNotFound, "managed skill not found")
		}
		content, err := jsonMarshal(skill)
		if err != nil {
			content = "Loaded managed skill."
		}
		return batchPortOutput(map[string]any{"skill": skill}, content), nil
	case "createSkill":
		return t.createSkill(ctx, inv)
	case "replaceSkillIndex":
		return t.replaceSkillIndex(ctx, inv)
	case "renameSkill":
		return t.renameSkill(ctx, inv)
	default:
		return ToolOutput{}, batchUnknownAction("skill-maintainer", inv.Action)
	}
}

func (t *SkillMaintainerTool) createSkill(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	name, err := batchRequireString(inv.Action, args, "name")
	if err != nil {
		return ToolOutput{}, err
	}
	if !skillNamePattern.MatchString(name) {
		return ToolOutput{}, actionError(inv.Action, "name", "must use lowercase letters, digits and hyphens (max 80)")
	}
	title, err := batchRequireString(inv.Action, args, "title")
	if err != nil {
		return ToolOutput{}, err
	}
	description, err := batchRequireString(inv.Action, args, "description")
	if err != nil {
		return ToolOutput{}, err
	}
	body, err := batchRequireString(inv.Action, args, "bodyMarkdown")
	if err != nil {
		return ToolOutput{}, err
	}
	sourceDocumentID := stringArg(args, "sourceAgentDocumentId")
	if sourceDocumentID == "" && !hasSelfUpdateSection(body) {
		return ToolOutput{}, actionError(inv.Action, "bodyMarkdown",
			`must include a "## Self-update" section`)
	}
	skill, err := t.port.CreateSkill(ctx, inv.Scope, SkillMaintainerCreateInput{
		AgentDocumentID:       stringArg(args, "agentDocumentId"),
		BodyMarkdown:          body,
		Description:           description,
		Name:                  name,
		SourceAgentDocumentID: sourceDocumentID,
		Title:                 title,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"skill": skill}, fmt.Sprintf("Created managed skill %q.", name)), nil
}

func (t *SkillMaintainerTool) replaceSkillIndex(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	body, err := batchRequireString(inv.Action, args, "bodyMarkdown")
	if err != nil {
		return ToolOutput{}, err
	}
	skill, err := t.port.ReplaceSkillIndex(ctx, inv.Scope, SkillMaintainerReplaceInput{
		AgentDocumentID: stringArg(args, "agentDocumentId"),
		BodyMarkdown:    body,
		Description:     stringArg(args, "description"),
		Name:            stringArg(args, "name"),
		Reason:          stringArg(args, "reason"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if len(skill) == 0 {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "managed skill not found")
	}
	return batchPortOutput(map[string]any{"skill": skill}, "Replaced managed skill index."), nil
}

func (t *SkillMaintainerTool) renameSkill(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	newName := stringArg(args, "newName")
	if newName != "" && !skillNamePattern.MatchString(newName) {
		return ToolOutput{}, actionError(inv.Action, "newName", "must use lowercase letters, digits and hyphens (max 80)")
	}
	skill, err := t.port.RenameSkill(ctx, inv.Scope, SkillMaintainerRenameInput{
		AgentDocumentID: stringArg(args, "agentDocumentId"),
		Name:            stringArg(args, "name"),
		NewName:         newName,
		NewTitle:        stringArg(args, "newTitle"),
		Reason:          stringArg(args, "reason"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if len(skill) == 0 {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "managed skill not found")
	}
	return batchPortOutput(map[string]any{"skill": skill}, "Renamed managed skill."), nil
}

func hasSelfUpdateSection(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "## Self-update" {
			return true
		}
	}
	return false
}
