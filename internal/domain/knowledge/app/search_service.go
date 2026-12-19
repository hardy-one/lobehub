package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf16"
)

// KnowledgeBaseSearchService mirrors the app-layer orchestration of
// KnowledgeBaseSearchService in
// apps/server/src/services/knowledgeBase/index.ts. It owns no I/O: knowledge
// base file expansion, chunk/embedding search, BM25 document search, document
// and file reads, access checks, enterprise content scopes, user settings and
// deployment defaults are all injected ports.
//
// A service instance is immutable after construction and safe for concurrent
// method calls as long as the injected ports are. One service is built per
// request/scope; GetFileContents derives child instances with the same ports
// and adjusted owner scopes instead of mutating shared state.
type KnowledgeBaseSearchService struct {
	userID                string
	workspaceID           string
	callerAgentVisibility string
	askerID               string

	knowledgeBaseFiles    SearchKnowledgeBaseFileStore
	chunks                SemanticChunkSearcher
	ftsDocuments          KnowledgeBaseDocumentSearcher
	documents             SearchDocumentStore
	files                 SearchFileStore
	fileParser            SearchFileParser
	searchAccess          SearchAccessChecker
	enterpriseScopes      EnterpriseContentScopeResolver
	embeddings            SearchEmbeddingGenerator
	userSettings          UserSettingsReader
	deploymentFilesConfig DeploymentFilesConfigReader
}

// KnowledgeBaseSearchServiceConfig is the injected dependency set equivalent
// to the baseline constructor new KnowledgeBaseSearchService(serverDB, userId,
// workspaceId, callerAgentVisibility, askerId). WorkspaceID == "" is personal
// mode; AskERID empty means no distinct authenticated asker (the baseline
// undefined value).
type KnowledgeBaseSearchServiceConfig struct {
	UserID                string
	WorkspaceID           string
	CallerAgentVisibility string
	AskerID               string

	KnowledgeBaseFiles    SearchKnowledgeBaseFileStore
	Chunks                SemanticChunkSearcher
	FTSDocuments          KnowledgeBaseDocumentSearcher
	Documents             SearchDocumentStore
	Files                 SearchFileStore
	FileParser            SearchFileParser
	SearchAccess          SearchAccessChecker
	EnterpriseScopes      EnterpriseContentScopeResolver
	Embeddings            SearchEmbeddingGenerator
	UserSettings          UserSettingsReader
	DeploymentFilesConfig DeploymentFilesConfigReader
}

// NewKnowledgeBaseSearchService builds a search service from its injected
// ports. Nil ports are reported as configuration errors by the method that
// needs them.
func NewKnowledgeBaseSearchService(
	config KnowledgeBaseSearchServiceConfig,
) *KnowledgeBaseSearchService {
	return &KnowledgeBaseSearchService{
		userID:                config.UserID,
		workspaceID:           config.WorkspaceID,
		callerAgentVisibility: config.CallerAgentVisibility,
		askerID:               config.AskerID,
		knowledgeBaseFiles:    config.KnowledgeBaseFiles,
		chunks:                config.Chunks,
		ftsDocuments:          config.FTSDocuments,
		documents:             config.Documents,
		files:                 config.Files,
		fileParser:            config.FileParser,
		searchAccess:          config.SearchAccess,
		enterpriseScopes:      config.EnterpriseScopes,
		embeddings:            config.Embeddings,
		userSettings:          config.UserSettings,
		deploymentFilesConfig: config.DeploymentFilesConfig,
	}
}

func (s *KnowledgeBaseSearchService) scope() SearchScope {
	return SearchScope{
		UserID:                s.userID,
		WorkspaceID:           s.workspaceID,
		CallerAgentVisibility: s.callerAgentVisibility,
	}
}

// withScope returns a shallow copy of the service sharing all injected ports
// with a different data scope. It mirrors the baseline constructing a new
// KnowledgeBaseSearchService with another owner/workspace while keeping the
// same ports and asker.
func (s *KnowledgeBaseSearchService) withScope(scope SearchScope) *KnowledgeBaseSearchService {
	copied := *s
	copied.userID = scope.UserID
	copied.workspaceID = scope.WorkspaceID
	copied.callerAgentVisibility = scope.CallerAgentVisibility
	return &copied
}

type vectorPathResult struct {
	chunks []ChatSemanticSearchChunk
}

type bm25PathResult struct {
	documents []FtsSearchKnowledgeBaseDocumentHit
}

// SemanticSearchForChat mirrors semanticSearchForChat in
// apps/server/src/services/knowledgeBase/index.ts:137-238.
//
// Two independent paths run concurrently like Promise.allSettled:
//
//   - vectorPath always runs: resolve the file embedding model, generate the
//     query embedding (query cut to 8000 UTF-16 units), expand knowledgeIds to
//     fileIds through the caller-scoped knowledgeBaseFiles store, then search
//     chunks with topK.
//   - bm25Path returns an empty slice without touching the FTS port when
//     knowledgeIds is empty; otherwise searches knowledge-base documents with
//     the same topK and the caller's visibility.
//
// A failure of one path is captured in Errors/Rejections and does not discard
// the other path's result. A top-level context cancellation or a nil service is
// returned as a method error; port failures are otherwise preserved in the
// result.
func (s *KnowledgeBaseSearchService) SemanticSearchForChat(
	ctx context.Context,
	input SemanticSearchInput,
) (SemanticSearchForChatResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return SemanticSearchForChatResult{}, err
	}
	if s == nil {
		return SemanticSearchForChatResult{}, configError(ErrSearchServiceRequired)
	}

	topK := DefaultSemanticSearchTopK
	if input.TopK != nil {
		topK = *input.TopK
	}
	knowledgeIDs := cloneStrings(input.KnowledgeIDs)
	fileIDs := cloneStrings(input.FileIDs)

	vectorCh := make(chan pathResult[vectorPathResult], 1)
	bm25Ch := make(chan pathResult[bm25PathResult], 1)

	go func() {
		result, err := s.vectorPath(ctx, input.Query, fileIDs, knowledgeIDs, topK)
		vectorCh <- pathResult[vectorPathResult]{value: result, err: err}
	}()
	go func() {
		result, err := s.bm25Path(ctx, input.Query, knowledgeIDs, topK)
		bm25Ch <- pathResult[bm25PathResult]{value: result, err: err}
	}()

	vectorResult := <-vectorCh
	bm25Result := <-bm25Ch

	// The Go orchestration propagates request cancellation instead of encoding
	// it as a provider failure in Errors/Rejections.
	if err := ctx.Err(); err != nil {
		return SemanticSearchForChatResult{}, err
	}

	result := SemanticSearchForChatResult{
		Chunks:      make([]ChatSemanticSearchChunk, 0),
		Documents:   make([]FtsSearchKnowledgeBaseDocumentHit, 0),
		FileResults: make([]FileSearchResult, 0),
	}
	errors := SemanticSearchErrors{}
	hasErrors := false
	rejections := SemanticSearchRejections{}
	hasRejections := false

	if vectorResult.err != nil {
		msg := vectorErrorMessage(vectorResult.err)
		errors.Vector = msg
		rejections.Vector = vectorResult.err
		hasErrors = true
		hasRejections = true
	} else if vectorResult.value.chunks != nil {
		result.Chunks = vectorResult.value.chunks
	}

	if bm25Result.err != nil {
		errors.BM25 = bm25ErrorMessage(bm25Result.err)
		rejections.BM25 = bm25Result.err
		hasErrors = true
		hasRejections = true
	} else if bm25Result.value.documents != nil {
		result.Documents = bm25Result.value.documents
	}

	if hasErrors {
		result.Errors = &errors
	}
	if hasRejections {
		result.Rejections = &rejections
	}

	result.FileResults = groupAndRankFiles(result.Chunks, topK)
	result.TotalResults = len(result.Chunks) + len(result.Documents)
	return result, nil
}

type pathResult[T any] struct {
	value T
	err   error
}

func (s *KnowledgeBaseSearchService) vectorPath(
	ctx context.Context,
	query string,
	inputFileIDs []string,
	knowledgeIDs []string,
	topK int,
) (vectorPathResult, error) {
	if s.chunks == nil {
		return vectorPathResult{}, configError(ErrSemanticChunkSearcherRequired)
	}
	if s.embeddings == nil {
		return vectorPathResult{}, configError(ErrSearchEmbeddingGeneratorRequired)
	}

	model, err := ResolveFileEmbeddingModel(ctx, FileEmbeddingModelDependencies{
		UserSettings:          s.userSettings,
		DeploymentFilesConfig: s.deploymentFilesConfig,
	}, s.userID, s.workspaceID)
	if err != nil {
		return vectorPathResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return vectorPathResult{}, err
	}

	embeddingQuery := truncateUTF16(query, SearchQueryEmbeddingMaxChars)
	embeddingResponse, err := s.embeddings.Embed(ctx, EmbeddingParams{
		UserID:      s.userID,
		WorkspaceID: s.workspaceID,
		Provider:    model.Provider,
		Model:       model.Model,
		Input:       embeddingQuery,
		Dimensions:  EmbeddingDimensions,
		Trigger:     RequestTriggerSemanticSearch,
	})
	if err != nil {
		return vectorPathResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return vectorPathResult{}, err
	}
	if len(embeddingResponse.Embeddings) == 0 {
		return vectorPathResult{}, ErrEmptyEmbeddingResponse
	}

	finalFileIDs := cloneStrings(inputFileIDs)
	if len(knowledgeIDs) > 0 {
		if s.knowledgeBaseFiles == nil {
			return vectorPathResult{}, configError(ErrKnowledgeBaseFileStoreRequired)
		}
		resolved, err := s.knowledgeBaseFiles.FindFileIDsByKnowledgeBaseIDs(
			ctx,
			Actor{UserID: s.userID, WorkspaceID: s.workspaceID},
			cloneStrings(knowledgeIDs),
		)
		if err != nil {
			return vectorPathResult{}, err
		}
		if err := ctx.Err(); err != nil {
			return vectorPathResult{}, err
		}
		combined := make([]string, 0, len(resolved)+len(finalFileIDs))
		combined = append(combined, resolved...)
		combined = append(combined, finalFileIDs...)
		finalFileIDs = combined
	}

	chunks, err := s.chunks.SemanticSearchForChat(ctx, s.scope(), SemanticChunkSearchParams{
		Embedding: embeddingResponse.Embeddings[0],
		FileIDs:   finalFileIDs,
		Query:     query,
		TopK:      topK,
	})
	if err != nil {
		return vectorPathResult{}, err
	}
	return vectorPathResult{chunks: chunks}, nil
}

func (s *KnowledgeBaseSearchService) bm25Path(
	ctx context.Context,
	query string,
	knowledgeIDs []string,
	topK int,
) (bm25PathResult, error) {
	if len(knowledgeIDs) == 0 {
		return bm25PathResult{documents: make([]FtsSearchKnowledgeBaseDocumentHit, 0)}, nil
	}
	if s.ftsDocuments == nil {
		return bm25PathResult{}, configError(ErrKnowledgeBaseDocumentSearcherRequired)
	}
	if err := ctx.Err(); err != nil {
		return bm25PathResult{}, err
	}
	documents, err := s.ftsDocuments.SearchKnowledgeBaseDocuments(
		ctx,
		s.scope(),
		KnowledgeBaseDocumentSearchParams{
			Query:            query,
			KnowledgeBaseIDs: cloneStrings(knowledgeIDs),
			TopK:             topK,
			Usage:            KnowledgeBaseFTSUsage,
		},
	)
	if err != nil {
		return bm25PathResult{}, err
	}
	return bm25PathResult{documents: documents}, nil
}

// groupAndRankFiles mirrors groupAndRankFiles in
// knowledgeBase/index.ts:58-90:
//
//   - chunks are grouped by `fileId || 'unknown'` in first-seen order, with
//     fallback fileName `File <fileId>`;
//   - each file's topChunks are ordered by similarity descending, truncated to
//     three, and relevanceScore is the average similarity of those top three;
//   - files are ordered by relevanceScore descending and sliced to topK.
//
// There is no similarity threshold or deduplication in the baseline; grouping
// only aggregates chunks into per-file topChunks. JS Array.prototype.sort is
// stable, so stable sorts preserve first-seen order on ties.
func groupAndRankFiles(chunks []ChatSemanticSearchChunk, topK int) []FileSearchResult {
	order := make([]string, 0)
	byFile := make(map[string]*FileSearchResult)
	for _, chunk := range chunks {
		fileID := derefString(chunk.FileID)
		if fileID == "" {
			fileID = "unknown"
		}
		fileName := derefString(chunk.FileName)
		if fileName == "" {
			fileName = fmt.Sprintf("File %s", fileID)
		}
		fileResult, ok := byFile[fileID]
		if !ok {
			fileResult = &FileSearchResult{
				FileID:         fileID,
				FileName:       fileName,
				RelevanceScore: 0,
				TopChunks:      make([]FileSearchResultChunk, 0),
			}
			byFile[fileID] = fileResult
			order = append(order, fileID)
		}
		fileResult.TopChunks = append(fileResult.TopChunks, FileSearchResultChunk{
			ID:         chunk.ID,
			Similarity: chunk.Similarity,
			Text:       derefString(chunk.Text),
		})
	}

	results := make([]FileSearchResult, 0, len(order))
	for _, fileID := range order {
		fileResult := byFile[fileID]
		sort.SliceStable(fileResult.TopChunks, func(i, j int) bool {
			return fileResult.TopChunks[i].Similarity > fileResult.TopChunks[j].Similarity
		})
		top := fileResult.TopChunks
		if len(top) > 3 {
			top = top[:3]
		}
		sum := 0.0
		for _, chunk := range top {
			sum += chunk.Similarity
		}
		fileResult.TopChunks = top
		fileResult.RelevanceScore = sum / float64(len(top))
		results = append(results, *fileResult)
	}

	sort.SliceStable(results, func(i, j int) bool {
		return results[i].RelevanceScore > results[j].RelevanceScore
	})
	return sliceToTopK(results, topK)
}

// sliceToTopK mirrors Arr.prototype.slice(0, topK): a non-negative topK takes
// that prefix; a negative topK excludes that many elements from the end (as JS
// slice does), and an end <= 0 returns an empty slice.
func sliceToTopK(results []FileSearchResult, topK int) []FileSearchResult {
	end := topK
	if end < 0 {
		end = len(results) + end
		if end < 0 {
			end = 0
		}
	}
	if end > len(results) {
		end = len(results)
	}
	copied := make([]FileSearchResult, end)
	copy(copied, results[:end])
	return copied
}

func vectorErrorMessage(err error) string {
	if msg := errorMessage(err); msg != "" {
		return msg
	}
	if errorType := errorTypeOf(err); errorType != "" {
		return errorType
	}
	return "Vector search failed"
}

func bm25ErrorMessage(err error) string {
	if msg := errorMessage(err); msg != "" {
		return msg
	}
	return "BM25 search failed"
}

func errorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

type errorTypeCarrier interface {
	ErrorType() string
}

func errorTypeOf(err error) string {
	var carrier errorTypeCarrier
	if errors.As(err, &carrier) {
		return carrier.ErrorType()
	}
	return ""
}

func truncateUTF16(value string, maxUnits int) string {
	if maxUnits < 0 || utf16UnitLength(value) <= maxUnits {
		return value
	}
	units := utf16.Encode([]rune(value))
	if maxUnits >= len(units) {
		return value
	}
	return string(utf16.Decode(units[:maxUnits]))
}

func utf16UnitLength(value string) int {
	length := 0
	for _, r := range value {
		if r > 0xFFFF {
			length += 2
		} else {
			length++
		}
	}
	return length
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

// previewAndCounts mirrors the shared content projection used by both docs_*
// and file_* content reads:
//
//	const lines = content.split('\n');
//	preview: lines.slice(0, 5).join('\n'),
//	totalCharCount: content.length,
//	totalLineCount: lines.length
//
// JS String#length counts UTF-16 code units, and split('\n') on "" yields [""].
func previewAndCounts(content string) (preview string, totalCharCount int, totalLineCount int) {
	lines := strings.Split(content, "\n")
	previewLines := lines
	if len(previewLines) > 5 {
		previewLines = previewLines[:5]
	}
	return strings.Join(previewLines, "\n"), utf16UnitLength(content), len(lines)
}
