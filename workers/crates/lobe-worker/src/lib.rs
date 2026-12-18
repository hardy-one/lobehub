//! Native `lobe-worker` Tonic gRPC service.
//!
//! The worker exposes `lobehub.internal.v1.WorkerService` (see
//! `proto/lobehub/internal/v1/worker.proto`) over a real Tonic server. All
//! RPCs share one set of guardrails: a process-wide concurrency semaphore, a
//! per-RPC timeout, and admission/memory limits enforced before handing work
//! to blocking threads or FFmpeg subprocesses.
//!
//! Memory limits are admission-level controls (input byte caps, token batch and
//! text caps, image dimension/pixel caps before decode, parse `max_bytes` and
//! zip inflated budgets, FFmpeg frame/output caps). They are not an OS-level
//! RSS cgroup limit: transient allocations inside parsers, image codecs, or
//! FFmpeg remain bounded by these inputs and by the process cgroup configured
//! by the operator. Completed-but-timed-out `spawn_blocking` work cannot be
//! preempted by Rust and keeps its concurrency permit until the thread exits;
//! FFmpeg children are killed and reaped on timeout/cancellation.

mod collab;
pub mod config;
mod convert;
mod fts;
pub mod server;
pub mod service;

pub use config::{parse_config, CliOutcome, FtsConfig, OverloadPolicy, WorkerConfig};
pub use server::RunningServer;
pub use service::{WorkerServiceImpl, WorkerStats};
