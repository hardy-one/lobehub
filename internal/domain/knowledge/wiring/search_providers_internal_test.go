package wiring

import (
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestMapDocumentSearchHits(t *testing.T) {
	now := time.Now().UTC()
	kbID := "kb_1"
	fileID := "file_1"
	longContent := strings.Repeat("x", 305)
	rows := []store.DocumentSearchHit{
		{
			DocumentID: "docs_1", Score: 10, Title: stringPtr("Title"),
			Filename: stringPtr("ignored.md"), Content: stringPtr("short snippet"),
			KnowledgeBaseID: &kbID, FileID: &fileID, UpdatedAt: now,
		},
		{
			DocumentID: "docs_2", Score: 5, Filename: stringPtr("fallback.md"),
			Content: stringPtr(longContent), UpdatedAt: now,
		},
		{
			DocumentID: "docs_3", Score: 0, UpdatedAt: now,
		},
	}
	got := mapDocumentSearchHits(rows)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	if got[0].Relevance != 1 || got[1].Relevance != 2 || got[2].Relevance != 3 {
		t.Fatalf("relevance = %v/%v/%v, want 1/2/3",
			got[0].Relevance, got[1].Relevance, got[2].Relevance)
	}
	if got[0].Title != "Title" || got[0].Snippet != "short snippet" ||
		got[0].KnowledgeBaseID != "kb_1" || got[0].FileID == nil || *got[0].FileID != "file_1" ||
		!got[0].UpdatedAt.Equal(now) {
		t.Fatalf("hit 0 = %#v", got[0])
	}
	if got[1].Title != "fallback.md" ||
		got[1].Snippet != strings.Repeat("x", 300)+"..." ||
		got[1].KnowledgeBaseID != "" || got[1].FileID != nil {
		t.Fatalf("hit 1 = %#v", got[1])
	}
	if got[2].Title != "Untitled" || got[2].Snippet != "" {
		t.Fatalf("hit 2 = %#v", got[2])
	}
}
