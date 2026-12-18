use crate::error::ParseError;
use crate::splitter::{
    apply_min_chars, locate_lines, split_text, DEFAULT_SEPARATORS, MARKDOWN_SEPARATORS,
};
use crate::text::char_len;
use crate::types::{Chunk, ChunkOptions, Document, Format};

/// Split a parsed document into structure-aware chunks.
///
/// Every block is chunked independently so its provenance (`location`,
/// `heading_path`) is preserved. The splitter itself follows the baseline
/// recursive separator algorithm; see `splitter.rs` for source references.
pub(crate) fn chunk_document(
    document: &Document,
    options: &ChunkOptions,
) -> Result<Vec<Chunk>, ParseError> {
    options.validate()?;

    let separators = if document.format == Format::Markdown {
        MARKDOWN_SEPARATORS
    } else {
        DEFAULT_SEPARATORS
    };

    let mut chunks: Vec<Chunk> = Vec::new();
    for block in &document.blocks {
        if block.text.trim().is_empty() {
            continue;
        }
        let raw = split_text(
            &block.text,
            separators,
            options.max_chars,
            options.overlap_chars,
        );
        let adjusted = apply_min_chars(raw, options.min_chars, options.overlap_chars);
        let spans = locate_lines(&block.text, &adjusted, block.start_line);
        for (chunk_text, span) in adjusted.into_iter().zip(spans) {
            if chunk_text.is_empty() {
                continue;
            }
            let char_count = char_len(&chunk_text);
            let byte_count = chunk_text.len();
            let (line_start, line_end) = match span {
                Some((start, end)) => (Some(start), Some(end)),
                None => (None, None),
            };
            chunks.push(Chunk {
                index: chunks.len(),
                text: chunk_text,
                char_count,
                byte_count,
                heading_path: block.heading_path.clone(),
                location: block.location.clone(),
                line_start,
                line_end,
            });
        }
    }

    Ok(chunks)
}
