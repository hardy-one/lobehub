package core

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeFileIDLookup struct {
	calls int
	scope FileLookupScope
	keys  []string
	rows  []FileURLRow
	err   error
}

func (f *fakeFileIDLookup) FindFileURLsByKeys(
	_ context.Context,
	scope FileLookupScope,
	keys []string,
) ([]FileURLRow, error) {
	f.calls++
	f.scope = scope
	f.keys = append([]string(nil), keys...)
	if f.err != nil {
		return nil, f.err
	}
	return f.rows, nil
}

func imageNode(src string, status *string) map[string]any {
	node := map[string]any{
		"altText": "",
		"src":     src,
		"type":    "block-image",
	}
	if status != nil {
		node["status"] = *status
	}
	return node
}

func statusPtr(value string) *string { return &value }

func fileNode(fileURL string, status *string) map[string]any {
	node := map[string]any{
		"fileUrl": fileURL,
		"name":    "file",
		"size":    0,
		"type":    "file",
	}
	if status != nil {
		node["status"] = *status
	}
	return node
}

func TestCollectAttachmentUrlsFromEditorData(t *testing.T) {
	t.Run("returns empty for null undefined empty inputs", func(t *testing.T) {
		cases := []any{
			nil,
			map[string]any{},
			map[string]any{"root": nil},
			map[string]any{"root": map[string]any{"children": []any{}}},
			"not an object",
			[]any{map[string]any{"type": "image", "src": "/f/x"}},
		}
		for _, input := range cases {
			if got := CollectAttachmentUrlsFromEditorData(input); len(got) != 0 {
				t.Fatalf("CollectAttachmentUrlsFromEditorData(%#v) = %v, want empty", input, got)
			}
		}
	})

	t.Run("collects src from images and fileUrl from files recursively", func(t *testing.T) {
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					map[string]any{
						"children": []any{imageNode("https://app.lobehub.com/f/file_nested", nil)},
						"type":     "paragraph",
					},
					fileNode("https://app.lobehub.com/f/file_pdf", nil),
				},
			},
		}
		got := CollectAttachmentUrlsFromEditorData(json)
		want := []string{
			"https://app.lobehub.com/f/file_nested",
			"https://app.lobehub.com/f/file_pdf",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("urls = %v, want %v", got, want)
		}
	})

	t.Run("treats missing status as uploaded and skips loading/error", func(t *testing.T) {
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("http://localhost:3010/f/file_ok", nil),
					imageNode("http://localhost:3010/f/file_loading", statusPtr("loading")),
					imageNode("http://localhost:3010/f/file_failed", statusPtr("error")),
					imageNode("http://localhost:3010/f/file_uploaded", statusPtr("uploaded")),
				},
			},
		}
		got := CollectAttachmentUrlsFromEditorData(json)
		want := []string{
			"http://localhost:3010/f/file_ok",
			"http://localhost:3010/f/file_uploaded",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("urls = %v, want %v", got, want)
		}
	})

	t.Run("supports image and block-image and skips unknown nodes while visiting children", func(t *testing.T) {
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					map[string]any{"type": "image", "src": "/f/file_image"},
					map[string]any{
						"type": "unknown",
						"children": []any{
							imageNode("/f/file_block_image", nil),
							map[string]any{"type": "image", "src": ""},
							map[string]any{"type": "image"},
							map[string]any{"type": "image", "src": 42},
							map[string]any{"type": "image", "src": "/f/child", "status": "loading"},
						},
					},
				},
			},
		}
		got := CollectAttachmentUrlsFromEditorData(json)
		want := []string{"/f/file_image", "/f/file_block_image"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("urls = %v, want %v", got, want)
		}
	})

	t.Run("still visits children under non-uploaded nodes", func(t *testing.T) {
		json := map[string]any{
			"root": map[string]any{
				"status": "loading",
				"children": []any{
					imageNode("/f/child_uploaded", nil),
				},
			},
		}
		got := CollectAttachmentUrlsFromEditorData(json)
		want := []string{"/f/child_uploaded"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("urls = %v, want %v", got, want)
		}
	})

	t.Run("status null is not uploaded", func(t *testing.T) {
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					map[string]any{"type": "image", "src": "/f/null_status", "status": nil},
				},
			},
		}
		if got := CollectAttachmentUrlsFromEditorData(json); len(got) != 0 {
			t.Fatalf("urls = %v, want empty", got)
		}
	})
}

func TestExtractProxyFileIDAndStorageKey(t *testing.T) {
	proxyCases := []struct {
		url string
		id  string
		ok  bool
	}{
		{"http://localhost:3010/f/file_a", "file_a", true},
		{"https://app.lobehub.com/f/1c4521fe-3921-4f74-8de4-0f8085416ca2", "1c4521fe-3921-4f74-8de4-0f8085416ca2", true},
		{"/f/file_2", "file_2", true},
		{"https://app.example.com/f/file_second?x=1", "file_second", true},
		{"https://app.example.com/f/file_second#hash", "file_second", true},
		{"https://app.example.com/f/file_second/more", "file_second", true},
		{"https://app.example.com/f/file_second_extra", "file_second_extra", true},
		{"https://app.example.com/files/file_a", "", false},
		{"https://app.example.com/F/file_a", "", false},
		{"", "", false},
	}
	for _, tc := range proxyCases {
		id, ok := ExtractProxyFileID(tc.url)
		if id != tc.id || ok != tc.ok {
			t.Fatalf("ExtractProxyFileID(%q) = (%q, %v), want (%q, %v)", tc.url, id, ok, tc.id, tc.ok)
		}
	}

	storageCases := []struct {
		url string
		key string
		ok  bool
	}{
		{
			"https://use-for-dev.r2.cloudflarestorage.com/ppp/494360/03378b6c.jpg?X-Amz-Date=…",
			"ppp/494360/03378b6c.jpg",
			true,
		},
		{"https://r2.example.com/users/u/files/abc.jpg?X-Amz-Date=…", "users/u/files/abc.jpg", true},
		{"https://example.com/", "", false},
		{"https://example.com", "", false},
		{"not-a-real-url", "", false},
		{"files/1.png", "", false},
		{"//bucket.example.com/ppp/1.png", "", false},
		{"https://example.com/a%20b.png?x=1", "a%20b.png", true},
	}
	for _, tc := range storageCases {
		key, ok := ExtractStorageKeyFromURL(tc.url)
		if key != tc.key || ok != tc.ok {
			t.Fatalf("ExtractStorageKeyFromURL(%q) = (%q, %v), want (%q, %v)", tc.url, key, ok, tc.key, tc.ok)
		}
	}
}

func TestExtractFileIDsFromEditorData(t *testing.T) {
	ctx := context.Background()
	scope := FileLookupScope{UserID: "usr_1"}

	t.Run("returns empty for empty input without touching lookup", func(t *testing.T) {
		lookup := &fakeFileIDLookup{}
		got, err := ExtractFileIDsFromEditorData(ctx, nil, scope, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 || lookup.calls != 0 {
			t.Fatalf("got = %v, lookup calls = %d, want empty/0", got, lookup.calls)
		}
	})

	t.Run("extracts prefixed and UUID fileIds from proxy URLs without lookup", func(t *testing.T) {
		lookup := &fakeFileIDLookup{}
		uuid := "1c4521fe-3921-4f74-8de4-0f8085416ca2"
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("http://localhost:3010/f/file_a", nil),
					fileNode("http://localhost:3010/f/file_b", nil),
					imageNode("https://app.lobehub.com/f/"+uuid, nil),
				},
			},
		}
		got, err := ExtractFileIDsFromEditorData(ctx, json, scope, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"file_a", "file_b", uuid}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %v, want %v", got, want)
		}
		if lookup.calls != 0 {
			t.Fatalf("lookup calls = %d, want 0", lookup.calls)
		}
	})

	t.Run("falls back to lookup by storage key for pre-signed URLs", func(t *testing.T) {
		lookup := &fakeFileIDLookup{rows: []FileURLRow{{ID: "file_resolved", URL: "ppp/494360/03378b6c.jpg"}}}
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("https://use-for-dev.r2.cloudflarestorage.com/ppp/494360/03378b6c.jpg?X-Amz-Date=…", nil),
				},
			},
		}
		got, err := ExtractFileIDsFromEditorData(ctx, json, scope, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"file_resolved"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %v, want %v", got, want)
		}
		if lookup.calls != 1 {
			t.Fatalf("lookup calls = %d, want 1", lookup.calls)
		}
		if !reflect.DeepEqual(lookup.scope, scope) {
			t.Fatalf("scope = %#v, want %#v", lookup.scope, scope)
		}
		if !reflect.DeepEqual(lookup.keys, []string{"ppp/494360/03378b6c.jpg"}) {
			t.Fatalf("keys = %v", lookup.keys)
		}
	})

	t.Run("mixes proxy and signed URLs and dedupes", func(t *testing.T) {
		lookup := &fakeFileIDLookup{rows: []FileURLRow{{ID: "file_signed_one", URL: "users/u/files/abc.jpg"}}}
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("http://localhost:3010/f/file_a", nil),
					imageNode("http://localhost:3010/f/file_a", nil),
					imageNode("https://r2.example.com/users/u/files/abc.jpg?X-Amz-Date=…", nil),
				},
			},
		}
		got, err := ExtractFileIDsFromEditorData(ctx, json, scope, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"file_a", "file_signed_one"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %v, want %v", got, want)
		}
	})

	t.Run("dedupes when the same storage key resolves to multiple rows", func(t *testing.T) {
		lookup := &fakeFileIDLookup{rows: []FileURLRow{
			{ID: "file_a", URL: "ppp/494/abc.jpg"},
			{ID: "file_b", URL: "ppp/494/abc.jpg"},
			{ID: "file_c", URL: "ppp/494/abc.jpg"},
		}}
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("https://r2.example.com/ppp/494/abc.jpg?X-Amz-Date=…", nil),
				},
			},
		}
		got, err := ExtractFileIDsFromEditorData(ctx, json, scope, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(got, []string{"file_a"}) {
			t.Fatalf("got = %v, want [file_a]", got)
		}
	})

	t.Run("skips unparseable URLs without crashing", func(t *testing.T) {
		lookup := &fakeFileIDLookup{}
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("not-a-real-url", nil),
				},
			},
		}
		got, err := ExtractFileIDsFromEditorData(ctx, json, scope, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 || lookup.calls != 0 {
			t.Fatalf("got = %v, lookup calls = %d, want empty/0", got, lookup.calls)
		}
	})

	t.Run("skips non-uploaded entries", func(t *testing.T) {
		lookup := &fakeFileIDLookup{}
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("http://localhost:3010/f/file_skip", statusPtr("loading")),
					imageNode("http://localhost:3010/f/file_keep", nil),
				},
			},
		}
		got, err := ExtractFileIDsFromEditorData(ctx, json, scope, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(got, []string{"file_keep"}) {
			t.Fatalf("got = %v, want [file_keep]", got)
		}
	})

	t.Run("propagates lookup errors", func(t *testing.T) {
		wantErr := errors.New("db down")
		lookup := &fakeFileIDLookup{err: wantErr}
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("https://r2.example.com/key/abc.jpg", nil),
				},
			},
		}
		_, err := ExtractFileIDsFromEditorData(ctx, json, scope, lookup)
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
	})

	t.Run("missing lookup with legacy URL returns typed error", func(t *testing.T) {
		json := map[string]any{
			"root": map[string]any{
				"children": []any{
					imageNode("https://r2.example.com/key/abc.jpg", nil),
				},
			},
		}
		_, err := ExtractFileIDsFromEditorData(ctx, json, scope, nil)
		if !errors.Is(err, ErrFileIDLookupRequired) {
			t.Fatalf("err = %v, want ErrFileIDLookupRequired", err)
		}
	})
}

func TestResolveFileIDsFromURLs(t *testing.T) {
	ctx := context.Background()

	t.Run("keeps URL order whichever form each one has", func(t *testing.T) {
		lookup := &fakeFileIDLookup{rows: []FileURLRow{
			{ID: "file_third", URL: "files/3.png"},
			{ID: "file_first", URL: "files/1.png"},
		}}
		got, err := ResolveFileIDsFromURLs(ctx, []string{
			"https://r2.example.com/files/1.png?X-Amz-Date=…",
			"https://app.example.com/f/file_second",
			"https://r2.example.com/files/3.png?X-Amz-Date=…",
		}, FileLookupScope{UserID: "u"}, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"file_first", "file_second", "file_third"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %v, want %v", got, want)
		}
	})

	t.Run("dedupes keys passed to lookup in URL order", func(t *testing.T) {
		lookup := &fakeFileIDLookup{rows: []FileURLRow{
			{ID: "id_b", URL: "b.png"},
			{ID: "id_a", URL: "a.png"},
		}}
		got, err := ResolveFileIDsFromURLs(ctx, []string{
			"https://x.test/b.png?s=1",
			"https://x.test/a.png?s=1",
			"https://x.test/b.png?s=2",
		}, FileLookupScope{UserID: "u"}, lookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(got, []string{"id_b", "id_a"}) {
			t.Fatalf("got = %v, want [id_b id_a]", got)
		}
		if !reflect.DeepEqual(lookup.keys, []string{"b.png", "a.png"}) {
			t.Fatalf("keys = %v, want [b.png a.png]", lookup.keys)
		}
	})

	t.Run("empty urls return empty without lookup", func(t *testing.T) {
		lookup := &fakeFileIDLookup{}
		got, err := ResolveFileIDsFromURLs(ctx, nil, FileLookupScope{UserID: "u"}, lookup)
		if err != nil || len(got) != 0 || lookup.calls != 0 {
			t.Fatalf("got=%v err=%v calls=%d, want empty/nil/0", got, err, lookup.calls)
		}
	})
}
