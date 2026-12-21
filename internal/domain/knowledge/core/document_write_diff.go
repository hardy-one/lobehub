package core

import (
	"bytes"
	"encoding/json"
)

// EditorDataEqual compares two normalized editorData values by their JSON
// representation, mirroring lodash isEqual on the accepted view. Marshaling
// first keeps numeric JSON values (int vs float64) equal and ignores map key
// order.
func EditorDataEqual(left, right any) bool {
	if left == nil && right == nil {
		return true
	}
	leftJSON, err := json.Marshal(left)
	if err != nil {
		return false
	}
	rightJSON, err := json.Marshal(right)
	if err != nil {
		return false
	}
	return bytes.Equal(leftJSON, rightJSON)
}

// DiffAddedMentionUserIDs mirrors diffAddedMentionUserIds in
// apps/server/src/utils/documentMentions.ts: member ids mentioned in the next
// accepted editorData that were absent from the previous accepted view. Order
// follows the extraction order; ids already present in the previous view are
// skipped.
func DiffAddedMentionUserIDs(previousEditorData, nextEditorData any) []string {
	previous := make(map[string]struct{})
	for _, id := range ExtractDocumentCommentMentionedUserIDs(previousEditorData) {
		previous[id] = struct{}{}
	}

	var added []string
	for _, id := range ExtractDocumentCommentMentionedUserIDs(nextEditorData) {
		if _, ok := previous[id]; ok {
			continue
		}
		previous[id] = struct{}{}
		added = append(added, id)
	}
	return added
}
