package api_test

import (
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestProjectReviewHandlerPGCompletionLifecycle(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "ws-one", "Workspace One", "owner")
	insertWorkspace(t, "ws2", "ws-two", "Workspace Two", "outsider")
	insertWorkspaceMember(t, "ws1", "owner", "owner")
	insertWorkspaceMember(t, "ws1", "admin", "admin")
	insertWorkspaceMember(t, "ws1", "member", "member")
	insertWorkspaceMember(t, "ws1", "viewer", "viewer")
	insertWorkspaceMember(t, "ws2", "outsider", "owner")
	ws1 := "ws1"

	insertProjectOpsProject(t, "prj_api_review", &ws1, "owner", "public", "active", nil)
	insertProjectOpsProject(t, "prj_api_review_priv", &ws1, "owner", "private", "active", nil)
	insertProjectOpsProject(t, "prj_api_review_personal", nil, "owner", "public", "active", nil)

	ctx := projectTestContext(t)
	owner := startProjectOpsServer(t, testDB, testActor(t, "owner", "ws1"))
	admin := startProjectOpsServer(t, testDB, testActor(t, "admin", "ws1"))
	member := startProjectOpsServer(t, testDB, testActor(t, "member", "ws1"))
	viewer := startProjectOpsServer(t, testDB, testActor(t, "viewer", "ws1"))
	outsider := startProjectOpsServer(t, testDB, testActor(t, "outsider", "ws2"))
	personal := startProjectOpsServer(t, testDB, testActor(t, "owner", ""))

	// Permission and visibility gates before entering reviewing.
	_, err := viewer.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "prj_api_review",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = admin.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "prj_api_review_priv",
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "prj_api_review",
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)

	requested, err := member.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "prj_api_review",
		}))
	if err != nil || requested.Msg.GetProject().GetStatus() !=
		workspacev1.ProjectStatus_PROJECT_STATUS_REVIEWING {
		t.Fatalf("RequestProjectCompletion = %+v err=%v", requested, err)
	}

	accepted, err := member.review.AcceptProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.AcceptProjectCompletionRequest{
			ProjectId: "prj_api_review",
			Comment:   strPtr(" Approved "),
		}))
	if err != nil {
		t.Fatalf("AcceptProjectCompletion: %v", err)
	}
	project := accepted.Msg.GetProject()
	review := accepted.Msg.GetReview()
	if project.GetStatus() != workspacev1.ProjectStatus_PROJECT_STATUS_COMPLETED ||
		project.GetCompletedReviewId() != review.GetId() ||
		project.GetCompletedAt() == nil ||
		review.GetRound() != 1 ||
		review.GetDecision() != workspacev1.ProjectCompletionDecision_PROJECT_COMPLETION_DECISION_ACCEPTED ||
		review.GetReviewerUserId() != "member" ||
		review.GetWorkspaceId() != "ws1" ||
		review.GetComment() != "Approved" ||
		review.GetId() == "" ||
		review.GetAccessedAt() == nil ||
		review.GetCreatedAt() == nil ||
		review.GetUpdatedAt() == nil {
		t.Fatalf("accepted project=%+v review=%+v", project, review)
	}
	_, err = member.review.AcceptProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.AcceptProjectCompletionRequest{
			ProjectId: "prj_api_review",
		}))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// Get by id/round, validation and isolation.
	byID, err := viewer.review.GetProjectCompletionReview(ctx,
		connect.NewRequest(&workspacev1.GetProjectCompletionReviewRequest{
			ProjectId: "prj_api_review",
			Id:        strPtr(review.GetId()),
		}))
	if err != nil || byID.Msg.GetReview().GetId() != review.GetId() {
		t.Fatalf("GetProjectCompletionReview by id = %+v err=%v", byID, err)
	}
	byRound, err := viewer.review.GetProjectCompletionReview(ctx,
		connect.NewRequest(&workspacev1.GetProjectCompletionReviewRequest{
			ProjectId: "prj_api_review",
			Round:     int32Ptr(1),
		}))
	if err != nil || byRound.Msg.GetReview().GetId() != review.GetId() {
		t.Fatalf("GetProjectCompletionReview by round = %+v err=%v", byRound, err)
	}
	_, err = viewer.review.GetProjectCompletionReview(ctx,
		connect.NewRequest(&workspacev1.GetProjectCompletionReviewRequest{
			ProjectId: "prj_api_review",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = viewer.review.GetProjectCompletionReview(ctx,
		connect.NewRequest(&workspacev1.GetProjectCompletionReviewRequest{
			ProjectId: "prj_api_review",
			Id:        strPtr("not-a-uuid"),
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.review.GetProjectCompletionReview(ctx,
		connect.NewRequest(&workspacev1.GetProjectCompletionReviewRequest{
			ProjectId: "prj_api_review",
			Round:     int32Ptr(1),
		}))
	requireCode(t, err, connect.CodeNotFound)

	// Reopen and reject with the next round.
	reopened, err := owner.review.ReopenProject(ctx,
		connect.NewRequest(&workspacev1.ReopenProjectRequest{
			ProjectId: "prj_api_review",
		}))
	if err != nil || reopened.Msg.GetProject().GetStatus() !=
		workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE ||
		reopened.Msg.GetProject().GetCompletedReviewId() != "" ||
		reopened.Msg.GetProject().GetCompletedAt() != nil {
		t.Fatalf("ReopenProject = %+v err=%v", reopened, err)
	}
	_, err = viewer.review.ReopenProject(ctx,
		connect.NewRequest(&workspacev1.ReopenProjectRequest{
			ProjectId: "prj_api_review",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	if _, err := owner.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "prj_api_review",
		})); err != nil {
		t.Fatalf("RequestProjectCompletion second round: %v", err)
	}
	_, err = member.review.RejectProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RejectProjectCompletionRequest{
			ProjectId: "prj_api_review",
			Comment:   " ",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	rejected, err := member.review.RejectProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RejectProjectCompletionRequest{
			ProjectId: "prj_api_review",
			Comment:   " Needs evidence ",
		}))
	if err != nil ||
		rejected.Msg.GetProject().GetStatus() != workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE ||
		rejected.Msg.GetReview().GetRound() != 2 ||
		rejected.Msg.GetReview().GetDecision() !=
			workspacev1.ProjectCompletionDecision_PROJECT_COMPLETION_DECISION_REJECTED ||
		rejected.Msg.GetReview().GetComment() != "Needs evidence" {
		t.Fatalf("RejectProjectCompletion = %+v err=%v", rejected, err)
	}

	// List ordering, filtering and pagination.
	list, err := viewer.review.ListProjectCompletionReviews(ctx,
		connect.NewRequest(&workspacev1.ListProjectCompletionReviewsRequest{
			ProjectId: "prj_api_review",
		}))
	if err != nil || list.Msg.GetTotal() != 2 || len(list.Msg.GetItems()) != 2 ||
		list.Msg.GetItems()[0].GetRound() != 2 ||
		list.Msg.GetItems()[1].GetRound() != 1 {
		t.Fatalf("ListProjectCompletionReviews = %+v err=%v", list, err)
	}
	acceptedDecision := workspacev1.ProjectCompletionDecision_PROJECT_COMPLETION_DECISION_ACCEPTED
	filtered, err := viewer.review.ListProjectCompletionReviews(ctx,
		connect.NewRequest(&workspacev1.ListProjectCompletionReviewsRequest{
			ProjectId: "prj_api_review",
			Decision:  &acceptedDecision,
			Limit:     1,
		}))
	if err != nil || filtered.Msg.GetTotal() != 1 ||
		filtered.Msg.GetItems()[0].GetRound() != 1 {
		t.Fatalf("filtered ListProjectCompletionReviews = %+v err=%v", filtered, err)
	}
	_, err = viewer.review.ListProjectCompletionReviews(ctx,
		connect.NewRequest(&workspacev1.ListProjectCompletionReviewsRequest{
			ProjectId: "prj_api_review",
			Decision:  new(workspacev1.ProjectCompletionDecision),
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = viewer.review.ListProjectCompletionReviews(ctx,
		connect.NewRequest(&workspacev1.ListProjectCompletionReviewsRequest{
			ProjectId: "prj_api_review",
			Limit:     101,
		}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Project-member viewer override blocks review writes even for active members.
	insertProjectOpsProject(t, "prj_api_review_override", &ws1, "owner", "public", "active", nil)
	insertProjectOpsProjectMember(t, "prj_api_review_override", "ws1", "member", "viewer")
	_, err = member.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "prj_api_review_override",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	execSQL(t, `UPDATE project_members SET role = 'admin' WHERE project_id = $1 AND user_id = $2`,
		"prj_api_review_override", "member")
	if _, err := member.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "prj_api_review_override",
		})); err != nil {
		t.Fatalf("project admin override request: %v", err)
	}

	// Personal scope works for its owner and is hidden from other users.
	personalRequest, err := personal.review.RequestProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
			ProjectId: "prj_api_review_personal",
		}))
	if err != nil || personalRequest.Msg.GetProject().GetStatus() !=
		workspacev1.ProjectStatus_PROJECT_STATUS_REVIEWING {
		t.Fatalf("personal RequestProjectCompletion = %+v err=%v", personalRequest, err)
	}
	personalAccepted, err := personal.review.AcceptProjectCompletion(ctx,
		connect.NewRequest(&workspacev1.AcceptProjectCompletionRequest{
			ProjectId: "prj_api_review_personal",
		}))
	if err != nil || personalAccepted.Msg.GetReview().GetWorkspaceId() != "" ||
		personalAccepted.Msg.GetReview().GetReviewerUserId() != "owner" {
		t.Fatalf("personal accept = %+v err=%v", personalAccepted, err)
	}
	_, err = owner.review.GetProjectCompletionReview(ctx,
		connect.NewRequest(&workspacev1.GetProjectCompletionReviewRequest{
			ProjectId: "prj_api_review_personal",
			Id:        strPtr(personalAccepted.Msg.GetReview().GetId()),
		}))
	requireCode(t, err, connect.CodeNotFound)
}
