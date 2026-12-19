package app_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

type searchTestError struct {
	message   string
	errorType string
}

func (e *searchTestError) Error() string { return e.message }

func (e *searchTestError) ErrorType() string { return e.errorType }

type searchKBFileCall struct {
	Actor            app.Actor
	KnowledgeBaseIDs []string
}

type fakeSearchKBFileStore struct {
	mu     sync.Mutex
	rec    *callRecorder
	result []string
	err    error
	calls  []searchKBFileCall
	onCall func(context.Context)
}

func (f *fakeSearchKBFileStore) FindFileIDsByKnowledgeBaseIDs(
	ctx context.Context,
	actor app.Actor,
	knowledgeBaseIDs []string,
) ([]string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, searchKBFileCall{
		Actor:            actor,
		KnowledgeBaseIDs: copySearchStrings(knowledgeBaseIDs),
	})
	rec := f.rec
	hook := f.onCall
	result := copySearchStrings(f.result)
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("KBFiles.FindFileIDsByKnowledgeBaseIDs")
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

type semanticChunkSearchCall struct {
	Scope  app.SearchScope
	Params app.SemanticChunkSearchParams
}

type fakeSemanticChunkSearcher struct {
	mu     sync.Mutex
	rec    *callRecorder
	result []app.ChatSemanticSearchChunk
	err    error
	calls  []semanticChunkSearchCall
	onCall func(context.Context)
}

func cloneChunk(chunk app.ChatSemanticSearchChunk) app.ChatSemanticSearchChunk {
	copied := chunk
	if chunk.FileID != nil {
		value := *chunk.FileID
		copied.FileID = &value
	}
	if chunk.FileName != nil {
		value := *chunk.FileName
		copied.FileName = &value
	}
	if chunk.Text != nil {
		value := *chunk.Text
		copied.Text = &value
	}
	if chunk.Index != nil {
		value := *chunk.Index
		copied.Index = &value
	}
	if chunk.PageNumber != nil {
		value := *chunk.PageNumber
		copied.PageNumber = &value
	}
	return copied
}

func cloneChunks(chunks []app.ChatSemanticSearchChunk) []app.ChatSemanticSearchChunk {
	if chunks == nil {
		return nil
	}
	result := make([]app.ChatSemanticSearchChunk, len(chunks))
	for i, chunk := range chunks {
		result[i] = cloneChunk(chunk)
	}
	return result
}

func (f *fakeSemanticChunkSearcher) SemanticSearchForChat(
	ctx context.Context,
	scope app.SearchScope,
	params app.SemanticChunkSearchParams,
) ([]app.ChatSemanticSearchChunk, error) {
	copied := app.SemanticChunkSearchParams{
		Embedding: append([]float32(nil), params.Embedding...),
		FileIDs:   copySearchStrings(params.FileIDs),
		Query:     params.Query,
		TopK:      params.TopK,
	}
	f.mu.Lock()
	f.calls = append(f.calls, semanticChunkSearchCall{Scope: scope, Params: copied})
	rec := f.rec
	hook := f.onCall
	result := cloneChunks(f.result)
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("Chunks.SemanticSearchForChat")
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

type knowledgeBaseDocumentSearchCall struct {
	Scope  app.SearchScope
	Params app.KnowledgeBaseDocumentSearchParams
}

type fakeKnowledgeBaseDocumentSearcher struct {
	mu     sync.Mutex
	rec    *callRecorder
	result []app.FtsSearchKnowledgeBaseDocumentHit
	err    error
	calls  []knowledgeBaseDocumentSearchCall
	onCall func(context.Context)
}

func (f *fakeKnowledgeBaseDocumentSearcher) SearchKnowledgeBaseDocuments(
	ctx context.Context,
	scope app.SearchScope,
	params app.KnowledgeBaseDocumentSearchParams,
) ([]app.FtsSearchKnowledgeBaseDocumentHit, error) {
	copied := params
	copied.KnowledgeBaseIDs = append([]string(nil), params.KnowledgeBaseIDs...)
	f.mu.Lock()
	f.calls = append(f.calls, knowledgeBaseDocumentSearchCall{Scope: scope, Params: copied})
	rec := f.rec
	hook := f.onCall
	result := append([]app.FtsSearchKnowledgeBaseDocumentHit(nil), f.result...)
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("FTS.SearchKnowledgeBaseDocuments")
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

type fakeSearchEmbeddingGenerator struct {
	mu       sync.Mutex
	rec      *callRecorder
	response app.EmbeddingResponse
	err      error
	calls    []app.EmbeddingParams
	onCall   func(context.Context)
}

func cloneEmbeddingResponse(response app.EmbeddingResponse) app.EmbeddingResponse {
	if response.Embeddings == nil {
		return app.EmbeddingResponse{}
	}
	copied := make([][]float32, len(response.Embeddings))
	for i, vector := range response.Embeddings {
		copied[i] = append([]float32(nil), vector...)
	}
	return app.EmbeddingResponse{Embeddings: copied}
}

func (f *fakeSearchEmbeddingGenerator) Embed(
	ctx context.Context,
	params app.EmbeddingParams,
) (app.EmbeddingResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, params)
	rec := f.rec
	hook := f.onCall
	response := cloneEmbeddingResponse(f.response)
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("Embeddings.Embed")
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return app.EmbeddingResponse{}, err
	}
	if err != nil {
		return app.EmbeddingResponse{}, err
	}
	return response, nil
}

type fakeSearchUserSettings struct {
	mu     sync.Mutex
	rec    *callRecorder
	result *app.UserSettings
	err    error
	calls  []string
	onCall func(context.Context)
}

func (f *fakeSearchUserSettings) GetUserSettings(
	ctx context.Context,
	userID string,
) (*app.UserSettings, error) {
	f.mu.Lock()
	f.calls = append(f.calls, userID)
	rec := f.rec
	hook := f.onCall
	result := f.result
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("UserSettings.GetUserSettings:" + userID)
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

type fakeDeploymentFilesConfig struct {
	mu     sync.Mutex
	rec    *callRecorder
	result *app.FilesConfig
	err    error
	calls  int
	onCall func(context.Context)
}

func (f *fakeDeploymentFilesConfig) GetServerDefaultFilesConfig(
	ctx context.Context,
) (*app.FilesConfig, error) {
	f.mu.Lock()
	f.calls++
	rec := f.rec
	hook := f.onCall
	result := f.result
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("DeploymentConfig.GetServerDefaultFilesConfig")
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

type documentFindCall struct {
	Scope app.SearchScope
	ID    string
}

type revokedCall struct {
	Scope app.SearchScope
	IDs   []string
}

type fakeSearchDocumentStore struct {
	mu            sync.Mutex
	rec           *callRecorder
	byID          map[string]*app.SearchDocumentRecord
	byFileID      map[string]*app.SearchDocumentRecord
	revoked       []string
	findIDErr     error
	findFileIDErr error
	revokedErr    error
	findIDCalls   []documentFindCall
	findFileCalls []documentFindCall
	revokedCalls  []revokedCall
	onFindID      func(context.Context)
	onFindFileID  func(context.Context)
	onRevoked     func(context.Context)
}

func copySearchDocument(doc *app.SearchDocumentRecord) *app.SearchDocumentRecord {
	if doc == nil {
		return nil
	}
	copied := *doc
	if doc.Content != nil {
		value := *doc.Content
		copied.Content = &value
	}
	return &copied
}

func (f *fakeSearchDocumentStore) FindByID(
	ctx context.Context,
	scope app.SearchScope,
	id string,
) (*app.SearchDocumentRecord, error) {
	f.mu.Lock()
	f.findIDCalls = append(f.findIDCalls, documentFindCall{Scope: scope, ID: id})
	rec := f.rec
	hook := f.onFindID
	doc := copySearchDocument(f.byID[id])
	err := f.findIDErr
	f.mu.Unlock()
	if rec != nil {
		rec.add("Documents.FindByID:" + id)
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func (f *fakeSearchDocumentStore) FindByFileID(
	ctx context.Context,
	scope app.SearchScope,
	fileID string,
) (*app.SearchDocumentRecord, error) {
	f.mu.Lock()
	f.findFileCalls = append(f.findFileCalls, documentFindCall{Scope: scope, ID: fileID})
	rec := f.rec
	hook := f.onFindFileID
	doc := copySearchDocument(f.byFileID[fileID])
	err := f.findFileIDErr
	f.mu.Unlock()
	if rec != nil {
		rec.add("Documents.FindByFileID:" + fileID)
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func (f *fakeSearchDocumentStore) ListRevokedFromAllAgents(
	ctx context.Context,
	scope app.SearchScope,
	documentIDs []string,
) ([]string, error) {
	f.mu.Lock()
	f.revokedCalls = append(f.revokedCalls, revokedCall{
		Scope: scope,
		IDs:   append([]string(nil), documentIDs...),
	})
	rec := f.rec
	hook := f.onRevoked
	result := append([]string(nil), f.revoked...)
	err := f.revokedErr
	f.mu.Unlock()
	if rec != nil {
		rec.add("Documents.ListRevokedFromAllAgents")
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

type fileFindCall struct {
	Scope  app.SearchScope
	FileID string
}

type fakeSearchFileStore struct {
	mu     sync.Mutex
	rec    *callRecorder
	byID   map[string]*app.SearchFileRecord
	err    error
	calls  []fileFindCall
	onCall func(context.Context)
}

func (f *fakeSearchFileStore) FindByID(
	ctx context.Context,
	scope app.SearchScope,
	fileID string,
) (*app.SearchFileRecord, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fileFindCall{Scope: scope, FileID: fileID})
	rec := f.rec
	hook := f.onCall
	record := f.byID[fileID]
	var copied *app.SearchFileRecord
	if record != nil {
		value := *record
		copied = &value
	}
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("Files.FindByID:" + fileID)
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return copied, nil
}

type parserCall struct {
	Scope  app.SearchScope
	FileID string
}

type fakeSearchFileParser struct {
	mu      sync.Mutex
	rec     *callRecorder
	results map[string]*app.ParsedFileDocument
	errors  map[string]error
	calls   []parserCall
	onCall  func(context.Context)
}

func copyParsedDocument(doc *app.ParsedFileDocument) *app.ParsedFileDocument {
	if doc == nil {
		return nil
	}
	copied := *doc
	if doc.Content != nil {
		value := *doc.Content
		copied.Content = &value
	}
	return &copied
}

func (f *fakeSearchFileParser) ParseFile(
	ctx context.Context,
	scope app.SearchScope,
	fileID string,
) (*app.ParsedFileDocument, error) {
	f.mu.Lock()
	f.calls = append(f.calls, parserCall{Scope: scope, FileID: fileID})
	rec := f.rec
	hook := f.onCall
	doc := copyParsedDocument(f.results[fileID])
	err := f.errors[fileID]
	f.mu.Unlock()
	if rec != nil {
		rec.add("Parser.ParseFile:" + fileID)
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return doc, nil
}

type accessCheckCall struct {
	Actor        app.Actor
	IDs          []string
	HasResolver  bool
	ResolverArgs []string
	ResolverIDs  []string
}

type fakeSearchAccessChecker struct {
	mu            sync.Mutex
	rec           *callRecorder
	err           error
	callResolver  bool
	resolverArg   []string
	calls         []accessCheckCall
	resolverCalls int
	onCall        func(context.Context)
}

func (f *fakeSearchAccessChecker) AssertContentsNotInRestrictedKnowledgeBase(
	ctx context.Context,
	actor app.Actor,
	ids []string,
	resolveUsable app.UsableKnowledgeBaseResolver,
) error {
	call := accessCheckCall{
		Actor:       actor,
		IDs:         append([]string(nil), ids...),
		HasResolver: resolveUsable != nil,
	}
	f.mu.Lock()
	rec := f.rec
	f.mu.Unlock()
	if resolveUsable != nil && f.callResolver {
		args := append([]string(nil), f.resolverArg...)
		call.ResolverArgs = args
		resolved, err := resolveUsable(ctx, args)
		f.mu.Lock()
		f.resolverCalls++
		call.ResolverIDs = append([]string(nil), resolved...)
		f.mu.Unlock()
		if err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	hook := f.onCall
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("Access.AssertContents")
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return err
}

type enterpriseScopeCall struct {
	Actor app.Actor
	IDs   []string
}

type fakeEnterpriseScopeResolver struct {
	mu     sync.Mutex
	rec    *callRecorder
	result map[string]string
	err    error
	calls  []enterpriseScopeCall
	onCall func(context.Context)
}

func (f *fakeEnterpriseScopeResolver) ResolveEnterpriseContentScopes(
	ctx context.Context,
	actor app.Actor,
	ids []string,
) (map[string]string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, enterpriseScopeCall{
		Actor: actor,
		IDs:   append([]string(nil), ids...),
	})
	rec := f.rec
	hook := f.onCall
	result := make(map[string]string, len(f.result))
	for key, value := range f.result {
		result[key] = value
	}
	err := f.err
	f.mu.Unlock()
	if rec != nil {
		rec.add("EnterpriseScopes.Resolve")
	}
	if hook != nil {
		hook(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

type searchEnv struct {
	rec          *callRecorder
	kbFiles      *fakeSearchKBFileStore
	chunks       *fakeSemanticChunkSearcher
	fts          *fakeKnowledgeBaseDocumentSearcher
	embeddings   *fakeSearchEmbeddingGenerator
	userSettings *fakeSearchUserSettings
	deployment   *fakeDeploymentFilesConfig
	documents    *fakeSearchDocumentStore
	files        *fakeSearchFileStore
	parser       *fakeSearchFileParser
	access       *fakeSearchAccessChecker
	enterprise   *fakeEnterpriseScopeResolver
}

func newSearchEnv(_ string, _ string) *searchEnv {
	rec := &callRecorder{}
	env := &searchEnv{
		rec: rec,
		kbFiles: &fakeSearchKBFileStore{
			rec: rec,
		},
		chunks: &fakeSemanticChunkSearcher{
			rec: rec,
		},
		fts: &fakeKnowledgeBaseDocumentSearcher{
			rec: rec,
		},
		embeddings: &fakeSearchEmbeddingGenerator{
			rec:      rec,
			response: app.EmbeddingResponse{Embeddings: [][]float32{{0.1, 0.2, 0.3}}},
		},
		userSettings: &fakeSearchUserSettings{
			rec: rec,
		},
		deployment: &fakeDeploymentFilesConfig{
			rec: rec,
			result: &app.FilesConfig{
				EmbeddingModel: &app.FilesConfigItem{Model: "bge-m3", Provider: "ollama"},
			},
		},
		documents: &fakeSearchDocumentStore{
			rec:      rec,
			byID:     map[string]*app.SearchDocumentRecord{},
			byFileID: map[string]*app.SearchDocumentRecord{},
		},
		files: &fakeSearchFileStore{
			rec:  rec,
			byID: map[string]*app.SearchFileRecord{},
		},
		parser: &fakeSearchFileParser{
			rec:     rec,
			results: map[string]*app.ParsedFileDocument{},
			errors:  map[string]error{},
		},
		access: &fakeSearchAccessChecker{
			rec: rec,
		},
		enterprise: &fakeEnterpriseScopeResolver{
			rec:    rec,
			result: map[string]string{},
		},
	}
	return env
}

func (e *searchEnv) config(userID, workspaceID string) app.KnowledgeBaseSearchServiceConfig {
	return app.KnowledgeBaseSearchServiceConfig{
		UserID:                userID,
		WorkspaceID:           workspaceID,
		KnowledgeBaseFiles:    e.kbFiles,
		Chunks:                e.chunks,
		FTSDocuments:          e.fts,
		Documents:             e.documents,
		Files:                 e.files,
		FileParser:            e.parser,
		SearchAccess:          e.access,
		EnterpriseScopes:      e.enterprise,
		Embeddings:            e.embeddings,
		UserSettings:          e.userSettings,
		DeploymentFilesConfig: e.deployment,
	}
}

func (e *searchEnv) service(userID, workspaceID string) *app.KnowledgeBaseSearchService {
	return app.NewKnowledgeBaseSearchService(e.config(userID, workspaceID))
}

func (e *searchEnv) serviceWith(
	userID string,
	workspaceID string,
	callerVisibility string,
	askerID string,
) *app.KnowledgeBaseSearchService {
	config := e.config(userID, workspaceID)
	config.CallerAgentVisibility = callerVisibility
	config.AskerID = askerID
	return app.NewKnowledgeBaseSearchService(config)
}

func intPtr(value int) *int { return &value }

func copySearchStrings(values []string) []string {
	if values == nil {
		return nil
	}
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}

func assertSearchErrorsIs(t *testing.T, err error, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("error %v does not wrap %v", err, target)
	}
}

func assertFileContentEqual(t *testing.T, got, want app.FileContentResult) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %#v, want %#v", got, want)
	}
}
