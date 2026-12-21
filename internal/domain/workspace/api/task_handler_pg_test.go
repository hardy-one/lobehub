package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestTaskHandlerPGTaskCRUDListArchiveScopeAndPermissions(t *testing.T) {
	resetTaskDatabase(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws-api-a", "api-a", "API A", "owner")
	insertWorkspace(t, "ws-api-b", "api-b", "API B", "outsider")
	insertWorkspaceMember(t, "ws-api-a", "owner", "owner")
	insertWorkspaceMember(t, "ws-api-a", "member", "member")
	insertWorkspaceMember(t, "ws-api-a", "viewer", "viewer")
	insertWorkspaceMember(t, "ws-api-b", "outsider", "owner")
	insertTaskProject(t, "prj-api", "ws-api-a", "owner", "public", "API")
	insertTaskProject(t, "prj-api-private", "ws-api-a", "owner", "private", "PRIV")

	ctx := workspaceTestContext(t)
	owner := startTaskServer(t, testDB, testActor(t, "owner", "ws-api-a"))
	member := startTaskServer(t, testDB, testActor(t, "member", "ws-api-a"))
	viewer := startTaskServer(t, testDB, testActor(t, "viewer", "ws-api-a"))
	outsider := startTaskServer(t, testDB, testActor(t, "outsider", "ws-api-b"))
	unauthenticated := startTaskServer(t, testDB, nil)

	priority := int32(3)
	createResp, err := owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Name:        strPtr("API task"),
		Description: strPtr("first api task"),
		Instruction: "ship the API task",
		ProjectId:   strPtr("prj-api"),
		Priority:    &priority,
	}))
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	created := createResp.Msg.GetTask()
	if !strings.HasPrefix(created.GetId(), "task_") || created.GetIdentifier() != "API-1" ||
		created.GetSeq() != 1 || created.GetCreatedByUserId() != "owner" ||
		created.GetWorkspaceId() != "ws-api-a" ||
		created.GetStatus() != workspacev1.TaskStatus_TASK_STATUS_BACKLOG ||
		created.GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PUBLIC ||
		created.GetPriority() != 3 || created.GetInstruction() != "ship the API task" ||
		created.GetName() != "API task" || created.GetDescription() != "first api task" ||
		created.GetProjectId() != "prj-api" || created.GetArchivedAt() != nil ||
		created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil ||
		created.GetAccessedAt() == nil {
		t.Fatalf("created task = %+v", created)
	}

	betaResp, err := owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Name:        strPtr("Beta"),
		Instruction: "second api task",
		Priority:    &priority,
	}))
	if err != nil {
		t.Fatalf("CreateTask beta: %v", err)
	}
	beta := betaResp.Msg.GetTask()
	if beta.GetIdentifier() != "T-2" || beta.GetSeq() != 2 {
		t.Fatalf("beta = %+v", beta)
	}

	privateResp, err := member.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Name:        strPtr("Member private"),
		Instruction: "private api task",
		Visibility:  workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE.Enum(),
	}))
	if err != nil {
		t.Fatalf("member CreateTask private: %v", err)
	}
	privateTask := privateResp.Msg.GetTask()
	if privateTask.GetIdentifier() != "T-3" ||
		privateTask.GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE {
		t.Fatalf("private task = %+v", privateTask)
	}
	if _, err := owner.client.GetTask(ctx, connect.NewRequest(&workspacev1.GetTaskRequest{
		Id: privateTask.GetId(),
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}
	if got, err := member.client.GetTask(ctx, connect.NewRequest(&workspacev1.GetTaskRequest{
		Id: privateTask.GetId(),
	})); err != nil || got.Msg.GetTask().GetId() != privateTask.GetId() {
		t.Fatalf("member GetTask private = %+v err=%v", got, err)
	}

	findResp, err := owner.client.FindTask(ctx, connect.NewRequest(&workspacev1.FindTaskRequest{
		Reference: strings.ToLower(created.GetIdentifier()),
	}))
	if err != nil || findResp.Msg.GetTask().GetId() != created.GetId() {
		t.Fatalf("FindTask by identifier = %+v err=%v", findResp, err)
	}
	if _, err := owner.client.GetTask(ctx, connect.NewRequest(&workspacev1.GetTaskRequest{
		Id: "task_missing",
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Viewer reads are allowed; writes are rejected.
	if _, err := viewer.client.GetTask(ctx, connect.NewRequest(&workspacev1.GetTaskRequest{
		Id: created.GetId(),
	})); err != nil {
		t.Fatalf("viewer GetTask: %v", err)
	}
	_, err = viewer.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "viewer write",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	name := "viewer edit"
	_, err = viewer.client.UpdateTask(ctx, connect.NewRequest(&workspacev1.UpdateTaskRequest{
		Id:   beta.GetId(),
		Name: &workspacev1.TaskNullableString{Value: &name},
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Cross-workspace isolation and authentication.
	_, err = outsider.client.GetTask(ctx, connect.NewRequest(&workspacev1.GetTaskRequest{
		Id: created.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	outsiderList, err := outsider.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{}))
	if err != nil || outsiderList.Msg.GetTotal() != 0 {
		t.Fatalf("outsider ListTasks = %+v err=%v", outsiderList, err)
	}
	_, err = outsider.client.UpdateTask(ctx, connect.NewRequest(&workspacev1.UpdateTaskRequest{
		Id:   created.GetId(),
		Name: &workspacev1.TaskNullableString{Value: &name},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = unauthenticated.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)

	// List filters and pagination.
	allList, err := owner.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{}))
	if err != nil || allList.Msg.GetTotal() != 2 || len(allList.Msg.GetItems()) != 2 {
		t.Fatalf("owner ListTasks = %+v err=%v", allList, err)
	}
	if allList.Msg.GetItems()[0].GetId() != beta.GetId() {
		t.Fatalf("owner ListTasks order = %+v", allList.Msg.GetItems())
	}
	projectList, err := owner.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{
		ProjectId: strPtr("prj-api"),
	}))
	if err != nil || projectList.Msg.GetTotal() != 1 ||
		projectList.Msg.GetItems()[0].GetId() != created.GetId() {
		t.Fatalf("project ListTasks = %+v err=%v", projectList, err)
	}
	searchList, err := owner.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{
		Search: "first",
	}))
	if err != nil || searchList.Msg.GetTotal() != 1 ||
		searchList.Msg.GetItems()[0].GetId() != created.GetId() {
		t.Fatalf("search ListTasks = %+v err=%v", searchList, err)
	}
	statusList, err := owner.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{
		Statuses: []workspacev1.TaskStatus{workspacev1.TaskStatus_TASK_STATUS_BACKLOG},
		Limit:    1,
		Offset:   1,
	}))
	if err != nil || statusList.Msg.GetTotal() != 2 || len(statusList.Msg.GetItems()) != 1 ||
		statusList.Msg.GetItems()[0].GetId() != created.GetId() {
		t.Fatalf("status/paged ListTasks = %+v err=%v", statusList, err)
	}
	pageList, err := owner.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{
		Limit:  1,
		Offset: 1,
	}))
	if err != nil || pageList.Msg.GetTotal() != 2 || len(pageList.Msg.GetItems()) != 1 ||
		pageList.Msg.GetItems()[0].GetId() != created.GetId() {
		t.Fatalf("paged ListTasks = %+v err=%v", pageList, err)
	}

	// Update fields, status timestamps, clear semantics.
	running := workspacev1.TaskStatus_TASK_STATUS_RUNNING
	updatedPriority := int32(2)
	updatedName := "API task v2"
	updateResp, err := owner.client.UpdateTask(ctx, connect.NewRequest(&workspacev1.UpdateTaskRequest{
		Id:          created.GetId(),
		Name:        &workspacev1.TaskNullableString{Value: &updatedName},
		Description: &workspacev1.TaskNullableString{},
		Status:      &running,
		Priority:    &workspacev1.TaskNullableInt32{Value: &updatedPriority},
	}))
	if err != nil {
		t.Fatalf("UpdateTask running: %v", err)
	}
	updated := updateResp.Msg.GetTask()
	if updated.GetName() != updatedName || updated.GetDescription() != "" ||
		updated.GetStatus() != workspacev1.TaskStatus_TASK_STATUS_RUNNING ||
		updated.GetPriority() != 2 || updated.GetStartedAt() == nil ||
		updated.GetCompletedAt() != nil {
		t.Fatalf("updated task = %+v", updated)
	}
	completed := workspacev1.TaskStatus_TASK_STATUS_COMPLETED
	completedResp, err := owner.client.UpdateTask(ctx, connect.NewRequest(&workspacev1.UpdateTaskRequest{
		Id:     created.GetId(),
		Status: &completed,
	}))
	if err != nil || completedResp.Msg.GetTask().GetCompletedAt() == nil {
		t.Fatalf("complete task = %+v err=%v", completedResp, err)
	}

	// Archive/restore and live-work guard.
	archiveResp, err := owner.client.ArchiveTask(ctx, connect.NewRequest(&workspacev1.ArchiveTaskRequest{
		Id: created.GetId(),
	}))
	if err != nil || archiveResp.Msg.GetTask().GetArchivedAt() == nil {
		t.Fatalf("ArchiveTask = %+v err=%v", archiveResp, err)
	}
	defaultList, err := owner.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{}))
	if err != nil || defaultList.Msg.GetTotal() != 1 ||
		defaultList.Msg.GetItems()[0].GetId() != beta.GetId() {
		t.Fatalf("default ListTasks after archive = %+v err=%v", defaultList, err)
	}
	archivedList, err := owner.client.ListTasks(ctx, connect.NewRequest(&workspacev1.ListTasksRequest{
		IncludeArchived: true,
	}))
	if err != nil || archivedList.Msg.GetTotal() != 2 {
		t.Fatalf("include archived ListTasks = %+v err=%v", archivedList, err)
	}
	restoreResp, err := owner.client.RestoreTask(ctx, connect.NewRequest(&workspacev1.RestoreTaskRequest{
		Id: created.GetId(),
	}))
	if err != nil || restoreResp.Msg.GetTask().GetArchivedAt() != nil {
		t.Fatalf("RestoreTask = %+v err=%v", restoreResp, err)
	}
	if _, err := owner.client.UpdateTask(ctx, connect.NewRequest(&workspacev1.UpdateTaskRequest{
		Id:     beta.GetId(),
		Status: &running,
	})); err != nil {
		t.Fatalf("set beta running: %v", err)
	}
	_, err = owner.client.ArchiveTask(ctx, connect.NewRequest(&workspacev1.ArchiveTaskRequest{
		Id: beta.GetId(),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// Validation errors and project/member guards.
	_, err = owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: " ",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	badPriority := int32(9)
	_, err = owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "bad priority",
		Priority:    &badPriority,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	unspecified := workspacev1.TaskStatus_TASK_STATUS_UNSPECIFIED
	_, err = owner.client.UpdateTask(ctx, connect.NewRequest(&workspacev1.UpdateTaskRequest{
		Id:     beta.GetId(),
		Status: &unspecified,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	_, err = member.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "private project task",
		ProjectId:   strPtr("prj-api-private"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	insertTaskProjectMember(t, "prj-api-private", "ws-api-a", "member", "viewer")
	_, err = member.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "private project viewer task",
		ProjectId:   strPtr("prj-api-private"),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	execSQL(t, `UPDATE project_members SET role = 'member' WHERE project_id = 'prj-api-private' AND user_id = 'member'`)
	if _, err := member.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
		Instruction: "private project member task",
		ProjectId:   strPtr("prj-api-private"),
	})); err != nil {
		t.Fatalf("member project write: %v", err)
	}

	deleteResp, err := owner.client.DeleteTask(ctx, connect.NewRequest(&workspacev1.DeleteTaskRequest{
		Id: created.GetId(),
	}))
	if err != nil || !deleteResp.Msg.GetDeleted() {
		t.Fatalf("DeleteTask = %+v err=%v", deleteResp, err)
	}
	_, err = owner.client.GetTask(ctx, connect.NewRequest(&workspacev1.GetTaskRequest{
		Id: created.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
}
