use serde::{Deserialize, Serialize};

use crate::error::CollabError;

/// Schema version carried by every canonical Block JSON document.
pub const BLOCK_JSON_VERSION: u32 = 1;

/// Editor-independent canonical document model.
///
/// JSON shape:
/// `{ "version": 1, "blocks": [ Block, ... ] }`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct BlockDoc {
    pub version: u32,
    pub blocks: Vec<Block>,
}

impl BlockDoc {
    /// Creates an empty canonical document.
    pub fn empty() -> Self {
        Self {
            version: BLOCK_JSON_VERSION,
            blocks: Vec::new(),
        }
    }

    /// Creates a document from blocks, applying [`BlockDoc::normalize`].
    pub fn new(blocks: Vec<Block>) -> Result<Self, CollabError> {
        Self {
            version: BLOCK_JSON_VERSION,
            blocks,
        }
        .normalize()
    }

    /// Parses canonical Block JSON and normalizes it.
    pub fn from_json(json: &str) -> Result<Self, CollabError> {
        let doc: Self = serde_json::from_str(json)
            .map_err(|err| CollabError::InvalidBlockJson(err.to_string()))?;
        doc.normalize()
    }

    /// Parses canonical Block JSON from bytes and normalizes it.
    pub fn from_json_bytes(bytes: &[u8]) -> Result<Self, CollabError> {
        let doc: Self = serde_json::from_slice(bytes)
            .map_err(|err| CollabError::InvalidBlockJson(err.to_string()))?;
        doc.normalize()
    }

    /// Serializes the normalized document as deterministic, compact Block JSON.
    pub fn to_json(&self) -> Result<String, CollabError> {
        let normalized = self.clone().normalize()?;
        serde_json::to_string(&normalized)
            .map_err(|err| CollabError::InvalidBlockJson(err.to_string()))
    }

    /// Serializes the normalized document as deterministic, compact Block JSON bytes.
    pub fn to_json_bytes(&self) -> Result<Vec<u8>, CollabError> {
        let normalized = self.clone().normalize()?;
        serde_json::to_vec(&normalized)
            .map_err(|err| CollabError::InvalidBlockJson(err.to_string()))
    }

    /// Returns the normalized form of this document.
    pub fn normalize(self) -> Result<Self, CollabError> {
        if self.version != BLOCK_JSON_VERSION {
            return Err(CollabError::InvalidDocument(format!(
                "unsupported block json version {} (expected {BLOCK_JSON_VERSION})",
                self.version
            )));
        }

        let mut blocks = Vec::with_capacity(self.blocks.len());
        for block in self.blocks {
            if let Some(block) = normalize_block(block)? {
                blocks.push(block);
            }
        }

        Ok(Self {
            version: BLOCK_JSON_VERSION,
            blocks,
        })
    }
}

impl Default for BlockDoc {
    fn default() -> Self {
        Self::empty()
    }
}

/// Top-level and nested block nodes supported by the canonical model.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case", deny_unknown_fields)]
pub enum Block {
    Paragraph {
        children: Vec<Inline>,
    },
    Heading {
        level: u8,
        children: Vec<Inline>,
    },
    BulletList {
        items: Vec<ListItem>,
    },
    OrderedList {
        start: u32,
        items: Vec<ListItem>,
    },
    CodeBlock {
        #[serde(default, skip_serializing_if = "Option::is_none")]
        language: Option<String>,
        code: String,
    },
    BlockQuote {
        children: Vec<Block>,
    },
    ThematicBreak,
}

/// A list item. Item content is itself a list of blocks, which allows nested lists and
/// multi-paragraph items.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ListItem {
    pub children: Vec<Block>,
}

/// Inline nodes supported by the canonical model.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case", deny_unknown_fields)]
pub enum Inline {
    Text {
        text: String,
    },
    Strong {
        children: Vec<Inline>,
    },
    Emphasis {
        children: Vec<Inline>,
    },
    Strikethrough {
        children: Vec<Inline>,
    },
    Code {
        text: String,
    },
    Link {
        href: String,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        title: Option<String>,
        children: Vec<Inline>,
    },
    Break,
}

fn normalize_block(block: Block) -> Result<Option<Block>, CollabError> {
    match block {
        Block::Paragraph { children } => {
            let children = trim_edge_breaks(normalize_inlines(children)?);
            if children.is_empty() {
                Ok(None)
            } else {
                Ok(Some(Block::Paragraph { children }))
            }
        }
        Block::Heading { level, children } => {
            if !(1..=6).contains(&level) {
                return Err(CollabError::InvalidDocument(format!(
                    "heading level {level} is outside 1..=6"
                )));
            }
            let children = normalize_inlines(children)?;
            let children = replace_breaks_with_space(children);
            Ok(Some(Block::Heading { level, children }))
        }
        Block::BulletList { items } => {
            let items = normalize_items(items)?;
            if items.is_empty() {
                Ok(None)
            } else {
                Ok(Some(Block::BulletList { items }))
            }
        }
        Block::OrderedList { start, items } => {
            let items = normalize_items(items)?;
            if items.is_empty() {
                Ok(None)
            } else {
                Ok(Some(Block::OrderedList { start, items }))
            }
        }
        Block::CodeBlock { language, code } => {
            let language = normalize_language(language)?;
            let code = normalize_newlines(&code);
            Ok(Some(Block::CodeBlock { language, code }))
        }
        Block::BlockQuote { children } => {
            let children = normalize_blocks(children)?;
            if children.is_empty() {
                Ok(None)
            } else {
                Ok(Some(Block::BlockQuote { children }))
            }
        }
        Block::ThematicBreak => Ok(Some(Block::ThematicBreak)),
    }
}

fn normalize_blocks(blocks: Vec<Block>) -> Result<Vec<Block>, CollabError> {
    let mut out = Vec::with_capacity(blocks.len());
    for block in blocks {
        if let Some(block) = normalize_block(block)? {
            out.push(block);
        }
    }
    Ok(out)
}

fn normalize_items(items: Vec<ListItem>) -> Result<Vec<ListItem>, CollabError> {
    let mut out = Vec::with_capacity(items.len());
    for item in items {
        let children = normalize_blocks(item.children)?;
        if !children.is_empty() {
            out.push(ListItem { children });
        }
    }
    Ok(out)
}

fn normalize_language(language: Option<String>) -> Result<Option<String>, CollabError> {
    let Some(language) = language else {
        return Ok(None);
    };
    let language = language.trim();
    if language.is_empty() {
        return Ok(None);
    }
    if language.chars().any(char::is_whitespace) || language.contains('`') {
        return Err(CollabError::InvalidDocument(format!(
            "code block language {language:?} must be a single token without backticks"
        )));
    }
    Ok(Some(language.to_string()))
}

fn normalize_inlines(inlines: Vec<Inline>) -> Result<Vec<Inline>, CollabError> {
    let mut out = Vec::new();
    for inline in inlines {
        match inline {
            Inline::Text { text } => {
                let text = normalize_newlines(&text);
                let mut first = true;
                for part in text.split('\n') {
                    if !first {
                        push_inline(&mut out, Inline::Break);
                    }
                    first = false;
                    if !part.is_empty() {
                        push_inline(
                            &mut out,
                            Inline::Text {
                                text: part.to_string(),
                            },
                        );
                    }
                }
            }
            Inline::Strong { children } => {
                let children = normalize_inlines(children)?;
                if !children.is_empty() {
                    push_inline(&mut out, Inline::Strong { children });
                }
            }
            Inline::Emphasis { children } => {
                let children = normalize_inlines(children)?;
                if !children.is_empty() {
                    push_inline(&mut out, Inline::Emphasis { children });
                }
            }
            Inline::Strikethrough { children } => {
                let children = normalize_inlines(children)?;
                if !children.is_empty() {
                    push_inline(&mut out, Inline::Strikethrough { children });
                }
            }
            Inline::Code { text } => {
                if text.is_empty() {
                    return Err(CollabError::InvalidDocument(
                        "inline code node cannot be empty".to_string(),
                    ));
                }
                let text = normalize_newlines(&text).replace('\n', " ");
                push_inline(&mut out, Inline::Code { text });
            }
            Inline::Link {
                href,
                title,
                children,
            } => {
                if href.chars().any(|c| c.is_whitespace() || c.is_control()) {
                    return Err(CollabError::InvalidDocument(format!(
                        "link href {href:?} must not contain whitespace or control characters"
                    )));
                }
                let title = title.filter(|title| !title.is_empty());
                if let Some(title) = &title {
                    if title.chars().any(|c| c == '\n' || c == '\r') {
                        return Err(CollabError::InvalidDocument(
                            "link title must not contain line breaks".to_string(),
                        ));
                    }
                }
                let children = normalize_inlines(children)?;
                push_inline(
                    &mut out,
                    Inline::Link {
                        href,
                        title,
                        children,
                    },
                );
            }
            Inline::Break => push_inline(&mut out, Inline::Break),
        }
    }
    Ok(out)
}

fn push_inline(out: &mut Vec<Inline>, inline: Inline) {
    match inline {
        Inline::Text { text } if text.is_empty() => {}
        Inline::Text { text } => {
            if let Some(Inline::Text { text: previous }) = out.last_mut() {
                previous.push_str(&text);
            } else {
                out.push(Inline::Text { text });
            }
        }
        other => out.push(other),
    }
}

fn trim_edge_breaks(inlines: Vec<Inline>) -> Vec<Inline> {
    let start = inlines
        .iter()
        .position(|inline| !matches!(inline, Inline::Break))
        .unwrap_or(inlines.len());
    let end = inlines
        .iter()
        .rposition(|inline| !matches!(inline, Inline::Break))
        .map_or(start, |index| index + 1);
    inlines[start..end].to_vec()
}

fn replace_breaks_with_space(inlines: Vec<Inline>) -> Vec<Inline> {
    let mut out = Vec::new();
    for inline in inlines {
        match inline {
            Inline::Break => push_inline(
                &mut out,
                Inline::Text {
                    text: " ".to_string(),
                },
            ),
            Inline::Strong { children } => push_inline(
                &mut out,
                Inline::Strong {
                    children: replace_breaks_with_space(children),
                },
            ),
            Inline::Emphasis { children } => push_inline(
                &mut out,
                Inline::Emphasis {
                    children: replace_breaks_with_space(children),
                },
            ),
            Inline::Strikethrough { children } => push_inline(
                &mut out,
                Inline::Strikethrough {
                    children: replace_breaks_with_space(children),
                },
            ),
            Inline::Link {
                href,
                title,
                children,
            } => push_inline(
                &mut out,
                Inline::Link {
                    href,
                    title,
                    children: replace_breaks_with_space(children),
                },
            ),
            other => push_inline(&mut out, other),
        }
    }
    out
}

fn normalize_newlines(text: &str) -> String {
    text.replace("\r\n", "\n").replace('\r', "\n")
}
