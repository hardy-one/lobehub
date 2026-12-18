use std::fmt;

use crate::error::ParseError;

/// Maximum input size accepted by [`ParseOptions::default`].
///
/// Matches the baseline server's in-memory parse cap (`MAX_FILE_PARSE_SIZE`, 64 MiB),
/// see `packages/const/src/file.ts:26`.
pub const DEFAULT_MAX_BYTES: usize = 64 * 1024 * 1024;

/// Maximum chunk length in Unicode scalar values.
///
/// Matches the baseline chunking loader config (`chunkSize: 800`),
/// see `src/libs/document-loaders/loaders/config.ts:1-4`.
pub const DEFAULT_CHUNK_MAX_CHARS: usize = 800;

/// Default overlap between adjacent chunks, in Unicode scalar values.
///
/// Matches the baseline chunking loader config (`chunkOverlap: 400`),
/// see `src/libs/document-loaders/loaders/config.ts:1-4`.
pub const DEFAULT_CHUNK_OVERLAP_CHARS: usize = 400;

/// Supported document formats.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Format {
    Pdf,
    Docx,
    Xlsx,
    Pptx,
    Epub,
    Html,
    Markdown,
    Text,
}

impl Format {
    /// Resolve a supported format from a filename extension (case-insensitive).
    pub fn from_extension(extension: &str) -> Option<Self> {
        match extension
            .trim_start_matches('.')
            .to_ascii_lowercase()
            .as_str()
        {
            "pdf" => Some(Self::Pdf),
            "docx" => Some(Self::Docx),
            "xlsx" => Some(Self::Xlsx),
            "pptx" => Some(Self::Pptx),
            "epub" => Some(Self::Epub),
            "html" | "htm" | "xhtml" => Some(Self::Html),
            "md" | "mdx" | "markdown" => Some(Self::Markdown),
            "txt" | "text" => Some(Self::Text),
            _ => None,
        }
    }

    /// Resolve a supported format from a file path or bare filename.
    pub fn from_filename(filename: &str) -> Option<Self> {
        let name = filename.rsplit(['/', '\\']).next().unwrap_or(filename);
        let extension = name.rsplit_once('.')?.1;
        Self::from_extension(extension)
    }

    /// Lowercase ASCII name used in errors.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Pdf => "pdf",
            Self::Docx => "docx",
            Self::Xlsx => "xlsx",
            Self::Pptx => "pptx",
            Self::Epub => "epub",
            Self::Html => "html",
            Self::Markdown => "markdown",
            Self::Text => "text",
        }
    }
}

impl fmt::Display for Format {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Structural limits for zip-based formats (DOCX, XLSX, PPTX, EPUB).
///
/// Defaults follow the baseline xlsx preflight budget
/// (`packages/file-loaders/src/loaders/excel/zipBudget.ts:23-28`):
/// 5000 entries, 512 MiB total inflated bytes, 256 MiB per entry.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ZipLimits {
    pub max_entries: usize,
    pub max_entry_bytes: u64,
    pub max_total_bytes: u64,
}

impl Default for ZipLimits {
    fn default() -> Self {
        Self {
            max_entries: 5000,
            max_entry_bytes: 256 * 1024 * 1024,
            max_total_bytes: 512 * 1024 * 1024,
        }
    }
}

/// Options for parsing a document.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ParseOptions {
    /// Maximum input bytes accepted from a byte slice or `Read` stream.
    pub max_bytes: usize,
    /// Structural limits applied to zip-based formats.
    pub zip_limits: ZipLimits,
}

impl Default for ParseOptions {
    fn default() -> Self {
        Self {
            max_bytes: DEFAULT_MAX_BYTES,
            zip_limits: ZipLimits::default(),
        }
    }
}

/// Options for structure-aware chunking.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ChunkOptions {
    /// Maximum chunk length in Unicode scalar values.
    pub max_chars: usize,
    /// Overlap between adjacent chunks in Unicode scalar values.
    pub overlap_chars: usize,
    /// Desired minimum chunk length. Adjacent small chunks are merged when the
    /// merged chunk still fits in `max_chars`; content is never dropped.
    pub min_chars: usize,
}

impl Default for ChunkOptions {
    fn default() -> Self {
        Self {
            max_chars: DEFAULT_CHUNK_MAX_CHARS,
            overlap_chars: DEFAULT_CHUNK_OVERLAP_CHARS,
            min_chars: 0,
        }
    }
}

impl ChunkOptions {
    pub(crate) fn validate(&self) -> Result<(), ParseError> {
        if self.max_chars == 0 {
            return Err(ParseError::InvalidChunkOptions(
                "max_chars must be greater than 0".to_owned(),
            ));
        }
        if self.overlap_chars >= self.max_chars {
            return Err(ParseError::InvalidChunkOptions(format!(
                "overlap_chars ({}) must be less than max_chars ({})",
                self.overlap_chars, self.max_chars
            )));
        }
        if self.min_chars > self.max_chars {
            return Err(ParseError::InvalidChunkOptions(format!(
                "min_chars ({}) must not exceed max_chars ({})",
                self.min_chars, self.max_chars
            )));
        }
        Ok(())
    }
}

/// Source location of an extracted block or chunk.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Location {
    PdfPage(u32),
    XlsxSheet { name: String, row: Option<u32> },
    PptxSlide(u32),
    EpubChapter { index: u32, title: Option<String> },
    None,
}

/// A logical, structure-aware unit of extracted document text.
///
/// Each block is split independently by the chunker so that its provenance
/// (`location`, `heading_path`) stays attached to every resulting chunk.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Block {
    pub text: String,
    pub heading_path: Vec<String>,
    pub location: Location,
    /// 1-based line number in the source text when the extractor can provide it.
    pub start_line: Option<u32>,
}

/// Extracted document model: format plus ordered blocks.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Document {
    pub format: Format,
    pub blocks: Vec<Block>,
}

/// A chunk produced from a document block.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Chunk {
    /// 0-based sequence index across the whole document.
    pub index: usize,
    pub text: String,
    /// Unicode scalar value count of `text`.
    pub char_count: usize,
    /// UTF-8 byte length of `text`.
    pub byte_count: usize,
    pub heading_path: Vec<String>,
    pub location: Location,
    /// 1-based line span inside the owning block when line tracking is available.
    pub line_start: Option<u32>,
    pub line_end: Option<u32>,
}

/// Result of parsing and chunking a document in one call.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ParsedDocument {
    pub document: Document,
    pub chunks: Vec<Chunk>,
}
