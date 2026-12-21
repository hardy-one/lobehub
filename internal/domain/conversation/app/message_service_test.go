package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type fakeMessageRepo struct {
	store.MessageStore
	created      []store.CreateMessageInput
	called       bool
	queryResult  store.QueryMessagesResult
	queryParams  store.QueryMessagesParams
	updateCalled bool
}

func (f *fakeMessageRepo) Create(_ context.Context, input store.CreateMessageInput) (*store.MessageRecord, error) {
	f.called = true
	f.created = append(f.created, input)
	return &store.MessageRecord{ID: "msg_fake", Role: input.Role}, nil
}

func (f *fakeMessageRepo) BatchCreate(_ context.Context, inputs []store.CreateMessageInput) ([]*store.MessageRecord, error) {
	f.called = true
	f.created = append(f.created, inputs...)
	return []*store.MessageRecord{}, nil
}

func (f *fakeMessageRepo) FindByID(context.Context, string) (*store.MessageRecord, error) {
	return nil, nil
}

func (f *fakeMessageRepo) FindByIDs(context.Context, []string) ([]*store.MessageRecord, error) {
	return nil, nil
}

func (f *fakeMessageRepo) FindByClientID(context.Context, string) (*store.MessageRecord, error) {
	return nil, nil
}

func (f *fakeMessageRepo) Query(_ context.Context, params store.QueryMessagesParams) (store.QueryMessagesResult, error) {
	f.queryParams = params
	return f.queryResult, nil
}

func (f *fakeMessageRepo) QueryBySessionID(context.Context, *string) ([]*store.MessageRecord, error) {
	return nil, nil
}

func (f *fakeMessageRepo) QueryTopicMessageTree(context.Context, string, *string) ([]store.MessageTreeNode, error) {
	return nil, nil
}

func (f *fakeMessageRepo) Children(context.Context, string) ([]*store.MessageRecord, error) {
	return nil, nil
}

func (f *fakeMessageRepo) IsDescendantOf(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func (f *fakeMessageRepo) Update(context.Context, string, store.MessageUpdate) (*store.MessageRecord, error) {
	f.updateCalled = true
	return &store.MessageRecord{ID: "msg_fake"}, nil
}

func (f *fakeMessageRepo) UpdateMetadata(context.Context, string, map[string]any) (*store.MessageRecord, error) {
	return nil, nil
}

func (f *fakeMessageRepo) Delete(context.Context, string) (int64, error) { return 0, nil }

func (f *fakeMessageRepo) DeleteMany(context.Context, []string) (int64, error) { return 0, nil }

func (f *fakeMessageRepo) DeleteAll(context.Context) (int64, error) { return 0, nil }

func (f *fakeMessageRepo) SoftDelete(context.Context, []string, store.MessageSoftDeleteOptions) ([]*store.SoftDeletedMessage, error) {
	return nil, nil
}

func (f *fakeMessageRepo) Restore(context.Context, []store.RestoreMessageEntry) ([]*store.MessageRecord, error) {
	return nil, nil
}

func (f *fakeMessageRepo) FindTrashedByIDs(context.Context, []string) ([]*store.MessageRecord, error) {
	return nil, nil
}

func (f *fakeMessageRepo) Purge(context.Context, []string) ([]string, error) { return nil, nil }

func TestMessageServiceCreateNormalizesBeforePort(t *testing.T) {
	repo := &fakeMessageRepo{}
	service := app.NewMessageService(repo)
	content := "a" + string(rune(0)) + "b"
	rec, err := service.Create(context.Background(), store.CreateMessageInput{
		Role:      "user",
		Content:   &content,
		GroupID:   ptr("grp_1"),
		SessionID: ptr("ses_1"),
		Metadata:  map[string]any{"keep": "yes", "usage": map[string]any{"legacy": 1.0}},
	})
	if err != nil || rec == nil || rec.ID != "msg_fake" {
		t.Fatalf("Create = %#v, %v", rec, err)
	}
	if !repo.called || len(repo.created) != 1 {
		t.Fatalf("repo not called: %#v", repo.created)
	}
	input := repo.created[0]
	if input.Content == nil || *input.Content != "ab" {
		t.Fatalf("content = %v, want ab", input.Content)
	}
	if input.SessionID != nil || input.GroupID == nil || *input.GroupID != "grp_1" {
		t.Fatalf("group/session = %v/%v", input.GroupID, input.SessionID)
	}
	if input.Metadata["keep"] != "yes" {
		t.Fatalf("metadata = %#v", input.Metadata)
	}
	if _, exists := input.Metadata["usage"]; exists {
		t.Fatalf("metadata still carries usage: %#v", input.Metadata)
	}
	if input.Usage["legacy"] != 1.0 {
		t.Fatalf("usage = %#v", input.Usage)
	}
}

func TestMessageServiceValidationAndNilPort(t *testing.T) {
	if _, err := app.NewMessageService(nil).Create(context.Background(), store.CreateMessageInput{Role: "user"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil repo Create err = %v", err)
	}
	repo := &fakeMessageRepo{}
	service := app.NewMessageService(repo)
	if _, err := service.Create(context.Background(), store.CreateMessageInput{Role: "bogus"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid role Create err = %v", err)
	}
	if repo.called {
		t.Fatal("repo called for invalid role")
	}
	if _, err := service.Update(context.Background(), "msg_1", store.MessageUpdate{
		Role: store.SetOptional(ptr("bogus")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid role Update err = %v", err)
	}
	if repo.updateCalled {
		t.Fatal("repo called for invalid role update")
	}
	if _, err := service.Update(context.Background(), "msg_1", store.MessageUpdate{Role: store.ClearOptional[*string]()}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("cleared role Update err = %v", err)
	}
	result, err := service.Query(context.Background(), store.QueryMessagesParams{TopicID: ptr("tpc_1")})
	if err != nil || repo.queryParams.TopicID == nil || *repo.queryParams.TopicID != "tpc_1" || len(result.Items) != 0 {
		t.Fatalf("Query delegation = %#v, %#v, %v", result, repo.queryParams, err)
	}
}

func ptr(value string) *string { return &value }
