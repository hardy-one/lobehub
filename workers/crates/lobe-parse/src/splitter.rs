use crate::text::char_len;

/// Same default recursive separators as the baseline `DEFAULT_SEPARATORS`
/// (`src/libs/document-loaders/splitter/separators.ts:43`).
pub(crate) const DEFAULT_SEPARATORS: &[&str] = &["\n\n", "\n", " ", ""];

/// Same Markdown separators as the baseline `MARKDOWN_SEPARATORS`
/// (`src/libs/document-loaders/splitter/separators.ts:45-61`).
pub(crate) const MARKDOWN_SEPARATORS: &[&str] = &[
    "\n## ",
    "\n### ",
    "\n#### ",
    "\n##### ",
    "\n###### ",
    "```\n\n",
    "\n\n***\n\n",
    "\n\n---\n\n",
    "\n\n___\n\n",
    "\n\n",
    "\n",
    " ",
    "",
];

/// Split text with the baseline LangChain-style recursive separator algorithm
/// (`src/libs/document-loaders/splitter/index.ts:21-129`).
///
/// Lengths are measured in Unicode scalar values.
pub(crate) fn split_text(
    text: &str,
    separators: &[&str],
    max_chars: usize,
    overlap_chars: usize,
) -> Vec<String> {
    if text.is_empty() {
        return Vec::new();
    }

    let mut separator = "";
    let mut new_separators: &[&str] = &[];
    for (i, candidate) in separators.iter().enumerate() {
        if candidate.is_empty() {
            separator = "";
            new_separators = &[];
            break;
        }
        if text.contains(*candidate) {
            separator = candidate;
            new_separators = &separators[i + 1..];
            break;
        }
    }

    let splits: Vec<String> = if separator.is_empty() {
        text.chars().map(|ch| ch.to_string()).collect()
    } else {
        text.split(separator).map(str::to_owned).collect()
    };

    let mut good_splits: Vec<String> = Vec::new();
    let mut final_chunks: Vec<String> = Vec::new();

    for split in splits {
        let length = char_len(&split);
        if length < max_chars {
            good_splits.push(split);
        } else {
            if !good_splits.is_empty() {
                final_chunks.extend(merge_splits(
                    &good_splits,
                    separator,
                    max_chars,
                    overlap_chars,
                ));
                good_splits.clear();
            }
            if new_separators.is_empty() {
                final_chunks.push(split);
            } else {
                final_chunks.extend(split_text(&split, new_separators, max_chars, overlap_chars));
            }
        }
    }

    if !good_splits.is_empty() {
        final_chunks.extend(merge_splits(
            &good_splits,
            separator,
            max_chars,
            overlap_chars,
        ));
    }

    final_chunks
}

fn merge_splits(
    splits: &[String],
    separator: &str,
    max_chars: usize,
    overlap_chars: usize,
) -> Vec<String> {
    let separator_len = char_len(separator);
    let mut chunks = Vec::new();
    let mut current: Vec<&str> = Vec::new();
    let mut total = 0usize;

    for split in splits {
        let length = char_len(split);
        let sep_len = if current.is_empty() { 0 } else { separator_len };

        if total + length + sep_len > max_chars && !current.is_empty() {
            let chunk = current.join(separator);
            if !chunk.is_empty() {
                chunks.push(chunk);
            }

            while total > overlap_chars || (total + length + separator_len > max_chars && total > 0)
            {
                if current.is_empty() {
                    break;
                }
                let removed = current.remove(0);
                total -= char_len(removed);
                if !current.is_empty() {
                    total = total.saturating_sub(separator_len);
                }
            }
        }

        current.push(split);
        total += length;
        if current.len() > 1 {
            total += separator_len;
        }
    }

    if !current.is_empty() {
        let last = current.join(separator);
        if !last.is_empty() {
            chunks.push(last);
        }
    }

    chunks
}

/// Merge adjacent chunks that fall below `min_chars` into their neighbour.
///
/// Content is never dropped. With the default `min_chars = 0` this is a no-op;
/// when enabled, a chunk shorter than `min_chars` is merged (deduplicating its
/// overlap) into the previous chunk, which may make that chunk slightly exceed
/// `max_chars` rather than leaving a tiny tail.
pub(crate) fn apply_min_chars(
    chunks: Vec<String>,
    min_chars: usize,
    overlap_chars: usize,
) -> Vec<String> {
    if min_chars == 0 {
        return chunks;
    }

    let mut merged: Vec<String> = Vec::new();
    for chunk in chunks {
        if chunk.is_empty() {
            continue;
        }
        if let Some(last) = merged.last() {
            let last_len = char_len(last);
            let chunk_len = char_len(&chunk);
            if last_len < min_chars || chunk_len < min_chars {
                let candidate = merge_overlapping(last, &chunk, overlap_chars);
                if let Some(slot) = merged.last_mut() {
                    *slot = candidate;
                }
                continue;
            }
        }
        merged.push(chunk);
    }
    merged
}

fn merge_overlapping(left: &str, right: &str, overlap_chars: usize) -> String {
    let left_chars: Vec<char> = left.chars().collect();
    let right_chars: Vec<char> = right.chars().collect();
    let max_overlap = overlap_chars.min(left_chars.len()).min(right_chars.len());
    let mut overlap = 0usize;
    for size in (1..=max_overlap).rev() {
        if left_chars[left_chars.len() - size..] == right_chars[..size] {
            overlap = size;
            break;
        }
    }
    let mut out = left.to_owned();
    out.extend(&right_chars[overlap..]);
    out
}

/// Locate each chunk in the source block text and return 1-based line spans,
/// mirroring `createDocuments` in the baseline splitter
/// (`src/libs/document-loaders/splitter/index.ts:131-170`).
pub(crate) fn locate_lines(
    text: &str,
    chunks: &[String],
    block_start_line: Option<u32>,
) -> Vec<Option<(u32, u32)>> {
    let Some(base_line) = block_start_line else {
        return vec![None; chunks.len()];
    };

    let mut spans = Vec::with_capacity(chunks.len());
    let mut search_from = 0usize;
    let mut cursor_byte = 0usize;
    let mut cursor_line = base_line;

    for chunk in chunks {
        let found = if search_from <= text.len() {
            text[search_from..]
                .find(chunk.as_str())
                .map(|offset| offset + search_from)
        } else {
            None
        };
        let Some(index) = found else {
            spans.push(None);
            continue;
        };
        if index >= cursor_byte {
            cursor_line = cursor_line.saturating_add(
                u32::try_from(crate::text::count_newlines(&text[cursor_byte..index]))
                    .unwrap_or(u32::MAX),
            );
            cursor_byte = index;
        }
        let from = cursor_line;
        let to = from
            .saturating_add(u32::try_from(crate::text::count_newlines(chunk)).unwrap_or(u32::MAX));
        spans.push(Some((from, to)));
        let next_char = text[index..].chars().next().map_or(1, char::len_utf8);
        search_from = index + next_char;
    }

    spans
}
