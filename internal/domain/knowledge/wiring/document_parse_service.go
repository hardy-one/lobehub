package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

var (
	// ErrParseFileContentEmpty mirrors the baseline "File content is empty"
	// BadRequest raised when a stored object yields zero bytes.
	ErrParseFileContentEmpty = errors.New("knowledge/wiring: file content is empty")
	// ErrDocumentParserNotConfigured reports a missing parser port.
	ErrDocumentParserNotConfigured = errors.New("knowledge/wiring: document parser is not configured")
	// ErrFileContentReaderNotConfigured reports a missing file content reader.
	ErrFileContentReaderNotConfigured = errors.New("knowledge/wiring: file content reader is not configured")
)

// DocumentParseService implements the two baseline file-parse document flows:
// ParseDocument (fresh page-editor copy) and ParseFileContent (idempotent
// parse-cache document). File bytes come from a FileContentReader port and the
// parsed representation from a DocumentContentParser port (the default
// DocumentParseWorker calls WorkerService.ParseDocument).
type DocumentParseService struct {
	db     *sql.DB
	now    func() time.Time
	reader FileContentReader
	parser DocumentContentParser
}

type documentParseConfig struct {
	now    func() time.Time
	reader FileContentReader
	parser DocumentContentParser
}

// DocumentParseOption customizes a DocumentParseService.
type DocumentParseOption func(*documentParseConfig)

// WithDocumentParseFileContentReader injects the file bytes reader.
func WithDocumentParseFileContentReader(reader FileContentReader) DocumentParseOption {
	return func(config *documentParseConfig) {
		if reader != nil {
			config.reader = reader
		}
	}
}

// WithDocumentParseContentParser injects the parsed-document producer
// (DocumentParseWorker or a fake).
func WithDocumentParseContentParser(parser DocumentContentParser) DocumentParseOption {
	return func(config *documentParseConfig) {
		if parser != nil {
			config.parser = parser
		}
	}
}

// WithDocumentParseClock overrides the clock passed to request stores.
func WithDocumentParseClock(clock func() time.Time) DocumentParseOption {
	return func(config *documentParseConfig) {
		if clock != nil {
			config.now = clock
		}
	}
}

// NewDocumentParseService builds the parse service over db.
func NewDocumentParseService(
	db *sql.DB,
	opts ...DocumentParseOption,
) *DocumentParseService {
	config := documentParseConfig{now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(&config)
		}
	}
	return &DocumentParseService{
		db:     db,
		now:    config.now,
		reader: config.reader,
		parser: config.parser,
	}
}

// NewDefaultDocumentParseService builds the production parse service from the
// process environment: S3_* storage for file bytes and LOBE_WORKER_* for the
// Rust ParseDocument RPC. Missing storage/worker configuration leaves the
// corresponding port unset so calls fail explicitly rather than silently.
func NewDefaultDocumentParseService(db *sql.DB) *DocumentParseService {
	opts := []DocumentParseOption{}
	if reader, err := NewS3FileContentReaderFromEnv(); err == nil && reader != nil {
		opts = append(opts, WithDocumentParseFileContentReader(reader))
	}
	if cfg, cfgErr := workerclient.ConfigFromEnv(); cfgErr == nil {
		if client, clientErr := workerclient.New(cfg); clientErr == nil && client != nil {
			opts = append(opts, WithDocumentParseContentParser(NewDocumentParseWorker(client)))
		}
	}
	return NewDocumentParseService(db, opts...)
}

func (s *DocumentParseService) documentStore(actor app.Actor) *store.DocumentStore {
	return store.NewDocumentStore(s.db, store.DocumentStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
	})
}

func (s *DocumentParseService) fileStore(actor app.Actor) *store.FileStore {
	return store.NewFileStore(s.db, store.FileStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
	})
}

// ParseDocument mirrors DocumentService.parseDocument: it always creates a new
// custom/document page copy backed by the file, stripping <page> wrappers and
// applying the stored-content cap before persisting.
func (s *DocumentParseService) ParseDocument(
	ctx context.Context,
	actor app.Actor,
	fileID string,
) (*store.DocumentRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, &store.WriteError{Op: "parse document", Kind: store.WriteErrorInvalidInput}
	}

	file, err := s.fileStore(actor).FindByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, store.ErrFileNotFound
	}
	parsed, err := s.parseFile(ctx, file, true)
	if err != nil {
		return nil, err
	}
	content := parsed.Content
	charCount := core.MeasureDocumentCharCount(&content, nil)
	title := parseDocumentTitle(file.Metadata, file.Name)
	record, err := s.documentStore(actor).Create(ctx, store.CreateDocumentRecord{
		FileID:         &file.ID,
		FileType:       core.CustomDocumentFileType,
		Title:          &title,
		Filename:       &title,
		Content:        &content,
		ParentID:       nonEmptyStringPtr(&file.ParentID),
		Source:         file.URL,
		SourceType:     "file",
		Metadata:       parsed.Metadata,
		TotalCharCount: charCount,
		TotalLineCount: strings.Count(content, "\n") + 1,
	})
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, errors.New("knowledge/wiring: parse document created no row")
	}
	return record, nil
}

// ParseFileContent mirrors DocumentService.parseFile: it returns the visible
// document already backed by fileID when present; otherwise it parses once and
// persists through DocumentStore.FindOrCreateByFileID (advisory-locked by
// file id, so concurrent callers share one row and losers reuse the winner).
func (s *DocumentParseService) ParseFileContent(
	ctx context.Context,
	actor app.Actor,
	fileID string,
) (*store.DocumentRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, &store.WriteError{Op: "parse file content", Kind: store.WriteErrorInvalidInput}
	}

	documents := s.documentStore(actor)
	existing, err := documents.FindByFileID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}

	file, err := s.fileStore(actor).FindByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, store.ErrFileNotFound
	}
	parsed, err := s.parseFile(ctx, file, false)
	if err != nil {
		return nil, err
	}
	content := parsed.Content
	charCount := core.MeasureDocumentCharCount(&content, nil)
	title := parseDocumentTitle(file.Metadata, file.Name)
	record, _, err := documents.FindOrCreateByFileID(ctx, store.CreateDocumentRecord{
		FileID:         &file.ID,
		FileType:       core.CustomDocumentFileType,
		Title:          &title,
		Filename:       &title,
		Content:        &content,
		Pages:          parsed.Pages,
		ParentID:       nonEmptyStringPtr(&file.ParentID),
		Source:         file.URL,
		SourceType:     "file",
		Metadata:       parsed.Metadata,
		TotalCharCount: charCount,
		TotalLineCount: strings.Count(content, "\n") + 1,
	})
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, errors.New("knowledge/wiring: parse file content created no row")
	}
	return record, nil
}

func (s *DocumentParseService) parseFile(
	ctx context.Context,
	file *store.FileRecord,
	documentMode bool,
) (core.ParsedFileDocument, error) {
	if int64(file.Size) > core.MaxFileParseSize {
		return core.ParsedFileDocument{}, &core.FileParseError{
			Code:    core.FileParseErrorCodeInputTooLarge,
			Message: core.FileParseSizeLimitErrorMessage,
		}
	}
	if s.reader == nil {
		return core.ParsedFileDocument{}, ErrFileContentReaderNotConfigured
	}
	content, err := s.reader.ReadFileContent(ctx, file)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return core.ParsedFileDocument{}, ctxErr
		}
		return core.ParsedFileDocument{}, err
	}
	if len(content) == 0 {
		return core.ParsedFileDocument{}, ErrParseFileContentEmpty
	}
	if int64(len(content)) > core.MaxFileParseSize {
		return core.ParsedFileDocument{}, &core.FileParseError{
			Code:    core.FileParseErrorCodeInputTooLarge,
			Message: core.FileParseSizeLimitErrorMessage,
		}
	}
	if s.parser == nil {
		return core.ParsedFileDocument{}, ErrDocumentParserNotConfigured
	}
	parsed, err := s.parser.ParseFileContent(ctx, file.Name, content)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return core.ParsedFileDocument{}, ctxErr
		}
		return core.ParsedFileDocument{}, err
	}
	if documentMode {
		parsed = core.StripPageWrappers(parsed)
	}
	return core.CapParsedFileDocument(parsed), nil
}

var parseDocumentExtension = regexp.MustCompile(`(?i)\.(pdf|docx?|md|markdown)$`)

func parseDocumentTitle(metadata map[string]any, fileName string) string {
	if metadata != nil {
		if title, ok := metadata["title"].(string); ok && title != "" {
			return title
		}
	}
	if name := parseDocumentExtension.ReplaceAllString(fileName, ""); name != "" {
		return name
	}
	return "Untitled"
}

// storageFileContentReader is the default production FileContentReader over
// platform/storage. It resolves files.url through StoredObjectKey and caps the
// downloaded body at MaxFileParseSize.
type storageFileContentReader struct {
	client *storage.Client
}

// NewStorageFileContentReader builds a reader over an existing storage client.
func NewStorageFileContentReader(client *storage.Client) FileContentReader {
	if client == nil {
		return nil
	}
	return &storageFileContentReader{client: client}
}

// NewS3FileContentReaderFromEnv builds the default reader from S3_* env.
func NewS3FileContentReaderFromEnv() (FileContentReader, error) {
	client, err := storage.NewFromEnv()
	if err != nil {
		return nil, err
	}
	return NewStorageFileContentReader(client), nil
}

func (r *storageFileContentReader) ReadFileContent(
	ctx context.Context,
	file *store.FileRecord,
) ([]byte, error) {
	if r == nil || r.client == nil {
		return nil, ErrFileContentReaderNotConfigured
	}
	if file == nil {
		return nil, store.ErrFileNotFound
	}
	key, ok := StoredObjectKey(file.URL)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrFileStorageKeyNotFound, file.ID)
	}
	body, err := r.client.Get(ctx, key, storage.GetOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(io.LimitReader(body, core.MaxFileParseSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > core.MaxFileParseSize {
		return nil, &core.FileParseError{
			Code:    core.FileParseErrorCodeInputTooLarge,
			Message: core.FileParseSizeLimitErrorMessage,
		}
	}
	return data, nil
}
