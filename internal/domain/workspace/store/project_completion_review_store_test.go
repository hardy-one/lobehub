package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestProjectCompletionReviewStoreLifecycleFilteringAndIsolation(t *testing.T) {
	resetWorkspaceTables(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "outsider"} {
		mustInsertUser(t, id)
	}
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	seedMember(t, "ws1", "admin", "admin", at)
	seedMember(t, "ws1", "member", "member", at)
	seedMember(t, "ws1", "viewer", "viewer", at)
	seedProjectWorkspace(t, "ws2", "outsider", at)
	ws1, ws2 := "ws1", "ws2"
	clock := &mutableProjectClock{now: at}
	ctx := context.Background()

	seedProjectOpsProject(t, "prj_ops_active", &ws1, "owner", "public", "active", nil)
	seedProjectOpsProject(t, "prj_ops_backlog", &ws1, "owner", "public", "backlog", nil)
	seedProjectOpsProject(t, "prj_ops_private", &ws1, "owner", "private", "active", nil)
	seedProjectOpsProject(t, "prj_ops_personal", nil, "owner", "public", "active", nil)

	ownerReviews := reviewStoreForTest("owner", ws1, clock.Now)
	memberReviews := reviewStoreForTest("member", ws1, clock.Now)
	viewerReviews := reviewStoreForTest("viewer", ws1, clock.Now)
	adminReviews := reviewStoreForTest("admin", ws1, clock.Now)
	outsiderReviews := reviewStoreForTest("outsider", ws2, clock.Now)
	personalReviews := reviewStoreForTest("owner", "", clock.Now)

	// Request completion state guards and role gates.
	if _, err := ownerReviews.RequestCompletion(ctx, "prj_ops_backlog"); !errors.Is(
		err, store.ErrProjectCompletionNotRequestable,
	) {
		t.Fatalf("request backlog err = %v", err)
	}
	if _, err := viewerReviews.RequestCompletion(ctx, "prj_ops_active"); !errors.Is(
		err, store.ErrPermissionDenied,
	) {
		t.Fatalf("viewer request err = %v", err)
	}
	reviewing, err := adminReviews.RequestCompletion(ctx, "prj_ops_active")
	if err != nil || reviewing.Status != "reviewing" {
		t.Fatalf("request completion = %+v err=%v", reviewing, err)
	}
	// Reviewing projects cannot be requested again.
	if _, err := ownerReviews.RequestCompletion(ctx, "prj_ops_active"); !errors.Is(
		err, store.ErrProjectCompletionNotRequestable,
	) {
		t.Fatalf("double request err = %v", err)
	}
	// Requesting completion on a private project of another member is hidden.
	if _, err := adminReviews.RequestCompletion(ctx, "prj_ops_private"); !errors.Is(
		err, store.ErrProjectNotFound,
	) {
		t.Fatalf("admin private request err = %v", err)
	}

	// Decision requires reviewing; viewer can read but not write.
	clock.Advance(time.Minute)
	accepted, err := memberReviews.Accept(ctx, "prj_ops_active", strPtrProject(" Approved "))
	if err != nil || accepted == nil || accepted.Project == nil || accepted.Review == nil {
		t.Fatalf("accept completion = %+v err=%v", accepted, err)
	}
	if accepted.Project.Status != "completed" ||
		accepted.Project.CompletedReviewID == nil ||
		*accepted.Project.CompletedReviewID != accepted.Review.ID ||
		accepted.Project.CompletedAt == nil ||
		!accepted.Project.CompletedAt.Equal(clock.Now()) ||
		accepted.Review.Round != 1 ||
		accepted.Review.Decision != "accepted" ||
		accepted.Review.ReviewerUserID == nil || *accepted.Review.ReviewerUserID != "member" ||
		accepted.Review.WorkspaceID == nil || *accepted.Review.WorkspaceID != ws1 ||
		accepted.Review.Comment == nil || *accepted.Review.Comment != "Approved" ||
		len(accepted.Review.ID) != 36 {
		t.Fatalf("accepted review result = %+v project=%+v", accepted.Review, accepted.Project)
	}
	if _, err := memberReviews.Accept(ctx, "prj_ops_active", nil); !errors.Is(
		err, store.ErrProjectCompletionState,
	) {
		t.Fatalf("accept non-reviewing err = %v", err)
	}

	// Get by id/round and visibility isolation.
	byID, err := viewerReviews.Get(ctx, "prj_ops_active", accepted.Review.ID, nil)
	if err != nil || byID.ID != accepted.Review.ID {
		t.Fatalf("get review by id = %+v err=%v", byID, err)
	}
	roundOne := int32(1)
	byRound, err := memberReviews.Get(ctx, "prj_ops_active", "", &roundOne)
	if err != nil || byRound.ID != accepted.Review.ID {
		t.Fatalf("get review by round = %+v err=%v", byRound, err)
	}
	if _, err := ownerReviews.Get(ctx, "prj_ops_active", "", nil); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("get without selector err = %v", err)
	}
	if _, err := ownerReviews.Get(ctx, "prj_ops_active", "missing", nil); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("get invalid id err = %v", err)
	}
	if _, err := outsiderReviews.Get(ctx, "prj_ops_active", accepted.Review.ID, nil); !errors.Is(
		err, store.ErrProjectNotFound,
	) {
		t.Fatalf("outsider get err = %v", err)
	}
	if _, err := viewerReviews.Get(ctx, "prj_ops_active", "", int32PtrProject(2)); !errors.Is(
		err, store.ErrProjectCompletionReviewNotFound,
	) {
		t.Fatalf("missing round err = %v", err)
	}
	if _, err := ownerReviews.Get(ctx, "prj_ops_active", "", int32PtrProject(0)); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("non-positive round err = %v", err)
	}

	// Reopen returns to active and clears completion stamps.
	clock.Advance(time.Minute)
	reopened, err := ownerReviews.Reopen(ctx, "prj_ops_active")
	if err != nil || reopened.Status != "active" ||
		reopened.CompletedReviewID != nil || reopened.CompletedAt != nil {
		t.Fatalf("reopen project = %+v err=%v", reopened, err)
	}
	if _, err := ownerReviews.Reopen(ctx, "prj_ops_active"); !errors.Is(
		err, store.ErrProjectCompletionNotReopenable,
	) {
		t.Fatalf("reopen active err = %v", err)
	}

	// Reject requires a comment and allocates the next round.
	if _, err := ownerReviews.RequestCompletion(ctx, "prj_ops_active"); err != nil {
		t.Fatalf("second request completion: %v", err)
	}
	if _, err := memberReviews.Reject(ctx, "prj_ops_active", "   "); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("reject blank comment err = %v", err)
	}
	clock.Advance(time.Minute)
	rejected, err := memberReviews.Reject(ctx, "prj_ops_active", " Needs evidence ")
	if err != nil || rejected == nil || rejected.Review == nil || rejected.Project == nil {
		t.Fatalf("reject completion = %+v err=%v", rejected, err)
	}
	if rejected.Project.Status != "active" ||
		rejected.Project.CompletedReviewID != nil ||
		rejected.Project.CompletedAt != nil ||
		rejected.Review.Round != 2 ||
		rejected.Review.Decision != "rejected" ||
		rejected.Review.Comment == nil || *rejected.Review.Comment != "Needs evidence" {
		t.Fatalf("rejected result = %+v project=%+v", rejected.Review, rejected.Project)
	}

	// List newest round first, with filters, totals and pagination.
	all, total, err := viewerReviews.List(ctx, "prj_ops_active",
		store.ListProjectCompletionReviewsParams{})
	if err != nil || total != 2 || len(all) != 2 ||
		all[0].Round != 2 || all[1].Round != 1 || all[0].Decision != "rejected" {
		t.Fatalf("list reviews = %+v total=%d err=%v", all, total, err)
	}
	decision := "accepted"
	filtered, filteredTotal, err := viewerReviews.List(ctx, "prj_ops_active",
		store.ListProjectCompletionReviewsParams{Decision: &decision})
	if err != nil || filteredTotal != 1 || len(filtered) != 1 || filtered[0].Round != 1 {
		t.Fatalf("filtered reviews = %+v total=%d err=%v", filtered, filteredTotal, err)
	}
	reviewer := "member"
	byReviewer, reviewerTotal, err := viewerReviews.List(ctx, "prj_ops_active",
		store.ListProjectCompletionReviewsParams{ReviewerUserID: &reviewer})
	if err != nil || reviewerTotal != 2 || len(byReviewer) != 2 {
		t.Fatalf("reviewer reviews = %+v total=%d err=%v", byReviewer, reviewerTotal, err)
	}
	page, pageTotal, err := viewerReviews.List(ctx, "prj_ops_active",
		store.ListProjectCompletionReviewsParams{Limit: 1, Offset: 1})
	if err != nil || pageTotal != 2 || len(page) != 1 || page[0].Round != 1 {
		t.Fatalf("paged reviews = %+v total=%d err=%v", page, pageTotal, err)
	}
	badDecision := "approved"
	if _, _, err := viewerReviews.List(ctx, "prj_ops_active",
		store.ListProjectCompletionReviewsParams{Decision: &badDecision}); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("invalid decision filter err = %v", err)
	}
	if _, _, err := viewerReviews.List(ctx, "prj_ops_active",
		store.ListProjectCompletionReviewsParams{Limit: 101}); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("invalid page limit err = %v", err)
	}
	if _, _, err := outsiderReviews.List(ctx, "prj_ops_active",
		store.ListProjectCompletionReviewsParams{}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("outsider list err = %v", err)
	}

	// Project-member overrides win over the workspace role.
	seedProjectOpsProject(t, "prj_ops_override", &ws1, "owner", "public", "active", nil)
	seedProjectOpsProjectMember(t, "prj_ops_override", ws1, "member", "viewer")
	if _, err := memberReviews.RequestCompletion(ctx, "prj_ops_override"); !errors.Is(
		err, store.ErrPermissionDenied,
	) {
		t.Fatalf("project viewer override err = %v", err)
	}
	mustExecProjectSQL(t, `
		UPDATE project_members SET role = 'admin'
		WHERE project_id = $1 AND user_id = $2`, "prj_ops_override", "member")
	if _, err := memberReviews.RequestCompletion(ctx, "prj_ops_override"); err != nil {
		t.Fatalf("project admin override request: %v", err)
	}

	// Archived completed projects reopen; review-less archived projects do not.
	completedAt := clock.Now()
	completedReviewID := accepted.Review.ID
	updateProjectOpsStatus(t, "prj_ops_override", "archived", &completedReviewID, &completedAt)
	if reopened, err := ownerReviews.Reopen(ctx, "prj_ops_override"); err != nil ||
		reopened.Status != "active" || reopened.CompletedReviewID != nil {
		t.Fatalf("reopen archived completed = %+v err=%v", reopened, err)
	}
	updateProjectOpsStatus(t, "prj_ops_backlog", "archived", nil, nil)
	if _, err := ownerReviews.Reopen(ctx, "prj_ops_backlog"); !errors.Is(
		err, store.ErrProjectCompletionNotReopenable,
	) {
		t.Fatalf("reopen without review err = %v", err)
	}

	// Personal scope isolation.
	if _, err := personalReviews.RequestCompletion(ctx, "prj_ops_personal"); err != nil {
		t.Fatalf("personal request completion: %v", err)
	}
	personalResult, err := personalReviews.Accept(ctx, "prj_ops_personal", nil)
	if err != nil || personalResult.Review.Round != 1 ||
		personalResult.Review.WorkspaceID != nil ||
		personalResult.Review.ReviewerUserID == nil ||
		*personalResult.Review.ReviewerUserID != "owner" ||
		personalResult.Project.Status != "completed" {
		t.Fatalf("personal accept = %+v err=%v", personalResult, err)
	}
	if _, err := reviewStoreForTest("outsider", "", clock.Now).Get(
		ctx, "prj_ops_personal", personalResult.Review.ID, nil,
	); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("personal outsider get err = %v", err)
	}

	// Project deletion cascades completion reviews.
	if got := countRows(t, "project_completion_reviews", "project_id = $1", "prj_ops_active"); got != 2 {
		t.Fatalf("reviews before cascade = %d, want 2", got)
	}
	mustExecProjectSQL(t, `DELETE FROM projects WHERE id = $1`, "prj_ops_active")
	if got := countRows(t, "project_completion_reviews", "project_id = $1", "prj_ops_active"); got != 0 {
		t.Fatalf("reviews after cascade = %d, want 0", got)
	}
}
