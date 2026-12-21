package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestTaskCommentHandlerPGCreateGetListUpdateDeleteAndGuards(t *testing.T) {
	fixture := seedTaskCollabAPIFixtures(t)
	ctx := workspaceTestContext(t)
	owner := startTaskCommentServer(
		t, testDB, testActor(t, fixture.ownerID, fixture.workspaceID), fixture.clock)
	member := startTaskCommentServer(
		t, testDB, testActor(t, fixture.memberID, fixture.workspaceID), fixture.clock)
	member2 := startTaskCommentServer(
		t, testDB, testActor(t, fixture.member2ID, fixture.workspaceID), fixture.clock)
	viewer := startTaskCommentServer(
		t, testDB, testActor(t, fixture.viewerID, fixture.workspaceID), fixture.clock)
	projectViewer := startTaskCommentServer(
		t, testDB, testActor(t, fixture.pviewerID, fixture.workspaceID), fixture.clock)
	outsider := startTaskCommentServer(
		t, testDB, testActor(t, fixture.outsiderID, fixture.otherWorkspaceID), fixture.clock)
	unauthenticated := startTaskCommentServer(t, testDB, nil, fixture.clock)

	// Missing actor is rejected before any store call on every RPC.
	_, err := unauthenticated.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "x",
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = unauthenticated.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: "cmt_x",
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = unauthenticated.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.publicTaskID,
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = unauthenticated.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: "cmt_x", Content: "x",
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = unauthenticated.client.DeleteTaskComment(ctx, connect.NewRequest(&workspacev1.DeleteTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: "cmt_x",
	}))
	requireCode(t, err, connect.CodeUnauthenticated)

	editor, err := structpb.NewValue(map[string]any{"text": "first", "flag": true})
	if err != nil {
		t.Fatalf("build editor value: %v", err)
	}
	firstResp, err := owner.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId:     fixture.publicTaskID,
		Content:    "first comment",
		EditorData: editor,
	}))
	if err != nil {
		t.Fatalf("owner CreateTaskComment: %v", err)
	}
	first := firstResp.Msg.GetComment()
	if !strings.HasPrefix(first.GetId(), "cmt_") || first.GetTaskId() != fixture.publicTaskID ||
		first.GetUserId() != fixture.ownerID || first.GetAuthorUserId() != fixture.ownerID ||
		first.AuthorAgentId != nil || first.GetContent() != "first comment" ||
		first.GetWorkspaceId() != fixture.workspaceID ||
		first.GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PUBLIC ||
		first.GetAccessedAt() == nil || first.GetCreatedAt() == nil || first.GetUpdatedAt() == nil {
		t.Fatalf("first comment = %+v", first)
	}
	if got := first.GetEditorData().GetStructValue().AsMap(); got["text"] != "first" || got["flag"] != true {
		t.Fatalf("first editor_data = %#v", got)
	}

	privateResp, err := member.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.privateTaskID, Content: "private note",
	}))
	if err != nil {
		t.Fatalf("member CreateTaskComment private: %v", err)
	}
	privateComment := privateResp.Msg.GetComment()
	if privateComment.GetVisibility() != workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE ||
		privateComment.GetUserId() != fixture.memberID {
		t.Fatalf("private comment = %+v", privateComment)
	}

	agentResp, err := member.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId:        fixture.publicTaskID,
		Content:       "agent comment",
		AuthorAgentId: strPtr(fixture.publicAgentID),
		TopicId:       strPtr(fixture.publicTopicID),
		BriefId:       strPtr(fixture.memberBriefID),
		EditorData:    structpb.NewStringValue("rich"),
	}))
	if err != nil {
		t.Fatalf("member CreateTaskComment agent: %v", err)
	}
	agentComment := agentResp.Msg.GetComment()
	if agentComment.GetUserId() != fixture.memberID || agentComment.AuthorUserId != nil ||
		agentComment.GetAuthorAgentId() != fixture.publicAgentID ||
		agentComment.GetTopicId() != fixture.publicTopicID ||
		agentComment.GetBriefId() != fixture.memberBriefID ||
		agentComment.GetEditorData().GetStringValue() != "rich" {
		t.Fatalf("agent comment = %+v", agentComment)
	}

	hiddenProjectResp, err := owner.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.hiddenProjectTaskID, Content: "private project comment",
	}))
	if err != nil {
		t.Fatalf("owner CreateTaskComment hidden project: %v", err)
	}
	hiddenProjectComment := hiddenProjectResp.Msg.GetComment()

	// Create validation and permission guards.
	_, err = owner.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "   ",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: " ", Content: "content",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: "task_missing", Content: "content",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = viewer.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "viewer write",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "cross workspace",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.hiddenProjectTaskID, Content: "not in project",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = projectViewer.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.hiddenProjectTaskID, Content: "project viewer",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = member.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "private agent",
		AuthorAgentId: strPtr(fixture.privateAgentID),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "other workspace agent",
		AuthorAgentId: strPtr(fixture.otherAgentID),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "owner brief",
		BriefId: strPtr(fixture.ownerBriefID),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "private topic",
		TopicId: strPtr(fixture.privateTopicID),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Get rules.
	getResp, err := owner.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(),
	}))
	if err != nil || getResp.Msg.GetComment().GetId() != first.GetId() ||
		getResp.Msg.GetComment().GetContent() != "first comment" {
		t.Fatalf("owner GetTaskComment = %+v err=%v", getResp, err)
	}
	if viewerGet, err := viewer.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(),
	})); err != nil || viewerGet.Msg.GetComment().GetId() != first.GetId() {
		t.Fatalf("viewer GetTaskComment = %+v err=%v", viewerGet, err)
	}
	if memberPrivate, err := member.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.privateTaskID, CommentId: privateComment.GetId(),
	})); err != nil || memberPrivate.Msg.GetComment().GetId() != privateComment.GetId() {
		t.Fatalf("member GetTaskComment private = %+v err=%v", memberPrivate, err)
	}
	_, err = owner.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.privateTaskID, CommentId: privateComment.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: "cmt_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.otherPublicTaskID, CommentId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: "", CommentId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// List ordering and pagination.
	extraOneResp, err := owner.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "extra one",
	}))
	if err != nil {
		t.Fatalf("create extra one: %v", err)
	}
	extraTwoResp, err := member.client.CreateTaskComment(ctx, connect.NewRequest(&workspacev1.CreateTaskCommentRequest{
		TaskId: fixture.publicTaskID, Content: "extra two",
	}))
	if err != nil {
		t.Fatalf("create extra two: %v", err)
	}
	extraOne := extraOneResp.Msg.GetComment()
	extraTwo := extraTwoResp.Msg.GetComment()

	pageOne, err := owner.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.publicTaskID, Limit: 2, Offset: 0,
	}))
	if err != nil || pageOne.Msg.GetTotal() != 4 || len(pageOne.Msg.GetItems()) != 2 ||
		pageOne.Msg.GetItems()[0].GetId() != first.GetId() ||
		pageOne.Msg.GetItems()[1].GetId() != agentComment.GetId() {
		t.Fatalf("ListTaskComments page 1 = %+v err=%v", pageOne, err)
	}
	pageTwo, err := owner.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.publicTaskID, Limit: 2, Offset: 2,
	}))
	if err != nil || pageTwo.Msg.GetTotal() != 4 || len(pageTwo.Msg.GetItems()) != 2 ||
		pageTwo.Msg.GetItems()[0].GetId() != extraOne.GetId() ||
		pageTwo.Msg.GetItems()[1].GetId() != extraTwo.GetId() {
		t.Fatalf("ListTaskComments page 2 = %+v err=%v", pageTwo, err)
	}
	viewerList, err := viewer.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.publicTaskID,
	}))
	if err != nil || viewerList.Msg.GetTotal() != 4 || len(viewerList.Msg.GetItems()) != 4 {
		t.Fatalf("viewer ListTaskComments = %+v err=%v", viewerList, err)
	}
	memberPrivateList, err := member.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.privateTaskID,
	}))
	if err != nil || memberPrivateList.Msg.GetTotal() != 1 ||
		memberPrivateList.Msg.GetItems()[0].GetId() != privateComment.GetId() {
		t.Fatalf("member ListTaskComments private = %+v err=%v", memberPrivateList, err)
	}
	projectViewerList, err := projectViewer.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.hiddenProjectTaskID,
	}))
	if err != nil || projectViewerList.Msg.GetTotal() != 1 ||
		projectViewerList.Msg.GetItems()[0].GetId() != hiddenProjectComment.GetId() {
		t.Fatalf("project viewer ListTaskComments = %+v err=%v", projectViewerList, err)
	}
	_, err = member.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.hiddenProjectTaskID,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.publicTaskID,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.publicTaskID, Limit: 201,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: fixture.publicTaskID, Offset: -1,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.ListTaskComments(ctx, connect.NewRequest(&workspacev1.ListTaskCommentsRequest{
		TaskId: "", Limit: 1,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Update: comment owner or workspace owner/admin only; omitted editor_data
	// clears the stored value.
	memberUpdatedResp, err := member.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId:     fixture.publicTaskID,
		CommentId:  agentComment.GetId(),
		Content:    "member edit",
		EditorData: structpb.NewStringValue("edited"),
	}))
	if err != nil {
		t.Fatalf("member UpdateTaskComment: %v", err)
	}
	memberUpdated := memberUpdatedResp.Msg.GetComment()
	if memberUpdated.GetContent() != "member edit" ||
		memberUpdated.GetEditorData().GetStringValue() != "edited" ||
		memberUpdated.GetAuthorAgentId() != fixture.publicAgentID ||
		memberUpdated.GetUpdatedAt().AsTime().Before(agentComment.GetUpdatedAt().AsTime()) {
		t.Fatalf("member updated comment = %+v", memberUpdated)
	}
	ownerUpdatedResp, err := owner.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: agentComment.GetId(), Content: "owner edit",
	}))
	if err != nil {
		t.Fatalf("owner UpdateTaskComment: %v", err)
	}
	ownerUpdated := ownerUpdatedResp.Msg.GetComment()
	if ownerUpdated.GetContent() != "owner edit" || ownerUpdated.EditorData != nil ||
		ownerUpdated.GetAuthorAgentId() != fixture.publicAgentID {
		t.Fatalf("owner updated comment = %+v", ownerUpdated)
	}
	_, err = member2.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(), Content: "hijack",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(), Content: "viewer edit",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = owner.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: "cmt_missing", Content: "missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId: fixture.otherPublicTaskID, CommentId: first.GetId(), Content: "wrong task",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(), Content: " ",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.client.UpdateTaskComment(ctx, connect.NewRequest(&workspacev1.UpdateTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(), Content: "outsider",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Delete: author or workspace owner/admin only; hard delete returns NotFound
	// on a second/missing delete.
	_, err = member2.client.DeleteTaskComment(ctx, connect.NewRequest(&workspacev1.DeleteTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.DeleteTaskComment(ctx, connect.NewRequest(&workspacev1.DeleteTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	deletePrivateResp, err := member.client.DeleteTaskComment(ctx, connect.NewRequest(&workspacev1.DeleteTaskCommentRequest{
		TaskId: fixture.privateTaskID, CommentId: privateComment.GetId(),
	}))
	if err != nil || !deletePrivateResp.Msg.GetDeleted() {
		t.Fatalf("member DeleteTaskComment private = %+v err=%v", deletePrivateResp, err)
	}
	if count := countRows(t, "task_comments", "id = $1", privateComment.GetId()); count != 0 {
		t.Fatalf("deleted comment rows = %d, want physical delete", count)
	}
	_, err = member.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.privateTaskID, CommentId: privateComment.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = member.client.DeleteTaskComment(ctx, connect.NewRequest(&workspacev1.DeleteTaskCommentRequest{
		TaskId: fixture.privateTaskID, CommentId: privateComment.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	deleteAgentResp, err := owner.client.DeleteTaskComment(ctx, connect.NewRequest(&workspacev1.DeleteTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: agentComment.GetId(),
	}))
	if err != nil || !deleteAgentResp.Msg.GetDeleted() {
		t.Fatalf("owner DeleteTaskComment = %+v err=%v", deleteAgentResp, err)
	}
	_, err = owner.client.DeleteTaskComment(ctx, connect.NewRequest(&workspacev1.DeleteTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: "cmt_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.DeleteTaskComment(ctx, connect.NewRequest(&workspacev1.DeleteTaskCommentRequest{
		TaskId: fixture.otherPublicTaskID, CommentId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Deleting the task cascades its comments.
	ownerTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: fixture.ownerID, WorkspaceID: strPtr(fixture.workspaceID), Clock: fixture.clock,
	})
	if _, err := ownerTasks.Delete(ctx, fixture.publicTaskID); err != nil {
		t.Fatalf("delete public task: %v", err)
	}
	if count := countRows(t, "task_comments", "task_id = $1", fixture.publicTaskID); count != 0 {
		t.Fatalf("comments left after task delete = %d", count)
	}
	_, err = owner.client.GetTaskComment(ctx, connect.NewRequest(&workspacev1.GetTaskCommentRequest{
		TaskId: fixture.publicTaskID, CommentId: first.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
}
