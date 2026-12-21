package tools

import (
	"context"
	"fmt"
	"strings"
)

const sandboxRunnerID = "sandbox"

// ProjectPort is the domain port consumed by the project tool. Implementations
// resolve project, runner and environment state from Scope.ProjectID.
type ProjectPort interface {
	ListRunners(ctx context.Context, scope Scope) (ProjectRunnerState, error)
	GetEnvironment(ctx context.Context, scope Scope) (ProjectEnvironment, error)
	UpdateEnvironment(ctx context.Context, scope Scope, input ProjectEnvironmentUpdate) (ProjectEnvironment, error)
	AddRunner(ctx context.Context, scope Scope, input ProjectAddRunnerInput) (ProjectRunner, error)
	RemoveRunner(ctx context.Context, scope Scope, runnerID string) error
	ReorderRunners(ctx context.Context, scope Scope, runnerIDs []string) ([]ProjectRunner, error)
	SwitchRunner(ctx context.Context, scope Scope, runnerID string) ([]ProjectRunner, error)
	SwitchToPersonalDevice(ctx context.Context, scope Scope, input ProjectPersonalDeviceInput) (ProjectPersonalDevice, error)
}

// ProjectRunner describes one project execution target.
type ProjectRunner struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	DeviceID   string `json:"deviceId,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	Path       string `json:"path,omitempty"`
	Platform   string `json:"platform,omitempty"`
	Online     *bool  `json:"online,omitempty"`
	Current    bool   `json:"current,omitempty"`
	Pending    bool   `json:"pending,omitempty"`
	Runnable   *bool  `json:"runnable,omitempty"`
}

// ProjectDevice is a device that may be added as a runner.
type ProjectDevice struct {
	DeviceID      string `json:"deviceId"`
	Name          string `json:"name"`
	Online        bool   `json:"online"`
	OwnedByCaller *bool  `json:"ownedByCaller,omitempty"`
	OwnerName     string `json:"ownerName,omitempty"`
	Personal      bool   `json:"personal,omitempty"`
	Platform      string `json:"platform,omitempty"`
}

// ProjectPersonalDevice is a conversation-local device target.
type ProjectPersonalDevice struct {
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName,omitempty"`
	Path       string `json:"path"`
	Online     *bool  `json:"online,omitempty"`
	Current    bool   `json:"current,omitempty"`
	Pending    bool   `json:"pending,omitempty"`
}

// ProjectRunnerState is the listRunners projection.
type ProjectRunnerState struct {
	Runners        []ProjectRunner        `json:"runners"`
	Devices        []ProjectDevice        `json:"devices"`
	PersonalDevice *ProjectPersonalDevice `json:"personalDevice,omitempty"`
}

// ProjectRepository is one environment repository entry.
type ProjectRepository struct {
	URL          string `json:"url"`
	Ref          string `json:"ref,omitempty"`
	Folder       string `json:"folder,omitempty"`
	SetupCommand string `json:"setupCommand,omitempty"`
}

// ProjectEnvironment is the project environment projection.
type ProjectEnvironment struct {
	Repositories     []ProjectRepository `json:"repositories"`
	BootstrapCommand string              `json:"bootstrapCommand,omitempty"`
	EnvNames         []string            `json:"envNames"`
	Notes            string              `json:"notes,omitempty"`
}

// ProjectEnvironmentUpdate is a partial environment edit.
type ProjectEnvironmentUpdate struct {
	AddRepositories    []ProjectRepositoryInput `json:"addRepositories,omitempty"`
	RemoveRepositories []string                 `json:"removeRepositories,omitempty"`
	SetupCommand       *string                  `json:"setupCommand,omitempty"`
	Notes              *string                  `json:"notes,omitempty"`
}

// ProjectRepositoryInput identifies a repository to add.
type ProjectRepositoryInput struct {
	URL string `json:"url"`
	Ref string `json:"ref,omitempty"`
}

// ProjectAddRunnerInput is the addRunner payload.
type ProjectAddRunnerInput struct {
	DeviceID string `json:"deviceId"`
	Path     string `json:"path"`
}

// ProjectPersonalDeviceInput is the switchToPersonalDevice payload.
type ProjectPersonalDeviceInput struct {
	DeviceID string `json:"deviceId"`
	Path     string `json:"path"`
}

// ProjectTool implements the in-process builtin-project tool.
type ProjectTool struct {
	port ProjectPort
}

// NewProjectTool constructs the project tool over port.
func NewProjectTool(port ProjectPort) (*ProjectTool, error) {
	if port == nil {
		return nil, fmt.Errorf("project tool requires a ProjectPort")
	}
	return &ProjectTool{port: port}, nil
}

// Manifest returns the builtin-project manifest.
func (*ProjectTool) Manifest() Manifest {
	requiredChange := InterventionPolicy{
		Mode:   InterventionRequired,
		Type:   "project_change",
		Reason: "Changing project runners or environment affects every conversation in the project.",
	}
	empty := batchClosedObject(map[string]any{})
	return Manifest{
		Identifier:    ProjectIdentifier,
		Name:          "Project",
		Description:   "Read and change the project's runners and environment.",
		Avatar:        "📁",
		SystemRole:    "Use the project tool only inside a project conversation to manage runners and environment.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("listRunners", "List project runners and available devices.", []string{PermissionProjectRead}, InterventionPolicy{Mode: InterventionNever}, empty),
			batchAction("getEnvironment", "Read repositories, setup command, variable names and notes.", []string{PermissionProjectRead}, InterventionPolicy{Mode: InterventionNever}, batchClosedObject(map[string]any{})),
			batchAction("updateEnvironment", "Edit the environment shared by every runner.", []string{PermissionProjectWrite}, requiredChange,
				batchClosedObject(map[string]any{
					"addRepositories": batchArray(batchClosedObject(map[string]any{
						"ref": map[string]any{"type": "string"},
						"url": map[string]any{"type": "string"},
					}, "url"), 0, 0),
					"notes":              map[string]any{"type": "string"},
					"removeRepositories": batchArray(map[string]any{"type": "string"}, 0, 0),
					"setupCommand":       map[string]any{"type": "string"},
				})),
			batchAction("addRunner", "Add a device folder as a runner.", []string{PermissionProjectWrite}, requiredChange,
				batchClosedObject(map[string]any{
					"deviceId": map[string]any{"type": "string"},
					"path":     map[string]any{"type": "string"},
				}, "deviceId", "path")),
			batchAction("removeRunner", "Remove a device runner without deleting files.", []string{PermissionProjectWrite}, requiredChange,
				batchClosedObject(map[string]any{"runnerId": map[string]any{"type": "string"}}, "runnerId")),
			batchAction("reorderRunners", "Set runner priority order.", []string{PermissionProjectWrite}, requiredChange,
				batchClosedObject(map[string]any{
					"runnerIds": batchArray(map[string]any{"type": "string"}, 1, 0),
				}, "runnerIds")),
			batchAction("switchRunner", "Move this conversation to another device runner next turn.", []string{PermissionProjectWrite}, requiredChange,
				batchClosedObject(map[string]any{"runnerId": map[string]any{"type": "string"}}, "runnerId")),
			batchAction("switchToPersonalDevice", "Move only this conversation to a personal device folder.", []string{PermissionProjectWrite}, requiredChange,
				batchClosedObject(map[string]any{
					"deviceId": map[string]any{"type": "string"},
					"path":     map[string]any{"type": "string"},
				}, "deviceId", "path")),
		},
	}
}

// Execute dispatches a project action.
func (t *ProjectTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "project service is not configured")
	}
	if err := batchRequireScopeValue(inv.Action, inv.Scope.ProjectID, "projectId",
		"The Project tool works only in a project conversation"); err != nil {
		return ToolOutput{}, err
	}
	switch inv.Action {
	case "listRunners":
		state, err := t.port.ListRunners(ctx, inv.Scope)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"runners": state.Runners, "devices": state.Devices, "personalDevice": state.PersonalDevice},
			formatProjectRunners(state.Runners)), nil
	case "getEnvironment":
		env, err := t.port.GetEnvironment(ctx, inv.Scope)
		if err != nil {
			return ToolOutput{}, err
		}
		return batchPortOutput(map[string]any{"environment": env}, formatProjectEnvironment(env)), nil
	case "updateEnvironment":
		return t.updateEnvironment(ctx, inv)
	case "addRunner":
		return t.addRunner(ctx, inv)
	case "removeRunner":
		return t.removeRunner(ctx, inv)
	case "reorderRunners":
		return t.reorderRunners(ctx, inv)
	case "switchRunner":
		return t.switchRunner(ctx, inv)
	case "switchToPersonalDevice":
		return t.switchToPersonalDevice(ctx, inv)
	default:
		return ToolOutput{}, batchUnknownAction("project", inv.Action)
	}
}

func (t *ProjectTool) updateEnvironment(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	input := ProjectEnvironmentUpdate{
		SetupCommand:       optionalStringArg(args, "setupCommand"),
		Notes:              optionalStringArg(args, "notes"),
		RemoveRepositories: stringSliceArg(args, "removeRepositories"),
	}
	for index, repo := range objectSliceArg(args, "addRepositories") {
		url := strings.TrimSpace(stringArg(repo, "url"))
		if url == "" {
			return ToolOutput{}, actionError("updateEnvironment", fmt.Sprintf("addRepositories[%d].url", index), "is required")
		}
		input.AddRepositories = append(input.AddRepositories, ProjectRepositoryInput{URL: url, Ref: stringArg(repo, "ref")})
	}
	env, err := t.port.UpdateEnvironment(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"environment": env}, "Environment updated.\n"+formatProjectEnvironment(env)), nil
}

func (t *ProjectTool) addRunner(ctx context.Context, inv Invocation) (ToolOutput, error) {
	deviceID, err := batchRequireString("addRunner", inv.Arguments, "deviceId")
	if err != nil {
		return ToolOutput{}, err
	}
	path, err := batchRequireString("addRunner", inv.Arguments, "path")
	if err != nil {
		return ToolOutput{}, err
	}
	if !strings.HasPrefix(path, "/") && !strings.Contains(path, ":\\") {
		return ToolOutput{}, actionError("addRunner", "path", "must be an absolute folder path")
	}
	runner, err := t.port.AddRunner(ctx, inv.Scope, ProjectAddRunnerInput{DeviceID: deviceID, Path: path})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"runner": runner}, fmt.Sprintf("Added runner %s (%s).", runner.ID, runner.Path)), nil
}

func (t *ProjectTool) removeRunner(ctx context.Context, inv Invocation) (ToolOutput, error) {
	runnerID, err := batchRequireString("removeRunner", inv.Arguments, "runnerId")
	if err != nil {
		return ToolOutput{}, err
	}
	if runnerID == sandboxRunnerID {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "the cloud sandbox cannot be removed; reorder it instead")
	}
	if err := t.port.RemoveRunner(ctx, inv.Scope, runnerID); err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"runnerId": runnerID}, fmt.Sprintf("Removed runner %s. Files on the device are kept.", runnerID)), nil
}

func (t *ProjectTool) reorderRunners(ctx context.Context, inv Invocation) (ToolOutput, error) {
	runnerIDs := stringSliceArg(inv.Arguments, "runnerIds")
	if len(runnerIDs) == 0 {
		return ToolOutput{}, actionError("reorderRunners", "runnerIds", "requires at least one id")
	}
	for index, id := range runnerIDs {
		if strings.TrimSpace(id) == "" {
			return ToolOutput{}, actionError("reorderRunners", fmt.Sprintf("runnerIds[%d]", index), "must not be blank")
		}
	}
	runners, err := t.port.ReorderRunners(ctx, inv.Scope, runnerIDs)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"runners": runners}, formatProjectRunners(runners)), nil
}

func (t *ProjectTool) switchRunner(ctx context.Context, inv Invocation) (ToolOutput, error) {
	runnerID, err := batchRequireString("switchRunner", inv.Arguments, "runnerId")
	if err != nil {
		return ToolOutput{}, err
	}
	if runnerID == sandboxRunnerID {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "a conversation cannot move to the cloud sandbox; start a new conversation for it")
	}
	runners, err := t.port.SwitchRunner(ctx, inv.Scope, runnerID)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"runners": runners}, formatProjectRunners(runners)), nil
}

func (t *ProjectTool) switchToPersonalDevice(ctx context.Context, inv Invocation) (ToolOutput, error) {
	deviceID, err := batchRequireString("switchToPersonalDevice", inv.Arguments, "deviceId")
	if err != nil {
		return ToolOutput{}, err
	}
	path, err := batchRequireString("switchToPersonalDevice", inv.Arguments, "path")
	if err != nil {
		return ToolOutput{}, err
	}
	device, err := t.port.SwitchToPersonalDevice(ctx, inv.Scope, ProjectPersonalDeviceInput{DeviceID: deviceID, Path: path})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"personalDevice": device},
		fmt.Sprintf("This conversation moves to %s (%s) when its next turn starts.", device.DeviceName, device.Path)), nil
}

func formatProjectRunners(runners []ProjectRunner) string {
	lines := make([]string, 0, len(runners)+1)
	lines = append(lines, "Runners, in priority order:")
	for index, runner := range runners {
		presence := "presence unknown"
		if runner.Online != nil {
			if *runner.Online {
				presence = "online"
			} else {
				presence = "offline"
			}
		}
		lines = append(lines, fmt.Sprintf("%d. %s · %s · %s · %s", index+1, runner.ID, runner.DeviceName, presence, runner.Path))
	}
	return strings.Join(lines, "\n")
}

func formatProjectEnvironment(environment ProjectEnvironment) string {
	lines := []string{"Repositories:"}
	if len(environment.Repositories) == 0 {
		lines = append(lines, "(none)")
	}
	for _, repo := range environment.Repositories {
		ref := ""
		if repo.Ref != "" {
			ref = " @" + repo.Ref
		}
		lines = append(lines, "- "+repo.URL+ref)
	}
	lines = append(lines,
		"Setup command: "+environment.BootstrapCommand,
		"Variables (cloud sandbox only): "+strings.Join(environment.EnvNames, ", "),
		"Run notes: "+environment.Notes,
	)
	return strings.Join(lines, "\n")
}
