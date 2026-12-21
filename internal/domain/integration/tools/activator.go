package tools

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// ActivatorAPIDescription describes one API exposed by a discoverable tool.
type ActivatorAPIDescription struct {
	Name        string
	Description string
}

// ActivatorToolManifest is the discoverable tool manifest projection used for
// activation and wire-name resolution.
type ActivatorToolManifest struct {
	Identifier      string
	Name            string
	Avatar          string
	Type            string
	SystemRole      string
	APIDescriptions []ActivatorAPIDescription
}

// ActivatorSkillResult is the skill fallback activation result.
type ActivatorSkillResult struct {
	Success bool
	Content string
	State   any
}

// ActivatorPort is the domain port consumed by lobe-activator. The
// implementation owns the run's discoverable tool manifest set, already-active
// ids, activation state and skill fallback.
type ActivatorPort interface {
	ActivatedToolIDs(ctx context.Context, scope Scope) ([]string, error)
	ToolManifests(ctx context.Context, scope Scope, identifiers []string) ([]ActivatorToolManifest, error)
	ListToolManifests(ctx context.Context, scope Scope) ([]ActivatorToolManifest, error)
	MarkActivated(ctx context.Context, scope Scope, identifiers []string) error
	ExplainNotFound(ctx context.Context, scope Scope, identifier string) (string, bool)
	ActivateSkill(ctx context.Context, scope Scope, name string) (ActivatorSkillResult, error)
}

// ActivatorTool implements the in-process Tier 1 lobe-activator tool.
type ActivatorTool struct {
	port ActivatorPort
}

// NewActivatorTool builds the tool over port.
func NewActivatorTool(port ActivatorPort) (*ActivatorTool, error) {
	if port == nil {
		return nil, fmt.Errorf("activator tool requires an ActivatorPort")
	}
	return &ActivatorTool{port: port}, nil
}

// Manifest returns the activator manifest aligned with packages/builtin-tool-activator.
func (*ActivatorTool) Manifest() Manifest {
	return Manifest{
		Identifier:    ActivatorIdentifier,
		Name:          "Tools Activator",
		Description:   "Discover and activate tools",
		Avatar:        "🔧",
		SystemRole:    "Use activateTools to activate tools from the <available_tools> list so their full API schemas become available for use.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:        "activateTools",
				Description: "Activate tools from the <available_tools> list so their full API schemas become available for use. Call this before using any tool that is not yet activated. You can activate multiple tools at once.",
				Permissions: []string{PermissionActivatorActivate},
				Intervention: InterventionPolicy{
					Mode:   InterventionRequired,
					Type:   InterventionTypeActivatorAudit,
					Reason: "Activating tools changes the tool set offered to the run and requires approval.",
				},
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"identifiers": map[string]any{
							"type":        "array",
							"description": "Array of tool identifiers to activate. Use the identifiers from the <available_tools> list.",
							"items":       map[string]any{"type": "string"},
						},
						"reason": map[string]any{
							"type":        "string",
							"description": "A concise explanation shown to the user for why these tools need to be activated.",
						},
					},
					"required": []string{"identifiers", "reason"},
				},
			},
		},
	}
}

// Execute dispatches activateTools.
func (t *ActivatorTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "activator service is not configured")
	}
	if inv.Action != "activateTools" {
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown activator action %q", inv.Action))
	}
	args := inv.Arguments
	identifiers := stringSliceArg(args, "identifiers")
	if len(identifiers) == 0 {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "at least one tool identifier is required")
	}
	if strings.TrimSpace(stringArg(args, "reason")) == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "reason is required")
	}
	return t.activateTools(ctx, inv.Scope, identifiers)
}

func (t *ActivatorTool) activateTools(ctx context.Context, scope Scope, identifiers []string) (ToolOutput, error) {
	alreadyActive, err := t.port.ActivatedToolIDs(ctx, scope)
	if err != nil {
		return ToolOutput{}, err
	}

	probeIDs := make([]string, 0, len(identifiers)*2)
	for _, id := range identifiers {
		probeIDs = append(probeIDs, id)
		if separatorIndex := strings.Index(id, activatorToolNameSeparator); separatorIndex > 0 {
			prefix := id[:separatorIndex]
			if prefix != id {
				probeIDs = append(probeIDs, prefix)
			}
		}
	}
	discoveryManifests, err := t.port.ToolManifests(ctx, scope, probeIDs)
	if err != nil {
		return ToolOutput{}, err
	}
	unresolved := make([]string, 0)
	for _, id := range identifiers {
		if activatorResolveIdentifier(id, discoveryManifests) == "" {
			unresolved = append(unresolved, id)
		}
	}
	if len(unresolved) > 0 && activatorNeedsDiscoveryList(unresolved) {
		discoveryManifests, err = t.port.ListToolManifests(ctx, scope)
		if err != nil {
			return ToolOutput{}, err
		}
	}

	resolvedIDs := make([]string, 0, len(identifiers))
	seen := map[string]struct{}{}
	for _, id := range identifiers {
		resolved := activatorResolveIdentifier(id, discoveryManifests)
		if resolved == "" {
			resolved = id
		}
		if _, exists := seen[resolved]; exists {
			continue
		}
		seen[resolved] = struct{}{}
		resolvedIDs = append(resolvedIDs, resolved)
	}

	toActivate := make([]string, 0, len(resolvedIDs))
	alreadyActiveList := make([]string, 0)
	for _, id := range resolvedIDs {
		if containsString(alreadyActive, id) {
			alreadyActiveList = append(alreadyActiveList, id)
		} else {
			toActivate = append(toActivate, id)
		}
	}

	manifests, err := t.port.ToolManifests(ctx, scope, toActivate)
	if err != nil {
		return ToolOutput{}, err
	}
	found := make(map[string]struct{}, len(manifests))
	for _, manifest := range manifests {
		found[manifest.Identifier] = struct{}{}
	}
	notFoundAsTools := make([]string, 0)
	for _, id := range toActivate {
		if _, ok := found[id]; !ok {
			notFoundAsTools = append(notFoundAsTools, id)
		}
	}

	skillResults := make([]ActivatorSkillResult, 0)
	notFound := make([]string, 0)
	for _, id := range notFoundAsTools {
		result, skillErr := t.port.ActivateSkill(ctx, scope, id)
		if skillErr != nil || !result.Success {
			notFound = append(notFound, id)
			continue
		}
		skillResults = append(skillResults, result)
	}

	activatedTools := make([]map[string]any, 0, len(manifests))
	manifestIDs := make([]string, 0, len(manifests))
	apiNames := make([]string, 0)
	for _, manifest := range manifests {
		manifestIDs = append(manifestIDs, manifest.Identifier)
		info := map[string]any{
			"apiCount":   len(manifest.APIDescriptions),
			"identifier": manifest.Identifier,
			"name":       manifest.Name,
		}
		if manifest.Avatar != "" {
			info["avatar"] = manifest.Avatar
		}
		activatedTools = append(activatedTools, info)
		if len(manifest.APIDescriptions) > 0 {
			for _, api := range manifest.APIDescriptions {
				apiNames = append(apiNames, manifest.Identifier+"."+api.Name)
			}
		} else {
			apiNames = append(apiNames, manifest.Identifier)
		}
	}
	if len(manifestIDs) > 0 {
		if err := t.port.MarkActivated(ctx, scope, manifestIDs); err != nil {
			return ToolOutput{}, err
		}
	}

	parts := make([]string, 0)
	if len(activatedTools) > 0 {
		parts = append(parts, fmt.Sprintf("Successfully activated tools: %s.", strings.Join(apiNames, ", ")))
		parts = append(parts, "Usage instructions for the activated items are in the system prompt.")
	}
	for _, skillResult := range skillResults {
		if skillResult.Content != "" {
			parts = append(parts, skillResult.Content)
		}
	}
	if len(alreadyActiveList) > 0 {
		parts = append(parts, "\nAlready active: "+strings.Join(alreadyActiveList, ", "))
	}
	notAvailable := make([]map[string]any, 0)
	unexplained := make([]string, 0)
	for _, id := range notFound {
		if reason, ok := t.port.ExplainNotFound(ctx, scope, id); ok && reason != "" {
			parts = append(parts, fmt.Sprintf("\nNot available: %s. %s", id, reason))
			notAvailable = append(notAvailable, map[string]any{"identifier": id, "reason": reason})
		} else {
			unexplained = append(unexplained, id)
		}
	}
	if len(unexplained) > 0 {
		parts = append(parts, "\nNot found: "+strings.Join(unexplained, ", "))
	}

	activatedSkills := make([]any, 0, len(skillResults))
	for _, result := range skillResults {
		activatedSkills = append(activatedSkills, result.State)
	}
	state := map[string]any{
		"activatedSkills": activatedSkills,
		"activatedTools":  activatedTools,
		"alreadyActive":   alreadyActiveList,
		"notAvailable":    notAvailable,
		"notFound":        notFound,
	}
	return ToolOutput{Content: strings.Join(parts, "\n"), Output: state}, nil
}

const (
	activatorToolNameSeparator = "____"
	activatorMD5Prefix         = "MD5HASH_"
)

var activatorComponentPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func activatorHashSegment(segment string) string {
	sum := md5.Sum([]byte(segment))
	return activatorMD5Prefix + hex.EncodeToString(sum[:])[:12]
}

func activatorWireTypeSegment(toolType string) string {
	if toolType == "" || toolType == "builtin" || toolType == "default" {
		return ""
	}
	normalized := toolType
	if !activatorComponentPattern.MatchString(toolType) {
		normalized = activatorHashSegment(toolType)
	}
	return activatorToolNameSeparator + normalized
}

func activatorResolveIdentifier(requested string, manifests []ActivatorToolManifest) string {
	for _, manifest := range manifests {
		if manifest.Identifier == requested {
			return manifest.Identifier
		}
	}
	byAPIName := map[string][]string{}
	byWireName := map[string]string{}
	for _, manifest := range manifests {
		typeSegment := activatorWireTypeSegment(manifest.Type)
		for _, api := range manifest.APIDescriptions {
			byAPIName[api.Name] = append(byAPIName[api.Name], manifest.Identifier)
			baseVariants := []string{
				manifest.Identifier + activatorToolNameSeparator + api.Name,
				manifest.Identifier + activatorToolNameSeparator + activatorHashSegment(api.Name),
				activatorHashSegment(manifest.Identifier) + activatorToolNameSeparator + api.Name,
				activatorHashSegment(manifest.Identifier) + activatorToolNameSeparator + activatorHashSegment(api.Name),
			}
			for _, wireName := range baseVariants {
				spellings := []string{wireName}
				if typeSegment != "" {
					spellings = append(spellings, wireName+typeSegment)
				}
				for _, spelling := range spellings {
					if _, exists := byWireName[spelling]; !exists {
						byWireName[spelling] = manifest.Identifier
					}
				}
			}
		}
	}
	if match, ok := byWireName[requested]; ok {
		return match
	}
	if separatorIndex := strings.Index(requested, activatorToolNameSeparator); separatorIndex > 0 {
		prefix := requested[:separatorIndex]
		for _, manifest := range manifests {
			if manifest.Identifier == prefix {
				return prefix
			}
		}
	}
	if matches := byAPIName[requested]; len(matches) == 1 {
		return matches[0]
	}
	return ""
}

func activatorNeedsDiscoveryList(identifiers []string) bool {
	for _, id := range identifiers {
		separatorIndex := strings.Index(id, activatorToolNameSeparator)
		if separatorIndex <= 0 {
			return true
		}
		if strings.HasPrefix(id[:separatorIndex], activatorMD5Prefix) {
			return true
		}
	}
	return false
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
