use std::sync::Arc;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use tokio::sync::watch;

use crate::config::SyncConfig;
use crate::error::Result;
use crate::sync::{DrainResult, SyncService};

/// Adaptive claim-limit controller.
///
/// Strategy: start small, double the claim limit on full healthy batches (up to `claim_limit`,
/// ≤100), and halve it on partial batches, failures, or dead-letter events (down to 1). An empty
/// claim leaves the limit unchanged. Combined with the runner's idle and retry sleeps, this gives
/// bounded memory (≤100 works, ≤50 MiB per bulk request, ≤2 concurrent bulk requests) and
/// backpressure without hard-coding a single batch size.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AdaptiveBatch {
    limit: usize,
    min: usize,
    max: usize,
}

impl AdaptiveBatch {
    pub fn new(initial: usize, max: usize) -> Self {
        let max = max.max(1);
        let initial = initial.clamp(1, max);
        Self {
            limit: initial,
            min: 1,
            max,
        }
    }

    pub fn limit(&self) -> usize {
        self.limit
    }

    pub fn max(&self) -> usize {
        self.max
    }

    /// Updates the next claim limit from the drain outcome and returns the new limit.
    pub fn record(&mut self, result: &DrainResult) -> usize {
        if result.claimed == 0 {
            return self.limit;
        }
        let pressured = result.failed > 0 || result.dead > 0 || result.claimed < self.limit;
        if pressured {
            self.limit = (self.limit / 2).max(self.min);
        } else if result.claimed >= self.limit {
            self.limit = self.limit.saturating_mul(2).min(self.max);
        }
        self.limit
    }
}

/// Cumulative stats for one runner invocation.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct RunSummary {
    pub acknowledged: usize,
    pub bulk_bytes: usize,
    pub bulk_items: usize,
    pub bulk_requests: usize,
    pub claimed: usize,
    pub dead: usize,
    pub failed: usize,
    pub has_more: bool,
    pub message_tombstone_items: usize,
    pub released: usize,
    pub steps: usize,
}

impl RunSummary {
    fn absorb(&mut self, drain: &DrainResult) {
        self.acknowledged += drain.acknowledged;
        self.bulk_bytes += drain.bulk_bytes;
        self.bulk_items += drain.bulk_items;
        self.bulk_requests += drain.bulk_requests;
        self.claimed += drain.claimed;
        self.dead += drain.dead;
        self.failed += drain.failed;
        self.has_more = drain.has_more;
        self.message_tombstone_items += drain.message_tombstone_items();
        self.released += drain.released;
        self.steps += 1;
    }
}

/// Drives bounded drains with adaptive batching, backpressure, and graceful shutdown.
pub struct SyncRunner {
    service: Arc<SyncService>,
}

impl SyncRunner {
    pub fn new(service: Arc<SyncService>) -> Self {
        Self { service }
    }

    pub fn service(&self) -> &Arc<SyncService> {
        &self.service
    }

    /// Runs until `shutdown` is set, `max_steps` is reached, or a fatal error occurs.
    ///
    /// A shutdown request stops the loop between drains, never mid-drain: any claimed work in the
    /// active drain is acknowledged, failed, or released before the loop exits.
    pub async fn run(
        &self,
        shutdown: watch::Receiver<bool>,
        max_steps: Option<usize>,
    ) -> Result<RunSummary> {
        self.run_with_observer(shutdown, max_steps, |_| {}).await
    }

    pub async fn run_with_observer<F>(
        &self,
        mut shutdown: watch::Receiver<bool>,
        max_steps: Option<usize>,
        mut on_step: F,
    ) -> Result<RunSummary>
    where
        F: FnMut(&DrainResult),
    {
        let config = self.service.config().clone();
        let mut batch = AdaptiveBatch::new(config.initial_batch_size, config.claim_limit);
        let mut summary = RunSummary::default();
        let mut failure_streak: u32 = 0;
        let bounded = max_steps.is_some();

        loop {
            if *shutdown.borrow() {
                break;
            }
            if max_steps.is_some_and(|max| summary.steps >= max) {
                break;
            }

            let drain = self.service.drain_once(batch.limit()).await?;
            let had_failures = drain.failed > 0 || drain.dead > 0;
            batch.record(&drain);
            summary.absorb(&drain);
            on_step(&drain);

            if max_steps.is_some_and(|max| summary.steps >= max) {
                break;
            }

            if had_failures {
                failure_streak = failure_streak.saturating_add(1);
                let delay = retry_backoff_delay(&config, failure_streak);
                wait_or_shutdown(&mut shutdown, delay).await;
                continue;
            }
            failure_streak = 0;
            if drain.claimed == 0 || !drain.has_more {
                if bounded {
                    break;
                }
                wait_or_shutdown(&mut shutdown, config.idle_poll_interval).await;
            }
        }
        Ok(summary)
    }
}

fn retry_backoff_delay(config: &SyncConfig, streak: u32) -> Duration {
    if config.retry_backoff_base.is_zero() || config.retry_backoff_cap.is_zero() {
        return Duration::ZERO;
    }
    let shift = streak.saturating_sub(1).min(31);
    let factor = 1u32 << shift;
    config
        .retry_backoff_base
        .saturating_mul(factor)
        .min(config.retry_backoff_cap)
}

async fn wait_or_shutdown(shutdown: &mut watch::Receiver<bool>, delay: Duration) {
    if delay.is_zero() || *shutdown.borrow() {
        return;
    }
    let _ = tokio::time::timeout(delay, shutdown.changed()).await;
}

/// Creates a shutdown channel for CLI signal handling and tests.
pub fn shutdown_channel() -> (watch::Sender<bool>, watch::Receiver<bool>) {
    watch::channel(false)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn drain(claimed: usize, failed: usize, dead: usize) -> DrainResult {
        DrainResult {
            claimed,
            failed,
            dead,
            ..DrainResult::default()
        }
    }

    #[test]
    fn adaptive_batch_grows_on_healthy_full_drains_and_shrinks_under_pressure() {
        let mut batch = AdaptiveBatch::new(25, 100);
        assert_eq!(batch.limit(), 25);
        assert_eq!(batch.record(&drain(25, 0, 0)), 50);
        assert_eq!(batch.record(&drain(50, 0, 0)), 100);
        assert_eq!(batch.record(&drain(100, 0, 0)), 100);
        // Partial batch shrinks by half.
        assert_eq!(batch.record(&drain(30, 0, 0)), 50);
        // Failures shrink immediately.
        assert_eq!(batch.record(&drain(50, 1, 0)), 25);
        // Dead letters shrink too.
        assert_eq!(batch.record(&drain(25, 1, 1)), 12);
        // Empty claims preserve the limit.
        assert_eq!(batch.record(&drain(0, 0, 0)), 12);
        // Floor at 1.
        for _ in 0..10 {
            batch.record(&drain(1, 1, 0));
        }
        assert_eq!(batch.limit(), 1);
    }

    #[test]
    fn adaptive_batch_respects_initial_and_maximum_bounds() {
        let batch = AdaptiveBatch::new(0, 0);
        assert_eq!(batch.limit(), 1);
        assert_eq!(batch.max(), 1);
        let batch = AdaptiveBatch::new(500, 100);
        assert_eq!(batch.limit(), 100);
    }

    #[test]
    fn retry_backoff_is_exponential_and_capped() {
        let mut config = SyncConfig {
            retry_backoff_base: Duration::from_millis(100),
            retry_backoff_cap: Duration::from_millis(350),
            ..SyncConfig::default()
        };
        assert_eq!(retry_backoff_delay(&config, 1), Duration::from_millis(100));
        assert_eq!(retry_backoff_delay(&config, 2), Duration::from_millis(200));
        assert_eq!(retry_backoff_delay(&config, 3), Duration::from_millis(350));
        assert_eq!(retry_backoff_delay(&config, 40), Duration::from_millis(350));
        config.retry_backoff_base = Duration::ZERO;
        config.retry_backoff_cap = Duration::ZERO;
        assert_eq!(retry_backoff_delay(&config, 1), Duration::ZERO);
    }
}
