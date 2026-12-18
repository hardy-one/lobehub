use crate::types::{Block, Location};

/// Structured segment emitted by text/html/markdown/docx extractors before
/// heading paths are resolved into blocks.
#[derive(Debug, Clone)]
pub(crate) enum Segment {
    Heading {
        level: u8,
        title: String,
        text: String,
        start_line: Option<u32>,
    },
    Text {
        text: String,
        start_line: Option<u32>,
    },
}

struct PendingBlock {
    text: String,
    heading_path: Vec<String>,
    start_line: Option<u32>,
}

/// Build section blocks from heading and text segments. Each section carries
/// the active heading path and includes its heading text.
pub(crate) fn blocks_from_segments(segments: Vec<Segment>, location: Location) -> Vec<Block> {
    let mut blocks: Vec<Block> = Vec::new();
    let mut stack: Vec<(u8, String)> = Vec::new();
    let mut current: Option<PendingBlock> = None;

    for segment in segments {
        match segment {
            Segment::Heading {
                level,
                title,
                text,
                start_line,
            } => {
                flush_pending(&mut current, &mut blocks, &location);
                stack.retain(|(stack_level, _)| *stack_level < level);
                stack.push((level, title));
                let heading_path = stack.iter().map(|(_, title)| title.clone()).collect();
                current = Some(PendingBlock {
                    text,
                    heading_path,
                    start_line,
                });
            }
            Segment::Text { text, start_line } => {
                let trimmed = text.trim_matches('\n');
                if trimmed.trim().is_empty() {
                    continue;
                }
                if let Some(pending) = current.as_mut() {
                    if !pending.text.is_empty() {
                        pending.text.push('\n');
                    }
                    pending.text.push_str(trimmed);
                } else {
                    let heading_path = stack.iter().map(|(_, title)| title.clone()).collect();
                    current = Some(PendingBlock {
                        text: trimmed.to_owned(),
                        heading_path,
                        start_line,
                    });
                }
            }
        }
    }

    flush_pending(&mut current, &mut blocks, &location);
    blocks
}

fn flush_pending(current: &mut Option<PendingBlock>, blocks: &mut Vec<Block>, location: &Location) {
    if let Some(pending) = current.take() {
        let text = pending.text.trim_matches('\n').trim().to_owned();
        if !text.is_empty() {
            blocks.push(Block {
                text,
                heading_path: pending.heading_path,
                location: location.clone(),
                start_line: pending.start_line,
            });
        }
    }
}
