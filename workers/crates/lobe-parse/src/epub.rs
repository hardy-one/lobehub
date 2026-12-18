use std::collections::HashMap;

use quick_xml::events::{BytesStart, Event};
use quick_xml::Reader;

use crate::error::ParseError;
use crate::html;
use crate::sections::{blocks_from_segments, Segment};
use crate::types::{Block, Format, Location, ParseOptions};
use crate::xml;
use crate::zip_util::ZipBudget;

struct ManifestItem {
    href: String,
}

/// Extract EPUB chapters in spine order from the zip container.
///
/// The OPF is located through `META-INF/container.xml`; manifest `href`s are
/// resolved relative to the OPF directory and rendered as HTML.
pub(crate) fn extract(bytes: &[u8], options: &ParseOptions) -> Result<Vec<Block>, ParseError> {
    let mut zip = ZipBudget::open(bytes, Format::Epub, &options.zip_limits)?;

    let container_bytes = zip.read_required("META-INF/container.xml")?;
    let container_xml = String::from_utf8_lossy(&container_bytes);
    let opf_path = parse_container(&container_xml).map_err(|message| ParseError::Corrupt {
        format: Format::Epub,
        message,
    })?;

    let opf_bytes = zip.read_required(&opf_path)?;
    let opf_xml = String::from_utf8_lossy(&opf_bytes);
    let (manifest, spine) = parse_opf(&opf_xml).map_err(|message| ParseError::Corrupt {
        format: Format::Epub,
        message,
    })?;

    if spine.is_empty() {
        return Ok(Vec::new());
    }

    let base_dir = match opf_path.rfind('/') {
        Some(index) => &opf_path[..=index],
        None => "",
    };

    let mut blocks = Vec::new();
    for (index, idref) in spine.iter().enumerate() {
        let Some(item) = manifest.get(idref) else {
            continue;
        };
        let href = item.href.split('#').next().unwrap_or(&item.href);
        let path = resolve_path(base_dir, &percent_decode(href));
        let chapter_bytes = zip.read_required(&path)?;
        let segments = html::extract(&chapter_bytes);
        let title = segments.iter().find_map(|segment| match segment {
            Segment::Heading { title, .. } => Some(title.clone()),
            Segment::Text { .. } => None,
        });
        let chapter_index = u32::try_from(index + 1).unwrap_or(u32::MAX);
        let location = Location::EpubChapter {
            index: chapter_index,
            title: title.clone(),
        };
        let mut chapter_blocks = blocks_from_segments(segments, location);
        if let Some(title) = title {
            for block in &mut chapter_blocks {
                if block.heading_path.is_empty() {
                    block.heading_path.push(title.clone());
                }
            }
        }
        blocks.extend(chapter_blocks);
    }

    Ok(blocks)
}

fn parse_container(xml_text: &str) -> Result<String, String> {
    let mut reader = Reader::from_str(xml_text);
    loop {
        match reader.read_event() {
            Ok(Event::Start(event)) | Ok(Event::Empty(event)) => {
                if xml::local_name(event.name().as_ref()) == b"rootfile" {
                    let attrs = attributes(&event).map_err(|err| err.to_string())?;
                    if let Some((_, path)) = attrs.iter().find(|(key, _)| key == "full-path") {
                        return Ok(path.clone());
                    }
                }
            }
            Ok(Event::Eof) => break,
            Ok(_) => {}
            Err(err) => return Err(format!("invalid META-INF/container.xml: {err}")),
        }
    }
    Err("META-INF/container.xml has no rootfile".to_owned())
}

fn parse_opf(xml_text: &str) -> Result<(HashMap<String, ManifestItem>, Vec<String>), String> {
    let mut reader = Reader::from_str(xml_text);
    let mut manifest = HashMap::new();
    let mut spine = Vec::new();

    loop {
        match reader.read_event() {
            Ok(Event::Start(event)) | Ok(Event::Empty(event)) => {
                match xml::local_name(event.name().as_ref()) {
                    b"item" => {
                        let attrs = attributes(&event).map_err(|err| err.to_string())?;
                        let id = find_attr(&attrs, "id");
                        let href = find_attr(&attrs, "href");
                        if let (Some(id), Some(href)) = (id, href) {
                            manifest.insert(id, ManifestItem { href });
                        }
                    }
                    b"itemref" => {
                        let attrs = attributes(&event).map_err(|err| err.to_string())?;
                        if let Some(idref) = find_attr(&attrs, "idref") {
                            spine.push(idref);
                        }
                    }
                    _ => {}
                }
            }
            Ok(Event::Eof) => break,
            Ok(_) => {}
            Err(err) => return Err(format!("invalid EPUB package document: {err}")),
        }
    }

    Ok((manifest, spine))
}

fn find_attr(attrs: &[(String, String)], wanted: &str) -> Option<String> {
    attrs
        .iter()
        .find(|(key, _)| key == wanted)
        .map(|(_, value)| value.clone())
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

fn percent_decode(input: &str) -> String {
    let bytes = input.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut index = 0;
    while index < bytes.len() {
        if bytes[index] == b'%' && index + 2 < bytes.len() {
            if let (Some(high), Some(low)) =
                (hex_value(bytes[index + 1]), hex_value(bytes[index + 2]))
            {
                out.push((high << 4) | low);
                index += 3;
                continue;
            }
        }
        out.push(bytes[index]);
        index += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

fn hex_value(byte: u8) -> Option<u8> {
    match byte {
        b'0'..=b'9' => Some(byte - b'0'),
        b'a'..=b'f' => Some(byte - b'a' + 10),
        b'A'..=b'F' => Some(byte - b'A' + 10),
        _ => None,
    }
}
