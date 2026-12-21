package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type fakeTopicCommentRepo struct {
	createInput   store.CreateTopicCommentInput
	createResult  store.CreateTopicCommentResult
	updateID      string
	updatePatch   store.UpdateTopicCommentInput
	updateResult  *store.UpdateTopicCommentResult
	findID        string
	findOptions   store.TopicCommentReadOptions
	findResult    *store.TopicCommentRecord
	deleteID      string
	deleteMode    string
	moderateID    string
	moderateRow   *store.TopicCommentRecord
	restoreAny    bool
	threadsParams store.ListTopicCommentThreadsParams
	repliesParams store.ListTopicCommentRepliesParams
	summaryTopic  string
	summary       store.TopicCommentSummary
	calls         int
	err           error
}

func (f *fakeTopicCommentRepo) Create(_ context.Context, input store.CreateTopicCommentInput) (store.CreateTopicCommentResult, error) {
	f.calls++
	f.createInput = input
	if f.err != nil {
		return store.CreateTopicCommentResult{}, f.err
	}
	return f.createResult, nil
}

func (f *fakeTopicCommentRepo) FindByID(_ context.Context, id string, opts store.TopicCommentReadOptions) (*store.TopicCommentRecord, error) {
	f.calls++
	f.findID = id
	f.findOptions = opts
	if f.err != nil {
		return nil, f.err
	}
	return f.findResult, nil
}

func (f *fakeTopicCommentRepo) Update(_ context.Context, id string, patch store.UpdateTopicCommentInput) (*store.UpdateTopicCommentResult, error) {
	f.calls++
	f.updateID = id
	f.updatePatch = patch
	if f.err != nil {
		return nil, f.err
	}
	return f.updateResult, nil
}

func (f *fakeTopicCommentRepo) Delete(_ context.Context, id string) (string, error) {
	f.calls++
	f.deleteID = id
	if f.err != nil {
		return "", f.err
	}
	return f.deleteMode, nil
}

func (f *fakeTopicCommentRepo) ModerateRemove(_ context.Context, id string) (*store.TopicCommentRecord, error) {
	f.calls++
	f.moderateID = id
	if f.err != nil {
		return nil, f.err
	}
	return f.moderateRow, nil
}

func (f *fakeTopicCommentRepo) RestoreModeratedWithOverride(
	_ context.Context,
	id string,
	allowAnyModerator bool,
) (*store.TopicCommentRecord, error) {
	f.calls++
	f.findID = id
	f.restoreAny = allowAnyModerator
	if f.err != nil {
		return nil, f.err
	}
	return f.findResult, nil
}

func (f *fakeTopicCommentRepo) ListThreads(_ context.Context, params store.ListTopicCommentThreadsParams, _ store.TopicCommentReadOptions) (store.TopicCommentThreadPage, error) {
	f.calls++
	f.threadsParams = params
	if f.err != nil {
		return store.TopicCommentThreadPage{}, f.err
	}
	return store.TopicCommentThreadPage{Items: []store.TopicCommentThread{{Root: &store.TopicCommentRecord{ID: "tcm_root"}}}}, nil
}

func (f *fakeTopicCommentRepo) ListReplies(_ context.Context, params store.ListTopicCommentRepliesParams, _ store.TopicCommentReadOptions) (store.TopicCommentReplyPage, error) {
	f.calls++
	f.repliesParams = params
	if f.err != nil {
		return store.TopicCommentReplyPage{}, f.err
	}
	return store.TopicCommentReplyPage{Items: []*store.TopicCommentRecord{{ID: "tcm_reply"}}}, nil
}

func (f *fakeTopicCommentRepo) Summary(_ context.Context, topicID string) (store.TopicCommentSummary, error) {
	f.calls++
	f.summaryTopic = topicID
	if f.err != nil {
		return store.TopicCommentSummary{}, f.err
	}
	return f.summary, nil
}

func TestTopicCommentServiceCreateValidationAndMentionExtraction(t *testing.T) {
	repo := &fakeTopicCommentRepo{createResult: store.CreateTopicCommentResult{Comment: &store.TopicCommentRecord{ID: "tcm_1"}}}
	service := app.NewTopicCommentService(repo)
	ctx := context.Background()
	editor := map[string]any{
		"root": map[string]any{
			"children": []any{
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "bob"}},
			},
		},
	}
	result, err := service.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "  tpc_a  ", ClientID: "  client  ", Content: "  hello  ",
		EditorData: editor, MessageID: ptrString("  msg_1  "),
	})
	if err != nil || result.Comment.ID != "tcm_1" {
		t.Fatalf("Create = %#v, %v", result, err)
	}
	if repo.createInput.TopicID != "tpc_a" || repo.createInput.ClientID != "client" ||
		repo.createInput.Content != "hello" || repo.createInput.MessageID == nil ||
		*repo.createInput.MessageID != "msg_1" ||
		!reflect.DeepEqual(repo.createInput.MentionedUserIDs, []string{"bob"}) {
		t.Fatalf("prepared create input = %#v", repo.createInput)
	}
	if repo.calls != 1 {
		t.Fatalf("repo calls = %d", repo.calls)
	}

	invalid := []store.CreateTopicCommentInput{
		{ClientID: "c", Content: "x"},
		{TopicID: "tpc", ClientID: "  ", Content: "x"},
		{TopicID: "tpc", ClientID: "c", Content: "  "},
		{TopicID: "tpc", ClientID: "c", Content: "x", ParentCommentID: ptrString("  ")},
		{TopicID: "tpc", ClientID: "c", Content: "x", ParentCommentID: ptrString("tcm_parent"), MessageID: ptrString("msg_1")},
		{TopicID: "tpc", ClientID: "c", Content: "x", EditorData: map[string]any{"big": string(make([]byte, 129*1024))}},
	}
	for i, input := range invalid {
		if _, err := service.Create(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid case %d error = %v, want ErrInvalidInput", i, err)
		}
	}
	if repo.calls != 1 {
		t.Fatalf("repo called for invalid inputs: %d", repo.calls)
	}

	var nilService *app.TopicCommentService
	if _, err := nilService.Create(ctx, store.CreateTopicCommentInput{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil service error = %v, want ErrNilDB", err)
	}
	repo.err = errors.New("boom")
	if _, err := service.Create(ctx, store.CreateTopicCommentInput{TopicID: "tpc", ClientID: "c", Content: "x"}); !errors.Is(err, repo.err) {
		t.Fatalf("repo error not propagated: %v", err)
	}
}

func TestTopicCommentServiceUpdateAndQueries(t *testing.T) {
	repo := &fakeTopicCommentRepo{updateResult: &store.UpdateTopicCommentResult{Comment: &store.TopicCommentRecord{ID: "tcm_1"}}}
	service := app.NewTopicCommentService(repo)
	ctx := context.Background()

	// Requires a field and validates.
	if _, err := service.Update(ctx, "tcm_1", store.UpdateTopicCommentInput{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty update error = %v", err)
	}
	if _, err := service.Update(ctx, "  ", store.UpdateTopicCommentInput{Content: store.SetOptional("x")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank id update error = %v", err)
	}
	if _, err := service.Update(ctx, "tcm_1", store.UpdateTopicCommentInput{Content: store.SetOptional("  ")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank content update error = %v", err)
	}
	if repo.calls != 0 {
		t.Fatalf("repo called for invalid updates: %d", repo.calls)
	}

	editor := map[string]any{
		"root": map[string]any{
			"children": []any{
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "dave"}},
			},
		},
	}
	res, err := service.Update(ctx, " tcm_1 ", store.UpdateTopicCommentInput{
		Content: store.SetOptional("  updated  "), EditorData: store.SetOptional[any](editor),
	})
	if err != nil || res.Comment.ID != "tcm_1" {
		t.Fatalf("Update = %#v, %v", res, err)
	}
	if repo.updateID != "tcm_1" || repo.updatePatch.Content.Value != "updated" ||
		!repo.updatePatch.MentionedUserIDs.Set ||
		!reflect.DeepEqual(repo.updatePatch.MentionedUserIDs.Value, []string{"dave"}) {
		t.Fatalf("update patch = %#v", repo.updatePatch)
	}

	// EditorData set to nil still replaces mentions with an empty set.
	if _, err := service.Update(ctx, "tcm_1", store.UpdateTopicCommentInput{EditorData: store.ClearOptional[any]()}); err != nil {
		t.Fatalf("clear editor update: %v", err)
	}
	if !repo.updatePatch.MentionedUserIDs.Set || len(repo.updatePatch.MentionedUserIDs.Value) != 0 {
		t.Fatalf("cleared editor mentions = %#v", repo.updatePatch.MentionedUserIDs)
	}

	repo.findResult = &store.TopicCommentRecord{ID: "tcm_1"}
	if got, err := service.FindByID(ctx, "tcm_1", store.TopicCommentReadOptions{IncludeAllModerated: true}); err != nil || got.ID != "tcm_1" || !repo.findOptions.IncludeAllModerated {
		t.Fatalf("FindByID = %#v, %v options=%#v", got, err, repo.findOptions)
	}
	repo.deleteMode = "hard"
	if mode, err := service.Delete(ctx, "tcm_1"); err != nil || mode != "hard" || repo.deleteID != "tcm_1" {
		t.Fatalf("Delete = %q, %v", mode, err)
	}
	if got, err := service.RestoreModerated(ctx, "tcm_1"); err != nil || got.ID != "tcm_1" {
		t.Fatalf("RestoreModerated = %#v, %v", got, err)
	}

	// ListThreads validation and message normalization.
	if _, err := service.ListThreads(ctx, store.ListTopicCommentThreadsParams{}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListThreads blank topic = %v", err)
	}
	if _, err := service.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc", Limit: -1}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListThreads negative limit = %v", err)
	}
	if _, err := service.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc", Limit: 51}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListThreads limit 51 = %v", err)
	}
	if _, err := service.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc", MessageID: ptrString("  ")}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListThreads blank message = %v", err)
	}
	page, err := service.ListThreads(ctx, store.ListTopicCommentThreadsParams{
		TopicID: " tpc ", MessageID: ptrString(" msg "), Limit: 50, Cursor: "cur",
	}, store.TopicCommentReadOptions{})
	if err != nil || len(page.Items) != 1 || repo.threadsParams.TopicID != "tpc" ||
		repo.threadsParams.MessageID == nil || *repo.threadsParams.MessageID != "msg" {
		t.Fatalf("ListThreads = %#v, %v params=%#v", page, err, repo.threadsParams)
	}

	if _, err := service.ListReplies(ctx, store.ListTopicCommentRepliesParams{}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListReplies blank root = %v", err)
	}
	if _, err := service.ListReplies(ctx, store.ListTopicCommentRepliesParams{RootCommentID: "root", Limit: 51}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListReplies limit 51 = %v", err)
	}
	replies, err := service.ListReplies(ctx, store.ListTopicCommentRepliesParams{RootCommentID: " root ", Limit: 1}, store.TopicCommentReadOptions{})
	if err != nil || len(replies.Items) != 1 || repo.repliesParams.RootCommentID != "root" {
		t.Fatalf("ListReplies = %#v, %v params=%#v", replies, err, repo.repliesParams)
	}

	if _, err := service.Summary(ctx, "  "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Summary blank topic = %v", err)
	}
	repo.summary = store.TopicCommentSummary{Total: 2, CountByMessage: map[string]int64{"msg": 1}}
	if summary, err := service.Summary(ctx, " tpc "); err != nil || summary.Total != 2 || repo.summaryTopic != "tpc" {
		t.Fatalf("Summary = %#v, %v topic=%q", summary, err, repo.summaryTopic)
	}

	repo.err = errors.New("boom")
	if _, err := service.FindByID(ctx, "id", store.TopicCommentReadOptions{}); !errors.Is(err, repo.err) {
		t.Fatalf("FindByID repo error = %v", err)
	}
	if _, err := service.Update(ctx, "id", store.UpdateTopicCommentInput{Content: store.SetOptional("x")}); !errors.Is(err, repo.err) {
		t.Fatalf("Update repo error = %v", err)
	}
	if _, err := service.Delete(ctx, "id"); !errors.Is(err, repo.err) {
		t.Fatalf("Delete repo error = %v", err)
	}
	if _, err := service.RestoreModerated(ctx, "id"); !errors.Is(err, repo.err) {
		t.Fatalf("RestoreModerated repo error = %v", err)
	}
	if _, err := service.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc"}, store.TopicCommentReadOptions{}); !errors.Is(err, repo.err) {
		t.Fatalf("ListThreads repo error = %v", err)
	}
	if _, err := service.ListReplies(ctx, store.ListTopicCommentRepliesParams{RootCommentID: "root"}, store.TopicCommentReadOptions{}); !errors.Is(err, repo.err) {
		t.Fatalf("ListReplies repo error = %v", err)
	}
	if _, err := service.Summary(ctx, "tpc"); !errors.Is(err, repo.err) {
		t.Fatalf("Summary repo error = %v", err)
	}
}

type fakeTopicDocumentRepo struct {
	assocDoc, assocTopic string
	disassocDeleted      int64
	findType             *string
	createInput          store.CreateTopicDocumentInput
	listParams           store.ListTopicDocumentsParams
	twinParams           store.FindTopicDocumentTwinParams
	calls                int
	err                  error
}

func (f *fakeTopicDocumentRepo) Associate(_ context.Context, documentID, topicID string) (*store.TopicDocumentAssociationRecord, error) {
	f.calls++
	f.assocDoc, f.assocTopic = documentID, topicID
	if f.err != nil {
		return nil, f.err
	}
	return &store.TopicDocumentAssociationRecord{DocumentID: documentID, TopicID: topicID}, nil
}

func (f *fakeTopicDocumentRepo) Disassociate(_ context.Context, documentID, topicID string) (int64, error) {
	f.calls++
	f.assocDoc, f.assocTopic = documentID, topicID
	if f.err != nil {
		return 0, f.err
	}
	return f.disassocDeleted, nil
}

func (f *fakeTopicDocumentRepo) GetAssociation(_ context.Context, documentID, topicID string) (*store.TopicDocumentAssociationRecord, error) {
	f.calls++
	f.assocDoc, f.assocTopic = documentID, topicID
	if f.err != nil {
		return nil, f.err
	}
	return &store.TopicDocumentAssociationRecord{DocumentID: documentID, TopicID: topicID}, nil
}

func (f *fakeTopicDocumentRepo) FindByTopicID(_ context.Context, topicID string, filterType *string) ([]*store.TopicDocumentRecord, error) {
	f.calls++
	f.findType = filterType
	if f.err != nil {
		return nil, f.err
	}
	return []*store.TopicDocumentRecord{{ID: "doc_1", Title: ptrString(topicID)}}, nil
}

func (f *fakeTopicDocumentRepo) Create(
	_ context.Context,
	input store.CreateTopicDocumentInput,
) (*store.CreateTopicDocumentResult, error) {
	f.calls++
	f.createInput = input
	if f.err != nil {
		return nil, f.err
	}
	return &store.CreateTopicDocumentResult{
		Document: &store.TopicDocumentRecord{ID: "doc_created", Title: ptrString(input.Title)},
		Association: &store.TopicDocumentAssociationRecord{
			DocumentID: "doc_created", TopicID: input.TopicID,
		},
	}, nil
}

func (f *fakeTopicDocumentRepo) ListByTopic(
	_ context.Context,
	params store.ListTopicDocumentsParams,
) (*store.TopicDocumentPage, error) {
	f.calls++
	f.listParams = params
	if f.err != nil {
		return nil, f.err
	}
	return &store.TopicDocumentPage{
		Items:      []*store.TopicDocumentRecord{{ID: "doc_1"}},
		NextCursor: "next",
		Total:      2,
	}, nil
}

func (f *fakeTopicDocumentRepo) FindVerbatimTwin(
	_ context.Context,
	params store.FindTopicDocumentTwinParams,
) (*store.TopicDocumentRecord, error) {
	f.calls++
	f.twinParams = params
	if f.err != nil {
		return nil, f.err
	}
	return &store.TopicDocumentRecord{ID: "doc_twin"}, nil
}

func (f *fakeTopicDocumentRepo) FindTopicIDsByDocumentID(_ context.Context, documentID string) ([]string, error) {
	f.calls++
	f.assocDoc = documentID
	if f.err != nil {
		return nil, f.err
	}
	return []string{"tpc_a"}, nil
}

func (f *fakeTopicDocumentRepo) DeleteByTopicID(_ context.Context, _ string) (int64, error) {
	f.calls++
	if f.err != nil {
		return 0, f.err
	}
	return 1, nil
}

func (f *fakeTopicDocumentRepo) DeleteByDocumentID(_ context.Context, _ string) (int64, error) {
	f.calls++
	if f.err != nil {
		return 0, f.err
	}
	return 1, nil
}

func ptrString(value string) *string { return &value }

type fakeTopicCommentPermissionGuard struct {
	perms app.TopicCommentPermissions
	err   error
}

func (f *fakeTopicCommentPermissionGuard) TopicCommentPermissions(
	context.Context,
) (app.TopicCommentPermissions, error) {
	return f.perms, f.err
}

func TestTopicCommentServiceModerationPermissions(t *testing.T) {
	ctx := context.Background()
	row := &store.TopicCommentRecord{ID: "tcm_other"}
	denied := &fakeTopicCommentPermissionGuard{}
	repo := &fakeTopicCommentRepo{moderateRow: row, findResult: row}
	service := app.NewTopicCommentServiceWithPermissions(repo, denied)

	if mode, comment, err := service.DeleteWithPermissions(ctx, "tcm_other"); err != nil || mode != "" || comment != nil {
		t.Fatalf("non-author delete without all scope = %q %#v %v", mode, comment, err)
	}
	if repo.moderateID != "" {
		t.Fatal("ModerateRemove called without delete:all")
	}
	if _, err := service.ModerateRemove(ctx, "tcm_other"); !errors.Is(err, app.ErrTopicCommentForbidden) {
		t.Fatalf("ModerateRemove without permission = %v", err)
	}
	if _, err := service.RestoreModerated(ctx, "tcm_other"); err != nil || repo.restoreAny {
		t.Fatalf("RestoreModerated without permission = %v restoreAny=%v", err, repo.restoreAny)
	}

	allowed := &fakeTopicCommentPermissionGuard{perms: app.TopicCommentPermissions{
		ModerateDelete: true, RestoreAny: true,
	}}
	service = app.NewTopicCommentServiceWithPermissions(repo, allowed)
	mode, comment, err := service.DeleteWithPermissions(ctx, "tcm_other")
	if err != nil || mode != "moderated" || comment == nil || comment.ID != "tcm_other" ||
		repo.moderateID != "tcm_other" {
		t.Fatalf("owner moderation delete = %q %#v %v repo=%q", mode, comment, err, repo.moderateID)
	}
	// Author deletion still wins over moderation when the caller owns the row.
	repo.deleteMode = "soft"
	repo.moderateID = ""
	if mode, comment, err := service.DeleteWithPermissions(ctx, "tcm_own"); err != nil ||
		mode != "soft" || comment != nil || repo.moderateID != "" {
		t.Fatalf("author delete = %q %#v %v moderate=%q", mode, comment, err, repo.moderateID)
	}
	repo.deleteMode = ""
	if rec, err := service.ModerateRemove(ctx, " tcm_other "); err != nil || rec == nil || rec.ID != "tcm_other" {
		t.Fatalf("ModerateRemove with permission = %#v, %v", rec, err)
	}
	if _, err := service.ModerateRemove(ctx, " "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ModerateRemove blank id = %v", err)
	}
	if _, err := service.RestoreModerated(ctx, "tcm_other"); err != nil || !repo.restoreAny {
		t.Fatalf("RestoreModerated with restore:all = %v restoreAny=%v", err, repo.restoreAny)
	}

	broken := &fakeTopicCommentPermissionGuard{err: errors.New("rbac unavailable")}
	service = app.NewTopicCommentServiceWithPermissions(repo, broken)
	if _, _, err := service.DeleteWithPermissions(ctx, "tcm_other"); !errors.Is(err, broken.err) {
		t.Fatalf("DeleteWithPermissions guard error = %v", err)
	}
	var nilService *app.TopicCommentService
	if _, err := nilService.ModerateRemove(ctx, "tcm_other"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil service ModerateRemove = %v", err)
	}
}

func TestTopicDocumentServiceCreateTwinAndPagination(t *testing.T) {
	ctx := context.Background()
	repo := &fakeTopicDocumentRepo{}
	service := app.NewTopicDocumentService(repo)
	desc := "  desc  "
	created, err := service.Create(ctx, store.CreateTopicDocumentInput{
		TopicID: " tpc ", Title: " Report ", Content: "body", Description: &desc,
	})
	if err != nil || created.Document.ID != "doc_created" || repo.createInput.TopicID != "tpc" ||
		repo.createInput.FileType != "markdown" || repo.createInput.Source != "notebook" ||
		repo.createInput.SourceType != "api" || repo.createInput.Description == nil ||
		*repo.createInput.Description != "desc" {
		t.Fatalf("Create = %#v, %v input=%#v", created, err, repo.createInput)
	}
	if _, err := service.Create(ctx, store.CreateTopicDocumentInput{TopicID: " "}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Create blank topic = %v", err)
	}

	twin, err := service.FindVerbatimTwin(ctx, store.FindTopicDocumentTwinParams{
		TopicID: " tpc ", FileType: " markdown ", Title: "t", Content: "c",
	})
	if err != nil || twin.ID != "doc_twin" || repo.twinParams.TopicID != "tpc" ||
		repo.twinParams.FileType != "markdown" {
		t.Fatalf("FindVerbatimTwin = %#v, %v params=%#v", twin, err, repo.twinParams)
	}
	if _, err := service.FindVerbatimTwin(ctx, store.FindTopicDocumentTwinParams{TopicID: "tpc"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("FindVerbatimTwin blank type = %v", err)
	}

	md := " markdown "
	page, err := service.ListByTopicPage(ctx, store.ListTopicDocumentsParams{
		TopicID: " tpc ", FilterType: &md, Cursor: "c", Limit: 2,
	})
	if err != nil || page.Total != 2 || page.NextCursor != "next" ||
		repo.listParams.TopicID != "tpc" || repo.listParams.FilterType == nil ||
		*repo.listParams.FilterType != "markdown" || repo.listParams.Limit != 2 {
		t.Fatalf("ListByTopicPage = %#v, %v params=%#v", page, err, repo.listParams)
	}
	blank := " "
	if _, err := service.ListByTopicPage(ctx, store.ListTopicDocumentsParams{TopicID: "tpc", FilterType: &blank}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListByTopicPage blank type = %v", err)
	}
	if _, err := service.ListByTopicPage(ctx, store.ListTopicDocumentsParams{TopicID: "tpc", Limit: store.MaxTopicDocumentListLimit + 1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListByTopicPage oversized limit = %v", err)
	}
	if _, err := service.ListByTopicPage(ctx, store.ListTopicDocumentsParams{TopicID: " "}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListByTopicPage blank topic = %v", err)
	}

	repo.err = errors.New("boom")
	if _, err := service.Create(ctx, store.CreateTopicDocumentInput{TopicID: "tpc"}); !errors.Is(err, repo.err) {
		t.Fatalf("Create repo error = %v", err)
	}
	if _, err := service.FindVerbatimTwin(ctx, store.FindTopicDocumentTwinParams{TopicID: "tpc", FileType: "markdown"}); !errors.Is(err, repo.err) {
		t.Fatalf("FindVerbatimTwin repo error = %v", err)
	}
	if _, err := service.ListByTopicPage(ctx, store.ListTopicDocumentsParams{TopicID: "tpc"}); !errors.Is(err, repo.err) {
		t.Fatalf("ListByTopicPage repo error = %v", err)
	}
}

func TestTopicDocumentServiceValidationAndDelegation(t *testing.T) {
	repo := &fakeTopicDocumentRepo{disassocDeleted: 1}
	service := app.NewTopicDocumentService(repo)
	ctx := context.Background()

	assoc, err := service.Associate(ctx, "  doc  ", "  tpc  ")
	if err != nil || assoc.DocumentID != "doc" || assoc.TopicID != "tpc" ||
		repo.assocDoc != "doc" || repo.assocTopic != "tpc" {
		t.Fatalf("Associate = %#v, %v", assoc, err)
	}
	if _, err := service.Associate(ctx, "  ", "tpc"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Associate blank doc = %v", err)
	}
	if _, err := service.Associate(ctx, "doc", " "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Associate blank topic = %v", err)
	}
	if _, err := service.Disassociate(ctx, " ", "tpc"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Disassociate blank doc = %v", err)
	}
	if deleted, err := service.Disassociate(ctx, "doc", "tpc"); err != nil || deleted != 1 {
		t.Fatalf("Disassociate = %d, %v", deleted, err)
	}
	if rec, err := service.GetAssociation(ctx, " doc ", " tpc "); err != nil || rec.DocumentID != "doc" {
		t.Fatalf("GetAssociation = %#v, %v", rec, err)
	}
	if _, err := service.GetAssociation(ctx, "doc", ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("GetAssociation blank topic = %v", err)
	}

	if _, err := service.ListByTopic(ctx, "  ", nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListByTopic blank topic = %v", err)
	}
	if _, err := service.ListByTopic(ctx, "tpc", ptrString("  ")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListByTopic blank type = %v", err)
	}
	docs, err := service.ListByTopic(ctx, " tpc ", ptrString(" markdown "))
	if err != nil || len(docs) != 1 || repo.findType == nil || *repo.findType != "markdown" {
		t.Fatalf("ListByTopic = %#v, %v type=%v", docs, err, repo.findType)
	}
	if docs, err := service.ListByTopic(ctx, "tpc", nil); err != nil || len(docs) != 1 || repo.findType != nil {
		t.Fatalf("ListByTopic nil type = %#v, %v", docs, err)
	}

	if _, err := service.ListTopicsForDocument(ctx, "  "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListTopicsForDocument blank doc = %v", err)
	}
	if topicIDs, err := service.ListTopicsForDocument(ctx, " doc "); err != nil || len(topicIDs) != 1 || repo.assocDoc != "doc" {
		t.Fatalf("ListTopicsForDocument = %v, %v", topicIDs, err)
	}
	if deleted, err := service.DeleteByTopicID(ctx, " tpc "); err != nil || deleted != 1 {
		t.Fatalf("DeleteByTopicID = %d, %v", deleted, err)
	}
	if deleted, err := service.DeleteByDocumentID(ctx, " doc "); err != nil || deleted != 1 {
		t.Fatalf("DeleteByDocumentID = %d, %v", deleted, err)
	}

	repo.err = errors.New("boom")
	if _, err := service.Associate(ctx, "doc", "tpc"); !errors.Is(err, repo.err) {
		t.Fatalf("Associate repo error = %v", err)
	}
	if _, err := service.Disassociate(ctx, "doc", "tpc"); !errors.Is(err, repo.err) {
		t.Fatalf("Disassociate repo error = %v", err)
	}
	if _, err := service.GetAssociation(ctx, "doc", "tpc"); !errors.Is(err, repo.err) {
		t.Fatalf("GetAssociation repo error = %v", err)
	}
	if _, err := service.ListByTopic(ctx, "tpc", nil); !errors.Is(err, repo.err) {
		t.Fatalf("ListByTopic repo error = %v", err)
	}
	if _, err := service.ListTopicsForDocument(ctx, "doc"); !errors.Is(err, repo.err) {
		t.Fatalf("ListTopicsForDocument repo error = %v", err)
	}
	if _, err := service.DeleteByTopicID(ctx, "tpc"); !errors.Is(err, repo.err) {
		t.Fatalf("DeleteByTopicID repo error = %v", err)
	}
	if _, err := service.DeleteByDocumentID(ctx, "doc"); !errors.Is(err, repo.err) {
		t.Fatalf("DeleteByDocumentID repo error = %v", err)
	}
	var nilService *app.TopicDocumentService
	if _, err := nilService.Associate(ctx, "doc", "tpc"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil service error = %v, want ErrNilDB", err)
	}
}
