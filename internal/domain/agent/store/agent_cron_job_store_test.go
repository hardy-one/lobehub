package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func setupCronStoreScope(t *testing.T) {
	t.Helper()
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertRawAgent(t, "agt_cron_alice", "alice", nil, "public", "cron-alice", false)
	insertRawAgent(t, "agt_cron_bob", "bob", nil, "public", "cron-bob", false)
	insertRawAgent(t, "agt_cron_ws_pub", "alice", strPtr(wsOne), "public", "cron-ws-pub", false)
	insertRawAgent(t, "agt_cron_ws_priv", "bob", strPtr(wsOne), "private", "cron-ws-priv", false)
	insertRawAgent(t, "agt_cron_ws_two", "alice", strPtr(wsTwo), "public", "cron-ws-two", false)
	insertGroup(t, "grp_cron_alice", "alice", nil, "public")
	insertGroup(t, "grp_cron_ws", "alice", strPtr(wsOne), "public")
	insertGroup(t, "grp_cron_bob", "bob", nil, "public")
}

func TestAgentCronJobStoreCRUDListPauseResumeAndScope(t *testing.T) {
	setupCronStoreScope(t)
	ctx := context.Background()
	clock := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return clock }
	alice := store.NewAgentCronJobStore(pgtest.DB, store.AgentCronJobStoreOptions{UserID: "alice", Clock: nowFn})
	bob := store.NewAgentCronJobStore(pgtest.DB, store.AgentCronJobStoreOptions{UserID: "bob", Clock: nowFn})
	aliceWS := store.NewAgentCronJobStore(pgtest.DB, store.AgentCronJobStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: nowFn,
	})
	bobWS := store.NewAgentCronJobStore(pgtest.DB, store.AgentCronJobStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: nowFn,
	})
	aliceWS2 := store.NewAgentCronJobStore(pgtest.DB, store.AgentCronJobStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: nowFn,
	})

	created, err := alice.Create(ctx, store.CreateAgentCronJobInput{
		ID:            "cron_test_1",
		AgentID:       "agt_cron_alice",
		GroupID:       strPtr("grp_cron_alice"),
		Name:          strPtr("Daily Report"),
		Description:   strPtr("Generates daily report"),
		CronPattern:   "0 * * * *",
		Timezone:      strPtr("Asia/Tokyo"),
		Content:       "Summarize today's work",
		EditData:      map[string]any{"format": "markdown"},
		MaxExecutions: quotaIntPtr(5),
		ExecutionConditions: map[string]any{
			"activeDays":          []any{float64(1), float64(2)},
			"activeHours":         map[string]any{"start": float64(9), "end": float64(17)},
			"maxExecutionsPerDay": float64(2),
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID != "cron_test_1" || created.AgentID != "agt_cron_alice" ||
		created.GroupID == nil || *created.GroupID != "grp_cron_alice" ||
		created.UserID != "alice" || created.WorkspaceID != nil ||
		created.Name == nil || *created.Name != "Daily Report" ||
		created.Description == nil || *created.Description != "Generates daily report" ||
		!created.Enabled || created.CronPattern != "0 * * * *" ||
		created.Timezone == nil || *created.Timezone != "Asia/Tokyo" ||
		created.Content != "Summarize today's work" ||
		created.EditData == nil || created.EditData.(map[string]any)["format"] != "markdown" ||
		created.MaxExecutions == nil || *created.MaxExecutions != 5 ||
		created.RemainingExecutions == nil || *created.RemainingExecutions != 5 ||
		created.ExecutionConditions["activeDays"] == nil ||
		created.TotalExecutions != 0 || created.LastExecutedAt != nil ||
		!created.AccessedAt.Equal(clock) || !created.CreatedAt.Equal(clock) ||
		!created.UpdatedAt.Equal(clock) || created.DeletedAt != nil || created.IsDeleted != nil {
		t.Fatalf("created cron job = %#v", created)
	}

	defaults, err := alice.Create(ctx, store.CreateAgentCronJobInput{
		ID: "cron_test_2", AgentID: "agt_cron_alice", CronPattern: "*/30 * * * *", Content: "Default job",
	})
	if err != nil {
		t.Fatalf("Create defaults: %v", err)
	}
	if !defaults.Enabled || defaults.Timezone == nil || *defaults.Timezone != "UTC" ||
		defaults.MaxExecutions != nil || defaults.RemainingExecutions != nil ||
		defaults.Name != nil || defaults.Description != nil || defaults.EditData != nil ||
		defaults.ExecutionConditions != nil || defaults.GroupID != nil {
		t.Fatalf("default cron job = %#v", defaults)
	}
	disabled, err := alice.Create(ctx, store.CreateAgentCronJobInput{
		ID: "cron_test_3", AgentID: "agt_cron_alice", CronPattern: "0 0 * * *", Content: "Disabled",
		Enabled: boolPtr(false), MaxExecutions: quotaIntPtr(0),
	})
	if err != nil || disabled.Enabled || disabled.RemainingExecutions == nil ||
		*disabled.RemainingExecutions != 0 || disabled.MaxExecutions == nil || *disabled.MaxExecutions != 0 {
		t.Fatalf("disabled cron job = %#v err=%v", disabled, err)
	}

	for _, bad := range []store.CreateAgentCronJobInput{
		{ID: "", AgentID: "agt_cron_alice", CronPattern: "0 * * * *", Content: "x"},
		{ID: "cron_bad_1", AgentID: "agt_cron_alice", CronPattern: "bad", Content: "x"},
		{ID: "cron_bad_2", AgentID: "agt_cron_alice", CronPattern: "0 * * * *", Content: " "},
		{ID: "cron_bad_3", AgentID: "agt_cron_alice", CronPattern: "0 * * * *", Content: "x", Timezone: strPtr("Mars/Olympus")},
		{ID: "cron_bad_4", AgentID: "agt_cron_alice", CronPattern: "0 * * * *", Content: "x", MaxExecutions: quotaIntPtr(-1)},
		{ID: "cron_bad_5", AgentID: "agt_cron_alice", CronPattern: "0 * * * *", Content: "x",
			ExecutionConditions: map[string]any{"activeDays": []any{float64(9)}}},
		{ID: "cron_bad_6", AgentID: "agt_missing", CronPattern: "0 * * * *", Content: "x"},
		{ID: "cron_bad_7", AgentID: "agt_cron_alice", GroupID: strPtr("grp_cron_bob"), CronPattern: "0 * * * *", Content: "x"},
	} {
		if _, err := alice.Create(ctx, bad); !errors.Is(err, store.ErrInvalidInput) && !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("invalid create %#v err = %v", bad, err)
		}
	}
	if _, err := bob.Create(ctx, store.CreateAgentCronJobInput{
		ID: "cron_bad_cross", AgentID: "agt_cron_alice", CronPattern: "0 * * * *", Content: "x",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user agent create err = %v", err)
	}

	// Workspace scope and private visibility.
	wsPublic, err := bobWS.Create(ctx, store.CreateAgentCronJobInput{
		ID: "cron_ws_pub", AgentID: "agt_cron_ws_pub", GroupID: strPtr("grp_cron_ws"),
		CronPattern: "0 * * * *", Content: "Team job", MaxExecutions: quotaIntPtr(4),
	})
	if err != nil {
		t.Fatalf("bobWS Create public: %v", err)
	}
	if wsPublic.UserID != "bob" || wsPublic.WorkspaceID == nil || *wsPublic.WorkspaceID != wsOne {
		t.Fatalf("workspace cron = %#v", wsPublic)
	}
	wsPrivate, err := bobWS.Create(ctx, store.CreateAgentCronJobInput{
		ID: "cron_ws_priv", AgentID: "agt_cron_ws_priv", CronPattern: "0 * * * *", Content: "Private job",
	})
	if err != nil {
		t.Fatalf("bobWS Create private: %v", err)
	}
	if _, err := aliceWS.Get(ctx, "cron_ws_pub"); err != nil {
		t.Fatalf("aliceWS Get public: %v", err)
	}
	if _, err := aliceWS.Get(ctx, wsPrivate.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("aliceWS private get err = %v", err)
	}
	aliceWsList, total, err := aliceWS.List(ctx, store.ListAgentCronJobsParams{})
	if err != nil || total != 1 || len(aliceWsList) != 1 || aliceWsList[0].ID != wsPublic.ID {
		t.Fatalf("aliceWS List = %#v total=%d err=%v", aliceWsList, total, err)
	}
	wsTwoJob, err := aliceWS2.Create(ctx, store.CreateAgentCronJobInput{
		ID: "cron_ws_two", AgentID: "agt_cron_ws_two", CronPattern: "0 * * * *", Content: "WS two",
	})
	if err != nil {
		t.Fatalf("aliceWS2 Create: %v", err)
	}
	if _, _, err := aliceWS.List(ctx, store.ListAgentCronJobsParams{}); err != nil {
		t.Fatalf("aliceWS list after ws2: %v", err)
	}
	if _, err := aliceWS.Get(ctx, wsTwoJob.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-workspace get err = %v", err)
	}

	// Get and list scope/filter/pagination.
	if got, err := alice.Get(ctx, "cron_test_1"); err != nil || got.ID != created.ID {
		t.Fatalf("alice Get = %#v err=%v", got, err)
	}
	if _, err := bob.Get(ctx, "cron_test_1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob Get err = %v", err)
	}
	if _, err := aliceWS2.Get(ctx, "cron_test_1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other ws Get err = %v", err)
	}

	clock = clock.Add(time.Minute)
	keywordJob, err := alice.Create(ctx, store.CreateAgentCronJobInput{
		ID: "cron_keyword", AgentID: "agt_cron_alice", CronPattern: "15 * * * *",
		Name: strPtr("Unique Keyword"), Content: "search me",
	})
	if err != nil {
		t.Fatalf("keyword create: %v", err)
	}
	all, total, err := alice.List(ctx, store.ListAgentCronJobsParams{})
	if err != nil || total != 4 || len(all) != 4 || all[0].ID != keywordJob.ID {
		t.Fatalf("alice List = %#v total=%d err=%v", all, total, err)
	}
	agentFiltered, total, err := alice.List(ctx, store.ListAgentCronJobsParams{AgentID: strPtr("agt_cron_alice")})
	if err != nil || total != 4 || len(agentFiltered) != 4 {
		t.Fatalf("List agent filter = %#v total=%d err=%v", agentFiltered, total, err)
	}
	groupFiltered, total, err := alice.List(ctx, store.ListAgentCronJobsParams{GroupID: strPtr("grp_cron_alice")})
	if err != nil || total != 1 || len(groupFiltered) != 1 || groupFiltered[0].ID != created.ID {
		t.Fatalf("List group filter = %#v total=%d err=%v", groupFiltered, total, err)
	}
	enabledFalse := false
	disabledList, total, err := alice.List(ctx, store.ListAgentCronJobsParams{Enabled: &enabledFalse})
	if err != nil || total != 1 || len(disabledList) != 1 || disabledList[0].ID != disabled.ID {
		t.Fatalf("List enabled=false = %#v total=%d err=%v", disabledList, total, err)
	}
	keywordList, total, err := alice.List(ctx, store.ListAgentCronJobsParams{Keyword: strPtr("keyword")})
	if err != nil || total != 1 || len(keywordList) != 1 || keywordList[0].ID != keywordJob.ID {
		t.Fatalf("List keyword = %#v total=%d err=%v", keywordList, total, err)
	}
	page, total, err := alice.List(ctx, store.ListAgentCronJobsParams{Limit: 1, Offset: 1})
	if err != nil || total != 4 || len(page) != 1 || page[0].ID != "cron_test_1" {
		t.Fatalf("List page = %#v total=%d err=%v", page, total, err)
	}

	// Update semantics: last_executed_at resets on pattern/timezone changes and
	// max_executions resets remaining_executions.
	executedAt := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	execSQL(t, `UPDATE agent_cron_jobs SET last_executed_at = $1, remaining_executions = 2, total_executions = 3
		WHERE id = 'cron_test_1'`, executedAt)
	clock = clock.Add(time.Minute)
	updated, err := alice.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{
		Name:        store.SetOptional(strPtr("Renamed")),
		Description: store.ClearOptional[*string](),
		Content:     store.SetOptional("Updated content"),
		EditData:    store.SetOptional[any](map[string]any{"version": float64(2)}),
	})
	if err != nil {
		t.Fatalf("Update fields: %v", err)
	}
	if updated.Name == nil || *updated.Name != "Renamed" || updated.Description != nil ||
		updated.Content != "Updated content" ||
		updated.EditData.(map[string]any)["version"] != float64(2) ||
		updated.LastExecutedAt == nil || !updated.LastExecutedAt.Equal(executedAt) ||
		!updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated fields = %#v", updated)
	}
	samePattern, err := alice.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{
		CronPattern: store.SetOptional(" 0 * * * * "),
	})
	if err != nil || samePattern.LastExecutedAt == nil || !samePattern.LastExecutedAt.Equal(executedAt) {
		t.Fatalf("same pattern reset last executed: %#v err=%v", samePattern, err)
	}
	newPattern, err := alice.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{
		CronPattern: store.SetOptional("* * * * *"),
	})
	if err != nil || newPattern.CronPattern != "* * * * *" || newPattern.LastExecutedAt != nil {
		t.Fatalf("pattern update = %#v err=%v", newPattern, err)
	}
	execSQL(t, `UPDATE agent_cron_jobs SET last_executed_at = $1 WHERE id = 'cron_test_1'`, executedAt)
	timezoneUpdated, err := alice.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{
		Timezone: store.SetOptional(strPtr("America/New_York")),
	})
	if err != nil || timezoneUpdated.Timezone == nil || *timezoneUpdated.Timezone != "America/New_York" ||
		timezoneUpdated.LastExecutedAt != nil {
		t.Fatalf("timezone update = %#v err=%v", timezoneUpdated, err)
	}
	execSQL(t, `UPDATE agent_cron_jobs SET last_executed_at = $1 WHERE id = 'cron_test_1'`, executedAt)
	sameTimezone, err := alice.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{
		Timezone: store.SetOptional(strPtr("America/New_York")),
	})
	if err != nil || sameTimezone.LastExecutedAt == nil || !sameTimezone.LastExecutedAt.Equal(executedAt) {
		t.Fatalf("same timezone reset last executed: %#v err=%v", sameTimezone, err)
	}
	maxUpdated, err := alice.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{
		MaxExecutions: store.SetOptional(quotaIntPtr(10)),
	})
	if err != nil || maxUpdated.MaxExecutions == nil || *maxUpdated.MaxExecutions != 10 ||
		maxUpdated.RemainingExecutions == nil || *maxUpdated.RemainingExecutions != 10 {
		t.Fatalf("max update = %#v err=%v", maxUpdated, err)
	}
	cleared, err := alice.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{
		MaxExecutions:       store.ClearOptional[*int](),
		Timezone:            store.ClearOptional[*string](),
		EditData:            store.ClearOptional[any](),
		ExecutionConditions: store.ClearOptional[map[string]any](),
	})
	if err != nil || cleared.MaxExecutions != nil || cleared.RemainingExecutions != nil ||
		cleared.Timezone != nil || cleared.EditData != nil || cleared.ExecutionConditions != nil {
		t.Fatalf("cleared update = %#v err=%v", cleared, err)
	}
	if _, err := alice.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty update err = %v", err)
	}
	for _, bad := range []store.AgentCronJobUpdate{
		{CronPattern: store.SetOptional("bad")},
		{Timezone: store.SetOptional(strPtr("Mars/Olympus"))},
		{Content: store.SetOptional(" ")},
		{MaxExecutions: store.SetOptional(quotaIntPtr(-1))},
		{ExecutionConditions: store.SetOptional(map[string]any{"activeDays": []any{float64(8)}})},
	} {
		if _, err := alice.Update(ctx, "cron_test_1", bad); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid update %#v err = %v", bad, err)
		}
	}
	if _, err := bob.Update(ctx, "cron_test_1", store.AgentCronJobUpdate{
		Name: store.SetOptional(strPtr("Hacked")),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user update err = %v", err)
	}
	if _, err := aliceWS.Update(ctx, wsPrivate.ID, store.AgentCronJobUpdate{
		Name: store.SetOptional(strPtr("Hacked")),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("private ws update err = %v", err)
	}

	// Pause / resume / exhausted reset.
	paused, err := alice.Pause(ctx, "cron_test_1")
	if err != nil || paused.Enabled {
		t.Fatalf("Pause = %#v err=%v", paused, err)
	}
	resumed, err := alice.Resume(ctx, "cron_test_1", false, nil)
	if err != nil || !resumed.Enabled {
		t.Fatalf("Resume = %#v err=%v", resumed, err)
	}
	execSQL(t, `UPDATE agent_cron_jobs SET enabled = false, max_executions = 3, remaining_executions = 0,
		total_executions = 3, last_executed_at = $1 WHERE id = 'cron_test_1'`, executedAt)
	if _, err := alice.Resume(ctx, "cron_test_1", false, nil); !errors.Is(err, store.ErrCronJobExhausted) {
		t.Fatalf("exhausted resume err = %v", err)
	}
	reset, err := alice.Resume(ctx, "cron_test_1", true, quotaIntPtr(8))
	if err != nil || !reset.Enabled || reset.MaxExecutions == nil || *reset.MaxExecutions != 8 ||
		reset.RemainingExecutions == nil || *reset.RemainingExecutions != 8 ||
		reset.TotalExecutions != 0 || reset.LastExecutedAt != nil {
		t.Fatalf("reset resume = %#v err=%v", reset, err)
	}
	execSQL(t, `UPDATE agent_cron_jobs SET enabled = false, remaining_executions = 0, total_executions = 2,
		last_executed_at = $1 WHERE id = 'cron_test_1'`, executedAt)
	resetKeepMax, err := alice.Resume(ctx, "cron_test_1", true, nil)
	if err != nil || resetKeepMax.MaxExecutions == nil || *resetKeepMax.MaxExecutions != 8 ||
		resetKeepMax.RemainingExecutions == nil || *resetKeepMax.RemainingExecutions != 8 ||
		resetKeepMax.TotalExecutions != 0 || resetKeepMax.LastExecutedAt != nil {
		t.Fatalf("reset keep max = %#v err=%v", resetKeepMax, err)
	}
	if _, err := alice.Resume(ctx, "cron_test_1", true, quotaIntPtr(-1)); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative resume max err = %v", err)
	}
	if _, err := bob.Pause(ctx, "cron_test_1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user pause err = %v", err)
	}

	// Soft delete hides rows but keeps them in the table.
	clock = clock.Add(time.Minute)
	deleted, deletedAt, err := alice.Delete(ctx, "cron_test_2")
	if err != nil || !deleted || deletedAt == nil || !deletedAt.Equal(clock) {
		t.Fatalf("Delete = %v %v err=%v", deleted, deletedAt, err)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_cron_jobs WHERE id = 'cron_test_2' AND is_deleted IS TRUE AND enabled = false`); count != 1 {
		t.Fatalf("soft-deleted row count = %d", count)
	}
	if _, err := alice.Get(ctx, "cron_test_2"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Get deleted err = %v", err)
	}
	if _, err := alice.Update(ctx, "cron_test_2", store.AgentCronJobUpdate{Name: store.SetOptional(strPtr("x"))}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Update deleted err = %v", err)
	}
	if _, err := alice.Pause(ctx, "cron_test_2"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Pause deleted err = %v", err)
	}
	if again, _, err := alice.Delete(ctx, "cron_test_2"); err != nil || again {
		t.Fatalf("second Delete = %v err=%v", again, err)
	}
	if crossDeleted, _, err := bob.Delete(ctx, "cron_test_1"); err != nil || crossDeleted {
		t.Fatalf("cross-user Delete = %v err=%v", crossDeleted, err)
	}

	// FK cascades: agent, group and workspace deletion remove cron rows.
	execSQL(t, `DELETE FROM chat_groups WHERE id = 'grp_cron_ws'`)
	if count := countRows(t, `SELECT count(*) FROM agent_cron_jobs WHERE group_id = 'grp_cron_ws'`); count != 0 {
		t.Fatalf("cron rows after group delete = %d", count)
	}
	execSQL(t, `DELETE FROM agents WHERE id = 'agt_cron_ws_priv'`)
	if count := countRows(t, `SELECT count(*) FROM agent_cron_jobs WHERE agent_id = 'agt_cron_ws_priv'`); count != 0 {
		t.Fatalf("cron rows after private agent delete = %d", count)
	}
	execSQL(t, `DELETE FROM agents WHERE id = 'agt_cron_alice'`)
	if count := countRows(t, `SELECT count(*) FROM agent_cron_jobs WHERE agent_id = 'agt_cron_alice'`); count != 0 {
		t.Fatalf("cron rows after agent delete = %d", count)
	}
}
