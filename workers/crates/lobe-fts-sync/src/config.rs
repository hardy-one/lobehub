use std::time::Duration;

use crate::error::{FtsSyncError, Result};

/// Baseline `FTS_SEARCH_SYNC_BULK_MAX_BYTES`: 50 MiB per Elasticsearch bulk request.
pub const FTS_SEARCH_SYNC_BULK_MAX_BYTES: usize = 50 * 1024 * 1024;
/// Baseline `FTS_SEARCH_SYNC_CLAIM_LIMIT`: at most 100 outbox rows per claim.
pub const FTS_SEARCH_SYNC_CLAIM_LIMIT: usize = 100;
/// Baseline `FTS_SEARCH_SYNC_MAX_BULK_REQUESTS`: soft drain budget of bulk requests.
pub const FTS_SEARCH_SYNC_MAX_BULK_REQUESTS: usize = 2;
/// Baseline `FTS_SEARCH_SYNC_PROJECTION_BATCH_SIZE`: at most 100 ids per projection query.
pub const FTS_SEARCH_SYNC_PROJECTION_BATCH_SIZE: usize = 100;
/// Hard cap on simultaneously in-flight Elasticsearch bulk HTTP requests.
pub const FTS_SEARCH_SYNC_MAX_CONCURRENT_BULK_REQUESTS: usize = 2;
/// Baseline claim lease (5 minutes).
pub const FTS_SEARCH_SYNC_DEFAULT_LEASE_SECONDS: u64 = 300;
/// Baseline `FTS_SEARCH_SYNC_MAX_ATTEMPTS` (about one day with capped backoff).
pub const FTS_SEARCH_SYNC_MAX_ATTEMPTS: i32 = 36;
/// Baseline minimum retry delay (`GREATEST(30, LEAST(POWER(2, attempts), 3600))`).
pub const FTS_SEARCH_SYNC_DEFAULT_BACKOFF_BASE_SECONDS: f64 = 30.0;
/// Baseline maximum retry delay (one hour).
pub const FTS_SEARCH_SYNC_DEFAULT_BACKOFF_CAP_SECONDS: f64 = 3600.0;
/// Baseline `errorMessage()` truncation limit.
pub const FTS_SEARCH_SYNC_MAX_ERROR_CHARS: usize = 2000;
/// Baseline `FTS_SEARCH_DOCUMENT_CONTENT_MAX_CHARS`: prefix copied into search documents.
pub const FTS_SEARCH_DOCUMENT_CONTENT_MAX_CHARS: i64 = 1_000_000;
/// Baseline priority column default.
pub const FTS_SEARCH_SYNC_PRIORITY_DEFAULT: i16 = 10;
/// Baseline priority for destructive or scope changes (runs first).
pub const FTS_SEARCH_SYNC_PRIORITY_DESTRUCTIVE: i16 = 0;
/// Error text written when an expired lease is re-queued by a claim.
pub const FTS_SEARCH_SYNC_LEASE_EXPIRED_ERROR: &str =
    "FTS search sync lease expired before settlement";

/// Lease and retry policy for the PostgreSQL outbox.
///
/// Defaults mirror `apps/server/src/services/ftsSearchSync/service.ts` and
/// `packages/database/src/repositories/ftsSearchSyncOutbox/index.ts`. Tests may set smaller
/// durations so lease expiry and capped exponential backoff are exercised deterministically.
#[derive(Debug, Clone)]
pub struct OutboxConfig {
    pub lease_duration: Duration,
    pub max_attempts: i32,
    pub backoff_base: Duration,
    pub backoff_cap: Duration,
}

impl Default for OutboxConfig {
    fn default() -> Self {
        Self {
            lease_duration: Duration::from_secs(FTS_SEARCH_SYNC_DEFAULT_LEASE_SECONDS),
            max_attempts: FTS_SEARCH_SYNC_MAX_ATTEMPTS,
            backoff_base: Duration::from_secs_f64(FTS_SEARCH_SYNC_DEFAULT_BACKOFF_BASE_SECONDS),
            backoff_cap: Duration::from_secs_f64(FTS_SEARCH_SYNC_DEFAULT_BACKOFF_CAP_SECONDS),
        }
    }
}

impl OutboxConfig {
    pub fn validate(&self) -> Result<()> {
        if self.lease_duration.is_zero() {
            return Err(FtsSyncError::Config(
                "lease_duration must be greater than zero".to_string(),
            ));
        }
        if self.max_attempts < 1 {
            return Err(FtsSyncError::Config(
                "max_attempts must be at least 1".to_string(),
            ));
        }
        if self.backoff_cap < self.backoff_base {
            return Err(FtsSyncError::Config(
                "backoff_cap must be greater than or equal to backoff_base".to_string(),
            ));
        }
        Ok(())
    }

    /// Computes the retry delay the SQL applies for the next attempt.
    ///
    /// The database evaluates `GREATEST(base, LEAST(POWER(2, attempts), cap))` where `attempts`
    /// is the row's attempt count before incrementing. This helper mirrors the formula so the
    /// policy is unit-testable without sleeping.
    pub fn backoff_for_attempts(&self, attempts_before_increment: i32) -> f64 {
        let exponent = attempts_before_increment.clamp(0, 30);
        let exponential = 2_f64.powi(exponent);
        exponential
            .min(self.backoff_cap.as_secs_f64())
            .max(self.backoff_base.as_secs_f64())
    }
}

/// End-to-end sync loop configuration.
#[derive(Debug, Clone)]
pub struct SyncConfig {
    pub outbox: OutboxConfig,
    /// Maximum rows claimed per drain, capped at `FTS_SEARCH_SYNC_CLAIM_LIMIT` (100).
    pub claim_limit: usize,
    /// Maximum ids projected per SQL query, capped at 100.
    pub projection_batch_size: usize,
    /// Maximum encoded bytes per bulk request, capped at 50 MiB.
    pub bulk_max_bytes: usize,
    /// Soft per-drain bulk request budget; a started work always finishes.
    pub max_bulk_requests_per_drain: usize,
    /// Hard cap on concurrent bulk HTTP requests, capped at 2.
    pub max_concurrent_bulk_requests: usize,
    /// Adaptive loop's starting claim limit.
    pub initial_batch_size: usize,
    /// Poll interval when the outbox has no actionable work.
    pub idle_poll_interval: Duration,
    /// Backpressure delay after a failed drain.
    pub retry_backoff_base: Duration,
    pub retry_backoff_cap: Duration,
}

impl Default for SyncConfig {
    fn default() -> Self {
        Self {
            outbox: OutboxConfig::default(),
            claim_limit: FTS_SEARCH_SYNC_CLAIM_LIMIT,
            projection_batch_size: FTS_SEARCH_SYNC_PROJECTION_BATCH_SIZE,
            bulk_max_bytes: FTS_SEARCH_SYNC_BULK_MAX_BYTES,
            max_bulk_requests_per_drain: FTS_SEARCH_SYNC_MAX_BULK_REQUESTS,
            max_concurrent_bulk_requests: FTS_SEARCH_SYNC_MAX_CONCURRENT_BULK_REQUESTS,
            initial_batch_size: FTS_SEARCH_SYNC_CLAIM_LIMIT,
            idle_poll_interval: Duration::from_secs(1),
            retry_backoff_base: Duration::from_millis(100),
            retry_backoff_cap: Duration::from_secs(5),
        }
    }
}

impl SyncConfig {
    pub fn validate(&self) -> Result<()> {
        self.outbox.validate()?;
        if self.claim_limit == 0 || self.claim_limit > FTS_SEARCH_SYNC_CLAIM_LIMIT {
            return Err(FtsSyncError::Config(format!(
                "claim_limit must be between 1 and {FTS_SEARCH_SYNC_CLAIM_LIMIT}"
            )));
        }
        if self.projection_batch_size == 0
            || self.projection_batch_size > FTS_SEARCH_SYNC_PROJECTION_BATCH_SIZE
        {
            return Err(FtsSyncError::Config(format!(
                "projection_batch_size must be between 1 and {FTS_SEARCH_SYNC_PROJECTION_BATCH_SIZE}"
            )));
        }
        if self.bulk_max_bytes == 0 || self.bulk_max_bytes > FTS_SEARCH_SYNC_BULK_MAX_BYTES {
            return Err(FtsSyncError::Config(format!(
                "bulk_max_bytes must be between 1 and {FTS_SEARCH_SYNC_BULK_MAX_BYTES}"
            )));
        }
        if self.max_bulk_requests_per_drain == 0 {
            return Err(FtsSyncError::Config(
                "max_bulk_requests_per_drain must be at least 1".to_string(),
            ));
        }
        if self.max_concurrent_bulk_requests == 0
            || self.max_concurrent_bulk_requests > FTS_SEARCH_SYNC_MAX_CONCURRENT_BULK_REQUESTS
        {
            return Err(FtsSyncError::Config(format!(
                "max_concurrent_bulk_requests must be between 1 and {FTS_SEARCH_SYNC_MAX_CONCURRENT_BULK_REQUESTS}"
            )));
        }
        if self.initial_batch_size == 0 || self.initial_batch_size > self.claim_limit {
            return Err(FtsSyncError::Config(
                "initial_batch_size must be between 1 and claim_limit".to_string(),
            ));
        }
        if self.retry_backoff_cap < self.retry_backoff_base {
            return Err(FtsSyncError::Config(
                "retry_backoff_cap must be greater than or equal to retry_backoff_base".to_string(),
            ));
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn defaults_match_baseline_constants() {
        let cfg = SyncConfig::default();
        assert_eq!(cfg.claim_limit, 100);
        assert_eq!(cfg.projection_batch_size, 100);
        assert_eq!(cfg.bulk_max_bytes, 50 * 1024 * 1024);
        assert_eq!(cfg.max_bulk_requests_per_drain, 2);
        assert_eq!(cfg.max_concurrent_bulk_requests, 2);
        assert_eq!(cfg.initial_batch_size, 100);
        assert_eq!(cfg.outbox.lease_duration, Duration::from_secs(300));
        assert_eq!(cfg.outbox.max_attempts, 36);
        assert_eq!(cfg.outbox.backoff_base, Duration::from_secs(30));
        assert_eq!(cfg.outbox.backoff_cap, Duration::from_secs(3600));
        cfg.validate().expect("default config must validate");
    }

    #[test]
    fn rejects_limits_above_baseline_caps() {
        let cfg = SyncConfig {
            claim_limit: 101,
            ..SyncConfig::default()
        };
        assert!(cfg.validate().is_err());
        let cfg = SyncConfig {
            projection_batch_size: 101,
            ..SyncConfig::default()
        };
        assert!(cfg.validate().is_err());
        let cfg = SyncConfig {
            bulk_max_bytes: FTS_SEARCH_SYNC_BULK_MAX_BYTES + 1,
            ..SyncConfig::default()
        };
        assert!(cfg.validate().is_err());
        let cfg = SyncConfig {
            max_concurrent_bulk_requests: 3,
            ..SyncConfig::default()
        };
        assert!(cfg.validate().is_err());
    }

    #[test]
    fn backoff_is_exponential_and_capped() {
        let cfg = OutboxConfig {
            lease_duration: Duration::from_secs(1),
            max_attempts: 10,
            backoff_base: Duration::from_secs(30),
            backoff_cap: Duration::from_secs(3600),
        };
        assert_eq!(cfg.backoff_for_attempts(0), 30.0);
        assert_eq!(cfg.backoff_for_attempts(1), 30.0);
        assert_eq!(cfg.backoff_for_attempts(5), 32.0);
        assert_eq!(cfg.backoff_for_attempts(12), 3600.0);
        assert_eq!(cfg.backoff_for_attempts(40), 3600.0);
    }
}
