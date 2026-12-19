// Package app contains the app-layer document write and chunk orchestration
// of the knowledge bounded context.
//
// It ports apps/server/src/services/document/writeFlow.ts (baseline commit
// 5270b46b30a): parent and knowledge-base visibility guards before a create,
// restricted-knowledge-base checks before an update, parent slug resolution,
// move guards (only when parentId actually changes), Markdown/editorData
// resolution, default document access-level seeding, live-room updates and the
// best-effort mention notification fan-out.
//
// It also ports the chunk slice: ContentChunk rule routing
// (modules/ContentChunk) and ChunkService async parse/embedding orchestration
// (services/chunk). See chunk_*.go and README.md §7.
//
// The package is I/O-free: every database, permission, knowledge-base,
// collaboration-room, notification, file, async-task, worker and trigger
// dependency is injected through ports. It must not import stores,
// database/sql, HTTP or Redis clients. See README.md for the exported API,
// baseline file:line mapping, check order, error mapping and known gaps.
package app
