package api

import (
	"context"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// CreateIdentity creates a baseline identity memory pair.
func (h *UserMemoryHandler) CreateIdentity(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateIdentityRequest],
) (*connect.Response[knowledgev1.CreateIdentityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	base, err := baseMemoryInputFromProto(msg.Base)
	if err != nil {
		return nil, err
	}
	episodicDate, err := timeFromProto(msg.EpisodicDate)
	if err != nil {
		return nil, err
	}
	identityID, memoryID, err := h.service(actor).CreateIdentity(ctx, store.CreateUserMemoryIdentityInput{
		Base:         base,
		Description:  cloneString(msg.Description),
		EpisodicDate: episodicDate,
		Relationship: cloneString(msg.Relationship),
		Role:         cloneString(msg.Role),
		Type:         cloneString(msg.Type),
		Metadata:     structToMap(msg.Labels),
		Tags:         copyStrings(msg.GetExtractedLabels()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.CreateIdentityResponse{
		IdentityId: identityID,
		MemoryId:   memoryID,
	}), nil
}

// CreateContextMemory creates a context memory pair.
func (h *UserMemoryHandler) CreateContextMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateContextMemoryRequest],
) (*connect.Response[knowledgev1.CreateContextMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	base, err := baseMemoryInputFromProto(msg.Base)
	if err != nil {
		return nil, err
	}
	contextInput, err := contextInputFromProto(msg.Context)
	if err != nil {
		return nil, err
	}
	contextInput.Base = base
	memory, contextRecord, err := h.service(actor).CreateContextMemory(ctx, contextInput)
	if err != nil {
		return nil, mapAppError(err)
	}
	memoryMessage, err := userMemoryToProto(memory)
	if err != nil {
		return nil, internalError()
	}
	contextMessage, err := userMemoryContextToProto(contextRecord)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreateContextMemoryResponse{
		Memory:  memoryMessage,
		Context: contextMessage,
	}), nil
}

// CreateActivityMemory creates an activity memory pair.
func (h *UserMemoryHandler) CreateActivityMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateActivityMemoryRequest],
) (*connect.Response[knowledgev1.CreateActivityMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	base, err := baseMemoryInputFromProto(msg.Base)
	if err != nil {
		return nil, err
	}
	activityInput, err := activityInputFromProto(msg.Activity)
	if err != nil {
		return nil, err
	}
	activityInput.Base = base
	memory, activity, err := h.service(actor).CreateActivityMemory(ctx, activityInput)
	if err != nil {
		return nil, mapAppError(err)
	}
	memoryMessage, err := userMemoryToProto(memory)
	if err != nil {
		return nil, internalError()
	}
	activityMessage, err := userMemoryActivityToProto(activity)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreateActivityMemoryResponse{
		Memory:   memoryMessage,
		Activity: activityMessage,
	}), nil
}

// CreatePreferenceMemory creates a preference memory pair.
func (h *UserMemoryHandler) CreatePreferenceMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreatePreferenceMemoryRequest],
) (*connect.Response[knowledgev1.CreatePreferenceMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	base, err := baseMemoryInputFromProto(msg.Base)
	if err != nil {
		return nil, err
	}
	preferenceInput, err := preferenceInputFromProto(msg.Preference)
	if err != nil {
		return nil, err
	}
	preferenceInput.Base = base
	memory, preference, err := h.service(actor).CreatePreferenceMemory(ctx, preferenceInput)
	if err != nil {
		return nil, mapAppError(err)
	}
	memoryMessage, err := userMemoryToProto(memory)
	if err != nil {
		return nil, internalError()
	}
	preferenceMessage, err := userMemoryPreferenceToProto(preference)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreatePreferenceMemoryResponse{
		Memory:     memoryMessage,
		Preference: preferenceMessage,
	}), nil
}

// CreateExperienceMemory creates a legacy experience memory pair.
func (h *UserMemoryHandler) CreateExperienceMemory(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateExperienceMemoryRequest],
) (*connect.Response[knowledgev1.CreateExperienceMemoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	base, err := baseMemoryInputFromProto(msg.Base)
	if err != nil {
		return nil, err
	}
	experienceInput, err := experienceInputFromProto(msg.Experience)
	if err != nil {
		return nil, err
	}
	experienceInput.Base = base
	memory, experience, err := h.service(actor).CreateExperienceMemory(ctx, experienceInput)
	if err != nil {
		return nil, mapAppError(err)
	}
	memoryMessage, err := userMemoryToProto(memory)
	if err != nil {
		return nil, internalError()
	}
	experienceMessage, err := userMemoryExperienceToProto(experience)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreateExperienceMemoryResponse{
		Memory:     memoryMessage,
		Experience: experienceMessage,
	}), nil
}

// GetMemoryDetail returns one child detail and its parent memory.
func (h *UserMemoryHandler) GetMemoryDetail(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetMemoryDetailRequest],
) (*connect.Response[knowledgev1.GetMemoryDetailResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	layer, err := userMemoryLayerFromProto(msg.GetLayer())
	if err != nil {
		return nil, err
	}
	detail, err := h.service(actor).GetMemoryDetail(ctx, msg.GetId(), layer)
	if err != nil {
		return nil, mapAppError(err)
	}
	message, err := userMemoryDetailToProto(detail)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetMemoryDetailResponse{Detail: message}), nil
}

// GetActivities returns recent visible activities.
func (h *UserMemoryHandler) GetActivities(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetActivitiesRequest],
) (*connect.Response[knowledgev1.GetActivitiesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	records, err := h.service(actor).GetActivities(ctx, int(msg.GetLimit()))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.UserMemoryActivity, 0, len(records))
	for i := range records {
		mapped, mapErr := userMemoryActivityToProto(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&knowledgev1.GetActivitiesResponse{Items: items}), nil
}

// GetContexts returns recent visible contexts.
func (h *UserMemoryHandler) GetContexts(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetContextsRequest],
) (*connect.Response[knowledgev1.GetContextsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	records, err := h.service(actor).GetContexts(ctx, int(msg.GetLimit()))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.UserMemoryContext, 0, len(records))
	for i := range records {
		mapped, mapErr := userMemoryContextToProto(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&knowledgev1.GetContextsResponse{Items: items}), nil
}

// GetIdentities returns visible identities in caller scope.
func (h *UserMemoryHandler) GetIdentities(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetIdentitiesRequest],
) (*connect.Response[knowledgev1.GetIdentitiesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	records, err := h.service(actor).GetIdentities(ctx, int(msg.GetLimit()))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.UserMemoryIdentity, 0, len(records))
	for i := range records {
		mapped, mapErr := userMemoryIdentityToProto(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&knowledgev1.GetIdentitiesResponse{Items: items}), nil
}

// GetPreferences returns recent visible preferences.
func (h *UserMemoryHandler) GetPreferences(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetPreferencesRequest],
) (*connect.Response[knowledgev1.GetPreferencesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	records, err := h.service(actor).GetPreferences(ctx, int(msg.GetLimit()))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.UserMemoryPreference, 0, len(records))
	for i := range records {
		mapped, mapErr := userMemoryPreferenceToProto(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&knowledgev1.GetPreferencesResponse{Items: items}), nil
}

// GetExperiences returns recent legacy experiences.
func (h *UserMemoryHandler) GetExperiences(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetExperiencesRequest],
) (*connect.Response[knowledgev1.GetExperiencesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	records, err := h.service(actor).GetExperiences(ctx, int(msg.GetLimit()))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*knowledgev1.UserMemoryExperience, 0, len(records))
	for i := range records {
		mapped, mapErr := userMemoryExperienceToProto(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&knowledgev1.GetExperiencesResponse{Items: items}), nil
}

// GetContextStories returns consolidated context story cards.
func (h *UserMemoryHandler) GetContextStories(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetContextStoriesRequest],
) (*connect.Response[knowledgev1.GetContextStoriesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := userMemoryRequestMessage(req); err != nil {
		return nil, err
	}
	list, err := h.service(actor).GetContextStories(ctx)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(contextStoryListToProto(list)), nil
}

// GetContextStory returns one consolidated context story.
func (h *UserMemoryHandler) GetContextStory(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetContextStoryRequest],
) (*connect.Response[knowledgev1.GetContextStoryResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	story, err := h.service(actor).GetContextStory(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.GetContextStoryResponse{
		Story: contextStoryToProto(story),
	}), nil
}

// UpdateActivity patches one visible activity.
func (h *UserMemoryHandler) UpdateActivity(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateActivityRequest],
) (*connect.Response[knowledgev1.UpdateActivityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	if msg.Data == nil {
		return nil, invalidArgument("data is required")
	}
	success, err := h.service(actor).UpdateActivity(ctx, msg.GetId(), store.UserMemoryActivityUpdate{
		Narrative: optionalStringPatch(msg.Data.Narrative),
		Notes:     optionalStringPatch(msg.Data.Notes),
		Status:    optionalStringPatch(msg.Data.Status),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.UpdateActivityResponse{Success: success}), nil
}

// UpdateContext patches one visible context.
func (h *UserMemoryHandler) UpdateContext(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateContextRequest],
) (*connect.Response[knowledgev1.UpdateContextResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	if msg.Data == nil {
		return nil, invalidArgument("data is required")
	}
	success, err := h.service(actor).UpdateContext(ctx, msg.GetId(), store.UserMemoryContextUpdate{
		CurrentStatus: optionalStringPatch(msg.Data.CurrentStatus),
		Description:   optionalStringPatch(msg.Data.Description),
		Title:         optionalStringPatch(msg.Data.Title),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.UpdateContextResponse{Success: success}), nil
}

// UpdateIdentity patches one visible identity.
func (h *UserMemoryHandler) UpdateIdentity(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateIdentityRequest],
) (*connect.Response[knowledgev1.UpdateIdentityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	if msg.Data == nil {
		return nil, invalidArgument("data is required")
	}
	episodicDate, err := timeFromProto(msg.Data.EpisodicDate)
	if err != nil {
		return nil, err
	}
	patch := store.UserMemoryIdentityUpdate{
		Description:  optionalStringPatch(msg.Data.Description),
		Relationship: optionalStringPatch(msg.Data.Relationship),
		Role:         optionalStringPatch(msg.Data.Role),
		Type:         optionalStringPatch(msg.Data.Type),
		EntityID:     optionalStringPatch(msg.Data.EntityId),
	}
	if episodicDate != nil {
		patch.EpisodicDate = store.SetOptional(episodicDate)
	}
	if msg.Data.Tags != nil {
		patch.Tags = store.SetOptional(copyStrings(msg.Data.Tags.GetValues()))
	}
	if msg.Data.Metadata != nil {
		patch.Metadata = store.SetOptional(structToMap(msg.Data.Metadata))
	}
	success, err := h.service(actor).UpdateIdentity(ctx, msg.GetId(), patch)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.UpdateIdentityResponse{Success: success}), nil
}

// UpdatePreference patches one visible preference.
func (h *UserMemoryHandler) UpdatePreference(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdatePreferenceRequest],
) (*connect.Response[knowledgev1.UpdatePreferenceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	if msg.Data == nil {
		return nil, invalidArgument("data is required")
	}
	success, err := h.service(actor).UpdatePreference(ctx, msg.GetId(), store.UserMemoryPreferenceUpdate{
		ConclusionDirectives: optionalStringPatch(msg.Data.ConclusionDirectives),
		Suggestions:          optionalStringPatch(msg.Data.Suggestions),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.UpdatePreferenceResponse{Success: success}), nil
}

// UpdateExperience patches one visible legacy experience.
func (h *UserMemoryHandler) UpdateExperience(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateExperienceRequest],
) (*connect.Response[knowledgev1.UpdateExperienceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	if msg.Data == nil {
		return nil, invalidArgument("data is required")
	}
	patch := store.UserMemoryExperienceUpdate{
		Type:            optionalStringPatch(msg.Data.Type),
		Situation:       optionalStringPatch(msg.Data.Situation),
		Reasoning:       optionalStringPatch(msg.Data.Reasoning),
		PossibleOutcome: optionalStringPatch(msg.Data.PossibleOutcome),
		Action:          optionalStringPatch(msg.Data.Action),
		KeyLearning:     optionalStringPatch(msg.Data.KeyLearning),
	}
	if msg.Data.ScoreConfidence != nil {
		patch.ScoreConfidence = store.SetOptional(cloneFloat64(msg.Data.ScoreConfidence))
	}
	if msg.Data.Tags != nil {
		patch.Tags = store.SetOptional(copyStrings(msg.Data.Tags.GetValues()))
	}
	if msg.Data.Metadata != nil {
		patch.Metadata = store.SetOptional(structToMap(msg.Data.Metadata))
	}
	success, err := h.service(actor).UpdateExperience(ctx, msg.GetId(), patch)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.UpdateExperienceResponse{Success: success}), nil
}

// DeleteActivity deletes one activity's parent memory.
func (h *UserMemoryHandler) DeleteActivity(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteActivityRequest],
) (*connect.Response[knowledgev1.DeleteActivityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	success, err := h.service(actor).DeleteActivity(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteActivityResponse{Success: success}), nil
}

// DeleteContext deletes one context and its parent memories.
func (h *UserMemoryHandler) DeleteContext(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteContextRequest],
) (*connect.Response[knowledgev1.DeleteContextResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	success, err := h.service(actor).DeleteContext(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteContextResponse{Success: success}), nil
}

// DeleteIdentity deletes one identity's parent memory.
func (h *UserMemoryHandler) DeleteIdentity(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteIdentityRequest],
) (*connect.Response[knowledgev1.DeleteIdentityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	success, err := h.service(actor).DeleteIdentity(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteIdentityResponse{Success: success}), nil
}

// DeletePreference deletes one preference's parent memory.
func (h *UserMemoryHandler) DeletePreference(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeletePreferenceRequest],
) (*connect.Response[knowledgev1.DeletePreferenceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	success, err := h.service(actor).DeletePreference(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeletePreferenceResponse{Success: success}), nil
}

// DeleteExperience deletes one experience's parent memory.
func (h *UserMemoryHandler) DeleteExperience(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteExperienceRequest],
) (*connect.Response[knowledgev1.DeleteExperienceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := userMemoryRequestMessage(req)
	if err != nil {
		return nil, err
	}
	success, err := h.service(actor).DeleteExperience(ctx, msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteExperienceResponse{Success: success}), nil
}

func optionalStringPatch(value *string) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	return store.SetOptional(cloneString(value))
}
