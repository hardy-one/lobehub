//! WorkerService implementation with unified concurrency, memory, and timeout
//! guardrails.

use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant};

use lobe_media::ffmpeg::{FfmpegRunner, TranscodeOptions};
use lobe_media::image::DEFAULT_BLURHASH_COMPONENTS_X;
use lobe_media::image::DEFAULT_BLURHASH_COMPONENTS_Y;
use lobe_media::MediaError;
use lobe_parse::{ChunkOptions, ParseOptions, ZipLimits};
use lobe_proto::internal::v1 as pb;
use lobe_proto::internal::v1::worker_service_server::WorkerService;
use lobe_token::count_tokens_batch_detailed;
use tempfile::TempDir;
use tokio::sync::{OwnedSemaphorePermit, Semaphore};
use tonic::metadata::MetadataMap;
use tonic::{async_trait, Request, Response, Status};

use crate::config::WorkerConfig;
use crate::convert::{
    chunk_to_proto, document_format_to_proto, document_to_proto, image_format_to_proto,
    map_media_error, map_parse_error, map_token_error, proto_to_container_format,
    proto_to_image_format, resolve_document_format, token_accuracy_to_proto,
    token_encoding_to_proto,
};
use crate::fts::{FtsRuntime, FtsServices};

/// Snapshot of worker execution counters for observability and tests.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct WorkerStats {
    /// RPCs currently holding a concurrency permit.
    pub in_flight: usize,
    /// Highest observed `in_flight` value since startup.
    pub max_in_flight_observed: usize,
    /// RPCs whose permit guard has been released.
    pub completed: u64,
    /// Requests refused by the overload policy or while queued for a permit.
    pub rejected_overload: u64,
    /// Requests terminated because their deadline expired.
    pub timed_out: u64,
}

#[derive(Debug, Default)]
struct Metrics {
    in_flight: AtomicUsize,
    max_in_flight_observed: AtomicUsize,
    completed: AtomicU64,
    rejected_overload: AtomicU64,
    timed_out: AtomicU64,
}

struct ActiveGuard {
    _permit: OwnedSemaphorePermit,
    metrics: Arc<Metrics>,
}

impl ActiveGuard {
    fn new(permit: OwnedSemaphorePermit, metrics: Arc<Metrics>) -> Self {
        let current = metrics.in_flight.fetch_add(1, Ordering::SeqCst) + 1;
        metrics
            .max_in_flight_observed
            .fetch_max(current, Ordering::SeqCst);
        Self {
            _permit: permit,
            metrics,
        }
    }
}

impl Drop for ActiveGuard {
    fn drop(&mut self) {
        self.metrics.in_flight.fetch_sub(1, Ordering::SeqCst);
        self.metrics.completed.fetch_add(1, Ordering::SeqCst);
    }
}

#[derive(Debug, Clone)]
enum FrameSelection {
    Count(usize),
    Timestamps(Vec<(u64, Duration)>),
}

/// Tonic WorkerService implementation.
#[derive(Clone)]
pub struct WorkerServiceImpl {
    config: Arc<WorkerConfig>,
    semaphore: Arc<Semaphore>,
    fts_semaphore: Arc<Semaphore>,
    fts: FtsRuntime,
    ffmpeg: FfmpegRunner,
    metrics: Arc<Metrics>,
}

impl WorkerServiceImpl {
    /// Creates a service from configuration.
    pub fn new(config: WorkerConfig) -> Self {
        let permits = config.max_concurrency.max(1);
        let semaphore = Arc::new(Semaphore::new(permits));
        let fts_semaphore = Arc::new(Semaphore::new(config.fts_max_concurrency.max(1)));
        let fts = FtsRuntime::new(config.fts.clone(), config.max_timeout);
        let ffmpeg = FfmpegRunner::new(config.ffmpeg.clone().with_max_concurrent(permits));
        Self {
            config: Arc::new(config),
            semaphore,
            fts_semaphore,
            fts,
            ffmpeg,
            metrics: Arc::new(Metrics::default()),
        }
    }

    /// Returns the configuration used by this service.
    pub fn config(&self) -> &WorkerConfig {
        &self.config
    }

    /// Returns a snapshot of execution counters.
    pub fn stats(&self) -> WorkerStats {
        WorkerStats {
            in_flight: self.metrics.in_flight.load(Ordering::SeqCst),
            max_in_flight_observed: self.metrics.max_in_flight_observed.load(Ordering::SeqCst),
            completed: self.metrics.completed.load(Ordering::SeqCst),
            rejected_overload: self.metrics.rejected_overload.load(Ordering::SeqCst),
            timed_out: self.metrics.timed_out.load(Ordering::SeqCst),
        }
    }

    fn request_deadline(
        &self,
        options: Option<&pb::RequestOptions>,
        metadata: &MetadataMap,
    ) -> Result<Instant, Status> {
        let mut timeout = self.config.default_timeout;
        if let Some(options) = options {
            if let Some(ms) = options.timeout_ms {
                if ms > 0 {
                    timeout = Duration::from_millis(ms);
                }
            }
        }
        if let Some(header_timeout) = parse_grpc_timeout(metadata) {
            timeout = timeout.min(header_timeout);
        }
        timeout = timeout.min(self.config.max_timeout);
        if timeout.is_zero() {
            self.metrics.timed_out.fetch_add(1, Ordering::SeqCst);
            return Err(Status::deadline_exceeded("request timed out"));
        }
        Ok(Instant::now() + timeout)
    }

    fn remaining(&self, deadline: Instant) -> Result<Duration, Status> {
        let remaining = deadline.saturating_duration_since(Instant::now());
        if remaining.is_zero() {
            self.metrics.timed_out.fetch_add(1, Ordering::SeqCst);
            return Err(Status::deadline_exceeded("request timed out"));
        }
        Ok(remaining)
    }

    async fn acquire(&self, deadline: Instant) -> Result<ActiveGuard, Status> {
        self.acquire_from(
            &self.semaphore,
            deadline,
            "worker concurrency limit reached",
        )
        .await
    }

    async fn acquire_fts(&self, deadline: Instant) -> Result<ActiveGuard, Status> {
        self.acquire_from(
            &self.fts_semaphore,
            deadline,
            "worker FTS concurrency limit reached",
        )
        .await
    }

    async fn acquire_from(
        &self,
        semaphore: &Arc<Semaphore>,
        deadline: Instant,
        limit_message: &'static str,
    ) -> Result<ActiveGuard, Status> {
        let permit = match self.config.overload_policy {
            crate::config::OverloadPolicy::Reject => match semaphore.clone().try_acquire_owned() {
                Ok(permit) => permit,
                Err(_) => {
                    self.metrics
                        .rejected_overload
                        .fetch_add(1, Ordering::SeqCst);
                    return Err(Status::resource_exhausted(limit_message));
                }
            },
            crate::config::OverloadPolicy::Queue => {
                let remaining = self.remaining(deadline)?;
                match tokio::time::timeout(remaining, semaphore.clone().acquire_owned()).await {
                    Ok(Ok(permit)) => permit,
                    Ok(Err(_)) => return Err(Status::internal("worker semaphore closed")),
                    Err(_) => {
                        self.metrics
                            .rejected_overload
                            .fetch_add(1, Ordering::SeqCst);
                        return Err(Status::resource_exhausted(format!(
                            "{limit_message} before request timeout"
                        )));
                    }
                }
            }
        };
        Ok(ActiveGuard::new(permit, Arc::clone(&self.metrics)))
    }

    async fn run_blocking<T, F>(
        &self,
        guard: ActiveGuard,
        deadline: Instant,
        work: F,
    ) -> Result<T, Status>
    where
        T: Send + 'static,
        F: FnOnce() -> Result<T, Status> + Send + 'static,
    {
        let remaining = self.remaining(deadline)?;
        let handle = tokio::task::spawn_blocking(move || {
            let _guard = guard;
            work()
        });
        match tokio::time::timeout(remaining, handle).await {
            Ok(Ok(result)) => result,
            Ok(Err(_)) => Err(Status::internal("worker task failed")),
            Err(_) => {
                self.metrics.timed_out.fetch_add(1, Ordering::SeqCst);
                Err(Status::deadline_exceeded("request timed out"))
            }
        }
    }

    async fn initialize_fts(&self, deadline: Instant) -> Result<Arc<FtsServices>, Status> {
        let remaining = self.remaining(deadline)?;
        match tokio::time::timeout(remaining, self.fts.services()).await {
            Ok(result) => result,
            Err(_) => {
                self.metrics.timed_out.fetch_add(1, Ordering::SeqCst);
                Err(Status::deadline_exceeded("request timed out"))
            }
        }
    }

    async fn run_fts<T, Fut>(
        &self,
        guard: ActiveGuard,
        deadline: Instant,
        work: Fut,
    ) -> Result<T, Status>
    where
        Fut: std::future::Future<Output = Result<T, lobe_fts_sync::FtsSyncError>>,
    {
        let remaining = self.remaining(deadline)?;
        match tokio::time::timeout(remaining, async move {
            let _guard = guard;
            work.await
        })
        .await
        {
            Ok(Ok(value)) => Ok(value),
            Ok(Err(error)) => Err(crate::fts::map_fts_error(error)),
            Err(_) => {
                self.metrics.timed_out.fetch_add(1, Ordering::SeqCst);
                Err(Status::deadline_exceeded("request timed out"))
            }
        }
    }

    pub(crate) async fn close_fts(&self) {
        self.fts.close().await;
    }

    fn map_media_result<T>(&self, result: Result<T, MediaError>) -> Result<T, Status> {
        match result {
            Ok(value) => Ok(value),
            Err(MediaError::Timeout(_)) => {
                self.metrics.timed_out.fetch_add(1, Ordering::SeqCst);
                Err(Status::deadline_exceeded("media operation timed out"))
            }
            Err(error) => Err(map_media_error(error)),
        }
    }
}

#[async_trait]
impl WorkerService for WorkerServiceImpl {
    async fn parse_document(
        &self,
        request: Request<pb::ParseDocumentRequest>,
    ) -> Result<Response<pb::ParseDocumentResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        check_input_bytes(&self.config, req.content.len())?;
        let format = resolve_document_format(req.format, &req.filename)?;
        let parse_options = build_parse_options(&self.config, req.parse_options.as_ref());
        let content = req.content;
        let response = self
            .run_blocking(guard, deadline, move || {
                let document = lobe_parse::parse_with_options(format, &content, &parse_options)
                    .map_err(map_parse_error)?;
                Ok(pb::ParseDocumentResponse {
                    document: Some(document_to_proto(document)),
                })
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn chunk_document(
        &self,
        request: Request<pb::ChunkDocumentRequest>,
    ) -> Result<Response<pb::ChunkDocumentResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        check_input_bytes(&self.config, req.content.len())?;
        let format = resolve_document_format(req.format, &req.filename)?;
        let parse_options = build_parse_options(&self.config, req.parse_options.as_ref());
        let chunk_options = build_chunk_options(req.chunk_options.as_ref());
        let content = req.content;
        let response = self
            .run_blocking(guard, deadline, move || {
                let parsed = lobe_parse::parse_and_chunk_with_options(
                    format,
                    &content,
                    &parse_options,
                    &chunk_options,
                )
                .map_err(map_parse_error)?;
                let format_proto = document_format_to_proto(parsed.document.format);
                let chunks: Vec<pb::DocumentChunk> =
                    parsed.chunks.into_iter().map(chunk_to_proto).collect();
                let chunk_count = u32::try_from(chunks.len()).unwrap_or(u32::MAX);
                let total_char_count: u64 = chunks.iter().map(|chunk| chunk.char_count).sum();
                let total_byte_count: u64 = chunks.iter().map(|chunk| chunk.byte_count).sum();
                Ok(pb::ChunkDocumentResponse {
                    chunks,
                    metadata: Some(pb::ChunkMetadata {
                        format: format_proto,
                        chunk_count,
                        total_char_count,
                        total_byte_count,
                    }),
                })
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn count_tokens(
        &self,
        request: Request<pb::CountTokensRequest>,
    ) -> Result<Response<pb::CountTokensResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        validate_token_request(&self.config, &req)?;
        let model = req.model;
        let texts = req.texts;
        let response = self
            .run_blocking(guard, deadline, move || {
                let counts =
                    count_tokens_batch_detailed(&model, &texts).map_err(map_token_error)?;
                let mut total_tokens: u64 = 0;
                let mut total_base_tokens: u64 = 0;
                let items: Vec<pb::TokenCount> = counts
                    .into_iter()
                    .map(|count| {
                        let tokens = count.tokens as u64;
                        let base_tokens = count.base_tokens as u64;
                        total_tokens = total_tokens.saturating_add(tokens);
                        total_base_tokens = total_base_tokens.saturating_add(base_tokens);
                        pb::TokenCount {
                            tokens,
                            base_tokens,
                            encoding: token_encoding_to_proto(count.encoding),
                            accuracy: token_accuracy_to_proto(count.accuracy),
                            calibration_ratio: count.calibration_ratio,
                        }
                    })
                    .collect();
                Ok(pb::CountTokensResponse {
                    items,
                    total_tokens,
                    total_base_tokens,
                })
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn probe_image(
        &self,
        request: Request<pb::ProbeImageRequest>,
    ) -> Result<Response<pb::ProbeImageResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        check_image_bytes(&self.config, req.content.len())?;
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                let meta = check_image_admission(&config, &req.content)?;
                Ok(pb::ProbeImageResponse {
                    width: meta.width,
                    height: meta.height,
                    format: image_format_to_proto(meta.format),
                    mime_type: meta.format.mime_type().to_owned(),
                    byte_size: req.content.len() as u64,
                })
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn resize_image(
        &self,
        request: Request<pb::ResizeImageRequest>,
    ) -> Result<Response<pb::ResizeImageResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        check_image_bytes(&self.config, req.content.len())?;
        if req.max_width == 0 || req.max_height == 0 {
            return Err(Status::invalid_argument(
                "max dimensions must be greater than zero",
            ));
        }
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                check_image_admission(&config, &req.content)?;
                let output = lobe_media::image::resize(&req.content, req.max_width, req.max_height)
                    .map_err(map_media_error)?;
                let meta = lobe_media::image::probe_image(&output).map_err(map_media_error)?;
                Ok(pb::ResizeImageResponse {
                    content: output,
                    width: meta.width,
                    height: meta.height,
                    format: image_format_to_proto(meta.format),
                    mime_type: meta.format.mime_type().to_owned(),
                })
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn thumbnail_image(
        &self,
        request: Request<pb::ThumbnailImageRequest>,
    ) -> Result<Response<pb::ThumbnailImageResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        check_image_bytes(&self.config, req.content.len())?;
        if req.max_edge == 0 {
            return Err(Status::invalid_argument(
                "max_edge must be greater than zero",
            ));
        }
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                check_image_admission(&config, &req.content)?;
                let output = lobe_media::image::thumbnail(&req.content, req.max_edge)
                    .map_err(map_media_error)?;
                let meta = lobe_media::image::probe_image(&output).map_err(map_media_error)?;
                Ok(pb::ThumbnailImageResponse {
                    content: output,
                    width: meta.width,
                    height: meta.height,
                    format: image_format_to_proto(meta.format),
                    mime_type: meta.format.mime_type().to_owned(),
                })
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn convert_image(
        &self,
        request: Request<pb::ConvertImageRequest>,
    ) -> Result<Response<pb::ConvertImageResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        check_image_bytes(&self.config, req.content.len())?;
        let target_format = proto_to_image_format(req.target_format)?;
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                check_image_admission(&config, &req.content)?;
                let output = lobe_media::image::convert_format(&req.content, target_format)
                    .map_err(map_media_error)?;
                let meta = lobe_media::image::probe_image(&output).map_err(map_media_error)?;
                Ok(pb::ConvertImageResponse {
                    content: output,
                    width: meta.width,
                    height: meta.height,
                    format: image_format_to_proto(meta.format),
                    mime_type: meta.format.mime_type().to_owned(),
                })
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn blur_hash_image(
        &self,
        request: Request<pb::BlurHashImageRequest>,
    ) -> Result<Response<pb::BlurHashImageResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        check_image_bytes(&self.config, req.content.len())?;
        let (components_x, components_y) = match (req.components_x, req.components_y) {
            (None, None) => (DEFAULT_BLURHASH_COMPONENTS_X, DEFAULT_BLURHASH_COMPONENTS_Y),
            (Some(x), Some(y)) => (x, y),
            _ => {
                return Err(Status::invalid_argument(
                    "components_x and components_y must be set together",
                ));
            }
        };
        if !(1..=9).contains(&components_x) || !(1..=9).contains(&components_y) {
            return Err(Status::invalid_argument(
                "blurhash components must be in 1..=9",
            ));
        }
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                check_image_admission(&config, &req.content)?;
                let blurhash =
                    lobe_media::image::blurhash(&req.content, components_x, components_y)
                        .map_err(map_media_error)?;
                Ok(pb::BlurHashImageResponse {
                    blurhash,
                    components_x,
                    components_y,
                })
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn probe_media(
        &self,
        request: Request<pb::ProbeMediaRequest>,
    ) -> Result<Response<pb::ProbeMediaResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let _guard = self.acquire(deadline).await?;
        check_input_bytes(&self.config, req.content.len())?;
        if req.content.is_empty() {
            return Err(Status::invalid_argument("media content is empty"));
        }
        let (dir, input) = write_temp_input(req.content).await?;
        let remaining = self.remaining(deadline)?;
        let result = self
            .ffmpeg
            .with_timeout(remaining)
            .probe_duration(&input)
            .await;
        drop(dir);
        let duration = self.map_media_result(result)?;
        Ok(Response::new(pb::ProbeMediaResponse {
            duration_ms: u64::try_from(duration.as_millis()).unwrap_or(u64::MAX),
            duration_seconds: duration.as_secs_f64(),
        }))
    }

    async fn extract_frames(
        &self,
        request: Request<pb::ExtractFramesRequest>,
    ) -> Result<Response<pb::ExtractFramesResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let _guard = self.acquire(deadline).await?;
        check_input_bytes(&self.config, req.content.len())?;
        if req.content.is_empty() {
            return Err(Status::invalid_argument("media content is empty"));
        }
        let selection = match req.selection {
            None => {
                return Err(Status::invalid_argument(
                    "frame_count or timestamps selection is required",
                ));
            }
            Some(pb::extract_frames_request::Selection::FrameCount(count)) => {
                if count == 0 {
                    return Err(Status::invalid_argument(
                        "frame_count must be greater than zero",
                    ));
                }
                let count = count as usize;
                if count > self.config.max_frames {
                    return Err(Status::resource_exhausted(format!(
                        "frame_count exceeds max_frames limit ({} > {})",
                        count, self.config.max_frames
                    )));
                }
                FrameSelection::Count(count)
            }
            Some(pb::extract_frames_request::Selection::Timestamps(timestamps)) => {
                let count = timestamps.timestamps_ms.len();
                if count > self.config.max_frames {
                    return Err(Status::resource_exhausted(format!(
                        "timestamps exceed max_frames limit ({} > {})",
                        count, self.config.max_frames
                    )));
                }
                FrameSelection::Timestamps(
                    timestamps
                        .timestamps_ms
                        .into_iter()
                        .map(|ms| (ms, Duration::from_millis(ms)))
                        .collect(),
                )
            }
        };
        if let FrameSelection::Timestamps(timestamps) = &selection {
            if timestamps.is_empty() {
                return Ok(Response::new(pb::ExtractFramesResponse {
                    frames: Vec::new(),
                }));
            }
        }
        let (dir, input) = write_temp_input(req.content).await?;
        let timestamps: Vec<(u64, Duration)> = match selection {
            FrameSelection::Count(count) => {
                let remaining = self.remaining(deadline)?;
                let result = self
                    .ffmpeg
                    .with_timeout(remaining)
                    .probe_duration(&input)
                    .await;
                let duration = self.map_media_result(result)?;
                (0..count)
                    .map(|index| {
                        let micros = duration.as_micros() * index as u128 / count as u128;
                        let micros = micros.min(u64::MAX as u128) as u64;
                        (micros / 1000, Duration::from_micros(micros))
                    })
                    .collect()
            }
            FrameSelection::Timestamps(timestamps) => timestamps,
        };
        let mut frames = Vec::with_capacity(timestamps.len());
        let mut total_output_bytes: u64 = 0;
        for (timestamp_ms, timestamp) in timestamps {
            let remaining = self.remaining(deadline)?;
            let result = self
                .ffmpeg
                .with_timeout(remaining)
                .extract_frames_at(&input, &[timestamp])
                .await;
            let mut extracted = self.map_media_result(result)?;
            let bytes = extracted
                .pop()
                .ok_or_else(|| Status::internal("media process produced no frame"))?;
            total_output_bytes = total_output_bytes.saturating_add(bytes.len() as u64);
            if total_output_bytes > self.config.max_output_bytes as u64 {
                return Err(Status::resource_exhausted(
                    "extracted frames exceed max_output_bytes limit",
                ));
            }
            let meta = lobe_media::image::probe_image(&bytes).map_err(map_media_error)?;
            frames.push(pb::MediaFrame {
                content: bytes,
                timestamp_ms,
                width: meta.width,
                height: meta.height,
                mime_type: meta.format.mime_type().to_owned(),
            });
        }
        drop(dir);
        Ok(Response::new(pb::ExtractFramesResponse { frames }))
    }

    async fn transcode_media(
        &self,
        request: Request<pb::TranscodeMediaRequest>,
    ) -> Result<Response<pb::TranscodeMediaResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let _guard = self.acquire(deadline).await?;
        check_input_bytes(&self.config, req.content.len())?;
        if req.content.is_empty() {
            return Err(Status::invalid_argument("media content is empty"));
        }
        let container = proto_to_container_format(req.container)?;
        if req.max_width == Some(0) {
            return Err(Status::invalid_argument(
                "max_width must be greater than zero",
            ));
        }
        let mut options = TranscodeOptions::new(container);
        if let Some(codec) = &req.video_codec {
            validate_media_arg("video_codec", codec)?;
            options = options.with_video_codec(codec.clone());
        }
        if let Some(codec) = &req.audio_codec {
            validate_media_arg("audio_codec", codec)?;
            options = options.with_audio_codec(codec.clone());
        }
        if let Some(max_width) = req.max_width {
            options = options.with_max_width(max_width);
        }
        if let Some(bitrate) = &req.video_bitrate {
            validate_media_arg("video_bitrate", bitrate)?;
            options = options.with_video_bitrate(bitrate.clone());
        }
        if let Some(bitrate) = &req.audio_bitrate {
            validate_media_arg("audio_bitrate", bitrate)?;
            options = options.with_audio_bitrate(bitrate.clone());
        }
        let (dir, input) = write_temp_input(req.content).await?;
        let remaining = self.remaining(deadline)?;
        let result = self
            .ffmpeg
            .with_timeout(remaining)
            .transcode(&input, &options)
            .await;
        drop(dir);
        let output = self.map_media_result(result)?;
        if output.len() > self.config.max_output_bytes {
            return Err(Status::resource_exhausted(format!(
                "transcoded output exceeds max_output_bytes limit ({} > {})",
                output.len(),
                self.config.max_output_bytes
            )));
        }
        Ok(Response::new(pb::TranscodeMediaResponse {
            content: output,
            container: req.container,
            mime_type: container.mime_type().to_owned(),
        }))
    }

    async fn create_collab_document(
        &self,
        request: Request<pb::CreateCollabDocumentRequest>,
    ) -> Result<Response<pb::CreateCollabDocumentResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        crate::collab::validate_create_request(&self.config, &req)?;
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                crate::collab::create_document(&config, req)
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn apply_collab_updates(
        &self,
        request: Request<pb::ApplyCollabUpdatesRequest>,
    ) -> Result<Response<pb::ApplyCollabUpdatesResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        crate::collab::validate_apply_request(&self.config, &req)?;
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                crate::collab::apply_updates(&config, req)
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn sync_collab_document(
        &self,
        request: Request<pb::SyncCollabDocumentRequest>,
    ) -> Result<Response<pb::SyncCollabDocumentResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        crate::collab::validate_sync_request(&self.config, &req)?;
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                crate::collab::sync_document(&config, req)
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn compress_collab_updates(
        &self,
        request: Request<pb::CompressCollabUpdatesRequest>,
    ) -> Result<Response<pb::CompressCollabUpdatesResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        crate::collab::validate_compress_request(&self.config, &req)?;
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                crate::collab::compress_updates(&config, req)
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn project_collab_document(
        &self,
        request: Request<pb::ProjectCollabDocumentRequest>,
    ) -> Result<Response<pb::ProjectCollabDocumentResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        crate::collab::validate_project_request(&self.config, &req)?;
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                crate::collab::project_document(&config, req)
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn edit_collab_document(
        &self,
        request: Request<pb::EditCollabDocumentRequest>,
    ) -> Result<Response<pb::EditCollabDocumentResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire(deadline).await?;
        crate::collab::validate_edit_request(&self.config, &req)?;
        let config = Arc::clone(&self.config);
        let response = self
            .run_blocking(guard, deadline, move || {
                crate::collab::edit_document(&config, req)
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn fts_sync_drain(
        &self,
        request: Request<pb::FtsSyncDrainRequest>,
    ) -> Result<Response<pb::FtsSyncDrainResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let claim_limit = crate::fts::validate_claim_limit(req.claim_limit)?;
        let guard = self.acquire_fts(deadline).await?;
        let services = self.initialize_fts(deadline).await?;
        let response = self
            .run_fts(guard, deadline, async move {
                crate::fts::drain(&services, claim_limit).await
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn fts_sync_status(
        &self,
        request: Request<pb::FtsSyncStatusRequest>,
    ) -> Result<Response<pb::FtsSyncStatusResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire_fts(deadline).await?;
        let services = self.initialize_fts(deadline).await?;
        let response = self
            .run_fts(guard, deadline, async move {
                crate::fts::sync_status(&services).await
            })
            .await?;
        Ok(Response::new(response))
    }

    async fn fts_reindex_status(
        &self,
        request: Request<pb::FtsReindexStatusRequest>,
    ) -> Result<Response<pb::FtsReindexStatusResponse>, Status> {
        let (metadata, _, req) = request.into_parts();
        let deadline = self.request_deadline(req.request_options.as_ref(), &metadata)?;
        let guard = self.acquire_fts(deadline).await?;
        let services = self.initialize_fts(deadline).await?;
        let response = self
            .run_fts(guard, deadline, async move {
                crate::fts::reindex_status(&services).await
            })
            .await?;
        Ok(Response::new(response))
    }
}

fn check_input_bytes(config: &WorkerConfig, len: usize) -> Result<(), Status> {
    if len > config.max_input_bytes {
        return Err(Status::resource_exhausted(format!(
            "input exceeds max_input_bytes limit ({} > {})",
            len, config.max_input_bytes
        )));
    }
    Ok(())
}

fn check_image_bytes(config: &WorkerConfig, len: usize) -> Result<(), Status> {
    if len > config.max_image_bytes {
        return Err(Status::resource_exhausted(format!(
            "image exceeds max_image_bytes limit ({} > {})",
            len, config.max_image_bytes
        )));
    }
    Ok(())
}

fn check_image_admission(
    config: &WorkerConfig,
    content: &[u8],
) -> Result<lobe_media::image::ImageMetadata, Status> {
    let meta = lobe_media::image::probe_image(content).map_err(map_media_error)?;
    if meta.width > config.max_image_dimension || meta.height > config.max_image_dimension {
        return Err(Status::resource_exhausted(format!(
            "image dimension exceeds max_image_dimension limit ({}x{} > {})",
            meta.width, meta.height, config.max_image_dimension
        )));
    }
    let pixels = u64::from(meta.width) * u64::from(meta.height);
    if pixels > config.max_image_pixels {
        return Err(Status::resource_exhausted(format!(
            "image pixels exceed max_image_pixels limit ({} > {})",
            pixels, config.max_image_pixels
        )));
    }
    Ok(meta)
}

fn validate_token_request(
    config: &WorkerConfig,
    request: &pb::CountTokensRequest,
) -> Result<(), Status> {
    if request.model.trim().is_empty() || request.model.len() > 256 {
        return Err(Status::invalid_argument(
            "model is required and must be at most 256 bytes",
        ));
    }
    if request.texts.len() > config.max_token_batch {
        return Err(Status::resource_exhausted(format!(
            "token batch exceeds max_token_batch limit ({} > {})",
            request.texts.len(),
            config.max_token_batch
        )));
    }
    let mut total_bytes: usize = 0;
    for text in &request.texts {
        if text.len() > config.max_token_text_bytes {
            return Err(Status::resource_exhausted(format!(
                "token text exceeds max_token_text_bytes limit ({} > {})",
                text.len(),
                config.max_token_text_bytes
            )));
        }
        total_bytes = total_bytes.saturating_add(text.len());
        if total_bytes > config.max_token_total_bytes {
            return Err(Status::resource_exhausted(format!(
                "token request exceeds max_token_total_bytes limit ({} > {})",
                total_bytes, config.max_token_total_bytes
            )));
        }
    }
    Ok(())
}

fn build_parse_options(
    config: &WorkerConfig,
    options: Option<&pb::DocumentParseOptions>,
) -> ParseOptions {
    let defaults = ParseOptions::default();
    let max_bytes = match options.and_then(|options| options.max_bytes) {
        Some(value) if value > 0 => usize::try_from(value)
            .unwrap_or(usize::MAX)
            .min(config.max_input_bytes),
        _ => config.max_input_bytes,
    };
    let zip = options.and_then(|options| options.zip_limits);
    let zip_limits = ZipLimits {
        max_entries: resolve_limit(
            zip.and_then(|zip| zip.max_entries),
            defaults.zip_limits.max_entries as u64,
            config.max_zip_entries,
        ) as usize,
        max_entry_bytes: resolve_limit(
            zip.and_then(|zip| zip.max_entry_bytes),
            defaults.zip_limits.max_entry_bytes,
            config.max_zip_entry_bytes,
        ),
        max_total_bytes: resolve_limit(
            zip.and_then(|zip| zip.max_total_bytes),
            defaults.zip_limits.max_total_bytes,
            config.max_zip_total_bytes,
        ),
    };
    ParseOptions {
        max_bytes,
        zip_limits,
    }
}

fn resolve_limit(requested: Option<u64>, default: u64, cap: u64) -> u64 {
    match requested {
        Some(value) if value > 0 => value.min(cap),
        _ => default.min(cap),
    }
}

fn build_chunk_options(options: Option<&pb::ChunkOptions>) -> ChunkOptions {
    let defaults = ChunkOptions::default();
    ChunkOptions {
        max_chars: options
            .and_then(|options| options.max_chars)
            .map_or(defaults.max_chars, |value| value as usize),
        overlap_chars: options
            .and_then(|options| options.overlap_chars)
            .map_or(defaults.overlap_chars, |value| value as usize),
        min_chars: options
            .and_then(|options| options.min_chars)
            .map_or(0, |value| value as usize),
    }
}

fn validate_media_arg(name: &str, value: &str) -> Result<(), Status> {
    if value.is_empty() || value.len() > 128 || value.contains('\0') {
        return Err(Status::invalid_argument(format!(
            "{name} must be a non-empty option of at most 128 bytes"
        )));
    }
    Ok(())
}

async fn write_temp_input(content: Vec<u8>) -> Result<(TempDir, PathBuf), Status> {
    let prefix = format!("lobe-worker-{}-", std::process::id());
    let dir = tempfile::Builder::new()
        .prefix(&prefix)
        .tempdir()
        .map_err(|_| Status::internal("failed to create temporary directory"))?;
    let path = dir.path().join("input.bin");
    tokio::fs::write(&path, content)
        .await
        .map_err(|_| Status::internal("failed to write temporary input"))?;
    Ok((dir, path))
}

fn parse_grpc_timeout(metadata: &MetadataMap) -> Option<Duration> {
    let raw = metadata.get("grpc-timeout")?.to_str().ok()?;
    parse_grpc_timeout_str(raw)
}

fn parse_grpc_timeout_str(raw: &str) -> Option<Duration> {
    if raw.len() < 2 {
        return None;
    }
    let (digits, unit) = raw.split_at(raw.len() - 1);
    let value: u64 = digits.parse().ok()?;
    let unit_nanos: u128 = match unit {
        "n" => 1,
        "u" => 1_000,
        "m" => 1_000_000,
        "S" => 1_000_000_000,
        "M" => 60 * 1_000_000_000,
        "H" => 3_600 * 1_000_000_000,
        _ => return None,
    };
    let total_nanos = u128::from(value) * unit_nanos;
    let secs = total_nanos / 1_000_000_000;
    if secs > u128::from(u64::MAX) {
        return None;
    }
    let nanos = (total_nanos % 1_000_000_000) as u32;
    Some(Duration::new(secs as u64, nanos))
}
