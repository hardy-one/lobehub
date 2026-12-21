package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestOperationHandlerFlowAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_op_api_alice", "alice", nil, "private", "op-api-alice", false)
	insertRawAgent(t, "agt_op_api_bob", "bob", nil, "private", "op-api-bob", false)

	clock := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startOperationAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startOperationAPIServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	anonymous := startOperationAPIServer(t, pgtest.DB, testAnonymousActor(t), opts...)

	createRequest := &agentv1.CreateOperationRequest{
		OperationId:      strPtr("op_api_1"),
		AgentId:          strPtr("agt_op_api_alice"),
		Model:            strPtr("gpt-5"),
		Provider:         strPtr("openai"),
		Trigger:          strPtr("chat"),
		MaxSteps:         apiInt32Ptr(9),
		StepCount:        apiInt32Ptr(1),
		TotalCost:        apiFloat64Ptr(1.5),
		TotalInputTokens: apiInt64Ptr(120),
		Metadata:         mustStruct(t, map[string]any{"trace": "api"}),
		AppContext:       mustStruct(t, map[string]any{"sourceMessageId": "msg_1"}),
		ModelRuntimeConfig: mustStruct(t, map[string]any{
			"reasoning": map[string]any{"effort": "high"},
		}),
	}
	createdResp, err := alice.operations.CreateOperation(
		ctx, connect.NewRequest(createRequest),
	)
	if err != nil {
		t.Fatalf("CreateOperation: %v", err)
	}
	created := createdResp.Msg.GetOperation()
	if !createdResp.Msg.GetCreated() || created.GetId() != "op_api_1" ||
		created.GetUserId() != "alice" || created.GetWorkspaceId() != "" ||
		created.GetAgentId() != "agt_op_api_alice" ||
		created.GetStatus() != agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING ||
		created.GetStartedAt().AsTime().Unix() != clock.Unix() ||
		created.GetCurrency() != "USD" || created.GetTotalCost() != 1.5 ||
		created.GetTotalInputTokens() != 120 || created.GetMaxSteps() != 9 ||
		created.GetMetadata().AsMap()["trace"] != "api" ||
		created.GetModelRuntimeConfig().AsMap()["reasoning"] == nil ||
		created.GetCreatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("created operation = %#v", created)
	}
	replayedResp, err := alice.operations.CreateOperation(
		ctx, connect.NewRequest(createRequest),
	)
	if err != nil || replayedResp.Msg.GetCreated() ||
		replayedResp.Msg.GetOperation().GetId() != created.GetId() {
		t.Fatalf("replayed CreateOperation = %#v err=%v", replayedResp.Msg, err)
	}
	conflictRequest := proto.Clone(createRequest).(*agentv1.CreateOperationRequest)
	conflictRequest.Model = strPtr("gpt-5-mini")
	_, err = alice.operations.CreateOperation(
		ctx, connect.NewRequest(conflictRequest),
	)
	requireCode(t, err, connect.CodeAlreadyExists)

	getResp, err := alice.operations.GetOperation(
		ctx, connect.NewRequest(&agentv1.GetOperationRequest{Id: created.GetId()}),
	)
	if err != nil || getResp.Msg.GetOperation().GetId() != created.GetId() {
		t.Fatalf("GetOperation = %#v err=%v", getResp.Msg, err)
	}
	_, err = bob.operations.GetOperation(
		ctx, connect.NewRequest(&agentv1.GetOperationRequest{Id: created.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = anonymous.operations.ListOperations(
		ctx, connect.NewRequest(&agentv1.ListOperationsRequest{}),
	)
	requireCode(t, err, connect.CodeUnauthenticated)

	clock = clock.Add(time.Minute)
	listResp, err := alice.operations.ListOperations(
		ctx,
		connect.NewRequest(&agentv1.ListOperationsRequest{
			Status:      agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING.Enum(),
			AgentId:     strPtr("agt_op_api_alice"),
			CreatedFrom: apiTS(clock.Add(-time.Hour)),
			CreatedTo:   apiTS(clock.Add(time.Hour)),
			Limit:       3,
			Offset:      0,
		}),
	)
	if err != nil || listResp.Msg.GetTotal() != 1 ||
		len(listResp.Msg.GetItems()) != 1 ||
		listResp.Msg.GetItems()[0].GetId() != created.GetId() {
		t.Fatalf("ListOperations = %#v err=%v", listResp.Msg, err)
	}
	unspecified := agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED
	_, err = alice.operations.ListOperations(
		ctx,
		connect.NewRequest(&agentv1.ListOperationsRequest{Status: &unspecified}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	waitingResp, err := alice.operations.UpdateOperationStatus(
		ctx,
		connect.NewRequest(&agentv1.UpdateOperationStatusRequest{
			Id:             created.GetId(),
			Status:         agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_HUMAN,
			ExpectedStatus: agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING.Enum(),
		}),
	)
	if err != nil || waitingResp.Msg.GetIdempotent() ||
		waitingResp.Msg.GetOperation().GetStatus() !=
			agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_HUMAN {
		t.Fatalf("UpdateOperationStatus waiting = %#v err=%v", waitingResp.Msg, err)
	}
	clock = clock.Add(time.Minute)
	doneRequest := &agentv1.UpdateOperationStatusRequest{
		Id:             created.GetId(),
		Status:         agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_DONE,
		ExpectedStatus: agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_HUMAN.Enum(),
		StepCount:      apiInt32Ptr(4),
		ToolCalls:      apiInt32Ptr(2),
		TotalCost:      apiFloat64Ptr(2.75),
		Error:          mustValue(t, map[string]any{"message": "recovered"}),
		MetadataPatch:  mustStruct(t, map[string]any{"result": "done"}),
	}
	doneResp, err := alice.operations.UpdateOperationStatus(
		ctx, connect.NewRequest(doneRequest),
	)
	if err != nil || doneResp.Msg.GetIdempotent() ||
		doneResp.Msg.GetOperation().GetStatus() !=
			agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_DONE ||
		doneResp.Msg.GetOperation().GetCompletionReason() !=
			agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_DONE ||
		doneResp.Msg.GetOperation().GetCompletedAt().AsTime().Unix() != clock.Unix() ||
		doneResp.Msg.GetOperation().GetTotalCost() != 2.75 ||
		doneResp.Msg.GetOperation().GetStepCount() != 4 ||
		doneResp.Msg.GetOperation().GetMetadata().AsMap()["result"] != "done" {
		t.Fatalf("UpdateOperationStatus done = %#v err=%v", doneResp.Msg, err)
	}
	doneRequest.ExpectedStatus = nil
	replayedDone, err := alice.operations.UpdateOperationStatus(
		ctx, connect.NewRequest(doneRequest),
	)
	if err != nil || !replayedDone.Msg.GetIdempotent() ||
		replayedDone.Msg.GetOperation().GetStatus() !=
			agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_DONE {
		t.Fatalf("idempotent terminal update = %#v err=%v", replayedDone.Msg, err)
	}
	doneRequest.TotalCost = apiFloat64Ptr(3)
	_, err = alice.operations.UpdateOperationStatus(
		ctx, connect.NewRequest(doneRequest),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = alice.operations.UpdateOperationStatus(
		ctx,
		connect.NewRequest(&agentv1.UpdateOperationStatusRequest{
			Id:     created.GetId(),
			Status: agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING,
		}),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)

	clock = clock.Add(time.Minute)
	secondResp, err := alice.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_api_2"),
			Model:       strPtr("gpt-5-mini"),
			Trigger:     strPtr("signal"),
		}),
	)
	if err != nil || secondResp.Msg.GetOperation().GetId() != "op_api_2" {
		t.Fatalf("CreateOperation second = %#v err=%v", secondResp.Msg, err)
	}
	page, err := alice.operations.ListOperations(
		ctx,
		connect.NewRequest(&agentv1.ListOperationsRequest{Limit: 1, Offset: 1}),
	)
	if err != nil || page.Msg.GetTotal() != 2 || len(page.Msg.GetItems()) != 1 ||
		page.Msg.GetItems()[0].GetId() != created.GetId() {
		t.Fatalf("ListOperations page = %#v err=%v", page.Msg, err)
	}
	_, err = alice.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_api_bad_agent"),
			AgentId:     strPtr("agt_op_api_bob"),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.operations.CreateOperation(
		ctx,
		connect.NewRequest(&agentv1.CreateOperationRequest{
			OperationId: strPtr("op_api_bad_cost"),
			TotalCost:   apiFloat64Ptr(-1),
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	nilDB := startOperationAPIServer(
		t, nil, testActor(t, "alice", ""), opts...,
	)
	_, err = nilDB.operations.GetOperation(
		ctx,
		connect.NewRequest(&agentv1.GetOperationRequest{Id: "op_api_1"}),
	)
	requireGenericInternal(t, err)
}
