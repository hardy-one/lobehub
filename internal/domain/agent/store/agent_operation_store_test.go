package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func opIntPtr(value int) *int              { return &value }
func opInt64Ptr(value int64) *int64        { return &value }
func opFloatPtr(value float64) *float64    { return &value }
func opTimePtr(value time.Time) *time.Time { return &value }

func TestAgentOperationStoreLifecycleListAndScopes(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertRawAgent(t, "agt_alice_personal", "alice", nil, "private", "alice-personal", false)
	insertRawAgent(t, "agt_bob_personal", "bob", nil, "private", "bob-personal", false)
	insertRawAgent(t, "agt_ws_public", "alice", strPtr(wsOne), "public", "ws-public", false)
	insertRawAgent(t, "agt_ws_private", "bob", strPtr(wsOne), "private", "ws-private", false)
	insertRawAgent(t, "agt_ws_two", "alice", strPtr(wsTwo), "public", "ws-two", false)
	insertTopic(t, "tpc_alice_personal", "alice", nil, strPtr("agt_alice_personal"), strPtr("private"))
	insertTopic(t, "tpc_bob_personal", "bob", nil, strPtr("agt_bob_personal"), strPtr("private"))

	clock := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewAgentOperationStore(pgtest.DB, store.AgentOperationStoreOptions{
		UserID: "alice", Clock: now,
	})
	bob := store.NewAgentOperationStore(pgtest.DB, store.AgentOperationStoreOptions{
		UserID: "bob", Clock: now,
	})
	aliceWS := store.NewAgentOperationStore(pgtest.DB, store.AgentOperationStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	bobWS := store.NewAgentOperationStore(pgtest.DB, store.AgentOperationStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	aliceWS2 := store.NewAgentOperationStore(pgtest.DB, store.AgentOperationStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: now,
	})
	ctx := context.Background()

	personalInput := store.CreateAgentOperationInput{
		ID:                 "op_personal",
		AgentID:            strPtr("agt_alice_personal"),
		TopicID:            strPtr("tpc_alice_personal"),
		Model:              strPtr("claude-sonnet"),
		Provider:           strPtr("anthropic"),
		Trigger:            strPtr("chat"),
		ModelRuntimeConfig: map[string]any{"thinking": map[string]any{"enabled": true}},
		AppContext:         map[string]any{"sourceMessageId": "msg_1"},
		Metadata:           map[string]any{"trace": "one"},
		MaxSteps:           opIntPtr(8),
		StepCount:          opIntPtr(1),
		TotalCost:          opFloatPtr(1.25),
		TotalInputTokens:   opInt64Ptr(100),
		LLMCalls:           opIntPtr(1),
	}
	created, isNew, err := alice.Create(ctx, personalInput)
	if err != nil || !isNew {
		t.Fatalf("Create personal = %#v new=%v err=%v", created, isNew, err)
	}
	if created.ID != "op_personal" || created.UserID != "alice" ||
		created.WorkspaceID != nil || created.Status != "running" ||
		created.StartedAt == nil || !created.StartedAt.Equal(clock) ||
		created.Currency != "USD" || created.Metadata["trace"] != "one" ||
		created.ModelRuntimeConfig["thinking"] == nil ||
		created.TotalCost == nil || *created.TotalCost != 1.25 ||
		!created.AccessedAt.Equal(clock) || !created.CreatedAt.Equal(clock) {
		t.Fatalf("created personal = %#v", created)
	}
	replay, replayNew, err := alice.Create(ctx, personalInput)
	if err != nil || replayNew || replay.ID != created.ID {
		t.Fatalf("replay Create = %#v new=%v err=%v", replay, replayNew, err)
	}
	conflicting := personalInput
	conflicting.Model = strPtr("claude-opus")
	if _, _, err := alice.Create(ctx, conflicting); !errors.Is(err, store.ErrOperationConflict) {
		t.Fatalf("conflicting Create err = %v", err)
	}
	if _, _, err := bob.Create(ctx, personalInput); !errors.Is(err, store.ErrOperationConflict) {
		t.Fatalf("cross-user id Create err = %v", err)
	}

	clock = clock.Add(time.Minute)
	_, _, err = alice.UpdateStatus(ctx, created.ID, store.UpdateAgentOperationStatusInput{
		Status:         "waiting_for_human",
		ExpectedStatus: strPtr("running"),
		Model:          strPtr("claude-sonnet"),
	})
	if err != nil {
		t.Fatalf("UpdateStatus waiting: %v", err)
	}
	clock = clock.Add(time.Minute)
	finished, idempotent, err := alice.UpdateStatus(
		ctx,
		created.ID,
		store.UpdateAgentOperationStatusInput{
			Status:            "done",
			ExpectedStatus:    strPtr("waiting_for_human"),
			StepCount:         opIntPtr(3),
			TotalCost:         opFloatPtr(2.5),
			TotalOutputTokens: opInt64Ptr(80),
			ToolCalls:         opIntPtr(2),
			Error:             map[string]any{"message": "none"},
			MetadataPatch:     map[string]any{"result": "ok"},
		},
	)
	if err != nil || idempotent {
		t.Fatalf("UpdateStatus done = %#v idem=%v err=%v", finished, idempotent, err)
	}
	if finished.Status != "done" || finished.CompletionReason == nil ||
		*finished.CompletionReason != "done" || finished.CompletedAt == nil ||
		!finished.CompletedAt.Equal(clock) || finished.TotalCost == nil ||
		*finished.TotalCost != 2.5 || finished.TotalOutputTokens == nil ||
		*finished.TotalOutputTokens != 80 || finished.Metadata["result"] != "ok" ||
		!finished.UpdatedAt.Equal(clock) {
		t.Fatalf("finished = %#v", finished)
	}
	replayedFinished, idempotent, err := alice.UpdateStatus(
		ctx,
		created.ID,
		store.UpdateAgentOperationStatusInput{
			Status:            "done",
			StepCount:         opIntPtr(3),
			TotalCost:         opFloatPtr(2.5),
			TotalOutputTokens: opInt64Ptr(80),
			ToolCalls:         opIntPtr(2),
			Error:             map[string]any{"message": "none"},
			MetadataPatch:     map[string]any{"result": "ok"},
		},
	)
	if err != nil || !idempotent || replayedFinished.Status != "done" {
		t.Fatalf("terminal replay = %#v idem=%v err=%v", replayedFinished, idempotent, err)
	}
	if _, _, err := alice.UpdateStatus(ctx, created.ID, store.UpdateAgentOperationStatusInput{
		Status:    "done",
		StepCount: opIntPtr(4),
		TotalCost: opFloatPtr(2.5),
		ToolCalls: opIntPtr(2),
	}); !errors.Is(err, store.ErrOperationInvalidState) {
		t.Fatalf("conflicting terminal replay err = %v", err)
	}
	if _, _, err := alice.UpdateStatus(ctx, created.ID, store.UpdateAgentOperationStatusInput{
		Status: "running",
	}); !errors.Is(err, store.ErrOperationInvalidState) {
		t.Fatalf("terminal to live err = %v", err)
	}
	if _, _, err := bob.UpdateStatus(ctx, created.ID, store.UpdateAgentOperationStatusInput{
		Status: "done",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user UpdateStatus err = %v", err)
	}

	clock = clock.Add(time.Minute)
	idle, _, err := alice.Create(ctx, store.CreateAgentOperationInput{
		ID:     "op_idle",
		Status: "idle",
		Model:  strPtr("gpt-5"),
	})
	if err != nil || idle.StartedAt != nil {
		t.Fatalf("Create idle = %#v err=%v", idle, err)
	}
	initialized, _, err := alice.Create(ctx, store.CreateAgentOperationInput{
		ID:     "op_idle",
		Status: "running",
		Model:  strPtr("gpt-5"),
	})
	if err != nil || initialized.Status != "running" ||
		initialized.StartedAt == nil || !initialized.StartedAt.Equal(clock) {
		t.Fatalf("initialize idle = %#v err=%v", initialized, err)
	}
	if _, _, err := alice.UpdateStatus(ctx, initialized.ID, store.UpdateAgentOperationStatusInput{
		Status:         "done",
		ExpectedStatus: strPtr("idle"),
	}); !errors.Is(err, store.ErrOperationInvalidState) {
		t.Fatalf("stale expected status err = %v", err)
	}

	clock = clock.Add(time.Minute)
	other, _, err := alice.Create(ctx, store.CreateAgentOperationInput{
		ID:        "op_other",
		AgentID:   strPtr("agt_alice_personal"),
		Model:     strPtr("claude-opus"),
		Trigger:   strPtr("signal"),
		StartedAt: opTimePtr(clock.Add(-time.Hour)),
	})
	if err != nil {
		t.Fatalf("Create other: %v", err)
	}
	items, total, err := alice.List(ctx, store.ListAgentOperationsParams{})
	if err != nil || total != 3 || len(items) != 3 || items[0].ID != other.ID {
		t.Fatalf("List all = %#v total=%d err=%v", items, total, err)
	}
	statusDone := "done"
	doneItems, total, err := alice.List(ctx, store.ListAgentOperationsParams{
		Status: &statusDone, Model: strPtr("claude-sonnet"),
		CreatedFrom: opTimePtr(clock.Add(-10 * time.Minute)),
		CreatedTo:   opTimePtr(clock.Add(time.Minute)),
	})
	if err != nil || total != 1 || len(doneItems) != 1 || doneItems[0].ID != created.ID {
		t.Fatalf("List filtered = %#v total=%d err=%v", doneItems, total, err)
	}
	page, total, err := alice.List(ctx, store.ListAgentOperationsParams{Limit: 1, Offset: 1})
	if err != nil || total != 3 || len(page) != 1 || page[0].ID != initialized.ID {
		t.Fatalf("List page = %#v total=%d err=%v", page, total, err)
	}
	if _, err := bob.Get(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user Get err = %v", err)
	}
	bobItems, total, err := bob.List(ctx, store.ListAgentOperationsParams{})
	if err != nil || total != 0 || len(bobItems) != 0 {
		t.Fatalf("cross-user List = %#v total=%d err=%v", bobItems, total, err)
	}

	if _, _, err := alice.Create(ctx, store.CreateAgentOperationInput{
		ID:      "op_bad_ref",
		TopicID: strPtr("tpc_bob_personal"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user topic reference err = %v", err)
	}
	if _, _, err := alice.Create(ctx, store.CreateAgentOperationInput{
		ID:      "op_bad_agent",
		AgentID: strPtr("agt_bob_personal"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user agent reference err = %v", err)
	}

	wsOp, _, err := aliceWS.Create(ctx, store.CreateAgentOperationInput{
		ID:      "op_ws_public",
		AgentID: strPtr("agt_ws_public"),
		Model:   strPtr("workspace-model"),
	})
	if err != nil || wsOp.WorkspaceID == nil || *wsOp.WorkspaceID != wsOne {
		t.Fatalf("Create workspace op = %#v err=%v", wsOp, err)
	}
	if visible, err := bobWS.Get(ctx, wsOp.ID); err != nil || visible.ID != wsOp.ID {
		t.Fatalf("workspace member Get public-agent op = %#v err=%v", visible, err)
	}
	if _, err := aliceWS2.Get(ctx, wsOp.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-workspace Get err = %v", err)
	}
	bobWSItems, total, err := bobWS.List(ctx, store.ListAgentOperationsParams{
		AgentID: strPtr("agt_ws_public"),
	})
	if err != nil || total != 1 || len(bobWSItems) != 1 || bobWSItems[0].ID != wsOp.ID {
		t.Fatalf("workspace member List = %#v total=%d err=%v", bobWSItems, total, err)
	}
	privateOp, _, err := bobWS.Create(ctx, store.CreateAgentOperationInput{
		ID:      "op_ws_private",
		AgentID: strPtr("agt_ws_private"),
	})
	if err != nil {
		t.Fatalf("Create private-agent op: %v", err)
	}
	if _, err := aliceWS.Get(ctx, privateOp.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("private-agent op visibility err = %v", err)
	}
	noAgentOp, _, err := aliceWS.Create(ctx, store.CreateAgentOperationInput{ID: "op_ws_no_agent"})
	if err != nil {
		t.Fatalf("Create no-agent op: %v", err)
	}
	if _, err := bobWS.Get(ctx, noAgentOp.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("non-owner no-agent op err = %v", err)
	}
	if _, _, err := aliceWS.Create(ctx, store.CreateAgentOperationInput{
		ID:      "op_cross_ws_agent",
		AgentID: strPtr("agt_ws_two"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-workspace agent reference err = %v", err)
	}
	if _, _, err := bobWS.List(ctx, store.ListAgentOperationsParams{
		Status: strPtr("unsupported"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid list status err = %v", err)
	}
	if _, _, err := alice.List(ctx, store.ListAgentOperationsParams{Limit: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative list limit err = %v", err)
	}
}

func TestAgentOperationStoreGeneratedIDAndCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := context.Background()
	alice := store.NewAgentOperationStore(pgtest.DB, store.AgentOperationStoreOptions{
		UserID: "alice",
	})
	created, isNew, err := alice.Create(ctx, store.CreateAgentOperationInput{
		Model: strPtr("gpt-5"),
	})
	if err != nil || !isNew || !strings.HasPrefix(created.ID, "op_") || len(created.ID) <= 3 {
		t.Fatalf("generated op = %#v new=%v err=%v", created, isNew, err)
	}
	if _, _, err := alice.Create(ctx, store.CreateAgentOperationInput{
		ID:        "     ",
		TotalCost: opFloatPtr(-1),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative cost err = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alice.Get(ctx, created.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Get err = %v", err)
	}
}
