# lobe-parse

Pure-Rust document extraction and structure-aware chunking library for the
native `lobe-worker`. This crate is a library only; the Tonic/gRPC wrapper and
S3 streaming/temp-file lifecycle are intentionally left to the follow-up RPC
task.

## Public API

- `parse(format, bytes)` / `parse_with_options(format, bytes, &ParseOptions)`
- `parse_reader(format, reader, &ParseOptions)` — reads through `Read`, buffering
  at most `max_bytes + 1` bytes and failing with `ParseError::InputTooLarge`
- `parse_by_filename(filename, bytes)` / `parse_by_filename_with_options(...)`
- `chunk_document(&Document, &ChunkOptions)`
- `parse_and_chunk(format, bytes, &ChunkOptions)` and
  `parse_and_chunk_with_options(...)`

`Document` is an ordered list of `Block`s (text + `heading_path` + `location` +
optional `start_line`). Each block is chunked independently, so every `Chunk`
keeps its provenance:

- `index` (0-based sequence across the document)
- `text`, `char_count` (Unicode scalar values), `byte_count` (UTF-8 bytes)
- `heading_path` (active heading stack)
- `location`: `PdfPage`, `XlsxSheet { name, row }`, `PptxSlide`,
  `EpubChapter { index, title }`, or `None`
- `line_start` / `line_end` (1-based within the block when line tracking exists)

Errors are split into `UnsupportedFormat`, `EmptyDocument`, `InputTooLarge`,
`Encrypted`, `Corrupt`, `ArchiveLimit`, `InvalidChunkOptions`, and `Io`.

## Supported formats

| Format | Extraction | Baseline reference (TS) |
| --- | --- | --- |
| PDF | `lopdf` page-by-page text extraction; encrypted PDFs return `Encrypted`; corrupt/truncated PDFs return `Corrupt`; blocks carry `PdfPage(n)` | chunk loader `src/libs/document-loaders/loaders/pdf/index.ts:5-18`; `splitPdf` `src/libs/document-loaders/splitter/index.ts:184-197`; file loader `packages/file-loaders/src/loaders/pdf/index.ts` |
| DOCX | `zip` + `quick-xml` over `word/document.xml`: `w:p` paragraphs, `w:tab`/`w:br`, `w:tbl`/`w:tr`/`w:tc` tables (cells joined by a pipe), `Heading1..6` / `Title` / `Subtitle` styles -> heading paths | `src/libs/document-loaders/loaders/docx/index.ts:5-14` (mammoth raw text); `packages/file-loaders/src/loaders/docx/index.ts:23` |
| XLSX | `zip` + OOXML: `xl/workbook.xml`, workbook rels, `sharedStrings.xml`, `xl/worksheets/*.xml`; first non-empty row is the header, one block per following data row as `header: value`; header-only sheets emit one header block; blocks carry `XlsxSheet { name, row }` | cell/row chunker `src/libs/document-loaders/loaders/excel/index.ts:6-80`; markdown-table file loader `packages/file-loaders/src/loaders/excel/index.ts` |
| PPTX | `zip` + `quick-xml` over `ppt/slides/slideN.xml`, sorted numerically; `a:p` paragraphs and `a:t` runs; blocks carry `PptxSlide(n)` | slide regex/order/extraction `packages/file-loaders/src/loaders/pptx/index.ts:33-108`; chunk loader `src/libs/document-loaders/loaders/pptx/index.ts:3-14` |
| EPUB | `zip` -> `META-INF/container.xml` -> OPF manifest/spine; chapters rendered in spine order via the HTML extractor; blocks carry `EpubChapter { index, title }` | `src/libs/document-loaders/loaders/epub/index.ts:8-48` (`epub.flow` + `getChapterRawAsync` + `html-to-text`) |
| HTML | Lightweight tokenizer: strips `script`/`style`/`noscript`/`template`/`head` and comments, decodes common/numeric entities, converts `h1..h6` to `#` heading lines with `heading_path` | No dedicated HTML chunk loader in baseline (`loaderType.ts` routes unsupported text to code/text); heading structure added per task |
| Markdown | ATX headings `#`..`######` build `heading_path`; headings inside fenced code blocks (``` / ~~~) are ignored; block line numbers are tracked | `src/libs/document-loaders/loaders/markdown/index.ts:4-6`; separators `src/libs/document-loaders/splitter/separators.ts:45-61` |
| Plain text | BOM detection for UTF-8 / UTF-16LE / UTF-16BE plus the baseline UTF-16-without-BOM heuristic; fallback UTF-8 lossy | `packages/file-loaders/src/loaders/text/index.ts:19-44`; `packages/utils/src/detectUtf16.ts:25-52`; chunk loader `src/libs/document-loaders/loaders/txt/index.ts:4-5` |

Format dispatch follows the baseline extension mapping (`getChunkingLoaderType`
in `src/libs/document-loaders/loaderType.ts:12-47`) for the declared formats:
`pdf`, `docx`, `xlsx`, `pptx`, `epub`, `html`/`htm`/`xhtml`, `md`/`mdx`/
`markdown`, `txt`/`text`. Unknown extensions return `UnsupportedFormat`.

## Limits and OOM guards

- `ParseOptions::default().max_bytes = 64 * 1024 * 1024`, matching
  `MAX_FILE_PARSE_SIZE` (`packages/const/src/file.ts:26`).
- Zip-based formats enforce structural budgets before/while inflating, matching
  `DEFAULT_XLSX_ZIP_LIMITS` (`packages/file-loaders/src/loaders/excel/zipBudget.ts:23-28`):
  max 5000 entries, 256 MiB per entry, 512 MiB total declared/actual inflated
  bytes. Exceeding any budget returns `ArchiveLimit`; encrypted entries return
  `Encrypted`; a mismatch between declared and inflated size returns `Corrupt`.
- The baseline server's chunk output bound (`assertChunkResultWithinLimits`,
  `apps/server/src/services/fileParse/chunkLimits.ts:20-55`, called from
  `apps/server/src/services/fileParse/worker.ts:42-45`) is a worker-layer guard;
  this library validates input/archive budgets but leaves output measurement to
  callers (the future RPC layer).
- Format extraction is wrapped in `catch_unwind` at the public boundary so a
  malformed document returns `Corrupt` instead of propagating a panic.

## Chunking alignment

Defaults and algorithm are taken from the baseline chunking loader:

- `chunkSize: 800`, `chunkOverlap: 400` from
  `src/libs/document-loaders/loaders/config.ts:1-4`.
- Recursive separator splitting (`splitTextWithSeparators` / `mergeSplits` /
  `createDocuments`) from `src/libs/document-loaders/splitter/index.ts:21-170`.
- Default separators `["\n\n", "\n", " ", ""]` and Markdown separators from
  `src/libs/document-loaders/splitter/separators.ts:43-61`.
- PDF pages, XLSX rows, PPTX slides, and EPUB chapters are chunked per
  structural block rather than concatenated first, so page/sheet/row/slide/
  chapter metadata is never lost. Markdown and HTML blocks are split with the
  Markdown/default separator chain while retaining their heading path.

Differences from the baseline and extensions:

- Lengths are counted in Unicode scalar values (`char`), whereas JavaScript
  `.length` counts UTF-16 code units; for non-BMP characters (emoji) `char_count`
  is smaller than JS string length. `byte_count` is always UTF-8 bytes.
- `ChunkOptions` adds `min_chars` (default `0`, no behaviour change). When set,
  adjacent chunks shorter than `min_chars` are merged into their neighbour
  (overlap deduplicated); content is never dropped, and the merged chunk may
  slightly exceed `max_chars` instead of leaving a tiny tail.
- The chunker validates options (`max_chars > 0`, `overlap_chars < max_chars`,
  `min_chars <= max_chars`).

## Known limitations / not done in this task

- No Tonic/gRPC service, proto wiring, `lobe-worker` binary integration, S3
  streaming/temp-file cleanup, concurrency semaphore, or timeout cancellation
  (spec §6.4; follow-up RPC task).
- PDF: text-based PDFs only (no OCR); encryption is rejected rather than
  decrypted; fonts without usable encodings may extract partially.
- DOCX: `word/document.xml` only (no headers/footers/comments/footnotes/text
  boxes/fields); legacy `.doc` is not supported.
- XLSX: formulas use cached values (`<v>`); number/date formats are not applied
  (raw serials stay as stored); legacy `.xls`, styles/charts are not supported.
- PPTX: slide XML text only (no speaker notes/masters); `.ppt` is not supported.
- EPUB: no DRM/encrypted archives (rejected as `Encrypted`); chapter title is
  derived from the first heading; OPF nav/TOC is not rendered separately.
- HTML: lightweight tokenizer, not a full HTML5 tree builder; entities are
  limited to common named ones plus numeric entities; `<meta charset>` is not
  honoured (BOM/UTF-16 heuristic then UTF-8 lossy).
- Markdown: ATX headings only (Setext headings are body text); tables/footnotes
  are not specially structured.
- Formats outside the declared scope (`.doc`, `.xls`, CSV, code, ipynb, LaTeX)
  are not implemented.
