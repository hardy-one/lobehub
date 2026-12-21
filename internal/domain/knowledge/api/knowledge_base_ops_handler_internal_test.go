package api

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func actorContext(t *testing.T, userID, workspaceID string) context.Context {
	t.Helper()
	return kernel.WithActorContext(context.Background(), mustTestActor(t, userID, workspaceID))
}

func TestKnowledgeBaseOpsHandlerSetVisibilityAndPublishMapping(t *testing.T) {
	ctx := actorContext(t, "user-1", "ws-1")
	fake := &fakeKnowledgeBaseStore{
		record: &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-1"},
	}
	handler, _ := newFakeHandler(fake)

	resp, err := handler.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb-1",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("SetKnowledgeBaseVisibility: %v", err)
	}
	if !resp.Msg.GetSuccess() {
		t.Fatal("success = false")
	}
	if !fake.setVisibilityCalled || fake.setVisibilityID != "kb-1" || fake.setVisibilityValue != "private" {
		t.Fatalf("SetVisibility call = (%v, %q, %q)",
			fake.setVisibilityCalled, fake.setVisibilityID, fake.setVisibilityValue)
	}

	// Creator-only.
	fake.record = &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-2"}
	_, err = handler.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb-1",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
	}))
	requireConnectCode(t, err, connect.CodePermissionDenied)

	// Personal scope rejects visibility changes.
	fake.record = &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-1"}
	personalCtx := actorContext(t, "user-1", "")
	_, err = handler.SetKnowledgeBaseVisibility(personalCtx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb-1",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
	}))
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	_, err = handler.PublishKnowledgeBaseToWorkspace(personalCtx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{Id: "kb-1"}))
	requireConnectCode(t, err, connect.CodeInvalidArgument)

	// Publish sets public.
	fake.setVisibilityCalled = false
	respPub, err := handler.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{Id: "kb-1"}))
	if err != nil {
		t.Fatalf("PublishKnowledgeBaseToWorkspace: %v", err)
	}
	if !respPub.Msg.GetSuccess() || fake.setVisibilityValue != "public" {
		t.Fatalf("publish result = (%v, %q)", respPub.Msg.GetSuccess(), fake.setVisibilityValue)
	}
}

func TestKnowledgeBaseOpsHandlerTransferAndCopyMapping(t *testing.T) {
	ctx := actorContext(t, "user-1", "ws-1")
	fake := &fakeKnowledgeBaseStore{
		record: &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-1"},
	}
	handler, _ := newFakeHandler(fake)

	resp, err := handler.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("  ws-2  "),
		TargetVisibility:  visibilityPointer(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("TransferKnowledgeBase: %v", err)
	}
	if resp.Msg.GetId() != "kb-1" || !fake.transferCalled {
		t.Fatalf("transfer response = %q called=%v", resp.Msg.GetId(), fake.transferCalled)
	}
	if fake.transferTargetWS == nil || *fake.transferTargetWS != "ws-2" ||
		fake.transferTargetUser != "user-1" ||
		fake.transferVisibility == nil || *fake.transferVisibility != "private" {
		t.Fatalf("transfer args = ws=%v user=%q visibility=%v",
			fake.transferTargetWS, fake.transferTargetUser, fake.transferVisibility)
	}

	fake.copyResultID = "kb-copied"
	respCopy, err := handler.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id: "kb-1",
	}))
	if err != nil {
		t.Fatalf("CopyKnowledgeBaseToWorkspace: %v", err)
	}
	if respCopy.Msg.GetId() != "kb-copied" || !fake.copyCalled {
		t.Fatalf("copy response = %q called=%v", respCopy.Msg.GetId(), fake.copyCalled)
	}
	if fake.copyTargetWS != nil || fake.copyTargetUser != "user-1" || fake.copyVisibility != nil {
		t.Fatalf("copy args = ws=%v user=%q visibility=%v",
			fake.copyTargetWS, fake.copyTargetUser, fake.copyVisibility)
	}

	// Dedicated libraries are rejected.
	fake.record = &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-1", Type: "agent"}
	_, err = handler.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
	}))
	requireConnectCode(t, err, connect.CodePermissionDenied)
}

func TestKnowledgeBaseOpsHandlerReorderTreeAndAgentSpacesMapping(t *testing.T) {
	ctx := actorContext(t, "user-1", "ws-1")
	fake := &fakeKnowledgeBaseStore{
		record:        &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-1"},
		reorderResult: true,
		repairResult:  3,
		treeHealth: store.KnowledgeTreeHealth{
			Cycle:       []store.KnowledgeTreeHealthIssue{{ID: "cycle_a", Name: "Cycle A"}},
			Orphan:      []store.KnowledgeTreeHealthIssue{{ID: "orphan", Name: "Orphan", ParentID: "foreign"}},
			Unreachable: 4,
		},
		agentSpaces: []store.AgentSpaceRecord{{
			ID: "kb-space", AgentID: "agt_1", Title: "Agent", Avatar: "", Description: "desc",
			BackgroundColor: "bg",
		}},
	}
	handler, _ := newFakeHandler(fake)

	sorter := knowledgev1.KnowledgeItemSorter_KNOWLEDGE_ITEM_SORTER_NAME
	sortType := knowledgev1.SortDirection_SORT_DIRECTION_DESC
	resp, err := handler.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
		KnowledgeBaseId: "kb-1",
		DragIds:         []string{"file-1", "file-2"},
		TargetId:        "docs-target",
		Position:        knowledgev1.ReorderPosition_REORDER_POSITION_AFTER,
		ParentId:        stringPointer("docs-folder"),
		Sorter:          &sorter,
		SortType:        &sortType,
	}))
	if err != nil {
		t.Fatalf("ReorderKnowledgeItems: %v", err)
	}
	if !resp.Msg.GetSuccess() || !fake.reorderCalled {
		t.Fatalf("reorder = success %v called %v", resp.Msg.GetSuccess(), fake.reorderCalled)
	}
	params := fake.reorderParams
	if params.KnowledgeBaseID != "kb-1" || params.TargetID != "docs-target" ||
		params.Position != "after" || params.Sorter != "name" || params.SortType != "desc" ||
		params.ParentID == nil || *params.ParentID != "docs-folder" ||
		len(params.DragIDs) != 2 {
		t.Fatalf("reorder params = %+v", params)
	}

	repairResp, err := handler.RepairKnowledgeTree(ctx, connect.NewRequest(&knowledgev1.RepairKnowledgeTreeRequest{
		KnowledgeBaseId: "kb-1",
	}))
	if err != nil {
		t.Fatalf("RepairKnowledgeTree: %v", err)
	}
	if repairResp.Msg.GetRepaired() != 3 || !fake.repairCalled || fake.repairID != "kb-1" {
		t.Fatalf("repair = %d called=%v id=%q",
			repairResp.Msg.GetRepaired(), fake.repairCalled, fake.repairID)
	}

	healthResp, err := handler.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
		KnowledgeBaseId: "kb-1",
	}))
	if err != nil {
		t.Fatalf("GetKnowledgeTreeHealth: %v", err)
	}
	health := healthResp.Msg
	if health.GetUnreachable() != 4 || len(health.GetCycle()) != 1 || len(health.GetOrphan()) != 1 {
		t.Fatalf("health = %+v", health)
	}
	if health.GetCycle()[0].GetId() != "cycle_a" || health.GetCycle()[0].ParentId != nil {
		t.Fatalf("cycle issue = %+v", health.GetCycle()[0])
	}
	if health.GetOrphan()[0].GetId() != "orphan" || health.GetOrphan()[0].GetParentId() != "foreign" {
		t.Fatalf("orphan issue = %+v", health.GetOrphan()[0])
	}

	spacesResp, err := handler.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("GetAgentSpaces: %v", err)
	}
	if len(spacesResp.Msg.GetSpaces()) != 1 {
		t.Fatalf("spaces = %+v", spacesResp.Msg.GetSpaces())
	}
	space := spacesResp.Msg.GetSpaces()[0]
	if space.GetId() != "kb-space" || space.GetAgentId() != "agt_1" || space.GetTitle() != "Agent" ||
		space.Avatar != nil || space.GetDescription() != "desc" || space.GetBackgroundColor() != "bg" {
		t.Fatalf("space = %+v", space)
	}
}
