package store_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestUserMemoryStorePersonaHistoryAndRestore(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	baseTime := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	alice := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "alice",
		Clock:  fixedUserMemoryClock(baseTime),
	})
	bob := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "bob",
		Clock:  fixedUserMemoryClock(baseTime),
	})
	ctx := testContext(t)

	first, err := alice.UpsertPersona(ctx, store.UpsertPersonaParams{
		Persona:     "Persona v1",
		Tagline:     store.SetOptional(ptr("Tagline v1")),
		MemoryIDs:   store.SetOptional([]string{"mem_1"}),
		SourceIDs:   store.SetOptional([]string{"tpc_1"}),
		Metadata:    store.SetOptional(map[string]any{"a": float64(1)}),
		DiffPersona: ptr("+v1"),
		Snapshot:    ptr("Persona v1"),
		EditedBy:    "agent",
	})
	if err != nil {
		t.Fatalf("UpsertPersona v1: %v", err)
	}
	if first.Document == nil || first.Document.Version != 1 ||
		first.Document.Profile != "default" || len(first.Document.ID) != 18 {
		t.Fatalf("v1 document = %+v", first.Document)
	}
	if first.History == nil || first.History.PreviousVersion != nil ||
		first.History.NextVersion == nil || *first.History.NextVersion != 1 {
		t.Fatalf("v1 history = %+v", first.History)
	}

	latest, err := alice.GetPersona(ctx, "")
	if err != nil || latest == nil || latest.Version != 1 {
		t.Fatalf("GetPersona v1 = (%+v, %v)", latest, err)
	}
	if other, err := bob.GetPersona(ctx, "default"); err != nil || other != nil {
		t.Fatalf("bob GetPersona = (%+v, %v), want nil, nil", other, err)
	}

	second, err := alice.UpsertPersona(ctx, store.UpsertPersonaParams{
		Persona:       "Persona v2",
		Tagline:       store.SetOptional(ptr("Tagline v2")),
		MetadataPatch: map[string]any{"b": float64(2)},
		DiffPersona:   ptr("+v2"),
	})
	if err != nil {
		t.Fatalf("UpsertPersona v2: %v", err)
	}
	if second.Document == nil || second.Document.Version != 2 {
		t.Fatalf("v2 document = %+v", second.Document)
	}
	if len(second.Document.MemoryIDs) != 1 || second.Document.MemoryIDs[0] != "mem_1" ||
		len(second.Document.SourceIDs) != 1 || second.Document.SourceIDs[0] != "tpc_1" {
		t.Fatalf("v2 inherited ids = %+v / %+v", second.Document.MemoryIDs, second.Document.SourceIDs)
	}
	if second.Document.Metadata["a"] != float64(1) || second.Document.Metadata["b"] != float64(2) {
		t.Fatalf("v2 metadata = %#v", second.Document.Metadata)
	}
	if second.History == nil || second.History.PreviousVersion == nil ||
		*second.History.PreviousVersion != 1 || second.History.NextVersion == nil ||
		*second.History.NextVersion != 2 {
		t.Fatalf("v2 history = %+v", second.History)
	}

	unchanged, err := alice.UpsertPersona(ctx, store.UpsertPersonaParams{
		Persona: "Persona v2",
	})
	if err != nil {
		t.Fatalf("UpsertPersona unchanged: %v", err)
	}
	if unchanged.Document.Version != 2 || unchanged.History != nil {
		t.Fatalf("unchanged upsert = %+v", unchanged)
	}

	versions, err := alice.ListPersonaVersions(ctx, 50, "")
	if err != nil {
		t.Fatalf("ListPersonaVersions: %v", err)
	}
	if len(versions) != 2 || versions[0].NextVersion == nil ||
		*versions[0].NextVersion != 2 {
		t.Fatalf("versions = %+v", versions)
	}
	if bobVersions, err := bob.ListPersonaVersions(ctx, 50, ""); err != nil || len(bobVersions) != 0 {
		t.Fatalf("bob versions = (%d, %v)", len(bobVersions), err)
	}

	restored, err := alice.RestorePersonaVersion(ctx, first.History.ID)
	if err != nil {
		t.Fatalf("RestorePersonaVersion: %v", err)
	}
	if restored.Version != 3 || restored.Persona == nil || *restored.Persona != "Persona v1" ||
		restored.Tagline == nil || *restored.Tagline != "Tagline v1" {
		t.Fatalf("restored document = %+v", restored)
	}
	if restored.Metadata["b"] != float64(2) {
		t.Fatalf("restore should inherit current metadata: %#v", restored.Metadata)
	}
	versions, err = alice.ListPersonaVersions(ctx, 50, "")
	if err != nil || len(versions) != 3 {
		t.Fatalf("versions after restore = (%d, %v)", len(versions), err)
	}
	if versions[0].PreviousVersion == nil || *versions[0].PreviousVersion != 2 ||
		versions[0].NextVersion == nil || *versions[0].NextVersion != 3 {
		t.Fatalf("restored version history = %+v", versions[0])
	}
	if _, err := bob.RestorePersonaVersion(ctx, first.History.ID); !errors.Is(err, store.ErrPersonaVersionNotFound) {
		t.Fatalf("bob restore error = %v, want ErrPersonaVersionNotFound", err)
	}

	execSQL(t, `INSERT INTO user_memory_persona_document_histories
		(id, user_id, persona_id, profile, previous_version, next_version)
		VALUES ('missing_snapshot_history', 'alice', $1, 'default', 3, 4)`,
		restored.ID)
	if _, err := alice.RestorePersonaVersion(ctx, "missing_snapshot_history"); !errors.Is(err, store.ErrPersonaSnapshotMissing) {
		t.Fatalf("missing snapshot error = %v, want ErrPersonaSnapshotMissing", err)
	}

	if deleted, err := alice.DeletePersona(ctx, ""); err != nil || !deleted {
		t.Fatalf("DeletePersona = (%v, %v), want true, nil", deleted, err)
	}
	if latest, err := alice.GetPersona(ctx, ""); err != nil || latest != nil {
		t.Fatalf("GetPersona after delete = (%+v, %v), want nil, nil", latest, err)
	}
	var historyCount int
	if err := testDB.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM user_memory_persona_document_histories WHERE user_id = 'alice'`,
	).Scan(&historyCount); err != nil {
		t.Fatalf("count histories: %v", err)
	}
	if historyCount != 0 {
		t.Fatalf("history count after delete = %d, want 0", historyCount)
	}
	if deleted, err := alice.DeletePersona(ctx, ""); err != nil || deleted {
		t.Fatalf("second DeletePersona = (%v, %v), want false, nil", deleted, err)
	}
}

func TestUserMemoryStoreContextStoriesScopeAndEvidence(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertAgent(t, "agt1", "alice")

	baseTime := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	clock := fixedUserMemoryClock(baseTime)
	personal := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "alice",
		Clock:  clock,
	})
	workspaceID := "ws1"
	wsStore := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID:      "alice",
		WorkspaceID: &workspaceID,
		Clock:       clock,
	})
	agentID := "agt1"
	agentStore := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID:      "alice",
		WorkspaceID: &workspaceID,
		AgentID:     &agentID,
		Clock:       clock,
	})
	bob := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "bob",
		Clock:  clock,
	})
	ctx := testContext(t)

	synthesizedAt := baseTime
	lastEvidenceAt := baseTime.Add(time.Hour)
	contextMemory, contextRecord, err := personal.CreateContextMemory(ctx, store.CreateUserMemoryContextInput{
		Base: store.CreateUserMemoryInput{
			Title: ptr("Synthesized context"),
		},
		Title:          ptr("Story context"),
		CurrentStatus:  ptr("active"),
		Now:            ptr("Current state"),
		NextSteps:      []string{"step-1"},
		OpenQuestions:  []string{"question-1"},
		FirstSeenAt:    &synthesizedAt,
		LastEvidenceAt: &lastEvidenceAt,
		SynthesizedAt:  &synthesizedAt,
	})
	if err != nil {
		t.Fatalf("create story context: %v", err)
	}
	legacyMemory, legacyContext, err := personal.CreateContextMemory(ctx, store.CreateUserMemoryContextInput{
		Base: store.CreateUserMemoryInput{
			Title: ptr("Legacy context"),
		},
		Title: ptr("Legacy child"),
	})
	if err != nil {
		t.Fatalf("create legacy context: %v", err)
	}
	_ = legacyMemory

	insertDossier := func(id, workspaceID, agentID, title string, activityCount int) {
		t.Helper()
		var ws, agent sql.NullString
		if workspaceID != "" {
			ws = sql.NullString{String: workspaceID, Valid: true}
		}
		if agentID != "" {
			agent = sql.NullString{String: agentID, Valid: true}
		}
		execSQL(t, `INSERT INTO user_memories_dossiers
			(id, context_id, user_id, workspace_id, agent_id, title, summary,
			 status, first_seen_at, last_evidence_at, activity_count, visibility)
			VALUES ($1, $2, 'alice', $3, $4, $5, $5, 'active', $6, $6, $7, 'private')`,
			id, contextRecord.ID, ws, agent, title, baseTime, activityCount)
	}
	insertDossier("dossier_personal", "", "", "Personal dossier", 1)
	insertDossier("dossier_workspace", "ws1", "", "Workspace dossier", 2)
	insertDossier("dossier_agent", "ws1", "agt1", "Agent dossier", 3)

	execSQL(t, `INSERT INTO topics (id, user_id, title, agent_id)
		VALUES ('tpc_story', 'alice', 'Source topic', 'agt1')`)

	createEvidence := func(title, dossierID string) {
		t.Helper()
		_, _, err := personal.CreateActivityMemory(ctx, store.CreateUserMemoryActivityInput{
			Base: store.CreateUserMemoryInput{
				Title: ptr(title),
			},
			Type:       "meeting",
			Status:     "completed",
			Narrative:  ptr("Evidence narrative"),
			DossierID:  ptr(dossierID),
			Metadata:   map[string]any{"sourceId": "tpc_story", "sourceType": "chat_topic"},
			CapturedAt: &lastEvidenceAt,
		})
		if err != nil {
			t.Fatalf("create evidence %s: %v", title, err)
		}
	}
	createEvidence("Personal evidence", "dossier_personal")
	createEvidence("Workspace evidence", "dossier_workspace")
	createEvidence("Agent evidence", "dossier_agent")

	for _, tc := range []struct {
		name            string
		store           *store.UserMemoryStore
		dossierCount    int
		evidenceCount   int
		expectedDossier string
	}{
		{
			name:            "personal",
			store:           personal,
			dossierCount:    1,
			evidenceCount:   1,
			expectedDossier: "dossier_personal",
		},
		{
			name:            "workspace",
			store:           wsStore,
			dossierCount:    1,
			evidenceCount:   2,
			expectedDossier: "dossier_workspace",
		},
		{
			name:            "agent",
			store:           agentStore,
			dossierCount:    1,
			evidenceCount:   3,
			expectedDossier: "dossier_agent",
		},
	} {
		list, err := tc.store.ListContextStories(ctx)
		if err != nil {
			t.Fatalf("%s ListContextStories: %v", tc.name, err)
		}
		if len(list.Stories) != 1 || list.LegacyCount != 1 || list.LegacyCap != 100 {
			t.Fatalf("%s story list = %+v", tc.name, list)
		}
		summary := list.Stories[0]
		if summary.DossierCount != tc.dossierCount || summary.EvidenceCount != tc.evidenceCount {
			t.Fatalf("%s summary = %+v", tc.name, summary)
		}
		story, err := tc.store.GetContextStory(ctx, contextRecord.ID)
		if err != nil || story == nil {
			t.Fatalf("%s GetContextStory = (%+v, %v)", tc.name, story, err)
		}
		if len(story.Dossiers) != 1 || story.Dossiers[0].ID != tc.expectedDossier ||
			len(story.Dossiers[0].Evidence) != 1 {
			t.Fatalf("%s story dossiers = %+v", tc.name, story.Dossiers)
		}
		evidence := story.Dossiers[0].Evidence[0]
		if evidence.SourceTopicID == nil || *evidence.SourceTopicID != "tpc_story" ||
			evidence.SourceTopicTitle == nil || *evidence.SourceTopicTitle != "Source topic" ||
			evidence.SourceAgentID == nil || *evidence.SourceAgentID != "agt1" {
			t.Fatalf("%s evidence source = %+v", tc.name, evidence)
		}
	}

	if story, err := personal.GetContextStory(ctx, *legacyContext.UserMemoryID); err != nil || story != nil {
		t.Fatalf("legacy GetContextStory = (%+v, %v), want nil, nil", story, err)
	}
	if story, err := personal.GetContextStory(ctx, "missing_story"); err != nil || story != nil {
		t.Fatalf("missing GetContextStory = (%+v, %v), want nil, nil", story, err)
	}
	if story, err := bob.GetContextStory(ctx, contextRecord.ID); err != nil || story != nil {
		t.Fatalf("bob GetContextStory = (%+v, %v), want nil, nil", story, err)
	}
	if list, err := bob.ListContextStories(ctx); err != nil || len(list.Stories) != 0 || list.LegacyCount != 0 {
		t.Fatalf("bob ListContextStories = (%+v, %v)", list, err)
	}
	_ = contextMemory
}

func TestUserMemoryStoreDeleteAllAndExtractionTask(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	baseTime := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	clock := fixedUserMemoryClock(baseTime)
	alice := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "alice",
		Clock:  clock,
	})
	bob := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "bob",
		Clock:  clock,
	})
	ctx := testContext(t)

	aliceMemory, err := alice.CreateMemory(ctx, store.CreateUserMemoryInput{MemoryLayer: ptr("context")})
	if err != nil {
		t.Fatalf("create alice memory: %v", err)
	}
	bobMemory, err := bob.CreateMemory(ctx, store.CreateUserMemoryInput{MemoryLayer: ptr("context")})
	if err != nil {
		t.Fatalf("create bob memory: %v", err)
	}
	if _, err := alice.UpsertPersona(ctx, store.UpsertPersonaParams{
		Persona:  "alice persona",
		Snapshot: ptr("alice persona"),
	}); err != nil {
		t.Fatalf("alice persona: %v", err)
	}
	if _, err := bob.UpsertPersona(ctx, store.UpsertPersonaParams{
		Persona:  "bob persona",
		Snapshot: ptr("bob persona"),
	}); err != nil {
		t.Fatalf("bob persona: %v", err)
	}

	execSQL(t, `INSERT INTO topics (id, user_id, title, metadata)
		VALUES
			('tpc_alice', 'alice', 'Alice topic',
			 '{"userMemoryExtractStatus":"completed","userMemoryExtractRunState":{"cursor":1}}'::jsonb),
			('tpc_bob', 'bob', 'Bob topic',
			 '{"userMemoryExtractStatus":"completed","userMemoryExtractRunState":{"cursor":2}}'::jsonb)`)

	execSQL(t, `INSERT INTO async_tasks (id, type, status, user_id, created_at, metadata)
		VALUES ('11111111-1111-4111-8111-111111111111',
			'user_memory_extraction:chat_topic', 'processing', 'alice', $1,
			'{"progress":{"completedTopics":1,"totalTopics":4}}'::jsonb)`,
		baseTime)

	task, err := alice.FindMemoryExtractionTask(ctx, "")
	if err != nil || task == nil || task.ID != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("FindMemoryExtractionTask active = (%+v, %v)", task, err)
	}
	byID, err := alice.FindMemoryExtractionTask(ctx, "11111111-1111-4111-8111-111111111111")
	if err != nil || byID == nil || byID.ID != task.ID {
		t.Fatalf("FindMemoryExtractionTask by id = (%+v, %v)", byID, err)
	}
	if other, err := bob.FindMemoryExtractionTask(ctx, ""); err != nil || other != nil {
		t.Fatalf("bob FindMemoryExtractionTask = (%+v, %v), want nil, nil", other, err)
	}
	if err := alice.UpdateMemoryExtractionTask(ctx, task.ID, store.AsyncTaskStatusError, map[string]any{
		"name": "TaskTimeout",
		"body": map[string]any{"detail": "timed out"},
	}); err != nil {
		t.Fatalf("UpdateMemoryExtractionTask: %v", err)
	}
	updated, err := alice.FindMemoryExtractionTask(ctx, task.ID)
	if err != nil || updated == nil || updated.Status != store.AsyncTaskStatusError {
		t.Fatalf("updated task = (%+v, %v)", updated, err)
	}
	if errObj, ok := updated.Error.(map[string]any); !ok || errObj["name"] != "TaskTimeout" {
		t.Fatalf("updated task error = %#v", updated.Error)
	}
	if active, err := alice.FindMemoryExtractionTask(ctx, ""); err != nil || active != nil {
		t.Fatalf("active task after error = (%+v, %v), want nil, nil", active, err)
	}

	deleted, err := alice.DeleteAllMemories(ctx)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteAllMemories = (%d, %v), want 1", deleted, err)
	}
	if found, err := alice.FindMemoryByID(ctx, aliceMemory.ID); err != nil || found != nil {
		t.Fatalf("alice memory after DeleteAll = (%+v, %v)", found, err)
	}
	if persona, err := alice.GetPersona(ctx, ""); err != nil || persona != nil {
		t.Fatalf("alice persona after DeleteAll = (%+v, %v)", persona, err)
	}
	if found, err := bob.FindMemoryByID(ctx, bobMemory.ID); err != nil || found == nil {
		t.Fatalf("bob memory after alice DeleteAll = (%+v, %v)", found, err)
	}
	if persona, err := bob.GetPersona(ctx, ""); err != nil || persona == nil {
		t.Fatalf("bob persona after alice DeleteAll = (%+v, %v)", persona, err)
	}

	var aliceStatus, aliceRunState, bobStatus string
	if err := testDB.QueryRowContext(
		ctx,
		`SELECT metadata ->> 'userMemoryExtractStatus',
		        metadata -> 'userMemoryExtractRunState',
		        (SELECT metadata ->> 'userMemoryExtractStatus' FROM topics WHERE id = 'tpc_bob')
		 FROM topics WHERE id = 'tpc_alice'`,
	).Scan(&aliceStatus, &aliceRunState, &bobStatus); err != nil {
		t.Fatalf("read topic metadata: %v", err)
	}
	if aliceStatus != "pending" || aliceRunState != "{}" || bobStatus != "completed" {
		t.Fatalf("topic metadata after DeleteAll = (%q, %q, %q)", aliceStatus, aliceRunState, bobStatus)
	}
}
