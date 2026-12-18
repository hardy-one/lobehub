use quick_xml::events::{BytesStart, Event};
use quick_xml::Reader;

use crate::error::ParseError;
use crate::sections::{blocks_from_segments, Segment};
use crate::types::{Block, Format, Location, ParseOptions};
use crate::xml;
use crate::zip_util::ZipBudget;

/// Extract paragraphs and tables from `word/document.xml`.
pub(crate) fn extract(bytes: &[u8], options: &ParseOptions) -> Result<Vec<Block>, ParseError> {
    let mut zip = ZipBudget::open(bytes, Format::Docx, &options.zip_limits)?;
    let part_name = if zip.has("word/document.xml") {
        "word/document.xml".to_owned()
    } else {
        zip.names()
            .into_iter()
            .find(|name| name.ends_with("/document.xml") || name == "document.xml")
            .ok_or_else(|| ParseError::Corrupt {
                format: Format::Docx,
                message: "missing word/document.xml".to_owned(),
            })?
    };
    let xml_bytes = zip.read_required(&part_name)?;
    let xml_text = String::from_utf8_lossy(&xml_bytes);
    let segments = parse_document_xml(&xml_text).map_err(|message| ParseError::Corrupt {
        format: Format::Docx,
        message,
    })?;
    Ok(blocks_from_segments(segments, Location::None))
}

fn parse_document_xml(xml_text: &str) -> Result<Vec<Segment>, String> {
    let mut reader = Reader::from_str(xml_text);
    reader.config_mut().trim_text(false);

    let mut segments: Vec<Segment> = Vec::new();
    let mut in_paragraph = false;
    let mut in_text = false;
    let mut paragraph_text = String::new();
    let mut paragraph_style: Option<String> = None;
    let mut in_cell = false;
    let mut cell_text = String::new();
    let mut current_row: Vec<String> = Vec::new();
    let mut table_rows: Vec<String> = Vec::new();
    let mut table_depth = 0usize;

    loop {
        match reader.read_event() {
            Ok(Event::Start(event)) => {
                let name = xml::local_name(event.name().as_ref()).to_vec();
                match name.as_slice() {
                    b"tbl" => table_depth += 1,
                    b"tr" if table_depth > 0 => current_row.clear(),
                    b"tc" if table_depth > 0 => {
                        in_cell = true;
                        cell_text.clear();
                    }
                    b"p" => {
                        in_paragraph = true;
                        paragraph_text.clear();
                        paragraph_style = None;
                    }
                    b"pStyle" => {
                        paragraph_style = attr_val(&event, b"val").map_err(|e| e.to_string())?;
                    }
                    b"t" => in_text = true,
                    b"tab" => {
                        if in_paragraph {
                            paragraph_text.push('\t');
                        }
                    }
                    b"br" | b"cr" if in_paragraph => {
                        paragraph_text.push('\n');
                    }
                    _ => {}
                }
            }
            Ok(Event::Empty(event)) => {
                let name = xml::local_name(event.name().as_ref()).to_vec();
                match name.as_slice() {
                    b"pStyle" => {
                        paragraph_style = attr_val(&event, b"val").map_err(|e| e.to_string())?;
                    }
                    b"tab" => {
                        if in_paragraph {
                            paragraph_text.push('\t');
                        }
                    }
                    b"br" | b"cr" => {
                        if in_paragraph {
                            paragraph_text.push('\n');
                        }
                    }
                    b"p" => {}
                    _ => {}
                }
            }
            Ok(Event::Text(event)) => {
                if in_text && in_paragraph {
                    let text = event.unescape().map_err(|e| e.to_string())?;
                    paragraph_text.push_str(&text);
                }
            }
            Ok(Event::CData(event)) => {
                if in_text && in_paragraph {
                    paragraph_text.push_str(&String::from_utf8_lossy(&event.into_inner()));
                }
            }
            Ok(Event::End(event)) => {
                let name = xml::local_name(event.name().as_ref()).to_vec();
                match name.as_slice() {
                    b"t" => in_text = false,
                    b"p" => {
                        if in_paragraph {
                            finish_paragraph(
                                &mut paragraph_text,
                                paragraph_style.take(),
                                in_cell,
                                &mut cell_text,
                                &mut segments,
                            );
                        }
                        in_paragraph = false;
                    }
                    b"tc" if table_depth > 0 && in_cell => {
                        current_row.push(cell_text.trim().to_owned());
                        cell_text.clear();
                        in_cell = false;
                    }
                    b"tr" if table_depth > 0 => {
                        let row = current_row.join(" | ").trim().to_owned();
                        if !row.is_empty() {
                            table_rows.push(row);
                        }
                        current_row.clear();
                    }
                    b"tbl" => {
                        table_depth = table_depth.saturating_sub(1);
                        if table_depth == 0 && !table_rows.is_empty() {
                            segments.push(Segment::Text {
                                text: table_rows.join("\n"),
                                start_line: None,
                            });
                            table_rows.clear();
                        }
                    }
                    _ => {}
                }
            }
            Ok(Event::Eof) => break,
            Ok(_) => {}
            Err(err) => return Err(format!("invalid document.xml: {err}")),
        }
    }

    Ok(segments)
}

fn finish_paragraph(
    paragraph_text: &mut String,
    style: Option<String>,
    in_cell: bool,
    cell_text: &mut String,
    segments: &mut Vec<Segment>,
) {
    let text = paragraph_text.trim().to_owned();
    paragraph_text.clear();
    if text.is_empty() {
        return;
    }
    if in_cell {
        if !cell_text.is_empty() {
            cell_text.push(' ');
        }
        cell_text.push_str(&text);
        return;
    }
    if let Some(level) = heading_level(style.as_deref()) {
        segments.push(Segment::Heading {
            level,
            title: text.clone(),
            text,
            start_line: None,
        });
    } else {
        segments.push(Segment::Text {
            text,
            start_line: None,
        });
    }
}

fn heading_level(style: Option<&str>) -> Option<u8> {
    let style = style?.trim().to_ascii_lowercase();
    if style == "title" {
        return Some(1);
    }
    if style == "subtitle" {
        return Some(2);
    }
    let rest = style.strip_prefix("heading")?;
    let digits: String = rest.chars().filter(|ch| ch.is_ascii_digit()).collect();
    if let Ok(level) = digits.parse::<u8>() {
        if (1..=6).contains(&level) {
            return Some(level);
        }
    }
    Some(1)
}

fn attr_val(event: &BytesStart<'_>, wanted: &[u8]) -> Result<Option<String>, quick_xml::Error> {
    for attr in event.attributes() {
        let attr = attr?;
        if xml::local_name(attr.key.as_ref()) == wanted {
            return Ok(Some(attr.unescape_value()?.into_owned()));
        }
    }
    Ok(None)
}
