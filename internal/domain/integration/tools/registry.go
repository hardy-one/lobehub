package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// ErrDuplicateTool is returned when a tool identifier or alias is registered
// more than once.
var ErrDuplicateTool = errors.New("tools: duplicate tool identifier")

// ErrInvalidManifest is returned when a tool manifest is incomplete or has
// unsafe action declarations.
var ErrInvalidManifest = errors.New("tools: invalid manifest")

// Registry is the single integration.ToolRegistry entry point: it owns tool
// registration/deduplication, manifest listing/lookup and uniform execution
// (schema validation, actor/permission checks, intervention gating, error
// classification and sanitization). It is safe for concurrent use.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
	// aliases maps alias -> canonical identifier (including canonical itself).
	aliases map[string]string
}

// NewRegistry creates a registry pre-populated with tools. It errors on
// duplicate or invalid manifests.
func NewRegistry(tools ...Tool) (*Registry, error) {
	reg := &Registry{tools: map[string]Tool{}, aliases: map[string]string{}}
	for _, tool := range tools {
		if err := reg.Register(tool); err != nil {
			return nil, err
		}
	}
	return reg, nil
}

// MustRegister registers tool and panics on error. Useful in tests and
// static wiring.
func (r *Registry) MustRegister(tool Tool) {
	if err := r.Register(tool); err != nil {
		panic(err)
	}
}

// Register adds tool after validating its manifest and checking identifier
// and alias uniqueness. Registration is atomic.
func (r *Registry) Register(tool Tool) error {
	if tool == nil {
		return fmt.Errorf("%w: tool is nil", ErrInvalidManifest)
	}
	manifest := tool.Manifest()
	if err := validateManifest(manifest); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tools == nil {
		r.tools = map[string]Tool{}
	}
	if r.aliases == nil {
		r.aliases = map[string]string{}
	}
	if _, exists := r.aliases[manifest.Identifier]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateTool, manifest.Identifier)
	}
	for _, alias := range manifest.Aliases {
		if _, exists := r.aliases[alias]; exists {
			return fmt.Errorf("%w: %s", ErrDuplicateTool, alias)
		}
	}
	r.tools[manifest.Identifier] = tool
	r.aliases[manifest.Identifier] = manifest.Identifier
	for _, alias := range manifest.Aliases {
		r.aliases[alias] = manifest.Identifier
	}
	return nil
}

func validateManifest(manifest Manifest) error {
	identifier := strings.TrimSpace(manifest.Identifier)
	if identifier == "" {
		return fmt.Errorf("%w: identifier is required", ErrInvalidManifest)
	}
	if strings.TrimSpace(manifest.Name) == "" {
		return fmt.Errorf("%w: %s name is required", ErrInvalidManifest, identifier)
	}
	if len(manifest.Actions) == 0 {
		return fmt.Errorf("%w: %s declares no actions", ErrInvalidManifest, identifier)
	}
	seenActions := make(map[string]struct{}, len(manifest.Actions))
	for _, action := range manifest.Actions {
		if strings.TrimSpace(action.Name) == "" {
			return fmt.Errorf("%w: %s has an action without a name", ErrInvalidManifest, identifier)
		}
		if _, duplicate := seenActions[action.Name]; duplicate {
			return fmt.Errorf("%w: %s action %s is duplicated", ErrInvalidManifest, identifier, action.Name)
		}
		seenActions[action.Name] = struct{}{}
		if action.Parameters == nil {
			return fmt.Errorf("%w: %s action %s has no parameters schema", ErrInvalidManifest, identifier, action.Name)
		}
		if _, ok := action.Parameters["type"]; !ok {
			return fmt.Errorf("%w: %s action %s parameters schema has no type", ErrInvalidManifest, identifier, action.Name)
		}
		if _, err := json.Marshal(action.Parameters); err != nil {
			return fmt.Errorf("%w: %s action %s parameters schema is not JSON serializable", ErrInvalidManifest, identifier, action.Name)
		}
		policy := action.Intervention.Normalized()
		switch policy.Mode {
		case InterventionNever, InterventionRequired, InterventionAlways:
		default:
			return fmt.Errorf("%w: %s action %s has invalid intervention mode %q",
				ErrInvalidManifest, identifier, action.Name, policy.Mode)
		}
		if policy.RequiresApproval() && strings.TrimSpace(policy.Type) == "" {
			return fmt.Errorf("%w: %s action %s requires an intervention type",
				ErrInvalidManifest, identifier, action.Name)
		}
		for _, perm := range action.Permissions {
			if strings.TrimSpace(perm) == "" {
				return fmt.Errorf("%w: %s action %s has a blank permission", ErrInvalidManifest, identifier, action.Name)
			}
		}
	}
	return nil
}

// Lookup resolves an identifier or alias to a tool and its canonical manifest.
func (r *Registry) Lookup(identifier string) (Tool, Manifest, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	canonical, ok := r.aliases[strings.TrimSpace(identifier)]
	if !ok {
		return nil, Manifest{}, false
	}
	tool, ok := r.tools[canonical]
	if !ok {
		return nil, Manifest{}, false
	}
	return tool, tool.Manifest(), true
}

// Get returns the tool registered under identifier (or alias).
func (r *Registry) Get(identifier string) (Tool, bool) {
	tool, _, ok := r.Lookup(identifier)
	return tool, ok
}

// Has reports whether identifier or alias is registered.
func (r *Registry) Has(identifier string) bool {
	_, ok := r.Get(identifier)
	return ok
}

// List returns canonical manifests sorted by identifier. Aliases are not
// listed as separate tools.
func (r *Registry) List() []Manifest {
	r.mu.RLock()
	tools := make([]Tool, 0, len(r.tools))
	for _, tool := range r.tools {
		tools = append(tools, tool)
	}
	r.mu.RUnlock()
	manifests := make([]Manifest, 0, len(tools))
	for _, tool := range tools {
		manifests = append(manifests, tool.Manifest())
	}
	sort.Slice(manifests, func(i, j int) bool {
		return manifests[i].Identifier < manifests[j].Identifier
	})
	return manifests
}

// Identifiers returns the registered canonical identifiers in sorted order.
func (r *Registry) Identifiers() []string {
	manifests := r.List()
	out := make([]string, len(manifests))
	for i, manifest := range manifests {
		out[i] = manifest.Identifier
	}
	return out
}

// Execute is the uniform execution entry point. It resolves the tool/action,
// checks actor scope, permissions and intervention, decodes and validates
// arguments, invokes the executor and classifies/sanitizes any error.
func (r *Registry) Execute(ctx context.Context, call Call) (Execution, error) {
	execution := Execution{
		ToolIdentifier: strings.TrimSpace(call.Identifier),
		Action:         call.Action,
	}
	tool, manifest, ok := r.Lookup(call.Identifier)
	if !ok {
		return execution, ErrorCategory(newCodedError(
			ErrorCodeUnknownTool,
			fmt.Sprintf("unknown tool %q", call.Identifier),
			nil,
		))
	}
	execution.ToolIdentifier = manifest.Identifier
	action, ok := manifest.Action(call.Action)
	if !ok {
		return execution, ErrorCategory(newCodedError(
			ErrorCodeUnknownAction,
			fmt.Sprintf("unknown action %q for tool %s", call.Action, manifest.Identifier),
			nil,
		))
	}
	if manifest.RequiresActor && strings.TrimSpace(call.Scope.UserID) == "" {
		return execution, ErrorCategory(newCodedError(
			ErrorCodeUnauthenticated,
			"authentication is required",
			nil,
		))
	}
	for _, perm := range action.Permissions {
		if !call.Scope.HasPermission(perm) {
			return execution, ErrorCategory(newCodedError(
				ErrorCodePermissionDenied,
				fmt.Sprintf("missing required permission %s", perm),
				nil,
			))
		}
	}
	policy := action.Intervention.Normalized()
	if policy.RequiresApproval() && !call.Approved {
		err := newCodedError(
			ErrorCodeInterventionRequired,
			fmt.Sprintf("%s.%s requires human approval", manifest.Identifier, action.Name),
			nil,
		)
		err.Intervention = &policy
		return execution, err
	}
	args, err := DecodeObject(call.Arguments)
	if err != nil {
		return execution, ErrorCategory(actionError(action.Name, "", "must be a JSON object"))
	}
	if err := ValidateSchema(action.Parameters, args, ""); err != nil {
		return execution, ErrorCategory(actionError(action.Name, "", err.Error()))
	}
	output, err := invokeSafely(ctx, tool, Invocation{
		Action:    action.Name,
		Arguments: args,
		Scope:     call.Scope,
	})
	if err != nil {
		return execution, ErrorCategory(err)
	}
	execution.Content = output.Content
	execution.Output = output.Output
	execution.Status = output.Status
	execution.Parked = output.Parked
	execution.Success = output.Status == "" || output.Status == RunStatusCompleted
	return execution, nil
}

func invokeSafely(
	ctx context.Context,
	tool Tool,
	inv Invocation,
) (out ToolOutput, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			out = ToolOutput{}
			err = newCodedError(ErrorCodeInternal, "tool execution failed", fmt.Errorf("panic: %v", recovered))
		}
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	return tool.Execute(ctx, inv)
}
