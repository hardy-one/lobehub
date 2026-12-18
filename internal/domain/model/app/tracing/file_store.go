package tracing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrPathEscape reports a path that would leave the file store root.
var ErrPathEscape = errors.New("tracing: file store path escapes root")

// FileTracingStore writes plain JSON payloads below
// .llm-generation-tracing/{scenario}/{promptVersion}-{promptHash}/{timestamp}_{shortId}.json
// and maintains a top-level latest.json symlink. It mirrors
// packages/llm-generation-tracing/src/store/file-store.ts.
//
// Unlike the baseline local store, safeSegment also maps the exact "." and ".."
// segments to "unknown" and every computed path is verified to stay inside the
// store root.
type FileTracingStore struct {
	root     string
	latestMu sync.Mutex
	linkSeq  atomic.Uint64
}

// NewFileTracingStore creates a file store rooted at
// <baseDir>/.llm-generation-tracing. An empty baseDir uses the current working
// directory.
func NewFileTracingStore(baseDir string) (*FileTracingStore, error) {
	if strings.TrimSpace(baseDir) == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("tracing: resolve working directory: %w", err)
		}
		baseDir = cwd
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("tracing: resolve file store root: %w", err)
	}
	return &FileTracingStore{root: filepath.Join(absBase, DefaultTracingDir)}, nil
}

// Root returns the absolute .llm-generation-tracing directory.
func (s *FileTracingStore) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

// Save atomically writes payload and updates latest.json. The returned key is
// always nil because local files are not globally addressable, so the database
// row's storage_key stays empty (matching the baseline FileTracingStore).
func (s *FileTracingStore) Save(ctx context.Context, payload TracingPayload) (*string, error) {
	if s == nil || strings.TrimSpace(s.root) == "" {
		return nil, errors.New("tracing: nil file store")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	scenario := safeSegment(payload.Scenario)
	bucket := safeSegment(payload.PromptVersion) + "-" + safeSegment(payload.PromptHash)
	dir := filepath.Join(s.root, scenario, bucket)
	if err := ensureWithin(s.root, dir); err != nil {
		return nil, err
	}

	timestamp := time.UnixMilli(payload.CreatedAt).UTC().Format("2006-01-02T15:04:05.000Z")
	timestamp = strings.ReplaceAll(timestamp, ":", "-")
	shortID := safeSegment(truncateRunes(payload.TracingID, 12))
	finalPath := filepath.Join(dir, timestamp+"_"+shortID+".json")
	if err := ensureWithin(dir, finalPath); err != nil {
		return nil, err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("tracing: create payload directory: %w", err)
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("tracing: marshal payload: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".trace-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("tracing: create temporary payload: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}

	if _, writeErr := tmp.Write(data); writeErr != nil {
		_ = tmp.Close()
		cleanup()
		return nil, fmt.Errorf("tracing: write payload: %w", writeErr)
	}
	if chmodErr := tmp.Chmod(0o644); chmodErr != nil {
		_ = tmp.Close()
		cleanup()
		return nil, fmt.Errorf("tracing: set payload permissions: %w", chmodErr)
	}
	if closeErr := tmp.Close(); closeErr != nil {
		cleanup()
		return nil, fmt.Errorf("tracing: close payload: %w", closeErr)
	}
	if err := ctx.Err(); err != nil {
		cleanup()
		return nil, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		cleanup()
		return nil, fmt.Errorf("tracing: publish payload: %w", err)
	}

	s.updateLatest(finalPath)
	return nil, nil
}

func (s *FileTracingStore) updateLatest(filePath string) {
	rel, err := filepath.Rel(s.root, filePath)
	if err != nil {
		return
	}

	s.latestMu.Lock()
	defer s.latestMu.Unlock()

	latestPath := filepath.Join(s.root, "latest.json")
	tmpLink := filepath.Join(s.root, fmt.Sprintf(".latest-%d-%d.tmp", os.Getpid(), s.linkSeq.Add(1)))
	_ = os.Remove(tmpLink)
	if err := os.Symlink(rel, tmpLink); err != nil {
		return
	}
	if err := os.Rename(tmpLink, latestPath); err != nil {
		_ = os.Remove(tmpLink)
	}
}

func safeSegment(value string) string {
	var builder strings.Builder
	builder.Grow(len(value))
	replacing := false
	for _, r := range value {
		if isSafeSegmentRune(r) {
			builder.WriteRune(r)
			replacing = false
			continue
		}
		if !replacing {
			builder.WriteByte('_')
			replacing = true
		}
	}
	segment := builder.String()
	switch segment {
	case "", ".", "..":
		return "unknown"
	default:
		return segment
	}
}

func isSafeSegmentRune(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '_' || r == '.' || r == '-'
}

func ensureWithin(root, target string) error {
	cleanRoot := filepath.Clean(root)
	cleanTarget := filepath.Clean(target)
	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPathEscape, err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: %q is outside %q", ErrPathEscape, target, cleanRoot)
	}
	return nil
}
