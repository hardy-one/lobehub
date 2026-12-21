// Package store contains the PostgreSQL stores for the knowledge bounded
// context. It implements scoped document reads and writes, depth-capped parent
// chain walks, and supplementary slug/source/file lookups aligned with the
// baseline Drizzle DocumentModel, plus the knowledge base read queries
// aligned with the baseline KnowledgeBaseModel, and the read-only FileStore
// (FindByID / FindByIDs) plus the ordinary FileStoreAttachmentLookup adapter
// for core.AttachmentFileLookup aligned with the baseline FileModel, and the
// FileWriteStore for scoped file creation, patching, soft deletion and
// listing aligned with the baseline FileModel create/update/delete/query,
// plus physical deletion (HardDeleteFile / HardDeleteFiles) aligned with the
// baseline FileModel/FileDeletionRepository cascade, and
// the FileUploadStore for scoped public.file_uploads reservations, legal
// active/cleaning/settled/released/expired transitions, idempotent completion
// and atomic files metadata settlement aligned with the baseline
// FileUploadModel / FileUploadService, and
// the DocumentHistoryStore for scoped document_histories creation,
// coalescing, listing, reading and trimming aligned with the baseline
// DocumentHistoryService and DocumentHistoryModel, and the AsyncTaskStore
// plus FileStore.UpdateTaskIDs primitives for chunk orchestration aligned
// with the baseline AsyncTaskModel and FileModel.update, and
// DocumentStore.FindOrCreateByFileID for advisory-locked idempotent
// file-backed document creation aligned with DocumentService.parseFile.
//
// Move/restore/transfer flows, app-level permissions and parent validation,
// knowledge base writes/permissions, actual storage-object I/O / edge upload
// routes / global-file dedup / file shares, S3 signing (implemented in
// internal/platform/storage and wiring), document parsers, agentShare file
// access scope, RAG and APIs are outside this package.
package store
