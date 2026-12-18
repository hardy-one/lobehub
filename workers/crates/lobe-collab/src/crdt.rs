use std::panic::{catch_unwind, AssertUnwindSafe};

use yrs::updates::decoder::Decode;
use yrs::{
    ClientID, Doc, GetString, OffsetKind, Options, ReadTxn, StateVector, Text, Transact, Update,
};

use crate::error::CollabError;
use crate::markdown::{parse_markdown, serialize_markdown};
use crate::model::BlockDoc;
use crate::snapshot::{decode_snapshot, encode_snapshot, encode_state_vector_v1};

/// Root shared type (`Y.Text`) whose string content is the canonical Markdown document body.
pub const CONTENT_ROOT: &str = "markdown";

/// Result of applying one binary update.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ApplyOutcome {
    /// Whether the update introduced new operations into this document.
    pub changed: bool,
    /// Whether the decoded update was the canonical empty update (`[0, 0]`).
    pub was_empty: bool,
}

/// A collaborative document backed by a `yrs` CRDT.
///
/// The document stores its single canonical Markdown string in the `Y.Text` root named
/// [`CONTENT_ROOT`]. Text offsets are measured in UTF-16 code units, matching Yjs.
#[derive(Debug)]
pub struct CollabDoc {
    doc: Doc,
}

impl Default for CollabDoc {
    fn default() -> Self {
        Self::new()
    }
}

impl CollabDoc {
    /// Creates an empty document with a random Yjs client id.
    pub fn new() -> Self {
        Self::with_options(None)
    }

    /// Creates an empty document with a fixed Yjs client id (useful for deterministic tests).
    pub fn with_client_id(client_id: u64) -> Self {
        Self::with_options(Some(client_id))
    }

    fn with_options(client_id: Option<u64>) -> Self {
        let mut options = match client_id {
            Some(client_id) => Options::with_client_id(ClientID::new(client_id)),
            None => Options::default(),
        };
        options.offset_kind = OffsetKind::Utf16;
        Self {
            doc: Doc::with_options(options),
        }
    }

    /// Returns the document's Yjs client id.
    pub fn client_id(&self) -> u64 {
        self.doc.client_id().get()
    }

    /// Builds a document from a sequence of v1 updates applied in order.
    pub fn from_updates<B, I>(updates: I) -> Result<Self, CollabError>
    where
        I: IntoIterator<Item = B>,
        B: AsRef<[u8]>,
    {
        let doc = Self::new();
        for update in updates {
            doc.apply_update(update.as_ref())?;
        }
        Ok(doc)
    }

    /// Builds a document from a single v1 update.
    pub fn from_update(update: &[u8]) -> Result<Self, CollabError> {
        Self::from_updates([update])
    }

    /// Decodes and applies a client-generated Yjs v1 update.
    ///
    /// Applying the same update again is idempotent and returns `changed = false`.
    pub fn apply_update(&self, update: &[u8]) -> Result<ApplyOutcome, CollabError> {
        let parsed = decode_update(update)?;
        let was_empty = parsed.is_empty();
        let mut txn = self
            .doc
            .try_transact_mut()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        let apply_result = catch_unwind(AssertUnwindSafe(|| txn.apply_update(parsed)))
            .map_err(|_| CollabError::ApplyUpdate("update application panicked".to_string()))?;
        apply_result.map_err(|err| CollabError::ApplyUpdate(err.to_string()))?;
        let changed = txn.has_changes();
        Ok(ApplyOutcome { changed, was_empty })
    }

    /// Returns this document's state vector as canonical v1 bytes (entries sorted by client).
    pub fn state_vector(&self) -> Result<Vec<u8>, CollabError> {
        let txn = self
            .doc
            .try_transact()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        Ok(encode_state_vector_v1(&txn.state_vector()))
    }

    /// Returns the full document state as a single v1 update.
    pub fn state_update_v1(&self) -> Result<Vec<u8>, CollabError> {
        let txn = self
            .doc
            .try_transact()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        Ok(txn.encode_state_as_update_v1(&StateVector::default()))
    }

    /// Computes the v1 update containing everything the peer at `remote_state_vector` has not seen.
    ///
    /// Two-step sync: send [`CollabDoc::state_vector`] to the peer, then send the bytes returned
    /// here; the peer applies them with [`CollabDoc::apply_update`].
    pub fn diff_update_v1(&self, remote_state_vector: &[u8]) -> Result<Vec<u8>, CollabError> {
        let sv = decode_state_vector(remote_state_vector)?;
        let txn = self
            .doc
            .try_transact()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        Ok(txn.encode_diff_v1(&sv))
    }

    /// Compresses the current CRDT state and canonical content into a deterministic snapshot.
    pub fn snapshot(&self) -> Result<Vec<u8>, CollabError> {
        let block_doc = self.to_block_doc()?;
        let txn = self
            .doc
            .try_transact()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        let state_vector = txn.state_vector();
        let update = txn.encode_state_as_update_v1(&StateVector::default());
        drop(txn);
        encode_snapshot(&block_doc, &state_vector, &update)
    }

    /// Restores a document from a snapshot produced by [`CollabDoc::snapshot`] or
    /// [`compress_updates`].
    pub fn from_snapshot(bytes: &[u8]) -> Result<Self, CollabError> {
        let parts = decode_snapshot(bytes)?;
        let update = decode_update(&parts.update)
            .map_err(|err| CollabError::InvalidSnapshot(format!("state update: {err}")))?;
        let doc = Self::new();
        {
            let mut txn = doc
                .doc
                .try_transact_mut()
                .map_err(|err| CollabError::Transaction(err.to_string()))?;
            txn.apply_update(update)
                .map_err(|err| CollabError::InvalidSnapshot(format!("state update: {err}")))?;
            let actual_sv = encode_state_vector_v1(&txn.state_vector());
            let expected_sv = encode_state_vector_v1(&parts.state_vector);
            if actual_sv != expected_sv {
                return Err(CollabError::InvalidSnapshot(
                    "state vector does not match the embedded update".to_string(),
                ));
            }
        }
        let projected = doc
            .to_block_doc()
            .map_err(|err| CollabError::InvalidSnapshot(format!("projection: {err}")))?;
        if projected != parts.block_doc {
            return Err(CollabError::InvalidSnapshot(
                "block json does not match the embedded update".to_string(),
            ));
        }
        Ok(doc)
    }

    /// Materializes canonical Block JSON into a new Y.Doc as canonical Markdown text.
    pub fn from_block_doc(doc: &BlockDoc) -> Result<Self, CollabError> {
        let markdown = serialize_markdown(doc)?;
        let collab = Self::new();
        collab.replace_content(&markdown)?;
        Ok(collab)
    }

    /// Materializes canonical Block JSON into a new Y.Doc with a fixed client id.
    pub fn from_block_doc_with_client_id(
        client_id: u64,
        doc: &BlockDoc,
    ) -> Result<Self, CollabError> {
        let markdown = serialize_markdown(doc)?;
        let collab = Self::with_client_id(client_id);
        collab.replace_content(&markdown)?;
        Ok(collab)
    }

    /// Parses Markdown and materializes its canonical form into a new Y.Doc.
    pub fn from_markdown(markdown: &str) -> Result<Self, CollabError> {
        let doc = parse_markdown(markdown)?;
        Self::from_block_doc(&doc)
    }

    /// Parses Markdown and materializes its canonical form into a new Y.Doc with a fixed client id.
    pub fn from_markdown_with_client_id(
        client_id: u64,
        markdown: &str,
    ) -> Result<Self, CollabError> {
        let doc = parse_markdown(markdown)?;
        Self::from_block_doc_with_client_id(client_id, &doc)
    }

    /// Returns the raw `Y.Text` string currently stored in the document.
    pub fn raw_markdown(&self) -> Result<String, CollabError> {
        let root = self.doc.get_or_insert_text(CONTENT_ROOT);
        let txn = self
            .doc
            .try_transact()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        Ok(root.get_string(&txn))
    }

    /// Projects the current Y.Doc content to canonical Block JSON.
    pub fn to_block_doc(&self) -> Result<BlockDoc, CollabError> {
        let markdown = self.raw_markdown()?;
        parse_markdown(&markdown)
    }

    /// Projects the current Y.Doc content to stable Canonical Markdown.
    pub fn to_markdown(&self) -> Result<String, CollabError> {
        let doc = self.to_block_doc()?;
        serialize_markdown(&doc)
    }

    /// Inserts `text` at a UTF-16 offset in the shared `Y.Text`.
    pub fn insert_text(&self, index: u32, text: &str) -> Result<(), CollabError> {
        let root = self.doc.get_or_insert_text(CONTENT_ROOT);
        let mut txn = self
            .doc
            .try_transact_mut()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        let current = root.get_string(&txn);
        let len = utf16_len(&current);
        validate_offset(&current, index, len)?;
        root.insert(&mut txn, index, text);
        Ok(())
    }

    /// Deletes `len` UTF-16 code units starting at `index` from the shared `Y.Text`.
    pub fn delete_text(&self, index: u32, len: u32) -> Result<(), CollabError> {
        let root = self.doc.get_or_insert_text(CONTENT_ROOT);
        let mut txn = self
            .doc
            .try_transact_mut()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        let current = root.get_string(&txn);
        let total = utf16_len(&current);
        let end = index.checked_add(len);
        match end {
            Some(end) if end <= total => {
                validate_offset(&current, index, total)?;
                validate_offset(&current, end, total)?;
                if len > 0 {
                    root.remove_range(&mut txn, index, len);
                }
                Ok(())
            }
            _ => Err(CollabError::OutOfBounds {
                start: index,
                end: end.unwrap_or(u32::MAX),
                len: total,
            }),
        }
    }

    fn replace_content(&self, text: &str) -> Result<(), CollabError> {
        let root = self.doc.get_or_insert_text(CONTENT_ROOT);
        let mut txn = self
            .doc
            .try_transact_mut()
            .map_err(|err| CollabError::Transaction(err.to_string()))?;
        let len = root.len(&txn);
        if len > 0 {
            root.remove_range(&mut txn, 0, len);
        }
        if !text.is_empty() {
            root.insert(&mut txn, 0, text);
        }
        Ok(())
    }
}

/// Compresses multiple v1 updates into one deterministic snapshot.
///
/// The returned bytes are replayable with [`CollabDoc::from_snapshot`] and equivalent to
/// applying every input update to a fresh document.
pub fn compress_updates<B, I>(updates: I) -> Result<Vec<u8>, CollabError>
where
    I: IntoIterator<Item = B>,
    B: AsRef<[u8]>,
{
    let doc = CollabDoc::new();
    for update in updates {
        doc.apply_update(update.as_ref())?;
    }
    doc.snapshot()
}

fn decode_update(update: &[u8]) -> Result<Update, CollabError> {
    if update.is_empty() {
        return Err(CollabError::EmptyUpdate);
    }
    let decoded = catch_unwind(AssertUnwindSafe(|| Update::decode_v1(update)))
        .map_err(|_| CollabError::DecodeUpdate("update decoder panicked".to_string()))?;
    decoded.map_err(|err| CollabError::DecodeUpdate(err.to_string()))
}

fn decode_state_vector(bytes: &[u8]) -> Result<StateVector, CollabError> {
    if bytes.is_empty() {
        return Err(CollabError::DecodeStateVector(
            "empty state vector payload".to_string(),
        ));
    }
    let decoded = catch_unwind(AssertUnwindSafe(|| StateVector::decode_v1(bytes)))
        .map_err(|_| CollabError::DecodeStateVector("state vector decoder panicked".to_string()))?;
    decoded.map_err(|err| CollabError::DecodeStateVector(err.to_string()))
}

fn utf16_len(text: &str) -> u32 {
    let len: usize = text.chars().map(char::len_utf16).sum();
    u32::try_from(len).unwrap_or(u32::MAX)
}

fn is_utf16_boundary(text: &str, offset: u32) -> bool {
    let mut acc: u32 = 0;
    if offset == 0 {
        return true;
    }
    for ch in text.chars() {
        acc = acc.saturating_add(ch.len_utf16() as u32);
        if acc == offset {
            return true;
        }
        if acc > offset {
            return false;
        }
    }
    false
}

fn validate_offset(text: &str, offset: u32, len: u32) -> Result<(), CollabError> {
    if offset > len || !is_utf16_boundary(text, offset) {
        return Err(CollabError::OutOfBounds {
            start: offset,
            end: offset,
            len,
        });
    }
    Ok(())
}
