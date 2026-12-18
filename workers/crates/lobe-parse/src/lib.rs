//! Document parsing and structure-aware chunking for the native `lobe-worker`.
//!
//! Supported formats: PDF, DOCX, XLSX, PPTX, EPUB, HTML, Markdown and plain
//! text. The crate is a pure library (no network or filesystem I/O); callers
//! pass bytes or a `Read` stream. See `README.md` for baseline alignment notes
//! and known limitations.

mod chunker;
mod docx;
mod epub;
mod error;
mod html;
mod markdown;
mod pdf;
mod pptx;
mod sections;
mod splitter;
mod text;
mod types;
mod xlsx;
mod xml;
mod zip_util;

use std::io::Read;
use std::panic::{catch_unwind, AssertUnwindSafe};

pub use error::ParseError;
pub use types::{
    Block, Chunk, ChunkOptions, Document, Format, Location, ParseOptions, ParsedDocument,
    ZipLimits, DEFAULT_CHUNK_MAX_CHARS, DEFAULT_CHUNK_OVERLAP_CHARS, DEFAULT_MAX_BYTES,
};

use sections::blocks_from_segments;

/// Parse a document using default [`ParseOptions`].
pub fn parse(format: Format, bytes: &[u8]) -> Result<Document, ParseError> {
    parse_with_options(format, bytes, &ParseOptions::default())
}

/// Parse a document with explicit size and archive limits.
pub fn parse_with_options(
    format: Format,
    bytes: &[u8],
    options: &ParseOptions,
) -> Result<Document, ParseError> {
    if bytes.len() > options.max_bytes {
        return Err(ParseError::InputTooLarge {
            actual: bytes.len(),
            limit: options.max_bytes,
        });
    }
    if bytes.is_empty() {
        return Err(ParseError::EmptyDocument);
    }

    let blocks = match catch_unwind(AssertUnwindSafe(|| extract(format, bytes, options))) {
        Ok(result) => result?,
        Err(payload) => {
            return Err(ParseError::Corrupt {
                format,
                message: format!("parser panicked: {}", panic_message(payload.as_ref())),
            })
        }
    };

    if blocks.is_empty() || blocks.iter().all(|block| block.text.trim().is_empty()) {
        return Err(ParseError::EmptyDocument);
    }

    Ok(Document { format, blocks })
}

/// Read a document from a `Read` stream while enforcing `options.max_bytes`.
///
/// At most `max_bytes + 1` bytes are buffered; larger inputs fail with
/// [`ParseError::InputTooLarge`] instead of being read into memory.
pub fn parse_reader<R: Read>(
    format: Format,
    reader: R,
    options: &ParseOptions,
) -> Result<Document, ParseError> {
    let limit = options.max_bytes;
    let mut buffer = Vec::new();
    let mut limited = reader.take(limit.saturating_add(1) as u64);
    limited.read_to_end(&mut buffer)?;
    if buffer.len() > limit {
        return Err(ParseError::InputTooLarge {
            actual: buffer.len(),
            limit,
        });
    }
    parse_with_options(format, &buffer, options)
}

/// Resolve the format from a filename and parse the bytes.
pub fn parse_by_filename(filename: &str, bytes: &[u8]) -> Result<Document, ParseError> {
    parse_by_filename_with_options(filename, bytes, &ParseOptions::default())
}

/// Resolve the format from a filename and parse with explicit options.
pub fn parse_by_filename_with_options(
    filename: &str,
    bytes: &[u8],
    options: &ParseOptions,
) -> Result<Document, ParseError> {
    let format = Format::from_filename(filename)
        .ok_or_else(|| ParseError::UnsupportedFormat(filename.to_owned()))?;
    parse_with_options(format, bytes, options)
}

/// Split a parsed document into chunks using default [`ChunkOptions`].
pub fn chunk_document(
    document: &Document,
    options: &ChunkOptions,
) -> Result<Vec<Chunk>, ParseError> {
    chunker::chunk_document(document, options)
}

/// Parse and chunk a document in one call.
pub fn parse_and_chunk(
    format: Format,
    bytes: &[u8],
    chunk_options: &ChunkOptions,
) -> Result<ParsedDocument, ParseError> {
    parse_and_chunk_with_options(format, bytes, &ParseOptions::default(), chunk_options)
}

/// Parse and chunk a document with explicit parse and chunk options.
pub fn parse_and_chunk_with_options(
    format: Format,
    bytes: &[u8],
    parse_options: &ParseOptions,
    chunk_options: &ChunkOptions,
) -> Result<ParsedDocument, ParseError> {
    let document = parse_with_options(format, bytes, parse_options)?;
    let chunks = chunk_document(&document, chunk_options)?;
    Ok(ParsedDocument { document, chunks })
}

fn extract(format: Format, bytes: &[u8], options: &ParseOptions) -> Result<Vec<Block>, ParseError> {
    match format {
        Format::Pdf => pdf::extract(bytes),
        Format::Docx => docx::extract(bytes, options),
        Format::Xlsx => xlsx::extract(bytes, options),
        Format::Pptx => pptx::extract(bytes, options),
        Format::Epub => epub::extract(bytes, options),
        Format::Html => Ok(blocks_from_segments(html::extract(bytes), Location::None)),
        Format::Markdown => Ok(blocks_from_segments(
            markdown::extract(bytes),
            Location::None,
        )),
        Format::Text => extract_text(bytes),
    }
}

fn extract_text(bytes: &[u8]) -> Result<Vec<Block>, ParseError> {
    let text = text::decode_text(bytes);
    if text.trim().is_empty() {
        return Err(ParseError::EmptyDocument);
    }
    Ok(vec![Block {
        text,
        heading_path: Vec::new(),
        location: Location::None,
        start_line: Some(1),
    }])
}

fn panic_message(payload: &(dyn std::any::Any + Send)) -> String {
    if let Some(message) = payload.downcast_ref::<&str>() {
        (*message).to_owned()
    } else if let Some(message) = payload.downcast_ref::<String>() {
        message.clone()
    } else {
        "unknown panic".to_owned()
    }
}
