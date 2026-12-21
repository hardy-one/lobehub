package store_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func taskActivityIDs(items []*store.TaskActivityRecord) []string {
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.ID
	}
	return ids
}

func mustAppendActivity(
	t *testing.T,
	activities *store.TaskActivityStore,
	input store.AppendTaskActivityInput,
) *store.TaskActivityRecord {
	t.Helper()
	rec, err := activities.AppendActivity(context.Background(), input)
	if err != nil {
		t.Fatalf("append task activity: %v", err)
	}
	return rec
}

func TestTaskActivityStoreIsAppendOnly(t *testing.T) {
	typ := reflect.TypeOf(&store.TaskActivityStore{})
	methods := make([]string, 0, typ.NumMethod())
	for i := 0; i < typ.NumMethod(); i++ {
		methods = append(methods, typ.Method(i).Name)
	}
	slices.Sort(methods)
	want := []string{"AppendActivity", "FindActivity", "ListActivities"}
	if !slices.Equal(methods, want) {
		t.Fatalf("TaskActivityStore methods = %v, want %v", methods, want)
	}
}

func TestTaskActivityStoreAppendGetListFiltersPermissionsAndCascades(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{
		"owner", "member", "member2", "viewer", "pviewer", "outsider", "owner2",
	} {
		mustInsertUser(t, id)
	}
	base := time.Date(2026, 8, 6, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-activity-a", "owner", "Activity A", "activity-a", base)
	seedMember(t, "ws-activity-a", "member", "member", base)
	seedMember(t, "ws-activity-a", "member2", "member", base)
	seedMember(t, "ws-activity-a", "viewer", "viewer", base)
	seedMember(t, "ws-activity-a", "pviewer", "member", base)
	seedWorkspace(t, "ws-activity-b", "owner2", "Activity B", "activity-b", base)
	seedMember(t, "ws-activity-b", "outsider", "member", base)
	seedTaskProject(t, "prj-activity-a", "ws-activity-a", "owner", "public", "ACT")
	seedTaskProject(t, "prj-activity-private", "ws-activity-a", "owner", "private", "PACT")
	addTaskProjectMember(t, "prj-activity-private", "ws-activity-a", "pviewer", "viewer")

	clock := advancingClock(base)
	ownerTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-activity-a"), Clock: clock,
	})
	memberTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-activity-a"), Clock: clock,
	})
	publicTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Public task"), Instruction: "work", ProjectID: stringPtr("prj-activity-a"),
	})
	otherPublicTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Other task"), Instruction: "work", ProjectID: stringPtr("prj-activity-a"),
	})
	privateTask := mustCreateTask(t, memberTasks, store.CreateTaskInput{
		Name: stringPtr("Private task"), Instruction: "work", Visibility: "private",
	})
	hiddenProjectTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Hidden project task"), Instruction: "work",
		ProjectID: stringPtr("prj-activity-private"),
	})
	demoteTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Demote task"), Instruction: "work", Visibility: "public",
	})

	ownerActivities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-activity-a"), Clock: clock,
	})
	memberActivities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-activity-a"), Clock: clock,
	})
	member2Activities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{
		UserID: "member2", WorkspaceID: stringPtr("ws-activity-a"), Clock: clock,
	})
	viewerActivities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{
		UserID: "viewer", WorkspaceID: stringPtr("ws-activity-a"), Clock: clock,
	})
	projectViewerActivities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{
		UserID: "pviewer", WorkspaceID: stringPtr("ws-activity-a"), Clock: clock,
	})
	outsiderActivities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{
		UserID: "outsider", WorkspaceID: stringPtr("ws-activity-b"), Clock: clock,
	})
	ctx := context.Background()

	// Append defaults actor_user_id to the caller, mirrors task visibility and
	// persists JSON payload.
	first, err := ownerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: publicTask.ID,
		Type:   "status",
		Payload: map[string]any{
			"actorKind": "user", "from": "backlog", "to": "running",
		},
	})
	if err != nil {
		t.Fatalf("append first activity: %v", err)
	}
	if _, parseErr := uuid.Parse(first.ID); parseErr != nil {
		t.Fatalf("activity id %q is not a uuid: %v", first.ID, parseErr)
	}
	if first.TaskID != publicTask.ID || first.UserID != "owner" ||
		first.WorkspaceID == nil || *first.WorkspaceID != "ws-activity-a" ||
		first.ActorUserID == nil || *first.ActorUserID != "owner" ||
		first.ActorAgentID != nil || first.Type != "status" ||
		first.Visibility != "public" || first.CreatedAt.IsZero() {
		t.Fatalf("first activity = %+v", first)
	}
	payload, ok := first.Payload.(map[string]any)
	if !ok || payload["from"] != "backlog" || payload["to"] != "running" ||
		payload["actorKind"] != "user" {
		t.Fatalf("first activity payload = %#v", first.Payload)
	}

	// Explicit actor_user_id may repeat the caller only.
	explicitActor, err := memberActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID:      publicTask.ID,
		Type:        "priority",
		Payload:     map[string]any{"from": 1, "to": 3},
		ActorUserID: stringPtr("member"),
	})
	if err != nil || explicitActor.UserID != "member" ||
		explicitActor.ActorUserID == nil || *explicitActor.ActorUserID != "member" {
		t.Fatalf("explicit actor activity = %+v err=%v", explicitActor, err)
	}
	if numeric, ok := explicitActor.Payload.(map[string]any); !ok || numeric["from"] != float64(1) {
		t.Fatalf("numeric payload = %#v", explicitActor.Payload)
	}
	if _, err := memberActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: publicTask.ID, Type: "priority", ActorUserID: stringPtr("owner"),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("forged actor_user_id err = %v, want ErrPermissionDenied", err)
	}

	// Agent-attributed events validate usability and leave actor_user_id NULL.
	seedCollabAgent(t, "agt_activity_public", "ws-activity-a", "owner", "public")
	seedCollabAgent(t, "agt_activity_private", "ws-activity-a", "owner", "private")
	seedCollabAgent(t, "agt_activity_other", "ws-activity-b", "owner2", "public")
	agentEvent, err := memberActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID:       publicTask.ID,
		Type:         "assignee_agent",
		Payload:      map[string]any{"actorKind": "agent", "fromId": nil, "toId": "agt_activity_public"},
		ActorAgentID: stringPtr("agt_activity_public"),
	})
	if err != nil {
		t.Fatalf("append agent activity: %v", err)
	}
	if agentEvent.UserID != "member" || agentEvent.ActorUserID != nil ||
		agentEvent.ActorAgentID == nil || *agentEvent.ActorAgentID != "agt_activity_public" {
		t.Fatalf("agent activity = %+v", agentEvent)
	}
	if _, err := memberActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: publicTask.ID, Type: "assignee_agent",
		ActorUserID: stringPtr("member"), ActorAgentID: stringPtr("agt_activity_public"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("both actor fields err = %v, want ErrInvalidInput", err)
	}
	if _, err := memberActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: publicTask.ID, Type: "assignee_agent",
		ActorAgentID: stringPtr("agt_activity_private"),
	}); !errors.Is(err, store.ErrTaskAgentNotFound) {
		t.Fatalf("foreign private agent err = %v, want ErrTaskAgentNotFound", err)
	}
	if _, err := memberActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: publicTask.ID, Type: "assignee_agent",
		ActorAgentID: stringPtr("agt_activity_other"),
	}); !errors.Is(err, store.ErrTaskAgentNotFound) {
		t.Fatalf("cross workspace agent err = %v, want ErrTaskAgentNotFound", err)
	}
	ownerPrivateAgentEvent, err := ownerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: publicTask.ID, Type: "automation",
		ActorAgentID: stringPtr("agt_activity_private"),
	})
	if err != nil || ownerPrivateAgentEvent.ActorAgentID == nil ||
		*ownerPrivateAgentEvent.ActorAgentID != "agt_activity_private" ||
		ownerPrivateAgentEvent.Payload != nil {
		t.Fatalf("owner private agent activity = %+v err=%v", ownerPrivateAgentEvent, err)
	}

	// Private task visibility and input validation.
	privateActivity, err := memberActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: privateTask.ID, Type: "status", Payload: map[string]any{"to": "paused"},
	})
	if err != nil || privateActivity.Visibility != "private" || privateActivity.UserID != "member" {
		t.Fatalf("private task activity = %+v err=%v", privateActivity, err)
	}
	if _, err := ownerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: privateTask.ID, Type: "status",
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("owner append private task err = %v, want ErrTaskNotFound", err)
	}
	if _, err := ownerActivities.FindActivity(ctx, privateTask.ID, privateActivity.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("owner find private task activity err = %v, want ErrTaskNotFound", err)
	}
	cyclic := map[string]any{}
	cyclic["self"] = cyclic
	for name, input := range map[string]store.AppendTaskActivityInput{
		"blank task":     {TaskID: "  ", Type: "status"},
		"blank type":     {TaskID: publicTask.ID, Type: "   "},
		"invalid id":     {ID: "not-a-uuid", TaskID: publicTask.ID, Type: "status"},
		"cyclic payload": {TaskID: publicTask.ID, Type: "status", Payload: cyclic},
	} {
		if _, err := ownerActivities.AppendActivity(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s err = %v, want ErrInvalidInput", name, err)
		}
	}
	if _, err := ownerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: "task_missing", Type: "status",
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("missing task append err = %v, want ErrTaskNotFound", err)
	}
	if _, err := viewerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: publicTask.ID, Type: "status",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer append err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: publicTask.ID, Type: "status",
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("outsider append err = %v, want ErrTaskNotFound", err)
	}

	// Explicit uuid + duplicate primary key conflict.
	explicitID := "11111111-1111-4111-8111-111111111111"
	explicit, err := ownerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		ID: explicitID, TaskID: otherPublicTask.ID, Type: "status",
	})
	if err != nil || explicit.ID != explicitID {
		t.Fatalf("explicit activity = %+v err=%v", explicit, err)
	}
	if _, err := ownerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		ID: explicitID, TaskID: publicTask.ID, Type: "status",
	}); !errors.Is(err, store.ErrTaskActivityConflict) {
		t.Fatalf("duplicate activity id err = %v, want ErrTaskActivityConflict", err)
	}

	// Find checks task binding, scope and uuid validity.
	found, err := ownerActivities.FindActivity(ctx, publicTask.ID, first.ID)
	if err != nil || found == nil || found.ID != first.ID || found.Type != "status" ||
		!found.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("find activity = %+v err=%v", found, err)
	}
	if wrongTask, err := ownerActivities.FindActivity(ctx, otherPublicTask.ID, first.ID); err != nil || wrongTask != nil {
		t.Fatalf("find under wrong task = %+v err=%v", wrongTask, err)
	}
	if malformed, err := ownerActivities.FindActivity(ctx, publicTask.ID, "not-a-uuid"); err != nil || malformed != nil {
		t.Fatalf("find malformed uuid = %+v err=%v", malformed, err)
	}
	if missing, err := ownerActivities.FindActivity(ctx, publicTask.ID, uuid.NewString()); err != nil || missing != nil {
		t.Fatalf("find missing activity = %+v err=%v", missing, err)
	}
	if viewerFound, err := viewerActivities.FindActivity(ctx, publicTask.ID, first.ID); err != nil ||
		viewerFound == nil || viewerFound.ID != first.ID {
		t.Fatalf("viewer find activity = %+v err=%v", viewerFound, err)
	}
	if _, err := outsiderActivities.FindActivity(ctx, publicTask.ID, first.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("outsider find activity err = %v, want ErrTaskNotFound", err)
	}

	// Private project: hidden from plain members, readable by project viewers,
	// but project viewers remain read-only.
	projectEvent, err := ownerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: hiddenProjectTask.ID, Type: "status",
	})
	if err != nil {
		t.Fatalf("owner append hidden project activity: %v", err)
	}
	if _, err := memberActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: hiddenProjectTask.ID, Type: "status",
	}); !errors.Is(err, store.ErrTaskProjectNotFound) {
		t.Fatalf("non-member append private project activity err = %v, want ErrTaskProjectNotFound", err)
	}
	if viewerList, err := projectViewerActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: hiddenProjectTask.ID,
	}); err != nil || viewerList.Total != 1 || viewerList.Items[0].ID != projectEvent.ID {
		t.Fatalf("project viewer list = %+v err=%v", viewerList, err)
	}
	if _, err := projectViewerActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: hiddenProjectTask.ID, Type: "status",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer append err = %v, want ErrPermissionDenied", err)
	}

	// Deterministic filtered/paginated list on a separate task.
	filterTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Filter task"), Instruction: "work", ProjectID: stringPtr("prj-activity-a"),
	})
	seeds := []struct {
		store string
		input store.AppendTaskActivityInput
	}{
		{"owner", store.AppendTaskActivityInput{TaskID: filterTask.ID, Type: "status"}},
		{"member", store.AppendTaskActivityInput{TaskID: filterTask.ID, Type: "priority"}},
		{"owner", store.AppendTaskActivityInput{
			TaskID: filterTask.ID, Type: "assignee_agent", ActorAgentID: stringPtr("agt_activity_public"),
		}},
		{"member", store.AppendTaskActivityInput{
			TaskID: filterTask.ID, Type: "status", ActorAgentID: stringPtr("agt_activity_public"),
		}},
		{"owner", store.AppendTaskActivityInput{TaskID: filterTask.ID, Type: "automation"}},
		{"member", store.AppendTaskActivityInput{TaskID: filterTask.ID, Type: "priority"}},
	}
	stores := map[string]*store.TaskActivityStore{"owner": ownerActivities, "member": memberActivities}
	seeded := make([]*store.TaskActivityRecord, 0, len(seeds))
	for _, seed := range seeds {
		seeded = append(seeded, mustAppendActivity(t, stores[seed.store], seed.input))
	}
	allIDs := taskActivityIDs(seeded)
	subset := func(indexes ...int) []string {
		out := make([]string, len(indexes))
		for i, index := range indexes {
			out[i] = seeded[index].ID
		}
		return out
	}

	all, err := ownerActivities.ListActivities(ctx, store.TaskActivityFilter{TaskID: filterTask.ID})
	if err != nil || all.Total != 6 || !slices.Equal(taskActivityIDs(all.Items), allIDs) {
		t.Fatalf("unfiltered activity list = %+v err=%v", all, err)
	}
	statusOnly, err := ownerActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, Types: []string{"status"},
	})
	if err != nil || !slices.Equal(taskActivityIDs(statusOnly.Items), subset(0, 3)) {
		t.Fatalf("status activity filter = %+v err=%v", statusOnly, err)
	}
	multiType, err := ownerActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, Types: []string{"priority", "automation"},
	})
	if err != nil || !slices.Equal(taskActivityIDs(multiType.Items), subset(1, 4, 5)) {
		t.Fatalf("multi type filter = %+v err=%v", multiType, err)
	}
	byOwner := ownerActivities
	userFiltered, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, UserID: stringPtr("member"),
	})
	if err != nil || !slices.Equal(taskActivityIDs(userFiltered.Items), subset(1, 3, 5)) {
		t.Fatalf("user_id filter = %+v err=%v", userFiltered, err)
	}
	actorUserFiltered, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, ActorUserID: stringPtr("owner"),
	})
	if err != nil || !slices.Equal(taskActivityIDs(actorUserFiltered.Items), subset(0, 4)) {
		t.Fatalf("actor_user_id filter = %+v err=%v", actorUserFiltered, err)
	}
	actorAgentFiltered, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, ActorAgentID: stringPtr("agt_activity_public"),
	})
	if err != nil || !slices.Equal(taskActivityIDs(actorAgentFiltered.Items), subset(2, 3)) {
		t.Fatalf("actor_agent_id filter = %+v err=%v", actorAgentFiltered, err)
	}
	combinedFiltered, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, Types: []string{"status"}, ActorAgentID: stringPtr("agt_activity_public"),
	})
	if err != nil || !slices.Equal(taskActivityIDs(combinedFiltered.Items), subset(3)) {
		t.Fatalf("combined filter = %+v err=%v", combinedFiltered, err)
	}

	secondTime := seeded[1].CreatedAt
	fourthTime := seeded[3].CreatedAt
	afterSecond, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, CreatedAfter: &secondTime,
	})
	if err != nil || !slices.Equal(taskActivityIDs(afterSecond.Items), subset(1, 2, 3, 4, 5)) {
		t.Fatalf("created_after filter = %+v err=%v", afterSecond, err)
	}
	beforeFourth, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, CreatedBefore: &fourthTime,
	})
	if err != nil || !slices.Equal(taskActivityIDs(beforeFourth.Items), subset(0, 1, 2)) {
		t.Fatalf("created_before filter = %+v err=%v", beforeFourth, err)
	}
	bounded, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, CreatedAfter: &secondTime, CreatedBefore: &fourthTime,
	})
	if err != nil || !slices.Equal(taskActivityIDs(bounded.Items), subset(1, 2)) {
		t.Fatalf("created range filter = %+v err=%v", bounded, err)
	}
	if _, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, CreatedAfter: &fourthTime, CreatedBefore: &secondTime,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("inverted time range err = %v, want ErrInvalidInput", err)
	}

	pageOne, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, Limit: 2, Offset: 0,
	})
	if err != nil || pageOne.Total != 6 || !slices.Equal(taskActivityIDs(pageOne.Items), subset(0, 1)) {
		t.Fatalf("activity page 1 = %+v err=%v", pageOne, err)
	}
	pageTwo, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, Limit: 2, Offset: 2,
	})
	if err != nil || pageTwo.Total != 6 || !slices.Equal(taskActivityIDs(pageTwo.Items), subset(2, 3)) {
		t.Fatalf("activity page 2 = %+v err=%v", pageTwo, err)
	}
	emptyPage, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID, Limit: 2, Offset: 10,
	})
	if err != nil || emptyPage.Total != 6 || len(emptyPage.Items) != 0 {
		t.Fatalf("activity empty page = %+v err=%v", emptyPage, err)
	}
	for name, filter := range map[string]store.TaskActivityFilter{
		"blank type":      {TaskID: filterTask.ID, Types: []string{" "}},
		"negative limit":  {TaskID: filterTask.ID, Limit: -1},
		"negative offset": {TaskID: filterTask.ID, Offset: -1},
		"limit over max":  {TaskID: filterTask.ID, Limit: 201},
	} {
		if _, err := byOwner.ListActivities(ctx, filter); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s err = %v, want ErrInvalidInput", name, err)
		}
	}
	otherTaskList, err := byOwner.ListActivities(ctx, store.TaskActivityFilter{TaskID: otherPublicTask.ID})
	if err != nil || otherTaskList.Total != 1 || otherTaskList.Items[0].ID != explicitID {
		t.Fatalf("other task activities = %+v err=%v", otherTaskList, err)
	}
	if _, err := outsiderActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID,
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("outsider list err = %v, want ErrTaskNotFound", err)
	}
	if viewerList, err := viewerActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: filterTask.ID,
	}); err != nil || viewerList.Total != 6 {
		t.Fatalf("viewer list = %+v err=%v", viewerList, err)
	}

	// Task visibility demotion hides the activity feed from other members while
	// the task creator keeps their full history.
	demoteActivity := mustAppendActivity(t, memberActivities, store.AppendTaskActivityInput{
		TaskID: demoteTask.ID, Type: "status",
	})
	if _, err := ownerTasks.Update(ctx, demoteTask.ID, store.TaskUpdate{
		Visibility: store.SetOptional("private"),
	}); err != nil {
		t.Fatalf("demote task: %v", err)
	}
	if ownerList, err := ownerActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: demoteTask.ID,
	}); err != nil || ownerList.Total != 1 || ownerList.Items[0].ID != demoteActivity.ID {
		t.Fatalf("task creator activity list after demotion = %+v err=%v", ownerList, err)
	}
	if _, err := memberActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: demoteTask.ID,
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("member list after demotion err = %v, want ErrTaskNotFound", err)
	}
	if _, err := member2Activities.FindActivity(ctx, demoteTask.ID, demoteActivity.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("member2 find after demotion err = %v, want ErrTaskNotFound", err)
	}

	// Task and workspace deletes cascade activities.
	if _, err := ownerTasks.Delete(ctx, publicTask.ID); err != nil {
		t.Fatalf("delete public task: %v", err)
	}
	var remaining int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM task_activities WHERE task_id = $1`, publicTask.ID).Scan(&remaining); err != nil {
		t.Fatalf("count cascaded activities: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("activities left after task delete = %d", remaining)
	}
	otherTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "owner2", WorkspaceID: stringPtr("ws-activity-b"), Clock: clock,
	})
	otherActivitiesStore := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{
		UserID: "owner2", WorkspaceID: stringPtr("ws-activity-b"), Clock: clock,
	})
	otherTask := mustCreateTask(t, otherTasks, store.CreateTaskInput{Instruction: "other workspace"})
	mustAppendActivity(t, otherActivitiesStore, store.AppendTaskActivityInput{
		TaskID: otherTask.ID, Type: "status",
	})
	if _, err := testDB.ExecContext(ctx, `DELETE FROM workspaces WHERE id = 'ws-activity-b'`); err != nil {
		t.Fatalf("delete workspace b: %v", err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM task_activities WHERE workspace_id = 'ws-activity-b'`).Scan(&remaining); err != nil {
		t.Fatalf("count workspace cascaded activities: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("activities left after workspace delete = %d", remaining)
	}
}

func TestTaskActivityStorePersonalScopeNilDBAndCancellation(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"alice", "bob"} {
		mustInsertUser(t, id)
	}
	base := time.Date(2026, 8, 7, 10, 0, 0, 0, time.UTC)
	clock := advancingClock(base)
	aliceTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{UserID: "alice", Clock: clock})
	aliceActivities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{UserID: "alice", Clock: clock})
	bobActivities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{UserID: "bob", Clock: clock})
	task := mustCreateTask(t, aliceTasks, store.CreateTaskInput{Instruction: "personal task"})
	seedWorkspace(t, "ws-personal-alice-act", "alice", "Personal Alice", "personal-alice-act", base)
	workspaceAliceActivities := store.NewTaskActivityStore(testDB, store.TaskStoreOptions{
		UserID: "alice", WorkspaceID: stringPtr("ws-personal-alice-act"), Clock: clock,
	})
	ctx := context.Background()

	activity, err := aliceActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: task.ID, Type: "status", Payload: map[string]any{"to": "running"},
	})
	if err != nil {
		t.Fatalf("append personal activity: %v", err)
	}
	if activity.WorkspaceID != nil || activity.UserID != "alice" ||
		activity.ActorUserID == nil || *activity.ActorUserID != "alice" {
		t.Fatalf("personal activity = %+v", activity)
	}
	if found, err := aliceActivities.FindActivity(ctx, task.ID, activity.ID); err != nil ||
		found == nil || found.ID != activity.ID {
		t.Fatalf("find personal activity = %+v err=%v", found, err)
	}
	if list, err := aliceActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: task.ID,
	}); err != nil || list.Total != 1 || list.Items[0].ID != activity.ID {
		t.Fatalf("list personal activities = %+v err=%v", list, err)
	}

	if _, err := bobActivities.FindActivity(ctx, task.ID, activity.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("bob find alice activity err = %v, want ErrTaskNotFound", err)
	}
	if _, err := bobActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: task.ID,
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("bob list alice activities err = %v, want ErrTaskNotFound", err)
	}
	if _, err := bobActivities.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: task.ID, Type: "status",
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("bob append alice activity err = %v, want ErrTaskNotFound", err)
	}
	if _, err := workspaceAliceActivities.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: task.ID,
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("workspace store list personal activity err = %v, want ErrTaskNotFound", err)
	}

	nilStore := store.NewTaskActivityStore(nil, store.TaskStoreOptions{UserID: "alice"})
	if _, err := nilStore.AppendActivity(ctx, store.AppendTaskActivityInput{
		TaskID: task.ID, Type: "status",
	}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db append err = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.FindActivity(ctx, task.ID, activity.ID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db find err = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.ListActivities(ctx, store.TaskActivityFilter{
		TaskID: task.ID,
	}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db list err = %v, want ErrNilDB", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := aliceActivities.ListActivities(canceled, store.TaskActivityFilter{
		TaskID: task.ID,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled list err = %v, want context.Canceled", err)
	}
}
