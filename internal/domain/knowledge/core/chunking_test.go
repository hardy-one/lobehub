package core

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestParseChunkingRulesBaselineCases(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  ChunkingRules
	}{
		{
			name:  "single file type rule",
			input: "pdf=unstructured,default",
			want: ChunkingRules{
				"pdf": {ChunkingServiceUnstructured, ChunkingServiceDefault},
			},
		},
		{
			name:  "multiple file type rules",
			input: "pdf=unstructured,default;doc=doc2x,default;txt=default",
			want: ChunkingRules{
				"pdf": {ChunkingServiceUnstructured, ChunkingServiceDefault},
				"doc": {ChunkingServiceDoc2x, ChunkingServiceDefault},
				"txt": {ChunkingServiceDefault},
			},
		},
		{
			name:  "lowercases file types",
			input: "PDF=unstructured;DOC=doc2x",
			want: ChunkingRules{
				"pdf": {ChunkingServiceUnstructured},
				"doc": {ChunkingServiceDoc2x},
			},
		},
		{
			name:  "filters invalid service names",
			input: "pdf=unstructured,invalid,default,wrongservice",
			want: ChunkingRules{
				"pdf": {ChunkingServiceUnstructured, ChunkingServiceDefault},
			},
		},
		{
			name:  "empty input",
			input: "",
			want:  ChunkingRules{},
		},
		{
			name:  "skips invalid rule formats",
			input: "pdf=unstructured;invalid;doc=doc2x;=default;txt",
			want: ChunkingRules{
				"pdf": {ChunkingServiceUnstructured},
				"doc": {ChunkingServiceDoc2x},
			},
		},
		{
			name:  "trims service whitespace",
			input: "pdf= unstructured , default ;doc=doc2x",
			want: ChunkingRules{
				"pdf": {ChunkingServiceUnstructured, ChunkingServiceDefault},
				"doc": {ChunkingServiceDoc2x},
			},
		},
		{
			name:  "keeps duplicate services",
			input: "pdf=unstructured,default,unstructured",
			want: ChunkingRules{
				"pdf": {ChunkingServiceUnstructured, ChunkingServiceDefault, ChunkingServiceUnstructured},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseChunkingRules(tc.input)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseChunkingRules(%q) = %#v, want %#v", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseChunkingRulesEdgeCases(t *testing.T) {
	t.Run("ignores tokens after a second equals sign like destructuring split", func(t *testing.T) {
		got := ParseChunkingRules("pdf=unstructured=default")
		want := ChunkingRules{"pdf": {ChunkingServiceUnstructured}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("does not trim file type key and keeps unknown whitespace key", func(t *testing.T) {
		got := ParseChunkingRules(" PDF =unstructured")
		want := ChunkingRules{" pdf ": {ChunkingServiceUnstructured}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("stores an empty slice when every service is invalid", func(t *testing.T) {
		got := ParseChunkingRules("pdf=,")
		services, ok := got["pdf"]
		if !ok {
			t.Fatalf("expected pdf key in %#v", got)
		}
		if services == nil || len(services) != 0 {
			t.Fatalf("services = %#v, want non-nil empty slice", services)
		}
	})

	t.Run("later duplicate overrides earlier", func(t *testing.T) {
		got := ParseChunkingRules("pdf=doc2x;pdf=default")
		want := ChunkingRules{"pdf": {ChunkingServiceDefault}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})
}

func TestResolveChunkingServices(t *testing.T) {
	rules := ParseChunkingRules("PDF=unstructured,default;doc=doc2x,default;txt=default")

	cases := []struct {
		name     string
		fileType string
		want     []ChunkingService
	}{
		{"configured extension", "application/PDF", []ChunkingService{ChunkingServiceUnstructured, ChunkingServiceDefault}},
		{"unknown mime extension", "application/unknown", []ChunkingService{ChunkingServiceDefault}},
		{"plain mime pdf resolves configured pdf rule", "application/pdf", []ChunkingService{ChunkingServiceUnstructured, ChunkingServiceDefault}},
		{"multiple slashes uses last segment", "application/vnd.openxmlformats-officedocument/wordprocessingml.document", []ChunkingService{ChunkingServiceDefault}},
		{"empty file type", "", []ChunkingService{ChunkingServiceDefault}},
		{"trailing slash", "application/", []ChunkingService{ChunkingServiceDefault}},
		{"doc rule", "text/doc", []ChunkingService{ChunkingServiceDoc2x, ChunkingServiceDefault}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveChunkingServices(tc.fileType, rules)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ResolveChunkingServices(%q) = %#v, want %#v", tc.fileType, got, tc.want)
			}
		})
	}

	t.Run("matched empty rule suppresses default fallback", func(t *testing.T) {
		emptyRules := ParseChunkingRules("pdf=invalid")
		got := ResolveChunkingServices("application/pdf", emptyRules)
		if got == nil || len(got) != 0 {
			t.Fatalf("got %#v, want non-nil empty slice", got)
		}
	})

	t.Run("does not mutate rule slices", func(t *testing.T) {
		got := ResolveChunkingServices("application/pdf", rules)
		got[0] = ChunkingServiceDoc2x
		if rules["pdf"][0] != ChunkingServiceUnstructured {
			t.Fatalf("rules mutated: %#v", rules["pdf"])
		}
	})
}

func TestChunkingLoaderType(t *testing.T) {
	cases := []struct {
		filename string
		want     string
	}{
		{"Report.PDF", ChunkingLoaderTypePDF},
		{"slides.pptx", ChunkingLoaderTypePPT},
		{"notes.md", ChunkingLoaderTypeMarkdown},
		{"notes.mdx", ChunkingLoaderTypeMarkdown},
		{"main.go", ChunkingLoaderTypeCode},
		{"data.csv", ChunkingLoaderTypeCSV},
		{"Report.XLSX", ChunkingLoaderTypeExcel},
		{"report.final.DOC", ChunkingLoaderTypeDoc},
		{"report.final.DOCX", ChunkingLoaderTypeDocx},
		{"book.epub", ChunkingLoaderTypeEPUB},
		{"notebook.ipynb", ChunkingLoaderTypeIPYNB},
		{"paper.tex", ChunkingLoaderTypeLatex},
		{"script.py", ChunkingLoaderTypeText},
		{"archive.tar.gz", ""},
		{"/tmp/dir/Report.PDF", ChunkingLoaderTypePDF},
		{`C:\docs\slides.pptx`, ChunkingLoaderTypePPT},
		{"reportpdf", ""},
		{"export.signedcsv", ""},
		{"slidespptx", ""},
		{"draftdocx", ""},
		{"markdown", ""},
		{".pdf", ""},
		{"floor-plan.dwg", ""},
		{"photo.png", ""},
		{"legacy.xls", ""},
		{"no-extension", ""},
		{"trailing.", ""},
	}
	for _, tc := range cases {
		t.Run(tc.filename, func(t *testing.T) {
			if got := ChunkingLoaderType(tc.filename); got != tc.want {
				t.Fatalf("ChunkingLoaderType(%q) = %q, want %q", tc.filename, got, tc.want)
			}
		})
	}

	t.Run("supported language list precedes text list", func(t *testing.T) {
		if got := ChunkingLoaderType("notes.markdown"); got != ChunkingLoaderTypeCode {
			t.Fatalf("ChunkingLoaderType(notes.markdown) = %q, want code", got)
		}
		if got := ChunkingLoaderType("script.js"); got != ChunkingLoaderTypeCode {
			t.Fatalf("ChunkingLoaderType(script.js) = %q, want code", got)
		}
	})
}

func TestIsChunkingSupported(t *testing.T) {
	str := func(value string) *string { return &value }

	t.Run("rejects unknown extensions even when mime is generic or empty", func(t *testing.T) {
		if IsChunkingSupported("application/octet-stream", str("a.dwg")) {
			t.Fatal("a.dwg with octet-stream must not be chunking supported")
		}
		if IsChunkingSupported("", str("a.dwg")) {
			t.Fatal("a.dwg with empty mime must not be chunking supported")
		}
	})

	t.Run("follows filename registry rather than mime prefix", func(t *testing.T) {
		if !IsChunkingSupported("", str("data.xlsx")) {
			t.Fatal("data.xlsx must be supported")
		}
		if !IsChunkingSupported("video/mp2t", str("index.ts")) {
			t.Fatal("index.ts must be supported despite video/mp2t mime")
		}
		if !IsChunkingSupported("application/pdf", str("paper.pdf")) {
			t.Fatal("paper.pdf must be supported")
		}
	})

	t.Run("falls back to mime heuristic when name missing", func(t *testing.T) {
		if IsChunkingSupported("image/png", nil) {
			t.Fatal("image/png with no name must be unsupported")
		}
		if !IsChunkingSupported("application/pdf", nil) {
			t.Fatal("application/pdf with no name must be supported")
		}
		if !IsChunkingSupported("application/octet-stream", str("")) {
			t.Fatal("empty name falls back to mime heuristic")
		}
		if IsChunkingSupported("audio/mpeg", str("")) {
			t.Fatal("audio mime with empty name must be unsupported")
		}
	})
}

func TestMapDocumentChunks(t *testing.T) {
	items := []DocumentChunk{
		{ID: "elem-3", Metadata: map[string]any{"source": "test.txt"}, PageContent: "Third"},
		{ID: "elem-1", Metadata: map[string]any{"source": "test.txt"}, PageContent: "First"},
		{ID: "elem-2", Metadata: map[string]any{"page": 2}, PageContent: "Second"},
	}
	got := MapDocumentChunks(items)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	for index, chunk := range got {
		if chunk.Index != index {
			t.Fatalf("chunk[%d].Index = %d, want %d", index, chunk.Index, index)
		}
		if chunk.Type != ChunkItemTypeDocumentChunk {
			t.Fatalf("chunk[%d].Type = %q", index, chunk.Type)
		}
		if chunk.Text != items[index].PageContent {
			t.Fatalf("chunk[%d].Text = %q, want %q", index, chunk.Text, items[index].PageContent)
		}
		if chunk.ID != items[index].ID {
			t.Fatalf("chunk[%d].ID = %q, want %q", index, chunk.ID, items[index].ID)
		}
		if !reflect.DeepEqual(chunk.Metadata, items[index].Metadata) {
			t.Fatalf("chunk[%d].Metadata = %#v, want %#v", index, chunk.Metadata, items[index].Metadata)
		}
	}

	empty := MapDocumentChunks([]DocumentChunk{})
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty mapping = %#v, want non-nil empty slice", empty)
	}
}

func TestChunkingConstants(t *testing.T) {
	if MaxFileParseSize != 67_108_864 {
		t.Fatalf("MaxFileParseSize = %d, want 67108864", MaxFileParseSize)
	}
	wantMessage := "Files larger than 67108864 bytes cannot be parsed in memory"
	if FileParseSizeLimitErrorMessage != wantMessage {
		t.Fatalf("message = %q, want %q", FileParseSizeLimitErrorMessage, wantMessage)
	}
}

func TestIsSharedLimitFailure(t *testing.T) {
	wrap := func(err error) error { return fmt.Errorf("wrapped: %w", err) }

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"unrelated error", errors.New("boom"), false},
		{"input too large parse error", &FileParseError{Code: FileParseErrorCodeInputTooLarge, Message: "too big"}, true},
		{"parse failed is not shared", &FileParseError{Code: FileParseErrorCodeParseFailed, Message: "bad"}, false},
		{"output too large is not shared", &FileParseError{Code: FileParseErrorCodeOutputTooLarge}, false},
		{"zip expansion budget", &FileParseBudgetError{Reason: FileParseBudgetReasonZipExpansion, Limit: 1, Actual: 2}, true},
		{"sheet xml budget", &FileParseBudgetError{Reason: FileParseBudgetReasonSheetXML}, true},
		{"zip entries budget", &FileParseBudgetError{Reason: FileParseBudgetReasonZipEntries}, true},
		{"zip input budget", &FileParseBudgetError{Reason: FileParseBudgetReasonZipInput}, true},
		{"sheet cells is not shared", &FileParseBudgetError{Reason: FileParseBudgetReasonSheetCells}, false},
		{"wrapped input too large", wrap(&FileParseError{Code: FileParseErrorCodeInputTooLarge}), true},
		{
			"first recognized error decides (budget sheet-cells wraps input too large)",
			&FileParseBudgetError{
				Reason: FileParseBudgetReasonSheetCells,
				Cause:  &FileParseError{Code: FileParseErrorCodeInputTooLarge},
			},
			false,
		},
		{
			"first recognized error decides (parse failed wraps shared budget)",
			&FileParseError{
				Code:  FileParseErrorCodeParseFailed,
				Cause: &FileParseBudgetError{Reason: FileParseBudgetReasonZipExpansion},
			},
			false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsSharedLimitFailure(tc.err); got != tc.want {
				t.Fatalf("IsSharedLimitFailure(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}

	t.Run("depth guard matches baseline five-level cause walk", func(t *testing.T) {
		base := &FileParseError{Code: FileParseErrorCodeInputTooLarge}
		fourWraps := wrap(wrap(wrap(wrap(base))))
		if !IsSharedLimitFailure(fourWraps) {
			t.Fatal("four wrappers around INPUT_TOO_LARGE should still be detected")
		}
		fiveWraps := wrap(fourWraps)
		if IsSharedLimitFailure(fiveWraps) {
			t.Fatal("five wrappers around INPUT_TOO_LARGE exceed the baseline depth guard")
		}
	})
}

func TestChunkingErrorMessagesAndRetryable(t *testing.T) {
	budget := &FileParseBudgetError{Reason: FileParseBudgetReasonZipExpansion, Limit: 1, Actual: 2}
	if got := budget.Error(); got != "File exceeds the parse budget (zip-expansion): 2 > 1" {
		t.Fatalf("budget.Error() = %q", got)
	}
	if (&FileParseError{Code: FileParseErrorCodeQueueFull}).Retryable() != true {
		t.Fatal("QUEUE_FULL should be retryable")
	}
	if (&FileParseError{Code: FileParseErrorCodeQueueTimeout}).Retryable() != true {
		t.Fatal("QUEUE_TIMEOUT should be retryable")
	}
	if (&FileParseError{Code: FileParseErrorCodeParseFailed}).Retryable() != false {
		t.Fatal("PARSE_FAILED should not be retryable")
	}
	if (&FileParseError{Code: FileParseErrorCodeParseFailed, Message: "bad file"}).Error() != "bad file" {
		t.Fatal("FileParseError should prefer its message")
	}
	if (&FileParseError{Code: FileParseErrorCodeParseFailed}).Error() != "PARSE_FAILED" {
		t.Fatal("FileParseError without message should fall back to code")
	}
}
