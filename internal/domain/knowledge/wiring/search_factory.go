package wiring

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

// KnowledgeSearchConfig configures NewKnowledgeBaseSearchService. It mirrors
// app.KnowledgeBaseSearchServiceConfig plus the request actor fields of the
// baseline KnowledgeBaseSearchService constructor.
//
// Every port field is optional: nil selects the real PostgreSQL adapter in this
// package (or the env/OSS defaults). Embedding can be injected directly (fake
// providers in tests or a custom runtime); alternatively EmbeddingConfig builds
// the real OpenAI-compatible HTTP adapter against ai_providers KeyVaults and
// deployment environment config. With neither, the vector path stays
// unconfigured and app records it as a per-path error (the legacy behavior).
type KnowledgeSearchConfig struct {
	UserID                string
	WorkspaceID           string
	CallerAgentVisibility string
	AskerID               string

	Embedding       EmbeddingProvider
	EmbeddingConfig *EmbeddingProviderConfig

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

	// FTSProvider optionally selects the default FTS adapter when
	// FTSDocuments is nil. Empty resolves FTS_SEARCH_PROVIDER from the
	// environment; when that env var is also unset the legacy pg_like default
	// is kept. Explicit elasticsearch requires an Elasticsearch configuration
	// (FTSConfig or the ES_* environment variables) and otherwise records an
	// explicit unavailable-provider error on the BM25 path (never a silent
	// fallback).
	FTSProvider FtsSearchProvider

	// FTSConfig optionally supplies an explicit FTS configuration (including
	// ElasticsearchFtsSearchConfig) instead of reading FTS_SEARCH_PROVIDER /
	// ES_* from the environment.
	FTSConfig *FtsSearchConfig

	// FTSHTTPClient optionally overrides the HTTP client used by the
	// Elasticsearch provider (tests or a deployment-owned transport).
	FTSHTTPClient *http.Client

	// FTSRequestTimeout optionally overrides the Elasticsearch request timeout
	// (default ElasticsearchDefaultRequestTimeout).
	FTSRequestTimeout time.Duration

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
//   - FTSDocuments: selected by config.FTSProvider / FTS_SEARCH_PROVIDER; the
//     unset default remains NewDocumentSearcher(db) (pg_like semantics)
//   - Documents: NewDocumentSearchStore(db)
//   - Files: NewFileSearchStore(db)
//   - FileParser: NewFileSearchParser(db) (parsed-document cache only)
//   - SearchAccess: NewSearchAccessChecker(db, WithSearchAccessClock(config.Now))
//   - EnterpriseScopes: NewEnterpriseContentScopes() (OSS always-empty)
//   - UserSettings: NewUserSettingsStore(db)
//   - DeploymentFilesConfig: NewEnvDeploymentFilesConfigReader()
//
// A nil db still returns a service; adapter calls then surface
// store.ErrNilDB. A nil Embedding/EmbeddingConfig leaves the vector path
// unconfigured, which the app orchestration records as a per-path error.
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
		provider := config.FTSProvider
		if provider == "" {
			resolved, err := ResolveFtsSearchProvider(LegacyDefaultFtsSearchProvider)
			if err != nil {
				ftsDocuments = &unavailableDocumentSearcher{err: err}
			} else {
				provider = resolved
			}
		}
		if ftsDocuments == nil {
			var options FtsDocumentSearcherOptions
			if provider == FtsProviderElasticsearch {
				var esConfig *ElasticsearchFtsSearchConfig
				if config.FTSConfig != nil {
					esConfig = config.FTSConfig.Elasticsearch
				} else {
					loaded, loadErr := LoadElasticsearchFtsSearchConfig()
					if loadErr != nil {
						ftsDocuments = &unavailableDocumentSearcher{err: loadErr}
					} else {
						esConfig = loaded
					}
				}
				options = FtsDocumentSearcherOptions{
					Elasticsearch:  esConfig,
					HTTPClient:     config.FTSHTTPClient,
					RequestTimeout: config.FTSRequestTimeout,
				}
			}
			if ftsDocuments == nil {
				searcher, err := NewFtsDocumentSearcherWithOptions(db, provider, options)
				if err != nil {
					ftsDocuments = &unavailableDocumentSearcher{err: err}
				} else {
					ftsDocuments = searcher
				}
			}
		}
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
	embedding := config.Embedding
	if embedding == nil && config.EmbeddingConfig != nil {
		embedding = NewOpenAICompatibleEmbeddingProvider(db, *config.EmbeddingConfig)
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
		Embeddings:            embeddingGenerator(embedding),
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
