package wiring

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func (d *artboardDraft) flushLayout(ctx context.Context) error {
	newRects := make(map[string]store.ArtboardRect, len(d.groups))
	for _, group := range d.groups {
		rects := make([]store.ArtboardRect, 0)
		for _, board := range d.boards {
			if board.rec.GroupID != nil && *board.rec.GroupID == group.ID {
				rects = append(rects, board.pageRect)
			}
		}
		newRects[group.ID] = wrapArtboardBoards(rects)
	}
	for i := range d.groups {
		for j := i + 1; j < len(d.groups); j++ {
			left := d.groups[i]
			right := d.groups[j]
			if left.PageID != right.PageID {
				continue
			}
			if artboardRectsOverlap(newRects[left.ID], newRects[right.ID]) {
				return artboardOpFail(
					"invalid",
					fmt.Sprintf(
						"The frame of group %q lands on group %q. A frame reaches 144 above and 48 around its boards: move the boards of one group so the two frames are apart.",
						left.Title, right.Title,
					),
				)
			}
		}
	}
	for index := range d.groups {
		desired := newRects[d.groups[index].ID]
		if d.groups[index].Rect == desired {
			continue
		}
		updated, err := d.store.UpdateGroup(ctx, d.groups[index].ID, store.ArtboardGroupPatch{
			Rect: &desired,
		})
		if err != nil {
			return err
		}
		updated.Rect = desired
		d.groups[index] = *updated
	}
	origins := make(map[string]store.ArtboardRect, len(d.groups))
	for _, group := range d.groups {
		origins[group.ID] = group.Rect
	}
	for index := range d.boards {
		board := &d.boards[index]
		desired := board.pageRect
		if board.rec.GroupID != nil {
			if origin, ok := origins[*board.rec.GroupID]; ok {
				desired = store.ArtboardRect{
					X: board.pageRect.X - origin.X,
					Y: board.pageRect.Y - origin.Y,
					W: board.pageRect.W,
					H: board.pageRect.H,
				}
			}
		}
		if desired == board.stored {
			continue
		}
		if _, err := d.store.UpdateBoard(ctx, board.rec.ID, store.ArtboardBoardPatch{
			Rect: &desired,
		}); err != nil {
			return err
		}
		board.stored = desired
		board.rec.Rect = desired
	}
	return nil
}

func wrapArtboardBoards(rects []store.ArtboardRect) store.ArtboardRect {
	if len(rects) == 0 {
		return store.ArtboardRect{}
	}
	minX, minY := rects[0].X, rects[0].Y
	maxX := rects[0].X + rects[0].W
	maxY := rects[0].Y + rects[0].H
	for _, rect := range rects[1:] {
		minX = math.Min(minX, rect.X)
		minY = math.Min(minY, rect.Y)
		maxX = math.Max(maxX, rect.X+rect.W)
		maxY = math.Max(maxY, rect.Y+rect.H)
	}
	return store.ArtboardRect{
		X: minX - artboardGroupPaddingSide,
		Y: minY - artboardGroupPaddingTop,
		W: maxX - minX + artboardGroupPaddingSide*2,
		H: maxY - minY + artboardGroupPaddingTop + artboardGroupPaddingBottom,
	}
}

func artboardRectsOverlap(a, b store.ArtboardRect) bool {
	return a.W > 0 && a.H > 0 && b.W > 0 && b.H > 0 &&
		a.X < b.X+b.W && b.X < a.X+a.W &&
		a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func artboardSourceFromInput(board map[string]any) (*string, string, error) {
	raw, exists := board["source"]
	if !exists || raw == nil {
		return nil, "", nil
	}
	source, ok := raw.(map[string]any)
	if !ok {
		return nil, "", artboardOpFail("invalid", "board.source must be an object")
	}
	kind, _ := source["kind"].(string)
	if kind != "file" {
		return nil, "", artboardOpFail("invalid", `board.source.kind must be "file"`)
	}
	pathText, _ := source["path"].(string)
	normalized, valid := normalizeArtboardPath(pathText)
	if !valid {
		return nil, "", artboardOpFail("invalid", fmt.Sprintf("%q is not a valid artboard file path", pathText))
	}
	contentType := artboardContentType(normalized)
	return &normalized, contentType, nil
}

func artboardBoardType(requested string, sourcePath *string) (string, error) {
	switch requested {
	case "video":
		return "", artboardOpFail("invalid", "Video boards are not supported yet")
	case "decision":
		if sourcePath != nil {
			return "", artboardOpFail("invalid", "A decision board has no source")
		}
		return "decision", nil
	}
	if sourcePath == nil {
		return "", artboardOpFail("invalid", `A board needs a source unless its type is "decision"`)
	}
	derived := ""
	switch {
	case artboardIsImagePath(*sourcePath):
		derived = "image"
	case artboardIsHTMLPath(*sourcePath):
		derived = "html"
	default:
		return "", artboardOpFail(
			"invalid",
			fmt.Sprintf("%q is neither an HTML page nor an image a board can show", *sourcePath),
		)
	}
	if requested != "" && requested != derived {
		return "", artboardOpFail("invalid", fmt.Sprintf("%q makes an %q board", *sourcePath, derived))
	}
	return derived, nil
}

func validArtboardGroupKind(kind string) bool {
	switch kind {
	case "journey", "options", "references", "other":
		return true
	default:
		return false
	}
}

func optionalString(values map[string]any, key string) (string, bool) {
	raw, exists := values[key]
	if !exists || raw == nil {
		return "", false
	}
	text, ok := raw.(string)
	if !ok {
		return "", false
	}
	return text, strings.TrimSpace(text) != ""
}

func finiteNumber(value any) (float64, bool) {
	switch numeric := value.(type) {
	case json.Number:
		converted, err := numeric.Float64()
		if err != nil || math.IsNaN(converted) || math.IsInf(converted, 0) {
			return 0, false
		}
		return converted, true
	case float64:
		if math.IsNaN(numeric) || math.IsInf(numeric, 0) {
			return 0, false
		}
		return numeric, true
	case float32:
		converted := float64(numeric)
		if math.IsNaN(converted) || math.IsInf(converted, 0) {
			return 0, false
		}
		return converted, true
	case int:
		return float64(numeric), true
	case int64:
		return float64(numeric), true
	case int32:
		return float64(numeric), true
	default:
		return 0, false
	}
}

func stringCopy(value string) *string {
	copied := value
	return &copied
}

func pointerDiffers(left, right *string) bool {
	switch {
	case left == nil && right == nil:
		return false
	case left == nil || right == nil:
		return true
	default:
		return *left != *right
	}
}
