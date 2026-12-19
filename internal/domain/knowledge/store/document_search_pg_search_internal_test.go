package store

import (
	"strings"
	"testing"
)

func TestSanitizeBm25Query(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		want    string
		wantErr bool
	}{
		{
			name:  "joins terms with AND",
			query: "  Kubernetes   Guide ",
			want:  "Kubernetes AND Guide",
		},
		{
			name:  "replaces hyphens and drops boolean operators",
			query: "kube-guide AND OR NOT cluster",
			want:  "kube AND guide AND cluster",
		},
		{
			name:  "escapes tantivy syntax characters",
			query: `foo+bar? (baz):"qux" <tag> /a\b ~*`,
			want:  `foo\+bar\? AND \(baz\)\:\"qux\" AND \<tag\> AND \/a\\b AND \~\*`,
		},
		{
			name:  "truncates to 48 terms",
			query: strings.TrimSpace(strings.Repeat("term ", 50)),
			want:  strings.TrimSpace(strings.Repeat("term AND ", 48)),
		},
		{
			name:    "empty",
			query:   "   ",
			wantErr: true,
		},
		{
			name:    "only boolean operators",
			query:   "AND OR NOT",
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := sanitizeBm25Query(test.query)
			if test.wantErr {
				if err == nil || !strings.Contains(err.Error(), "Query is empty after sanitization") {
					t.Fatalf("sanitizeBm25Query(%q) err = %v, want empty-after-sanitization error", test.query, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("sanitizeBm25Query(%q): %v", test.query, err)
			}
			want := test.want
			if test.name == "truncates to 48 terms" {
				want = strings.TrimSuffix(strings.Repeat("term AND ", 48), " AND ")
			}
			if got != want {
				t.Fatalf("sanitizeBm25Query(%q) = %q, want %q", test.query, got, want)
			}
		})
	}
}

func TestBuildPgSearchQueries(t *testing.T) {
	personal := makeReadScope("alice", nil, "")
	inlineSQL, inlineArgs := buildPgSearchInlineQuery(
		personal, "kube AND guide", []string{"kb_a", "kb_b"}, 10, 500,
	)
	for _, fragment := range []string{
		"paradedb.score(documents.id)::double precision AS score",
		"documents.title @@@ $2",
		"OR documents.slug @@@ $2",
		"OR documents.content @@@ $2",
		"documents.knowledge_base_id IN ($3, $4)",
		"documents.is_deleted IS NOT TRUE",
		"documents.file_type <> 'custom/folder'",
		"NOT EXISTS (",
		"LIMIT $5",
		"WHERE NOT COALESCE(hits.metadata ? 'agentShare', false)",
		"ORDER BY hits.score DESC, hits.id ASC",
		"LIMIT $6",
		"documents.user_id = $1 AND documents.workspace_id IS NULL",
	} {
		if !strings.Contains(inlineSQL, fragment) {
			t.Errorf("inline SQL missing %q:\n%s", fragment, inlineSQL)
		}
	}
	wantInlineArgs := []any{"alice", "kube AND guide", "kb_a", "kb_b", 500, 10}
	if len(inlineArgs) != len(wantInlineArgs) {
		t.Fatalf("inline args = %#v, want %#v", inlineArgs, wantInlineArgs)
	}
	for i := range wantInlineArgs {
		if inlineArgs[i] != wantInlineArgs[i] {
			t.Fatalf("inline args[%d] = %#v, want %#v", i, inlineArgs[i], wantInlineArgs[i])
		}
	}

	ws := "ws_1"
	workspace := makeReadScope("alice", &ws, "public")
	fileSQL, fileArgs := buildPgSearchFileBackedQuery(
		workspace, "kube", []string{"kb_ws"}, 10, 10,
	)
	for _, fragment := range []string{
		"INNER JOIN knowledge_base_files",
		"knowledge_base_files.file_id = documents.file_id",
		"knowledge_base_files.workspace_id = $2",
		"knowledge_base_files.knowledge_base_id IN ($4)",
		"documents.workspace_id = $1 AND (documents.visibility IS NULL OR documents.visibility = 'public')",
		"paradedb.score(documents.id)::double precision AS score",
		"documents.title @@@ $3",
		"LIMIT $5",
		"LIMIT $6",
	} {
		if !strings.Contains(fileSQL, fragment) {
			t.Errorf("file-backed SQL missing %q:\n%s", fragment, fileSQL)
		}
	}
	wantFileArgs := []any{"ws_1", "ws_1", "kube", "kb_ws", 10, 10}
	if len(fileArgs) != len(wantFileArgs) {
		t.Fatalf("file args = %#v, want %#v", fileArgs, wantFileArgs)
	}
	for i := range wantFileArgs {
		if fileArgs[i] != wantFileArgs[i] {
			t.Fatalf("file args[%d] = %#v, want %#v", i, fileArgs[i], wantFileArgs[i])
		}
	}
}
