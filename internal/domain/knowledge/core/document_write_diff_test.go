package core

import (
	"reflect"
	"testing"
)

func mentionNode(id string) map[string]any {
	return map[string]any{
		"type":     "mention",
		"metadata": map[string]any{"type": "member", "id": id},
	}
}

func editorWithChildren(children ...any) map[string]any {
	return map[string]any{
		"root": map[string]any{
			"type":     "root",
			"children": children,
		},
	}
}

func TestEditorDataEqual(t *testing.T) {
	if !EditorDataEqual(map[string]any{"a": 1}, map[string]any{"a": float64(1)}) {
		t.Fatal("numeric representations should compare equal")
	}
	if EditorDataEqual(editorWithChildren(mentionNode("u1")), editorWithChildren(mentionNode("u2"))) {
		t.Fatal("different mentions compared equal")
	}
	if !EditorDataEqual(nil, nil) || EditorDataEqual(nil, map[string]any{}) {
		t.Fatal("nil comparison mismatch")
	}
}

func TestDiffAddedMentionUserIDs(t *testing.T) {
	previous := editorWithChildren(
		mentionNode("u1"),
		mentionNode("u2"),
		mentionNode("u1"),
	)
	next := map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				mentionNode("u1"),
				mentionNode("u3"),
				// A mention inside a pending add block is not accepted yet.
				map[string]any{
					"type":     "diff",
					"diffType": "add",
					"children": []any{mentionNode("u4")},
				},
				mentionNode("u2"),
			},
		},
	}
	normalizedNext := NormalizeEditorDataDiffNodes(next)
	got := DiffAddedMentionUserIDs(
		NormalizeEditorDataDiffNodes(previous),
		normalizedNext,
	)
	if !reflect.DeepEqual(got, []string{"u3"}) {
		t.Fatalf("added mentions = %v, want [u3]", got)
	}

	unchanged := DiffAddedMentionUserIDs(
		NormalizeEditorDataDiffNodes(previous),
		NormalizeEditorDataDiffNodes(editorWithChildren(mentionNode("u2"), mentionNode("u1"))),
	)
	if len(unchanged) != 0 {
		t.Fatalf("unchanged mentions = %v, want none", unchanged)
	}
	if got := DiffAddedMentionUserIDs(nil, nil); len(got) != 0 {
		t.Fatalf("nil mentions = %v, want none", got)
	}
}
