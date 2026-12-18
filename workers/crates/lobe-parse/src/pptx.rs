use quick_xml::events::Event;
use quick_xml::Reader;

use crate::error::ParseError;
use crate::types::{Block, Format, Location, ParseOptions};
use crate::xml;
use crate::zip_util::ZipBudget;

/// Extract slide text from `ppt/slides/slideN.xml`, ordered by slide number.
pub(crate) fn extract(bytes: &[u8], options: &ParseOptions) -> Result<Vec<Block>, ParseError> {
    let mut zip = ZipBudget::open(bytes, Format::Pptx, &options.zip_limits)?;
    let mut slides: Vec<(u32, String)> = zip
        .names()
        .into_iter()
        .filter_map(|name| parse_slide_number(&name).map(|number| (number, name)))
        .collect();
    slides.sort_by(|left, right| left.0.cmp(&right.0).then_with(|| left.1.cmp(&right.1)));

    let mut blocks = Vec::new();
    for (slide_number, name) in slides {
        let slide_bytes = zip.read_required(&name)?;
        let slide_xml = String::from_utf8_lossy(&slide_bytes);
        let text = parse_slide_xml(&slide_xml).map_err(|message| ParseError::Corrupt {
            format: Format::Pptx,
            message: format!("slide {slide_number}: {message}"),
        })?;
        if !text.trim().is_empty() {
            blocks.push(Block {
                text,
                heading_path: Vec::new(),
                location: Location::PptxSlide(slide_number),
                start_line: None,
            });
        }
    }
    Ok(blocks)
}

fn parse_slide_number(name: &str) -> Option<u32> {
    let file = name.rsplit('/').next()?;
    let stem = file.strip_prefix("slide")?.strip_suffix(".xml")?;
    if stem.is_empty() || !stem.bytes().all(|byte| byte.is_ascii_digit()) {
        return None;
    }
    if !name.contains("slides/") {
        return None;
    }
    stem.parse::<u32>().ok()
}

fn parse_slide_xml(xml_text: &str) -> Result<String, String> {
    let mut reader = Reader::from_str(xml_text);
    reader.config_mut().trim_text(false);

    let mut lines: Vec<String> = Vec::new();
    let mut paragraph = String::new();
    let mut in_paragraph = false;
    let mut in_text = false;

    loop {
        match reader.read_event() {
            Ok(Event::Start(event)) => match xml::local_name(event.name().as_ref()) {
                b"p" => {
                    in_paragraph = true;
                    paragraph.clear();
                }
                b"t" if in_paragraph => in_text = true,
                b"br" if in_paragraph => paragraph.push('\n'),
                _ => {}
            },
            Ok(Event::Empty(event)) => match xml::local_name(event.name().as_ref()) {
                b"br" if in_paragraph => paragraph.push('\n'),
                b"tab" if in_paragraph => paragraph.push('\t'),
                _ => {}
            },
            Ok(Event::Text(event)) => {
                if in_paragraph && in_text {
                    paragraph.push_str(&event.unescape().map_err(|err| err.to_string())?);
                }
            }
            Ok(Event::CData(event)) => {
                if in_paragraph && in_text {
                    paragraph.push_str(&String::from_utf8_lossy(&event.into_inner()));
                }
            }
            Ok(Event::End(event)) => match xml::local_name(event.name().as_ref()) {
                b"t" => in_text = false,
                b"p" => {
                    if in_paragraph {
                        let text = paragraph.trim();
                        if !text.is_empty() {
                            lines.push(text.to_owned());
                        }
                        paragraph.clear();
                    }
                    in_paragraph = false;
                }
                _ => {}
            },
            Ok(Event::Eof) => break,
            Ok(_) => {}
            Err(err) => return Err(format!("invalid slide XML: {err}")),
        }
    }

    Ok(lines.join("\n"))
}
