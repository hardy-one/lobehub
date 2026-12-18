use thiserror::Error;

/// Typed failures returned by every `lobe-collab` entry point.
///
/// The crate never panics on malformed wire input: truncated or corrupt updates,
/// state vectors, snapshots and document models all surface as one of these variants.
#[derive(Debug, Error, PartialEq, Eq)]
pub enum CollabError {
    /// A zero-length update was passed where a v1 Yjs update was required.
    #[error("empty update payload")]
    EmptyUpdate,

    /// A Yjs v1 update could not be decoded.
    #[error("failed to decode update: {0}")]
    DecodeUpdate(String),

    /// A decoded update could not be integrated into the document.
    #[error("failed to apply update: {0}")]
    ApplyUpdate(String),

    /// A state vector could not be decoded.
    #[error("failed to decode state vector: {0}")]
    DecodeStateVector(String),

    /// A compressed snapshot is malformed or internally inconsistent.
    #[error("invalid snapshot: {0}")]
    InvalidSnapshot(String),

    /// Block JSON could not be parsed or violates the canonical schema.
    #[error("invalid block json: {0}")]
    InvalidBlockJson(String),

    /// The document model violates a normalization/validation rule.
    #[error("invalid document model: {0}")]
    InvalidDocument(String),

    /// Markdown contains a construct outside the supported canonical subset.
    #[error("unsupported markdown: {0}")]
    UnsupportedMarkdown(String),

    /// Markdown input is structurally invalid.
    #[error("invalid markdown: {0}")]
    InvalidMarkdown(String),

    /// A document transaction could not be acquired.
    #[error("document transaction unavailable: {0}")]
    Transaction(String),

    /// A text edit index/range falls outside the current document or splits a UTF-16 surrogate pair.
    #[error("text range {start}..{end} is out of bounds or not on a UTF-16 boundary (document length {len})")]
    OutOfBounds { start: u32, end: u32, len: u32 },
}
