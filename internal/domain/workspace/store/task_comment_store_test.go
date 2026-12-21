package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func seedCollabAgent(t *testing.T, id, workspaceID, userID, visibility string) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO agents (id, user_id, workspace_id, visibility)
		VALUES ($1, $2, NULLIF($3, ''), $4)`,
		id, userID, workspaceID, visibility,
	); err != nil {
		t.Fatalf("seed agent %s: %v", id, err)
	}
}

func seedCollabBrief(t *testing.T, id, workspaceID, userID string) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO briefs (id, user_id, workspace_id, type, title, summary)
		VALUES ($1, $2, NULLIF($3, ''), 'result', 'Brief', 'Summary')`,
		id, userID, workspaceID,
	); err != nil {
		t.Fatalf("seed brief %s: %v", id, err)
	}
}

func taskCommentIDs(items []*store.TaskCommentRecord) []string {
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.ID
	}
	return ids
}

func TestTaskCommentStoreCRUDPaginationPermissionsAndVisibility(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{
		"owner", "member", "member2", "viewer", "pviewer", "outsider", "owner2",
	} {
		mustInsertUser(t, id)
	}
	base := time.Date(2026, 8, 4, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-comment-a", "owner", "Comment A", "comment-a", base)
	seedMember(t, "ws-comment-a", "member", "member", base)
	seedMember(t, "ws-comment-a", "member2", "member", base)
	seedMember(t, "ws-comment-a", "viewer", "viewer", base)
	seedMember(t, "ws-comment-a", "pviewer", "member", base)
	seedWorkspace(t, "ws-comment-b", "owner2", "Comment B", "comment-b", base)
	seedMember(t, "ws-comment-b", "outsider", "member", base)
	seedTaskProject(t, "prj-comment-a", "ws-comment-a", "owner", "public", "CMT")
	seedTaskProject(t, "prj-comment-private", "ws-comment-a", "owner", "private", "PRICMT")
	addTaskProjectMember(t, "prj-comment-private", "ws-comment-a", "pviewer", "viewer")

	clock := advancingClock(base)
	ownerTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-comment-a"), Clock: clock,
	})
	memberTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-comment-a"), Clock: clock,
	})
	publicTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Public task"), Instruction: "work", ProjectID: stringPtr("prj-comment-a"),
	})
	otherPublicTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Other public task"), Instruction: "work", ProjectID: stringPtr("prj-comment-a"),
	})
	privateTask := mustCreateTask(t, memberTasks, store.CreateTaskInput{
		Name: stringPtr("Private task"), Instruction: "work", Visibility: "private",
	})
	hiddenProjectTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Hidden project task"), Instruction: "work",
		ProjectID: stringPtr("prj-comment-private"),
	})

	ownerComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-comment-a"), Clock: clock,
	})
	memberComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-comment-a"), Clock: clock,
	})
	member2Comments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{
		UserID: "member2", WorkspaceID: stringPtr("ws-comment-a"), Clock: clock,
	})
	viewerComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{
		UserID: "viewer", WorkspaceID: stringPtr("ws-comment-a"), Clock: clock,
	})
	projectViewerComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{
		UserID: "pviewer", WorkspaceID: stringPtr("ws-comment-a"), Clock: clock,
	})
	outsiderComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{
		UserID: "outsider", WorkspaceID: stringPtr("ws-comment-b"), Clock: clock,
	})
	ctx := context.Background()

	// Create with default id generation, editor data and author_user_id.
	created, err := ownerComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID:     publicTask.ID,
		Content:    "first comment",
		EditorData: map[string]any{"text": "first comment", "nested": map[string]any{"flag": true}},
	})
	if err != nil {
		t.Fatalf("create owner comment: %v", err)
	}
	if !strings.HasPrefix(created.ID, "cmt_") || created.TaskID != publicTask.ID ||
		created.UserID != "owner" || created.AuthorUserID == nil || *created.AuthorUserID != "owner" ||
		created.AuthorAgentID != nil || created.Content != "first comment" ||
		created.WorkspaceID == nil || *created.WorkspaceID != "ws-comment-a" ||
		created.Visibility != "public" || created.BriefID != nil || created.TopicID != nil ||
		created.AccessedAt.IsZero() || created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() ||
		!created.AccessedAt.Equal(created.CreatedAt) || !created.UpdatedAt.Equal(created.CreatedAt) {
		t.Fatalf("created comment = %+v", created)
	}
	editor, ok := created.EditorData.(map[string]any)
	if !ok || editor["text"] != "first comment" {
		t.Fatalf("created editor_data = %#v", created.EditorData)
	}
	if nested, ok := editor["nested"].(map[string]any); !ok || nested["flag"] != true {
		t.Fatalf("created editor_data nested = %#v", editor)
	}

	// Comment visibility mirrors a private task and other members cannot see it.
	privateComment, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: privateTask.ID, Content: "private note",
	})
	if err != nil {
		t.Fatalf("create private comment: %v", err)
	}
	if privateComment.Visibility != "private" || privateComment.UserID != "member" {
		t.Fatalf("private comment = %+v", privateComment)
	}
	if ownerView, err := ownerComments.FindComment(ctx, privateTask.ID, privateComment.ID); !errors.Is(err, store.ErrTaskNotFound) || ownerView != nil {
		t.Fatalf("owner saw member private task comment = %+v err=%v, want ErrTaskNotFound", ownerView, err)
	}
	if _, err := ownerComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: privateTask.ID, Content: "owner sneaks in",
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("owner create on member private task err = %v, want ErrTaskNotFound", err)
	}
	if ownerList, err := ownerComments.ListComments(ctx, privateTask.ID, 0, 0); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("owner list member private task = %+v err=%v, want ErrTaskNotFound", ownerList, err)
	}

	// Agent-authored comments validate agent usability and omit author_user_id.
	seedCollabAgent(t, "agt_collab_public", "ws-comment-a", "owner", "public")
	seedCollabAgent(t, "agt_collab_private", "ws-comment-a", "owner", "private")
	seedCollabAgent(t, "agt_collab_other", "ws-comment-b", "owner2", "public")
	agentComment, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: publicTask.ID, Content: "agent note", AuthorAgentID: stringPtr("agt_collab_public"),
	})
	if err != nil {
		t.Fatalf("create agent comment: %v", err)
	}
	if agentComment.UserID != "member" || agentComment.AuthorUserID != nil ||
		agentComment.AuthorAgentID == nil || *agentComment.AuthorAgentID != "agt_collab_public" {
		t.Fatalf("agent comment = %+v", agentComment)
	}
	if _, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: publicTask.ID, Content: "foreign private agent", AuthorAgentID: stringPtr("agt_collab_private"),
	}); !errors.Is(err, store.ErrTaskAgentNotFound) {
		t.Fatalf("member foreign private agent err = %v, want ErrTaskAgentNotFound", err)
	}
	if _, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: publicTask.ID, Content: "cross workspace agent", AuthorAgentID: stringPtr("agt_collab_other"),
	}); !errors.Is(err, store.ErrTaskAgentNotFound) {
		t.Fatalf("cross workspace agent err = %v, want ErrTaskAgentNotFound", err)
	}
	if ownerAgentComment, err := ownerComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: publicTask.ID, Content: "owner private agent", AuthorAgentID: stringPtr("agt_collab_private"),
	}); err != nil || ownerAgentComment.AuthorAgentID == nil ||
		*ownerAgentComment.AuthorAgentID != "agt_collab_private" {
		t.Fatalf("owner own private agent = %+v err=%v", ownerAgentComment, err)
	}

	// Topic and brief references must be visible in the caller scope.
	seedTaskTopic(t, "tpc_collab_public", "ws-comment-a", "owner", "public")
	seedTaskTopic(t, "tpc_collab_private", "ws-comment-a", "owner", "private")
	seedTaskTopic(t, "tpc_collab_other", "ws-comment-b", "owner2", "public")
	seedCollabBrief(t, "brf_collab_member", "ws-comment-a", "member")
	seedCollabBrief(t, "brf_collab_owner", "ws-comment-a", "owner")
	referenced, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID:     publicTask.ID,
		Content:    "with refs",
		TopicID:    stringPtr("tpc_collab_public"),
		BriefID:    stringPtr("brf_collab_member"),
		EditorData: "rich",
	})
	if err != nil {
		t.Fatalf("create referenced comment: %v", err)
	}
	if referenced.TopicID == nil || *referenced.TopicID != "tpc_collab_public" ||
		referenced.BriefID == nil || *referenced.BriefID != "brf_collab_member" ||
		referenced.EditorData != "rich" {
		t.Fatalf("referenced comment = %+v", referenced)
	}
	if _, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: publicTask.ID, Content: "private topic", TopicID: stringPtr("tpc_collab_private"),
	}); !errors.Is(err, store.ErrTaskTopicNotFound) {
		t.Fatalf("foreign private topic err = %v, want ErrTaskTopicNotFound", err)
	}
	if _, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: publicTask.ID, Content: "other topic", TopicID: stringPtr("tpc_collab_other"),
	}); !errors.Is(err, store.ErrTaskTopicNotFound) {
		t.Fatalf("cross workspace topic err = %v, want ErrTaskTopicNotFound", err)
	}
	if _, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: publicTask.ID, Content: "foreign brief", BriefID: stringPtr("brf_collab_owner"),
	}); !errors.Is(err, store.ErrTaskBriefNotFound) {
		t.Fatalf("foreign brief err = %v, want ErrTaskBriefNotFound", err)
	}

	// Explicit-id duplicate and input validation.
	explicitID := "cmt_explicit_1"
	if _, err := ownerComments.CreateComment(ctx, store.CreateTaskCommentInput{
		ID: explicitID, TaskID: publicTask.ID, Content: "explicit",
	}); err != nil {
		t.Fatalf("create explicit comment: %v", err)
	}
	if _, err := ownerComments.CreateComment(ctx, store.CreateTaskCommentInput{
		ID: explicitID, TaskID: publicTask.ID, Content: "duplicate",
	}); !errors.Is(err, store.ErrTaskCommentConflict) {
		t.Fatalf("duplicate comment id err = %v, want ErrTaskCommentConflict", err)
	}
	cyclic := map[string]any{}
	cyclic["self"] = cyclic
	for name, input := range map[string]store.CreateTaskCommentInput{
		"blank content": {TaskID: publicTask.ID, Content: "   "},
		"missing task":  {TaskID: "  ", Content: "content"},
		"cyclic editor": {TaskID: publicTask.ID, Content: "content", EditorData: cyclic},
	} {
		if _, err := ownerComments.CreateComment(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s err = %v, want ErrInvalidInput", name, err)
		}
	}

	// Find is task-bound, scope-bound and visibility-aware.
	found, err := memberComments.FindComment(ctx, publicTask.ID, created.ID)
	if err != nil || found == nil || found.ID != created.ID || found.Content != created.Content {
		t.Fatalf("member find comment = %+v err=%v", found, err)
	}
	if wrongTask, err := ownerComments.FindComment(ctx, otherPublicTask.ID, created.ID); err != nil || wrongTask != nil {
		t.Fatalf("find comment under wrong task = %+v err=%v", wrongTask, err)
	}
	if missing, err := ownerComments.FindComment(ctx, publicTask.ID, "cmt_missing"); err != nil || missing != nil {
		t.Fatalf("find missing comment = %+v err=%v", missing, err)
	}
	if _, err := outsiderComments.FindComment(ctx, publicTask.ID, created.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("outsider find comment err = %v, want ErrTaskNotFound", err)
	}
	if viewerFound, err := viewerComments.FindComment(ctx, publicTask.ID, created.ID); err != nil ||
		viewerFound == nil || viewerFound.ID != created.ID {
		t.Fatalf("viewer find comment = %+v err=%v", viewerFound, err)
	}

	// List ordering, pagination bounds and isolation.
	beforeList, err := ownerComments.ListComments(ctx, publicTask.ID, 0, 0)
	if err != nil {
		t.Fatalf("list comments: %v", err)
	}
	if beforeList.Total != int64(len(beforeList.Items)) || len(beforeList.Items) < 5 {
		t.Fatalf("unfiltered comment list = %+v", beforeList)
	}
	ordered := taskCommentIDs(beforeList.Items)
	for i := 1; i < len(ordered); i++ {
		if ordered[i] == ordered[i-1] {
			t.Fatalf("duplicate comment in list: %v", ordered)
		}
	}
	firstPage, err := ownerComments.ListComments(ctx, publicTask.ID, 2, 0)
	if err != nil || firstPage.Total != beforeList.Total || len(firstPage.Items) != 2 ||
		firstPage.Items[0].ID != beforeList.Items[0].ID || firstPage.Items[1].ID != beforeList.Items[1].ID {
		t.Fatalf("first comment page = %+v err=%v", firstPage, err)
	}
	secondPage, err := ownerComments.ListComments(ctx, publicTask.ID, 2, 2)
	if err != nil || secondPage.Total != beforeList.Total || len(secondPage.Items) != 2 ||
		secondPage.Items[0].ID != beforeList.Items[2].ID || secondPage.Items[1].ID != beforeList.Items[3].ID {
		t.Fatalf("second comment page = %+v err=%v", secondPage, err)
	}
	if emptyPage, err := ownerComments.ListComments(ctx, publicTask.ID, 2, 100); err != nil ||
		emptyPage.Total != beforeList.Total || len(emptyPage.Items) != 0 {
		t.Fatalf("out of range comment page = %+v err=%v", emptyPage, err)
	}
	otherList, err := ownerComments.ListComments(ctx, otherPublicTask.ID, 0, 0)
	if err != nil || otherList.Total != 0 || len(otherList.Items) != 0 {
		t.Fatalf("other task comments = %+v err=%v", otherList, err)
	}
	for name, args := range map[string][2]int32{
		"negative limit":  {-1, 0},
		"negative offset": {0, -1},
		"limit over max":  {201, 0},
	} {
		if _, err := ownerComments.ListComments(ctx, publicTask.ID, args[0], args[1]); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s err = %v, want ErrInvalidInput", name, err)
		}
	}
	if _, err := outsiderComments.ListComments(ctx, publicTask.ID, 0, 0); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("outsider list comments err = %v, want ErrTaskNotFound", err)
	}
	if viewerList, err := viewerComments.ListComments(ctx, publicTask.ID, 0, 0); err != nil ||
		viewerList.Total != beforeList.Total {
		t.Fatalf("viewer list comments = %+v err=%v", viewerList, err)
	}

	// Update rules: owner can edit their own comment, member can edit theirs,
	// workspace owner/admin can manage someone else's, other members and
	// viewers cannot.
	createdBeforeUpdate := *created
	updated, err := ownerComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID:     publicTask.ID,
		CommentID:  created.ID,
		Content:    "updated comment",
		EditorData: map[string]any{"text": "updated"},
	})
	if err != nil {
		t.Fatalf("update own comment: %v", err)
	}
	if updated.Content != "updated comment" || !updated.UpdatedAt.After(createdBeforeUpdate.UpdatedAt) ||
		!updated.CreatedAt.Equal(createdBeforeUpdate.CreatedAt) ||
		!updated.AccessedAt.Equal(createdBeforeUpdate.AccessedAt) {
		t.Fatalf("updated comment = %+v", updated)
	}
	cleared, err := ownerComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: publicTask.ID, CommentID: created.ID, Content: "plain text",
	})
	if err != nil || cleared.EditorData != nil || cleared.Content != "plain text" {
		t.Fatalf("clear editor_data = %+v err=%v", cleared, err)
	}
	if _, err := member2Comments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: publicTask.ID, CommentID: created.ID, Content: "hijack",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member2 update owner comment err = %v, want ErrPermissionDenied", err)
	}
	if _, err := viewerComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: publicTask.ID, CommentID: created.ID, Content: "viewer edit",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update comment err = %v, want ErrPermissionDenied", err)
	}
	memberUpdated, err := memberComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: publicTask.ID, CommentID: agentComment.ID, Content: "member edit",
	})
	if err != nil || memberUpdated.Content != "member edit" {
		t.Fatalf("member update own comment = %+v err=%v", memberUpdated, err)
	}
	ownerManaged, err := ownerComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: publicTask.ID, CommentID: agentComment.ID, Content: "owner managed",
	})
	if err != nil || ownerManaged.Content != "owner managed" {
		t.Fatalf("owner manager update = %+v err=%v", ownerManaged, err)
	}
	if _, err := ownerComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: publicTask.ID, CommentID: "cmt_missing", Content: "missing",
	}); !errors.Is(err, store.ErrTaskCommentNotFound) {
		t.Fatalf("update missing comment err = %v, want ErrTaskCommentNotFound", err)
	}
	if _, err := ownerComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: otherPublicTask.ID, CommentID: created.ID, Content: "wrong task",
	}); !errors.Is(err, store.ErrTaskCommentNotFound) {
		t.Fatalf("update wrong task comment err = %v, want ErrTaskCommentNotFound", err)
	}
	if _, err := memberComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: privateTask.ID, CommentID: privateComment.ID, Content: "private edit",
	}); err != nil {
		t.Fatalf("member update own private comment: %v", err)
	}

	// Delete rules: author or workspace owner/admin may delete; others cannot;
	// the frozen table has no soft-delete columns so deletion is a hard delete.
	if deleted, err := member2Comments.DeleteComment(ctx, publicTask.ID, created.ID); !errors.Is(err, store.ErrPermissionDenied) || deleted {
		t.Fatalf("member2 delete owner comment = %v err=%v, want ErrPermissionDenied", deleted, err)
	}
	if deleted, err := viewerComments.DeleteComment(ctx, publicTask.ID, created.ID); !errors.Is(err, store.ErrPermissionDenied) || deleted {
		t.Fatalf("viewer delete comment = %v err=%v, want ErrPermissionDenied", deleted, err)
	}
	if deleted, err := memberComments.DeleteComment(ctx, publicTask.ID, agentComment.ID); err != nil || !deleted {
		t.Fatalf("member delete own comment = %v err=%v", deleted, err)
	}
	if remaining, err := ownerComments.FindComment(ctx, publicTask.ID, agentComment.ID); err != nil || remaining != nil {
		t.Fatalf("deleted comment still readable = %+v err=%v", remaining, err)
	}
	var deletedRows int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM task_comments WHERE id = $1`, agentComment.ID).Scan(&deletedRows); err != nil || deletedRows != 0 {
		t.Fatalf("deleted comment rows = %d err=%v, want physical delete", deletedRows, err)
	}
	if deleted, err := memberComments.DeleteComment(ctx, publicTask.ID, agentComment.ID); err != nil || deleted {
		t.Fatalf("second delete = %v err=%v, want false", deleted, err)
	}
	if deleted, err := ownerComments.DeleteComment(ctx, publicTask.ID, referenced.ID); err != nil || !deleted {
		t.Fatalf("owner manager delete member comment = %v err=%v", deleted, err)
	}
	if deleted, err := ownerComments.DeleteComment(ctx, otherPublicTask.ID, created.ID); err != nil || deleted {
		t.Fatalf("delete under wrong task = %v err=%v, want false", deleted, err)
	}
	if deleted, err := ownerComments.DeleteComment(ctx, publicTask.ID, explicitID); err != nil || !deleted {
		t.Fatalf("owner delete explicit comment = %v err=%v", deleted, err)
	}

	// Project guards: members outside a private project cannot reach its task
	// comments; project viewers can read but not write.
	if _, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: hiddenProjectTask.ID, Content: "not in project",
	}); !errors.Is(err, store.ErrTaskProjectNotFound) {
		t.Fatalf("non-member create on private project task err = %v, want ErrTaskProjectNotFound", err)
	}
	if _, err := memberComments.ListComments(ctx, hiddenProjectTask.ID, 0, 0); !errors.Is(err, store.ErrTaskProjectNotFound) {
		t.Fatalf("non-member list private project comments err = %v, want ErrTaskProjectNotFound", err)
	}
	projectComment, err := ownerComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: hiddenProjectTask.ID, Content: "private project comment",
	})
	if err != nil {
		t.Fatalf("owner create private project comment: %v", err)
	}
	if projectViewerList, err := projectViewerComments.ListComments(ctx, hiddenProjectTask.ID, 0, 0); err != nil ||
		projectViewerList.Total != 1 || projectViewerList.Items[0].ID != projectComment.ID {
		t.Fatalf("project viewer list private project comments = %+v err=%v", projectViewerList, err)
	}
	if _, err := projectViewerComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: hiddenProjectTask.ID, Content: "project viewer write",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer create comment err = %v, want ErrPermissionDenied", err)
	}

	// Task creator keeps seeing every comment on their task after a visibility
	// demotion; other members lose the task entirely.
	demoteTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{
		Name: stringPtr("Demote task"), Instruction: "work", Visibility: "public",
	})
	demoteComment, err := memberComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: demoteTask.ID, Content: "written while public",
	})
	if err != nil {
		t.Fatalf("create comment on demote task: %v", err)
	}
	if _, err := testDB.ExecContext(ctx,
		`UPDATE task_comments SET visibility = 'private' WHERE id = $1`, demoteComment.ID,
	); err != nil {
		t.Fatalf("force private comment visibility: %v", err)
	}
	demoted, err := ownerTasks.Update(ctx, demoteTask.ID, store.TaskUpdate{
		Visibility: store.SetOptional("private"),
	})
	if err != nil || demoted.Visibility != "private" {
		t.Fatalf("demote task = %+v err=%v", demoted, err)
	}
	if ownerList, err := ownerComments.ListComments(ctx, demoteTask.ID, 0, 0); err != nil ||
		ownerList.Total != 1 || ownerList.Items[0].ID != demoteComment.ID {
		t.Fatalf("task creator list after demotion = %+v err=%v", ownerList, err)
	}
	if _, err := memberComments.ListComments(ctx, demoteTask.ID, 0, 0); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("comment author list after task demotion err = %v, want ErrTaskNotFound", err)
	}
	if _, err := member2Comments.FindComment(ctx, demoteTask.ID, demoteComment.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("member2 find after demotion err = %v, want ErrTaskNotFound", err)
	}

	// Deleting the task cascades comments; deleting the workspace cascades too.
	if _, err := ownerTasks.Delete(ctx, publicTask.ID); err != nil {
		t.Fatalf("delete public task: %v", err)
	}
	var remaining int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM task_comments WHERE task_id = $1`, publicTask.ID).Scan(&remaining); err != nil {
		t.Fatalf("count cascaded comments: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("comments left after task delete = %d", remaining)
	}
	otherTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "owner2", WorkspaceID: stringPtr("ws-comment-b"), Clock: clock,
	})
	otherComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{
		UserID: "owner2", WorkspaceID: stringPtr("ws-comment-b"), Clock: clock,
	})
	otherTask := mustCreateTask(t, otherTasks, store.CreateTaskInput{Instruction: "other workspace"})
	if _, err := otherComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: otherTask.ID, Content: "other workspace comment",
	}); err != nil {
		t.Fatalf("create other workspace comment: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `DELETE FROM workspaces WHERE id = 'ws-comment-b'`); err != nil {
		t.Fatalf("delete workspace b: %v", err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM task_comments WHERE workspace_id = 'ws-comment-b'`).Scan(&remaining); err != nil {
		t.Fatalf("count workspace cascaded comments: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("comments left after workspace delete = %d", remaining)
	}
}

func TestTaskCommentStorePersonalScopeNilDBAndCancellation(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"alice", "bob"} {
		mustInsertUser(t, id)
	}
	base := time.Date(2026, 8, 5, 10, 0, 0, 0, time.UTC)
	clock := advancingClock(base)
	aliceTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{UserID: "alice", Clock: clock})
	aliceComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{UserID: "alice", Clock: clock})
	bobComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{UserID: "bob", Clock: clock})
	task := mustCreateTask(t, aliceTasks, store.CreateTaskInput{Instruction: "personal task"})
	seedWorkspace(t, "ws-personal-alice", "alice", "Personal Alice", "personal-alice", base)
	workspaceAliceComments := store.NewTaskCommentStore(testDB, store.TaskStoreOptions{
		UserID: "alice", WorkspaceID: stringPtr("ws-personal-alice"), Clock: clock,
	})
	ctx := context.Background()

	comment, err := aliceComments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: task.ID, Content: "personal comment",
	})
	if err != nil {
		t.Fatalf("create personal comment: %v", err)
	}
	if comment.WorkspaceID != nil || comment.UserID != "alice" ||
		comment.AuthorUserID == nil || *comment.AuthorUserID != "alice" {
		t.Fatalf("personal comment = %+v", comment)
	}
	if found, err := aliceComments.FindComment(ctx, task.ID, comment.ID); err != nil ||
		found == nil || found.ID != comment.ID {
		t.Fatalf("find personal comment = %+v err=%v", found, err)
	}
	if updated, err := aliceComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: task.ID, CommentID: comment.ID, Content: "personal update",
	}); err != nil || updated.Content != "personal update" {
		t.Fatalf("update personal comment = %+v err=%v", updated, err)
	}

	// Another user in personal scope cannot see or touch alice's task.
	if _, err := bobComments.FindComment(ctx, task.ID, comment.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("bob find alice comment err = %v, want ErrTaskNotFound", err)
	}
	if _, err := bobComments.ListComments(ctx, task.ID, 0, 0); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("bob list alice comments err = %v, want ErrTaskNotFound", err)
	}
	if _, err := bobComments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: task.ID, CommentID: comment.ID, Content: "bob edit",
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("bob update alice comment err = %v, want ErrTaskNotFound", err)
	}
	if _, err := bobComments.DeleteComment(ctx, task.ID, comment.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("bob delete alice comment err = %v, want ErrTaskNotFound", err)
	}
	// A workspace-scoped store cannot reach a personal task either.
	if _, err := workspaceAliceComments.ListComments(ctx, task.ID, 0, 0); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("workspace store list personal comment err = %v, want ErrTaskNotFound", err)
	}

	if deleted, err := aliceComments.DeleteComment(ctx, task.ID, comment.ID); err != nil || !deleted {
		t.Fatalf("delete personal comment = %v err=%v", deleted, err)
	}

	// Nil DB and canceled context map to typed store errors.
	nilStore := store.NewTaskCommentStore(nil, store.TaskStoreOptions{UserID: "alice"})
	if _, err := nilStore.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID: task.ID, Content: "x",
	}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db create err = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.FindComment(ctx, task.ID, "cmt_x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db find err = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.ListComments(ctx, task.ID, 0, 0); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db list err = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID: task.ID, CommentID: "cmt_x", Content: "x",
	}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db update err = %v, want ErrNilDB", err)
	}
	if _, err := nilStore.DeleteComment(ctx, task.ID, "cmt_x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db delete err = %v, want ErrNilDB", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := aliceComments.ListComments(canceled, task.ID, 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled list err = %v, want context.Canceled", err)
	}
}
