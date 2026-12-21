package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func createWaitingOperationForIntervention(
	t *testing.T,
	client operationAPIServer,
	ctx context.Context,
	operationID string,
	agentID *string,
) {
	t.Helper()
	_, err := client.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr(operationID),
			AgentId:     agentID,
			Model:       strPtr("gpt-5"),
		}),
	)
	if err != nil {
		t.Fatalf("CreateOperation %s: %v", operationID, err)
	}
	_, err = client.operations.UpdateOperationStatus(
		ctx,
		connect.NewRequest(&agentv1.UpdateOperationStatusRequest{
			Id:             operationID,
			Status:         agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_HUMAN,
			ExpectedStatus: agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING.Enum(),
		}),
	)
	if err != nil {
		t.Fatalf("park operation %s: %v", operationID, err)
	}
}

func TestInterventionHandlerPersonalFlow(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_int_api_alice", "alice", nil, "private", "int-api-alice", false)

	clock := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startOperationAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startOperationAPIServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	anonymous := startOperationAPIServer(t, pgtest.DB, testAnonymousActor(t), opts...)
	createWaitingOperationForIntervention(
		t, alice, ctx, "op_int_api_1", strPtr("agt_int_api_alice"),
	)

	batch := &agentv1.CreateInterventionBatchRequest{
		OperationId:             "op_int_api_1",
		BatchId:                 "batch-api-1",
		ActivityKey:             "activity-api-1",
		Source:                  agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_RUNTIME,
		ApprovalMode:            agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_MANUAL,
		StepIndex:               2,
		SystemActionEligibility: agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_REVIEW_ONLY,
		Deadline:                apiTS(clock.Add(time.Hour)),
		Items:                   apiInterventionItems(t, 1),
	}
	createdResp, err := alice.interventions.CreateInterventionBatch(
		ctx, connect.NewRequest(batch),
	)
	if err != nil {
		t.Fatalf("CreateInterventionBatch: %v", err)
	}
	items := createdResp.Msg.GetInterventions()
	if !createdResp.Msg.GetCreated() || len(items) != 2 {
		t.Fatalf("created batch = %#v", createdResp.Msg)
	}
	first, second := items[0], items[1]
	if first.GetOperationId() != "op_int_api_1" ||
		first.GetBatchId() != "batch-api-1" ||
		first.GetUserId() != "alice" ||
		first.GetWorkspaceId() != "" ||
		first.GetSource() != agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_RUNTIME ||
		first.GetApprovalMode() != agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_MANUAL ||
		first.GetInteractionKind() != agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_TOOL_APPROVAL ||
		first.GetSurface() != agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_BINARY ||
		first.GetSystemActionEligibility() != agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_REVIEW_ONLY ||
		first.GetStatus() != agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_PENDING ||
		first.GetItemIndex() != 0 || first.GetItemCount() != 2 || !first.GetSealed() ||
		first.GetVersion() != 1 || first.GetDeadline().AsTime().Unix() != clock.Add(time.Hour).Unix() ||
		second.GetItemIndex() != 1 || second.GetToolCallId() != "call-2" ||
		len(first.GetAllowedActions()) != 3 {
		t.Fatalf("created interventions = %#v", items)
	}
	replayed, err := alice.interventions.CreateInterventionBatch(
		ctx, connect.NewRequest(batch),
	)
	if err != nil || replayed.Msg.GetCreated() ||
		replayed.Msg.GetInterventions()[0].GetId() != first.GetId() {
		t.Fatalf("replayed batch = %#v err=%v", replayed.Msg, err)
	}
	conflicting := proto.Clone(batch).(*agentv1.CreateInterventionBatchRequest)
	conflicting.StepIndex = 4
	_, err = alice.interventions.CreateInterventionBatch(
		ctx, connect.NewRequest(conflicting),
	)
	requireCode(t, err, connect.CodeAlreadyExists)
	pastDeadline := proto.Clone(batch).(*agentv1.CreateInterventionBatchRequest)
	pastDeadline.BatchId = "batch-api-past"
	pastDeadline.ActivityKey = "activity-api-past"
	pastDeadline.Deadline = apiTS(clock.Add(-time.Minute))
	_, err = alice.interventions.CreateInterventionBatch(
		ctx, connect.NewRequest(pastDeadline),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	_, err = bob.interventions.GetIntervention(
		ctx, connect.NewRequest(&agentv1.GetInterventionRequest{Id: first.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	listResp, err := alice.interventions.ListInterventions(
		ctx,
		connect.NewRequest(&agentv1.ListInterventionsRequest{
			OperationId:     strPtr("op_int_api_1"),
			BatchId:         strPtr("batch-api-1"),
			Status:          agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_PENDING.Enum(),
			Source:          agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_RUNTIME.Enum(),
			InteractionKind: agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_QUESTION.Enum(),
			Limit:           1,
		}),
	)
	if err != nil || listResp.Msg.GetTotal() != 1 ||
		len(listResp.Msg.GetItems()) != 1 ||
		listResp.Msg.GetItems()[0].GetId() != second.GetId() {
		t.Fatalf("ListInterventions filtered = %#v err=%v", listResp.Msg, err)
	}
	pageResp, err := alice.interventions.ListInterventions(
		ctx,
		connect.NewRequest(&agentv1.ListInterventionsRequest{
			OperationId: strPtr("op_int_api_1"), Limit: 1, Offset: 1,
		}),
	)
	if err != nil || pageResp.Msg.GetTotal() != 2 || len(pageResp.Msg.GetItems()) != 1 ||
		pageResp.Msg.GetItems()[0].GetId() != second.GetId() {
		t.Fatalf("ListInterventions page = %#v err=%v", pageResp.Msg, err)
	}
	bobList, err := bob.interventions.ListInterventions(
		ctx, connect.NewRequest(&agentv1.ListInterventionsRequest{}),
	)
	if err != nil || bobList.Msg.GetTotal() != 0 {
		t.Fatalf("cross-user ListInterventions = %#v err=%v", bobList.Msg, err)
	}
	_, err = anonymous.interventions.ListInterventions(
		ctx, connect.NewRequest(&agentv1.ListInterventionsRequest{}),
	)
	requireCode(t, err, connect.CodeUnauthenticated)

	clock = clock.Add(time.Minute)
	firstResolutionRequest := "11111111-1111-4111-8111-111111111111"
	resolveRequest := &agentv1.ResolveInterventionBatchRequest{
		OperationId:             "op_int_api_1",
		BatchId:                 "batch-api-1",
		ResolutionRequestId:     firstResolutionRequest,
		Scope:                   agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_SINGLE,
		SelectedInterventionIds: []string{first.GetId()},
		ExpectedItemCount:       2,
		ExpectedVersions:        map[string]int32{first.GetId(): 1, second.GetId(): 1},
		ExpectedRequestRevisionHashes: map[string]string{
			first.GetId():  first.GetRequestRevisionHash(),
			second.GetId(): second.GetRequestRevisionHash(),
		},
		Action: mustStruct(t, map[string]any{"type": "approve"}),
	}
	resolveResp, err := alice.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(resolveRequest),
	)
	if err != nil {
		t.Fatalf("ResolveInterventionBatch: %v", err)
	}
	resolution := resolveResp.Msg.GetResolution()
	resolvedItems := resolveResp.Msg.GetInterventions()
	if resolveResp.Msg.GetIdempotent() || len(resolvedItems) != 2 ||
		resolvedItems[0].GetStatus() != agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_RESOLVED ||
		resolvedItems[0].GetResolutionId() != resolution.GetId() ||
		resolvedItems[0].GetVersion() != 2 ||
		resolvedItems[1].GetStatus() != agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_PENDING ||
		resolvedItems[1].GetResolutionId() != "" ||
		resolution.GetStatus() != agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_COMPLETED ||
		resolution.GetActorId() != "alice" || resolution.GetUserId() != "alice" ||
		resolution.GetScope() != agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_SINGLE ||
		resolution.GetSelectedInterventionIds()[0] != first.GetId() ||
		resolution.GetExpectedItemCount() != 2 ||
		resolution.GetAction().AsMap()["type"] != "approve" ||
		resolution.GetTerminalAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("resolved batch = %#v resolution=%#v", resolvedItems, resolution)
	}

	interventionResp, err := alice.interventions.GetIntervention(
		ctx, connect.NewRequest(&agentv1.GetInterventionRequest{Id: first.GetId()}),
	)
	if err != nil || interventionResp.Msg.GetResolution() == nil ||
		interventionResp.Msg.GetResolution().GetId() != resolution.GetId() {
		t.Fatalf("GetIntervention with resolution = %#v err=%v", interventionResp.Msg, err)
	}
	byID, err := alice.interventions.GetInterventionResolution(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionResolutionRequest{
			Id: strPtr(resolution.GetId()),
		}),
	)
	if err != nil || byID.Msg.GetResolution().GetId() != resolution.GetId() {
		t.Fatalf("GetInterventionResolution by id = %#v err=%v", byID.Msg, err)
	}
	byRequest, err := alice.interventions.GetInterventionResolution(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionResolutionRequest{
			ResolutionRequestId: strPtr(firstResolutionRequest),
		}),
	)
	if err != nil || byRequest.Msg.GetResolution().GetId() != resolution.GetId() {
		t.Fatalf("GetInterventionResolution by request = %#v err=%v", byRequest.Msg, err)
	}
	_, err = alice.interventions.GetInterventionResolution(
		ctx, connect.NewRequest(&agentv1.GetInterventionResolutionRequest{}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.interventions.GetInterventionResolution(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionResolutionRequest{
			Id:                  strPtr(resolution.GetId()),
			ResolutionRequestId: strPtr("different"),
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	clock = clock.Add(time.Minute)
	replayedResolve, err := alice.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(resolveRequest),
	)
	if err != nil || !replayedResolve.Msg.GetIdempotent() ||
		replayedResolve.Msg.GetResolution().GetId() != resolution.GetId() ||
		replayedResolve.Msg.GetInterventions()[0].GetStatus() !=
			agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_RESOLVED {
		t.Fatalf("replayed Resolve = %#v err=%v", replayedResolve.Msg, err)
	}
	conflictingResolve := proto.Clone(resolveRequest).(*agentv1.ResolveInterventionBatchRequest)
	conflictingResolve.Action = mustStruct(t, map[string]any{"type": "reject_continue"})
	_, err = alice.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(conflictingResolve),
	)
	requireCode(t, err, connect.CodeAlreadyExists)
	staleResolve := proto.Clone(resolveRequest).(*agentv1.ResolveInterventionBatchRequest)
	staleResolve.ResolutionRequestId = "22222222-2222-4222-8222-222222222222"
	staleResolve.SelectedInterventionIds = []string{second.GetId()}
	staleResolve.Action = mustStruct(t, map[string]any{"type": "submit_answers"})
	_, err = alice.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(staleResolve),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
	staleResolve.ExpectedVersions = map[string]int32{
		first.GetId():  2,
		second.GetId(): 1,
	}
	secondResolve, err := alice.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(staleResolve),
	)
	if err != nil || secondResolve.Msg.GetInterventions()[1].GetStatus() !=
		agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_RESOLVED ||
		secondResolve.Msg.GetResolution().GetId() == resolution.GetId() {
		t.Fatalf("second Resolve = %#v err=%v", secondResolve.Msg, err)
	}
	resolutionList, err := alice.interventions.ListInterventionResolutions(
		ctx,
		connect.NewRequest(&agentv1.ListInterventionResolutionsRequest{
			OperationId: strPtr("op_int_api_1"),
			BatchId:     strPtr("batch-api-1"),
			Status:      agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_COMPLETED.Enum(),
			Source:      agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_RUNTIME.Enum(),
			ActorId:     strPtr("alice"),
			Limit:       1,
		}),
	)
	if err != nil || resolutionList.Msg.GetTotal() != 2 ||
		len(resolutionList.Msg.GetItems()) != 1 ||
		resolutionList.Msg.GetItems()[0].GetId() != secondResolve.Msg.GetResolution().GetId() {
		t.Fatalf("ListInterventionResolutions = %#v err=%v", resolutionList.Msg, err)
	}
	_, err = bob.interventions.GetInterventionResolution(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionResolutionRequest{
			Id: strPtr(resolution.GetId()),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	clock = clock.Add(time.Minute)
	batch2, err := alice.interventions.CreateInterventionBatch(
		ctx,
		connect.NewRequest(&agentv1.CreateInterventionBatchRequest{
			OperationId:             "op_int_api_1",
			BatchId:                 "batch-api-2",
			ActivityKey:             "activity-api-2",
			Source:                  agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_RUNTIME,
			StepIndex:               3,
			SystemActionEligibility: agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_REVIEW_ONLY,
			Deadline:                apiTS(clock.Add(time.Hour)),
			Items:                   apiInterventionItems(t, 20),
		}),
	)
	if err != nil || len(batch2.Msg.GetInterventions()) != 2 {
		t.Fatalf("Create batch2 = %#v err=%v", batch2.Msg, err)
	}
	batch2Items := batch2.Msg.GetInterventions()
	disallowedAction := &agentv1.ResolveInterventionBatchRequest{
		OperationId:             "op_int_api_1",
		BatchId:                 "batch-api-2",
		ResolutionRequestId:     "33333333-3333-4333-8333-333333333333",
		Scope:                   agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_SINGLE,
		SelectedInterventionIds: []string{batch2Items[1].GetId()},
		ExpectedItemCount:       2,
		ExpectedVersions: map[string]int32{
			batch2Items[0].GetId(): 1,
			batch2Items[1].GetId(): 1,
		},
		ExpectedRequestRevisionHashes: map[string]string{
			batch2Items[0].GetId(): batch2Items[0].GetRequestRevisionHash(),
			batch2Items[1].GetId(): batch2Items[1].GetRequestRevisionHash(),
		},
		Action: mustStruct(t, map[string]any{"type": "approve"}),
	}
	_, err = alice.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(disallowedAction),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	disallowedAction.Action = mustStruct(t, map[string]any{"type": "skip_interaction"})
	if _, err := alice.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(disallowedAction),
	); err != nil {
		t.Fatalf("resolve batch2: %v", err)
	}
	cancelledResp, err := alice.interventions.CancelIntervention(
		ctx,
		connect.NewRequest(&agentv1.CancelInterventionRequest{
			Id:              batch2Items[0].GetId(),
			ExpectedVersion: apiInt32Ptr(1),
		}),
	)
	if err != nil || cancelledResp.Msg.GetIdempotent() ||
		cancelledResp.Msg.GetIntervention().GetStatus() !=
			agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_CANCELLED ||
		cancelledResp.Msg.GetIntervention().GetVersion() != 2 {
		t.Fatalf("CancelIntervention = %#v err=%v", cancelledResp.Msg, err)
	}
	replayedCancel, err := alice.interventions.CancelIntervention(
		ctx,
		connect.NewRequest(&agentv1.CancelInterventionRequest{
			Id:              batch2Items[0].GetId(),
			ExpectedVersion: apiInt32Ptr(2),
		}),
	)
	if err != nil || !replayedCancel.Msg.GetIdempotent() {
		t.Fatalf("replayed Cancel = %#v err=%v", replayedCancel.Msg, err)
	}
	_, err = alice.interventions.CancelIntervention(
		ctx,
		connect.NewRequest(&agentv1.CancelInterventionRequest{
			Id:              batch2Items[0].GetId(),
			ExpectedVersion: apiInt32Ptr(1),
		}),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = alice.interventions.CancelIntervention(
		ctx,
		connect.NewRequest(&agentv1.CancelInterventionRequest{
			Id: batch2Items[1].GetId(),
		}),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
}
