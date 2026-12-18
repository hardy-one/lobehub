mod common;
mod fts_support;

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant};

use common::{start_worker, test_config, WorkerClient};
use fts_support::{MockElasticsearch, MockHandler, MockResponse, RecordedRequest, TestDatabase};
use lobe_proto::internal::v1 as pb;
use lobe_worker::{FtsConfig, OverloadPolicy, WorkerConfig};
use serde_json::json;
use tonic::{Code, Request, Status};

fn fts_config(database_url: &str, es_url: &str) -> FtsConfig {
    FtsConfig {
        database_url: Some(database_url.to_string()),
        elasticsearch_url: Some(es_url.to_string()),
        elasticsearch_api_key: None,
        index_namespace: Some("test".to_string()),
        allow_insecure_http: true,
    }
}

fn assert_safe(status: &Status) {
    let message = status.message();
    assert!(!message.is_empty());
    assert!(!message.contains('/'), "leaked path or URL: {message}");
    assert!(!message.contains("postgres://"), "leaked DSN: {message}");
    assert!(!message.contains("panicked"), "leaked panic: {message}");
}

fn delayed_not_found_handler(delay: Duration, delay_enabled: Arc<AtomicBool>) -> MockHandler {
    Arc::new(move |_request: &RecordedRequest| {
        let response = MockResponse::json(404, json!({ "error": "delay fixture" }));
        if delay_enabled.load(Ordering::SeqCst) {
            response.with_delay(delay)
        } else {
            response
        }
    })
}

async fn status(
    client: &mut WorkerClient,
    timeout_ms: Option<u64>,
) -> Result<pb::FtsSyncStatusResponse, Status> {
    client
        .fts_sync_status(Request::new(pb::FtsSyncStatusRequest {
            request_options: timeout_ms.map(|timeout_ms| pb::RequestOptions {
                timeout_ms: Some(timeout_ms),
            }),
        }))
        .await
        .map(|response| response.into_inner())
}

async fn reindex_status(
    client: &mut WorkerClient,
    timeout_ms: Option<u64>,
) -> Result<pb::FtsReindexStatusResponse, Status> {
    client
        .fts_reindex_status(Request::new(pb::FtsReindexStatusRequest {
            request_options: timeout_ms.map(|timeout_ms| pb::RequestOptions {
                timeout_ms: Some(timeout_ms),
            }),
        }))
        .await
        .map(|response| response.into_inner())
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn fts_has_independent_concurrency_limit_from_parse_pool() {
    let db = TestDatabase::create().await;
    sqlx::query("INSERT INTO fts_search_sync_capture_version (id, version) VALUES ('capture', 2)")
        .execute(&db.pool)
        .await
        .expect("install capture version marker");
    let delay_enabled = Arc::new(AtomicBool::new(true));
    let es = MockElasticsearch::start(delayed_not_found_handler(
        Duration::from_millis(500),
        Arc::clone(&delay_enabled),
    ))
    .await;

    let config = WorkerConfig {
        max_concurrency: 1,
        fts_max_concurrency: 1,
        overload_policy: OverloadPolicy::Reject,
        fts: fts_config(&db.dsn, &es.base_url),
        ..test_config()
    };
    let (server, client) = start_worker(config).await;

    // Warm the tokenizer so the non-FTS probe below stays inside the ES delay.
    client
        .clone()
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_string(),
            texts: vec!["warm".to_string()],
            request_options: None,
        }))
        .await
        .expect("warm-up CountTokens should succeed");

    let mut status_client = client.clone();
    let slow = tokio::spawn(async move { status(&mut status_client, None).await });
    wait_for_in_flight(&server, 1).await;
    es.wait_for_requests_matching("GET", "/_alias/", 1, Duration::from_secs(5))
        .await;

    // The parse/token pool is independent: a long FTS status call must not
    // occupy max_concurrency permits.
    let tokens = client
        .clone()
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_string(),
            texts: vec!["still serving".to_string()],
            request_options: None,
        }))
        .await
        .expect("non-FTS RPC should succeed while an FTS RPC holds its permit");
    assert_eq!(tokens.into_inner().items.len(), 1);
    assert_eq!(
        server.stats().in_flight,
        1,
        "the FTS request should still hold its permit while the non-FTS request completed"
    );

    let mut drain_client = client.clone();
    let rejected = drain_client
        .fts_sync_drain(Request::new(pb::FtsSyncDrainRequest {
            claim_limit: None,
            request_options: None,
        }))
        .await
        .expect_err("second FTS RPC should be rejected by the FTS concurrency limit");
    assert_eq!(rejected.code(), Code::ResourceExhausted);
    assert!(
        rejected.message().contains("FTS concurrency limit"),
        "unexpected message: {}",
        rejected.message()
    );
    assert_safe(&rejected);

    let slow_result = slow.await.expect("slow task should not panic");
    assert!(
        slow_result.is_ok(),
        "slow FTS status should still succeed: {slow_result:?}"
    );
    let stats = server.stats();
    assert!(stats.rejected_overload >= 1);
    assert_eq!(
        stats.max_in_flight_observed, 2,
        "max in-flight must be bounded by parse + FTS pools: {stats:?}"
    );
    assert_eq!(stats.in_flight, 0);

    server.shutdown().await.expect("shutdown should succeed");
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn fts_status_rpcs_enforce_timeouts_and_release_permits() {
    let db = TestDatabase::create().await;
    sqlx::query("INSERT INTO fts_search_sync_capture_version (id, version) VALUES ('capture', 2)")
        .execute(&db.pool)
        .await
        .expect("install capture version marker");
    let delay_enabled = Arc::new(AtomicBool::new(false));
    let es = MockElasticsearch::start(delayed_not_found_handler(
        Duration::from_millis(500),
        Arc::clone(&delay_enabled),
    ))
    .await;

    let config = WorkerConfig {
        fts: fts_config(&db.dsn, &es.base_url),
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;

    // Warm up the lazy PostgreSQL pool and Elasticsearch client.
    let warm = status(&mut client, None)
        .await
        .expect("warm-up status should succeed");
    assert!(!warm.ready);
    let warm_reindex = reindex_status(&mut client, None)
        .await
        .expect_err("404 Elasticsearch should fail reindex status");
    assert_eq!(warm_reindex.code(), Code::Unavailable);

    delay_enabled.store(true, Ordering::SeqCst);

    let started = Instant::now();
    let reindex_timeout = reindex_status(&mut client, Some(20))
        .await
        .expect_err("reindex status should time out");
    assert_eq!(reindex_timeout.code(), Code::DeadlineExceeded);
    assert_safe(&reindex_timeout);
    assert!(
        started.elapsed() < Duration::from_millis(400),
        "reindex status deadline should fire before the 500ms ES delay: {:?}",
        started.elapsed()
    );
    wait_for_drain(&server, Duration::from_secs(2)).await;

    let started = Instant::now();
    let status_timeout = status(&mut client, Some(20))
        .await
        .expect_err("sync status should time out");
    assert_eq!(status_timeout.code(), Code::DeadlineExceeded);
    assert_safe(&status_timeout);
    assert!(
        started.elapsed() < Duration::from_millis(400),
        "sync status deadline should fire before the 500ms ES delay: {:?}",
        started.elapsed()
    );
    wait_for_drain(&server, Duration::from_secs(2)).await;

    assert!(
        server.stats().timed_out >= 2,
        "both timeouts should be counted: {:?}",
        server.stats()
    );

    delay_enabled.store(false, Ordering::SeqCst);
    let recovered = status(&mut client, None)
        .await
        .expect("worker should serve status after timeouts");
    assert!(!recovered.ready);
    let recovered_reindex = reindex_status(&mut client, None)
        .await
        .expect_err("fast 404 should map to unavailable, not deadline exceeded");
    assert_eq!(recovered_reindex.code(), Code::Unavailable);

    server.shutdown().await.expect("shutdown should succeed");
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn fts_cancellation_stops_waiting_and_releases_the_permit() {
    let db = TestDatabase::create().await;
    sqlx::query("INSERT INTO fts_search_sync_capture_version (id, version) VALUES ('capture', 2)")
        .execute(&db.pool)
        .await
        .expect("install capture version marker");
    let delay_enabled = Arc::new(AtomicBool::new(false));
    let es = MockElasticsearch::start(delayed_not_found_handler(
        Duration::from_millis(5_000),
        Arc::clone(&delay_enabled),
    ))
    .await;

    let config = WorkerConfig {
        fts: fts_config(&db.dsn, &es.base_url),
        ..test_config()
    };
    let (server, client) = start_worker(config).await;
    let mut warm_client = client.clone();
    status(&mut warm_client, None)
        .await
        .expect("warm-up status should succeed");

    delay_enabled.store(true, Ordering::SeqCst);
    let before = es.requests_matching("GET", "/_alias/").await.len();
    let mut cancel_client = client.clone();
    let task = tokio::spawn(async move {
        cancel_client
            .fts_sync_status(Request::new(pb::FtsSyncStatusRequest {
                request_options: Some(pb::RequestOptions {
                    timeout_ms: Some(30_000),
                }),
            }))
            .await
    });
    wait_for_in_flight(&server, 1).await;
    es.wait_for_requests_matching("GET", "/_alias/", before + 1, Duration::from_secs(5))
        .await;

    task.abort();
    let joined = task.await;
    assert!(joined.is_err() && joined.unwrap_err().is_cancelled());
    let cancelled_at = Instant::now();
    wait_for_drain(&server, Duration::from_secs(2)).await;
    assert!(
        cancelled_at.elapsed() < Duration::from_secs(2),
        "cancelled request should stop waiting without the 5s ES delay"
    );

    delay_enabled.store(false, Ordering::SeqCst);
    let mut follow_up_client = client.clone();
    let follow_up = status(&mut follow_up_client, None)
        .await
        .expect("worker should stay healthy after cancellation");
    assert!(!follow_up.ready);

    server.shutdown().await.expect("shutdown should succeed");
    db.cleanup().await;
}

async fn wait_for_in_flight(server: &lobe_worker::RunningServer, expected: usize) {
    for _ in 0..500 {
        if server.stats().in_flight >= expected {
            return;
        }
        tokio::time::sleep(Duration::from_millis(2)).await;
    }
    panic!(
        "timed out waiting for in_flight >= {expected}, stats={:?}",
        server.stats()
    );
}

async fn wait_for_drain(server: &lobe_worker::RunningServer, timeout: Duration) {
    let deadline = Instant::now() + timeout;
    loop {
        if server.stats().in_flight == 0 {
            return;
        }
        assert!(
            Instant::now() < deadline,
            "timed out waiting for in_flight to drain, stats={:?}",
            server.stats()
        );
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
}
