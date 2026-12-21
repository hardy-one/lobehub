package app

import "context"

// SearchKnowledgeBaseFileStore replaces the
// serverDB.query.knowledgeBaseFiles.findMany lookup used by the vector path to
// expand knowledgeIds into fileIds. The actor argument supplies the caller's
// user/workspace ownership scope (baseline buildWorkspaceWhere({userId,
// workspaceId}, knowledgeBaseFiles)); callerAgentVisibility is deliberately not
// part of this port because the baseline lookup does not pass it. Results are
// file ids in row order; an empty slice is valid.
type SearchKnowledgeBaseFileStore interface {
	FindFileIDsByKnowledgeBaseIDs(
		ctx context.Context,
		actor Actor,
		knowledgeBaseIDs []string,
	) ([]string, error)
}

// SemanticChunkSearchParams mirrors the argument object passed to
// ChunkModel.semanticSearchForChat in knowledgeBase/index.ts:180-185.
type SemanticChunkSearchParams struct {
	Embedding []float32
	FileIDs   []string
	Query     string
	TopK      int
}

// SemanticChunkSearcher replaces ChunkModel.semanticSearchForChat. The
// implementation owns chunk/file ownership filtering for scope.UserID and
// scope.WorkspaceID and returns an empty slice (or nil) when fileIds is empty.
type SemanticChunkSearcher interface {
	SemanticSearchForChat(
		ctx context.Context,
		scope SearchScope,
		params SemanticChunkSearchParams,
	) ([]ChatSemanticSearchChunk, error)
}

// KnowledgeBaseDocumentSearchParams mirrors the search call created through
// createFtsSearchRepo({..., usage: 'knowledge_base'}).searchKnowledgeBaseDocuments(
// query, knowledgeIds, topK). Usage is included so adapters/fakes can assert
// the baseline value.
type KnowledgeBaseDocumentSearchParams struct {
	Query            string
	KnowledgeBaseIDs []string
	TopK             int
	Usage            string
}

// KnowledgeBaseDocumentSearcher replaces createFtsSearchRepo plus its
// searchKnowledgeBaseDocuments method. The scope carries UserID, WorkspaceID
// and CallerAgentVisibility (the baseline forwards the visibility and usage to
// provider selection and the public-agent visibility gate). The method is only
// invoked when knowledgeIds is non-empty.
type KnowledgeBaseDocumentSearcher interface {
	SearchKnowledgeBaseDocuments(
		ctx context.Context,
		scope SearchScope,
		params KnowledgeBaseDocumentSearchParams,
	) ([]FtsSearchKnowledgeBaseDocumentHit, error)
}

// EmbeddingParams mirrors the model runtime selection and embeddings call made
// by the vector path:
//
//	initModelRuntimeFromDB(db, userId, provider, workspaceId)
//	runtime.embeddings({dimensions: 1024, input: query.slice(0, 8000), model},
//	  {metadata: {trigger: RequestTrigger.SemanticSearch}, user: userId})
//
// Dimensions, Trigger and Input/Inputs are precomputed by the orchestration;
// the adapter selects the runtime/provider and returns the embedding vectors.
// Input is the single-text form used by semantic search. Inputs is the batch
// form used by file chunk embedding and takes precedence over Input when it is
// non-empty.
type EmbeddingParams struct {
	UserID      string
	WorkspaceID string
	Provider    string
	Model       string
	Input       string
	Inputs      []string
	Dimensions  int
	Trigger     string
}

// EmbeddingResponse mirrors the array returned by modelRuntime.embeddings. The
// orchestration consumes Embeddings[0] for the chunk search; an empty slice is
// a vector-path failure (ErrEmptyEmbeddingResponse).
type EmbeddingResponse struct {
	Embeddings [][]float32
}

// SearchEmbeddingGenerator replaces initModelRuntimeFromDB + embeddings for
// the search use case.
type SearchEmbeddingGenerator interface {
	Embed(ctx context.Context, params EmbeddingParams) (EmbeddingResponse, error)
}

// SearchDocumentStore replaces the DocumentModel reads and the
// AgentDocumentModel revoked-document lookup used by getFileContents:
//
//   - FindByID mirrors documentModel.findById for docs_* ids under scope
//     (including callerAgentVisibility); returns (nil, nil) if missing/not
//     visible.
//   - FindByFileID mirrors documentModel.findByFileId: the oldest non-placeholder
//     parse-cache row for the file under scope; returns (nil, nil) if missing.
//   - ListRevokedFromAllAgents mirrors
//     AgentDocumentModel.listRevokedFromAllAgents(docIds) for a batch of docs_*
//     ids. The baseline constructs that model with userId/workspaceId only, so
//     adapters may ignore scope.CallerAgentVisibility here.
type SearchDocumentStore interface {
	FindByID(
		ctx context.Context,
		scope SearchScope,
		id string,
	) (*SearchDocumentRecord, error)
	FindByFileID(
		ctx context.Context,
		scope SearchScope,
		fileID string,
	) (*SearchDocumentRecord, error)
	ListRevokedFromAllAgents(
		ctx context.Context,
		scope SearchScope,
		documentIDs []string,
	) ([]string, error)
}

// SearchFileStore replaces FileModel.findById under the caller scope (including
// soft-delete/workspace ownership and the baseline ordinary file access scope).
// Missing/out-of-scope files return (nil, nil).
type SearchFileStore interface {
	FindByID(
		ctx context.Context,
		scope SearchScope,
		fileID string,
	) (*SearchFileRecord, error)
}

// SearchFileParser replaces DocumentService.parseFile(fileId) on a cache miss.
// Implementations must be idempotent (the baseline parseFile itself re-checks
// documentModel.findByFileId before parsing) and persist the parsed document for
// subsequent reads. Errors are converted by the orchestration into a
// "Failed to parse file: <message>" result entry.
type SearchFileParser interface {
	ParseFile(
		ctx context.Context,
		scope SearchScope,
		fileID string,
	) (*ParsedFileDocument, error)
}

// SearchAccessChecker replaces assertContentsNotInRestrictedKnowledgeBase for
// getFileContents. actor carries the baseline `askerId ?? userId` identity and
// workspaceId; resolveUsable is the optional agent-tool resolver (nil when not
// supplied). Implementations must reject restricted knowledge-base content
// with FORBIDDEN "Only knowledge base managers can view this file/document"
// matching the baseline typed error; the orchestration only calls the port in
// workspace scope with a non-empty id batch.
type SearchAccessChecker interface {
	AssertContentsNotInRestrictedKnowledgeBase(
		ctx context.Context,
		actor Actor,
		ids []string,
		resolveUsable UsableKnowledgeBaseResolver,
	) error
}

// EnterpriseContentScopeResolver replaces resolveEnterpriseContentScopes.
// actor.UserID is the authenticated asker id (empty when unavailable, matching
// the baseline optional userId), actor.WorkspaceID is the request workspace.
// It returns a map of item id -> owner user id for items governed by an
// enterprise knowledge base; an empty map means "no scoping override". Errors
// should already be mapped to the baseline NOT_FOUND semantics.
type EnterpriseContentScopeResolver interface {
	ResolveEnterpriseContentScopes(
		ctx context.Context,
		actor Actor,
		ids []string,
	) (map[string]string, error)
}

// UserSettingsReader replaces new UserModel(db, userId).getUserSettings().
// Returning (nil, nil) means no settings row for the user.
type UserSettingsReader interface {
	GetUserSettings(ctx context.Context, userID string) (*UserSettings, error)
}

// DeploymentFilesConfigReader replaces getServerDefaultFilesConfig(). A config
// without an embeddingModel entry uses a nil EmbeddingModel; an error mirrors
// the baseline synchronous parse failure and propagates unless a personal user
// pick short-circuits before calling this port.
type DeploymentFilesConfigReader interface {
	GetServerDefaultFilesConfig(ctx context.Context) (*FilesConfig, error)
}
