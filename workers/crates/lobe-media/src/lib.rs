//! Image and FFmpeg media processing for the native LobeHub worker.
//!
//! - [`image`]: decode PNG/JPEG/WebP/GIF, probe dimensions and format,
//!   aspect-preserving resize and thumbnail, format conversion, and BlurHash
//!   placeholders. Replaces the Node `sharp` and `plaiceholder` paths.
//! - [`ffmpeg`]: FFmpeg/FFprobe CLI wrapper for frame extraction (by timestamp
//!   or count) and transcoding, guarded by a configurable timeout and
//!   concurrency semaphore; temporary files live in [`tempfile`] directories
//!   that are removed when an operation ends.
//!
//! Reference baseline: `apps/server/src/services/aiAgent/ingestAttachment.ts:14-89`
//! (`sharp` image compression, max edge 1920 px), `src/components/mdx/Image.tsx:4`
//! (`plaiceholder`), and `apps/server/src/services/generation/ffmpegPath.ts:6`
//! (`FFMPEG_PATH || 'ffmpeg'`).

pub mod error;
pub mod ffmpeg;
pub mod image;

pub use error::MediaError;
