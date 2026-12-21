package tools

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// SkillStorePort is the domain port consumed by the skill-store tool. Market
// search and skill package import stay behind it.
type SkillStorePort interface {
	SearchSkills(ctx context.Context, scope Scope, input SkillStoreSearchInput) (SkillStoreSearchResult, error)
	ImportFromMarket(ctx context.Context, scope Scope, identifier string) (SkillImportResult, error)
	ImportSkill(ctx context.Context, scope Scope, importType, rawURL string) (SkillImportResult, error)
}

// SkillStoreSearchInput is the normalized searchSkill query.
type SkillStoreSearchInput struct {
	Locale   string `json:"locale,omitempty"`
	Order    string `json:"order,omitempty"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	Query    string `json:"query,omitempty"`
	Sort     string `json:"sort,omitempty"`
}

// SkillMarketItem is one marketplace skill result.
type SkillMarketItem struct {
	Category     string `json:"category,omitempty"`
	CreatedAt    string `json:"createdAt,omitempty"`
	Description  string `json:"description"`
	Identifier   string `json:"identifier"`
	InstallCount int    `json:"installCount"`
	Name         string `json:"name"`
	Repository   string `json:"repository,omitempty"`
	SourceURL    string `json:"sourceUrl,omitempty"`
	Summary      string `json:"summary,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
	Version      string `json:"version,omitempty"`
}

// SkillStoreSearchResult is the searchSkill projection.
type SkillStoreSearchResult struct {
	Items    []SkillMarketItem `json:"items"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
	Total    int               `json:"total"`
}

// SkillImportResult is the import projection.
type SkillImportResult struct {
	Description string `json:"description,omitempty"`
	Name        string `json:"name,omitempty"`
	SkillID     string `json:"skillId,omitempty"`
	Status      string `json:"status"`
	Success     bool   `json:"success"`
}

// SkillStoreTool implements lobe-skill-store.
type SkillStoreTool struct {
	port SkillStorePort
}

// NewSkillStoreTool constructs the tool over port.
func NewSkillStoreTool(port SkillStorePort) (*SkillStoreTool, error) {
	if port == nil {
		return nil, fmt.Errorf("skill store tool requires a SkillStorePort")
	}
	return &SkillStoreTool{port: port}, nil
}

// Manifest returns the lobe-skill-store manifest.
func (*SkillStoreTool) Manifest() Manifest {
	importPolicy := InterventionPolicy{
		Mode:   InterventionRequired,
		Type:   "skill_install",
		Reason: "Installing a skill adds instructions and scripts to the agent.",
	}
	return Manifest{
		Identifier:    SkillStoreIdentifier,
		Name:          "Skill Store",
		Description:   "Browse and install agent skills from the LobeHub marketplace and external URLs.",
		Avatar:        "🏪",
		SystemRole:    "Use the skill store tool to search the marketplace and import reusable skill packages.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("searchSkill", "Search marketplace skills.", []string{PermissionSkillStoreRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"locale":   map[string]any{"type": "string"},
					"order":    batchEnum("asc", "desc"),
					"page":     map[string]any{"type": "number"},
					"pageSize": map[string]any{"type": "number"},
					"query":    map[string]any{"type": "string"},
					"sort": batchEnum(
						"createdAt", "forks", "installCount", "name", "relevance", "stars", "updatedAt", "watchers",
					),
				})),
			batchAction("importFromMarket", "Import a skill from the LobeHub Market.", []string{PermissionSkillStoreWrite}, importPolicy,
				batchObject(map[string]any{"identifier": map[string]any{"type": "string"}}, "identifier")),
			batchAction("importSkill", "Import a skill from a URL or ZIP package.", []string{PermissionSkillStoreWrite}, importPolicy,
				batchObject(map[string]any{
					"type": batchEnum("url", "zip"),
					"url":  map[string]any{"type": "string"},
				}, "url", "type")),
		},
	}
}

// Execute dispatches a skill-store action.
func (t *SkillStoreTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "skill store service is not configured")
	}
	switch inv.Action {
	case "searchSkill":
		return t.searchSkill(ctx, inv)
	case "importFromMarket":
		return t.importFromMarket(ctx, inv)
	case "importSkill":
		return t.importSkill(ctx, inv)
	default:
		return ToolOutput{}, batchUnknownAction("skill-store", inv.Action)
	}
}

func (t *SkillStoreTool) searchSkill(ctx context.Context, inv Invocation) (ToolOutput, error) {
	page, err := batchOptionalInt(inv.Action, inv.Arguments, "page")
	if err != nil {
		return ToolOutput{}, err
	}
	pageValue := 1
	if page != nil {
		if *page < 1 {
			return ToolOutput{}, actionError(inv.Action, "page", "must be at least 1")
		}
		pageValue = *page
	}
	pageSize, err := batchOptionalInt(inv.Action, inv.Arguments, "pageSize")
	if err != nil {
		return ToolOutput{}, err
	}
	pageSizeValue := 10
	if pageSize != nil {
		if *pageSize < 1 {
			return ToolOutput{}, actionError(inv.Action, "pageSize", "must be at least 1")
		}
		pageSizeValue = *pageSize
	}
	result, err := t.port.SearchSkills(ctx, inv.Scope, SkillStoreSearchInput{
		Locale:   stringArg(inv.Arguments, "locale"),
		Order:    stringArg(inv.Arguments, "order"),
		Page:     pageValue,
		PageSize: pageSizeValue,
		Query:    stringArg(inv.Arguments, "query"),
		Sort:     stringArg(inv.Arguments, "sort"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	state := map[string]any{
		"items": result.Items, "page": result.Page, "pageSize": result.PageSize, "total": result.Total,
	}
	return batchPortOutput(state, fmt.Sprintf("Found %d skill(s).", result.Total)), nil
}

func (t *SkillStoreTool) importFromMarket(ctx context.Context, inv Invocation) (ToolOutput, error) {
	identifier, err := batchRequireString(inv.Action, inv.Arguments, "identifier")
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.ImportFromMarket(ctx, inv.Scope, identifier)
	if err != nil {
		return ToolOutput{}, err
	}
	return skillImportOutput(result, fmt.Sprintf("Imported skill %q from market.", result.Name)), nil
}

func (t *SkillStoreTool) importSkill(ctx context.Context, inv Invocation) (ToolOutput, error) {
	rawURL, err := batchRequireString(inv.Action, inv.Arguments, "url")
	if err != nil {
		return ToolOutput{}, err
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return ToolOutput{}, actionError(inv.Action, "url", "must be an http(s) URL")
	}
	result, err := t.port.ImportSkill(ctx, inv.Scope, stringArg(inv.Arguments, "type"), rawURL)
	if err != nil {
		return ToolOutput{}, err
	}
	return skillImportOutput(result, fmt.Sprintf("Imported skill %q.", result.Name)), nil
}

func skillImportOutput(result SkillImportResult, content string) ToolOutput {
	state := map[string]any{
		"description": result.Description,
		"name":        result.Name,
		"skillId":     result.SkillID,
		"status":      result.Status,
		"success":     true,
	}
	return ToolOutput{Content: content, Output: state}
}
