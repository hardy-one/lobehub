package app

import (
	"context"
	"time"
)

const (
	// DefaultSemanticSearchTopK mirrors the `input.topK ?? 20` default in
	// apps/server/src/services/knowledgeBase/index.ts:138-140.
	DefaultSemanticSearchTopK = 20
	// EmbeddingDimensions is the fixed 1024-vector size the baseline asks the
	// embedding runtime for in knowledgeBase/index.ts:164 and stores in the
	// vector(1024) column.
	EmbeddingDimensions = 1024
	// RequestTriggerSemanticSearch mirrors RequestTrigger.SemanticSearch
	// (`semantic_search`) in packages/types/src/agentRuntime.ts:73.
	RequestTriggerSemanticSearch = "semantic_search"
	// RequestTriggerFileEmbedding mirrors RequestTrigger.FileEmbedding
	// (`file_embedding`) in packages/types/src/agentRuntime.ts:39, used by the
	// file chunk embedding task.
	RequestTriggerFileEmbedding = "file_embedding"
	// KnowledgeBaseFTSUsage mirrors the `usage: 'knowledge_base'` option passed
	// to createFtsSearchRepo in knowledgeBase/index.ts:200.
	KnowledgeBaseFTSUsage = "knowledge_base"
	// SearchQueryEmbeddingMaxChars mirrors the 8000 JS-string-unit cut applied
	// to the vector query in knowledgeBase/index.ts:162.
	SearchQueryEmbeddingMaxChars = 8000
	// DefaultFileEmbeddingModel mirrors DEFAULT_EMBEDDING_MODEL in
	// packages/const/src/settings/llm.ts:6.
	DefaultFileEmbeddingModel = "text-embedding-3-small"
	// DefaultFileEmbeddingProvider mirrors DEFAULT_EMBEDDING_PROVIDER ('openai')
	// in packages/business/const/src/llm.ts:5.
	DefaultFileEmbeddingProvider = "openai"
	// CustomDocumentFileType mirrors CUSTOM_DOCUMENT_FILE_TYPE in
	// packages/const; parsed documents use it so they are not file-backed
	// placeholders.
	CustomDocumentFileType = "custom/document"
)

// DefaultFileEmbeddingModelItem mirrors DEFAULT_FILE_EMBEDDING_MODEL_ITEM in
// packages/const/src/settings/knowledge.ts:11-14. It is a var because Go has no
// struct constants; callers must treat it as read-only and copy it.
var DefaultFileEmbeddingModelItem = FilesConfigItem{
	Model:    DefaultFileEmbeddingModel,
	Provider: DefaultFileEmbeddingProvider,
}

// FilesConfigItem mirrors FilesConfigItem in
// packages/types/src/user/settings/filesConfig.ts.
type FilesConfigItem struct {
	Model    string `json:"model"`
	Provider string `json:"provider"`
}

// FilesConfig is the projection of getServerDefaultFilesConfig() the
// embedding-model resolver reads. A nil EmbeddingModel corresponds to a
// deployment config without an embedding_model entry.
type FilesConfig struct {
	EmbeddingModel *FilesConfigItem `json:"embeddingModel,omitempty"`
}

// UserSystemAgentSettings mirrors the `systemAgent` object of user settings
// read by resolveFileEmbeddingModel. FileEmbedding is nil when the setting is
// absent; partial picks (only model or only provider) are represented by empty
// strings and fall back to the deployment default.
type UserSystemAgentSettings struct {
	FileEmbedding *FilesConfigItem
}

// UserSettings mirrors the UserModel.getUserSettings() row projection used by
// resolveFileEmbeddingModel. A nil settings row is allowed.
type UserSettings struct {
	SystemAgent *UserSystemAgentSettings
}

// SearchScope selects the caller/owner and workspace scope of a search or
// content read. WorkspaceID == "" is personal mode, matching the baseline
// optional workspaceId argument. CallerAgentVisibility mirrors the baseline
// 'private' | 'public' | null option: only document and FTS ports consume it
// (ChunkModel, FileModel and AgentDocumentModel are visibility-unaware in the
// baseline).
type SearchScope struct {
	UserID                string
	WorkspaceID           string
	CallerAgentVisibility string
}

// SemanticSearchInput mirrors SemanticSearchSchemaType in
// packages/types/src/rag.ts:5-12. TopK nil means omitted (default 20); a
// pointer preserves an explicit zero as the baseline nullish coalescing does.
type SemanticSearchInput struct {
	Query        string
	TopK         *int
	FileIDs      []string
	KnowledgeIDs []string
}

// ChatSemanticSearchChunk mirrors ChatSemanticSearchChunk (SemanticSearchChunk
// without metadata/type). FileID/FileName/Text are nullable in the baseline
// model result; Index and PageNumber are optional runtime fields.
type ChatSemanticSearchChunk struct {
	FileID     *string `json:"fileId"`
	FileName   *string `json:"fileName"`
	ID         string  `json:"id"`
	Index      *int    `json:"index,omitempty"`
	PageNumber *int    `json:"pageNumber,omitempty"`
	Similarity float64 `json:"similarity"`
	Text       *string `json:"text"`
}

// FileSearchResultChunk mirrors the inline topChunks item in FileSearchResult
// (packages/types/src/rag.ts:16-27).
type FileSearchResultChunk struct {
	ID         string  `json:"id"`
	Similarity float64 `json:"similarity"`
	Text       string  `json:"text"`
}

// FileSearchResult mirrors FileSearchResult in packages/types/src/rag.ts:16-27.
type FileSearchResult struct {
	FileID         string                  `json:"fileId"`
	FileName       string                  `json:"fileName"`
	RelevanceScore float64                 `json:"relevanceScore"`
	TopChunks      []FileSearchResultChunk `json:"topChunks"`
}

// FtsSearchKnowledgeBaseDocumentHit mirrors the same interface in
// packages/database/src/repositories/ftsSearch/types.ts:148-156.
type FtsSearchKnowledgeBaseDocumentHit struct {
	DocumentID      string    `json:"documentId"`
	FileID          *string   `json:"fileId,omitempty"`
	KnowledgeBaseID string    `json:"knowledgeBaseId"`
	Relevance       float64   `json:"relevance"`
	Snippet         string    `json:"snippet"`
	Title           string    `json:"title"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// SemanticSearchErrors mirrors the optional error messages in
// SemanticSearchForChatResult. A nil result field or empty message means that
// path did not fail.
type SemanticSearchErrors struct {
	BM25   string `json:"bm25,omitempty"`
	Vector string `json:"vector,omitempty"`
}

// SemanticSearchRejections mirrors the raw rejection values preserved by
// semanticSearchForChat for callers that inspect provider error types. Values
// are the original errors returned by the failing port.
type SemanticSearchRejections struct {
	BM25   any `json:"bm25,omitempty"`
	Vector any `json:"vector,omitempty"`
}

// SemanticSearchForChatResult mirrors SemanticSearchForChatResult in
// apps/server/src/services/knowledgeBase/index.ts:37-55.
type SemanticSearchForChatResult struct {
	Chunks       []ChatSemanticSearchChunk           `json:"chunks"`
	Documents    []FtsSearchKnowledgeBaseDocumentHit `json:"documents"`
	Errors       *SemanticSearchErrors               `json:"errors,omitempty"`
	FileResults  []FileSearchResult                  `json:"fileResults"`
	Rejections   *SemanticSearchRejections           `json:"rejections,omitempty"`
	TotalResults int                                 `json:"totalResults"`
}

// FileContentResult mirrors FileContentResult in
// apps/server/src/services/knowledgeBase/index.ts:26-35. Empty Error means the
// read succeeded. Metadata is nil when the stored document carries SQL
// NULL/undefined metadata (JSON omits nil). Content is always present.
type FileContentResult struct {
	Content           string         `json:"content"`
	Error             string         `json:"error,omitempty"`
	FileID            string         `json:"fileId"`
	Filename          string         `json:"filename"`
	Metadata          map[string]any `json:"metadata,omitempty"`
	OriginalCharCount *float64       `json:"originalCharCount,omitempty"`
	Preview           string         `json:"preview,omitempty"`
	TotalCharCount    int            `json:"totalCharCount,omitempty"`
	TotalLineCount    int            `json:"totalLineCount,omitempty"`
}

// UsableKnowledgeBaseResolver mirrors the optional
// resolveUsableKnowledgeBaseIds callback passed to getFileContents. It receives
// the caller's restricted knowledge-base ids and returns the ids still usable
// for this read (for example because the agent mounts them). A nil resolver is
// passed to the access port when the caller did not supply one.
type UsableKnowledgeBaseResolver func(ctx context.Context, restrictedIDs []string) ([]string, error)

// GetFileContentsOptions mirrors the options argument of getFileContents in
// knowledgeBase/index.ts:247-249.
type GetFileContentsOptions struct {
	ResolveUsableKnowledgeBaseIDs UsableKnowledgeBaseResolver
}

// SearchDocumentRecord is the document projection read by getFileContents:
// either DocumentModel.findById for docs_* ids or findByFileId for file_* parse
// cache hits. Content is SQL NULL when nil; SQL NULL ids/strings are "".
type SearchDocumentRecord struct {
	ID         string
	Title      string
	Filename   string
	Content    *string
	Metadata   map[string]any
	SourceType string
	FileID     string
	FileType   string
}

// SearchFileRecord is the file projection read by readFileContent.
type SearchFileRecord struct {
	ID   string
	Name string
}

// ParsedFileDocument is the parsed document returned by DocumentService.parseFile
// (content and metadata are all the content reader consumes).
type ParsedFileDocument struct {
	Content  *string
	Metadata map[string]any
}
