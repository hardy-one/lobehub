//! FFmpeg/FFprobe CLI wrapper with a timeout and a concurrency semaphore.
//!
//! Every FFmpeg or FFprobe invocation acquires one permit from a
//! [`tokio::sync::Semaphore`] sized by [`FfmpegConfig::max_concurrent`], is
//! killed if it exceeds [`FfmpegConfig::timeout`], and runs against temporary
//! files created through [`tempfile`] inside a per-operation directory that is
//! removed when the operation returns.
//!
//! Reference baseline: `apps/server/src/services/generation/ffmpegPath.ts:6`
//! (`FFMPEG_PATH || 'ffmpeg'`) and
//! `apps/server/src/services/generation/ffmpeg.ts:18-29` (`execFfmpeg`).

use std::ffi::{OsStr, OsString};
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::Arc;
use std::time::Duration;

use tempfile::Builder as TempBuilder;
use tokio::io::AsyncReadExt;
use tokio::process::{Child, Command};
use tokio::sync::Semaphore;
use tokio::time::timeout;

use crate::error::MediaError;

/// Default per-process timeout for FFmpeg/FFprobe invocations.
pub const DEFAULT_TIMEOUT: Duration = Duration::from_secs(120);
/// Default number of concurrent FFmpeg/FFprobe processes.
pub const DEFAULT_MAX_CONCURRENT: usize = 4;
/// Maximum number of stderr characters kept in a failure message.
const MAX_STDERR_CHARS: usize = 4096;

/// Configuration for [`FfmpegRunner`].
#[derive(Debug, Clone)]
pub struct FfmpegConfig {
    /// Path or name of the `ffmpeg` binary. Defaults to `FFMPEG_PATH` or a
    /// system `ffmpeg` on PATH (`/usr/bin/ffmpeg` when present).
    pub ffmpeg_binary: PathBuf,
    /// Path or name of the `ffprobe` binary. Defaults to `FFPROBE_PATH`, a
    /// sibling of `ffmpeg_binary`, or a system `ffprobe` on PATH.
    pub ffprobe_binary: PathBuf,
    /// Maximum time one process may run before it is killed.
    pub timeout: Duration,
    /// Maximum number of processes allowed to run at the same time. Values of
    /// zero are clamped to one by [`FfmpegRunner::new`].
    pub max_concurrent: usize,
}

impl FfmpegConfig {
    /// Builds a configuration by probing the environment.
    ///
    /// `FFMPEG_PATH` and `FFPROBE_PATH` win when set. Otherwise `/usr/bin/ffmpeg`
    /// and `/usr/bin/ffprobe` are used when present, falling back to the bare
    /// binary names resolved through `PATH`.
    pub fn detect() -> Self {
        let ffmpeg_binary = env_path("FFMPEG_PATH").unwrap_or_else(|| system_binary("ffmpeg"));
        let ffprobe_binary = detect_ffprobe(&ffmpeg_binary);
        Self {
            ffmpeg_binary,
            ffprobe_binary,
            timeout: DEFAULT_TIMEOUT,
            max_concurrent: DEFAULT_MAX_CONCURRENT,
        }
    }

    /// Replaces the ffmpeg binary path.
    pub fn with_ffmpeg_binary(mut self, binary: impl Into<PathBuf>) -> Self {
        self.ffmpeg_binary = binary.into();
        self
    }

    /// Replaces the ffprobe binary path.
    pub fn with_ffprobe_binary(mut self, binary: impl Into<PathBuf>) -> Self {
        self.ffprobe_binary = binary.into();
        self
    }

    /// Replaces the per-process timeout.
    pub fn with_timeout(mut self, timeout: Duration) -> Self {
        self.timeout = timeout;
        self
    }

    /// Replaces the concurrency limit.
    pub fn with_max_concurrent(mut self, max_concurrent: usize) -> Self {
        self.max_concurrent = max_concurrent;
        self
    }
}

impl Default for FfmpegConfig {
    fn default() -> Self {
        Self::detect()
    }
}

/// Captured output of a successful process run.
#[derive(Debug, Clone, Default)]
pub struct CommandOutput {
    /// Standard output bytes.
    pub stdout: Vec<u8>,
    /// Standard error as lossy UTF-8.
    pub stderr: String,
}

/// Owns a spawned child until it has been reaped. If the surrounding future is
/// cancelled (dropped) while waiting, the child is killed and a background task
/// awaits it so the process table does not accumulate zombies.
struct ChildReaper {
    child: Option<Child>,
}

impl ChildReaper {
    fn new(child: Child) -> Self {
        Self { child: Some(child) }
    }

    fn mark_reaped(&mut self) {
        self.child = None;
    }

    async fn kill_and_wait(&mut self) {
        if let Some(mut child) = self.child.take() {
            let _ = child.start_kill();
            let _ = child.wait().await;
        }
    }
}

impl Drop for ChildReaper {
    fn drop(&mut self) {
        let Some(mut child) = self.child.take() else {
            return;
        };
        let _ = child.start_kill();
        if let Ok(handle) = tokio::runtime::Handle::try_current() {
            handle.spawn(async move {
                let _ = child.wait().await;
            });
        }
    }
}

/// Runs FFmpeg and FFprobe commands under a shared timeout and concurrency limit.
#[derive(Debug, Clone)]
pub struct FfmpegRunner {
    config: Arc<FfmpegConfig>,
    permits: Arc<Semaphore>,
}

impl FfmpegRunner {
    /// Creates a runner with a semaphore sized to `config.max_concurrent`
    /// (clamped to at least one permit).
    pub fn new(config: FfmpegConfig) -> Self {
        let permits = Arc::new(Semaphore::new(config.max_concurrent.max(1)));
        Self {
            config: Arc::new(config),
            permits,
        }
    }

    /// Returns a runner that shares this runner's concurrency semaphore but
    /// enforces a different per-process timeout.
    pub fn with_timeout(&self, timeout: Duration) -> Self {
        let mut config = (*self.config).clone();
        config.timeout = timeout;
        Self {
            config: Arc::new(config),
            permits: Arc::clone(&self.permits),
        }
    }

    /// Returns the configuration in use.
    pub fn config(&self) -> &FfmpegConfig {
        &self.config
    }

    /// Returns how many execution permits are currently free.
    pub fn available_permits(&self) -> usize {
        self.permits.available_permits()
    }

    /// Runs the configured `ffmpeg` binary with `args`.
    ///
    /// The call waits for a semaphore permit, then enforces
    /// [`FfmpegConfig::timeout`]. A process that outlives the timeout is killed
    /// and awaited before this call returns. Non-zero exit status is returned
    /// as [`MediaError::ProcessFailed`] with a truncated stderr tail.
    pub async fn run<S>(&self, args: &[S]) -> Result<CommandOutput, MediaError>
    where
        S: AsRef<OsStr>,
    {
        self.run_binary(&self.config.ffmpeg_binary, args).await
    }

    async fn run_binary<S>(&self, binary: &Path, args: &[S]) -> Result<CommandOutput, MediaError>
    where
        S: AsRef<OsStr>,
    {
        let permit = self
            .permits
            .acquire()
            .await
            .map_err(|_| MediaError::SemaphoreClosed)?;

        let mut command = Command::new(binary);
        command
            .args(args)
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(true);

        let mut child = command.spawn().map_err(|error| MediaError::ProcessSpawn {
            binary: binary.display().to_string(),
            message: error.to_string(),
        })?;
        let stdout = child.stdout.take();
        let stderr = child.stderr.take();
        let stdout_task = tokio::spawn(async move {
            let mut buffer = Vec::new();
            if let Some(mut stream) = stdout {
                let _ = stream.read_to_end(&mut buffer).await;
            }
            buffer
        });
        let stderr_task = tokio::spawn(async move {
            let mut buffer = Vec::new();
            if let Some(mut stream) = stderr {
                let _ = stream.read_to_end(&mut buffer).await;
            }
            buffer
        });

        let mut reaper = ChildReaper::new(child);
        let wait_result = {
            let child = reaper
                .child
                .as_mut()
                .ok_or_else(|| MediaError::ProcessIo("child handle missing".to_owned()))?;
            timeout(self.config.timeout, child.wait()).await
        };

        let status = match wait_result {
            Ok(Ok(status)) => {
                reaper.mark_reaped();
                status
            }
            Ok(Err(error)) => return Err(MediaError::ProcessIo(error.to_string())),
            Err(_) => {
                reaper.kill_and_wait().await;
                let _ = stdout_task.await;
                let _ = stderr_task.await;
                return Err(MediaError::Timeout(self.config.timeout));
            }
        };
        let stdout = stdout_task.await.unwrap_or_default();
        let stderr = stderr_task.await.unwrap_or_default();
        drop(permit);

        if !status.success() {
            return Err(MediaError::ProcessFailed {
                binary: binary.display().to_string(),
                code: status.code(),
                stderr: summarize_stderr(&stderr),
            });
        }

        Ok(CommandOutput {
            stdout,
            stderr: String::from_utf8_lossy(&stderr).into_owned(),
        })
    }

    /// Probes the media duration with `ffprobe`.
    pub async fn probe_duration(&self, input: &Path) -> Result<Duration, MediaError> {
        let args = vec![
            OsString::from("-v"),
            OsString::from("error"),
            OsString::from("-show_entries"),
            OsString::from("format=duration"),
            OsString::from("-of"),
            OsString::from("default=noprint_wrappers=1:nokey=1"),
            input.as_os_str().to_os_string(),
        ];
        let output = self.run_binary(&self.config.ffprobe_binary, &args).await?;
        let text = String::from_utf8_lossy(&output.stdout).trim().to_owned();
        let seconds: f64 = text.parse().map_err(|error| {
            MediaError::ProbeFailed(format!("cannot parse duration `{text}`: {error}"))
        })?;
        if !seconds.is_finite() || seconds <= 0.0 {
            return Err(MediaError::ProbeFailed(format!(
                "invalid duration `{text}`"
            )));
        }
        Ok(Duration::from_secs_f64(seconds))
    }

    /// Extracts one PNG frame at each timestamp, in input order.
    ///
    /// Frames are written into a per-call [`tempfile`] directory and read back
    /// into memory; the directory is removed before this function returns,
    /// including on error.
    pub async fn extract_frames_at(
        &self,
        input: &Path,
        timestamps: &[Duration],
    ) -> Result<Vec<Vec<u8>>, MediaError> {
        if timestamps.is_empty() {
            return Ok(Vec::new());
        }

        let directory = temp_directory()?;
        let mut frames = Vec::with_capacity(timestamps.len());
        for (index, timestamp) in timestamps.iter().enumerate() {
            let output = directory.path().join(format!("frame_{index:04}.png"));
            let args = vec![
                OsString::from("-hide_banner"),
                OsString::from("-loglevel"),
                OsString::from("error"),
                OsString::from("-y"),
                OsString::from("-ss"),
                OsString::from(format_seconds(*timestamp)),
                OsString::from("-i"),
                input.as_os_str().to_os_string(),
                OsString::from("-frames:v"),
                OsString::from("1"),
                OsString::from("-an"),
                OsString::from("-f"),
                OsString::from("image2"),
                output.as_os_str().to_os_string(),
            ];
            self.run(&args).await?;
            let bytes = std::fs::read(&output)?;
            if bytes.is_empty() {
                return Err(MediaError::EmptyOutput(output.display().to_string()));
            }
            frames.push(bytes);
        }
        Ok(frames)
    }

    /// Extracts `count` PNG frames evenly spread across the media duration.
    ///
    /// Frame `i` (zero-based) is taken at `duration * i / count`, so the first
    /// frame is at timestamp zero and the last is just before the end.
    pub async fn extract_frames(
        &self,
        input: &Path,
        count: usize,
    ) -> Result<Vec<Vec<u8>>, MediaError> {
        if count == 0 {
            return Err(MediaError::InvalidInput(
                "frame count must be greater than zero".to_owned(),
            ));
        }
        let duration = self.probe_duration(input).await?;
        let timestamps: Vec<Duration> = (0..count)
            .map(|index| {
                let micros = duration.as_micros() * index as u128 / count as u128;
                Duration::from_micros(micros.min(u64::MAX as u128) as u64)
            })
            .collect();
        self.extract_frames_at(input, &timestamps).await
    }

    /// Transcodes `input` into the requested container.
    ///
    /// Output is written into a per-call [`tempfile`] directory and returned as
    /// bytes; the directory is removed before the call returns.
    pub async fn transcode(
        &self,
        input: &Path,
        options: &TranscodeOptions,
    ) -> Result<Vec<u8>, MediaError> {
        if let Some(0) = options.max_width {
            return Err(MediaError::InvalidInput(
                "max_width must be greater than zero".to_owned(),
            ));
        }

        let directory = temp_directory()?;
        let output = directory
            .path()
            .join(format!("output.{}", options.container.extension()));

        let mut args: Vec<OsString> = vec![
            OsString::from("-hide_banner"),
            OsString::from("-loglevel"),
            OsString::from("error"),
            OsString::from("-y"),
            OsString::from("-i"),
            input.as_os_str().to_os_string(),
        ];
        append_transcode_args(&mut args, options);
        args.push(output.as_os_str().to_os_string());

        self.run(&args).await?;
        let bytes = std::fs::read(&output)?;
        if bytes.is_empty() {
            return Err(MediaError::EmptyOutput(output.display().to_string()));
        }
        Ok(bytes)
    }
}

/// Container formats supported by [`FfmpegRunner::transcode`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum ContainerFormat {
    /// WebM (VP8 video, Opus audio by default).
    WebM,
    /// MP4 (MPEG-4 Part 2 video, AAC audio by default).
    Mp4,
    /// MP3 audio only (libmp3lame by default).
    Mp3,
    /// WAV audio only (pcm_s16le by default).
    Wav,
}

impl ContainerFormat {
    /// File extension without the leading dot.
    pub const fn extension(self) -> &'static str {
        match self {
            Self::WebM => "webm",
            Self::Mp4 => "mp4",
            Self::Mp3 => "mp3",
            Self::Wav => "wav",
        }
    }

    /// MIME type of the container.
    pub const fn mime_type(self) -> &'static str {
        match self {
            Self::WebM => "video/webm",
            Self::Mp4 => "video/mp4",
            Self::Mp3 => "audio/mpeg",
            Self::Wav => "audio/wav",
        }
    }

    /// Whether this container carries audio only.
    pub const fn is_audio_only(self) -> bool {
        matches!(self, Self::Mp3 | Self::Wav)
    }

    const fn default_video_codec(self) -> Option<&'static str> {
        match self {
            Self::WebM => Some("libvpx"),
            Self::Mp4 => Some("mpeg4"),
            Self::Mp3 | Self::Wav => None,
        }
    }

    const fn default_audio_codec(self) -> Option<&'static str> {
        match self {
            Self::WebM => Some("libopus"),
            Self::Mp4 => Some("aac"),
            Self::Mp3 => Some("libmp3lame"),
            Self::Wav => Some("pcm_s16le"),
        }
    }
}

/// Options for [`FfmpegRunner::transcode`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TranscodeOptions {
    /// Target container.
    pub container: ContainerFormat,
    /// Video codec override; defaults to the container's built-in codec.
    pub video_codec: Option<String>,
    /// Audio codec override; defaults to the container's built-in codec.
    pub audio_codec: Option<String>,
    /// Optional maximum output width; aspect ratio is preserved and the
    /// source is never upscaled.
    pub max_width: Option<u32>,
    /// Optional video bitrate such as `1M`.
    pub video_bitrate: Option<String>,
    /// Optional audio bitrate such as `128k`.
    pub audio_bitrate: Option<String>,
}

impl TranscodeOptions {
    /// Creates options with defaults for `container` and no overrides.
    pub fn new(container: ContainerFormat) -> Self {
        Self {
            container,
            video_codec: None,
            audio_codec: None,
            max_width: None,
            video_bitrate: None,
            audio_bitrate: None,
        }
    }

    /// Sets the video codec.
    pub fn with_video_codec(mut self, codec: impl Into<String>) -> Self {
        self.video_codec = Some(codec.into());
        self
    }

    /// Sets the audio codec.
    pub fn with_audio_codec(mut self, codec: impl Into<String>) -> Self {
        self.audio_codec = Some(codec.into());
        self
    }

    /// Sets the maximum output width.
    pub fn with_max_width(mut self, max_width: u32) -> Self {
        self.max_width = Some(max_width);
        self
    }

    /// Sets the video bitrate.
    pub fn with_video_bitrate(mut self, bitrate: impl Into<String>) -> Self {
        self.video_bitrate = Some(bitrate.into());
        self
    }

    /// Sets the audio bitrate.
    pub fn with_audio_bitrate(mut self, bitrate: impl Into<String>) -> Self {
        self.audio_bitrate = Some(bitrate.into());
        self
    }
}

fn append_transcode_args(args: &mut Vec<OsString>, options: &TranscodeOptions) {
    let container = options.container;

    if container.is_audio_only() {
        args.push(OsString::from("-vn"));
    } else {
        let video_codec = options
            .video_codec
            .clone()
            .or_else(|| container.default_video_codec().map(str::to_owned));
        if let Some(codec) = video_codec {
            args.push(OsString::from("-c:v"));
            args.push(OsString::from(codec));
        }
        if let Some(bitrate) = &options.video_bitrate {
            args.push(OsString::from("-b:v"));
            args.push(OsString::from(bitrate));
        }
        if let Some(max_width) = options.max_width {
            args.push(OsString::from("-vf"));
            args.push(OsString::from(format!("scale='min({max_width},iw)':-2")));
        }
    }

    let audio_codec = options
        .audio_codec
        .clone()
        .or_else(|| container.default_audio_codec().map(str::to_owned));
    if let Some(codec) = audio_codec {
        args.push(OsString::from("-c:a"));
        args.push(OsString::from(codec));
    }
    if let Some(bitrate) = &options.audio_bitrate {
        if container != ContainerFormat::Wav {
            args.push(OsString::from("-b:a"));
            args.push(OsString::from(bitrate));
        }
    }
}

fn env_path(key: &str) -> Option<PathBuf> {
    std::env::var_os(key)
        .filter(|value| !value.is_empty())
        .map(PathBuf::from)
}

fn system_binary(name: &str) -> PathBuf {
    let candidate = Path::new("/usr/bin").join(name);
    if candidate.exists() {
        candidate
    } else {
        PathBuf::from(name)
    }
}

fn detect_ffprobe(ffmpeg_binary: &Path) -> PathBuf {
    if let Some(path) = env_path("FFPROBE_PATH") {
        return path;
    }
    if let Some(directory) = ffmpeg_binary.parent() {
        if !directory.as_os_str().is_empty() {
            let candidate = directory.join("ffprobe");
            if candidate.exists() {
                return candidate;
            }
        }
    }
    system_binary("ffprobe")
}

fn temp_directory() -> Result<tempfile::TempDir, MediaError> {
    let prefix = format!("lobe-media-{}-", std::process::id());
    TempBuilder::new()
        .prefix(prefix.as_str())
        .tempdir()
        .map_err(MediaError::Io)
}

fn format_seconds(duration: Duration) -> String {
    format!("{:.6}", duration.as_secs_f64())
}

fn summarize_stderr(bytes: &[u8]) -> String {
    let text = String::from_utf8_lossy(bytes);
    let character_count = text.chars().count();
    if character_count <= MAX_STDERR_CHARS {
        return text.trim().to_owned();
    }
    let tail: String = text
        .chars()
        .skip(character_count - MAX_STDERR_CHARS)
        .collect();
    tail.trim().to_owned()
}
