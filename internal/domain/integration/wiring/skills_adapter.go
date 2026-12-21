package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// SkillRunner executes commands and exports files inside the skill sandbox.
// It is an explicit port: the default adapter leaves it nil and fails closed
// with ErrUnavailable instead of pretending a command ran.
type SkillRunner interface {
	RunCommand(ctx context.Context, scope tools.Scope, input tools.SkillRunCommandInput) (tools.SkillCommandResult, error)
	GetCommandOutput(ctx context.Context, scope tools.Scope, shellID string) (tools.SkillCommandResult, error)
	ExecScript(ctx context.Context, scope tools.Scope, command, description string) (tools.SkillCommandResult, error)
	ExportFile(ctx context.Context, scope tools.Scope, path, filename string) (tools.SkillExportResult, error)
}

// SkillsAdapter implements tools.SkillsPort over the integration skill
// registry and an optional sandbox runner.
type SkillsAdapter struct {
	db     *sql.DB
	now    func() time.Time
	runner SkillRunner
}

var _ tools.SkillsPort = (*SkillsAdapter)(nil)

// SkillsAdapterOption customizes SkillsAdapter.
type SkillsAdapterOption func(*SkillsAdapter)

// WithSkillRunner injects the sandbox execution port.
func WithSkillRunner(runner SkillRunner) SkillsAdapterOption {
	return func(a *SkillsAdapter) {
		a.runner = runner
	}
}

// WithSkillsClock overrides the clock used by the skill service.
func WithSkillsClock(now func() time.Time) SkillsAdapterOption {
	return func(a *SkillsAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// NewSkillsAdapter creates the builtin-skills adapter.
func NewSkillsAdapter(db *sql.DB, opts ...SkillsAdapterOption) *SkillsAdapter {
	adapter := &SkillsAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *SkillsAdapter) service() (*app.SkillService, error) {
	if err := dbReady(a.db); err != nil {
		return nil, err
	}
	return app.NewSkillService(a.db, app.WithSkillClock(a.now)), nil
}

func skillFilesFromResources(resources map[string]any) []tools.AgentSkillFile {
	if len(resources) == 0 {
		return nil
	}
	paths := make([]string, 0, len(resources))
	for path := range resources {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	files := make([]tools.AgentSkillFile, 0, len(paths))
	for _, path := range paths {
		content := ""
		switch value := resources[path].(type) {
		case string:
			content = value
		case map[string]any:
			if raw, ok := value["content"].(string); ok {
				content = raw
			} else if encoded, err := json.Marshal(value); err == nil {
				content = string(encoded)
			}
		default:
			if encoded, err := json.Marshal(value); err == nil {
				content = string(encoded)
			}
		}
		files = append(files, tools.AgentSkillFile{Path: path, Content: content})
	}
	return files
}

func skillResourcesFromFiles(files []tools.AgentSkillFile) map[string]any {
	if len(files) == 0 {
		return nil
	}
	resources := make(map[string]any, len(files))
	for _, file := range files {
		resources[file.Path] = file.Content
	}
	return resources
}

func mergeSkillResources(
	existing map[string]any,
	upsert []tools.AgentSkillFile,
	remove []string,
) map[string]any {
	resources := make(map[string]any, len(existing)+len(upsert))
	for key, value := range existing {
		resources[key] = value
	}
	for _, path := range remove {
		delete(resources, path)
	}
	for _, file := range upsert {
		resources[file.Path] = file.Content
	}
	if len(resources) == 0 {
		return nil
	}
	return resources
}

func skillRecordContent(
	ctx context.Context,
	service *app.SkillService,
	actor app.Actor,
	rec *store.SkillRecord,
) string {
	if rec == nil {
		return ""
	}
	if rec.Content != nil && strings.TrimSpace(*rec.Content) != "" {
		return *rec.Content
	}
	version := 0
	if rec.LatestVersion != nil {
		version = *rec.LatestVersion
	}
	if version > 0 {
		versionRec, err := service.GetSkillVersion(ctx, actor, rec.ID, version)
		if err == nil && versionRec != nil {
			return versionRec.Content
		}
	}
	return ""
}

func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	if kind, ok := app.ErrorKindOf(err); ok {
		return kind == app.ErrorKindNotFound
	}
	return false
}

func (a *SkillsAdapter) resolveAgentSkill(
	ctx context.Context,
	service *app.SkillService,
	actor app.Actor,
	agentID, id, name string,
) (*store.SkillRecord, error) {
	agentID = strings.TrimSpace(agentID)
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if id != "" {
		rec, err := service.GetSkill(ctx, actor, app.GetSkillInput{ID: id, AgentID: agentID})
		if err == nil && rec != nil {
			return rec, nil
		}
	}
	if name != "" {
		if rec, err := service.GetSkill(ctx, actor, app.GetSkillInput{Name: name, AgentID: agentID}); err == nil && rec != nil {
			return rec, nil
		}
		items, _, _, _, err := service.ListSkills(ctx, actor, app.ListSkillsInput{
			AgentID:   agentID,
			OwnedOnly: agentID != "",
			Query:     name,
			Limit:     50,
		})
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item.Name == name {
				return item, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: skill not found", tools.ErrNotFound)
}

func skillSummary(rec *store.SkillRecord) tools.AgentSkillSummary {
	version := 0
	if rec.LatestVersion != nil {
		version = *rec.LatestVersion
	}
	return tools.AgentSkillSummary{
		ID:          rec.ID,
		Name:        rec.Name,
		Description: rec.Description,
		Version:     version,
	}
}

func skillDetail(
	ctx context.Context,
	service *app.SkillService,
	actor app.Actor,
	rec *store.SkillRecord,
	_ bool,
) tools.AgentSkillDetail {
	body := skillRecordContent(ctx, service, actor, rec)
	files := skillFilesFromResources(rec.Resources)
	version := 0
	if rec.LatestVersion != nil {
		version = *rec.LatestVersion
	}
	versions := make([]map[string]any, 0)
	if records, err := service.ListSkillVersions(ctx, actor, rec.ID); err == nil {
		for _, item := range records {
			versions = append(versions, map[string]any{
				"_id":       item.ID,
				"createdAt": item.CreatedAt,
				"note":      item.Note,
				"version":   item.Version,
				"skillId":   item.SkillID,
			})
		}
	}
	return tools.AgentSkillDetail{
		ID:          rec.ID,
		Name:        rec.Name,
		Description: rec.Description,
		Version:     version,
		Body:        body,
		Files:       files,
		Versions:    versions,
	}
}

// ActivateSkill resolves a visible skill by name and returns its instructions.
func (a *SkillsAdapter) ActivateSkill(
	ctx context.Context,
	scope tools.Scope,
	name string,
) (tools.ActivatedSkill, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.ActivatedSkill{}, err
	}
	service, err := a.service()
	if err != nil {
		return tools.ActivatedSkill{}, err
	}
	rec, err := a.resolveAgentSkill(ctx, service, actor, scope.AgentID, "", name)
	if err != nil {
		return tools.ActivatedSkill{}, mapIntegrationToolError(err)
	}
	content := skillRecordContent(ctx, service, actor, rec)
	title := rec.Name
	if rawTitle, ok := rec.Manifest["title"].(string); ok && strings.TrimSpace(rawTitle) != "" {
		title = rawTitle
	}
	return tools.ActivatedSkill{
		ID:           rec.ID,
		Name:         rec.Name,
		Title:        title,
		Description:  rec.Description,
		Source:       rec.Source,
		HasResources: len(rec.Resources) > 0,
		Content:      content,
	}, nil
}

// ReadReference reads one bundled resource file from a skill.
func (a *SkillsAdapter) ReadReference(
	ctx context.Context,
	scope tools.Scope,
	id, path string,
) (tools.SkillReference, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.SkillReference{}, err
	}
	service, err := a.service()
	if err != nil {
		return tools.SkillReference{}, err
	}
	rec, err := a.resolveAgentSkill(ctx, service, actor, scope.AgentID, id, "")
	if err != nil {
		return tools.SkillReference{}, mapIntegrationToolError(err)
	}
	path = strings.TrimSpace(path)
	resource, ok := rec.Resources[path]
	if !ok {
		return tools.SkillReference{}, fmt.Errorf("%w: skill reference not found", tools.ErrNotFound)
	}
	content := ""
	encoding := "utf-8"
	switch value := resource.(type) {
	case string:
		content = value
	case map[string]any:
		if raw, ok := value["content"].(string); ok {
			content = raw
		} else {
			encoded, _ := json.Marshal(value)
			content = string(encoded)
		}
		if rawEncoding, ok := value["encoding"].(string); ok && rawEncoding != "" {
			encoding = rawEncoding
		}
	default:
		encoded, _ := json.Marshal(value)
		content = string(encoded)
	}
	fileType := "text/plain"
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md":
		fileType = "text/markdown"
	case ".json":
		fileType = "application/json"
	case ".yml", ".yaml":
		fileType = "application/yaml"
	case ".txt":
		fileType = "text/plain"
	}
	return tools.SkillReference{
		ID:       rec.ID,
		Path:     path,
		FullPath: path,
		Encoding: encoding,
		FileType: fileType,
		Size:     len(content),
		Content:  content,
	}, nil
}

// RunCommand runs a shell command in the configured sandbox runner.
func (a *SkillsAdapter) RunCommand(
	ctx context.Context,
	scope tools.Scope,
	input tools.SkillRunCommandInput,
) (tools.SkillCommandResult, error) {
	if a == nil || a.runner == nil {
		return tools.SkillCommandResult{}, fmt.Errorf("%w: skill sandbox runner is not configured", tools.ErrUnavailable)
	}
	return a.runner.RunCommand(ctx, scope, input)
}

// GetCommandOutput reads output from a running shell command.
func (a *SkillsAdapter) GetCommandOutput(
	ctx context.Context,
	scope tools.Scope,
	shellID string,
) (tools.SkillCommandResult, error) {
	if a == nil || a.runner == nil {
		return tools.SkillCommandResult{}, fmt.Errorf("%w: skill sandbox runner is not configured", tools.ErrUnavailable)
	}
	return a.runner.GetCommandOutput(ctx, scope, shellID)
}

// ExecScript runs a skill-bundled script in the configured sandbox runner.
func (a *SkillsAdapter) ExecScript(
	ctx context.Context,
	scope tools.Scope,
	command, description string,
) (tools.SkillCommandResult, error) {
	if a == nil || a.runner == nil {
		return tools.SkillCommandResult{}, fmt.Errorf("%w: skill sandbox runner is not configured", tools.ErrUnavailable)
	}
	return a.runner.ExecScript(ctx, scope, command, description)
}

// ExportFile exports one sandbox file through the configured runner.
func (a *SkillsAdapter) ExportFile(
	ctx context.Context,
	scope tools.Scope,
	path, filename string,
) (tools.SkillExportResult, error) {
	if a == nil || a.runner == nil {
		return tools.SkillExportResult{}, fmt.Errorf("%w: skill sandbox runner is not configured", tools.ErrUnavailable)
	}
	return a.runner.ExportFile(ctx, scope, path, filename)
}

// ListSkills lists the agent's own skills (or library skills without agent).
func (a *SkillsAdapter) ListSkills(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.AgentSkillSummary, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.service()
	if err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	items, _, _, _, err := service.ListSkills(ctx, actor, app.ListSkillsInput{
		AgentID:   agentID,
		OwnedOnly: agentID != "",
		Limit:     100,
	})
	if err != nil {
		return nil, mapIntegrationToolError(err)
	}
	out := make([]tools.AgentSkillSummary, 0, len(items))
	for _, item := range items {
		out = append(out, skillSummary(item))
	}
	return out, nil
}

// GetSkill returns one visible skill with its files and versions.
func (a *SkillsAdapter) GetSkill(
	ctx context.Context,
	scope tools.Scope,
	id, name string,
) (tools.AgentSkillDetail, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.AgentSkillDetail{}, err
	}
	service, err := a.service()
	if err != nil {
		return tools.AgentSkillDetail{}, err
	}
	rec, err := a.resolveAgentSkill(ctx, service, actor, scope.AgentID, id, name)
	if err != nil {
		return tools.AgentSkillDetail{}, mapIntegrationToolError(err)
	}
	return skillDetail(ctx, service, actor, rec, true), nil
}

// CreateSkill creates one agent-owned skill and publishes version 1.
func (a *SkillsAdapter) CreateSkill(
	ctx context.Context,
	scope tools.Scope,
	input tools.AgentSkillCreateInput,
) (tools.AgentSkillWriteResult, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.AgentSkillWriteResult{}, err
	}
	service, err := a.service()
	if err != nil {
		return tools.AgentSkillWriteResult{}, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return tools.AgentSkillWriteResult{}, tools.ErrFailedPrecondition
	}
	content := input.Body
	manifest := map[string]any{
		"name":        input.Name,
		"description": input.Description,
		"title":       input.Name,
	}
	note := input.Note
	rec, _, err := service.CreateSkill(ctx, actor, app.CreateSkillInput{
		AgentID:     agentID,
		Name:        input.Name,
		Description: input.Description,
		Source:      "user",
		Manifest:    manifest,
		Content:     &content,
		Resources:   skillResourcesFromFiles(input.Files),
		Note:        &note,
		Origin:      map[string]any{"kind": "editor"},
	})
	if err != nil {
		return tools.AgentSkillWriteResult{}, mapIntegrationToolError(err)
	}
	version := 1
	if rec.LatestVersion != nil {
		version = *rec.LatestVersion
	}
	return tools.AgentSkillWriteResult{
		ID:      rec.ID,
		Name:    rec.Name,
		Version: version,
		Files:   filePaths(input.Files),
	}, nil
}

func filePaths(files []tools.AgentSkillFile) []string {
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	return paths
}

// UpdateSkill publishes the next version of one agent-owned skill.
func (a *SkillsAdapter) UpdateSkill(
	ctx context.Context,
	scope tools.Scope,
	input tools.AgentSkillUpdateInput,
) (tools.AgentSkillWriteResult, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return tools.AgentSkillWriteResult{}, err
	}
	service, err := a.service()
	if err != nil {
		return tools.AgentSkillWriteResult{}, err
	}
	rec, err := a.resolveAgentSkill(ctx, service, actor, scope.AgentID, input.ID, input.Name)
	if err != nil {
		return tools.AgentSkillWriteResult{}, mapIntegrationToolError(err)
	}
	if strings.TrimSpace(input.Name) != "" && input.Name != rec.Name {
		if _, updateErr := service.UpdateSkill(ctx, actor, rec.ID, store.SkillUpdate{
			Name: store.SetOptional(input.Name),
		}); updateErr != nil {
			return tools.AgentSkillWriteResult{}, mapIntegrationToolError(updateErr)
		}
		rec.Name = input.Name
	}
	content := skillRecordContent(ctx, service, actor, rec)
	if input.Body != nil {
		if strings.TrimSpace(*input.Body) == "" {
			return tools.AgentSkillWriteResult{}, tools.ErrInvalidInput
		}
		content = *input.Body
	}
	if strings.TrimSpace(content) == "" {
		return tools.AgentSkillWriteResult{}, tools.ErrInvalidInput
	}
	var descriptionArg *string
	if input.Description != nil {
		descriptionArg = input.Description
	}
	resources := mergeSkillResources(rec.Resources, input.UpsertFiles, input.RemoveFiles)
	baseVersion := input.BaseVersion
	if baseVersion == nil && rec.LatestVersion != nil {
		value := *rec.LatestVersion
		baseVersion = &value
	}
	note := input.Note
	origin := map[string]any{"kind": "editor"}
	if strings.TrimSpace(input.ChangeType) != "" {
		origin["changeType"] = input.ChangeType
	}
	updated, versionRec, err := service.PublishSkillVersion(ctx, actor, rec.ID, store.PublishSkillVersionInput{
		BaseVersion: baseVersion,
		Content:     content,
		Description: descriptionArg,
		Manifest:    rec.Manifest,
		Resources:   resources,
		Note:        &note,
		Origin:      origin,
	})
	if err != nil {
		return tools.AgentSkillWriteResult{}, mapIntegrationToolError(err)
	}
	version := versionRec.Version
	if updated.LatestVersion != nil {
		version = *updated.LatestVersion
	}
	return tools.AgentSkillWriteResult{
		ID:      updated.ID,
		Name:    updated.Name,
		Version: version,
		Files:   resourcePaths(resources),
	}, nil
}

func resourcePaths(resources map[string]any) []string {
	paths := make([]string, 0, len(resources))
	for path := range resources {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// SkillStoreAdapter implements tools.SkillStorePort over an optional
// marketplace client. Without one, every external action fails closed.
type SkillStoreAdapter struct {
	market SkillMarket
}

// SkillMarket is the deferred external marketplace/import port.
type SkillMarket interface {
	SearchSkills(ctx context.Context, scope tools.Scope, input tools.SkillStoreSearchInput) (tools.SkillStoreSearchResult, error)
	ImportFromMarket(ctx context.Context, scope tools.Scope, identifier string) (tools.SkillImportResult, error)
	ImportSkill(ctx context.Context, scope tools.Scope, importType, rawURL string) (tools.SkillImportResult, error)
}

var _ tools.SkillStorePort = (*SkillStoreAdapter)(nil)

// NewSkillStoreAdapter creates the skill-store adapter.
func NewSkillStoreAdapter(market SkillMarket) *SkillStoreAdapter {
	return &SkillStoreAdapter{market: market}
}

func (a *SkillStoreAdapter) requireMarket(scope tools.Scope) error {
	if strings.TrimSpace(scope.UserID) == "" {
		return tools.ErrPermissionDenied
	}
	if a == nil || a.market == nil {
		return fmt.Errorf("%w: skill marketplace is not configured", tools.ErrUnavailable)
	}
	return nil
}

// SearchSkills delegates to the injected marketplace client.
func (a *SkillStoreAdapter) SearchSkills(
	ctx context.Context, scope tools.Scope, input tools.SkillStoreSearchInput,
) (tools.SkillStoreSearchResult, error) {
	if err := a.requireMarket(scope); err != nil {
		return tools.SkillStoreSearchResult{}, err
	}
	return a.market.SearchSkills(ctx, scope, input)
}

// ImportFromMarket delegates to the injected marketplace client.
func (a *SkillStoreAdapter) ImportFromMarket(
	ctx context.Context, scope tools.Scope, identifier string,
) (tools.SkillImportResult, error) {
	if err := a.requireMarket(scope); err != nil {
		return tools.SkillImportResult{}, err
	}
	return a.market.ImportFromMarket(ctx, scope, identifier)
}

// ImportSkill delegates to the injected marketplace client.
func (a *SkillStoreAdapter) ImportSkill(
	ctx context.Context, scope tools.Scope, importType, rawURL string,
) (tools.SkillImportResult, error) {
	if err := a.requireMarket(scope); err != nil {
		return tools.SkillImportResult{}, err
	}
	return a.market.ImportSkill(ctx, scope, importType, rawURL)
}

// SkillDocumentPort is the agent-document bridge used by skill-maintainer for
// converting a document into a registry skill. It is optional.
type SkillDocumentPort interface {
	ConvertSource(ctx context.Context, scope tools.Scope, sourceAgentDocumentID, skillID string) error
}

// SkillMaintainerAdapter implements tools.SkillMaintainerPort over the skill
// registry.
type SkillMaintainerAdapter struct {
	db        *sql.DB
	now       func() time.Time
	documents SkillDocumentPort
}

var _ tools.SkillMaintainerPort = (*SkillMaintainerAdapter)(nil)

// SkillMaintainerOption customizes SkillMaintainerAdapter.
type SkillMaintainerOption func(*SkillMaintainerAdapter)

// WithSkillDocumentPort injects the agent-document conversion bridge.
func WithSkillDocumentPort(port SkillDocumentPort) SkillMaintainerOption {
	return func(a *SkillMaintainerAdapter) {
		a.documents = port
	}
}

// WithSkillMaintainerClock overrides the clock.
func WithSkillMaintainerClock(now func() time.Time) SkillMaintainerOption {
	return func(a *SkillMaintainerAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// NewSkillMaintainerAdapter creates the hidden skill-maintainer adapter.
func NewSkillMaintainerAdapter(db *sql.DB, opts ...SkillMaintainerOption) *SkillMaintainerAdapter {
	adapter := &SkillMaintainerAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *SkillMaintainerAdapter) service() (*app.SkillService, error) {
	if err := dbReady(a.db); err != nil {
		return nil, err
	}
	return app.NewSkillService(a.db, app.WithSkillClock(a.now)), nil
}

func skillMap(
	ctx context.Context,
	service *app.SkillService,
	actor app.Actor,
	rec *store.SkillRecord,
) map[string]any {
	detail := skillDetail(ctx, service, actor, rec, true)
	version := 0
	if rec.LatestVersion != nil {
		version = *rec.LatestVersion
	}
	return map[string]any{
		"agentDocumentId": rec.ID,
		"body":            detail.Body,
		"content":         detail.Body,
		"description":     rec.Description,
		"files":           detail.Files,
		"id":              rec.ID,
		"latestVersion":   version,
		"name":            rec.Name,
		"store":           "registry",
		"title":           rec.Name,
		"version":         version,
	}
}

// ListSkills lists agent-owned registry skills.
func (a *SkillMaintainerAdapter) ListSkills(
	ctx context.Context,
	scope tools.Scope,
) ([]map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	service, err := a.service()
	if err != nil {
		return nil, err
	}
	items, _, _, _, err := service.ListSkills(ctx, actor, app.ListSkillsInput{
		AgentID:   agentID,
		OwnedOnly: true,
		Limit:     100,
	})
	if err != nil {
		return nil, mapIntegrationToolError(err)
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		version := 0
		if item.LatestVersion != nil {
			version = *item.LatestVersion
		}
		out = append(out, map[string]any{
			"agentDocumentId": item.ID,
			"description":     item.Description,
			"id":              item.ID,
			"name":            item.Name,
			"store":           "registry",
			"title":           item.Name,
			"version":         version,
		})
	}
	return out, nil
}

// GetSkill returns one managed skill by registry id or name.
func (a *SkillMaintainerAdapter) GetSkill(
	ctx context.Context,
	scope tools.Scope,
	agentDocumentID, name string,
	includeContent bool,
) (map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.service()
	if err != nil {
		return nil, err
	}
	rec, err := a.resolveAgentSkill(ctx, service, actor, scope.AgentID, agentDocumentID, name)
	if err != nil {
		if isNotFoundError(err) {
			return nil, tools.ErrNotFound
		}
		return nil, mapIntegrationToolError(err)
	}
	result := skillMap(ctx, service, actor, rec)
	if !includeContent {
		delete(result, "body")
		delete(result, "content")
	}
	return result, nil
}

func (a *SkillMaintainerAdapter) resolveAgentSkill(
	ctx context.Context,
	service *app.SkillService,
	actor app.Actor,
	agentID, id, name string,
) (*store.SkillRecord, error) {
	agentID = strings.TrimSpace(agentID)
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if id != "" {
		if rec, err := service.GetSkill(ctx, actor, app.GetSkillInput{ID: id, AgentID: agentID}); err == nil && rec != nil {
			if rec.OwnerAgentID == nil || *rec.OwnerAgentID == agentID || agentID == "" {
				return rec, nil
			}
		}
	}
	if name != "" {
		items, _, _, _, err := service.ListSkills(ctx, actor, app.ListSkillsInput{
			AgentID:   agentID,
			OwnedOnly: agentID != "",
			Query:     name,
			Limit:     50,
		})
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item.Name == name {
				return item, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: managed skill not found", tools.ErrNotFound)
}

// CreateSkill creates one agent-owned registry skill from a document bundle.
func (a *SkillMaintainerAdapter) CreateSkill(
	ctx context.Context,
	scope tools.Scope,
	input tools.SkillMaintainerCreateInput,
) (map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	service, err := a.service()
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = input.Name
	}
	content := input.BodyMarkdown
	note := "Created via skill-maintainer."
	rec, _, err := service.CreateSkill(ctx, actor, app.CreateSkillInput{
		AgentID:     agentID,
		Name:        input.Name,
		Description: input.Description,
		Source:      "user",
		Manifest: map[string]any{
			"name":        input.Name,
			"description": input.Description,
			"title":       title,
		},
		Content: &content,
		Note:    &note,
		Origin:  map[string]any{"kind": "system"},
	})
	if err != nil {
		return nil, mapIntegrationToolError(err)
	}
	if source := strings.TrimSpace(input.SourceAgentDocumentID); source != "" && a.documents != nil {
		if err := a.documents.ConvertSource(ctx, scope, source, rec.ID); err != nil {
			return nil, err
		}
	}
	return skillMap(ctx, service, actor, rec), nil
}

// ReplaceSkillIndex publishes a new registry version for a managed skill.
func (a *SkillMaintainerAdapter) ReplaceSkillIndex(
	ctx context.Context,
	scope tools.Scope,
	input tools.SkillMaintainerReplaceInput,
) (map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.service()
	if err != nil {
		return nil, err
	}
	rec, err := a.resolveAgentSkill(ctx, service, actor, scope.AgentID, input.AgentDocumentID, input.Name)
	if err != nil {
		if isNotFoundError(err) {
			return nil, nil
		}
		return nil, mapIntegrationToolError(err)
	}
	baseVersion := rec.LatestVersion
	description := rec.Description
	var descriptionArg *string
	if strings.TrimSpace(input.Description) != "" {
		description = input.Description
		descriptionArg = &description
	}
	note := strings.TrimSpace(input.Reason)
	if note == "" {
		note = "Replaced managed skill index."
	}
	updated, _, err := service.PublishSkillVersion(ctx, actor, rec.ID, store.PublishSkillVersionInput{
		BaseVersion: baseVersion,
		Content:     input.BodyMarkdown,
		Description: descriptionArg,
		Manifest:    rec.Manifest,
		Resources:   rec.Resources,
		Note:        &note,
		Origin:      map[string]any{"kind": "system"},
	})
	if err != nil {
		return nil, mapIntegrationToolError(err)
	}
	return skillMap(ctx, service, actor, updated), nil
}

// RenameSkill renames one managed registry skill.
func (a *SkillMaintainerAdapter) RenameSkill(
	ctx context.Context,
	scope tools.Scope,
	input tools.SkillMaintainerRenameInput,
) (map[string]any, error) {
	actor, err := actorFromScope(scope)
	if err != nil {
		return nil, err
	}
	service, err := a.service()
	if err != nil {
		return nil, err
	}
	rec, err := a.resolveAgentSkill(ctx, service, actor, scope.AgentID, input.AgentDocumentID, input.Name)
	if err != nil {
		if isNotFoundError(err) {
			return nil, nil
		}
		return nil, mapIntegrationToolError(err)
	}
	update := store.SkillUpdate{}
	if strings.TrimSpace(input.NewName) != "" {
		update.Name = store.SetOptional(strings.TrimSpace(input.NewName))
	}
	if strings.TrimSpace(input.NewTitle) != "" {
		manifest := make(map[string]any, len(rec.Manifest)+1)
		for key, value := range rec.Manifest {
			manifest[key] = value
		}
		manifest["title"] = strings.TrimSpace(input.NewTitle)
		update.Manifest = store.SetOptional(manifest)
	}
	if !update.Name.Set && !update.Manifest.Set {
		return nil, tools.ErrInvalidInput
	}
	updated, err := service.UpdateSkill(ctx, actor, rec.ID, update)
	if err != nil {
		return nil, mapIntegrationToolError(err)
	}
	return skillMap(ctx, service, actor, updated), nil
}
