package api

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func userMemoryLayerFromProto(layer knowledgev1.UserMemoryLayer) (string, error) {
	switch layer {
	case knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_ACTIVITY:
		return core.UserMemoryLayerActivity, nil
	case knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT:
		return core.UserMemoryLayerContext, nil
	case knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_EXPERIENCE:
		return core.UserMemoryLayerExperience, nil
	case knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_IDENTITY:
		return core.UserMemoryLayerIdentity, nil
	case knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_PREFERENCE:
		return core.UserMemoryLayerPreference, nil
	default:
		return "", invalidArgument("invalid memory layer")
	}
}

func optionalUserMemoryLayerFromProto(
	layer *knowledgev1.UserMemoryLayer,
) (*string, error) {
	if layer == nil {
		return nil, nil
	}
	if *layer == knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_UNSPECIFIED {
		return nil, invalidArgument("invalid memory layer")
	}
	normalized, err := userMemoryLayerFromProto(*layer)
	if err != nil {
		return nil, err
	}
	return &normalized, nil
}

func userMemoryStateFromProto(state knowledgev1.UserMemoryState) (string, error) {
	switch state {
	case knowledgev1.UserMemoryState_USER_MEMORY_STATE_HYPOTHESIS:
		return core.UserMemoryStateHypothesis, nil
	case knowledgev1.UserMemoryState_USER_MEMORY_STATE_ACTIVE:
		return core.UserMemoryStateActive, nil
	case knowledgev1.UserMemoryState_USER_MEMORY_STATE_SUPERSEDED:
		return core.UserMemoryStateSuperseded, nil
	case knowledgev1.UserMemoryState_USER_MEMORY_STATE_REJECTED:
		return core.UserMemoryStateRejected, nil
	default:
		return "", invalidArgument("invalid memory state")
	}
}

func optionalUserMemoryStateFromProto(
	state *knowledgev1.UserMemoryState,
) (*string, error) {
	if state == nil {
		return nil, nil
	}
	normalized, err := userMemoryStateFromProto(*state)
	if err != nil {
		return nil, err
	}
	return &normalized, nil
}

func userMemoryStateToProto(state *string) *knowledgev1.UserMemoryState {
	if state == nil {
		return nil
	}
	var mapped knowledgev1.UserMemoryState
	switch strings.ToLower(strings.TrimSpace(*state)) {
	case core.UserMemoryStateHypothesis:
		mapped = knowledgev1.UserMemoryState_USER_MEMORY_STATE_HYPOTHESIS
	case core.UserMemoryStateActive:
		mapped = knowledgev1.UserMemoryState_USER_MEMORY_STATE_ACTIVE
	case core.UserMemoryStateSuperseded:
		mapped = knowledgev1.UserMemoryState_USER_MEMORY_STATE_SUPERSEDED
	case core.UserMemoryStateRejected:
		mapped = knowledgev1.UserMemoryState_USER_MEMORY_STATE_REJECTED
	default:
		return nil
	}
	return &mapped
}

func userMemorySortFromProto(sort knowledgev1.UserMemorySort) (string, error) {
	switch sort {
	case knowledgev1.UserMemorySort_USER_MEMORY_SORT_UNSPECIFIED:
		return "", nil
	case knowledgev1.UserMemorySort_USER_MEMORY_SORT_CAPTURED_AT:
		return "capturedAt", nil
	case knowledgev1.UserMemorySort_USER_MEMORY_SORT_UPDATED_AT:
		return "updatedAt", nil
	case knowledgev1.UserMemorySort_USER_MEMORY_SORT_SCORE_IMPACT:
		return "scoreImpact", nil
	case knowledgev1.UserMemorySort_USER_MEMORY_SORT_SCORE_PRIORITY:
		return "scorePriority", nil
	case knowledgev1.UserMemorySort_USER_MEMORY_SORT_SCORE_URGENCY:
		return "scoreUrgency", nil
	case knowledgev1.UserMemorySort_USER_MEMORY_SORT_STARTS_AT:
		return "startsAt", nil
	case knowledgev1.UserMemorySort_USER_MEMORY_SORT_TYPE:
		return "type", nil
	default:
		return "", invalidArgument("invalid memory sort")
	}
}

func sortOrderFromProto(order knowledgev1.SortOrder) (string, error) {
	switch order {
	case knowledgev1.SortOrder_SORT_ORDER_UNSPECIFIED:
		return "", nil
	case knowledgev1.SortOrder_SORT_ORDER_ASC:
		return "asc", nil
	case knowledgev1.SortOrder_SORT_ORDER_DESC:
		return "desc", nil
	default:
		return "", invalidArgument("invalid sort order")
	}
}

func dossierStatusToProto(status string) knowledgev1.UserMemoryDossierStatus {
	switch core.ResolveDossierStatus(status) {
	case "active":
		return knowledgev1.UserMemoryDossierStatus_USER_MEMORY_DOSSIER_STATUS_ACTIVE
	case "dormant":
		return knowledgev1.UserMemoryDossierStatus_USER_MEMORY_DOSSIER_STATUS_DORMANT
	default:
		return knowledgev1.UserMemoryDossierStatus_USER_MEMORY_DOSSIER_STATUS_CLOSED
	}
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneInt32(value *int) *int32 {
	if value == nil {
		return nil
	}
	copied := int32(*value)
	return &copied
}

func timestampToProto(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value.UTC())
}

func timePtrToProto(value *time.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestampToProto(*value)
}

func timeFromProto(value *timestamppb.Timestamp) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument("invalid timestamp")
	}
	parsed := value.AsTime().UTC()
	return &parsed, nil
}

func mapToStruct(values map[string]any) (*structpb.Struct, error) {
	if values == nil {
		return nil, nil
	}
	normalized, ok := normalizeProtoJSONValue(values).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("metadata is not an object")
	}
	message, err := structpb.NewStruct(normalized)
	if err != nil {
		return nil, err
	}
	return message, nil
}

func structToMap(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}

func normalizeProtoJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = normalizeProtoJSONValue(item)
		}
		return out
	case []map[string]any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = normalizeProtoJSONValue(item)
		}
		return out
	case []string:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = item
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = normalizeProtoJSONValue(item)
		}
		return out
	default:
		return value
	}
}

func associatedObjectsToProto(
	values []map[string]any,
) ([]*knowledgev1.UserMemoryAssociatedObject, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make([]*knowledgev1.UserMemoryAssociatedObject, 0, len(values))
	for _, value := range values {
		message := &knowledgev1.UserMemoryAssociatedObject{}
		if name, ok := value["name"].(string); ok {
			message.Name = &name
		}
		if objectType, ok := value["type"].(string); ok {
			message.Type = &objectType
		}
		if extra, ok := value["extra"].(map[string]any); ok {
			mapped, err := mapToStruct(extra)
			if err != nil {
				return nil, err
			}
			message.Extra = mapped
		}
		out = append(out, message)
	}
	return out, nil
}

func associatedObjectsFromProto(
	values []*knowledgev1.UserMemoryAssociatedObject,
) ([]map[string]any, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make([]map[string]any, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		item := map[string]any{}
		if value.Name != nil {
			item["name"] = *value.Name
		}
		if value.Type != nil {
			item["type"] = *value.Type
		}
		if value.Extra != nil {
			item["extra"] = value.Extra.AsMap()
		}
		out = append(out, item)
	}
	return out, nil
}

func associatedLocationsToProto(
	values []map[string]any,
) []*knowledgev1.UserMemoryAssociatedLocation {
	if len(values) == 0 {
		return nil
	}
	out := make([]*knowledgev1.UserMemoryAssociatedLocation, 0, len(values))
	for _, value := range values {
		message := &knowledgev1.UserMemoryAssociatedLocation{}
		if address, ok := value["address"].(string); ok {
			message.Address = &address
		}
		if name, ok := value["name"].(string); ok {
			message.Name = &name
		}
		if locationType, ok := value["type"].(string); ok {
			message.Type = &locationType
		}
		if rawTags, ok := value["tags"]; ok {
			switch tags := rawTags.(type) {
			case []string:
				message.Tags = append([]string(nil), tags...)
			case []any:
				for _, tag := range tags {
					if text, ok := tag.(string); ok {
						message.Tags = append(message.Tags, text)
					}
				}
			}
		}
		out = append(out, message)
	}
	return out
}

func associatedLocationsFromProto(
	values []*knowledgev1.UserMemoryAssociatedLocation,
) []map[string]any {
	if len(values) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		item := map[string]any{}
		if value.Address != nil {
			item["address"] = *value.Address
		}
		if value.Name != nil {
			item["name"] = *value.Name
		}
		if value.Type != nil {
			item["type"] = *value.Type
		}
		if len(value.Tags) > 0 {
			item["tags"] = append([]string(nil), value.Tags...)
		}
		out = append(out, item)
	}
	return out
}

func userMemoryToProto(record *store.UserMemoryRecord) (*knowledgev1.UserMemory, error) {
	if record == nil {
		return nil, nil
	}
	metadata, err := mapToStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.UserMemory{
		Id:             record.ID,
		UserId:         cloneString(record.UserID),
		MemoryCategory: cloneString(record.MemoryCategory),
		MemoryLayer:    cloneString(record.MemoryLayer),
		MemoryType:     cloneString(record.MemoryType),
		Title:          cloneString(record.Title),
		Summary:        cloneString(record.Summary),
		Details:        cloneString(record.Details),
		Status:         cloneString(record.Status),
		State:          userMemoryStateToProto(record.State),
		UserLocked:     cloneBool(record.UserLocked),
		AccessedCount:  cloneInt64(record.AccessedCount),
		LastAccessedAt: timestampToProto(record.LastAccessedAt),
		CapturedAt:     timestampToProto(record.CapturedAt),
		Metadata:       metadata,
		Tags:           append([]string(nil), record.Tags...),
		IsDeleted:      record.IsDeleted != nil && *record.IsDeleted,
		DeletedAt:      timePtrToProto(record.DeletedAt),
		AccessedAt:     timestampToProto(record.AccessedAt),
		CreatedAt:      timestampToProto(record.CreatedAt),
		UpdatedAt:      timestampToProto(record.UpdatedAt),
	}, nil
}

func userMemoryContextToProto(
	record *store.UserMemoryContextRecord,
) (*knowledgev1.UserMemoryContext, error) {
	if record == nil {
		return nil, nil
	}
	metadata, err := mapToStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	objects, err := associatedObjectsToProto(record.AssociatedObjects)
	if err != nil {
		return nil, err
	}
	subjects, err := associatedObjectsToProto(record.AssociatedSubjects)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.UserMemoryContext{
		Id:                 record.ID,
		UserId:             cloneString(record.UserID),
		UserMemoryId:       cloneString(record.UserMemoryID),
		UserMemoryIds:      append([]string(nil), record.UserMemoryIDs...),
		Metadata:           metadata,
		Tags:               append([]string(nil), record.Tags...),
		AssociatedObjects:  objects,
		AssociatedSubjects: subjects,
		Title:              cloneString(record.Title),
		Description:        cloneString(record.Description),
		Type:               cloneString(record.Type),
		CurrentStatus:      cloneString(record.CurrentStatus),
		ScoreImpact:        cloneFloat64(record.ScoreImpact),
		ScoreUrgency:       cloneFloat64(record.ScoreUrgency),
		Now:                cloneString(record.Now),
		NextSteps:          append([]string(nil), record.NextSteps...),
		OpenQuestions:      append([]string(nil), record.OpenQuestions...),
		FirstSeenAt:        timePtrToProto(record.FirstSeenAt),
		LastEvidenceAt:     timePtrToProto(record.LastEvidenceAt),
		SynthesizedAt:      timePtrToProto(record.SynthesizedAt),
		CapturedAt:         timestampToProto(record.CapturedAt),
		AccessedAt:         timestampToProto(record.AccessedAt),
		CreatedAt:          timestampToProto(record.CreatedAt),
		UpdatedAt:          timestampToProto(record.UpdatedAt),
	}, nil
}

func userMemoryActivityToProto(
	record *store.UserMemoryActivityRecord,
) (*knowledgev1.UserMemoryActivity, error) {
	if record == nil {
		return nil, nil
	}
	metadata, err := mapToStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	objects, err := associatedObjectsToProto(record.AssociatedObjects)
	if err != nil {
		return nil, err
	}
	subjects, err := associatedObjectsToProto(record.AssociatedSubjects)
	if err != nil {
		return nil, err
	}
	activityType := record.Type
	status := record.Status
	return &knowledgev1.UserMemoryActivity{
		Id:                  record.ID,
		UserId:              cloneString(record.UserID),
		UserMemoryId:        cloneString(record.UserMemoryID),
		Metadata:            metadata,
		Tags:                append([]string(nil), record.Tags...),
		Type:                &activityType,
		Status:              &status,
		Timezone:            cloneString(record.Timezone),
		StartsAt:            timePtrToProto(record.StartsAt),
		EndsAt:              timePtrToProto(record.EndsAt),
		AssociatedObjects:   objects,
		AssociatedSubjects:  subjects,
		AssociatedLocations: associatedLocationsToProto(record.AssociatedLocations),
		Notes:               cloneString(record.Notes),
		Narrative:           cloneString(record.Narrative),
		Feedback:            cloneString(record.Feedback),
		DossierId:           cloneString(record.DossierID),
		Injectable:          record.Injectable,
		CapturedAt:          timestampToProto(record.CapturedAt),
		AccessedAt:          timestampToProto(record.AccessedAt),
		CreatedAt:           timestampToProto(record.CreatedAt),
		UpdatedAt:           timestampToProto(record.UpdatedAt),
	}, nil
}

func userMemoryIdentityToProto(
	record *store.UserMemoryIdentityRecord,
) (*knowledgev1.UserMemoryIdentity, error) {
	if record == nil {
		return nil, nil
	}
	metadata, err := mapToStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.UserMemoryIdentity{
		Id:           record.ID,
		UserId:       cloneString(record.UserID),
		UserMemoryId: cloneString(record.UserMemoryID),
		Metadata:     metadata,
		Tags:         append([]string(nil), record.Tags...),
		Type:         cloneString(record.Type),
		Description:  cloneString(record.Description),
		EpisodicDate: timePtrToProto(record.EpisodicDate),
		Relationship: cloneString(record.Relationship),
		Role:         cloneString(record.Role),
		EntityId:     cloneString(record.EntityID),
		CapturedAt:   timestampToProto(record.CapturedAt),
		AccessedAt:   timestampToProto(record.AccessedAt),
		CreatedAt:    timestampToProto(record.CreatedAt),
		UpdatedAt:    timestampToProto(record.UpdatedAt),
	}, nil
}

func userMemoryPreferenceToProto(
	record *store.UserMemoryPreferenceRecord,
) (*knowledgev1.UserMemoryPreference, error) {
	if record == nil {
		return nil, nil
	}
	metadata, err := mapToStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.UserMemoryPreference{
		Id:                   record.ID,
		UserId:               cloneString(record.UserID),
		UserMemoryId:         cloneString(record.UserMemoryID),
		Metadata:             metadata,
		Tags:                 append([]string(nil), record.Tags...),
		ConclusionDirectives: cloneString(record.ConclusionDirectives),
		Type:                 cloneString(record.Type),
		Suggestions:          cloneString(record.Suggestions),
		ScorePriority:        cloneFloat64(record.ScorePriority),
		HolderEntityId:       cloneString(record.HolderEntityID),
		AppliesToEntityId:    cloneString(record.AppliesToEntityID),
		Scope:                cloneString(record.Scope),
		EvidenceSource:       cloneString(record.EvidenceSource),
		EvidenceCount:        int32(record.EvidenceCount),
		LastEvidenceAt:       timePtrToProto(record.LastEvidenceAt),
		CapturedAt:           timestampToProto(record.CapturedAt),
		AccessedAt:           timestampToProto(record.AccessedAt),
		CreatedAt:            timestampToProto(record.CreatedAt),
		UpdatedAt:            timestampToProto(record.UpdatedAt),
	}, nil
}

func userMemoryExperienceToProto(
	record *store.UserMemoryExperienceRecord,
) (*knowledgev1.UserMemoryExperience, error) {
	if record == nil {
		return nil, nil
	}
	metadata, err := mapToStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.UserMemoryExperience{
		Id:              record.ID,
		UserId:          cloneString(record.UserID),
		UserMemoryId:    cloneString(record.UserMemoryID),
		Metadata:        metadata,
		Tags:            append([]string(nil), record.Tags...),
		Type:            cloneString(record.Type),
		Situation:       cloneString(record.Situation),
		Reasoning:       cloneString(record.Reasoning),
		PossibleOutcome: cloneString(record.PossibleOutcome),
		Action:          cloneString(record.Action),
		KeyLearning:     cloneString(record.KeyLearning),
		ScoreConfidence: cloneFloat64(record.ScoreConfidence),
		CapturedAt:      timestampToProto(record.CapturedAt),
		AccessedAt:      timestampToProto(record.AccessedAt),
		CreatedAt:       timestampToProto(record.CreatedAt),
		UpdatedAt:       timestampToProto(record.UpdatedAt),
	}, nil
}

func userMemoryDetailToProto(
	record *store.UserMemoryDetailRecord,
) (*knowledgev1.UserMemoryDetail, error) {
	if record == nil {
		return nil, nil
	}
	memory, err := userMemoryToProto(record.Memory)
	if err != nil {
		return nil, err
	}
	message := &knowledgev1.UserMemoryDetail{
		Memory:     memory,
		SourceType: cloneString(record.SourceType),
	}
	if record.Source != nil {
		message.Source = &knowledgev1.UserMemorySource{
			Id:        record.Source.ID,
			Title:     cloneString(record.Source.Title),
			AgentId:   cloneString(record.Source.AgentID),
			SessionId: cloneString(record.Source.SessionID),
		}
	}
	switch {
	case record.Context != nil:
		contextMessage, mapErr := userMemoryContextToProto(record.Context)
		if mapErr != nil {
			return nil, mapErr
		}
		message.Detail = &knowledgev1.UserMemoryDetail_Context{Context: contextMessage}
	case record.Activity != nil:
		activityMessage, mapErr := userMemoryActivityToProto(record.Activity)
		if mapErr != nil {
			return nil, mapErr
		}
		message.Detail = &knowledgev1.UserMemoryDetail_Activity{Activity: activityMessage}
	case record.Identity != nil:
		identityMessage, mapErr := userMemoryIdentityToProto(record.Identity)
		if mapErr != nil {
			return nil, mapErr
		}
		message.Detail = &knowledgev1.UserMemoryDetail_Identity{Identity: identityMessage}
	case record.Preference != nil:
		preferenceMessage, mapErr := userMemoryPreferenceToProto(record.Preference)
		if mapErr != nil {
			return nil, mapErr
		}
		message.Detail = &knowledgev1.UserMemoryDetail_Preference{Preference: preferenceMessage}
	case record.Experience != nil:
		experienceMessage, mapErr := userMemoryExperienceToProto(record.Experience)
		if mapErr != nil {
			return nil, mapErr
		}
		message.Detail = &knowledgev1.UserMemoryDetail_Experience{Experience: experienceMessage}
	}
	return message, nil
}

func contextStorySummaryToProto(
	summary store.UserMemoryContextStorySummary,
) *knowledgev1.UserMemoryContextStorySummary {
	return &knowledgev1.UserMemoryContextStorySummary{
		Id:             summary.ID,
		Title:          cloneString(summary.Title),
		Status:         dossierStatusToProto(summary.Status),
		Now:            cloneString(summary.Now),
		NextSteps:      append([]string(nil), summary.NextSteps...),
		OpenQuestions:  append([]string(nil), summary.OpenQuestions...),
		FirstSeenAt:    timePtrToProto(summary.FirstSeenAt),
		LastEvidenceAt: timePtrToProto(summary.LastEvidenceAt),
		DossierCount:   int32(summary.DossierCount),
		EvidenceCount:  int32(summary.EvidenceCount),
	}
}

func contextStoryListToProto(
	list *store.UserMemoryContextStoryList,
) *knowledgev1.GetContextStoriesResponse {
	if list == nil {
		return &knowledgev1.GetContextStoriesResponse{}
	}
	stories := make([]*knowledgev1.UserMemoryContextStorySummary, 0, len(list.Stories))
	for _, story := range list.Stories {
		stories = append(stories, contextStorySummaryToProto(story))
	}
	return &knowledgev1.GetContextStoriesResponse{
		Stories:     stories,
		LegacyCount: int32(list.LegacyCount),
		LegacyCap:   int32(list.LegacyCap),
	}
}

func contextStoryToProto(
	story *store.UserMemoryContextStory,
) *knowledgev1.UserMemoryContextStory {
	if story == nil {
		return nil
	}
	dossiers := make([]*knowledgev1.UserMemoryContextStoryDossier, 0, len(story.Dossiers))
	for _, dossier := range story.Dossiers {
		evidenceItems := make([]*knowledgev1.UserMemoryContextStoryEvidence, 0, len(dossier.Evidence))
		for _, evidence := range dossier.Evidence {
			evidenceItems = append(evidenceItems, &knowledgev1.UserMemoryContextStoryEvidence{
				Id:               evidence.ID,
				DossierId:        evidence.DossierID,
				Title:            cloneString(evidence.Title),
				Narrative:        cloneString(evidence.Narrative),
				CapturedAt:       timestampToProto(evidence.CapturedAt),
				SourceTopicId:    cloneString(evidence.SourceTopicID),
				SourceTopicTitle: cloneString(evidence.SourceTopicTitle),
				SourceAgentId:    cloneString(evidence.SourceAgentID),
			})
		}
		dossiers = append(dossiers, &knowledgev1.UserMemoryContextStoryDossier{
			Id:             dossier.ID,
			Title:          cloneString(dossier.Title),
			Now:            cloneString(dossier.Now),
			Status:         dossierStatusToProto(dossier.Status),
			FirstSeenAt:    timePtrToProto(dossier.FirstSeenAt),
			LastEvidenceAt: timePtrToProto(dossier.LastEvidenceAt),
			ActivityCount:  int32(dossier.ActivityCount),
			Evidence:       evidenceItems,
		})
	}
	return &knowledgev1.UserMemoryContextStory{
		Summary:  contextStorySummaryToProto(story.Summary),
		Dossiers: dossiers,
	}
}

func personaToProto(
	record *store.UserPersonaDocumentRecord,
) (*knowledgev1.UserPersonaDocument, error) {
	if record == nil {
		return nil, nil
	}
	metadata, err := mapToStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	return &knowledgev1.UserPersonaDocument{
		Id:         record.ID,
		UserId:     cloneString(record.UserID),
		Profile:    record.Profile,
		Tagline:    cloneString(record.Tagline),
		Persona:    cloneString(record.Persona),
		MemoryIds:  append([]string(nil), record.MemoryIDs...),
		SourceIds:  append([]string(nil), record.SourceIDs...),
		Metadata:   metadata,
		Version:    int32(record.Version),
		CapturedAt: timestampToProto(record.CapturedAt),
		AccessedAt: timestampToProto(record.AccessedAt),
		CreatedAt:  timestampToProto(record.CreatedAt),
		UpdatedAt:  timestampToProto(record.UpdatedAt),
	}, nil
}

func personaHistoryToProto(
	record *store.UserPersonaDocumentHistoryRecord,
) *knowledgev1.UserPersonaDocumentHistory {
	if record == nil {
		return nil
	}
	return &knowledgev1.UserPersonaDocumentHistory{
		Id:              record.ID,
		PersonaId:       cloneString(record.PersonaID),
		Profile:         record.Profile,
		SnapshotPersona: cloneString(record.SnapshotPersona),
		SnapshotTagline: cloneString(record.SnapshotTagline),
		PreviousVersion: cloneInt32(record.PreviousVersion),
		NextVersion:     cloneInt32(record.NextVersion),
		CreatedAt:       timestampToProto(record.CreatedAt),
	}
}

func memoryExtractionTaskToProto(
	task *app.MemoryExtractionTask,
) (*knowledgev1.UserMemoryExtractionTask, error) {
	if task == nil {
		return nil, nil
	}
	metadata, err := mapToStruct(task.Metadata)
	if err != nil {
		return nil, err
	}
	var errorStruct *structpb.Struct
	if task.Error != nil {
		if object, ok := task.Error.(map[string]any); ok {
			errorStruct, err = mapToStruct(object)
		} else {
			errorStruct, err = mapToStruct(map[string]any{"detail": fmt.Sprint(task.Error)})
		}
		if err != nil {
			return nil, err
		}
	}
	return &knowledgev1.UserMemoryExtractionTask{
		Id:       task.ID,
		Status:   task.Status,
		Metadata: metadata,
		Error:    errorStruct,
	}, nil
}

func baseMemoryInputFromProto(
	input *knowledgev1.UserMemoryBaseInput,
) (store.CreateUserMemoryInput, error) {
	if input == nil {
		return store.CreateUserMemoryInput{}, nil
	}
	layer, err := optionalUserMemoryLayerFromProto(input.MemoryLayer)
	if err != nil {
		return store.CreateUserMemoryInput{}, err
	}
	state, err := optionalUserMemoryStateFromProto(input.State)
	if err != nil {
		return store.CreateUserMemoryInput{}, err
	}
	lastAccessedAt, err := timeFromProto(input.LastAccessedAt)
	if err != nil {
		return store.CreateUserMemoryInput{}, err
	}
	capturedAt, err := timeFromProto(input.CapturedAt)
	if err != nil {
		return store.CreateUserMemoryInput{}, err
	}
	return store.CreateUserMemoryInput{
		MemoryCategory: cloneString(input.MemoryCategory),
		MemoryLayer:    layer,
		MemoryType:     cloneString(input.MemoryType),
		Title:          cloneString(input.Title),
		Summary:        cloneString(input.Summary),
		Details:        cloneString(input.Details),
		Status:         cloneString(input.Status),
		State:          state,
		UserLocked:     cloneBool(input.UserLocked),
		AccessedCount:  cloneInt64(input.AccessedCount),
		LastAccessedAt: lastAccessedAt,
		CapturedAt:     capturedAt,
		Metadata:       structToMap(input.Metadata),
		Tags:           copyStrings(input.Tags),
	}, nil
}

func contextInputFromProto(
	input *knowledgev1.UserMemoryContextInput,
) (store.CreateUserMemoryContextInput, error) {
	if input == nil {
		return store.CreateUserMemoryContextInput{}, nil
	}
	objects, err := associatedObjectsFromProto(input.AssociatedObjects)
	if err != nil {
		return store.CreateUserMemoryContextInput{}, err
	}
	subjects, err := associatedObjectsFromProto(input.AssociatedSubjects)
	if err != nil {
		return store.CreateUserMemoryContextInput{}, err
	}
	firstSeenAt, err := timeFromProto(input.FirstSeenAt)
	if err != nil {
		return store.CreateUserMemoryContextInput{}, err
	}
	lastEvidenceAt, err := timeFromProto(input.LastEvidenceAt)
	if err != nil {
		return store.CreateUserMemoryContextInput{}, err
	}
	synthesizedAt, err := timeFromProto(input.SynthesizedAt)
	if err != nil {
		return store.CreateUserMemoryContextInput{}, err
	}
	capturedAt, err := timeFromProto(input.CapturedAt)
	if err != nil {
		return store.CreateUserMemoryContextInput{}, err
	}
	return store.CreateUserMemoryContextInput{
		AssociatedObjects:  objects,
		AssociatedSubjects: subjects,
		Title:              cloneString(input.Title),
		Description:        cloneString(input.Description),
		Type:               cloneString(input.Type),
		CurrentStatus:      cloneString(input.CurrentStatus),
		ScoreImpact:        cloneFloat64(input.ScoreImpact),
		ScoreUrgency:       cloneFloat64(input.ScoreUrgency),
		Now:                cloneString(input.Now),
		NextSteps:          copyStrings(input.NextSteps),
		OpenQuestions:      copyStrings(input.OpenQuestions),
		FirstSeenAt:        firstSeenAt,
		LastEvidenceAt:     lastEvidenceAt,
		SynthesizedAt:      synthesizedAt,
		CapturedAt:         capturedAt,
		Metadata:           structToMap(input.Metadata),
		Tags:               copyStrings(input.Tags),
		UserMemoryIDs:      copyStrings(input.UserMemoryIds),
	}, nil
}

func activityInputFromProto(
	input *knowledgev1.UserMemoryActivityInput,
) (store.CreateUserMemoryActivityInput, error) {
	if input == nil {
		return store.CreateUserMemoryActivityInput{}, nil
	}
	objects, err := associatedObjectsFromProto(input.AssociatedObjects)
	if err != nil {
		return store.CreateUserMemoryActivityInput{}, err
	}
	subjects, err := associatedObjectsFromProto(input.AssociatedSubjects)
	if err != nil {
		return store.CreateUserMemoryActivityInput{}, err
	}
	startsAt, err := timeFromProto(input.StartsAt)
	if err != nil {
		return store.CreateUserMemoryActivityInput{}, err
	}
	endsAt, err := timeFromProto(input.EndsAt)
	if err != nil {
		return store.CreateUserMemoryActivityInput{}, err
	}
	capturedAt, err := timeFromProto(input.CapturedAt)
	if err != nil {
		return store.CreateUserMemoryActivityInput{}, err
	}
	activityType := ""
	if input.Type != nil {
		activityType = *input.Type
	}
	status := ""
	if input.Status != nil {
		status = *input.Status
	}
	return store.CreateUserMemoryActivityInput{
		AssociatedObjects:   objects,
		AssociatedSubjects:  subjects,
		AssociatedLocations: associatedLocationsFromProto(input.AssociatedLocations),
		Type:                activityType,
		Status:              status,
		Timezone:            cloneString(input.Timezone),
		StartsAt:            startsAt,
		EndsAt:              endsAt,
		Notes:               cloneString(input.Notes),
		Narrative:           cloneString(input.Narrative),
		Feedback:            cloneString(input.Feedback),
		DossierID:           cloneString(input.DossierId),
		Injectable:          cloneBool(input.Injectable),
		CapturedAt:          capturedAt,
		Metadata:            structToMap(input.Metadata),
		Tags:                copyStrings(input.Tags),
	}, nil
}

func identityInputFromProto(
	input *knowledgev1.UserMemoryIdentityInput,
) (store.CreateUserMemoryIdentityInput, error) {
	if input == nil {
		return store.CreateUserMemoryIdentityInput{}, nil
	}
	episodicDate, err := timeFromProto(input.EpisodicDate)
	if err != nil {
		return store.CreateUserMemoryIdentityInput{}, err
	}
	capturedAt, err := timeFromProto(input.CapturedAt)
	if err != nil {
		return store.CreateUserMemoryIdentityInput{}, err
	}
	return store.CreateUserMemoryIdentityInput{
		Description:  cloneString(input.Description),
		EpisodicDate: episodicDate,
		Relationship: cloneString(input.Relationship),
		Role:         cloneString(input.Role),
		Type:         cloneString(input.Type),
		EntityID:     cloneString(input.EntityId),
		Metadata:     structToMap(input.Metadata),
		Tags:         copyStrings(input.Tags),
		CapturedAt:   capturedAt,
	}, nil
}

func preferenceInputFromProto(
	input *knowledgev1.UserMemoryPreferenceInput,
) (store.CreateUserMemoryPreferenceInput, error) {
	if input == nil {
		return store.CreateUserMemoryPreferenceInput{}, nil
	}
	lastEvidenceAt, err := timeFromProto(input.LastEvidenceAt)
	if err != nil {
		return store.CreateUserMemoryPreferenceInput{}, err
	}
	capturedAt, err := timeFromProto(input.CapturedAt)
	if err != nil {
		return store.CreateUserMemoryPreferenceInput{}, err
	}
	evidenceCount := (*int)(nil)
	if input.EvidenceCount != nil {
		value := int(*input.EvidenceCount)
		evidenceCount = &value
	}
	return store.CreateUserMemoryPreferenceInput{
		ConclusionDirectives: cloneString(input.ConclusionDirectives),
		Type:                 cloneString(input.Type),
		Suggestions:          cloneString(input.Suggestions),
		ScorePriority:        cloneFloat64(input.ScorePriority),
		HolderEntityID:       cloneString(input.HolderEntityId),
		AppliesToEntityID:    cloneString(input.AppliesToEntityId),
		Scope:                cloneString(input.Scope),
		EvidenceSource:       cloneString(input.EvidenceSource),
		EvidenceCount:        evidenceCount,
		LastEvidenceAt:       lastEvidenceAt,
		Metadata:             structToMap(input.Metadata),
		Tags:                 copyStrings(input.Tags),
		CapturedAt:           capturedAt,
	}, nil
}

func experienceInputFromProto(
	input *knowledgev1.UserMemoryExperienceInput,
) (store.CreateUserMemoryExperienceInput, error) {
	if input == nil {
		return store.CreateUserMemoryExperienceInput{}, nil
	}
	capturedAt, err := timeFromProto(input.CapturedAt)
	if err != nil {
		return store.CreateUserMemoryExperienceInput{}, err
	}
	return store.CreateUserMemoryExperienceInput{
		Type:            cloneString(input.Type),
		Situation:       cloneString(input.Situation),
		Reasoning:       cloneString(input.Reasoning),
		PossibleOutcome: cloneString(input.PossibleOutcome),
		Action:          cloneString(input.Action),
		KeyLearning:     cloneString(input.KeyLearning),
		ScoreConfidence: cloneFloat64(input.ScoreConfidence),
		Metadata:        structToMap(input.Metadata),
		Tags:            copyStrings(input.Tags),
		CapturedAt:      capturedAt,
	}, nil
}

func copyStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}
