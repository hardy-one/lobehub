mod common;

use std::collections::HashMap;
use std::process::{Command, Output, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::time::Duration;

use common::{
    bulk_success_for, count_outbox, insert_outbox, outbox_row, sync_handler, MockElasticsearch,
    MockResponse, RecordedRequest, TestDatabase,
};
use lobe_fts_sync::{Entity, Failure, Outbox, OutboxConfig};
use serde_json::{json, Value};

fn binary() -> &'static str {
    env!("CARGO_BIN_EXE_lobe-fts-sync")
}

fn clean_command() -> Command {
    let mut command = Command::new(binary());
    for name in [
        "DATABASE_URL",
        "ES_URL",
        "ES_API_KEY",
        "ES_INDEX_NAMESPACE",
        "ES_ALLOW_INSECURE_HTTP",
        "LOBE_NATIVE_TEST_POSTGRES_DSN",
    ] {
        command.env_remove(name);
    }
    command
}

fn run_cli(args: &[&str]) -> Output {
    clean_command()
        .args(args)
        .output()
        .unwrap_or_else(|error| panic!("run lobe-fts-sync {args:?}: {error}"))
}

fn json_lines(stdout: &str) -> Vec<Value> {
    stdout
        .lines()
        .filter(|line| line.trim_start().starts_with('{'))
        .map(|line| {
            serde_json::from_str(line)
                .unwrap_or_else(|error| panic!("invalid JSON line {line:?}: {error}"))
        })
        .collect()
}

fn stderr_text(output: &Output) -> String {
    String::from_utf8_lossy(&output.stderr).to_string()
}

fn stdout_text(output: &Output) -> String {
    String::from_utf8_lossy(&output.stdout).to_string()
}

async fn seed_agent(db: &TestDatabase, id: &str, title: &str) {
    sqlx::query("INSERT INTO agents (id, user_id, title) VALUES ($1, 'user-1', $2)")
        .bind(id)
        .bind(title)
        .execute(&db.pool)
        .await
        .unwrap();
}

#[test]
fn cli_help_and_invalid_arguments_exit_nonzero() {
    let help = run_cli(&["reindex", "--help"]);
    assert!(help.status.success(), "reindex --help must exit 0");
    let help_text = stdout_text(&help);
    for expected in ["apply", "promote", "retire", "status", "Usage:"] {
        assert!(
            help_text.contains(expected),
            "missing {expected} in:\n{help_text}"
        );
    }

    let apply_help = run_cli(&["reindex", "apply", "--help"]);
    assert!(apply_help.status.success());
    let apply_help_text = stdout_text(&apply_help);
    for expected in [
        "--entity",
        "--bulk-max-bytes",
        "--batch-size",
        "--run-id",
        "--yes",
    ] {
        assert!(
            apply_help_text.contains(expected),
            "missing {expected} in:\n{apply_help_text}"
        );
    }

    let unknown_entity = run_cli(&["reindex", "apply", "--entity", "not-an-entity", "--yes"]);
    assert_eq!(unknown_entity.status.code(), Some(2));
    let unknown_error = stderr_text(&unknown_entity);
    assert!(
        unknown_error.contains("unknown search entity"),
        "{unknown_error}"
    );
    assert!(unknown_error.contains("Usage:"), "{unknown_error}");

    let zero_batch = run_cli(&["reindex", "apply", "--batch-size", "0", "--yes"]);
    assert_eq!(zero_batch.status.code(), Some(2));
    assert!(stderr_text(&zero_batch).contains("positive integer"));

    let missing_database = run_cli(&["reindex", "apply", "--yes"]);
    assert_eq!(missing_database.status.code(), Some(1));
    assert!(stderr_text(&missing_database).contains("DATABASE_URL is required"));

    let daemon_without_yes = run_cli(&["daemon"]);
    assert_eq!(daemon_without_yes.status.code(), Some(1));
    assert!(stderr_text(&daemon_without_yes).contains("requires --yes"));

    let conflicting_promote = run_cli(&[
        "reindex",
        "promote",
        "--entity",
        "agents",
        "--version",
        "1",
        "--generation",
        "test-agents-v1",
        "--yes",
    ]);
    assert_eq!(conflicting_promote.status.code(), Some(1));
    assert!(stderr_text(&conflicting_promote).contains("cannot be combined"));

    let bad_dead_letters_limit = run_cli(&["dead-letters", "--limit", "0"]);
    assert_eq!(bad_dead_letters_limit.status.code(), Some(2));
    assert!(stderr_text(&bad_dead_letters_limit).contains("positive integer"));
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn cli_reindex_apply_executes_pg_and_mock_es_sequence() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "a-1", "One").await;
    seed_agent(&db, "a-2", "Two").await;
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
    let output = clean_command()
        .args([
            "reindex",
            "apply",
            "--entity",
            "agents",
            "--batch-size",
            "1",
            "--max-request-retries",
            "0",
            "--retry-base-delay-ms",
            "0",
            "--database-url",
            &db.dsn,
            "--elasticsearch-url",
            &es.base_url,
            "--index-namespace",
            "test",
            "--allow-insecure-http",
            "--yes",
        ])
        .output()
        .unwrap();
    assert!(
        output.status.success(),
        "apply failed: {}\n{}",
        stderr_text(&output),
        stdout_text(&output)
    );
    let lines = json_lines(&stdout_text(&output));
    let completed = lines
        .iter()
        .find(|line| line["type"] == "fts_search_reindex_completed")
        .expect("completion line");
    assert_eq!(completed["status"], "ready_for_incremental_sync");
    assert_eq!(completed["entities"][0]["entity"], "agents");
    assert_eq!(completed["entities"][0]["physical_index"], "test-agents-v1");
    assert_eq!(completed["entities"][0]["scanned"], 2);
    assert_eq!(completed["entities"][0]["indexed"], 2);
    assert_eq!(completed["entities"][0]["alias_outcome"], "created");
    let base_revision = completed["base_revision"].as_i64().unwrap();
    assert!(base_revision >= 1);

    let captured = es.requests().await;
    let sequence: Vec<String> = captured
        .iter()
        .map(|request| {
            format!(
                "{} {}",
                request.method,
                request.path.split('?').next().unwrap_or(&request.path)
            )
        })
        .collect();
    assert_eq!(
        sequence,
        vec![
            "HEAD /test-agents-v1",
            "PUT /test-agents-v1",
            "POST /_bulk",
            "GET /_alias/test-agents",
            "POST /_aliases",
        ]
    );
    println!(
        "[lobe-fts-sync test] cli reindex apply sequence: {}",
        sequence.join(" -> ")
    );
    println!("[lobe-fts-sync test] cli reindex apply completed: {completed}");
    let last_value: i64 = sqlx::query_scalar("SELECT last_value FROM fts_search_sync_revision_seq")
        .fetch_one(&db.pool)
        .await
        .unwrap();
    assert!(last_value >= base_revision);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn cli_reindex_apply_error_exit_codes_and_invalid_database() {
    let db = TestDatabase::create().await;
    seed_agent(&db, "a-1", "One").await;
    let es = MockElasticsearch::start(Arc::new(|request: &RecordedRequest| {
        let path = request.path.split('?').next().unwrap_or(&request.path);
        match (request.method.as_str(), path) {
            ("HEAD", "/test-agents-v1") => MockResponse::json(404, json!({})),
            ("PUT", "/test-agents-v1") => {
                MockResponse::json(500, json!({ "error": { "type": "internal_error" } }))
            }
            _ => panic!(
                "unexpected mock request {} {}",
                request.method, request.path
            ),
        }
    }))
    .await;
    let failed = clean_command()
        .args([
            "reindex",
            "apply",
            "--entity",
            "agents",
            "--max-request-retries",
            "0",
            "--database-url",
            &db.dsn,
            "--elasticsearch-url",
            &es.base_url,
            "--index-namespace",
            "test",
            "--allow-insecure-http",
            "--yes",
        ])
        .output()
        .unwrap();
    assert_eq!(failed.status.code(), Some(1));
    let failed_stderr = stderr_text(&failed);
    assert!(
        failed_stderr.contains("Elasticsearch reindex failed"),
        "{failed_stderr}"
    );
    assert!(failed_stderr.contains("index creation"), "{failed_stderr}");
    assert!(failed_stderr.contains("failed (500)"), "{failed_stderr}");
    assert!(!stdout_text(&failed).contains("fts_search_reindex_completed"));

    let bad_db = clean_command()
        .args([
            "reindex",
            "apply",
            "--entity",
            "agents",
            "--database-url",
            "postgres://postgres@127.0.0.1:1/postgres?sslmode=disable",
            "--elasticsearch-url",
            &es.base_url,
            "--index-namespace",
            "test",
            "--allow-insecure-http",
            "--yes",
        ])
        .output()
        .unwrap();
    assert_eq!(bad_db.status.code(), Some(1));
    assert!(stderr_text(&bad_db).contains("connect PostgreSQL"));
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn cli_daemon_once_consumes_outbox_and_reports_failures() {
    let db = TestDatabase::create().await;
    let fail_bulk = Arc::new(AtomicBool::new(false));
    let fail_bulk_handler = Arc::clone(&fail_bulk);
    let mut targets = HashMap::new();
    targets.insert(
        "test-agents".to_string(),
        vec!["test-agents-v1".to_string()],
    );
    let mut index_entities = HashMap::new();
    index_entities.insert("test-agents-v1".to_string(), Entity::Agents);
    let es = MockElasticsearch::start(sync_handler(
        targets,
        index_entities,
        Arc::new(move |request| {
            if fail_bulk_handler.load(Ordering::SeqCst) {
                MockResponse::json(503, json!({ "error": { "type": "unavailable" } }))
            } else {
                bulk_success_for(&request.body)
            }
        }),
    ))
    .await;
    let common_args = [
        "--once",
        "--yes",
        "--skip-readiness-check",
        "--database-url",
        &db.dsn,
        "--elasticsearch-url",
        &es.base_url,
        "--index-namespace",
        "test",
        "--allow-insecure-http",
    ];

    let empty = clean_command()
        .arg("daemon")
        .args(common_args)
        .output()
        .unwrap();
    assert!(empty.status.success(), "{}", stderr_text(&empty));
    let empty_lines = json_lines(&stdout_text(&empty));
    let empty_summary = empty_lines
        .iter()
        .find(|line| line["type"] == "fts_search_sync_completed")
        .unwrap();
    assert_eq!(empty_summary["claimed"], 0);
    assert_eq!(empty_summary["success"], true);
    assert!(es.requests_matching("POST", "/_bulk").await.is_empty());

    seed_agent(&db, "agent-1", "One").await;
    insert_outbox(&db.pool, "agents", "agent-1", 10).await;
    let healthy = clean_command()
        .arg("daemon")
        .args(common_args)
        .output()
        .unwrap();
    assert!(healthy.status.success(), "{}", stderr_text(&healthy));
    let healthy_lines = json_lines(&stdout_text(&healthy));
    assert!(healthy_lines
        .iter()
        .any(|line| line["type"] == "fts_search_sync_step"));
    let healthy_summary = healthy_lines
        .iter()
        .find(|line| line["type"] == "fts_search_sync_completed")
        .unwrap();
    assert_eq!(healthy_summary["acknowledged"], 1);
    assert_eq!(healthy_summary["success"], true);
    assert_eq!(count_outbox(&db.pool).await, 0);

    seed_agent(&db, "agent-2", "Two").await;
    insert_outbox(&db.pool, "agents", "agent-2", 10).await;
    fail_bulk.store(true, Ordering::SeqCst);
    let failed = clean_command()
        .arg("daemon")
        .args(common_args)
        .output()
        .unwrap();
    assert_eq!(failed.status.code(), Some(1));
    let failed_lines = json_lines(&stdout_text(&failed));
    let failed_summary = failed_lines
        .iter()
        .find(|line| line["type"] == "fts_search_sync_completed")
        .unwrap();
    assert_eq!(failed_summary["success"], false);
    assert_eq!(failed_summary["failed"], 1);
    assert!(stderr_text(&failed).contains("left failed or dead-letter work"));
    let row = outbox_row(&db.pool, "agents", "agent-2").await;
    assert_eq!(row.attempts, 1);
    assert!(!row.locked);
    assert!(!row.dead);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn cli_dead_letters_lists_rows_and_fails_on_bad_database() {
    let db = TestDatabase::create().await;
    insert_outbox(&db.pool, "agents", "dead-doc", 10).await;
    let outbox = Outbox::new(db.pool.clone(), OutboxConfig::default()).unwrap();
    let claimed = outbox.claim(10).await.unwrap();
    outbox
        .fail_many(&[Failure {
            work: claimed[0].clone(),
            error: "permanent failure".to_string(),
            permanent: true,
        }])
        .await
        .unwrap();

    let listed = clean_command()
        .args(["dead-letters", "--limit", "10", "--database-url", &db.dsn])
        .output()
        .unwrap();
    assert!(listed.status.success(), "{}", stderr_text(&listed));
    let value: Value = serde_json::from_str(stdout_text(&listed).trim()).unwrap();
    assert_eq!(value["type"], "fts_search_dead_letters");
    assert_eq!(value["count"], 1);
    assert_eq!(value["deadLetters"][0]["document_id"], "dead-doc");
    assert_eq!(value["deadLetters"][0]["last_error"], "permanent failure");

    let bad_db = clean_command()
        .args([
            "dead-letters",
            "--database-url",
            "postgres://postgres@127.0.0.1:1/postgres?sslmode=disable",
        ])
        .output()
        .unwrap();
    assert_eq!(bad_db.status.code(), Some(1));
    assert!(stderr_text(&bad_db).contains("connect PostgreSQL"));
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn cli_daemon_sigterm_finishes_inflight_drain_gracefully() {
    let db = TestDatabase::create().await;
    for index in 0..120 {
        seed_agent(&db, &format!("agent-{index:03}"), "Shutdown").await;
        insert_outbox(&db.pool, "agents", &format!("agent-{index:03}"), 10).await;
    }
    let mut targets = HashMap::new();
    targets.insert(
        "test-agents".to_string(),
        vec!["test-agents-v1".to_string()],
    );
    let mut index_entities = HashMap::new();
    index_entities.insert("test-agents-v1".to_string(), Entity::Agents);
    let es = MockElasticsearch::start(sync_handler(
        targets,
        index_entities,
        Arc::new(|request| bulk_success_for(&request.body).with_delay(Duration::from_millis(400))),
    ))
    .await;

    let mut command = tokio::process::Command::from(clean_command());
    for name in [
        "DATABASE_URL",
        "ES_URL",
        "ES_API_KEY",
        "ES_INDEX_NAMESPACE",
        "ES_ALLOW_INSECURE_HTTP",
        "LOBE_NATIVE_TEST_POSTGRES_DSN",
    ] {
        command.env_remove(name);
    }
    let child = command
        .args([
            "daemon",
            "--yes",
            "--skip-readiness-check",
            "--database-url",
            &db.dsn,
            "--elasticsearch-url",
            &es.base_url,
            "--index-namespace",
            "test",
            "--allow-insecure-http",
        ])
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    let pid = child.id().expect("child pid");

    es.wait_for_requests_matching("POST", "/_bulk", 1, Duration::from_secs(10))
        .await;
    let kill = Command::new("kill")
        .args(["-TERM", &pid.to_string()])
        .status()
        .unwrap();
    assert!(kill.success(), "kill -TERM failed");

    let output = tokio::time::timeout(Duration::from_secs(15), child.wait_with_output())
        .await
        .expect("daemon must stop promptly after SIGTERM")
        .unwrap();
    assert!(
        output.status.success(),
        "graceful SIGTERM shutdown must exit 0: {}\n{}",
        String::from_utf8_lossy(&output.stderr),
        String::from_utf8_lossy(&output.stdout)
    );
    let lines = json_lines(&String::from_utf8_lossy(&output.stdout));
    let summary = lines
        .iter()
        .find(|line| line["type"] == "fts_search_sync_completed")
        .expect("completion summary");
    assert_eq!(summary["steps"], 1);
    assert_eq!(summary["claimed"], 100);
    assert_eq!(summary["acknowledged"], 100);
    assert_eq!(summary["success"], true);
    assert_eq!(count_outbox(&db.pool).await, 20);
    assert_eq!(es.requests_matching("POST", "/_bulk").await.len(), 1);
    db.cleanup().await;
}
