package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestProjectOpsStoresNilDBAndCanceledContext(t *testing.T) {
	opts := store.ProjectOpsStoreOptions{UserID: "owner", Clock: fixedClock(projectTime(0))}
	nilReview := store.NewProjectCompletionReviewStore(nil, opts)
	nilSite := store.NewProjectSiteStore(nil, opts)
	nilAgent := store.NewProjectAgentStore(nil, opts)
	nilChatGroup := store.NewProjectChatGroupStore(nil, opts)

	if _, err := nilReview.RequestCompletion(context.Background(), "prj_x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil review store err = %v", err)
	}
	if _, _, err := nilSite.List(context.Background(), "prj_x", store.ListProjectSitesParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil site store err = %v", err)
	}
	if _, _, err := nilAgent.List(context.Background(), "prj_x", store.ListProjectAgentsParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil agent store err = %v", err)
	}
	if _, _, err := nilChatGroup.List(context.Background(), "prj_x", store.ListProjectChatGroupsParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil chat group store err = %v", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	ctxOpts := store.ProjectOpsStoreOptions{}
	if _, _, err := store.NewProjectCompletionReviewStore(testDB, ctxOpts).List(
		canceled, "prj_x", store.ListProjectCompletionReviewsParams{},
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled review list err = %v", err)
	}
	if _, _, err := store.NewProjectSiteStore(testDB, ctxOpts).List(
		canceled, "prj_x", store.ListProjectSitesParams{},
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled site list err = %v", err)
	}
	if _, _, err := store.NewProjectAgentStore(testDB, ctxOpts).List(
		canceled, "prj_x", store.ListProjectAgentsParams{},
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled agent list err = %v", err)
	}
	if _, _, err := store.NewProjectChatGroupStore(testDB, ctxOpts).List(
		canceled, "prj_x", store.ListProjectChatGroupsParams{},
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled chat group list err = %v", err)
	}
}
