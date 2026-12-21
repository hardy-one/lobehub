package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

func resetGenerationTables(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, table := range []string{
		"messages", "generations", "files", "generation_batches", "generation_topics",
		"async_tasks", "agents", "topics", "workspaces", "users",
	} {
		if _, err := storeTestPool.Exec(ctx, "DELETE FROM "+table); err != nil {
			t.Fatalf("delete %s: %v", table, err)
		}
	}
}

func TestGenerationStoreAsyncTasksAndTopics(t *testing.T) {
	resetGenerationTables(t)
	seedUser(t, "user_a")
	seedUser(t, "user_b")
	seedWorkspace(t, "ws_1", "user_a")

	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	personal := store.NewGenerationStore(
		storeTestSQLDB, store.NewScope("user_a", ""), store.WithClock(func() time.Time { return now }))
	team := store.NewGenerationStore(
		storeTestSQLDB, store.NewScope("user_a", "ws_1"), store.WithClock(func() time.Time { return now }))
	otherMember := store.NewGenerationStore(
		storeTestSQLDB, store.NewScope("user_b", "ws_1"), store.WithClock(func() time.Time { return now }))

	// Async tasks: timeout detection, lookup and list.
	oldTaskID := "11111111-1111-1111-1111-111111111111"
	recentTaskID := "22222222-2222-2222-2222-222222222222"
	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO async_tasks (id, type, status, user_id, metadata, created_at)
		VALUES ($1, 'image_generation', 'pending', 'user_a', '{"requestedModelId":"routed-1"}', $2),
		       ($3, 'video_generation', 'processing', 'user_a', '{}', $4)`,
		oldTaskID, now.Add(-10*time.Minute), recentTaskID, now); err != nil {
		t.Fatalf("seed async tasks: %v", err)
	}
	if err := personal.CheckTimeoutTasks(t.Context(), []string{oldTaskID, recentTaskID}); err != nil {
		t.Fatalf("check timeout tasks: %v", err)
	}
	oldTask, err := personal.GetAsyncTask(t.Context(), oldTaskID)
	if err != nil || oldTask == nil {
		t.Fatalf("get old task: (%v, %v)", oldTask, err)
	}
	if oldTask.Status == nil || *oldTask.Status != "error" {
		t.Fatalf("old task status = %v, want error", oldTask.Status)
	}
	if oldTask.Error["name"] != "TaskTimeout" {
		t.Fatalf("old task error = %v", oldTask.Error)
	}
	recentTask, err := personal.GetAsyncTask(t.Context(), recentTaskID)
	if err != nil || recentTask == nil {
		t.Fatalf("get recent task: (%v, %v)", recentTask, err)
	}
	if recentTask.Status == nil || *recentTask.Status != "processing" {
		t.Fatalf("recent task status = %v, want processing", recentTask.Status)
	}
	if got, err := otherMember.GetAsyncTask(t.Context(), recentTaskID); err != nil || got != nil {
		t.Fatalf("other user read async task: (%v, %v)", got, err)
	}
	tasks, err := personal.ListAsyncTasksByType(t.Context(), "image_generation")
	if err != nil || len(tasks) != 1 || tasks[0].ID != oldTaskID {
		t.Fatalf("list async tasks by type = (%v, %v)", tasks, err)
	}

	// Topics: create defaults, list visibility, update, visibility flip.
	created, err := team.CreateGenerationTopic(t.Context(), store.TopicCreateInput{
		Title: "  My topic  ", Type: "",
	})
	if err != nil {
		t.Fatalf("create team topic: %v", err)
	}
	if !strings.HasPrefix(created.ID, "gt_") {
		t.Fatalf("topic id = %q, want gt_ prefix", created.ID)
	}
	if created.Type != core.TopicTypeImage || created.Visibility != core.VisibilityPrivate {
		t.Fatalf("team topic defaults = type %q visibility %q", created.Type, created.Visibility)
	}
	publicTopic, err := team.CreateGenerationTopic(t.Context(), store.TopicCreateInput{
		Title: "Public", Type: core.TopicTypeVideo, Visibility: core.VisibilityPublic,
	})
	if err != nil {
		t.Fatalf("create public topic: %v", err)
	}
	personalTopic, err := personal.CreateGenerationTopic(t.Context(), store.TopicCreateInput{
		Title: "Personal",
	})
	if err != nil {
		t.Fatalf("create personal topic: %v", err)
	}
	if personalTopic.Visibility != core.VisibilityPublic {
		t.Fatalf("personal topic visibility = %q", personalTopic.Visibility)
	}

	// Another workspace member sees only the public topic.
	memberTopics, err := otherMember.ListGenerationTopics(t.Context(), "")
	if err != nil {
		t.Fatalf("list member topics: %v", err)
	}
	if len(memberTopics) != 1 || memberTopics[0].ID != publicTopic.ID {
		t.Fatalf("member topics = %+v", memberTopics)
	}
	videoTopics, err := team.ListGenerationTopics(t.Context(), core.TopicTypeVideo)
	if err != nil || len(videoTopics) != 1 || videoTopics[0].ID != publicTopic.ID {
		t.Fatalf("video topics = (%v, %v)", videoTopics, err)
	}

	updated, err := team.UpdateGenerationTopic(
		t.Context(), created.ID, store.Some[*string](strPtr("Renamed")))
	if err != nil {
		t.Fatalf("update topic: %v", err)
	}
	if updated.Title == nil || *updated.Title != "Renamed" {
		t.Fatalf("updated title = %v", updated.Title)
	}
	if _, err := otherMember.UpdateGenerationTopic(
		t.Context(), created.ID, store.Some[*string](strPtr("Hijack"))); err != store.ErrNotFound {
		t.Fatalf("other member update err = %v, want ErrNotFound", err)
	}

	flipped, err := team.SetGenerationTopicVisibility(
		t.Context(), created.ID, core.VisibilityPublic, core.VisibilityPrivate)
	if err != nil || !flipped {
		t.Fatalf("flip visibility = (%v, %v)", flipped, err)
	}
	again, err := team.SetGenerationTopicVisibility(
		t.Context(), created.ID, core.VisibilityPublic, core.VisibilityPrivate)
	if err != nil || again {
		t.Fatalf("idempotent flip = (%v, %v), want false", again, err)
	}
	if got, err := otherMember.GetGenerationTopic(t.Context(), created.ID); err != nil || got == nil {
		t.Fatalf("member should now see public topic: (%v, %v)", got, err)
	}
}

func TestGenerationStoreBatchesAndStatus(t *testing.T) {
	resetGenerationTables(t)
	seedUser(t, "user_a")
	seedUser(t, "user_b")
	seedWorkspace(t, "ws_1", "user_a")

	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	personal := store.NewGenerationStore(
		storeTestSQLDB, store.NewScope("user_a", ""), store.WithClock(func() time.Time { return now }))
	team := store.NewGenerationStore(
		storeTestSQLDB, store.NewScope("user_a", "ws_1"), store.WithClock(func() time.Time { return now }))

	successTaskID := "33333333-3333-3333-3333-333333333333"
	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO async_tasks (id, type, status, user_id, metadata, created_at)
		VALUES ($1, 'image_generation', 'success', 'user_a',
		        '{"requestedModelId":"routed-1","previousGenerationId":"gen-prev"}', $2)`,
		successTaskID, now); err != nil {
		t.Fatalf("seed success async task: %v", err)
	}
	topicImage, err := personal.CreateGenerationTopic(t.Context(), store.TopicCreateInput{Title: "Image"})
	if err != nil {
		t.Fatalf("create image topic: %v", err)
	}
	topicVideo, err := team.CreateGenerationTopic(t.Context(), store.TopicCreateInput{
		Title: "Video", Type: core.TopicTypeVideo, Visibility: core.VisibilityPublic,
	})
	if err != nil {
		t.Fatalf("create video topic: %v", err)
	}

	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO generation_batches (
			id, user_id, workspace_id, generation_topic_id, provider, model, prompt,
			width, height, config, created_at, updated_at
		) VALUES
			('gb_img_0', 'user_a', NULL, $1, 'openai', 'gpt-image-1', 'older',
			 512, 512, '{}', $5, $5),
			('gb_img_1', 'user_a', NULL, $1, 'openai', 'gpt-image-1', 'cat',
			 512, 512, '{"imageUrl":"files/ref.png"}', $2, $2),
			('gb_vid_1', 'user_a', 'ws_1', $3, 'fal', 'video-model', 'dog',
			 1024, 576, '{"endImageUrl":"files/end.png"}', $4, $4)`,
		topicImage.ID, now.Add(-2*time.Hour), topicVideo.ID, now.Add(-1*time.Hour), now.Add(-3*time.Hour)); err != nil {
		t.Fatalf("seed batches: %v", err)
	}
	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO files (id, user_id, file_type, name, size, url)
		VALUES ('file_1', 'user_a', 'image/png', 'out.png', 10, 'files/out.png')`); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO generations (
			id, user_id, workspace_id, generation_batch_id, async_task_id,
			file_id, seed, asset, created_at, updated_at
		) VALUES
			('gen_1', 'user_a', NULL, 'gb_img_1', $1, 'file_1', 42,
			 '{"type":"image","url":"files/out.png","thumbnailUrl":"files/thumb.png"}',
			 $2, $2),
			('gen_2', 'user_a', 'ws_1', 'gb_vid_1', NULL, NULL, NULL,
			 '{"type":"video","url":"files/vid.mp4"}', $3, $3)`,
		successTaskID, now.Add(-2*time.Hour), now.Add(-1*time.Hour)); err != nil {
		t.Fatalf("seed generations: %v", err)
	}

	found, err := personal.FindGenerationByID(t.Context(), "gen_1")
	if err != nil || found == nil {
		t.Fatalf("find generation: (%v, %v)", found, err)
	}
	if found.Task.Status == nil || *found.Task.Status != "success" {
		t.Fatalf("generation task status = %v", found.Task.Status)
	}
	if found.Asset["url"] != "files/out.png" {
		t.Fatalf("generation asset = %v", found.Asset)
	}
	if got, err := team.FindGenerationByID(t.Context(), "gen_1"); err != nil || got != nil {
		t.Fatalf("team read personal generation: (%v, %v)", got, err)
	}

	batches, err := personal.ListGenerationBatchesByTopic(t.Context(), topicImage.ID)
	if err != nil || len(batches) != 2 {
		t.Fatalf("batches by topic = (%v, %v)", batches, err)
	}
	if batches[0].ID != "gb_img_0" || batches[1].ID != "gb_img_1" {
		t.Fatalf("batch order = %q, %q", batches[0].ID, batches[1].ID)
	}
	if len(batches[1].Generations) != 1 || batches[1].Generations[0].ID != "gen_1" {
		t.Fatalf("batch generations = %+v", batches[1].Generations)
	}
	if batches[1].Creator == nil || batches[1].Creator.ID != "user_a" {
		t.Fatalf("batch creator = %+v", batches[1].Creator)
	}

	// Recent batches: newest first, cursor paging and type filter.
	recent, next, err := personal.ListRecentGenerationBatches(t.Context(), nil, 1, "")
	if err != nil {
		t.Fatalf("recent batches: %v", err)
	}
	if len(recent) != 1 || recent[0].ID != "gb_img_1" || next == nil {
		t.Fatalf("recent page 1 = (%+v, %+v)", recent, next)
	}
	secondPage, next2, err := personal.ListRecentGenerationBatches(t.Context(), &store.BatchCursor{
		CreatedAt: next.CreatedAt, ID: next.ID,
	}, 1, "")
	if err != nil {
		t.Fatalf("recent page 2: %v", err)
	}
	if len(secondPage) != 1 || secondPage[0].ID != "gb_img_0" || next2 != nil {
		t.Fatalf("recent page 2 = (%+v, %+v), want gb_img_0", secondPage, next2)
	}
	teamRecent, _, err := team.ListRecentGenerationBatches(t.Context(), nil, 10, core.TopicTypeVideo)
	if err != nil || len(teamRecent) != 1 || teamRecent[0].ID != "gb_vid_1" {
		t.Fatalf("team video recent = (%+v, %v)", teamRecent, err)
	}

	// Trashed batch is excluded.
	if _, err := storeTestPool.Exec(context.Background(),
		`UPDATE generation_batches SET is_deleted = TRUE WHERE id = 'gb_img_1'`); err != nil {
		t.Fatalf("trash batch: %v", err)
	}
	if got, err := personal.FindGenerationByID(t.Context(), "gen_1"); err != nil || got != nil {
		t.Fatalf("trashed batch generation = (%v, %v), want nil", got, err)
	}
	if batches, err := personal.ListGenerationBatchesByTopic(t.Context(), topicImage.ID); err != nil ||
		len(batches) != 1 || batches[0].ID != "gb_img_0" {
		t.Fatalf("trashed batch listed = (%v, %v)", batches, err)
	}
}

func TestUsageStoreQueries(t *testing.T) {
	resetGenerationTables(t)
	seedUser(t, "user_a")
	seedUser(t, "user_b")
	seedWorkspace(t, "ws_1", "user_a")
	seedUser(t, "agt_1")

	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO agents (id, user_id, workspace_id) VALUES
			('agent_1', 'user_a', NULL), ('agent_2', 'user_a', NULL)`); err != nil {
		t.Fatalf("seed agents: %v", err)
	}
	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO topics (id, user_id, is_deleted) VALUES
			('topic_live', 'user_a', FALSE), ('topic_deleted', 'user_a', TRUE)`); err != nil {
		t.Fatalf("seed topics: %v", err)
	}

	day1 := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	day3 := time.Date(2026, 5, 3, 12, 0, 0, 0, time.UTC)
	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO messages (
			id, role, user_id, workspace_id, agent_id, topic_id, model, provider,
			usage, metadata, created_at, updated_at, is_deleted
		) VALUES
			('m1', 'assistant', 'user_a', NULL, NULL, 'topic_live', 'gpt-5', 'openai',
			 '{"totalInputTokens":10,"totalOutputTokens":5,"cost":0.01,"credits":2}'::jsonb,
			 '{"tps":10,"ttft":100}'::jsonb, $1, $1, FALSE),
			('m2', 'assistant', 'user_a', NULL, 'agent_1', 'topic_live', 'gpt-5', 'openai',
			 NULL, '{"usage":{"totalInputTokens":20,"totalOutputTokens":7,"cost":0.02},"performance":{"tps":5,"ttft":50}}'::jsonb,
			 $2, $2, FALSE),
			('m3', 'assistant', 'user_a', NULL, NULL, 'topic_live', 'gpt-5', 'openai',
			 '{"totalInputTokens":1,"totalOutputTokens":1,"cost":9}'::jsonb,
			 '{"copied":true}'::jsonb, $1, $1, FALSE),
			('m4', 'user', 'user_a', NULL, NULL, 'topic_live', NULL, NULL,
			 '{"totalInputTokens":1,"totalOutputTokens":1,"cost":9}'::jsonb, '{}'::jsonb, $1, $1, FALSE),
			('m5', 'assistant', 'user_a', NULL, NULL, 'topic_deleted', 'gpt-5', 'openai',
			 '{"totalInputTokens":1,"totalOutputTokens":1,"cost":9}'::jsonb, '{}'::jsonb, $1, $1, FALSE),
			('m6', 'assistant', 'user_a', NULL, NULL, 'topic_live', 'gpt-5', 'openai',
			 '{"totalInputTokens":1,"totalOutputTokens":1,"cost":9}'::jsonb, '{}'::jsonb, $1, $1, TRUE),
			('m7', 'assistant', 'user_a', 'ws_1', NULL, NULL, 'gpt-5', 'openai',
			 '{"totalInputTokens":3,"totalOutputTokens":4,"cost":0.03}'::jsonb, '{}'::jsonb, $1, $1, FALSE),
			('m8', 'assistant', 'user_b', NULL, NULL, NULL, 'gpt-5', 'openai',
			 '{"totalInputTokens":5,"totalOutputTokens":5,"cost":0.05}'::jsonb, '{}'::jsonb, $1, $1, FALSE),
			('m9', 'assistant', 'user_a', NULL, NULL, NULL, 'gpt-5', 'openai',
			 '{"totalInputTokens":7,"totalOutputTokens":8,"cost":0.07}'::jsonb, '{}'::jsonb, $3, $3, FALSE)`,
		day1, day2, day3); err != nil {
		t.Fatalf("seed messages: %v", err)
	}

	personal := store.NewUsageStore(storeTestSQLDB, store.NewScope("user_a", ""))
	team := store.NewUsageStore(storeTestSQLDB, store.NewScope("user_a", "ws_1"))

	records, err := personal.ListRecords(t.Context(), core.BuildUsageRange("2026-05-01", "2026-05-02"), "")
	if err != nil {
		t.Fatalf("list personal usage: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("personal usage records = %d, want 2: %+v", len(records), records)
	}
	// Newest first: m2 then m1.
	if records[0].ID != "m2" || records[1].ID != "m1" {
		t.Fatalf("usage order = %q, %q", records[0].ID, records[1].ID)
	}
	if records[1].Spend != 0.01 || records[1].Credits == nil || *records[1].Credits != 2 {
		t.Fatalf("m1 mapping = %+v", records[1])
	}
	if records[1].TotalInputTokens == nil || *records[1].TotalInputTokens != 10 ||
		records[1].TotalTokens == nil || *records[1].TotalTokens != 15 {
		t.Fatalf("m1 tokens = %+v", records[1])
	}
	if records[0].Spend != 0.02 || records[0].TotalTokens == nil || *records[0].TotalTokens != 27 {
		t.Fatalf("m2 fallback mapping = %+v", records[0])
	}
	if records[0].TPS == nil || *records[0].TPS != 5 || records[0].TTFT == nil || *records[0].TTFT != 50 {
		t.Fatalf("m2 performance = %+v", records[0])
	}
	if records[0].Type != "chat" || !records[0].UpdatedAt.Equal(records[0].CreatedAt) {
		t.Fatalf("m2 type/updatedAt = %+v", records[0])
	}

	agentRecords, err := personal.ListRecords(
		t.Context(), core.BuildUsageRange("2026-05-01", "2026-05-03"), "agent_1")
	if err != nil {
		t.Fatalf("list agent usage: %v", err)
	}
	if len(agentRecords) != 1 || agentRecords[0].ID != "m2" {
		t.Fatalf("agent usage = %+v", agentRecords)
	}

	teamRecords, err := team.ListRecords(t.Context(), core.UsageRange{}, "")
	if err != nil {
		t.Fatalf("list team usage: %v", err)
	}
	if len(teamRecords) != 1 || teamRecords[0].ID != "m7" {
		t.Fatalf("team usage = %+v", teamRecords)
	}
}
