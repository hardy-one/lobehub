mod common;
mod fts_support;

use std::collections::HashMap;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;

use common::{start_worker, test_config, WorkerClient};
use fts_support::{
    bulk_success_for, count_outbox, database_exists, insert_dead_letter, insert_outbox,
    ndjson_action_count, outbox_state, parse_bulk_actions, sync_handler, MockElasticsearch,
    MockResponse, RecordedRequest, TestDatabase,
};
use lobe_fts_sync::mappings::{mapping_properties, schema_fingerprint};
use lobe_fts_sync::{Entity, Outbox, OutboxConfig, OutboxStats};
use lobe_proto::internal::v1 as pb;
use lobe_worker::{FtsConfig, WorkerConfig};
use serde_json::{json, Map, Value};
use tonic::{Code, Request, Status};

const RUN_ID: &str = "01234567-89ab-4def-8abc-0123456789ab";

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
    assert!(
        !message.is_empty(),
        "status message should explain the failure"
    );
    assert!(
        !message.contains('/'),
        "status leaked a path or URL: {message}"
    );
    assert!(
        !message.contains("panicked"),
        "status leaked a panic: {message}"
    );
    assert!(
        !message.contains("src/"),
        "status leaked source path: {message}"
    );
    assert!(
        !message.contains("postgres://"),
        "status leaked DSN: {message}"
    );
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

async fn drain(
    client: &mut WorkerClient,
    claim_limit: Option<u32>,
    timeout_ms: Option<u64>,
) -> Result<pb::FtsSyncDrainResponse, Status> {
    client
        .fts_sync_drain(Request::new(pb::FtsSyncDrainRequest {
            claim_limit,
            request_options: timeout_ms.map(|timeout_ms| pb::RequestOptions {
                timeout_ms: Some(timeout_ms),
            }),
        }))
        .await
        .map(|response| response.into_inner())
}

async fn sync_status(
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

async fn expected_stats(db: &TestDatabase) -> OutboxStats {
    Outbox::new(db.pool.clone(), OutboxConfig::default())
        .expect("outbox config")
        .stats()
        .await
        .expect("outbox stats")
}

fn assert_outbox_matches(outbox: &pb::FtsOutboxStats, expected: &OutboxStats) {
    assert_eq!(outbox.dead, expected.dead);
    assert_eq!(outbox.expired_leases, expected.expired_leases);
    assert_eq!(outbox.high_water_revision, expected.high_water_revision);
    assert_eq!(outbox.in_flight, expected.in_flight);
    assert_eq!(
        outbox.oldest_active_revision,
        expected.oldest_active_revision
    );
    assert!(
        (outbox.oldest_ready_age_seconds - expected.oldest_ready_age_seconds).abs() < 5.0,
        "oldest_ready_age_seconds differs: {} vs {}",
        outbox.oldest_ready_age_seconds,
        expected.oldest_ready_age_seconds
    );
    assert_eq!(outbox.pending, expected.pending);
    assert_eq!(outbox.ready, expected.ready);
    assert_eq!(outbox.retrying, expected.retrying);
    assert_eq!(outbox.revision_lag, expected.revision_lag);
    assert_eq!(outbox.entities.len(), expected.entities.len());
    for (entity, expected_entity) in &expected.entities {
        let actual = outbox
            .entities
            .get(entity)
            .unwrap_or_else(|| panic!("missing outbox stats for entity {entity}"));
        assert_eq!(actual.dead, expected_entity.dead);
        assert_eq!(actual.expired_leases, expected_entity.expired_leases);
        assert_eq!(actual.in_flight, expected_entity.in_flight);
        assert_eq!(
            actual.oldest_ready_age_seconds,
            expected_entity.oldest_ready_age_seconds
        );
        assert_eq!(actual.pending, expected_entity.pending);
        assert_eq!(actual.ready, expected_entity.ready);
        assert_eq!(actual.retrying, expected_entity.retrying);
    }
}

#[tokio::test]
async fn unconfigured_worker_rejects_fts_rpcs_and_keeps_other_rpcs_working() {
    let (server, mut client) = start_worker(test_config()).await;

    for result in [
        drain(&mut client, None, None).await.map(|_| ()),
        sync_status(&mut client, None).await.map(|_| ()),
        reindex_status(&mut client, None).await.map(|_| ()),
    ] {
        let status = result.expect_err("unconfigured FTS RPC should fail");
        assert_eq!(status.code(), Code::FailedPrecondition);
        assert!(
            status.message().contains("not configured"),
            "unexpected message: {}",
            status.message()
        );
        assert_safe(&status);
    }

    let tokens = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_string(),
            texts: vec!["hello world".to_string()],
            request_options: None,
        }))
        .await
        .expect("CountTokens should work without FTS configuration")
        .into_inner();
    assert_eq!(tokens.items.len(), 1);
    assert!(tokens.total_tokens > 0);

    let parsed = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: b"Hello from parse".to_vec(),
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .expect("ParseDocument should work without FTS configuration")
        .into_inner();
    assert!(parsed.document.is_some());

    let collab = client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(pb::create_collab_document_request::Source::Markdown(
                b"# FTS optional\n".to_vec(),
            )),
            client_id: Some(7),
            request_options: None,
        }))
        .await
        .expect("CreateCollabDocument should work without FTS configuration")
        .into_inner();
    assert!(!collab.snapshot.is_empty());

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn fts_sync_drain_acks_pg_outbox_and_reports_structured_counters() {
    let db = TestDatabase::create().await;
    sqlx::query("INSERT INTO agents (id, user_id, title) VALUES ('agent-1', 'user-1', 'Alpha')")
        .execute(&db.pool)
        .await
        .expect("seed agent-1");
    let revision = insert_outbox(&db.pool, "agents", "agent-1", 10).await;

    let mode = Arc::new(AtomicUsize::new(0));
    let mode_handler = Arc::clone(&mode);
    let es = MockElasticsearch::start(sync_handler(
        targets("test-agents", &["test-agents-v1"]),
        index_entities(&[("test-agents-v1", Entity::Agents)]),
        Arc::new(move |request: &RecordedRequest| {
            if mode_handler.load(Ordering::SeqCst) == 0 {
                return bulk_success_for(&request.body);
            }
            let action_count = ndjson_action_count(&request.body);
            let items: Vec<Value> = (0..action_count)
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
        }),
    ))
    .await;

    let config = WorkerConfig {
        fts: fts_config(&db.dsn, &es.base_url),
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;

    let response = drain(&mut client, None, None)
        .await
        .expect("drain should succeed");
    assert_eq!(response.claimed, 1);
    assert_eq!(response.acknowledged, 1);
    assert_eq!(response.released, 0);
    assert_eq!(response.failed, 0);
    assert_eq!(response.dead, 0);
    assert!(response.bulk_bytes > 0);
    assert_eq!(response.bulk_items, 1);
    assert_eq!(response.bulk_requests, 1);
    assert!(!response.has_more);
    assert_eq!(count_outbox(&db.pool).await, 0);

    let bulk_requests = es.requests_matching("POST", "/_bulk").await;
    assert_eq!(bulk_requests.len(), 1);
    let actions = parse_bulk_actions(&bulk_requests[0].body);
    assert_eq!(actions.len(), 1);
    let (metadata, document) = &actions[0];
    assert_eq!(metadata["index"]["_id"], "agent-1");
    assert_eq!(metadata["index"]["_index"], "test-agents-v1");
    assert_eq!(metadata["index"]["version"], revision);
    assert_eq!(metadata["index"]["version_type"], "external");
    assert_eq!(document["title"], "Alpha");
    assert_eq!(document["user_id"], "user-1");

    for invalid_limit in [0u32, 101u32] {
        let status = drain(&mut client, Some(invalid_limit), None)
            .await
            .expect_err("out-of-range claim_limit should fail");
        assert_eq!(status.code(), Code::InvalidArgument);
        assert!(status.message().contains("claim_limit"));
        assert_safe(&status);
    }
    assert_eq!(count_outbox(&db.pool).await, 0);

    let empty = drain(&mut client, Some(1), None)
        .await
        .expect("bounded drain on empty outbox should succeed");
    assert_eq!(empty.claimed, 0);
    assert_eq!(empty.acknowledged, 0);
    assert!(!empty.has_more);

    sqlx::query("INSERT INTO agents (id, user_id, title) VALUES ('agent-2', 'user-2', 'Beta')")
        .execute(&db.pool)
        .await
        .expect("seed agent-2");
    insert_outbox(&db.pool, "agents", "agent-2", 10).await;
    mode.store(1, Ordering::SeqCst);
    let failed = drain(&mut client, Some(100), None)
        .await
        .expect("drain with permanent bulk failure should return counters");
    assert_eq!(failed.claimed, 1);
    assert_eq!(failed.acknowledged, 0);
    assert_eq!(failed.released, 0);
    assert_eq!(failed.failed, 1);
    assert_eq!(failed.dead, 1);
    assert!(failed.bulk_bytes > 0);
    assert_eq!(failed.bulk_items, 1);
    assert_eq!(failed.bulk_requests, 1);
    assert!(!failed.has_more);
    assert_eq!(count_outbox(&db.pool).await, 1);
    let (dead, attempts, last_error) = outbox_state(&db.pool, "agents", "agent-2").await;
    assert!(dead, "permanent bulk failure should dead-letter the row");
    assert_eq!(attempts, 1);
    assert!(!last_error.is_empty());

    let db_name = db.db_name.clone();
    let admin_dsn = db.admin_dsn.clone();
    server.shutdown().await.expect("shutdown should succeed");
    db.cleanup().await;
    assert!(
        !database_exists(&admin_dsn, &db_name).await,
        "temporary database must not remain"
    );
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn fts_sync_status_reports_readiness_mismatch_and_dead_letters() {
    let db = TestDatabase::create().await;
    sqlx::query("INSERT INTO fts_search_sync_capture_version (id, version) VALUES ('capture', 2)")
        .execute(&db.pool)
        .await
        .expect("install capture version marker");
    insert_outbox(&db.pool, "agents", "pending-1", 10).await;

    let mode = Arc::new(AtomicUsize::new(0));
    let mode_handler = Arc::clone(&mode);
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let current = mode_handler.load(Ordering::SeqCst);
        let path = request.path.split('?').next().unwrap_or(&request.path);
        if request.method == "GET" && path.starts_with("/_alias/") {
            if current == 3 {
                return MockResponse::not_found();
            }
            let requested = &path["/_alias/".len()..];
            let mut body = Map::new();
            for alias in requested.split(',').filter(|alias| !alias.is_empty()) {
                let is_write = !(current == 2 && alias == "test-agents");
                body.insert(
                    format!("{alias}-v1"),
                    json!({
                        "aliases": { alias: { "is_write_index": is_write } }
                    }),
                );
            }
            return MockResponse::json(200, Value::Object(body));
        }
        if request.method == "GET" && request.path.contains("filter_path=*.mappings") {
            let segment = path.trim_start_matches('/');
            let mut body = Map::new();
            for index in segment.split(',').filter(|index| !index.is_empty()) {
                let alias = index.trim_end_matches("-v1");
                let entity = Entity::ALL
                    .into_iter()
                    .find(|entity| entity.alias("test") == alias)
                    .unwrap_or_else(|| panic!("unknown alias in mock index {index}"));
                let mut properties = mapping_properties(entity);
                if current == 1 && entity == Entity::Agents {
                    properties.remove("fts_search_sync_deleted");
                }
                body.insert(
                    index.to_string(),
                    json!({
                        "mappings": {
                            "properties": Value::Object(properties),
                            "_meta": {
                                "reindex_run_id": RUN_ID,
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
            json!({ "error": format!("unhandled {} {}", request.method, request.path) }),
        )
    }))
    .await;

    let config = WorkerConfig {
        fts: fts_config(&db.dsn, &es.base_url),
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;

    let ready = sync_status(&mut client, None)
        .await
        .expect("status should succeed");
    assert!(
        ready.ready,
        "worker should be ready: {}",
        ready.readiness_error
    );
    assert!(ready.readiness_error.is_empty());
    assert!(!ready.has_dead_letters);
    let outbox = ready.outbox.expect("outbox stats should be present");
    assert_eq!(outbox.pending, 1);
    assert_eq!(outbox.ready, 1);
    assert_eq!(outbox.dead, 0);
    assert_outbox_matches(&outbox, &expected_stats(&db).await);

    insert_dead_letter(&db.pool, "agents", "dead-1").await;
    let with_dead = sync_status(&mut client, None)
        .await
        .expect("status should succeed with dead letters");
    assert!(with_dead.ready);
    assert!(with_dead.has_dead_letters);
    let outbox = with_dead.outbox.expect("outbox stats should be present");
    assert_eq!(outbox.dead, 1);
    assert_eq!(outbox.entities["agents"].dead, 1);
    assert_outbox_matches(&outbox, &expected_stats(&db).await);

    for (case, expected_error) in [
        (1, "search aliases"),
        (2, "search aliases"),
        (3, "search backend"),
    ] {
        mode.store(case, Ordering::SeqCst);
        let status = sync_status(&mut client, None)
            .await
            .unwrap_or_else(|error| panic!("case {case} should return in-band readiness: {error}"));
        assert!(!status.ready, "case {case} must not be ready");
        assert!(
            !status.readiness_error.is_empty(),
            "case {case} must include a readiness error"
        );
        assert!(
            status.readiness_error.contains(expected_error),
            "case {case} readiness_error was: {}",
            status.readiness_error
        );
        assert!(
            !status.readiness_error.contains('/'),
            "readiness_error leaked a path: {}",
            status.readiness_error
        );
        assert!(
            !status.readiness_error.contains("http://"),
            "readiness_error leaked a URL: {}",
            status.readiness_error
        );
        assert!(status.has_dead_letters);
        assert_outbox_matches(
            status.outbox.as_ref().expect("outbox stats"),
            &expected_stats(&db).await,
        );
    }

    mode.store(0, Ordering::SeqCst);
    let recovered = sync_status(&mut client, None)
        .await
        .expect("status should recover");
    assert!(recovered.ready);

    server.shutdown().await.expect("shutdown should succeed");
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn fts_reindex_status_maps_generations_and_error_codes() {
    let db = TestDatabase::create().await;
    insert_dead_letter(&db.pool, "agents", "dead-reindex").await;

    let mode = Arc::new(AtomicUsize::new(0));
    let mode_handler = Arc::clone(&mode);
    let fingerprint = schema_fingerprint(Entity::Agents);
    let fingerprint_handler = fingerprint.clone();
    let es = MockElasticsearch::start(Arc::new(move |request: &RecordedRequest| {
        let current = mode_handler.load(Ordering::SeqCst);
        let path = request.path.split('?').next().unwrap_or(&request.path);
        if current == 1 {
            return MockResponse::json(500, json!({ "error": "internal failure" }));
        }
        if request.method == "GET" && path.starts_with("/_cat/indices/") {
            if current == 2 {
                return MockResponse::json(200, json!({ "unexpected": "shape" }));
            }
            if path.contains("test-agents-v") {
                return MockResponse::json(
                    200,
                    json!([{ "index": "test-agents-v1", "status": "open" }]),
                );
            }
            return MockResponse::json(200, json!([]));
        }
        if request.method == "GET" && path == "/_alias/test-agents" {
            return MockResponse::json(
                200,
                json!({
                    "test-agents-v1": {
                        "aliases": { "test-agents": { "is_write_index": true } }
                    }
                }),
            );
        }
        if request.method == "GET" && path.starts_with("/_alias/") {
            return MockResponse::not_found();
        }
        if request.method == "GET" && request.path.contains("expand_wildcards=all") {
            if !path.contains("test-agents-v1") {
                return MockResponse::json(200, json!({}));
            }
            return MockResponse::json(
                200,
                json!({
                    "test-agents-v1": {
                        "mappings": {
                            "_meta": {
                                "reindex_run_id": RUN_ID,
                                "schema_version": 1,
                                "schema_fingerprint": fingerprint_handler,
                            }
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

    let config = WorkerConfig {
        fts: fts_config(&db.dsn, &es.base_url),
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;

    let status = reindex_status(&mut client, None)
        .await
        .expect("reindex status should succeed");
    assert_eq!(status.namespace, "test");
    assert_eq!(status.entities.len(), 14);
    let agents = status
        .entities
        .iter()
        .find(|entry| entry.entity == "agents")
        .expect("agents entry");
    assert_eq!(agents.alias, "test-agents");
    assert_eq!(agents.classification, "in_sync");
    assert_eq!(agents.action, "No action required");
    assert_eq!(agents.declared_version, 1);
    assert_eq!(agents.declared_index, "test-agents-v1");
    assert_eq!(agents.declared_fingerprint, fingerprint);
    let live = agents.live.as_ref().expect("live generation");
    assert!(live.aliased);
    assert!(live.is_write_index);
    assert!(live.matches_declared);
    assert_eq!(live.index, "test-agents-v1");
    assert_eq!(live.state, "open");
    assert_eq!(live.version, Some(1));
    assert_eq!(live.reindex_run_id.as_deref(), Some(RUN_ID));
    assert_eq!(
        live.schema_fingerprint.as_deref(),
        Some(fingerprint.as_str())
    );
    assert_eq!(agents.generations.len(), 1);
    assert_eq!(agents.generations[0], *live);

    let topics = status
        .entities
        .iter()
        .find(|entry| entry.entity == "topics")
        .expect("topics entry");
    assert_eq!(topics.classification, "missing");
    assert!(topics.live.is_none());
    assert!(topics.generations.is_empty());
    assert!(topics.action.contains("reindex apply"));
    assert_outbox_matches(
        status.outbox.as_ref().expect("outbox stats"),
        &expected_stats(&db).await,
    );

    mode.store(1, Ordering::SeqCst);
    let unavailable = reindex_status(&mut client, None)
        .await
        .expect_err("Elasticsearch 500 should fail");
    assert_eq!(unavailable.code(), Code::Unavailable);
    assert_safe(&unavailable);

    mode.store(2, Ordering::SeqCst);
    let internal = reindex_status(&mut client, None)
        .await
        .expect_err("invalid Elasticsearch shape should fail");
    assert_eq!(internal.code(), Code::Internal);
    assert_safe(&internal);

    mode.store(0, Ordering::SeqCst);
    let recovered = reindex_status(&mut client, None)
        .await
        .expect("worker should recover after reindex status errors");
    assert_eq!(recovered.entities.len(), 14);

    server.shutdown().await.expect("shutdown should succeed");
    db.cleanup().await;
}
