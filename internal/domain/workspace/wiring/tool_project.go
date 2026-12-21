package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// ProjectDeviceCatalog is the integration-domain device port used by the
// builtin-project tool.
type ProjectDeviceCatalog interface {
	ListSelectableDevices(ctx context.Context, scope tools.Scope) ([]tools.ProjectDevice, error)
}

// ProjectTopicBinding is the conversation-domain topic port used by the
// builtin-project tool.
type ProjectTopicBinding interface {
	TopicProjectID(ctx context.Context, scope tools.Scope, topicID string) (string, error)
	TopicWorkingDirectoryID(ctx context.Context, scope tools.Scope, topicID string) (*string, error)
	TopicMetadata(ctx context.Context, scope tools.Scope, topicID string) (map[string]any, error)
	RequestWorkingDirectoryMove(ctx context.Context, scope tools.Scope, topicID, directoryID string) error
	RequestPersonalDeviceMove(ctx context.Context, scope tools.Scope, topicID, deviceID, path string) error
}

// ProjectAdapterOption customizes ProjectAdapter.
type ProjectAdapterOption func(*ProjectAdapter)

// WithProjectDevices injects the device catalog.
func WithProjectDevices(devices ProjectDeviceCatalog) ProjectAdapterOption {
	return func(a *ProjectAdapter) { a.devices = devices }
}

// WithProjectTopics injects the conversation topic binding.
func WithProjectTopics(topics ProjectTopicBinding) ProjectAdapterOption {
	return func(a *ProjectAdapter) { a.topics = topics }
}

// WithProjectClock overrides the clock used by project and directory stores.
func WithProjectClock(now func() time.Time) ProjectAdapterOption {
	return func(a *ProjectAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// ProjectAdapter implements tools.ProjectPort.
type ProjectAdapter struct {
	db      *sql.DB
	now     func() time.Time
	devices ProjectDeviceCatalog
	topics  ProjectTopicBinding
}

var _ tools.ProjectPort = (*ProjectAdapter)(nil)

// NewProjectAdapter creates the builtin-project adapter.
func NewProjectAdapter(
	db *sql.DB,
	opts ...ProjectAdapterOption,
) (*ProjectAdapter, error) {
	adapter := &ProjectAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	if adapter.db == nil {
		return nil, fmt.Errorf("%w: workspace database is not configured", tools.ErrUnavailable)
	}
	if adapter.devices == nil {
		return nil, fmt.Errorf("%w: device catalog is not configured", tools.ErrUnavailable)
	}
	if adapter.topics == nil {
		return nil, fmt.Errorf("%w: topic binding is not configured", tools.ErrUnavailable)
	}
	return adapter, nil
}

func (a *ProjectAdapter) projectStoreFor(scope tools.Scope) (*store.ProjectStore, error) {
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, err
	}
	return store.NewProjectStore(a.db, store.ProjectStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func (a *ProjectAdapter) directoryStoreFor(scope tools.Scope) (*store.ProjectWorkingDirectoryStore, error) {
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, err
	}
	return store.NewProjectWorkingDirectoryStore(a.db, store.ProjectWorkingDirectoryStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func (a *ProjectAdapter) loadProject(
	ctx context.Context,
	scope tools.Scope,
	projectID string,
) (*store.ProjectRecord, error) {
	projectStore, err := a.projectStoreFor(scope)
	if err != nil {
		return nil, err
	}
	rec, err := projectStore.FindByReference(ctx, strings.TrimSpace(projectID))
	if err != nil {
		return nil, mapWorkspaceToolError(err)
	}
	if rec == nil {
		return nil, tools.ErrNotFound
	}
	return rec, nil
}

func projectBaseName(rawPath string) string {
	cleaned := strings.TrimRight(strings.ReplaceAll(rawPath, "\\", "/"), "/")
	base := path.Base(cleaned)
	if base == "." || base == "/" || base == "" {
		return "runner"
	}
	return base
}

func projectEnvironmentFromConfig(
	name string,
	config map[string]any,
) tools.ProjectEnvironment {
	env := tools.ProjectEnvironment{
		Repositories: make([]tools.ProjectRepository, 0),
		EnvNames:     make([]string, 0),
	}
	if config == nil {
		return env
	}
	if value, ok := config["bootstrapCommand"].(string); ok {
		env.BootstrapCommand = value
	}
	if value, ok := config["notes"].(string); ok {
		env.Notes = value
	}
	if rawEnv, ok := config["env"].(map[string]any); ok {
		names := make([]string, 0, len(rawEnv))
		for key := range rawEnv {
			names = append(names, key)
		}
		sort.Strings(names)
		env.EnvNames = names
	}
	appendRepo := func(entry map[string]any) {
		rawURL, _ := entry["url"].(string)
		if strings.TrimSpace(rawURL) == "" {
			return
		}
		repo := tools.ProjectRepository{URL: rawURL}
		if value, ok := entry["ref"].(string); ok {
			repo.Ref = value
		}
		if value, ok := entry["path"].(string); ok {
			repo.Folder = value
		} else if value, ok := entry["folder"].(string); ok {
			repo.Folder = value
		}
		if value, ok := entry["setupCommand"].(string); ok {
			repo.SetupCommand = value
		}
		env.Repositories = append(env.Repositories, repo)
	}
	if sources, ok := config["sources"].([]any); ok {
		for _, raw := range sources {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if kind, _ := entry["kind"].(string); kind != "" && kind != "git" {
				continue
			}
			appendRepo(entry)
		}
	}
	if repositories, ok := config["repositories"].([]any); ok {
		for _, raw := range repositories {
			if entry, ok := raw.(map[string]any); ok {
				appendRepo(entry)
			}
		}
	}
	if name == "" {
		name = "Project"
	}
	_ = name
	return env
}

func normalizeRepositoryURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimRight(trimmed, "/")
	trimmed = strings.TrimSuffix(trimmed, ".git")
	return strings.ToLower(trimmed)
}

func validateGitRepositoryURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" {
		return tools.ErrInvalidInput
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "github.com" && host != "www.github.com" {
		return tools.ErrInvalidInput
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return tools.ErrInvalidInput
	}
	return nil
}

func environmentConfigCopy(config map[string]any) map[string]any {
	out := make(map[string]any, len(config))
	for key, value := range config {
		out[key] = value
	}
	return out
}

func (a *ProjectAdapter) topicState(
	ctx context.Context,
	scope tools.Scope,
) (string, string, map[string]any, error) {
	topicID := strings.TrimSpace(scope.TopicID)
	if topicID == "" {
		return "", "", nil, nil
	}
	projectID, err := a.topics.TopicProjectID(ctx, scope, topicID)
	if err != nil {
		if errors.Is(err, tools.ErrNotFound) {
			return "", "", nil, nil
		}
		return "", "", nil, err
	}
	dirID := ""
	if value, err := a.topics.TopicWorkingDirectoryID(ctx, scope, topicID); err == nil && value != nil {
		dirID = *value
	} else if err != nil && !errors.Is(err, tools.ErrNotFound) {
		return "", "", nil, err
	}
	metadata, err := a.topics.TopicMetadata(ctx, scope, topicID)
	if err != nil && !errors.Is(err, tools.ErrNotFound) {
		return "", "", nil, err
	}
	return projectID, dirID, metadata, nil
}

func (a *ProjectAdapter) listRunnersFor(
	ctx context.Context,
	scope tools.Scope,
	projectID string,
) (tools.ProjectRunnerState, error) {
	if _, err := a.loadProject(ctx, scope, projectID); err != nil {
		return tools.ProjectRunnerState{}, err
	}
	directoryStore, err := a.directoryStoreFor(scope)
	if err != nil {
		return tools.ProjectRunnerState{}, err
	}
	directories, err := directoryStore.List(ctx, projectID)
	if err != nil {
		return tools.ProjectRunnerState{}, mapWorkspaceToolError(err)
	}
	devices, err := a.devices.ListSelectableDevices(ctx, scope)
	if err != nil {
		return tools.ProjectRunnerState{}, mapWorkspaceToolError(err)
	}
	byID := make(map[string]tools.ProjectDevice, len(devices))
	deviceList := make([]tools.ProjectDevice, 0, len(devices))
	for _, device := range devices {
		byID[device.DeviceID] = device
		deviceList = append(deviceList, device)
	}
	topicProjectID, currentDirID, metadata, err := a.topicState(ctx, scope)
	if err != nil {
		return tools.ProjectRunnerState{}, err
	}
	matchesProject := topicProjectID == projectID
	pendingDirID := ""
	if matchesProject && metadata != nil {
		if value, ok := metadata["pendingProjectWorkingDirectoryId"].(string); ok {
			pendingDirID = strings.TrimSpace(value)
		}
	}
	runners := make([]tools.ProjectRunner, 0, len(directories)+1)
	for _, rec := range directories {
		runner := tools.ProjectRunner{
			ID:      rec.ID,
			Kind:    "device",
			Path:    rec.Path,
			Current: matchesProject && currentDirID != "" && currentDirID == rec.ID,
			Pending: matchesProject && pendingDirID == rec.ID,
		}
		if rec.DeviceID != nil {
			runner.DeviceID = *rec.DeviceID
			if device, ok := byID[*rec.DeviceID]; ok {
				runner.DeviceName = device.Name
				runner.Platform = device.Platform
				online := device.Online
				runner.Online = &online
			}
		}
		if rec.Permission == "readOnly" {
			runnable := false
			runner.Runnable = &runnable
		}
		runners = append(runners, runner)
	}
	runners = append(runners, tools.ProjectRunner{
		ID:      "sandbox",
		Kind:    "sandbox",
		Current: matchesProject && currentDirID == "" && !hasPersonalDevice(metadata),
	})
	var personalDevice *tools.ProjectPersonalDevice
	if matchesProject && metadata != nil {
		if pending, ok := metadata["pendingPersonalDeviceMove"].(map[string]any); ok {
			deviceID, _ := pending["deviceId"].(string)
			devicePath, _ := pending["path"].(string)
			online := false
			name := deviceID
			if device, ok := byID[deviceID]; ok {
				online = device.Online
				name = device.Name
			}
			personalDevice = &tools.ProjectPersonalDevice{
				DeviceID:   deviceID,
				DeviceName: name,
				Online:     &online,
				Path:       devicePath,
				Pending:    true,
			}
		} else if hasPersonalDevice(metadata) {
			deviceID, _ := metadata["boundDeviceId"].(string)
			devicePath, _ := metadata["workingDirectory"].(string)
			online := false
			name := deviceID
			if device, ok := byID[deviceID]; ok {
				online = device.Online
				name = device.Name
			}
			personalDevice = &tools.ProjectPersonalDevice{
				DeviceID:   deviceID,
				DeviceName: name,
				Online:     &online,
				Path:       devicePath,
				Current:    true,
			}
		}
	}
	return tools.ProjectRunnerState{
		Runners:        runners,
		Devices:        deviceList,
		PersonalDevice: personalDevice,
	}, nil
}

func hasPersonalDevice(metadata map[string]any) bool {
	if metadata == nil {
		return false
	}
	pinned, _ := metadata["deviceBindingPinned"].(bool)
	deviceID, _ := metadata["boundDeviceId"].(string)
	return pinned && strings.TrimSpace(deviceID) != ""
}

// ListRunners returns project runners, selectable devices and personal device.
func (a *ProjectAdapter) ListRunners(
	ctx context.Context,
	scope tools.Scope,
) (tools.ProjectRunnerState, error) {
	return a.listRunnersFor(ctx, scope, strings.TrimSpace(scope.ProjectID))
}

// GetEnvironment reads the project environment configuration.
func (a *ProjectAdapter) GetEnvironment(
	ctx context.Context,
	scope tools.Scope,
) (tools.ProjectEnvironment, error) {
	projectID := strings.TrimSpace(scope.ProjectID)
	project, err := a.loadProject(ctx, scope, projectID)
	if err != nil {
		return tools.ProjectEnvironment{}, err
	}
	projectStore, err := a.projectStoreFor(scope)
	if err != nil {
		return tools.ProjectEnvironment{}, err
	}
	config, err := projectStore.GetEnvironmentConfig(ctx, project.ID)
	if err != nil {
		return tools.ProjectEnvironment{}, mapWorkspaceToolError(err)
	}
	return projectEnvironmentFromConfig(project.Name, config.Configuration), nil
}

// UpdateEnvironment applies a partial edit to the project environment.
func (a *ProjectAdapter) UpdateEnvironment(
	ctx context.Context,
	scope tools.Scope,
	input tools.ProjectEnvironmentUpdate,
) (tools.ProjectEnvironment, error) {
	projectID := strings.TrimSpace(scope.ProjectID)
	project, err := a.loadProject(ctx, scope, projectID)
	if err != nil {
		return tools.ProjectEnvironment{}, err
	}
	projectStore, err := a.projectStoreFor(scope)
	if err != nil {
		return tools.ProjectEnvironment{}, err
	}
	current, err := projectStore.GetEnvironmentConfig(ctx, project.ID)
	if err != nil {
		return tools.ProjectEnvironment{}, mapWorkspaceToolError(err)
	}
	config := environmentConfigCopy(current.Configuration)
	remove := make([]string, 0, len(input.RemoveRepositories))
	for _, raw := range input.RemoveRepositories {
		if value := normalizeRepositoryURL(raw); value != "" {
			remove = append(remove, value)
		}
	}
	filterSources := func(entries []any) []any {
		out := make([]any, 0, len(entries))
		for _, raw := range entries {
			entry, ok := raw.(map[string]any)
			if !ok {
				out = append(out, raw)
				continue
			}
			rawURL, _ := entry["url"].(string)
			skip := false
			normalized := normalizeRepositoryURL(rawURL)
			for _, candidate := range remove {
				if normalized == candidate {
					skip = true
					break
				}
			}
			if !skip {
				out = append(out, raw)
			}
		}
		return out
	}
	if sources, ok := config["sources"].([]any); ok {
		config["sources"] = filterSources(sources)
	}
	if repositories, ok := config["repositories"].([]any); ok {
		config["repositories"] = filterSources(repositories)
	}
	existingURLs := map[string]struct{}{}
	if sources, ok := config["sources"].([]any); ok {
		for _, raw := range sources {
			if entry, ok := raw.(map[string]any); ok {
				if rawURL, ok := entry["url"].(string); ok {
					existingURLs[normalizeRepositoryURL(rawURL)] = struct{}{}
				}
			}
		}
	}
	sources, _ := config["sources"].([]any)
	for _, repo := range input.AddRepositories {
		if err := validateGitRepositoryURL(repo.URL); err != nil {
			return tools.ProjectEnvironment{}, err
		}
		key := normalizeRepositoryURL(repo.URL)
		if _, exists := existingURLs[key]; exists {
			continue
		}
		existingURLs[key] = struct{}{}
		entry := map[string]any{
			"kind": "git",
			"url":  strings.TrimSpace(repo.URL),
		}
		if ref := strings.TrimSpace(repo.Ref); ref != "" {
			entry["ref"] = ref
		}
		sources = append(sources, entry)
	}
	if len(sources) > 0 {
		config["sources"] = sources
	} else {
		delete(config, "sources")
	}
	if input.SetupCommand != nil {
		if strings.TrimSpace(*input.SetupCommand) == "" {
			delete(config, "bootstrapCommand")
		} else {
			config["bootstrapCommand"] = *input.SetupCommand
		}
	}
	if input.Notes != nil {
		if strings.TrimSpace(*input.Notes) == "" {
			delete(config, "notes")
		} else {
			config["notes"] = *input.Notes
		}
	}
	updated, err := projectStore.UpdateEnvironmentConfig(ctx, project.ID, config)
	if err != nil {
		return tools.ProjectEnvironment{}, mapWorkspaceToolError(err)
	}
	return projectEnvironmentFromConfig(project.Name, updated.Configuration), nil
}

// AddRunner registers a device folder as a project runner.
func (a *ProjectAdapter) AddRunner(
	ctx context.Context,
	scope tools.Scope,
	input tools.ProjectAddRunnerInput,
) (tools.ProjectRunner, error) {
	projectID := strings.TrimSpace(scope.ProjectID)
	project, err := a.loadProject(ctx, scope, projectID)
	if err != nil {
		return tools.ProjectRunner{}, err
	}
	deviceID := strings.TrimSpace(input.DeviceID)
	if deviceID == "" {
		return tools.ProjectRunner{}, tools.ErrInvalidInput
	}
	devices, err := a.devices.ListSelectableDevices(ctx, scope)
	if err != nil {
		return tools.ProjectRunner{}, mapWorkspaceToolError(err)
	}
	var device *tools.ProjectDevice
	for index := range devices {
		if devices[index].DeviceID == deviceID {
			device = &devices[index]
			break
		}
	}
	if device == nil {
		return tools.ProjectRunner{}, tools.ErrNotFound
	}
	if device.Personal && strings.TrimSpace(scope.WorkspaceID) != "" {
		return tools.ProjectRunner{}, fmt.Errorf("%w: personal devices cannot be project runners", tools.ErrFailedPrecondition)
	}
	directoryStore, err := a.directoryStoreFor(scope)
	if err != nil {
		return tools.ProjectRunner{}, err
	}
	rec, err := directoryStore.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID,
		DeviceID:  &deviceID,
		Path:      strings.TrimSpace(input.Path),
		Name:      projectBaseName(input.Path),
	})
	if err != nil {
		return tools.ProjectRunner{}, mapWorkspaceToolError(err)
	}
	if rec == nil {
		return tools.ProjectRunner{}, tools.ErrNotFound
	}
	online := device.Online
	return tools.ProjectRunner{
		ID:         rec.ID,
		Kind:       "device",
		DeviceID:   deviceID,
		DeviceName: device.Name,
		Path:       rec.Path,
		Platform:   device.Platform,
		Online:     &online,
	}, nil
}

// RemoveRunner removes one project working directory.
func (a *ProjectAdapter) RemoveRunner(
	ctx context.Context,
	scope tools.Scope,
	runnerID string,
) error {
	projectID := strings.TrimSpace(scope.ProjectID)
	if _, err := a.loadProject(ctx, scope, projectID); err != nil {
		return err
	}
	directoryStore, err := a.directoryStoreFor(scope)
	if err != nil {
		return err
	}
	removed, err := directoryStore.Delete(ctx, projectID, runnerID)
	if err != nil {
		return mapWorkspaceToolError(err)
	}
	if !removed {
		return tools.ErrNotFound
	}
	return nil
}

// ReorderRunners updates the stored priority order of device runners.
func (a *ProjectAdapter) ReorderRunners(
	ctx context.Context,
	scope tools.Scope,
	runnerIDs []string,
) ([]tools.ProjectRunner, error) {
	projectID := strings.TrimSpace(scope.ProjectID)
	if _, err := a.loadProject(ctx, scope, projectID); err != nil {
		return nil, err
	}
	directoryStore, err := a.directoryStoreFor(scope)
	if err != nil {
		return nil, err
	}
	order := int32(0)
	for _, runnerID := range runnerIDs {
		if runnerID == "sandbox" {
			continue
		}
		rec, err := directoryStore.Update(ctx, projectID, runnerID, store.ProjectWorkingDirectoryUpdate{
			SortOrder: store.SetOptional(order),
		})
		if err != nil {
			return nil, mapWorkspaceToolError(err)
		}
		if rec == nil {
			return nil, tools.ErrNotFound
		}
		order++
	}
	state, err := a.listRunnersFor(ctx, scope, projectID)
	if err != nil {
		return nil, err
	}
	return state.Runners, nil
}

// SwitchRunner requests that the current conversation moves to a runner.
func (a *ProjectAdapter) SwitchRunner(
	ctx context.Context,
	scope tools.Scope,
	runnerID string,
) ([]tools.ProjectRunner, error) {
	projectID := strings.TrimSpace(scope.ProjectID)
	topicID := strings.TrimSpace(scope.TopicID)
	if topicID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	if _, err := a.loadProject(ctx, scope, projectID); err != nil {
		return nil, err
	}
	directoryStore, err := a.directoryStoreFor(scope)
	if err != nil {
		return nil, err
	}
	rec, err := directoryStore.Get(ctx, projectID, runnerID)
	if err != nil {
		return nil, mapWorkspaceToolError(err)
	}
	if rec == nil {
		return nil, tools.ErrNotFound
	}
	topicProject, err := a.topics.TopicProjectID(ctx, scope, topicID)
	if err != nil {
		return nil, err
	}
	if topicProject != projectID {
		return nil, fmt.Errorf("%w: conversation is not bound to this project", tools.ErrFailedPrecondition)
	}
	if err := a.topics.RequestWorkingDirectoryMove(ctx, scope, topicID, rec.ID); err != nil {
		return nil, err
	}
	state, err := a.listRunnersFor(ctx, scope, projectID)
	if err != nil {
		return nil, err
	}
	return state.Runners, nil
}

// SwitchToPersonalDevice requests a conversation-local personal device move.
func (a *ProjectAdapter) SwitchToPersonalDevice(
	ctx context.Context,
	scope tools.Scope,
	input tools.ProjectPersonalDeviceInput,
) (tools.ProjectPersonalDevice, error) {
	projectID := strings.TrimSpace(scope.ProjectID)
	topicID := strings.TrimSpace(scope.TopicID)
	if topicID == "" {
		return tools.ProjectPersonalDevice{}, tools.ErrFailedPrecondition
	}
	if _, err := a.loadProject(ctx, scope, projectID); err != nil {
		return tools.ProjectPersonalDevice{}, err
	}
	deviceID := strings.TrimSpace(input.DeviceID)
	pathValue := strings.TrimSpace(input.Path)
	if deviceID == "" || pathValue == "" {
		return tools.ProjectPersonalDevice{}, tools.ErrInvalidInput
	}
	topicProject, err := a.topics.TopicProjectID(ctx, scope, topicID)
	if err != nil {
		return tools.ProjectPersonalDevice{}, err
	}
	if topicProject != projectID {
		return tools.ProjectPersonalDevice{}, fmt.Errorf("%w: conversation is not bound to this project", tools.ErrFailedPrecondition)
	}
	devices, err := a.devices.ListSelectableDevices(ctx, scope)
	if err != nil {
		return tools.ProjectPersonalDevice{}, mapWorkspaceToolError(err)
	}
	var device *tools.ProjectDevice
	for index := range devices {
		if devices[index].DeviceID == deviceID {
			device = &devices[index]
			break
		}
	}
	if device == nil {
		return tools.ProjectPersonalDevice{}, tools.ErrNotFound
	}
	if !device.Personal {
		return tools.ProjectPersonalDevice{}, fmt.Errorf("%w: only the caller's personal device can be used here", tools.ErrFailedPrecondition)
	}
	if err := a.topics.RequestPersonalDeviceMove(ctx, scope, topicID, deviceID, pathValue); err != nil {
		return tools.ProjectPersonalDevice{}, err
	}
	online := device.Online
	return tools.ProjectPersonalDevice{
		DeviceID:   deviceID,
		DeviceName: device.Name,
		Online:     &online,
		Path:       pathValue,
		Pending:    true,
	}, nil
}
