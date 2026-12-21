package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func interventionHash(seed int) string {
	return fmt.Sprintf("%064x", seed)
}

func interventionItems(firstSeed int) []store.CreateAgentInterventionItemInput {
	return []store.CreateAgentInterventionItemInput{
		{
			ToolCallID:          "call-1",
			ToolMessageID:       strPtr("msg-tool-1"),
			AllowedActions:      []string{"approve", "reject_continue", "stop"},
			CanonicalToolKey:    strPtr("tool:search"),
			InteractionKind:     "tool_approval",
			RequestRevisionHash: interventionHash(firstSeed),
			ReviewTokenHash:     interventionHash(firstSeed + 1),
			ReviewContext:       map[string]any{"title": "Review tool"},
			SanitizedRequest:    map[string]any{"apiName": "search", "parameterNames": []any{"query"}},
			Surface:             "binary",
		},
		{
			ToolCallID:          "call-2",
			AllowedActions:      []string{"submit_answers", "skip_interaction", "cancel_interaction"},
			InteractionKind:     "question",
			RequestRevisionHash: interventionHash(firstSeed + 2),
			ReviewTokenHash:     interventionHash(firstSeed + 3),
			ReviewContext:       map[string]any{"title": "Answer question"},
			SanitizedRequest: map[string]any{
				"apiName": "ask",
				"questions": []any{
					map[string]any{
						"id":                "q1",
						"question":          "Proceed?",
						"options":           []any{},
						"allowCustomAnswer": false,
					},
				},
			},
			Surface: "form",
		},
	}
}

func createWaitingOperation(
	t *testing.T,
	operationStore *store.AgentOperationStore,
	id string,
	agentID *string,
) {
	t.Helper()
	_, _, err := operationStore.Create(context.Background(), store.CreateAgentOperationInput{
		ID:      id,
		AgentID: agentID,
		Model:   strPtr("gpt-5"),
	})
	if err != nil {
		t.Fatalf("create operation %s: %v", id, err)
	}
	if _, _, err := operationStore.UpdateStatus(
		context.Background(),
		id,
		store.UpdateAgentOperationStatusInput{
			Status:         "waiting_for_human",
			ExpectedStatus: strPtr("running"),
		},
	); err != nil {
		t.Fatalf("park operation %s: %v", id, err)
	}
}

func resolutionVersions(rows []*store.AgentInterventionRecord) map[string]int {
	versions := make(map[string]int, len(rows))
	for _, row := range rows {
		versions[row.ID] = row.Version
	}
	return versions
}

func resolutionHashes(rows []*store.AgentInterventionRecord) map[string]string {
	hashes := make(map[string]string, len(rows))
	for _, row := range rows {
		hashes[row.ID] = row.RequestRevisionHash
	}
	return hashes
}

func TestAgentInterventionStoreLifecycleResolutionAndCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertRawAgent(t, "agt_alice_personal", "alice", nil, "private", "alice-personal", false)
	insertRawAgent(t, "agt_ws_public", "alice", strPtr(wsOne), "public", "ws-public", false)

	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	aliceOps := store.NewAgentOperationStore(pgtest.DB, store.AgentOperationStoreOptions{
		UserID: "alice", Clock: now,
	})
	aliceWS := store.NewAgentOperationStore(pgtest.DB, store.AgentOperationStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	aliceInterventions := store.NewAgentInterventionStore(
		pgtest.DB,
		store.AgentInterventionStoreOptions{UserID: "alice", Clock: now},
	)
	bobInterventions := store.NewAgentInterventionStore(
		pgtest.DB,
		store.AgentInterventionStoreOptions{UserID: "bob", Clock: now},
	)
	aliceWSInterventions := store.NewAgentInterventionStore(
		pgtest.DB,
		store.AgentInterventionStoreOptions{
			UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
		},
	)
	bobWSInterventions := store.NewAgentInterventionStore(
		pgtest.DB,
		store.AgentInterventionStoreOptions{
			UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
		},
	)
	bobWS2Interventions := store.NewAgentInterventionStore(
		pgtest.DB,
		store.AgentInterventionStoreOptions{
			UserID: "bob", WorkspaceID: strPtr(wsTwo), Clock: now,
		},
	)
	ctx := context.Background()
	createWaitingOperation(
		t, aliceOps, "op_intervention", strPtr("agt_alice_personal"),
	)

	batchInput := store.CreateAgentInterventionBatchInput{
		OperationID:             "op_intervention",
		BatchID:                 "batch-1",
		ActivityKey:             "activity-1",
		Source:                  "runtime",
		ApprovalMode:            strPtr("manual"),
		StepIndex:               2,
		SystemActionEligibility: "review_only",
		Deadline:                clock.Add(time.Hour),
		Items:                   interventionItems(1),
	}
	rows, created, err := aliceInterventions.CreateBatch(ctx, batchInput)
	if err != nil || !created || len(rows) != 2 {
		t.Fatalf("CreateBatch = %#v created=%v err=%v", rows, created, err)
	}
	if rows[0].ItemIndex != 0 || rows[1].ItemIndex != 1 ||
		rows[0].ItemCount != 2 || rows[1].ItemCount != 2 ||
		rows[0].UserID != "alice" || rows[0].WorkspaceID != nil ||
		rows[0].Status != "pending" || rows[0].Version != 1 ||
		rows[0].Sealed != true || rows[0].ReviewContext["title"] != "Review tool" ||
		rows[0].AllowedActions[0] != "approve" ||
		!rows[0].Deadline.Equal(batchInput.Deadline) ||
		!rows[0].CreatedAt.Equal(clock) {
		t.Fatalf("created intervention rows = %#v", rows)
	}
	replayRows, replayCreated, err := aliceInterventions.CreateBatch(ctx, batchInput)
	if err != nil || replayCreated || len(replayRows) != 2 ||
		replayRows[0].ID != rows[0].ID || replayRows[1].ID != rows[1].ID {
		t.Fatalf("CreateBatch replay = %#v created=%v err=%v", replayRows, replayCreated, err)
	}
	conflicting := batchInput
	conflicting.StepIndex = 3
	if _, _, err := aliceInterventions.CreateBatch(ctx, conflicting); !errors.Is(err, store.ErrInterventionIdentityConflict) {
		t.Fatalf("conflicting CreateBatch err = %v", err)
	}
	if _, err := bobInterventions.Get(ctx, rows[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user Get intervention err = %v", err)
	}
	if _, _, err := bobInterventions.CreateBatch(ctx, batchInput); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user CreateBatch err = %v", err)
	}
	got, err := aliceInterventions.Get(ctx, rows[0].ID)
	if err != nil || got.ID != rows[0].ID || got.ResolutionID != nil {
		t.Fatalf("Get intervention = %#v err=%v", got, err)
	}
	list, total, err := aliceInterventions.List(ctx, store.ListAgentInterventionsParams{
		OperationID:     strPtr("op_intervention"),
		BatchID:         strPtr("batch-1"),
		Status:          strPtr("pending"),
		Source:          strPtr("runtime"),
		InteractionKind: strPtr("question"),
		Limit:           1,
	})
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != rows[1].ID {
		t.Fatalf("List filtered = %#v total=%d err=%v", list, total, err)
	}
	page, total, err := aliceInterventions.List(ctx, store.ListAgentInterventionsParams{
		OperationID: strPtr("op_intervention"), Limit: 1, Offset: 1,
	})
	if err != nil || total != 2 || len(page) != 1 || page[0].ID != rows[1].ID {
		t.Fatalf("List page = %#v total=%d err=%v", page, total, err)
	}
	bobList, bobTotal, err := bobInterventions.List(ctx, store.ListAgentInterventionsParams{})
	if err != nil || bobTotal != 0 || len(bobList) != 0 {
		t.Fatalf("cross-user List = %#v total=%d err=%v", bobList, bobTotal, err)
	}

	clock = clock.Add(time.Minute)
	firstResolutionRequest := "11111111-1111-4111-8111-111111111111"
	resolvedRows, resolution, idempotent, err := aliceInterventions.ResolveBatch(
		ctx,
		store.ResolveAgentInterventionBatchInput{
			OperationID:                   "op_intervention",
			BatchID:                       "batch-1",
			ResolutionRequestID:           firstResolutionRequest,
			Scope:                         "single",
			SelectedInterventionIDs:       []string{rows[0].ID},
			ExpectedItemCount:             2,
			ExpectedVersions:              resolutionVersions(rows),
			ExpectedRequestRevisionHashes: resolutionHashes(rows),
			Action:                        map[string]any{"type": "approve"},
		},
	)
	if err != nil || idempotent || len(resolvedRows) != 2 {
		t.Fatalf("ResolveBatch = %#v res=%#v idem=%v err=%v",
			resolvedRows, resolution, idempotent, err)
	}
	if resolvedRows[0].Status != "resolved" || resolvedRows[0].ResolutionID == nil ||
		*resolvedRows[0].ResolutionID != resolution.ID ||
		resolvedRows[0].ResolvedAt == nil ||
		resolvedRows[0].Version != 2 ||
		resolvedRows[1].Status != "pending" ||
		resolvedRows[1].ResolutionID != nil ||
		resolution.Status != "completed" ||
		resolution.UserID != "alice" || resolution.ActorID != "alice" ||
		resolution.SelectedInterventionIDs[0] != rows[0].ID ||
		resolution.ExpectedItemCount != 2 ||
		resolution.Action["type"] != "approve" ||
		resolution.TerminalAt == nil || !resolution.TerminalAt.Equal(clock) {
		t.Fatalf("resolved rows=%#v resolution=%#v", resolvedRows, resolution)
	}
	byID, err := aliceInterventions.GetResolution(ctx, resolution.ID)
	if err != nil || byID.ID != resolution.ID {
		t.Fatalf("GetResolution by id = %#v err=%v", byID, err)
	}
	byRequest, err := aliceInterventions.GetResolution(ctx, firstResolutionRequest)
	if err != nil || byRequest.ID != resolution.ID {
		t.Fatalf("GetResolution by request = %#v err=%v", byRequest, err)
	}
	if _, err := bobInterventions.GetResolution(ctx, resolution.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user GetResolution err = %v", err)
	}
	seen, err := aliceInterventions.Get(ctx, rows[0].ID)
	if err != nil || seen.ResolutionID == nil || *seen.ResolutionID != resolution.ID {
		t.Fatalf("Get resolved intervention = %#v err=%v", seen, err)
	}

	clock = clock.Add(time.Minute)
	replayedRows, replayedResolution, idempotent, err := aliceInterventions.ResolveBatch(
		ctx,
		store.ResolveAgentInterventionBatchInput{
			OperationID:                   "op_intervention",
			BatchID:                       "batch-1",
			ResolutionRequestID:           firstResolutionRequest,
			Scope:                         "single",
			SelectedInterventionIDs:       []string{rows[0].ID},
			ExpectedItemCount:             2,
			ExpectedVersions:              resolutionVersions(rows),
			ExpectedRequestRevisionHashes: resolutionHashes(rows),
			Action:                        map[string]any{"type": "approve"},
		},
	)
	if err != nil || !idempotent || replayedResolution.ID != resolution.ID ||
		len(replayedRows) != 2 || replayedRows[0].Status != "resolved" {
		t.Fatalf("idempotent ResolveBatch = %#v res=%#v idem=%v err=%v",
			replayedRows, replayedResolution, idempotent, err)
	}
	if _, _, _, err := aliceInterventions.ResolveBatch(
		ctx,
		store.ResolveAgentInterventionBatchInput{
			OperationID:                   "op_intervention",
			BatchID:                       "batch-1",
			ResolutionRequestID:           firstResolutionRequest,
			Scope:                         "single",
			SelectedInterventionIDs:       []string{rows[0].ID},
			ExpectedItemCount:             2,
			ExpectedVersions:              resolutionVersions(rows),
			ExpectedRequestRevisionHashes: resolutionHashes(rows),
			Action:                        map[string]any{"type": "reject_continue"},
		},
	); !errors.Is(err, store.ErrInterventionResolutionConflict) {
		t.Fatalf("reused resolution request err = %v", err)
	}
	if _, _, _, err := aliceInterventions.ResolveBatch(
		ctx,
		store.ResolveAgentInterventionBatchInput{
			OperationID:                   "op_intervention",
			BatchID:                       "batch-1",
			ResolutionRequestID:           "22222222-2222-4222-8222-222222222222",
			Scope:                         "single",
			SelectedInterventionIDs:       []string{rows[1].ID},
			ExpectedItemCount:             2,
			ExpectedVersions:              resolutionVersions(rows),
			ExpectedRequestRevisionHashes: resolutionHashes(rows),
			Action:                        map[string]any{"type": "submit_answers"},
		},
	); !errors.Is(err, store.ErrInterventionInvalidState) {
		t.Fatalf("stale version resolve err = %v", err)
	}

	expectedBeforeSecond := resolutionVersions(resolvedRows)
	var secondResolution *store.AgentInterventionResolutionRecord
	resolvedRows, secondResolution, idempotent, err = aliceInterventions.ResolveBatch(
		ctx,
		store.ResolveAgentInterventionBatchInput{
			OperationID:                   "op_intervention",
			BatchID:                       "batch-1",
			ResolutionRequestID:           "22222222-2222-4222-8222-222222222222",
			Scope:                         "single",
			SelectedInterventionIDs:       []string{rows[1].ID},
			ExpectedItemCount:             2,
			ExpectedVersions:              expectedBeforeSecond,
			ExpectedRequestRevisionHashes: resolutionHashes(rows),
			Action:                        map[string]any{"type": "submit_answers"},
		},
	)
	if err != nil || idempotent || resolvedRows[1].Status != "resolved" ||
		secondResolution.ID == resolution.ID {
		t.Fatalf("second resolution = %#v res=%#v idem=%v err=%v",
			resolvedRows, secondResolution, idempotent, err)
	}
	resolutions, total, err := aliceInterventions.ListResolutions(
		ctx,
		store.ListAgentInterventionResolutionsParams{
			OperationID: strPtr("op_intervention"),
			BatchID:     strPtr("batch-1"),
			Status:      strPtr("completed"),
			Source:      strPtr("runtime"),
			ActorID:     strPtr("alice"),
			Limit:       1,
		},
	)
	if err != nil || total != 2 || len(resolutions) != 1 ||
		resolutions[0].ID != secondResolution.ID {
		t.Fatalf("ListResolutions = %#v total=%d err=%v", resolutions, total, err)
	}

	clock = clock.Add(time.Minute)
	batch2Input := store.CreateAgentInterventionBatchInput{
		OperationID:             "op_intervention",
		BatchID:                 "batch-2",
		ActivityKey:             "activity-2",
		Source:                  "runtime",
		StepIndex:               3,
		SystemActionEligibility: "review_only",
		Deadline:                clock.Add(time.Hour),
		Items:                   interventionItems(20),
	}
	batch2, _, err := aliceInterventions.CreateBatch(ctx, batch2Input)
	if err != nil {
		t.Fatalf("CreateBatch batch2: %v", err)
	}
	if _, _, _, err := aliceInterventions.ResolveBatch(
		ctx,
		store.ResolveAgentInterventionBatchInput{
			OperationID:                   "op_intervention",
			BatchID:                       "batch-2",
			ResolutionRequestID:           "33333333-3333-4333-8333-333333333333",
			Scope:                         "single",
			SelectedInterventionIDs:       []string{batch2[1].ID},
			ExpectedItemCount:             2,
			ExpectedVersions:              resolutionVersions(batch2),
			ExpectedRequestRevisionHashes: resolutionHashes(batch2),
			Action:                        map[string]any{"type": "approve"},
		},
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("disallowed action err = %v", err)
	}
	resolvedBatch2, _, _, err := aliceInterventions.ResolveBatch(
		ctx,
		store.ResolveAgentInterventionBatchInput{
			OperationID:                   "op_intervention",
			BatchID:                       "batch-2",
			ResolutionRequestID:           "33333333-3333-4333-8333-333333333333",
			Scope:                         "single",
			SelectedInterventionIDs:       []string{batch2[1].ID},
			ExpectedItemCount:             2,
			ExpectedVersions:              resolutionVersions(batch2),
			ExpectedRequestRevisionHashes: resolutionHashes(batch2),
			Action:                        map[string]any{"type": "skip_interaction"},
		},
	)
	if err != nil || resolvedBatch2[1].Status != "resolved" {
		t.Fatalf("resolve batch2 = %#v err=%v", resolvedBatch2, err)
	}
	cancelled, idempotent, err := aliceInterventions.Cancel(
		ctx, batch2[0].ID, opIntPtr(1),
	)
	if err != nil || idempotent || cancelled.Status != "cancelled" ||
		cancelled.Version != 2 || cancelled.ResolvedAt == nil {
		t.Fatalf("Cancel = %#v idem=%v err=%v", cancelled, idempotent, err)
	}
	replayedCancel, idempotent, err := aliceInterventions.Cancel(
		ctx, batch2[0].ID, opIntPtr(2),
	)
	if err != nil || !idempotent || replayedCancel.Status != "cancelled" {
		t.Fatalf("Cancel replay = %#v idem=%v err=%v", replayedCancel, idempotent, err)
	}
	if _, _, err := aliceInterventions.Cancel(
		ctx, batch2[0].ID, opIntPtr(1),
	); !errors.Is(err, store.ErrInterventionInvalidState) {
		t.Fatalf("stale Cancel err = %v", err)
	}
	if _, _, err := aliceInterventions.Cancel(
		ctx, resolvedBatch2[1].ID, nil,
	); !errors.Is(err, store.ErrInterventionInvalidState) {
		t.Fatalf("cancel resolved err = %v", err)
	}

	clock = clock.Add(time.Minute)
	createWaitingOperation(t, aliceWS, "op_ws_intervention", strPtr("agt_ws_public"))
	workspaceBatch, _, err := aliceWSInterventions.CreateBatch(
		ctx,
		store.CreateAgentInterventionBatchInput{
			OperationID:             "op_ws_intervention",
			BatchID:                 "batch-ws",
			ActivityKey:             "activity-ws",
			Source:                  "runtime",
			StepIndex:               1,
			SystemActionEligibility: "review_only",
			Deadline:                clock.Add(time.Hour),
			Items:                   interventionItems(40),
		},
	)
	if err != nil || len(workspaceBatch) != 2 {
		t.Fatalf("workspace CreateBatch = %#v err=%v", workspaceBatch, err)
	}
	if visible, err := bobWSInterventions.Get(ctx, workspaceBatch[0].ID); err != nil ||
		visible.ID != workspaceBatch[0].ID {
		t.Fatalf("workspace member Get = %#v err=%v", visible, err)
	}
	if _, err := bobWSInterventions.Get(ctx, rows[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-workspace Get err = %v", err)
	}
	clock = clock.Add(time.Minute)
	_, workspaceResolution, _, err := bobWSInterventions.ResolveBatch(
		ctx,
		store.ResolveAgentInterventionBatchInput{
			OperationID:                   "op_ws_intervention",
			BatchID:                       "batch-ws",
			ResolutionRequestID:           "44444444-4444-4444-8444-444444444444",
			Scope:                         "single",
			SelectedInterventionIDs:       []string{workspaceBatch[0].ID},
			ExpectedItemCount:             2,
			ExpectedVersions:              resolutionVersions(workspaceBatch),
			ExpectedRequestRevisionHashes: resolutionHashes(workspaceBatch),
			Action:                        map[string]any{"type": "approve"},
		},
	)
	if err != nil || workspaceResolution.UserID != "alice" ||
		workspaceResolution.ActorID != "bob" ||
		workspaceResolution.WorkspaceID == nil ||
		*workspaceResolution.WorkspaceID != wsOne {
		t.Fatalf("workspace resolution = %#v err=%v", workspaceResolution, err)
	}
	if _, err := aliceWSInterventions.GetResolution(
		ctx, workspaceResolution.ResolutionRequestID,
	); err != nil {
		t.Fatalf("owner GetResolution workspace: %v", err)
	}
	if _, err := bobWS2Interventions.GetResolution(
		ctx, workspaceResolution.ID,
	); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-workspace GetResolution err = %v", err)
	}
	if _, err := bobWS2Interventions.Get(
		ctx, workspaceBatch[0].ID,
	); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-workspace Get intervention err = %v", err)
	}

	if _, err := pgtest.DB.ExecContext(
		ctx, `DELETE FROM agent_operations WHERE id = $1`, "op_intervention",
	); err != nil {
		t.Fatalf("delete operation for cascade: %v", err)
	}
	if count := countRows(t,
		`SELECT count(*) FROM agent_interventions WHERE operation_id = $1`,
		"op_intervention",
	); count != 0 {
		t.Fatalf("cascade left %d interventions", count)
	}
	if count := countRows(t,
		`SELECT count(*) FROM agent_intervention_resolutions WHERE operation_id = $1`,
		"op_intervention",
	); count != 0 {
		t.Fatalf("cascade left %d resolutions", count)
	}
}
