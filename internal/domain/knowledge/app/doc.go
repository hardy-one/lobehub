// Package app contains the app-layer document write orchestration of the
// knowledge bounded context.
//
// It ports apps/server/src/services/document/writeFlow.ts (baseline commit
// 5270b46b30a): parent and knowledge-base visibility guards before a create,
// restricted-knowledge-base checks before an update, parent slug resolution,
// move guards (only when parentId actually changes), Markdown/editorData
// resolution, default document access-level seeding, live-room updates and the
// best-effort mention notification fan-out.
//
// The package is I/O-free: every database, permission, knowledge-base,
// collaboration-room and notification dependency is injected through ports in
// ports.go. It must not import stores, database/sql, HTTP or Redis clients. See
// README.md for the exported API, baseline file:line mapping, check order,
// error mapping and known gaps.
package app
