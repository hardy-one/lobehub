use pulldown_cmark::{CodeBlockKind, Event, HeadingLevel, Options, Parser, Tag, TagEnd};

use crate::error::CollabError;
use crate::model::{Block, BlockDoc, Inline, ListItem, BLOCK_JSON_VERSION};

/// Parses Markdown into the canonical document model.
///
/// Input is parsed with CommonMark + strikethrough, then normalized. Constructs outside the
/// supported subset (images, raw HTML, tables, footnote syntax, math, task lists) return
/// [`CollabError::UnsupportedMarkdown`].
pub fn parse_markdown(markdown: &str) -> Result<BlockDoc, CollabError> {
    let mut parser = Parser::new_ext(markdown, Options::ENABLE_STRIKETHROUGH);
    let mut frames: Vec<Frame> = vec![Frame::Doc(Vec::new())];

    for event in parser.by_ref() {
        process_event(event, &mut frames)?;
    }

    if frames.len() != 1 {
        return Err(CollabError::InvalidMarkdown(
            "markdown parser ended with unclosed blocks".to_string(),
        ));
    }

    match frames.pop() {
        Some(Frame::Doc(blocks)) => BlockDoc {
            version: BLOCK_JSON_VERSION,
            blocks,
        }
        .normalize(),
        _ => Err(CollabError::InvalidMarkdown(
            "markdown parser did not end at document root".to_string(),
        )),
    }
}

fn process_event(event: Event<'_>, frames: &mut Vec<Frame>) -> Result<(), CollabError> {
    match event {
        Event::Start(tag) => start_tag(tag, frames),
        Event::End(tag_end) => end_tag(tag_end, frames),
        Event::Text(text) => match frames.last_mut() {
            Some(Frame::CodeBlock { text: code, .. }) => {
                code.push_str(&text);
                Ok(())
            }
            _ => {
                ensure_inline_context(frames)?.push(Inline::Text {
                    text: text.into_string(),
                });
                Ok(())
            }
        },
        Event::Code(code) => {
            ensure_inline_context(frames)?.push(Inline::Code {
                text: code.into_string(),
            });
            Ok(())
        }
        Event::SoftBreak => {
            ensure_inline_context(frames)?.push(Inline::Text {
                text: " ".to_string(),
            });
            Ok(())
        }
        Event::HardBreak => {
            ensure_inline_context(frames)?.push(Inline::Break);
            Ok(())
        }
        Event::Rule => {
            flush_implicit_paragraph(frames)?;
            push_block(frames, Block::ThematicBreak)
        }
        Event::Html(_) | Event::InlineHtml(_) => Err(CollabError::UnsupportedMarkdown(
            "raw HTML is not supported".to_string(),
        )),
        Event::FootnoteReference(_) => Err(CollabError::UnsupportedMarkdown(
            "footnotes are not supported".to_string(),
        )),
        Event::InlineMath(_) | Event::DisplayMath(_) => Err(CollabError::UnsupportedMarkdown(
            "math is not supported".to_string(),
        )),
        Event::TaskListMarker(_) => Err(CollabError::UnsupportedMarkdown(
            "task list markers are not supported".to_string(),
        )),
    }
}

fn start_tag(tag: Tag<'_>, frames: &mut Vec<Frame>) -> Result<(), CollabError> {
    match tag {
        Tag::Paragraph => {
            flush_implicit_paragraph(frames)?;
            frames.push(Frame::Paragraph(InlineBuilder::default()));
            Ok(())
        }
        Tag::Heading {
            level,
            id,
            classes,
            attrs,
        } => {
            if id.is_some() || !classes.is_empty() || !attrs.is_empty() {
                return Err(CollabError::UnsupportedMarkdown(
                    "heading attributes are not supported".to_string(),
                ));
            }
            flush_implicit_paragraph(frames)?;
            frames.push(Frame::Heading {
                level: heading_level(level),
                builder: InlineBuilder::default(),
            });
            Ok(())
        }
        Tag::BlockQuote(kind) => {
            if kind.is_some() {
                return Err(CollabError::UnsupportedMarkdown(
                    "GitHub blockquote kinds are not supported".to_string(),
                ));
            }
            flush_implicit_paragraph(frames)?;
            frames.push(Frame::Quote(Vec::new()));
            Ok(())
        }
        Tag::CodeBlock(kind) => {
            flush_implicit_paragraph(frames)?;
            let language = match kind {
                CodeBlockKind::Fenced(info) => info
                    .split_whitespace()
                    .next()
                    .filter(|token| !token.is_empty())
                    .map(str::to_string),
                CodeBlockKind::Indented => None,
            };
            frames.push(Frame::CodeBlock {
                language,
                text: String::new(),
            });
            Ok(())
        }
        Tag::List(start) => {
            flush_implicit_paragraph(frames)?;
            let ordered = start.is_some();
            let start = match start {
                Some(value) => u32::try_from(value).map_err(|_| {
                    CollabError::InvalidMarkdown(format!(
                        "ordered list start {value} does not fit in u32"
                    ))
                })?,
                None => 1,
            };
            frames.push(Frame::List {
                ordered,
                start,
                items: Vec::new(),
            });
            Ok(())
        }
        Tag::Item => {
            if !matches!(frames.last(), Some(Frame::List { .. })) {
                return Err(CollabError::InvalidMarkdown(
                    "list item started outside a list".to_string(),
                ));
            }
            frames.push(Frame::Item(Vec::new()));
            Ok(())
        }
        Tag::Emphasis => {
            ensure_inline_context(frames)?.open(InlinePending::Emphasis(Vec::new()));
            Ok(())
        }
        Tag::Strong => {
            ensure_inline_context(frames)?.open(InlinePending::Strong(Vec::new()));
            Ok(())
        }
        Tag::Strikethrough => {
            ensure_inline_context(frames)?.open(InlinePending::Strikethrough(Vec::new()));
            Ok(())
        }
        Tag::Link {
            dest_url, title, ..
        } => {
            let title = if title.is_empty() {
                None
            } else {
                Some(title.into_string())
            };
            ensure_inline_context(frames)?.open(InlinePending::Link {
                href: dest_url.into_string(),
                title,
                children: Vec::new(),
            });
            Ok(())
        }
        other => Err(CollabError::UnsupportedMarkdown(format!(
            "unsupported markdown tag {other:?}"
        ))),
    }
}

fn end_tag(tag_end: TagEnd, frames: &mut Vec<Frame>) -> Result<(), CollabError> {
    match tag_end {
        TagEnd::Paragraph => {
            let Some(Frame::Paragraph(builder)) = frames.pop() else {
                return Err(CollabError::InvalidMarkdown(
                    "paragraph end without matching start".to_string(),
                ));
            };
            push_block(
                frames,
                Block::Paragraph {
                    children: builder.finish(),
                },
            )
        }
        TagEnd::Heading(level) => {
            let Some(Frame::Heading {
                level: started,
                builder,
            }) = frames.pop()
            else {
                return Err(CollabError::InvalidMarkdown(
                    "heading end without matching start".to_string(),
                ));
            };
            if started != heading_level(level) {
                return Err(CollabError::InvalidMarkdown(
                    "heading end level does not match start".to_string(),
                ));
            }
            push_block(
                frames,
                Block::Heading {
                    level: started,
                    children: builder.finish(),
                },
            )
        }
        TagEnd::BlockQuote(_) => {
            let Some(Frame::Quote(children)) = frames.pop() else {
                return Err(CollabError::InvalidMarkdown(
                    "blockquote end without matching start".to_string(),
                ));
            };
            push_block(frames, Block::BlockQuote { children })
        }
        TagEnd::CodeBlock => {
            let Some(Frame::CodeBlock { language, mut text }) = frames.pop() else {
                return Err(CollabError::InvalidMarkdown(
                    "code block end without matching start".to_string(),
                ));
            };
            if text.ends_with('\n') {
                text.pop();
            }
            push_block(
                frames,
                Block::CodeBlock {
                    language,
                    code: text,
                },
            )
        }
        TagEnd::List(is_ordered) => {
            let Some(Frame::List {
                ordered,
                start,
                items,
            }) = frames.pop()
            else {
                return Err(CollabError::InvalidMarkdown(
                    "list end without matching start".to_string(),
                ));
            };
            if ordered != is_ordered {
                return Err(CollabError::InvalidMarkdown(
                    "list end kind does not match start".to_string(),
                ));
            }
            if ordered {
                push_block(frames, Block::OrderedList { start, items })
            } else {
                push_block(frames, Block::BulletList { items })
            }
        }
        TagEnd::Item => {
            flush_implicit_paragraph(frames)?;
            let Some(Frame::Item(children)) = frames.pop() else {
                return Err(CollabError::InvalidMarkdown(
                    "list item end without matching start".to_string(),
                ));
            };
            match frames.last_mut() {
                Some(Frame::List { items, .. }) => {
                    items.push(ListItem { children });
                    Ok(())
                }
                _ => Err(CollabError::InvalidMarkdown(
                    "list item ended outside a list".to_string(),
                )),
            }
        }
        TagEnd::Emphasis | TagEnd::Strong | TagEnd::Strikethrough | TagEnd::Link => {
            inline_builder(frames)?.close(tag_end)?;
            Ok(())
        }
        other => Err(CollabError::UnsupportedMarkdown(format!(
            "unsupported markdown end tag {other:?}"
        ))),
    }
}

fn heading_level(level: HeadingLevel) -> u8 {
    match level {
        HeadingLevel::H1 => 1,
        HeadingLevel::H2 => 2,
        HeadingLevel::H3 => 3,
        HeadingLevel::H4 => 4,
        HeadingLevel::H5 => 5,
        HeadingLevel::H6 => 6,
    }
}

fn push_block(frames: &mut [Frame], block: Block) -> Result<(), CollabError> {
    match frames.last_mut() {
        Some(Frame::Doc(blocks)) | Some(Frame::Quote(blocks)) | Some(Frame::Item(blocks)) => {
            blocks.push(block);
            Ok(())
        }
        _ => Err(CollabError::InvalidMarkdown(
            "block appeared outside a block container".to_string(),
        )),
    }
}

fn inline_builder(frames: &mut [Frame]) -> Result<&mut InlineBuilder, CollabError> {
    match frames.last_mut() {
        Some(Frame::Paragraph(builder)) | Some(Frame::Heading { builder, .. }) => Ok(builder),
        _ => Err(CollabError::InvalidMarkdown(
            "inline node appeared outside a paragraph or heading".to_string(),
        )),
    }
}

/// CommonMark omits `<Paragraph>` events inside tight list items. Materials an implicit
/// paragraph frame when inline content starts directly inside an item.
fn ensure_inline_context(frames: &mut Vec<Frame>) -> Result<&mut InlineBuilder, CollabError> {
    if matches!(frames.last(), Some(Frame::Item(_))) {
        frames.push(Frame::Paragraph(InlineBuilder::default()));
    }
    inline_builder(frames)
}

/// Flushes an implicit tight-list paragraph into the enclosing item before the next block starts.
fn flush_implicit_paragraph(frames: &mut Vec<Frame>) -> Result<(), CollabError> {
    let implicit = matches!(
        (frames.len().checked_sub(2), frames.last()),
        (Some(index), Some(Frame::Paragraph(_))) if matches!(frames.get(index), Some(Frame::Item(_)))
    );
    if !implicit {
        return Ok(());
    }
    let Some(Frame::Paragraph(builder)) = frames.pop() else {
        return Ok(());
    };
    push_block(
        frames,
        Block::Paragraph {
            children: builder.finish(),
        },
    )
}

enum Frame {
    Doc(Vec<Block>),
    Quote(Vec<Block>),
    List {
        ordered: bool,
        start: u32,
        items: Vec<ListItem>,
    },
    Item(Vec<Block>),
    Paragraph(InlineBuilder),
    Heading {
        level: u8,
        builder: InlineBuilder,
    },
    CodeBlock {
        language: Option<String>,
        text: String,
    },
}

#[derive(Default)]
struct InlineBuilder {
    root: Vec<Inline>,
    stack: Vec<InlinePending>,
}

enum InlinePending {
    Strong(Vec<Inline>),
    Emphasis(Vec<Inline>),
    Strikethrough(Vec<Inline>),
    Link {
        href: String,
        title: Option<String>,
        children: Vec<Inline>,
    },
}

impl InlineBuilder {
    fn push(&mut self, inline: Inline) {
        match self.stack.last_mut() {
            Some(InlinePending::Strong(children))
            | Some(InlinePending::Emphasis(children))
            | Some(InlinePending::Strikethrough(children)) => children.push(inline),
            Some(InlinePending::Link { children, .. }) => children.push(inline),
            None => self.root.push(inline),
        }
    }

    fn open(&mut self, pending: InlinePending) {
        self.stack.push(pending);
    }

    fn close(&mut self, end: TagEnd) -> Result<(), CollabError> {
        let Some(pending) = self.stack.pop() else {
            return Err(CollabError::InvalidMarkdown(
                "inline end without matching start".to_string(),
            ));
        };
        let inline = match (pending, end) {
            (InlinePending::Strong(children), TagEnd::Strong) => Inline::Strong { children },
            (InlinePending::Emphasis(children), TagEnd::Emphasis) => Inline::Emphasis { children },
            (InlinePending::Strikethrough(children), TagEnd::Strikethrough) => {
                Inline::Strikethrough { children }
            }
            (
                InlinePending::Link {
                    href,
                    title,
                    children,
                },
                TagEnd::Link,
            ) => Inline::Link {
                href,
                title,
                children,
            },
            _ => {
                return Err(CollabError::InvalidMarkdown(
                    "inline end does not match start".to_string(),
                ));
            }
        };
        self.push(inline);
        Ok(())
    }

    fn finish(self) -> Vec<Inline> {
        self.root
    }
}

/// Serializes the canonical document model as stable Canonical Markdown.
pub fn serialize_markdown(doc: &BlockDoc) -> Result<String, CollabError> {
    let doc = doc.clone().normalize()?;
    let mut parts = Vec::with_capacity(doc.blocks.len());
    for block in &doc.blocks {
        parts.push(serialize_block(block));
    }
    let mut out = parts.join("\n\n");
    if !out.is_empty() {
        out.push('\n');
    }
    Ok(out)
}

fn serialize_blocks(blocks: &[Block]) -> String {
    blocks
        .iter()
        .map(serialize_block)
        .collect::<Vec<_>>()
        .join("\n\n")
}

fn serialize_block(block: &Block) -> String {
    match block {
        Block::Paragraph { children } => {
            let mut out = String::new();
            let mut line_start = true;
            write_inlines(&mut out, children, &mut line_start);
            out
        }
        Block::Heading { level, children } => {
            let mut out = "#".repeat(*level as usize);
            out.push(' ');
            let mut line_start = false;
            write_inlines(&mut out, children, &mut line_start);
            out
        }
        Block::BulletList { items } => serialize_list(items, None),
        Block::OrderedList { start, items } => serialize_list(items, Some(*start)),
        Block::CodeBlock { language, code } => {
            let max_run = longest_run(code, '`');
            let fence = "`".repeat((max_run + 1).max(3));
            let mut out = fence.clone();
            if let Some(language) = language {
                out.push_str(language);
            }
            out.push('\n');
            if !code.is_empty() {
                out.push_str(code);
                out.push('\n');
            }
            out.push_str(&fence);
            out
        }
        Block::BlockQuote { children } => serialize_blocks(children)
            .split('\n')
            .map(|line| {
                if line.is_empty() {
                    ">".to_string()
                } else {
                    format!("> {line}")
                }
            })
            .collect::<Vec<_>>()
            .join("\n"),
        Block::ThematicBreak => "---".to_string(),
    }
}

fn serialize_list(items: &[ListItem], ordered: Option<u32>) -> String {
    items
        .iter()
        .enumerate()
        .map(|(index, item)| {
            let marker = match ordered {
                Some(start) => format!("{}. ", start + index as u32),
                None => "- ".to_string(),
            };
            let indent = " ".repeat(marker.len());
            let body = serialize_blocks(&item.children);
            let mut lines = body.split('\n');
            let first = lines.next().unwrap_or("");
            let mut out = format!("{marker}{first}");
            for line in lines {
                out.push('\n');
                if !line.is_empty() {
                    out.push_str(&indent);
                    out.push_str(line);
                }
            }
            out
        })
        .collect::<Vec<_>>()
        .join("\n")
}

fn write_inlines(out: &mut String, inlines: &[Inline], line_start: &mut bool) {
    for inline in inlines {
        match inline {
            Inline::Text { text } => write_escaped_text(out, text, line_start),
            Inline::Strong { children } => {
                out.push_str("**");
                *line_start = false;
                write_inlines(out, children, line_start);
                out.push_str("**");
                *line_start = false;
            }
            Inline::Emphasis { children } => {
                out.push('*');
                *line_start = false;
                write_inlines(out, children, line_start);
                out.push('*');
                *line_start = false;
            }
            Inline::Strikethrough { children } => {
                out.push_str("~~");
                *line_start = false;
                write_inlines(out, children, line_start);
                out.push_str("~~");
                *line_start = false;
            }
            Inline::Code { text } => {
                out.push_str(&serialize_inline_code(text));
                *line_start = false;
            }
            Inline::Link {
                href,
                title,
                children,
            } => {
                out.push('[');
                *line_start = false;
                write_inlines(out, children, line_start);
                out.push_str("](");
                write_escaped_href(out, href);
                if let Some(title) = title {
                    out.push_str(" \"");
                    for ch in title.chars() {
                        if ch == '\\' || ch == '"' {
                            out.push('\\');
                        }
                        out.push(ch);
                    }
                    out.push('"');
                }
                out.push(')');
                *line_start = false;
            }
            Inline::Break => {
                out.push_str("\\\n");
                *line_start = true;
            }
        }
    }
}

fn write_escaped_text(out: &mut String, text: &str, line_start: &mut bool) {
    let chars: Vec<char> = text.chars().collect();
    let mut escape_ordered_punct = None;
    if *line_start && !chars.is_empty() && chars[0].is_ascii_digit() {
        let mut index = 0;
        while index < chars.len() && chars[index].is_ascii_digit() {
            index += 1;
        }
        if index < chars.len()
            && (chars[index] == '.' || chars[index] == ')')
            && (index + 1 == chars.len() || chars[index + 1].is_whitespace())
        {
            escape_ordered_punct = Some(index);
        }
    }

    for (index, ch) in chars.into_iter().enumerate() {
        let mut escape = matches!(
            ch,
            '\\' | '*' | '_' | '~' | '`' | '[' | ']' | '<' | '>' | '&'
        );
        if *line_start && matches!(ch, '#' | '>' | '-' | '+' | '=') {
            escape = true;
        }
        if escape_ordered_punct == Some(index) {
            escape = true;
        }
        if escape {
            out.push('\\');
        }
        out.push(ch);
        *line_start = false;
    }
}

fn serialize_inline_code(text: &str) -> String {
    let max_run = longest_run(text, '`');
    let fence = "`".repeat(max_run + 1);
    let all_spaces = text.chars().all(|ch| ch == ' ');
    let needs_pad = text.starts_with('`')
        || text.ends_with('`')
        || (!all_spaces && text.starts_with(' ') && text.ends_with(' '));
    if needs_pad {
        format!("{fence} {text} {fence}")
    } else {
        format!("{fence}{text}{fence}")
    }
}

fn write_escaped_href(out: &mut String, href: &str) {
    for ch in href.chars() {
        if matches!(ch, '\\' | '(' | ')') {
            out.push('\\');
        }
        out.push(ch);
    }
}

fn longest_run(text: &str, needle: char) -> usize {
    let mut longest = 0;
    let mut current = 0;
    for ch in text.chars() {
        if ch == needle {
            current += 1;
            longest = longest.max(current);
        } else {
            current = 0;
        }
    }
    longest
}
