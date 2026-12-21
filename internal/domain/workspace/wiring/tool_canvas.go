package wiring

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	canvasEntryPath        = "index.html"
	canvasMaxFiles         = 64
	canvasMaxTextFileBytes = 512 * 1024
	canvasMaxFileBytes     = 5 * 1024 * 1024
	canvasMaxTotalBytes    = 20 * 1024 * 1024
	canvasReadTextBudget   = 60_000
)

// CanvasBlobStore is the object-storage contract for canvas manifest and blob
// bytes. Keys follow canvas/<ownerId>/blobs/<sha256> and
// canvas/<ownerId>/<canvasId>/manifests/<sha256>.json.
type CanvasBlobStore interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Get(ctx context.Context, key string) ([]byte, error)
}

// CanvasProjectFile is one validated project file passed to the front-end
// protocol validator.
type CanvasProjectFile struct {
	Path    string
	Content []byte
}

// CanvasValidationIssue is one project validation problem.
type CanvasValidationIssue struct {
	File    string
	Line    *int
	Message string
	Rule    string
}

// CanvasProjectValidator validates the canvas project against the
// @lobechat/canvas component/tag/runtime protocol. The component catalog and
// HTML rules live in the front-end package; a nil validator keeps canvas
// create/update unavailable instead of accepting unvalidated projects.
type CanvasProjectValidator interface {
	ValidateCanvasProject(
		ctx context.Context,
		scope tools.Scope,
		files []CanvasProjectFile,
	) ([]CanvasValidationIssue, error)
}

// CanvasFileRefResolver resolves a canvas write fileRef to bytes.
type CanvasFileRefResolver interface {
	ResolveCanvasFileRef(
		ctx context.Context,
		scope tools.Scope,
		fileRef string,
	) ([]byte, string, error)
}

// CanvasGuideSource provides the canvas guide text and the conversation's
// "guide read" flag (stored in message plugin state in the baseline).
type CanvasGuideSource interface {
	BuildCanvasGuide(ctx context.Context, scope tools.Scope) (string, error)
	HasReadCanvasGuide(ctx context.Context, scope tools.Scope) (bool, error)
}

// CanvasAdapterOption customizes a CanvasAdapter.
type CanvasAdapterOption func(*CanvasAdapter)

// WithCanvasClock overrides the store clock.
func WithCanvasClock(now func() time.Time) CanvasAdapterOption {
	return func(a *CanvasAdapter) {
		if a != nil && now != nil {
			a.now = now
		}
	}
}

// WithCanvasBlobStore injects the object store used for canvas files.
func WithCanvasBlobStore(blobs CanvasBlobStore) CanvasAdapterOption {
	return func(a *CanvasAdapter) {
		if a != nil {
			a.blobs = blobs
		}
	}
}

// WithCanvasProjectValidator injects the canvas project validator.
func WithCanvasProjectValidator(validator CanvasProjectValidator) CanvasAdapterOption {
	return func(a *CanvasAdapter) {
		if a != nil {
			a.validator = validator
		}
	}
}

// WithCanvasFileRefResolver injects fileRef resolution for canvas writes.
func WithCanvasFileRefResolver(resolver CanvasFileRefResolver) CanvasAdapterOption {
	return func(a *CanvasAdapter) {
		if a != nil {
			a.fileRefs = resolver
		}
	}
}

// WithCanvasGuideSource injects the canvas guide and guide-read state source.
func WithCanvasGuideSource(source CanvasGuideSource) CanvasAdapterOption {
	return func(a *CanvasAdapter) {
		if a != nil {
			a.guideSource = source
		}
	}
}

// CanvasAdapter implements tools.CanvasPort. Works/versions and canvas file
// metadata are persisted in PostgreSQL; bytes, project validation and guide
// state are injected ports that fail closed when absent.
type CanvasAdapter struct {
	db          *sql.DB
	now         func() time.Time
	blobs       CanvasBlobStore
	validator   CanvasProjectValidator
	fileRefs    CanvasFileRefResolver
	guideSource CanvasGuideSource
}

var _ tools.CanvasPort = (*CanvasAdapter)(nil)

// NewCanvasAdapter builds the real canvas tool port over db.
func NewCanvasAdapter(db *sql.DB, opts ...CanvasAdapterOption) *CanvasAdapter {
	adapter := &CanvasAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *CanvasAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: workspace database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func (a *CanvasAdapter) canvasStore(scope tools.Scope) (*store.CanvasStore, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, err
	}
	return store.NewCanvasStore(a.db, store.CanvasStoreOptions{
		UserID: userID, WorkspaceID: workspaceID, Clock: a.now,
	}), nil
}

var canvasTextExtensions = map[string]bool{
	"css": true, "csv": true, "html": true, "js": true, "json": true,
	"md": true, "mjs": true, "svg": true, "txt": true,
}

var canvasBinaryExtensions = map[string]bool{
	"avif": true, "gif": true, "ico": true, "jpeg": true, "jpg": true,
	"mp3": true, "mp4": true, "ogg": true, "otf": true, "png": true,
	"ttf": true, "wav": true, "webm": true, "webp": true, "woff": true,
	"woff2": true,
}

var canvasContentTypes = map[string]string{
	"avif": "image/avif", "css": "text/css; charset=utf-8",
	"csv": "text/csv; charset=utf-8", "gif": "image/gif",
	"html": "text/html; charset=utf-8", "ico": "image/x-icon",
	"jpeg": "image/jpeg", "jpg": "image/jpeg",
	"js":   "text/javascript; charset=utf-8",
	"json": "application/json; charset=utf-8",
	"md":   "text/markdown; charset=utf-8", "mjs": "text/javascript; charset=utf-8",
	"mp3": "audio/mpeg", "mp4": "video/mp4", "ogg": "audio/ogg",
	"otf": "font/otf", "png": "image/png", "svg": "image/svg+xml",
	"ttf": "font/ttf", "txt": "text/plain; charset=utf-8", "wav": "audio/wav",
	"webm": "video/webm", "webp": "image/webp", "woff": "font/woff",
	"woff2": "font/woff2",
}

func canvasExtension(filePath string) string {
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

func isCanvasTextPath(filePath string) bool {
	return canvasTextExtensions[canvasExtension(filePath)]
}

func canvasContentType(filePath string) string {
	if contentType, ok := canvasContentTypes[canvasExtension(filePath)]; ok {
		return contentType
	}
	return "application/octet-stream"
}

func normalizeCanvasPath(input string) (string, bool) {
	input = strings.ReplaceAll(strings.TrimSpace(input), "\\", "/")
	segments := make([]string, 0)
	for _, segment := range strings.Split(input, "/") {
		if segment == "" || segment == "." {
			continue
		}
		if segment == ".." {
			if len(segments) == 0 {
				return "", false
			}
			segments = segments[:len(segments)-1]
			continue
		}
		for _, char := range segment {
			switch {
			case char >= 'a' && char <= 'z',
				char >= 'A' && char <= 'Z',
				char >= '0' && char <= '9',
				char == '_', char == '-', char == '.', char == '@', char == ' ':
			default:
				return "", false
			}
		}
		segments = append(segments, segment)
	}
	if len(segments) == 0 {
		return "", false
	}
	return strings.Join(segments, "/"), true
}

func canvasBlobKey(ownerID, hash string) string {
	return "canvas/" + ownerID + "/blobs/" + hash
}

func canvasManifestKey(ownerID, canvasID, hash string) string {
	return "canvas/" + ownerID + "/" + canvasID + "/manifests/" + hash + ".json"
}

type canvasFileData struct {
	data        []byte
	contentType string
}

type canvasManifestFile struct {
	ContentType string `json:"contentType"`
	Hash        string `json:"hash"`
	Size        int64  `json:"size"`
}

type canvasManifest struct {
	Entry         string                        `json:"entry"`
	RuntimeMajor  int                           `json:"runtimeMajor"`
	SchemaVersion int                           `json:"schemaVersion"`
	Files         map[string]canvasManifestFile `json:"files"`
}

func (a *CanvasAdapter) requireFileRuntime() error {
	if a.blobs == nil {
		return fmt.Errorf(
			"%w: canvas object storage is deferred (no blob store configured)",
			tools.ErrUnavailable,
		)
	}
	if a.validator == nil {
		return fmt.Errorf(
			"%w: canvas project validation is deferred (no front-end protocol validator configured)",
			tools.ErrUnavailable,
		)
	}
	return nil
}

func (a *CanvasAdapter) applyCanvasChanges(
	ctx context.Context,
	scope tools.Scope,
	base map[string]canvasFileData,
	writes []tools.CanvasFileWrite,
	deletes []string,
	edits []tools.CanvasFileEdit,
) (map[string]canvasFileData, error) {
	files := make(map[string]canvasFileData, len(base)+len(writes))
	for key, value := range base {
		files[key] = value
	}
	for index, write := range writes {
		pathText, ok := normalizeCanvasPath(write.Path)
		if !ok {
			return nil, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("writes[%d].path %q is not a valid canvas path", index, write.Path),
			)
		}
		var (
			data        []byte
			contentType string
		)
		switch {
		case strings.TrimSpace(write.FileRef) != "":
			if a.fileRefs == nil {
				return nil, fmt.Errorf(
					"%w: canvas fileRef resolution is deferred (no resolver configured)",
					tools.ErrUnavailable,
				)
			}
			resolved, resolvedType, err := a.fileRefs.ResolveCanvasFileRef(ctx, scope, write.FileRef)
			if err != nil {
				return nil, err
			}
			data = resolved
			contentType = resolvedType
		case write.Encoding == "base64":
			decoded, err := base64.StdEncoding.DecodeString(write.Content)
			if err != nil {
				return nil, tools.NewError(
					tools.ErrorCodeInvalidArguments,
					fmt.Sprintf("writes[%d].content is not valid base64", index),
				)
			}
			data = decoded
		default:
			data = []byte(write.Content)
		}
		if strings.TrimSpace(contentType) == "" {
			contentType = canvasContentType(pathText)
		}
		files[pathText] = canvasFileData{data: data, contentType: contentType}
	}
	for index, edit := range edits {
		pathText, ok := normalizeCanvasPath(edit.Path)
		if !ok {
			return nil, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("edits[%d].path %q is not a valid canvas path", index, edit.Path),
			)
		}
		if !isCanvasTextPath(pathText) {
			return nil, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("edits[%d].path %q is not a text file", index, pathText),
			)
		}
		current, exists := files[pathText]
		if !exists {
			return nil, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("edits[%d] target %q does not exist", index, pathText),
			)
		}
		if edit.OldText == "" {
			return nil, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("edits[%d].oldText is required", index),
			)
		}
		text := string(current.data)
		count := strings.Count(text, edit.OldText)
		if count != 1 {
			return nil, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("edits[%d].oldText must appear exactly once in %q (found %d)", index, pathText, count),
			)
		}
		updated := strings.Replace(text, edit.OldText, edit.NewText, 1)
		files[pathText] = canvasFileData{data: []byte(updated), contentType: current.contentType}
	}
	for index, raw := range deletes {
		pathText, ok := normalizeCanvasPath(raw)
		if !ok {
			return nil, tools.NewError(
				tools.ErrorCodeInvalidArguments,
				fmt.Sprintf("deletes[%d] %q is not a valid canvas path", index, raw),
			)
		}
		delete(files, pathText)
	}
	return files, nil
}

func (a *CanvasAdapter) validateCanvasProject(
	ctx context.Context,
	scope tools.Scope,
	files map[string]canvasFileData,
) ([]tools.CanvasIssue, error) {
	issues := make([]tools.CanvasIssue, 0)
	if _, ok := files[canvasEntryPath]; !ok {
		issues = append(issues, tools.CanvasIssue{
			Rule: "entry", Message: "The project needs index.html as its entry page.",
		})
	}
	if len(files) > canvasMaxFiles {
		issues = append(issues, tools.CanvasIssue{
			Rule:    "file-count",
			Message: fmt.Sprintf("A canvas holds at most %d files; got %d.", canvasMaxFiles, len(files)),
		})
	}
	paths := make([]string, 0, len(files))
	var total int64
	for pathText, file := range files {
		paths = append(paths, pathText)
		size := int64(len(file.data))
		total += size
		extension := canvasExtension(pathText)
		if !canvasTextExtensions[extension] && !canvasBinaryExtensions[extension] {
			issues = append(issues, tools.CanvasIssue{
				File: pathText, Rule: "file-type",
				Message: fmt.Sprintf("Unsupported file extension %q.", extension),
			})
		}
		limit := int64(canvasMaxFileBytes)
		if isCanvasTextPath(pathText) {
			limit = canvasMaxTextFileBytes
		}
		if size > limit {
			issues = append(issues, tools.CanvasIssue{
				File: pathText, Rule: "file-size",
				Message: fmt.Sprintf("The file is %d bytes; the limit is %d.", size, limit),
			})
		}
	}
	if total > canvasMaxTotalBytes {
		issues = append(issues, tools.CanvasIssue{
			Rule:    "total-size",
			Message: fmt.Sprintf("The project is %d bytes; the limit is %d.", total, canvasMaxTotalBytes),
		})
	}
	sort.Strings(paths)
	projectFiles := make([]CanvasProjectFile, 0, len(paths))
	for _, pathText := range paths {
		projectFiles = append(projectFiles, CanvasProjectFile{
			Path: pathText, Content: files[pathText].data,
		})
	}
	portIssues, err := a.validator.ValidateCanvasProject(ctx, scope, projectFiles)
	if err != nil {
		return nil, err
	}
	for _, issue := range portIssues {
		issues = append(issues, tools.CanvasIssue{
			File: issue.File, Line: issue.Line, Message: issue.Message, Rule: issue.Rule,
		})
	}
	return issues, nil
}

func (a *CanvasAdapter) commitCanvas(
	ctx context.Context,
	scope tools.Scope,
	canvasID, ownerID string,
	files map[string]canvasFileData,
) (map[string]any, []store.CanvasFileRecord, error) {
	paths := make([]string, 0, len(files))
	for pathText := range files {
		paths = append(paths, pathText)
	}
	sort.Strings(paths)
	manifest := canvasManifest{
		Entry: canvasEntryPath, RuntimeMajor: 1, SchemaVersion: 1,
		Files: make(map[string]canvasManifestFile, len(paths)),
	}
	records := make([]store.CanvasFileRecord, 0, len(paths))
	var total int64
	for _, pathText := range paths {
		file := files[pathText]
		sum := sha256.Sum256(file.data)
		hash := hex.EncodeToString(sum[:])
		key := canvasBlobKey(ownerID, hash)
		contentType := canvasContentType(pathText)
		if strings.TrimSpace(file.contentType) != "" {
			contentType = file.contentType
		}
		if err := a.blobs.Put(ctx, key, file.data, contentType); err != nil {
			return nil, nil, fmt.Errorf("%w: canvas blob write failed", tools.ErrUnavailable)
		}
		size := int64(len(file.data))
		total += size
		manifest.Files[pathText] = canvasManifestFile{
			ContentType: contentType, Hash: hash, Size: size,
		}
		records = append(records, store.CanvasFileRecord{
			Path: pathText, Hash: hash, Size: size, ContentType: contentType, Key: key,
		})
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return nil, nil, err
	}
	manifestSum := sha256.Sum256(encoded)
	manifestKey := canvasManifestKey(ownerID, canvasID, hex.EncodeToString(manifestSum[:]))
	if err := a.blobs.Put(ctx, manifestKey, encoded, "application/json"); err != nil {
		return nil, nil, fmt.Errorf("%w: canvas manifest write failed", tools.ErrUnavailable)
	}
	metadata := map[string]any{
		"entry":        canvasEntryPath,
		"fileCount":    len(files),
		"manifestKey":  manifestKey,
		"runtimeMajor": 1,
		"totalSize":    total,
	}
	return metadata, records, nil
}

func (a *CanvasAdapter) loadCanvasProject(
	ctx context.Context,
	record *store.CanvasWorkRecord,
) (map[string]canvasFileData, error) {
	if record == nil || record.Metadata == nil {
		return map[string]canvasFileData{}, nil
	}
	canvasMeta, _ := record.Metadata["canvas"].(map[string]any)
	if canvasMeta == nil {
		return map[string]canvasFileData{}, nil
	}
	manifestKey, _ := canvasMeta["manifestKey"].(string)
	if strings.TrimSpace(manifestKey) == "" {
		return map[string]canvasFileData{}, nil
	}
	rawManifest, err := a.blobs.Get(ctx, manifestKey)
	if err != nil {
		return nil, fmt.Errorf("%w: canvas manifest is unavailable", tools.ErrUnavailable)
	}
	var manifest canvasManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return nil, fmt.Errorf("%w: canvas manifest is unreadable", tools.ErrUnavailable)
	}
	files := make(map[string]canvasFileData, len(manifest.Files))
	for pathText, entry := range manifest.Files {
		data, err := a.blobs.Get(ctx, canvasBlobKey(record.OwnerUserID, entry.Hash))
		if err != nil {
			return nil, fmt.Errorf(
				"%w: canvas file %q is unavailable", tools.ErrUnavailable, pathText,
			)
		}
		files[pathText] = canvasFileData{data: data, contentType: entry.ContentType}
	}
	return files, nil
}

// ReadGuide implements tools.CanvasPort.
func (a *CanvasAdapter) ReadGuide(
	ctx context.Context,
	scope tools.Scope,
) (string, error) {
	if a == nil || a.guideSource == nil {
		return "", fmt.Errorf(
			"%w: canvas guide/protocol is deferred (no guide source configured)",
			tools.ErrUnavailable,
		)
	}
	guide, err := a.guideSource.BuildCanvasGuide(ctx, scope)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(guide) == "" {
		return "", fmt.Errorf("%w: canvas guide is unavailable", tools.ErrUnavailable)
	}
	return guide, nil
}

// HasReadGuide implements tools.CanvasPort.
func (a *CanvasAdapter) HasReadGuide(
	ctx context.Context,
	scope tools.Scope,
) (bool, error) {
	if strings.TrimSpace(scope.TopicID) == "" {
		return true, nil
	}
	if a == nil || a.guideSource == nil {
		return false, fmt.Errorf(
			"%w: canvas guide state is deferred (no guide source configured)",
			tools.ErrUnavailable,
		)
	}
	return a.guideSource.HasReadCanvasGuide(ctx, scope)
}

// Create implements tools.CanvasPort.
func (a *CanvasAdapter) Create(
	ctx context.Context,
	scope tools.Scope,
	input tools.CanvasCreateInput,
) (tools.CanvasSaveOutcome, error) {
	if err := a.requireFileRuntime(); err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	canvasStore, err := a.canvasStore(scope)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return tools.CanvasSaveOutcome{}, tools.NewError(
			tools.ErrorCodeInvalidArguments, "canvas title is required",
		)
	}
	files, err := a.applyCanvasChanges(ctx, scope, nil, input.Files, nil, nil)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	issues, err := a.validateCanvasProject(ctx, scope, files)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	if len(issues) > 0 {
		return tools.CanvasSaveOutcome{
			OK: false, Issues: issues, Error: "The project did not validate.",
		}, nil
	}
	nano, err := kernel.NewNanoID(21)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	canvasID := "cvs_" + nano
	metadata, records, err := a.commitCanvas(ctx, scope, canvasID, scope.UserID, files)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	record, err := canvasStore.CreateCanvasWork(ctx, store.CanvasWorkCreate{
		CanvasID: canvasID, Title: title, Description: input.Description,
		Metadata: metadata, ToolName: "createCanvas",
		AgentID: stringPointer(scope.AgentID), TopicID: stringPointer(scope.TopicID),
		OperationID: stringPointer(scope.OperationID), ToolCallID: stringPointer(scope.ToolCallID),
	})
	if err != nil {
		return tools.CanvasSaveOutcome{}, mapCanvasToolError(err)
	}
	if err := canvasStore.ReplaceCanvasFiles(ctx, canvasID, record.OwnerUserID, records); err != nil {
		return tools.CanvasSaveOutcome{}, mapCanvasToolError(err)
	}
	return tools.CanvasSaveOutcome{
		OK: true, CanvasID: canvasID, Title: title,
		Description: input.Description, Metadata: metadata,
		FileCount: len(files),
	}, nil
}

func mapCanvasToolError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrCanvasVersionConflict) {
		return tools.NewError(
			tools.ErrorCodeConflict,
			"Canvas version conflict; read the latest version before saving again",
		)
	}
	return mapWorkspaceToolError(err)
}

func canvasMetadataMap(record *store.CanvasWorkRecord) map[string]any {
	if record == nil || record.Metadata == nil {
		return nil
	}
	canvasMeta, _ := record.Metadata["canvas"].(map[string]any)
	return canvasMeta
}

// Update implements tools.CanvasPort.
func (a *CanvasAdapter) Update(
	ctx context.Context,
	scope tools.Scope,
	input tools.CanvasUpdateInput,
) (tools.CanvasSaveOutcome, error) {
	if err := a.requireFileRuntime(); err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	canvasStore, err := a.canvasStore(scope)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	current, err := canvasStore.FindCanvas(ctx, input.CanvasID)
	if err != nil {
		return tools.CanvasSaveOutcome{}, mapCanvasToolError(err)
	}
	if current == nil {
		return tools.CanvasSaveOutcome{
			OK: false, Error: fmt.Sprintf("Canvas %q was not found.", input.CanvasID),
		}, nil
	}
	if current.OwnerUserID != scope.UserID {
		return tools.CanvasSaveOutcome{
			OK: false,
			Error: fmt.Sprintf(
				"Canvas %q belongs to another member; only its owner can update it. Read it and create a new canvas instead.",
				input.CanvasID,
			),
		}, nil
	}
	base, err := a.loadCanvasProject(ctx, current)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	files, err := a.applyCanvasChanges(
		ctx, scope, base, input.Writes, input.Deletes, input.Edits,
	)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	issues, err := a.validateCanvasProject(ctx, scope, files)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	if len(issues) > 0 {
		return tools.CanvasSaveOutcome{
			OK: false, Issues: issues, Error: "The project did not validate.",
		}, nil
	}
	title := ""
	if current.Title != nil {
		title = *current.Title
	}
	if input.Title != nil && strings.TrimSpace(*input.Title) != "" {
		title = strings.TrimSpace(*input.Title)
	}
	if title == "" {
		title = "Untitled"
	}
	description := current.Description
	if input.Description != nil {
		description = input.Description
	}
	metadata, records, err := a.commitCanvas(
		ctx, scope, input.CanvasID, current.OwnerUserID, files,
	)
	if err != nil {
		return tools.CanvasSaveOutcome{}, err
	}
	updated, err := canvasStore.UpdateCanvasWork(ctx, store.CanvasWorkUpdate{
		CanvasID: input.CanvasID, ExpectedVersion: current.Version,
		Title: title, Description: description, Metadata: metadata,
		ToolName: "updateCanvas", AgentID: stringPointer(scope.AgentID),
		TopicID: stringPointer(scope.TopicID), OperationID: stringPointer(scope.OperationID),
		ToolCallID: stringPointer(scope.ToolCallID),
	})
	if err != nil {
		return tools.CanvasSaveOutcome{}, mapCanvasToolError(err)
	}
	if err := canvasStore.ReplaceCanvasFiles(
		ctx, input.CanvasID, updated.OwnerUserID, records,
	); err != nil {
		return tools.CanvasSaveOutcome{}, mapCanvasToolError(err)
	}
	return tools.CanvasSaveOutcome{
		OK: true, CanvasID: input.CanvasID, Title: title,
		Description: description, Metadata: metadata, FileCount: len(files),
	}, nil
}

// Read implements tools.CanvasPort.
func (a *CanvasAdapter) Read(
	ctx context.Context,
	scope tools.Scope,
	input tools.CanvasReadInput,
) (*tools.CanvasReadOutcome, error) {
	canvasStore, err := a.canvasStore(scope)
	if err != nil {
		return nil, err
	}
	record, err := canvasStore.FindCanvas(ctx, input.CanvasID)
	if err != nil {
		return nil, mapCanvasToolError(err)
	}
	if record == nil {
		return nil, nil
	}
	metadata := canvasMetadataMap(record)
	manifestKey, _ := metadata["manifestKey"].(string)
	if strings.TrimSpace(manifestKey) == "" {
		return nil, nil
	}
	if a.blobs == nil {
		return nil, fmt.Errorf(
			"%w: canvas object storage is deferred (no blob store configured)",
			tools.ErrUnavailable,
		)
	}
	rawManifest, err := a.blobs.Get(ctx, manifestKey)
	if err != nil {
		return nil, fmt.Errorf("%w: canvas manifest is unavailable", tools.ErrUnavailable)
	}
	var manifest canvasManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return nil, fmt.Errorf("%w: canvas manifest is unreadable", tools.ErrUnavailable)
	}
	paths := make([]string, 0, len(manifest.Files))
	for pathText := range manifest.Files {
		paths = append(paths, pathText)
	}
	sort.Strings(paths)
	requested := map[string]bool{}
	for _, raw := range input.Paths {
		if normalized, ok := normalizeCanvasPath(raw); ok {
			requested[normalized] = true
		}
	}
	files := make([]tools.CanvasFileSummary, 0, len(paths))
	texts := make([]tools.CanvasTextFile, 0)
	budget := canvasReadTextBudget
	for _, pathText := range paths {
		entry := manifest.Files[pathText]
		files = append(files, tools.CanvasFileSummary{Path: pathText, Size: entry.Size})
		if !isCanvasTextPath(pathText) {
			continue
		}
		if len(requested) > 0 && !requested[pathText] {
			continue
		}
		data, err := a.blobs.Get(ctx, canvasBlobKey(record.OwnerUserID, entry.Hash))
		if err != nil {
			return nil, fmt.Errorf(
				"%w: canvas file %q is unavailable", tools.ErrUnavailable, pathText,
			)
		}
		text := string(data)
		count := utf8.RuneCountInString(text)
		if count > budget {
			texts = append(texts, tools.CanvasTextFile{
				Path:    pathText,
				Content: fmt.Sprintf("[%d characters; read this file on its own]", count),
			})
			continue
		}
		budget -= count
		texts = append(texts, tools.CanvasTextFile{Path: pathText, Content: text})
	}
	return &tools.CanvasReadOutcome{
		CanvasID: input.CanvasID, Title: record.Title,
		Description: record.Description, Files: files, Texts: texts,
	}, nil
}

// List implements tools.CanvasPort.
func (a *CanvasAdapter) List(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.CanvasSummary, error) {
	canvasStore, err := a.canvasStore(scope)
	if err != nil {
		return nil, err
	}
	records, err := canvasStore.ListCanvases(ctx, scope.AgentID, 20)
	if err != nil {
		return nil, mapCanvasToolError(err)
	}
	summaries := make([]tools.CanvasSummary, 0, len(records))
	for _, record := range records {
		summaries = append(summaries, tools.CanvasSummary{
			CanvasID: record.CanvasID, Title: record.Title,
			Description: record.Description,
			UpdatedAt:   formatWorkspaceToolTime(record.UpdatedAt),
		})
	}
	return summaries, nil
}
