use crate::sections::Segment;
use crate::text::decode_text;

/// Extract heading-aware segments from Markdown text.
///
/// ATX headings (`#` .. `######`) update the active heading path. Lines inside
/// fenced code blocks (``` or ~~~) are treated as body text, never headings.
pub(crate) fn extract(bytes: &[u8]) -> Vec<Segment> {
    let text = decode_text(bytes);
    parse_markdown(&text)
}

pub(crate) fn parse_markdown(text: &str) -> Vec<Segment> {
    let mut segments: Vec<Segment> = Vec::new();
    let mut text_buffer = String::new();
    let mut text_start: Option<u32> = None;
    let mut fence: Option<(u8, usize)> = None;

    for (index, raw_line) in text.split('\n').enumerate() {
        let line_no = u32::try_from(index + 1).unwrap_or(u32::MAX);
        let line = raw_line.strip_suffix('\r').unwrap_or(raw_line);
        let trimmed_start = line.trim_start();

        if let Some((fence_char, fence_len)) = fence {
            push_line(&mut text_buffer, &mut text_start, line, line_no);
            if is_closing_fence(trimmed_start, fence_char, fence_len) {
                fence = None;
            }
            continue;
        }

        if let Some(marker) = opening_fence(trimmed_start) {
            fence = Some(marker);
            push_line(&mut text_buffer, &mut text_start, line, line_no);
            continue;
        }

        if let Some((level, title)) = parse_atx_heading(trimmed_start) {
            flush_text(&mut text_buffer, &mut text_start, &mut segments);
            segments.push(Segment::Heading {
                level,
                title: title.to_owned(),
                text: line.trim_end().to_owned(),
                start_line: Some(line_no),
            });
        } else {
            push_line(&mut text_buffer, &mut text_start, line, line_no);
        }
    }

    flush_text(&mut text_buffer, &mut text_start, &mut segments);
    segments
}

fn push_line(buffer: &mut String, start_line: &mut Option<u32>, line: &str, line_no: u32) {
    if buffer.is_empty() && line.trim().is_empty() {
        return;
    }
    if start_line.is_none() {
        *start_line = Some(line_no);
    }
    buffer.push_str(line);
    buffer.push('\n');
}

fn flush_text(buffer: &mut String, start_line: &mut Option<u32>, segments: &mut Vec<Segment>) {
    let trimmed = buffer.trim_matches('\n');
    if !trimmed.trim().is_empty() {
        segments.push(Segment::Text {
            text: trimmed.to_owned(),
            start_line: *start_line,
        });
    }
    buffer.clear();
    *start_line = None;
}

fn opening_fence(trimmed: &str) -> Option<(u8, usize)> {
    let bytes = trimmed.as_bytes();
    let first = *bytes.first()?;
    if first != b'`' && first != b'~' {
        return None;
    }
    let count = bytes.iter().take_while(|&&b| b == first).count();
    (count >= 3).then_some((first, count))
}

fn is_closing_fence(trimmed: &str, fence_char: u8, fence_len: usize) -> bool {
    let bytes = trimmed.as_bytes();
    let count = bytes.iter().take_while(|&&b| b == fence_char).count();
    count >= fence_len && trimmed[count..].trim().is_empty()
}

fn parse_atx_heading(trimmed: &str) -> Option<(u8, &str)> {
    let level = trimmed.bytes().take_while(|&b| b == b'#').count();
    if level == 0 || level > 6 {
        return None;
    }
    let rest = &trimmed[level..];
    if !rest.is_empty() && !rest.starts_with(' ') && !rest.starts_with('\t') {
        return None;
    }
    let title = rest.trim().trim_end_matches('#').trim_end();
    if title.is_empty() {
        return None;
    }
    Some((u8::try_from(level).ok()?, title))
}
