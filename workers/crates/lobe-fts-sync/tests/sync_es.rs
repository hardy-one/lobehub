mod common;

use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant};

use common::{
    bulk_success_for, count_outbox, es_client, insert_outbox, outbox_row, parse_bulk_actions,
    sync_handler, MockElasticsearch, MockResponse, RecordedRequest, TestDatabase,
};
use lobe_fts_sync::mappings::{mapping_properties, schema_fingerprint};
use lobe_fts_sync::{
    ElasticsearchClient, ElasticsearchConfig, Entity, Outbox, OutboxConfig, PgProjectionSource,
    SyncConfig, SyncService,
};
use serde_json::{json, Map, Value};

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

fn targets(alias: &str, indexes: &[&str]) -> HashMap<String, Vec<String>> {
    let mut map = HashMap::new();
    map.insert(
        alias.to_string(),
        indexes.iter().map(|index| (*index).to_string()).collect(),
    );
    map
}

fn index_entities(entries: &[(&str, Entity)]) -> HashMap<String, Entity> {
    entries
        .iter()
        .map(|(index, entity)| ((*index).to_string(), *entity))
        .collect()
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_drain_acks_healthy_bulk_with_external_version_and_all_generations() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-1", "Alpha").await;
    let revision = insert_outbox(&db.pool, "agents", "agent-1", 10).await;

    let rebuild = "test-agents-v1-r01234567-89ab-4def-8abc-0123456789ab";
    let es = MockElasticsearch::start(sync_handler(
        targets("test-agents", &["test-agents-v1", rebuild]),
        index_entities(&[
            ("test-agents-v1", Entity::Agents),
            (rebuild, Entity::Agents),
        ]),
        Arc::new(|request| {
            let actions = parse_bulk_actions(&request.body);
            let items: Vec<Value> = actions
                .iter()
                .enumerate()
                .map(|(position, _)| {
                    // 409 on the second generation is an accepted external-version conflict.
                    let status = if position == 0 { 200 } else { 409 };
                    json!({ "index": { "status": status } })
                })
                .collect();
            MockResponse::json(200, json!({ "errors": false, "items": items }))
        }),
    ))
    .await;

    let service = make_service(&db, &es, test_config());
    let result = service.drain_once(100).await.unwrap();
    assert_eq!(result.claimed, 1);
    assert_eq!(result.acknowledged, 1);
    assert_eq!(result.failed, 0);
    assert_eq!(result.dead, 0);
    assert_eq!(result.released, 0);
    assert_eq!(result.bulk_requests, 1);
    assert_eq!(result.bulk_items, 2);
    assert!(result.bulk_bytes > 0);
    assert_eq!(result.bulk_request_samples.len(), 1);
    assert_eq!(result.bulk_request_samples[0].entities["agents"].items, 2);
    assert_eq!(count_outbox(&db.pool).await, 0);
    assert!(!service.has_dead_letters().await.unwrap());

    let bulk_requests = es.requests_matching("POST", "/_bulk").await;
    assert_eq!(bulk_requests.len(), 1);
    let actions = parse_bulk_actions(&bulk_requests[0].body);
    assert_eq!(actions.len(), 2);
    let mut seen_indexes = Vec::new();
    for (metadata, document) in &actions {
        let index = &metadata["index"];
        assert_eq!(index["_id"], "agent-1");
        assert_eq!(index["version"], revision);
        assert_eq!(index["version_type"], "external");
        assert_eq!(document["title"], "Alpha");
        assert_eq!(document["user_id"], "user-1");
        assert!(document["created_at"].is_string());
        assert!(document.get("metadata").is_none());
        seen_indexes.push(index["_index"].as_str().unwrap().to_string());
    }
    seen_indexes.sort();
    let mut expected = vec!["test-agents-v1".to_string(), rebuild.to_string()];
    expected.sort();
    assert_eq!(seen_indexes, expected);
    println!(
        "[lobe-fts-sync test] captured bulk metadata={} document={} targets={seen_indexes:?}",
        actions[0].0, actions[0].1
    );
    assert!(
        es.requests_matching("GET", "/_alias/test-agents")
            .await
            .len()
            == 1
    );
    assert!(!es
        .requests_matching("GET", "expand_wildcards=open")
        .await
        .is_empty());
    assert!(!es.requests_matching("GET", "/_mapping").await.is_empty());
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_partial_failure_acks_success_and_retries_failed_work_on_new_revision() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-a", "Alpha").await;
    seed_agent(&db, "agent-b", "Beta").await;
    let revision_a = insert_outbox(&db.pool, "agents", "agent-a", 10).await;
    let revision_b = insert_outbox(&db.pool, "agents", "agent-b", 10).await;

    let fail_b = Arc::new(AtomicBool::new(true));
    let fail_b_for_handler = Arc::clone(&fail_b);
    let es = MockElasticsearch::start(sync_handler(
        targets("test-agents", &["test-agents-v1"]),
        index_entities(&[("test-agents-v1", Entity::Agents)]),
        Arc::new(move |request| {
            let actions = parse_bulk_actions(&request.body);
            assert!(!actions.is_empty());
            let items: Vec<Value> = actions
                .iter()
                .map(|(metadata, _)| {
                    let document_id = metadata["index"]["_id"].as_str().unwrap();
                    if document_id == "agent-b" && fail_b_for_handler.load(Ordering::SeqCst) {
                        json!({
                            "index": {
                                "status": 503,
                                "error": { "type": "unavailable", "reason": "temporarily unavailable" }
                            }
                        })
                    } else {
                        json!({ "index": { "status": 200 } })
                    }
                })
                .collect();
            MockResponse::json(200, json!({ "errors": true, "items": items }))
        }),
    ))
    .await;

    let service = make_service(&db, &es, test_config());
    let first = service.drain_once(100).await.unwrap();
    assert_eq!(first.claimed, 2);
    assert_eq!(first.acknowledged, 1);
    assert_eq!(first.failed, 1);
    assert_eq!(first.dead, 0);
    assert_eq!(first.released, 0);
    assert_eq!(
        first.bulk_request_samples[0].result,
        lobe_fts_sync::BulkRequestResult::Mixed
    );
    assert_eq!(
        first.bulk_request_samples[0].entities["agents"].result,
        lobe_fts_sync::BulkRequestResult::Mixed
    );
    assert_eq!(count_outbox(&db.pool).await, 1);
    let failed_row = outbox_row(&db.pool, "agents", "agent-b").await;
    assert_eq!(failed_row.attempts, 1);
    assert!(!failed_row.locked);
    assert!(!failed_row.dead);
    assert_eq!(
        failed_row.last_error,
        "Elasticsearch bulk item failed (503, type=unavailable)"
    );
    assert!(failed_row.revision >= revision_b);

    // A newer captured change allocates a newer revision that overrides the failed attempt.
    let outbox = Outbox::new(db.pool.clone(), test_outbox_config()).unwrap();
    outbox
        .enqueue(&[lobe_fts_sync::NewItem {
            entity: "agents".to_string(),
            document_id: "agent-b".to_string(),
            priority: 10,
        }])
        .await
        .unwrap();
    let new_revision_b = outbox_row(&db.pool, "agents", "agent-b").await.revision;
    assert!(new_revision_b > revision_b);
    assert!(revision_a < revision_b);

    fail_b.store(false, Ordering::SeqCst);
    let second = service.drain_once(100).await.unwrap();
    assert_eq!(second.claimed, 1);
    assert_eq!(second.acknowledged, 1);
    assert_eq!(second.failed, 0);
    assert_eq!(
        second.bulk_request_samples[0].result,
        lobe_fts_sync::BulkRequestResult::Success
    );
    assert_eq!(count_outbox(&db.pool).await, 0);

    let captured = es.requests_matching("POST", "/_bulk").await;
    assert_eq!(captured.len(), 2);
    let actions = parse_bulk_actions(&captured[1].body);
    assert_eq!(actions.len(), 1);
    assert_eq!(actions[0].0["index"]["_id"], "agent-b");
    assert_eq!(actions[0].0["index"]["version"], new_revision_b);
    assert_eq!(actions[0].0["index"]["version_type"], "external");
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_permanent_failure_dead_letters_with_bounded_error_type() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-poison", "Poison").await;
    insert_outbox(&db.pool, "agents", "agent-poison", 10).await;
    let es = MockElasticsearch::start(sync_handler(
        targets("test-agents", &["test-agents-v1"]),
        index_entities(&[("test-agents-v1", Entity::Agents)]),
        Arc::new(|_| {
            MockResponse::json(
                200,
                json!({
                    "errors": true,
                    "items": [{
                        "index": {
                            "status": 400,
                            "error": {
                                "type": "mapper_parsing_exception",
                                "reason": "document source secret must never be persisted"
                            }
                        }
                    }]
                }),
            )
        }),
    ))
    .await;
    let service = make_service(&db, &es, test_config());
    let result = service.drain_once(100).await.unwrap();
    assert_eq!(result.claimed, 1);
    assert_eq!(result.failed, 1);
    assert_eq!(result.dead, 1);
    assert_eq!(result.acknowledged, 0);
    assert_eq!(result.released, 0);
    assert_eq!(
        result.bulk_request_samples[0].result,
        lobe_fts_sync::BulkRequestResult::ItemError
    );
    assert!(count_outbox(&db.pool).await == 1);
    let row = outbox_row(&db.pool, "agents", "agent-poison").await;
    assert!(row.dead);
    assert_eq!(row.attempts, 1);
    assert!(!row.locked);
    assert_eq!(
        row.last_error,
        "Elasticsearch bulk item failed (400, type=mapper_parsing_exception)"
    );
    assert!(service.has_dead_letters().await.unwrap());
    let dead_letters = service.outbox().dead_letters(10).await.unwrap();
    assert_eq!(dead_letters.len(), 1);
    assert_eq!(dead_letters[0].document_id, "agent-poison");
    assert!(!dead_letters[0].last_error.contains("secret"));
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_tolerates_retired_generations_when_another_generation_accepts() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "agent-1", "Retired mix").await;
    insert_outbox(&db.pool, "agents", "agent-1", 10).await;
    let all_retired = Arc::new(AtomicBool::new(false));
    let all_retired_handler = Arc::clone(&all_retired);
    let es = MockElasticsearch::start(sync_handler(
        targets(
            "test-agents",
            &["test-agents-v1", "test-agents-v2", "test-agents-v3"],
        ),
        index_entities(&[
            ("test-agents-v1", Entity::Agents),
            ("test-agents-v2", Entity::Agents),
            ("test-agents-v3", Entity::Agents),
        ]),
        Arc::new(move |request| {
            let actions = parse_bulk_actions(&request.body);
            let items: Vec<Value> = actions
                .iter()
                .enumerate()
                .map(|(position, _)| {
                    if all_retired_handler.load(Ordering::SeqCst) {
                        return json!({
                            "index": {
                                "status": 404,
                                "error": { "type": "index_not_found_exception" }
                            }
                        });
                    }
                    match position {
                        0 => json!({ "index": { "status": 200 } }),
                        1 => json!({
                            "index": {
                                "status": 404,
                                "error": { "type": "index_not_found_exception" }
                            }
                        }),
                        _ => json!({
                            "index": {
                                "status": 400,
                                "error": { "type": "index_closed_exception" }
                            }
                        }),
                    }
                })
                .collect();
            MockResponse::json(200, json!({ "errors": true, "items": items }))
        }),
    ))
    .await;
    let service = make_service(&db, &es, test_config());

    let first = service.drain_once(100).await.unwrap();
    assert_eq!(
        first.acknowledged, 1,
        "retired generations are ignored when another accepts"
    );
    assert_eq!(first.failed, 0);
    assert_eq!(first.dead, 0);
    assert_eq!(first.bulk_items, 3);
    assert_eq!(count_outbox(&db.pool).await, 0);

    seed_agent(&db, "agent-2", "All retired").await;
    insert_outbox(&db.pool, "agents", "agent-2", 10).await;
    all_retired.store(true, Ordering::SeqCst);
    let second = service.drain_once(100).await.unwrap();
    assert_eq!(second.acknowledged, 0);
    assert_eq!(second.failed, 1);
    assert_eq!(second.dead, 1, "losing every generation must fail closed");
    let row = outbox_row(&db.pool, "agents", "agent-2").await;
    assert!(row.dead);
    assert_eq!(
        row.last_error,
        "Elasticsearch bulk item failed (404, type=index_not_found_exception)"
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_splits_bulk_requests_by_byte_budget() {
    let db = TestDatabase::create().await;
    let title = "x".repeat(200);
    for index in 0..4 {
        seed_agent(&db, &format!("agent-{index}"), &title).await;
        insert_outbox(&db.pool, "agents", &format!("agent-{index}"), 10).await;
    }
    let max_bytes = 700usize;
    let config = SyncConfig {
        bulk_max_bytes: max_bytes,
        max_bulk_requests_per_drain: 10,
        ..test_config()
    };
    let es = MockElasticsearch::start(sync_handler(
        targets("test-agents", &["test-agents-v1"]),
        index_entities(&[("test-agents-v1", Entity::Agents)]),
        Arc::new(|request| bulk_success_for(&request.body)),
    ))
    .await;
    let service = make_service(&db, &es, config.clone());
    let result = service.drain_once(100).await.unwrap();
    assert_eq!(result.claimed, 4);
    assert_eq!(result.acknowledged, 4);
    assert_eq!(result.released, 0);
    assert_eq!(result.bulk_items, 4);
    assert_eq!(
        result.bulk_requests, 4,
        "each document needs its own byte-bounded request"
    );
    let captured = es.requests_matching("POST", "/_bulk").await;
    assert_eq!(captured.len(), 4);
    let mut total_actions = 0;
    for request in &captured {
        assert!(
            request.body.len() <= max_bytes,
            "bulk request {} bytes exceeds {max_bytes}",
            request.body.len()
        );
        assert!(!request.body.is_empty());
        total_actions += parse_bulk_actions(&request.body).len();
    }
    assert_eq!(total_actions, 4);
    println!(
        "[lobe-fts-sync test] byte-bounded bulk requests={} sizes={:?} budget={max_bytes}",
        captured.len(),
        captured
            .iter()
            .map(|request| request.body.len())
            .collect::<Vec<_>>()
    );
    assert_eq!(count_outbox(&db.pool).await, 0);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_concurrency_is_capped_at_two_inflight_bulk_requests() {
    let db = TestDatabase::create().await;
    let title = "y".repeat(200);
    for index in 0..8 {
        seed_agent(&db, &format!("agent-{index}"), &title).await;
        insert_outbox(&db.pool, "agents", &format!("agent-{index}"), 10).await;
    }
    let config = SyncConfig {
        bulk_max_bytes: 700,
        max_bulk_requests_per_drain: 8,
        max_concurrent_bulk_requests: 2,
        ..test_config()
    };
    let es = MockElasticsearch::start(sync_handler(
        targets("test-agents", &["test-agents-v1"]),
        index_entities(&[("test-agents-v1", Entity::Agents)]),
        Arc::new(|request| bulk_success_for(&request.body).with_delay(Duration::from_millis(200))),
    ))
    .await;
    let service = make_service(&db, &es, config);
    let started = Instant::now();
    let result = service.drain_once(100).await.unwrap();
    let elapsed = started.elapsed();
    assert_eq!(result.acknowledged, 8);
    assert_eq!(result.bulk_requests, 8);
    assert_eq!(result.bulk_items, 8);
    assert!(
        elapsed >= Duration::from_millis(500),
        "eight 200ms requests with concurrency two should take at least four waves, took {elapsed:?}"
    );

    let captured = es.requests_matching("POST", "/_bulk").await;
    assert_eq!(captured.len(), 8);
    let mut max_overlap = 0usize;
    for request in &captured {
        let window_start = request.received_at;
        let window_end = window_start + Duration::from_millis(190);
        let overlap = captured
            .iter()
            .filter(|other| other.received_at >= window_start && other.received_at <= window_end)
            .count();
        max_overlap = max_overlap.max(overlap);
    }
    assert!(
        max_overlap <= 2,
        "at most two bulk requests may be in flight; observed {max_overlap}"
    );
    assert_eq!(
        max_overlap, 2,
        "the dispatcher should pipeline up to two requests"
    );
    println!(
        "[lobe-fts-sync test] max_concurrent_bulk_requests={max_overlap} elapsed_ms={}",
        elapsed.as_millis()
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sync_message_tombstone_is_pruned_to_declared_fields() {
    let db = TestDatabase::create().await;
    let revision = insert_outbox(&db.pool, "messages", "msg-missing", 10).await;
    let es = MockElasticsearch::start(sync_handler(
        targets("test-messages", &["test-messages-v1"]),
        index_entities(&[("test-messages-v1", Entity::Messages)]),
        Arc::new(|request| bulk_success_for(&request.body)),
    ))
    .await;
    let service = make_service(&db, &es, test_config());
    let result = service.drain_once(100).await.unwrap();
    assert_eq!(result.acknowledged, 1);
    assert_eq!(result.message_tombstone_items(), 1);
    assert_eq!(
        result.bulk_request_samples[0].message_tombstone_items,
        Some(1)
    );
    let bulk = es.requests_matching("POST", "/_bulk").await;
    let actions = parse_bulk_actions(&bulk[0].body);
    assert_eq!(
        actions[0].0["index"],
        json!({
            "_id": "msg-missing",
            "_index": "test-messages-v1",
            "version": revision,
            "version_type": "external",
        })
    );
    assert_eq!(
        actions[0].1,
        json!({ "id": "msg-missing", "fts_search_sync_deleted": true })
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn readiness_check_validates_every_alias_and_tombstone_mapping() {
    let db = TestDatabase::create().await;
    sqlx::query("INSERT INTO fts_search_sync_capture_version (id, version) VALUES ('capture', 2)")
        .execute(&db.pool)
        .await
        .unwrap();
    let mode = Arc::new(AtomicUsize::new(0));
    let mode_handler = Arc::clone(&mode);
    let run_id = "01234567-89ab-4def-8abc-0123456789ab";
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        let current_mode = mode_handler.load(Ordering::SeqCst);
        if request.method == "GET" && path.starts_with("/_alias/") {
            let requested = &path["/_alias/".len()..];
            let mut body = Map::new();
            for alias in requested.split(',').filter(|alias| !alias.is_empty()) {
                body.insert(
                    format!("{alias}-v1"),
                    json!({
                        "aliases": {
                            alias: { "is_write_index": current_mode != 2 }
                        }
                    }),
                );
            }
            return MockResponse::json(200, Value::Object(body));
        }
        if request.method == "GET" && request.path.contains("filter_path=*.mappings") {
            let segment = path.trim_start_matches('/');
            let indexes = segment.split(',').filter(|index| !index.is_empty());
            let mut body = Map::new();
            for index in indexes {
                let alias = index.trim_end_matches("-v1");
                let entity = Entity::ALL
                    .into_iter()
                    .find(|entity| entity.alias("test") == alias)
                    .unwrap_or_else(|| panic!("unknown alias in mock index {index}"));
                let mut properties = mapping_properties(entity);
                if current_mode == 1 && entity == Entity::Agents {
                    properties.remove("fts_search_sync_deleted");
                }
                body.insert(
                    index.to_string(),
                    json!({
                        "mappings": {
                            "properties": Value::Object(properties),
                            "_meta": {
                                "reindex_run_id": run_id,
                                "schema_version": 1,
                                "schema_fingerprint": schema_fingerprint(entity),
                            }
                        },
                        "settings": {
                            "index": {
                                "analysis": {},
                                "uuid": format!("uuid-{index}"),
                            }
                        }
                    }),
                );
            }
            return MockResponse::json(200, Value::Object(body));
        }
        MockResponse::json(
            404,
            json!({ "error": format!("unhandled {}", request.path) }),
        )
    }))
    .await;
    let service = make_service(&db, &es, test_config());
    service.verify_readiness().await.unwrap();

    mode.store(1, Ordering::SeqCst);
    let error = service.verify_readiness().await.unwrap_err().to_string();
    assert!(
        error.contains("lacks a boolean fts_search_sync_deleted mapping"),
        "{error}"
    );

    mode.store(2, Ordering::SeqCst);
    let error = service.verify_readiness().await.unwrap_err().to_string();
    assert!(error.contains("not a writable alias"), "{error}");
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn elasticsearch_transport_configuration_rejects_insecure_remote_credentials() {
    let remote_http = ElasticsearchClient::new(ElasticsearchConfig {
        base_url: "http://es.example.com:9200".to_string(),
        api_key: Some("key".to_string()),
        index_namespace: "test".to_string(),
        request_timeout: Duration::from_secs(1),
        allow_insecure_http: true,
    });
    assert!(remote_http.is_err());
    let loopback = ElasticsearchClient::new(ElasticsearchConfig {
        base_url: "http://127.0.0.1:9200".to_string(),
        api_key: None,
        index_namespace: "test".to_string(),
        request_timeout: Duration::from_secs(1),
        allow_insecure_http: true,
    });
    assert!(loopback.is_ok());
}
