//! Conversions between lobe-* crate types and generated proto messages, plus
//! gRPC status mapping that avoids leaking internal paths.

use lobe_media::ffmpeg::ContainerFormat;
use lobe_media::image::ImageFormat as MediaImageFormat;
use lobe_media::MediaError;
use lobe_parse::{Chunk, Document, Format, Location, ParseError};
use lobe_proto::internal::v1 as pb;
use lobe_token::{Accuracy, Encoding, TokenError};
use tonic::Status;

pub(crate) fn resolve_document_format(
    format: Option<i32>,
    filename: &str,
) -> Result<Format, Status> {
    if let Some(raw) = format {
        let proto_format = pb::DocumentFormat::try_from(raw)
            .map_err(|_| Status::invalid_argument("unknown document format"))?;
        if proto_format != pb::DocumentFormat::Unspecified {
            return Ok(match proto_format {
                pb::DocumentFormat::Pdf => Format::Pdf,
                pb::DocumentFormat::Docx => Format::Docx,
                pb::DocumentFormat::Xlsx => Format::Xlsx,
                pb::DocumentFormat::Pptx => Format::Pptx,
                pb::DocumentFormat::Epub => Format::Epub,
                pb::DocumentFormat::Html => Format::Html,
                pb::DocumentFormat::Markdown => Format::Markdown,
                pb::DocumentFormat::Text => Format::Text,
                pb::DocumentFormat::Unspecified => unreachable!("handled above"),
            });
        }
    }
    if !filename.is_empty() {
        if let Some(format) = Format::from_filename(filename) {
            return Ok(format);
        }
    }
    Err(Status::invalid_argument(
        "unsupported document format or filename extension",
    ))
}

pub(crate) fn document_format_to_proto(format: Format) -> i32 {
    let proto = match format {
        Format::Pdf => pb::DocumentFormat::Pdf,
        Format::Docx => pb::DocumentFormat::Docx,
        Format::Xlsx => pb::DocumentFormat::Xlsx,
        Format::Pptx => pb::DocumentFormat::Pptx,
        Format::Epub => pb::DocumentFormat::Epub,
        Format::Html => pb::DocumentFormat::Html,
        Format::Markdown => pb::DocumentFormat::Markdown,
        Format::Text => pb::DocumentFormat::Text,
    };
    proto as i32
}

fn location_to_proto(location: &Location) -> Option<pb::DocumentLocation> {
    let kind = match location {
        Location::PdfPage(page) => {
            pb::document_location::Kind::PdfPage(pb::PdfPageLocation { page: *page })
        }
        Location::XlsxSheet { name, row } => {
            pb::document_location::Kind::XlsxSheet(pb::XlsxSheetLocation {
                name: name.clone(),
                row: *row,
            })
        }
        Location::PptxSlide(slide) => {
            pb::document_location::Kind::PptxSlide(pb::PptxSlideLocation { slide: *slide })
        }
        Location::EpubChapter { index, title } => {
            pb::document_location::Kind::EpubChapter(pb::EpubChapterLocation {
                index: *index,
                title: title.clone(),
            })
        }
        Location::None => return None,
    };
    Some(pb::DocumentLocation { kind: Some(kind) })
}

pub(crate) fn document_to_proto(document: Document) -> pb::Document {
    let format = document_format_to_proto(document.format);
    let block_count = u32::try_from(document.blocks.len()).unwrap_or(u32::MAX);
    let char_count: u64 = document
        .blocks
        .iter()
        .map(|block| block.text.chars().count() as u64)
        .sum();
    let byte_count: u64 = document
        .blocks
        .iter()
        .map(|block| block.text.len() as u64)
        .sum();
    let blocks = document
        .blocks
        .into_iter()
        .map(|block| pb::DocumentBlock {
            text: block.text,
            heading_path: block.heading_path,
            location: location_to_proto(&block.location),
            start_line: block.start_line,
        })
        .collect();
    pb::Document {
        format,
        blocks,
        metadata: Some(pb::DocumentMetadata {
            format,
            block_count,
            char_count,
            byte_count,
        }),
    }
}

pub(crate) fn chunk_to_proto(chunk: Chunk) -> pb::DocumentChunk {
    pb::DocumentChunk {
        index: u32::try_from(chunk.index).unwrap_or(u32::MAX),
        text: chunk.text,
        char_count: chunk.char_count as u64,
        byte_count: chunk.byte_count as u64,
        heading_path: chunk.heading_path,
        location: location_to_proto(&chunk.location),
        line_start: chunk.line_start,
        line_end: chunk.line_end,
    }
}

pub(crate) fn token_encoding_to_proto(encoding: Encoding) -> i32 {
    let proto = match encoding {
        Encoding::O200kBase => pb::TokenEncoding::O200kBase,
        Encoding::Cl100kBase => pb::TokenEncoding::Cl100kBase,
    };
    proto as i32
}

pub(crate) fn token_accuracy_to_proto(accuracy: Accuracy) -> i32 {
    let proto = match accuracy {
        Accuracy::Exact => pb::TokenAccuracy::Exact,
        Accuracy::Estimated => pb::TokenAccuracy::Estimated,
    };
    proto as i32
}

pub(crate) fn image_format_to_proto(format: MediaImageFormat) -> i32 {
    let proto = match format {
        MediaImageFormat::Png => pb::ImageFormat::Png,
        MediaImageFormat::Jpeg => pb::ImageFormat::Jpeg,
        MediaImageFormat::WebP => pb::ImageFormat::Webp,
        MediaImageFormat::Gif => pb::ImageFormat::Gif,
    };
    proto as i32
}

pub(crate) fn proto_to_image_format(raw: i32) -> Result<MediaImageFormat, Status> {
    match pb::ImageFormat::try_from(raw) {
        Ok(pb::ImageFormat::Png) => Ok(MediaImageFormat::Png),
        Ok(pb::ImageFormat::Jpeg) => Ok(MediaImageFormat::Jpeg),
        Ok(pb::ImageFormat::Webp) => Ok(MediaImageFormat::WebP),
        Ok(pb::ImageFormat::Gif) => Ok(MediaImageFormat::Gif),
        Ok(pb::ImageFormat::Unspecified) => {
            Err(Status::invalid_argument("target_format is required"))
        }
        Err(_) => Err(Status::invalid_argument("unknown image format")),
    }
}

pub(crate) fn proto_to_container_format(raw: i32) -> Result<ContainerFormat, Status> {
    match pb::ContainerFormat::try_from(raw) {
        Ok(pb::ContainerFormat::Webm) => Ok(ContainerFormat::WebM),
        Ok(pb::ContainerFormat::Mp4) => Ok(ContainerFormat::Mp4),
        Ok(pb::ContainerFormat::Mp3) => Ok(ContainerFormat::Mp3),
        Ok(pb::ContainerFormat::Wav) => Ok(ContainerFormat::Wav),
        Ok(pb::ContainerFormat::Unspecified) => {
            Err(Status::invalid_argument("container is required"))
        }
        Err(_) => Err(Status::invalid_argument("unknown container format")),
    }
}

pub(crate) fn map_parse_error(error: ParseError) -> Status {
    match error {
        ParseError::UnsupportedFormat(_) => Status::invalid_argument("unsupported document format"),
        ParseError::EmptyDocument => Status::invalid_argument("document is empty"),
        ParseError::InputTooLarge { .. } => {
            Status::resource_exhausted("document exceeds the configured input size limit")
        }
        ParseError::Encrypted(_) => {
            Status::invalid_argument("encrypted documents are not supported")
        }
        ParseError::Corrupt { format, .. } => {
            Status::invalid_argument(format!("corrupt {format} document"))
        }
        ParseError::ArchiveLimit { kind, .. } => {
            Status::resource_exhausted(format!("archive {kind} limit exceeded"))
        }
        ParseError::InvalidChunkOptions(message) => {
            Status::invalid_argument(format!("invalid chunk options: {message}"))
        }
        ParseError::Io(_) => Status::internal("document I/O failed"),
    }
}

pub(crate) fn map_token_error(error: TokenError) -> Status {
    match error {
        TokenError::UnknownModel(_) => {
            Status::invalid_argument("unknown model: no encoding or calibration rule is mapped")
        }
        TokenError::UnsupportedTokenizer { .. } => {
            Status::invalid_argument("model maps to an unsupported tokenizer")
        }
        TokenError::UnknownEncoding(_) => Status::invalid_argument("unknown token encoding"),
        TokenError::EncodingLoad { .. } => Status::internal("token encoding could not be loaded"),
    }
}

pub(crate) fn map_media_error(error: MediaError) -> Status {
    match error {
        MediaError::UnsupportedFormat(_) => Status::invalid_argument("unsupported image format"),
        MediaError::InvalidImage(_) => Status::invalid_argument("invalid image data"),
        MediaError::ImageEncode(_) => Status::internal("image encoding failed"),
        MediaError::BlurHash(_) => Status::invalid_argument("invalid blurhash parameters or image"),
        MediaError::InvalidInput(message) => Status::invalid_argument(message),
        MediaError::Io(_) => Status::internal("media I/O failed"),
        MediaError::ProcessSpawn { .. } => Status::internal(
            "failed to start media process; verify ffmpeg and ffprobe are installed and executable",
        ),
        MediaError::ProcessFailed { code, .. } => {
            let code = code.map_or_else(|| "signal".to_owned(), |code| code.to_string());
            Status::invalid_argument(format!("media process failed (exit code {code})"))
        }
        MediaError::ProcessIo(_) => Status::internal("media process I/O failed"),
        MediaError::Timeout(_) => Status::deadline_exceeded("media operation timed out"),
        MediaError::ProbeFailed(_) => {
            Status::invalid_argument("media could not be probed as valid audio/video")
        }
        MediaError::EmptyOutput(_) => Status::internal("media process produced no output"),
        MediaError::SemaphoreClosed => Status::internal("media concurrency limiter closed"),
    }
}
