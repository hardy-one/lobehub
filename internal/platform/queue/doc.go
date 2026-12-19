// Package queue is the platform adapter for asynchronous work on the native
// backend (spec §2.1, §3.1, §6.7): a thin River (PostgreSQL transactional
// queue) wrapper plus the FTS search-sync outbox primitives.
//
// River wrapper:
//   - New builds a River client over a pgxpool; Start/Stop own the graceful
//     lifecycle, queues are declared through Config.Queues, and workers are
//     registered through the Workers registry before New is called.
//   - Enqueue and EnqueueTx insert jobs; EnqueueTx writes through the caller's
//     pgx.Tx so a job becomes visible atomically with the business rows and
//     disappears when the transaction rolls back.
//   - InsertOpts exposes River's retry budget (MaxAttempts), priority,
//     scheduled_at, tags and UniqueOpts (ByArgs/ByPeriod/ByQueue/ByState for
//     debounce and unique keys). Timeouts are configured at the client level
//     (Config.JobTimeout) and overridden per worker with
//     AddWorker(..., WorkerOptions{Timeout: ...}).
//   - JobCancel lets workers cancel a permanent failure instead of retrying.
//   - PeriodicJob wraps River's leader-elected periodic jobs (interval or cron
//     schedule); CronSchedule parses standard 5-field cron expressions.
//   - Logger and Observer are injectable so lifecycle logs and job metrics can
//     be captured in tests and wired to telemetry later.
//
// Outbox:
//   - Outbox works over the baseline fts_search_sync_outbox table (same
//     attempts/available_at/dead_at/last_error/locked_until/priority/revision
//     columns and claims/lease/backoff/dead-letter semantics as
//     apps/server/src/services/ftsSearchSync): Enqueue/EnqueueTx coalesce rows,
//     Claim leases them with SKIP LOCKED and expires stale leases, Acknowledge
//     deletes settled rows, Fail records retryable or permanent failures, and
//     Release abandons a lease without counting an attempt. DeadLetters and
//     HasDeadLetters inspect rows parked with dead_at. EnqueueSQLTx applies
//     the same enqueue upsert through a database/sql transaction so
//     database/sql domain stores commit document rows and outbox rows
//     atomically. Delivery to the Rust lobe-fts-sync worker is layered on top
//     of these primitives by the knowledge wiring package.
//
// No business workflow is implemented here; the 15 durable workflows belong to
// Layer 4 and only register their job args/workers through this package.
package queue
