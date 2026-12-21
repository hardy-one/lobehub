package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type fakeTopicShareRepo struct {
	enableVisibility *string
	updateVisibility *string
	enableCalls      int
	updateCalls      int
	incrementCalls   int
	deleteCalls      int
	accessRecord     *store.TopicShareAccessRecord
	shareRecord      *store.TopicShareRecord
	err              error
}

func (f *fakeTopicShareRepo) Enable(_ context.Context, topicID string, visibility *string) (*store.TopicShareRecord, error) {
	f.enableCalls++
	f.enableVisibility = visibility
	if f.err != nil {
		return nil, f.err
	}
	return &store.TopicShareRecord{ID: "share_x", TopicID: topicID, Visibility: *visibility}, nil
}

func (f *fakeTopicShareRepo) GetByTopicID(context.Context, string) (*store.TopicShareRecord, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.shareRecord, nil
}

func (f *fakeTopicShareRepo) UpdateVisibility(_ context.Context, topicID string, visibility *string) (*store.TopicShareRecord, error) {
	f.updateCalls++
	f.updateVisibility = visibility
	if f.err != nil {
		return nil, f.err
	}
	return &store.TopicShareRecord{ID: "share_x", TopicID: topicID, Visibility: *visibility}, nil
}

func (f *fakeTopicShareRepo) DeleteByTopicID(context.Context, string) (int64, error) {
	f.deleteCalls++
	if f.err != nil {
		return 0, f.err
	}
	return 1, nil
}

func (f *fakeTopicShareRepo) FindByShareID(context.Context, string) (*store.TopicShareAccessRecord, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.accessRecord, nil
}

func (f *fakeTopicShareRepo) IncrementPageView(context.Context, string) (*store.TopicShareRecord, error) {
	f.incrementCalls++
	if f.err != nil {
		return nil, f.err
	}
	return &store.TopicShareRecord{ID: "share_x", PageViewCount: 1}, nil
}

func TestTopicShareServiceEnableAndVisibilityValidation(t *testing.T) {
	repo := &fakeTopicShareRepo{}
	service := app.NewTopicShareService(repo)
	ctx := context.Background()

	rec, err := service.Enable(ctx, "tpc_a", nil)
	if err != nil || rec == nil || rec.ID != "share_x" {
		t.Fatalf("Enable = %#v, %v", rec, err)
	}
	if repo.enableVisibility == nil || *repo.enableVisibility != "private" {
		t.Fatalf("default visibility = %v, want private", repo.enableVisibility)
	}
	if _, err := service.Enable(ctx, "tpc_a", ptr("link")); err != nil {
		t.Fatalf("Enable link: %v", err)
	}
	if repo.enableVisibility == nil || *repo.enableVisibility != "link" {
		t.Fatalf("link visibility = %v", repo.enableVisibility)
	}
	before := repo.enableCalls
	for _, tc := range []struct {
		name       string
		topicID    string
		visibility *string
	}{
		{"blank topic", "  ", nil},
		{"invalid visibility", "tpc_a", ptr("public")},
	} {
		if _, err := service.Enable(ctx, tc.topicID, tc.visibility); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s = %v, want ErrInvalidInput", tc.name, err)
		}
	}
	if repo.enableCalls != before {
		t.Fatalf("repo called for invalid Enable")
	}

	if _, err := service.UpdateVisibility(ctx, "tpc_a", ptr("private")); err != nil {
		t.Fatalf("UpdateVisibility: %v", err)
	}
	if repo.updateVisibility == nil || *repo.updateVisibility != "private" {
		t.Fatalf("update visibility = %v", repo.updateVisibility)
	}
	before = repo.updateCalls
	for _, tc := range []struct {
		name       string
		topicID    string
		visibility *string
	}{
		{"blank topic", "", ptr("link")},
		{"nil visibility", "tpc_a", nil},
		{"invalid visibility", "tpc_a", ptr("public")},
	} {
		if _, err := service.UpdateVisibility(ctx, tc.topicID, tc.visibility); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s = %v, want ErrInvalidInput", tc.name, err)
		}
	}
	if repo.updateCalls != before {
		t.Fatalf("repo called for invalid UpdateVisibility")
	}

	if _, err := service.GetByTopicID(ctx, "tpc_a"); err != nil {
		t.Fatalf("GetByTopicID: %v", err)
	}
	if deleted, err := service.DeleteByTopicID(ctx, "tpc_a"); err != nil || deleted != 1 {
		t.Fatalf("DeleteByTopicID = %d, %v", deleted, err)
	}
}

func TestTopicShareServiceAccessAndRecordView(t *testing.T) {
	ctx := context.Background()
	repo := &fakeTopicShareRepo{}
	service := app.NewTopicShareService(repo)

	// Missing share resolves to (nil, nil).
	if rec, err := service.ResolveAccess(ctx, "missing", "bob"); err != nil || rec != nil {
		t.Fatalf("ResolveAccess missing = %#v, %v", rec, err)
	}

	// Private share: owner allowed, others denied.
	repo.accessRecord = &store.TopicShareAccessRecord{
		ShareID: "share_private", OwnerID: "alice", Visibility: "private",
	}
	if rec, err := service.ResolveAccess(ctx, "share_private", "alice"); err != nil ||
		rec == nil || rec.ShareID != "share_private" {
		t.Fatalf("owner ResolveAccess = %#v, %v", rec, err)
	}
	if _, err := service.ResolveAccess(ctx, "share_private", "bob"); !errors.Is(err, app.ErrTopicShareForbidden) {
		t.Fatalf("non-owner private ResolveAccess = %v", err)
	}
	if _, err := service.ResolveAccess(ctx, "share_private", ""); !errors.Is(err, app.ErrTopicShareForbidden) {
		t.Fatalf("anonymous private ResolveAccess = %v", err)
	}
	if rec, err := service.RecordView(ctx, "share_private", "bob"); !errors.Is(err, app.ErrTopicShareForbidden) || rec != nil {
		t.Fatalf("non-owner private RecordView = %#v, %v", rec, err)
	}
	if repo.incrementCalls != 0 {
		t.Fatalf("increment called for forbidden view: %d", repo.incrementCalls)
	}

	// Link share: anyone, including anonymous callers, can resolve and view.
	repo.accessRecord = &store.TopicShareAccessRecord{
		ShareID: "share_link", OwnerID: "alice", Visibility: "link",
	}
	if rec, err := service.ResolveAccess(ctx, "share_link", "bob"); err != nil || rec == nil {
		t.Fatalf("link ResolveAccess = %#v, %v", rec, err)
	}
	if rec, err := service.ResolveAccess(ctx, "share_link", ""); err != nil || rec == nil {
		t.Fatalf("anonymous link ResolveAccess = %#v, %v", rec, err)
	}
	viewed, err := service.RecordView(ctx, "share_link", "bob")
	if err != nil || viewed == nil || viewed.PageViewCount != 1 || repo.incrementCalls != 1 {
		t.Fatalf("link RecordView = %#v, calls %d, %v", viewed, repo.incrementCalls, err)
	}

	// Missing share on RecordView returns nil without incrementing.
	repo.accessRecord = nil
	if rec, err := service.RecordView(ctx, "share_missing", "bob"); err != nil || rec != nil {
		t.Fatalf("missing RecordView = %#v, %v", rec, err)
	}
	if repo.incrementCalls != 1 {
		t.Fatalf("increment called for missing share")
	}

	// Repository errors propagate.
	boom := errors.New("boom")
	repo.err = boom
	if _, err := service.ResolveAccess(ctx, "share_link", "bob"); !errors.Is(err, boom) {
		t.Fatalf("ResolveAccess repo error = %v", err)
	}
	repo.err = nil
	// A repository error on RecordView also propagates without leaking details.
	serviceFail := app.NewTopicShareService(&fakeTopicShareRepo{
		accessRecord: &store.TopicShareAccessRecord{ShareID: "share_link", Visibility: "link"},
		err:          boom,
	})
	if _, err := serviceFail.RecordView(ctx, "share_link", "bob"); !errors.Is(err, boom) {
		t.Fatalf("RecordView repo error = %v", err)
	}

	// Nil port fails closed.
	nilService := app.NewTopicShareService(nil)
	nilOps := map[string]func() error{
		"Enable": func() error { _, err := nilService.Enable(ctx, "tpc_a", nil); return err },
		"GetByTopicID": func() error {
			_, err := nilService.GetByTopicID(ctx, "tpc_a")
			return err
		},
		"UpdateVisibility": func() error {
			_, err := nilService.UpdateVisibility(ctx, "tpc_a", ptr("link"))
			return err
		},
		"DeleteByTopicID": func() error { _, err := nilService.DeleteByTopicID(ctx, "tpc_a"); return err },
		"ResolveAccess":   func() error { _, err := nilService.ResolveAccess(ctx, "share_x", "alice"); return err },
		"RecordView":      func() error { _, err := nilService.RecordView(ctx, "share_x", "alice"); return err },
	}
	for name, run := range nilOps {
		if err := run(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil port %s = %v, want ErrNilDB", name, err)
		}
	}
}
