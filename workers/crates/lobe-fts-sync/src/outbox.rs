use std::collections::HashMap;

use serde::{Deserialize, Serialize};
use sqlx::{PgPool, Row};
use time::OffsetDateTime;

use crate::config::{
    OutboxConfig, FTS_SEARCH_SYNC_CLAIM_LIMIT, FTS_SEARCH_SYNC_DEFAULT_LEASE_SECONDS,
    FTS_SEARCH_SYNC_LEASE_EXPIRED_ERROR,
};
use crate::entity::{capture_source_tables, Entity};
use crate::error::{FtsSyncError, Result};

/// One claimed outbox row. `lease_token` and `revision` fence every settlement.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Work {
    pub id: String,
    pub entity: String,
    pub document_id: String,
    pub revision: i64,
    /// Opaque token equal to the microsecond-precision epoch of `locked_until`.
    pub lease_token: String,
    pub priority: i16,
    pub attempts: i32,
    pub available_at: OffsetDateTime,
}

/// One failed delivery for a claimed work item.
#[derive(Debug, Clone)]
pub struct Failure {
    pub work: Work,
    pub error: String,
    /// Permanent failures dead-letter immediately; transient ones back off and retry.
    pub permanent: bool,
}

/// Result of a batched failure update.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct FailResult {
    pub updated: i64,
    pub dead: i64,
}

/// Terminal dead-letter row awaiting inspection. A newer captured change revives it via enqueue.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct DeadLetter {
    pub id: String,
    pub entity: String,
    pub document_id: String,
    pub revision: i64,
    pub priority: i16,
    pub attempts: i32,
    pub last_error: String,
    pub dead_at: OffsetDateTime,
    pub available_at: OffsetDateTime,
    pub created_at: OffsetDateTime,
    pub updated_at: OffsetDateTime,
}

/// One item to coalesce into the outbox.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct NewItem {
    pub entity: String,
    pub document_id: String,
    pub priority: i16,
}

/// Per-entity outbox counters, matching `FtsSearchSyncOutboxEntityStats`.
#[derive(Debug, Clone, Copy, Default, PartialEq, Serialize, Deserialize)]
pub struct OutboxEntityStats {
    pub dead: i64,
    pub expired_leases: i64,
    pub in_flight: i64,
    pub oldest_ready_age_seconds: f64,
    pub pending: i64,
    pub ready: i64,
    pub retrying: i64,
}

/// Aggregate outbox counters plus revision lag.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub struct OutboxStats {
    pub dead: i64,
    pub entities: HashMap<String, OutboxEntityStats>,
    pub expired_leases: i64,
    pub high_water_revision: i64,
    pub in_flight: i64,
    pub oldest_active_revision: Option<i64>,
    pub oldest_ready_age_seconds: f64,
    pub pending: i64,
    pub ready: i64,
    pub retrying: i64,
    pub revision_lag: i64,
}

const OUTBOX_PRIORITY_DESTRUCTIVE: i16 = 0;

/// PostgreSQL store for `fts_search_sync_outbox`.
///
/// Every state transition uses database time (`now()`), so multiple workers share one clock.
/// The SQL is aligned with `FtsSearchSyncOutboxRepository` in the baseline
/// (`packages/database/src/repositories/ftsSearchSyncOutbox/index.ts`) and the Go outbox from
/// LOBE-610.
#[derive(Debug, Clone)]
pub struct Outbox {
    pool: PgPool,
    config: OutboxConfig,
}

impl Outbox {
    pub fn new(pool: PgPool, config: OutboxConfig) -> Result<Self> {
        config.validate()?;
        Ok(Self { pool, config })
    }

    pub fn config(&self) -> &OutboxConfig {
        &self.config
    }

    pub fn pool(&self) -> &PgPool {
        &self.pool
    }

    /// Leases up to `limit` ready rows, re-queueing expired leases first.
    ///
    /// The effective limit is always capped at `FTS_SEARCH_SYNC_CLAIM_LIMIT` (100); zero uses the
    /// baseline default of 100.
    pub async fn claim(&self, limit: usize) -> Result<Vec<Work>> {
        let limit = if limit == 0 {
            FTS_SEARCH_SYNC_CLAIM_LIMIT
        } else {
            limit.min(FTS_SEARCH_SYNC_CLAIM_LIMIT)
        };
        let rows = sqlx::query(CLAIM_SQL)
            .bind(limit as i64)
            .bind(self.config.lease_duration.as_secs_f64())
            .bind(self.config.backoff_base.as_secs_f64())
            .bind(self.config.backoff_cap.as_secs_f64())
            .bind(self.config.max_attempts)
            .fetch_all(&self.pool)
            .await?;
        rows.into_iter().map(row_to_work).collect()
    }

    /// Deletes entries still bound to the exact lease token and revision.
    ///
    /// Entries whose lease token or revision no longer match are left untouched, fencing stale
    /// workers after a lease expiry takeover or a newer capture.
    pub async fn acknowledge_many(&self, works: &[Work]) -> Result<u64> {
        if works.is_empty() {
            return Ok(0);
        }
        for work in works {
            validate_work(work)?;
        }
        let (entities, documents, revisions, tokens) = split_works(works);
        let row = sqlx::query(ACKNOWLEDGE_SQL)
            .bind(entities)
            .bind(documents)
            .bind(revisions)
            .bind(tokens)
            .fetch_one(&self.pool)
            .await?;
        Ok(row.try_get::<i64, _>(0)? as u64)
    }

    /// Records failures: attempts + 1, truncated `last_error`, cleared lease, and capped
    /// exponential backoff (unchanged `available_at` for permanent failures). A row dead-letters
    /// when marked permanent or when `attempts + 1 >= max_attempts`.
    pub async fn fail_many(&self, failures: &[Failure]) -> Result<FailResult> {
        if failures.is_empty() {
            return Ok(FailResult::default());
        }
        let count = failures.len();
        let mut entities = Vec::with_capacity(count);
        let mut documents = Vec::with_capacity(count);
        let mut revisions = Vec::with_capacity(count);
        let mut tokens = Vec::with_capacity(count);
        let mut last_errors = Vec::with_capacity(count);
        let mut permanents = Vec::with_capacity(count);
        for failure in failures {
            validate_work(&failure.work)?;
            entities.push(failure.work.entity.clone());
            documents.push(failure.work.document_id.clone());
            revisions.push(failure.work.revision);
            tokens.push(failure.work.lease_token.clone());
            last_errors.push(truncate_error(&failure.error, 2000));
            permanents.push(failure.permanent);
        }
        let row = sqlx::query(FAIL_SQL)
            .bind(self.config.backoff_base.as_secs_f64())
            .bind(self.config.backoff_cap.as_secs_f64())
            .bind(self.config.max_attempts)
            .bind(entities)
            .bind(documents)
            .bind(revisions)
            .bind(tokens)
            .bind(last_errors)
            .bind(permanents)
            .fetch_one(&self.pool)
            .await?;
        Ok(FailResult {
            updated: row.try_get::<i64, _>(0)?,
            dead: row.try_get::<i64, _>(1)?,
        })
    }

    /// Clears leases without counting an attempt, so unsettled work can be claimed again.
    pub async fn release_many(&self, works: &[Work]) -> Result<u64> {
        if works.is_empty() {
            return Ok(0);
        }
        for work in works {
            validate_work(work)?;
        }
        let (entities, documents, revisions, tokens) = split_works(works);
        let row = sqlx::query(RELEASE_SQL)
            .bind(entities)
            .bind(documents)
            .bind(revisions)
            .bind(tokens)
            .fetch_one(&self.pool)
            .await?;
        Ok(row.try_get::<i64, _>(0)? as u64)
    }

    /// True when at least one non-dead row is available or has an expired lease.
    pub async fn has_actionable_work(&self) -> Result<bool> {
        let row = sqlx::query(HAS_ACTIONABLE_WORK_SQL)
            .fetch_one(&self.pool)
            .await?;
        Ok(row.try_get::<bool, _>(0)?)
    }

    pub async fn has_dead_letters(&self) -> Result<bool> {
        let row = sqlx::query(HAS_DEAD_LETTERS_SQL)
            .fetch_one(&self.pool)
            .await?;
        Ok(row.try_get::<bool, _>(0)?)
    }

    /// Lists dead-lettered rows ordered by `dead_at`, `revision`.
    pub async fn dead_letters(&self, limit: usize) -> Result<Vec<DeadLetter>> {
        let limit = if limit == 0 {
            FTS_SEARCH_SYNC_CLAIM_LIMIT
        } else {
            limit
        };
        let rows = sqlx::query(DEAD_LETTERS_SQL)
            .bind(limit as i64)
            .fetch_all(&self.pool)
            .await?;
        rows.into_iter()
            .map(|row| {
                Ok(DeadLetter {
                    id: row.try_get("id")?,
                    entity: row.try_get("entity")?,
                    document_id: row.try_get("document_id")?,
                    revision: row.try_get("revision")?,
                    priority: row.try_get("priority")?,
                    attempts: row.try_get("attempts")?,
                    last_error: row.try_get("last_error")?,
                    dead_at: row.try_get("dead_at")?,
                    available_at: row.try_get("available_at")?,
                    created_at: row.try_get("created_at")?,
                    updated_at: row.try_get("updated_at")?,
                })
            })
            .collect()
    }

    /// Coalesces items on `(entity, document_id)`, resetting failure/lease state and allocating a
    /// new revision. Mirrors the baseline capture trigger's enqueue upsert.
    pub async fn enqueue(&self, items: &[NewItem]) -> Result<u64> {
        if items.is_empty() {
            return Ok(0);
        }
        let mut entities = Vec::with_capacity(items.len());
        let mut documents = Vec::with_capacity(items.len());
        let mut priorities = Vec::with_capacity(items.len());
        for item in items {
            if item.entity.is_empty() || item.document_id.is_empty() {
                return Err(FtsSyncError::InvalidArgument(
                    "outbox item requires entity and document_id".to_string(),
                ));
            }
            entities.push(item.entity.clone());
            documents.push(item.document_id.clone());
            priorities.push(item.priority);
        }
        let result = sqlx::query(ENQUEUE_SQL)
            .bind(entities)
            .bind(documents)
            .bind(priorities)
            .execute(&self.pool)
            .await?;
        Ok(result.rows_affected())
    }

    /// Latest allocated revision; sequence gaps and uncommitted values are valid.
    pub async fn read_high_water_revision(&self) -> Result<i64> {
        let row = sqlx::query(HIGH_WATER_SQL).fetch_one(&self.pool).await?;
        Ok(row.try_get::<i64, _>(0)?)
    }

    /// Reads a revision boundary only after every earlier capture-source writer has committed or
    /// rolled back, by taking SHARE locks on the source tables first.
    pub async fn read_committed_revision_boundary(&self, entities: &[Entity]) -> Result<i64> {
        let tables = capture_source_tables(entities);
        let mut transaction = self.pool.begin().await?;
        lock_source_tables(&mut transaction, &tables).await?;
        let row = sqlx::query(HIGH_WATER_SQL)
            .fetch_one(&mut *transaction)
            .await?;
        let revision = row.try_get::<i64, _>(0)?;
        transaction.commit().await?;
        Ok(revision)
    }

    /// Reserves a full-reindex revision, then waits for writers that allocated an older revision
    /// by taking SHARE locks on the capture source tables.
    pub async fn reserve_revision_with_write_fence(&self, entities: &[Entity]) -> Result<i64> {
        let tables = capture_source_tables(entities);
        if tables.is_empty() {
            return Err(FtsSyncError::InvalidArgument(
                "cannot fence writes for an empty entity set".to_string(),
            ));
        }
        let mut transaction = self.pool.begin().await?;
        let row = sqlx::query("SELECT nextval('fts_search_sync_revision_seq')::bigint AS revision")
            .fetch_one(&mut *transaction)
            .await?;
        let revision = row.try_get::<i64, _>("revision")?;
        if revision < 1 {
            return Err(FtsSyncError::Reindex(
                "failed to read a valid reindex revision".to_string(),
            ));
        }
        lock_source_tables(&mut transaction, &tables).await?;
        transaction.commit().await?;
        Ok(revision)
    }

    /// Aggregate outbox counters grouped by entity.
    pub async fn stats(&self) -> Result<OutboxStats> {
        let rows = sqlx::query(ENTITY_STATS_SQL).fetch_all(&self.pool).await?;
        let mut entities: HashMap<String, OutboxEntityStats> = HashMap::new();
        for entity in Entity::ALL {
            entities.insert(entity.as_str().to_string(), OutboxEntityStats::default());
        }
        let mut total = OutboxEntityStats::default();
        for row in rows {
            let stats = OutboxEntityStats {
                dead: row.try_get("dead")?,
                expired_leases: row.try_get("expired_leases")?,
                in_flight: row.try_get("in_flight")?,
                pending: row.try_get("pending")?,
                ready: row.try_get("ready")?,
                retrying: row.try_get("retrying")?,
                oldest_ready_age_seconds: 0.0,
            };
            let entity: String = row.try_get("entity")?;
            total.dead += stats.dead;
            total.expired_leases += stats.expired_leases;
            total.in_flight += stats.in_flight;
            total.pending += stats.pending;
            total.ready += stats.ready;
            total.retrying += stats.retrying;
            entities.insert(entity, stats);
        }
        let age_row = sqlx::query(OLDEST_READY_AGE_SQL)
            .fetch_one(&self.pool)
            .await?;
        let oldest_ready_age_seconds = age_row.try_get::<f64, _>(0)?;
        let high_water_revision = self.read_high_water_revision().await?;
        let oldest_row = sqlx::query(
            "SELECT MIN(revision)::bigint AS oldest FROM fts_search_sync_outbox WHERE dead_at IS NULL",
        )
        .fetch_one(&self.pool)
        .await?;
        let oldest_active_revision: Option<i64> = oldest_row.try_get("oldest")?;
        let revision_lag = oldest_active_revision
            .map(|oldest| (high_water_revision - oldest).max(0))
            .unwrap_or(0);
        Ok(OutboxStats {
            dead: total.dead,
            entities,
            expired_leases: total.expired_leases,
            high_water_revision,
            in_flight: total.in_flight,
            oldest_active_revision,
            oldest_ready_age_seconds,
            pending: total.pending,
            ready: total.ready,
            retrying: total.retrying,
            revision_lag,
        })
    }

    /// Per-entity counters, including rows that are only claimed or leased.
    pub async fn entity_stats(&self, entity: Entity) -> Result<OutboxEntityStats> {
        let row = sqlx::query(ENTITY_SINGLE_STATS_SQL)
            .bind(entity.as_str())
            .fetch_one(&self.pool)
            .await?;
        Ok(OutboxEntityStats {
            dead: row.try_get("dead")?,
            expired_leases: row.try_get("expired_leases")?,
            in_flight: row.try_get("in_flight")?,
            pending: row.try_get("pending")?,
            ready: row.try_get("ready")?,
            retrying: row.try_get("retrying")?,
            oldest_ready_age_seconds: 0.0,
        })
    }

    /// Verifies the capture infrastructure readiness marker and required GIN index.
    ///
    /// The baseline compares exact function and trigger definitions; this crate checks the
    /// version marker (`capture` = 2) plus the required GIN index and leaves definition hashing to
    /// the baseline installer. That boundary is documented in the delivery report.
    pub async fn assert_capture_infrastructure(&self) -> Result<()> {
        let version: Option<i32> = sqlx::query_scalar(
            "SELECT version FROM fts_search_sync_capture_version WHERE id = 'capture'",
        )
        .fetch_optional(&self.pool)
        .await?;
        match version {
            Some(2) => {},
            Some(other) => {
                return Err(FtsSyncError::Config(format!(
                    "FTS search sync capture infrastructure is version {other}, expected 2"
                )))
            },
            None => {
                return Err(FtsSyncError::Config(
                    "FTS search sync capture infrastructure is not installed (missing capture version marker)"
                        .to_string(),
                ))
            },
        }
        let index_exists: bool = sqlx::query_scalar(
            "SELECT to_regclass('public.user_memories_contexts_user_memory_ids_gin_idx') IS NOT NULL",
        )
        .fetch_one(&self.pool)
        .await?;
        if !index_exists {
            return Err(FtsSyncError::Config(
                "FTS search sync requires the user_memories_contexts_user_memory_ids_gin_idx GIN index"
                    .to_string(),
            ));
        }
        Ok(())
    }
}

fn validate_work(work: &Work) -> Result<()> {
    if work.entity.is_empty()
        || work.document_id.is_empty()
        || work.lease_token.is_empty()
        || work.revision == 0
    {
        return Err(FtsSyncError::InvalidArgument(
            "outbox settlement requires entity, document_id, revision and lease_token".to_string(),
        ));
    }
    Ok(())
}

fn split_works(works: &[Work]) -> (Vec<String>, Vec<String>, Vec<i64>, Vec<String>) {
    let mut entities = Vec::with_capacity(works.len());
    let mut documents = Vec::with_capacity(works.len());
    let mut revisions = Vec::with_capacity(works.len());
    let mut tokens = Vec::with_capacity(works.len());
    for work in works {
        entities.push(work.entity.clone());
        documents.push(work.document_id.clone());
        revisions.push(work.revision);
        tokens.push(work.lease_token.clone());
    }
    (entities, documents, revisions, tokens)
}

fn truncate_error(message: &str, max_chars: usize) -> String {
    if message.chars().count() <= max_chars {
        return message.to_string();
    }
    message.chars().take(max_chars).collect()
}

fn row_to_work(row: sqlx::postgres::PgRow) -> Result<Work> {
    Ok(Work {
        id: row.try_get("id")?,
        entity: row.try_get("entity")?,
        document_id: row.try_get("document_id")?,
        revision: row.try_get("revision")?,
        lease_token: row.try_get("lease_token")?,
        priority: row.try_get("priority")?,
        attempts: row.try_get("attempts")?,
        available_at: row.try_get("available_at")?,
    })
}

async fn lock_source_tables(
    transaction: &mut sqlx::Transaction<'_, sqlx::Postgres>,
    tables: &[&str],
) -> Result<()> {
    if tables.is_empty() {
        return Err(FtsSyncError::InvalidArgument(
            "cannot fence writes for an empty entity set".to_string(),
        ));
    }
    sqlx::query("SET LOCAL lock_timeout = '3s'")
        .execute(&mut **transaction)
        .await?;
    let targets = tables
        .iter()
        .map(|table| format!("public.\"{}\"", table.replace('"', "\"\"")))
        .collect::<Vec<_>>()
        .join(", ");
    sqlx::query(&format!("LOCK TABLE {targets} IN SHARE MODE"))
        .execute(&mut **transaction)
        .await?;
    Ok(())
}

const ENQUEUE_SQL: &str = r#"
INSERT INTO fts_search_sync_outbox (entity, document_id, priority)
SELECT entity, document_id, MIN(priority) AS priority
FROM unnest($1::text[], $2::text[], $3::smallint[]) AS item(entity, document_id, priority)
WHERE document_id IS NOT NULL AND document_id <> ''
GROUP BY entity, document_id
ORDER BY entity, document_id
ON CONFLICT (entity, document_id) DO UPDATE SET
    attempts = 0,
    available_at = now(),
    dead_at = NULL,
    last_error = NULL,
    locked_until = NULL,
    priority = LEAST(fts_search_sync_outbox.priority, EXCLUDED.priority),
    revision = nextval('fts_search_sync_revision_seq'),
    updated_at = now()
"#;

const CLAIM_SQL: &str = r#"
WITH expired_candidates AS MATERIALIZED (
    SELECT entity, document_id
    FROM fts_search_sync_outbox
    WHERE locked_until <= now()
      AND dead_at IS NULL
    ORDER BY locked_until, revision
    LIMIT $1::bigint
    FOR UPDATE SKIP LOCKED
), expired AS MATERIALIZED (
    UPDATE fts_search_sync_outbox AS outbox
    SET attempts = outbox.attempts + 1,
        available_at = now() + make_interval(
          secs => GREATEST($3::double precision, LEAST(POWER(2, outbox.attempts)::double precision, $4::double precision))
        ),
        dead_at = CASE
          WHEN outbox.attempts + 1 >= $5::int THEN now()
          ELSE outbox.dead_at
        END,
        last_error = 'FTS search sync lease expired before settlement',
        locked_until = NULL,
        updated_at = now()
    FROM expired_candidates
    WHERE outbox.entity = expired_candidates.entity
      AND outbox.document_id = expired_candidates.document_id
    RETURNING outbox.entity, outbox.document_id
), candidates AS (
    SELECT entity, document_id, revision
    FROM fts_search_sync_outbox
    WHERE available_at <= now()
      AND locked_until IS NULL
      AND dead_at IS NULL
      AND NOT EXISTS (
        SELECT 1
        FROM expired
        WHERE expired.entity = fts_search_sync_outbox.entity
          AND expired.document_id = fts_search_sync_outbox.document_id
      )
    ORDER BY priority, available_at, revision
    LIMIT $1::bigint
    FOR UPDATE SKIP LOCKED
), claimed AS (
    UPDATE fts_search_sync_outbox AS outbox
    SET locked_until = now() + make_interval(secs => $2::double precision),
        updated_at = now()
    FROM candidates
    WHERE outbox.entity = candidates.entity
      AND outbox.document_id = candidates.document_id
      AND outbox.revision = candidates.revision
    RETURNING outbox.id::text AS id,
              outbox.entity,
              outbox.document_id,
              outbox.revision,
              EXTRACT(EPOCH FROM outbox.locked_until)::text AS lease_token,
              outbox.priority,
              outbox.attempts,
              outbox.available_at
)
SELECT id, entity, document_id, revision, lease_token, priority, attempts, available_at
FROM claimed
ORDER BY priority, available_at, revision
"#;

const ACKNOWLEDGE_SQL: &str = r#"
WITH acknowledged AS (
    DELETE FROM fts_search_sync_outbox AS outbox
    USING unnest($1::text[], $2::text[], $3::bigint[], $4::text[])
      AS ack(entity, document_id, revision, lease_token)
    WHERE outbox.entity = ack.entity
      AND outbox.document_id = ack.document_id
      AND outbox.revision = ack.revision
      AND EXTRACT(EPOCH FROM outbox.locked_until) = ack.lease_token::numeric
    RETURNING 1
)
SELECT count(*)::bigint FROM acknowledged
"#;

const FAIL_SQL: &str = r#"
WITH failed AS (
    UPDATE fts_search_sync_outbox AS outbox
    SET attempts = outbox.attempts + 1,
        available_at = CASE
          WHEN f.permanent THEN outbox.available_at
          ELSE now() + make_interval(
            secs => GREATEST($1::double precision, LEAST(POWER(2, outbox.attempts)::double precision, $2::double precision))
          )
        END,
        dead_at = CASE
          WHEN f.permanent OR outbox.attempts + 1 >= $3::int THEN now()
          ELSE outbox.dead_at
        END,
        last_error = f.last_error,
        locked_until = NULL,
        updated_at = now()
    FROM unnest($4::text[], $5::text[], $6::bigint[], $7::text[], $8::text[], $9::boolean[])
      AS f(entity, document_id, revision, lease_token, last_error, permanent)
    WHERE outbox.entity = f.entity
      AND outbox.document_id = f.document_id
      AND outbox.revision = f.revision
      AND EXTRACT(EPOCH FROM outbox.locked_until) = f.lease_token::numeric
    RETURNING outbox.dead_at IS NOT NULL AS dead
)
SELECT count(*)::bigint AS updated,
       count(*) FILTER (WHERE dead)::bigint AS dead
FROM failed
"#;

const RELEASE_SQL: &str = r#"
WITH released AS (
    UPDATE fts_search_sync_outbox AS outbox
    SET locked_until = NULL,
        updated_at = now()
    FROM unnest($1::text[], $2::text[], $3::bigint[], $4::text[])
      AS r(entity, document_id, revision, lease_token)
    WHERE outbox.entity = r.entity
      AND outbox.document_id = r.document_id
      AND outbox.revision = r.revision
      AND EXTRACT(EPOCH FROM outbox.locked_until) = r.lease_token::numeric
    RETURNING 1
)
SELECT count(*)::bigint FROM released
"#;

const HAS_ACTIONABLE_WORK_SQL: &str = r#"
SELECT EXISTS (
    SELECT 1
    FROM fts_search_sync_outbox
    WHERE available_at <= now()
      AND (locked_until IS NULL OR locked_until <= now())
      AND dead_at IS NULL
    LIMIT 1
)
"#;

const HAS_DEAD_LETTERS_SQL: &str = r#"
SELECT EXISTS (
    SELECT 1
    FROM fts_search_sync_outbox
    WHERE dead_at IS NOT NULL
    LIMIT 1
)
"#;

const DEAD_LETTERS_SQL: &str = r#"
SELECT id::text,
       entity,
       document_id,
       revision,
       priority,
       attempts,
       COALESCE(last_error, '') AS last_error,
       dead_at,
       available_at,
       created_at,
       updated_at
FROM fts_search_sync_outbox
WHERE dead_at IS NOT NULL
ORDER BY dead_at, revision
LIMIT $1::bigint
"#;

const HIGH_WATER_SQL: &str = r#"
SELECT CASE WHEN is_called THEN last_value ELSE 0 END AS revision
FROM fts_search_sync_revision_seq
"#;

const ENTITY_STATS_SQL: &str = r#"
SELECT entity,
       COUNT(*) FILTER (WHERE attempts = 0 AND dead_at IS NULL)::bigint AS pending,
       COUNT(*) FILTER (WHERE attempts > 0 AND dead_at IS NULL)::bigint AS retrying,
       COUNT(*) FILTER (WHERE dead_at IS NOT NULL)::bigint AS dead,
       COUNT(*) FILTER (WHERE locked_until <= now() AND dead_at IS NULL)::bigint AS expired_leases,
       COUNT(*) FILTER (WHERE locked_until > now() AND dead_at IS NULL)::bigint AS in_flight,
       COUNT(*) FILTER (
         WHERE available_at <= now()
           AND locked_until IS NULL
           AND dead_at IS NULL
       )::bigint AS ready
FROM fts_search_sync_outbox
GROUP BY entity
"#;

const ENTITY_SINGLE_STATS_SQL: &str = r#"
SELECT COUNT(*) FILTER (WHERE attempts = 0 AND dead_at IS NULL)::bigint AS pending,
       COUNT(*) FILTER (WHERE attempts > 0 AND dead_at IS NULL)::bigint AS retrying,
       COUNT(*) FILTER (WHERE dead_at IS NOT NULL)::bigint AS dead,
       COUNT(*) FILTER (WHERE locked_until <= now() AND dead_at IS NULL)::bigint AS expired_leases,
       COUNT(*) FILTER (WHERE locked_until > now() AND dead_at IS NULL)::bigint AS in_flight,
       COUNT(*) FILTER (
         WHERE available_at <= now()
           AND locked_until IS NULL
           AND dead_at IS NULL
       )::bigint AS ready
FROM fts_search_sync_outbox
WHERE entity = $1
"#;

const OLDEST_READY_AGE_SQL: &str = r#"
SELECT COALESCE(
  GREATEST(
    0,
    EXTRACT(EPOCH FROM (
      now() - MIN(available_at) FILTER (
        WHERE dead_at IS NULL
          AND locked_until IS NULL
          AND available_at <= now()
      )
    ))
  ),
  0
)::double precision
FROM fts_search_sync_outbox
"#;

/// Computes the backoff delay in seconds for an attempt count, matching the SQL.
pub fn backoff_seconds(config: &OutboxConfig, attempts_before_increment: i32) -> f64 {
    let exponent = attempts_before_increment.clamp(0, 30);
    (2_f64.powi(exponent))
        .min(config.backoff_cap.as_secs_f64())
        .max(config.backoff_base.as_secs_f64())
}

pub fn is_destructive_priority(priority: i16) -> bool {
    priority <= OUTBOX_PRIORITY_DESTRUCTIVE
}

pub fn lease_expired_error() -> &'static str {
    FTS_SEARCH_SYNC_LEASE_EXPIRED_ERROR
}

pub fn default_lease_seconds() -> u64 {
    FTS_SEARCH_SYNC_DEFAULT_LEASE_SECONDS
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::config::{FTS_SEARCH_SYNC_MAX_ATTEMPTS, FTS_SEARCH_SYNC_PRIORITY_DESTRUCTIVE};

    #[test]
    fn error_truncation_respects_character_limit() {
        let long = "é".repeat(2500);
        let truncated = truncate_error(&long, 2000);
        assert_eq!(truncated.chars().count(), 2000);
        assert_eq!(truncate_error("short", 2000), "short");
    }

    #[test]
    fn baseline_constants_are_reexported() {
        let cfg = OutboxConfig::default();
        assert_eq!(cfg.max_attempts, FTS_SEARCH_SYNC_MAX_ATTEMPTS);
        assert_eq!(backoff_seconds(&cfg, 0), 30.0);
        assert_eq!(backoff_seconds(&cfg, 10), 1024.0);
        assert_eq!(backoff_seconds(&cfg, 20), 3600.0);
        assert!(is_destructive_priority(
            FTS_SEARCH_SYNC_PRIORITY_DESTRUCTIVE
        ));
        assert_eq!(
            lease_expired_error(),
            "FTS search sync lease expired before settlement"
        );
        assert_eq!(default_lease_seconds(), 300);
    }
}
