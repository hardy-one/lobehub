// Package tracing implements the LLM generation tracing business service and
// its local/file payload store.
//
// It mirrors the baseline Node implementation:
//
//   - packages/llm-generation-tracing/src/promptHash.ts
//   - packages/llm-generation-tracing/src/types.ts
//   - packages/llm-generation-tracing/src/store/file-store.ts
//   - apps/server/src/modules/LLMGenerationTracing/S3TracingStore.ts
//   - apps/server/src/services/llmGenerationTracing/index.ts
//   - packages/database/src/models/llmGenerationTracing.ts
//
// PostgreSQL persistence lives behind the Repository port and is implemented
// by internal/domain/model/store (sqlc). The S3 payload store, default store
// selection, and local file read helpers live in this package. ConnectRPC/tRPC
// routes, the generateObject hook, and the CLI/viewer are out of scope.
//
// See README.md for baseline file:line references, behavior parity notes, and
// documented differences between Go and JavaScript serialization.
package tracing
