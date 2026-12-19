package core_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// TestExportedChunkAPIFromExternalPackage verifies the chunking rules, loader
// routing, mapping and shared-limit helpers are usable from another package.
func TestExportedChunkAPIFromExternalPackage(t *testing.T) {
	rules := core.ParseChunkingRules("pdf=unstructured,default")
	services := core.ResolveChunkingServices("application/pdf", rules)
	if len(services) != 2 || services[0] != core.ChunkingServiceUnstructured || services[1] != core.ChunkingServiceDefault {
		t.Fatalf("unexpected services: %#v", services)
	}
	if got := core.ChunkingLoaderType("report.PDF"); got != core.ChunkingLoaderTypePDF {
		t.Fatalf("loader type = %q", got)
	}
	name := "a.dwg"
	if core.IsChunkingSupported("application/octet-stream", &name) {
		t.Fatal("dwg should not be supported")
	}
	if core.MaxFileParseSize != 64*1024*1024 {
		t.Fatalf("MaxFileParseSize = %d", core.MaxFileParseSize)
	}
	if !core.IsSharedLimitFailure(&core.FileParseError{Code: core.FileParseErrorCodeInputTooLarge}) {
		t.Fatal("INPUT_TOO_LARGE should be a shared limit failure")
	}
	chunks := core.MapDocumentChunks([]core.DocumentChunk{{ID: "c1", PageContent: "hello"}})
	if len(chunks) != 1 || chunks[0].Type != core.ChunkItemTypeDocumentChunk || chunks[0].Text != "hello" {
		t.Fatalf("unexpected chunks: %#v", chunks)
	}
}
