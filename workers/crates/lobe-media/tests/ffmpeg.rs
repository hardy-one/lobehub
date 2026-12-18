mod common;

use std::time::{Duration, Instant};

use common::{runner, write_test_video};
use lobe_media::ffmpeg::{ContainerFormat, FfmpegConfig, FfmpegRunner, TranscodeOptions};
use lobe_media::image::{probe_image, ImageFormat as ImageContainer};
use lobe_media::MediaError;
use tempfile::tempdir;

const PNG_SIGNATURE: &[u8] = &[0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A];

fn assert_png_64x48(bytes: &[u8], label: &str) {
    assert!(
        bytes.starts_with(PNG_SIGNATURE),
        "{label}: frame should start with the PNG signature"
    );
    let metadata = probe_image(bytes)
        .unwrap_or_else(|error| panic!("{label}: frame should be a decodable PNG: {error}"));
    assert_eq!(metadata.format, ImageContainer::Png, "{label}");
    assert_eq!((metadata.width, metadata.height), (64, 48), "{label}");
}

#[tokio::test]
async fn probes_duration_and_extracts_frames_at_timestamps() {
    let runner = runner();
    let dir = tempdir().unwrap();
    let video = dir.path().join("source.webm");
    write_test_video(&runner, &video).await;

    let duration = runner.probe_duration(&video).await.unwrap();
    assert!(
        duration > Duration::from_millis(500) && duration < Duration::from_millis(1500),
        "expected ~1s duration, got {duration:?}"
    );

    let timestamps = [
        Duration::from_millis(0),
        Duration::from_millis(500),
        Duration::from_millis(900),
    ];
    let frames = runner.extract_frames_at(&video, &timestamps).await.unwrap();
    assert_eq!(frames.len(), 3);
    for (index, frame) in frames.iter().enumerate() {
        assert_png_64x48(frame, &format!("frame {index}"));
    }
    assert_ne!(
        frames[0], frames[1],
        "testsrc frames should differ over time"
    );

    assert!(runner
        .extract_frames_at(&video, &[])
        .await
        .unwrap()
        .is_empty());

    // A missing input fails through ffmpeg's non-zero exit status.
    let missing = dir.path().join("missing.webm");
    let error = runner
        .extract_frames_at(&missing, &[Duration::ZERO])
        .await
        .unwrap_err();
    assert!(
        matches!(error, MediaError::ProcessFailed { .. }),
        "expected ProcessFailed, got {error:?}"
    );
}

#[tokio::test]
async fn extracts_evenly_spaced_frames_by_count() {
    let runner = runner();
    let dir = tempdir().unwrap();
    let video = dir.path().join("source.webm");
    write_test_video(&runner, &video).await;

    let frames = runner.extract_frames(&video, 4).await.unwrap();
    assert_eq!(frames.len(), 4);
    for (index, frame) in frames.iter().enumerate() {
        assert_png_64x48(frame, &format!("count frame {index}"));
    }

    assert!(matches!(
        runner.extract_frames(&video, 0).await,
        Err(MediaError::InvalidInput(_))
    ));
}

#[tokio::test]
async fn transcodes_video_and_audio() {
    let runner = runner();
    let dir = tempdir().unwrap();
    let video = dir.path().join("source.webm");
    write_test_video(&runner, &video).await;

    // Video transcode: WebM (VP8/Opus) -> MP4 (MPEG-4/AAC).
    let mp4 = runner
        .transcode(&video, &TranscodeOptions::new(ContainerFormat::Mp4))
        .await
        .unwrap();
    assert!(!mp4.is_empty());
    let mp4_path = dir.path().join("converted.mp4");
    std::fs::write(&mp4_path, &mp4).unwrap();
    let mp4_duration = runner.probe_duration(&mp4_path).await.unwrap();
    assert!(
        mp4_duration > Duration::from_millis(500) && mp4_duration < Duration::from_millis(1500),
        "expected ~1s transcoded duration, got {mp4_duration:?}"
    );
    let mp4_frames = runner
        .extract_frames_at(&mp4_path, &[Duration::from_millis(200)])
        .await
        .unwrap();
    assert_png_64x48(&mp4_frames[0], "mp4 frame");

    // Width-limited transcode: 64x48 -> max width 32 reproduces 32x24.
    let scaled = runner
        .transcode(
            &video,
            &TranscodeOptions::new(ContainerFormat::WebM).with_max_width(32),
        )
        .await
        .unwrap();
    assert!(!scaled.is_empty());
    let scaled_path = dir.path().join("scaled.webm");
    std::fs::write(&scaled_path, &scaled).unwrap();
    let scaled_frames = runner
        .extract_frames_at(&scaled_path, &[Duration::from_millis(200)])
        .await
        .unwrap();
    let scaled_metadata = probe_image(&scaled_frames[0]).unwrap();
    assert_eq!(
        (scaled_metadata.width, scaled_metadata.height),
        (32, 24),
        "max_width=32 should halve 64x48 to 32x24"
    );

    // Audio-only transcode: MP3 from the same source's sine track.
    let mp3 = runner
        .transcode(&video, &TranscodeOptions::new(ContainerFormat::Mp3))
        .await
        .unwrap();
    assert!(!mp3.is_empty());
    let mp3_path = dir.path().join("audio.mp3");
    std::fs::write(&mp3_path, &mp3).unwrap();
    let mp3_duration = runner.probe_duration(&mp3_path).await.unwrap();
    assert!(
        mp3_duration > Duration::from_millis(500),
        "expected audible mp3 duration, got {mp3_duration:?}"
    );

    // Invalid max_width is rejected before spawning ffmpeg.
    let invalid = runner
        .transcode(
            &video,
            &TranscodeOptions::new(ContainerFormat::WebM).with_max_width(0),
        )
        .await;
    assert!(matches!(invalid, Err(MediaError::InvalidInput(_))));
}

#[tokio::test]
async fn run_enforces_timeout_and_reports_failures() {
    let impatient = FfmpegRunner::new(
        FfmpegConfig::default()
            .with_ffmpeg_binary("/bin/sleep")
            .with_timeout(Duration::from_millis(100)),
    );
    let start = Instant::now();
    let result = impatient.run(&["5"]).await;
    assert!(
        matches!(result, Err(MediaError::Timeout(_))),
        "expected Timeout, got {result:?}"
    );
    assert!(
        start.elapsed() < Duration::from_secs(2),
        "timeout should abort the 5s process quickly"
    );

    let failing = FfmpegRunner::new(FfmpegConfig::default().with_ffmpeg_binary("/bin/false"));
    let error = failing.run(&["ignored"]).await.unwrap_err();
    assert!(
        matches!(error, MediaError::ProcessFailed { code: Some(1), .. }),
        "expected exit code 1, got {error:?}"
    );

    let missing_binary = FfmpegRunner::new(
        FfmpegConfig::default().with_ffmpeg_binary("/nonexistent/ffmpeg-lobe-test"),
    );
    let error = missing_binary.run(&["-version"]).await.unwrap_err();
    assert!(
        matches!(error, MediaError::ProcessSpawn { .. }),
        "expected ProcessSpawn, got {error:?}"
    );
}

#[tokio::test]
async fn semaphore_caps_concurrent_runs() {
    let runner = FfmpegRunner::new(
        FfmpegConfig::default()
            .with_ffmpeg_binary("/bin/sleep")
            .with_timeout(Duration::from_secs(5))
            .with_max_concurrent(2),
    );
    assert_eq!(runner.available_permits(), 2);

    let start = Instant::now();
    let mut tasks = Vec::new();
    for _ in 0..4 {
        let runner = runner.clone();
        tasks.push(tokio::spawn(async move { runner.run(&["0.2"]).await }));
    }

    // Wait until both permits are held by in-flight tasks.
    let deadline = Instant::now() + Duration::from_secs(2);
    while runner.available_permits() > 0 && Instant::now() < deadline {
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    assert_eq!(
        runner.available_permits(),
        0,
        "expected permits to be exhausted while tasks run"
    );

    for task in tasks {
        task.await.unwrap().unwrap();
    }
    let elapsed = start.elapsed();
    assert!(
        elapsed >= Duration::from_millis(350),
        "4 runs of 0.2s with 2 permits should serialize into ~0.4s, took {elapsed:?}"
    );
    assert_eq!(runner.available_permits(), 2);
}

#[tokio::test]
async fn reports_ffmpeg_version() {
    let runner = runner();
    let output = runner.run(&["-hide_banner", "-version"]).await.unwrap();
    let stdout = String::from_utf8_lossy(&output.stdout);
    assert!(
        stdout.contains("ffmpeg version"),
        "unexpected stdout: {stdout}"
    );
}
