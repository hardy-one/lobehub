package api_test

import (
	"slices"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func protoActivityIDs(items []*workspacev1.TaskActivity) []string {
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.GetId()
	}
	return ids
}

func TestTaskActivityHandlerPGAppendGetListFiltersPermissionsAndCascades(t *testing.T) {
	fixture := seedTaskCollabAPIFixtures(t)
	ctx := workspaceTestContext(t)
	owner := startTaskActivityServer(
		t, testDB, testActor(t, fixture.ownerID, fixture.workspaceID), fixture.clock)
	member := startTaskActivityServer(
		t, testDB, testActor(t, fixture.memberID, fixture.workspaceID), fixture.clock)
	member2 := startTaskActivityServer(
		t, testDB, testActor(t, fixture.member2ID, fixture.workspaceID), fixture.clock)
	viewer := startTaskActivityServer(
		t, testDB, testActor(t, fixture.viewerID, fixture.workspaceID), fixture.clock)
	projectViewer := startTaskActivityServer(
		t, testDB, testActor(t, fixture.pviewerID, fixture.workspaceID), fixture.clock)
	outsider := startTaskActivityServer(
		t, testDB, testActor(t, fixture.outsiderID, fixture.otherWorkspaceID), fixture.clock)
	unauthenticated := startTaskActivityServer(t, testDB, nil, fixture.clock)

	// Missing actor is rejected before any store call.
	_, err := unauthenticated.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "status",
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = unauthenticated.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.publicTaskID, ActivityId: uuid.NewString(),
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = unauthenticated.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: fixture.publicTaskID,
	}))
	requireCode(t, err, connect.CodeUnauthenticated)

	// Append mirrors visibility and defaults the actor to the caller.
	statusPayload, err := structpb.NewValue(map[string]any{"from": "backlog", "to": "running"})
	if err != nil {
		t.Fatalf("build status payload: %v", err)
	}
	firstResp, err := owner.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "status", Payload: statusPayload,
	}))
	if err != nil {
		t.Fatalf("owner AppendTaskActivity: %v", err)
	}
	first := firstResp.Msg.GetActivity()
	if _, parseErr := uuid.Parse(first.GetId()); parseErr != nil {
		t.Fatalf("activity id %q is not uuid: %v", first.GetId(), parseErr)
	}
	if first.GetTaskId() != fixture.publicTaskID || first.GetUserId() != fixture.ownerID ||
		first.GetActorUserId() != fixture.ownerID || first.ActorAgentId != nil ||
		first.GetWorkspaceId() != fixture.workspaceID || first.GetType() != "status" ||
		first.GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PUBLIC ||
		first.GetCreatedAt() == nil {
		t.Fatalf("first activity = %+v", first)
	}
	if got := first.GetPayload().GetStructValue().AsMap(); got["from"] != "backlog" || got["to"] != "running" {
		t.Fatalf("first activity payload = %#v", got)
	}

	memberActorResp, err := member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "priority",
		ActorUserId: strPtr(fixture.memberID),
	}))
	if err != nil || memberActorResp.Msg.GetActivity().GetActorUserId() != fixture.memberID ||
		memberActorResp.Msg.GetActivity().GetUserId() != fixture.memberID {
		t.Fatalf("member explicit actor activity = %+v err=%v", memberActorResp, err)
	}
	agentResp, err := member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "assignee_agent",
		ActorAgentId: strPtr(fixture.publicAgentID),
	}))
	if err != nil {
		t.Fatalf("member agent activity: %v", err)
	}
	agentEvent := agentResp.Msg.GetActivity()
	if agentEvent.GetUserId() != fixture.memberID || agentEvent.ActorUserId != nil ||
		agentEvent.GetActorAgentId() != fixture.publicAgentID {
		t.Fatalf("agent activity = %+v", agentEvent)
	}
	privateResp, err := member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.privateTaskID, Type: "status",
	}))
	if err != nil {
		t.Fatalf("member append private activity: %v", err)
	}
	privateActivity := privateResp.Msg.GetActivity()
	if privateActivity.GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE {
		t.Fatalf("private activity = %+v", privateActivity)
	}
	hiddenProjectResp, err := owner.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.hiddenProjectTaskID, Type: "status",
	}))
	if err != nil {
		t.Fatalf("owner append hidden project activity: %v", err)
	}
	hiddenProjectActivity := hiddenProjectResp.Msg.GetActivity()

	// Append validation and guards.
	_, err = owner.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: " ",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: " ", Type: "status",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: "task_missing", Type: "status",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = viewer.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "status",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "status",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.hiddenProjectTaskID, Type: "status",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = projectViewer.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.hiddenProjectTaskID, Type: "status",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "status", ActorUserId: strPtr(fixture.ownerID),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "status",
		ActorUserId: strPtr(fixture.memberID), ActorAgentId: strPtr(fixture.publicAgentID),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "status", ActorAgentId: strPtr(fixture.privateAgentID),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.publicTaskID, Type: "status", ActorAgentId: strPtr(fixture.otherAgentID),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Get checks task binding, uuid validity, visibility and read permission.
	getResp, err := owner.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.publicTaskID, ActivityId: first.GetId(),
	}))
	if err != nil || getResp.Msg.GetActivity().GetId() != first.GetId() ||
		getResp.Msg.GetActivity().GetType() != "status" ||
		getResp.Msg.GetActivity().GetCreatedAt().AsTime() != first.GetCreatedAt().AsTime() {
		t.Fatalf("owner GetTaskActivity = %+v err=%v", getResp, err)
	}
	if viewerGet, err := viewer.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.publicTaskID, ActivityId: first.GetId(),
	})); err != nil || viewerGet.Msg.GetActivity().GetId() != first.GetId() {
		t.Fatalf("viewer GetTaskActivity = %+v err=%v", viewerGet, err)
	}
	_, err = owner.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.privateTaskID, ActivityId: privateActivity.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.publicTaskID, ActivityId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.publicTaskID, ActivityId: uuid.NewString(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.publicTaskID, ActivityId: "not-a-uuid",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.otherPublicTaskID, ActivityId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: "", ActivityId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Deterministic filtered/paginated list on a separate task.
	ownerTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: fixture.ownerID, WorkspaceID: strPtr(fixture.workspaceID), Clock: fixture.clock,
	})
	filterTaskID := mustCreateCollabAPITask(t, ownerTasks, store.CreateTaskInput{
		Name: strPtr("Filter task"), Instruction: "work", ProjectID: strPtr(fixture.publicProjectID),
	}).ID
	appendSeed := func(server taskActivityTestServer, req *workspacev1.AppendTaskActivityRequest) *workspacev1.TaskActivity {
		t.Helper()
		req.TaskId = filterTaskID
		resp, appendErr := server.client.AppendTaskActivity(ctx, connect.NewRequest(req))
		if appendErr != nil {
			t.Fatalf("append filter activity %s: %v", req.GetType(), appendErr)
		}
		return resp.Msg.GetActivity()
	}
	seeded := []*workspacev1.TaskActivity{
		appendSeed(owner, &workspacev1.AppendTaskActivityRequest{Type: "status"}),
		appendSeed(member, &workspacev1.AppendTaskActivityRequest{Type: "priority"}),
		appendSeed(owner, &workspacev1.AppendTaskActivityRequest{
			Type: "assignee_agent", ActorAgentId: strPtr(fixture.publicAgentID),
		}),
		appendSeed(member, &workspacev1.AppendTaskActivityRequest{
			Type: "status", ActorAgentId: strPtr(fixture.publicAgentID),
		}),
		appendSeed(owner, &workspacev1.AppendTaskActivityRequest{Type: "automation"}),
		appendSeed(member, &workspacev1.AppendTaskActivityRequest{Type: "priority"}),
	}
	subset := func(indexes ...int) []string {
		out := make([]string, len(indexes))
		for i, index := range indexes {
			out[i] = seeded[index].GetId()
		}
		return out
	}
	allIDs := protoActivityIDs(seeded)

	allResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID,
	}))
	if err != nil || allResp.Msg.GetTotal() != 6 || !slices.Equal(protoActivityIDs(allResp.Msg.GetItems()), allIDs) {
		t.Fatalf("unfiltered ListTaskActivities = %+v err=%v", allResp, err)
	}
	statusResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, Types: []string{"status"},
	}))
	if err != nil || !slices.Equal(protoActivityIDs(statusResp.Msg.GetItems()), subset(0, 3)) {
		t.Fatalf("status ListTaskActivities = %+v err=%v", statusResp, err)
	}
	multiTypeResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, Types: []string{"priority", "automation"},
	}))
	if err != nil || !slices.Equal(protoActivityIDs(multiTypeResp.Msg.GetItems()), subset(1, 4, 5)) {
		t.Fatalf("multi type ListTaskActivities = %+v err=%v", multiTypeResp, err)
	}
	userResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, UserId: strPtr(fixture.memberID),
	}))
	if err != nil || !slices.Equal(protoActivityIDs(userResp.Msg.GetItems()), subset(1, 3, 5)) {
		t.Fatalf("user_id ListTaskActivities = %+v err=%v", userResp, err)
	}
	actorUserResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, ActorUserId: strPtr(fixture.ownerID),
	}))
	if err != nil || !slices.Equal(protoActivityIDs(actorUserResp.Msg.GetItems()), subset(0, 4)) {
		t.Fatalf("actor_user_id ListTaskActivities = %+v err=%v", actorUserResp, err)
	}
	actorAgentResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, ActorAgentId: strPtr(fixture.publicAgentID),
	}))
	if err != nil || !slices.Equal(protoActivityIDs(actorAgentResp.Msg.GetItems()), subset(2, 3)) {
		t.Fatalf("actor_agent_id ListTaskActivities = %+v err=%v", actorAgentResp, err)
	}
	comboResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, Types: []string{"status"}, ActorAgentId: strPtr(fixture.publicAgentID),
	}))
	if err != nil || !slices.Equal(protoActivityIDs(comboResp.Msg.GetItems()), subset(3)) {
		t.Fatalf("combined ListTaskActivities = %+v err=%v", comboResp, err)
	}
	secondTime := seeded[1].GetCreatedAt()
	fourthTime := seeded[3].GetCreatedAt()
	afterResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, CreatedAfter: secondTime,
	}))
	if err != nil || !slices.Equal(protoActivityIDs(afterResp.Msg.GetItems()), subset(1, 2, 3, 4, 5)) {
		t.Fatalf("created_after ListTaskActivities = %+v err=%v", afterResp, err)
	}
	beforeResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, CreatedBefore: fourthTime,
	}))
	if err != nil || !slices.Equal(protoActivityIDs(beforeResp.Msg.GetItems()), subset(0, 1, 2)) {
		t.Fatalf("created_before ListTaskActivities = %+v err=%v", beforeResp, err)
	}
	boundedResp, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, CreatedAfter: secondTime, CreatedBefore: fourthTime,
	}))
	if err != nil || !slices.Equal(protoActivityIDs(boundedResp.Msg.GetItems()), subset(1, 2)) {
		t.Fatalf("bounded ListTaskActivities = %+v err=%v", boundedResp, err)
	}
	_, err = owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, CreatedAfter: fourthTime, CreatedBefore: secondTime,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId:       filterTaskID,
		CreatedAfter: &timestamppb.Timestamp{Seconds: -1, Nanos: 1_000_000_000},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	pageOne, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, Limit: 2, Offset: 0,
	}))
	if err != nil || pageOne.Msg.GetTotal() != 6 ||
		!slices.Equal(protoActivityIDs(pageOne.Msg.GetItems()), subset(0, 1)) {
		t.Fatalf("ListTaskActivities page 1 = %+v err=%v", pageOne, err)
	}
	pageTwo, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, Limit: 2, Offset: 2,
	}))
	if err != nil || pageTwo.Msg.GetTotal() != 6 ||
		!slices.Equal(protoActivityIDs(pageTwo.Msg.GetItems()), subset(2, 3)) {
		t.Fatalf("ListTaskActivities page 2 = %+v err=%v", pageTwo, err)
	}
	emptyPage, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID, Limit: 2, Offset: 20,
	}))
	if err != nil || emptyPage.Msg.GetTotal() != 6 || len(emptyPage.Msg.GetItems()) != 0 {
		t.Fatalf("ListTaskActivities empty page = %+v err=%v", emptyPage, err)
	}
	for name, req := range map[string]*workspacev1.ListTaskActivitiesRequest{
		"blank type":      {TaskId: filterTaskID, Types: []string{" "}},
		"negative limit":  {TaskId: filterTaskID, Limit: -1},
		"negative offset": {TaskId: filterTaskID, Offset: -1},
		"limit over max":  {TaskId: filterTaskID, Limit: 201},
		"empty task":      {TaskId: ""},
	} {
		_, listErr := owner.client.ListTaskActivities(ctx, connect.NewRequest(req))
		if listErr == nil {
			t.Fatalf("%s: expected error", name)
		}
		requireCode(t, listErr, connect.CodeInvalidArgument)
	}
	otherTaskList, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: fixture.otherPublicTaskID,
	}))
	if err != nil || otherTaskList.Msg.GetTotal() != 0 {
		t.Fatalf("other task ListTaskActivities = %+v err=%v", otherTaskList, err)
	}
	viewerList, err := viewer.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID,
	}))
	if err != nil || viewerList.Msg.GetTotal() != 6 {
		t.Fatalf("viewer ListTaskActivities = %+v err=%v", viewerList, err)
	}
	_, err = outsider.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: filterTaskID,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: fixture.hiddenProjectTaskID,
	}))
	requireCode(t, err, connect.CodeNotFound)
	projectViewerList, err := projectViewer.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: fixture.hiddenProjectTaskID,
	}))
	if err != nil || projectViewerList.Msg.GetTotal() != 1 ||
		projectViewerList.Msg.GetItems()[0].GetId() != hiddenProjectActivity.GetId() {
		t.Fatalf("project viewer ListTaskActivities = %+v err=%v", projectViewerList, err)
	}

	// Visibility demotion hides the feed from non-creators.
	demoteResp, err := member.client.AppendTaskActivity(ctx, connect.NewRequest(&workspacev1.AppendTaskActivityRequest{
		TaskId: fixture.demoteTaskID, Type: "status",
	}))
	if err != nil {
		t.Fatalf("append on demote task: %v", err)
	}
	if _, err := ownerTasks.Update(ctx, fixture.demoteTaskID, store.TaskUpdate{
		Visibility: store.SetOptional("private"),
	}); err != nil {
		t.Fatalf("demote task: %v", err)
	}
	ownerDemoteList, err := owner.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: fixture.demoteTaskID,
	}))
	if err != nil || ownerDemoteList.Msg.GetTotal() != 1 ||
		ownerDemoteList.Msg.GetItems()[0].GetId() != demoteResp.Msg.GetActivity().GetId() {
		t.Fatalf("owner demoted ListTaskActivities = %+v err=%v", ownerDemoteList, err)
	}
	_, err = member.client.ListTaskActivities(ctx, connect.NewRequest(&workspacev1.ListTaskActivitiesRequest{
		TaskId: fixture.demoteTaskID,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member2.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.demoteTaskID, ActivityId: demoteResp.Msg.GetActivity().GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Deleting the task cascades its activity rows.
	if _, err := ownerTasks.Delete(ctx, fixture.publicTaskID); err != nil {
		t.Fatalf("delete public task: %v", err)
	}
	if count := countRows(t, "task_activities", "task_id = $1", fixture.publicTaskID); count != 0 {
		t.Fatalf("activities left after task delete = %d", count)
	}
	_, err = owner.client.GetTaskActivity(ctx, connect.NewRequest(&workspacev1.GetTaskActivityRequest{
		TaskId: fixture.publicTaskID, ActivityId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
}
