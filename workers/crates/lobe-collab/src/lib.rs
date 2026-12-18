//! `lobe-collab` — editor-independent collaborative document engine.
//!
//! Built on the `yrs` Yjs CRDT implementation, this crate provides:
//!
//! - Yjs v1 update exchange (state vectors, diffs, full-state updates) and deterministic
//!   snapshot compression;
//! - an editor-independent Canonical Block JSON document model;
//! - canonical Markdown parsing/serialization and bidirectional projection with the Y.Doc.
//!
//! It performs no I/O, database or network access. See the crate `README.md` for the full
//! Block JSON / Markdown specification and supported/unsupported construct list.

mod crdt;
mod error;
mod markdown;
mod model;
mod snapshot;

pub use crdt::{compress_updates, ApplyOutcome, CollabDoc, CONTENT_ROOT};
pub use error::CollabError;
pub use markdown::{parse_markdown, serialize_markdown};
pub use model::{Block, BlockDoc, Inline, ListItem, BLOCK_JSON_VERSION};
pub use snapshot::{SNAPSHOT_MAGIC, SNAPSHOT_VERSION};

impl BlockDoc {
    /// Parses Markdown into the canonical model.
    pub fn from_markdown(markdown: &str) -> Result<Self, CollabError> {
        parse_markdown(markdown)
    }

    /// Serializes this document as stable Canonical Markdown.
    pub fn to_markdown(&self) -> Result<String, CollabError> {
        serialize_markdown(self)
    }
}
