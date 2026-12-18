// Package postgres is the platform adapter for PostgreSQL: pgxpool lifecycle
// and health checks, transaction boundaries (TxManager), and the multi-tenant
// predicates from the migration spec §5.3.
//
// WorkspaceWhere builds the scope predicate for personal and team spaces:
// personal rows use workspace_id IS NULL AND user_id = $user; team rows are
// scoped by workspace_id and must first pass an active workspace_members check
// (deleted_at IS NULL). When a table has a visibility column the team
// predicate allows NULL/public rows and limits private/owner rows to their
// creator; a public caller agent is tightened to NULL/public rows only.
//
// Recycle-bin tables must use IsNotDeleted, which renders is_deleted IS NOT
// TRUE, and must never use is_deleted = false: live rows store NULL, and SQL
// three-valued logic would drop every one of them.
//
// Integration tests create a temporary lobe_native_test_postgres_* database on
// the local PostgreSQL 17 server (set LOBE_NATIVE_TEST_POSTGRES_DSN to point at
// another admin database) and drop it when the run ends.
package postgres
