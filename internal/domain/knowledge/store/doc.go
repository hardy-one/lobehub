// Package store contains the read-model stores for the knowledge bounded
// context. It implements scoped document reads and depth-capped parent chain
// walks from the baseline Drizzle DocumentModel, plus the knowledge base read
// queries (findById, query, countFileUsage, hasForeignLinkedRows,
// findExclusiveFileIds) from the baseline KnowledgeBaseModel against
// PostgreSQL.
//
// Write flows (create, update, move, delete, transfers), knowledge base
// write/permission management, attachment parsing, files, RAG and APIs are
// outside this package.
package store
