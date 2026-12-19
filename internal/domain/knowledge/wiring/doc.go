// Package wiring contains PostgreSQL-backed adapters for the knowledge
// document write-flow application ports.
//
// The package connects app.DocumentLookup, app.ResourceMetaReader,
// app.DocumentWriter and app.RoomWriter to the knowledge store. It does not
// implement RBAC, restricted knowledge-base access, S3 or knowledge-base
// mirror files, collaboration rooms, edit locks, document history, mention
// notifications or API transport; callers inject those ports separately.
package wiring
