use std::collections::BTreeMap;

use lopdf::{Document as PdfDocument, Encoding, Object};

use crate::error::ParseError;
use crate::types::{Block, Format, Location};

/// Extract text page by page from a PDF using `lopdf`.
///
/// Text is positioned using the PDF text matrix (`Td`/`TD`/`Tm`/`T*`), so a
/// change of Y coordinate becomes a newline, mirroring the baseline PDF loader
/// (`packages/file-loaders/src/loaders/pdf/index.ts`). Encrypted PDFs are
/// rejected with [`ParseError::Encrypted`]; malformed or truncated PDFs return
/// [`ParseError::Corrupt`].
pub(crate) fn extract(bytes: &[u8]) -> Result<Vec<Block>, ParseError> {
    let document = lopdf::Document::load_mem(bytes).map_err(|err| map_pdf_error(err, "open"))?;

    if document.is_encrypted() {
        return Err(ParseError::Encrypted(
            "encrypted PDF documents are not supported".to_owned(),
        ));
    }

    let pages = document.get_pages();
    if pages.is_empty() {
        return Ok(Vec::new());
    }

    let mut blocks = Vec::new();
    for (page_number, page_id) in pages {
        let text = extract_page_text(&document, page_id)
            .map_err(|err| map_pdf_error(err, "extract text"))?;
        let cleaned = text.replace('\0', "");
        let cleaned = cleaned.trim();
        if !cleaned.is_empty() {
            blocks.push(Block {
                text: cleaned.to_owned(),
                heading_path: Vec::new(),
                location: Location::PdfPage(page_number),
                start_line: None,
            });
        }
    }
    Ok(blocks)
}

fn extract_page_text(document: &PdfDocument, page_id: (u32, u16)) -> Result<String, lopdf::Error> {
    let fonts = document.get_page_fonts(page_id)?;
    let mut encodings: BTreeMap<Vec<u8>, Encoding> = BTreeMap::new();
    for (name, font) in fonts {
        if let Ok(encoding) = font.get_font_encoding(document) {
            encodings.insert(name, encoding);
        }
    }

    let content = document.get_and_decode_page_content(page_id)?;
    let mut output = String::new();
    let mut current_font: Option<Vec<u8>> = None;
    let mut line_y = 0.0_f32;
    let mut leading = 0.0_f32;
    let mut last_y: Option<f32> = None;
    let mut pending_space = false;

    for operation in &content.operations {
        match operation.operator.as_str() {
            "BT" => {
                line_y = 0.0;
            }
            "Tf" => {
                current_font = operation
                    .operands
                    .first()
                    .and_then(|operand| operand.as_name().ok().map(<[u8]>::to_vec));
            }
            "Td" | "TD" => {
                let tx = operand_f32(&operation.operands, 0);
                let ty = operand_f32(&operation.operands, 1);
                line_y += ty;
                if operation.operator.as_str() == "TD" {
                    leading = -ty;
                }
                pending_space = ty.abs() < 0.01 && tx > 2.0;
            }
            "Tm" => {
                line_y = operand_f32(&operation.operands, 5);
                pending_space = false;
            }
            "T*" => {
                line_y -= leading;
                pending_space = false;
            }
            "Tj" | "TJ" => {
                let encoding = current_font.as_ref().and_then(|name| encodings.get(name));
                begin_text_run(&mut output, line_y, &mut last_y, &mut pending_space);
                append_operands(&mut output, &operation.operands, encoding);
            }
            "'" | "\"" => {
                line_y -= leading;
                let encoding = current_font.as_ref().and_then(|name| encodings.get(name));
                begin_text_run(&mut output, line_y, &mut last_y, &mut pending_space);
                let index = if operation.operator.as_str() == "'" {
                    0
                } else {
                    2
                };
                if let Some(operand) = operation.operands.get(index) {
                    append_operands(&mut output, std::slice::from_ref(operand), encoding);
                }
            }
            _ => {}
        }
    }

    Ok(output)
}

fn begin_text_run(output: &mut String, y: f32, last_y: &mut Option<f32>, pending_space: &mut bool) {
    if let Some(previous) = *last_y {
        if (y - previous).abs() > 0.5 {
            if !output.is_empty() && !output.ends_with('\n') {
                output.push('\n');
            }
        } else if *pending_space && !output.ends_with([' ', '\n']) {
            output.push(' ');
        }
    }
    *pending_space = false;
    *last_y = Some(y);
}

fn append_operands(output: &mut String, operands: &[Object], encoding: Option<&Encoding>) {
    for operand in operands {
        match operand {
            Object::String(bytes, _) => {
                output.push_str(&decode_text(encoding, bytes));
            }
            Object::Array(items) => {
                for item in items {
                    match item {
                        Object::String(bytes, _) => {
                            output.push_str(&decode_text(encoding, bytes));
                        }
                        Object::Integer(value) if *value <= -100 => output.push(' '),
                        Object::Real(value) if *value <= -100.0 => output.push(' '),
                        _ => {}
                    }
                }
            }
            _ => {}
        }
    }
}

fn decode_text(encoding: Option<&Encoding>, bytes: &[u8]) -> String {
    match encoding {
        Some(encoding) => PdfDocument::decode_text(encoding, bytes)
            .unwrap_or_else(|_| String::from_utf8_lossy(bytes).into_owned()),
        None => String::from_utf8_lossy(bytes).into_owned(),
    }
}

fn operand_f32(operands: &[Object], index: usize) -> f32 {
    operands
        .get(index)
        .and_then(|operand| operand.as_float().ok())
        .unwrap_or(0.0)
}

fn map_pdf_error(err: lopdf::Error, stage: &str) -> ParseError {
    match err {
        lopdf::Error::Decryption(_) => {
            ParseError::Encrypted("encrypted PDF documents are not supported".to_owned())
        }
        other => ParseError::Corrupt {
            format: Format::Pdf,
            message: format!("failed to {stage}: {other}"),
        },
    }
}
