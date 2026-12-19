package core

import (
	"context"
	"errors"
	"testing"
)

type fakeDocumentLookup struct {
	findCalls     []string
	ancestorCalls [][2]string
	parent        *DocumentParentRecord
	ancestorOf    map[string]bool
	findErr       error
	ancestorErr   error
}

func (f *fakeDocumentLookup) FindByID(_ context.Context, id string) (*DocumentParentRecord, error) {
	f.findCalls = append(f.findCalls, id)
	if f.findErr != nil {
		return nil, f.findErr
	}
	if f.parent != nil && f.parent.ID == id {
		copied := *f.parent
		return &copied, nil
	}
	return nil, nil
}

func (f *fakeDocumentLookup) IsAncestorOf(_ context.Context, ancestorID, nodeID string) (bool, error) {
	f.ancestorCalls = append(f.ancestorCalls, [2]string{ancestorID, nodeID})
	if f.ancestorErr != nil {
		return false, f.ancestorErr
	}
	return f.ancestorOf[ancestorID+">"+nodeID], nil
}

type fakeFileParentLookup struct {
	calls   [][2]string
	onChain map[string]bool
	err     error
}

func (f *fakeFileParentLookup) IsFileOnParentChain(_ context.Context, fileID, nodeID string) (bool, error) {
	f.calls = append(f.calls, [2]string{fileID, nodeID})
	if f.err != nil {
		return false, f.err
	}
	return f.onChain[fileID+">"+nodeID], nil
}

func TestAssertValidDocumentParent(t *testing.T) {
	ctx := context.Background()

	t.Run("accepts a folder in the same library", func(t *testing.T) {
		lookup := &fakeDocumentLookup{parent: &DocumentParentRecord{
			ID: "docs_folder", FileType: CustomFolderFileType, KnowledgeBaseID: "kb_1",
		}}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			KnowledgeBaseID: "kb_1",
			ParentID:        "docs_folder",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(lookup.ancestorCalls) != 0 {
			t.Fatalf("ancestor check should be skipped without documentId: %v", lookup.ancestorCalls)
		}
	})

	t.Run("rejects a parent that is the document itself without lookup", func(t *testing.T) {
		lookup := &fakeDocumentLookup{}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_self", KnowledgeBaseID: "kb_1", ParentID: "docs_self",
		})
		assertParentError(t, err, DocumentParentSelf, "docs_self")
		if len(lookup.findCalls) != 0 {
			t.Fatalf("findById should not be called, got %v", lookup.findCalls)
		}
	})

	t.Run("rejects a parent row that does not exist", func(t *testing.T) {
		lookup := &fakeDocumentLookup{}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			KnowledgeBaseID: "kb_1", ParentID: "docs_gone",
		})
		assertParentError(t, err, DocumentParentNotFound, "docs_gone")
		if len(lookup.ancestorCalls) != 0 {
			t.Fatalf("ancestor check should be skipped, got %v", lookup.ancestorCalls)
		}
	})

	t.Run("rejects a parent from another library and short-circuits", func(t *testing.T) {
		lookup := &fakeDocumentLookup{parent: &DocumentParentRecord{
			ID: "docs_other", FileType: CustomDocumentFileType, KnowledgeBaseID: "kb_2",
		}}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_child", KnowledgeBaseID: "kb_1", ParentID: "docs_other",
		})
		assertParentError(t, err, DocumentParentOutsideKnowledgeBase, "docs_other")
		if len(lookup.ancestorCalls) != 0 {
			t.Fatalf("ancestor check should be skipped, got %v", lookup.ancestorCalls)
		}
	})

	t.Run("rejects a leaf holding a library document", func(t *testing.T) {
		lookup := &fakeDocumentLookup{parent: &DocumentParentRecord{
			ID: "docs_leaf", FileType: CustomDocumentFileType, KnowledgeBaseID: "kb_1",
		}}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_child", KnowledgeBaseID: "kb_1", ParentID: "docs_leaf",
		})
		assertParentError(t, err, DocumentParentNotFolder, "docs_leaf")
		if len(lookup.ancestorCalls) != 0 {
			t.Fatalf("ancestor check should be skipped, got %v", lookup.ancestorCalls)
		}
	})

	t.Run("rejects a move under the document's own descendant", func(t *testing.T) {
		lookup := &fakeDocumentLookup{
			parent: &DocumentParentRecord{
				ID: "docs_child", FileType: CustomFolderFileType, KnowledgeBaseID: "kb_1",
			},
			ancestorOf: map[string]bool{"docs_parent>docs_child": true},
		}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_parent", KnowledgeBaseID: "kb_1", ParentID: "docs_child",
		})
		assertParentError(t, err, DocumentParentCycle, "docs_child")
		if len(lookup.ancestorCalls) != 1 || lookup.ancestorCalls[0] != [2]string{"docs_parent", "docs_child"} {
			t.Fatalf("ancestor calls = %v, want [[docs_parent docs_child]]", lookup.ancestorCalls)
		}
	})

	t.Run("lets a standalone page nest under another page", func(t *testing.T) {
		lookup := &fakeDocumentLookup{parent: &DocumentParentRecord{
			ID: "docs_page", FileType: CustomDocumentFileType, KnowledgeBaseID: "",
		}}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			KnowledgeBaseID: "", ParentID: "docs_page",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("standalone page in knowledge base needs folder", func(t *testing.T) {
		lookup := &fakeDocumentLookup{parent: &DocumentParentRecord{
			ID: "docs_page", FileType: CustomDocumentFileType, KnowledgeBaseID: "",
		}}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			KnowledgeBaseID: "kb_1", ParentID: "docs_page",
		})
		assertParentError(t, err, DocumentParentOutsideKnowledgeBase, "docs_page")
	})

	t.Run("lets an uploaded file's page move into a library folder", func(t *testing.T) {
		lookup := &fakeDocumentLookup{parent: &DocumentParentRecord{
			ID: "docs_folder", FileType: CustomFolderFileType, KnowledgeBaseID: "kb_1",
		}}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_pdf_page", FileBacked: true, KnowledgeBaseID: "", ParentID: "docs_folder",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(lookup.findCalls) != 1 || lookup.findCalls[0] != "docs_folder" {
			t.Fatalf("find calls = %v, want [docs_folder]", lookup.findCalls)
		}
	})

	t.Run("still refuses a self or looping parent for an uploaded file's page", func(t *testing.T) {
		lookup := &fakeDocumentLookup{
			parent: &DocumentParentRecord{
				ID: "docs_folder", FileType: CustomFolderFileType, KnowledgeBaseID: "kb_1",
			},
			ancestorOf: map[string]bool{"docs_pdf_page>docs_folder": true},
		}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_pdf_page", FileBacked: true, KnowledgeBaseID: "", ParentID: "docs_pdf_page",
		})
		assertParentError(t, err, DocumentParentSelf, "docs_pdf_page")
		if len(lookup.findCalls) != 0 {
			t.Fatalf("self should short-circuit before find, got %v", lookup.findCalls)
		}

		err = AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_pdf_page", FileBacked: true, KnowledgeBaseID: "", ParentID: "docs_folder",
		})
		assertParentError(t, err, DocumentParentCycle, "docs_folder")
	})

	t.Run("keeps the library rule for a library note even though it is file-backed", func(t *testing.T) {
		lookup := &fakeDocumentLookup{parent: &DocumentParentRecord{
			ID: "docs_other", FileType: CustomFolderFileType, KnowledgeBaseID: "kb_2",
		}}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_note", FileBacked: true, KnowledgeBaseID: "kb_1", ParentID: "docs_other",
		})
		assertParentError(t, err, DocumentParentOutsideKnowledgeBase, "docs_other")
	})

	t.Run("library folder requirement applies to file-backed library notes", func(t *testing.T) {
		lookup := &fakeDocumentLookup{parent: &DocumentParentRecord{
			ID: "docs_leaf", FileType: CustomDocumentFileType, KnowledgeBaseID: "kb_1",
		}}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_note", FileBacked: true, KnowledgeBaseID: "kb_1", ParentID: "docs_leaf",
		})
		assertParentError(t, err, DocumentParentNotFolder, "docs_leaf")
	})

	t.Run("propagates lookup errors", func(t *testing.T) {
		findErr := errors.New("db unavailable")
		lookup := &fakeDocumentLookup{findErr: findErr}
		err := AssertValidDocumentParent(ctx, lookup, DocumentParentInput{ParentID: "docs_x"})
		if !errors.Is(err, findErr) {
			t.Fatalf("err = %v, want %v", err, findErr)
		}

		ancestorErr := errors.New("cycle query failed")
		lookup = &fakeDocumentLookup{
			parent:      &DocumentParentRecord{ID: "docs_folder", FileType: CustomFolderFileType},
			ancestorErr: ancestorErr,
		}
		err = AssertValidDocumentParent(ctx, lookup, DocumentParentInput{
			DocumentID: "docs_child", ParentID: "docs_folder",
		})
		if !errors.Is(err, ancestorErr) {
			t.Fatalf("err = %v, want %v", err, ancestorErr)
		}
	})
}

func TestAssertValidFileParent(t *testing.T) {
	ctx := context.Background()

	t.Run("accepts a folder that is not the file's own page", func(t *testing.T) {
		lookup := &fakeFileParentLookup{}
		err := AssertValidFileParent(ctx, lookup, FileParentInput{
			FileID: "file_pdf",
			Parent: FileParentTarget{FileID: "", ID: "docs_folder"},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(lookup.calls) != 1 || lookup.calls[0] != [2]string{"file_pdf", "docs_folder"} {
			t.Fatalf("calls = %v, want [[file_pdf docs_folder]]", lookup.calls)
		}
	})

	t.Run("refuses filing a file under its own page without lookup", func(t *testing.T) {
		lookup := &fakeFileParentLookup{}
		err := AssertValidFileParent(ctx, lookup, FileParentInput{
			FileID: "file_note",
			Parent: FileParentTarget{FileID: "file_note", ID: "docs_note"},
		})
		assertParentError(t, err, DocumentParentSelf, "docs_note")
		if len(lookup.calls) != 0 {
			t.Fatalf("lookup should not be called, got %v", lookup.calls)
		}
	})

	t.Run("refuses filing a file under something below its own page", func(t *testing.T) {
		lookup := &fakeFileParentLookup{onChain: map[string]bool{"file_note>docs_child": true}}
		err := AssertValidFileParent(ctx, lookup, FileParentInput{
			FileID: "file_note",
			Parent: FileParentTarget{FileID: "", ID: "docs_child"},
		})
		assertParentError(t, err, DocumentParentCycle, "docs_child")
		if len(lookup.calls) != 1 {
			t.Fatalf("lookup calls = %d, want 1", len(lookup.calls))
		}
	})

	t.Run("propagates lookup errors", func(t *testing.T) {
		lookup := &fakeFileParentLookup{err: errors.New("boom")}
		err := AssertValidFileParent(ctx, lookup, FileParentInput{
			FileID: "file_note",
			Parent: FileParentTarget{FileID: "", ID: "docs_child"},
		})
		if err == nil || err.Error() != "boom" {
			t.Fatalf("err = %v, want boom", err)
		}
	})
}

func assertParentError(t *testing.T, err error, code DocumentParentRejection, parentID string) {
	t.Helper()
	target, ok := AsDocumentParentError(err)
	if !ok {
		t.Fatalf("err = %v (%T), want *DocumentParentError", err, err)
	}
	if target.Code != code {
		t.Fatalf("error code = %q, want %q", target.Code, code)
	}
	if target.ParentID != parentID {
		t.Fatalf("parent id = %q, want %q", target.ParentID, parentID)
	}
	if err.Error() != string(code) {
		t.Fatalf("message = %q, want %q", err.Error(), string(code))
	}
	if !IsDocumentParentRejection(err, code) {
		t.Fatalf("IsDocumentParentRejection(%v, %q) = false", err, code)
	}
}
