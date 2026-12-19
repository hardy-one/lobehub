package core

// NormalizeEditorDataDiffNodes mirrors normalizeEditorDataDiffNodes in
// src/libs/editor/normalizeDiffNodes.ts: it projects serialized diff nodes back
// to their origin content so a stored history snapshot is a plain editor state.
//
// Non-object top-level values collapse to an empty object, matching the
// baseline's `isRecord(normalized) ? normalized : {}` fallback.
func NormalizeEditorDataDiffNodes(editorData any) map[string]any {
	normalized, removed := normalizeEditorDataNode(editorData)
	if removed {
		return map[string]any{}
	}
	if record, ok := normalized.(map[string]any); ok {
		return record
	}
	return map[string]any{}
}

type removedDiffOrigin struct{}

func isEditorDataRemoved(value any) bool {
	_, ok := value.(removedDiffOrigin)
	return ok
}

func editorDataChildren(node map[string]any) []any {
	children, ok := node["children"].([]any)
	if !ok {
		return nil
	}
	return children
}

func normalizeEditorDataChildren(children []any) []any {
	out := make([]any, 0, len(children))
	for _, child := range children {
		normalized, removed := normalizeEditorDataNode(child)
		if removed || isEditorDataRemoved(normalized) {
			continue
		}
		if list, ok := normalized.([]any); ok {
			out = append(out, list...)
			continue
		}
		out = append(out, normalized)
	}
	return out
}

func normalizeEditorDataFirstChild(node map[string]any) (any, bool) {
	children := editorDataChildren(node)
	if len(children) == 0 {
		return nil, true
	}
	origin := children[0]
	if record, ok := origin.(map[string]any); ok && record["type"] == "diff-content" {
		return normalizeEditorDataChildren(editorDataChildren(record)), false
	}
	return normalizeEditorDataNode(origin)
}

func normalizeEditorDataFirstChildChildren(node map[string]any) (any, bool) {
	children := editorDataChildren(node)
	if len(children) == 0 {
		return nil, true
	}
	origin := children[0]
	record, ok := origin.(map[string]any)
	if ok {
		if originChildren, hasChildren := record["children"].([]any); hasChildren {
			return normalizeEditorDataChildren(originChildren), false
		}
	}
	return normalizeEditorDataNode(origin)
}

func normalizeEditorDataDiffOrigin(node map[string]any) (any, bool) {
	switch node["diffType"] {
	case "add", "listItemAdd":
		return nil, true
	case "listItemModify":
		return normalizeEditorDataFirstChildChildren(node)
	case "listItemRemove", "unchanged":
		return normalizeEditorDataChildren(editorDataChildren(node)), false
	default:
		return normalizeEditorDataFirstChild(node)
	}
}

func normalizeEditorDataNode(value any) (any, bool) {
	if list, ok := value.([]any); ok {
		return normalizeEditorDataChildren(list), false
	}
	record, ok := value.(map[string]any)
	if !ok {
		return value, false
	}
	if record["type"] == "diff" {
		return normalizeEditorDataDiffOrigin(record)
	}
	if record["type"] == "listitem" {
		for _, child := range editorDataChildren(record) {
			childRecord, ok := child.(map[string]any)
			if ok && childRecord["type"] == "diff" && childRecord["diffType"] == "listItemAdd" {
				return nil, true
			}
		}
	}
	normalized := make(map[string]any, len(record))
	for key, child := range record {
		var (
			normalizedChild any
			removed         bool
		)
		if key == "children" {
			if children, ok := child.([]any); ok {
				normalizedChild = normalizeEditorDataChildren(children)
			} else {
				normalizedChild, removed = normalizeEditorDataNode(child)
			}
		} else {
			normalizedChild, removed = normalizeEditorDataNode(child)
		}
		if removed || isEditorDataRemoved(normalizedChild) {
			continue
		}
		normalized[key] = normalizedChild
	}
	return normalized, false
}
