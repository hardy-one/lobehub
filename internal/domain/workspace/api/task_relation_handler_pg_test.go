package api_test

import (
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestTaskHandlerPGTaskLabelsRelationsConflictsAndCascade(t *testing.T) {
	resetTaskDatabase(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws-rel-a", "rel-a", "Relation A", "owner")
	insertWorkspace(t, "ws-rel-b", "rel-b", "Relation B", "outsider")
	insertWorkspaceMember(t, "ws-rel-a", "owner", "owner")
	insertWorkspaceMember(t, "ws-rel-a", "member", "member")
	insertWorkspaceMember(t, "ws-rel-a", "viewer", "viewer")
	insertWorkspaceMember(t, "ws-rel-b", "outsider", "owner")
	insertTaskProject(t, "prj-rel-a", "ws-rel-a", "owner", "public", "REL")
	insertTaskProject(t, "prj-rel-b", "ws-rel-a", "owner", "public", "OTHER")
	insertTaskDocument(t, "docs_api_public", "ws-rel-a", "owner", "public")
	insertTaskTopic(t, "tpc_api_public", "ws-rel-a", "owner", "public")
	insertTaskTopic(t, "tpc_api_second", "ws-rel-a", "owner", "public")

	ctx := workspaceTestContext(t)
	owner := startTaskServer(t, testDB, testActor(t, "owner", "ws-rel-a"))
	viewer := startTaskServer(t, testDB, testActor(t, "viewer", "ws-rel-a"))
	outsider := startTaskServer(t, testDB, testActor(t, "outsider", "ws-rel-b"))

	createTask := func(instruction, projectID string) *workspacev1.Task {
		t.Helper()
		resp, err := owner.client.CreateTask(ctx, connect.NewRequest(&workspacev1.CreateTaskRequest{
			Instruction: instruction,
			ProjectId:   strPtr(projectID),
		}))
		if err != nil {
			t.Fatalf("CreateTask %q: %v", instruction, err)
		}
		return resp.Msg.GetTask()
	}
	taskA := createTask("relation task A", "prj-rel-a")
	taskB := createTask("relation task B", "prj-rel-a")
	taskC := createTask("relation task C", "prj-rel-a")
	taskD := createTask("relation task D", "prj-rel-b")

	// Labels: group rules, uniqueness, attach/detach/set/list.
	groupResp, err := owner.client.CreateTaskLabel(ctx, connect.NewRequest(&workspacev1.CreateTaskLabelRequest{
		Name:    "Type",
		IsGroup: true,
	}))
	if err != nil {
		t.Fatalf("CreateTaskLabel group: %v", err)
	}
	group := groupResp.Msg.GetLabel()
	bugResp, err := owner.client.CreateTaskLabel(ctx, connect.NewRequest(&workspacev1.CreateTaskLabelRequest{
		Name:     "Bug",
		ParentId: strPtr(group.GetId()),
	}))
	if err != nil {
		t.Fatalf("CreateTaskLabel Bug: %v", err)
	}
	bug := bugResp.Msg.GetLabel()
	featureResp, err := owner.client.CreateTaskLabel(ctx, connect.NewRequest(&workspacev1.CreateTaskLabelRequest{
		Name:     "Feature",
		ParentId: strPtr(group.GetId()),
	}))
	if err != nil {
		t.Fatalf("CreateTaskLabel Feature: %v", err)
	}
	feature := featureResp.Msg.GetLabel()
	urgentResp, err := owner.client.CreateTaskLabel(ctx, connect.NewRequest(&workspacev1.CreateTaskLabelRequest{
		Name:  "Urgent",
		Color: strPtr("#EB5757"),
	}))
	if err != nil || urgentResp.Msg.GetLabel().GetColor() != "#EB5757" {
		t.Fatalf("CreateTaskLabel Urgent = %+v err=%v", urgentResp, err)
	}
	urgent := urgentResp.Msg.GetLabel()
	_, err = owner.client.CreateTaskLabel(ctx, connect.NewRequest(&workspacev1.CreateTaskLabelRequest{
		Name: "bug",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	attachResp, err := owner.client.AttachTaskLabels(ctx, connect.NewRequest(&workspacev1.AttachTaskLabelsRequest{
		TaskId:   taskA.GetId(),
		LabelIds: []string{bug.GetId(), urgent.GetId()},
	}))
	if err != nil || len(attachResp.Msg.GetLabels()) != 2 {
		t.Fatalf("AttachTaskLabels = %+v err=%v", attachResp, err)
	}
	attachResp, err = owner.client.AttachTaskLabels(ctx, connect.NewRequest(&workspacev1.AttachTaskLabelsRequest{
		TaskId:   taskA.GetId(),
		LabelIds: []string{feature.GetId()},
	}))
	if err != nil || len(attachResp.Msg.GetLabels()) != 2 {
		t.Fatalf("AttachTaskLabels replace = %+v err=%v", attachResp, err)
	}
	attached := map[string]bool{}
	for _, label := range attachResp.Msg.GetLabels() {
		attached[label.GetId()] = true
	}
	if attached[bug.GetId()] || !attached[feature.GetId()] || !attached[urgent.GetId()] {
		t.Fatalf("group replacement labels = %+v", attachResp.Msg.GetLabels())
	}
	_, err = owner.client.AttachTaskLabels(ctx, connect.NewRequest(&workspacev1.AttachTaskLabelsRequest{
		TaskId:   taskA.GetId(),
		LabelIds: []string{group.GetId()},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.AttachTaskLabels(ctx, connect.NewRequest(&workspacev1.AttachTaskLabelsRequest{
		TaskId:   taskA.GetId(),
		LabelIds: []string{bug.GetId(), feature.GetId()},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	getLabelsResp, err := owner.client.GetTaskLabels(ctx, connect.NewRequest(&workspacev1.GetTaskLabelsRequest{
		TaskId: taskA.GetId(),
	}))
	if err != nil || len(getLabelsResp.Msg.GetLabels()) != 2 {
		t.Fatalf("GetTaskLabels = %+v err=%v", getLabelsResp, err)
	}
	setResp, err := owner.client.SetTaskLabels(ctx, connect.NewRequest(&workspacev1.SetTaskLabelsRequest{
		TaskId:   taskA.GetId(),
		LabelIds: []string{feature.GetId()},
	}))
	if err != nil || len(setResp.Msg.GetLabels()) != 1 ||
		setResp.Msg.GetLabels()[0].GetId() != feature.GetId() {
		t.Fatalf("SetTaskLabels = %+v err=%v", setResp, err)
	}
	detachResp, err := owner.client.DetachTaskLabels(ctx, connect.NewRequest(&workspacev1.DetachTaskLabelsRequest{
		TaskId:   taskB.GetId(),
		LabelIds: []string{bug.GetId()},
	}))
	if err != nil || len(detachResp.Msg.GetLabels()) != 0 {
		t.Fatalf("DetachTaskLabels = %+v err=%v", detachResp, err)
	}
	registry, err := owner.client.ListTaskLabels(ctx, connect.NewRequest(&workspacev1.ListTaskLabelsRequest{}))
	if err != nil {
		t.Fatalf("ListTaskLabels: %v", err)
	}
	usage := map[string]int64{}
	for _, label := range registry.Msg.GetItems() {
		usage[label.GetId()] = label.GetUsageCount()
	}
	if len(registry.Msg.GetItems()) < 4 || usage[feature.GetId()] != 1 || usage[group.GetId()] != 0 {
		t.Fatalf("label registry/usage = %+v", registry.Msg.GetItems())
	}

	// Dependencies: add, duplicate, cycle, project boundary, list/remove.
	condition, err := structpb.NewValue(map[string]any{"on": "success"})
	if err != nil {
		t.Fatalf("condition value: %v", err)
	}
	depResp, err := owner.client.AddTaskDependency(ctx, connect.NewRequest(&workspacev1.AddTaskDependencyRequest{
		TaskId:      taskA.GetId(),
		DependsOnId: taskB.GetId(),
		Type:        workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS,
		Condition:   condition,
	}))
	if err != nil {
		t.Fatalf("AddTaskDependency: %v", err)
	}
	if depResp.Msg.GetDependency().GetTaskId() != taskA.GetId() ||
		depResp.Msg.GetDependency().GetDependsOnId() != taskB.GetId() ||
		depResp.Msg.GetDependency().GetType() != workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS ||
		depResp.Msg.GetDependency().GetCondition().GetStructValue() == nil {
		t.Fatalf("dependency = %+v", depResp.Msg.GetDependency())
	}
	_, err = owner.client.AddTaskDependency(ctx, connect.NewRequest(&workspacev1.AddTaskDependencyRequest{
		TaskId:      taskA.GetId(),
		DependsOnId: taskB.GetId(),
		Type:        workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS,
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = owner.client.AddTaskDependency(ctx, connect.NewRequest(&workspacev1.AddTaskDependencyRequest{
		TaskId:      taskA.GetId(),
		DependsOnId: taskA.GetId(),
		Type:        workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	if _, err := owner.client.AddTaskDependency(ctx, connect.NewRequest(&workspacev1.AddTaskDependencyRequest{
		TaskId:      taskB.GetId(),
		DependsOnId: taskC.GetId(),
		Type:        workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS,
	})); err != nil {
		t.Fatalf("AddTaskDependency B->C: %v", err)
	}
	_, err = owner.client.AddTaskDependency(ctx, connect.NewRequest(&workspacev1.AddTaskDependencyRequest{
		TaskId:      taskC.GetId(),
		DependsOnId: taskA.GetId(),
		Type:        workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS,
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = owner.client.AddTaskDependency(ctx, connect.NewRequest(&workspacev1.AddTaskDependencyRequest{
		TaskId:      taskA.GetId(),
		DependsOnId: taskD.GetId(),
		Type:        workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	depsResp, err := owner.client.ListTaskDependencies(ctx, connect.NewRequest(&workspacev1.ListTaskDependenciesRequest{
		TaskId: taskA.GetId(),
	}))
	if err != nil || len(depsResp.Msg.GetItems()) != 1 ||
		depsResp.Msg.GetItems()[0].GetDependsOnId() != taskB.GetId() {
		t.Fatalf("ListTaskDependencies = %+v err=%v", depsResp, err)
	}
	removeDep, err := owner.client.RemoveTaskDependency(ctx, connect.NewRequest(&workspacev1.RemoveTaskDependencyRequest{
		TaskId:      taskA.GetId(),
		DependsOnId: taskB.GetId(),
	}))
	if err != nil || !removeDep.Msg.GetRemoved() {
		t.Fatalf("RemoveTaskDependency = %+v err=%v", removeDep, err)
	}
	removeDep, err = owner.client.RemoveTaskDependency(ctx, connect.NewRequest(&workspacev1.RemoveTaskDependencyRequest{
		TaskId:      taskA.GetId(),
		DependsOnId: taskB.GetId(),
	}))
	if err != nil || removeDep.Msg.GetRemoved() {
		t.Fatalf("RemoveTaskDependency absent = %+v err=%v", removeDep, err)
	}

	// External links: create/get/conflict/update/delete.
	linkResp, err := owner.client.CreateTaskExternalLink(ctx, connect.NewRequest(&workspacev1.CreateTaskExternalLinkRequest{
		TaskId:             taskA.GetId(),
		Provider:           "linear",
		ExternalId:         "issue-api-1",
		ExternalIdentifier: "ENG-1",
		ExternalUrl:        "https://linear.app/acme/issue/ENG-1",
		SyncedHash:         "hash-1",
	}))
	if err != nil || linkResp.Msg.GetLink().GetExternalIdentifier() != "ENG-1" {
		t.Fatalf("CreateTaskExternalLink = %+v err=%v", linkResp, err)
	}
	link := linkResp.Msg.GetLink()
	if got, err := owner.client.GetTaskExternalLink(ctx, connect.NewRequest(&workspacev1.GetTaskExternalLinkRequest{
		TaskId: taskA.GetId(),
	})); err != nil || got.Msg.GetLink().GetId() != link.GetId() {
		t.Fatalf("GetTaskExternalLink = %+v err=%v", got, err)
	}
	_, err = owner.client.CreateTaskExternalLink(ctx, connect.NewRequest(&workspacev1.CreateTaskExternalLinkRequest{
		TaskId:             taskA.GetId(),
		Provider:           "linear",
		ExternalId:         "issue-api-2",
		ExternalIdentifier: "ENG-2",
		ExternalUrl:        "https://linear.app/acme/issue/ENG-2",
		SyncedHash:         "hash-2",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = owner.client.CreateTaskExternalLink(ctx, connect.NewRequest(&workspacev1.CreateTaskExternalLinkRequest{
		TaskId:             taskB.GetId(),
		Provider:           "linear",
		ExternalId:         "issue-api-3",
		ExternalIdentifier: "ENG-3",
		ExternalUrl:        "javascript:alert(1)",
		SyncedHash:         "hash-3",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	newIdentifier := "ENG-9"
	newURL := "https://linear.app/acme/issue/ENG-9"
	updateLink, err := owner.client.UpdateTaskExternalLink(ctx, connect.NewRequest(&workspacev1.UpdateTaskExternalLinkRequest{
		TaskId:             taskA.GetId(),
		ExternalIdentifier: &workspacev1.TaskNullableString{Value: &newIdentifier},
		ExternalUrl:        &workspacev1.TaskNullableString{Value: &newURL},
		Metadata:           &structpb.Struct{Fields: map[string]*structpb.Value{"state": structpb.NewStringValue("done")}},
	}))
	if err != nil || updateLink.Msg.GetLink().GetExternalIdentifier() != "ENG-9" ||
		updateLink.Msg.GetLink().GetMetadata().GetFields()["state"].GetStringValue() != "done" {
		t.Fatalf("UpdateTaskExternalLink = %+v err=%v", updateLink, err)
	}
	if deleted, err := owner.client.DeleteTaskExternalLink(ctx, connect.NewRequest(&workspacev1.DeleteTaskExternalLinkRequest{
		TaskId: taskA.GetId(),
	})); err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteTaskExternalLink = %+v err=%v", deleted, err)
	}
	_, err = owner.client.GetTaskExternalLink(ctx, connect.NewRequest(&workspacev1.GetTaskExternalLinkRequest{
		TaskId: taskA.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Documents: pin idempotency/scope/list/unpin.
	pinResp, err := owner.client.PinTaskDocument(ctx, connect.NewRequest(&workspacev1.PinTaskDocumentRequest{
		TaskId:     taskA.GetId(),
		DocumentId: "docs_api_public",
		PinnedBy:   strPtr("user"),
	}))
	if err != nil || pinResp.Msg.GetDocument().GetDocumentId() != "docs_api_public" ||
		pinResp.Msg.GetDocument().GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PUBLIC {
		t.Fatalf("PinTaskDocument = %+v err=%v", pinResp, err)
	}
	pinAgain, err := owner.client.PinTaskDocument(ctx, connect.NewRequest(&workspacev1.PinTaskDocumentRequest{
		TaskId:     taskA.GetId(),
		DocumentId: "docs_api_public",
	}))
	if err != nil || pinAgain.Msg.GetDocument().GetId() != pinResp.Msg.GetDocument().GetId() {
		t.Fatalf("PinTaskDocument idempotent = %+v err=%v", pinAgain, err)
	}
	docList, err := owner.client.ListTaskDocuments(ctx, connect.NewRequest(&workspacev1.ListTaskDocumentsRequest{
		TaskId: taskA.GetId(),
	}))
	if err != nil || len(docList.Msg.GetItems()) != 1 {
		t.Fatalf("ListTaskDocuments = %+v err=%v", docList, err)
	}
	_, err = owner.client.PinTaskDocument(ctx, connect.NewRequest(&workspacev1.PinTaskDocumentRequest{
		TaskId:     taskA.GetId(),
		DocumentId: "docs_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	unpinResp, err := owner.client.UnpinTaskDocument(ctx, connect.NewRequest(&workspacev1.UnpinTaskDocumentRequest{
		TaskId:     taskA.GetId(),
		DocumentId: "docs_api_public",
	}))
	if err != nil || !unpinResp.Msg.GetRemoved() {
		t.Fatalf("UnpinTaskDocument = %+v err=%v", unpinResp, err)
	}

	// Topics: add/sequence/idempotency/list/remove/scope.
	handoff, err := structpb.NewValue(map[string]any{"title": "run handoff"})
	if err != nil {
		t.Fatalf("handoff value: %v", err)
	}
	topicResp, err := owner.client.AddTaskTopic(ctx, connect.NewRequest(&workspacev1.AddTaskTopicRequest{
		TaskId:      taskA.GetId(),
		TopicId:     "tpc_api_public",
		OperationId: strPtr("op_api_1"),
		Status:      strPtr("running"),
		Trigger:     strPtr("manual"),
		Handoff:     handoff,
	}))
	if err != nil || topicResp.Msg.GetTopic().GetSeq() != 1 ||
		topicResp.Msg.GetTopic().GetStatus() != "running" ||
		topicResp.Msg.GetTopic().GetHandoff().GetStructValue() == nil {
		t.Fatalf("AddTaskTopic = %+v err=%v", topicResp, err)
	}
	topicAgain, err := owner.client.AddTaskTopic(ctx, connect.NewRequest(&workspacev1.AddTaskTopicRequest{
		TaskId:  taskA.GetId(),
		TopicId: "tpc_api_public",
	}))
	if err != nil || topicAgain.Msg.GetTopic().GetId() != topicResp.Msg.GetTopic().GetId() {
		t.Fatalf("AddTaskTopic idempotent = %+v err=%v", topicAgain, err)
	}
	if _, err := owner.client.AddTaskTopic(ctx, connect.NewRequest(&workspacev1.AddTaskTopicRequest{
		TaskId:  taskA.GetId(),
		TopicId: "tpc_api_second",
	})); err != nil {
		t.Fatalf("AddTaskTopic second: %v", err)
	}
	topicList, err := owner.client.ListTaskTopics(ctx, connect.NewRequest(&workspacev1.ListTaskTopicsRequest{
		TaskId: taskA.GetId(),
	}))
	if err != nil || len(topicList.Msg.GetItems()) != 2 {
		t.Fatalf("ListTaskTopics = %+v err=%v", topicList, err)
	}
	_, err = owner.client.AddTaskTopic(ctx, connect.NewRequest(&workspacev1.AddTaskTopicRequest{
		TaskId:  taskA.GetId(),
		TopicId: "tpc_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	removeTopic, err := owner.client.RemoveTaskTopic(ctx, connect.NewRequest(&workspacev1.RemoveTaskTopicRequest{
		TaskId:  taskA.GetId(),
		TopicId: "tpc_api_public",
	}))
	if err != nil || !removeTopic.Msg.GetRemoved() {
		t.Fatalf("RemoveTaskTopic = %+v err=%v", removeTopic, err)
	}

	// Permissions and cross-workspace isolation.
	_, err = viewer.client.AttachTaskLabels(ctx, connect.NewRequest(&workspacev1.AttachTaskLabelsRequest{
		TaskId:   taskA.GetId(),
		LabelIds: []string{bug.GetId()},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.AddTaskDependency(ctx, connect.NewRequest(&workspacev1.AddTaskDependencyRequest{
		TaskId:      taskA.GetId(),
		DependsOnId: taskD.GetId(),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.PinTaskDocument(ctx, connect.NewRequest(&workspacev1.PinTaskDocumentRequest{
		TaskId:     taskA.GetId(),
		DocumentId: "docs_api_public",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.AddTaskTopic(ctx, connect.NewRequest(&workspacev1.AddTaskTopicRequest{
		TaskId:  taskA.GetId(),
		TopicId: "tpc_api_second",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.ListTaskDependencies(ctx, connect.NewRequest(&workspacev1.ListTaskDependenciesRequest{
		TaskId: taskA.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.client.GetTaskExternalLink(ctx, connect.NewRequest(&workspacev1.GetTaskExternalLinkRequest{
		TaskId: taskA.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Delete task cascades all relation rows.
	_, err = owner.client.CreateTaskExternalLink(ctx, connect.NewRequest(&workspacev1.CreateTaskExternalLinkRequest{
		TaskId:             taskA.GetId(),
		Provider:           "linear",
		ExternalId:         "issue-api-cascade",
		ExternalIdentifier: "ENG-C",
		ExternalUrl:        "https://linear.app/acme/issue/ENG-C",
		SyncedHash:         "hash-c",
	}))
	if err != nil {
		t.Fatalf("CreateTaskExternalLink cascade: %v", err)
	}
	if _, err := owner.client.DeleteTask(ctx, connect.NewRequest(&workspacev1.DeleteTaskRequest{
		Id: taskA.GetId(),
	})); err != nil {
		t.Fatalf("DeleteTask cascade: %v", err)
	}
	for _, table := range []string{
		"task_dependencies", "task_external_links", "task_documents",
		"task_label_links", "task_topics",
	} {
		if got := countRows(t, table, "task_id = $1", taskA.GetId()); got != 0 {
			t.Fatalf("%s rows after API task delete = %d, want 0", table, got)
		}
	}
}
