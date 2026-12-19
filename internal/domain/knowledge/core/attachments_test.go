package core

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakeAttachmentLookup struct {
	mu      sync.Mutex
	calls   int
	ids     []string
	scope   FileAccessScope
	records []AttachmentFileRecord
	err     error
}

func (f *fakeAttachmentLookup) FindByIDs(
	ctx context.Context,
	ids []string,
	scope FileAccessScope,
) ([]AttachmentFileRecord, error) {
	f.mu.Lock()
	f.calls++
	f.ids = append([]string(nil), ids...)
	f.scope = scope
	f.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.records, nil
}

func (f *fakeAttachmentLookup) snapshot() (int, []string, FileAccessScope) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, append([]string(nil), f.ids...), f.scope
}

type fakeURLAccessor struct {
	mu          sync.Mutex
	accessCalls []AttachmentFileRecord
	fullCalls   []string
	accessFn    func(ctx context.Context, file AttachmentFileRecord) (string, error)
	fullFn      func(ctx context.Context, storedURL string) (string, error)
}

func (f *fakeURLAccessor) GetFileAccessURL(
	ctx context.Context,
	file AttachmentFileRecord,
) (string, error) {
	f.mu.Lock()
	f.accessCalls = append(f.accessCalls, file)
	fn := f.accessFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, file)
	}
	return "", nil
}

func (f *fakeURLAccessor) GetFullFileURL(ctx context.Context, storedURL string) (string, error) {
	f.mu.Lock()
	f.fullCalls = append(f.fullCalls, storedURL)
	fn := f.fullFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, storedURL)
	}
	return "", nil
}

func (f *fakeURLAccessor) calls() ([]AttachmentFileRecord, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]AttachmentFileRecord(nil), f.accessCalls...),
		append([]string(nil), f.fullCalls...)
}

type parserCall struct {
	fileID string
	scope  FileAccessScope
}

type fakeDocumentParser struct {
	mu      sync.Mutex
	calls   []parserCall
	parseFn func(ctx context.Context, fileID string, scope FileAccessScope) (*AttachmentParsedDocument, error)
}

func (f *fakeDocumentParser) ParseFile(
	ctx context.Context,
	fileID string,
	scope FileAccessScope,
) (*AttachmentParsedDocument, error) {
	f.mu.Lock()
	f.calls = append(f.calls, parserCall{fileID: fileID, scope: scope})
	fn := f.parseFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, fileID, scope)
	}
	return &AttachmentParsedDocument{}, nil
}

func (f *fakeDocumentParser) recorded() []parserCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]parserCall(nil), f.calls...)
}

func TestResolveAttachmentMetadataMatchesBaseline(t *testing.T) {
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{{
		ID:       "file_historical",
		FileType: "application/pdf",
		Name:     "report.pdf",
		Size:     int64Ptr(42),
		URL:      "tasks/report.pdf",
	}}}
	accessor := &fakeURLAccessor{
		fullFn: func(context.Context, string) (string, error) {
			return "https://storage.example.com/tasks/report.pdf?X-Amz-Signature=current", nil
		},
	}
	builder := NewFileProxyURLBuilder("", "https://app.lobehub.com")

	result, err := ResolveAttachmentMetadata(
		context.Background(),
		ResolveAttachmentMetadataInput{
			FileIDs: []string{"file_historical"},
			Scope:   OrdinaryFileAccessScope(),
		},
		lookup,
		accessor,
		builder,
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []ChatFileItem{{
		DownloadURL: "https://app.lobehub.com/f/file_historical",
		FileType:    "application/pdf",
		ID:          "file_historical",
		Name:        "report.pdf",
		Size:        42,
		URL:         "https://storage.example.com/tasks/report.pdf?X-Amz-Signature=current",
	}}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %+v, want %+v", result, want)
	}
	calls, ids, scope := lookup.snapshot()
	if calls != 1 || !reflect.DeepEqual(ids, []string{"file_historical"}) || !reflect.DeepEqual(scope, OrdinaryFileAccessScope()) {
		t.Fatalf("lookup calls=%d ids=%v scope=%+v", calls, ids, scope)
	}
	accessCalls, fullCalls := accessor.calls()
	if len(accessCalls) != 0 {
		t.Fatalf("unexpected getFileAccessUrl calls: %+v", accessCalls)
	}
	if !reflect.DeepEqual(fullCalls, []string{"tasks/report.pdf"}) {
		t.Fatalf("full calls = %v", fullCalls)
	}
}

func TestResolveAttachmentMetadataScopePropagation(t *testing.T) {
	scope := AgentShareFileAccessScopeWithTopic("share-1", "visitor-1", "topic-1")
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{{
		ID:       "file-visitor",
		FileType: "image/png",
		Name:     "cat.png",
		Size:     int64Ptr(42),
		URL:      "agent-share/cat.png",
	}}}
	accessor := &fakeURLAccessor{
		fullFn: func(context.Context, string) (string, error) {
			return "https://storage.example.com/agent-share/cat.png?sig=1", nil
		},
	}
	builder := NewFileProxyURLBuilder("https://lobehub.com/", "https://app.lobehub.com")

	result, err := ResolveAttachmentMetadata(
		context.Background(),
		ResolveAttachmentMetadataInput{
			FileIDs: []string{"file-visitor"},
			Scope:   scope,
		},
		lookup,
		accessor,
		builder,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("result = %+v", result)
	}
	if result[0].DownloadURL != "https://lobehub.com/f/file-visitor" {
		t.Fatalf("downloadUrl = %q", result[0].DownloadURL)
	}
	if result[0].URL != "https://storage.example.com/agent-share/cat.png?sig=1" {
		t.Fatalf("url = %q", result[0].URL)
	}
	_, ids, gotScope := lookup.snapshot()
	if !reflect.DeepEqual(ids, []string{"file-visitor"}) {
		t.Fatalf("lookup ids = %v", ids)
	}
	if !reflect.DeepEqual(gotScope, scope) {
		t.Fatalf("scope = %+v, want %+v", gotScope, scope)
	}
}

func TestResolveAttachmentMetadataSignURLsFalseSkipsAccessor(t *testing.T) {
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{{
		ID:       "file_1",
		FileType: "application/pdf",
		Name:     "doc.pdf",
		Size:     int64Ptr(10),
		URL:      "tasks/doc.pdf",
	}}}
	accessor := &fakeURLAccessor{
		fullFn: func(context.Context, string) (string, error) {
			t.Fatal("GetFullFileURL must not be called when signUrls=false")
			return "", nil
		},
	}
	result, err := ResolveAttachmentMetadata(
		context.Background(),
		ResolveAttachmentMetadataInput{
			FileIDs:  []string{"file_1"},
			Scope:    OrdinaryFileAccessScope(),
			SignURLs: boolPtr(false),
		},
		lookup,
		accessor,
		NewFileProxyURLBuilder("", "https://app.lobehub.com"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].URL != "tasks/doc.pdf" || result[0].DownloadURL != "https://app.lobehub.com/f/file_1" {
		t.Fatalf("result = %+v", result)
	}
	_, fullCalls := accessor.calls()
	if len(fullCalls) != 0 {
		t.Fatalf("full calls = %v", fullCalls)
	}

	// signUrls=false permits a nil accessor entirely.
	result, err = ResolveAttachmentMetadata(
		context.Background(),
		ResolveAttachmentMetadataInput{
			FileIDs:  []string{"file_1"},
			Scope:    OrdinaryFileAccessScope(),
			SignURLs: boolPtr(false),
		},
		lookup,
		nil,
		NewFileProxyURLBuilder("", "https://app.lobehub.com"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if result[0].URL != "tasks/doc.pdf" {
		t.Fatalf("nil accessor url = %q", result[0].URL)
	}
}

func TestResolveAttachmentMetadataDefaultsOrderAndDedupe(t *testing.T) {
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{
		{ID: "a", URL: "files/a", FileType: "", Name: "", Size: nil},
		{ID: "b", URL: "files/b", FileType: "text/plain", Name: "b.txt", Size: int64Ptr(7)},
	}}
	accessor := &fakeURLAccessor{}
	result, err := ResolveAttachmentMetadata(
		context.Background(),
		ResolveAttachmentMetadataInput{
			FileIDs: []string{"missing", "b", "a", "b"},
			Scope:   OrdinaryFileAccessScope(),
		},
		lookup,
		accessor,
		NewFileProxyURLBuilder("", "https://app.lobehub.com"),
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []ChatFileItem{
		{
			DownloadURL: "https://app.lobehub.com/f/b",
			FileType:    "text/plain",
			ID:          "b",
			Name:        "b.txt",
			Size:        7,
			URL:         "files/b",
		},
		{
			DownloadURL: "https://app.lobehub.com/f/a",
			FileType:    "application/octet-stream",
			ID:          "a",
			Name:        "file",
			Size:        0,
			URL:         "files/a",
		},
	}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %+v, want %+v", result, want)
	}
	_, ids, _ := lookup.snapshot()
	if !reflect.DeepEqual(ids, []string{"missing", "b", "a"}) {
		t.Fatalf("deduped ids = %v", ids)
	}
	// GetFullFileURL returned "" -> fallback to stored file.url.
	_, fullCalls := accessor.calls()
	if len(fullCalls) != 2 || !slices.Contains(fullCalls, "files/a") || !slices.Contains(fullCalls, "files/b") {
		t.Fatalf("full calls = %v", fullCalls)
	}
}

func TestResolveAttachmentMetadataEdgeCases(t *testing.T) {
	scope := OrdinaryFileAccessScope()
	builder := NewFileProxyURLBuilder("", "https://app.lobehub.com")

	t.Run("empty input short-circuits", func(t *testing.T) {
		lookup := &fakeAttachmentLookup{}
		result, err := ResolveAttachmentMetadata(
			context.Background(),
			ResolveAttachmentMetadataInput{FileIDs: nil, Scope: scope},
			lookup,
			nil,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		if result == nil || len(result) != 0 {
			t.Fatalf("result = %#v", result)
		}
		if calls, _, _ := lookup.snapshot(); calls != 0 {
			t.Fatalf("lookup calls = %d", calls)
		}
	})

	t.Run("invalid scope is rejected before lookup", func(t *testing.T) {
		lookup := &fakeAttachmentLookup{}
		_, err := ResolveAttachmentMetadata(
			context.Background(),
			ResolveAttachmentMetadataInput{FileIDs: []string{"file_1"}},
			lookup,
			&fakeURLAccessor{},
			builder,
		)
		if !errors.Is(err, ErrInvalidFileAccessScope) {
			t.Fatalf("err = %v", err)
		}
		if calls, _, _ := lookup.snapshot(); calls != 0 {
			t.Fatalf("lookup calls = %d", calls)
		}
	})

	t.Run("no records returns empty", func(t *testing.T) {
		lookup := &fakeAttachmentLookup{}
		result, err := ResolveAttachmentMetadata(
			context.Background(),
			ResolveAttachmentMetadataInput{FileIDs: []string{"missing"}, Scope: scope},
			lookup,
			&fakeURLAccessor{},
			builder,
		)
		if err != nil {
			t.Fatal(err)
		}
		if result == nil || len(result) != 0 {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("nil ports", func(t *testing.T) {
		input := ResolveAttachmentMetadataInput{FileIDs: []string{"file_1"}, Scope: scope}
		if _, err := ResolveAttachmentMetadata(context.Background(), input, nil, &fakeURLAccessor{}, builder); !errors.Is(err, ErrAttachmentFileLookupRequired) {
			t.Fatalf("planned lookup nil err = %v", err)
		}
		if _, err := ResolveAttachmentMetadata(context.Background(), input, &fakeAttachmentLookup{}, &fakeURLAccessor{}, nil); !errors.Is(err, ErrFileProxyURLBuilderRequired) {
			t.Fatalf("builder nil err = %v", err)
		}
		if _, err := ResolveAttachmentMetadata(context.Background(), input, &fakeAttachmentLookup{}, nil, builder); !errors.Is(err, ErrFileURLAccessorRequired) {
			t.Fatalf("accessor nil err = %v", err)
		}
	})

	t.Run("lookup error propagates", func(t *testing.T) {
		boom := errors.New("lookup failed")
		lookup := &fakeAttachmentLookup{err: boom}
		_, err := ResolveAttachmentMetadata(
			context.Background(),
			ResolveAttachmentMetadataInput{FileIDs: []string{"file_1"}, Scope: scope},
			lookup,
			&fakeURLAccessor{},
			builder,
		)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("accessor error propagates", func(t *testing.T) {
		boom := errors.New("sign failed")
		lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{{ID: "file_1", URL: "files/1"}}}
		accessor := &fakeURLAccessor{
			fullFn: func(context.Context, string) (string, error) { return "", boom },
		}
		_, err := ResolveAttachmentMetadata(
			context.Background(),
			ResolveAttachmentMetadataInput{FileIDs: []string{"file_1"}, Scope: scope},
			lookup,
			accessor,
			builder,
		)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("pre-canceled context does not call lookup", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		lookup := &fakeAttachmentLookup{}
		_, err := ResolveAttachmentMetadata(
			ctx,
			ResolveAttachmentMetadataInput{FileIDs: []string{"file_1"}, Scope: scope},
			lookup,
			&fakeURLAccessor{},
			builder,
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		if calls, _, _ := lookup.snapshot(); calls != 0 {
			t.Fatalf("lookup calls = %d", calls)
		}
	})
}

func TestResolveAttachmentsByFileIDsAgentShareImage(t *testing.T) {
	scope := AgentShareFileAccessScope("share-1", "visitor-1")
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{{
		ID:       "file-visitor",
		FileType: "image/png",
		Name:     "cat.png",
		Size:     int64Ptr(42),
		URL:      "agent-share/cat.png",
	}}}
	accessor := &fakeURLAccessor{
		accessFn: func(_ context.Context, file AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/" + file.ID, nil
		},
	}
	parser := &fakeDocumentParser{}

	result, err := ResolveAttachmentsByFileIDs(
		context.Background(),
		ResolveAttachmentsInput{FileIDs: []string{"file-visitor"}, Scope: scope},
		lookup,
		accessor,
		parser,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.OrderedFileIDs, []string{"file-visitor"}) {
		t.Fatalf("ordered = %v", result.OrderedFileIDs)
	}
	wantImages := []ChatImageItem{{
		Alt:      "cat.png",
		ID:       "file-visitor",
		MimeType: "image/png",
		URL:      "https://app.lobehub.com/f/file-visitor",
	}}
	if !reflect.DeepEqual(result.ImageList, wantImages) {
		t.Fatalf("images = %+v, want %+v", result.ImageList, wantImages)
	}
	if len(result.FileList) != 0 || len(result.VideoList) != 0 || len(result.AudioList) != 0 || len(result.Warnings) != 0 {
		t.Fatalf("unexpected lists: %+v", result)
	}
	calls, ids, gotScope := lookup.snapshot()
	if calls != 1 || !reflect.DeepEqual(ids, []string{"file-visitor"}) {
		t.Fatalf("lookup calls=%d ids=%v", calls, ids)
	}
	if !reflect.DeepEqual(gotScope, scope) {
		t.Fatalf("scope = %+v, want %+v", gotScope, scope)
	}
	if len(parser.recorded()) != 0 {
		t.Fatalf("parser must not run for images: %+v", parser.recorded())
	}
}

func TestResolveAttachmentsByFileIDsPassesScopeToParser(t *testing.T) {
	scope := AgentShareFileAccessScope("share-1", "visitor-1")
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{{
		ID:       "file-visitor-pdf",
		FileType: "application/pdf",
		Name:     "report.pdf",
		Size:     int64Ptr(42),
		URL:      "agent-share/report.pdf",
	}}}
	accessor := &fakeURLAccessor{
		accessFn: func(context.Context, AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/file-visitor-pdf", nil
		},
	}
	parser := &fakeDocumentParser{
		parseFn: func(context.Context, string, FileAccessScope) (*AttachmentParsedDocument, error) {
			return &AttachmentParsedDocument{Content: stringPtr("Visitor report")}, nil
		},
	}

	result, err := ResolveAttachmentsByFileIDs(
		context.Background(),
		ResolveAttachmentsInput{FileIDs: []string{"file-visitor-pdf"}, Scope: scope},
		lookup,
		accessor,
		parser,
	)
	if err != nil {
		t.Fatal(err)
	}
	parseCalls := parser.recorded()
	if len(parseCalls) != 1 || parseCalls[0].fileID != "file-visitor-pdf" || !reflect.DeepEqual(parseCalls[0].scope, scope) {
		t.Fatalf("parser calls = %+v", parseCalls)
	}
	if len(result.FileList) != 1 {
		t.Fatalf("fileList = %+v", result.FileList)
	}
	item := result.FileList[0]
	if item.ID != "file-visitor-pdf" || item.Content == nil || *item.Content != "Visitor report" {
		t.Fatalf("file item = %+v", item)
	}
	if item.Name != "report.pdf" || item.FileType != "application/pdf" || item.Size != 42 || item.URL != "https://app.lobehub.com/f/file-visitor-pdf" {
		t.Fatalf("file item defaults = %+v", item)
	}
}

func TestResolveAttachmentsByFileIDsOriginalCharCount(t *testing.T) {
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{{
		ID:       "file-big",
		FileType: "text/csv",
		Name:     "big.csv",
		Size:     int64Ptr(42),
		URL:      "files/big.csv",
	}}}
	accessor := &fakeURLAccessor{
		accessFn: func(context.Context, AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/file-big", nil
		},
	}
	parser := &fakeDocumentParser{
		parseFn: func(context.Context, string, FileAccessScope) (*AttachmentParsedDocument, error) {
			return &AttachmentParsedDocument{
				Content:  stringPtr("head"),
				Metadata: map[string]any{"originalCharCount": 9_000_000, "truncated": true},
			}, nil
		},
	}

	result, err := ResolveAttachmentsByFileIDs(
		context.Background(),
		ResolveAttachmentsInput{FileIDs: []string{"file-big"}, Scope: OrdinaryFileAccessScope()},
		lookup,
		accessor,
		parser,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.FileList) != 1 {
		t.Fatalf("fileList = %+v", result.FileList)
	}
	item := result.FileList[0]
	if item.OriginalCharCount == nil || *item.OriginalCharCount != 9_000_000 {
		t.Fatalf("originalCharCount = %v", item.OriginalCharCount)
	}
	if item.Content == nil || *item.Content != "head" {
		t.Fatalf("content = %v", item.Content)
	}
}

func TestResolveAttachmentsByFileIDsPromptCacheURLRegression(t *testing.T) {
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{
		{ID: "file-image", FileType: "image/png", Name: "chart.png", Size: int64Ptr(42), URL: "files/c.png"},
		{ID: "file-doc", FileType: "text/plain", Name: "notes.txt", Size: int64Ptr(42), URL: "files/n.txt"},
	}}
	accessor := &fakeURLAccessor{
		accessFn: func(_ context.Context, file AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/" + file.ID, nil
		},
		fullFn: func(context.Context, string) (string, error) {
			t.Fatal("resolveAttachmentsByFileIds must use getFileAccessUrl, not signed storage URLs")
			return "", nil
		},
	}
	parser := &fakeDocumentParser{
		parseFn: func(context.Context, string, FileAccessScope) (*AttachmentParsedDocument, error) {
			return &AttachmentParsedDocument{Content: stringPtr("notes")}, nil
		},
	}

	result, err := ResolveAttachmentsByFileIDs(
		context.Background(),
		ResolveAttachmentsInput{FileIDs: []string{"file-image", "file-doc"}, Scope: OrdinaryFileAccessScope()},
		lookup,
		accessor,
		parser,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.ImageList[0].URL; got != "https://app.lobehub.com/f/file-image" {
		t.Fatalf("image url = %q", got)
	}
	if got := result.FileList[0].URL; got != "https://app.lobehub.com/f/file-doc" {
		t.Fatalf("file url = %q", got)
	}
	_, fullCalls := accessor.calls()
	if len(fullCalls) != 0 {
		t.Fatalf("unexpected full URL calls = %v", fullCalls)
	}
}

func TestResolveAttachmentsByFileIDsMediaClassificationAndDefaults(t *testing.T) {
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{
		{ID: "img", FileType: "image/svg+xml", Name: "", URL: "files/img"},
		{ID: "vid", FileType: "video/mp4", Name: "", URL: "files/vid"},
		{ID: "aud", FileType: "audio/mp4", Name: "", URL: "files/aud", Metadata: map[string]any{
			"codec":      "aac",
			"durationMs": 1500.2,
			"mimeType":   "audio/x-custom",
			"transcript": "private",
		}},
		{ID: "aud2", FileType: "audio/mpeg", Name: "clip.mp3", URL: "files/aud2", Metadata: map[string]any{
			"codec":      42,
			"durationMs": -1,
			"mimeType":   42,
		}},
		{ID: "doc", FileType: "", Name: "", Size: nil, URL: "files/doc"},
	}}
	accessor := &fakeURLAccessor{
		accessFn: func(_ context.Context, file AttachmentFileRecord) (string, error) {
			if file.ID == "doc" {
				return "", nil // falls back to file.url
			}
			return "https://app.lobehub.com/f/" + file.ID, nil
		},
	}
	parser := &fakeDocumentParser{}

	result, err := ResolveAttachmentsByFileIDs(
		context.Background(),
		ResolveAttachmentsInput{
			FileIDs: []string{"img", "vid", "aud", "aud2", "doc"},
			Scope:   OrdinaryFileAccessScope(),
		},
		lookup,
		accessor,
		parser,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.OrderedFileIDs, []string{"img", "vid", "aud", "aud2", "doc"}) {
		t.Fatalf("ordered = %v", result.OrderedFileIDs)
	}
	wantImages := []ChatImageItem{{
		Alt:      "image",
		ID:       "img",
		MimeType: "image/svg+xml",
		URL:      "https://app.lobehub.com/f/img",
	}}
	if !reflect.DeepEqual(result.ImageList, wantImages) {
		t.Fatalf("images = %+v", result.ImageList)
	}
	wantVideos := []ChatVideoItem{{
		Alt: "video",
		ID:  "vid",
		URL: "https://app.lobehub.com/f/vid",
	}}
	if !reflect.DeepEqual(result.VideoList, wantVideos) {
		t.Fatalf("videos = %+v", result.VideoList)
	}
	wantAudio := []ChatAudioItem{
		{
			Alt:        "audio",
			Codec:      stringPtr("aac"),
			DurationMs: floatPtr(1501),
			ID:         "aud",
			MimeType:   "audio/x-custom",
			URL:        "https://app.lobehub.com/f/aud",
		},
		{
			Alt:      "clip.mp3",
			ID:       "aud2",
			MimeType: "audio/mpeg",
			URL:      "https://app.lobehub.com/f/aud2",
		},
	}
	if !reflect.DeepEqual(result.AudioList, wantAudio) {
		t.Fatalf("audio = %+v, want %+v", result.AudioList, wantAudio)
	}
	wantFiles := []ChatFileItem{{
		FileType: "application/octet-stream",
		ID:       "doc",
		Name:     "file",
		Size:     0,
		URL:      "files/doc",
	}}
	if !reflect.DeepEqual(result.FileList, wantFiles) {
		t.Fatalf("files = %+v, want %+v", result.FileList, wantFiles)
	}
	parseCalls := parser.recorded()
	if len(parseCalls) != 1 || parseCalls[0].fileID != "doc" {
		t.Fatalf("parser calls = %+v", parseCalls)
	}
	if len(result.Warnings) != 0 {
		t.Fatalf("warnings = %v", result.Warnings)
	}
}

func TestResolveAttachmentsByFileIDsWarningsAndParseErrors(t *testing.T) {
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{
		{ID: "doc1", FileType: "application/pdf", Name: "bad.pdf", Size: int64Ptr(1), URL: "files/bad.pdf"},
		{ID: "doc2", FileType: "text/plain", Name: "ok.txt", Size: int64Ptr(2), URL: "files/ok.txt"},
		{ID: "doc3", FileType: "application/pdf", Name: "", Size: int64Ptr(3), URL: "files/unnamed.pdf"},
	}}
	accessor := &fakeURLAccessor{
		accessFn: func(_ context.Context, file AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/" + file.ID, nil
		},
	}
	parser := &fakeDocumentParser{
		parseFn: func(_ context.Context, fileID string, _ FileAccessScope) (*AttachmentParsedDocument, error) {
			switch fileID {
			case "doc1":
				return nil, errors.New("parse failed")
			case "doc2":
				return &AttachmentParsedDocument{
					Content:  stringPtr(""),
					Metadata: map[string]any{"originalCharCount": "not-a-number"},
				}, nil
			case "doc3":
				return nil, nil // defensive: nil document on success is a parse failure
			default:
				t.Fatalf("unexpected parse id %q", fileID)
				return nil, nil
			}
		},
	}

	result, err := ResolveAttachmentsByFileIDs(
		context.Background(),
		ResolveAttachmentsInput{
			FileIDs: []string{"doc1", "missing", "doc2", "doc3", "doc2"},
			Scope:   OrdinaryFileAccessScope(),
		},
		lookup,
		accessor,
		parser,
	)
	if err != nil {
		t.Fatal(err)
	}
	wantWarnings := []string{
		`File "bad.pdf" was attached but its contents could not be extracted.`,
		`Attachment "missing" was not found and skipped.`,
		`File "unknown" was attached but its contents could not be extracted.`,
	}
	if !reflect.DeepEqual(result.Warnings, wantWarnings) {
		t.Fatalf("warnings = %#v, want %#v", result.Warnings, wantWarnings)
	}
	if !reflect.DeepEqual(result.OrderedFileIDs, []string{"doc1", "doc2", "doc3"}) {
		t.Fatalf("ordered = %v", result.OrderedFileIDs)
	}
	if len(result.FileList) != 3 {
		t.Fatalf("fileList = %+v", result.FileList)
	}
	if result.FileList[0].ID != "doc1" || result.FileList[0].Content != nil {
		t.Fatalf("doc1 = %+v", result.FileList[0])
	}
	if result.FileList[1].Content == nil || *result.FileList[1].Content != "" {
		t.Fatalf("doc2 empty content must be preserved: %+v", result.FileList[1])
	}
	if result.FileList[1].OriginalCharCount != nil {
		t.Fatalf("doc2 originalCharCount = %v", result.FileList[1].OriginalCharCount)
	}
	if result.FileList[2].Name != "file" {
		t.Fatalf("doc3 name fallback = %q", result.FileList[2].Name)
	}
}

func TestResolveAttachmentsByFileIDsEmptyAndErrors(t *testing.T) {
	scope := OrdinaryFileAccessScope()

	t.Run("empty input short-circuits with initialized slices", func(t *testing.T) {
		lookup := &fakeAttachmentLookup{}
		result, err := ResolveAttachmentsByFileIDs(
			context.Background(),
			ResolveAttachmentsInput{FileIDs: []string{}, Scope: scope},
			lookup,
			nil,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		if result.AudioList == nil || result.FileList == nil || result.ImageList == nil ||
			result.OrderedFileIDs == nil || result.VideoList == nil || result.Warnings == nil {
			t.Fatalf("slices must be initialized: %+v", result)
		}
		if calls, _, _ := lookup.snapshot(); calls != 0 {
			t.Fatalf("lookup calls = %d", calls)
		}
	})

	t.Run("invalid scope is rejected", func(t *testing.T) {
		lookup := &fakeAttachmentLookup{}
		_, err := ResolveAttachmentsByFileIDs(
			context.Background(),
			ResolveAttachmentsInput{FileIDs: []string{"file_1"}},
			lookup,
			&fakeURLAccessor{},
			&fakeDocumentParser{},
		)
		if !errors.Is(err, ErrInvalidFileAccessScope) {
			t.Fatalf("err = %v", err)
		}
		if calls, _, _ := lookup.snapshot(); calls != 0 {
			t.Fatalf("lookup calls = %d", calls)
		}
	})

	t.Run("nil ports", func(t *testing.T) {
		input := ResolveAttachmentsInput{FileIDs: []string{"file_1"}, Scope: scope}
		if _, err := ResolveAttachmentsByFileIDs(context.Background(), input, nil, &fakeURLAccessor{}, &fakeDocumentParser{}); !errors.Is(err, ErrAttachmentFileLookupRequired) {
			t.Fatalf("lookup nil err = %v", err)
		}
		if _, err := ResolveAttachmentsByFileIDs(context.Background(), input, &fakeAttachmentLookup{}, nil, &fakeDocumentParser{}); !errors.Is(err, ErrFileURLAccessorRequired) {
			t.Fatalf("accessor nil err = %v", err)
		}
		if _, err := ResolveAttachmentsByFileIDs(context.Background(), input, &fakeAttachmentLookup{}, &fakeURLAccessor{}, nil); !errors.Is(err, ErrDocumentParserRequired) {
			t.Fatalf("parser nil err = %v", err)
		}
	})

	t.Run("zero records returns empty without missing warnings", func(t *testing.T) {
		lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{}}
		result, err := ResolveAttachmentsByFileIDs(
			context.Background(),
			ResolveAttachmentsInput{FileIDs: []string{"missing"}, Scope: scope},
			lookup,
			&fakeURLAccessor{},
			&fakeDocumentParser{},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Warnings) != 0 || len(result.OrderedFileIDs) != 0 {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("lookup error propagates", func(t *testing.T) {
		boom := errors.New("db down")
		lookup := &fakeAttachmentLookup{err: boom}
		_, err := ResolveAttachmentsByFileIDs(
			context.Background(),
			ResolveAttachmentsInput{FileIDs: []string{"file_1"}, Scope: scope},
			lookup,
			&fakeURLAccessor{},
			&fakeDocumentParser{},
		)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("accessor error propagates", func(t *testing.T) {
		boom := errors.New("url failed")
		lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{{ID: "file_1", URL: "files/1"}}}
		accessor := &fakeURLAccessor{
			accessFn: func(context.Context, AttachmentFileRecord) (string, error) { return "", boom },
		}
		_, err := ResolveAttachmentsByFileIDs(
			context.Background(),
			ResolveAttachmentsInput{FileIDs: []string{"file_1"}, Scope: scope},
			lookup,
			accessor,
			&fakeDocumentParser{},
		)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("pre-canceled context does not call lookup", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		lookup := &fakeAttachmentLookup{}
		_, err := ResolveAttachmentsByFileIDs(
			ctx,
			ResolveAttachmentsInput{FileIDs: []string{"file_1"}, Scope: scope},
			lookup,
			&fakeURLAccessor{},
			&fakeDocumentParser{},
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		if calls, _, _ := lookup.snapshot(); calls != 0 {
			t.Fatalf("lookup calls = %d", calls)
		}
	})
}

func TestResolveAttachmentsByFileIDsDedupeAndOrder(t *testing.T) {
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{
		{ID: "a", FileType: "image/png", Name: "a.png", URL: "files/a"},
		{ID: "b", FileType: "application/pdf", Name: "b.pdf", URL: "files/b"},
	}}
	accessor := &fakeURLAccessor{
		accessFn: func(_ context.Context, file AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/" + file.ID, nil
		},
	}
	parser := &fakeDocumentParser{
		parseFn: func(_ context.Context, fileID string, _ FileAccessScope) (*AttachmentParsedDocument, error) {
			if fileID != "b" {
				t.Fatalf("unexpected parse for %q", fileID)
			}
			return &AttachmentParsedDocument{Content: stringPtr("b")}, nil
		},
	}

	result, err := ResolveAttachmentsByFileIDs(
		context.Background(),
		ResolveAttachmentsInput{
			FileIDs: []string{"b", "a", "b", "a"},
			Scope:   OrdinaryFileAccessScope(),
		},
		lookup,
		accessor,
		parser,
	)
	if err != nil {
		t.Fatal(err)
	}
	_, ids, _ := lookup.snapshot()
	if !reflect.DeepEqual(ids, []string{"b", "a"}) {
		t.Fatalf("lookup ids = %v", ids)
	}
	if !reflect.DeepEqual(result.OrderedFileIDs, []string{"b", "a"}) {
		t.Fatalf("ordered = %v", result.OrderedFileIDs)
	}
	if len(result.ImageList) != 1 || result.ImageList[0].ID != "a" {
		t.Fatalf("images = %+v", result.ImageList)
	}
	if len(result.FileList) != 1 || result.FileList[0].ID != "b" {
		t.Fatalf("files = %+v", result.FileList)
	}
}

func TestResolveAttachmentsByFileIDsConcurrentButOrdered(t *testing.T) {
	ids := []string{"d1", "d2", "d3"}
	records := make([]AttachmentFileRecord, 0, len(ids))
	for _, id := range ids {
		records = append(records, AttachmentFileRecord{
			ID: id, FileType: "text/plain", Name: id + ".txt", URL: "files/" + id,
		})
	}
	lookup := &fakeAttachmentLookup{records: records}
	accessor := &fakeURLAccessor{
		accessFn: func(_ context.Context, file AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/" + file.ID, nil
		},
	}

	started := make(chan string, len(ids))
	completed := make(chan string, len(ids))
	releases := make(map[string]chan struct{}, len(ids))
	for _, id := range ids {
		releases[id] = make(chan struct{})
	}
	parser := &fakeDocumentParser{
		parseFn: func(_ context.Context, fileID string, _ FileAccessScope) (*AttachmentParsedDocument, error) {
			started <- fileID
			<-releases[fileID]
			completed <- fileID
			return &AttachmentParsedDocument{Content: stringPtr("content-" + fileID)}, nil
		},
	}

	type outcome struct {
		result ResolvedAttachments
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := ResolveAttachmentsByFileIDs(
			context.Background(),
			ResolveAttachmentsInput{FileIDs: ids, Scope: OrdinaryFileAccessScope()},
			lookup,
			accessor,
			parser,
		)
		done <- outcome{result: result, err: err}
	}()

	collectWithTimeout := func(channel chan string, count int) map[string]bool {
		t.Helper()
		seen := make(map[string]bool, count)
		for len(seen) < count {
			select {
			case value := <-channel:
				seen[value] = true
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for concurrent parser, saw %v", seen)
			}
		}
		return seen
	}

	// All three parsers must be in flight at once; a serial implementation
	// would time out here.
	startedIDs := collectWithTimeout(started, len(ids))
	if !startedIDs["d1"] || !startedIDs["d2"] || !startedIDs["d3"] {
		t.Fatalf("started ids = %v", startedIDs)
	}

	// Release in reverse order so completion order is d3, d2, d1.
	for _, id := range []string{"d3", "d2", "d1"} {
		close(releases[id])
		select {
		case finished := <-completed:
			if finished != id {
				t.Fatalf("expected %s to finish first, got %s", id, finished)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %s", id)
		}
	}

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if !reflect.DeepEqual(got.result.OrderedFileIDs, ids) {
			t.Fatalf("ordered = %v, want %v", got.result.OrderedFileIDs, ids)
		}
		for index, item := range got.result.FileList {
			if item.ID != ids[index] || item.Content == nil || *item.Content != "content-"+ids[index] {
				t.Fatalf("file[%d] = %+v", index, item)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for resolver")
	}
}

func TestResolveAttachmentsByFileIDsContextCancellationStopsWorkers(t *testing.T) {
	ids := []string{"d1", "d2", "d3"}
	records := make([]AttachmentFileRecord, 0, len(ids))
	for _, id := range ids {
		records = append(records, AttachmentFileRecord{ID: id, FileType: "text/plain", Name: id})
	}
	lookup := &fakeAttachmentLookup{records: records}
	accessor := &fakeURLAccessor{
		accessFn: func(_ context.Context, file AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/" + file.ID, nil
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan string, len(ids))
	exited := make(chan string, len(ids))
	parser := &fakeDocumentParser{
		parseFn: func(ctx context.Context, fileID string, _ FileAccessScope) (*AttachmentParsedDocument, error) {
			started <- fileID
			<-ctx.Done()
			exited <- fileID
			return nil, ctx.Err()
		},
	}

	done := make(chan error, 1)
	go func() {
		_, err := ResolveAttachmentsByFileIDs(
			ctx,
			ResolveAttachmentsInput{FileIDs: ids, Scope: OrdinaryFileAccessScope()},
			lookup,
			accessor,
			parser,
		)
		done <- err
	}()

	seen := make(map[string]bool, len(ids))
	for len(seen) < len(ids) {
		select {
		case id := <-started:
			seen[id] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for workers: %v", seen)
		}
	}
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("resolver did not stop after cancellation")
	}

	exitedIDs := make(map[string]bool, len(ids))
	for len(exitedIDs) < len(ids) {
		select {
		case id := <-exited:
			exitedIDs[id] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("worker goroutine did not exit: %v", exitedIDs)
		}
	}
}

func TestResolveAttachmentsByFileIDsParseErrorIsWarningEvenWithCanceledLookupError(t *testing.T) {
	// A parse error must stay a warning, while lookup and URL errors abort.
	lookup := &fakeAttachmentLookup{records: []AttachmentFileRecord{
		{ID: "doc", FileType: "application/pdf", Name: "bad.pdf", URL: "files/bad.pdf"},
	}}
	accessor := &fakeURLAccessor{
		accessFn: func(context.Context, AttachmentFileRecord) (string, error) {
			return "https://app.lobehub.com/f/doc", nil
		},
	}
	parser := &fakeDocumentParser{
		parseFn: func(context.Context, string, FileAccessScope) (*AttachmentParsedDocument, error) {
			return nil, errors.New("worker crashed")
		},
	}
	result, err := ResolveAttachmentsByFileIDs(
		context.Background(),
		ResolveAttachmentsInput{FileIDs: []string{"doc"}, Scope: OrdinaryFileAccessScope()},
		lookup,
		accessor,
		parser,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 1 || result.Warnings[0] != `File "bad.pdf" was attached but its contents could not be extracted.` {
		t.Fatalf("warnings = %#v", result.Warnings)
	}
	if len(result.FileList) != 1 || result.FileList[0].ID != "doc" {
		t.Fatalf("fileList = %+v", result.FileList)
	}
}
