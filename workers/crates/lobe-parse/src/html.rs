use crate::sections::Segment;
use crate::text::{decode_entities, decode_text};

/// Extract structured segments from an HTML/XHTML byte stream.
///
/// Script, style, template and head content is skipped. Heading tags become
/// heading segments (`#`-prefixed text plus heading level) so the shared
/// section builder can attach heading paths to blocks/chunks.
pub(crate) fn extract(bytes: &[u8]) -> Vec<Segment> {
    let text = decode_text(bytes);
    parse_html(&text)
}

pub(crate) fn parse_html(input: &str) -> Vec<Segment> {
    let mut segments: Vec<Segment> = Vec::new();
    let mut text = String::new();
    let mut heading: Option<(u8, String)> = None;
    let mut pos = 0usize;
    let len = input.len();

    while pos < len {
        let Some(relative) = input[pos..].find('<') else {
            append_text(&mut heading, &mut text, &input[pos..]);
            break;
        };
        let lt = pos + relative;
        if lt > pos {
            append_text(&mut heading, &mut text, &input[pos..lt]);
        }

        if input[lt..].starts_with("<!--") {
            if let Some(end) = input[lt + 4..].find("-->") {
                pos = lt + 4 + end + 3;
            } else {
                pos = len;
            }
            continue;
        }
        if input[lt..].starts_with("<!") || input[lt..].starts_with("<?") {
            if let Some(end) = input[lt..].find('>') {
                pos = lt + end + 1;
            } else {
                pos = len;
            }
            continue;
        }

        let bytes = input.as_bytes();
        let mut cursor = lt + 1;
        let closing = cursor < len && bytes[cursor] == b'/';
        if closing {
            cursor += 1;
        }
        let name_start = cursor;
        while cursor < len {
            let b = bytes[cursor];
            if b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b':') {
                cursor += 1;
            } else {
                break;
            }
        }
        if cursor == name_start {
            // Not a tag: keep the '<' as text.
            if let Some((_, buf)) = heading.as_mut() {
                buf.push('<');
            } else {
                text.push('<');
            }
            pos = lt + 1;
            continue;
        }
        let name = input[name_start..cursor].to_ascii_lowercase();
        let Some(tag_end_offset) = find_tag_end(input, cursor) else {
            // Unterminated tag: treat the rest as text.
            append_text(&mut heading, &mut text, &input[lt..]);
            break;
        };
        let tag_end = tag_end_offset + 1;
        let tag_content = &input[cursor..tag_end_offset];
        let self_closing = tag_content.trim_end().ends_with('/');
        pos = tag_end;

        if closing {
            if is_heading(&name) {
                if let Some((level, title_raw)) = heading.take() {
                    let title = normalize_text(&title_raw).replace('\n', " ");
                    if !title.is_empty() {
                        let text = format!("{} {title}", "#".repeat(level as usize));
                        segments.push(Segment::Heading {
                            level,
                            title,
                            text,
                            start_line: None,
                        });
                    }
                }
            } else if (is_block_tag(&name) || matches!(name.as_str(), "td" | "th"))
                && heading.is_none()
            {
                text.push('\n');
            }
            continue;
        }

        if self_closing && matches!(name.as_str(), "h1" | "h2" | "h3" | "h4" | "h5" | "h6") {
            continue;
        }

        if matches!(
            name.as_str(),
            "script" | "style" | "noscript" | "template" | "head"
        ) {
            if !self_closing {
                let closing_needle = format!("</{name}");
                if let Some(close_start) = find_ci(input, &closing_needle, pos) {
                    if let Some(close_end) = input[close_start..].find('>') {
                        pos = close_start + close_end + 1;
                    } else {
                        pos = len;
                    }
                } else {
                    pos = len;
                }
            }
            continue;
        }

        if is_heading(&name) {
            flush_text(&mut text, &mut segments);
            let level = name.as_bytes()[1] - b'0';
            heading = Some((level, String::new()));
        } else if name == "br" {
            if let Some((_, buf)) = heading.as_mut() {
                buf.push(' ');
            } else {
                text.push('\n');
            }
        } else if name == "hr" {
            if heading.is_none() {
                text.push('\n');
            }
        } else if matches!(name.as_str(), "td" | "th") {
            if heading.is_none() {
                text.push('\t');
            }
        } else if is_block_tag(&name) && heading.is_none() {
            text.push('\n');
        }
    }

    if let Some((level, title_raw)) = heading.take() {
        let title = normalize_text(&title_raw).replace('\n', " ");
        if !title.is_empty() {
            let text = format!("{} {title}", "#".repeat(level as usize));
            segments.push(Segment::Heading {
                level,
                title,
                text,
                start_line: None,
            });
        }
    }
    flush_text(&mut text, &mut segments);
    segments
}

fn append_text(heading: &mut Option<(u8, String)>, text: &mut String, raw: &str) {
    let decoded = decode_entities(raw);
    if let Some((_, buf)) = heading.as_mut() {
        buf.push_str(&decoded);
    } else {
        text.push_str(&decoded);
    }
}

fn flush_text(text: &mut String, segments: &mut Vec<Segment>) {
    if text.is_empty() {
        return;
    }
    let normalized = normalize_text(text);
    text.clear();
    if !normalized.is_empty() {
        segments.push(Segment::Text {
            text: normalized,
            start_line: None,
        });
    }
}

pub(crate) fn normalize_text(raw: &str) -> String {
    let mut lines = Vec::new();
    for line in raw.split('\n') {
        let line = line.trim_end_matches('\r');
        let collapsed = line.split_whitespace().collect::<Vec<_>>().join(" ");
        if !collapsed.is_empty() {
            lines.push(collapsed);
        }
    }
    lines.join("\n")
}

fn find_tag_end(input: &str, start: usize) -> Option<usize> {
    let bytes = input.as_bytes();
    let mut quote: Option<u8> = None;
    let mut index = start;
    while index < bytes.len() {
        let byte = bytes[index];
        if let Some(active) = quote {
            if byte == active {
                quote = None;
            }
        } else if byte == b'"' || byte == b'\'' {
            quote = Some(byte);
        } else if byte == b'>' {
            return Some(index);
        }
        index += 1;
    }
    None
}

fn find_ci(haystack: &str, needle: &str, start: usize) -> Option<usize> {
    let hay = haystack.as_bytes();
    let pin = needle.as_bytes();
    if pin.is_empty() || start >= hay.len() || pin.len() > hay.len() - start {
        return None;
    }
    (start..=hay.len() - pin.len()).find(|&i| hay[i..i + pin.len()].eq_ignore_ascii_case(pin))
}

fn is_heading(name: &str) -> bool {
    let bytes = name.as_bytes();
    bytes.len() == 2 && bytes[0] == b'h' && (b'1'..=b'6').contains(&bytes[1])
}

fn is_block_tag(name: &str) -> bool {
    matches!(
        name,
        "p" | "div"
            | "section"
            | "article"
            | "header"
            | "footer"
            | "main"
            | "aside"
            | "nav"
            | "blockquote"
            | "pre"
            | "ul"
            | "ol"
            | "li"
            | "tr"
            | "table"
            | "figure"
            | "figcaption"
            | "form"
            | "fieldset"
            | "address"
            | "details"
            | "summary"
            | "body"
            | "html"
    )
}
