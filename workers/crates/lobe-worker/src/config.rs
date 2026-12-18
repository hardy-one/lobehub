//! Worker configuration with defaults, environment variables, and CLI flags.

use std::env::VarError;
use std::fmt::Display;
use std::net::SocketAddr;
use std::path::PathBuf;
use std::str::FromStr;
use std::time::Duration;

use lobe_media::ffmpeg::FfmpegConfig;

/// Default gRPC listen address.
pub const DEFAULT_LISTEN_ADDR: &str = "127.0.0.1:50051";
/// Default max concurrently executing RPCs.
pub const DEFAULT_MAX_CONCURRENCY: usize = 4;
/// Default gRPC message size limit (also used for response encoding).
pub const DEFAULT_MAX_MESSAGE_SIZE: usize = 80 * 1024 * 1024;
/// Default per-RPC input byte limit (document/audio/video payloads).
pub const DEFAULT_MAX_INPUT_BYTES: usize = 64 * 1024 * 1024;
/// Default per-RPC image byte limit.
pub const DEFAULT_MAX_IMAGE_BYTES: usize = 20 * 1024 * 1024;
/// Default decoded image pixel budget.
pub const DEFAULT_MAX_IMAGE_PIXELS: u64 = 40_000_000;
/// Default image width/height limit in pixels.
pub const DEFAULT_MAX_IMAGE_DIMENSION: u32 = 16_384;
/// Default maximum number of token-count texts per request.
pub const DEFAULT_MAX_TOKEN_BATCH: usize = 1024;
/// Default maximum UTF-8 bytes per token-count text.
pub const DEFAULT_MAX_TOKEN_TEXT_BYTES: usize = 1024 * 1024;
/// Default maximum total UTF-8 bytes across token-count texts.
pub const DEFAULT_MAX_TOKEN_TOTAL_BYTES: usize = 8 * 1024 * 1024;
/// Default maximum zip entries accepted for zip-based document formats.
pub const DEFAULT_MAX_ZIP_ENTRIES: u64 = 5000;
/// Default maximum inflated bytes per zip entry.
pub const DEFAULT_MAX_ZIP_ENTRY_BYTES: u64 = 128 * 1024 * 1024;
/// Default maximum inflated bytes across a zip archive.
pub const DEFAULT_MAX_ZIP_TOTAL_BYTES: u64 = 256 * 1024 * 1024;
/// Default maximum frames (or timestamps) per ExtractFrames request.
pub const DEFAULT_MAX_FRAMES: usize = 32;
/// Default maximum output bytes for transcoded media or extracted frames.
pub const DEFAULT_MAX_OUTPUT_BYTES: usize = 64 * 1024 * 1024;
/// Default maximum canonical Markdown bytes for collab create/project/edit.
pub const DEFAULT_MAX_COLLAB_MARKDOWN_BYTES: usize = 8 * 1024 * 1024;
/// Default maximum canonical Block JSON bytes for collab input/projection.
pub const DEFAULT_MAX_COLLAB_BLOCK_JSON_BYTES: usize = 16 * 1024 * 1024;
/// Default maximum aggregate v1 update bytes for collab update requests.
pub const DEFAULT_MAX_COLLAB_UPDATE_BYTES: usize = 16 * 1024 * 1024;
/// Default maximum LCS1 snapshot bytes for collab input and output.
pub const DEFAULT_MAX_COLLAB_SNAPSHOT_BYTES: usize = 32 * 1024 * 1024;
/// Default maximum number of updates in one collab request.
pub const DEFAULT_MAX_COLLAB_UPDATES: usize = 1024;
/// Default maximum state vector bytes for collab sync input and output.
pub const DEFAULT_MAX_COLLAB_STATE_VECTOR_BYTES: usize = 1024 * 1024;
/// Default maximum concurrently executing FTS sync/status RPCs.
///
/// FTS RPCs use an independent semaphore so long PostgreSQL/Elasticsearch work
/// cannot exhaust the parse/media/collab concurrency pool.
pub const DEFAULT_FTS_MAX_CONCURRENCY: usize = 2;
/// Default per-RPC timeout in milliseconds.
pub const DEFAULT_TIMEOUT_MS: u64 = 30_000;
/// Maximum per-RPC timeout in milliseconds.
pub const DEFAULT_MAX_TIMEOUT_MS: u64 = 300_000;

/// What to do when all worker concurrency permits are in use.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OverloadPolicy {
    /// Wait for a permit until the request deadline; refuse with
    /// RESOURCE_EXHAUSTED if the deadline expires first.
    Queue,
    /// Refuse immediately with RESOURCE_EXHAUSTED when no permit is free.
    Reject,
}

impl OverloadPolicy {
    /// Stable configuration name.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Queue => "queue",
            Self::Reject => "reject",
        }
    }
}

impl FromStr for OverloadPolicy {
    type Err = String;

    fn from_str(value: &str) -> Result<Self, Self::Err> {
        match value.trim().to_ascii_lowercase().as_str() {
            "queue" => Ok(Self::Queue),
            "reject" => Ok(Self::Reject),
            other => Err(format!(
                "unknown overload policy `{other}` (expected `queue` or `reject`)"
            )),
        }
    }
}

/// Optional connection settings for the `lobe-fts-sync` runtime path.
///
/// Values are read from the existing FTS environment variables (`DATABASE_URL`,
/// `ES_URL`, `ES_API_KEY`, `ES_INDEX_NAMESPACE`, `ES_ALLOW_INSECURE_HTTP`), not
/// from worker-specific copies. A worker with none of them still starts and
/// serves every non-FTS RPC; the first FTS RPC lazily initializes and caches
/// the PostgreSQL pool, `SyncService`, and `ReindexService`. When any FTS
/// setting is present, `DATABASE_URL`, `ES_URL`, and `ES_INDEX_NAMESPACE` are
/// required, plus `ES_API_KEY` unless `ES_ALLOW_INSECURE_HTTP=true`.
#[derive(Clone, Default)]
pub struct FtsConfig {
    /// PostgreSQL DSN (env `DATABASE_URL`).
    pub database_url: Option<String>,
    /// Elasticsearch base URL (env `ES_URL`).
    pub elasticsearch_url: Option<String>,
    /// Elasticsearch API key (env `ES_API_KEY`).
    pub elasticsearch_api_key: Option<String>,
    /// Elasticsearch index namespace (env `ES_INDEX_NAMESPACE`).
    pub index_namespace: Option<String>,
    /// Allow plaintext-http/search without an API key (env `ES_ALLOW_INSECURE_HTTP`).
    pub allow_insecure_http: bool,
}

impl FtsConfig {
    /// Returns true when at least one FTS setting is present.
    pub fn is_configured(&self) -> bool {
        self.database_url.is_some()
            || self.elasticsearch_url.is_some()
            || self.elasticsearch_api_key.is_some()
            || self.index_namespace.is_some()
            || self.allow_insecure_http
    }

    /// Lists required environment variable names whose values are missing.
    pub fn missing_required(&self) -> Vec<&'static str> {
        let mut missing = Vec::new();
        if trimmed_is_empty(self.database_url.as_deref()) {
            missing.push("DATABASE_URL");
        }
        if trimmed_is_empty(self.elasticsearch_url.as_deref()) {
            missing.push("ES_URL");
        }
        if trimmed_is_empty(self.index_namespace.as_deref()) {
            missing.push("ES_INDEX_NAMESPACE");
        }
        if !self.allow_insecure_http && trimmed_is_empty(self.elasticsearch_api_key.as_deref()) {
            missing.push("ES_API_KEY");
        }
        missing
    }
}

impl std::fmt::Debug for FtsConfig {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("FtsConfig")
            .field(
                "database_url",
                &self.database_url.as_ref().map(|_| "<redacted>"),
            )
            .field("elasticsearch_url", &self.elasticsearch_url)
            .field(
                "elasticsearch_api_key",
                &self.elasticsearch_api_key.as_ref().map(|_| "<redacted>"),
            )
            .field("index_namespace", &self.index_namespace)
            .field("allow_insecure_http", &self.allow_insecure_http)
            .finish()
    }
}

fn trimmed_is_empty(value: Option<&str>) -> bool {
    value.map(str::trim).unwrap_or("").is_empty()
}

/// Runtime configuration for the worker service and server.
#[derive(Debug, Clone)]
pub struct WorkerConfig {
    /// gRPC listen address.
    pub listen_addr: SocketAddr,
    /// Maximum number of concurrently executing RPCs.
    pub max_concurrency: usize,
    /// Behaviour when the concurrency semaphore is saturated.
    pub overload_policy: OverloadPolicy,
    /// Maximum encoded/decoded gRPC message size.
    pub max_message_size: usize,
    /// Maximum input bytes for document and audio/video payloads.
    pub max_input_bytes: usize,
    /// Maximum input bytes for image payloads.
    pub max_image_bytes: usize,
    /// Maximum decoded image pixels (`width * height`).
    pub max_image_pixels: u64,
    /// Maximum image width or height in pixels.
    pub max_image_dimension: u32,
    /// Maximum number of texts in one CountTokens request.
    pub max_token_batch: usize,
    /// Maximum bytes per text in CountTokens.
    pub max_token_text_bytes: usize,
    /// Maximum total bytes across all texts in CountTokens.
    pub max_token_total_bytes: usize,
    /// Maximum zip entries for zip-based document formats.
    pub max_zip_entries: u64,
    /// Maximum inflated bytes per zip entry.
    pub max_zip_entry_bytes: u64,
    /// Maximum inflated bytes across a zip archive.
    pub max_zip_total_bytes: u64,
    /// Maximum extracted frames per request.
    pub max_frames: usize,
    /// Maximum output bytes for transcoded media or extracted frames.
    pub max_output_bytes: usize,
    /// Maximum canonical Markdown bytes for collab create/project/edit.
    pub max_collab_markdown_bytes: usize,
    /// Maximum canonical Block JSON bytes for collab input/projection.
    pub max_collab_block_json_bytes: usize,
    /// Maximum aggregate v1 update bytes for collab update requests.
    pub max_collab_update_bytes: usize,
    /// Maximum LCS1 snapshot bytes for collab input and output.
    pub max_collab_snapshot_bytes: usize,
    /// Maximum number of updates in one collab request.
    pub max_collab_updates: usize,
    /// Maximum state vector bytes for collab sync input and output.
    pub max_collab_state_vector_bytes: usize,
    /// Maximum concurrently executing FTS sync/status RPCs (independent pool).
    pub fts_max_concurrency: usize,
    /// Optional lobe-fts-sync connection settings (lazily initialized).
    pub fts: FtsConfig,
    /// Per-RPC timeout used when the request does not set one.
    pub default_timeout: Duration,
    /// Upper clamp for request-specified timeouts.
    pub max_timeout: Duration,
    /// Base FFmpeg/FFprobe configuration.
    pub ffmpeg: FfmpegConfig,
}

impl Default for WorkerConfig {
    fn default() -> Self {
        Self {
            listen_addr: SocketAddr::from(([127, 0, 0, 1], 50051)),
            max_concurrency: DEFAULT_MAX_CONCURRENCY,
            overload_policy: OverloadPolicy::Queue,
            max_message_size: DEFAULT_MAX_MESSAGE_SIZE,
            max_input_bytes: DEFAULT_MAX_INPUT_BYTES,
            max_image_bytes: DEFAULT_MAX_IMAGE_BYTES,
            max_image_pixels: DEFAULT_MAX_IMAGE_PIXELS,
            max_image_dimension: DEFAULT_MAX_IMAGE_DIMENSION,
            max_token_batch: DEFAULT_MAX_TOKEN_BATCH,
            max_token_text_bytes: DEFAULT_MAX_TOKEN_TEXT_BYTES,
            max_token_total_bytes: DEFAULT_MAX_TOKEN_TOTAL_BYTES,
            max_zip_entries: DEFAULT_MAX_ZIP_ENTRIES,
            max_zip_entry_bytes: DEFAULT_MAX_ZIP_ENTRY_BYTES,
            max_zip_total_bytes: DEFAULT_MAX_ZIP_TOTAL_BYTES,
            max_frames: DEFAULT_MAX_FRAMES,
            max_output_bytes: DEFAULT_MAX_OUTPUT_BYTES,
            max_collab_markdown_bytes: DEFAULT_MAX_COLLAB_MARKDOWN_BYTES,
            max_collab_block_json_bytes: DEFAULT_MAX_COLLAB_BLOCK_JSON_BYTES,
            max_collab_update_bytes: DEFAULT_MAX_COLLAB_UPDATE_BYTES,
            max_collab_snapshot_bytes: DEFAULT_MAX_COLLAB_SNAPSHOT_BYTES,
            max_collab_updates: DEFAULT_MAX_COLLAB_UPDATES,
            max_collab_state_vector_bytes: DEFAULT_MAX_COLLAB_STATE_VECTOR_BYTES,
            fts_max_concurrency: DEFAULT_FTS_MAX_CONCURRENCY,
            fts: FtsConfig::default(),
            default_timeout: Duration::from_millis(DEFAULT_TIMEOUT_MS),
            max_timeout: Duration::from_millis(DEFAULT_MAX_TIMEOUT_MS),
            ffmpeg: FfmpegConfig::detect(),
        }
    }
}

impl WorkerConfig {
    /// Validates invariants that the server relies on.
    pub fn validate(&self) -> Result<(), String> {
        if self.max_concurrency == 0 {
            return Err("max_concurrency must be greater than zero".to_owned());
        }
        let positive_fields: [(&str, usize); 16] = [
            ("max_message_size", self.max_message_size),
            ("max_input_bytes", self.max_input_bytes),
            ("max_image_bytes", self.max_image_bytes),
            ("max_token_batch", self.max_token_batch),
            ("max_token_text_bytes", self.max_token_text_bytes),
            ("max_token_total_bytes", self.max_token_total_bytes),
            ("max_frames", self.max_frames),
            ("max_output_bytes", self.max_output_bytes),
            ("max_image_dimension", self.max_image_dimension as usize),
            ("max_collab_markdown_bytes", self.max_collab_markdown_bytes),
            (
                "max_collab_block_json_bytes",
                self.max_collab_block_json_bytes,
            ),
            ("max_collab_update_bytes", self.max_collab_update_bytes),
            ("max_collab_snapshot_bytes", self.max_collab_snapshot_bytes),
            ("max_collab_updates", self.max_collab_updates),
            (
                "max_collab_state_vector_bytes",
                self.max_collab_state_vector_bytes,
            ),
            ("fts_max_concurrency", self.fts_max_concurrency),
        ];
        for (name, value) in positive_fields {
            if value == 0 {
                return Err(format!("{name} must be greater than zero"));
            }
        }
        if self.max_image_pixels == 0 {
            return Err("max_image_pixels must be greater than zero".to_owned());
        }
        for (name, value) in [
            ("max_zip_entries", self.max_zip_entries),
            ("max_zip_entry_bytes", self.max_zip_entry_bytes),
            ("max_zip_total_bytes", self.max_zip_total_bytes),
        ] {
            if value == 0 {
                return Err(format!("{name} must be greater than zero"));
            }
        }
        if self.default_timeout.is_zero() {
            return Err("default_timeout must be greater than zero".to_owned());
        }
        if self.max_timeout < self.default_timeout || self.max_timeout.is_zero() {
            return Err("max_timeout must be >= default_timeout and greater than zero".to_owned());
        }
        Ok(())
    }

    fn apply_env(&mut self) -> Result<(), String> {
        if let Some(value) = env_value("LOBE_WORKER_LISTEN_ADDR")? {
            self.listen_addr = parse_value("LOBE_WORKER_LISTEN_ADDR", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_CONCURRENCY")? {
            self.max_concurrency = parse_value("LOBE_WORKER_MAX_CONCURRENCY", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_OVERLOAD_POLICY")? {
            self.overload_policy = parse_value("LOBE_WORKER_OVERLOAD_POLICY", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_MESSAGE_SIZE")? {
            self.max_message_size = parse_value("LOBE_WORKER_MAX_MESSAGE_SIZE", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_INPUT_BYTES")? {
            self.max_input_bytes = parse_value("LOBE_WORKER_MAX_INPUT_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_IMAGE_BYTES")? {
            self.max_image_bytes = parse_value("LOBE_WORKER_MAX_IMAGE_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_IMAGE_PIXELS")? {
            self.max_image_pixels = parse_value("LOBE_WORKER_MAX_IMAGE_PIXELS", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_IMAGE_DIMENSION")? {
            self.max_image_dimension = parse_value("LOBE_WORKER_MAX_IMAGE_DIMENSION", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_TOKEN_BATCH")? {
            self.max_token_batch = parse_value("LOBE_WORKER_MAX_TOKEN_BATCH", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_TOKEN_TEXT_BYTES")? {
            self.max_token_text_bytes = parse_value("LOBE_WORKER_MAX_TOKEN_TEXT_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_TOKEN_TOTAL_BYTES")? {
            self.max_token_total_bytes = parse_value("LOBE_WORKER_MAX_TOKEN_TOTAL_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_ZIP_ENTRIES")? {
            self.max_zip_entries = parse_value("LOBE_WORKER_MAX_ZIP_ENTRIES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_ZIP_ENTRY_BYTES")? {
            self.max_zip_entry_bytes = parse_value("LOBE_WORKER_MAX_ZIP_ENTRY_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_ZIP_TOTAL_BYTES")? {
            self.max_zip_total_bytes = parse_value("LOBE_WORKER_MAX_ZIP_TOTAL_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_FRAMES")? {
            self.max_frames = parse_value("LOBE_WORKER_MAX_FRAMES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_OUTPUT_BYTES")? {
            self.max_output_bytes = parse_value("LOBE_WORKER_MAX_OUTPUT_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_COLLAB_MARKDOWN_BYTES")? {
            self.max_collab_markdown_bytes =
                parse_value("LOBE_WORKER_MAX_COLLAB_MARKDOWN_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_COLLAB_BLOCK_JSON_BYTES")? {
            self.max_collab_block_json_bytes =
                parse_value("LOBE_WORKER_MAX_COLLAB_BLOCK_JSON_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_COLLAB_UPDATE_BYTES")? {
            self.max_collab_update_bytes =
                parse_value("LOBE_WORKER_MAX_COLLAB_UPDATE_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_COLLAB_SNAPSHOT_BYTES")? {
            self.max_collab_snapshot_bytes =
                parse_value("LOBE_WORKER_MAX_COLLAB_SNAPSHOT_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_COLLAB_UPDATES")? {
            self.max_collab_updates = parse_value("LOBE_WORKER_MAX_COLLAB_UPDATES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_COLLAB_STATE_VECTOR_BYTES")? {
            self.max_collab_state_vector_bytes =
                parse_value("LOBE_WORKER_MAX_COLLAB_STATE_VECTOR_BYTES", &value)?;
        }
        if let Some(value) = env_value("LOBE_WORKER_FTS_MAX_CONCURRENCY")? {
            self.fts_max_concurrency = parse_value("LOBE_WORKER_FTS_MAX_CONCURRENCY", &value)?;
        }
        if let Some(value) = env_value("DATABASE_URL")? {
            self.fts.database_url = Some(value);
        }
        if let Some(value) = env_value("ES_URL")? {
            self.fts.elasticsearch_url = Some(value);
        }
        if let Some(value) = env_value("ES_API_KEY")? {
            self.fts.elasticsearch_api_key = Some(value);
        }
        if let Some(value) = env_value("ES_INDEX_NAMESPACE")? {
            self.fts.index_namespace = Some(value);
        }
        if let Some(value) = env_value("ES_ALLOW_INSECURE_HTTP")? {
            self.fts.allow_insecure_http = value.eq_ignore_ascii_case("true");
        }
        if let Some(value) = env_value("LOBE_WORKER_DEFAULT_TIMEOUT_MS")? {
            self.default_timeout =
                Duration::from_millis(parse_value("LOBE_WORKER_DEFAULT_TIMEOUT_MS", &value)?);
        }
        if let Some(value) = env_value("LOBE_WORKER_MAX_TIMEOUT_MS")? {
            self.max_timeout =
                Duration::from_millis(parse_value("LOBE_WORKER_MAX_TIMEOUT_MS", &value)?);
        }
        if let Some(value) = env_value("FFMPEG_PATH")? {
            self.ffmpeg = self.ffmpeg.clone().with_ffmpeg_binary(PathBuf::from(value));
        }
        if let Some(value) = env_value("FFPROBE_PATH")? {
            self.ffmpeg = self
                .ffmpeg
                .clone()
                .with_ffprobe_binary(PathBuf::from(value));
        }
        Ok(())
    }

    fn apply_args(&mut self, args: &[String]) -> Result<(), String> {
        let mut iter = args.iter();
        while let Some(raw) = iter.next() {
            let (flag, inline) = match raw.split_once('=') {
                Some((flag, value)) => (flag, Some(value)),
                None => (raw.as_str(), None),
            };
            let value = match flag {
                "--listen-addr"
                | "--max-concurrency"
                | "--overload-policy"
                | "--max-message-size"
                | "--max-input-bytes"
                | "--max-image-bytes"
                | "--max-image-pixels"
                | "--max-image-dimension"
                | "--max-token-batch"
                | "--max-token-text-bytes"
                | "--max-token-total-bytes"
                | "--max-zip-entries"
                | "--max-zip-entry-bytes"
                | "--max-zip-total-bytes"
                | "--max-frames"
                | "--max-output-bytes"
                | "--max-collab-markdown-bytes"
                | "--max-collab-block-json-bytes"
                | "--max-collab-update-bytes"
                | "--max-collab-snapshot-bytes"
                | "--max-collab-updates"
                | "--max-collab-state-vector-bytes"
                | "--fts-max-concurrency"
                | "--default-timeout-ms"
                | "--max-timeout-ms"
                | "--ffmpeg-path"
                | "--ffprobe-path" => take_value(flag, inline, &mut iter)?,
                other => return Err(format!("unknown argument `{other}` (try --help)")),
            };
            match flag {
                "--listen-addr" => self.listen_addr = parse_value(flag, value)?,
                "--max-concurrency" => self.max_concurrency = parse_value(flag, value)?,
                "--overload-policy" => self.overload_policy = parse_value(flag, value)?,
                "--max-message-size" => self.max_message_size = parse_value(flag, value)?,
                "--max-input-bytes" => self.max_input_bytes = parse_value(flag, value)?,
                "--max-image-bytes" => self.max_image_bytes = parse_value(flag, value)?,
                "--max-image-pixels" => self.max_image_pixels = parse_value(flag, value)?,
                "--max-image-dimension" => self.max_image_dimension = parse_value(flag, value)?,
                "--max-token-batch" => self.max_token_batch = parse_value(flag, value)?,
                "--max-token-text-bytes" => self.max_token_text_bytes = parse_value(flag, value)?,
                "--max-token-total-bytes" => self.max_token_total_bytes = parse_value(flag, value)?,
                "--max-zip-entries" => self.max_zip_entries = parse_value(flag, value)?,
                "--max-zip-entry-bytes" => self.max_zip_entry_bytes = parse_value(flag, value)?,
                "--max-zip-total-bytes" => self.max_zip_total_bytes = parse_value(flag, value)?,
                "--max-frames" => self.max_frames = parse_value(flag, value)?,
                "--max-output-bytes" => self.max_output_bytes = parse_value(flag, value)?,
                "--max-collab-markdown-bytes" => {
                    self.max_collab_markdown_bytes = parse_value(flag, value)?;
                }
                "--max-collab-block-json-bytes" => {
                    self.max_collab_block_json_bytes = parse_value(flag, value)?;
                }
                "--max-collab-update-bytes" => {
                    self.max_collab_update_bytes = parse_value(flag, value)?;
                }
                "--max-collab-snapshot-bytes" => {
                    self.max_collab_snapshot_bytes = parse_value(flag, value)?;
                }
                "--max-collab-updates" => self.max_collab_updates = parse_value(flag, value)?,
                "--max-collab-state-vector-bytes" => {
                    self.max_collab_state_vector_bytes = parse_value(flag, value)?;
                }
                "--fts-max-concurrency" => {
                    self.fts_max_concurrency = parse_value(flag, value)?;
                }
                "--default-timeout-ms" => {
                    self.default_timeout = Duration::from_millis(parse_value(flag, value)?);
                }
                "--max-timeout-ms" => {
                    self.max_timeout = Duration::from_millis(parse_value(flag, value)?);
                }
                "--ffmpeg-path" => {
                    self.ffmpeg = self.ffmpeg.clone().with_ffmpeg_binary(PathBuf::from(value));
                }
                "--ffprobe-path" => {
                    self.ffmpeg = self
                        .ffmpeg
                        .clone()
                        .with_ffprobe_binary(PathBuf::from(value));
                }
                _ => return Err(format!("unknown argument `{flag}` (try --help)")),
            }
        }
        Ok(())
    }
}

/// Result of parsing CLI and environment configuration.
pub enum CliOutcome {
    /// Run with this configuration.
    Run(Box<WorkerConfig>),
    /// Print help text and exit successfully.
    Help(String),
}

/// Loads defaults, then environment variables, then CLI arguments.
pub fn parse_config<I>(args: I) -> Result<CliOutcome, String>
where
    I: IntoIterator<Item = String>,
{
    let args: Vec<String> = args.into_iter().collect();
    if args.iter().any(|arg| arg == "--help" || arg == "-h") {
        return Ok(CliOutcome::Help(help_text()));
    }
    let mut config = WorkerConfig::default();
    config.apply_env()?;
    config.apply_args(&args)?;
    config.validate()?;
    Ok(CliOutcome::Run(Box::new(config)))
}

fn env_value(name: &str) -> Result<Option<String>, String> {
    match std::env::var(name) {
        Ok(value) if !value.is_empty() => Ok(Some(value)),
        Ok(_) => Ok(None),
        Err(VarError::NotPresent) => Ok(None),
        Err(error) => Err(format!("{name}: {error}")),
    }
}

fn parse_value<T>(name: &str, value: &str) -> Result<T, String>
where
    T: FromStr,
    T::Err: Display,
{
    value
        .trim()
        .parse()
        .map_err(|error| format!("{name}: {error}"))
}

fn take_value<'a>(
    flag: &str,
    inline: Option<&'a str>,
    iter: &mut impl Iterator<Item = &'a String>,
) -> Result<&'a str, String> {
    match inline {
        Some(value) => Ok(value),
        None => iter
            .next()
            .map(String::as_str)
            .ok_or_else(|| format!("missing value for {flag}")),
    }
}

fn help_text() -> String {
    format!(
        "lobe-worker: native gRPC worker service\n\
         \n\
         Usage: lobe-worker [OPTIONS]\n\
         \n\
         Options:\n\
           --listen-addr <ADDR>              listen address (default {DEFAULT_LISTEN_ADDR})\n\
           --max-concurrency <N>             concurrent RPC limit (default {DEFAULT_MAX_CONCURRENCY})\n\
           --overload-policy <queue|reject>  saturation policy (default queue)\n\
           --max-message-size <BYTES>        gRPC message limit (default {DEFAULT_MAX_MESSAGE_SIZE})\n\
           --max-input-bytes <BYTES>         document/media input limit (default {DEFAULT_MAX_INPUT_BYTES})\n\
           --max-image-bytes <BYTES>         image input limit (default {DEFAULT_MAX_IMAGE_BYTES})\n\
           --max-image-pixels <N>            decoded pixel limit (default {DEFAULT_MAX_IMAGE_PIXELS})\n\
           --max-image-dimension <PX>        width/height limit (default {DEFAULT_MAX_IMAGE_DIMENSION})\n\
           --max-token-batch <N>             token texts per request (default {DEFAULT_MAX_TOKEN_BATCH})\n\
           --max-token-text-bytes <BYTES>    token text size limit (default {DEFAULT_MAX_TOKEN_TEXT_BYTES})\n\
           --max-token-total-bytes <BYTES>   token request total text limit (default {DEFAULT_MAX_TOKEN_TOTAL_BYTES})\n\
           --max-zip-entries <N>             zip entries cap (default {DEFAULT_MAX_ZIP_ENTRIES})\n\
           --max-zip-entry-bytes <BYTES>     zip per-entry cap (default {DEFAULT_MAX_ZIP_ENTRY_BYTES})\n\
           --max-zip-total-bytes <BYTES>     zip total cap (default {DEFAULT_MAX_ZIP_TOTAL_BYTES})\n\
           --max-frames <N>                  frames per request (default {DEFAULT_MAX_FRAMES})\n\
           --max-output-bytes <BYTES>        media output cap (default {DEFAULT_MAX_OUTPUT_BYTES})\n\
           --max-collab-markdown-bytes <BYTES> collab markdown cap (default {DEFAULT_MAX_COLLAB_MARKDOWN_BYTES})\n\
           --max-collab-block-json-bytes <BYTES> collab Block JSON cap (default {DEFAULT_MAX_COLLAB_BLOCK_JSON_BYTES})\n\
           --max-collab-update-bytes <BYTES> collab aggregate update cap (default {DEFAULT_MAX_COLLAB_UPDATE_BYTES})\n\
           --max-collab-snapshot-bytes <BYTES> collab snapshot cap (default {DEFAULT_MAX_COLLAB_SNAPSHOT_BYTES})\n\
           --max-collab-updates <N>          collab updates per request (default {DEFAULT_MAX_COLLAB_UPDATES})\n\
           --max-collab-state-vector-bytes <BYTES> collab state vector cap (default {DEFAULT_MAX_COLLAB_STATE_VECTOR_BYTES})\n\
           --fts-max-concurrency <N>         FTS RPC concurrency limit (default {DEFAULT_FTS_MAX_CONCURRENCY})\n\
           --default-timeout-ms <MS>         default RPC timeout (default {DEFAULT_TIMEOUT_MS})\n\
           --max-timeout-ms <MS>             max RPC timeout (default {DEFAULT_MAX_TIMEOUT_MS})\n\
           --ffmpeg-path <PATH>              ffmpeg binary (env FFMPEG_PATH)\n\
           --ffprobe-path <PATH>             ffprobe binary (env FFPROBE_PATH)\n\
           -h, --help                        show this help\n\
         \n\
         Every option above except --ffmpeg-path/--ffprobe-path also has a\n\
         LOBE_WORKER_* environment variable (for example LOBE_WORKER_LISTEN_ADDR).\n\
         Optional FTS sync settings use DATABASE_URL, ES_URL, ES_API_KEY,\n\
         ES_INDEX_NAMESPACE and ES_ALLOW_INSECURE_HTTP."
    )
}
