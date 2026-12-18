mod common;

use std::io::Cursor;

use lobe_parse::{
    parse, parse_and_chunk, parse_by_filename, parse_by_filename_with_options, parse_reader,
    parse_with_options, ChunkOptions, Format, Location, ParseError, ParseOptions, ZipLimits,
};

#[test]
fn format_resolution_and_unsupported_filename() {
    assert_eq!(Format::from_filename("Report.PDF"), Some(Format::Pdf));
    assert_eq!(Format::from_filename("dir/a.DOCX"), Some(Format::Docx));
    assert_eq!(Format::from_filename("book.xlsx"), Some(Format::Xlsx));
    assert_eq!(Format::from_filename("deck.pptx"), Some(Format::Pptx));
    assert_eq!(Format::from_filename("book.epub"), Some(Format::Epub));
    assert_eq!(Format::from_filename("page.htm"), Some(Format::Html));
    assert_eq!(Format::from_filename("notes.mdx"), Some(Format::Markdown));
    assert_eq!(Format::from_filename("notes.txt"), Some(Format::Text));
    assert_eq!(Format::from_filename("photo.png"), None);

    let error = parse_by_filename("photo.png", b"data").unwrap_err();
    assert!(matches!(error, ParseError::UnsupportedFormat(_)));

    let error = parse_by_filename_with_options("no-extension", b"data", &ParseOptions::default())
        .unwrap_err();
    assert!(matches!(error, ParseError::UnsupportedFormat(_)));
}

#[test]
fn pdf_extracts_pages_and_chunk_provenance() {
    let bytes = common::build_pdf(
        &["First page title\nFirst page body", "Second page body"],
        false,
    );
    let document = parse(Format::Pdf, &bytes).expect("pdf parses");
    assert_eq!(document.blocks.len(), 2);
    assert_eq!(document.blocks[0].location, Location::PdfPage(1));
    assert_eq!(document.blocks[1].location, Location::PdfPage(2));
    assert_eq!(document.blocks[0].text, "First page title\nFirst page body");
    assert_eq!(document.blocks[1].text, "Second page body");

    let parsed = parse_and_chunk(Format::Pdf, &bytes, &ChunkOptions::default()).unwrap();
    assert_eq!(parsed.chunks.len(), 2);
    assert_eq!(parsed.chunks[0].index, 0);
    assert_eq!(parsed.chunks[1].index, 1);
    assert_eq!(parsed.chunks[0].location, Location::PdfPage(1));
    assert_eq!(parsed.chunks[1].location, Location::PdfPage(2));
    assert!(parsed.chunks[0].heading_path.is_empty());
    for chunk in &parsed.chunks {
        assert_eq!(chunk.char_count, chunk.text.chars().count());
        assert_eq!(chunk.byte_count, chunk.text.len());
    }
}

#[test]
fn pdf_encrypted_and_corrupt_inputs_return_errors() {
    let encrypted = common::build_pdf(&["secret"], true);
    let error = parse(Format::Pdf, &encrypted).unwrap_err();
    assert!(matches!(error, ParseError::Encrypted(_)), "{error:?}");

    let corrupt = parse(Format::Pdf, b"%PDF-1.4\nthis is not a valid pdf body").unwrap_err();
    assert!(matches!(corrupt, ParseError::Corrupt { .. }), "{corrupt:?}");

    let random = parse(Format::Pdf, &[0, 1, 2, 3, 4]).unwrap_err();
    assert!(matches!(random, ParseError::Corrupt { .. }), "{random:?}");
}

#[test]
fn docx_extracts_paragraphs_tables_and_headings() {
    let bytes = common::docx_fixture();
    let document = parse(Format::Docx, &bytes).expect("docx parses");
    assert_eq!(document.blocks.len(), 2);
    assert_eq!(document.blocks[0].heading_path, vec!["Project Plan"]);
    assert_eq!(
        document.blocks[0].text,
        "Project Plan\nIntro paragraph with\ttab."
    );
    assert_eq!(
        document.blocks[1].heading_path,
        vec!["Project Plan", "Tasks"]
    );
    assert_eq!(
        document.blocks[1].text,
        "Tasks\nFirst task\nName | Owner\nParse | Rust"
    );
    assert_eq!(document.blocks[0].location, Location::None);

    let parsed = parse_and_chunk(Format::Docx, &bytes, &ChunkOptions::default()).unwrap();
    assert_eq!(parsed.chunks.len(), 2);
    assert_eq!(parsed.chunks[1].heading_path, vec!["Project Plan", "Tasks"]);
    assert_eq!(parsed.chunks[0].index, 0);
    assert_eq!(parsed.chunks[1].index, 1);
}

#[test]
fn xlsx_extracts_rows_with_sheet_and_row_locations() {
    let bytes = common::xlsx_fixture();
    let document = parse(Format::Xlsx, &bytes).expect("xlsx parses");
    assert_eq!(document.blocks.len(), 4);

    assert_eq!(
        document.blocks[0].location,
        Location::XlsxSheet {
            name: "Pricing".to_owned(),
            row: Some(2),
        }
    );
    assert_eq!(document.blocks[0].text, "Plan: Basic\nDiscount: 10%");

    assert_eq!(document.blocks[1].text, "Plan: Pro\nDiscount: 20");
    assert_eq!(
        document.blocks[1].location,
        Location::XlsxSheet {
            name: "Pricing".to_owned(),
            row: Some(4),
        }
    );

    assert_eq!(
        document.blocks[2].text,
        "Owner: Alice\nSigned: 2026-10-07\ncolumn 4: Extra"
    );
    assert_eq!(
        document.blocks[2].location,
        Location::XlsxSheet {
            name: "Notes".to_owned(),
            row: Some(3),
        }
    );

    assert_eq!(document.blocks[3].text, "Key | Value");
    assert_eq!(
        document.blocks[3].location,
        Location::XlsxSheet {
            name: "Meta".to_owned(),
            row: Some(5),
        }
    );

    let parsed = parse_and_chunk(Format::Xlsx, &bytes, &ChunkOptions::default()).unwrap();
    assert_eq!(parsed.chunks.len(), 4);
    assert_eq!(
        parsed.chunks[0].location,
        Location::XlsxSheet {
            name: "Pricing".to_owned(),
            row: Some(2),
        }
    );
}

#[test]
fn pptx_extracts_slides_in_numeric_order() {
    let bytes = common::pptx_fixture();
    let document = parse(Format::Pptx, &bytes).expect("pptx parses");
    assert_eq!(document.blocks.len(), 3);
    assert_eq!(document.blocks[0].location, Location::PptxSlide(1));
    assert_eq!(document.blocks[0].text, "Slide One\nFirst slide body");
    assert_eq!(document.blocks[1].location, Location::PptxSlide(2));
    assert_eq!(document.blocks[1].text, "Slide Two");
    assert_eq!(document.blocks[2].location, Location::PptxSlide(10));
    assert_eq!(document.blocks[2].text, "Slide Ten\nTenth slide body");

    let parsed = parse_and_chunk(Format::Pptx, &bytes, &ChunkOptions::default()).unwrap();
    let locations: Vec<_> = parsed.chunks.iter().map(|c| c.location.clone()).collect();
    assert_eq!(
        locations,
        vec![
            Location::PptxSlide(1),
            Location::PptxSlide(2),
            Location::PptxSlide(10)
        ]
    );
}

#[test]
fn epub_follows_spine_order_and_skips_head_script_style() {
    let bytes = common::epub_fixture();
    let document = parse(Format::Epub, &bytes).expect("epub parses");
    assert_eq!(document.blocks.len(), 3);

    assert_eq!(
        document.blocks[0].location,
        Location::EpubChapter {
            index: 1,
            title: Some("Chapter One".to_owned()),
        }
    );
    assert_eq!(document.blocks[0].heading_path, vec!["Chapter One"]);
    assert_eq!(document.blocks[0].text, "# Chapter One\nHello & welcome.");

    assert_eq!(
        document.blocks[1].location,
        Location::EpubChapter {
            index: 2,
            title: Some("Section A".to_owned()),
        }
    );
    assert_eq!(document.blocks[1].heading_path, vec!["Section A"]);
    assert_eq!(
        document.blocks[1].text,
        "## Section A\nSecond chapter text."
    );
    assert_eq!(document.blocks[2].heading_path, vec!["Section B"]);
    assert_eq!(document.blocks[2].text, "## Section B\nMore text.");

    let combined: String = document
        .blocks
        .iter()
        .map(|block| block.text.as_str())
        .collect::<Vec<_>>()
        .join("\n");
    assert!(!combined.contains("Hidden chapter title"));
    assert!(!combined.contains("bad()"));
    assert!(!combined.contains("color:red"));
}

#[test]
fn html_extracts_heading_structure_and_drops_script_style() {
    let input = r#"<!doctype html>
<html>
  <head>
    <title>Hidden title</title>
    <style>body { color: red; }</style>
    <script>alert('nope')</script>
  </head>
  <body>
    <nav>Menu</nav>
    <h1>Guide</h1>
    <p>Intro <strong>bold</strong> &amp; text</p>
    <h2>Steps</h2>
    <ul><li>One</li><li>Two</li></ul>
  </body>
</html>"#;
    let document = parse(Format::Html, input.as_bytes()).expect("html parses");
    assert_eq!(document.blocks.len(), 3);
    assert_eq!(document.blocks[0].text, "Menu");
    assert!(document.blocks[0].heading_path.is_empty());
    assert_eq!(document.blocks[1].heading_path, vec!["Guide"]);
    assert_eq!(document.blocks[1].text, "# Guide\nIntro bold & text");
    assert_eq!(document.blocks[2].heading_path, vec!["Guide", "Steps"]);
    assert_eq!(document.blocks[2].text, "## Steps\nOne\nTwo");

    let combined = document
        .blocks
        .iter()
        .map(|block| block.text.as_str())
        .collect::<Vec<_>>()
        .join("\n");
    assert!(!combined.contains("Hidden title"));
    assert!(!combined.contains("nope"));
    assert!(!combined.contains("color: red"));
}

#[test]
fn markdown_preserves_heading_paths_and_code_fences() {
    let input = "# Guide\n\nIntro text.\n\n## Install\n\nRun `cargo`.\n\n```rust\n# not a heading inside fence\nlet x = 1;\n```\n\n## Usage\n\nUse it.\n";
    let document = parse(Format::Markdown, input.as_bytes()).expect("markdown parses");
    assert_eq!(document.blocks.len(), 3);

    assert_eq!(document.blocks[0].heading_path, vec!["Guide"]);
    assert_eq!(document.blocks[0].text, "# Guide\nIntro text.");
    assert_eq!(document.blocks[0].start_line, Some(1));

    assert_eq!(document.blocks[1].heading_path, vec!["Guide", "Install"]);
    assert!(document.blocks[1]
        .text
        .contains("# not a heading inside fence"));
    assert_eq!(document.blocks[1].start_line, Some(5));

    assert_eq!(document.blocks[2].heading_path, vec!["Guide", "Usage"]);
    assert_eq!(document.blocks[2].text, "## Usage\nUse it.");
    assert_eq!(document.blocks[2].start_line, Some(14));

    let parsed =
        parse_and_chunk(Format::Markdown, input.as_bytes(), &ChunkOptions::default()).unwrap();
    assert_eq!(parsed.chunks.len(), 3);
    assert_eq!(parsed.chunks[0].heading_path, vec!["Guide"]);
    assert_eq!(parsed.chunks[1].heading_path, vec!["Guide", "Install"]);
    assert_eq!(parsed.chunks[2].heading_path, vec!["Guide", "Usage"]);
    assert_eq!(parsed.chunks[0].line_start, Some(1));
    assert_eq!(parsed.chunks[2].line_start, Some(14));
}

#[test]
fn text_decodes_utf8_bom_utf16_and_counts_chars_and_bytes() {
    let mut utf8_bom = vec![0xEF, 0xBB, 0xBF];
    utf8_bom.extend_from_slice("Hello 世界".as_bytes());
    let document = parse(Format::Text, &utf8_bom).expect("utf8 bom");
    assert_eq!(document.blocks[0].text, "Hello 世界");

    let utf16le: Vec<u8> = "你好世界"
        .encode_utf16()
        .flat_map(|unit| unit.to_le_bytes())
        .collect();
    let mut with_le_bom = vec![0xFF, 0xFE];
    with_le_bom.extend_from_slice(&utf16le);
    let document = parse(Format::Text, &with_le_bom).expect("utf16le bom");
    assert_eq!(document.blocks[0].text, "你好世界");

    let utf16be: Vec<u8> = "你好世界"
        .encode_utf16()
        .flat_map(|unit| unit.to_be_bytes())
        .collect();
    let mut with_be_bom = vec![0xFE, 0xFF];
    with_be_bom.extend_from_slice(&utf16be);
    let document = parse(Format::Text, &with_be_bom).expect("utf16be bom");
    assert_eq!(document.blocks[0].text, "你好世界");

    let utf16le_no_bom: Vec<u8> = "hello world!"
        .encode_utf16()
        .flat_map(|unit| unit.to_le_bytes())
        .collect();
    let document = parse(Format::Text, &utf16le_no_bom).expect("utf16le heuristic");
    assert_eq!(document.blocks[0].text, "hello world!");

    let parsed = parse_and_chunk(Format::Text, "你好🙂".as_bytes(), &ChunkOptions::default())
        .expect("text chunks");
    assert_eq!(parsed.chunks.len(), 1);
    assert_eq!(parsed.chunks[0].text, "你好🙂");
    assert_eq!(parsed.chunks[0].char_count, 3);
    assert_eq!(parsed.chunks[0].byte_count, 10);
}

#[test]
fn empty_and_whitespace_documents_are_rejected() {
    assert!(matches!(
        parse(Format::Text, b""),
        Err(ParseError::EmptyDocument)
    ));
    assert!(matches!(
        parse(Format::Text, b"   \n\t "),
        Err(ParseError::EmptyDocument)
    ));
    assert!(matches!(
        parse(Format::Markdown, b"\n  \n"),
        Err(ParseError::EmptyDocument)
    ));
    assert!(matches!(
        parse(Format::Html, b"<html><head></head><body>   </body></html>"),
        Err(ParseError::EmptyDocument)
    ));
    let empty_pdf = common::build_pdf(&[], false);
    assert!(matches!(
        parse(Format::Pdf, &empty_pdf),
        Err(ParseError::EmptyDocument)
    ));
}

#[test]
fn reader_enforces_max_bytes_and_supports_streaming() {
    let options = ParseOptions {
        max_bytes: 8,
        ..ParseOptions::default()
    };
    let error =
        parse_reader(Format::Text, Cursor::new(b"123456789".to_vec()), &options).unwrap_err();
    assert!(
        matches!(
            error,
            ParseError::InputTooLarge {
                actual: 9,
                limit: 8
            }
        ),
        "{error:?}"
    );

    let from_reader =
        parse_reader(Format::Text, Cursor::new(b"12345678".to_vec()), &options).unwrap();
    assert_eq!(from_reader.blocks[0].text, "12345678");

    let error = parse_with_options(Format::Text, b"123456789", &options).unwrap_err();
    assert!(matches!(
        error,
        ParseError::InputTooLarge {
            actual: 9,
            limit: 8
        }
    ));
}

#[test]
fn zip_budget_rejects_entries_and_entry_sizes() {
    let bytes = common::docx_fixture();

    let options = ParseOptions {
        zip_limits: ZipLimits {
            max_entries: 2,
            ..ZipLimits::default()
        },
        ..ParseOptions::default()
    };
    let error = parse_with_options(Format::Docx, &bytes, &options).unwrap_err();
    assert!(
        matches!(
            error,
            ParseError::ArchiveLimit {
                kind: "entries",
                limit: 2,
                actual: 3
            }
        ),
        "{error:?}"
    );

    let options = ParseOptions {
        zip_limits: ZipLimits {
            max_entry_bytes: 10,
            ..ZipLimits::default()
        },
        ..ParseOptions::default()
    };
    let error = parse_with_options(Format::Docx, &bytes, &options).unwrap_err();
    assert!(
        matches!(
            error,
            ParseError::ArchiveLimit {
                kind: "entry-bytes",
                ..
            }
        ),
        "{error:?}"
    );

    let options = ParseOptions {
        zip_limits: ZipLimits {
            max_total_bytes: 10,
            ..ZipLimits::default()
        },
        ..ParseOptions::default()
    };
    let error = parse_with_options(Format::Docx, &bytes, &options).unwrap_err();
    assert!(
        matches!(
            error,
            ParseError::ArchiveLimit {
                kind: "total-bytes",
                ..
            }
        ),
        "{error:?}"
    );
}

#[test]
fn corrupt_and_malformed_inputs_return_errors_without_panicking() {
    for format in [Format::Docx, Format::Xlsx, Format::Pptx, Format::Epub] {
        let error = parse(format, b"not a zip archive").unwrap_err();
        assert!(
            matches!(error, ParseError::Corrupt { .. }),
            "{format}: {error:?}"
        );
    }

    let missing_document = common::build_zip(&[("word/other.xml", "<x/>")]);
    let error = parse(Format::Docx, &missing_document).unwrap_err();
    assert!(matches!(error, ParseError::Corrupt { .. }), "{error:?}");

    let missing_workbook = common::build_zip(&[("xl/other.xml", "<x/>")]);
    let error = parse(Format::Xlsx, &missing_workbook).unwrap_err();
    assert!(matches!(error, ParseError::Corrupt { .. }), "{error:?}");

    let missing_container = common::build_zip(&[("mimetype", "application/epub+zip")]);
    let error = parse(Format::Epub, &missing_container).unwrap_err();
    assert!(matches!(error, ParseError::Corrupt { .. }), "{error:?}");

    let broken_slide = common::build_zip(&[("ppt/slides/slide1.xml", "<p:sld><a:p></a:p></p:sld")]);
    let error = parse(Format::Pptx, &broken_slide).unwrap_err();
    assert!(matches!(error, ParseError::Corrupt { .. }), "{error:?}");

    let broken_document =
        common::build_zip(&[("word/document.xml", "<w:document><w:body></w:document>")]);
    let error = parse(Format::Docx, &broken_document).unwrap_err();
    assert!(matches!(error, ParseError::Corrupt { .. }), "{error:?}");
}
