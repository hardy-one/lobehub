package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type fakeThreadRepo struct {
	createdInput *store.CreateThreadInput
	updatedPatch *store.ThreadUpdate
	queryParams  *store.QueryThreadsParams
	deleteID     string
	calls        int
}

func (f *fakeThreadRepo) Create(_ context.Context, input store.CreateThreadInput) (*store.ThreadRecord, error) {
	f.calls++
	f.createdInput = &input
	return &store.ThreadRecord{ID: "thd_fake", Type: input.Type, TopicID: input.TopicID, Status: input.Status}, nil
}

func (f *fakeThreadRepo) FindByID(context.Context, string) (*store.ThreadRecord, error) {
	f.calls++
	return &store.ThreadRecord{ID: "thd_found"}, nil
}

func (f *fakeThreadRepo) Query(_ context.Context, params store.QueryThreadsParams) (store.QueryThreadsResult, error) {
	f.calls++
	f.queryParams = &params
	return store.QueryThreadsResult{Total: 1}, nil
}

func (f *fakeThreadRepo) Update(_ context.Context, _ string, patch store.ThreadUpdate) (*store.ThreadRecord, error) {
	f.calls++
	f.updatedPatch = &patch
	return &store.ThreadRecord{ID: "thd_fake"}, nil
}

func (f *fakeThreadRepo) Delete(_ context.Context, id string) (int64, error) {
	f.calls++
	f.deleteID = id
	return 1, nil
}

func (f *fakeThreadRepo) DeleteAll(context.Context) (int64, error) {
	f.calls++
	return 2, nil
}

func TestThreadServiceCreateValidationAndDefaults(t *testing.T) {
	repo := &fakeThreadRepo{}
	service := app.NewThreadService(repo)
	ctx := context.Background()

	rec, err := service.Create(ctx, store.CreateThreadInput{
		Type: "continuation", TopicID: "tpc_a",
	})
	if err != nil || rec == nil || rec.ID != "thd_fake" {
		t.Fatalf("Create = %#v, %v", rec, err)
	}
	if repo.createdInput == nil || repo.createdInput.Status == nil ||
		*repo.createdInput.Status != "active" {
		t.Fatalf("default status not applied: %#v", repo.createdInput)
	}

	explicit := "completed"
	if _, err := service.Create(ctx, store.CreateThreadInput{
		Type: "standalone", TopicID: "tpc_a", Status: &explicit,
	}); err != nil {
		t.Fatalf("Create explicit status: %v", err)
	}
	if repo.createdInput.Status == nil || *repo.createdInput.Status != "completed" {
		t.Fatalf("explicit status = %#v", repo.createdInput.Status)
	}

	before := repo.calls
	for _, tc := range []struct {
		name  string
		input store.CreateThreadInput
	}{
		{"invalid type", store.CreateThreadInput{Type: "bogus", TopicID: "tpc_a"}},
		{"missing type", store.CreateThreadInput{TopicID: "tpc_a"}},
		{"missing topic", store.CreateThreadInput{Type: "continuation"}},
		{"blank topic", store.CreateThreadInput{Type: "continuation", TopicID: "   "}},
		{"invalid status", store.CreateThreadInput{Type: "continuation", TopicID: "tpc_a", Status: ptr("bogus")}},
	} {
		if _, err := service.Create(ctx, tc.input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s = %v, want ErrInvalidInput", tc.name, err)
		}
	}
	if repo.calls != before {
		t.Fatalf("repo called for invalid create inputs: %d vs %d", repo.calls, before)
	}
}

func TestThreadServicePassThroughAndValidation(t *testing.T) {
	repo := &fakeThreadRepo{}
	service := app.NewThreadService(repo)
	ctx := context.Background()

	if rec, err := service.FindByID(ctx, "thd_found"); err != nil || rec == nil || rec.ID != "thd_found" {
		t.Fatalf("FindByID = %#v, %v", rec, err)
	}
	if result, err := service.Query(ctx, store.QueryThreadsParams{
		Types: []string{"continuation"}, Statuses: []string{"active"}, Current: 1, PageSize: 10,
	}); err != nil || result.Total != 1 || repo.queryParams == nil ||
		repo.queryParams.Current != 1 || repo.queryParams.PageSize != 10 {
		t.Fatalf("Query = %#v, %#v, %v", result, repo.queryParams, err)
	}
	before := repo.calls
	if _, err := service.Query(ctx, store.QueryThreadsParams{Types: []string{"bogus"}}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Query invalid type = %v", err)
	}
	if _, err := service.Query(ctx, store.QueryThreadsParams{Statuses: []string{"bogus"}}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Query invalid status = %v", err)
	}
	if repo.calls != before {
		t.Fatalf("repo called for invalid query")
	}

	if rec, err := service.Update(ctx, "thd_fake", store.ThreadUpdate{}); err != nil || rec == nil {
		t.Fatalf("Update empty = %#v, %v", rec, err)
	}
	if rec, err := service.Update(ctx, "thd_fake", store.ThreadUpdate{
		Type:   store.SetOptional(ptr("eval")),
		Status: store.SetOptional(ptr("failed")),
	}); err != nil || rec == nil || repo.updatedPatch == nil ||
		repo.updatedPatch.Type.Value == nil || *repo.updatedPatch.Type.Value != "eval" {
		t.Fatalf("Update valid = %#v, %#v, %v", rec, repo.updatedPatch, err)
	}
	if _, err := service.Update(ctx, "thd_fake", store.ThreadUpdate{
		Type: store.SetOptional(ptr("bogus")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Update invalid type = %v", err)
	}
	if _, err := service.Update(ctx, "thd_fake", store.ThreadUpdate{
		Type: store.SetOptional[*string](nil),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Update clear type = %v", err)
	}
	if _, err := service.Update(ctx, "thd_fake", store.ThreadUpdate{
		Status: store.SetOptional(ptr("bogus")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Update invalid status = %v", err)
	}
	if _, err := service.Update(ctx, "thd_fake", store.ThreadUpdate{
		Status: store.ClearOptional[*string](),
	}); err != nil {
		t.Fatalf("Update clear status = %v", err)
	}

	if deleted, err := service.Delete(ctx, "thd_target"); err != nil || deleted != 1 || repo.deleteID != "thd_target" {
		t.Fatalf("Delete = %d, %q, %v", deleted, repo.deleteID, err)
	}
	if deleted, err := service.DeleteAll(ctx); err != nil || deleted != 2 {
		t.Fatalf("DeleteAll = %d, %v", deleted, err)
	}

	// Nil repository / nil receiver fails closed before any port call.
	nilService := app.NewThreadService(nil)
	for name, run := range map[string]func() error{
		"Create": func() error {
			_, err := nilService.Create(ctx, store.CreateThreadInput{Type: "continuation", TopicID: "tpc_a"})
			return err
		},
		"FindByID": func() error { _, err := nilService.FindByID(ctx, "thd_x"); return err },
		"Query": func() error {
			_, err := nilService.Query(ctx, store.QueryThreadsParams{})
			return err
		},
		"Update": func() error {
			_, err := nilService.Update(ctx, "thd_x", store.ThreadUpdate{})
			return err
		},
		"Delete":    func() error { _, err := nilService.Delete(ctx, "thd_x"); return err },
		"DeleteAll": func() error { _, err := nilService.DeleteAll(ctx); return err },
	} {
		if err := run(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil port %s = %v, want ErrNilDB", name, err)
		}
	}
}
