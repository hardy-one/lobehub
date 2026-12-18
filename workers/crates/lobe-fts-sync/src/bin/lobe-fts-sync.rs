use std::process::ExitCode;
use std::sync::Arc;
use std::time::Duration;

use clap::{Args, CommandFactory, Parser, Subcommand};
use lobe_fts_sync::{
    config::FTS_SEARCH_SYNC_BULK_MAX_BYTES, ElasticsearchClient, ElasticsearchConfig, Entity,
    Outbox, PgProjectionSource, PromoteOptions, ReindexApplyOptions, ReindexService, SyncConfig,
    SyncRunner, SyncService,
};
use serde_json::{json, Value};
use sqlx::postgres::PgPoolOptions;
use tokio::sync::watch;
use uuid::Uuid;

#[derive(Debug, Parser)]
#[command(
    name = "lobe-fts-sync",
    version,
    about = "LobeHub native full-text search outbox consumer and reindex CLI",
    long_about = "Consumes PostgreSQL fts_search_sync_outbox rows and projects documents into every \
live Elasticsearch generation, or runs full reindex generation operations. pg_search is not a \
projection sink in LobeHub: it is an inline PostgreSQL BM25 index."
)]
struct Cli {
    #[command(subcommand)]
    command: Command,
}

#[derive(Debug, Subcommand)]
enum Command {
    /// Consume the PostgreSQL outbox and project changes into Elasticsearch
    Daemon(DaemonArgs),
    /// Manage full reindex generations (apply, promote, retire, status)
    Reindex {
        #[command(subcommand)]
        action: ReindexAction,
    },
    /// List dead-letter outbox rows
    DeadLetters(DeadLettersArgs),
}

#[derive(Debug, Clone, Args)]
struct RuntimeArgs {
    /// PostgreSQL connection string (defaults to DATABASE_URL)
    #[arg(long)]
    database_url: Option<String>,
    /// Elasticsearch base URL (defaults to ES_URL)
    #[arg(long)]
    elasticsearch_url: Option<String>,
    /// Elasticsearch API key (defaults to ES_API_KEY)
    #[arg(long)]
    elasticsearch_api_key: Option<String>,
    /// Elasticsearch index namespace (defaults to ES_INDEX_NAMESPACE)
    #[arg(long)]
    index_namespace: Option<String>,
    /// Allow plaintext HTTP to a non-loopback host and no API key (defaults to ES_ALLOW_INSECURE_HTTP)
    #[arg(long)]
    allow_insecure_http: bool,
    /// Per-request Elasticsearch timeout in milliseconds
    #[arg(long, default_value_t = 20_000)]
    request_timeout_ms: u64,
}

#[derive(Debug, Args)]
struct DaemonArgs {
    #[command(flatten)]
    runtime: RuntimeArgs,
    /// Run one bounded drain step and exit
    #[arg(long, conflicts_with = "max_steps")]
    once: bool,
    /// Maximum drain steps for a bounded run; omit for continuous daemon mode
    #[arg(long, value_parser = parse_positive_usize)]
    max_steps: Option<usize>,
    /// Idle poll interval in seconds
    #[arg(long, default_value_t = 1, value_parser = parse_positive_u64)]
    interval_seconds: u64,
    /// Maximum outbox rows claimed per drain (1..=100)
    #[arg(long, default_value_t = 100, value_parser = parse_positive_usize)]
    claim_limit: usize,
    /// Hard cap on concurrent Elasticsearch bulk requests (1..=2)
    #[arg(long, default_value_t = 2, value_parser = parse_positive_usize)]
    max_concurrent_bulk_requests: usize,
    /// Confirm running the outbox consumer (required)
    #[arg(long)]
    yes: bool,
    /// Skip startup capture-infrastructure and alias readiness checks
    #[arg(long)]
    skip_readiness_check: bool,
}

#[derive(Debug, Subcommand)]
enum ReindexAction {
    /// Create/validate physical generation(s), backfill from PostgreSQL, and ensure aliases
    Apply(ReindexApplyArgs),
    /// Atomically move an alias to a validated, idle generation
    Promote(ReindexPromoteArgs),
    /// Close detached older generations after the declared generation is live
    Retire(ReindexRetireArgs),
    /// Inspect aliases, generations, and outbox lag
    Status(ReindexStatusArgs),
}

#[derive(Debug, Args)]
struct ReindexApplyArgs {
    #[command(flatten)]
    runtime: RuntimeArgs,
    /// Entity to reindex; repeat for multiple (defaults to all entities)
    #[arg(long = "entity", value_name = "ENTITY", value_parser = parse_entity)]
    entities: Vec<Entity>,
    /// UUID for a same-schema rebuild generation name <alias>-v<n>-r<uuid>
    #[arg(long, value_parser = parse_uuid)]
    run_id: Option<Uuid>,
    /// Source scan batch size (1..=1000)
    #[arg(long, default_value_t = 100, value_parser = parse_positive_usize)]
    batch_size: usize,
    /// Maximum bulk request bytes (default 50 MiB; capped at 50 MiB)
    #[arg(long, default_value_t = FTS_SEARCH_SYNC_BULK_MAX_BYTES, value_parser = parse_positive_usize)]
    bulk_max_bytes: usize,
    /// Retry transient bulk failures up to this many times
    #[arg(long, default_value_t = 4)]
    max_request_retries: u32,
    /// Base retry delay in milliseconds
    #[arg(long, default_value_t = 500)]
    retry_base_delay_ms: u64,
    /// Confirm mutating behavior (required)
    #[arg(long)]
    yes: bool,
}

#[derive(Debug, Args)]
struct ReindexPromoteArgs {
    #[command(flatten)]
    runtime: RuntimeArgs,
    /// Entity to promote; repeat for multiple (required)
    #[arg(long = "entity", value_name = "ENTITY", value_parser = parse_entity)]
    entities: Vec<Entity>,
    /// Target schema version (defaults to the declared version)
    #[arg(long, value_parser = parse_positive_u32)]
    version: Option<u32>,
    /// Exact physical generation to promote
    #[arg(long)]
    generation: Option<String>,
    /// Confirm mutating behavior (required)
    #[arg(long)]
    yes: bool,
}

#[derive(Debug, Args)]
struct ReindexRetireArgs {
    #[command(flatten)]
    runtime: RuntimeArgs,
    /// Entity to retire old generations for; repeat for multiple (required)
    #[arg(long = "entity", value_name = "ENTITY", value_parser = parse_entity)]
    entities: Vec<Entity>,
    /// Confirm mutating behavior (required)
    #[arg(long)]
    yes: bool,
}

#[derive(Debug, Args)]
struct ReindexStatusArgs {
    #[command(flatten)]
    runtime: RuntimeArgs,
    /// Restrict status output to selected entities (defaults to all)
    #[arg(long = "entity", value_name = "ENTITY", value_parser = parse_entity)]
    entities: Vec<Entity>,
}

#[derive(Debug, Args)]
struct DeadLettersArgs {
    #[command(flatten)]
    runtime: RuntimeArgs,
    /// Maximum dead-letter rows to return (default 100)
    #[arg(long, default_value_t = 100, value_parser = parse_positive_usize)]
    limit: usize,
}

fn parse_entity(value: &str) -> std::result::Result<Entity, String> {
    value
        .parse::<Entity>()
        .map_err(|_| format!("--entity names an unknown search entity: {value}"))
}

fn parse_uuid(value: &str) -> std::result::Result<Uuid, String> {
    Uuid::parse_str(value).map_err(|_| format!("--run-id must be a UUID: {value}"))
}

fn parse_positive_usize(value: &str) -> std::result::Result<usize, String> {
    let parsed: usize = value
        .parse()
        .map_err(|_| format!("must be a positive integer: {value}"))?;
    if parsed == 0 {
        return Err("must be a positive integer".to_string());
    }
    Ok(parsed)
}

fn parse_positive_u64(value: &str) -> std::result::Result<u64, String> {
    let parsed: u64 = value
        .parse()
        .map_err(|_| format!("must be a positive integer: {value}"))?;
    if parsed == 0 {
        return Err("must be a positive integer".to_string());
    }
    Ok(parsed)
}

fn parse_positive_u32(value: &str) -> std::result::Result<u32, String> {
    let parsed: u32 = value
        .parse()
        .map_err(|_| format!("must be a positive integer: {value}"))?;
    if parsed == 0 {
        return Err("must be a positive integer".to_string());
    }
    Ok(parsed)
}

fn env_value(name: &str) -> Option<String> {
    std::env::var(name)
        .ok()
        .map(|value| value.trim().to_string())
        .filter(|value| !value.is_empty())
}

fn resolve_explicit_or_env(argument: &Option<String>, env_name: &str) -> Option<String> {
    argument
        .as_ref()
        .map(|value| value.trim().to_string())
        .filter(|value| !value.is_empty())
        .or_else(|| env_value(env_name))
}

fn resolve_database_url(runtime: &RuntimeArgs) -> std::result::Result<String, String> {
    resolve_explicit_or_env(&runtime.database_url, "DATABASE_URL")
        .ok_or_else(|| "DATABASE_URL is required (or pass --database-url)".to_string())
}

fn resolve_elasticsearch_config(
    runtime: &RuntimeArgs,
) -> std::result::Result<ElasticsearchConfig, String> {
    if runtime.request_timeout_ms == 0 {
        return Err("--request-timeout-ms must be a positive integer".to_string());
    }
    let base_url = resolve_explicit_or_env(&runtime.elasticsearch_url, "ES_URL")
        .ok_or_else(|| "ES_URL is required (or pass --elasticsearch-url)".to_string())?;
    let index_namespace = resolve_explicit_or_env(&runtime.index_namespace, "ES_INDEX_NAMESPACE")
        .ok_or_else(|| {
        "ES_INDEX_NAMESPACE is required (or pass --index-namespace)".to_string()
    })?;
    let api_key = resolve_explicit_or_env(&runtime.elasticsearch_api_key, "ES_API_KEY");
    let allow_insecure_http = runtime.allow_insecure_http
        || env_value("ES_ALLOW_INSECURE_HTTP")
            .map(|value| value.eq_ignore_ascii_case("true"))
            .unwrap_or(false);
    Ok(ElasticsearchConfig {
        base_url,
        api_key,
        index_namespace,
        request_timeout: Duration::from_millis(runtime.request_timeout_ms),
        allow_insecure_http,
    })
}

async fn connect_pool(database_url: &str) -> std::result::Result<sqlx::PgPool, String> {
    PgPoolOptions::new()
        .max_connections(8)
        .acquire_timeout(Duration::from_secs(10))
        .connect(database_url)
        .await
        .map_err(|error| format!("connect PostgreSQL: {error}"))
}

struct Components {
    outbox: Outbox,
    projection: Arc<PgProjectionSource>,
    client: Arc<ElasticsearchClient>,
    pool: sqlx::PgPool,
}

async fn build_components(runtime: &RuntimeArgs) -> std::result::Result<Components, String> {
    let database_url = resolve_database_url(runtime)?;
    let es_config = resolve_elasticsearch_config(runtime)?;
    let pool = connect_pool(&database_url).await?;
    let client = ElasticsearchClient::new(es_config)
        .map_err(|error| format!("configure Elasticsearch: {error}"))?;
    let outbox = Outbox::new(pool.clone(), Default::default())
        .map_err(|error| format!("configure outbox: {error}"))?;
    Ok(Components {
        outbox,
        projection: Arc::new(PgProjectionSource::new(pool.clone())),
        client: Arc::new(client),
        pool,
    })
}

async fn wait_for_signal() {
    #[cfg(unix)]
    {
        use tokio::signal::unix::{signal, SignalKind};

        match signal(SignalKind::terminate()) {
            Ok(mut terminate) => {
                tokio::select! {
                    _ = tokio::signal::ctrl_c() => {},
                    _ = terminate.recv() => {},
                }
            }
            Err(_) => {
                let _ = tokio::signal::ctrl_c().await;
            }
        }
    }
    #[cfg(not(unix))]
    {
        let _ = tokio::signal::ctrl_c().await;
    }
}

fn spawn_shutdown_signal() -> watch::Receiver<bool> {
    let (sender, receiver) = watch::channel(false);
    tokio::spawn(async move {
        wait_for_signal().await;
        let _ = sender.send(true);
    });
    receiver
}

fn emit_json(value: &Value) {
    println!(
        "{}",
        serde_json::to_string(value).unwrap_or_else(|_| "null".to_string())
    );
}

async fn run_daemon(args: DaemonArgs) -> std::result::Result<u8, String> {
    if !args.yes {
        return Err(
            "Elasticsearch full-text search sync requires --yes after reviewing its documented effects"
                .to_string(),
        );
    }
    let bounded_steps = if args.once { Some(1) } else { args.max_steps };
    if bounded_steps == Some(0) {
        return Err("--max-steps must be a positive integer".to_string());
    }
    if args.claim_limit > lobe_fts_sync::FTS_SEARCH_SYNC_CLAIM_LIMIT {
        return Err(format!(
            "--claim-limit must be between 1 and {}",
            lobe_fts_sync::FTS_SEARCH_SYNC_CLAIM_LIMIT
        ));
    }
    if args.max_concurrent_bulk_requests
        > lobe_fts_sync::FTS_SEARCH_SYNC_MAX_CONCURRENT_BULK_REQUESTS
    {
        return Err(format!(
            "--max-concurrent-bulk-requests must be between 1 and {}",
            lobe_fts_sync::FTS_SEARCH_SYNC_MAX_CONCURRENT_BULK_REQUESTS
        ));
    }

    let components = build_components(&args.runtime).await?;
    let config = SyncConfig {
        claim_limit: args.claim_limit,
        max_concurrent_bulk_requests: args.max_concurrent_bulk_requests,
        initial_batch_size: SyncConfig::default()
            .initial_batch_size
            .min(args.claim_limit),
        idle_poll_interval: Duration::from_secs(args.interval_seconds),
        ..SyncConfig::default()
    };
    let service = SyncService::new(
        config,
        components.outbox,
        components.projection,
        components.client,
    )
    .map_err(|error| format!("configure sync service: {error}"))?;
    if !args.skip_readiness_check {
        service
            .verify_readiness()
            .await
            .map_err(|error| format!("full-text search sync readiness check failed: {error}"))?;
    }

    let shutdown = spawn_shutdown_signal();
    let runner = SyncRunner::new(Arc::new(service));
    let summary = runner
        .run_with_observer(shutdown, bounded_steps, |drain| {
            let mut value = serde_json::to_value(drain).unwrap_or(Value::Null);
            if let Value::Object(object) = &mut value {
                object.insert(
                    "type".to_string(),
                    Value::String("fts_search_sync_step".to_string()),
                );
            }
            emit_json(&value);
        })
        .await
        .map_err(|error| format!("Elasticsearch full-text search sync failed: {error}"))?;

    let success = bounded_steps.is_none() || (summary.dead == 0 && summary.failed == 0);
    let mut value = serde_json::to_value(&summary).unwrap_or(Value::Null);
    if let Value::Object(object) = &mut value {
        object.insert(
            "type".to_string(),
            Value::String("fts_search_sync_completed".to_string()),
        );
        object.insert("success".to_string(), Value::Bool(success));
    }
    emit_json(&value);
    components.pool.close().await;

    if !success {
        eprintln!(
            "Elasticsearch full-text search sync left failed or dead-letter work (failed={}, dead={})",
            summary.failed, summary.dead
        );
        return Ok(1);
    }
    Ok(0)
}

fn validate_entities(
    entities: &[Entity],
    required: bool,
) -> std::result::Result<Vec<Entity>, String> {
    let mut seen = std::collections::HashSet::new();
    let mut normalized = Vec::with_capacity(entities.len());
    for entity in entities {
        if !seen.insert(*entity) {
            return Err(format!(
                "--entity was provided more than once for the same entity: {entity}"
            ));
        }
        normalized.push(*entity);
    }
    if required && normalized.is_empty() {
        return Err("at least one --entity is required for this command".to_string());
    }
    if normalized.is_empty() {
        normalized = Entity::ALL.to_vec();
    }
    Ok(normalized)
}

async fn run_reindex_apply(args: ReindexApplyArgs) -> std::result::Result<u8, String> {
    if !args.yes {
        return Err(
            "Elasticsearch reindex mutations require --yes after reviewing their documented effects"
                .to_string(),
        );
    }
    let entities = validate_entities(&args.entities, false)?;
    if args.batch_size > 1000 {
        return Err("--batch-size must be between 1 and 1000".to_string());
    }
    if args.bulk_max_bytes > FTS_SEARCH_SYNC_BULK_MAX_BYTES {
        return Err(format!(
            "--bulk-max-bytes must be at most {FTS_SEARCH_SYNC_BULK_MAX_BYTES}"
        ));
    }
    let components = build_components(&args.runtime).await?;
    let service = ReindexService::new(components.outbox, components.projection, components.client);
    let options = ReindexApplyOptions {
        entities,
        run_id: args.run_id,
        batch_size: args.batch_size,
        bulk_max_bytes: args.bulk_max_bytes,
        max_request_retries: args.max_request_retries,
        retry_base_delay: Duration::from_millis(args.retry_base_delay_ms),
    };
    let result = service
        .apply(&options)
        .await
        .map_err(|error| format!("Elasticsearch reindex failed: {error}"))?;
    let mut value = serde_json::to_value(&result).unwrap_or(Value::Null);
    if let Value::Object(object) = &mut value {
        object.insert(
            "type".to_string(),
            Value::String("fts_search_reindex_completed".to_string()),
        );
    }
    emit_json(&value);
    components.pool.close().await;
    Ok(0)
}

async fn run_reindex_promote(args: ReindexPromoteArgs) -> std::result::Result<u8, String> {
    if !args.yes {
        return Err(
            "Elasticsearch reindex mutations require --yes after reviewing their documented effects"
                .to_string(),
        );
    }
    if args.version.is_some() && args.generation.is_some() {
        return Err("--generation and --version cannot be combined".to_string());
    }
    let entities = validate_entities(&args.entities, true)?;
    let components = build_components(&args.runtime).await?;
    let service = ReindexService::new(components.outbox, components.projection, components.client);
    let results = service
        .promote(&PromoteOptions {
            entities,
            version: args.version,
            generation: args.generation,
        })
        .await
        .map_err(|error| format!("Elasticsearch reindex failed: {error}"))?;
    emit_json(&json!({
        "type": "fts_search_generation_promoted",
        "results": results,
    }));
    components.pool.close().await;
    Ok(0)
}

async fn run_reindex_retire(args: ReindexRetireArgs) -> std::result::Result<u8, String> {
    if !args.yes {
        return Err(
            "Elasticsearch reindex mutations require --yes after reviewing their documented effects"
                .to_string(),
        );
    }
    let entities = validate_entities(&args.entities, true)?;
    let components = build_components(&args.runtime).await?;
    let service = ReindexService::new(components.outbox, components.projection, components.client);
    let results = service
        .retire(&entities)
        .await
        .map_err(|error| format!("Elasticsearch reindex failed: {error}"))?;
    emit_json(&json!({
        "type": "fts_search_generations_repaired",
        "results": results,
    }));
    components.pool.close().await;
    Ok(0)
}

async fn run_reindex_status(args: ReindexStatusArgs) -> std::result::Result<u8, String> {
    let requested = validate_entities(&args.entities, false)?
        .into_iter()
        .collect::<std::collections::HashSet<_>>();
    let components = build_components(&args.runtime).await?;
    let service = ReindexService::new(components.outbox, components.projection, components.client);
    let mut status = service
        .status()
        .await
        .map_err(|error| format!("Elasticsearch reindex failed: {error}"))?;
    if !args.entities.is_empty() {
        status.entities.retain(|entry| {
            entry
                .entity
                .parse::<Entity>()
                .is_ok_and(|entity| requested.contains(&entity))
        });
    }
    let mut value = serde_json::to_value(&status).unwrap_or(Value::Null);
    if let Value::Object(object) = &mut value {
        object.insert(
            "type".to_string(),
            Value::String("fts_search_reindex_status".to_string()),
        );
    }
    emit_json(&value);
    components.pool.close().await;
    Ok(0)
}

async fn run_dead_letters(args: DeadLettersArgs) -> std::result::Result<u8, String> {
    let database_url = resolve_database_url(&args.runtime)?;
    let pool = connect_pool(&database_url).await?;
    let outbox = Outbox::new(pool.clone(), Default::default())
        .map_err(|error| format!("configure outbox: {error}"))?;
    let letters = outbox
        .dead_letters(args.limit)
        .await
        .map_err(|error| format!("query dead letters: {error}"))?;
    emit_json(&json!({
        "type": "fts_search_dead_letters",
        "deadLetters": letters,
        "count": letters.len(),
    }));
    pool.close().await;
    Ok(0)
}

async fn dispatch(cli: Cli) -> std::result::Result<u8, String> {
    match cli.command {
        Command::Daemon(args) => run_daemon(args).await,
        Command::Reindex { action } => match action {
            ReindexAction::Apply(args) => run_reindex_apply(args).await,
            ReindexAction::Promote(args) => run_reindex_promote(args).await,
            ReindexAction::Retire(args) => run_reindex_retire(args).await,
            ReindexAction::Status(args) => run_reindex_status(args).await,
        },
        Command::DeadLetters(args) => run_dead_letters(args).await,
    }
}

#[tokio::main]
async fn main() -> ExitCode {
    let cli = match Cli::try_parse() {
        Ok(cli) => cli,
        Err(error) => {
            let is_help = !error.use_stderr();
            let _ = error.print();
            if is_help {
                return ExitCode::from(0);
            }
            eprintln!("{}", Cli::command().render_usage());
            return ExitCode::from(2);
        }
    };
    match dispatch(cli).await {
        Ok(code) => ExitCode::from(code),
        Err(message) => {
            eprintln!("❌ {message}");
            ExitCode::from(1)
        }
    }
}
