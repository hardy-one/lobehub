#![allow(dead_code)]

use std::collections::HashMap;
use std::net::SocketAddr;
use std::str::FromStr;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;
use std::time::Duration;

use lobe_fts_sync::mappings::mapping_properties;
use lobe_fts_sync::Entity;
use serde_json::{json, Map, Value};
use sqlx::postgres::PgConnectOptions;
use sqlx::{PgPool, Row};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::{watch, Mutex};

static DB_COUNTER: AtomicU64 = AtomicU64::new(0);

// Reuses the lobe-fts-sync PG17 fixture verbatim (fts_search_sync_* tables plus the 14
// projection source tables and the capture GIN index).
const FIXTURE_SCHEMA: &str = include_str!("../../../lobe-fts-sync/tests/fixtures/fts_schema.sql");

pub struct TestDatabase {
    pub db_name: String,
    pub dsn: String,
    pub pool: PgPool,
    pub admin_dsn: String,
    cleaned: bool,
}

fn docker_postgres_secret() -> Option<String> {
    let output = std::process::Command::new("docker")
        .args([
            "inspect",
            "lobe-postgres",
            "--format",
            "{{range .Config.Env}}{{println .}}{{end}}",
        ])
        .output()
        .ok()?;
    if !output.status.success() {
        return None;
    }
    for line in String::from_utf8_lossy(&output.stdout).lines() {
        if let Some(value) = line.strip_prefix("POSTGRES_PASSWORD=") {
            if !value.is_empty() {
                return Some(value.to_string());
            }
        }
    }
    None
}

fn percent_encode_userinfo(value: &str) -> String {
    let mut encoded = String::with_capacity(value.len());
    for byte in value.bytes() {
        let character = byte as char;
        if character.is_ascii_alphanumeric() || matches!(character, '-' | '_' | '.' | '~') {
            encoded.push(character);
        } else {
            encoded.push_str(&format!("%{byte:02X}"));
        }
    }
    encoded
}

fn dsn_with_secret(base: &str, secret: Option<&str>) -> String {
    let Some(secret) = secret else {
        return base.to_string();
    };
    let (scheme, rest) = base.split_once("://").unwrap_or(("", base));
    let (authority, tail) = match rest.find('/') {
        Some(position) => (&rest[..position], &rest[position..]),
        None => (rest, ""),
    };
    let (userinfo, host) = authority.split_once('@').unwrap_or(("", authority));
    let user = userinfo.split(':').next().unwrap_or(userinfo);
    format!(
        "{scheme}://{user}:{}@{host}{tail}",
        percent_encode_userinfo(secret)
    )
}

fn dsn_with_database(dsn: &str, database: &str) -> String {
    let (scheme, rest) = dsn.split_once("://").unwrap_or(("", dsn));
    let (authority, tail) = match rest.find('/') {
        Some(position) => (&rest[..position], &rest[position..]),
        None => (rest, ""),
    };
    let query = tail
        .split_once('?')
        .map(|(_, query)| format!("?{query}"))
        .unwrap_or_default();
    format!("{scheme}://{authority}/{database}{query}")
}

async fn connect_admin() -> (PgPool, String) {
    let base = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable";
    let mut candidates: Vec<String> = Vec::new();
    if let Ok(explicit) = std::env::var("LOBE_NATIVE_TEST_POSTGRES_DSN") {
        if !explicit.trim().is_empty() {
            candidates.push(explicit);
        }
    }
    candidates.push(dsn_with_secret(base, None));
    if let Ok(secret) = std::env::var("POSTGRES_PASSWORD") {
        if !secret.is_empty() {
            candidates.push(dsn_with_secret(base, Some(&secret)));
        }
    }
    if let Some(secret) = docker_postgres_secret() {
        candidates.push(dsn_with_secret(base, Some(&secret)));
    }

    let mut last_error = None;
    for dsn in candidates {
        let options = PgConnectOptions::from_str(&dsn).expect("valid admin postgres URL");
        match sqlx::postgres::PgPoolOptions::new()
            .max_connections(2)
            .acquire_timeout(Duration::from_secs(5))
            .connect_with(options)
            .await
        {
            Ok(pool) => return (pool, dsn),
            Err(error) => last_error = Some(error),
        }
    }
    panic!(
        "could not connect to PostgreSQL 17 admin database: {}",
        last_error
            .map(|error| error.to_string())
            .unwrap_or_else(|| "no candidate DSN".to_string())
    );
}

pub async fn database_exists(admin_dsn: &str, db_name: &str) -> bool {
    let Ok(pool) = sqlx::postgres::PgPoolOptions::new()
        .max_connections(1)
        .acquire_timeout(Duration::from_secs(5))
        .connect(admin_dsn)
        .await
    else {
        return false;
    };
    let exists: bool =
        sqlx::query_scalar("SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)")
            .bind(db_name)
            .fetch_one(&pool)
            .await
            .expect("query pg_database");
    pool.close().await;
    exists
}

impl TestDatabase {
    pub async fn create_empty() -> Self {
        let (admin_pool, admin_dsn) = connect_admin().await;
        let version_num: i32 =
            sqlx::query_scalar("SELECT current_setting('server_version_num')::int")
                .fetch_one(&admin_pool)
                .await
                .expect("query PostgreSQL version");
        assert!(
            version_num >= 170000,
            "PostgreSQL 17+ required, got server_version_num={version_num}"
        );

        let counter = DB_COUNTER.fetch_add(1, Ordering::SeqCst);
        let nanos = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .expect("system clock")
            .as_nanos();
        let db_name = format!(
            "lobe_native_worker_fts_test_{}_{}_{}",
            std::process::id(),
            counter,
            nanos
        );
        sqlx::query(&format!("CREATE DATABASE \"{db_name}\" TEMPLATE template0"))
            .execute(&admin_pool)
            .await
            .unwrap_or_else(|error| panic!("create temporary database {db_name}: {error}"));
        admin_pool.close().await;

        let dsn = dsn_with_database(&admin_dsn, &db_name);
        let options = PgConnectOptions::from_str(&dsn).expect("valid test postgres URL");
        let pool = sqlx::postgres::PgPoolOptions::new()
            .max_connections(12)
            .acquire_timeout(Duration::from_secs(10))
            .connect_with(options)
            .await
            .unwrap_or_else(|error| panic!("connect temporary database {db_name}: {error}"));
        Self {
            db_name,
            dsn,
            pool,
            admin_dsn,
            cleaned: false,
        }
    }

    pub async fn create() -> Self {
        let database = Self::create_empty().await;
        database.apply_fixture_schema().await;
        database
    }

    pub async fn apply_fixture_schema(&self) {
        sqlx::raw_sql(FIXTURE_SCHEMA)
            .execute(&self.pool)
            .await
            .expect("apply fts_schema.sql fixture");
    }

    /// Counts connections to this temporary database from the admin database.
    pub async fn active_backends(&self) -> i64 {
        let pool = sqlx::postgres::PgPoolOptions::new()
            .max_connections(1)
            .acquire_timeout(Duration::from_secs(5))
            .connect(&self.admin_dsn)
            .await
            .expect("connect admin database");
        let count: i64 = sqlx::query_scalar(
            "SELECT count(*)::bigint FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()",
        )
        .bind(&self.db_name)
        .fetch_one(&pool)
        .await
        .expect("count backends");
        pool.close().await;
        count
    }

    pub async fn cleanup(mut self) {
        self.pool.close().await;
        let admin_pool = sqlx::postgres::PgPoolOptions::new()
            .max_connections(1)
            .acquire_timeout(Duration::from_secs(5))
            .connect(&self.admin_dsn)
            .await
            .expect("connect admin database for cleanup");
        let _ = sqlx::query(
            "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()",
        )
        .bind(&self.db_name)
        .execute(&admin_pool)
        .await;
        sqlx::query(&format!(
            "DROP DATABASE IF EXISTS \"{}\"",
            self.db_name.replace('"', "\"\"")
        ))
        .execute(&admin_pool)
        .await
        .unwrap_or_else(|error| panic!("drop temporary database {}: {error}", self.db_name));
        admin_pool.close().await;
        assert!(
            !database_exists(&self.admin_dsn, &self.db_name).await,
            "temporary database {} should be dropped",
            self.db_name
        );
        println!(
            "[lobe-worker fts test] dropped temporary database {}",
            self.db_name
        );
        self.cleaned = true;
    }
}

impl Drop for TestDatabase {
    fn drop(&mut self) {
        if self.cleaned {
            return;
        }
        let admin_dsn = self.admin_dsn.clone();
        let db_name = self.db_name.clone();
        let _ = std::thread::spawn(move || {
            if let Ok(runtime) = tokio::runtime::Builder::new_current_thread()
                .enable_all()
                .build()
            {
                runtime.block_on(async move {
                    if let Ok(pool) = sqlx::postgres::PgPoolOptions::new()
                        .max_connections(1)
                        .acquire_timeout(Duration::from_secs(5))
                        .connect(&admin_dsn)
                        .await
                    {
                        let _ = sqlx::query(
                            "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()",
                        )
                        .bind(&db_name)
                        .execute(&pool)
                        .await;
                        let _ = sqlx::query(&format!(
                            "DROP DATABASE IF EXISTS \"{}\"",
                            db_name.replace('"', "\"\"")
                        ))
                        .execute(&pool)
                        .await;
                        println!(
                            "[lobe-worker fts test] dropped temporary database {db_name} (drop guard)"
                        );
                        pool.close().await;
                    }
                });
            }
        })
        .join();
    }
}

#[derive(Debug, Clone)]
pub struct RecordedRequest {
    pub method: String,
    pub path: String,
    pub headers: HashMap<String, String>,
    pub body: String,
}

#[derive(Debug, Clone)]
pub struct MockResponse {
    pub status: u16,
    pub body: Value,
    pub delay: Option<Duration>,
}

impl MockResponse {
    pub fn json(status: u16, body: Value) -> Self {
        Self {
            status,
            body,
            delay: None,
        }
    }

    pub fn acknowledged() -> Self {
        Self::json(200, json!({ "acknowledged": true }))
    }

    pub fn not_found() -> Self {
        Self::json(
            404,
            json!({ "error": { "type": "index_not_found_exception" } }),
        )
    }

    pub fn with_delay(mut self, delay: Duration) -> Self {
        self.delay = Some(delay);
        self
    }
}

pub type MockHandler = Arc<dyn Fn(&RecordedRequest) -> MockResponse + Send + Sync>;
pub type BulkHandler = Arc<dyn Fn(&RecordedRequest) -> MockResponse + Send + Sync>;

pub struct MockElasticsearch {
    pub addr: SocketAddr,
    pub base_url: String,
    requests: Arc<Mutex<Vec<RecordedRequest>>>,
    shutdown: Option<watch::Sender<bool>>,
}

impl MockElasticsearch {
    pub async fn start(handler: MockHandler) -> Self {
        let listener = TcpListener::bind("127.0.0.1:0")
            .await
            .expect("bind mock Elasticsearch");
        let addr: SocketAddr = listener.local_addr().expect("mock address");
        let requests: Arc<Mutex<Vec<RecordedRequest>>> = Arc::new(Mutex::new(Vec::new()));
        let (shutdown, mut shutdown_rx) = watch::channel(false);
        let requests_handle = Arc::clone(&requests);
        tokio::spawn(async move {
            loop {
                tokio::select! {
                    _ = shutdown_rx.changed() => break,
                    accepted = listener.accept() => {
                        let Ok((mut socket, _)) = accepted else { break; };
                        let handler = Arc::clone(&handler);
                        let requests = Arc::clone(&requests_handle);
                        tokio::spawn(async move {
                            let Some(request) = read_http_request(&mut socket).await else { return; };
                            requests.lock().await.push(request.clone());
                            let response = handler(&request);
                            if let Some(delay) = response.delay {
                                tokio::time::sleep(delay).await;
                            }
                            write_http_response(&mut socket, &request.method, &response).await;
                        });
                    }
                }
            }
        });
        Self {
            addr,
            base_url: format!("http://{addr}"),
            requests,
            shutdown: Some(shutdown),
        }
    }

    pub async fn requests_matching(
        &self,
        method: &str,
        path_contains: &str,
    ) -> Vec<RecordedRequest> {
        self.requests
            .lock()
            .await
            .iter()
            .filter(|request| request.method == method && request.path.contains(path_contains))
            .cloned()
            .collect()
    }

    pub async fn wait_for_requests_matching(
        &self,
        method: &str,
        path_contains: &str,
        count: usize,
        timeout: Duration,
    ) -> Vec<RecordedRequest> {
        let deadline = tokio::time::Instant::now() + timeout;
        loop {
            let matched = self.requests_matching(method, path_contains).await;
            if matched.len() >= count {
                return matched;
            }
            assert!(
                tokio::time::Instant::now() < deadline,
                "timed out waiting for {count} {method} requests matching {path_contains}; saw {}",
                matched.len()
            );
            tokio::time::sleep(Duration::from_millis(10)).await;
        }
    }
}

impl Drop for MockElasticsearch {
    fn drop(&mut self) {
        if let Some(shutdown) = self.shutdown.take() {
            let _ = shutdown.send(true);
        }
    }
}

pub async fn assert_listener_closed(addr: SocketAddr) {
    let deadline = tokio::time::Instant::now() + Duration::from_secs(2);
    loop {
        let result =
            tokio::time::timeout(Duration::from_millis(100), TcpStream::connect(addr)).await;
        if result.is_err() || result.unwrap().is_err() {
            return;
        }
        assert!(
            tokio::time::Instant::now() < deadline,
            "listener {addr} should be closed"
        );
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
}

async fn read_http_request(socket: &mut TcpStream) -> Option<RecordedRequest> {
    let mut buffer = Vec::new();
    let mut chunk = [0u8; 8192];
    let header_end;
    loop {
        let read = socket.read(&mut chunk).await.ok()?;
        if read == 0 {
            return None;
        }
        buffer.extend_from_slice(&chunk[..read]);
        if let Some(position) = buffer.windows(4).position(|window| window == b"\r\n\r\n") {
            header_end = position + 4;
            break;
        }
        if buffer.len() > 1024 * 1024 {
            return None;
        }
    }
    let head = String::from_utf8_lossy(&buffer[..header_end - 4]).to_string();
    let mut lines = head.split("\r\n");
    let request_line = lines.next()?;
    let mut parts = request_line.split_whitespace();
    let method = parts.next()?.to_string();
    let path = parts.next()?.to_string();
    let mut headers = HashMap::new();
    for line in lines {
        if let Some((name, value)) = line.split_once(':') {
            headers.insert(name.trim().to_ascii_lowercase(), value.trim().to_string());
        }
    }
    let content_length: usize = headers
        .get("content-length")
        .and_then(|value| value.parse().ok())
        .unwrap_or(0);
    let mut body = buffer[header_end..].to_vec();
    while body.len() < content_length {
        let read = socket.read(&mut chunk).await.ok()?;
        if read == 0 {
            break;
        }
        body.extend_from_slice(&chunk[..read]);
    }
    body.truncate(content_length);
    Some(RecordedRequest {
        method,
        path,
        headers,
        body: String::from_utf8_lossy(&body).to_string(),
    })
}

async fn write_http_response(socket: &mut TcpStream, method: &str, response: &MockResponse) {
    let payload = if method == "HEAD" {
        String::new()
    } else {
        response.body.to_string()
    };
    let bytes = payload.as_bytes();
    let head = format!(
        "HTTP/1.1 {} {}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
        response.status,
        reason_phrase(response.status),
        bytes.len()
    );
    let _ = socket.write_all(head.as_bytes()).await;
    if !bytes.is_empty() {
        let _ = socket.write_all(bytes).await;
    }
    let _ = socket.shutdown().await;
}

fn reason_phrase(status: u16) -> &'static str {
    match status {
        200 => "OK",
        201 => "Created",
        204 => "No Content",
        400 => "Bad Request",
        404 => "Not Found",
        409 => "Conflict",
        429 => "Too Many Requests",
        500 => "Internal Server Error",
        503 => "Service Unavailable",
        _ => "Status",
    }
}

fn percent_decode(value: &str) -> String {
    let bytes = value.as_bytes();
    let mut decoded = Vec::with_capacity(bytes.len());
    let mut index = 0;
    while index < bytes.len() {
        if bytes[index] == b'%' && index + 2 < bytes.len() {
            if let Ok(hex) = std::str::from_utf8(&bytes[index + 1..index + 3]) {
                if let Ok(byte) = u8::from_str_radix(hex, 16) {
                    decoded.push(byte);
                    index += 3;
                    continue;
                }
            }
        }
        decoded.push(bytes[index]);
        index += 1;
    }
    String::from_utf8_lossy(&decoded).to_string()
}

fn path_without_query(path: &str) -> &str {
    path.split('?').next().unwrap_or(path)
}

/// Builds a mock Elasticsearch handler for incremental sync requests: alias lookups, generation
/// wildcard expansion, mappings, and bulk.
pub fn sync_handler(
    targets_by_alias: HashMap<String, Vec<String>>,
    index_entities: HashMap<String, Entity>,
    bulk: BulkHandler,
) -> MockHandler {
    let index_properties: HashMap<String, Value> = index_entities
        .iter()
        .map(|(index, entity)| (index.clone(), Value::Object(mapping_properties(*entity))))
        .collect();
    let targets_by_alias = Arc::new(targets_by_alias);
    let index_properties = Arc::new(index_properties);
    Arc::new(move |request| {
        let path = path_without_query(&request.path);
        if request.method == "POST" && path == "/_bulk" {
            return bulk(request);
        }
        if request.method == "GET" && path.starts_with("/_alias/") {
            let aliases = percent_decode(&path["/_alias/".len()..]);
            let mut body = Map::new();
            for alias in aliases.split(',').filter(|alias| !alias.is_empty()) {
                let Some(targets) = targets_by_alias.get(alias) else {
                    return MockResponse::not_found();
                };
                for (position, target) in targets.iter().enumerate() {
                    let entry = body
                        .entry(target.clone())
                        .or_insert_with(|| json!({ "aliases": {} }));
                    entry["aliases"][alias] = json!({
                        "is_write_index": position == 0,
                    });
                }
            }
            return MockResponse::json(200, Value::Object(body));
        }
        if request.method == "GET" && request.path.contains("/_alias?") {
            let segment = path
                .trim_start_matches('/')
                .split("/_alias")
                .next()
                .unwrap_or("");
            let patterns = percent_decode(segment);
            let mut body = Map::new();
            for pattern in patterns.split(',').filter(|pattern| !pattern.is_empty()) {
                let alias = pattern.strip_suffix("-v*").unwrap_or(pattern);
                if let Some(targets) = targets_by_alias.get(alias) {
                    for target in targets {
                        body.insert(target.clone(), json!({ "aliases": { alias: {} } }));
                    }
                }
            }
            return MockResponse::json(200, Value::Object(body));
        }
        if request.method == "GET" && path.ends_with("/_mapping") {
            let indexes = percent_decode(
                path.trim_start_matches('/')
                    .strip_suffix("/_mapping")
                    .unwrap_or(""),
            );
            let mut body = Map::new();
            for index in indexes.split(',').filter(|index| !index.is_empty()) {
                let Some(properties) = index_properties.get(index) else {
                    return MockResponse::not_found();
                };
                body.insert(
                    index.to_string(),
                    json!({ "mappings": { "properties": properties } }),
                );
            }
            return MockResponse::json(200, Value::Object(body));
        }
        MockResponse::json(
            404,
            json!({ "error": format!("unhandled mock request {} {}", request.method, request.path) }),
        )
    })
}

/// Per-action success response builder for a mock bulk body: one status per NDJSON action.
pub fn bulk_success_for(body: &str) -> MockResponse {
    let action_count = ndjson_action_count(body);
    let items: Vec<Value> = (0..action_count)
        .map(|_| json!({ "index": { "status": 200 } }))
        .collect();
    MockResponse::json(200, json!({ "errors": false, "items": items }))
}

pub fn ndjson_action_count(body: &str) -> usize {
    let lines: Vec<&str> = body.lines().collect();
    let mut count = 0;
    let mut index = 0;
    while index < lines.len() {
        if lines[index].trim().is_empty() {
            index += 1;
            continue;
        }
        count += 1;
        index += 2;
    }
    count
}

pub fn parse_bulk_actions(body: &str) -> Vec<(Value, Value)> {
    let lines: Vec<&str> = body.lines().collect();
    let mut actions = Vec::new();
    let mut index = 0;
    while index + 1 < lines.len() {
        let metadata: Value = serde_json::from_str(lines[index]).expect("bulk action JSON");
        let document: Value = serde_json::from_str(lines[index + 1]).expect("bulk document JSON");
        actions.push((metadata, document));
        index += 2;
    }
    actions
}

pub async fn insert_outbox(pool: &PgPool, entity: &str, document_id: &str, priority: i16) -> i64 {
    sqlx::query_scalar(
        "INSERT INTO fts_search_sync_outbox (entity, document_id, priority) VALUES ($1, $2, $3) RETURNING revision",
    )
    .bind(entity)
    .bind(document_id)
    .bind(priority)
    .fetch_one(pool)
    .await
    .expect("insert outbox row")
}

pub async fn insert_dead_letter(pool: &PgPool, entity: &str, document_id: &str) -> i64 {
    sqlx::query_scalar(
        "INSERT INTO fts_search_sync_outbox (entity, document_id, priority, attempts, dead_at, last_error) \
         VALUES ($1, $2, 10, 3, now(), 'permanent fixture failure') RETURNING revision",
    )
    .bind(entity)
    .bind(document_id)
    .fetch_one(pool)
    .await
    .expect("insert dead-letter row")
}

pub async fn count_outbox(pool: &PgPool) -> i64 {
    sqlx::query_scalar("SELECT count(*)::bigint FROM fts_search_sync_outbox")
        .fetch_one(pool)
        .await
        .expect("count outbox rows")
}

pub async fn outbox_state(pool: &PgPool, entity: &str, document_id: &str) -> (bool, i32, String) {
    let row = sqlx::query(
        "SELECT dead_at IS NOT NULL AS dead, attempts, COALESCE(last_error, '') AS last_error \
         FROM fts_search_sync_outbox WHERE entity = $1 AND document_id = $2",
    )
    .bind(entity)
    .bind(document_id)
    .fetch_one(pool)
    .await
    .expect("fetch outbox row");
    (row.get("dead"), row.get("attempts"), row.get("last_error"))
}
