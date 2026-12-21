package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestGoalServicePGGraphShareSubscriptionAndTrace(t *testing.T) {
	seedGoalAPIUsersWorkspaces(t)
	ctx := workspaceTestContext(t)
	owner := startGoalServer(t, testDB, testActor(t, "owner", "ws-goal-a"))
	member := startGoalServer(t, testDB, testActor(t, "member", "ws-goal-a"))
	viewer := startGoalServer(t, testDB, testActor(t, "viewer", "ws-goal-a"))
	outsider := startGoalServer(t, testDB, testActor(t, "outsider", "ws-goal-b"))
	public := startGoalServer(t, testDB, nil)

	createResp, err := owner.client.CreateGoal(ctx, connect.NewRequest(&workspacev1.CreateGoalRequest{
		Title: "Graph API Goal",
	}))
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}
	goalID := createResp.Msg.GetGoal().GetId()
	graphResp, err := owner.client.GetGoalGraph(ctx, connect.NewRequest(&workspacev1.GetGoalGraphRequest{GoalId: goalID}))
	if err != nil || len(graphResp.Msg.GetGraph().GetNodes()) != 1 {
		t.Fatalf("initial graph = %+v err=%v", graphResp, err)
	}
	problemID := graphResp.Msg.GetGraph().GetNodes()[0].GetId()

	// Node/edge permissions and container rules.
	_, err = viewer.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId: goalID,
		Kind:   workspacev1.GoalNodeKind_GOAL_NODE_KIND_FINDING,
		Title:  "Viewer node",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	confidence := 0.75
	experimentResp, err := owner.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId:     goalID,
		Kind:       workspacev1.GoalNodeKind_GOAL_NODE_KIND_EXPERIMENT,
		Title:      "Experiment API",
		QuestionId: strPtr(problemID),
		Confidence: &confidence,
	}))
	if err != nil || experimentResp.Msg.GetNode().GetKind() != workspacev1.GoalNodeKind_GOAL_NODE_KIND_EXPERIMENT ||
		experimentResp.Msg.GetNode().GetConfidence() != "0.750" ||
		experimentResp.Msg.GetNode().GetStatus() != workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_PROPOSED {
		t.Fatalf("CreateGoalNode experiment = %+v err=%v", experimentResp, err)
	}
	experimentID := experimentResp.Msg.GetNode().GetId()
	taskResp, err := owner.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId:  goalID,
		Kind:    workspacev1.GoalNodeKind_GOAL_NODE_KIND_TASK,
		Title:   "Task API",
		ScopeId: strPtr(experimentID),
	}))
	if err != nil {
		t.Fatalf("CreateGoalNode task: %v", err)
	}
	taskNodeID := taskResp.Msg.GetNode().GetId()
	_, err = owner.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId: goalID,
		Kind:   workspacev1.GoalNodeKind_GOAL_NODE_KIND_EXPERIMENT,
		Title:  "Missing question",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId: goalID,
		Kind:   workspacev1.GoalNodeKind_GOAL_NODE_KIND_TASK,
		Title:  "Bad status",
		Status: workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_UNSPECIFIED.Enum(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	edgeResp, err := owner.client.CreateGoalEdge(ctx, connect.NewRequest(&workspacev1.CreateGoalEdgeRequest{
		GoalId:       goalID,
		SourceNodeId: problemID,
		TargetNodeId: taskNodeID,
		Kind:         workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DECOMPOSES,
	}))
	if err != nil || edgeResp.Msg.GetEdge().GetKind() != workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DECOMPOSES {
		t.Fatalf("CreateGoalEdge = %+v err=%v", edgeResp, err)
	}
	_, err = owner.client.CreateGoalEdge(ctx, connect.NewRequest(&workspacev1.CreateGoalEdgeRequest{
		GoalId:       goalID,
		SourceNodeId: problemID,
		TargetNodeId: taskNodeID,
		Kind:         workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DECOMPOSES,
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = owner.client.CreateGoalEdge(ctx, connect.NewRequest(&workspacev1.CreateGoalEdgeRequest{
		GoalId:       goalID,
		SourceNodeId: problemID,
		TargetNodeId: problemID,
		Kind:         workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_LEADS_TO,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	exp2Resp, err := owner.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId:     goalID,
		Kind:       workspacev1.GoalNodeKind_GOAL_NODE_KIND_EXPERIMENT,
		Title:      "Experiment API 2",
		QuestionId: strPtr(problemID),
	}))
	if err != nil {
		t.Fatalf("CreateGoalNode experiment 2: %v", err)
	}
	_, err = owner.client.CreateGoalEdge(ctx, connect.NewRequest(&workspacev1.CreateGoalEdgeRequest{
		GoalId:       goalID,
		SourceNodeId: exp2Resp.Msg.GetNode().GetId(),
		TargetNodeId: taskNodeID,
		Kind:         workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_CONTAINS,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	description := "Updated description"
	resolvedStatus := workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_RESOLVED
	updatedNodeResp, err := owner.client.UpdateGoalNode(ctx, connect.NewRequest(&workspacev1.UpdateGoalNodeRequest{
		GoalId:      goalID,
		NodeId:      taskNodeID,
		Description: &workspacev1.GoalNullableString{Value: &description},
		Status:      &resolvedStatus,
		Reason:      strPtr("finished"),
	}))
	if err != nil || updatedNodeResp.Msg.GetNode().GetStatus() != workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_RESOLVED ||
		updatedNodeResp.Msg.GetNode().GetDescription() != description ||
		updatedNodeResp.Msg.GetNode().GetResolvedAt() == nil {
		t.Fatalf("UpdateGoalNode = %+v err=%v", updatedNodeResp, err)
	}
	_, err = owner.client.UpdateGoalNode(ctx, connect.NewRequest(&workspacev1.UpdateGoalNodeRequest{
		GoalId: goalID,
		NodeId: "33333333-3333-3333-3333-333333333333",
		Title:  &workspacev1.GoalNullableString{Value: strPtr("Missing")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = viewer.client.UpdateGoalNode(ctx, connect.NewRequest(&workspacev1.UpdateGoalNodeRequest{
		GoalId: goalID,
		NodeId: taskNodeID,
		Title:  &workspacev1.GoalNullableString{Value: strPtr("Viewer")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Decisions.
	decisionNodeResp, err := owner.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId: goalID,
		Kind:   workspacev1.GoalNodeKind_GOAL_NODE_KIND_DECISION,
		Title:  "Gate API",
	}))
	if err != nil {
		t.Fatalf("create decision node: %v", err)
	}
	decisionNodeID := decisionNodeResp.Msg.GetNode().GetId()
	options, err := structpb.NewValue([]any{
		map[string]any{"id": "a", "label": "Option A"},
		map[string]any{"id": "b", "label": "Option B"},
	})
	if err != nil {
		t.Fatalf("build options value: %v", err)
	}
	decisionResp, err := owner.client.CreateGoalDecision(ctx, connect.NewRequest(&workspacev1.CreateGoalDecisionRequest{
		GoalId:              goalID,
		NodeId:              decisionNodeID,
		Authority:           workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_USER,
		Question:            "Which?",
		Options:             options,
		RecommendedOptionId: strPtr("a"),
		RequestedUserId:     strPtr("owner"),
	}))
	if err != nil || decisionResp.Msg.GetDecision().GetStatus() != workspacev1.GoalDecisionStatus_GOAL_DECISION_STATUS_PENDING ||
		decisionResp.Msg.GetDecision().GetRecommendedOptionId() != "a" ||
		len(decisionResp.Msg.GetDecision().GetOptions().GetListValue().GetValues()) != 2 {
		t.Fatalf("CreateGoalDecision = %+v err=%v", decisionResp, err)
	}
	decisionID := decisionResp.Msg.GetDecision().GetId()
	_, err = owner.client.CreateGoalDecision(ctx, connect.NewRequest(&workspacev1.CreateGoalDecisionRequest{
		GoalId:    goalID,
		NodeId:    decisionNodeID,
		Authority: workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_USER,
		Question:  "Duplicate?",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = owner.client.CreateGoalDecision(ctx, connect.NewRequest(&workspacev1.CreateGoalDecisionRequest{
		GoalId:    goalID,
		NodeId:    taskNodeID,
		Authority: workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_USER,
		Question:  "Not a decision node",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	resolveResp, err := owner.client.ResolveGoalDecision(ctx, connect.NewRequest(&workspacev1.ResolveGoalDecisionRequest{
		GoalId:     goalID,
		DecisionId: decisionID,
		OptionId:   "a",
		Resolution: strPtr("choose a"),
	}))
	if err != nil || resolveResp.Msg.GetDecision().GetStatus() != workspacev1.GoalDecisionStatus_GOAL_DECISION_STATUS_RESOLVED ||
		resolveResp.Msg.GetDecision().GetResolvedOptionId() != "a" ||
		resolveResp.Msg.GetDecision().GetResolvedByUserId() != "owner" ||
		resolveResp.Msg.GetDecision().GetResolvedAt() == nil {
		t.Fatalf("ResolveGoalDecision = %+v err=%v", resolveResp, err)
	}
	_, err = owner.client.ResolveGoalDecision(ctx, connect.NewRequest(&workspacev1.ResolveGoalDecisionRequest{
		GoalId:     goalID,
		DecisionId: decisionID,
		OptionId:   "a",
	}))
	requireCode(t, err, connect.CodeNotFound)
	decisionNode2Resp, err := owner.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId: goalID,
		Kind:   workspacev1.GoalNodeKind_GOAL_NODE_KIND_DECISION,
		Title:  "Gate API 2",
	}))
	if err != nil {
		t.Fatalf("create decision node 2: %v", err)
	}
	decision2Resp, err := owner.client.CreateGoalDecision(ctx, connect.NewRequest(&workspacev1.CreateGoalDecisionRequest{
		GoalId:    goalID,
		NodeId:    decisionNode2Resp.Msg.GetNode().GetId(),
		Authority: workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_AGENT,
		Question:  "Cancel me?",
	}))
	if err != nil {
		t.Fatalf("create decision 2: %v", err)
	}
	cancelResp, err := owner.client.CancelGoalDecision(ctx, connect.NewRequest(&workspacev1.CancelGoalDecisionRequest{
		GoalId:     goalID,
		DecisionId: decision2Resp.Msg.GetDecision().GetId(),
		Reason:     strPtr("moot"),
	}))
	if err != nil || cancelResp.Msg.GetDecision().GetStatus() != workspacev1.GoalDecisionStatus_GOAL_DECISION_STATUS_CANCELED ||
		cancelResp.Msg.GetDecision().GetCanceledAt() == nil {
		t.Fatalf("CancelGoalDecision = %+v err=%v", cancelResp, err)
	}

	// Work version attachment.
	insertGoalWorkAPI(t, "wk_goal_api_1", "11111111-1111-1111-1111-111111111111", "ws-goal-a", "owner", "public")
	insertGoalWorkAPI(t, "wk_goal_api_2", "22222222-2222-2222-2222-222222222222", "ws-goal-a", "owner", "private")
	linkResp, err := owner.client.AttachGoalNodeWorkVersion(ctx, connect.NewRequest(&workspacev1.AttachGoalNodeWorkVersionRequest{
		GoalId:        goalID,
		NodeId:        decisionNodeID,
		WorkVersionId: "11111111-1111-1111-1111-111111111111",
		Relation:      workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_PRODUCED,
	}))
	if err != nil || linkResp.Msg.GetLink().GetRelation() != workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_PRODUCED {
		t.Fatalf("AttachGoalNodeWorkVersion = %+v err=%v", linkResp, err)
	}
	_, err = owner.client.AttachGoalNodeWorkVersion(ctx, connect.NewRequest(&workspacev1.AttachGoalNodeWorkVersionRequest{
		GoalId:        goalID,
		NodeId:        decisionNodeID,
		WorkVersionId: "11111111-1111-1111-1111-111111111111",
		Relation:      workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_PRODUCED,
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = member.client.AttachGoalNodeWorkVersion(ctx, connect.NewRequest(&workspacev1.AttachGoalNodeWorkVersionRequest{
		GoalId:        goalID,
		NodeId:        decisionNodeID,
		WorkVersionId: "22222222-2222-2222-2222-222222222222",
		Relation:      workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_INPUT,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.AttachGoalNodeWorkVersion(ctx, connect.NewRequest(&workspacev1.AttachGoalNodeWorkVersionRequest{
		GoalId:        goalID,
		NodeId:        decisionNodeID,
		WorkVersionId: "11111111-1111-1111-1111-111111111111",
		Relation:      workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_UNSPECIFIED,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Event paging, cursor and filters.
	page1, err := owner.client.ListGoalEvents(ctx, connect.NewRequest(&workspacev1.ListGoalEventsRequest{
		GoalId: goalID,
		Limit:  2,
	}))
	if err != nil || len(page1.Msg.GetEvents()) != 2 || page1.Msg.NextCursor == nil {
		t.Fatalf("events page1 = %+v err=%v", page1, err)
	}
	page2, err := owner.client.ListGoalEvents(ctx, connect.NewRequest(&workspacev1.ListGoalEventsRequest{
		GoalId: goalID,
		Cursor: page1.Msg.NextCursor,
		Limit:  2,
	}))
	if err != nil || len(page2.Msg.GetEvents()) == 0 {
		t.Fatalf("events page2 = %+v err=%v", page2, err)
	}
	seen := map[string]bool{}
	for _, ev := range page1.Msg.GetEvents() {
		seen[ev.GetId()] = true
	}
	for _, ev := range page2.Msg.GetEvents() {
		if seen[ev.GetId()] {
			t.Fatalf("cursor repeated event %s", ev.GetId())
		}
	}
	linkedType := workspacev1.GoalEventType_GOAL_EVENT_TYPE_LINKED
	filtered, err := owner.client.ListGoalEvents(ctx, connect.NewRequest(&workspacev1.ListGoalEventsRequest{
		GoalId:    goalID,
		EventType: &linkedType,
	}))
	if err != nil || len(filtered.Msg.GetEvents()) == 0 {
		t.Fatalf("filtered linked events = %+v err=%v", filtered, err)
	}
	for _, ev := range filtered.Msg.GetEvents() {
		if ev.GetEventType() != workspacev1.GoalEventType_GOAL_EVENT_TYPE_LINKED {
			t.Fatalf("event filter leaked %v", ev.GetEventType())
		}
	}
	_, err = owner.client.ListGoalEvents(ctx, connect.NewRequest(&workspacev1.ListGoalEventsRequest{
		GoalId: goalID,
		Cursor: strPtr("bad-cursor"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.ListGoalEvents(ctx, connect.NewRequest(&workspacev1.ListGoalEventsRequest{
		GoalId: goalID,
		Limit:  201,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.client.ListGoalEvents(ctx, connect.NewRequest(&workspacev1.ListGoalEventsRequest{GoalId: goalID}))
	requireCode(t, err, connect.CodeNotFound)

	// Shares.
	linkVisibility := workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_LINK
	_, err = member.client.CreateGoalShare(ctx, connect.NewRequest(&workspacev1.CreateGoalShareRequest{
		GoalId: goalID, Visibility: &linkVisibility,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.CreateGoalShare(ctx, connect.NewRequest(&workspacev1.CreateGoalShareRequest{
		GoalId: goalID, Visibility: &linkVisibility,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.CreateGoalShare(ctx, connect.NewRequest(&workspacev1.CreateGoalShareRequest{
		GoalId: goalID, Visibility: &linkVisibility,
	}))
	requireCode(t, err, connect.CodeNotFound)
	shareResp, err := owner.client.CreateGoalShare(ctx, connect.NewRequest(&workspacev1.CreateGoalShareRequest{
		GoalId: goalID, Visibility: &linkVisibility,
	}))
	if err != nil || len(shareResp.Msg.GetShare().GetId()) != 22 ||
		shareResp.Msg.GetShare().GetVisibility() != workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_LINK ||
		shareResp.Msg.GetShare().GetUserId() != "owner" {
		t.Fatalf("CreateGoalShare = %+v err=%v", shareResp, err)
	}
	shareID := shareResp.Msg.GetShare().GetId()
	if got, err := owner.client.GetGoalShare(ctx, connect.NewRequest(&workspacev1.GetGoalShareRequest{GoalId: goalID})); err != nil ||
		got.Msg.GetShare().GetId() != shareID {
		t.Fatalf("GetGoalShare = %+v err=%v", got, err)
	}
	_, err = member.client.GetGoalShare(ctx, connect.NewRequest(&workspacev1.GetGoalShareRequest{GoalId: goalID}))
	requireCode(t, err, connect.CodePermissionDenied)
	privateVisibility := workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_PRIVATE
	updatedShare, err := owner.client.UpdateGoalShareVisibility(ctx, connect.NewRequest(&workspacev1.UpdateGoalShareVisibilityRequest{
		GoalId: goalID, Visibility: privateVisibility,
	}))
	if err != nil || updatedShare.Msg.GetShare().GetVisibility() != workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_PRIVATE {
		t.Fatalf("UpdateGoalShareVisibility = %+v err=%v", updatedShare, err)
	}
	_, err = public.client.GetSharedGoal(ctx, connect.NewRequest(&workspacev1.GetSharedGoalRequest{ShareId: shareID}))
	requireCode(t, err, connect.CodePermissionDenied)
	ownerShared, err := owner.client.GetSharedGoal(ctx, connect.NewRequest(&workspacev1.GetSharedGoalRequest{ShareId: shareID}))
	if err != nil || !ownerShared.Msg.GetShared().GetIsOwner() ||
		ownerShared.Msg.GetShared().GetVisibility() != workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_PRIVATE {
		t.Fatalf("owner GetSharedGoal = %+v err=%v", ownerShared, err)
	}
	if _, err := owner.client.UpdateGoalShareVisibility(ctx, connect.NewRequest(&workspacev1.UpdateGoalShareVisibilityRequest{
		GoalId: goalID, Visibility: linkVisibility,
	})); err != nil {
		t.Fatalf("set link visibility: %v", err)
	}
	publicShared, err := public.client.GetSharedGoal(ctx, connect.NewRequest(&workspacev1.GetSharedGoalRequest{ShareId: shareID}))
	if err != nil || publicShared.Msg.GetShared().GetIsOwner() ||
		publicShared.Msg.GetShared().GetVisibility() != workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_LINK ||
		publicShared.Msg.GetShared().GetGraph().GetGoal().GetId() != goalID {
		t.Fatalf("public GetSharedGoal = %+v err=%v", publicShared, err)
	}
	afterView, err := owner.client.GetGoalShare(ctx, connect.NewRequest(&workspacev1.GetGoalShareRequest{GoalId: goalID}))
	if err != nil || afterView.Msg.GetShare().GetPageViewCount() != 1 {
		t.Fatalf("share page view count = %+v err=%v", afterView, err)
	}
	if _, err := owner.client.GetSharedGoal(ctx, connect.NewRequest(&workspacev1.GetSharedGoalRequest{ShareId: shareID})); err != nil {
		t.Fatalf("owner GetSharedGoal link: %v", err)
	}
	afterOwnerView, err := owner.client.GetGoalShare(ctx, connect.NewRequest(&workspacev1.GetGoalShareRequest{GoalId: goalID}))
	if err != nil || afterOwnerView.Msg.GetShare().GetPageViewCount() != 1 {
		t.Fatalf("owner read incremented page views = %+v err=%v", afterOwnerView, err)
	}
	deleteShareResp, err := owner.client.DeleteGoalShare(ctx, connect.NewRequest(&workspacev1.DeleteGoalShareRequest{GoalId: goalID}))
	if err != nil || !deleteShareResp.Msg.GetDeleted() {
		t.Fatalf("DeleteGoalShare = %+v err=%v", deleteShareResp, err)
	}
	_, err = owner.client.GetGoalShare(ctx, connect.NewRequest(&workspacev1.GetGoalShareRequest{GoalId: goalID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = public.client.GetSharedGoal(ctx, connect.NewRequest(&workspacev1.GetSharedGoalRequest{ShareId: shareID}))
	requireCode(t, err, connect.CodeNotFound)

	// Subscriptions.
	widgetID := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	versionID := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	metricID := "mtr_goal_api"
	insertGoalSubscriptionSourceAPI(t, "ws-goal-a", "owner", widgetID, versionID, metricID, "hash-api")
	binding, _ := structpb.NewStruct(map[string]any{
		"semanticsHash": "hash-api",
		"criterionKey":  "followers",
		"metric":        map[string]any{"key": "followers", "kind": "gauge", "unit": "count"},
	})
	wake, _ := structpb.NewStruct(map[string]any{"type": "threshold", "op": "gte", "target": 100.0})
	freshness, _ := structpb.NewStruct(map[string]any{"maxAgeMs": 60000.0, "maxFutureSkewMs": 0.0})
	_, err = viewer.client.BindGoalSubscription(ctx, connect.NewRequest(&workspacev1.BindGoalSubscriptionRequest{
		GoalId: goalID, WidgetId: widgetID, MetricId: &metricID, ConfirmedVersionId: versionID,
		Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = member.client.BindGoalSubscription(ctx, connect.NewRequest(&workspacev1.BindGoalSubscriptionRequest{
		GoalId: goalID, WidgetId: widgetID, MetricId: &metricID, ConfirmedVersionId: versionID,
		Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	badWake, _ := structpb.NewStruct(map[string]any{"type": "threshold", "op": "neq", "target": 1.0})
	_, err = owner.client.BindGoalSubscription(ctx, connect.NewRequest(&workspacev1.BindGoalSubscriptionRequest{
		GoalId: goalID, WidgetId: widgetID, MetricId: &metricID, ConfirmedVersionId: versionID,
		Binding: binding, WakeCondition: badWake, FreshnessPolicy: freshness,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	wrongBinding, _ := structpb.NewStruct(map[string]any{
		"semanticsHash": "wrong",
		"criterionKey":  "followers",
		"metric":        map[string]any{"key": "followers", "kind": "gauge", "unit": "count"},
	})
	_, err = owner.client.BindGoalSubscription(ctx, connect.NewRequest(&workspacev1.BindGoalSubscriptionRequest{
		GoalId: goalID, WidgetId: widgetID, MetricId: &metricID, ConfirmedVersionId: versionID,
		Binding: wrongBinding, WakeCondition: wake, FreshnessPolicy: freshness,
	}))
	requireCode(t, err, connect.CodeNotFound)
	bindResp, err := owner.client.BindGoalSubscription(ctx, connect.NewRequest(&workspacev1.BindGoalSubscriptionRequest{
		GoalId: goalID, WidgetId: widgetID, MetricId: &metricID, ConfirmedVersionId: versionID,
		Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	}))
	if err != nil || bindResp.Msg.GetSubscription().GetEnabled() ||
		bindResp.Msg.GetSubscription().GetBindingRevision() != 1 ||
		bindResp.Msg.GetSubscription().GetCursor().GetFields()["lastWakeAt"] == nil {
		t.Fatalf("BindGoalSubscription = %+v err=%v", bindResp, err)
	}
	subscriptionID := bindResp.Msg.GetSubscription().GetId()
	_, err = owner.client.BindGoalSubscription(ctx, connect.NewRequest(&workspacev1.BindGoalSubscriptionRequest{
		GoalId: goalID, WidgetId: widgetID, MetricId: &metricID, ConfirmedVersionId: versionID,
		Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	listSubs, err := owner.client.ListGoalSubscriptions(ctx, connect.NewRequest(&workspacev1.ListGoalSubscriptionsRequest{GoalId: goalID}))
	if err != nil || len(listSubs.Msg.GetItems()) != 1 || listSubs.Msg.GetItems()[0].GetId() != subscriptionID {
		t.Fatalf("ListGoalSubscriptions = %+v err=%v", listSubs, err)
	}
	_, err = outsider.client.ListGoalSubscriptions(ctx, connect.NewRequest(&workspacev1.ListGoalSubscriptionsRequest{GoalId: goalID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.UpdateGoalSubscription(ctx, connect.NewRequest(&workspacev1.UpdateGoalSubscriptionRequest{
		Id: subscriptionID, BindingRevision: 5, Enabled: true,
		WakeCondition: wake, FreshnessPolicy: freshness,
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	enableResp, err := owner.client.UpdateGoalSubscription(ctx, connect.NewRequest(&workspacev1.UpdateGoalSubscriptionRequest{
		Id: subscriptionID, BindingRevision: 1, Enabled: true,
		WakeCondition: wake, FreshnessPolicy: freshness,
	}))
	if err != nil || !enableResp.Msg.GetSubscription().GetEnabled() ||
		enableResp.Msg.GetSubscription().GetBindingRevision() != 2 {
		t.Fatalf("enable subscription = %+v err=%v", enableResp, err)
	}
	disableResp, err := owner.client.UpdateGoalSubscription(ctx, connect.NewRequest(&workspacev1.UpdateGoalSubscriptionRequest{
		Id: subscriptionID, BindingRevision: 2, Enabled: false,
		WakeCondition: wake, FreshnessPolicy: freshness,
	}))
	if err != nil || disableResp.Msg.GetSubscription().GetEnabled() ||
		disableResp.Msg.GetSubscription().GetBindingRevision() != 3 {
		t.Fatalf("disable subscription = %+v err=%v", disableResp, err)
	}

	// Traces.
	startedAt := timestamppb.New(time.Now().Add(-time.Hour))
	completedAt := timestamppb.New(time.Now())
	byTrigger, _ := structpb.NewStruct(map[string]any{"sweep": 3.0})
	upsertTraceResp, err := owner.client.UpsertGoalTrace(ctx, connect.NewRequest(&workspacev1.UpsertGoalTraceRequest{
		Trace: &workspacev1.GoalTrace{
			GoalId:            goalID,
			TraceS3Key:        strPtr("traces/api.json"),
			StartedAt:         startedAt,
			CompletedAt:       completedAt,
			FinalStatus:       strPtr("achieved"),
			AdvancesTotal:     int32PtrAPI(4),
			TicksTotal:        int32PtrAPI(6),
			AdvancesByTrigger: byTrigger,
			TotalCost:         strPtr("2.5"),
			NodesTotal:        int32PtrAPI(3),
		},
	}))
	if err != nil || upsertTraceResp.Msg.GetTrace().GetTitle() != "Graph API Goal" ||
		upsertTraceResp.Msg.GetTrace().GetFinalStatus() != "achieved" ||
		upsertTraceResp.Msg.GetTrace().GetTotalCost() != "2.500000" ||
		upsertTraceResp.Msg.GetTrace().GetAdvancesByTrigger().GetFields()["sweep"].GetNumberValue() != 3 {
		t.Fatalf("UpsertGoalTrace = %+v err=%v", upsertTraceResp, err)
	}
	_, err = viewer.client.UpsertGoalTrace(ctx, connect.NewRequest(&workspacev1.UpsertGoalTraceRequest{
		Trace: &workspacev1.GoalTrace{GoalId: goalID},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.UpsertGoalTrace(ctx, connect.NewRequest(&workspacev1.UpsertGoalTraceRequest{
		Trace: &workspacev1.GoalTrace{GoalId: goalID},
	}))
	requireCode(t, err, connect.CodeNotFound)
	getTraceResp, err := owner.client.GetGoalTrace(ctx, connect.NewRequest(&workspacev1.GetGoalTraceRequest{GoalId: goalID}))
	if err != nil || getTraceResp.Msg.GetTrace().GetGoalId() != goalID ||
		getTraceResp.Msg.GetTrace().GetFinalStatus() != "achieved" {
		t.Fatalf("GetGoalTrace = %+v err=%v", getTraceResp, err)
	}
	if _, err := member.client.GetGoalTrace(ctx, connect.NewRequest(&workspacev1.GetGoalTraceRequest{GoalId: goalID})); err != nil {
		t.Fatalf("member GetGoalTrace: %v", err)
	}
	listTraces, err := owner.client.ListGoalTraces(ctx, connect.NewRequest(&workspacev1.ListGoalTracesRequest{Limit: 10}))
	if err != nil || len(listTraces.Msg.GetItems()) != 1 || listTraces.Msg.GetItems()[0].GetGoalId() != goalID {
		t.Fatalf("ListGoalTraces = %+v err=%v", listTraces, err)
	}
	outsiderTraces, err := outsider.client.ListGoalTraces(ctx, connect.NewRequest(&workspacev1.ListGoalTracesRequest{}))
	if err != nil || len(outsiderTraces.Msg.GetItems()) != 0 {
		t.Fatalf("outsider ListGoalTraces = %+v err=%v", outsiderTraces, err)
	}
	_, err = owner.client.GetGoalTrace(ctx, connect.NewRequest(&workspacev1.GetGoalTraceRequest{GoalId: "goal_missing"}))
	requireCode(t, err, connect.CodeNotFound)
	// Deleting the goal cascades its graph, subscriptions and traces.
	if resp, err := owner.client.DeleteGoal(ctx, connect.NewRequest(&workspacev1.DeleteGoalRequest{Id: goalID})); err != nil || !resp.Msg.GetDeleted() {
		t.Fatalf("DeleteGoal = %+v err=%v", resp, err)
	}
	_, err = owner.client.GetGoalGraph(ctx, connect.NewRequest(&workspacev1.GetGoalGraphRequest{GoalId: goalID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetGoalTrace(ctx, connect.NewRequest(&workspacev1.GetGoalTraceRequest{GoalId: goalID}))
	requireCode(t, err, connect.CodeNotFound)
}
