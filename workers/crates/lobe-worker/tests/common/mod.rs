#![allow(dead_code)]

use std::io::{Cursor, Write};
use std::net::SocketAddr;
use std::time::Duration;

use image::{DynamicImage, ImageFormat as CrateImageFormat, Rgba, RgbaImage};
use lobe_media::ffmpeg::{FfmpegConfig, FfmpegRunner};
use lobe_proto::internal::v1::worker_service_client::WorkerServiceClient;
use lobe_worker::{RunningServer, WorkerConfig};
use tonic::transport::Channel;
use zip::write::SimpleFileOptions;
use zip::{CompressionMethod, ZipWriter};

pub type WorkerClient = WorkerServiceClient<Channel>;

pub fn test_config() -> WorkerConfig {
    WorkerConfig {
        listen_addr: SocketAddr::from(([127, 0, 0, 1], 0)),
        ..WorkerConfig::default()
    }
}

pub async fn start_worker(config: WorkerConfig) -> (RunningServer, WorkerClient) {
    let server = RunningServer::start(config)
        .await
        .expect("worker server should bind and start");
    let client = connect(server.addr()).await;
    (server, client)
}

pub async fn connect(addr: SocketAddr) -> WorkerClient {
    let endpoint = format!("http://{addr}");
    WorkerServiceClient::connect(endpoint)
        .await
        .expect("tonic client should connect to worker")
        .max_decoding_message_size(256 * 1024 * 1024)
        .max_encoding_message_size(256 * 1024 * 1024)
}

pub fn png_fixture(width: u32, height: u32) -> Vec<u8> {
    let mut buffer = RgbaImage::new(width, height);
    for (x, y, pixel) in buffer.enumerate_pixels_mut() {
        let red = (x * 255 / width.max(1)) as u8;
        let green = (y * 255 / height.max(1)) as u8;
        *pixel = Rgba([red, green, 128, 255]);
    }
    let mut cursor = Cursor::new(Vec::new());
    DynamicImage::ImageRgba8(buffer)
        .write_to(&mut cursor, CrateImageFormat::Png)
        .expect("PNG encoding should succeed");
    cursor.into_inner()
}

pub fn docx_fixture() -> Vec<u8> {
    let document_xml = r#"<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
      <w:r><w:t>Project Plan</w:t></w:r>
    </w:p>
    <w:p>
      <w:r><w:t>Intro paragraph with</w:t><w:tab/><w:t>tab.</w:t></w:r>
    </w:p>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading2"/></w:pPr>
      <w:r><w:t>Tasks</w:t></w:r>
    </w:p>
    <w:p><w:r><w:t>First task</w:t></w:r></w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>Name</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Owner</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>Parse</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Rust</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>"#;
    let mut cursor = Cursor::new(Vec::new());
    {
        let mut writer = ZipWriter::new(&mut cursor);
        let options = SimpleFileOptions::default().compression_method(CompressionMethod::Deflated);
        for (name, content) in [
            (
                "[Content_Types].xml",
                r#"<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>"#,
            ),
            ("_rels/.rels", r#"<?xml version="1.0"?><Relationships/>"#),
            ("word/document.xml", document_xml),
        ] {
            writer.start_file(name, options).unwrap();
            writer.write_all(content.as_bytes()).unwrap();
        }
        writer.finish().unwrap();
    }
    cursor.into_inner()
}

pub fn ffmpeg_runner() -> FfmpegRunner {
    FfmpegRunner::new(
        FfmpegConfig::detect()
            .with_timeout(Duration::from_secs(30))
            .with_max_concurrent(1),
    )
}

/// Generates a short WebM (VP8/Opus) fixture with real ffmpeg. Panics with an
/// explicit message when ffmpeg is unavailable; tests never skip.
pub async fn webm_fixture() -> Vec<u8> {
    let runner = ffmpeg_runner();
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("fixture.webm");
    let args = vec![
        "-hide_banner",
        "-loglevel",
        "error",
        "-y",
        "-f",
        "lavfi",
        "-i",
        "testsrc=duration=1:size=64x48:rate=10",
        "-f",
        "lavfi",
        "-i",
        "sine=frequency=440:duration=1",
        "-c:v",
        "libvpx",
        "-b:v",
        "200k",
        "-c:a",
        "libopus",
        "-shortest",
        path.to_str().unwrap(),
    ];
    runner
        .run(&args)
        .await
        .expect("ffmpeg is required for lobe-worker tests; install ffmpeg or set FFMPEG_PATH");
    let bytes = std::fs::read(&path).expect("fixture video should exist");
    assert!(!bytes.is_empty());
    bytes
}

/// Generates a longer MP4 fixture so ffmpeg transcoding takes long enough to
/// exercise forced cancellation on timeout.
pub async fn long_mp4_fixture() -> Vec<u8> {
    let runner = ffmpeg_runner();
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("long.mp4");
    let args = vec![
        "-hide_banner",
        "-loglevel",
        "error",
        "-y",
        "-f",
        "lavfi",
        "-i",
        "testsrc2=duration=8:size=640x480:rate=15",
        "-f",
        "lavfi",
        "-i",
        "sine=frequency=440:duration=8",
        "-c:v",
        "mpeg4",
        "-q:v",
        "5",
        "-c:a",
        "aac",
        "-shortest",
        path.to_str().unwrap(),
    ];
    runner
        .run(&args)
        .await
        .expect("ffmpeg is required for lobe-worker tests; install ffmpeg or set FFMPEG_PATH");
    let bytes = std::fs::read(&path).expect("fixture video should exist");
    assert!(!bytes.is_empty());
    bytes
}

pub fn temp_entries_for_current_process() -> Vec<String> {
    let pid = std::process::id();
    let prefixes = [format!("lobe-worker-{pid}-"), format!("lobe-media-{pid}-")];
    let mut entries: Vec<String> = std::fs::read_dir(std::env::temp_dir())
        .unwrap()
        .filter_map(Result::ok)
        .filter_map(|entry| entry.file_name().into_string().ok())
        .filter(|name| prefixes.iter().any(|prefix| name.starts_with(prefix)))
        .collect();
    entries.sort();
    entries
}

pub fn child_media_processes() -> Vec<(u32, String)> {
    let pid = std::process::id();
    let mut found = Vec::new();
    let Ok(entries) = std::fs::read_dir("/proc") else {
        return found;
    };
    for entry in entries.flatten() {
        let name = entry.file_name();
        let Some(name) = name.to_str() else {
            continue;
        };
        let Ok(proc_pid) = name.parse::<u32>() else {
            continue;
        };
        let Ok(stat) = std::fs::read_to_string(entry.path().join("stat")) else {
            continue;
        };
        let Some(close_paren) = stat.rfind(')') else {
            continue;
        };
        let comm = stat[..close_paren]
            .split_once('(')
            .map(|(_, comm)| comm.to_owned())
            .unwrap_or_default();
        let fields: Vec<&str> = stat[close_paren + 1..].split_whitespace().collect();
        let ppid = fields.get(1).and_then(|value| value.parse::<u32>().ok());
        if ppid == Some(pid) && (comm.contains("ffmpeg") || comm.contains("ffprobe")) {
            found.push((proc_pid, comm));
        }
    }
    found
}
