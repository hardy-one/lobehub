// Package wiring contains PostgreSQL-backed adapters for the knowledge
// application ports.
//
// The package connects app.DocumentLookup, app.ResourceMetaReader,
// app.DocumentWriter, app.RoomWriter, the permission/access ports, the chunk
// File/AsyncTask stores, the worker-backed ContentChunk worker, and the
// KnowledgeBaseSearchService search ports (knowledge-base file expansion,
// semantic chunk search, knowledge-base document search, document/file
// content reads, restricted access checks, user settings and deployment
// embedding config) to the knowledge store, workerclient and PostgreSQL.
// Embedding generation includes an OpenAI-compatible HTTP adapter
// (NewOpenAICompatibleEmbeddingProvider) that reads ai_providers KeyVaults /
// deployment env credentials and accepts injected HTTP client/config, while
// the Embedding port remains injectable. FTS document search selects between
// pg_like and ParadeDB pg_search through LoadFtsSearchConfig /
// FTS_SEARCH_PROVIDER; Elasticsearch has an explicit config/client interface
// but no native HTTP backend. S3FileURLAccessor implements
// core.FileURLAccessor over the platform/storage SigV4 presigner and supports
// env or KeyVaults-backed credentials, proxy URLs and public-domain URLs.
// KnowledgeIngestService (NewKnowledgeIngestService) wires settled upload
// completion to idempotent file-backed documents, parse-to-chunks execution
// through ContentChunkWorker / ContentChunk / ChunkService, and atomic
// chunks + document_chunks persistence through ChunkStore; actual worker
// processes, object-storage byte I/O, embedding execution, background queue
// scheduling, enterprise content policies, collaboration rooms, edit locks,
// document history, mention notifications and API transport remain outside
// this package or are injected by callers.
package wiring
