mod common;

use std::time::{Duration, Instant};

use common::{
    child_media_processes, long_mp4_fixture, start_worker, temp_entries_for_current_process,
    test_config,
};
use lobe_proto::internal::v1 as pb;
use tonic::{Code, Request};

#[tokio::test]
async fn ffmpeg_timeout_kills_and_reaps_child_and_cleans_temp_files() {
    let before_tmp = temp_entries_for_current_process();
    assert!(
        before_tmp.is_empty(),
        "unexpected pre-existing worker temp entries: {before_tmp:?}"
    );
    assert!(child_media_processes().is_empty());

    let (server, mut client) = start_worker(test_config()).await;
    let video = long_mp4_fixture().await;
    let cancel_video = video.clone();

    let started = Instant::now();
    let status = client
        .transcode_media(Request::new(pb::TranscodeMediaRequest {
            content: video,
            container: pb::ContainerFormat::Webm as i32,
            video_codec: None,
            audio_codec: None,
            max_width: Some(160),
            video_bitrate: None,
            audio_bitrate: None,
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(100),
            }),
        }))
        .await
        .unwrap_err();
    let elapsed = started.elapsed();
    assert_eq!(status.code(), Code::DeadlineExceeded, "status={status:?}");
    assert!(
        elapsed < Duration::from_secs(3),
        "timeout should return promptly, took {elapsed:?}"
    );
    assert!(elapsed >= Duration::from_millis(80), "elapsed={elapsed:?}");

    // The handler returns only after the ffmpeg child has been killed and
    // awaited; no child or zombie should remain.
    tokio::time::sleep(Duration::from_millis(50)).await;
    let children = child_media_processes();
    assert!(
        children.is_empty(),
        "ffmpeg child was not reaped after timeout: {children:?}"
    );

    let after_tmp = temp_entries_for_current_process();
    assert!(
        after_tmp.is_empty(),
        "worker/lobe-media temp directories leaked after timeout: {after_tmp:?}"
    );

    let stats = server.stats();
    assert!(stats.timed_out >= 1, "stats={stats:?}");
    assert_eq!(stats.in_flight, 0, "stats={stats:?}");

    // Dropping an in-flight ffmpeg future (client cancellation path) also kills
    // and reaps the child and removes lobe-media temp directories.
    let cancel_dir = tempfile::tempdir().unwrap();
    let cancel_input = cancel_dir.path().join("input.mp4");
    tokio::fs::write(&cancel_input, cancel_video).await.unwrap();
    let cancel_runner = common::ffmpeg_runner().with_timeout(Duration::from_secs(30));
    let cancel_task = tokio::spawn(async move {
        cancel_runner
            .transcode(
                &cancel_input,
                &lobe_media::ffmpeg::TranscodeOptions::new(
                    lobe_media::ffmpeg::ContainerFormat::WebM,
                ),
            )
            .await
    });
    tokio::time::sleep(Duration::from_millis(100)).await;
    assert!(
        !child_media_processes().is_empty(),
        "ffmpeg should be running before the future is cancelled"
    );
    cancel_task.abort();
    let _ = cancel_task.await;
    for _ in 0..200 {
        if child_media_processes().is_empty() && temp_entries_for_current_process().is_empty() {
            break;
        }
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
    assert!(
        child_media_processes().is_empty(),
        "ffmpeg child was not reaped after cancellation"
    );
    assert!(
        temp_entries_for_current_process().is_empty(),
        "temp directories leaked after cancellation"
    );
    drop(cancel_dir);

    // A normal operation after the timeout still works and also leaves no temp
    // directories behind.
    let probe = client
        .probe_media(Request::new(pb::ProbeMediaRequest {
            content: webm_for_followup().await,
            request_options: None,
        }))
        .await
        .expect("follow-up probe should succeed")
        .into_inner();
    assert!(probe.duration_ms > 0);
    assert!(temp_entries_for_current_process().is_empty());

    server.shutdown().await.expect("shutdown should succeed");
}

async fn webm_for_followup() -> Vec<u8> {
    common::webm_fixture().await
}
