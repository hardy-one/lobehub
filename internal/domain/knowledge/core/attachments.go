package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// File access scopes mirror packages/types/src/files/upload.ts. The scope is
// an access boundary (agent-share provenance), not a file origin; stores use
// it to filter rows and parse documents without trusting caller-supplied
// metadata. The zero value is invalid: callers must pass an explicit scope so
// an omitted scope can never silently read ordinary files on behalf of an
// agent-share visitor.
const (
	FileAccessScopeTypeOrdinary   = "ordinary"
	FileAccessScopeTypeAgentShare = "agentShare"
)

// FileAccessScope is the Go equivalent of the baseline discriminated union:
//
//	{ type: 'ordinary' } | { type: 'agentShare', shareId, visitorUserId }
//
// TopicID is optional provenance carried by newer callers; the baseline
// packages/types/src/files/upload.ts only requires shareId and visitorUserId.
// JSON tags follow the baseline camelCase wire shape and omit unrelated
// provenance fields from an ordinary scope.
type FileAccessScope struct {
	Type          string `json:"type"`
	ShareID       string `json:"shareId,omitempty"`
	VisitorUserID string `json:"visitorUserId,omitempty"`
	TopicID       string `json:"topicId,omitempty"`
}

// OrdinaryFileAccessScope returns the `{ type: 'ordinary' }` scope.
func OrdinaryFileAccessScope() FileAccessScope {
	return FileAccessScope{Type: FileAccessScopeTypeOrdinary}
}

// AgentShareFileAccessScope returns an agent-share provenance scope.
func AgentShareFileAccessScope(shareID, visitorUserID string) FileAccessScope {
	return FileAccessScope{
		Type:          FileAccessScopeTypeAgentShare,
		ShareID:       shareID,
		VisitorUserID: visitorUserID,
	}
}

// AgentShareFileAccessScopeWithTopic returns an agent-share provenance scope
// that also carries an optional topic id.
func AgentShareFileAccessScopeWithTopic(shareID, visitorUserID, topicID string) FileAccessScope {
	scope := AgentShareFileAccessScope(shareID, visitorUserID)
	scope.TopicID = topicID
	return scope
}

// Validate checks the scope shape. Ordinary scopes must not carry agent-share
// provenance; agent-share scopes require both shareId and visitorUserId.
func (scope FileAccessScope) Validate() error {
	switch scope.Type {
	case FileAccessScopeTypeOrdinary:
		if scope.ShareID != "" || scope.VisitorUserID != "" || scope.TopicID != "" {
			return fmt.Errorf("%w: ordinary scope must not carry agent-share provenance", ErrInvalidFileAccessScope)
		}
		return nil
	case FileAccessScopeTypeAgentShare:
		if scope.ShareID == "" || scope.VisitorUserID == "" {
			return fmt.Errorf("%w: agent-share scope requires shareId and visitorUserId", ErrInvalidFileAccessScope)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported scope type %q", ErrInvalidFileAccessScope, scope.Type)
	}
}

// IsValidFileAccessScope reports whether scope has a valid shape.
func IsValidFileAccessScope(scope FileAccessScope) bool {
	return scope.Validate() == nil
}

var (
	// ErrInvalidFileAccessScope is returned when a caller omits or forges the
	// file access scope.
	ErrInvalidFileAccessScope = errors.New("knowledge: invalid file access scope")
	// ErrAttachmentFileLookupRequired is returned when no file lookup port was
	// supplied for a non-empty resolution request.
	ErrAttachmentFileLookupRequired = errors.New("knowledge: attachment file lookup is required")
	// ErrFileURLAccessorRequired is returned when a URL needs signing/access
	// resolution and no accessor port was supplied.
	ErrFileURLAccessorRequired = errors.New("knowledge: file url accessor is required")
	// ErrDocumentParserRequired is returned when ResolveAttachmentsByFileIDs
	// has no parser port to parse non-media attachments.
	ErrDocumentParserRequired = errors.New("knowledge: document parser is required")
	// ErrFileProxyURLBuilderRequired is returned when metadata resolution has
	// no proxy URL builder for downloadUrl.
	ErrFileProxyURLBuilderRequired = errors.New("knowledge: file proxy url builder is required")
)

// ChatFileItem mirrors ChatFileItem in packages/types/src/message/ui/chat.ts.
// Optional fields are pointers/omitempty: Content is nil when the parser
// returned no content; OriginalCharCount is nil when metadata has no finite
// originalCharCount; Inaccessible is not set by attachment resolution.
type ChatFileItem struct {
	Content           *string  `json:"content,omitempty"`
	DownloadURL       string   `json:"downloadUrl,omitempty"`
	FileType          string   `json:"fileType"`
	ID                string   `json:"id"`
	Inaccessible      bool     `json:"inaccessible,omitempty"`
	Name              string   `json:"name"`
	OriginalCharCount *float64 `json:"originalCharCount,omitempty"`
	Size              int64    `json:"size"`
	URL               string   `json:"url"`
}

// ChatImageItem mirrors ChatImageItem in packages/types/src/message/common/image.ts.
// Attachment resolution populates Alt, ID, MimeType and URL; the intrinsic
// dimension fields are modelled for wire equivalence and stay nil.
type ChatImageItem struct {
	Alt       string   `json:"alt"`
	Height    *float64 `json:"height,omitempty"`
	ID        string   `json:"id"`
	MimeType  string   `json:"mimeType,omitempty"`
	Ratio     *float64 `json:"ratio,omitempty"`
	Thumbhash string   `json:"thumbhash,omitempty"`
	URL       string   `json:"url"`
	Width     *float64 `json:"width,omitempty"`
}

// ChatVideoItem mirrors ChatVideoItem in packages/types/src/message/ui/video.ts.
type ChatVideoItem struct {
	Alt string `json:"alt"`
	ID  string `json:"id"`
	URL string `json:"url"`
}

// ChatAudioItem mirrors ChatAudioItem in packages/types/src/message/ui/audio.ts.
// Codec is nil unless metadata.codec is a string; DurationMs is nil unless
// metadata.durationMs is a positive finite number (rounded up to whole ms);
// MimeType is metadata.mimeType when it is a string, else the file type. An
// optional empty string collapses to its zero value/omitted JSON field.
type ChatAudioItem struct {
	Alt        string   `json:"alt"`
	Codec      *string  `json:"codec,omitempty"`
	DurationMs *float64 `json:"durationMs,omitempty"`
	ID         string   `json:"id"`
	MimeType   string   `json:"mimeType,omitempty"`
	URL        string   `json:"url"`
}

// AudioMetadata is the baseline getAudioMetadata projection
// (Pick<ChatAudioItem, 'codec' | 'durationMs' | 'mimeType'>).
type AudioMetadata struct {
	Codec      *string  `json:"codec,omitempty"`
	DurationMs *float64 `json:"durationMs,omitempty"`
	MimeType   string   `json:"mimeType"`
}

// ResolvedAttachments mirrors ResolvedAttachments in
// apps/server/src/services/file/resolveAttachments.ts. All slices are
// initialized (never nil) on success, matching the baseline empty arrays.
type ResolvedAttachments struct {
	AudioList      []ChatAudioItem `json:"audioList"`
	FileList       []ChatFileItem  `json:"fileList"`
	ImageList      []ChatImageItem `json:"imageList"`
	OrderedFileIDs []string        `json:"orderedFileIds"`
	VideoList      []ChatVideoItem `json:"videoList"`
	Warnings       []string        `json:"warnings"`
}

// AttachmentFileRecord is the subset of a `files` row read by attachment
// resolution: id, fileType, name, size, url and jsonb metadata. Size is
// nullable/optional so a missing value falls back to 0 per `size ?? 0`.
type AttachmentFileRecord struct {
	ID       string         `json:"id"`
	FileType string         `json:"fileType"`
	Name     string         `json:"name"`
	Size     *int64         `json:"size,omitempty"`
	URL      string         `json:"url"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// AttachmentParsedDocument is the parsed document projection read by
// resolveAttachmentsByFileIds: content (nil means undefined/null) and metadata
// (readOriginalCharCount reads only metadata.originalCharCount).
type AttachmentParsedDocument struct {
	Content  *string        `json:"content,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// AttachmentFileLookup replaces FileModel.findByIds(ids, accessScope).
// Implementations must scope rows to scope and return any matching row order.
type AttachmentFileLookup interface {
	FindByIDs(ctx context.Context, ids []string, scope FileAccessScope) ([]AttachmentFileRecord, error)
}

// FileURLAccessor replaces FileService.getFileAccessUrl(file) and
// FileService.getFullFileUrl(url). Returning ("", nil) triggers the baseline
// `|| file.url` fallback; returning an error aborts resolution.
type FileURLAccessor interface {
	GetFileAccessURL(ctx context.Context, file AttachmentFileRecord) (string, error)
	GetFullFileURL(ctx context.Context, storedURL string) (string, error)
}

// DocumentParser replaces DocumentService.parseFile(fileId, accessScope).
// Returning an error from an ordinary document is converted into a warning;
// the same file still enters fileList with empty content.
type DocumentParser interface {
	ParseFile(ctx context.Context, fileID string, scope FileAccessScope) (*AttachmentParsedDocument, error)
}

// FileProxyURLBuilder builds the public `/f/:id` link used as downloadUrl.
type FileProxyURLBuilder interface {
	BuildFileProxyURL(fileID string) string
}

// FileProxyURLBuilderFunc adapts a function to FileProxyURLBuilder.
type FileProxyURLBuilderFunc func(fileID string) string

// BuildFileProxyURL implements FileProxyURLBuilder.
func (f FileProxyURLBuilderFunc) BuildFileProxyURL(fileID string) string {
	if f == nil {
		return ""
	}
	return f(fileID)
}

// ResolveAttachmentsInput carries the caller scope and ordered file ids for
// ResolveAttachmentsByFileIDs. Scope must be explicit (see FileAccessScope).
type ResolveAttachmentsInput struct {
	FileIDs []string
	Scope   FileAccessScope
}

// ResolveAttachmentMetadataInput carries the caller scope and ordered file ids
// for ResolveAttachmentMetadata. SignURLs mirrors `signUrls = true`: nil means
// true; false leaves file.url untouched and never calls FileURLAccessor.
type ResolveAttachmentMetadataInput struct {
	FileIDs  []string
	Scope    FileAccessScope
	SignURLs *bool
}

type attachmentResolution struct {
	missing           bool
	parseError        bool
	id                string
	file              AttachmentFileRecord
	fileType          string
	resolvedURL       string
	content           *string
	originalCharCount *float64
}

func newResolvedAttachments() ResolvedAttachments {
	return ResolvedAttachments{
		AudioList:      []ChatAudioItem{},
		FileList:       []ChatFileItem{},
		ImageList:      []ChatImageItem{},
		OrderedFileIDs: []string{},
		VideoList:      []ChatVideoItem{},
		Warnings:       []string{},
	}
}

func dedupeFileIDs(fileIDs []string) []string {
	result := make([]string, 0, len(fileIDs))
	seen := make(map[string]bool, len(fileIDs))
	for _, id := range fileIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	return result
}

func attachmentSize(size *int64) int64 {
	if size == nil {
		return 0
	}
	return *size
}

func nonEmptyOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func isMediaFileType(fileType string) bool {
	return strings.HasPrefix(fileType, "image") ||
		strings.HasPrefix(fileType, "video") ||
		strings.HasPrefix(fileType, "audio")
}

// runConcurrently runs fn for every index concurrently, mirroring the
// baseline Promise.all fan-out. On the first error it cancels the shared
// context so in-flight ports can stop promptly, waits for every goroutine to
// exit (no leak), and returns that first error. Results live in caller-owned
// indexed slots, so output order stays deterministic.
func runConcurrently(ctx context.Context, count int, fn func(ctx context.Context, index int) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if count == 0 {
		return nil
	}

	child, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		waitGroup sync.WaitGroup
		once      sync.Once
		firstErr  error
	)
	recordError := func(err error) {
		if err == nil {
			return
		}
		once.Do(func() {
			firstErr = err
			cancel()
		})
	}

	waitGroup.Add(count)
	for index := 0; index < count; index++ {
		go func(index int) {
			defer waitGroup.Done()
			if err := child.Err(); err != nil {
				recordError(err)
				return
			}
			recordError(fn(child, index))
		}(index)
	}
	waitGroup.Wait()

	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

// ResolveAttachmentsByFileIDs mirrors resolveAttachmentsByFileIds in
// apps/server/src/services/file/resolveAttachments.ts.
//
// It validates the explicit scope, short-circuits empty input without touching
// any port, dedupes ids preserving first occurrence, resolves every unique id
// concurrently (preserving caller order in the output), and returns the same
// warnings verbatim:
//
//   - missing record: `Attachment "<id>" was not found and skipped.`
//   - document parse failure: `File "<name>" was attached but its contents could not be extracted.`
//
// When the lookup returns zero records the baseline returns an empty result
// without missing warnings; that behavior is preserved. Lookup, URL accessor
// and context errors propagate; document parse errors are caught into a warning
// and the file still enters fileList. file.url is the fallback whenever the
// URL accessor returns an empty string.
func ResolveAttachmentsByFileIDs(
	ctx context.Context,
	input ResolveAttachmentsInput,
	lookup AttachmentFileLookup,
	urlAccessor FileURLAccessor,
	parser DocumentParser,
) (ResolvedAttachments, error) {
	result := newResolvedAttachments()
	if err := input.Scope.Validate(); err != nil {
		return result, err
	}
	if len(input.FileIDs) == 0 {
		return result, nil
	}
	if lookup == nil {
		return result, ErrAttachmentFileLookupRequired
	}
	if urlAccessor == nil {
		return result, ErrFileURLAccessorRequired
	}
	if parser == nil {
		return result, ErrDocumentParserRequired
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	dedupedFileIDs := dedupeFileIDs(input.FileIDs)
	fileRecords, err := lookup.FindByIDs(ctx, dedupedFileIDs, input.Scope)
	if err != nil {
		return result, err
	}
	if len(fileRecords) == 0 {
		return result, nil
	}

	recordByID := make(map[string]AttachmentFileRecord, len(fileRecords))
	for _, record := range fileRecords {
		recordByID[record.ID] = record
	}

	entries := make([]attachmentResolution, len(dedupedFileIDs))
	err = runConcurrently(ctx, len(dedupedFileIDs), func(ctx context.Context, index int) error {
		id := dedupedFileIDs[index]
		file, found := recordByID[id]
		if !found {
			entries[index] = attachmentResolution{id: id, missing: true}
			return nil
		}

		resolvedURL, accessErr := urlAccessor.GetFileAccessURL(ctx, file)
		if accessErr != nil {
			return accessErr
		}
		if resolvedURL == "" {
			resolvedURL = file.URL
		}

		fileType := file.FileType
		entry := attachmentResolution{
			id:          id,
			file:        file,
			fileType:    fileType,
			resolvedURL: resolvedURL,
		}
		if isMediaFileType(fileType) {
			entries[index] = entry
			return nil
		}

		document, parseErr := parser.ParseFile(ctx, file.ID, input.Scope)
		if parseErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			entry.parseError = true
		} else if document == nil {
			entry.parseError = true
		} else {
			entry.content = document.Content
			entry.originalCharCount = ReadOriginalCharCount(document.Metadata)
		}
		entries[index] = entry
		return nil
	})
	if err != nil {
		return result, err
	}

	for _, entry := range entries {
		if entry.missing {
			result.Warnings = append(
				result.Warnings,
				fmt.Sprintf(`Attachment "%s" was not found and skipped.`, entry.id),
			)
			continue
		}

		file := entry.file
		fileType := entry.fileType
		result.OrderedFileIDs = append(result.OrderedFileIDs, file.ID)

		switch {
		case strings.HasPrefix(fileType, "image"):
			result.ImageList = append(result.ImageList, ChatImageItem{
				Alt:      nonEmptyOr(file.Name, "image"),
				ID:       file.ID,
				MimeType: fileType,
				URL:      entry.resolvedURL,
			})
		case strings.HasPrefix(fileType, "video"):
			result.VideoList = append(result.VideoList, ChatVideoItem{
				Alt: nonEmptyOr(file.Name, "video"),
				ID:  file.ID,
				URL: entry.resolvedURL,
			})
		case strings.HasPrefix(fileType, "audio"):
			audioMetadata := GetAudioMetadata(file.Metadata, fileType)
			result.AudioList = append(result.AudioList, ChatAudioItem{
				Alt:        nonEmptyOr(file.Name, "audio"),
				Codec:      audioMetadata.Codec,
				DurationMs: audioMetadata.DurationMs,
				ID:         file.ID,
				MimeType:   audioMetadata.MimeType,
				URL:        entry.resolvedURL,
			})
		default:
			if entry.parseError {
				result.Warnings = append(
					result.Warnings,
					fmt.Sprintf(
						`File "%s" was attached but its contents could not be extracted.`,
						nonEmptyOr(file.Name, "unknown"),
					),
				)
			}
			result.FileList = append(result.FileList, ChatFileItem{
				Content:           entry.content,
				FileType:          nonEmptyOr(fileType, "application/octet-stream"),
				ID:                file.ID,
				Name:              nonEmptyOr(file.Name, "file"),
				OriginalCharCount: entry.originalCharCount,
				Size:              attachmentSize(file.Size),
				URL:               entry.resolvedURL,
			})
		}
	}

	return result, nil
}

// ResolveAttachmentMetadata mirrors resolveAttachmentMetadata in
// apps/server/src/services/file/resolveAttachments.ts.
//
// It is metadata-only (never parses documents), preserves caller order after
// dedupe, drops missing files, and passes the explicit scope to the lookup.
// SignURLs nil defaults to true:
//
//   - true: url = await GetFullFileURL(file.url) || file.url
//   - false: url = file.url and FileURLAccessor is never called
//
// downloadUrl is always FileProxyURLBuilder.BuildFileProxyURL(file.id). Fields
// fall back to `application/octet-stream` (fileType), `file` (name) and 0
// (size). Lookup, URL and context errors propagate.
func ResolveAttachmentMetadata(
	ctx context.Context,
	input ResolveAttachmentMetadataInput,
	lookup AttachmentFileLookup,
	urlAccessor FileURLAccessor,
	proxyURLBuilder FileProxyURLBuilder,
) ([]ChatFileItem, error) {
	if err := input.Scope.Validate(); err != nil {
		return nil, err
	}
	if len(input.FileIDs) == 0 {
		return []ChatFileItem{}, nil
	}
	if lookup == nil {
		return nil, ErrAttachmentFileLookupRequired
	}
	if proxyURLBuilder == nil {
		return nil, ErrFileProxyURLBuilderRequired
	}
	signURLs := input.SignURLs == nil || *input.SignURLs
	if signURLs && urlAccessor == nil {
		return nil, ErrFileURLAccessorRequired
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	dedupedFileIDs := dedupeFileIDs(input.FileIDs)
	fileRecords, err := lookup.FindByIDs(ctx, dedupedFileIDs, input.Scope)
	if err != nil {
		return nil, err
	}
	if len(fileRecords) == 0 {
		return []ChatFileItem{}, nil
	}

	recordByID := make(map[string]AttachmentFileRecord, len(fileRecords))
	for _, record := range fileRecords {
		recordByID[record.ID] = record
	}

	items := make([]*ChatFileItem, len(dedupedFileIDs))
	err = runConcurrently(ctx, len(dedupedFileIDs), func(ctx context.Context, index int) error {
		id := dedupedFileIDs[index]
		file, found := recordByID[id]
		if !found {
			return nil
		}

		url := file.URL
		if signURLs {
			fullURL, accessErr := urlAccessor.GetFullFileURL(ctx, file.URL)
			if accessErr != nil {
				return accessErr
			}
			if fullURL != "" {
				url = fullURL
			}
		}

		items[index] = &ChatFileItem{
			DownloadURL: proxyURLBuilder.BuildFileProxyURL(file.ID),
			FileType:    nonEmptyOr(file.FileType, "application/octet-stream"),
			ID:          file.ID,
			Name:        nonEmptyOr(file.Name, "file"),
			Size:        attachmentSize(file.Size),
			URL:         url,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	result := make([]ChatFileItem, 0, len(dedupedFileIDs))
	for _, item := range items {
		if item != nil {
			result = append(result, *item)
		}
	}
	return result, nil
}
