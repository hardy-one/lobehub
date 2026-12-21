package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestGoalServicePGCRUDListPermissionsArchiveAndDelete(t *testing.T) {
	seedGoalAPIUsersWorkspaces(t)
	ctx := workspaceTestContext(t)
	owner := startGoalServer(t, testDB, testActor(t, "owner", "ws-goal-a"))
	member := startGoalServer(t, testDB, testActor(t, "member", "ws-goal-a"))
	viewer := startGoalServer(t, testDB, testActor(t, "viewer", "ws-goal-a"))
	outsider := startGoalServer(t, testDB, testActor(t, "outsider", "ws-goal-b"))
	unauthenticated := startGoalServer(t, testDB, nil)

	_, err := unauthenticated.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = viewer.client.CreateGoal(ctx, connect.NewRequest(&workspacev1.CreateGoalRequest{Title: "Viewer goal"}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Request validation.
	invalidStatus := workspacev1.GoalStatus_GOAL_STATUS_UNSPECIFIED
	invalidCases := []*workspacev1.CreateGoalRequest{
		{Title: "   "},
		{Title: "Bad cost", MaxTotalCost: "-1"},
		{Title: "Bad status", Status: &invalidStatus},
		{Title: "Bad rounds", MaxRounds: int32PtrAPI(0)},
	}
	for _, req := range invalidCases {
		_, err := owner.client.CreateGoal(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	config, err := structpb.NewStruct(map[string]any{
		"acceptance": map[string]any{"criteriaIds": []any{"v1"}},
	})
	if err != nil {
		t.Fatalf("build config struct: %v", err)
	}
	public := workspacev1.GoalVisibility_GOAL_VISIBILITY_PUBLIC
	createResp, err := owner.client.CreateGoal(ctx, connect.NewRequest(&workspacev1.CreateGoalRequest{
		Title:              "API Goal",
		Requirement:        strPtr("Req"),
		ProblemDescription: strPtr("Problem"),
		MaxRounds:          int32PtrAPI(3),
		MaxTotalCost:       "5.5",
		Config:             config,
		Visibility:         &public,
	}))
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}
	created := createResp.Msg.GetGoal()
	if !strings.HasPrefix(created.GetId(), "goal_") || created.GetUserId() != "owner" ||
		created.GetWorkspaceId() != "ws-goal-a" || created.GetTitle() != "API Goal" ||
		created.GetRequirement() != "Req" || created.GetMaxRounds() != 3 ||
		!strings.HasPrefix(created.GetMaxTotalCost(), "5.5") ||
		created.GetStatus() != workspacev1.GoalStatus_GOAL_STATUS_PLANNING ||
		created.GetSubjectType() != workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_STANDALONE ||
		created.GetVisibility() != workspacev1.GoalVisibility_GOAL_VISIBILITY_PUBLIC ||
		created.GetConfig().GetFields()["acceptance"] == nil ||
		created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil || created.GetArchivedAt() != nil {
		t.Fatalf("created goal = %+v", created)
	}
	// Get/read permissions.
	if got, err := member.client.GetGoal(ctx, connect.NewRequest(&workspacev1.GetGoalRequest{Id: created.GetId()})); err != nil ||
		got.Msg.GetGoal().GetTitle() != "API Goal" {
		t.Fatalf("member GetGoal = %+v err=%v", got, err)
	}
	if _, err := viewer.client.GetGoal(ctx, connect.NewRequest(&workspacev1.GetGoalRequest{Id: created.GetId()})); err != nil {
		t.Fatalf("viewer GetGoal: %v", err)
	}
	_, err = outsider.client.GetGoal(ctx, connect.NewRequest(&workspacev1.GetGoalRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetGoal(ctx, connect.NewRequest(&workspacev1.GetGoalRequest{Id: "goal_missing"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetGoal(ctx, connect.NewRequest(&workspacev1.GetGoalRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)

	graphResp, err := owner.client.GetGoalGraph(ctx, connect.NewRequest(&workspacev1.GetGoalGraphRequest{
		GoalId: created.GetId(),
	}))
	if err != nil || len(graphResp.Msg.GetGraph().GetNodes()) != 1 ||
		graphResp.Msg.GetGraph().GetNodes()[0].GetKind() != workspacev1.GoalNodeKind_GOAL_NODE_KIND_PROBLEM ||
		graphResp.Msg.GetGraph().GetNodes()[0].GetStatus() != workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_ACTIVE ||
		graphResp.Msg.GetGraph().GetGoal().GetId() != created.GetId() {
		t.Fatalf("GetGoalGraph = %+v err=%v", graphResp, err)
	}
	_, err = outsider.client.GetGoalGraph(ctx, connect.NewRequest(&workspacev1.GetGoalGraphRequest{
		GoalId: created.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Update permissions and tri-state clearing.
	newTitle := "API Goal v2"
	newRequirement := "Req2"
	minimalConfig, _ := structpb.NewStruct(map[string]any{"foo": "bar"})
	_, err = member.client.UpdateGoal(ctx, connect.NewRequest(&workspacev1.UpdateGoalRequest{
		Id:    created.GetId(),
		Title: &workspacev1.GoalNullableString{Value: &newTitle},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.UpdateGoal(ctx, connect.NewRequest(&workspacev1.UpdateGoalRequest{
		Id:    created.GetId(),
		Title: &workspacev1.GoalNullableString{Value: &newTitle},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.UpdateGoal(ctx, connect.NewRequest(&workspacev1.UpdateGoalRequest{
		Id:    created.GetId(),
		Title: &workspacev1.GoalNullableString{Value: &newTitle},
	}))
	requireCode(t, err, connect.CodeNotFound)
	updatedResp, err := owner.client.UpdateGoal(ctx, connect.NewRequest(&workspacev1.UpdateGoalRequest{
		Id:          created.GetId(),
		Title:       &workspacev1.GoalNullableString{Value: &newTitle},
		Requirement: &workspacev1.GoalNullableString{Value: &newRequirement},
		MaxRounds:   &workspacev1.GoalNullableInt32{},
		Config:      &workspacev1.GoalNullableStruct{Value: minimalConfig},
		Visibility:  workspacev1.GoalVisibility_GOAL_VISIBILITY_PRIVATE.Enum(),
	}))
	if err != nil {
		t.Fatalf("UpdateGoal: %v", err)
	}
	updated := updatedResp.Msg.GetGoal()
	if updated.GetTitle() != newTitle || updated.GetRequirement() != newRequirement ||
		updated.GetMaxRounds() != 0 || updated.GetConfig().GetFields()["foo"].GetStringValue() != "bar" {
		t.Fatalf("updated goal = %+v", updated)
	}
	clearedResp, err := owner.client.UpdateGoal(ctx, connect.NewRequest(&workspacev1.UpdateGoalRequest{
		Id:          created.GetId(),
		Requirement: &workspacev1.GoalNullableString{},
	}))
	if err != nil || clearedResp.Msg.GetGoal().Requirement != nil {
		t.Fatalf("cleared requirement = %+v err=%v", clearedResp, err)
	}

	// Lifecycle status transitions, timestamps and events.
	statusResp, err := owner.client.UpdateGoalStatus(ctx, connect.NewRequest(&workspacev1.UpdateGoalStatusRequest{
		Id:     created.GetId(),
		Status: workspacev1.GoalStatus_GOAL_STATUS_RUNNING,
	}))
	if err != nil || statusResp.Msg.GetGoal().GetStatus() != workspacev1.GoalStatus_GOAL_STATUS_RUNNING ||
		statusResp.Msg.GetGoal().GetStartedAt() == nil || statusResp.Msg.GetGoal().GetCompletedAt() != nil {
		t.Fatalf("UpdateGoalStatus running = %+v err=%v", statusResp, err)
	}
	statusResp, err = owner.client.UpdateGoalStatus(ctx, connect.NewRequest(&workspacev1.UpdateGoalStatusRequest{
		Id:     created.GetId(),
		Status: workspacev1.GoalStatus_GOAL_STATUS_ACHIEVED,
		Reason: strPtr("done"),
	}))
	if err != nil || statusResp.Msg.GetGoal().GetStatus() != workspacev1.GoalStatus_GOAL_STATUS_ACHIEVED ||
		statusResp.Msg.GetGoal().GetCompletedAt() == nil || statusResp.Msg.GetGoal().GetStartedAt() == nil {
		t.Fatalf("UpdateGoalStatus achieved = %+v err=%v", statusResp, err)
	}
	eventsResp, err := owner.client.ListGoalEvents(ctx, connect.NewRequest(&workspacev1.ListGoalEventsRequest{
		GoalId: created.GetId(),
		Limit:  50,
	}))
	if err != nil || len(eventsResp.Msg.GetEvents()) < 4 {
		t.Fatalf("ListGoalEvents = %+v err=%v", eventsResp, err)
	}
	sawActivated, sawResolved := false, false
	for _, event := range eventsResp.Msg.GetEvents() {
		if event.GetEntityType() == workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_GOAL {
			if event.GetEventType() == workspacev1.GoalEventType_GOAL_EVENT_TYPE_ACTIVATED {
				sawActivated = true
			}
			if event.GetEventType() == workspacev1.GoalEventType_GOAL_EVENT_TYPE_RESOLVED && event.GetReason() == "done" {
				sawResolved = true
			}
		}
	}
	if !sawActivated || !sawResolved {
		t.Fatalf("goal events missing transitions: %+v", eventsResp.Msg.GetEvents())
	}

	// Archive guard, archive/restore, archived list tab.
	planningGoalResp, err := owner.client.CreateGoal(ctx, connect.NewRequest(&workspacev1.CreateGoalRequest{
		Title: "Planning Goal",
	}))
	if err != nil {
		t.Fatalf("create planning goal: %v", err)
	}
	planningID := planningGoalResp.Msg.GetGoal().GetId()
	_, err = owner.client.ArchiveGoal(ctx, connect.NewRequest(&workspacev1.ArchiveGoalRequest{Id: planningID}))
	requireCode(t, err, connect.CodeInvalidArgument)
	archivedResp, err := owner.client.ArchiveGoal(ctx, connect.NewRequest(&workspacev1.ArchiveGoalRequest{Id: created.GetId()}))
	if err != nil || archivedResp.Msg.GetGoal().GetArchivedAt() == nil ||
		archivedResp.Msg.GetGoal().GetStatus() != workspacev1.GoalStatus_GOAL_STATUS_ACHIEVED {
		t.Fatalf("ArchiveGoal = %+v err=%v", archivedResp, err)
	}
	_, err = owner.client.UpdateGoalStatus(ctx, connect.NewRequest(&workspacev1.UpdateGoalStatusRequest{
		Id:     created.GetId(),
		Status: workspacev1.GoalStatus_GOAL_STATUS_PAUSED,
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	archivedList, err := owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{Archived: true}))
	if err != nil || archivedList.Msg.GetTotal() != 1 ||
		archivedList.Msg.GetItems()[0].GetGoal().GetId() != created.GetId() {
		t.Fatalf("archived ListGoals = %+v err=%v", archivedList, err)
	}
	restoredResp, err := owner.client.RestoreGoal(ctx, connect.NewRequest(&workspacev1.RestoreGoalRequest{Id: created.GetId()}))
	if err != nil || restoredResp.Msg.GetGoal().GetArchivedAt() != nil {
		t.Fatalf("RestoreGoal = %+v err=%v", restoredResp, err)
	}

	// Filters, pagination and list roll-ups.
	memberGoalResp, err := member.client.CreateGoal(ctx, connect.NewRequest(&workspacev1.CreateGoalRequest{
		Title: "Member Goal",
	}))
	if err != nil {
		t.Fatalf("create member goal: %v", err)
	}
	memberGoalID := memberGoalResp.Msg.GetGoal().GetId()
	ownerList, err := owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{}))
	if err != nil || ownerList.Msg.GetTotal() != 3 || len(ownerList.Msg.GetItems()) != 3 {
		t.Fatalf("owner ListGoals = %+v err=%v", ownerList, err)
	}
	memberList, err := member.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{}))
	if err != nil || memberList.Msg.GetTotal() != 2 {
		t.Fatalf("member ListGoals = %+v err=%v", memberList, err)
	}
	outsiderList, err := outsider.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{}))
	if err != nil || outsiderList.Msg.GetTotal() != 0 {
		t.Fatalf("outsider ListGoals = %+v err=%v", outsiderList, err)
	}
	statusList, err := owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{
		Statuses: []workspacev1.GoalStatus{workspacev1.GoalStatus_GOAL_STATUS_ACHIEVED},
	}))
	if err != nil || statusList.Msg.GetTotal() != 1 ||
		statusList.Msg.GetItems()[0].GetGoal().GetId() != created.GetId() {
		t.Fatalf("status ListGoals = %+v err=%v", statusList, err)
	}
	planningList, err := owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{
		Statuses: []workspacev1.GoalStatus{workspacev1.GoalStatus_GOAL_STATUS_PLANNING},
		Limit:    1,
		Offset:   1,
	}))
	if err != nil || planningList.Msg.GetTotal() != 2 || len(planningList.Msg.GetItems()) != 1 ||
		planningList.Msg.GetItems()[0].GetGoal().GetId() != planningID {
		t.Fatalf("planning paged ListGoals = %+v err=%v", planningList, err)
	}
	_, err = owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{Limit: 101}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{Offset: -1}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = member.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{
		Statuses: []workspacev1.GoalStatus{workspacev1.GoalStatus_GOAL_STATUS_UNSPECIFIED},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Project, agent and topic filters.
	insertTaskProject(t, "prj-goal-api", "ws-goal-a", "owner", "public", "GAPI")
	insertProjectAgent(t, "agt_goalapi123456", "owner", "ws-goal-a", "public")
	topicResp, err := owner.client.CreateGoal(ctx, connect.NewRequest(&workspacev1.CreateGoalRequest{
		Title:       "Project Agent Topic Goal",
		ProjectId:   strPtr("prj-goal-api"),
		AgentId:     strPtr("agt_goalapi123456"),
		SubjectType: workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_TOPIC.Enum(),
		SubjectId:   strPtr("tpc_goal_api"),
	}))
	if err != nil {
		t.Fatalf("create project agent topic goal: %v", err)
	}
	filterGoalID := topicResp.Msg.GetGoal().GetId()
	projectList, err := owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{ProjectId: strPtr("prj-goal-api")}))
	if err != nil || projectList.Msg.GetTotal() != 1 || projectList.Msg.GetItems()[0].GetGoal().GetId() != filterGoalID {
		t.Fatalf("project ListGoals = %+v err=%v", projectList, err)
	}
	agentList, err := owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{AgentId: strPtr("agt_goalapi123456")}))
	if err != nil || agentList.Msg.GetTotal() != 1 || agentList.Msg.GetItems()[0].GetGoal().GetId() != filterGoalID {
		t.Fatalf("agent ListGoals = %+v err=%v", agentList, err)
	}
	topicList, err := owner.client.ListGoals(ctx, connect.NewRequest(&workspacev1.ListGoalsRequest{TopicId: strPtr("tpc_goal_api")}))
	if err != nil || topicList.Msg.GetTotal() != 1 || topicList.Msg.GetItems()[0].GetGoal().GetId() != filterGoalID {
		t.Fatalf("topic ListGoals = %+v err=%v", topicList, err)
	}

	// Delete permissions and cascade.
	_, err = member.client.DeleteGoal(ctx, connect.NewRequest(&workspacev1.DeleteGoalRequest{Id: planningID}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.DeleteGoal(ctx, connect.NewRequest(&workspacev1.DeleteGoalRequest{Id: planningID}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.DeleteGoal(ctx, connect.NewRequest(&workspacev1.DeleteGoalRequest{Id: planningID}))
	requireCode(t, err, connect.CodeNotFound)
	deleteResp, err := owner.client.DeleteGoal(ctx, connect.NewRequest(&workspacev1.DeleteGoalRequest{Id: created.GetId()}))
	if err != nil || !deleteResp.Msg.GetDeleted() {
		t.Fatalf("DeleteGoal = %+v err=%v", deleteResp, err)
	}
	_, err = owner.client.GetGoal(ctx, connect.NewRequest(&workspacev1.GetGoalRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	// Workspace owner may delete member's public goal.
	_, err = owner.client.DeleteGoal(ctx, connect.NewRequest(&workspacev1.DeleteGoalRequest{Id: memberGoalID}))
	if err != nil {
		t.Fatalf("owner delete member goal: %v", err)
	}
}

func int32PtrAPI(value int32) *int32 { return &value }
