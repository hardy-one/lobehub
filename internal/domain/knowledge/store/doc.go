// Package store contains the read-model store for the knowledge bounded
// context. It implements scoped document reads and the depth-capped parent
// chain walks from the baseline Drizzle DocumentModel against PostgreSQL.
//
// Write flows (create, update, move, delete), knowledge-base management,
// files and RAG are outside this package.
package store
