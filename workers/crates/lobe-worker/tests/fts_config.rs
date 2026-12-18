mod common;
mod fts_support;

use std::sync::Arc;
use std::time::{Duration, Instant};

use common::{start_worker, test_config};
use fts_support::{
    assert_listener_closed, database_exists, MockElasticsearch, MockResponse, TestDatabase,
};
use lobe_proto::internal::v1 as pb;
use lobe_worker::config::DEFAULT_FTS_MAX_CONCURRENCY;
use lobe_worker::{parse_config, CliOutcome, FtsConfig, WorkerConfig};
use tonic::{Code, Request};

const DB_PASSWORD: &str = "test-db-secret-pw";
const ES_SECRET: &str = "es-secret-api-key";

fn fts_config(database_url: &str, es_url: &str) -> FtsConfig {
    FtsConfig {
        database_url: Some(database_url.to_string()),
        elasticsearch_url: Some(es_url.to_string()),
        elasticsearch_api_key: None,
        index_namespace: Some("test".to_string()),
        allow_insecure_http: true,
    }
}

#[test]
fn fts_config_reads_existing_env_names_and_cli_override() {
    let keys = [
        "DATABASE_URL",
        "ES_URL",
        "ES_API_KEY",
        "ES_INDEX_NAMESPACE",
        "ES_ALLOW_INSECURE_HTTP",
        "LOBE_WORKER_FTS_MAX_CONCURRENCY",
    ];
    let previous: Vec<(&str, Option<String>)> = keys
        .iter()
        .map(|key| (*key, std::env::var(key).ok()))
        .collect();
    for key in keys {
        std::env::remove_var(key);
    }

    let defaults = WorkerConfig::default();
    assert!(!defaults.fts.is_configured());
    assert_eq!(defaults.fts_max_concurrency, DEFAULT_FTS_MAX_CONCURRENCY);
    assert_eq!(defaults.fts_max_concurrency, 2);
    assert!(defaults.fts.missing_required().contains(&"DATABASE_URL"));

    let database_url = format!("postgres://user:{DB_PASSWORD}@localhost:5432/db");
    std::env::set_var("DATABASE_URL", &database_url);
    std::env::set_var("ES_URL", "https://es.example.com:9200");
    std::env::set_var("ES_API_KEY", ES_SECRET);
    std::env::set_var("ES_INDEX_NAMESPACE", "prod");
    std::env::set_var("ES_ALLOW_INSECURE_HTTP", "false");
    std::env::set_var("LOBE_WORKER_FTS_MAX_CONCURRENCY", "3");

    let config = match parse_config(Vec::new()).expect("config should parse") {
        CliOutcome::Run(config) => *config,
        CliOutcome::Help(_) => panic!("expected run configuration, got help"),
    };
    assert_eq!(
        config.fts.database_url.as_deref(),
        Some(database_url.as_str())
    );
    assert_eq!(
        config.fts.elasticsearch_url.as_deref(),
        Some("https://es.example.com:9200")
    );
    assert_eq!(config.fts.elasticsearch_api_key.as_deref(), Some(ES_SECRET));
    assert_eq!(config.fts.index_namespace.as_deref(), Some("prod"));
    assert!(!config.fts.allow_insecure_http);
    assert!(config.fts.is_configured());
    assert!(config.fts.missing_required().is_empty());
    assert_eq!(config.fts_max_concurrency, 3);

    let debug = format!("{:?}", config.fts);
    assert!(!debug.contains(DB_PASSWORD), "Debug leaked DSN: {debug}");
    assert!(!debug.contains(ES_SECRET), "Debug leaked API key: {debug}");

    std::env::set_var("ES_ALLOW_INSECURE_HTTP", "true");
    let insecure = match parse_config(Vec::new()).expect("config should parse") {
        CliOutcome::Run(config) => *config,
        CliOutcome::Help(_) => panic!("expected run configuration, got help"),
    };
    assert!(insecure.fts.allow_insecure_http);
    std::env::remove_var("ES_API_KEY");
    let no_key = match parse_config(Vec::new()).expect("insecure config should parse") {
        CliOutcome::Run(config) => *config,
        CliOutcome::Help(_) => panic!("expected run configuration, got help"),
    };
    assert!(no_key.fts.missing_required().is_empty());

    std::env::set_var("ES_ALLOW_INSECURE_HTTP", "false");
    let key_required = match parse_config(Vec::new()).expect("config should parse") {
        CliOutcome::Run(config) => *config,
        CliOutcome::Help(_) => panic!("expected run configuration, got help"),
    };
    assert_eq!(key_required.fts.missing_required(), vec!["ES_API_KEY"]);

    let cli = match parse_config(["--fts-max-concurrency".to_owned(), "5".to_owned()])
        .expect("CLI config should parse")
    {
        CliOutcome::Run(config) => *config,
        CliOutcome::Help(_) => panic!("expected run configuration, got help"),
    };
    assert_eq!(cli.fts_max_concurrency, 5);

    let zero_error = match parse_config(["--fts-max-concurrency".to_owned(), "0".to_owned()]) {
        Err(error) => error,
        Ok(_) => panic!("zero FTS concurrency must be rejected"),
    };
    assert!(zero_error.contains("fts_max_concurrency"));

    let help = match parse_config(["--help".to_owned()]).expect("help should parse") {
        CliOutcome::Help(help) => help,
        CliOutcome::Run(_) => panic!("expected help output"),
    };
    assert!(help.contains("--fts-max-concurrency"));
    assert!(help.contains("DATABASE_URL"));

    for (key, value) in previous {
        match value {
            Some(value) => std::env::set_var(key, value),
            None => std::env::remove_var(key),
        }
    }
}

#[tokio::test]
async fn lazy_fts_initialization_maps_missing_config_and_db_failures() {
    let partial = WorkerConfig {
        fts: FtsConfig {
            database_url: Some("postgres://postgres@127.0.0.1:1/postgres".to_string()),
            ..FtsConfig::default()
        },
        ..test_config()
    };
    let (server, mut client) = start_worker(partial).await;
    let incomplete = client
        .fts_sync_drain(Request::new(pb::FtsSyncDrainRequest {
            claim_limit: None,
            request_options: None,
        }))
        .await
        .expect_err("partial FTS config must fail");
    assert_eq!(incomplete.code(), Code::FailedPrecondition);
    assert!(incomplete.message().contains("incomplete"));
    assert!(incomplete.message().contains("ES_URL"));
    assert!(!incomplete.message().contains("postgres"));
    let tokens = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_string(),
            texts: vec!["still healthy".to_string()],
            request_options: None,
        }))
        .await
        .expect("non-FTS RPC should work with partial FTS config");
    assert_eq!(tokens.into_inner().items.len(), 1);
    server.shutdown().await.expect("shutdown should succeed");

    let invalid_es = WorkerConfig {
        fts: FtsConfig {
            database_url: Some("postgres://postgres@127.0.0.1:1/postgres".to_string()),
            elasticsearch_url: Some("ftp://127.0.0.1:9200".to_string()),
            elasticsearch_api_key: None,
            index_namespace: Some("test".to_string()),
            allow_insecure_http: true,
        },
        ..test_config()
    };
    let (server, mut client) = start_worker(invalid_es).await;
    let invalid = client
        .fts_sync_status(Request::new(pb::FtsSyncStatusRequest {
            request_options: None,
        }))
        .await
        .expect_err("invalid Elasticsearch config must fail");
    assert_eq!(invalid.code(), Code::FailedPrecondition);
    assert!(invalid.message().contains("Elasticsearch"));
    server.shutdown().await.expect("shutdown should succeed");

    let unreachable = WorkerConfig {
        fts: FtsConfig {
            database_url: Some(format!(
                "postgres://postgres:{DB_PASSWORD}@127.0.0.1:1/postgres?sslmode=disable"
            )),
            elasticsearch_url: Some("http://127.0.0.1:1".to_string()),
            elasticsearch_api_key: None,
            index_namespace: Some("test".to_string()),
            allow_insecure_http: true,
        },
        ..test_config()
    };
    let (server, mut client) = start_worker(unreachable).await;
    let unavailable = client
        .fts_reindex_status(Request::new(pb::FtsReindexStatusRequest {
            request_options: None,
        }))
        .await
        .expect_err("unreachable database must fail");
    assert_eq!(unavailable.code(), Code::Unavailable);
    assert!(unavailable.message().contains("database is unavailable"));
    assert!(!unavailable.message().contains(DB_PASSWORD));
    assert!(!unavailable.message().contains("postgres"));
    assert!(!unavailable.message().contains("127.0.0.1"));
    assert!(!unavailable.message().contains('/'));

    // A failed initialization is not cached; a later bounded attempt retries.
    let retried = client
        .fts_reindex_status(Request::new(pb::FtsReindexStatusRequest {
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(50),
            }),
        }))
        .await
        .expect_err("retry against unreachable database should time out");
    assert_eq!(retried.code(), Code::DeadlineExceeded);
    let tokens = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_string(),
            texts: vec!["still healthy after failed init".to_string()],
            request_options: None,
        }))
        .await
        .expect("non-FTS RPC should work after failed FTS initialization");
    assert_eq!(tokens.into_inner().items.len(), 1);
    server.shutdown().await.expect("shutdown should succeed");
}

async fn wait_for_backends(db: &TestDatabase, expected: i64, timeout: Duration) {
    let deadline = Instant::now() + timeout;
    loop {
        let count = db.active_backends().await;
        if count == expected {
            return;
        }
        assert!(
            Instant::now() < deadline,
            "timed out waiting for {expected} backends on {}, saw {count}",
            db.db_name
        );
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn graceful_shutdown_closes_fts_pool_and_cleans_up_resources() {
    let db = TestDatabase::create().await;
    // Close the fixture pool so only the worker holds connections.
    db.pool.close().await;
    wait_for_backends(&db, 0, Duration::from_secs(2)).await;

    let es = MockElasticsearch::start(Arc::new(|_request| MockResponse::not_found())).await;
    let es_addr = es.addr;
    let config = WorkerConfig {
        fts: fts_config(&db.dsn, &es.base_url),
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;
    let worker_addr = server.addr();

    let reindex = client
        .fts_reindex_status(Request::new(pb::FtsReindexStatusRequest {
            request_options: None,
        }))
        .await
        .expect_err("404 Elasticsearch should fail reindex status");
    assert_eq!(reindex.code(), Code::Unavailable);

    let status = client
        .fts_sync_status(Request::new(pb::FtsSyncStatusRequest {
            request_options: None,
        }))
        .await
        .expect("status should return in-band readiness")
        .into_inner();
    assert!(!status.ready);
    assert!(
        db.active_backends().await > 0,
        "FTS RPC should have opened PostgreSQL connections"
    );

    server.shutdown().await.expect("shutdown should succeed");
    wait_for_backends(&db, 0, Duration::from_secs(2)).await;
    assert_listener_closed(worker_addr).await;

    drop(es);
    assert_listener_closed(es_addr).await;
    assert!(
        common::temp_entries_for_current_process().is_empty(),
        "FTS tests must not leak temporary directories"
    );
    assert!(
        common::child_media_processes().is_empty(),
        "FTS tests must not leave child processes"
    );

    let db_name = db.db_name.clone();
    let admin_dsn = db.admin_dsn.clone();
    db.cleanup().await;
    assert!(
        !database_exists(&admin_dsn, &db_name).await,
        "temporary database {db_name} must be dropped"
    );
}
