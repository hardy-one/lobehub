package core

import (
	"reflect"
	"testing"
)

func TestNormalizeEditorDataDiffNodes(t *testing.T) {
	t.Run("removes add diff nodes and keeps nested content", func(t *testing.T) {
		input := map[string]any{
			"root": map[string]any{
				"type": "root",
				"children": []any{
					map[string]any{
						"type":     "diff",
						"diffType": "add",
						"children": []any{map[string]any{"type": "text", "text": "added"}},
					},
					map[string]any{
						"type": "paragraph",
						"children": []any{
							map[string]any{"type": "text", "text": "kept"},
						},
					},
				},
			},
		}
		got := NormalizeEditorDataDiffNodes(input)
		children := got["root"].(map[string]any)["children"].([]any)
		if len(children) != 1 || children[0].(map[string]any)["type"] != "paragraph" {
			t.Fatalf("children = %#v", children)
		}
	})

	t.Run("unchanged unwraps origin children and diff-content flattens", func(t *testing.T) {
		input := map[string]any{
			"root": map[string]any{
				"type": "root",
				"children": []any{
					map[string]any{
						"type":     "diff",
						"diffType": "unchanged",
						"children": []any{
							map[string]any{"type": "paragraph", "children": []any{map[string]any{"type": "text", "text": "same"}}},
						},
					},
					map[string]any{
						"type":     "diff",
						"diffType": "modify",
						"children": []any{
							map[string]any{
								"type":     "diff-content",
								"children": []any{map[string]any{"type": "paragraph"}},
							},
						},
					},
				},
			},
		}
		got := NormalizeEditorDataDiffNodes(input)
		children := got["root"].(map[string]any)["children"].([]any)
		if len(children) != 2 {
			t.Fatalf("children = %#v", children)
		}
		if children[0].(map[string]any)["type"] != "paragraph" ||
			children[1].(map[string]any)["type"] != "paragraph" {
			t.Fatalf("flattened children = %#v", children)
		}
	})

	t.Run("listitem containing added child is removed", func(t *testing.T) {
		input := map[string]any{
			"root": map[string]any{
				"type": "root",
				"children": []any{
					map[string]any{
						"type": "listitem",
						"children": []any{
							map[string]any{"type": "diff", "diffType": "listItemAdd"},
						},
					},
					map[string]any{"type": "paragraph"},
				},
			},
		}
		got := NormalizeEditorDataDiffNodes(input)
		children := got["root"].(map[string]any)["children"].([]any)
		if len(children) != 1 || children[0].(map[string]any)["type"] != "paragraph" {
			t.Fatalf("children = %#v", children)
		}
	})

	t.Run("non-object top-level collapses to empty object", func(t *testing.T) {
		if got := NormalizeEditorDataDiffNodes([]any{map[string]any{"a": 1}}); !reflect.DeepEqual(got, map[string]any{}) {
			t.Fatalf("got %#v", got)
		}
		if got := NormalizeEditorDataDiffNodes("text"); !reflect.DeepEqual(got, map[string]any{}) {
			t.Fatalf("got %#v", got)
		}
		if got := NormalizeEditorDataDiffNodes(map[string]any{}); !reflect.DeepEqual(got, map[string]any{}) {
			t.Fatalf("got %#v", got)
		}
	})
}

func TestNormalizeEditorDataDiffNodesListModify(t *testing.T) {
	input := map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{
					"type":     "diff",
					"diffType": "listItemModify",
					"children": []any{
						map[string]any{
							"type": "listitem",
							"children": []any{
								map[string]any{"type": "text", "text": "origin"},
							},
						},
					},
				},
			},
		},
	}
	got := NormalizeEditorDataDiffNodes(input)
	children := got["root"].(map[string]any)["children"].([]any)
	if len(children) != 1 {
		t.Fatalf("children = %#v", children)
	}
	if children[0].(map[string]any)["type"] != "text" || children[0].(map[string]any)["text"] != "origin" {
		t.Fatalf("child = %#v", children[0])
	}
}
