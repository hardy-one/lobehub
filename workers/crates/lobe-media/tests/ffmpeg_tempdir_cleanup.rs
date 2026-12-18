mod common;

use std::time::Duration;

use common::{runner, write_test_video};
use lobe_media::ffmpeg::{ContainerFormat, FfmpegConfig, FfmpegRunner, TranscodeOptions};
use lobe_media::MediaError;
use tempfile::tempdir;

/// Lists temp entries created by this test process (`lobe-media-<pid>-*`).
fn matching_temp_entries(prefix: &str) -> Vec<String> {
    let root = std::env::temp_dir();
    let mut entries: Vec<String> = std::fs::read_dir(&root)
        .unwrap()
        .filter_map(|entry| entry.ok())
        .map(|entry| entry.file_name().to_string_lossy().into_owned())
        .filter(|name| name.starts_with(prefix))
        .collect();
    entries.sort();
    entries
}

#[tokio::test]
async fn temp_directories_are_removed_after_success_error_and_timeout() {
    let prefix = format!("lobe-media-{}-", std::process::id());
    assert!(
        matching_temp_entries(&prefix).is_empty(),
        "no temp dirs should exist before the test"
    );

    let runner = runner();
    let dir = tempdir().unwrap();
    let video = dir.path().join("source.webm");
    write_test_video(&runner, &video).await;

    // Success paths: frame extraction and transcode.
    let frames = runner
        .extract_frames_at(&video, &[Duration::from_millis(100)])
        .await
        .unwrap();
    assert_eq!(frames.len(), 1);
    let bytes = runner
        .transcode(&video, &TranscodeOptions::new(ContainerFormat::WebM))
        .await
        .unwrap();
    assert!(!bytes.is_empty());
    assert!(
        matching_temp_entries(&prefix).is_empty(),
        "temp dirs left after successful calls"
    );

    // Error path: missing input file.
    let missing = dir.path().join("missing.webm");
    assert!(runner
        .extract_frames_at(&missing, &[Duration::ZERO])
        .await
        .is_err());
    assert!(
        matching_temp_entries(&prefix).is_empty(),
        "temp dirs left after a failed call"
    );

    // Timeout path: a 1 ms timeout kills ffmpeg and still removes the temp dir.
    let impatient =
        FfmpegRunner::new(FfmpegConfig::default().with_timeout(Duration::from_millis(1)));
    let timed_out = impatient
        .extract_frames_at(&video, &[Duration::from_millis(100)])
        .await;
    assert!(
        matches!(timed_out, Err(MediaError::Timeout(_))),
        "expected timeout, got {timed_out:?}"
    );
    assert!(
        matching_temp_entries(&prefix).is_empty(),
        "temp dirs left after a timeout"
    );
}
