package wiring

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func memoryBaseInput(
	title, summary, details, category, memoryType string,
	tags []string,
	layer string,
) store.CreateUserMemoryInput {
	return store.CreateUserMemoryInput{
		MemoryCategory: memoryStringPtr(category),
		MemoryLayer:    memoryStringPtr(layer),
		MemoryType:     memoryStringPtr(memoryType),
		Title:          memoryStringPtr(title),
		Summary:        memoryStringPtr(summary),
		Details:        memoryStringPtr(details),
		Tags:           tags,
	}
}

func memoryRequiredText(action string, fields ...string) error {
	for _, field := range fields {
		if strings.TrimSpace(field) == "" {
			return fmt.Errorf("%w: %s input is incomplete", tools.ErrInvalidInput, action)
		}
	}
	return nil
}

// AddContextMemory persists one context memory and its child row.
func (a *MemoryAdapter) AddContextMemory(
	ctx context.Context,
	scope tools.Scope,
	input tools.MemoryContextInput,
) (tools.MemoryCreateResult, error) {
	if err := a.ready(); err != nil {
		return tools.MemoryCreateResult{}, err
	}
	memoryStore, err := a.storeFor(scope)
	if err != nil {
		return tools.MemoryCreateResult{}, err
	}
	if err := memoryRequiredText(
		"addContextMemory",
		input.Title,
		input.Summary,
		input.Details,
		input.MemoryCategory,
		input.MemoryType,
	); err != nil {
		return tools.MemoryCreateResult{}, err
	}
	base := memoryBaseInput(
		input.Title,
		input.Summary,
		input.Details,
		input.MemoryCategory,
		input.MemoryType,
		input.Tags,
		core.UserMemoryLayerContext,
	)
	if len(input.SourceIDs) > 0 {
		base.Metadata = map[string]any{"sourceIds": memoryArrayAny(input.SourceIDs)}
	}
	detailTags := memoryUnionStrings(input.Tags, input.WithContext.Labels)
	contextInput := store.CreateUserMemoryContextInput{
		Base:               base,
		AssociatedObjects:  input.WithContext.AssociatedObjects,
		AssociatedSubjects: input.WithContext.AssociatedSubjects,
		Title:              memoryStringPtr(input.WithContext.Title),
		Description:        memoryStringPtr(input.WithContext.Description),
		Type:               memoryStringPtr(input.WithContext.Type),
		CurrentStatus:      memoryStringPtr(input.WithContext.CurrentStatus),
		ScoreImpact:        &input.WithContext.ScoreImpact,
		ScoreUrgency:       &input.WithContext.ScoreUrgency,
		Tags:               detailTags,
	}
	memory, contextRecord, createErr := memoryStore.CreateContextMemory(ctx, contextInput)
	if createErr != nil {
		return tools.MemoryCreateResult{}, mapKnowledgeToolError(createErr)
	}
	if memory == nil || contextRecord == nil {
		return tools.MemoryCreateResult{}, fmt.Errorf("memory context create returned no row")
	}
	return tools.MemoryCreateResult{MemoryID: memory.ID, ChildID: contextRecord.ID}, nil
}

// AddActivityMemory persists one activity memory and its child row.
func (a *MemoryAdapter) AddActivityMemory(
	ctx context.Context,
	scope tools.Scope,
	input tools.MemoryActivityInput,
) (tools.MemoryCreateResult, error) {
	if err := a.ready(); err != nil {
		return tools.MemoryCreateResult{}, err
	}
	memoryStore, err := a.storeFor(scope)
	if err != nil {
		return tools.MemoryCreateResult{}, err
	}
	if err := memoryRequiredText(
		"addActivityMemory",
		input.Title,
		input.Summary,
		input.Details,
		input.MemoryCategory,
	); err != nil {
		return tools.MemoryCreateResult{}, err
	}
	if input.MemoryType != core.UserMemoryLayerActivity {
		return tools.MemoryCreateResult{}, tools.ErrInvalidInput
	}
	startsAt, err := parseMemoryDate(input.WithActivity.StartsAt)
	if err != nil {
		return tools.MemoryCreateResult{}, err
	}
	endsAt, err := parseMemoryDate(input.WithActivity.EndsAt)
	if err != nil {
		return tools.MemoryCreateResult{}, err
	}
	base := memoryBaseInput(
		input.Title,
		input.Summary,
		input.Details,
		input.MemoryCategory,
		input.MemoryType,
		input.Tags,
		core.UserMemoryLayerActivity,
	)
	activityTags := input.WithActivity.Tags
	if len(activityTags) == 0 {
		activityTags = input.Tags
	}
	activityInput := store.CreateUserMemoryActivityInput{
		Base:                base,
		AssociatedLocations: input.WithActivity.AssociatedLocations,
		AssociatedObjects:   input.WithActivity.AssociatedObjects,
		AssociatedSubjects:  input.WithActivity.AssociatedSubjects,
		Type:                input.WithActivity.Type,
		Status:              input.WithActivity.Status,
		Timezone:            memoryStringPtr(input.WithActivity.Timezone),
		StartsAt:            startsAt,
		EndsAt:              endsAt,
		Notes:               memoryStringPtr(input.WithActivity.Notes),
		Narrative:           memoryStringPtr(input.WithActivity.Narrative),
		Feedback:            memoryStringPtr(input.WithActivity.Feedback),
		Metadata:            input.WithActivity.Metadata,
		Tags:                activityTags,
	}
	memory, activity, createErr := memoryStore.CreateActivityMemory(ctx, activityInput)
	if createErr != nil {
		return tools.MemoryCreateResult{}, mapKnowledgeToolError(createErr)
	}
	if memory == nil || activity == nil {
		return tools.MemoryCreateResult{}, fmt.Errorf("memory activity create returned no row")
	}
	return tools.MemoryCreateResult{MemoryID: memory.ID, ChildID: activity.ID}, nil
}

// AddIdentityMemory persists one identity memory and its child row.
func (a *MemoryAdapter) AddIdentityMemory(
	ctx context.Context,
	scope tools.Scope,
	input tools.MemoryIdentityInput,
) (tools.MemoryCreateResult, error) {
	if err := a.ready(); err != nil {
		return tools.MemoryCreateResult{}, err
	}
	memoryStore, err := a.storeFor(scope)
	if err != nil {
		return tools.MemoryCreateResult{}, err
	}
	if err := memoryRequiredText(
		"addIdentityMemory",
		input.Title,
		input.Summary,
		input.Details,
		input.MemoryCategory,
		input.MemoryType,
	); err != nil {
		return tools.MemoryCreateResult{}, err
	}
	episodicDate, err := parseMemoryDate(input.WithIdentity.EpisodicDate)
	if err != nil {
		return tools.MemoryCreateResult{}, err
	}
	metadata := map[string]any{}
	if input.WithIdentity.ScoreConfidence != 0 {
		metadata["scoreConfidence"] = input.WithIdentity.ScoreConfidence
	}
	if input.WithIdentity.SourceEvidence != "" {
		metadata["sourceEvidence"] = input.WithIdentity.SourceEvidence
	}
	if len(metadata) == 0 {
		metadata = nil
	}
	base := memoryBaseInput(
		input.Title,
		input.Summary,
		input.Details,
		input.MemoryCategory,
		input.MemoryType,
		input.Tags,
		core.UserMemoryLayerIdentity,
	)
	base.Metadata = metadata
	identityTags := input.WithIdentity.ExtractedLabels
	if len(identityTags) == 0 {
		identityTags = input.Tags
	}
	identityInput := store.CreateUserMemoryIdentityInput{
		Base:         base,
		Description:  memoryStringPtr(input.WithIdentity.Description),
		EpisodicDate: episodicDate,
		Relationship: memoryStringPtr(input.WithIdentity.Relationship),
		Role:         memoryStringPtr(input.WithIdentity.Role),
		Type:         memoryStringPtr(input.WithIdentity.Type),
		Metadata:     metadata,
		Tags:         identityTags,
	}
	identityID, memoryID, createErr := memoryStore.CreateIdentityMemory(ctx, identityInput)
	if createErr != nil {
		return tools.MemoryCreateResult{}, mapKnowledgeToolError(createErr)
	}
	if identityID == "" || memoryID == "" {
		return tools.MemoryCreateResult{}, fmt.Errorf("memory identity create returned no row")
	}
	return tools.MemoryCreateResult{MemoryID: memoryID, ChildID: identityID}, nil
}

// AddPreferenceMemory persists one preference memory and its child row.
func (a *MemoryAdapter) AddPreferenceMemory(
	ctx context.Context,
	scope tools.Scope,
	input tools.MemoryPreferenceInput,
) (tools.MemoryCreateResult, error) {
	if err := a.ready(); err != nil {
		return tools.MemoryCreateResult{}, err
	}
	memoryStore, err := a.storeFor(scope)
	if err != nil {
		return tools.MemoryCreateResult{}, err
	}
	if err := memoryRequiredText(
		"addPreferenceMemory",
		input.Title,
		input.Summary,
		input.Details,
		input.MemoryCategory,
		input.MemoryType,
	); err != nil {
		return tools.MemoryCreateResult{}, err
	}
	base := memoryBaseInput(
		input.Title,
		input.Summary,
		input.Details,
		input.MemoryCategory,
		input.MemoryType,
		input.Tags,
		core.UserMemoryLayerPreference,
	)
	metadata := map[string]any{
		"appContext":      input.WithPreference.AppContext,
		"extractedScopes": memoryArrayAny(input.WithPreference.ExtractedScopes),
		"originContext":   input.WithPreference.OriginContext,
	}
	var suggestions *string
	if len(input.WithPreference.Suggestions) > 0 {
		joined := strings.Join(input.WithPreference.Suggestions, "\n")
		suggestions = &joined
	}
	preferenceInput := store.CreateUserMemoryPreferenceInput{
		Base:                 base,
		ConclusionDirectives: memoryStringPtr(input.WithPreference.ConclusionDirectives),
		Type:                 memoryStringPtr(input.MemoryType),
		Suggestions:          suggestions,
		ScorePriority:        &input.WithPreference.ScorePriority,
		Metadata:             metadata,
		Tags:                 input.Tags,
	}
	memory, preference, createErr := memoryStore.CreatePreferenceMemory(ctx, preferenceInput)
	if createErr != nil {
		return tools.MemoryCreateResult{}, mapKnowledgeToolError(createErr)
	}
	if memory == nil || preference == nil {
		return tools.MemoryCreateResult{}, fmt.Errorf("memory preference create returned no row")
	}
	return tools.MemoryCreateResult{MemoryID: memory.ID, ChildID: preference.ID}, nil
}

func parseMemoryDate(value string) (*time.Time, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return &parsed, nil
		}
	}
	return nil, fmt.Errorf("%w: invalid date %q", tools.ErrInvalidInput, value)
}

func memorySetString(
	value any,
	field string,
) (store.Optional[*string], error) {
	if value == nil {
		return store.ClearOptional[*string](), nil
	}
	text, ok := value.(string)
	if !ok {
		return store.Optional[*string]{}, fmt.Errorf("%w: %s must be a string or null", tools.ErrInvalidInput, field)
	}
	return store.SetOptional(memoryStringPtr(text)), nil
}

func memorySetStringSlice(value any, field string) (store.Optional[[]string], error) {
	if value == nil {
		return store.ClearOptional[[]string](), nil
	}
	switch typed := value.(type) {
	case []string:
		return store.SetOptional(append([]string(nil), typed...)), nil
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return store.Optional[[]string]{}, fmt.Errorf("%w: %s must contain strings", tools.ErrInvalidInput, field)
			}
			out = append(out, text)
		}
		return store.SetOptional(out), nil
	default:
		return store.Optional[[]string]{}, fmt.Errorf("%w: %s must be an array or null", tools.ErrInvalidInput, field)
	}
}

func memorySetNumber(value any, field string) (*float64, error) {
	if value == nil {
		return nil, nil
	}
	switch typed := value.(type) {
	case float64:
		return &typed, nil
	case float32:
		v := float64(typed)
		return &v, nil
	case int:
		v := float64(typed)
		return &v, nil
	case int64:
		v := float64(typed)
		return &v, nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return nil, fmt.Errorf("%w: %s must be a number or null", tools.ErrInvalidInput, field)
		}
		return &parsed, nil
	default:
		return nil, fmt.Errorf("%w: %s must be a number or null", tools.ErrInvalidInput, field)
	}
}

func memorySetTime(value any, field string) (store.Optional[*time.Time], error) {
	if value == nil {
		return store.ClearOptional[*time.Time](), nil
	}
	parsed, err := parseMemoryAnyTime(value)
	if err != nil {
		return store.Optional[*time.Time]{}, fmt.Errorf("%w: %s must be a date or null", tools.ErrInvalidInput, field)
	}
	return store.SetOptional(parsed), nil
}

func memorySetMap(value any) (map[string]any, bool, error) {
	if value == nil {
		return nil, false, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("%w: withIdentity must be an object", tools.ErrInvalidInput)
	}
	return object, true, nil
}

func memoryCloneMap(source map[string]any) map[string]any {
	if source == nil {
		return map[string]any{}
	}
	copied := make(map[string]any, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

// UpdateIdentityMemory patches one visible identity memory.
func (a *MemoryAdapter) UpdateIdentityMemory(
	ctx context.Context,
	scope tools.Scope,
	input tools.MemoryUpdateIdentityInput,
) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	memoryStore, err := a.storeFor(scope)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" || (input.MergeStrategy != "merge" && input.MergeStrategy != "replace") ||
		input.Set == nil {
		return "", tools.ErrInvalidInput
	}
	detail, findErr := memoryStore.FindMemoryDetail(ctx, core.UserMemoryLayerIdentity, id)
	if findErr != nil {
		return "", mapKnowledgeToolError(findErr)
	}
	if detail == nil || detail.Identity == nil || detail.Memory == nil {
		return "", tools.ErrNotFound
	}

	var (
		basePatch     store.UserMemoryUpdate
		identityPatch store.UserMemoryIdentityUpdate
		baseSet       bool
		identitySet   bool
	)
	for _, key := range []string{"title", "summary", "details", "memoryCategory", "memoryType"} {
		if raw, ok := input.Set[key]; ok {
			switch key {
			case "title":
				value, err := memorySetString(raw, key)
				if err != nil {
					return "", err
				}
				basePatch.Title = value
			case "summary":
				value, err := memorySetString(raw, key)
				if err != nil {
					return "", err
				}
				basePatch.Summary = value
			case "details":
				value, err := memorySetString(raw, key)
				if err != nil {
					return "", err
				}
				basePatch.Details = value
			case "memoryCategory":
				value, err := memorySetString(raw, key)
				if err != nil {
					return "", err
				}
				basePatch.MemoryCategory = value
			case "memoryType":
				value, err := memorySetString(raw, key)
				if err != nil {
					return "", err
				}
				basePatch.MemoryType = value
			}
			baseSet = true
		}
	}
	if raw, ok := input.Set["tags"]; ok {
		tags, err := memorySetStringSlice(raw, "tags")
		if err != nil {
			return "", err
		}
		basePatch.Tags = tags
		identityPatch.Tags = tags
		baseSet = true
		identitySet = true
	}

	withIdentity, hasWithIdentity, err := memorySetMap(input.Set["withIdentity"])
	if err != nil {
		return "", err
	}
	if hasWithIdentity {
		metadata := memoryCloneMap(detail.Identity.Metadata)
		metadataChanged := false
		if raw, ok := withIdentity["description"]; ok {
			value, err := memorySetString(raw, "withIdentity.description")
			if err != nil {
				return "", err
			}
			identityPatch.Description = value
			identitySet = true
		}
		if raw, ok := withIdentity["role"]; ok {
			value, err := memorySetString(raw, "withIdentity.role")
			if err != nil {
				return "", err
			}
			identityPatch.Role = value
			identitySet = true
		}
		if raw, ok := withIdentity["relationship"]; ok {
			value, err := memorySetString(raw, "withIdentity.relationship")
			if err != nil {
				return "", err
			}
			identityPatch.Relationship = value
			identitySet = true
		}
		if raw, ok := withIdentity["type"]; ok {
			value, err := memorySetString(raw, "withIdentity.type")
			if err != nil {
				return "", err
			}
			identityPatch.Type = value
			identitySet = true
		}
		if raw, ok := withIdentity["episodicDate"]; ok {
			value, err := memorySetTime(raw, "withIdentity.episodicDate")
			if err != nil {
				return "", err
			}
			identityPatch.EpisodicDate = value
			identitySet = true
		}
		if raw, ok := withIdentity["extractedLabels"]; ok {
			tags, err := memorySetStringSlice(raw, "withIdentity.extractedLabels")
			if err != nil {
				return "", err
			}
			if _, baseTagsSet := input.Set["tags"]; !baseTagsSet {
				identityPatch.Tags = tags
				identitySet = true
			}
		}
		if raw, ok := withIdentity["scoreConfidence"]; ok {
			number, err := memorySetNumber(raw, "withIdentity.scoreConfidence")
			if err != nil {
				return "", err
			}
			if number == nil {
				delete(metadata, "scoreConfidence")
			} else {
				metadata["scoreConfidence"] = *number
			}
			metadataChanged = true
		}
		if raw, ok := withIdentity["sourceEvidence"]; ok {
			if raw == nil {
				delete(metadata, "sourceEvidence")
			} else {
				text, ok := raw.(string)
				if !ok {
					return "", fmt.Errorf("%w: withIdentity.sourceEvidence must be a string or null", tools.ErrInvalidInput)
				}
				metadata["sourceEvidence"] = text
			}
			metadataChanged = true
		}
		if metadataChanged {
			identityPatch.Metadata = store.SetOptional(metadata)
			identitySet = true
		}
	}

	if baseSet {
		if _, updateErr := memoryStore.UpdateMemory(ctx, detail.Memory.ID, basePatch); updateErr != nil {
			return "", mapKnowledgeToolError(updateErr)
		}
	}
	if identitySet {
		updated, updateErr := memoryStore.UpdateIdentity(ctx, id, identityPatch)
		if updateErr != nil {
			return "", mapKnowledgeToolError(updateErr)
		}
		if !updated {
			return "", tools.ErrNotFound
		}
	}
	return id, nil
}

// RemoveIdentityMemory deletes the parent memory behind one visible identity.
func (a *MemoryAdapter) RemoveIdentityMemory(
	ctx context.Context,
	scope tools.Scope,
	id, reason string,
) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	memoryStore, err := a.storeFor(scope)
	if err != nil {
		return "", err
	}
	id = strings.TrimSpace(id)
	if id == "" || strings.TrimSpace(reason) == "" {
		return "", tools.ErrInvalidInput
	}
	deleted, deleteErr := memoryStore.DeleteIdentity(ctx, id)
	if deleteErr != nil {
		return "", mapKnowledgeToolError(deleteErr)
	}
	if !deleted {
		return "", tools.ErrNotFound
	}
	return id, nil
}
