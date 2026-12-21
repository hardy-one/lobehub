package wiring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

const (
	artboardMaxFiles       = 500
	artboardMaxImageBytes  = 10 * 1024 * 1024
	artboardMaxPathLength  = 200
	artboardMaxTextBytes   = 512 * 1024
	artboardMaxTotalBytes  = 50 * 1024 * 1024
	artboardMaxEditCount   = 200
	artboardMaxDeleteCount = 500
	artboardMaxWriteCount  = 500
)

// ArtboardBlobStore is the object-storage contract for artboard file bytes.
// The backend key is deterministic: artboards/<artboardId>/files/<path>.
type ArtboardBlobStore interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, keys []string) error
}

// ArtboardFileRefResolver resolves an image reference from the conversation
// (for example <file id> or <image ref>) into image bytes. It is deferred to
// an attachment/file resolver; a nil resolver returns unavailable.
type ArtboardFileRefResolver interface {
	ResolveArtboardImage(
		ctx context.Context,
		scope tools.Scope,
		fileRef string,
	) ([]byte, string, error)
}

// ArtboardImportedCanvasPage is the entry page and its relative assets.
type ArtboardImportedCanvasPage struct {
	Entry  []byte
	Assets map[string][]byte
}

// ArtboardCanvasImporter copies one Canvas page into an artboard. A nil
// importer keeps fromCanvas writes unavailable instead of faking an import.
type ArtboardCanvasImporter interface {
	ImportArtboardCanvas(
		ctx context.Context,
		scope tools.Scope,
		canvasID string,
		version *int,
	) (*ArtboardImportedCanvasPage, error)
}

var artboardContentTypes = map[string]string{
	"css":   "text/css; charset=utf-8",
	"gif":   "image/gif",
	"htm":   "text/html; charset=utf-8",
	"html":  "text/html; charset=utf-8",
	"jpeg":  "image/jpeg",
	"jpg":   "image/jpeg",
	"js":    "text/javascript; charset=utf-8",
	"json":  "application/json; charset=utf-8",
	"mjs":   "text/javascript; charset=utf-8",
	"png":   "image/png",
	"svg":   "image/svg+xml",
	"txt":   "text/plain; charset=utf-8",
	"webp":  "image/webp",
	"woff":  "font/woff",
	"woff2": "font/woff2",
}

var artboardImageExtensions = map[string]bool{
	"gif": true, "jpeg": true, "jpg": true, "png": true, "svg": true, "webp": true,
}

var artboardTextExtensions = map[string]bool{
	"css": true, "htm": true, "html": true, "js": true, "json": true,
	"mjs": true, "svg": true, "txt": true,
}

func artboardExtension(filePath string) string {
	name := filePath
	if index := strings.LastIndex(name, "/"); index >= 0 {
		name = name[index+1:]
	}
	dot := strings.LastIndex(name, ".")
	if dot <= 0 || dot == len(name)-1 {
		return ""
	}
	return strings.ToLower(name[dot+1:])
}

func artboardContentType(filePath string) string {
	return artboardContentTypes[artboardExtension(filePath)]
}

func artboardIsImagePath(filePath string) bool {
	return artboardImageExtensions[artboardExtension(filePath)]
}

func artboardIsTextPath(filePath string) bool {
	return artboardTextExtensions[artboardExtension(filePath)]
}

func artboardIsHTMLPath(filePath string) bool {
	ext := artboardExtension(filePath)
	return ext == "html" || ext == "htm"
}

func normalizeArtboardPath(raw string) (string, bool) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(raw), "./")
	if trimmed == "" || len(trimmed) > artboardMaxPathLength || strings.HasPrefix(trimmed, "/") {
		return "", false
	}
	segments := strings.Split(trimmed, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." || len(segment) > artboardMaxPathLength {
			return "", false
		}
		for _, char := range segment {
			switch {
			case char >= 'a' && char <= 'z',
				char >= 'A' && char <= 'Z',
				char >= '0' && char <= '9',
				char == '_', char == '-', char == '.', char == '@':
			default:
				return "", false
			}
		}
	}
	if artboardContentType(trimmed) == "" {
		return "", false
	}
	return trimmed, true
}

func artboardFileKey(artboardID, filePath string) string {
	return "artboards/" + artboardID + "/files/" + filePath
}

func artboardFileSizeLimit(filePath string) int64 {
	if artboardIsImagePath(filePath) {
		return artboardMaxImageBytes
	}
	return artboardMaxTextBytes
}

type artboardFilePlan struct {
	writes     map[string][]byte
	writeOrder []string
	deletes    []string
	touched    []string
}

func (p *artboardFilePlan) empty() bool {
	return p == nil || (len(p.writes) == 0 && len(p.deletes) == 0)
}

func (p *artboardFilePlan) put(filePath string, data []byte) error {
	if int64(len(data)) > artboardFileSizeLimit(filePath) {
		return fmt.Errorf(
			"%w: %q is %d bytes; the limit is %d",
			tools.ErrInvalidInput, filePath, len(data), artboardFileSizeLimit(filePath),
		)
	}
	if p.writes == nil {
		p.writes = map[string][]byte{}
	}
	if _, exists := p.writes[filePath]; !exists {
		p.writeOrder = append(p.writeOrder, filePath)
	}
	p.writes[filePath] = data
	return nil
}

func (p *artboardFilePlan) touch(paths ...string) {
	seen := map[string]bool{}
	for _, existing := range p.touched {
		seen[existing] = true
	}
	for _, item := range paths {
		if item != "" && !seen[item] {
			seen[item] = true
			p.touched = append(p.touched, item)
		}
	}
}

// prepareArtboardFilePlan validates every change and computes all file bytes
// without persisting anything. Existing file bytes are read through the
// injected blob store only for edits.
func (a *ArtboardAdapter) prepareArtboardFilePlan(
	ctx context.Context,
	scope tools.Scope,
	artboardID string,
	changes *tools.ArtboardFiles,
	current []store.ArtboardFileRecord,
) (*artboardFilePlan, error) {
	plan := &artboardFilePlan{writes: map[string][]byte{}}
	if changes == nil {
		return plan, nil
	}
	if len(changes.Writes) > artboardMaxWriteCount {
		return nil, fmt.Errorf("%w: too many file writes", tools.ErrInvalidInput)
	}
	if len(changes.Edits) > artboardMaxEditCount {
		return nil, fmt.Errorf("%w: too many file edits", tools.ErrInvalidInput)
	}
	if len(changes.Deletes) > artboardMaxDeleteCount {
		return nil, fmt.Errorf("%w: too many file deletes", tools.ErrInvalidInput)
	}

	sizes := map[string]int64{}
	for _, file := range current {
		sizes[file.Path] = file.Size
	}

	for index, write := range changes.Writes {
		rawPath, ok := normalizeArtboardPath(write.Path)
		if !ok {
			return nil, fmt.Errorf(
				"%w: writes[%d].path %q is not a valid artboard file path",
				tools.ErrInvalidInput, index, write.Path,
			)
		}
		if write.FromCanvas != nil {
			if a.canvasImporter == nil {
				return nil, fmt.Errorf(
					"%w: artboard fromCanvas import requires a canvas runtime adapter",
					tools.ErrUnavailable,
				)
			}
			page, err := a.canvasImporter.ImportArtboardCanvas(
				ctx, scope, write.FromCanvas.CanvasID, write.FromCanvas.Version,
			)
			if err != nil {
				return nil, err
			}
			if page == nil {
				return nil, fmt.Errorf(
					"%w: canvas %q could not be imported",
					tools.ErrFailedPrecondition, write.FromCanvas.CanvasID,
				)
			}
			if err := plan.put(rawPath, page.Entry); err != nil {
				return nil, err
			}
			sizes[rawPath] = int64(len(page.Entry))
			dir := ""
			if index := strings.LastIndex(rawPath, "/"); index >= 0 {
				dir = rawPath[:index+1]
			}
			for assetPath, bytes := range page.Assets {
				normalizedAsset, ok := normalizeArtboardPath(assetPath)
				if !ok {
					return nil, fmt.Errorf(
						"%w: canvas asset path %q is not valid", tools.ErrInvalidInput, assetPath,
					)
				}
				targetPath := dir + normalizedAsset
				if _, ok := normalizeArtboardPath(targetPath); !ok {
					return nil, fmt.Errorf(
						"%w: canvas asset path %q is not valid", tools.ErrInvalidInput, targetPath,
					)
				}
				if err := plan.put(targetPath, bytes); err != nil {
					return nil, err
				}
				sizes[targetPath] = int64(len(bytes))
			}
			continue
		}
		if strings.TrimSpace(write.FileRef) != "" {
			if !artboardIsImagePath(rawPath) {
				return nil, fmt.Errorf(
					"%w: %q takes text content; only image paths can be written from fileRef",
					tools.ErrInvalidInput, rawPath,
				)
			}
			if a.images == nil {
				return nil, fmt.Errorf(
					"%w: artboard fileRef resolution requires a file resolver adapter",
					tools.ErrUnavailable,
				)
			}
			data, contentType, err := a.images.ResolveArtboardImage(ctx, scope, write.FileRef)
			if err != nil {
				return nil, err
			}
			if len(data) == 0 {
				return nil, fmt.Errorf(
					"%w: fileRef %q did not resolve to an accessible image",
					tools.ErrPermissionDenied, write.FileRef,
				)
			}
			if contentType != "" && !strings.HasPrefix(contentType, "image/") {
				return nil, fmt.Errorf(
					"%w: fileRef %q is not an image",
					tools.ErrInvalidInput, write.FileRef,
				)
			}
			if err := plan.put(rawPath, data); err != nil {
				return nil, err
			}
			sizes[rawPath] = int64(len(data))
			continue
		}
		if !artboardIsTextPath(rawPath) {
			return nil, fmt.Errorf(
				"%w: %q is binary; write it from fileRef instead of text content",
				tools.ErrInvalidInput, rawPath,
			)
		}
		data := []byte(write.Content)
		if err := plan.put(rawPath, data); err != nil {
			return nil, err
		}
		sizes[rawPath] = int64(len(data))
	}

	existingByPath := make(map[string]store.ArtboardFileRecord, len(current))
	for _, file := range current {
		existingByPath[file.Path] = file
	}
	for index, edit := range changes.Edits {
		rawPath, ok := normalizeArtboardPath(edit.Path)
		if !ok {
			return nil, fmt.Errorf(
				"%w: edits[%d].path %q is not a valid artboard file path",
				tools.ErrInvalidInput, index, edit.Path,
			)
		}
		if !artboardIsTextPath(rawPath) {
			return nil, fmt.Errorf(
				"%w: %q is not a text file and cannot be edited", tools.ErrInvalidInput, rawPath,
			)
		}
		if strings.TrimSpace(edit.OldText) == "" {
			return nil, fmt.Errorf("%w: edits[%d].oldText is required", tools.ErrInvalidInput, index)
		}
		var currentBytes []byte
		if pending, ok := plan.writes[rawPath]; ok {
			currentBytes = pending
		} else if existing, ok := existingByPath[rawPath]; ok {
			if a.blobs == nil {
				return nil, fmt.Errorf(
					"%w: artboard blob storage is not configured", tools.ErrUnavailable,
				)
			}
			data, err := a.blobs.Get(ctx, existing.Key)
			if err != nil {
				return nil, fmt.Errorf(
					"%w: artboard file %q is unavailable", tools.ErrUnavailable, rawPath,
				)
			}
			currentBytes = data
		} else {
			return nil, fmt.Errorf(
				"%w: artboard has no file %q to edit", tools.ErrInvalidInput, rawPath,
			)
		}
		text := string(currentBytes)
		count := strings.Count(text, edit.OldText)
		if count == 0 {
			return nil, fmt.Errorf(
				"%w: text to replace was not found in %q", tools.ErrInvalidInput, rawPath,
			)
		}
		if count > 1 {
			return nil, fmt.Errorf(
				"%w: text to replace appears %d times in %q", tools.ErrInvalidInput, count, rawPath,
			)
		}
		updated := []byte(strings.Replace(text, edit.OldText, edit.NewText, 1))
		if err := plan.put(rawPath, updated); err != nil {
			return nil, err
		}
		sizes[rawPath] = int64(len(updated))
	}

	for index, rawPath := range changes.Deletes {
		normalized, ok := normalizeArtboardPath(rawPath)
		if !ok {
			return nil, fmt.Errorf(
				"%w: deletes[%d] %q is not a valid artboard file path",
				tools.ErrInvalidInput, index, rawPath,
			)
		}
		delete(plan.writes, normalized)
		delete(sizes, normalized)
		plan.deletes = append(plan.deletes, normalized)
	}

	if len(sizes) > artboardMaxFiles {
		return nil, fmt.Errorf(
			"%w: an artboard holds at most %d files; this would make %d",
			tools.ErrInvalidInput, artboardMaxFiles, len(sizes),
		)
	}
	var total int64
	for _, size := range sizes {
		total += size
	}
	if total > artboardMaxTotalBytes {
		return nil, fmt.Errorf(
			"%w: artboard files would total %d bytes; the limit is %d",
			tools.ErrInvalidInput, total, artboardMaxTotalBytes,
		)
	}
	plan.touch(plan.writeOrder...)
	plan.touch(plan.deletes...)
	return plan, nil
}

func (a *ArtboardAdapter) applyArtboardFilePlan(
	ctx context.Context,
	scope tools.Scope,
	artboardID string,
	plan *artboardFilePlan,
) error {
	if plan == nil || plan.empty() {
		return nil
	}
	if a.blobs == nil {
		return fmt.Errorf("%w: artboard blob storage is not configured", tools.ErrUnavailable)
	}
	for _, filePath := range plan.writeOrder {
		data := plan.writes[filePath]
		if err := a.blobs.Put(
			ctx, artboardFileKey(artboardID, filePath), data, artboardContentType(filePath),
		); err != nil {
			return fmt.Errorf("%w: artboard blob write failed", tools.ErrUnavailable)
		}
	}
	if len(plan.deletes) > 0 {
		keys := make([]string, 0, len(plan.deletes))
		for _, filePath := range plan.deletes {
			keys = append(keys, artboardFileKey(artboardID, filePath))
		}
		if err := a.blobs.Delete(ctx, keys); err != nil {
			return fmt.Errorf("%w: artboard blob delete failed", tools.ErrUnavailable)
		}
	}
	written := make([]store.ArtboardFileWriteRecord, 0, len(plan.writeOrder))
	for _, filePath := range plan.writeOrder {
		data := plan.writes[filePath]
		sum := sha256.Sum256(data)
		written = append(written, store.ArtboardFileWriteRecord{
			Path:        filePath,
			Hash:        hex.EncodeToString(sum[:]),
			Size:        int64(len(data)),
			ContentType: artboardContentType(filePath),
			Key:         artboardFileKey(artboardID, filePath),
		})
	}
	storeAdapter, err := a.artboardStore(scope)
	if err != nil {
		return err
	}
	if err := storeAdapter.InTx(ctx, func(tx *store.ArtboardStore) error {
		return tx.ReplaceArtboardFiles(ctx, artboardID, written, plan.deletes)
	}); err != nil {
		return mapWorkspaceToolError(err)
	}
	return mapWorkspaceToolError(storeAdapter.Touch(ctx, artboardID))
}

func (a *ArtboardAdapter) requireFileRuntime(changes *tools.ArtboardFiles) error {
	if changes == nil {
		return nil
	}
	if len(changes.Writes) == 0 && len(changes.Edits) == 0 && len(changes.Deletes) == 0 {
		return nil
	}
	if a.blobs == nil {
		return fmt.Errorf(
			"%w: artboard blob storage is not configured; file changes are deferred",
			tools.ErrUnavailable,
		)
	}
	return nil
}

func artboardTouchedFiles(plan *artboardFilePlan) []string {
	if plan == nil {
		return []string{}
	}
	return append([]string{}, plan.touched...)
}
