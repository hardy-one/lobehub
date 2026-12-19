package store_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func testEmbeddingVector(seed float32) []float32 {
	values := make([]float32, store.EmbeddingVectorDimensions)
	for i := range values {
		values[i] = seed + float32(i%17)*0.25 - 2
	}
	return values
}

func requireChunkTexts(
	t *testing.T,
	records []store.ChunkRecord,
	want []string,
) {
	t.Helper()
	if len(records) != len(want) {
		t.Fatalf("chunk count = %d, want %d", len(records), len(want))
	}
	got := make(map[string]bool, len(records))
	for _, rec := range records {
		if rec.Text != nil {
			got[*rec.Text] = true
		}
	}
	for _, text := range want {
		if !got[text] {
			t.Fatalf("missing chunk text %q in %#v", text, got)
		}
	}
}
