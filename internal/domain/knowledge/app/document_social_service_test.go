package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

type fakeCommentRepo struct {
	createCalled bool
	createInput  store.CreateDocumentCommentInput
	filterInput  []string
	filterResult []string

	updateCalled bool
	updateID     string
	updatePatch  store.DocumentCommentUpdate

	deleteCalled bool
	deleteID     string
	deleteOpts   []store.DocumentCommentDeleteOptions

	findID            string
	anchorDocument    string
	threadsParams     store.DocumentCommentThreadsParams
	repliesParams     store.DocumentCommentRepliesParams
	summaryDoc        string
	listThreadsCalled bool
	listRepliesCalled bool
}

func (f *fakeCommentRepo) Create(_ context.Context, input store.CreateDocumentCommentInput) (*store.CreateDocumentCommentResult, error) {
	f.createCalled = true
	f.createInput = input
	return &store.CreateDocumentCommentResult{Comment: &store.DocumentCommentRecord{ID: "comment-1"}}, nil
}

func (f *fakeCommentRepo) Update(_ context.Context, id string, patch store.DocumentCommentUpdate) (*store.UpdateDocumentCommentResult, error) {
	f.updateCalled = true
	f.updateID = id
	f.updatePatch = patch
	return &store.UpdateDocumentCommentResult{Comment: &store.DocumentCommentRecord{ID: id}}, nil
}

func (f *fakeCommentRepo) Delete(_ context.Context, id string, options ...store.DocumentCommentDeleteOptions) (string, error) {
	f.deleteCalled = true
	f.deleteID = id
	f.deleteOpts = options
	return "hard", nil
}

func (f *fakeCommentRepo) FindByID(_ context.Context, id string) (*store.DocumentCommentRecord, error) {
	f.findID = id
	return &store.DocumentCommentRecord{ID: id}, nil
}

func (f *fakeCommentRepo) ListThreads(_ context.Context, params store.DocumentCommentThreadsParams) (*store.DocumentCommentThreadsPage, error) {
	f.listThreadsCalled = true
	f.threadsParams = params
	return &store.DocumentCommentThreadsPage{Items: []store.DocumentCommentThread{}}, nil
}

func (f *fakeCommentRepo) ListReplies(_ context.Context, params store.DocumentCommentRepliesParams) (*store.DocumentCommentRepliesPage, error) {
	f.listRepliesCalled = true
	f.repliesParams = params
	return &store.DocumentCommentRepliesPage{Items: []*store.DocumentCommentRecord{}}, nil
}

func (f *fakeCommentRepo) ListAnchors(_ context.Context, documentID string) ([]store.DocumentCommentAnchorRecord, error) {
	f.anchorDocument = documentID
	return nil, nil
}

func (f *fakeCommentRepo) Summary(_ context.Context, documentID string) (int64, error) {
	f.summaryDoc = documentID
	return 0, nil
}

func (f *fakeCommentRepo) FilterActiveWorkspaceMemberIDs(_ context.Context, candidateIDs []string) ([]string, error) {
	f.filterInput = append([]string(nil), candidateIDs...)
	if f.filterResult != nil {
		return f.filterResult, nil
	}
	return candidateIDs, nil
}

func editorWithMentions(ids ...string) map[string]any {
	children := make([]any, 0, len(ids))
	for _, id := range ids {
		children = append(children, map[string]any{
			"type": "mention", "metadata": map[string]any{"type": "member", "id": id},
		})
	}
	return map[string]any{"root": map[string]any{"type": "root", "children": children}}
}

func TestDocumentCommentServiceValidationAndMentions(t *testing.T) {
	ctx := context.Background()
	repo := &fakeCommentRepo{filterResult: []string{"bob"}}
	svc := app.NewDocumentCommentService(repo)

	result, err := svc.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: " doc ", ClientID: " client ", Content: "  hello  ",
		EditorData:      editorWithMentions("bob", "ghost"),
		SelectionAnchor: &store.DocumentCommentSelectionAnchor{Quote: "hello", Start: 0, End: 5},
	})
	if err != nil || result == nil || result.Comment.ID != "comment-1" {
		t.Fatalf("Create = (%#v, %v)", result, err)
	}
	if repo.createInput.DocumentID != "doc" || repo.createInput.ClientID != "client" ||
		repo.createInput.Content != "hello" || len(repo.createInput.MentionedUserIDs) != 1 ||
		repo.createInput.MentionedUserIDs[0] != "bob" ||
		len(repo.filterInput) != 2 || repo.filterInput[0] != "ghost" || repo.filterInput[1] != "bob" {
		t.Fatalf("create input = %#v filterInput=%#v", repo.createInput, repo.filterInput)
	}

	invalidCreate := []store.CreateDocumentCommentInput{
		{DocumentID: "", ClientID: "c", Content: "hi"},
		{DocumentID: "doc", ClientID: "", Content: "hi"},
		{DocumentID: "doc", ClientID: "c", Content: "   "},
		{DocumentID: "doc", ClientID: "c", Content: "hi", SelectionAnchor: &store.DocumentCommentSelectionAnchor{Quote: "hello", Start: 0, End: 2}},
	}
	parent := "parent-id"
	invalidCreate = append(invalidCreate, store.CreateDocumentCommentInput{
		DocumentID: "doc", ClientID: "c", Content: "hi", ParentCommentID: &parent,
		SelectionAnchor: &store.DocumentCommentSelectionAnchor{Quote: "hello", Start: 0, End: 5},
	})
	invalidCreate = append(invalidCreate, store.CreateDocumentCommentInput{
		DocumentID: "doc", ClientID: "c", Content: "hi",
		EditorData: map[string]any{"root": map[string]any{"type": "root", "children": []any{
			map[string]any{"type": "file", "status": "uploading", "fileUrl": "x"},
		}}},
	})
	for i, input := range invalidCreate {
		repo.createCalled = false
		if _, err := svc.Create(ctx, input); !errors.Is(err, store.ErrInvalidInput) || repo.createCalled {
			t.Fatalf("invalid create #%d = (%v, called=%v)", i, err, repo.createCalled)
		}
	}

	content := "  edited  "
	updateResult, err := svc.Update(ctx, " id ", &content, true, editorWithMentions("bob"))
	if err != nil || updateResult == nil || repo.updateID != "id" ||
		!repo.updatePatch.Content.Set || repo.updatePatch.Content.Value != "edited" ||
		!repo.updatePatch.EditorData.Set || !repo.updatePatch.MentionedUserIDs.Set ||
		len(repo.updatePatch.MentionedUserIDs.Value) != 1 || repo.updatePatch.MentionedUserIDs.Value[0] != "bob" {
		t.Fatalf("Update = (%#v, %v) patch=%#v", updateResult, err, repo.updatePatch)
	}
	if _, err := svc.Update(ctx, "id", nil, false, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Update no fields error = %v", err)
	}
	blank := "   "
	if _, err := svc.Update(ctx, "id", &blank, false, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Update blank content error = %v", err)
	}
	if _, err := svc.Delete(ctx, "  ", false); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Delete blank id error = %v", err)
	}
	if _, err := svc.Delete(ctx, " id ", true); err != nil || repo.deleteID != "id" ||
		len(repo.deleteOpts) != 1 || !repo.deleteOpts[0].OverrideAuthorScope {
		t.Fatalf("Delete = (%v, opts=%#v)", err, repo.deleteOpts)
	}
	if _, err := svc.FindByID(ctx, " id "); err != nil || repo.findID != "id" {
		t.Fatalf("FindByID = (%v, id=%q)", err, repo.findID)
	}
	if _, err := svc.ListThreads(ctx, " doc ", nil, "cursor", 10); err != nil ||
		!repo.listThreadsCalled || repo.threadsParams.DocumentID != "doc" ||
		repo.threadsParams.Cursor != "cursor" || repo.threadsParams.Limit != 10 {
		t.Fatalf("ListThreads = (%v, params=%#v)", err, repo.threadsParams)
	}
	if _, err := svc.ListThreads(ctx, "doc", nil, "", 51); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListThreads bad limit error = %v", err)
	}
	if _, err := svc.ListReplies(ctx, " root ", "cursor", 5); err != nil ||
		!repo.listRepliesCalled || repo.repliesParams.RootCommentID != "root" ||
		repo.repliesParams.Cursor != "cursor" || repo.repliesParams.Limit != 5 {
		t.Fatalf("ListReplies = (%v, params=%#v)", err, repo.repliesParams)
	}
	if _, err := svc.ListReplies(ctx, "root", " ", 5); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListReplies blank cursor error = %v", err)
	}
	if _, err := svc.ListAnchors(ctx, " doc "); err != nil || repo.anchorDocument != "doc" {
		t.Fatalf("ListAnchors = (%v, doc=%q)", err, repo.anchorDocument)
	}
	if _, err := svc.Summary(ctx, " doc "); err != nil || repo.summaryDoc != "doc" {
		t.Fatalf("Summary = (%v, doc=%q)", err, repo.summaryDoc)
	}
	if _, err := app.NewDocumentCommentService(nil).Summary(ctx, "doc"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil repo error = %v", err)
	}
}

type fakeLikeRepo struct {
	documentID string
}

func (f *fakeLikeRepo) Like(_ context.Context, documentID string) (*store.DocumentLikeResult, error) {
	f.documentID = documentID
	return &store.DocumentLikeResult{Created: true}, nil
}
func (f *fakeLikeRepo) Unlike(_ context.Context, documentID string) (*store.DocumentUnlikeResult, error) {
	f.documentID = documentID
	return &store.DocumentUnlikeResult{Removed: true}, nil
}
func (f *fakeLikeRepo) Summary(_ context.Context, documentID string) (*store.DocumentLikeSummary, error) {
	f.documentID = documentID
	return &store.DocumentLikeSummary{}, nil
}

func TestDocumentLikeServiceValidation(t *testing.T) {
	ctx := context.Background()
	repo := &fakeLikeRepo{}
	svc := app.NewDocumentLikeService(repo)
	if _, err := svc.Like(ctx, " doc "); err != nil || repo.documentID != "doc" {
		t.Fatalf("Like = (%v, doc=%q)", err, repo.documentID)
	}
	if _, err := svc.Unlike(ctx, " doc2 "); err != nil || repo.documentID != "doc2" {
		t.Fatalf("Unlike = (%v, doc=%q)", err, repo.documentID)
	}
	if _, err := svc.Summary(ctx, " doc3 "); err != nil || repo.documentID != "doc3" {
		t.Fatalf("Summary = (%v, doc=%q)", err, repo.documentID)
	}
	for _, call := range []func() error{
		func() error { _, err := svc.Like(ctx, " "); return err },
		func() error { _, err := svc.Unlike(ctx, ""); return err },
		func() error { _, err := svc.Summary(ctx, " "); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("blank doc error = %v", err)
		}
	}
}

type fakeDocShareRepo struct {
	createDocID      string
	createVisibility string
	createPermission string
	updateDocID      string
	updatePatch      store.DocumentShareUpdate
	deleteDocID      string
	sharedDocID      string
	sharedUserID     string
	getDocID         string
}

func (f *fakeDocShareRepo) CreateShare(_ context.Context, documentID, visibility, permission string) (*store.DocumentShareCreateResult, error) {
	f.createDocID, f.createVisibility, f.createPermission = documentID, visibility, permission
	return &store.DocumentShareCreateResult{Share: &store.DocumentShareRecord{DocumentID: documentID}}, nil
}
func (f *fakeDocShareRepo) GetByDocumentID(_ context.Context, documentID string) (*store.DocumentShareRecord, error) {
	f.getDocID = documentID
	return &store.DocumentShareRecord{DocumentID: documentID}, nil
}
func (f *fakeDocShareRepo) UpdateShare(_ context.Context, documentID string, patch store.DocumentShareUpdate) (*store.DocumentShareRecord, error) {
	f.updateDocID, f.updatePatch = documentID, patch
	return &store.DocumentShareRecord{DocumentID: documentID}, nil
}
func (f *fakeDocShareRepo) DeleteShare(_ context.Context, documentID string) (int64, error) {
	f.deleteDocID = documentID
	return 1, nil
}
func (f *fakeDocShareRepo) GetSharedDocument(_ context.Context, documentID, accessUserID string) (*store.DocumentShareAccessRecord, error) {
	f.sharedDocID, f.sharedUserID = documentID, accessUserID
	return &store.DocumentShareAccessRecord{DocumentID: documentID}, nil
}

func TestDocumentShareServiceValidation(t *testing.T) {
	ctx := context.Background()
	repo := &fakeDocShareRepo{}
	svc := app.NewDocumentShareService(repo)
	if _, err := svc.CreateShare(ctx, " doc ", nil, nil); err != nil ||
		repo.createDocID != "doc" || repo.createVisibility != "private" || repo.createPermission != "read" {
		t.Fatalf("CreateShare defaults = (%v, %#v)", err, repo)
	}
	link, comment := "link", "comment"
	if _, err := svc.CreateShare(ctx, "doc", &link, &comment); err != nil ||
		repo.createVisibility != "link" || repo.createPermission != "comment" {
		t.Fatalf("CreateShare explicit = (%v, %#v)", err, repo)
	}
	bad := "public"
	if _, err := svc.CreateShare(ctx, "doc", &bad, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility error = %v", err)
	}
	if _, err := svc.CreateShare(ctx, "doc", nil, &bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid permission error = %v", err)
	}
	if _, err := svc.UpdateShare(ctx, "doc", nil, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("UpdateShare no fields error = %v", err)
	}
	if _, err := svc.UpdateShare(ctx, " doc ", &link, &comment); err != nil ||
		repo.updateDocID != "doc" || repo.updatePatch.Visibility == nil || *repo.updatePatch.Visibility != "link" ||
		repo.updatePatch.Permission == nil || *repo.updatePatch.Permission != "comment" {
		t.Fatalf("UpdateShare = (%v, %#v)", err, repo.updatePatch)
	}
	if _, err := svc.GetShare(ctx, " doc "); err != nil || repo.getDocID != "doc" {
		t.Fatalf("GetShare = (%v, %q)", err, repo.getDocID)
	}
	if deleted, err := svc.DeleteShare(ctx, " doc "); err != nil || deleted != 1 || repo.deleteDocID != "doc" {
		t.Fatalf("DeleteShare = (%d, %v, %q)", deleted, err, repo.deleteDocID)
	}
	if _, err := svc.GetSharedDocument(ctx, " doc ", "bob"); err != nil ||
		repo.sharedDocID != "doc" || repo.sharedUserID != "bob" {
		t.Fatalf("GetSharedDocument = (%v, %q, %q)", err, repo.sharedDocID, repo.sharedUserID)
	}
	for _, call := range []func() error{
		func() error { _, err := svc.GetShare(ctx, " "); return err },
		func() error { _, err := svc.UpdateShare(ctx, " ", &link, nil); return err },
		func() error { _, err := svc.DeleteShare(ctx, ""); return err },
		func() error { _, err := svc.GetSharedDocument(ctx, " ", "bob"); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("blank doc id error = %v", err)
		}
	}
}

type fakeFileShareRepo struct {
	createFileID  string
	createVis     string
	createConfig  map[string]any
	createMeta    map[string]any
	updateFileID  string
	updatePatch   store.FileShareUpdate
	deleteFileID  string
	sharedShareID string
	sharedUserID  string
	getFileID     string
}

func (f *fakeFileShareRepo) CreateShare(_ context.Context, fileID, visibility string, config, metadata map[string]any) (*store.FileShareCreateResult, error) {
	f.createFileID, f.createVis, f.createConfig, f.createMeta = fileID, visibility, config, metadata
	return &store.FileShareCreateResult{Share: &store.FileShareRecord{FileID: fileID}}, nil
}
func (f *fakeFileShareRepo) GetByFileID(_ context.Context, fileID string) (*store.FileShareRecord, error) {
	f.getFileID = fileID
	return &store.FileShareRecord{FileID: fileID}, nil
}
func (f *fakeFileShareRepo) UpdateShare(_ context.Context, fileID string, patch store.FileShareUpdate) (*store.FileShareRecord, error) {
	f.updateFileID, f.updatePatch = fileID, patch
	return &store.FileShareRecord{FileID: fileID}, nil
}
func (f *fakeFileShareRepo) DeleteShare(_ context.Context, fileID string) (int64, error) {
	f.deleteFileID = fileID
	return 1, nil
}
func (f *fakeFileShareRepo) GetSharedFile(_ context.Context, shareID, accessUserID string) (*store.SharedFileRecord, error) {
	f.sharedShareID, f.sharedUserID = shareID, accessUserID
	return &store.SharedFileRecord{FileID: "file_1"}, nil
}

func TestFileShareServiceValidation(t *testing.T) {
	ctx := context.Background()
	repo := &fakeFileShareRepo{}
	svc := app.NewFileShareService(repo)
	if _, err := svc.CreateShare(ctx, " file_1 ", nil, map[string]any{"k": "v"}, nil); err != nil ||
		repo.createFileID != "file_1" || repo.createVis != "private" || repo.createConfig["k"] != "v" {
		t.Fatalf("CreateShare defaults = (%v, %#v)", err, repo)
	}
	link := "link"
	if _, err := svc.CreateShare(ctx, "file_1", &link, nil, nil); err != nil || repo.createVis != "link" {
		t.Fatalf("CreateShare explicit = (%v, %q)", err, repo.createVis)
	}
	bad := "public"
	if _, err := svc.CreateShare(ctx, "file_1", &bad, nil, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility error = %v", err)
	}
	if _, err := svc.UpdateShare(ctx, "file_1", app.FileShareUpdateInput{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("UpdateShare no fields error = %v", err)
	}
	if _, err := svc.UpdateShare(ctx, "file_1", app.FileShareUpdateInput{Visibility: &bad}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("UpdateShare invalid visibility error = %v", err)
	}
	if _, err := svc.UpdateShare(ctx, " file_1 ", app.FileShareUpdateInput{
		Visibility: &link, Config: map[string]any{"allowDownload": false}, ConfigSet: true,
		Metadata: map[string]any{"n": "x"}, MetadataSet: true,
	}); err != nil || repo.updateFileID != "file_1" ||
		repo.updatePatch.Visibility == nil || *repo.updatePatch.Visibility != "link" ||
		!repo.updatePatch.Config.Set || repo.updatePatch.Config.Value["allowDownload"] != false ||
		!repo.updatePatch.Metadata.Set || repo.updatePatch.Metadata.Value["n"] != "x" {
		t.Fatalf("UpdateShare = (%v, %#v)", err, repo.updatePatch)
	}
	if _, err := svc.GetShare(ctx, " file_1 "); err != nil || repo.getFileID != "file_1" {
		t.Fatalf("GetShare = (%v, %q)", err, repo.getFileID)
	}
	if deleted, err := svc.DeleteShare(ctx, " file_1 "); err != nil || deleted != 1 || repo.deleteFileID != "file_1" {
		t.Fatalf("DeleteShare = (%d, %v, %q)", deleted, err, repo.deleteFileID)
	}
	if _, err := svc.GetSharedFile(ctx, " share_token ", "bob"); err != nil ||
		repo.sharedShareID != "share_token" || repo.sharedUserID != "bob" {
		t.Fatalf("GetSharedFile = (%v, %q, %q)", err, repo.sharedShareID, repo.sharedUserID)
	}
	for _, call := range []func() error{
		func() error { _, err := svc.GetShare(ctx, " "); return err },
		func() error { _, err := svc.DeleteShare(ctx, ""); return err },
		func() error { _, err := svc.GetSharedFile(ctx, " ", "bob"); return err },
	} {
		if err := call(); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("blank id error = %v", err)
		}
	}
}
