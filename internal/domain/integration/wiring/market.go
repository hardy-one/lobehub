package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	integrationapp "github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// LocalMarketCatalogConfig is the JSON document describing a local,
// network-free marketplace catalog.
type LocalMarketCatalogConfig struct {
	Tools  []tools.MarketToolItem `json:"tools"`
	Skills []LocalMarketSkill     `json:"skills"`
}

// LocalMarketSkill is one marketplace skill entry plus its importable
// SKILL.md content.
type LocalMarketSkill struct {
	Category     string `json:"category,omitempty"`
	Content      string `json:"content,omitempty"`
	CreatedAt    string `json:"createdAt,omitempty"`
	Description  string `json:"description,omitempty"`
	Identifier   string `json:"identifier"`
	InstallCount int    `json:"installCount,omitempty"`
	Name         string `json:"name"`
	Repository   string `json:"repository,omitempty"`
	SourceURL    string `json:"sourceUrl,omitempty"`
	Summary      string `json:"summary,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
	Version      string `json:"version,omitempty"`
}

// LocalMarketCatalog implements both the agent marketplace tool search
// (agentwiring.MarketToolSearcher) and the skill marketplace
// (integrationwiring.SkillMarket) over a local JSON catalog. It never performs
// network requests; imports persist real agent_skills rows when a database is
// configured and package content is present.
type LocalMarketCatalog struct {
	db     *sql.DB
	now    func() time.Time
	tools  []tools.MarketToolItem
	skills []LocalMarketSkill
	byID   map[string]LocalMarketSkill
	mu     sync.Mutex
}

// LocalMarketCatalogOption customizes a LocalMarketCatalog.
type LocalMarketCatalogOption func(*LocalMarketCatalog)

// WithLocalMarketDatabase enables ImportFromMarket persistence.
func WithLocalMarketDatabase(db *sql.DB) LocalMarketCatalogOption {
	return func(catalog *LocalMarketCatalog) {
		catalog.db = db
	}
}

// WithLocalMarketClock overrides the import clock.
func WithLocalMarketClock(now func() time.Time) LocalMarketCatalogOption {
	return func(catalog *LocalMarketCatalog) {
		if now != nil {
			catalog.now = now
		}
	}
}

// NewLocalMarketCatalog builds a catalog from config. At least one tool or
// skill must be present; invalid or duplicate identifiers fail fast instead of
// exposing a half-built catalog.
func NewLocalMarketCatalog(
	config LocalMarketCatalogConfig,
	opts ...LocalMarketCatalogOption,
) (*LocalMarketCatalog, error) {
	if len(config.Tools) == 0 && len(config.Skills) == 0 {
		return nil, errors.New("market catalog: at least one tool or skill is required")
	}
	catalog := &LocalMarketCatalog{
		tools:  make([]tools.MarketToolItem, 0, len(config.Tools)),
		skills: make([]LocalMarketSkill, 0, len(config.Skills)),
		byID:   make(map[string]LocalMarketSkill, len(config.Skills)),
		now:    time.Now,
	}
	seenTools := map[string]struct{}{}
	for _, item := range config.Tools {
		identifier := strings.TrimSpace(item.Identifier)
		if identifier == "" || strings.TrimSpace(item.Name) == "" {
			return nil, errors.New("market catalog: tool identifier and name are required")
		}
		if _, duplicate := seenTools[identifier]; duplicate {
			return nil, fmt.Errorf("market catalog: duplicate tool %q", identifier)
		}
		seenTools[identifier] = struct{}{}
		item.Identifier = identifier
		catalog.tools = append(catalog.tools, item)
	}
	for _, skill := range config.Skills {
		identifier := strings.TrimSpace(skill.Identifier)
		if identifier == "" || strings.TrimSpace(skill.Name) == "" {
			return nil, errors.New("market catalog: skill identifier and name are required")
		}
		if _, duplicate := catalog.byID[identifier]; duplicate {
			return nil, fmt.Errorf("market catalog: duplicate skill %q", identifier)
		}
		skill.Identifier = identifier
		catalog.byID[identifier] = skill
		catalog.skills = append(catalog.skills, skill)
	}
	for _, opt := range opts {
		if opt != nil {
			opt(catalog)
		}
	}
	return catalog, nil
}

// NewLocalMarketCatalogFromJSON decodes a catalog document.
func NewLocalMarketCatalogFromJSON(
	raw []byte,
	opts ...LocalMarketCatalogOption,
) (*LocalMarketCatalog, error) {
	var config LocalMarketCatalogConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, fmt.Errorf("market catalog: decode JSON: %w", err)
	}
	return NewLocalMarketCatalog(config, opts...)
}

// NewLocalMarketCatalogFromFile reads a catalog document from disk.
func NewLocalMarketCatalogFromFile(
	path string,
	opts ...LocalMarketCatalogOption,
) (*LocalMarketCatalog, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("market catalog: read %s: %w", path, err)
	}
	return NewLocalMarketCatalogFromJSON(raw, opts...)
}

// SearchMarketTools implements agentwiring.MarketToolSearcher.
func (c *LocalMarketCatalog) SearchMarketTools(
	ctx context.Context,
	scope tools.Scope,
	input tools.MarketToolSearchInput,
) (tools.MarketToolSearchResult, error) {
	if err := ctx.Err(); err != nil {
		return tools.MarketToolSearchResult{}, err
	}
	if c == nil || strings.TrimSpace(scope.UserID) == "" {
		return tools.MarketToolSearchResult{}, tools.ErrPermissionDenied
	}
	query := strings.ToLower(strings.TrimSpace(input.Query))
	category := strings.ToLower(strings.TrimSpace(input.Category))
	matches := make([]tools.MarketToolItem, 0)
	for _, item := range c.tools {
		if category != "" && !containsFold(item.Tags, category) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.Identifier), query) &&
			!strings.Contains(strings.ToLower(item.Name), query) &&
			!strings.Contains(strings.ToLower(item.Description), query) {
			continue
		}
		matches = append(matches, item)
	}
	total := len(matches)
	pageSize := input.PageSize
	if pageSize <= 0 {
		pageSize = 10
	}
	if pageSize > 50 {
		pageSize = 50
	}
	if len(matches) > pageSize {
		matches = matches[:pageSize]
	}
	return tools.MarketToolSearchResult{
		Query:      input.Query,
		Tools:      matches,
		TotalCount: total,
	}, nil
}

// SearchSkills implements SkillMarket.
func (c *LocalMarketCatalog) SearchSkills(
	ctx context.Context,
	scope tools.Scope,
	input tools.SkillStoreSearchInput,
) (tools.SkillStoreSearchResult, error) {
	if err := ctx.Err(); err != nil {
		return tools.SkillStoreSearchResult{}, err
	}
	if c == nil || strings.TrimSpace(scope.UserID) == "" {
		return tools.SkillStoreSearchResult{}, tools.ErrPermissionDenied
	}
	query := strings.ToLower(strings.TrimSpace(input.Query))
	matches := make([]LocalMarketSkill, 0, len(c.skills))
	for _, skill := range c.skills {
		if query != "" && !strings.Contains(strings.ToLower(skill.Identifier), query) &&
			!strings.Contains(strings.ToLower(skill.Name), query) &&
			!strings.Contains(strings.ToLower(skill.Description), query) &&
			!strings.Contains(strings.ToLower(skill.Summary), query) &&
			!strings.Contains(strings.ToLower(skill.Category), query) {
			continue
		}
		matches = append(matches, skill)
	}
	sortKey := strings.TrimSpace(input.Sort)
	descending := !strings.EqualFold(input.Order, "asc")
	sort.SliceStable(matches, func(left, right int) bool {
		var less bool
		switch sortKey {
		case "name":
			less = strings.ToLower(matches[left].Name) < strings.ToLower(matches[right].Name)
		case "createdAt":
			less = matches[left].CreatedAt < matches[right].CreatedAt
		case "updatedAt":
			less = matches[left].UpdatedAt < matches[right].UpdatedAt
		default:
			less = matches[left].InstallCount > matches[right].InstallCount
			descending = false
		}
		if descending {
			return !less
		}
		return less
	})
	page := input.Page
	if page < 1 {
		page = 1
	}
	pageSize := input.PageSize
	if pageSize <= 0 {
		pageSize = 10
	}
	if pageSize > 50 {
		pageSize = 50
	}
	total := len(matches)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	items := make([]tools.SkillMarketItem, 0, end-start)
	for _, skill := range matches[start:end] {
		items = append(items, tools.SkillMarketItem{
			Category:     skill.Category,
			CreatedAt:    skill.CreatedAt,
			Description:  skill.Description,
			Identifier:   skill.Identifier,
			InstallCount: skill.InstallCount,
			Name:         skill.Name,
			Repository:   skill.Repository,
			SourceURL:    skill.SourceURL,
			Summary:      skill.Summary,
			UpdatedAt:    skill.UpdatedAt,
			Version:      skill.Version,
		})
	}
	return tools.SkillStoreSearchResult{
		Items: items, Page: page, PageSize: pageSize, Total: total,
	}, nil
}

// ImportFromMarket implements SkillMarket by persisting the catalog skill's
// SKILL.md content into the real agent_skills registry.
func (c *LocalMarketCatalog) ImportFromMarket(
	ctx context.Context,
	scope tools.Scope,
	identifier string,
) (tools.SkillImportResult, error) {
	skill, ok := c.skill(identifier)
	if !ok {
		return tools.SkillImportResult{}, tools.ErrNotFound
	}
	return c.importSkill(ctx, scope, skill)
}

// ImportSkill implements SkillMarket for catalog source URLs. URLs that are
// not present in the local catalog fail closed instead of performing network
// I/O.
func (c *LocalMarketCatalog) ImportSkill(
	ctx context.Context,
	scope tools.Scope,
	importType, rawURL string,
) (tools.SkillImportResult, error) {
	if kind := strings.TrimSpace(importType); kind != "" && kind != "url" {
		return tools.SkillImportResult{}, fmt.Errorf(
			"%w: skill import type %q requires an external package fetcher", tools.ErrUnavailable, kind)
	}
	normalized := strings.TrimSpace(rawURL)
	parsed, err := url.Parse(normalized)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return tools.SkillImportResult{}, tools.ErrInvalidInput
	}
	for _, skill := range c.skills {
		if strings.TrimSpace(skill.SourceURL) == normalized {
			return c.importSkill(ctx, scope, skill)
		}
	}
	return tools.SkillImportResult{}, fmt.Errorf(
		"%w: URL is not in the local market catalog", tools.ErrUnavailable)
}

func (c *LocalMarketCatalog) skill(identifier string) (LocalMarketSkill, bool) {
	if c == nil {
		return LocalMarketSkill{}, false
	}
	trimmed := strings.TrimSpace(identifier)
	if trimmed == "" {
		return LocalMarketSkill{}, false
	}
	skill, ok := c.byID[trimmed]
	return skill, ok
}

func (c *LocalMarketCatalog) importSkill(
	ctx context.Context,
	scope tools.Scope,
	skill LocalMarketSkill,
) (tools.SkillImportResult, error) {
	if err := ctx.Err(); err != nil {
		return tools.SkillImportResult{}, err
	}
	if strings.TrimSpace(scope.UserID) == "" {
		return tools.SkillImportResult{}, tools.ErrPermissionDenied
	}
	if strings.TrimSpace(skill.Content) == "" {
		return tools.SkillImportResult{}, fmt.Errorf(
			"%w: catalog skill %q has no package content", tools.ErrFailedPrecondition, skill.Identifier)
	}
	if c.db == nil {
		return tools.SkillImportResult{}, fmt.Errorf(
			"%w: skill persistence is not configured", tools.ErrUnavailable)
	}
	service := integrationapp.NewSkillService(c.db, integrationapp.WithSkillClock(c.now))
	actor := integrationapp.Actor{
		UserID:      strings.TrimSpace(scope.UserID),
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
	}
	existing, findErr := service.GetSkill(ctx, actor, integrationapp.GetSkillInput{
		Identifier: skill.Identifier,
	})
	if findErr == nil && existing != nil {
		return tools.SkillImportResult{
			Description: skill.Description,
			Name:        existing.Name,
			SkillID:     existing.ID,
			Status:      "already_installed",
			Success:     true,
		}, nil
	}
	content := skill.Content
	record, _, createErr := service.CreateSkill(ctx, actor, integrationapp.CreateSkillInput{
		Name:        skill.Name,
		Description: firstNonEmptyText(skill.Description, skill.Summary, skill.Name),
		Identifier:  skill.Identifier,
		Source:      "market",
		Content:     &content,
		Visibility:  "public",
		Manifest: map[string]any{
			"version":   skill.Version,
			"category":  skill.Category,
			"sourceUrl": skill.SourceURL,
		},
		Origin: map[string]any{
			"market":     "local-catalog",
			"identifier": skill.Identifier,
		},
	})
	if createErr != nil {
		if strings.Contains(strings.ToLower(createErr.Error()), "already exists") ||
			strings.Contains(strings.ToLower(createErr.Error()), "conflict") {
			if existing, retryErr := service.GetSkill(ctx, actor, integrationapp.GetSkillInput{
				Identifier: skill.Identifier,
			}); retryErr == nil && existing != nil {
				return tools.SkillImportResult{
					Description: skill.Description,
					Name:        existing.Name,
					SkillID:     existing.ID,
					Status:      "already_installed",
					Success:     true,
				}, nil
			}
		}
		return tools.SkillImportResult{}, createErr
	}
	return tools.SkillImportResult{
		Description: skill.Description,
		Name:        record.Name,
		SkillID:     record.ID,
		Status:      "installed",
		Success:     true,
	}, nil
}

func containsFold(values []string, needle string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), needle) {
			return true
		}
	}
	return false
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
