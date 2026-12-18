mod common;

use std::collections::HashMap;
use std::sync::Arc;
use std::time::{Duration, Instant};

use common::{
    bulk_success_for, count_outbox, es_client, insert_outbox, outbox_row, sync_handler,
    MockElasticsearch, MockResponse, RecordedRequest, TestDatabase,
};
use lobe_fts_sync::runner::shutdown_channel;
use lobe_fts_sync::{
    Entity, Outbox, OutboxConfig, PgProjectionSource, SyncConfig, SyncRunner, SyncService,
};
use serde_json::json;

fn test_outbox_config() -> OutboxConfig {
    OutboxConfig {
        lease_duration: Duration::from_secs(60),
        max_attempts: 10,
        backoff_base: Duration::ZERO,
        backoff_cap: Duration::ZERO,
    }
}

fn test_config() -> SyncConfig {
    SyncConfig {
        outbox: test_outbox_config(),
        ..SyncConfig::default()
    }
}

fn make_service(db: &TestDatabase, es: &MockElasticsearch, config: SyncConfig) -> Arc<SyncService> {
    let outbox = Outbox::new(db.pool.clone(), config.outbox.clone()).unwrap();
    let projection = Arc::new(PgProjectionSource::new(db.pool.clone()));
    let client = es_client(&es.base_url, "test");
    Arc::new(SyncService::new(config, outbox, projection, client).unwrap())
}

async fn seed_agent(db: &TestDatabase, id: &str, title: &str) {
    sqlx::query("INSERT INTO agents (id, user_id, title) VALUES ($1, 'user-1', $2)")
        .bind(id)
        .bind(title)
        .execute(&db.pool)
        .await
        .unwrap();
}

fn agent_targets() -> HashMap<String, Vec<String>> {
    let mut targets = HashMap::new();
    targets.insert(
        "test-agents".to_string(),
        vec!["test-agents-v1".to_string()],
    );
    targets
}

fn agent_index_entities() -> HashMap<String, Entity> {
    let mut entities = HashMap::new();
    entities.insert("test-agents-v1".to_string(), Entity::Agents);
    entities
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_request_error_marks_works_transient_and_next_drain_recovers() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-1", "Alpha").await;
    insert_outbox(&db.pool, "agents", "agent-1", 10).await;
    let es = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|_| MockResponse::json(503, json!({ "error": { "type": "unavailable" } }))),
    ))
    .await;
    let service = make_service(&db, &es, test_config());
    let result = service.drain_once(100).await.unwrap();
    assert_eq!(result.claimed, 1);
    assert_eq!(result.failed, 1);
    assert_eq!(result.dead, 0);
    assert_eq!(result.acknowledged, 0);
    assert_eq!(result.released, 0);
    assert_eq!(
        result.bulk_request_samples[0].result,
        lobe_fts_sync::BulkRequestResult::RequestError
    );
    let row = outbox_row(&db.pool, "agents", "agent-1").await;
    assert_eq!(row.attempts, 1);
    assert!(!row.locked);
    assert!(!row.dead);
    assert!(row.last_error.contains("bulk request failed (503)"));

    let es_ok = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|request| bulk_success_for(&request.body)),
    ))
    .await;
    let service_ok = make_service(&db, &es_ok, test_config());
    let recovered = service_ok.drain_once(100).await.unwrap();
    assert_eq!(recovered.acknowledged, 1);
    assert_eq!(recovered.failed, 0);
    assert_eq!(count_outbox(&db.pool).await, 0);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_response_item_count_mismatch_marks_works_transient() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-1", "Alpha").await;
    insert_outbox(&db.pool, "agents", "agent-1", 10).await;
    let es = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|_| MockResponse::json(200, json!({ "errors": false, "items": [] }))),
    ))
    .await;
    let service = make_service(&db, &es, test_config());
    let result = service.drain_once(100).await.unwrap();
    assert_eq!(result.failed, 1);
    assert_eq!(result.dead, 0);
    assert_eq!(result.acknowledged, 0);
    assert_eq!(
        result.bulk_request_samples[0].result,
        lobe_fts_sync::BulkRequestResult::ResponseError
    );
    let row = outbox_row(&db.pool, "agents", "agent-1").await;
    assert_eq!(row.attempts, 1);
    assert!(!row.locked);
    assert!(row
        .last_error
        .contains("Elasticsearch bulk returned 0 items for 1 operations"));
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_oversized_document_dead_letters_without_bulk_call() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-huge", "Oversized").await;
    insert_outbox(&db.pool, "agents", "agent-huge", 10).await;
    let config = SyncConfig {
        bulk_max_bytes: 200,
        ..test_config()
    };
    let es = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|request| bulk_success_for(&request.body)),
    ))
    .await;
    let service = make_service(&db, &es, config);
    let result = service.drain_once(100).await.unwrap();
    assert_eq!(result.claimed, 1);
    assert_eq!(result.failed, 1);
    assert_eq!(result.dead, 1);
    assert_eq!(result.acknowledged, 0);
    assert_eq!(result.bulk_requests, 0);
    assert!(es.requests_matching("POST", "/_bulk").await.is_empty());
    let row = outbox_row(&db.pool, "agents", "agent-huge").await;
    assert!(row.dead);
    assert!(row.last_error.contains("exceeds the 200-byte bulk limit"));
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_soft_request_budget_releases_unsettled_work_for_next_drain() {
    let db = TestDatabase::create().await;
    let title = "z".repeat(200);
    for index in 0..5 {
        seed_agent(&db, &format!("agent-{index}"), &title).await;
        insert_outbox(&db.pool, "agents", &format!("agent-{index}"), 10).await;
    }
    let config = SyncConfig {
        bulk_max_bytes: 700,
        max_bulk_requests_per_drain: 2,
        ..test_config()
    };
    let es = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|request| bulk_success_for(&request.body)),
    ))
    .await;
    let service = make_service(&db, &es, config);

    let first = service.drain_once(100).await.unwrap();
    assert_eq!(first.claimed, 5);
    assert_eq!(first.bulk_requests, 2);
    assert_eq!(first.acknowledged, 2);
    assert_eq!(first.released, 3);
    assert!(first.has_more);

    let second = service.drain_once(100).await.unwrap();
    assert_eq!(second.claimed, 3);
    assert_eq!(second.bulk_requests, 2);
    assert_eq!(second.acknowledged, 2);
    assert_eq!(second.released, 1);
    assert!(second.has_more);

    let third = service.drain_once(100).await.unwrap();
    assert_eq!(third.claimed, 1);
    assert_eq!(third.bulk_requests, 1);
    assert_eq!(third.acknowledged, 1);
    assert_eq!(third.released, 0);
    assert!(!third.has_more);
    assert_eq!(count_outbox(&db.pool).await, 0);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_runner_grows_then_shrinks_adaptive_batch() {
    let db = TestDatabase::create().await;
    for index in 0..100 {
        seed_agent(&db, &format!("agent-{index:03}"), "Adaptive").await;
        insert_outbox(&db.pool, "agents", &format!("agent-{index:03}"), 10).await;
    }
    let config = SyncConfig {
        initial_batch_size: 25,
        claim_limit: 100,
        ..test_config()
    };
    let es = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|request| bulk_success_for(&request.body)),
    ))
    .await;
    let service = make_service(&db, &es, config);
    let runner = SyncRunner::new(service);
    let (shutdown_tx, shutdown_rx) = shutdown_channel();
    let mut observed = Vec::new();
    let summary = runner
        .run_with_observer(shutdown_rx, Some(3), |drain| {
            observed.push((drain.claimed, drain.has_more));
        })
        .await
        .unwrap();
    assert_eq!(observed, vec![(25, true), (50, true), (25, false)]);
    assert_eq!(summary.steps, 3);
    assert_eq!(summary.claimed, 100);
    assert_eq!(summary.acknowledged, 100);
    assert_eq!(summary.failed, 0);
    assert!(!summary.has_more);
    assert_eq!(count_outbox(&db.pool).await, 0);
    drop(shutdown_tx);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_runner_applies_backpressure_between_failed_drains() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-1", "Backoff").await;
    insert_outbox(&db.pool, "agents", "agent-1", 10).await;
    let config = SyncConfig {
        retry_backoff_base: Duration::from_millis(80),
        retry_backoff_cap: Duration::from_millis(160),
        ..test_config()
    };
    let es = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|_| MockResponse::json(503, json!({ "error": { "type": "unavailable" } }))),
    ))
    .await;
    let service = make_service(&db, &es, config);
    let runner = SyncRunner::new(service);
    let (_shutdown_tx, shutdown_rx) = shutdown_channel();
    let started = Instant::now();
    let summary = runner.run(shutdown_rx, Some(2)).await.unwrap();
    let elapsed = started.elapsed();
    assert_eq!(summary.steps, 2);
    assert_eq!(summary.failed, 2);
    assert_eq!(summary.dead, 0);
    assert!(
        elapsed >= Duration::from_millis(70),
        "runner must sleep for retry backoff, elapsed {elapsed:?}"
    );
    let row = outbox_row(&db.pool, "agents", "agent-1").await;
    assert_eq!(row.attempts, 2);
    assert!(!row.locked);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_runner_graceful_shutdown_finishes_inflight_drain_and_stops_claiming() {
    let db = TestDatabase::create().await;
    for index in 0..30 {
        seed_agent(&db, &format!("agent-{index:02}"), "Shutdown").await;
        insert_outbox(&db.pool, "agents", &format!("agent-{index:02}"), 10).await;
    }
    let config = SyncConfig {
        initial_batch_size: 25,
        claim_limit: 100,
        ..test_config()
    };
    let es = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|request| bulk_success_for(&request.body).with_delay(Duration::from_millis(300))),
    ))
    .await;
    let service = make_service(&db, &es, config);
    let runner = SyncRunner::new(service);
    let (shutdown_tx, shutdown_rx) = shutdown_channel();
    let handle = tokio::spawn(async move { runner.run(shutdown_rx, None).await });

    es.wait_for_requests_matching("POST", "/_bulk", 1, Duration::from_secs(5))
        .await;
    shutdown_tx.send(true).unwrap();
    let summary = handle.await.unwrap().unwrap();
    assert_eq!(summary.steps, 1);
    assert_eq!(summary.claimed, 25);
    assert_eq!(summary.acknowledged, 25);
    assert_eq!(summary.released, 0);
    assert_eq!(count_outbox(&db.pool).await, 5);
    assert_eq!(es.requests_matching("POST", "/_bulk").await.len(), 1);
    let locked: i64 = sqlx::query_scalar(
        "SELECT count(*)::bigint FROM fts_search_sync_outbox WHERE locked_until IS NOT NULL",
    )
    .fetch_one(&db.pool)
    .await
    .unwrap();
    assert_eq!(locked, 0, "unprocessed rows must remain unlocked");
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_unsupported_entity_and_alias_errors_are_classified() {
    let db = TestDatabase::create().await;
    let es = MockElasticsearch::start(sync_handler(
        HashMap::new(),
        HashMap::new(),
        Arc::new(|request| bulk_success_for(&request.body)),
    ))
    .await;
    let service = make_service(&db, &es, test_config());

    insert_outbox(&db.pool, "unknownEntity", "doc-1", 10).await;
    let unsupported = service.drain_once(100).await.unwrap();
    assert_eq!(unsupported.claimed, 1);
    assert_eq!(unsupported.failed, 1);
    assert_eq!(unsupported.dead, 1);
    assert_eq!(unsupported.bulk_requests, 0);
    assert!(
        es.requests().await.is_empty(),
        "unsupported entities must fail before contacting Elasticsearch"
    );
    let dead = outbox_row(&db.pool, "unknownEntity", "doc-1").await;
    assert!(dead.dead);
    assert_eq!(
        dead.last_error,
        "Unsupported full-text search sync entity: unknownEntity"
    );

    insert_outbox(&db.pool, "agents", "agent-missing", 10).await;
    let alias_error = service.drain_once(100).await.unwrap();
    assert_eq!(alias_error.claimed, 1);
    assert_eq!(alias_error.failed, 1);
    assert_eq!(alias_error.dead, 0);
    assert_eq!(alias_error.acknowledged, 0);
    let retry = outbox_row(&db.pool, "agents", "agent-missing").await;
    assert_eq!(retry.attempts, 1);
    assert!(!retry.dead);
    assert!(!retry.locked);
    assert!(
        retry.last_error.contains("alias check failed (404)"),
        "{}",
        retry.last_error
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_database_disconnect_surfaces_error() {
    let db = TestDatabase::create().await;
    let es = MockElasticsearch::start(sync_handler(
        agent_targets(),
        agent_index_entities(),
        Arc::new(|request| bulk_success_for(&request.body)),
    ))
    .await;
    let service = make_service(&db, &es, test_config());
    db.pool.close().await;
    let error = service.drain_once(100).await.unwrap_err();
    assert!(matches!(error, lobe_fts_sync::FtsSyncError::Database(_)));
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_rebuild_generation_without_meta_fails_transiently() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-1", "Missing metadata").await;
    insert_outbox(&db.pool, "agents", "agent-1", 10).await;
    let rebuild = "test-agents-v1-r01234567-89ab-4def-8abc-0123456789ab";
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        if request.method == "GET" && path == "/_alias/test-agents" {
            return MockResponse::json(
                200,
                json!({
                    rebuild: {
                        "aliases": { "test-agents": { "is_write_index": true } }
                    }
                }),
            );
        }
        if request.method == "GET" && request.path.contains("/_alias?") {
            return MockResponse::json(
                200,
                json!({ rebuild: { "aliases": { "test-agents": {} } } }),
            );
        }
        if request.method == "GET" && path.ends_with("/_mapping") {
            return MockResponse::json(
                200,
                json!({
                    rebuild: {
                        "mappings": {
                            "dynamic": "strict",
                            "properties": lobe_fts_sync::mappings::mapping_properties(Entity::Agents),
                        }
                    }
                }),
            );
        }
        panic!("unexpected mock request {} {}", request.method, request.path);
    }))
    .await;
    let service = make_service(&db, &es, test_config());
    let result = service.drain_once(100).await.unwrap();
    assert_eq!(result.failed, 1);
    assert_eq!(result.dead, 0);
    assert_eq!(result.acknowledged, 0);
    assert_eq!(result.bulk_requests, 0);
    assert!(es.requests_matching("POST", "/_bulk").await.is_empty());
    let row = outbox_row(&db.pool, "agents", "agent-1").await;
    assert_eq!(row.attempts, 1);
    assert!(!row.locked);
    assert!(
        row.last_error.contains("incompatible reindex metadata"),
        "{}",
        row.last_error
    );
    db.cleanup().await;
}
