package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func TestUserMemoryServiceChildCRUDAndStories(t *testing.T) {
	resetUserMemoryDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug)
		VALUES ('agt1', 'alice', 'API agent', 'api-agent')`)
	execSQL(t, `INSERT INTO topics (id, user_id, title, agent_id)
		VALUES ('tpc_api', 'alice', 'API source topic', 'agt1')`)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	handler := api.NewUserMemoryHandler(testDB)
	alice := startUserMemoryServer(t, handler, browserActor(t, "alice", ""))
	bob := startUserMemoryServer(t, handler, browserActor(t, "bob", ""))

	baseTime := time.Date(2026, 8, 9, 10, 11, 12, 0, time.UTC)
	identityResp, err := alice.client.CreateIdentity(ctx, connect.NewRequest(&knowledgev1.CreateIdentityRequest{
		Base: &knowledgev1.UserMemoryBaseInput{
			Title:       stringPointer("Identity base"),
			MemoryLayer: memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_IDENTITY),
		},
		Description:     stringPointer("Works at Acme"),
		EpisodicDate:    timestamppb.New(baseTime),
		ExtractedLabels: []string{"identity", "work"},
		Labels:          mustStruct(t, map[string]any{"confidence": 0.9}),
		Relationship:    stringPointer("Colleague"),
		Role:            stringPointer("Engineer"),
		Type:            stringPointer("Professional"),
	}))
	if err != nil {
		t.Fatalf("CreateIdentity: %v", err)
	}
	identityID := identityResp.Msg.GetIdentityId()
	identityMemoryID := identityResp.Msg.GetMemoryId()
	if identityID == "" || identityMemoryID == "" {
		t.Fatalf("CreateIdentity ids = %q / %q", identityID, identityMemoryID)
	}

	contextResp, err := alice.client.CreateContextMemory(ctx, connect.NewRequest(&knowledgev1.CreateContextMemoryRequest{
		Base: &knowledgev1.UserMemoryBaseInput{
			Title:          stringPointer("Context base"),
			MemoryCategory: stringPointer("work"),
		},
		Context: &knowledgev1.UserMemoryContextInput{
			Title:         stringPointer("Context child"),
			Description:   stringPointer("Context description"),
			CurrentStatus: stringPointer("ongoing"),
			ScoreImpact:   memoryFloatPointer(8.5),
			ScoreUrgency:  memoryFloatPointer(3.5),
			Type:          stringPointer("topic"),
			Tags:          []string{"ctx"},
			NextSteps:     []string{"next"},
			OpenQuestions: []string{"why"},
			Metadata:      mustStruct(t, map[string]any{"sourceId": "tpc_api"}),
			AssociatedObjects: []*knowledgev1.UserMemoryAssociatedObject{{
				Name:  stringPointer("Roadmap"),
				Type:  stringPointer("item"),
				Extra: mustStruct(t, map[string]any{"id": "r1"}),
			}},
		},
	}))
	if err != nil {
		t.Fatalf("CreateContextMemory: %v", err)
	}
	contextID := contextResp.Msg.GetContext().GetId()
	if contextResp.Msg.GetMemory().GetMemoryLayer() != "context" ||
		contextResp.Msg.GetContext().GetUserMemoryId() != contextResp.Msg.GetMemory().GetId() ||
		len(contextResp.Msg.GetContext().GetAssociatedObjects()) != 1 {
		t.Fatalf("CreateContextMemory = %+v", contextResp.Msg)
	}

	startsAt := baseTime.Add(30 * time.Minute)
	activityResp, err := alice.client.CreateActivityMemory(ctx, connect.NewRequest(&knowledgev1.CreateActivityMemoryRequest{
		Base: &knowledgev1.UserMemoryBaseInput{
			Title:          stringPointer("Activity base"),
			MemoryCategory: stringPointer("work"),
		},
		Activity: &knowledgev1.UserMemoryActivityInput{
			Type:      stringPointer("meeting"),
			Status:    stringPointer("completed"),
			Timezone:  stringPointer("Asia/Singapore"),
			StartsAt:  timestamppb.New(startsAt),
			Narrative: stringPointer("Discussed alpha"),
			Metadata:  mustStruct(t, map[string]any{"sourceId": "tpc_api"}),
			Tags:      []string{"act"},
			AssociatedLocations: []*knowledgev1.UserMemoryAssociatedLocation{{
				Name:    stringPointer("Office"),
				Address: stringPointer("1 Road"),
				Tags:    []string{"hq"},
			}},
		},
	}))
	if err != nil {
		t.Fatalf("CreateActivityMemory: %v", err)
	}
	activityID := activityResp.Msg.GetActivity().GetId()
	if activityResp.Msg.GetMemory().GetMemoryLayer() != "activity" ||
		activityResp.Msg.GetActivity().GetType() != "meeting" ||
		activityResp.Msg.GetActivity().GetStatus() != "completed" {
		t.Fatalf("CreateActivityMemory = %+v", activityResp.Msg)
	}

	preferenceResp, err := alice.client.CreatePreferenceMemory(ctx, connect.NewRequest(&knowledgev1.CreatePreferenceMemoryRequest{
		Base: &knowledgev1.UserMemoryBaseInput{
			Title: stringPointer("Preference base"),
		},
		Preference: &knowledgev1.UserMemoryPreferenceInput{
			ConclusionDirectives: stringPointer("Prefer concise answers"),
			Suggestions:          stringPointer("Use bullets"),
			ScorePriority:        memoryFloatPointer(7.5),
			EvidenceCount:        memoryInt32Pointer(3),
			Tags:                 []string{"pref"},
		},
	}))
	if err != nil {
		t.Fatalf("CreatePreferenceMemory: %v", err)
	}
	preferenceID := preferenceResp.Msg.GetPreference().GetId()
	if preferenceResp.Msg.GetMemory().GetMemoryLayer() != "preference" ||
		preferenceResp.Msg.GetPreference().GetEvidenceCount() != 3 {
		t.Fatalf("CreatePreferenceMemory = %+v", preferenceResp.Msg)
	}

	experienceResp, err := alice.client.CreateExperienceMemory(ctx, connect.NewRequest(&knowledgev1.CreateExperienceMemoryRequest{
		Base: &knowledgev1.UserMemoryBaseInput{
			Title: stringPointer("Experience base"),
		},
		Experience: &knowledgev1.UserMemoryExperienceInput{
			Type:            stringPointer("event"),
			Situation:       stringPointer("Launch"),
			Reasoning:       stringPointer("Because"),
			PossibleOutcome: stringPointer("Success"),
			Action:          stringPointer("Do it"),
			KeyLearning:     stringPointer("Measure"),
			ScoreConfidence: memoryFloatPointer(0.75),
			Tags:            []string{"exp"},
		},
	}))
	if err != nil {
		t.Fatalf("CreateExperienceMemory: %v", err)
	}
	experienceID := experienceResp.Msg.GetExperience().GetId()
	if experienceResp.Msg.GetMemory().GetMemoryLayer() != "experience" ||
		experienceResp.Msg.GetExperience().GetScoreConfidence() != 0.75 {
		t.Fatalf("CreateExperienceMemory = %+v", experienceResp.Msg)
	}

	activities, err := alice.client.GetActivities(ctx, connect.NewRequest(&knowledgev1.GetActivitiesRequest{}))
	if err != nil || len(activities.Msg.GetItems()) != 1 {
		t.Fatalf("GetActivities = (%+v, %v)", activities.Msg, err)
	}
	contexts, err := alice.client.GetContexts(ctx, connect.NewRequest(&knowledgev1.GetContextsRequest{}))
	if err != nil || len(contexts.Msg.GetItems()) != 1 {
		t.Fatalf("GetContexts = (%+v, %v)", contexts.Msg, err)
	}
	identities, err := alice.client.GetIdentities(ctx, connect.NewRequest(&knowledgev1.GetIdentitiesRequest{}))
	if err != nil || len(identities.Msg.GetItems()) != 1 {
		t.Fatalf("GetIdentities = (%+v, %v)", identities.Msg, err)
	}
	preferences, err := alice.client.GetPreferences(ctx, connect.NewRequest(&knowledgev1.GetPreferencesRequest{}))
	if err != nil || len(preferences.Msg.GetItems()) != 1 {
		t.Fatalf("GetPreferences = (%+v, %v)", preferences.Msg, err)
	}
	experiences, err := alice.client.GetExperiences(ctx, connect.NewRequest(&knowledgev1.GetExperiencesRequest{}))
	if err != nil || len(experiences.Msg.GetItems()) != 1 {
		t.Fatalf("GetExperiences = (%+v, %v)", experiences.Msg, err)
	}
	if bobActs, err := bob.client.GetActivities(ctx, connect.NewRequest(&knowledgev1.GetActivitiesRequest{})); err != nil ||
		len(bobActs.Msg.GetItems()) != 0 {
		t.Fatalf("bob GetActivities = (%+v, %v)", bobActs.Msg, err)
	}

	detailChecks := []struct {
		layer knowledgev1.UserMemoryLayer
		id    string
	}{
		{knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT, contextID},
		{knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_ACTIVITY, activityID},
		{knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_IDENTITY, identityID},
		{knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_PREFERENCE, preferenceID},
		{knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_EXPERIENCE, experienceID},
	}
	for _, check := range detailChecks {
		detail, err := alice.client.GetMemoryDetail(ctx, connect.NewRequest(&knowledgev1.GetMemoryDetailRequest{
			Id:    check.id,
			Layer: check.layer,
		}))
		if err != nil || detail.Msg.GetDetail() == nil || detail.Msg.GetDetail().GetMemory() == nil {
			t.Fatalf("GetMemoryDetail layer %v = (%+v, %v)", check.layer, detail.Msg, err)
		}
		_, err = bob.client.GetMemoryDetail(ctx, connect.NewRequest(&knowledgev1.GetMemoryDetailRequest{
			Id:    check.id,
			Layer: check.layer,
		}))
		requireCode(t, err, connect.CodeNotFound)
	}
	contextDetail, err := alice.client.GetMemoryDetail(ctx, connect.NewRequest(&knowledgev1.GetMemoryDetailRequest{
		Id:    contextID,
		Layer: knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT,
	}))
	if err != nil || contextDetail.Msg.GetDetail().GetSource().GetId() != "tpc_api" ||
		contextDetail.Msg.GetDetail().GetSource().GetTitle() != "API source topic" ||
		contextDetail.Msg.GetDetail().GetSourceType() != "chat_topic" {
		t.Fatalf("context detail source = %+v (err=%v)", contextDetail.Msg.GetDetail(), err)
	}
	identityDetail, err := alice.client.GetMemoryDetail(ctx, connect.NewRequest(&knowledgev1.GetMemoryDetailRequest{
		Id:    identityID,
		Layer: knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_IDENTITY,
	}))
	if err != nil || identityDetail.Msg.GetDetail().GetIdentity().GetRelationship() != "colleague" ||
		identityDetail.Msg.GetDetail().GetIdentity().GetMetadata().AsMap()["confidence"] != 0.9 {
		t.Fatalf("identity detail = %+v (err=%v)", identityDetail.Msg.GetDetail(), err)
	}

	updateCalls := []struct {
		name string
		call func() (bool, error)
	}{
		{
			name: "activity",
			call: func() (bool, error) {
				resp, err := alice.client.UpdateActivity(ctx, connect.NewRequest(&knowledgev1.UpdateActivityRequest{
					Id: activityID,
					Data: &knowledgev1.UserMemoryActivityUpdate{
						Narrative: stringPointer("Updated narrative"),
						Status:    stringPointer("done"),
					},
				}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
		{
			name: "context",
			call: func() (bool, error) {
				resp, err := alice.client.UpdateContext(ctx, connect.NewRequest(&knowledgev1.UpdateContextRequest{
					Id: contextID,
					Data: &knowledgev1.UserMemoryContextUpdate{
						Title:         stringPointer("Updated context"),
						CurrentStatus: stringPointer("completed"),
					},
				}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
		{
			name: "identity",
			call: func() (bool, error) {
				resp, err := alice.client.UpdateIdentity(ctx, connect.NewRequest(&knowledgev1.UpdateIdentityRequest{
					Id: identityID,
					Data: &knowledgev1.UserMemoryIdentityUpdate{
						Role: stringPointer("Staff Engineer"),
						Tags: &knowledgev1.UserMemoryStringList{Values: []string{"updated"}},
					},
				}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
		{
			name: "preference",
			call: func() (bool, error) {
				resp, err := alice.client.UpdatePreference(ctx, connect.NewRequest(&knowledgev1.UpdatePreferenceRequest{
					Id: preferenceID,
					Data: &knowledgev1.UserMemoryPreferenceUpdate{
						Suggestions: stringPointer("Updated suggestion"),
					},
				}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
		{
			name: "experience",
			call: func() (bool, error) {
				resp, err := alice.client.UpdateExperience(ctx, connect.NewRequest(&knowledgev1.UpdateExperienceRequest{
					Id: experienceID,
					Data: &knowledgev1.UserMemoryExperienceUpdate{
						Action: stringPointer("Updated action"),
					},
				}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
	}
	for _, call := range updateCalls {
		success, err := call.call()
		if err != nil || !success {
			t.Fatalf("update %s = (%v, %v), want true, nil", call.name, success, err)
		}
	}
	missingUpdate, err := alice.client.UpdateActivity(ctx, connect.NewRequest(&knowledgev1.UpdateActivityRequest{
		Id:   "missing",
		Data: &knowledgev1.UserMemoryActivityUpdate{Status: stringPointer("x")},
	}))
	if err != nil || missingUpdate.Msg.GetSuccess() {
		t.Fatalf("missing UpdateActivity = (%+v, %v), want success false", missingUpdate.Msg, err)
	}

	storyStart := baseTime.Add(-time.Hour)
	storyEvidence := baseTime.Add(time.Hour)
	storyContext, err := alice.client.CreateContextMemory(ctx, connect.NewRequest(&knowledgev1.CreateContextMemoryRequest{
		Base: &knowledgev1.UserMemoryBaseInput{
			Title: stringPointer("Story base"),
		},
		Context: &knowledgev1.UserMemoryContextInput{
			Title:          stringPointer("Story context"),
			CurrentStatus:  stringPointer("active"),
			Now:            stringPointer("Current state"),
			NextSteps:      []string{"step-1"},
			OpenQuestions:  []string{"question-1"},
			FirstSeenAt:    timestamppb.New(storyStart),
			LastEvidenceAt: timestamppb.New(storyEvidence),
			SynthesizedAt:  timestamppb.New(storyStart),
		},
	}))
	if err != nil {
		t.Fatalf("create story context: %v", err)
	}
	storyContextID := storyContext.Msg.GetContext().GetId()
	execSQL(t, `INSERT INTO user_memories_dossiers
		(id, context_id, user_id, title, summary, status, first_seen_at,
		 last_evidence_at, activity_count, visibility)
		VALUES ('api_dossier', $1, 'alice', 'API dossier', 'summary', 'active',
		        $2, $3, 2, 'private')`,
		storyContextID, baseTime, storyEvidence)
	if _, err := alice.client.CreateActivityMemory(ctx, connect.NewRequest(&knowledgev1.CreateActivityMemoryRequest{
		Base: &knowledgev1.UserMemoryBaseInput{
			Title:      stringPointer("Story evidence"),
			CapturedAt: timestamppb.New(storyEvidence),
		},
		Activity: &knowledgev1.UserMemoryActivityInput{
			Type:       stringPointer("meeting"),
			Status:     stringPointer("completed"),
			Narrative:  stringPointer("Evidence narrative"),
			DossierId:  stringPointer("api_dossier"),
			Metadata:   mustStruct(t, map[string]any{"sourceId": "tpc_api"}),
			CapturedAt: timestamppb.New(storyEvidence),
		},
	})); err != nil {
		t.Fatalf("create story evidence: %v", err)
	}

	stories, err := alice.client.GetContextStories(ctx, connect.NewRequest(&knowledgev1.GetContextStoriesRequest{}))
	if err != nil {
		t.Fatalf("GetContextStories: %v", err)
	}
	if len(stories.Msg.GetStories()) != 1 || stories.Msg.GetLegacyCount() != 1 ||
		stories.Msg.GetLegacyCap() != 100 {
		t.Fatalf("GetContextStories = %+v", stories.Msg)
	}
	if stories.Msg.GetStories()[0].GetDossierCount() != 1 ||
		stories.Msg.GetStories()[0].GetEvidenceCount() != 2 {
		t.Fatalf("story summary = %+v", stories.Msg.GetStories()[0])
	}
	story, err := alice.client.GetContextStory(ctx, connect.NewRequest(&knowledgev1.GetContextStoryRequest{
		Id: storyContextID,
	}))
	if err != nil || story.Msg.GetStory() == nil ||
		len(story.Msg.GetStory().GetDossiers()) != 1 ||
		len(story.Msg.GetStory().GetDossiers()[0].GetEvidence()) != 1 {
		t.Fatalf("GetContextStory = (%+v, %v)", story.Msg, err)
	}
	evidence := story.Msg.GetStory().GetDossiers()[0].GetEvidence()[0]
	if evidence.GetSourceTopicId() != "tpc_api" ||
		evidence.GetSourceTopicTitle() != "API source topic" ||
		evidence.GetSourceAgentId() != "agt1" {
		t.Fatalf("story evidence source = %+v", evidence)
	}
	missingStory, err := alice.client.GetContextStory(ctx, connect.NewRequest(&knowledgev1.GetContextStoryRequest{
		Id: "missing_story",
	}))
	if err != nil || missingStory.Msg.GetStory() != nil {
		t.Fatalf("missing GetContextStory = (%+v, %v)", missingStory.Msg, err)
	}
	if bobStory, err := bob.client.GetContextStory(ctx, connect.NewRequest(&knowledgev1.GetContextStoryRequest{
		Id: storyContextID,
	})); err != nil || bobStory.Msg.GetStory() != nil {
		t.Fatalf("bob GetContextStory = (%+v, %v)", bobStory.Msg, err)
	}
	if bobStories, err := bob.client.GetContextStories(ctx, connect.NewRequest(&knowledgev1.GetContextStoriesRequest{})); err != nil ||
		len(bobStories.Msg.GetStories()) != 0 {
		t.Fatalf("bob GetContextStories = (%+v, %v)", bobStories.Msg, err)
	}

	deleteCalls := []struct {
		name string
		call func() (bool, error)
	}{
		{
			name: "activity",
			call: func() (bool, error) {
				resp, err := alice.client.DeleteActivity(ctx, connect.NewRequest(&knowledgev1.DeleteActivityRequest{Id: activityID}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
		{
			name: "context",
			call: func() (bool, error) {
				resp, err := alice.client.DeleteContext(ctx, connect.NewRequest(&knowledgev1.DeleteContextRequest{Id: contextID}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
		{
			name: "identity",
			call: func() (bool, error) {
				resp, err := alice.client.DeleteIdentity(ctx, connect.NewRequest(&knowledgev1.DeleteIdentityRequest{Id: identityID}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
		{
			name: "preference",
			call: func() (bool, error) {
				resp, err := alice.client.DeletePreference(ctx, connect.NewRequest(&knowledgev1.DeletePreferenceRequest{Id: preferenceID}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
		{
			name: "experience",
			call: func() (bool, error) {
				resp, err := alice.client.DeleteExperience(ctx, connect.NewRequest(&knowledgev1.DeleteExperienceRequest{Id: experienceID}))
				if resp == nil {
					return false, err
				}
				return resp.Msg.GetSuccess(), err
			},
		},
	}
	for _, call := range deleteCalls {
		success, err := call.call()
		if err != nil || !success {
			t.Fatalf("delete %s = (%v, %v), want true, nil", call.name, success, err)
		}
	}
	secondDelete, err := alice.client.DeleteActivity(ctx, connect.NewRequest(&knowledgev1.DeleteActivityRequest{Id: activityID}))
	if err != nil || secondDelete.Msg.GetSuccess() {
		t.Fatalf("second DeleteActivity = (%+v, %v), want success false", secondDelete.Msg, err)
	}
	_, err = alice.client.GetMemory(ctx, connect.NewRequest(&knowledgev1.GetMemoryRequest{Id: identityMemoryID}))
	requireCode(t, err, connect.CodeNotFound)
}
