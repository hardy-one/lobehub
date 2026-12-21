package api_test

import (
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func countAuditAction(t *testing.T, workspaceID, action string) int {
	t.Helper()
	return countRows(t, "workspace_audit_logs", "workspace_id = $1 AND action = $2", workspaceID, action)
}

func TestTaskServicePGDeepMergeSubtreeBatchAndAudit(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "member", "viewer"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws-task-a", "task-a", "Task A", "owner")
	insertWorkspaceMember(t, "ws-task-a", "owner", "owner")
	insertWorkspaceMember(t, "ws-task-a", "member", "member")
	insertWorkspaceMember(t, "ws-task-a", "viewer", "viewer")
	insertTaskProject(t, "prj-task-a", "ws-task-a", "owner", "public", "DEEP")
	execSQL(t, `INSERT INTO agents (id, user_id, workspace_id, visibility, title)
		VALUES ('agt-deep-a', 'owner', 'ws-task-a', 'public', 'A'),
		       ('agt-deep-b', 'owner', 'ws-task-a', 'public', 'B')`)

	ctx := workspaceTestContext(t)
	owner := startTaskServer(t, testDB, testActor(t, "owner", "ws-task-a"))

	created, err := owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "deep api", ProjectId: strPtr("prj-task-a"),
		AssigneeAgentId: strPtr("agt-deep-a"),
		Context: mustStruct(t, map[string]any{
			"scheduler": map[string]any{"failures": 1.0, "nested": map[string]any{"keep": "yes", "drop": "old"}},
			"tags":      []any{"a", "b"},
		}),
		Config: mustStruct(t, map[string]any{
			"execution": map[string]any{
				"boundDeviceId":    "dev-a",
				"repos":            []any{"org/repo"},
				"workingDirectory": "org/repo",
			},
			"verify": map[string]any{"enabled": true, "rubric": "x"},
		}),
	}))
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	taskID := created.Msg.GetTask().GetId()

	updated, err := owner.client.UpdateTask(ctx, connect.NewRequest(&workspacev1.UpdateTaskRequest{
		Id: taskID,
		Context: &workspacev1.TaskNullableStruct{Value: mustStruct(t, map[string]any{
			"scheduler": map[string]any{"failures": 2.0, "nested": map[string]any{"drop": nil}},
			"tags":      []any{"c"},
		})},
		Config: &workspacev1.TaskNullableStruct{Value: mustStruct(t, map[string]any{
			"verify": map[string]any{"enabled": false},
		})},
	}))
	if err != nil {
		t.Fatalf("UpdateTask deep merge: %v", err)
	}
	contextMap := updated.Msg.GetTask().GetContext().AsMap()
	scheduler := contextMap["scheduler"].(map[string]any)
	if scheduler["failures"].(float64) != 2 {
		t.Fatalf("scheduler failures = %#v", scheduler)
	}
	nested := scheduler["nested"].(map[string]any)
	if nested["keep"] != "yes" {
		t.Fatalf("nested keep = %#v", nested)
	}
	if _, exists := nested["drop"]; exists {
		t.Fatalf("null should delete nested key: %#v", nested)
	}
	if tags := contextMap["tags"].([]any); len(tags) != 1 || tags[0] != "c" {
		t.Fatalf("array replace = %#v", contextMap["tags"])
	}
	configMap := updated.Msg.GetTask().GetConfig().AsMap()
	verify := configMap["verify"].(map[string]any)
	if verify["enabled"] != false || verify["rubric"] != "x" {
		t.Fatalf("config verify merge = %#v", verify)
	}

	// Assignee agent switch clears stale repo selection.
	switched, err := owner.client.UpdateTask(ctx, connect.NewRequest(&workspacev1.UpdateTaskRequest{
		Id:              taskID,
		AssigneeAgentId: &workspacev1.TaskNullableString{Value: strPtr("agt-deep-b")},
	}))
	if err != nil {
		t.Fatalf("switch assignee: %v", err)
	}
	execMap := switched.Msg.GetTask().GetConfig().AsMap()["execution"].(map[string]any)
	if execMap["boundDeviceId"] != "dev-a" {
		t.Fatalf("device pin = %#v", execMap)
	}
	if _, exists := execMap["repos"]; exists {
		t.Fatalf("stale repos should be cleared: %#v", execMap)
	}

	// Subtree visibility cascade.
	child, err := owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "child", ParentTaskId: strPtr(taskID),
	}))
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	sub, err := owner.client.UpdateTaskSubtreeVisibility(ctx, connect.NewRequest(
		&workspacev1.UpdateTaskSubtreeVisibilityRequest{
			Id:         taskID,
			Visibility: workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE,
		},
	))
	if err != nil || sub.Msg.GetUpdatedCount() != 2 ||
		sub.Msg.GetTask().GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE {
		t.Fatalf("UpdateTaskSubtreeVisibility = %+v err=%v", sub, err)
	}
	childRead, err := owner.client.GetTask(ctx, connect.NewRequest(&workspacev1.GetTaskRequest{
		Id: child.Msg.GetTask().GetId(),
	}))
	if err != nil || childRead.Msg.GetTask().GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE {
		t.Fatalf("child visibility = %+v err=%v", childRead, err)
	}

	// Whole-tree project move.
	unfiled, err := owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "unfiled root",
	}))
	if err != nil {
		t.Fatalf("create unfiled: %v", err)
	}
	unfiledChild, err := owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "unfiled child", ParentTaskId: strPtr(unfiled.Msg.GetTask().GetId()),
	}))
	if err != nil {
		t.Fatalf("create unfiled child: %v", err)
	}
	moved, err := owner.client.MoveTaskTreeToProject(ctx, connect.NewRequest(
		&workspacev1.MoveTaskTreeToProjectRequest{
			Id: unfiled.Msg.GetTask().GetId(), ProjectId: "prj-task-a",
		},
	))
	if err != nil || moved.Msg.GetMovedCount() != 2 {
		t.Fatalf("MoveTaskTreeToProject = %+v err=%v", moved, err)
	}
	movedChild, err := owner.client.GetTask(ctx, connect.NewRequest(&workspacev1.GetTaskRequest{
		Id: unfiledChild.Msg.GetTask().GetId(),
	}))
	if err != nil || movedChild.Msg.GetTask().GetProjectId() != "prj-task-a" {
		t.Fatalf("moved child = %+v err=%v", movedChild, err)
	}
	_, err = owner.client.MoveTaskTreeToProject(ctx, connect.NewRequest(
		&workspacev1.MoveTaskTreeToProjectRequest{
			Id: unfiled.Msg.GetTask().GetId(), ProjectId: "prj-task-a",
		},
	))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Batch outcomes.
	batch, err := owner.client.BatchUpdateTasks(ctx, connect.NewRequest(
		&workspacev1.BatchUpdateTasksRequest{
			Ids:      []string{taskID, child.Msg.GetTask().GetId(), "task_missing"},
			Status:   workspacev1.TaskStatus_TASK_STATUS_PAUSED.Enum(),
			Priority: &workspacev1.TaskNullableInt32{Value: int32Ptr(2)},
		},
	))
	if err != nil || batch.Msg.GetUpdatedCount() != 2 || len(batch.Msg.GetItems()) != 3 ||
		batch.Msg.GetItems()[2].GetOutcome() != "skipped" ||
		batch.Msg.GetItems()[2].GetReason() != "notFound" {
		t.Fatalf("BatchUpdateTasks = %+v err=%v", batch, err)
	}
	archive, err := owner.client.BatchArchiveTasks(ctx, connect.NewRequest(
		&workspacev1.BatchArchiveTasksRequest{Ids: []string{taskID}, Archived: true},
	))
	if err != nil || archive.Msg.GetUpdatedCount() != 1 {
		t.Fatalf("BatchArchiveTasks = %+v err=%v", archive, err)
	}
	del, err := owner.client.BatchDeleteTasks(ctx, connect.NewRequest(
		&workspacev1.BatchDeleteTasksRequest{Ids: []string{child.Msg.GetTask().GetId()}},
	))
	if err != nil || del.Msg.GetDeletedCount() != 1 {
		t.Fatalf("BatchDeleteTasks = %+v err=%v", del, err)
	}

	// Audit events are recorded for the task write paths.
	for _, action := range []string{
		"task.created", "task.updated", "task.visibility_updated", "task.tree_moved",
		"task.batch_updated", "task.batch_archived", "task.batch_deleted",
	} {
		if count := countAuditAction(t, "ws-task-a", action); count == 0 {
			t.Fatalf("missing audit action %s", action)
		}
	}
}

func TestGoalServicePGConfigMergeRunCostSharedMaskingHydrationAndAudit(t *testing.T) {
	seedGoalAPIUsersWorkspaces(t)
	ctx := workspaceTestContext(t)
	owner := startGoalServer(t, testDB, testActor(t, "owner", "ws-goal-a"))
	public := startGoalServer(t, testDB, testActor(t, "member", "ws-goal-a"))

	created, err := owner.client.CreateGoal(ctx, connect.NewRequest(&workspacev1.CreateGoalRequest{
		Title: "Deep Goal",
		Config: mustStruct(t, map[string]any{
			"model":           "old",
			"supervisorState": map[string]any{"revision": 3.0},
			"rollout": map[string]any{
				"spec":  map[string]any{"batch": 3.0},
				"limit": 1.0,
			},
		}),
		MaxTotalCost: "10",
	}))
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}
	goalID := created.Msg.GetGoal().GetId()
	updated, err := owner.client.UpdateGoal(ctx, connect.NewRequest(&workspacev1.UpdateGoalRequest{
		Id: goalID,
		Config: &workspacev1.GoalNullableStruct{Value: mustStruct(t, map[string]any{
			"model":           "new",
			"supervisorState": map[string]any{"revision": 99.0},
			"rollout": map[string]any{
				"spec":  map[string]any{"batch": 99.0},
				"limit": 5.0,
			},
		})},
	}))
	if err != nil {
		t.Fatalf("UpdateGoal config: %v", err)
	}
	configMap := updated.Msg.GetGoal().GetConfig().AsMap()
	if configMap["model"] != "new" {
		t.Fatalf("model = %#v", configMap["model"])
	}
	if configMap["supervisorState"].(map[string]any)["revision"].(float64) != 3 {
		t.Fatalf("runtime state overwritten: %#v", configMap["supervisorState"])
	}
	rollout := configMap["rollout"].(map[string]any)
	if rollout["limit"].(float64) != 5 || rollout["spec"].(map[string]any)["batch"].(float64) != 3 {
		t.Fatalf("rollout merge = %#v", rollout)
	}

	// Graph work link hydration.
	workID, versionID := "work1", "11111111-1111-1111-1111-111111111111"
	insertGoalWorkAPI(t, workID, versionID, "ws-goal-a", "owner", "public")
	node, err := owner.client.CreateGoalNode(ctx, connect.NewRequest(&workspacev1.CreateGoalNodeRequest{
		GoalId: goalID, Kind: workspacev1.GoalNodeKind_GOAL_NODE_KIND_TASK, Title: "Node",
	}))
	if err != nil {
		t.Fatalf("CreateGoalNode: %v", err)
	}
	if _, err := owner.client.AttachGoalNodeWorkVersion(ctx, connect.NewRequest(
		&workspacev1.AttachGoalNodeWorkVersionRequest{
			GoalId: goalID, NodeId: node.Msg.GetNode().GetId(),
			WorkVersionId: versionID,
			Relation:      workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_PRODUCED,
		},
	)); err != nil {
		t.Fatalf("AttachGoalNodeWorkVersion: %v", err)
	}
	graph, err := owner.client.GetGoalGraph(ctx, connect.NewRequest(&workspacev1.GetGoalGraphRequest{
		GoalId: goalID,
	}))
	if err != nil || len(graph.Msg.GetGraph().GetWorkVersions()) != 1 {
		t.Fatalf("GetGoalGraph = %+v err=%v", graph, err)
	}
	link := graph.Msg.GetGraph().GetWorkVersions()[0]
	if link.GetWorkId() != workID || link.GetTitle() != "Goal API version" ||
		link.GetWorkType() != "document" || link.GetVersion() != 1 {
		t.Fatalf("hydrated work link = %+v", link)
	}
	// Shared goal guest masking.
	linkVisibility := workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_LINK
	share, err := owner.client.CreateGoalShare(ctx, connect.NewRequest(&workspacev1.CreateGoalShareRequest{
		GoalId: goalID, Visibility: &linkVisibility,
	}))
	if err != nil {
		t.Fatalf("CreateGoalShare: %v", err)
	}
	shared, err := public.client.GetSharedGoal(ctx, connect.NewRequest(&workspacev1.GetSharedGoalRequest{
		ShareId: share.Msg.GetShare().GetId(),
	}))
	if err != nil || !shared.Msg.GetShared().GetRedacted() ||
		shared.Msg.GetShared().GetIsOwner() {
		t.Fatalf("guest GetSharedGoal = %+v err=%v", shared, err)
	}
	guestGraph := shared.Msg.GetShared().GetGraph()
	if guestGraph.GetGoal().GetUserId() != "" || guestGraph.GetGoal().GetConfig() != nil ||
		guestGraph.GetGoal().GetMaxTotalCost() != "" ||
		len(guestGraph.GetWorkVersions()) != 0 || len(guestGraph.GetEvents()) != 0 {
		t.Fatalf("guest graph not redacted: %+v", guestGraph)
	}
	if countAuditAction(t, "ws-goal-a", "goal.created") == 0 ||
		countAuditAction(t, "ws-goal-a", "goal.updated") == 0 ||
		countAuditAction(t, "ws-goal-a", "goal.share_created") == 0 {
		t.Fatalf("missing goal audit events")
	}
}

func TestWorkServicePGReadGatesPurgeReferenceGuardAndAudit(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws-work-a", "work-a", "Work A", "owner")
	insertWorkspaceMember(t, "ws-work-a", "owner", "owner")
	execSQL(t, `INSERT INTO documents (id, file_type, total_char_count, total_line_count,
		source_type, source, user_id, workspace_id, visibility)
		VALUES ('doc_gate', 'markdown', 0, 0, 'agent', 'agent', 'owner', 'ws-work-a', 'public')`)
	execSQL(t, `INSERT INTO artboards (id, user_id, workspace_id, title)
		VALUES ('art_gate', 'owner', 'ws-work-a', 'Art')`)
	execSQL(t, `INSERT INTO live_surfaces (id, user_id, workspace_id, title, operations, output_schema, sandbox)
		VALUES ('live_gate', 'owner', 'ws-work-a', 'Live', '{}'::jsonb, '{}'::jsonb, '{}'::jsonb)`)

	ctx := workspaceTestContext(t)
	owner := startWorkServer(t, testDB, testActor(t, "owner", "ws-work-a"))
	for _, input := range []*workspacev1.CreateWorkRequest{
		{Type: "external", ResourceType: "link", ResourceId: strPtr("https://example.com/a"),
			ToolName: "createWork", ToolIdentifier: "lobe-work",
			Visibility: workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC.Enum()},
		{Type: "document", ResourceType: "document", ResourceId: strPtr("doc_gate"),
			ToolName: "registerDocument", ToolIdentifier: "lobe-document",
			Visibility: workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC.Enum()},
		{Type: "file", ResourceType: "file", ResourceId: strPtr("file_gate"),
			ToolName: "registerFile", ToolIdentifier: "lobe-file",
			Visibility: workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC.Enum()},
		{Type: "artboard", ResourceType: "artboard", ResourceId: strPtr("art_gate"),
			ToolName: "registerArtboard", ToolIdentifier: "lobe-artboard",
			Visibility: workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC.Enum()},
		{Type: "live_report", ResourceType: "live_report", ResourceId: strPtr("live_gate"),
			ToolName: "registerLive", ToolIdentifier: "lobe-live",
			Visibility: workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC.Enum()},
	} {
		if _, err := owner.client.CreateWork(ctx, connect.NewRequest(input)); err != nil {
			t.Fatalf("CreateWork %s: %v", input.GetType(), err)
		}
	}
	defaultList, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{}))
	if err != nil || len(defaultList.Msg.GetItems()) != 2 {
		t.Fatalf("default ListWorks = %+v err=%v", defaultList, err)
	}
	fileList, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{
		IncludeFileWorks: true,
	}))
	if err != nil || len(fileList.Msg.GetItems()) != 3 {
		t.Fatalf("include file ListWorks = %+v err=%v", fileList, err)
	}
	artboardList, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{
		IncludeFileWorks: true, IncludeArtboardWorks: true,
	}))
	if err != nil || len(artboardList.Msg.GetItems()) != 4 {
		t.Fatalf("include artboard ListWorks = %+v err=%v", artboardList, err)
	}
	liveList, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{
		IncludeLiveReportWorks: true,
	}))
	if err != nil || len(liveList.Msg.GetItems()) != 3 {
		t.Fatalf("include live ListWorks = %+v err=%v", liveList, err)
	}

	// Purge guard against a goal work reference.
	purgeWork, err := owner.client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
		Type: "external", ResourceType: "link", ResourceId: strPtr("https://example.com/p"),
		ToolName: "createWork", ToolIdentifier: "lobe-work",
		Visibility: workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC.Enum(),
	}))
	if err != nil {
		t.Fatalf("create purge work: %v", err)
	}
	version, err := owner.client.CreateWorkVersion(ctx, connect.NewRequest(
		&workspacev1.CreateWorkVersionRequest{
			WorkId: purgeWork.Msg.GetWork().GetId(), Title: strPtr("referenced"),
			ToolName: "createWork", ToolIdentifier: "lobe-work",
		},
	))
	if err != nil {
		t.Fatalf("CreateWorkVersion: %v", err)
	}
	execSQL(t, `INSERT INTO goals (id, user_id, workspace_id, title, visibility)
		VALUES ('goal_ref_api', 'owner', 'ws-work-a', 'Ref', 'public')`)
	execSQL(t, `INSERT INTO goal_nodes (id, goal_id, kind, status, title)
		VALUES ('33333333-3333-3333-3333-333333333333', 'goal_ref_api', 'task', 'active', 'N')`)
	execSQL(t, `INSERT INTO goal_node_work_versions (node_id, work_version_id, relation)
		VALUES ('33333333-3333-3333-3333-333333333333', $1, 'produced')`,
		version.Msg.GetVersion().GetId())
	_, err = owner.client.PurgeWork(ctx, connect.NewRequest(&workspacev1.PurgeWorkRequest{
		Id: purgeWork.Msg.GetWork().GetId(),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if countAuditAction(t, "ws-work-a", "work.created") == 0 ||
		countAuditAction(t, "ws-work-a", "work.version_created") == 0 {
		t.Fatalf("missing work audit events")
	}
}

func TestProjectServicePGMoveOverviewDirectoryAndMemberQueriesAudit(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "member", "viewer"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws-proj-a", "proj-a", "Project A", "owner")
	insertWorkspaceMember(t, "ws-proj-a", "owner", "owner")
	insertWorkspaceMember(t, "ws-proj-a", "member", "member")
	insertWorkspaceMember(t, "ws-proj-a", "viewer", "viewer")
	insertProjectRow(t, "prj_p1", "p1", "Project One", "owner", "ws-proj-a", "public", "backlog")
	insertProjectRow(t, "prj_p2", "p2", "Project Two", "owner", "ws-proj-a", "public", "backlog")

	ctx := projectTestContext(t)
	owner := startProjectServer(t, testDB, testActor(t, "owner", "ws-proj-a"))
	wsServer := startWorkspaceServer(t, testDB, testActor(t, "owner", "ws-proj-a"))

	// Project move + overviews.
	if _, err := owner.project.MoveProject(ctx, connect.NewRequest(&workspacev1.MoveProjectRequest{
		Id: "prj_p2", BeforeId: strPtr("prj_p1"),
	})); err != nil {
		t.Fatalf("MoveProject: %v", err)
	}
	_, err := owner.project.MoveProject(ctx, connect.NewRequest(&workspacev1.MoveProjectRequest{
		Id: "prj_p2", BeforeId: strPtr("prj_p1"), AfterId: strPtr("prj_p1"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.project.MoveProjectTask(ctx, connect.NewRequest(&workspacev1.MoveProjectTaskRequest{
		ProjectId: "prj_p1", TaskId: "task_x",
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	overviews, err := owner.project.ListProjectOverviews(ctx, connect.NewRequest(
		&workspacev1.ListProjectOverviewsRequest{},
	))
	if err != nil || len(overviews.Msg.GetItems()) != 2 {
		t.Fatalf("ListProjectOverviews = %+v err=%v", overviews, err)
	}

	// Working directory resolve/topics/associate/execution order.
	dir, err := owner.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.CreateProjectWorkingDirectoryRequest{
			ProjectId: "prj_p1", Path: "/code/api", Name: "api",
		},
	))
	if err != nil {
		t.Fatalf("CreateProjectWorkingDirectory: %v", err)
	}
	dirID := dir.Msg.GetDirectory().GetId()
	resolved, err := owner.directory.ResolveProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.ResolveProjectWorkingDirectoryRequest{Id: dirID},
	))
	if err != nil || resolved.Msg.GetDirectory().GetId() != dirID {
		t.Fatalf("ResolveProjectWorkingDirectory = %+v err=%v", resolved, err)
	}
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, visibility, title)
		VALUES ('tpc_proj_1', 'owner', 'ws-proj-a', 'public', 'Topic')`)
	assoc, err := owner.directory.AssociateProjectTopic(ctx, connect.NewRequest(
		&workspacev1.AssociateProjectTopicRequest{
			ProjectId: "prj_p1", TopicId: "tpc_proj_1", DirectoryId: &dirID,
		},
	))
	if err != nil || !assoc.Msg.GetUpdated() {
		t.Fatalf("AssociateProjectTopic = %+v err=%v", assoc, err)
	}
	topics, err := owner.directory.ListProjectWorkingDirectoryTopics(ctx, connect.NewRequest(
		&workspacev1.ListProjectWorkingDirectoryTopicsRequest{Id: dirID},
	))
	if err != nil || len(topics.Msg.GetItems()) != 1 || topics.Msg.GetItems()[0].GetId() != "tpc_proj_1" {
		t.Fatalf("ListProjectWorkingDirectoryTopics = %+v err=%v", topics, err)
	}
	order, err := owner.directory.GetProjectExecutionOrder(ctx, connect.NewRequest(
		&workspacev1.GetProjectExecutionOrderRequest{ProjectId: "prj_p1"},
	))
	if err != nil || len(order.Msg.GetOrder()) != 2 {
		t.Fatalf("GetProjectExecutionOrder = %+v err=%v", order, err)
	}
	reordered, err := owner.directory.ReorderProjectExecutionEnvironments(ctx, connect.NewRequest(
		&workspacev1.ReorderProjectExecutionEnvironmentsRequest{
			ProjectId: "prj_p1", Order: []string{"sandbox", dirID},
		},
	))
	if err != nil || reordered.Msg.GetOrder()[0] != "sandbox" {
		t.Fatalf("ReorderProjectExecutionEnvironments = %+v err=%v", reordered, err)
	}

	// Member search and removed-member audit attribution.
	search, err := wsServer.client.SearchWorkspaceAssignableMembers(ctx, connect.NewRequest(
		&workspacev1.SearchWorkspaceAssignableMembersRequest{WorkspaceId: "ws-proj-a"},
	))
	if err != nil || search.Msg.GetTotal() != 2 {
		t.Fatalf("SearchWorkspaceAssignableMembers = %+v err=%v", search, err)
	}
	for _, item := range search.Msg.GetItems() {
		if item.GetUserId() == "viewer" {
			t.Fatalf("viewer returned as assignable: %+v", search.Msg.GetItems())
		}
	}
	if _, err := wsServer.client.RemoveWorkspaceMember(ctx, connect.NewRequest(
		&workspacev1.RemoveWorkspaceMemberRequest{
			WorkspaceId: "ws-proj-a", UserId: "member",
		},
	)); err != nil {
		t.Fatalf("RemoveWorkspaceMember: %v", err)
	}
	removed, err := wsServer.client.ListWorkspaceRemovedMembers(ctx, connect.NewRequest(
		&workspacev1.ListWorkspaceRemovedMembersRequest{WorkspaceId: "ws-proj-a"},
	))
	if err != nil || len(removed.Msg.GetItems()) != 1 {
		t.Fatalf("ListWorkspaceRemovedMembers = %+v err=%v", removed, err)
	}
	item := removed.Msg.GetItems()[0]
	if item.GetUserId() != "member" || item.GetReason() != "removed" ||
		item.GetRemovedBy() != "owner" {
		t.Fatalf("removed member attribution = %+v", item)
	}
	createdProject, err := owner.project.CreateProject(ctx, connect.NewRequest(
		&workspacev1.CreateProjectRequest{Name: "Created By API"},
	))
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if createdProject.Msg.GetProject().GetId() == "" {
		t.Fatalf("CreateProject id empty")
	}
	if countAuditAction(t, "ws-proj-a", "project.created") == 0 ||
		countAuditAction(t, "ws-proj-a", "project.moved") == 0 ||
		countAuditAction(t, "ws-proj-a", "project.directory_created") == 0 ||
		countAuditAction(t, "ws-proj-a", "project.topic_associated") == 0 ||
		countAuditAction(t, "ws-proj-a", "project.execution_order_updated") == 0 ||
		countAuditAction(t, "ws-proj-a", "member.removed") == 0 {
		t.Fatalf("missing project/member audit events")
	}

	// Workspace create/update audit.
	created, err := wsServer.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Audited Workspace", Slug: "audited-ws",
	}))
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	createdID := created.Msg.GetWorkspace().GetId()
	wsNew := startWorkspaceServer(t, testDB, testActor(t, "owner", createdID))
	if _, err := wsNew.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
		Id: createdID, Name: strPtr("Audited Workspace 2"),
	})); err != nil {
		t.Fatalf("UpdateWorkspace: %v", err)
	}
	if countAuditAction(t, createdID, "workspace.created") == 0 ||
		countAuditAction(t, createdID, "workspace.updated") == 0 {
		t.Fatalf("missing workspace audit events")
	}
}
