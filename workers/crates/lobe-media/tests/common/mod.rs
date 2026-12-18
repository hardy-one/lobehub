#![allow(dead_code)]

use std::ffi::OsString;
use std::path::Path;

use lobe_media::ffmpeg::{FfmpegConfig, FfmpegRunner};

pub fn runner() -> FfmpegRunner {
    FfmpegRunner::new(FfmpegConfig::default())
}

/// Generates a 1-second 64x48 VP8/Opus WebM source (video + audio) through the
/// real ffmpeg CLI using the `testsrc` and `sine` lavfi sources.
pub async fn write_test_video(runner: &FfmpegRunner, path: &Path) {
    let args: Vec<OsString> = vec![
        "-hide_banner".into(),
        "-loglevel".into(),
        "error".into(),
        "-y".into(),
        "-f".into(),
        "lavfi".into(),
        "-i".into(),
        "testsrc=duration=1:size=64x48:rate=10".into(),
        "-f".into(),
        "lavfi".into(),
        "-i".into(),
        "sine=frequency=440:duration=1".into(),
        "-c:v".into(),
        "libvpx".into(),
        "-b:v".into(),
        "200k".into(),
        "-c:a".into(),
        "libopus".into(),
        "-shortest".into(),
        path.as_os_str().to_os_string(),
    ];
    runner
        .run(&args)
        .await
        .expect("ffmpeg should generate the lavfi test video");
    let size = std::fs::metadata(path)
        .expect("test video should exist")
        .len();
    assert!(size > 0, "test video should not be empty");
}
