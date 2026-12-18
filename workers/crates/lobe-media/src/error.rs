use std::time::Duration;

use thiserror::Error;

/// Errors returned by the media library.
#[derive(Debug, Error)]
pub enum MediaError {
    /// Input bytes are not one of the supported image formats (PNG, JPEG, WebP, GIF).
    #[error("unsupported image format: {0}")]
    UnsupportedFormat(String),
    /// Image bytes could not be decoded or parsed.
    #[error("invalid image: {0}")]
    InvalidImage(String),
    /// Image could not be encoded into the requested format.
    #[error("image encoding failed: {0}")]
    ImageEncode(String),
    /// BlurHash parameters or the encoder rejected the image.
    #[error("blurhash failed: {0}")]
    BlurHash(String),
    /// Caller supplied an invalid argument.
    #[error("invalid input: {0}")]
    InvalidInput(String),
    /// Filesystem error while reading or writing temporary files.
    #[error("io error: {0}")]
    Io(#[from] std::io::Error),
    /// FFmpeg / FFprobe process could not be started.
    #[error("failed to start `{binary}`: {message}")]
    ProcessSpawn {
        /// Binary that failed to start.
        binary: String,
        /// OS error message.
        message: String,
    },
    /// FFmpeg / FFprobe process exited with a non-zero status.
    #[error("`{binary}` exited with status {code:?}: {stderr}")]
    ProcessFailed {
        /// Binary that exited unsuccessfully.
        binary: String,
        /// Exit code, if the process was not terminated by a signal.
        code: Option<i32>,
        /// Tail of the stderr output.
        stderr: String,
    },
    /// FFmpeg / FFprobe process I/O failed while waiting for it.
    #[error("process io failed: {0}")]
    ProcessIo(String),
    /// FFmpeg / FFprobe exceeded the configured timeout and was killed.
    #[error("process timed out after {0:?}")]
    Timeout(Duration),
    /// FFprobe could not report a usable media duration.
    #[error("ffprobe failed: {0}")]
    ProbeFailed(String),
    /// FFmpeg exited successfully without writing an output file.
    #[error("ffmpeg produced no output: {0}")]
    EmptyOutput(String),
    /// The concurrency semaphore was closed unexpectedly.
    #[error("ffmpeg concurrency semaphore is closed")]
    SemaphoreClosed,
}
