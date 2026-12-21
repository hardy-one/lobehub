package app

import (
	"context"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// UpdateAgentOptions carries transport-only update hints from updateConfig.
type UpdateAgentOptions struct {
	// ParamsDeleteKeys mirrors JS `undefined` entries in the params patch:
	// listed top-level keys are removed; explicit null values stay stored.
	ParamsDeleteKeys []string
	// ReplaceWorkingDirDeviceIDs replaces listed workingDirByDevice entries
	// wholesale instead of deep-merging them.
	ReplaceWorkingDirDeviceIDs []string
}

var agentBuilderProtectedFields = []struct {
	name string
	set  func(store.AgentUpdate) bool
}{
	{"title", func(u store.AgentUpdate) bool { return u.Title.Set }},
	{"name", func(u store.AgentUpdate) bool { return u.Name.Set }},
	{"description", func(u store.AgentUpdate) bool { return u.Description.Set }},
	{"avatar", func(u store.AgentUpdate) bool { return u.Avatar.Set }},
	{"backgroundColor", func(u store.AgentUpdate) bool { return u.BackgroundColor.Set }},
	{"tags", func(u store.AgentUpdate) bool { return u.Tags.Set }},
	{"systemRole", func(u store.AgentUpdate) bool { return u.SystemRole.Set }},
}

func copyJSONMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	copied := make(map[string]any, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

// stripPlatformLockedFields mirrors AgentService.saveAgentConfig: a platform
// agent's identity, prompt and tools belong to its definition, so those fields
// are dropped from the patch instead of being written.
func stripPlatformLockedFields(update *store.AgentUpdate) {
	update.Title = store.Optional[*string]{}
	update.Description = store.Optional[*string]{}
	update.Avatar = store.Optional[*string]{}
	update.BackgroundColor = store.Optional[*string]{}
	update.Tags = store.Optional[[]string]{}
	update.Plugins = store.Optional[any]{}
	update.SystemRole = store.Optional[*string]{}
	update.OpeningMessage = store.Optional[*string]{}
	update.OpeningQuestions = store.Optional[[]string]{}
	update.EditorData = store.Optional[any]{}
}

// UpdateAgent patches mutable agent fields with the baseline updateConfig
// contract: JSON columns deep-merge, arrays replace, profile replaces wholesale,
// params shallow-merge with explicit deletion, and legacy chatConfig graphs
// migrate onto agencyConfig.
func (s *AgentService) UpdateAgent(
	ctx context.Context,
	actor Actor,
	agentID string,
	update store.AgentUpdate,
) (*store.AgentRecord, error) {
	return s.UpdateAgentConfig(ctx, actor, agentID, update, UpdateAgentOptions{})
}

// UpdateAgentConfig is UpdateAgent with the baseline updateConfig transport
// options.
func (s *AgentService) UpdateAgentConfig(
	ctx context.Context,
	actor Actor,
	agentID string,
	update store.AgentUpdate,
	opts UpdateAgentOptions,
) (*store.AgentRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	if update.Empty() && len(opts.ParamsDeleteKeys) == 0 {
		return nil, badRequest("at least one updatable field is required")
	}
	// updateConfig never writes the team pin column; UpdateAgentPinned owns it.
	update.Pinned = store.Optional[*bool]{}

	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:update"); err != nil {
		return nil, err
	}

	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetByID(ctx, agentID)
	if err != nil {
		if strings.TrimSpace(agentID) == "" {
			return nil, validationError(core.ValidateAgentID(agentID))
		}
		if isStoreNotFound(err) {
			return nil, notFound("agent not found")
		}
		return nil, mapStoreError("get agent", err)
	}
	if !core.CanEditAgent(access.role, normalized.UserID, current.UserID) {
		return nil, forbidden("only the agent creator or a workspace owner/admin can update this agent")
	}

	currentSlug := ""
	if current.Slug != nil {
		currentSlug = *current.Slug
	}

	// AgentBuilder's own row rejects protected fields outright instead of
	// silently trimming them, so the caller learns they targeted the wrong row.
	if currentSlug == "agent-builder" {
		fields := make([]string, 0, len(agentBuilderProtectedFields))
		for _, field := range agentBuilderProtectedFields {
			if field.set(update) {
				fields = append(fields, field.name)
			}
		}
		if len(fields) > 0 {
			return nil, forbidden(
				"The Agent Builder's own " + strings.Join(fields, ", ") +
					" cannot be changed, so nothing was updated. Target the agent being edited instead.",
			)
		}
	}

	if core.IsPlatformAgentSlug(currentSlug) {
		stripPlatformLockedFields(&update)
		if update.Empty() && len(opts.ParamsDeleteKeys) == 0 {
			return current, nil
		}
	}

	// A systemRole-only write must clear the rich prompt document, otherwise
	// the editor prefers the stale editorData over the new prompt.
	if update.SystemRole.Set && !update.EditorData.Set {
		update.EditorData = store.SetOptional[any](nil)
	}

	if err := validateAgentUpdate(update); err != nil {
		return nil, err
	}
	if update.AgencyConfig.Set && update.AgencyConfig.Value != nil {
		if _, ok := update.AgencyConfig.Value.(map[string]any); !ok {
			return nil, badRequest("agencyConfig must be a JSON object")
		}
	}

	rawPatchAgency, rawHasAgencyObject := mapFromOptional(update.AgencyConfig)
	rawPatchChat, rawHasChatObject := mapFromOptional(update.ChatConfig)

	// Deep merge the JSON columns, except profile (authored as a whole).
	jsonMerges := []struct {
		target  *store.Optional[any]
		current any
	}{
		{&update.Plugins, current.Plugins},
		{&update.ChatConfig, current.ChatConfig},
		{&update.FewShots, current.FewShots},
		{&update.TTS, current.TTS},
		{&update.EditorData, current.EditorData},
		{&update.AgencyConfig, current.AgencyConfig},
		{&update.Metadata, current.Metadata},
	}
	for _, item := range jsonMerges {
		if !item.target.Set {
			continue
		}
		if item.target.Value == nil {
			continue
		}
		item.target.Value = core.DeepMergeJSON(item.current, item.target.Value)
	}

	currentAgency, _ := current.AgencyConfig.(map[string]any)
	agencyTouched := update.AgencyConfig.Set
	chatTouched := update.ChatConfig.Set
	mergedAgency := update.AgencyConfig.Value
	mergedChat := update.ChatConfig.Value

	// Legacy graph migration: agencyConfig.graph is authoritative; a legacy
	// chatConfig.graph write is forwarded onto agencyConfig and removed from
	// chatConfig so the runtime fallback cannot resurrect an old snapshot.
	if rawHasAgencyObject {
		if graph, hasGraph := rawPatchAgency["graph"]; hasGraph {
			agencyMap, _ := mergedAgency.(map[string]any)
			if agencyMap == nil {
				agencyMap = map[string]any{}
			}
			agencyMap["graph"] = graph
			mergedAgency = agencyMap
			if chatMap, ok := mergedChat.(map[string]any); ok {
				if _, exists := chatMap["graph"]; exists {
					delete(chatMap, "graph")
					chatTouched = true
				}
				if _, exists := chatMap["enableGraphMode"]; exists {
					delete(chatMap, "enableGraphMode")
					chatTouched = true
				}
				mergedChat = chatMap
			} else if currentChat, ok := current.ChatConfig.(map[string]any); ok && !update.ChatConfig.Set {
				if _, hasLegacy := currentChat["graph"]; hasLegacy {
					cleaned := copyJSONMap(currentChat)
					delete(cleaned, "graph")
					delete(cleaned, "enableGraphMode")
					mergedChat = cleaned
					chatTouched = true
				}
			}
		}
	} else if rawHasChatObject {
		if graph, hasGraph := rawPatchChat["graph"]; hasGraph {
			agencyMap, _ := mergedAgency.(map[string]any)
			if agencyMap == nil {
				agencyMap = map[string]any{}
			}
			agencyMap["graph"] = graph
			if enable, hasEnable := rawPatchChat["enableGraphMode"]; hasEnable {
				agencyMap["enableGraphMode"] = enable
			}
			mergedAgency = agencyMap
			agencyTouched = true
			if chatMap, ok := mergedChat.(map[string]any); ok {
				delete(chatMap, "graph")
				delete(chatMap, "enableGraphMode")
				mergedChat = chatMap
				chatTouched = true
			}
		}
	}

	if agencyTouched {
		if agencyMap, ok := mergedAgency.(map[string]any); ok {
			mergedAgency = core.SanitizeAgentAPIConfig(agencyMap)
		}
	}

	// The inbox is the product's cloud default and must never carry a
	// heterogeneous provider or a legacy heterogeneous model id.
	if currentSlug == core.InboxAgentSlug {
		if agencyMap, ok := mergedAgency.(map[string]any); ok {
			if _, exists := agencyMap["heterogeneousProvider"]; exists {
				cleaned := copyJSONMap(agencyMap)
				delete(cleaned, "heterogeneousProvider")
				mergedAgency = core.SanitizeAgentAPIConfig(cleaned)
				agencyTouched = true
			}
		} else if !agencyTouched && currentAgency != nil {
			if _, exists := currentAgency["heterogeneousProvider"]; exists {
				cleaned := copyJSONMap(currentAgency)
				delete(cleaned, "heterogeneousProvider")
				mergedAgency = core.SanitizeAgentAPIConfig(cleaned)
				agencyTouched = true
			}
		}
		if update.Model.Set {
			if update.Model.Value != nil && core.IsHeterogeneousAgentModelID(*update.Model.Value) {
				update.Model = store.SetOptional[*string](nil)
			}
		} else if current.Model != nil && core.IsHeterogeneousAgentModelID(*current.Model) {
			update.Model = store.SetOptional[*string](nil)
		}
	}

	// Opt-in replacement for workingDirByDevice entries: the caller marked the
	// devices it actually edited, so their incoming value replaces the stored
	// object instead of retaining stale Git metadata.
	if len(opts.ReplaceWorkingDirDeviceIDs) > 0 && rawHasAgencyObject {
		if incoming, ok := rawPatchAgency["workingDirByDevice"].(map[string]any); ok {
			if agencyMap, ok := mergedAgency.(map[string]any); ok {
				if target, ok := agencyMap["workingDirByDevice"].(map[string]any); ok {
					for _, deviceID := range opts.ReplaceWorkingDirDeviceIDs {
						if value, exists := incoming[deviceID]; exists {
							target[deviceID] = value
						}
					}
					agencyMap["workingDirByDevice"] = target
					mergedAgency = core.SanitizeAgentAPIConfig(agencyMap)
				}
			}
		}
	}

	if agencyTouched {
		update.AgencyConfig = store.SetOptional[any](mergedAgency)
	}
	if chatTouched {
		update.ChatConfig = store.SetOptional[any](mergedChat)
	}

	// Params: shallow update, null disables a flag, params_delete_keys removes
	// entries (the protobuf representation of JS undefined).
	if update.Params.Set || len(opts.ParamsDeleteKeys) > 0 {
		mergedParams := map[string]any{}
		if existing, ok := current.Params.(map[string]any); ok {
			for key, value := range existing {
				mergedParams[key] = value
			}
		}
		if update.Params.Set {
			if update.Params.Value != nil {
				incoming, ok := update.Params.Value.(map[string]any)
				if !ok {
					return nil, badRequest("params must be a JSON object")
				}
				for key, value := range incoming {
					mergedParams[key] = value
				}
			}
		}
		for _, key := range opts.ParamsDeleteKeys {
			delete(mergedParams, key)
		}
		update.Params = store.SetOptional[any](mergedParams)
	}

	if update.Empty() {
		return current, nil
	}
	rec, err := agentStore.Update(ctx, agentID, update)
	if err != nil {
		if isStoreNotFound(err) {
			return nil, notFound("agent not found")
		}
		return nil, mapStoreError("update agent", err)
	}
	return rec, nil
}

func mapFromOptional(opt store.Optional[any]) (map[string]any, bool) {
	if !opt.Set || opt.Value == nil {
		return nil, false
	}
	value, ok := opt.Value.(map[string]any)
	return value, ok
}

func isStoreNotFound(err error) bool {
	return errors.Is(err, store.ErrNotFound)
}
