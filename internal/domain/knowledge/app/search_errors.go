package app

import "errors"

// Missing-dependency and orchestration sentinel errors for the knowledge
// search service and embedding-model resolution. Missing required ports are
// wrapped in an INTERNAL app error so callers can detect them with errors.Is.
var (
	ErrSearchServiceRequired                 = errors.New("knowledge/app: knowledge base search service is required")
	ErrKnowledgeBaseFileStoreRequired        = errors.New("knowledge/app: knowledge base file store is required")
	ErrSemanticChunkSearcherRequired         = errors.New("knowledge/app: semantic chunk searcher is required")
	ErrKnowledgeBaseDocumentSearcherRequired = errors.New("knowledge/app: knowledge base document searcher is required")
	ErrSearchDocumentStoreRequired           = errors.New("knowledge/app: search document store is required")
	ErrSearchFileStoreRequired               = errors.New("knowledge/app: search file store is required")
	ErrSearchFileParserRequired              = errors.New("knowledge/app: search file parser is required")
	ErrSearchAccessCheckerRequired           = errors.New("knowledge/app: search access checker is required")
	ErrSearchEmbeddingGeneratorRequired      = errors.New("knowledge/app: search embedding generator is required")
	ErrUserSettingsReaderRequired            = errors.New("knowledge/app: user settings reader is required")
	ErrDeploymentFilesConfigReaderRequired   = errors.New("knowledge/app: deployment files config reader is required")
	ErrEmptyEmbeddingResponse                = errors.New("knowledge/app: embedding response is empty")
)
