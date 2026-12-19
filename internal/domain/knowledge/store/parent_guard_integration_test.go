package store_test

import (
	"database/sql"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func assertDocumentRejection(
	t *testing.T,
	err error,
	want core.DocumentParentRejection,
) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}
	if !core.IsDocumentParentRejection(err, want) {
		t.Fatalf("error = %v, want rejection %s", err, want)
	}
}

func TestAssertValidDocumentParentWithRealStore(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertKnowledgeBase(t, "kb_1", "alice", ptr("ws_1"))
	insertKnowledgeBase(t, "kb_2", "alice", ptr("ws_1"))
	insertFile(t, "file_1", "alice", nil)

	ws1 := ptr("ws_1")
	insertDocument(t, documentFixture{
		ID: "folder_kb1", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_1",
		FileType: core.CustomFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "folder_kb1_child", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_1",
		FileType: core.CustomFolderFileType, ParentID: "folder_kb1",
	})
	insertDocument(t, documentFixture{
		ID: "folder_kb2", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_2",
		FileType: core.CustomFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "page_kb1", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_1",
		FileType: core.CustomDocumentFileType,
	})
	insertDocument(t, documentFixture{
		ID: "cycle_parent_leaf", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_1",
		FileType: core.CustomDocumentFileType, ParentID: "folder_kb1",
	})
	insertDocument(t, documentFixture{
		ID: "standalone_page", UserID: "alice", WorkspaceID: ws1,
		FileType: core.CustomDocumentFileType,
	})
	insertDocument(t, documentFixture{
		ID: "bob_private_folder", UserID: "bob", WorkspaceID: ws1, KnowledgeBaseID: "kb_1",
		Visibility: "private", FileType: core.CustomFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "trashed_folder", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_1",
		FileType: core.CustomFolderFileType, IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "share_folder", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_1",
		FileType: core.CustomFolderFileType,
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "share_1"}},
	})
	insertDocument(t, documentFixture{
		ID: "file_page_valid", UserID: "alice", WorkspaceID: ws1,
		FileType: core.CustomDocumentFileType, FileID: "file_1",
	})

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	lookup := store.NewDocumentParentLookup(s)

	cases := []struct {
		name  string
		input core.DocumentParentInput
		want  core.DocumentParentRejection
	}{
		{
			name: "accepts folder in same library",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_1", ParentID: "folder_kb1",
			},
		},
		{
			name: "self wins before lookup",
			input: core.DocumentParentInput{
				DocumentID: "folder_kb1", KnowledgeBaseID: "kb_1", ParentID: "folder_kb1",
			},
			want: core.DocumentParentSelf,
		},
		{
			name: "missing parent",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_1", ParentID: "missing",
			},
			want: core.DocumentParentNotFound,
		},
		{
			name: "other member private folder is out of scope",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_1", ParentID: "bob_private_folder",
			},
			want: core.DocumentParentNotFound,
		},
		{
			name: "trashed folder is out of scope",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_1", ParentID: "trashed_folder",
			},
			want: core.DocumentParentNotFound,
		},
		{
			name: "agent-share provenance folder is out of scope",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_1", ParentID: "share_folder",
			},
			want: core.DocumentParentNotFound,
		},
		{
			name: "outside knowledge base",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_1", ParentID: "folder_kb2",
			},
			want: core.DocumentParentOutsideKnowledgeBase,
		},
		{
			name: "outside knowledge base checked before folder",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_2", ParentID: "page_kb1",
			},
			want: core.DocumentParentOutsideKnowledgeBase,
		},
		{
			name: "non-folder parent in library",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_1", ParentID: "page_kb1",
			},
			want: core.DocumentParentNotFolder,
		},
		{
			name: "non-folder checked before cycle",
			input: core.DocumentParentInput{
				DocumentID: "folder_kb1", KnowledgeBaseID: "kb_1", ParentID: "cycle_parent_leaf",
			},
			want: core.DocumentParentNotFolder,
		},
		{
			name: "cycle under own descendant folder",
			input: core.DocumentParentInput{
				DocumentID: "folder_kb1", KnowledgeBaseID: "kb_1", ParentID: "folder_kb1_child",
			},
			want: core.DocumentParentCycle,
		},
		{
			name: "standalone page nests under standalone page",
			input: core.DocumentParentInput{
				ParentID: "standalone_page",
			},
		},
		{
			name: "standalone page cannot be filed under standalone parent",
			input: core.DocumentParentInput{
				KnowledgeBaseID: "kb_1", ParentID: "standalone_page",
			},
			want: core.DocumentParentOutsideKnowledgeBase,
		},
		{
			name: "file-backed page with unknown library skips library and folder rules",
			input: core.DocumentParentInput{
				DocumentID: "file_page_valid", FileBacked: true, ParentID: "page_kb1",
			},
		},
		{
			name: "file-backed page with unknown library still checks cycles",
			input: core.DocumentParentInput{
				DocumentID: "folder_kb1", FileBacked: true, ParentID: "folder_kb1_child",
			},
			want: core.DocumentParentCycle,
		},
		{
			name: "file-backed note with library enforces folder rule",
			input: core.DocumentParentInput{
				DocumentID: "file_page_valid", FileBacked: true,
				KnowledgeBaseID: "kb_1", ParentID: "page_kb1",
			},
			want: core.DocumentParentNotFolder,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := core.AssertValidDocumentParent(ctx, lookup, tc.input)
			assertDocumentRejection(t, err, tc.want)
		})
	}

	// The adapter always excludes trashed parents, even when the store is built
	// for recycle-bin reads.
	recycleStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ws1, IncludeTrashed: true,
	})
	err := core.AssertValidDocumentParent(ctx, store.NewDocumentParentLookup(recycleStore), core.DocumentParentInput{
		KnowledgeBaseID: "kb_1", ParentID: "trashed_folder",
	})
	assertDocumentRejection(t, err, core.DocumentParentNotFound)

	// Store failures are propagated, never converted into NOT_FOUND.
	closedDB, openErr := sql.Open("pgx", testDSN)
	if openErr != nil {
		t.Fatalf("open closed probe db: %v", openErr)
	}
	_ = closedDB.Close()
	closedLookup := store.NewDocumentParentLookup(store.NewDocumentStore(closedDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	}))
	err = core.AssertValidDocumentParent(ctx, closedLookup, core.DocumentParentInput{
		KnowledgeBaseID: "kb_1", ParentID: "folder_kb1",
	})
	if err == nil {
		t.Fatalf("closed db parent check succeeded")
	}
	if _, isRejection := core.AsDocumentParentError(err); isRejection {
		t.Fatalf("closed db error = %v, want raw store error", err)
	}
}

func TestAssertValidFileParentWithRealStore(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	for _, id := range []string{"file_1", "file_2", "file_3"} {
		insertFile(t, id, "alice", nil)
	}

	ws1 := ptr("ws_1")
	insertDocument(t, documentFixture{
		ID: "page_f1", UserID: "alice", WorkspaceID: ws1, FileID: "file_1",
	})
	insertDocument(t, documentFixture{
		ID: "folder_sub", UserID: "alice", WorkspaceID: ws1, ParentID: "page_f1",
		FileType: core.CustomFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "page_f2", UserID: "alice", WorkspaceID: ws1, FileID: "file_2",
	})
	insertDocument(t, documentFixture{
		ID: "page_f3_trashed", UserID: "alice", WorkspaceID: ws1, ParentID: "page_f1",
		FileID: "file_3", IsDeleted: boolPtr(true),
	})

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})

	cases := []struct {
		name  string
		input core.FileParentInput
		want  core.DocumentParentRejection
	}{
		{
			name: "file parent self-reference",
			input: core.FileParentInput{
				FileID: "file_1", Parent: core.FileParentTarget{FileID: "file_1", ID: "page_f1"},
			},
			want: core.DocumentParentSelf,
		},
		{
			name: "file under its own page",
			input: core.FileParentInput{
				FileID: "file_1", Parent: core.FileParentTarget{ID: "page_f1"},
			},
			want: core.DocumentParentCycle,
		},
		{
			name: "file under a descendant folder of its page",
			input: core.FileParentInput{
				FileID: "file_1", Parent: core.FileParentTarget{ID: "folder_sub"},
			},
			want: core.DocumentParentCycle,
		},
		{
			name: "file under unrelated page is allowed",
			input: core.FileParentInput{
				FileID: "file_1", Parent: core.FileParentTarget{ID: "page_f2"},
			},
		},
		{
			name: "new file under folder is allowed",
			input: core.FileParentInput{
				FileID: "file_3", Parent: core.FileParentTarget{ID: "folder_sub"},
			},
		},
		{
			name: "missing parent node is not on chain",
			input: core.FileParentInput{
				FileID: "file_1", Parent: core.FileParentTarget{ID: "missing"},
			},
		},
		{
			name: "trashed page still sits on the unscoped chain",
			input: core.FileParentInput{
				FileID: "file_1", Parent: core.FileParentTarget{ID: "page_f3_trashed"},
			},
			want: core.DocumentParentCycle,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := core.AssertValidFileParent(ctx, s, tc.input)
			assertDocumentRejection(t, err, tc.want)
		})
	}

	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open closed probe db: %v", err)
	}
	_ = closedDB.Close()
	closedStore := store.NewDocumentStore(closedDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	err = core.AssertValidFileParent(ctx, closedStore, core.FileParentInput{
		FileID: "file_1", Parent: core.FileParentTarget{ID: "page_f2"},
	})
	if err == nil {
		t.Fatalf("closed db file parent check error = %v", err)
	}
	if _, isRejection := core.AsDocumentParentError(err); isRejection {
		t.Fatalf("closed db error = %v, want raw store error", err)
	}
}
