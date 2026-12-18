use thiserror::Error;

use crate::types::Format;

/// Errors returned while reading, extracting, or chunking a document.
#[derive(Debug, Error)]
pub enum ParseError {
    /// The requested format is not one of the formats handled by this crate.
    #[error("unsupported file format: {0}")]
    UnsupportedFormat(String),

    /// The input is empty, or the parsed document contains no extractable text.
    #[error("document is empty")]
    EmptyDocument,

    /// The input stream exceeded the configured `max_bytes` limit.
    #[error("input exceeds max_bytes limit: {actual} > {limit} bytes")]
    InputTooLarge { actual: usize, limit: usize },

    /// Encrypted documents and encrypted zip entries are rejected explicitly.
    #[error("encrypted document is not supported: {0}")]
    Encrypted(String),

    /// The bytes are malformed for the selected format.
    #[error("corrupt {format} document: {message}")]
    Corrupt { format: Format, message: String },

    /// A zip archive exceeded a structural budget (entries, entry size, total size).
    #[error("archive {kind} limit exceeded: {actual} > {limit}")]
    ArchiveLimit {
        kind: &'static str,
        limit: u64,
        actual: u64,
    },

    /// Chunking options are not usable (for example overlap >= max_chars).
    #[error("invalid chunk options: {0}")]
    InvalidChunkOptions(String),

    /// Reading from the supplied `Read` failed.
    #[error("I/O error: {0}")]
    Io(#[from] std::io::Error),
}
