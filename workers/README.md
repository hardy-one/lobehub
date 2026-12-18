# Rust workers (`lobe-parse`, `lobe-worker`, ...)

This directory is the Cargo workspace for the native Rust worker executables
and crates (`lobe-parse`, `lobe-token`, `lobe-media`, `lobe-collab`,
`lobe-fts-sync`, `lobe-proto`, `lobe-worker`).

This document owns the Layer 2A exit verification suite for `lobe-worker`:
a reproducible >= 100 MiB PDF scale test through the real worker process and
gRPC API (with peak RSS measurement), plus deterministic corrupted-input
fuzzing across every supported document format.

## Reproduce the Layer 2A exit suite

From the repository root:

```bash
# All three checks, release profile (single command entry point):
./workers/scripts/run-worker-scale-suite.sh

# Individual checks:
cd workers
cargo test --release -p lobe-parse --test corrupt_fuzz -- --nocapture --test-threads=1
cargo test --release -p lobe-worker --test corrupt_grpc -- --nocapture --test-threads=1
cargo test --release -p lobe-worker --features scale-tests --test scale_pdf -- --nocapture --test-threads=1
```

The existing fast suites remain separate and unchanged:

```bash
cd workers
cargo test -p lobe-parse
cargo test -p lobe-worker
cargo fmt --all -- --check
cargo clippy --workspace --all-targets -- -D warnings
cargo clippy -p lobe-worker --features scale-tests --all-targets -- -D warnings
```

The 100 MiB scale test is an explicit integration target gated by the
`scale-tests` Cargo feature (`[[test]] required-features = ["scale-tests"]`).
It is not marked `#[ignore]` and never silently skips: running
`cargo test -p lobe-worker` intentionally does not compile it so routine test
runs stay fast, and the dedicated command/script above always runs it.

## 100 MiB PDF scale test (`lobe-worker/tests/scale_pdf.rs`)

### Generator

- Deterministic, runtime-generated PDF 1.4 written only to a temporary
  directory (`lobe-worker-scale-pdf-*`); no large fixture is committed.
- 108 pages; each page has 1024 lines of 1024 ASCII bytes (line prefix
  `P0001L0001` etc., deterministic rotating alphanumeric payload). The PDF
  content streams are uncompressed so the generated file is a real
  parseable PDF at >= 100 MiB.
- Generated input size: `114,932,332` bytes = `109.61 MiB`.
- Expected parsed output: 108 page blocks, `113,356,692` bytes and Unicode
  scalar values of text (`PAGE_TEXT_BYTES = 1024*1024 + 1023` per page).
  The test asserts the output block count, exact character/byte counts,
  first/last page markers, per-page text size and line count, and `PdfPage`
  location numbering.
- The PDF file is read into memory, deleted before the gRPC request, and the
  temporary directory is dropped; the test asserts the directory no longer
  exists after cleanup.

### Real worker path and explicit env overrides

The test spawns the real `lobe-worker` binary (`CARGO_BIN_EXE_lobe-worker`)
with `kill_on_drop(true)` and sends `ParseDocument` over Tonic gRPC to its
ephemeral listen port. It reads the bound address from the worker's stderr
startup line, and shuts the worker down with `SIGTERM` plus an exit-status
check.

To accommodate a > 100 MiB document, the test explicitly overrides the
worker defaults:

| Environment variable | Value | Meaning |
| --- | --- | --- |
| `LOBE_WORKER_LISTEN_ADDR` | `127.0.0.1:0` | ephemeral loopback listener |
| `LOBE_WORKER_MAX_MESSAGE_SIZE` | `268435456` (256 MiB) | gRPC encode/decode message cap |
| `LOBE_WORKER_MAX_INPUT_BYTES` | `134217728` (128 MiB) | per-RPC document input cap |
| `LOBE_WORKER_DEFAULT_TIMEOUT_MS` | `300000` | worker per-RPC timeout |
| `LOBE_WORKER_MAX_TIMEOUT_MS` | `300000` | worker timeout clamp |
| `LOBE_WORKER_MAX_CONCURRENCY` | `1` | one permit for this measurement |

The Tonic client is also configured with 256 MiB encode/decode limits.
These overrides are test-local: the defaults in `lobe-worker/src/config.rs`
are unchanged.

### Measurement and budget

- **Latency**: wall-clock time around the Tonic `ParseDocument` request
  (includes request encode/network/response decode). The test wraps the RPC
  in a 120 s `tokio::time::timeout` and asserts elapsed <= 120 s.
- **Peak memory**: after the response arrives and before shutdown, the test
  reads `/proc/<pid>/status` for `VmHWM:` (peak resident set size, kB -> bytes)
  and `VmRSS:` (current RSS, reported only) from the real worker PID. The test
  also asserts the worker process is still alive after serving the request.
- **Budget**: `MAX_WORKER_PEAK_RSS_BYTES = 512 * 1024 * 1024` (512 MiB).
  Basis: the recorded baseline run measured `356,831,232` bytes (340.3 MiB)
  peak RSS for 109.6 MiB input; the final verification run measured
  `357,695,488` bytes (341.1 MiB); a later evidence rerun measured `356,098,048` bytes (339.6 MiB). The 512 MiB budget is ~1.50x the observed
  baseline and ~4.7x the input size: it leaves room for allocator/Tonic/prost
  overhead and repeated runs while still failing runaway multi-GB parsing.
  The observed peak reflects the buffered gRPC request, lopdf document,
  extracted text, proto response and response encoding; this is an
  observational RSS assertion, not an OS cgroup hard limit.

Raw test log lines (release, `--nocapture`):

```text
baseline:
[scale-pdf] worker_pid=3344187 input_bytes=114932332 input_mib=109.61 elapsed_ms=1091 peak_rss_bytes=356831232 peak_rss_mib=340.3 current_rss_bytes=15458304 rss_budget_bytes=4294967296 rss_budget_mib=4096.0 output_blocks=108 output_bytes=113356692 output_chars=113356692 metadata_char_count=113356692 metadata_byte_count=113356692 max_elapsed_ms=120000 env_max_message_size=268435456 env_max_input_bytes=134217728

verification run:
[scale-pdf] worker_pid=3358399 input_bytes=114932332 input_mib=109.61 elapsed_ms=1313 peak_rss_bytes=357695488 peak_rss_mib=341.1 current_rss_bytes=16625664 rss_budget_bytes=536870912 rss_budget_mib=512.0 output_blocks=108 output_bytes=113356692 output_chars=113356692 metadata_char_count=113356692 metadata_byte_count=113356692 max_elapsed_ms=120000 env_max_message_size=268435456 env_max_input_bytes=134217728

rerun:
[scale-pdf] worker_pid=3374450 input_bytes=114932332 input_mib=109.61 elapsed_ms=1091 peak_rss_bytes=356098048 peak_rss_mib=339.6 current_rss_bytes=15065088 rss_budget_bytes=536870912 rss_budget_mib=512.0 output_blocks=108 output_bytes=113356692 output_chars=113356692 metadata_char_count=113356692 metadata_byte_count=113356692 max_elapsed_ms=120000 env_max_message_size=268435456 env_max_input_bytes=134217728
```

(The baseline run intentionally used a 4 GiB placeholder budget to measure
the worker before choosing the committed 512 MiB budget.)

### Default-config gap and recommendation

Current worker defaults (from `workers/crates/lobe-worker/src/config.rs`):

- `DEFAULT_MAX_INPUT_BYTES = 64 * 1024 * 1024` (64 MiB)
- `DEFAULT_MAX_MESSAGE_SIZE = 80 * 1024 * 1024` (80 MiB)
- `DEFAULT_MAX_ZIP_ENTRY_BYTES = 128 MiB`, `DEFAULT_MAX_ZIP_TOTAL_BYTES = 256 MiB`
  (compared with `lobe-parse`'s 256 MiB per-entry / 512 MiB total defaults)

A 109.6 MiB document exceeds both the default 80 MiB gRPC message limit and
the 64 MiB input admission limit, so it cannot pass with default worker
configuration (the message cap rejects before the RPC, and the input cap
would return `RESOURCE_EXHAUSTED`). This is a configuration gap, not a parser
bug; the scale test documents and overrides it explicitly.

Recommendation: if operational requirements include ~100 MiB single-request
documents, raise the worker deployment defaults (at least `>= 128 MiB` input
and `>= 256 MiB` gRPC message size for headroom, as used here) and pair that
with a process/container memory limit; for larger or many concurrent files,
use a streaming/S3-by-reference path rather than increasing in-memory gRPC
message caps. Keep the default conservative for self-hosted workers unless
operators opt in.

## Deterministic corrupted-input fuzzing

### `lobe-parse` corpus (`lobe-parse/tests/corrupt_fuzz.rs`)

- Fixed default seed: `0x4c4f42455f46555a` (`"LOBE_FUZ"`). Override with
  `LOBE_FUZZ_SEED` (decimal or `0x` hex).
- Covers all 8 supported formats: PDF, DOCX, XLSX, PPTX, EPUB, HTML, Markdown,
  plain text.
- 188 deterministic corpus cases and 752 API calls: every case runs through
  `parse`, `parse_by_filename`, `parse_and_chunk`, and `chunk_document`
  (including chunking a synthetic lossy-text document for corrupted inputs).
- Mutations: base valid fixture, empty file, deterministic random garbage
  (32 B / 1024 B), truncations at 1 B/8 B/quarter/half/end-1/end-4, all-zero
  and all-0xFF fills, duplicated bytes, prefixed garbage, first/middle/last
  single bit flips, 8 random bit flips, plus format-specific damage:
  PDF header-only/encrypted/fake huge length/deep nested arrays/trailing nulls;
  ZIP zeroed EOCD/zeroed local header/duplicate entries (raw stored ZIP)/
  deeply nested paths/6001 entries (ArchiveLimit)/deeply nested XML for
  DOCX-XLSX-PPTX-EPUB; HTML deep nesting/unterminated script/entity stress/
  invalid UTF-8/tag-only; Markdown mass headings/unterminated fence/invalid
  UTF-8/long line; text whitespace-only/UTF-16 BOM variants/invalid UTF-8/
  NUL-dense/long line.
- Every call runs in a worker thread with `catch_unwind` and a 2 s
  `recv_timeout` wall-clock budget; a panic or timeout fails with seed, case
  index, format, mutation, entry point, byte length, FNV-1a 64-bit input hash,
  and a dumped failing sample path. Failure samples go to `LOBE_FUZZ_DUMP_DIR`
  or the system temp directory; successful runs write no files.
- Replay a single case:
  ```bash
  cd workers
  LOBE_FUZZ_SEED=0x4c4f42455f46555a LOBE_FUZZ_CASE=123 \
    cargo test --release -p lobe-parse --test corrupt_fuzz -- --nocapture
  ```
  Use `LOBE_FUZZ_DUMP_DIR=/path/to/dir` to choose the dump directory.
- Observed result (release, final):
  ```text
  [fuzz/parse] seed=0x4c4f42455f46555a corpus_cases=188 calls=752 ok=425 errors={ArchiveLimit=15,Corrupt=261,EmptyDocument=48,Encrypted=3} per_entry={chunk_document=188,parse=188,parse_and_chunk=188,parse_by_filename=188} max_call_ms=54 budget_ms=2000 corpus_fnv1a64=0x7d04985fb3926f3c
  ```
  No panic, abort, or hang was observed; no production parser fix was needed.

### Worker gRPC corrupt corpus (`lobe-worker/tests/corrupt_grpc.rs`)

- 18 deterministic corrupt cases sent through the real Tonic
  `WorkerService` in-process server for both `ParseDocument` and
  `ChunkDocument` (36 RPCs): truncated/zero PDF, empty PDF payload, truncated
  and zero-EOCD DOCX, DOCX missing `document.xml`, invalid/missing-workbook
  XLSX, invalid/no-slide PPTX, invalid/missing-container EPUB, whitespace-only
  HTML/Markdown/text, empty text, unsupported filename and unknown format enum.
- Every case asserts the expected typed gRPC status (`INVALID_ARGUMENT`),
  checks the message does not leak `/tmp`/`/proc` paths, and follows each case
  with a valid `ParseDocument` request to prove the worker still responds.
- Each request is wrapped in a 10 s `tokio::time::timeout`.
- Additional guard test configures `max_input_bytes = 64 KiB` and
  `max_zip_entries = 1`, asserts `RESOURCE_EXHAUSTED` for oversized input and
  DOCX archive entry limit, then verifies the worker still serves valid
  documents and reports zero leaked in-flight permits.
- Observed result (release, final):
  ```text
  [fuzz/worker-grpc] cases=18 rpc_calls=36 invalid_argument=36 followups=18 completed=54 max_in_flight=1 leaked_permits=0
  [fuzz/worker-grpc] resource_cases=2 resource_exhausted=2 followups=2 completed=4 leaked_permits=0
  ```

## Existing test regression and static gates

Verified on this branch (base `dc21c69d55656648eca0a22f28daf3c0470a2f0f`,
current fork native backend trunk with LOBE-636 merged):

- `cargo test -p lobe-parse`: 5 chunking + 1 fuzz + 14 formats passed.
- `cargo test -p lobe-worker`: 2 corrupt gRPC + 5 e2e + 1 ffmpeg timeout +
  9 guardrails + 2 server lifecycle passed.
- `cargo fmt --all -- --check`: passed.
- `cargo clippy --workspace --all-targets -- -D warnings`: passed.
- `cargo clippy -p lobe-worker --features scale-tests --all-targets -- -D warnings`:
  passed.

## Limitations / gaps

- Memory is asserted via Linux `/proc/<pid>/status` `VmHWM` after a single
  request; there is no OS cgroup hard limit, no concurrent multi-request RSS
  measurement, and parsing is not preempted on timeout (the blocking parse
  keeps its semaphore permit until the thread exits, as documented in
  `lobe-worker/src/lib.rs`).
- The scale PDF is an uncompressed simple-font text PDF; it does not cover
  compressed object streams/xref streams, embedded fonts, images/OCR, form
  fields, or malicious huge stream expansions at 100 MiB scale.
- The fuzz corpus is small deterministic structural mutation (not
  coverage-guided), with per-call 2 s budget and small fixtures; it is not a
  concurrent load/OOM test. Format-specific parser gaps remain as documented
  in `crates/lobe-parse/README.md` (DOCX headers/footers, XLSX styles/charts,
  PPTX notes/masters, EPUB nav/DRM, full HTML5, PDF encryption variants).
- Only 18 corrupt cases and two resource-limit cases are replayed through the
  worker gRPC boundary; the full 188-case corpus runs through the library API.
- The 100 MiB end-to-end test requires the `scale-tests` feature and explicit
  env overrides because the current 626 defaults are 64 MiB input / 80 MiB
  gRPC message.
