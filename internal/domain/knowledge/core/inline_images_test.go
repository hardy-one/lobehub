package core

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

const pastedImageMarkdown = "![image.png](https://app.lobehub.com/f/file_VbV3vFGeXLTN)\n\n环境变量加了，然后 CI 这个好像挂了"

type fakeAttachmentMetadataLookup struct {
	calls   int
	scope   FileLookupScope
	fileIDs []string
	items   []AttachmentMetadata
	err     error
}

func (f *fakeAttachmentMetadataLookup) ResolveAttachmentMetadata(
	_ context.Context,
	scope FileLookupScope,
	fileIDs []string,
) ([]AttachmentMetadata, error) {
	f.calls++
	f.scope = scope
	f.fileIDs = append([]string(nil), fileIDs...)
	if f.err != nil {
		return nil, f.err
	}
	return f.items, nil
}

func TestCollectMarkdownImageUrls(t *testing.T) {
	t.Run("collects URLs of every markdown image in order", func(t *testing.T) {
		got := CollectMarkdownImageUrls(
			pastedImageMarkdown + "\n![](/f/file_2) and ![b](<https://cdn.example.com/b.png> \"title\")",
		)
		want := []string{
			"https://app.lobehub.com/f/file_VbV3vFGeXLTN",
			"/f/file_2",
			"https://cdn.example.com/b.png",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %v, want %v", got, want)
		}
	})

	t.Run("ignores image syntax inside code or escaped", func(t *testing.T) {
		got := CollectMarkdownImageUrls(
			"inline `![a](/f/file_1)`, escaped \\![b](/f/file_2)\n\n```md\n![c](/f/file_3)\n```\n![d](/f/file_4)",
		)
		if !reflect.DeepEqual(got, []string{"/f/file_4"}) {
			t.Fatalf("got = %v, want [/f/file_4]", got)
		}
	})

	t.Run("ignores plain links and text without images", func(t *testing.T) {
		if got := CollectMarkdownImageUrls("see [the file](https://app.lobehub.com/f/file_1)"); len(got) != 0 {
			t.Fatalf("plain link = %v, want empty", got)
		}
		if got := CollectMarkdownImageUrls("just text"); len(got) != 0 {
			t.Fatalf("text = %v, want empty", got)
		}
		if got := CollectMarkdownImageUrls(""); len(got) != 0 {
			t.Fatalf("empty = %v, want empty", got)
		}
		if got := CollectMarkdownImageUrls("no image but a backtick ` and !"); len(got) != 0 {
			t.Fatalf("no image = %v, want empty", got)
		}
	})

	t.Run("handles reference definitions and images first definition wins", func(t *testing.T) {
		markdown := "" +
			"![first][Ref One] and ![second][] and ![Ref Two]\n\n" +
			"[ref one]: https://example.com/one.png \"title\"\n" +
			"[REF ONE]: https://example.com/duplicate.png\n" +
			"[second]: </f/file_second>\n" +
			"not an image definition line\n\n" +
			"[ref   two]: https://example.com/two.png\n"
		got := CollectMarkdownImageUrls(markdown)
		want := []string{
			"https://example.com/one.png",
			"/f/file_second",
			"https://example.com/two.png",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %v, want %v", got, want)
		}
	})

	t.Run("reference image defined after use resolves", func(t *testing.T) {
		markdown := "![a][later]\n\n[later]: /f/file_later"
		if got := CollectMarkdownImageUrls(markdown); !reflect.DeepEqual(got, []string{"/f/file_later"}) {
			t.Fatalf("got = %v, want [/f/file_later]", got)
		}
	})

	t.Run("reference definitions inside code fences are ignored", func(t *testing.T) {
		markdown := "```\n[ref]: https://example.com/code.png\n```\n\n![alt][ref]"
		if got := CollectMarkdownImageUrls(markdown); len(got) != 0 {
			t.Fatalf("got = %v, want empty", got)
		}
	})

	t.Run("handles escaped brackets code spans and nested alt text", func(t *testing.T) {
		markdown := "" +
			"![alt with \\] bracket](/f/file_escaped_alt) " +
			"![alt `]` code](/f/file_code_alt) " +
			"![outer [inner]](/f/file_nested) " +
			"![nested parens](https://example.com/a_(b).png) " +
			"![escaped](https://example.com/a\\(b\\).png) " +
			"![title](https://example.com/t.png 'single title') " +
			"![title paren](https://example.com/t2.png (paren title))"
		got := CollectMarkdownImageUrls(markdown)
		want := []string{
			"/f/file_escaped_alt",
			"/f/file_code_alt",
			"/f/file_nested",
			"https://example.com/a_(b).png",
			"https://example.com/a(b).png",
			"https://example.com/t.png",
			"https://example.com/t2.png",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %v, want %v", got, want)
		}
	})

	t.Run("tilde fences and longer fences close correctly", func(t *testing.T) {
		markdown := "~~~\n![a](/f/in_tilde)\n~~~\n````md\n```\n![b](/f/in_long)\n````\n![c](/f/out)"
		if got := CollectMarkdownImageUrls(markdown); !reflect.DeepEqual(got, []string{"/f/out"}) {
			t.Fatalf("got = %v, want [/f/out]", got)
		}
	})

	t.Run("inline code with double backticks", func(t *testing.T) {
		markdown := "``![a](/f/in_code)`` ![b](/f/out)"
		if got := CollectMarkdownImageUrls(markdown); !reflect.DeepEqual(got, []string{"/f/out"}) {
			t.Fatalf("got = %v, want [/f/out]", got)
		}
	})

	t.Run("unclosed inline backtick stays literal", func(t *testing.T) {
		markdown := "` literal ![a](/f/after_unclosed)"
		if got := CollectMarkdownImageUrls(markdown); !reflect.DeepEqual(got, []string{"/f/after_unclosed"}) {
			t.Fatalf("got = %v, want [/f/after_unclosed]", got)
		}
	})
}

func TestIsModelImageFileType(t *testing.T) {
	cases := []struct {
		fileType string
		want     bool
	}{
		{"image/png", true},
		{"image/jpeg", true},
		{"image/jpg", true},
		{"image/gif", true},
		{"image/webp", true},
		{"IMAGE/PNG", true},
		{" image/png ", true},
		{"image/png; charset=binary", true},
		{"image/svg+xml", false},
		{"image/vnd.dwg", false},
		{"image/tiff", false},
		{"application/pdf", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := IsModelImageFileType(tc.fileType); got != tc.want {
			t.Fatalf("IsModelImageFileType(%q) = %v, want %v", tc.fileType, got, tc.want)
		}
	}
}

func TestResolveInlineImages(t *testing.T) {
	ctx := context.Background()
	workspaceID := "ws-1"
	scope := FileLookupScope{UserID: "user-1", WorkspaceID: &workspaceID}

	t.Run("resolves the user's pasted images to signed URLs", func(t *testing.T) {
		fileLookup := &fakeFileIDLookup{rows: []FileURLRow{}}
		metadataLookup := &fakeAttachmentMetadataLookup{items: []AttachmentMetadata{
			{
				FileType: "image/png",
				ID:       "file_VbV3vFGeXLTN",
				URL:      "https://bucket.example.com/files/1.png?X-Amz-Signature=s",
			},
		}}
		got, err := ResolveInlineImages(ctx, pastedImageMarkdown, nil, scope, fileLookup, metadataLookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []InlineImage{{
			ID:  "file_VbV3vFGeXLTN",
			URL: "https://bucket.example.com/files/1.png?X-Amz-Signature=s",
		}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %#v, want %#v", got, want)
		}
		if !reflect.DeepEqual(metadataLookup.fileIDs, []string{"file_VbV3vFGeXLTN"}) {
			t.Fatalf("metadata fileIDs = %v", metadataLookup.fileIDs)
		}
		if !reflect.DeepEqual(metadataLookup.scope, scope) {
			t.Fatalf("metadata scope = %#v, want %#v", metadataLookup.scope, scope)
		}
		if fileLookup.calls != 0 {
			t.Fatalf("file lookup calls = %d, want 0 for proxy URL", fileLookup.calls)
		}
	})

	t.Run("drops non-image files and images already attached", func(t *testing.T) {
		fileLookup := &fakeFileIDLookup{}
		metadataLookup := &fakeAttachmentMetadataLookup{items: []AttachmentMetadata{
			{FileType: "application/pdf", ID: "file_doc", URL: "https://x/a"},
		}}
		got, err := ResolveInlineImages(
			ctx,
			"![a](/f/file_attached) ![d](/f/file_doc)",
			[]string{"file_attached"},
			scope,
			fileLookup,
			metadataLookup,
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got = %#v, want empty", got)
		}
		if !reflect.DeepEqual(metadataLookup.fileIDs, []string{"file_doc"}) {
			t.Fatalf("metadata fileIDs = %v, want [file_doc]", metadataLookup.fileIDs)
		}
	})

	t.Run("drops image formats models cannot read", func(t *testing.T) {
		fileLookup := &fakeFileIDLookup{}
		metadataLookup := &fakeAttachmentMetadataLookup{items: []AttachmentMetadata{
			{FileType: "image/vnd.dwg", ID: "file_dwg", URL: "https://x/a"},
		}}
		got, err := ResolveInlineImages(ctx, "![d](/f/file_dwg)", nil, scope, fileLookup, metadataLookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got = %#v, want empty", got)
		}
	})

	t.Run("drops images without a URL and keeps order", func(t *testing.T) {
		fileLookup := &fakeFileIDLookup{}
		metadataLookup := &fakeAttachmentMetadataLookup{items: []AttachmentMetadata{
			{FileType: "image/png", ID: "file_a", URL: "https://x/a"},
			{FileType: "image/png", ID: "file_b", URL: ""},
			{FileType: "image/jpeg", ID: "file_c", URL: "https://x/c"},
		}}
		got, err := ResolveInlineImages(
			ctx,
			"![a](/f/file_a) ![b](/f/file_b) ![c](/f/file_c)",
			nil,
			scope,
			fileLookup,
			metadataLookup,
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []InlineImage{
			{ID: "file_a", URL: "https://x/a"},
			{ID: "file_c", URL: "https://x/c"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got = %#v, want %#v", got, want)
		}
	})

	t.Run("does not touch lookups without images", func(t *testing.T) {
		fileLookup := &fakeFileIDLookup{}
		metadataLookup := &fakeAttachmentMetadataLookup{}
		got, err := ResolveInlineImages(ctx, "plain text", nil, scope, fileLookup, metadataLookup)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 || fileLookup.calls != 0 || metadataLookup.calls != 0 {
			t.Fatalf("got=%v fileCalls=%d metadataCalls=%d, want empty/0/0", got, fileLookup.calls, metadataLookup.calls)
		}
	})

	t.Run("does not call metadata lookup when all images are excluded", func(t *testing.T) {
		fileLookup := &fakeFileIDLookup{}
		metadataLookup := &fakeAttachmentMetadataLookup{}
		got, err := ResolveInlineImages(
			ctx,
			"![a](/f/file_a) ![a](/f/file_a)",
			[]string{"file_a"},
			scope,
			fileLookup,
			metadataLookup,
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 || metadataLookup.calls != 0 {
			t.Fatalf("got=%v metadataCalls=%d, want empty/0", got, metadataLookup.calls)
		}
	})

	t.Run("propagates lookup errors", func(t *testing.T) {
		fileErr := errors.New("file lookup failed")
		got, err := ResolveInlineImages(
			ctx,
			"![a](https://r2.example.com/key/a.png)",
			nil,
			scope,
			&fakeFileIDLookup{err: fileErr},
			&fakeAttachmentMetadataLookup{},
		)
		if !errors.Is(err, fileErr) || got != nil {
			t.Fatalf("got=%v err=%v, want nil/%v", got, err, fileErr)
		}

		metadataErr := errors.New("metadata failed")
		_, err = ResolveInlineImages(
			ctx,
			pastedImageMarkdown,
			nil,
			scope,
			&fakeFileIDLookup{},
			&fakeAttachmentMetadataLookup{err: metadataErr},
		)
		if !errors.Is(err, metadataErr) {
			t.Fatalf("err = %v, want %v", err, metadataErr)
		}
	})

	t.Run("missing metadata lookup returns typed error", func(t *testing.T) {
		_, err := ResolveInlineImages(
			ctx,
			pastedImageMarkdown,
			nil,
			scope,
			&fakeFileIDLookup{},
			nil,
		)
		if !errors.Is(err, ErrAttachmentMetadataLookupRequired) {
			t.Fatalf("err = %v, want ErrAttachmentMetadataLookupRequired", err)
		}
	})
}

func TestCollectMarkdownImageUrlsEdgeCases(t *testing.T) {
	cases := []struct {
		name     string
		markdown string
		want     []string
	}{
		{
			"reference definition inside blockquote",
			"> [x]: /f/quote\n\n![a][x]",
			[]string{"/f/quote"},
		},
		{
			"indented code block skipped",
			"    ![a](/f/indented)\n\n![b](/f/after)",
			[]string{"/f/after"},
		},
		{
			"reference definition after paragraph does not parse",
			"text\n[x]: /f/after_para\n\n![a][x]",
			[]string{},
		},
		{
			"html block skipped",
			"<div>![a](/f/html)</div>\n\n![b](/f/out)",
			[]string{"/f/out"},
		},
		{
			"empty destinations still reported",
			"![a]() ![b](<>)",
			[]string{"", ""},
		},
		{
			"html entities decoded in destination and definitions",
			"![a](https://example.com/x.png?a=1&amp;b=2) ![b][ref]\n\n[ref]: /f/a&#47;b",
			[]string{"https://example.com/x.png?a=1&b=2", "/f/a/b"},
		},
		{
			"multiline definition destination",
			"![a][x]\n\n[x]:\n  /f/multiline",
			[]string{"/f/multiline"},
		},
		{
			"definition title on next line",
			"![a][x]\n\n[x]: /f/title\n  \"title\"",
			[]string{"/f/title"},
		},
		{
			"reference image defined after use",
			"![a][later]\n\n[later]: /f/later",
			[]string{"/f/later"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CollectMarkdownImageUrls(tc.markdown)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got = %#v, want %#v", got, tc.want)
			}
		})
	}
}
