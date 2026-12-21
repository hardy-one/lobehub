package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestOperationAndInterventionHandlersWorkspacePermissions(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertRawAgent(t, "agt_ws_op_public", "alice", strPtr(wsOne), "public", "ws-op-public", false)
	insertRawAgent(t, "agt_ws_op_private", "alice", strPtr(wsOne), "private", "ws-op-private", false)
	insertRawAgent(t, "agt_ws_two_op", "alice", strPtr(wsTwo), "public", "ws-two-op", false)

	clock := time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startOperationAPIServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startOperationAPIServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startOperationAPIServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startOperationAPIServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	aliceTwo := startOperationAPIServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	createdResp, err := alice.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_ws_api_public"),
			AgentId:     strPtr("agt_ws_op_public"),
			Model:       strPtr("gpt-5"),
		}),
	)
	if err != nil {
		t.Fatalf("workspace CreateOperation: %v", err)
	}
	publicOp := createdResp.Msg.GetOperation()
	if publicOp.GetWorkspaceId() != wsOne || publicOp.GetUserId() != "alice" {
		t.Fatalf("workspace operation = %#v", publicOp)
	}
	if got, err := bob.operations.GetOperation(
		ctx,
		connect.NewRequest(&agentv1.GetOperationRequest{Id: publicOp.GetId()}),
	); err != nil || got.Msg.GetOperation().GetId() != publicOp.GetId() {
		t.Fatalf("member Get public-agent op = %#v err=%v", got.Msg, err)
	}
	if got, err := carol.operations.GetOperation(
		ctx,
		connect.NewRequest(&agentv1.GetOperationRequest{Id: publicOp.GetId()}),
	); err != nil || got.Msg.GetOperation().GetId() != publicOp.GetId() {
		t.Fatalf("viewer Get public-agent op = %#v err=%v", got.Msg, err)
	}
	_, err = dave.operations.GetOperation(
		ctx,
		connect.NewRequest(&agentv1.GetOperationRequest{Id: publicOp.GetId()}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceTwo.operations.GetOperation(
		ctx,
		connect.NewRequest(&agentv1.GetOperationRequest{Id: publicOp.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = carol.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_ws_viewer_rejected"),
			AgentId:     strPtr("agt_ws_op_public"),
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = dave.operations.ListOperations(
		ctx, connect.NewRequest(&agentv1.ListOperationsRequest{}),
	)
	requireCode(t, err, connect.CodePermissionDenied)

	bobCreated, err := bob.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_ws_api_bob"),
			AgentId:     strPtr("agt_ws_op_public"),
		}),
	)
	if err != nil || bobCreated.Msg.GetOperation().GetUserId() != "bob" {
		t.Fatalf("member CreateOperation = %#v err=%v", bobCreated.Msg, err)
	}
	bobList, err := bob.operations.ListOperations(
		ctx,
		connect.NewRequest(&agentv1.ListOperationsRequest{
			AgentId: strPtr("agt_ws_op_public"),
		}),
	)
	if err != nil || bobList.Msg.GetTotal() != 2 ||
		len(bobList.Msg.GetItems()) != 2 {
		t.Fatalf("member ListOperations = %#v err=%v", bobList.Msg, err)
	}

	_, err = alice.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_ws_cross_agent"),
			AgentId:     strPtr("agt_ws_two_op"),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	privateResp, err := alice.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_ws_api_private"),
			AgentId:     strPtr("agt_ws_op_private"),
		}),
	)
	if err != nil {
		t.Fatalf("Create private-agent op: %v", err)
	}
	_, err = bob.operations.GetOperation(
		ctx,
		connect.NewRequest(&agentv1.GetOperationRequest{
			Id: privateResp.Msg.GetOperation().GetId(),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	noAgentResp, err := alice.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_ws_api_no_agent"),
		}),
	)
	if err != nil {
		t.Fatalf("Create no-agent op: %v", err)
	}
	_, err = bob.operations.GetOperation(
		ctx,
		connect.NewRequest(&agentv1.GetOperationRequest{
			Id: noAgentResp.Msg.GetOperation().GetId(),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	_, err = alice.operations.UpdateOperationStatus(
		ctx,
		connect.NewRequest(&agentv1.UpdateOperationStatusRequest{
			Id:             publicOp.GetId(),
			Status:         agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_HUMAN,
			ExpectedStatus: agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING.Enum(),
		}),
	)
	if err != nil {
		t.Fatalf("park workspace operation: %v", err)
	}
	batchResp, err := alice.interventions.CreateInterventionBatch(
		ctx,
		connect.NewRequest(&agentv1.CreateInterventionBatchRequest{
			OperationId:             publicOp.GetId(),
			BatchId:                 "batch-ws-api",
			ActivityKey:             "activity-ws-api",
			Source:                  agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_RUNTIME,
			StepIndex:               1,
			SystemActionEligibility: agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_REVIEW_ONLY,
			Deadline:                apiTS(clock.Add(time.Hour)),
			Items:                   apiInterventionItems(t, 60),
		}),
	)
	if err != nil {
		t.Fatalf("workspace CreateInterventionBatch: %v", err)
	}
	items := batchResp.Msg.GetInterventions()
	if len(items) != 2 {
		t.Fatalf("workspace batch = %#v", batchResp.Msg)
	}
	if got, err := carol.interventions.GetIntervention(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionRequest{Id: items[0].GetId()}),
	); err != nil || got.Msg.GetIntervention().GetId() != items[0].GetId() {
		t.Fatalf("viewer GetIntervention = %#v err=%v", got.Msg, err)
	}
	_, err = dave.interventions.GetIntervention(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionRequest{Id: items[0].GetId()}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceTwo.interventions.GetIntervention(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionRequest{Id: items[0].GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)

	resolveRequest := &agentv1.ResolveInterventionBatchRequest{
		OperationId:             publicOp.GetId(),
		BatchId:                 "batch-ws-api",
		ResolutionRequestId:     "55555555-5555-4555-8555-555555555555",
		Scope:                   agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_SINGLE,
		SelectedInterventionIds: []string{items[0].GetId()},
		ExpectedItemCount:       2,
		ExpectedVersions: map[string]int32{
			items[0].GetId(): 1,
			items[1].GetId(): 1,
		},
		ExpectedRequestRevisionHashes: map[string]string{
			items[0].GetId(): items[0].GetRequestRevisionHash(),
			items[1].GetId(): items[1].GetRequestRevisionHash(),
		},
		Action: mustStruct(t, map[string]any{"type": "approve"}),
	}
	_, err = carol.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(resolveRequest),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = dave.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(resolveRequest),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	resolved, err := bob.interventions.ResolveInterventionBatch(
		ctx, connect.NewRequest(resolveRequest),
	)
	if err != nil || resolved.Msg.GetResolution().GetUserId() != "alice" ||
		resolved.Msg.GetResolution().GetActorId() != "bob" ||
		resolved.Msg.GetResolution().GetWorkspaceId() != wsOne {
		t.Fatalf("member ResolveInterventionBatch = %#v err=%v", resolved.Msg, err)
	}
	resolutionID := resolved.Msg.GetResolution().GetId()
	if got, err := carol.interventions.GetInterventionResolution(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionResolutionRequest{
			Id: strPtr(resolutionID),
		}),
	); err != nil || got.Msg.GetResolution().GetId() != resolutionID {
		t.Fatalf("viewer GetInterventionResolution = %#v err=%v", got.Msg, err)
	}
	_, err = aliceTwo.interventions.GetInterventionResolution(
		ctx,
		connect.NewRequest(&agentv1.GetInterventionResolutionRequest{
			Id: strPtr(resolutionID),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	doneResp, err := bob.operations.UpdateOperationStatus(
		ctx,
		connect.NewRequest(&agentv1.UpdateOperationStatusRequest{
			Id:             publicOp.GetId(),
			Status:         agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_DONE,
			ExpectedStatus: agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_HUMAN.Enum(),
		}),
	)
	if err != nil || doneResp.Msg.GetOperation().GetStatus() !=
		agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_DONE {
		t.Fatalf("member UpdateOperationStatus = %#v err=%v", doneResp.Msg, err)
	}
}
