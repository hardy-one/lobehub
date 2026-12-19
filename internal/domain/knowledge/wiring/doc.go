// Package wiring contains PostgreSQL-backed adapters for the knowledge
// document write-flow and chunk application ports.
//
// The package connects app.DocumentLookup, app.ResourceMetaReader,
// app.DocumentWriter, app.RoomWriter, the permission/access ports, the chunk
// File/AsyncTask stores and the worker-backed ContentChunk worker to the
// knowledge store, workerclient and PostgreSQL. It does not implement RBAC,
// restricted knowledge-base access, S3 or knowledge-base mirror files,
// collaboration rooms, edit locks, document history, chunk persistence,
// embeddings, async trigger execution, mention notifications or API transport;
// callers inject or defer those separately.
package wiring
