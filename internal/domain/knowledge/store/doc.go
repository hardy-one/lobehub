// Package store contains the PostgreSQL stores for the knowledge bounded
// context. It implements scoped document reads and writes, depth-capped parent
// chain walks, and supplementary slug/source/file lookups aligned with the
// baseline Drizzle DocumentModel, plus the knowledge base read queries
// (findById, query, countFileUsage, hasForeignLinkedRows, findExclusiveFileIds)
// aligned with the baseline KnowledgeBaseModel.
//
// Move/restore/transfer flows, app-level permissions and parent validation,
// knowledge base writes/permissions, attachment parsing, files, RAG and APIs
// are outside this package.
package store
