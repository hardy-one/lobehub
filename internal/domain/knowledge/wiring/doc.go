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
// Embedding generation stays an injectable port; real external embedding
// providers, S3, parser workers, enterprise content policies, collaboration
// rooms, edit locks, document history, chunk persistence, async trigger
// execution, mention notifications and API transport are not implemented
// here; callers inject or defer those separately.
package wiring
