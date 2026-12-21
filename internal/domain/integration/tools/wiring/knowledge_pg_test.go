package wiring_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func knowledgeScope(userID, workspaceID string) tools.Scope {
	return tools.Scope{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Permissions: []string{
			tools.PermissionKnowledgeBaseRead,
			tools.PermissionKnowledgeBaseWrite,
		},
	}
}

func containsKnowledgeItem(items []tools.KnowledgeFileItem, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}

func containsKnowledgeBase(items []tools.KnowledgeBaseInfo, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}

func seedKnowledgeFixture(t *testing.T) {
	t.Helper()
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	addWorkspaceMember(t, wsOne, carolID, "viewer")
	seedWorkspace(t, wsTwo, daveID)
	ws := ptrString(wsOne)
	seedAgent(t, agentOneID, aliceID, ws, "public")

	seedKnowledgeBase(t, kbWorkspaceID, "Workspace KB", aliceID, ws, "public")
	seedFile(t, fileWorkspaceID, "workspace.md", aliceID, ws, "public")
	seedDocument(
		t,
		documentWorkspace,
		"Kubernetes Plan",
		"Kubernetes rollout plan\nline two",
		aliceID,
		wsOne,
		kbWorkspaceID,
		"",
	)
	seedDocument(
		t,
		documentReadID,
		"Readable Notes",
		"line one\nline two\nline three",
		aliceID,
		wsOne,
		kbWorkspaceID,
		"",
	)

	seedFile(t, filePersonalID, "personal.txt", aliceID, nil, "public")
	seedDocument(
		t,
		documentPersonalID,
		"Personal Notes",
		"private personal content",
		aliceID,
		"",
		"",
		"",
	)
	seedRestrictedKnowledgeBase(t, wsOne, kbRestrictedID, fileRestrictedID, aliceID)
}

func TestKnowledgeBasePortRealPG(t *testing.T) {
	seedKnowledgeFixture(t)
	ctx := context.Background()
	deps, err := toolswiring.NewBuiltinDependencies(pgtest.DB)
	if err != nil {
		t.Fatalf("NewBuiltinDependencies: %v", err)
	}
	port := deps.KnowledgeBase

	alice := knowledgeScope(aliceID, wsOne)
	bob := knowledgeScope(bobID, wsOne)
	carol := knowledgeScope(carolID, wsOne)
	alicePersonal := knowledgeScope(aliceID, "")

	// List / detail / scope and restricted-content checks.
	files, err := port.ListFiles(ctx, alice, tools.KnowledgeListFilesQuery{Limit: 50})
	if err != nil {
		t.Fatalf("ListFiles(alice): %v", err)
	}
	if !containsKnowledgeItem(files.Files, fileWorkspaceID) ||
		!containsKnowledgeItem(files.Files, documentWorkspace) {
		t.Fatalf("ListFiles missing workspace resources: %#v", files)
	}
	if containsKnowledgeItem(files.Files, filePersonalID) {
		t.Fatalf("ListFiles leaked personal file into workspace scope: %#v", files)
	}

	detail, err := port.GetFileDetail(ctx, alice, fileWorkspaceID)
	if err != nil || detail == nil || detail.Name != "workspace.md" || detail.Size != 128 {
		t.Fatalf("GetFileDetail(workspace file) = %#v, %v", detail, err)
	}
	if _, err := port.GetFileDetail(ctx, alicePersonal, fileWorkspaceID); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("GetFileDetail(personal on workspace file) err = %v, want ErrNotFound", err)
	}
	if _, err := port.GetFileDetail(ctx, bob, filePersonalID); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("GetFileDetail(bob on alice personal file) err = %v, want ErrNotFound", err)
	}
	docDetail, err := port.GetFileDetail(ctx, alice, documentWorkspace)
	if err != nil || docDetail == nil || docDetail.Name != "Kubernetes Plan" || docDetail.Size == 0 {
		t.Fatalf("GetFileDetail(document) = %#v, %v", docDetail, err)
	}
	if _, err := port.GetFileDetail(ctx, bob, fileRestrictedID); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("GetFileDetail(restricted) err = %v, want ErrPermissionDenied", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodePermissionDenied {
		t.Fatalf("GetFileDetail(restricted) code = %s", code)
	}
	if _, err := port.GetFileDetail(ctx, alice, "file_missing"); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("GetFileDetail(missing) err = %v, want ErrNotFound", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeNotFound {
		t.Fatalf("GetFileDetail(missing) code = %s", code)
	}

	// Knowledge-base listing filters restricted libraries for non-creators.
	bases, err := port.ListKnowledgeBases(ctx, bob)
	if err != nil {
		t.Fatalf("ListKnowledgeBases(bob): %v", err)
	}
	if !containsKnowledgeBase(bases, kbWorkspaceID) || containsKnowledgeBase(bases, kbRestrictedID) {
		t.Fatalf("ListKnowledgeBases(bob) = %#v", bases)
	}
	aliceBases, err := port.ListKnowledgeBases(ctx, alice)
	if err != nil || !containsKnowledgeBase(aliceBases, kbRestrictedID) {
		t.Fatalf("ListKnowledgeBases(alice) = %#v, %v", aliceBases, err)
	}

	// Create KB, view it, add/remove files, create and update documents.
	createdKB, err := port.CreateKnowledgeBase(ctx, alice, "New KB", ptrString("created by test"))
	if err != nil || createdKB == "" {
		t.Fatalf("CreateKnowledgeBase: %q, %v", createdKB, err)
	}
	if _, err := port.CreateKnowledgeBase(ctx, carol, "Viewer KB", nil); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("CreateKnowledgeBase(viewer) err = %v, want ErrPermissionDenied", err)
	}
	if err := port.AddFiles(ctx, alice, createdKB, []string{fileWorkspaceID}); err != nil {
		t.Fatalf("AddFiles: %v", err)
	}
	if err := port.AddFiles(ctx, alice, createdKB, []string{fileWorkspaceID}); err == nil {
		t.Fatal("duplicate AddFiles succeeded, want conflict")
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeConflict {
		t.Fatalf("duplicate AddFiles code = %s, want %s", code, tools.ErrorCodeConflict)
	}
	view, err := port.ViewKnowledgeBase(ctx, alice, createdKB, 50, 0)
	if err != nil || view == nil || !containsKnowledgeItem(view.Files, fileWorkspaceID) {
		t.Fatalf("ViewKnowledgeBase = %#v, %v", view, err)
	}
	if err := port.RemoveFiles(ctx, alice, createdKB, []string{fileWorkspaceID}); err != nil {
		t.Fatalf("RemoveFiles: %v", err)
	}

	createdDoc, err := port.CreateDocument(ctx, alice, tools.KnowledgeCreateDocumentInput{
		KnowledgeBaseID: createdKB,
		Title:           "Agent Note",
		Content:         "alpha\nbeta\ngamma",
	})
	if err != nil || createdDoc == "" {
		t.Fatalf("CreateDocument: %q, %v", createdDoc, err)
	}
	if err := port.UpdateDocument(ctx, alice, tools.KnowledgeUpdateDocumentInput{
		DocumentID: createdDoc,
		Title:      ptrString("Agent Note Updated"),
		Content:    ptrString("one\ntwo\nthree\nfour"),
	}); err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	read, err := port.ReadKnowledge(ctx, alice, []string{createdDoc}, 2, 2)
	if err != nil || len(read) != 1 {
		t.Fatalf("ReadKnowledge: %#v, %v", read, err)
	}
	if read[0].Content != "two\nthree" || read[0].StartLine != 2 ||
		read[0].EndLine != 3 || !read[0].Truncated {
		t.Fatalf("ReadKnowledge window = %#v", read[0])
	}
	if _, err := port.ReadKnowledge(ctx, bob, []string{fileRestrictedID}, 10, 1); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("ReadKnowledge(restricted) err = %v, want ErrPermissionDenied", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodePermissionDenied {
		t.Fatalf("ReadKnowledge(restricted) code = %s", code)
	}
	if _, err := port.ReadKnowledge(ctx, alice, []string{documentReadID}, 2, 2); err != nil {
		t.Fatalf("ReadKnowledge(seeded doc): %v", err)
	}

	// Search uses the real FTS path (vector path is left unconfigured here).
	search, err := port.SearchKnowledgeBase(ctx, alice, "kubernetes", 10)
	if err != nil {
		t.Fatalf("SearchKnowledgeBase: %v", err)
	}
	foundDoc := false
	for _, doc := range search.Documents {
		if doc.DocumentID == documentWorkspace {
			foundDoc = true
		}
	}
	if !foundDoc || search.TotalResults == 0 {
		t.Fatalf("SearchKnowledgeBase = %#v, want %s", search, documentWorkspace)
	}
	bobSearch, err := port.SearchKnowledgeBase(ctx, bob, "kubernetes", 10)
	if err != nil {
		t.Fatalf("SearchKnowledgeBase(bob): %v", err)
	}
	if len(bobSearch.Documents) == 0 {
		t.Fatalf("SearchKnowledgeBase(bob) = %#v, want shared workspace document", bobSearch)
	}

	// Parameter validation and error classification.
	if _, err := port.ListFiles(ctx, alice, tools.KnowledgeListFilesQuery{Limit: 0}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("ListFiles(limit=0) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.ReadKnowledge(ctx, alice, []string{""}, 1, 1); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("ReadKnowledge(blank id) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.SearchKnowledgeBase(ctx, alice, " ", 10); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("SearchKnowledgeBase(blank query) err = %v, want ErrInvalidInput", err)
	}
	if err := port.AddFiles(ctx, alice, createdKB, []string{"file_does_not_exist"}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("AddFiles(missing file) err = %v, want ErrNotFound", err)
	}
	if err := port.DeleteKnowledgeBase(ctx, alice, createdKB); err != nil {
		t.Fatalf("DeleteKnowledgeBase: %v", err)
	}
	if err := port.DeleteKnowledgeBase(ctx, alice, createdKB); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("DeleteKnowledgeBase(missing) err = %v, want ErrNotFound", err)
	}
	if strings.TrimSpace(createdDoc) == "" {
		t.Fatal("empty created document id")
	}
}
