//! Deterministic corrupted-input corpus across every supported format and the
//! public `lobe-parse` entry points.
//!
//! The corpus is generated from small valid fixtures plus generic mutations
//! (truncation, bit flips, zero/0xFF fills, duplicated bytes, garbage) and
//! format-specific structural damage (zip central-directory damage, duplicate
//! and deeply nested entries, zip entry-count budgets, deeply nested XML/HTML,
//! malformed PDFs, invalid UTF-8 / UTF-16 text).
//!
//! Every call runs with a wall-clock budget and `catch_unwind`; a panic,
//! timeout, or leaked worker thread fails the test with the replay seed and
//! case index. The input hash and a dump of the failing sample are written for
//! offline replay.

mod common;

use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::sync::mpsc;
use std::thread;
use std::time::{Duration, Instant};

use lobe_parse::{
    chunk_document, parse, parse_and_chunk, parse_by_filename, Block, ChunkOptions, Document,
    Format, Location, ParseError,
};

/// Fixed default seed. Override with `LOBE_FUZZ_SEED` (decimal or `0x` hex).
const DEFAULT_SEED: u64 = 0x4C4F_4245_5F46_555A; // "LOBE_FUZ"
/// Per-call wall-clock budget for the small corrupted corpus.
const CASE_TIME_BUDGET: Duration = Duration::from_secs(2);
const FORMATS: [Format; 8] = [
    Format::Pdf,
    Format::Docx,
    Format::Xlsx,
    Format::Pptx,
    Format::Epub,
    Format::Html,
    Format::Markdown,
    Format::Text,
];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Entry {
    Parse,
    ParseByFilename,
    ParseAndChunk,
    ChunkDocument,
}

impl Entry {
    const ALL: [Entry; 4] = [
        Entry::Parse,
        Entry::ParseByFilename,
        Entry::ParseAndChunk,
        Entry::ChunkDocument,
    ];

    const fn name(self) -> &'static str {
        match self {
            Self::Parse => "parse",
            Self::ParseByFilename => "parse_by_filename",
            Self::ParseAndChunk => "parse_and_chunk",
            Self::ChunkDocument => "chunk_document",
        }
    }
}

struct Case {
    format: Format,
    filename: &'static str,
    mutation: String,
    bytes: Vec<u8>,
}

struct Rng(u64);

impl Rng {
    fn new(seed: u64) -> Self {
        Self(if seed == 0 {
            0x9E37_79B9_7F4A_7C15
        } else {
            seed
        })
    }

    fn next_u64(&mut self) -> u64 {
        let mut value = self.0;
        value ^= value << 13;
        value ^= value >> 7;
        value ^= value << 17;
        self.0 = value;
        value
    }

    fn next_usize(&mut self, bound: usize) -> usize {
        if bound <= 1 {
            0
        } else {
            (self.next_u64() % bound as u64) as usize
        }
    }

    fn byte(&mut self) -> u8 {
        (self.next_u64() & 0xFF) as u8
    }
}

fn fixture(format: Format) -> Vec<u8> {
    match format {
        Format::Pdf => common::build_pdf(
            &[
                "First page title\nFirst page body",
                "Second page body with more text",
                "Third page",
            ],
            false,
        ),
        Format::Docx => common::docx_fixture(),
        Format::Xlsx => common::xlsx_fixture(),
        Format::Pptx => common::pptx_fixture(),
        Format::Epub => common::epub_fixture(),
        Format::Html => b"<html><body><h1>Title</h1><p>Hello &amp; world</p><script>bad()</script></body></html>".to_vec(),
        Format::Markdown => b"# Title\n\nBody paragraph with **bold** text.\n\n```\n# not a heading\n```\n".to_vec(),
        Format::Text => "Plain text line one\nline two with 中文 and emoji \u{1F600}\n".as_bytes().to_vec(),
    }
}

fn filename(format: Format) -> &'static str {
    match format {
        Format::Pdf => "document.pdf",
        Format::Docx => "document.docx",
        Format::Xlsx => "document.xlsx",
        Format::Pptx => "document.pptx",
        Format::Epub => "book.epub",
        Format::Html => "page.html",
        Format::Markdown => "notes.md",
        Format::Text => "notes.txt",
    }
}

fn zip_bytes(entries: &[(String, Vec<u8>)]) -> Vec<u8> {
    use std::io::{Cursor, Write as _};
    use zip::write::SimpleFileOptions;
    use zip::{CompressionMethod, ZipWriter};

    let mut cursor = Cursor::new(Vec::new());
    {
        let mut writer = ZipWriter::new(&mut cursor);
        let options = SimpleFileOptions::default().compression_method(CompressionMethod::Deflated);
        for (name, content) in entries {
            writer
                .start_file(name.as_str(), options)
                .expect("start zip entry");
            writer.write_all(content).expect("write zip entry");
        }
        writer.finish().expect("finish zip");
    }
    cursor.into_inner()
}
fn crc32(data: &[u8]) -> u32 {
    let mut crc = 0xFFFF_FFFFu32;
    for &byte in data {
        crc ^= u32::from(byte);
        for _ in 0..8 {
            let mask = (crc & 1).wrapping_neg();
            crc = (crc >> 1) ^ (0xEDB8_8320 & mask);
        }
    }
    !crc
}

/// Minimal stored-entry zip writer used to craft archives that `zip::ZipWriter`
/// refuses to create, such as duplicate entry names.
fn raw_zip(entries: &[(&str, &[u8])]) -> Vec<u8> {
    let mut out = Vec::new();
    let mut central = Vec::new();
    for (name, data) in entries {
        let offset = out.len() as u32;
        let name_bytes = name.as_bytes();
        let crc = crc32(data);
        let mut local = Vec::new();
        local.extend_from_slice(&0x0403_4b50u32.to_le_bytes());
        local.extend_from_slice(&20u16.to_le_bytes());
        local.extend_from_slice(&0u16.to_le_bytes());
        local.extend_from_slice(&0u16.to_le_bytes());
        local.extend_from_slice(&0u16.to_le_bytes());
        local.extend_from_slice(&0u16.to_le_bytes());
        local.extend_from_slice(&crc.to_le_bytes());
        local.extend_from_slice(&(data.len() as u32).to_le_bytes());
        local.extend_from_slice(&(data.len() as u32).to_le_bytes());
        local.extend_from_slice(&(name_bytes.len() as u16).to_le_bytes());
        local.extend_from_slice(&0u16.to_le_bytes());
        local.extend_from_slice(name_bytes);
        local.extend_from_slice(data);
        out.extend_from_slice(&local);

        central.extend_from_slice(&0x0201_4b50u32.to_le_bytes());
        central.extend_from_slice(&20u16.to_le_bytes());
        central.extend_from_slice(&20u16.to_le_bytes());
        central.extend_from_slice(&0u16.to_le_bytes());
        central.extend_from_slice(&0u16.to_le_bytes());
        central.extend_from_slice(&0u16.to_le_bytes());
        central.extend_from_slice(&0u16.to_le_bytes());
        central.extend_from_slice(&crc.to_le_bytes());
        central.extend_from_slice(&(data.len() as u32).to_le_bytes());
        central.extend_from_slice(&(data.len() as u32).to_le_bytes());
        central.extend_from_slice(&(name_bytes.len() as u16).to_le_bytes());
        central.extend_from_slice(&0u16.to_le_bytes());
        central.extend_from_slice(&0u16.to_le_bytes());
        central.extend_from_slice(&0u16.to_le_bytes());
        central.extend_from_slice(&0u16.to_le_bytes());
        central.extend_from_slice(&0u32.to_le_bytes());
        central.extend_from_slice(&offset.to_le_bytes());
        central.extend_from_slice(name_bytes);
    }
    let central_offset = out.len() as u32;
    let central_size = central.len() as u32;
    out.extend_from_slice(&central);
    let count = entries.len() as u16;
    out.extend_from_slice(&0x0605_4b50u32.to_le_bytes());
    out.extend_from_slice(&0u16.to_le_bytes());
    out.extend_from_slice(&0u16.to_le_bytes());
    out.extend_from_slice(&count.to_le_bytes());
    out.extend_from_slice(&count.to_le_bytes());
    out.extend_from_slice(&central_size.to_le_bytes());
    out.extend_from_slice(&central_offset.to_le_bytes());
    out.extend_from_slice(&0u16.to_le_bytes());
    out
}

fn deep_zip_fixture(format: Format) -> Option<Vec<u8>> {
    let depth = 2048;
    match format {
        Format::Docx => {
            let mut xml = String::from(
                "<w:document xmlns:w=\"http://schemas.openxmlformats.org/wordprocessingml/2006/main\"><w:body>",
            );
            xml.push_str(&"<w:p>".repeat(depth));
            xml.push_str("<w:r><w:t>deep</w:t></w:r>");
            xml.push_str(&"</w:p>".repeat(depth));
            xml.push_str("</w:body></w:document>");
            Some(zip_bytes(&[(
                "word/document.xml".to_owned(),
                xml.into_bytes(),
            )]))
        }
        Format::Xlsx => {
            let mut xml = String::from("<workbook>");
            xml.push_str(&"<x>".repeat(depth));
            xml.push_str("<sheets><sheet name=\"Deep\" sheetId=\"1\" r:id=\"rId1\"/></sheets>");
            xml.push_str(&"</x>".repeat(depth));
            xml.push_str("</workbook>");
            Some(zip_bytes(&[(
                "xl/workbook.xml".to_owned(),
                xml.into_bytes(),
            )]))
        }
        Format::Pptx => {
            let mut xml = String::from("<p:sld><p:cSld><p:spTree><p:sp><p:txBody>");
            xml.push_str(&"<a:p>".repeat(depth));
            xml.push_str("<a:r><a:t>deep</a:t></a:r>");
            xml.push_str(&"</a:p>".repeat(depth));
            xml.push_str("</p:txBody></p:sp></p:spTree></p:cSld></p:sld>");
            Some(zip_bytes(&[(
                "ppt/slides/slide1.xml".to_owned(),
                xml.into_bytes(),
            )]))
        }
        Format::Epub => {
            let mut xml = String::from("<container>");
            xml.push_str(&"<x>".repeat(depth));
            xml.push_str(
                "<rootfiles><rootfile full-path=\"OEBPS/content.opf\" media-type=\"application/oebps-package+xml\"/></rootfiles>",
            );
            xml.push_str(&"</x>".repeat(depth));
            xml.push_str("</container>");
            Some(zip_bytes(&[(
                "META-INF/container.xml".to_owned(),
                xml.into_bytes(),
            )]))
        }
        _ => None,
    }
}

fn many_zip_entries() -> Vec<u8> {
    let entries: Vec<(String, Vec<u8>)> = (0..6001)
        .map(|index| (format!("entry-{index:05}.txt"), Vec::new()))
        .collect();
    zip_bytes(&entries)
}

fn format_specific(format: Format) -> Vec<(String, Vec<u8>)> {
    let mut cases: Vec<(String, Vec<u8>)> = Vec::new();
    match format {
        Format::Pdf => {
            cases.push(("pdf_header_only".to_owned(), b"%PDF-1.4\n".to_vec()));
            cases.push((
                "pdf_encrypted_set".to_owned(),
                common::build_pdf(&["secret"], true),
            ));
            cases.push((
                "pdf_fake_huge_length".to_owned(),
                b"%PDF-1.4\n1 0 obj\n<< /Length 999999999 >>\nstream\nshort\nendstream\nendobj\n%%EOF\n"
                    .to_vec(),
            ));
            let mut nested = String::from("%PDF-1.4\n1 0 obj\n");
            nested.push_str(&"[".repeat(1024));
            nested.push_str(&"]".repeat(1024));
            nested.push_str("\nendobj\n%%EOF\n");
            cases.push(("pdf_deep_nested_arrays".to_owned(), nested.into_bytes()));
            let mut nulls = fixture(format);
            nulls.extend(std::iter::repeat_n(0u8, 4096));
            cases.push(("pdf_trailing_nulls".to_owned(), nulls));
        }
        Format::Docx | Format::Xlsx | Format::Pptx | Format::Epub => {
            let base = fixture(format);
            let mut zeroed_eocd = base.clone();
            let start = zeroed_eocd.len().saturating_sub(22);
            for byte in &mut zeroed_eocd[start..] {
                *byte = 0;
            }
            cases.push(("zip_zero_eocd".to_owned(), zeroed_eocd));

            let mut zeroed_local_header = base.clone();
            let prefix_len = zeroed_local_header.len().min(4);
            zeroed_local_header[..prefix_len].fill(0);
            cases.push(("zip_zero_local_header".to_owned(), zeroed_local_header));

            let duplicate_name = match format {
                Format::Docx => "word/document.xml",
                Format::Xlsx => "xl/workbook.xml",
                Format::Pptx => "ppt/slides/slide1.xml",
                Format::Epub => "META-INF/container.xml",
                _ => unreachable!(),
            };
            let duplicate = raw_zip(&[(duplicate_name, b"<bad/>"), (duplicate_name, b"<bad/>")]);
            cases.push(("zip_duplicate_entries".to_owned(), duplicate));

            let deep_name = format!("{}{}", "deep/".repeat(256), duplicate_name);
            let deep_path = zip_bytes(&[(deep_name, b"<deep/>".to_vec())]);
            cases.push(("zip_deep_path".to_owned(), deep_path));

            cases.push(("zip_6001_entries".to_owned(), many_zip_entries()));
            if let Some(deep_zip) = deep_zip_fixture(format) {
                cases.push(("zip_deep_xml_nesting".to_owned(), deep_zip));
            }
        }
        Format::Html => {
            let mut deep = "<div>".repeat(5000);
            deep.push_str("deep text");
            deep.push_str(&"</div>".repeat(5000));
            cases.push(("html_deep_nesting".to_owned(), deep.into_bytes()));
            cases.push((
                "html_unterminated_script".to_owned(),
                b"<html><body>before<script>never closed".to_vec(),
            ));
            let mut entities = String::new();
            for index in 0..4096 {
                let _ = write!(entities, "&amp;&#x{index:x};&bogus;");
            }
            cases.push(("html_entity_stress".to_owned(), entities.into_bytes()));
            cases.push((
                "html_invalid_utf8".to_owned(),
                vec![0xFF, 0xFE, 0x80, b'<', b'p', b'>', 0xC3, 0x28],
            ));
            cases.push((
                "html_only_tags".to_owned(),
                b"<html><head></head><body><div><span></span></div></body></html>".to_vec(),
            ));
        }
        Format::Markdown => {
            cases.push((
                "markdown_many_headings".to_owned(),
                "# heading\n".repeat(4096).into_bytes(),
            ));
            cases.push((
                "markdown_unterminated_fence".to_owned(),
                "```\n# hidden heading\nstill in fence"
                    .repeat(512)
                    .into_bytes(),
            ));
            cases.push((
                "markdown_invalid_utf8".to_owned(),
                vec![0xFF, b'#', b' ', 0xC3, 0x28, b'\n', 0x80],
            ));
            cases.push((
                "markdown_long_line".to_owned(),
                "word ".repeat(8192).into_bytes(),
            ));
        }
        Format::Text => {
            cases.push(("text_whitespace_only".to_owned(), b"   \n\t\r\n".to_vec()));
            cases.push((
                "text_utf16le_bom".to_owned(),
                vec![0xFF, 0xFE, b'h', 0, b'i', 0, 0x00, 0xD8],
            ));
            cases.push((
                "text_utf16be_odd".to_owned(),
                vec![0xFE, 0xFF, 0, b'h', 0, b'i', 0, 0],
            ));
            cases.push((
                "text_invalid_utf8".to_owned(),
                vec![0xFF, 0xFE, 0xFD, 0x80, 0xC3],
            ));
            cases.push(("text_nul_dense".to_owned(), vec![0u8; 4096]));
            cases.push(("text_long_line".to_owned(), "x".repeat(8192).into_bytes()));
        }
    }
    cases
}

fn generic_cases(format: Format, rng: &mut Rng) -> Vec<(String, Vec<u8>)> {
    let base = fixture(format);
    let len = base.len();
    let mut cases = Vec::new();

    cases.push(("base".to_owned(), base.clone()));
    cases.push(("empty".to_owned(), Vec::new()));

    let garbage32: Vec<u8> = (0..32).map(|_| rng.byte()).collect();
    cases.push(("garbage_32".to_owned(), garbage32));
    let garbage1024: Vec<u8> = (0..1024).map(|_| rng.byte()).collect();
    cases.push(("garbage_1024".to_owned(), garbage1024));

    let truncations = [
        ("truncate_1", 1usize),
        ("truncate_header", len.min(8)),
        ("truncate_quarter", len / 4),
        ("truncate_half", len / 2),
        ("truncate_minus_1", len.saturating_sub(1)),
        ("truncate_minus_4", len.saturating_sub(4)),
    ];
    for (name, cut) in truncations {
        let cut = cut.min(len);
        cases.push((name.to_owned(), base[..cut].to_vec()));
    }

    cases.push(("all_zero".to_owned(), vec![0u8; len]));
    cases.push(("all_ff".to_owned(), vec![0xFF; len]));
    if len > 0 && len <= 64 * 1024 {
        cases.push(("duplicated".to_owned(), base.repeat(2)));
        let mut prefix_garbage = vec![0xDE, 0xAD, 0xBE, 0xEF];
        prefix_garbage.extend_from_slice(&base[len.min(4)..]);
        cases.push(("prefix_garbage".to_owned(), prefix_garbage));
    }

    let single_flip = [
        ("flip_first", 0usize),
        ("flip_middle", len / 2),
        ("flip_last", len.saturating_sub(1)),
    ];
    for (name, position) in single_flip {
        if position < len {
            let bit = 1u8 << (rng.next_usize(8) as u8);
            let mut mutated = base.clone();
            mutated[position] ^= bit;
            cases.push((name.to_owned(), mutated));
        }
    }

    if len > 0 {
        let mut multi = base.clone();
        for _ in 0..8 {
            let position = rng.next_usize(len);
            let bit = 1u8 << (rng.next_usize(8) as u8);
            multi[position] ^= bit;
        }
        cases.push(("flip_8_random".to_owned(), multi));
    }

    cases
}

fn build_corpus(seed: u64) -> Vec<Case> {
    let mut rng = Rng::new(seed);
    let mut cases = Vec::new();
    for format in FORMATS {
        let mut mutations = generic_cases(format, &mut rng);
        mutations.extend(format_specific(format));
        for (mutation, bytes) in mutations {
            cases.push(Case {
                format,
                filename: filename(format),
                mutation,
                bytes,
            });
        }
    }
    cases
}

fn chunk_options() -> ChunkOptions {
    ChunkOptions {
        max_chars: 64,
        overlap_chars: 8,
        min_chars: 4,
    }
}

fn execute_entry(
    entry: Entry,
    format: Format,
    filename: &str,
    bytes: &[u8],
) -> Result<(), ParseError> {
    let options = chunk_options();
    match entry {
        Entry::Parse => parse(format, bytes).map(|_| ()),
        Entry::ParseByFilename => parse_by_filename(filename, bytes).map(|_| ()),
        Entry::ParseAndChunk => parse_and_chunk(format, bytes, &options).map(|_| ()),
        Entry::ChunkDocument => {
            if let Ok(document) = parse(format, bytes) {
                chunk_document(&document, &options).map(|_| ())?;
            }
            let synthetic = Document {
                format: Format::Text,
                blocks: vec![Block {
                    text: String::from_utf8_lossy(bytes).into_owned(),
                    heading_path: Vec::new(),
                    location: Location::None,
                    start_line: Some(1),
                }],
            };
            chunk_document(&synthetic, &options).map(|_| ())
        }
    }
}

enum Outcome {
    Ok,
    Err(String),
    Panic(String),
    Timeout,
}

fn error_kind(error: &ParseError) -> String {
    match error {
        ParseError::UnsupportedFormat(_) => "UnsupportedFormat",
        ParseError::EmptyDocument => "EmptyDocument",
        ParseError::InputTooLarge { .. } => "InputTooLarge",
        ParseError::Encrypted(_) => "Encrypted",
        ParseError::Corrupt { .. } => "Corrupt",
        ParseError::ArchiveLimit { .. } => "ArchiveLimit",
        ParseError::InvalidChunkOptions(_) => "InvalidChunkOptions",
        ParseError::Io(_) => "Io",
    }
    .to_owned()
}

fn panic_message(payload: &(dyn std::any::Any + Send)) -> String {
    if let Some(message) = payload.downcast_ref::<&str>() {
        (*message).to_owned()
    } else if let Some(message) = payload.downcast_ref::<String>() {
        message.clone()
    } else {
        "unknown panic payload".to_owned()
    }
}

fn run_call(
    entry: Entry,
    format: Format,
    filename: &'static str,
    bytes: &[u8],
) -> (Outcome, Duration) {
    let (sender, receiver) = mpsc::channel();
    let owned_bytes = bytes.to_vec();
    let handle = thread::Builder::new()
        .name(format!("fuzz-{}", entry.name()))
        .spawn(move || {
            let started = Instant::now();
            let outcome = match catch_unwind(AssertUnwindSafe(|| {
                execute_entry(entry, format, filename, &owned_bytes)
            })) {
                Ok(Ok(())) => Outcome::Ok,
                Ok(Err(error)) => Outcome::Err(error_kind(&error)),
                Err(payload) => Outcome::Panic(panic_message(payload.as_ref())),
            };
            let _ = sender.send((outcome, started.elapsed()));
        })
        .expect("spawn fuzz call worker");

    match receiver.recv_timeout(CASE_TIME_BUDGET) {
        Ok((outcome, elapsed)) => {
            let _ = handle.join();
            (outcome, elapsed)
        }
        Err(_) => (Outcome::Timeout, CASE_TIME_BUDGET),
    }
}

fn fnv1a64(bytes: &[u8]) -> u64 {
    let mut hash = 0xcbf2_9ce4_8422_2325u64;
    for &byte in bytes {
        hash ^= u64::from(byte);
        hash = hash.wrapping_mul(0x0000_0100_0000_01b3);
    }
    hash
}

fn corpus_fingerprint(cases: &[Case]) -> u64 {
    let mut hash = 0xcbf2_9ce4_8422_2325u64;
    let mut mix = |bytes: &[u8]| {
        for &byte in bytes {
            hash ^= u64::from(byte);
            hash = hash.wrapping_mul(0x0000_0100_0000_01b3);
        }
    };
    for case in cases {
        mix(case.format.as_str().as_bytes());
        mix(case.mutation.as_bytes());
        mix(&case.bytes);
        mix(&[0]);
    }
    hash
}

fn dump_failure(seed: u64, case_index: usize, case: &Case, entry: Entry) -> Option<String> {
    let directory = std::env::var_os("LOBE_FUZZ_DUMP_DIR")
        .map(std::path::PathBuf::from)
        .unwrap_or_else(std::env::temp_dir);
    std::fs::create_dir_all(&directory).ok()?;
    let path = directory.join(format!(
        "lobe-parse-fuzz-seed-{seed:016x}-case-{case_index}-{}-{}.bin",
        case.format.as_str(),
        entry.name()
    ));
    std::fs::write(&path, &case.bytes).ok()?;
    Some(path.display().to_string())
}

fn parse_seed() -> u64 {
    match std::env::var("LOBE_FUZZ_SEED") {
        Ok(raw) if !raw.trim().is_empty() => {
            let trimmed = raw.trim();
            if let Some(hex) = trimmed
                .strip_prefix("0x")
                .or_else(|| trimmed.strip_prefix("0X"))
            {
                u64::from_str_radix(hex, 16).expect("LOBE_FUZZ_SEED must be valid hex")
            } else {
                trimmed
                    .parse::<u64>()
                    .expect("LOBE_FUZZ_SEED must be valid u64")
            }
        }
        _ => DEFAULT_SEED,
    }
}

fn required_case() -> Option<usize> {
    std::env::var("LOBE_FUZZ_CASE")
        .ok()
        .filter(|value| !value.trim().is_empty())
        .map(|value| {
            value
                .trim()
                .parse::<usize>()
                .expect("LOBE_FUZZ_CASE must be a valid index")
        })
}

#[test]
fn deterministic_corrupt_corpus_never_panics_or_hangs() {
    let seed = parse_seed();
    let cases = build_corpus(seed);
    let selected = required_case();
    if let Some(index) = selected {
        assert!(
            index < cases.len(),
            "LOBE_FUZZ_CASE {index} out of range for corpus of {} cases",
            cases.len()
        );
    }
    let fingerprint = corpus_fingerprint(&cases);

    let mut total_calls = 0usize;
    let mut successes = 0usize;
    let mut errors: BTreeMap<String, usize> = BTreeMap::new();
    let mut max_elapsed = Duration::ZERO;
    let mut per_entry: BTreeMap<&'static str, usize> = BTreeMap::new();

    for (case_index, case) in cases.iter().enumerate() {
        if selected.is_some_and(|wanted| wanted != case_index) {
            continue;
        }
        for entry in Entry::ALL {
            let (outcome, elapsed) = run_call(entry, case.format, case.filename, &case.bytes);
            total_calls += 1;
            *per_entry.entry(entry.name()).or_default() += 1;
            if elapsed > max_elapsed {
                max_elapsed = elapsed;
            }

            match outcome {
                Outcome::Ok => successes += 1,
                Outcome::Err(kind) => *errors.entry(kind).or_default() += 1,
                Outcome::Panic(message) => {
                    let hash = fnv1a64(&case.bytes);
                    let dump = dump_failure(seed, case_index, case, entry);
                    panic!(
                        "fuzz panic: seed=0x{seed:016x} case_index={case_index} format={} mutation={} entry={} bytes={} fnv1a64=0x{hash:016x} elapsed_ms={} sample={:?} panic={message}",
                        case.format.as_str(),
                        case.mutation,
                        entry.name(),
                        case.bytes.len(),
                        elapsed.as_millis(),
                        dump,
                    );
                }
                Outcome::Timeout => {
                    let hash = fnv1a64(&case.bytes);
                    let dump = dump_failure(seed, case_index, case, entry);
                    panic!(
                        "fuzz timeout after {:?}: seed=0x{seed:016x} case_index={case_index} format={} mutation={} entry={} bytes={} fnv1a64=0x{hash:016x} sample={:?}",
                        CASE_TIME_BUDGET,
                        case.format.as_str(),
                        case.mutation,
                        entry.name(),
                        case.bytes.len(),
                        dump,
                    );
                }
            }
            assert!(
                elapsed <= CASE_TIME_BUDGET,
                "case exceeded per-call budget: seed=0x{seed:016x} case_index={case_index} entry={} elapsed={:?} budget={:?}",
                entry.name(),
                elapsed,
                CASE_TIME_BUDGET
            );
        }
    }

    let errors_rendered = errors
        .iter()
        .map(|(kind, count)| format!("{kind}={count}"))
        .collect::<Vec<_>>()
        .join(",");
    let per_entry_rendered = per_entry
        .iter()
        .map(|(entry, count)| format!("{entry}={count}"))
        .collect::<Vec<_>>()
        .join(",");

    println!(
        "[fuzz/parse] seed=0x{seed:016x} corpus_cases={} calls={total_calls} ok={successes} errors={{{errors_rendered}}} per_entry={{{per_entry_rendered}}} max_call_ms={} budget_ms={} corpus_fnv1a64=0x{fingerprint:016x}",
        if selected.is_none() {
            cases.len()
        } else {
            1
        },
        max_elapsed.as_millis(),
        CASE_TIME_BUDGET.as_millis(),
    );

    if selected.is_none() {
        assert!(
            cases.len() >= 128,
            "corrupt corpus should be substantial, got {} cases",
            cases.len()
        );
        assert!(
            total_calls >= 512,
            "corrupt corpus should exercise all entries, got {total_calls} calls"
        );
        assert!(
            successes > 0,
            "valid base fixtures should parse successfully"
        );
        assert!(
            errors.get("Corrupt").copied().unwrap_or(0) > 0,
            "corrupt inputs should return typed Corrupt errors"
        );
        assert!(
            errors.len() >= 4,
            "expected a mix of typed ParseError variants, got {errors:?}"
        );
    }
}
