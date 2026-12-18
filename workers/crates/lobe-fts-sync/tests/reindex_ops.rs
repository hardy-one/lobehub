mod common;

use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::Duration;

use common::{
    bulk_success_for, insert_outbox, parse_bulk_actions, MockElasticsearch, MockResponse,
    RecordedRequest, TestDatabase,
};
use lobe_fts_sync::mappings::{analysis_settings, mapping_properties, schema_fingerprint};
use lobe_fts_sync::{
    ElasticsearchClient, ElasticsearchConfig, Entity, Outbox, OutboxConfig, PgProjectionSource,
    PromoteOptions, ReindexApplyOptions, ReindexService,
};
use serde_json::{json, Value};
use uuid::Uuid;

const RUN_A: &str = "01234567-89ab-4def-8abc-0123456789ab";
const RUN_B: &str = "11234567-89ab-4def-8abc-0123456789ab";
const RUN_C: &str = "21234567-89ab-4def-8abc-0123456789ab";

fn uuid(value: &str) -> Uuid {
    Uuid::parse_str(value).unwrap()
}

fn make_service(db: &TestDatabase, es: &MockElasticsearch) -> ReindexService {
    let outbox = Outbox::new(
        db.pool.clone(),
        OutboxConfig {
            lease_duration: Duration::from_secs(60),
            max_attempts: 10,
            backoff_base: Duration::ZERO,
            backoff_cap: Duration::ZERO,
        },
    )
    .unwrap();
    let projection = Arc::new(PgProjectionSource::new(db.pool.clone()));
    let client = Arc::new(
        ElasticsearchClient::new(ElasticsearchConfig {
            base_url: es.base_url.clone(),
            api_key: None,
            index_namespace: "test".to_string(),
            request_timeout: Duration::from_secs(5),
            allow_insecure_http: true,
        })
        .unwrap(),
    );
    ReindexService::new(outbox, projection, client)
}

async fn seed_agent(db: &TestDatabase, id: &str, title: &str) {
    sqlx::query("INSERT INTO agents (id, user_id, title) VALUES ($1, 'user-1', $2)")
        .bind(id)
        .bind(title)
        .execute(&db.pool)
        .await
        .unwrap();
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn reindex_apply_creates_generation_backfills_with_external_gte_and_creates_alias() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "a-1", "One").await;
    seed_agent(&db, "a-2", "Two").await;
    seed_agent(&db, "a-3", "Three").await;
    let es = MockElasticsearch::start(Arc::new(|request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        match (request.method.as_str(), path) {
            ("HEAD", "/test-agents-v1") => MockResponse::json(404, json!({})),
            ("PUT", "/test-agents-v1") => MockResponse::acknowledged(),
            ("POST", "/_bulk") => bulk_success_for(&request.body),
            ("GET", "/_alias/test-agents") => MockResponse::not_found(),
            ("POST", "/_aliases") => MockResponse::acknowledged(),
            _ => panic!(
                "unexpected mock request {} {}",
                request.method, request.path
            ),
        }
    }))
    .await;
    let service = make_service(&db, &es);
    let options = ReindexApplyOptions {
        entities: vec![Entity::Agents],
        run_id: None,
        batch_size: 2,
        bulk_max_bytes: 50 * 1024 * 1024,
        max_request_retries: 0,
        retry_base_delay: Duration::ZERO,
    };
    let result = service.apply(&options).await.unwrap();
    assert_eq!(result.status, "ready_for_incremental_sync");
    assert!(result.base_revision >= 1);
    assert!(Uuid::parse_str(&result.run_id).is_ok());
    assert!(result.promotion_pending.is_empty());
    assert_eq!(result.entities.len(), 1);
    let entry = &result.entities[0];
    assert_eq!(entry.entity, "agents");
    assert_eq!(entry.physical_index, "test-agents-v1");
    assert_eq!(entry.scanned, 3);
    assert_eq!(entry.indexed, 3);
    assert_eq!(entry.failed, 0);
    assert_eq!(entry.bulk_requests, 1);
    assert_eq!(entry.alias_outcome, "created");
    assert!(!entry.promotion_pending);

    let captured = es.requests().await;
    let sequence: Vec<(String, String)> = captured
        .iter()
        .map(|request| {
            (
                request.method.clone(),
                request
                    .path
                    .split('?')
                    .next()
                    .unwrap_or(&request.path)
                    .to_string(),
            )
        })
        .collect();
    assert_eq!(
        sequence,
        vec![
            ("HEAD".to_string(), "/test-agents-v1".to_string()),
            ("PUT".to_string(), "/test-agents-v1".to_string()),
            ("POST".to_string(), "/_bulk".to_string()),
            ("GET".to_string(), "/_alias/test-agents".to_string()),
            ("POST".to_string(), "/_aliases".to_string()),
        ],
        "apply must validate/create the index, backfill, then ensure the alias"
    );
    println!(
        "[lobe-fts-sync test] reindex apply sequence: {}",
        sequence
            .iter()
            .map(|(method, path)| format!("{method} {path}"))
            .collect::<Vec<_>>()
            .join(" -> ")
    );

    let create_body: Value = serde_json::from_str(&captured[1].body).unwrap();
    assert_eq!(create_body["mappings"]["dynamic"], "strict");
    assert_eq!(
        create_body["mappings"]["_meta"]["reindex_run_id"],
        result.run_id
    );
    assert_eq!(create_body["mappings"]["_meta"]["schema_version"], 1);
    assert_eq!(
        create_body["mappings"]["_meta"]["schema_fingerprint"],
        schema_fingerprint(Entity::Agents)
    );
    assert!(create_body["mappings"]["properties"]["title"].is_object());
    assert_eq!(create_body["settings"]["analysis"], analysis_settings());

    let actions = parse_bulk_actions(&captured[2].body);
    assert_eq!(actions.len(), 3);
    let mut ids = Vec::new();
    for (metadata, document) in &actions {
        let index = &metadata["index"];
        assert_eq!(index["_index"], "test-agents-v1");
        assert_eq!(index["version"], result.base_revision);
        assert_eq!(index["version_type"], "external_gte");
        assert!(document["title"].is_string());
        ids.push(index["_id"].as_str().unwrap().to_string());
    }
    assert_eq!(ids, vec!["a-1", "a-2", "a-3"]);

    let alias_body: Value = serde_json::from_str(&captured[4].body).unwrap();
    assert_eq!(
        alias_body,
        json!({
            "actions": [{
                "add": {
                    "alias": "test-agents",
                    "index": "test-agents-v1",
                    "is_write_index": true,
                }
            }]
        })
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn reindex_apply_resumes_existing_index_and_keeps_older_alias_for_promotion() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "a-1", "Resume").await;
    let target = format!("test-agents-v1-r{RUN_B}");
    let target_for_handler = target.clone();
    let fp = schema_fingerprint(Entity::Agents);
    let fp_handler = fp.clone();
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        if request.method == "HEAD" && request.path == format!("/{target_for_handler}") {
            return MockResponse::json(200, json!({}));
        }
        if request.method == "GET" && request.path == format!("/{target_for_handler}/_mapping") {
            return MockResponse::json(
                200,
                json!({
                    (target_for_handler.clone()): {
                        "mappings": {
                            "dynamic": "strict",
                            "properties": mapping_properties(Entity::Agents),
                            "_meta": {
                                "reindex_run_id": RUN_B,
                                "schema_version": 1,
                                "schema_fingerprint": fp_handler,
                            }
                        }
                    }
                }),
            );
        }
        if request.method == "GET"
            && request
                .path
                .starts_with(&format!("/{target_for_handler}/_settings?"))
        {
            return MockResponse::json(
                200,
                json!({
                    (target_for_handler.clone()): {
                        "settings": { "index": { "analysis": analysis_settings() } }
                    }
                }),
            );
        }
        if request.method == "POST" && request.path == "/_bulk" {
            return bulk_success_for(&request.body);
        }
        if request.method == "GET" && request.path == "/_alias/test-agents" {
            return MockResponse::json(
                200,
                json!({
                    "test-agents-v1": {
                        "aliases": { "test-agents": { "is_write_index": true } }
                    }
                }),
            );
        }
        panic!(
            "unexpected mock request {} {}",
            request.method, request.path
        );
    }))
    .await;
    let service = make_service(&db, &es);
    let result = service
        .apply(&ReindexApplyOptions {
            entities: vec![Entity::Agents],
            run_id: Some(uuid(RUN_B)),
            batch_size: 10,
            bulk_max_bytes: 50 * 1024 * 1024,
            max_request_retries: 0,
            retry_base_delay: Duration::ZERO,
        })
        .await
        .unwrap();
    let entry = &result.entities[0];
    assert_eq!(entry.physical_index, target);
    assert_eq!(entry.scanned, 1);
    assert_eq!(entry.indexed, 1);
    assert_eq!(entry.alias_outcome, "kept_other_generation");
    assert!(entry.promotion_pending);
    assert_eq!(result.promotion_pending, vec!["agents".to_string()]);
    assert!(
        es.requests_matching("POST", "/_aliases").await.is_empty(),
        "apply must not move an existing alias serving another generation"
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn reindex_apply_retries_retryable_items_and_fails_permanent_items() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "a-1", "One").await;
    seed_agent(&db, "a-2", "Two").await;
    let attempts = Arc::new(AtomicUsize::new(0));
    let attempts_handler = Arc::clone(&attempts);
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        match (request.method.as_str(), path) {
            ("HEAD", "/test-agents-v1") => MockResponse::json(404, json!({})),
            ("PUT", "/test-agents-v1") => MockResponse::acknowledged(),
            ("POST", "/_bulk") => {
                let attempt = attempts_handler.fetch_add(1, Ordering::SeqCst);
                let actions = parse_bulk_actions(&request.body);
                let items: Vec<Value> = actions
                    .iter()
                    .enumerate()
                    .map(|(position, _)| {
                        if attempt == 0 && position == 1 {
                            json!({
                                "index": {
                                    "status": 429,
                                    "error": { "type": "es_rejected_execution_exception" }
                                }
                            })
                        } else {
                            json!({ "index": { "status": 200 } })
                        }
                    })
                    .collect();
                MockResponse::json(200, json!({ "errors": attempt == 0, "items": items }))
            }
            ("GET", "/_alias/test-agents") => MockResponse::not_found(),
            ("POST", "/_aliases") => MockResponse::acknowledged(),
            _ => panic!(
                "unexpected mock request {} {}",
                request.method, request.path
            ),
        }
    }))
    .await;
    let service = make_service(&db, &es);
    let result = service
        .apply(&ReindexApplyOptions {
            entities: vec![Entity::Agents],
            run_id: None,
            batch_size: 10,
            bulk_max_bytes: 50 * 1024 * 1024,
            max_request_retries: 2,
            retry_base_delay: Duration::ZERO,
        })
        .await
        .unwrap();
    assert_eq!(result.entities[0].indexed, 2);
    assert_eq!(result.entities[0].bulk_requests, 2);
    let bulks = es.requests_matching("POST", "/_bulk").await;
    assert_eq!(bulks.len(), 2);
    let retried = parse_bulk_actions(&bulks[1].body);
    assert_eq!(retried.len(), 1);
    assert_eq!(retried[0].0["index"]["_id"], "a-2");

    // Permanent item errors fail the apply before alias creation.
    let es_fail = MockElasticsearch::start(Arc::new(|request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        match (request.method.as_str(), path) {
            ("HEAD", "/test-agents-v1") => MockResponse::json(404, json!({})),
            ("PUT", "/test-agents-v1") => MockResponse::acknowledged(),
            ("POST", "/_bulk") => {
                let actions = parse_bulk_actions(&request.body);
                let items: Vec<Value> = actions
                    .iter()
                    .map(|_| {
                        json!({
                            "index": {
                                "status": 400,
                                "error": { "type": "mapper_parsing_exception" }
                            }
                        })
                    })
                    .collect();
                MockResponse::json(200, json!({ "errors": true, "items": items }))
            }
            ("GET", "/_alias/test-agents") => MockResponse::not_found(),
            ("POST", "/_aliases") => MockResponse::acknowledged(),
            _ => panic!(
                "unexpected mock request {} {}",
                request.method, request.path
            ),
        }
    }))
    .await;
    let service_fail = make_service(&db, &es_fail);
    let error = service_fail
        .apply(&ReindexApplyOptions {
            entities: vec![Entity::Agents],
            run_id: None,
            batch_size: 10,
            bulk_max_bytes: 50 * 1024 * 1024,
            max_request_retries: 0,
            retry_base_delay: Duration::ZERO,
        })
        .await
        .unwrap_err()
        .to_string();
    assert!(error.contains("document"), "{error}");
    assert!(error.contains("mapper_parsing_exception"), "{error}");
    assert!(
        es_fail
            .requests_matching("POST", "/_aliases")
            .await
            .is_empty(),
        "permanent backfill failures must not create or move aliases"
    );
    db.cleanup().await;
}

fn generation_meta(
    run_id: &str,
    schema_version: u32,
    fingerprint: &str,
    superseded: Option<&str>,
) -> Value {
    let mut meta = json!({
        "reindex_run_id": run_id,
        "schema_version": schema_version,
        "schema_fingerprint": fingerprint,
    });
    if let Some(superseded) = superseded {
        meta["superseded_by_reindex_run_id"] = json!(superseded);
    }
    meta
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn reindex_promote_switches_alias_and_marks_superseded_generation() {
    let db = TestDatabase::create().await;
    let old = "test-agents-v1".to_string();
    let target = format!("test-agents-v1-r{RUN_B}");
    let fp = schema_fingerprint(Entity::Agents);
    let old_handler = old.clone();
    let target_handler = target.clone();
    let fp_handler = fp.clone();
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        if request.method == "GET" && path.starts_with("/_cat/indices/") {
            return MockResponse::json(
                200,
                json!([
                    { "index": old_handler, "status": "open" },
                    { "index": target_handler, "status": "open" },
                ]),
            );
        }
        if request.method == "GET" && path == "/_alias/test-agents" {
            return MockResponse::json(
                200,
                json!({
                    (old_handler.clone()): {
                        "aliases": { "test-agents": { "is_write_index": true } }
                    }
                }),
            );
        }
        if request.method == "GET" && request.path.contains("expand_wildcards=all") {
            return MockResponse::json(
                200,
                json!({
                    (old_handler.clone()): { "mappings": { "_meta": generation_meta(RUN_A, 1, &fp_handler, None) } },
                    (target_handler.clone()): { "mappings": { "_meta": generation_meta(RUN_B, 1, &fp_handler, None) } },
                }),
            );
        }
        if request.method == "GET" && path == format!("/{old_handler}/_mapping") {
            return MockResponse::json(
                200,
                json!({
                    (old_handler.clone()): {
                        "mappings": { "_meta": generation_meta(RUN_A, 1, &fp_handler, None) }
                    }
                }),
            );
        }
        if request.method == "PUT" && path == format!("/{old_handler}/_mapping") {
            return MockResponse::acknowledged();
        }
        if request.method == "POST" && path == "/_aliases" {
            return MockResponse::acknowledged();
        }
        panic!("unexpected mock request {} {}", request.method, request.path);
    }))
    .await;
    let service = make_service(&db, &es);

    let ambiguous = service
        .promote(&PromoteOptions {
            entities: vec![Entity::Agents],
            version: None,
            generation: None,
        })
        .await
        .unwrap_err()
        .to_string();
    assert!(
        ambiguous.contains("Multiple v1 generations exist"),
        "{ambiguous}"
    );

    let result = service
        .promote(&PromoteOptions {
            entities: vec![Entity::Agents],
            version: None,
            generation: Some(target.clone()),
        })
        .await
        .unwrap();
    assert_eq!(result.len(), 1);
    assert_eq!(result[0].outcome, "promoted");
    assert_eq!(result[0].to, target);
    assert_eq!(result[0].from, vec![old.clone()]);

    let captured = es.requests().await;
    let tail = &captured[captured.len() - 3..];
    assert_eq!(tail[0].method, "GET");
    assert_eq!(
        tail[0].path,
        format!("/{old}/_mapping?filter_path=*.mappings._meta")
    );
    assert_eq!(tail[1].method, "PUT");
    assert_eq!(tail[1].path, format!("/{old}/_mapping"));
    assert_eq!(tail[2].method, "POST");
    assert_eq!(tail[2].path, "/_aliases");

    let put_body: Value = serde_json::from_str(&tail[1].body).unwrap();
    assert_eq!(put_body["_meta"]["superseded_by_reindex_run_id"], RUN_B);
    assert_eq!(put_body["_meta"]["reindex_run_id"], RUN_A);
    assert_eq!(put_body["_meta"]["schema_version"], 1);

    let alias_body: Value = serde_json::from_str(&tail[2].body).unwrap();
    assert_eq!(
        alias_body,
        json!({
            "actions": [
                { "remove": { "alias": "test-agents", "index": old } },
                { "add": { "alias": "test-agents", "index": target, "is_write_index": true } },
            ]
        })
    );

    // A pending outbox row blocks promotion.
    insert_outbox(&db.pool, "agents", "pending-doc", 10).await;
    let alias_requests_before = es.requests_matching("POST", "/_aliases").await.len();
    let blocked = service
        .promote(&PromoteOptions {
            entities: vec![Entity::Agents],
            version: None,
            generation: Some(target.clone()),
        })
        .await
        .unwrap_err()
        .to_string();
    assert!(blocked.contains("Outbox is not idle"), "{blocked}");
    assert_eq!(
        es.requests_matching("POST", "/_aliases").await.len(),
        alias_requests_before
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn reindex_promote_returns_already_live_without_mutating() {
    let db = TestDatabase::create().await;
    let target = format!("test-agents-v1-r{RUN_B}");
    let fp = schema_fingerprint(Entity::Agents);
    let target_handler = target.clone();
    let fp_handler = fp.clone();
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        if request.method == "GET" && path.starts_with("/_cat/indices/") {
            return MockResponse::json(200, json!([{ "index": target_handler, "status": "open" }]));
        }
        if request.method == "GET" && path == "/_alias/test-agents" {
            return MockResponse::json(
                200,
                json!({
                    (target_handler.clone()): {
                        "aliases": { "test-agents": { "is_write_index": true } }
                    }
                }),
            );
        }
        if request.method == "GET" && request.path.contains("expand_wildcards=all") {
            return MockResponse::json(
                200,
                json!({
                    (target_handler.clone()): {
                        "mappings": { "_meta": generation_meta(RUN_B, 1, &fp_handler, None) }
                    }
                }),
            );
        }
        panic!(
            "unexpected mock request {} {}",
            request.method, request.path
        );
    }))
    .await;
    let service = make_service(&db, &es);
    let result = service
        .promote(&PromoteOptions {
            entities: vec![Entity::Agents],
            version: None,
            generation: Some(target.clone()),
        })
        .await
        .unwrap();
    assert_eq!(result[0].outcome, "already_live");
    assert_eq!(result[0].to, target);
    assert!(result[0].from.is_empty());
    assert!(es.requests_matching("POST", "/_aliases").await.is_empty());
    assert!(es.requests_matching("PUT", "/").await.is_empty());
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn reindex_retire_closes_detached_generations_without_deleting() {
    let db = TestDatabase::create().await;
    let live = "test-agents-v1".to_string();
    let old = format!("test-agents-v1-r{RUN_A}");
    let closed = format!("test-agents-v1-r{RUN_C}");
    let fp = schema_fingerprint(Entity::Agents);
    let corrupted = Arc::new(AtomicBool::new(false));
    let corrupted_handler = Arc::clone(&corrupted);
    let live_h = live.clone();
    let old_h = old.clone();
    let closed_h = closed.clone();
    let fp_h = fp.clone();
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        if request.method == "GET" && path.starts_with("/_cat/indices/") {
            return MockResponse::json(
                200,
                json!([
                    { "index": live_h, "status": "open" },
                    { "index": old_h, "status": "open" },
                    { "index": closed_h, "status": "close" },
                ]),
            );
        }
        if request.method == "GET" && path == "/_alias/test-agents" {
            return MockResponse::json(
                200,
                json!({
                    (live_h.clone()): { "aliases": { "test-agents": { "is_write_index": true } } }
                }),
            );
        }
        if request.method == "GET" && request.path.contains("expand_wildcards=all") {
            let live_fp = if corrupted_handler.load(Ordering::SeqCst) {
                "deadbeef".to_string()
            } else {
                fp_h.clone()
            };
            return MockResponse::json(
                200,
                json!({
                    (live_h.clone()): { "mappings": { "_meta": generation_meta(RUN_B, 1, &live_fp, None) } },
                    (old_h.clone()): { "mappings": { "_meta": generation_meta(RUN_A, 1, &fp_h, Some(RUN_B)) } },
                    (closed_h.clone()): { "mappings": { "_meta": generation_meta(RUN_C, 1, &fp_h, Some(RUN_B)) } },
                }),
            );
        }
        if request.method == "POST" && path == format!("/{old_h}/_close") {
            return MockResponse::acknowledged();
        }
        if request.method == "DELETE" {
            panic!("retire must never delete indexes");
        }
        panic!("unexpected mock request {} {}", request.method, request.path);
    }))
    .await;
    let service = make_service(&db, &es);
    let result = service.retire(&[Entity::Agents]).await.unwrap();
    assert_eq!(result.len(), 1);
    assert_eq!(result[0].kept, live);
    assert_eq!(result[0].closed, vec![old.clone()]);
    assert_eq!(result[0].already_closed, vec![closed.clone()]);
    assert!(result[0].blocked_by.is_empty());
    let close_requests = es
        .requests_matching("POST", &format!("/{old}/_close"))
        .await;
    assert_eq!(close_requests.len(), 1);
    assert!(es.requests_matching("DELETE", "/").await.is_empty());

    corrupted.store(true, Ordering::SeqCst);
    let error = service
        .retire(&[Entity::Agents])
        .await
        .unwrap_err()
        .to_string();
    assert!(
        error.contains("does not serve the declared v1 generation"),
        "{error}"
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn reindex_status_classifies_missing_in_sync_rollback_and_drift() {
    let db = TestDatabase::create().await;
    let mode = Arc::new(AtomicUsize::new(0));
    let mode_handler = Arc::clone(&mode);
    let fp = schema_fingerprint(Entity::Agents);
    let fp_for_handler = fp.clone();
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        let current = mode_handler.load(Ordering::SeqCst);
        if request.method == "GET" && path.starts_with("/_cat/indices/") {
            if current > 0 && path.contains("test-agents-v") {
                return MockResponse::json(
                    200,
                    json!([{ "index": "test-agents-v1", "status": "open" }]),
                );
            }
            return MockResponse::json(200, json!([]));
        }
        if request.method == "GET" && path == "/_alias/test-agents" {
            if current > 0 {
                return MockResponse::json(
                    200,
                    json!({
                        "test-agents-v1": {
                            "aliases": { "test-agents": { "is_write_index": true } }
                        }
                    }),
                );
            }
            return MockResponse::not_found();
        }
        if request.method == "GET" && path.starts_with("/_alias/") {
            return MockResponse::not_found();
        }
        if request.method == "GET" && request.path.contains("expand_wildcards=all") {
            if current == 0 || !path.contains("test-agents-v1") {
                return MockResponse::json(200, json!({}));
            }
            let (schema_version, fingerprint): (u32, String) = match current {
                1 => (1, fp_for_handler.clone()),
                2 => (2, fp_for_handler.clone()),
                _ => (1, "deadbeef".to_string()),
            };
            return MockResponse::json(
                200,
                json!({
                    "test-agents-v1": {
                        "mappings": {
                            "_meta": generation_meta(RUN_A, schema_version, &fingerprint, None)
                        }
                    }
                }),
            );
        }
        panic!(
            "unexpected mock request {} {}",
            request.method, request.path
        );
    }))
    .await;
    let service = make_service(&db, &es);

    let missing = service.status().await.unwrap();
    assert_eq!(missing.entities.len(), 14);
    assert!(missing
        .entities
        .iter()
        .all(|entry| entry.classification == "missing"));
    let agents_missing = missing
        .entities
        .iter()
        .find(|entry| entry.entity == "agents")
        .unwrap();
    assert_eq!(agents_missing.declared_index, "test-agents-v1");
    assert_eq!(agents_missing.declared_fingerprint, fp);
    assert!(agents_missing.action.contains("reindex apply"));
    assert_eq!(missing.namespace, "test");

    mode.store(1, Ordering::SeqCst);
    let in_sync = service.status().await.unwrap();
    let agents = in_sync
        .entities
        .iter()
        .find(|entry| entry.entity == "agents")
        .unwrap();
    assert_eq!(agents.classification, "in_sync");
    assert!(agents.live.as_ref().unwrap().matches_declared);
    assert_eq!(
        in_sync
            .entities
            .iter()
            .find(|entry| entry.entity == "topics")
            .unwrap()
            .classification,
        "missing"
    );

    mode.store(2, Ordering::SeqCst);
    let rollback = service.status().await.unwrap();
    assert_eq!(
        rollback
            .entities
            .iter()
            .find(|entry| entry.entity == "agents")
            .unwrap()
            .classification,
        "rollback_required"
    );

    mode.store(3, Ordering::SeqCst);
    let drift = service.status().await.unwrap();
    assert_eq!(
        drift
            .entities
            .iter()
            .find(|entry| entry.entity == "agents")
            .unwrap()
            .classification,
        "drift"
    );
    db.cleanup().await;
}
