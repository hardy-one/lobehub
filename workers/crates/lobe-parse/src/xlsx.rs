use std::collections::{BTreeMap, HashMap};

use quick_xml::events::{BytesStart, Event};
use quick_xml::Reader;

use crate::error::ParseError;
use crate::types::{Block, Format, Location, ParseOptions};
use crate::xml;
use crate::zip_util::ZipBudget;

struct SheetRef {
    name: String,
    relationship_id: Option<String>,
}

#[derive(Debug, Default)]
struct ParsedRow {
    row_number: Option<u32>,
    cells: BTreeMap<u32, String>,
}

/// Extract one block per spreadsheet data row, using the first non-empty row
/// of each sheet as headers (aligned with
/// `src/libs/document-loaders/loaders/excel/index.ts`).
pub(crate) fn extract(bytes: &[u8], options: &ParseOptions) -> Result<Vec<Block>, ParseError> {
    let mut zip = ZipBudget::open(bytes, Format::Xlsx, &options.zip_limits)?;

    let workbook_path = if zip.has("xl/workbook.xml") {
        "xl/workbook.xml".to_owned()
    } else {
        zip.names()
            .into_iter()
            .find(|name| name == "workbook.xml" || name.ends_with("/workbook.xml"))
            .ok_or_else(|| ParseError::Corrupt {
                format: Format::Xlsx,
                message: "missing workbook.xml".to_owned(),
            })?
    };
    let base_dir = base_dir_of(&workbook_path);
    let workbook_bytes = zip.read_required(&workbook_path)?;
    let workbook_xml = String::from_utf8_lossy(&workbook_bytes);
    let sheets = parse_workbook(&workbook_xml).map_err(|message| ParseError::Corrupt {
        format: Format::Xlsx,
        message,
    })?;

    if sheets.is_empty() {
        return Ok(Vec::new());
    }

    let rels_path = rels_path_for(&workbook_path);
    let relationships = match zip.read(&rels_path)? {
        Some(rels_bytes) => {
            let rels_xml = String::from_utf8_lossy(&rels_bytes);
            parse_relationships(&rels_xml).map_err(|message| ParseError::Corrupt {
                format: Format::Xlsx,
                message,
            })?
        }
        None => HashMap::new(),
    };

    let shared_strings = match zip.read(&format!("{base_dir}sharedStrings.xml"))? {
        Some(shared_bytes) => {
            let shared_xml = String::from_utf8_lossy(&shared_bytes);
            parse_shared_strings(&shared_xml).map_err(|message| ParseError::Corrupt {
                format: Format::Xlsx,
                message,
            })?
        }
        None => Vec::new(),
    };

    let mut blocks = Vec::new();
    for (index, sheet) in sheets.iter().enumerate() {
        let target = sheet
            .relationship_id
            .as_ref()
            .and_then(|rid| relationships.get(rid))
            .cloned()
            .unwrap_or_else(|| format!("worksheets/sheet{}.xml", index + 1));
        let sheet_path = resolve_path(&base_dir, &target);
        let sheet_bytes = zip.read_required(&sheet_path)?;
        let sheet_xml = String::from_utf8_lossy(&sheet_bytes);
        let rows = parse_worksheet(&sheet_xml, &shared_strings).map_err(|message| {
            ParseError::Corrupt {
                format: Format::Xlsx,
                message: format!("worksheet '{}': {message}", sheet.name),
            }
        })?;
        blocks.extend(rows_to_blocks(&sheet.name, &rows));
    }

    Ok(blocks)
}

fn rows_to_blocks(sheet_name: &str, rows: &[ParsedRow]) -> Vec<Block> {
    let mut iter = rows.iter();
    let Some(header_row) = iter.next() else {
        return Vec::new();
    };
    let headers = &header_row.cells;
    let mut blocks = Vec::new();

    for row in iter {
        let lines: Vec<String> = row
            .cells
            .iter()
            .filter(|(_, value)| !value.trim().is_empty())
            .map(|(col, value)| {
                let header = headers
                    .get(col)
                    .filter(|name| !name.trim().is_empty())
                    .cloned()
                    .unwrap_or_else(|| format!("column {col}"));
                format!("{}: {}", header.trim(), value.trim())
            })
            .collect();
        if lines.is_empty() {
            continue;
        }
        blocks.push(Block {
            text: lines.join("\n"),
            heading_path: Vec::new(),
            location: Location::XlsxSheet {
                name: sheet_name.to_owned(),
                row: row.row_number,
            },
            start_line: None,
        });
    }

    if blocks.is_empty() {
        let header_names: Vec<String> = headers
            .values()
            .map(|value| value.trim().to_owned())
            .filter(|value| !value.is_empty())
            .collect();
        if !header_names.is_empty() {
            blocks.push(Block {
                text: header_names.join(" | "),
                heading_path: Vec::new(),
                location: Location::XlsxSheet {
                    name: sheet_name.to_owned(),
                    row: header_row.row_number,
                },
                start_line: None,
            });
        }
    }

    blocks
}

fn parse_workbook(xml_text: &str) -> Result<Vec<SheetRef>, String> {
    let mut reader = Reader::from_str(xml_text);
    let mut sheets = Vec::new();
    loop {
        match reader.read_event() {
            Ok(Event::Start(event)) | Ok(Event::Empty(event)) => {
                if xml::local_name(event.name().as_ref()) == b"sheet" {
                    let attrs = attributes(&event).map_err(|e| e.to_string())?;
                    let name = attrs
                        .iter()
                        .find(|(key, _)| key == "name")
                        .map(|(_, value)| value.clone())
                        .unwrap_or_else(|| format!("Sheet{}", sheets.len() + 1));
                    let relationship_id = attrs
                        .iter()
                        .find(|(key, _)| key == "id")
                        .map(|(_, value)| value.clone());
                    sheets.push(SheetRef {
                        name,
                        relationship_id,
                    });
                }
            }
            Ok(Event::Eof) => break,
            Ok(_) => {}
            Err(err) => return Err(format!("invalid workbook.xml: {err}")),
        }
    }
    Ok(sheets)
}

fn parse_relationships(xml_text: &str) -> Result<HashMap<String, String>, String> {
    let mut reader = Reader::from_str(xml_text);
    let mut map = HashMap::new();
    loop {
        match reader.read_event() {
            Ok(Event::Start(event)) | Ok(Event::Empty(event)) => {
                if xml::local_name(event.name().as_ref()) == b"Relationship" {
                    let attrs = attributes(&event).map_err(|e| e.to_string())?;
                    let id = attrs
                        .iter()
                        .find(|(key, _)| key == "Id")
                        .map(|(_, value)| value.clone());
                    let target = attrs
                        .iter()
                        .find(|(key, _)| key == "Target")
                        .map(|(_, value)| value.clone());
                    if let (Some(id), Some(target)) = (id, target) {
                        map.insert(id, target);
                    }
                }
            }
            Ok(Event::Eof) => break,
            Ok(_) => {}
            Err(err) => return Err(format!("invalid workbook relationships: {err}")),
        }
    }
    Ok(map)
}

fn parse_shared_strings(xml_text: &str) -> Result<Vec<String>, String> {
    let mut reader = Reader::from_str(xml_text);
    let mut strings = Vec::new();
    let mut current = String::new();
    let mut in_si = false;
    let mut in_t = false;

    loop {
        match reader.read_event() {
            Ok(Event::Start(event)) => match xml::local_name(event.name().as_ref()) {
                b"si" => {
                    in_si = true;
                    current.clear();
                }
                b"t" => in_t = true,
                _ => {}
            },
            Ok(Event::Empty(event)) => {
                if xml::local_name(event.name().as_ref()) == b"si" {
                    strings.push(String::new());
                }
            }
            Ok(Event::Text(event)) => {
                if in_si && in_t {
                    current.push_str(&event.unescape().map_err(|e| e.to_string())?);
                }
            }
            Ok(Event::CData(event)) => {
                if in_si && in_t {
                    current.push_str(&String::from_utf8_lossy(&event.into_inner()));
                }
            }
            Ok(Event::End(event)) => match xml::local_name(event.name().as_ref()) {
                b"t" => in_t = false,
                b"si" => {
                    strings.push(std::mem::take(&mut current));
                    in_si = false;
                }
                _ => {}
            },
            Ok(Event::Eof) => break,
            Ok(_) => {}
            Err(err) => return Err(format!("invalid sharedStrings.xml: {err}")),
        }
    }
    Ok(strings)
}

fn parse_worksheet(xml_text: &str, shared_strings: &[String]) -> Result<Vec<ParsedRow>, String> {
    let mut reader = Reader::from_str(xml_text);
    let mut rows = Vec::new();
    let mut next_row_number: u32 = 1;
    let mut current_row = ParsedRow::default();
    let mut row_cells = BTreeMap::new();
    let mut in_row = false;
    let mut in_cell = false;
    let mut cell_type: Option<String> = None;
    let mut cell_value = String::new();
    let mut cell_inline = String::new();
    let mut current_col: u32 = 1;
    let mut next_col: u32 = 1;
    let mut in_v = false;
    let mut in_cell_text = false;

    loop {
        match reader.read_event() {
            Ok(Event::Start(event)) => {
                let name = xml::local_name(event.name().as_ref()).to_vec();
                match name.as_slice() {
                    b"row" => {
                        in_row = true;
                        row_cells.clear();
                        let attrs = attributes(&event).map_err(|e| e.to_string())?;
                        let explicit = attrs
                            .iter()
                            .find(|(key, _)| key == "r")
                            .and_then(|(_, value)| value.parse::<u32>().ok());
                        let row_number = explicit.unwrap_or(next_row_number);
                        next_row_number = row_number.saturating_add(1);
                        current_row = ParsedRow {
                            row_number: Some(row_number),
                            cells: BTreeMap::new(),
                        };
                        next_col = 1;
                    }
                    b"c" if in_row => {
                        in_cell = true;
                        cell_value.clear();
                        cell_inline.clear();
                        let attrs = attributes(&event).map_err(|e| e.to_string())?;
                        cell_type = attrs
                            .iter()
                            .find(|(key, _)| key == "t")
                            .map(|(_, value)| value.clone());
                        current_col = attrs
                            .iter()
                            .find(|(key, _)| key == "r")
                            .and_then(|(_, value)| parse_column(value))
                            .unwrap_or(next_col);
                        next_col = current_col.saturating_add(1);
                    }
                    b"v" if in_cell => in_v = true,
                    b"t" if in_cell => in_cell_text = true,
                    _ => {}
                }
            }
            Ok(Event::Empty(event)) => {
                let name = xml::local_name(event.name().as_ref()).to_vec();
                if name == b"c" && in_row {
                    // An empty cell carries no value.
                    next_col = next_col.saturating_add(1);
                }
            }
            Ok(Event::Text(event)) => {
                if in_cell && (in_v || in_cell_text) {
                    let text = event.unescape().map_err(|e| e.to_string())?;
                    if in_cell_text {
                        cell_inline.push_str(&text);
                    } else {
                        cell_value.push_str(&text);
                    }
                }
            }
            Ok(Event::CData(event)) => {
                if in_cell && (in_v || in_cell_text) {
                    let inner = event.into_inner();
                    let text = String::from_utf8_lossy(&inner);
                    if in_cell_text {
                        cell_inline.push_str(&text);
                    } else {
                        cell_value.push_str(&text);
                    }
                }
            }
            Ok(Event::End(event)) => {
                let name = xml::local_name(event.name().as_ref()).to_vec();
                match name.as_slice() {
                    b"v" => in_v = false,
                    b"t" => in_cell_text = false,
                    b"c" => {
                        if in_cell {
                            if let Some(value) = resolve_cell(
                                cell_type.as_deref(),
                                &cell_value,
                                &cell_inline,
                                shared_strings,
                            ) {
                                if !value.trim().is_empty() {
                                    row_cells.insert(current_col, value);
                                }
                            }
                        }
                        in_cell = false;
                        in_v = false;
                        in_cell_text = false;
                        cell_type = None;
                    }
                    b"row" => {
                        if in_row {
                            current_row.cells = std::mem::take(&mut row_cells);
                            if !current_row.cells.is_empty() {
                                rows.push(std::mem::take(&mut current_row));
                            }
                        }
                        in_row = false;
                    }
                    _ => {}
                }
            }
            Ok(Event::Eof) => break,
            Ok(_) => {}
            Err(err) => return Err(format!("invalid worksheet xml: {err}")),
        }
    }

    Ok(rows)
}

fn resolve_cell(
    cell_type: Option<&str>,
    raw_value: &str,
    inline: &str,
    shared_strings: &[String],
) -> Option<String> {
    let value = match cell_type {
        Some("s") => {
            let index = raw_value.trim().parse::<usize>().ok()?;
            shared_strings.get(index).cloned().unwrap_or_default()
        }
        Some("inlineStr") => inline.trim().to_owned(),
        Some("str") => raw_value.trim().to_owned(),
        Some("b") => match raw_value.trim() {
            "1" => "true".to_owned(),
            "0" => "false".to_owned(),
            other => other.to_owned(),
        },
        Some("e") => raw_value.trim().to_owned(),
        _ => raw_value.trim().to_owned(),
    };
    Some(value)
}

fn parse_column(reference: &str) -> Option<u32> {
    let mut column: u32 = 0;
    let mut seen = false;
    for byte in reference.bytes() {
        if byte.is_ascii_alphabetic() {
            seen = true;
            column = column
                .saturating_mul(26)
                .saturating_add(u32::from(byte.to_ascii_uppercase() - b'A') + 1);
        } else {
            break;
        }
    }
    seen.then_some(column)
}

fn attributes(event: &BytesStart<'_>) -> Result<Vec<(String, String)>, quick_xml::Error> {
    let mut out = Vec::new();
    for attr in event.attributes() {
        let attr = attr?;
        let key = String::from_utf8_lossy(xml::local_name(attr.key.as_ref())).into_owned();
        let value = attr.unescape_value()?.into_owned();
        out.push((key, value));
    }
    Ok(out)
}

fn base_dir_of(part: &str) -> String {
    match part.rfind('/') {
        Some(index) => part[..=index].to_owned(),
        None => String::new(),
    }
}

fn rels_path_for(part: &str) -> String {
    let base = base_dir_of(part);
    let file = part.rsplit('/').next().unwrap_or(part);
    format!("{base}_rels/{file}.rels")
}

fn resolve_path(base_dir: &str, target: &str) -> String {
    let raw = if let Some(stripped) = target.strip_prefix('/') {
        stripped.to_owned()
    } else {
        format!("{base_dir}{target}")
    };
    let mut parts: Vec<&str> = Vec::new();
    for segment in raw.split('/') {
        match segment {
            "" | "." => {}
            ".." => {
                parts.pop();
            }
            other => parts.push(other),
        }
    }
    parts.join("/")
}
