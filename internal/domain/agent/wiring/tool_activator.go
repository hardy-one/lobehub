package wiring

import (
	"context"
	"database/sql"
	"strings"
	"sync"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const activatedToolIDsMetadataKey = "activatedToolIds"

// ActivatorAdapter implements tools.ActivatorPort. Tool manifests come from
// the composed builtin tool set; per-run activation state is persisted in the
// operation's metadata on agent_operations.
type ActivatorAdapter struct {
	db        *sql.DB
	mu        sync.RWMutex
	manifests []tools.ActivatorToolManifest
	aliases   map[string]string
}

var _ tools.ActivatorPort = (*ActivatorAdapter)(nil)

// NewActivatorAdapter builds the real activator tool port over db.
func NewActivatorAdapter(db *sql.DB, manifests ...[]tools.Manifest) *ActivatorAdapter {
	adapter := &ActivatorAdapter{db: db}
	for _, set := range manifests {
		adapter.SetManifests(set)
	}
	return adapter
}

// SetManifests replaces the discoverable tool catalog.
func (a *ActivatorAdapter) SetManifests(manifests []tools.Manifest) {
	converted := make([]tools.ActivatorToolManifest, 0, len(manifests))
	aliases := make(map[string]string)
	for _, manifest := range manifests {
		for _, alias := range manifest.Aliases {
			trimmed := strings.TrimSpace(alias)
			if trimmed != "" {
				aliases[trimmed] = manifest.Identifier
			}
		}
		apis := make([]tools.ActivatorAPIDescription, 0, len(manifest.Actions))
		for _, action := range manifest.Actions {
			apis = append(apis, tools.ActivatorAPIDescription{
				Name:        action.Name,
				Description: action.Description,
			})
		}
		converted = append(converted, tools.ActivatorToolManifest{
			Identifier:      manifest.Identifier,
			Name:            manifest.Name,
			Avatar:          manifest.Avatar,
			Type:            manifest.Type,
			SystemRole:      manifest.SystemRole,
			APIDescriptions: apis,
		})
	}
	a.mu.Lock()
	a.manifests = converted
	a.aliases = aliases
	a.mu.Unlock()
}

func (a *ActivatorAdapter) snapshot() []tools.ActivatorToolManifest {
	a.mu.RLock()
	defer a.mu.RUnlock()
	copied := make([]tools.ActivatorToolManifest, len(a.manifests))
	copy(copied, a.manifests)
	return copied
}

func (a *ActivatorAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

func activatorMetadataIDs(metadata map[string]any) []string {
	raw, ok := metadata[activatedToolIDsMetadataKey]
	if !ok {
		return nil
	}
	items := mapAnySlice(raw)
	out := make([]string, 0, len(items))
	seen := map[string]struct{}{}
	for _, item := range items {
		value, ok := item.(string)
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

// ActivatedToolIDs returns the tool ids already activated in the current run.
func (a *ActivatorAdapter) ActivatedToolIDs(
	ctx context.Context,
	scope tools.Scope,
) ([]string, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	operation, err := loadOperation(ctx, a.db, scope, scope.OperationID)
	if err != nil {
		return nil, err
	}
	return activatorMetadataIDs(operation.Metadata), nil
}

// ToolManifests resolves the requested identifiers (or aliases) to manifests.
func (a *ActivatorAdapter) ToolManifests(
	ctx context.Context,
	scope tools.Scope,
	identifiers []string,
) ([]tools.ActivatorToolManifest, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return nil, err
	}
	if err := requireActiveWorkspaceMember(ctx, a.db, workspaceID, userID); err != nil {
		return nil, err
	}
	if len(identifiers) == 0 {
		return []tools.ActivatorToolManifest{}, nil
	}
	requested := make(map[string]struct{}, len(identifiers))
	for _, id := range identifiers {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			requested[trimmed] = struct{}{}
		}
	}
	a.mu.RLock()
	aliases := make(map[string]string, len(a.aliases))
	for alias, identifier := range a.aliases {
		aliases[alias] = identifier
	}
	a.mu.RUnlock()
	for alias, identifier := range aliases {
		if _, ok := requested[alias]; ok {
			requested[identifier] = struct{}{}
		}
	}
	manifests := a.snapshot()
	out := make([]tools.ActivatorToolManifest, 0)
	for _, manifest := range manifests {
		if _, ok := requested[manifest.Identifier]; ok {
			out = append(out, manifest)
		}
	}
	return out, nil
}

// ListToolManifests returns the full discoverable tool catalog.
func (a *ActivatorAdapter) ListToolManifests(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.ActivatorToolManifest, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return nil, err
	}
	if err := requireActiveWorkspaceMember(ctx, a.db, workspaceID, userID); err != nil {
		return nil, err
	}
	return a.snapshot(), nil
}

// MarkActivated persists the newly activated tool ids on the operation.
func (a *ActivatorAdapter) MarkActivated(
	ctx context.Context,
	scope tools.Scope,
	identifiers []string,
) error {
	if err := a.ready(); err != nil {
		return err
	}
	cleaned := make([]string, 0, len(identifiers))
	for _, id := range identifiers {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		return tools.ErrInvalidInput
	}
	_, err := updateOperationMetadata(ctx, a.db, scope, scope.OperationID, func(metadata map[string]any) error {
		existing := activatorMetadataIDs(metadata)
		seen := make(map[string]struct{}, len(existing)+len(cleaned))
		for _, id := range existing {
			seen[id] = struct{}{}
		}
		for _, id := range cleaned {
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			existing = append(existing, id)
		}
		items := make([]any, 0, len(existing))
		for _, id := range existing {
			items = append(items, id)
		}
		metadata[activatedToolIDsMetadataKey] = items
		return nil
	})
	if err != nil {
		return err
	}
	return nil
}

// ExplainNotFound returns no runtime-specific explanation; execution plans
// and device picker locks live in the deferred AgentRuntime layer.
func (a *ActivatorAdapter) ExplainNotFound(
	ctx context.Context,
	scope tools.Scope,
	identifier string,
) (string, bool) {
	return "", false
}

// ActivateSkill is the skill fallback boundary. Skill activation depends on the
// skills runtime and agent documents and is deferred; probes fail closed.
func (a *ActivatorAdapter) ActivateSkill(
	ctx context.Context,
	scope tools.Scope,
	name string,
) (tools.ActivatorSkillResult, error) {
	return tools.ActivatorSkillResult{Success: false}, nil
}
