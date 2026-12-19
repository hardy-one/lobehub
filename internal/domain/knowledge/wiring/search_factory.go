package wiring

import (
	"database/sql"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

// KnowledgeSearchConfig configures NewKnowledgeBaseSearchService. It mirrors
// app.KnowledgeBaseSearchServiceConfig plus the request actor fields of the
// baseline KnowledgeBaseSearchService constructor.
//
// Every port field is optional: nil selects the real PostgreSQL adapter in this
// package (or the env/OSS defaults). Embedding has no default PostgreSQL
// implementation because no external embedding provider is wired; callers must
// inject a provider (for example a fake in tests or an adapter around the
// model runtime elsewhere) for the vector path to run.
type KnowledgeSearchConfig struct {
	UserID                string
	WorkspaceID           string
	CallerAgentVisibility string
	AskerID               string

	Embedding EmbeddingProvider

	KnowledgeBaseFiles    app.SearchKnowledgeBaseFileStore
	Chunks                app.SemanticChunkSearcher
	FTSDocuments          app.KnowledgeBaseDocumentSearcher
	Documents             app.SearchDocumentStore
	Files                 app.SearchFileStore
	FileParser            app.SearchFileParser
	SearchAccess          app.SearchAccessChecker
	EnterpriseScopes      app.EnterpriseContentScopeResolver
	UserSettings          app.UserSettingsReader
	DeploymentFilesConfig app.DeploymentFilesConfigReader

	// Now optionally overrides the clock used by the default search access
	// checker (default time.Now).
	Now func() time.Time
}

// NewKnowledgeBaseSearchService assembles app.KnowledgeBaseSearchService on
// real PostgreSQL stores with injectable overrides.
//
// Defaults:
//   - KnowledgeBaseFiles: NewKnowledgeBaseFileSearchStore(db)
//   - Chunks: NewChunkSemanticSearcher(db)
//   - FTSDocuments: NewDocumentSearcher(db) (pg_like semantics)
//   - Documents: NewDocumentSearchStore(db)
//   - Files: NewFileSearchStore(db)
//   - FileParser: NewFileSearchParser(db) (parsed-document cache only)
//   - SearchAccess: NewSearchAccessChecker(db, WithSearchAccessClock(config.Now))
//   - EnterpriseScopes: NewEnterpriseContentScopes() (OSS always-empty)
//   - UserSettings: NewUserSettingsStore(db)
//   - DeploymentFilesConfig: NewEnvDeploymentFilesConfigReader()
//
// A nil db still returns a service; adapter calls then surface
// store.ErrNilDB. A nil Embedding leaves the vector path unconfigured, which
// the app orchestration records as a per-path error.
func NewKnowledgeBaseSearchService(
	db *sql.DB,
	config KnowledgeSearchConfig,
) *app.KnowledgeBaseSearchService {
	knowledgeBaseFiles := config.KnowledgeBaseFiles
	if knowledgeBaseFiles == nil {
		knowledgeBaseFiles = NewKnowledgeBaseFileSearchStore(db)
	}
	chunks := config.Chunks
	if chunks == nil {
		chunks = NewChunkSemanticSearcher(db)
	}
	ftsDocuments := config.FTSDocuments
	if ftsDocuments == nil {
		ftsDocuments = NewDocumentSearcher(db)
	}
	documents := config.Documents
	if documents == nil {
		documents = NewDocumentSearchStore(db)
	}
	files := config.Files
	if files == nil {
		files = NewFileSearchStore(db)
	}
	fileParser := config.FileParser
	if fileParser == nil {
		fileParser = NewFileSearchParser(db)
	}
	searchAccess := config.SearchAccess
	if searchAccess == nil {
		searchAccess = NewSearchAccessChecker(db, WithSearchAccessClock(config.Now))
	}
	enterpriseScopes := config.EnterpriseScopes
	if enterpriseScopes == nil {
		enterpriseScopes = NewEnterpriseContentScopes()
	}
	userSettings := config.UserSettings
	if userSettings == nil {
		userSettings = NewUserSettingsStore(db)
	}
	deploymentConfig := config.DeploymentFilesConfig
	if deploymentConfig == nil {
		deploymentConfig = NewEnvDeploymentFilesConfigReader()
	}

	return app.NewKnowledgeBaseSearchService(app.KnowledgeBaseSearchServiceConfig{
		UserID:                config.UserID,
		WorkspaceID:           config.WorkspaceID,
		CallerAgentVisibility: config.CallerAgentVisibility,
		AskerID:               config.AskerID,
		KnowledgeBaseFiles:    knowledgeBaseFiles,
		Chunks:                chunks,
		FTSDocuments:          ftsDocuments,
		Documents:             documents,
		Files:                 files,
		FileParser:            fileParser,
		SearchAccess:          searchAccess,
		EnterpriseScopes:      enterpriseScopes,
		Embeddings:            embeddingGenerator(config.Embedding),
		UserSettings:          userSettings,
		DeploymentFilesConfig: deploymentConfig,
	})
}

func embeddingGenerator(provider EmbeddingProvider) app.SearchEmbeddingGenerator {
	if provider == nil {
		return nil
	}
	return provider
}
