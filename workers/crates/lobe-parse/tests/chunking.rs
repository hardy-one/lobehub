use lobe_parse::{
    chunk_document, parse_and_chunk, Block, ChunkOptions, Document, Format, Location, ParseError,
};

fn text_document(text: &str) -> Document {
    Document {
        format: Format::Text,
        blocks: vec![Block {
            text: text.to_owned(),
            heading_path: Vec::new(),
            location: Location::None,
            start_line: Some(1),
        }],
    }
}

#[test]
fn chunking_is_deterministic_and_reports_counts() {
    let markdown = b"# Title\n\nparagraph text. ".repeat(20);
    let options = ChunkOptions {
        max_chars: 120,
        overlap_chars: 20,
        min_chars: 0,
    };
    let first = parse_and_chunk(Format::Markdown, &markdown, &options).unwrap();
    let second = parse_and_chunk(Format::Markdown, &markdown, &options).unwrap();
    assert_eq!(first, second);
    assert!(first.chunks.len() > 1);

    for (expected_index, chunk) in first.chunks.iter().enumerate() {
        assert_eq!(chunk.index, expected_index);
        assert_eq!(chunk.char_count, chunk.text.chars().count());
        assert_eq!(chunk.byte_count, chunk.text.len());
        assert_eq!(chunk.heading_path, vec!["Title"]);
        assert!(chunk.char_count <= options.max_chars);
    }
}

#[test]
fn chunking_overlaps_adjacent_chunks() {
    let text = "alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu";
    let document = text_document(text);
    let options = ChunkOptions {
        max_chars: 25,
        overlap_chars: 10,
        min_chars: 0,
    };
    let chunks = chunk_document(&document, &options).unwrap();
    assert!(chunks.len() > 1);
    for chunk in &chunks {
        assert!(chunk.char_count <= options.max_chars);
        assert_eq!(chunk.char_count, chunk.text.chars().count());
        assert_eq!(chunk.byte_count, chunk.text.len());
    }
    let has_overlap = chunks
        .windows(2)
        .any(|pair| longest_overlap(&pair[0].text, &pair[1].text) > 0);
    assert!(has_overlap, "expected adjacent chunks to share overlap");

    let combined: String = chunks.iter().map(|chunk| chunk.text.as_str()).collect();
    for word in text.split_whitespace() {
        assert!(combined.contains(word), "missing {word}");
    }
}

fn longest_overlap(left: &str, right: &str) -> usize {
    let left_chars: Vec<char> = left.chars().collect();
    let right_chars: Vec<char> = right.chars().collect();
    let mut best = 0;
    for start in 0..left_chars.len() {
        let suffix = &left_chars[start..];
        if suffix.len() > right_chars.len() {
            continue;
        }
        if right_chars.starts_with(suffix) && suffix.len() > best {
            best = suffix.len();
        }
    }
    best
}

#[test]
fn min_chars_merges_short_trailing_chunks_without_dropping_content() {
    let text = "aaaa bbbb cccc dddd eeee ffff";
    let document = text_document(text);

    let raw = chunk_document(
        &document,
        &ChunkOptions {
            max_chars: 22,
            overlap_chars: 0,
            min_chars: 0,
        },
    )
    .unwrap();
    assert_eq!(raw.len(), 2);
    assert!(raw[1].char_count < 10);

    let merged = chunk_document(
        &document,
        &ChunkOptions {
            max_chars: 22,
            overlap_chars: 0,
            min_chars: 10,
        },
    )
    .unwrap();
    assert_eq!(merged.len(), 1);
    assert!(merged[0].text.contains("aaaa"));
    assert!(merged[0].text.contains("ffff"));
    for word in text.split_whitespace() {
        assert!(merged[0].text.contains(word));
    }
}

#[test]
fn line_spans_are_tracked_per_chunk() {
    let document = text_document("line1\nline2\nline3\nline4\nline5\nline6");
    let chunks = chunk_document(
        &document,
        &ChunkOptions {
            max_chars: 11,
            overlap_chars: 0,
            min_chars: 0,
        },
    )
    .unwrap();
    assert_eq!(chunks.len(), 3);
    assert_eq!(chunks[0].text, "line1\nline2");
    assert_eq!(
        (chunks[0].line_start, chunks[0].line_end),
        (Some(1), Some(2))
    );
    assert_eq!(chunks[1].text, "line3\nline4");
    assert_eq!(
        (chunks[1].line_start, chunks[1].line_end),
        (Some(3), Some(4))
    );
    assert_eq!(chunks[2].text, "line5\nline6");
    assert_eq!(
        (chunks[2].line_start, chunks[2].line_end),
        (Some(5), Some(6))
    );
}

#[test]
fn invalid_chunk_options_are_rejected() {
    let document = text_document("some text");
    let error = chunk_document(
        &document,
        &ChunkOptions {
            max_chars: 0,
            overlap_chars: 0,
            min_chars: 0,
        },
    )
    .unwrap_err();
    assert!(matches!(error, ParseError::InvalidChunkOptions(_)));

    let error = chunk_document(
        &document,
        &ChunkOptions {
            max_chars: 10,
            overlap_chars: 10,
            min_chars: 0,
        },
    )
    .unwrap_err();
    assert!(matches!(error, ParseError::InvalidChunkOptions(_)));

    let error = chunk_document(
        &document,
        &ChunkOptions {
            max_chars: 10,
            overlap_chars: 2,
            min_chars: 11,
        },
    )
    .unwrap_err();
    assert!(matches!(error, ParseError::InvalidChunkOptions(_)));
}
