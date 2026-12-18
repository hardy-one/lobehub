//! Layer 2 exit scale test: generate a deterministic >= 100 MiB PDF at
//! runtime, parse it through a real `lobe-worker` binary over gRPC, and assert
//! success, latency, output coverage, and worker peak RSS (`VmHWM`).
//!
//! This target is gated by the `scale-tests` feature so ordinary fast
//! `cargo test -p lobe-worker` runs are not slowed down by 100 MiB inputs.
//! Run it explicitly with:
//!
//! ```sh
//! cargo test --release -p lobe-worker --features scale-tests \
//!   --test scale_pdf -- --nocapture --test-threads=1
//! ```
//!
//! The PDF is written only to a temporary directory, read into memory, and
//! deleted before the worker request; the directory is removed at test end.

use std::io::{self, BufWriter, Write};
use std::net::SocketAddr;
use std::path::Path;
use std::process::Stdio;
use std::time::{Duration, Instant};

use lobe_proto::internal::v1 as pb;
use lobe_proto::internal::v1::worker_service_client::WorkerServiceClient;
use tonic::transport::Channel;
use tonic::Request;

const MIN_INPUT_BYTES: u64 = 100 * 1024 * 1024;
const GENERATED_PAGES: usize = 108;
const LINES_PER_PAGE: usize = 1024;
const LINE_BYTES: usize = 1024;
const PAGE_TEXT_BYTES: usize = LINES_PER_PAGE * LINE_BYTES + LINES_PER_PAGE - 1;
const EXPECTED_TEXT_BYTES: u64 = (GENERATED_PAGES * PAGE_TEXT_BYTES) as u64;

const WORKER_MAX_MESSAGE_SIZE: usize = 256 * 1024 * 1024;
const WORKER_MAX_INPUT_BYTES: usize = 128 * 1024 * 1024;
const WORKER_DEFAULT_TIMEOUT_MS: u64 = 300_000;
const WORKER_MAX_TIMEOUT_MS: u64 = 300_000;
const WORKER_MAX_CONCURRENCY: usize = 1;

/// Conservative wall-clock ceiling for the 108 MiB PDF parse over gRPC.
const MAX_PARSE_ELAPSED: Duration = Duration::from_secs(120);
/// Peak RSS budget for the worker process measured via `/proc/<pid>/status`
/// `VmHWM`. The recorded baseline run on this 108-page / 109.6 MiB PDF peaked
/// at 356,831,232 bytes (340.3 MiB); see `workers/README.md` for the rationale
/// behind the 512 MiB (1.50x baseline) budget.
const MAX_WORKER_PEAK_RSS_BYTES: u64 = 512 * 1024 * 1024;

struct CountingWriter<W: Write> {
    inner: W,
    offset: u64,
}

impl<W: Write> CountingWriter<W> {
    fn new(inner: W) -> Self {
        Self { inner, offset: 0 }
    }
}

impl<W: Write> Write for CountingWriter<W> {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        let written = self.inner.write(buf)?;
        self.offset += written as u64;
        Ok(written)
    }

    fn flush(&mut self) -> io::Result<()> {
        self.inner.flush()
    }
}

struct GeneratedPdf {
    bytes_written: u64,
}

fn line_text(page: usize, line: usize) -> String {
    let mut buffer = vec![b' '; LINE_BYTES];
    let prefix = format!("P{page:04}L{line:04}");
    buffer[..prefix.len()].copy_from_slice(prefix.as_bytes());
    const PATTERN: &[u8] = b"abcdefghijklmnopqrstuvwxyz0123456789";
    let shift = (page * 31 + line * 17) % PATTERN.len();
    for (index, slot) in buffer[prefix.len()..].iter_mut().enumerate() {
        *slot = PATTERN[(index + shift) % PATTERN.len()];
    }
    String::from_utf8(buffer).expect("generated line is ASCII")
}

fn page_stream(page: usize) -> String {
    let mut stream = String::with_capacity(LINES_PER_PAGE * (LINE_BYTES + 32) + 64);
    stream.push_str("BT\n/F1 12 Tf\n72 720 Td\n");
    for line in 1..=LINES_PER_PAGE {
        if line > 1 {
            stream.push_str("0 -16 Td\n");
        }
        stream.push('(');
        stream.push_str(&line_text(page, line));
        stream.push_str(") Tj\n");
    }
    stream.push_str("ET\n");
    stream
}

fn start_object<W: Write>(
    writer: &mut CountingWriter<W>,
    offsets: &mut [u64],
    id: usize,
) -> io::Result<()> {
    offsets[id] = writer.offset;
    writeln!(writer, "{id} 0 obj")
}

fn generate_pdf(path: &Path) -> io::Result<GeneratedPdf> {
    let file = std::fs::File::create(path)?;
    let mut writer = CountingWriter::new(BufWriter::new(file));
    writer.write_all(b"%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")?;

    let total_objects = 3 + GENERATED_PAGES * 2;
    let mut offsets = vec![0u64; total_objects + 1];

    start_object(&mut writer, &mut offsets, 1)?;
    writer.write_all(b"<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")?;

    let kids = (0..GENERATED_PAGES)
        .map(|index| format!("{} 0 R", 4 + index * 2))
        .collect::<Vec<_>>()
        .join(" ");
    start_object(&mut writer, &mut offsets, 2)?;
    write!(
        writer,
        "<< /Type /Pages /Kids [{kids}] /Count {GENERATED_PAGES} >>\nendobj\n"
    )?;

    start_object(&mut writer, &mut offsets, 3)?;
    writer.write_all(b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n")?;

    for index in 0..GENERATED_PAGES {
        let page_number = index + 1;
        let page_id = 4 + index * 2;
        let content_id = page_id + 1;
        start_object(&mut writer, &mut offsets, page_id)?;
        write!(
            writer,
            "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents {content_id} 0 R >>\nendobj\n"
        )?;

        let stream = page_stream(page_number);
        start_object(&mut writer, &mut offsets, content_id)?;
        write!(writer, "<< /Length {} >>\nstream\n", stream.len())?;
        writer.write_all(stream.as_bytes())?;
        writer.write_all(b"endstream\nendobj\n")?;
    }

    let xref_offset = writer.offset;
    writeln!(writer, "xref")?;
    writeln!(writer, "0 {}", total_objects + 1)?;
    writeln!(writer, "0000000000 65535 f ")?;
    for offset in offsets.iter().skip(1) {
        writeln!(writer, "{offset:010} 00000 n ")?;
    }
    write!(
        writer,
        "trailer\n<< /Size {} /Root 1 0 R >>\nstartxref\n{xref_offset}\n%%EOF\n",
        total_objects + 1
    )?;
    writer.flush()?;
    Ok(GeneratedPdf {
        bytes_written: writer.offset,
    })
}

fn read_status_kb(pid: u32, key: &str) -> Option<u64> {
    let status = std::fs::read_to_string(format!("/proc/{pid}/status")).ok()?;
    for line in status.lines() {
        if let Some(rest) = line.strip_prefix(key) {
            let mut fields = rest.split_whitespace();
            let value = fields.next()?.parse::<u64>().ok()?;
            return Some(value * 1024);
        }
    }
    None
}

async fn wait_for_listening(reader: &mut (impl tokio::io::AsyncBufRead + Unpin)) -> SocketAddr {
    use tokio::io::AsyncBufReadExt;

    let deadline = tokio::time::sleep(Duration::from_secs(10));
    tokio::pin!(deadline);
    let mut seen = String::new();
    loop {
        let mut line = String::new();
        let read = tokio::select! {
            () = &mut deadline => {
                panic!("worker did not print listening address in 10s; stderr so far: {seen}");
            }
            result = reader.read_line(&mut line) => result,
        };
        match read {
            Ok(0) => panic!("worker exited before listening; stderr: {seen}"),
            Ok(_) => seen.push_str(&line),
            Err(error) => panic!("failed reading worker stderr: {error}; stderr: {seen}"),
        }
        if let Some(address) = line.trim_end().strip_prefix("lobe-worker: listening on ") {
            return address
                .parse::<SocketAddr>()
                .expect("worker printed a valid listen address");
        }
    }
}

async fn connect_client(addr: SocketAddr) -> WorkerServiceClient<Channel> {
    WorkerServiceClient::connect(format!("http://{addr}"))
        .await
        .expect("tonic client should connect to worker")
        .max_decoding_message_size(WORKER_MAX_MESSAGE_SIZE)
        .max_encoding_message_size(WORKER_MAX_MESSAGE_SIZE)
}

async fn stop_worker(mut child: tokio::process::Child) {
    let pid = child.id().expect("child pid");
    let kill_status = std::process::Command::new("kill")
        .arg("-TERM")
        .arg(pid.to_string())
        .status();
    assert!(
        kill_status.is_ok_and(|status| status.success()),
        "failed to send SIGTERM to worker pid {pid}"
    );
    match tokio::time::timeout(Duration::from_secs(10), child.wait()).await {
        Ok(Ok(status)) => assert!(status.success(), "worker did not exit cleanly: {status:?}"),
        Ok(Err(error)) => panic!("failed waiting for worker: {error}"),
        Err(_) => {
            let _ = child.start_kill();
            let _ = child.wait().await;
            panic!("worker did not exit within 10s after SIGTERM");
        }
    }
}

#[tokio::test]
async fn hundred_mib_pdf_parses_through_worker_under_rss_budget() {
    let tempdir = tempfile::Builder::new()
        .prefix("lobe-worker-scale-pdf-")
        .tempdir()
        .expect("create temp dir");
    let temp_path = tempdir.path().to_path_buf();
    let pdf_path = temp_path.join("scale-100mib.pdf");

    let generated = generate_pdf(&pdf_path).expect("generate deterministic PDF");
    let pdf_bytes = std::fs::read(&pdf_path).expect("read generated PDF");
    std::fs::remove_file(&pdf_path).expect("remove generated PDF file");
    assert_eq!(pdf_bytes.len() as u64, generated.bytes_written);
    assert!(
        pdf_bytes.len() as u64 >= MIN_INPUT_BYTES,
        "generated PDF must be >= 100 MiB, got {} bytes",
        pdf_bytes.len()
    );
    let mut child = tokio::process::Command::new(env!("CARGO_BIN_EXE_lobe-worker"))
        .env("LOBE_WORKER_LISTEN_ADDR", "127.0.0.1:0")
        .env(
            "LOBE_WORKER_MAX_MESSAGE_SIZE",
            WORKER_MAX_MESSAGE_SIZE.to_string(),
        )
        .env(
            "LOBE_WORKER_MAX_INPUT_BYTES",
            WORKER_MAX_INPUT_BYTES.to_string(),
        )
        .env(
            "LOBE_WORKER_DEFAULT_TIMEOUT_MS",
            WORKER_DEFAULT_TIMEOUT_MS.to_string(),
        )
        .env(
            "LOBE_WORKER_MAX_TIMEOUT_MS",
            WORKER_MAX_TIMEOUT_MS.to_string(),
        )
        .env(
            "LOBE_WORKER_MAX_CONCURRENCY",
            WORKER_MAX_CONCURRENCY.to_string(),
        )
        .stdout(Stdio::null())
        .stderr(Stdio::piped())
        .kill_on_drop(true)
        .spawn()
        .expect("spawn lobe-worker binary");
    let pid = child.id().expect("worker pid");
    let stderr = child.stderr.take().expect("worker stderr pipe");
    let mut stderr_reader = tokio::io::BufReader::new(stderr);
    let addr = wait_for_listening(&mut stderr_reader).await;
    let mut client = connect_client(addr).await;

    let request = pb::ParseDocumentRequest {
        content: pdf_bytes,
        format: Some(pb::DocumentFormat::Pdf as i32),
        filename: "scale-100mib.pdf".to_owned(),
        parse_options: None,
        request_options: Some(pb::RequestOptions {
            timeout_ms: Some(WORKER_DEFAULT_TIMEOUT_MS),
        }),
    };
    let started = Instant::now();
    let response = match tokio::time::timeout(
        MAX_PARSE_ELAPSED,
        client.parse_document(Request::new(request)),
    )
    .await
    {
        Ok(Ok(response)) => response.into_inner(),
        Ok(Err(status)) => panic!("ParseDocument failed: {status:?}"),
        Err(_) => panic!("ParseDocument did not finish within {MAX_PARSE_ELAPSED:?}"),
    };
    let elapsed = started.elapsed();

    let peak_rss =
        read_status_kb(pid, "VmHWM:").expect("read worker VmHWM from /proc/<pid>/status");
    let current_rss =
        read_status_kb(pid, "VmRSS:").expect("read worker VmRSS from /proc/<pid>/status");
    assert_eq!(
        child.try_wait().expect("poll worker process"),
        None,
        "worker unexpectedly exited after serving the request"
    );

    let document = response.document.expect("response document present");
    let metadata = document.metadata.expect("document metadata present");
    let blocks = document.blocks;
    let total_block_bytes: u64 = blocks.iter().map(|block| block.text.len() as u64).sum();
    let total_block_chars: u64 = blocks
        .iter()
        .map(|block| block.text.chars().count() as u64)
        .sum();
    let first_prefix_ok = blocks
        .first()
        .is_some_and(|block| block.text.starts_with("P0001L0001"));
    let last_suffix = line_text(GENERATED_PAGES, LINES_PER_PAGE);
    let last_suffix_ok = blocks
        .last()
        .is_some_and(|block| block.text.ends_with(&last_suffix));
    let page_sizes_ok = blocks.iter().all(|block| {
        block.text.len() == PAGE_TEXT_BYTES
            && block.text.matches('\n').count() == LINES_PER_PAGE - 1
    });

    println!(
        "[scale-pdf] worker_pid={pid} input_bytes={} input_mib={:.2} elapsed_ms={} peak_rss_bytes={peak_rss} peak_rss_mib={:.1} current_rss_bytes={current_rss} rss_budget_bytes={MAX_WORKER_PEAK_RSS_BYTES} rss_budget_mib={:.1} output_blocks={} output_bytes={total_block_bytes} output_chars={total_block_chars} metadata_char_count={} metadata_byte_count={} max_elapsed_ms={} env_max_message_size={WORKER_MAX_MESSAGE_SIZE} env_max_input_bytes={WORKER_MAX_INPUT_BYTES}",
        generated.bytes_written,
        generated.bytes_written as f64 / (1024.0 * 1024.0),
        elapsed.as_millis(),
        peak_rss as f64 / (1024.0 * 1024.0),
        MAX_WORKER_PEAK_RSS_BYTES as f64 / (1024.0 * 1024.0),
        blocks.len(),
        metadata.char_count,
        metadata.byte_count,
        MAX_PARSE_ELAPSED.as_millis(),
    );

    assert_eq!(document.format, pb::DocumentFormat::Pdf as i32);
    assert_eq!(metadata.format, pb::DocumentFormat::Pdf as i32);
    assert_eq!(blocks.len(), GENERATED_PAGES, "unexpected block count");
    assert_eq!(metadata.block_count as usize, GENERATED_PAGES);
    assert_eq!(metadata.byte_count, EXPECTED_TEXT_BYTES);
    assert_eq!(metadata.char_count, EXPECTED_TEXT_BYTES);
    assert_eq!(total_block_bytes, EXPECTED_TEXT_BYTES);
    assert_eq!(total_block_chars, EXPECTED_TEXT_BYTES);
    assert!(first_prefix_ok, "first generated page marker missing");
    assert!(last_suffix_ok, "last generated page marker missing");
    assert!(
        page_sizes_ok,
        "generated page text size/line count mismatch"
    );
    for (index, block) in blocks.iter().enumerate() {
        let expected_page = (index + 1) as u32;
        let location = block
            .location
            .as_ref()
            .and_then(|location| location.kind.as_ref());
        match location {
            Some(pb::document_location::Kind::PdfPage(page)) => {
                assert_eq!(page.page, expected_page);
            }
            other => panic!("unexpected location for block {index}: {other:?}"),
        }
    }

    assert!(
        elapsed <= MAX_PARSE_ELAPSED,
        "parse took {elapsed:?}, exceeding budget {MAX_PARSE_ELAPSED:?}"
    );
    assert!(
        peak_rss <= MAX_WORKER_PEAK_RSS_BYTES,
        "worker peak RSS {peak_rss} bytes exceeds budget {MAX_WORKER_PEAK_RSS_BYTES} bytes"
    );

    stop_worker(child).await;
    drop(tempdir);
    assert!(
        !temp_path.exists(),
        "temporary PDF directory was not cleaned up: {}",
        temp_path.display()
    );
}
