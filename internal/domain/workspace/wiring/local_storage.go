package wiring

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// LocalFileBlobStore is a filesystem-backed object store implementing both
// ArtboardBlobStore and CanvasBlobStore. Keys are hashed so user-provided paths
// never escape the configured directory.
type LocalFileBlobStore struct {
	dir string
}

// NewLocalFileBlobStore prepares a local blob directory.
func NewLocalFileBlobStore(dir string) (*LocalFileBlobStore, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return nil, errors.New("workspace wiring: local blob directory is required")
	}
	absolute, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absolute, 0o755); err != nil {
		return nil, fmt.Errorf("workspace wiring: create blob directory: %w", err)
	}
	return &LocalFileBlobStore{dir: absolute}, nil
}

func (s *LocalFileBlobStore) pathFor(key string) (string, error) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return "", tools.ErrInvalidInput
	}
	sum := sha256.Sum256([]byte(trimmed))
	encoded := hex.EncodeToString(sum[:])
	return filepath.Join(s.dir, encoded[:2], encoded), nil
}

// Put writes one blob atomically under its hashed key.
func (s *LocalFileBlobStore) Put(
	ctx context.Context,
	key string,
	data []byte,
	_ string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := s.pathFor(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".blob-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		_ = os.Remove(tempName)
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	if err := os.Rename(tempName, target); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	return nil
}

// Get reads one blob.
func (s *LocalFileBlobStore) Get(ctx context.Context, key string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := s.pathFor(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(target)
}

// Delete removes the given blobs, ignoring keys that are already gone.
func (s *LocalFileBlobStore) Delete(ctx context.Context, keys []string) error {
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		target, err := s.pathFor(key)
		if err != nil {
			if errors.Is(err, tools.ErrInvalidInput) {
				continue
			}
			return err
		}
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

var (
	_ ArtboardBlobStore = (*LocalFileBlobStore)(nil)
	_ CanvasBlobStore   = (*LocalFileBlobStore)(nil)
)

const builtinCanvasGuide = `# Canvas guide

A Canvas is a small self-contained web project (index.html plus CSS, JS, JSON
and assets) rendered inside LobeHub. Use it for reports and analyses the user
will read, compare or revisit.

- The entry page is index.html; reference sibling files with relative paths.
- No build step and no network: fetch, XMLHttpRequest, WebSocket and remote
  scripts, images or stylesheets are rejected. Inline data or local JSON files.
- Limits: 64 files, 512 KB per text file, 20 MB total.
- Do not style html/body; the host owns the page frame.
- updateCanvas accepts edits (oldText -> newText, oldText must appear once),
  writes and deletes. Every successful save is a new validated version.
`

// BuiltinCanvasGuideSource serves the built-in canvas guide and tracks whether
// the topic has read it in topics.metadata.canvasGuideRead.
type BuiltinCanvasGuideSource struct {
	db  *sql.DB
	now func() time.Time
}

// NewBuiltinCanvasGuideSource creates the guide source over PostgreSQL.
func NewBuiltinCanvasGuideSource(db *sql.DB, now func() time.Time) (*BuiltinCanvasGuideSource, error) {
	if db == nil {
		return nil, errors.New("workspace wiring: canvas guide requires a database")
	}
	if now == nil {
		now = time.Now
	}
	return &BuiltinCanvasGuideSource{db: db, now: now}, nil
}

// BuildCanvasGuide returns the built-in guide and records the topic read flag.
func (s *BuiltinCanvasGuideSource) BuildCanvasGuide(
	ctx context.Context,
	scope tools.Scope,
) (string, error) {
	if s == nil || s.db == nil {
		return "", tools.ErrUnavailable
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return "", tools.ErrPermissionDenied
	}
	topicID := strings.TrimSpace(scope.TopicID)
	if topicID != "" {
		now := s.now().UTC()
		if _, err := s.db.ExecContext(ctx, `
			UPDATE topics
			SET metadata = COALESCE(metadata, '{}'::jsonb) || '{"canvasGuideRead": true}'::jsonb,
			    updated_at = $3
			WHERE id = $1 AND user_id = $2
			  AND (
			    ($4 = '' AND workspace_id IS NULL)
			    OR ($4 <> '' AND workspace_id = $4
			        AND (visibility IS NULL OR visibility = 'public' OR user_id = $2))
			  )`,
			topicID, userID, now, strings.TrimSpace(scope.WorkspaceID),
		); err != nil {
			return "", err
		}
	}
	return builtinCanvasGuide, nil
}

// HasReadCanvasGuide reports the topic metadata flag.
func (s *BuiltinCanvasGuideSource) HasReadCanvasGuide(
	ctx context.Context,
	scope tools.Scope,
) (bool, error) {
	topicID := strings.TrimSpace(scope.TopicID)
	if topicID == "" {
		return true, nil
	}
	if s == nil || s.db == nil {
		return false, tools.ErrUnavailable
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return false, tools.ErrPermissionDenied
	}
	var read bool
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE((metadata->>'canvasGuideRead')::boolean, false)
		FROM topics
		WHERE id = $1 AND user_id = $2
		  AND (
		    ($3 = '' AND workspace_id IS NULL)
		    OR ($3 <> '' AND workspace_id = $3
		        AND (visibility IS NULL OR visibility = 'public' OR user_id = $2))
		  )`, topicID, userID, strings.TrimSpace(scope.WorkspaceID),
	).Scan(&read)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return read, nil
}

// BasicCanvasProjectValidator enforces local canvas project invariants without
// a browser or front-end protocol package: index.html presence, safe relative
// paths, size limits, JSON validity and no remote resource references.
type BasicCanvasProjectValidator struct{}

// NewBasicCanvasProjectValidator creates the local validator.
func NewBasicCanvasProjectValidator() *BasicCanvasProjectValidator {
	return &BasicCanvasProjectValidator{}
}

// ValidateCanvasProject implements CanvasProjectValidator.
func (*BasicCanvasProjectValidator) ValidateCanvasProject(
	ctx context.Context,
	_ tools.Scope,
	files []CanvasProjectFile,
) ([]CanvasValidationIssue, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	issues := make([]CanvasValidationIssue, 0)
	if len(files) > canvasMaxFiles {
		issues = append(issues, CanvasValidationIssue{
			File: "index.html", Rule: "max-files", Message: "too many files in canvas project",
		})
	}
	totalBytes := 0
	seenPaths := map[string]struct{}{}
	hasIndex := false
	for _, file := range files {
		path := strings.TrimSpace(file.Path)
		if path == "" {
			issues = append(issues, CanvasValidationIssue{
				File: "<empty>", Rule: "path-required", Message: "file path is required",
			})
			continue
		}
		if strings.ContainsRune(path, 0) || strings.HasPrefix(path, "/") ||
			strings.Contains(path, "\\") || path == ".." || strings.HasPrefix(path, "../") ||
			strings.Contains(path, "/../") || strings.HasSuffix(path, "/..") {
			issues = append(issues, CanvasValidationIssue{
				File: path, Rule: "path-safe", Message: "file path must be relative and stay inside the project",
			})
			continue
		}
		if _, duplicate := seenPaths[path]; duplicate {
			issues = append(issues, CanvasValidationIssue{
				File: path, Rule: "path-unique", Message: "duplicate file path",
			})
			continue
		}
		seenPaths[path] = struct{}{}
		totalBytes += len(file.Content)
		if len(file.Content) > canvasMaxTextFileBytes {
			issues = append(issues, CanvasValidationIssue{
				File: path, Rule: "file-size", Message: "file exceeds the 512 KB limit",
			})
		}
		if path == "index.html" {
			hasIndex = true
		}
		lower := strings.ToLower(path)
		switch {
		case strings.HasSuffix(lower, ".json"):
			if !json.Valid(file.Content) {
				issues = append(issues, CanvasValidationIssue{
					File: path, Rule: "json-valid", Message: "file is not valid JSON",
				})
			}
		case strings.HasSuffix(lower, ".html"), strings.HasSuffix(lower, ".htm"):
			content := strings.ToLower(string(file.Content))
			if containsRemoteReference(content) {
				issues = append(issues, CanvasValidationIssue{
					File: path, Rule: "no-network", Message: "remote resource references are not allowed",
				})
			}
		case strings.HasSuffix(lower, ".js"):
			content := strings.ToLower(string(file.Content))
			if containsNetworkCall(content) {
				issues = append(issues, CanvasValidationIssue{
					File: path, Rule: "no-network", Message: "network calls are not allowed in canvas scripts",
				})
			}
		}
	}
	if !hasIndex {
		issues = append(issues, CanvasValidationIssue{
			File: "index.html", Rule: "index-required", Message: "index.html is required",
		})
	}
	if totalBytes > canvasMaxTotalBytes {
		issues = append(issues, CanvasValidationIssue{
			File: "index.html", Rule: "total-size", Message: "canvas project exceeds the 20 MB total limit",
		})
	}
	return issues, nil
}

func containsRemoteReference(content string) bool {
	for _, marker := range []string{`src="http`, `src='http`, `href="http`, `href='http`,
		`src="//`, `src='//`, `href="//`, `href='//`} {
		if strings.Contains(content, marker) {
			return true
		}
	}
	return false
}

func containsNetworkCall(content string) bool {
	for _, marker := range []string{"fetch(", "xmlhttprequest", "websocket("} {
		if strings.Contains(content, marker) {
			return true
		}
	}
	return false
}

var (
	_ CanvasGuideSource      = (*BuiltinCanvasGuideSource)(nil)
	_ CanvasProjectValidator = (*BasicCanvasProjectValidator)(nil)
)
