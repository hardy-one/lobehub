package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var (
	_ app.SearchKnowledgeBaseFileStore   = (*KnowledgeBaseFileSearchStore)(nil)
	_ app.SemanticChunkSearcher          = (*ChunkSemanticSearcher)(nil)
	_ app.KnowledgeBaseDocumentSearcher  = (*DocumentSearcher)(nil)
	_ app.SearchDocumentStore            = (*DocumentSearchStore)(nil)
	_ app.SearchFileStore                = (*FileSearchStore)(nil)
	_ app.SearchFileParser               = (*FileSearchParser)(nil)
	_ app.SearchAccessChecker            = (*SearchAccessChecker)(nil)
	_ app.EnterpriseContentScopeResolver = (*EnterpriseContentScopes)(nil)
	_ app.UserSettingsReader             = (*UserSettingsStore)(nil)
	_ app.DeploymentFilesConfigReader    = (*EnvDeploymentFilesConfigReader)(nil)
)

// EmbeddingProvider is the injectable query-embedding port used by the
// knowledge-base search factory. It is structurally identical to
// app.SearchEmbeddingGenerator; no real external embedding provider is wired
// by default.
type EmbeddingProvider interface {
	Embed(ctx context.Context, params app.EmbeddingParams) (app.EmbeddingResponse, error)
}

// EmbeddingProviderFunc adapts a function to EmbeddingProvider.
type EmbeddingProviderFunc func(
	ctx context.Context,
	params app.EmbeddingParams,
) (app.EmbeddingResponse, error)

// Embed calls f(ctx, params).
func (f EmbeddingProviderFunc) Embed(
	ctx context.Context,
	params app.EmbeddingParams,
) (app.EmbeddingResponse, error) {
	if f == nil {
		return app.EmbeddingResponse{}, errors.New("knowledge/wiring: nil embedding provider")
	}
	return f(ctx, params)
}

// KnowledgeBaseFileSearchStore adapts store.KnowledgeBaseStore to
// app.SearchKnowledgeBaseFileStore for expanding knowledgeIds into fileIds.
//
// The adapter is immutable after construction and safe for concurrent use.
// The actor scope selects personal or workspace knowledge_base_files rows.
type KnowledgeBaseFileSearchStore struct {
	db *sql.DB
}

// NewKnowledgeBaseFileSearchStore builds a knowledge-base file search store
// over db.
func NewKnowledgeBaseFileSearchStore(db *sql.DB) *KnowledgeBaseFileSearchStore {
	return &KnowledgeBaseFileSearchStore{db: db}
}

// FindFileIDsByKnowledgeBaseIDs mirrors knowledgeBaseFiles.findMany scoped by
// buildWorkspaceWhere({userId, workspaceId}, knowledgeBaseFiles). The caller's
// callerAgentVisibility is not part of this port.
func (s *KnowledgeBaseFileSearchStore) FindFileIDsByKnowledgeBaseIDs(
	ctx context.Context,
	actor app.Actor,
	knowledgeBaseIDs []string,
) ([]string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if len(knowledgeBaseIDs) == 0 {
		return []string{}, nil
	}
	kbStore := store.NewKnowledgeBaseStore(s.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
	})
	return kbStore.FindFileIDsByKnowledgeBaseIDs(ctx, knowledgeBaseIDs)
}

// ChunkSemanticSearcher adapts store.ChunkStore to
// app.SemanticChunkSearcher for ChunkModel.semanticSearchForChat.
//
// The adapter is immutable after construction and safe for concurrent use.
type ChunkSemanticSearcher struct {
	db *sql.DB
}

// NewChunkSemanticSearcher builds a chunk semantic searcher over db.
func NewChunkSemanticSearcher(db *sql.DB) *ChunkSemanticSearcher {
	return &ChunkSemanticSearcher{db: db}
}

// SemanticSearchForChat runs the pgvector cosine-similarity search for the
// scope's chunks/files. Empty fileIds returns an empty slice without querying;
// the query text is unused by the baseline vector SQL.
func (s *ChunkSemanticSearcher) SemanticSearchForChat(
	ctx context.Context,
	scope app.SearchScope,
	params app.SemanticChunkSearchParams,
) ([]app.ChatSemanticSearchChunk, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if len(params.FileIDs) == 0 {
		return []app.ChatSemanticSearchChunk{}, nil
	}
	chunkStore := store.NewChunkStore(s.db, store.ChunkStoreOptions{
		UserID:      scope.UserID,
		WorkspaceID: workspaceIDPtr(scope.WorkspaceID),
	})
	records, err := chunkStore.SemanticSearchForChat(
		ctx, params.Embedding, params.FileIDs, params.TopK,
	)
	if err != nil {
		return nil, err
	}
	result := make([]app.ChatSemanticSearchChunk, 0, len(records))
	for _, record := range records {
		result = append(result, app.ChatSemanticSearchChunk{
			FileID:     record.FileID,
			FileName:   record.FileName,
			ID:         record.ChunkID,
			Index:      record.Index,
			Similarity: record.Similarity,
			Text:       record.Text,
		})
	}
	return result, nil
}

// DocumentSearcher adapts store.DocumentStore to
// app.KnowledgeBaseDocumentSearcher with the extension-free pg_like scoring
// semantics of the baseline PostgreSQL FTS backend.
//
// The adapter is immutable after construction and safe for concurrent use.
type DocumentSearcher struct {
	db *sql.DB
}

// NewDocumentSearcher builds a knowledge-base document searcher over db.
func NewDocumentSearcher(db *sql.DB) *DocumentSearcher {
	return &DocumentSearcher{db: db}
}

// SearchKnowledgeBaseDocuments mirrors
// FtsSearchRepo.searchKnowledgeBaseDocuments for the pg_like provider. The
// request Usage is accepted for compatibility but not persisted.
func (s *DocumentSearcher) SearchKnowledgeBaseDocuments(
	ctx context.Context,
	scope app.SearchScope,
	params app.KnowledgeBaseDocumentSearchParams,
) ([]app.FtsSearchKnowledgeBaseDocumentHit, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if strings.TrimSpace(params.Query) == "" || len(params.KnowledgeBaseIDs) == 0 {
		return []app.FtsSearchKnowledgeBaseDocumentHit{}, nil
	}
	docStore := newSearchDocumentStore(s.db, app.SearchScope{
		UserID:                scope.UserID,
		WorkspaceID:           scope.WorkspaceID,
		CallerAgentVisibility: scope.CallerAgentVisibility,
	}, true)
	rows, err := docStore.SearchKnowledgeBaseDocuments(
		ctx, params.Query, params.KnowledgeBaseIDs, params.TopK,
	)
	if err != nil {
		return nil, err
	}
	return mapDocumentSearchHits(rows), nil
}

// mapDocumentSearchHits mirrors buildResponse(item => ...) in
// packages/database/src/repositories/ftsSearch/postgres/documents.ts together
// with mapScoresToRelevance/truncate in postgres/results.ts. Both the pg_like
// and pg_search adapters share this mapping.
func mapDocumentSearchHits(rows []store.DocumentSearchHit) []app.FtsSearchKnowledgeBaseDocumentHit {
	maxScore := 0.0
	for _, row := range rows {
		if row.Score > maxScore {
			maxScore = row.Score
		}
	}
	result := make([]app.FtsSearchKnowledgeBaseDocumentHit, 0, len(rows))
	for _, row := range rows {
		relevance := 3.0
		if maxScore > 0 {
			relevance = 1 + 2*(1-row.Score/maxScore)
		}
		title := searchStringValue(row.Title)
		if title == "" {
			title = searchStringValue(row.Filename)
		}
		if title == "" {
			title = "Untitled"
		}
		result = append(result, app.FtsSearchKnowledgeBaseDocumentHit{
			DocumentID:      row.DocumentID,
			FileID:          row.FileID,
			KnowledgeBaseID: searchStringValue(row.KnowledgeBaseID),
			Relevance:       relevance,
			Snippet:         truncateSearchSnippet(searchStringValue(row.Content)),
			Title:           title,
			UpdatedAt:       row.UpdatedAt,
		})
	}
	return result
}

// DocumentSearchStore adapts scoped store.DocumentStore reads to
// app.SearchDocumentStore.
//
// The adapter is immutable after construction and safe for concurrent use.
type DocumentSearchStore struct {
	db *sql.DB
}

// NewDocumentSearchStore builds a document search store over db.
func NewDocumentSearchStore(db *sql.DB) *DocumentSearchStore {
	return &DocumentSearchStore{db: db}
}

// FindByID mirrors DocumentModel.findById with the full row projection.
func (s *DocumentSearchStore) FindByID(
	ctx context.Context,
	scope app.SearchScope,
	id string,
) (*app.SearchDocumentRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if id == "" {
		return nil, nil
	}
	record, err := newSearchDocumentStore(s.db, scope, true).FindByIDFull(ctx, id)
	if err != nil {
		return nil, err
	}
	return mapSearchDocumentRecord(record), nil
}

// FindByFileID mirrors DocumentModel.findByFileId.
func (s *DocumentSearchStore) FindByFileID(
	ctx context.Context,
	scope app.SearchScope,
	fileID string,
) (*app.SearchDocumentRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if fileID == "" {
		return nil, nil
	}
	record, err := newSearchDocumentStore(s.db, scope, true).FindByFileID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	return mapSearchDocumentRecord(record), nil
}

// ListRevokedFromAllAgents mirrors AgentDocumentModel.listRevokedFromAllAgents.
// The baseline constructs AgentDocumentModel without callerAgentVisibility, so
// scope.CallerAgentVisibility is deliberately ignored here.
func (s *DocumentSearchStore) ListRevokedFromAllAgents(
	ctx context.Context,
	scope app.SearchScope,
	documentIDs []string,
) ([]string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if len(documentIDs) == 0 {
		return []string{}, nil
	}
	return newSearchDocumentStore(s.db, scope, false).
		ListRevokedFromAllAgents(ctx, documentIDs)
}

func newSearchDocumentStore(
	db *sql.DB,
	scope app.SearchScope,
	includeCallerVisibility bool,
) *store.DocumentStore {
	options := store.DocumentStoreOptions{
		UserID:      scope.UserID,
		WorkspaceID: workspaceIDPtr(scope.WorkspaceID),
	}
	if includeCallerVisibility {
		options.CallerAgentVisibility = store.CallerAgentVisibility(scope.CallerAgentVisibility)
	}
	return store.NewDocumentStore(db, options)
}

func mapSearchDocumentRecord(record *store.DocumentRecord) *app.SearchDocumentRecord {
	if record == nil {
		return nil
	}
	return &app.SearchDocumentRecord{
		ID:         record.ID,
		Title:      record.Title,
		Filename:   record.Filename,
		Content:    record.Content,
		Metadata:   record.Metadata,
		SourceType: record.SourceType,
		FileID:     record.FileID,
		FileType:   record.FileType,
	}
}

// FileSearchStore adapts store.FileStore to app.SearchFileStore.
//
// The adapter is immutable after construction and safe for concurrent use.
type FileSearchStore struct {
	db *sql.DB
}

// NewFileSearchStore builds a file search store over db.
func NewFileSearchStore(db *sql.DB) *FileSearchStore {
	return &FileSearchStore{db: db}
}

// FindByID mirrors FileModel.findById with ordinary file access scope.
func (s *FileSearchStore) FindByID(
	ctx context.Context,
	scope app.SearchScope,
	fileID string,
) (*app.SearchFileRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if fileID == "" {
		return nil, nil
	}
	fileStore := store.NewFileStore(s.db, store.FileStoreOptions{
		UserID:      scope.UserID,
		WorkspaceID: workspaceIDPtr(scope.WorkspaceID),
	})
	record, err := fileStore.FindByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	return &app.SearchFileRecord{ID: record.ID, Name: record.Name}, nil
}

// ErrSearchFileParserUnavailable is returned by the default file parser when
// no cached parsed document exists for the file. Parsing requires S3 file
// download and the external parser worker, which are outside this wiring task.
var ErrSearchFileParserUnavailable = errors.New(
	"knowledge/wiring: file parsing is not wired (S3 download and parser worker unavailable)",
)

// SearchFileParserFunc is an optional parse hook used on a parse-cache miss.
type SearchFileParserFunc func(
	ctx context.Context,
	scope app.SearchScope,
	fileID string,
) (*app.ParsedFileDocument, error)

// FileSearchParserOption customizes a FileSearchParser.
type FileSearchParserOption func(*FileSearchParser)

// WithFileSearchParserFunc injects the parse callback used when the parsed
// document cache misses. A nil callback keeps the unavailable-parser error.
func WithFileSearchParserFunc(fn SearchFileParserFunc) FileSearchParserOption {
	return func(parser *FileSearchParser) {
		if fn != nil {
			parser.parse = fn
		}
	}
}

// FileSearchParser adapts DocumentService.parseFile's cache semantics to
// app.SearchFileParser. It re-checks DocumentModel.findByFileId for
// idempotence and returns the cached parsed document when present; on a miss
// it delegates to the optional parse hook or returns
// ErrSearchFileParserUnavailable.
type FileSearchParser struct {
	db    *sql.DB
	parse SearchFileParserFunc
}

// NewFileSearchParser builds a file search parser over db.
func NewFileSearchParser(db *sql.DB, opts ...FileSearchParserOption) *FileSearchParser {
	parser := &FileSearchParser{db: db}
	for _, opt := range opts {
		if opt != nil {
			opt(parser)
		}
	}
	return parser
}

// ParseFile returns the cached parsed document for fileID or delegates to the
// injected parse hook. It echoes the baseline idempotent cache check.
func (p *FileSearchParser) ParseFile(
	ctx context.Context,
	scope app.SearchScope,
	fileID string,
) (*app.ParsedFileDocument, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p == nil || p.db == nil {
		return nil, store.ErrNilDB
	}
	if fileID != "" {
		record, err := newSearchDocumentStore(p.db, scope, true).FindByFileID(ctx, fileID)
		if err != nil {
			return nil, err
		}
		if record != nil {
			return &app.ParsedFileDocument{
				Content:  record.Content,
				Metadata: record.Metadata,
			}, nil
		}
	}
	if p.parse != nil {
		return p.parse(ctx, scope, fileID)
	}
	return nil, ErrSearchFileParserUnavailable
}

// SearchAccessChecker adapts restricted knowledge-base access checks to
// app.SearchAccessChecker, including the optional usable-knowledge-base
// resolver supplied by agent tool runtimes.
//
// The adapter is immutable after construction and safe for concurrent use.
type SearchAccessChecker struct {
	db  *sql.DB
	now func() time.Time
}

// SearchAccessOption customizes a SearchAccessChecker.
type SearchAccessOption func(*SearchAccessChecker)

// WithSearchAccessClock overrides the clock used for RBAC assignment expiry
// (default time.Now). A nil clock keeps the default.
func WithSearchAccessClock(now func() time.Time) SearchAccessOption {
	return func(checker *SearchAccessChecker) {
		if now != nil {
			checker.now = now
		}
	}
}

// NewSearchAccessChecker builds a search access checker over db.
func NewSearchAccessChecker(
	db *sql.DB,
	opts ...SearchAccessOption,
) *SearchAccessChecker {
	checker := &SearchAccessChecker{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(checker)
		}
	}
	return checker
}

// AssertContentsNotInRestrictedKnowledgeBase mirrors the baseline batch check:
// a non-nil resolver may exempt restricted knowledge bases mounted on the
// agent; any remaining restricted membership blocks files and documents with
// the baseline FORBIDDEN messages.
func (c *SearchAccessChecker) AssertContentsNotInRestrictedKnowledgeBase(
	ctx context.Context,
	actor app.Actor,
	ids []string,
	resolveUsable app.UsableKnowledgeBaseResolver,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if c == nil || c.db == nil {
		return store.ErrNilDB
	}
	return assertContentsNotInRestrictedKBResolved(
		ctx, c.db, c.now, actor, ids, resolveUsable,
	)
}

// EnterpriseContentScopes is the OSS enterprise content-scope resolver. The
// baseline @lobechat/business-knowledge isEnterpriseKnowledgeEnabled() returns
// false in this OSS tree, so it always returns an empty map of scopes.
type EnterpriseContentScopes struct{}

// NewEnterpriseContentScopes builds the OSS enterprise content-scope resolver.
func NewEnterpriseContentScopes() *EnterpriseContentScopes {
	return &EnterpriseContentScopes{}
}

// ResolveEnterpriseContentScopes returns an empty map, mirroring
// resolveEnterpriseContentScopes when enterprise knowledge is disabled.
func (e *EnterpriseContentScopes) ResolveEnterpriseContentScopes(
	ctx context.Context,
	actor app.Actor,
	ids []string,
) (map[string]string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return map[string]string{}, nil
}

// UserSettingsStore reads user_settings.system_agent for
// resolveFileEmbeddingModel.
type UserSettingsStore struct {
	db *sql.DB
}

// NewUserSettingsStore builds a user-settings reader over db.
func NewUserSettingsStore(db *sql.DB) *UserSettingsStore {
	return &UserSettingsStore{db: db}
}

// GetUserSettings mirrors new UserModel(db, userId).getUserSettings() followed
// by reading systemAgent.fileEmbedding. A missing row returns (nil, nil).
func (s *UserSettingsStore) GetUserSettings(
	ctx context.Context,
	userID string,
) (*app.UserSettings, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	var raw []byte
	err := s.db.QueryRowContext(
		ctx, `SELECT system_agent FROM user_settings WHERE id = $1`, userID,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: read user settings: %w", err)
	}
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return &app.UserSettings{}, nil
	}
	var systemAgent struct {
		FileEmbedding *struct {
			Model    *string `json:"model"`
			Provider *string `json:"provider"`
		} `json:"fileEmbedding"`
	}
	if err := json.Unmarshal(raw, &systemAgent); err != nil {
		return nil, fmt.Errorf("knowledge/wiring: decode user system agent settings: %w", err)
	}
	settings := &app.UserSettings{}
	if systemAgent.FileEmbedding != nil {
		picked := &app.FilesConfigItem{
			Model:    stringPointerValue(systemAgent.FileEmbedding.Model),
			Provider: stringPointerValue(systemAgent.FileEmbedding.Provider),
		}
		settings.SystemAgent = &app.UserSystemAgentSettings{FileEmbedding: picked}
	}
	return settings, nil
}

// EnvDeploymentFilesConfigReader parses DEFAULT_FILES_CONFIG into the
// deployment default embedding model, mirroring getServerDefaultFilesConfig /
// parseFilesConfig.
type EnvDeploymentFilesConfigReader struct {
	getenv func(string) string
}

// NewEnvDeploymentFilesConfigReader builds an env config reader. An optional
// getenv function overrides os.Getenv (used by tests).
func NewEnvDeploymentFilesConfigReader(
	getenv ...func(string) string,
) *EnvDeploymentFilesConfigReader {
	lookup := os.Getenv
	if len(getenv) > 0 && getenv[0] != nil {
		lookup = getenv[0]
	}
	return &EnvDeploymentFilesConfigReader{getenv: lookup}
}

// GetServerDefaultFilesConfig parses DEFAULT_FILES_CONFIG. An unset/empty env
// returns the code default embedding model; an env config without an
// embedding_model entry returns a config with a nil EmbeddingModel so the app
// layer falls back to DefaultFileEmbeddingModelItem.
func (r *EnvDeploymentFilesConfigReader) GetServerDefaultFilesConfig(
	ctx context.Context,
) (*app.FilesConfig, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw := ""
	if r != nil && r.getenv != nil {
		raw = r.getenv("DEFAULT_FILES_CONFIG")
	}
	return parseDeploymentFilesConfig(raw)
}

func parseDeploymentFilesConfig(envString string) (*app.FilesConfig, error) {
	if envString == "" {
		item := app.DefaultFileEmbeddingModelItem
		return &app.FilesConfig{EmbeddingModel: &item}, nil
	}
	envValue := strings.TrimSpace(strings.ReplaceAll(envString, "，", ","))
	var embeddingModel *app.FilesConfigItem
	for _, pair := range strings.Split(envValue, ",") {
		key, value, ok := strings.Cut(pair, "=")
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if !ok || key == "" || value == "" {
			return nil, errors.New("Invalid environment variable format.")
		}
		switch key {
		case "embedding_model", "reranker_model":
			providerPart, modelPart, hasSlash := strings.Cut(value, "/")
			provider := strings.TrimSpace(providerPart)
			model := strings.TrimSpace(modelPart)
			if !hasSlash || provider == "" || model == "" {
				return nil, errors.New(
					"Invalid environment variable format.  expected of the form embedding_model=provider/model",
				)
			}
			if key == "embedding_model" {
				embeddingModel = &app.FilesConfigItem{Model: model, Provider: provider}
			}
		case "query_mode":
			// Accepted but not consumed by the embedding model resolver.
		default:
			// The baseline ignores keys outside the protected set.
		}
	}
	return &app.FilesConfig{EmbeddingModel: embeddingModel}, nil
}

func searchStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func stringPointerValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func truncateSearchSnippet(content string) string {
	const maxLength = 300
	if content == "" {
		return ""
	}
	if searchUTF16Length(content) <= maxLength {
		return content
	}
	units := utf16.Encode([]rune(content))
	if len(units) > maxLength {
		units = units[:maxLength]
	}
	return string(utf16.Decode(units)) + "..."
}

func searchUTF16Length(value string) int {
	length := 0
	for _, r := range value {
		if r > 0xFFFF {
			length += 2
			continue
		}
		length++
	}
	return length
}
