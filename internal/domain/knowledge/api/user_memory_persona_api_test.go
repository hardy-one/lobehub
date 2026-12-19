package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func TestUserMemoryServicePersonaExtractionAndDeleteAll(t *testing.T) {
	resetUserMemoryDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")

	baseTime := time.Date(2026, 9, 10, 11, 12, 13, 0, time.UTC)
	historyV1 := baseTime.Add(time.Minute)
	historyV2 := baseTime.Add(2 * time.Minute)
	historyMissing := baseTime.Add(3 * time.Minute)
	execSQL(t, `INSERT INTO user_memory_persona_documents
		(id, user_id, profile, tagline, persona, memory_ids, source_ids, metadata,
		 version, captured_at, accessed_at, created_at, updated_at)
		VALUES ('persona_doc', 'alice', 'default', 'Tagline V2', 'Persona V2',
		        '["mem_1"]'::jsonb, '["tpc_1"]'::jsonb, '{"a":1}'::jsonb,
		        2, $1, $1, $1, $1)`,
		baseTime)
	execSQL(t, `INSERT INTO user_memory_persona_document_histories
		(id, user_id, persona_id, profile, snapshot_persona, snapshot_tagline,
		 previous_version, next_version, created_at)
		VALUES
			('hist_v1', 'alice', 'persona_doc', 'default', 'Persona V1', 'Tagline V1', NULL, 1, $1),
			('hist_v2', 'alice', 'persona_doc', 'default', 'Persona V2', 'Tagline V2', 1, 2, $2),
			('hist_missing', 'alice', 'persona_doc', 'default', NULL, NULL, 2, 3, $3)`,
		historyV1, historyV2, historyMissing)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	handler := api.NewUserMemoryHandler(testDB)
	alice := startUserMemoryServer(t, handler, browserActor(t, "alice", ""))
	bob := startUserMemoryServer(t, handler, browserActor(t, "bob", ""))
	aliceWS := startUserMemoryServer(t, handler, browserActor(t, "alice", "ws1"))

	persona, err := alice.client.GetPersona(ctx, connect.NewRequest(&knowledgev1.GetPersonaRequest{}))
	if err != nil || persona.Msg.GetPersona() == nil {
		t.Fatalf("GetPersona: (%+v, %v)", persona.Msg, err)
	}
	gotPersona := persona.Msg.GetPersona()
	if gotPersona.GetVersion() != 2 || gotPersona.GetPersona() != "Persona V2" ||
		gotPersona.GetTagline() != "Tagline V2" ||
		len(gotPersona.GetMemoryIds()) != 1 || gotPersona.GetMemoryIds()[0] != "mem_1" ||
		gotPersona.GetMetadata().AsMap()["a"] != float64(1) {
		t.Fatalf("GetPersona = %+v", gotPersona)
	}
	if bobPersona, err := bob.client.GetPersona(ctx, connect.NewRequest(&knowledgev1.GetPersonaRequest{})); err != nil ||
		bobPersona.Msg.GetPersona() != nil {
		t.Fatalf("bob GetPersona = (%+v, %v)", bobPersona.Msg, err)
	}
	if wsPersona, err := aliceWS.client.GetPersona(ctx, connect.NewRequest(&knowledgev1.GetPersonaRequest{})); err != nil ||
		wsPersona.Msg.GetPersona().GetPersona() != "Persona V2" {
		t.Fatalf("workspace GetPersona = (%+v, %v)", wsPersona.Msg, err)
	}

	versions, err := alice.client.ListPersonaVersions(ctx, connect.NewRequest(&knowledgev1.ListPersonaVersionsRequest{}))
	if err != nil || len(versions.Msg.GetVersions()) != 3 {
		t.Fatalf("ListPersonaVersions = (%+v, %v)", versions.Msg, err)
	}
	if versions.Msg.GetVersions()[0].GetId() != "hist_missing" ||
		versions.Msg.GetVersions()[1].GetNextVersion() != 2 {
		t.Fatalf("ordered versions = %+v", versions.Msg.GetVersions())
	}

	_, err = aliceWS.client.ListPersonaVersions(ctx, connect.NewRequest(&knowledgev1.ListPersonaVersionsRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.client.DeletePersona(ctx, connect.NewRequest(&knowledgev1.DeletePersonaRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.client.RestorePersonaVersion(ctx, connect.NewRequest(&knowledgev1.RestorePersonaVersionRequest{
		HistoryId: "hist_v1",
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	restored, err := alice.client.RestorePersonaVersion(ctx, connect.NewRequest(&knowledgev1.RestorePersonaVersionRequest{
		HistoryId: "hist_v1",
	}))
	if err != nil || restored.Msg.GetPersonaVersion() != 3 {
		t.Fatalf("RestorePersonaVersion = (%+v, %v)", restored.Msg, err)
	}
	personaAfterRestore, err := alice.client.GetPersona(ctx, connect.NewRequest(&knowledgev1.GetPersonaRequest{}))
	if err != nil || personaAfterRestore.Msg.GetPersona().GetVersion() != 3 ||
		personaAfterRestore.Msg.GetPersona().GetPersona() != "Persona V1" ||
		personaAfterRestore.Msg.GetPersona().GetTagline() != "Tagline V1" {
		t.Fatalf("persona after restore = (%+v, %v)", personaAfterRestore.Msg, err)
	}

	_, err = alice.client.RestorePersonaVersion(ctx, connect.NewRequest(&knowledgev1.RestorePersonaVersionRequest{
		HistoryId: "hist_missing",
	}))
	snapshotErr := requireCode(t, err, connect.CodeFailedPrecondition)
	if snapshotErr.Message() != "Persona version snapshot is unavailable" {
		t.Fatalf("snapshot error message = %q", snapshotErr.Message())
	}
	_, err = alice.client.RestorePersonaVersion(ctx, connect.NewRequest(&knowledgev1.RestorePersonaVersionRequest{
		HistoryId: "does_not_exist",
	}))
	notFoundErr := requireCode(t, err, connect.CodeNotFound)
	if notFoundErr.Message() != "Persona version was not found" {
		t.Fatalf("missing version message = %q", notFoundErr.Message())
	}
	_, err = bob.client.RestorePersonaVersion(ctx, connect.NewRequest(&knowledgev1.RestorePersonaVersionRequest{
		HistoryId: "hist_v1",
	}))
	requireCode(t, err, connect.CodeNotFound)

	if deleted, err := alice.client.DeletePersona(ctx, connect.NewRequest(&knowledgev1.DeletePersonaRequest{})); err != nil ||
		!deleted.Msg.GetSuccess() {
		t.Fatalf("DeletePersona = (%+v, %v)", deleted.Msg, err)
	}
	if missing, err := alice.client.GetPersona(ctx, connect.NewRequest(&knowledgev1.GetPersonaRequest{})); err != nil ||
		missing.Msg.GetPersona() != nil {
		t.Fatalf("GetPersona after delete = (%+v, %v)", missing.Msg, err)
	}

	// Extraction task: timeout transition + explicit task lookup.
	timedOutCreatedAt := time.Now().UTC().Add(-31 * time.Minute)
	execSQL(t, `INSERT INTO async_tasks (id, type, status, user_id, created_at, metadata)
		VALUES ('11111111-1111-4111-8111-111111111111',
			'user_memory_extraction:chat_topic', 'processing', 'alice', $1,
			'{"progress":{"completedTopics":1,"totalTopics":6},"source":"chat_topic"}'::jsonb)`,
		timedOutCreatedAt)

	task, err := alice.client.GetMemoryExtractionTask(ctx, connect.NewRequest(&knowledgev1.GetMemoryExtractionTaskRequest{}))
	if err != nil || task.Msg.GetTask() == nil {
		t.Fatalf("GetMemoryExtractionTask active: (%+v, %v)", task.Msg, err)
	}
	gotTask := task.Msg.GetTask()
	if gotTask.GetId() != "11111111-1111-4111-8111-111111111111" ||
		gotTask.GetStatus() != "error" ||
		gotTask.GetMetadata().AsMap()["progress"].(map[string]any)["totalTopics"] != float64(6) {
		t.Fatalf("timed-out task = %+v", gotTask)
	}
	detailValue := gotTask.GetError().AsMap()["body"].(map[string]any)["detail"].(string)
	if !strings.Contains(detailValue, "timed out after 30 minutes for 6 topics") {
		t.Fatalf("timeout error detail = %q", detailValue)
	}

	execSQL(t, `INSERT INTO async_tasks (id, type, status, user_id, created_at, metadata)
		VALUES ('22222222-2222-4222-8222-222222222222',
			'user_memory_extraction:chat_topic', 'pending', 'alice', $1,
			'{"progress":{"completedTopics":2,"totalTopics":null},"range":{"from":"2024-01-01"},"source":"chat_topic"}'::jsonb)`,
		time.Now().UTC())
	explicit, err := alice.client.GetMemoryExtractionTask(ctx, connect.NewRequest(&knowledgev1.GetMemoryExtractionTaskRequest{
		TaskId: stringPointer("22222222-2222-4222-8222-222222222222"),
	}))
	if err != nil || explicit.Msg.GetTask().GetStatus() != "pending" ||
		explicit.Msg.GetTask().GetMetadata().AsMap()["progress"].(map[string]any)["completedTopics"] != float64(2) {
		t.Fatalf("explicit task = (%+v, %v)", explicit.Msg, err)
	}
	if bobTask, err := bob.client.GetMemoryExtractionTask(ctx, connect.NewRequest(&knowledgev1.GetMemoryExtractionTaskRequest{})); err != nil ||
		bobTask.Msg.GetTask() != nil {
		t.Fatalf("bob extraction task = (%+v, %v)", bobTask.Msg, err)
	}

	// DeleteAll resets topics and removes memories/persona.
	created, err := alice.client.CreateMemory(ctx, connect.NewRequest(&knowledgev1.CreateMemoryRequest{
		Memory: &knowledgev1.UserMemoryBaseInput{
			MemoryLayer: memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
			Title:       stringPointer("To delete"),
		},
	}))
	if err != nil {
		t.Fatalf("create memory before DeleteAll: %v", err)
	}
	execSQL(t, `INSERT INTO topics (id, user_id, title, metadata)
		VALUES ('tpc_delete', 'alice', 'Delete topic',
		 '{"userMemoryExtractStatus":"completed","userMemoryExtractRunState":{"cursor":3}}'::jsonb)`)
	deleted, err := alice.client.DeleteAll(ctx, connect.NewRequest(&knowledgev1.DeleteAllRequest{}))
	if err != nil || !deleted.Msg.GetSuccess() || deleted.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteAll = (%+v, %v)", deleted.Msg, err)
	}
	_, err = alice.client.GetMemory(ctx, connect.NewRequest(&knowledgev1.GetMemoryRequest{Id: created.Msg.GetMemory().GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	var status, runState string
	if err := testDB.QueryRowContext(
		ctx,
		`SELECT metadata ->> 'userMemoryExtractStatus',
		        metadata -> 'userMemoryExtractRunState'
		 FROM topics WHERE id = 'tpc_delete'`,
	).Scan(&status, &runState); err != nil {
		t.Fatalf("read topic after DeleteAll: %v", err)
	}
	if status != "pending" || runState != "{}" {
		t.Fatalf("topic after DeleteAll = (%q, %q)", status, runState)
	}
}
