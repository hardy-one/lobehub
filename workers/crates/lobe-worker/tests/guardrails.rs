mod common;

use std::time::Duration;

use common::{docx_fixture, png_fixture, start_worker, test_config, webm_fixture};
use lobe_proto::internal::v1 as pb;
use lobe_worker::{OverloadPolicy, WorkerConfig};
use tonic::{Code, Request};

#[tokio::test]
async fn malformed_and_unsupported_documents_are_invalid_argument() {
    let (server, mut client) = start_worker(test_config()).await;

    let corrupt = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: b"%PDF-1.4\nnot a valid pdf body".to_vec(),
            format: Some(pb::DocumentFormat::Pdf as i32),
            filename: String::new(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(corrupt.code(), Code::InvalidArgument);
    assert!(corrupt.message().contains("corrupt pdf document"));
    assert!(!corrupt.message().contains("/tmp"));

    let unsupported = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: b"data".to_vec(),
            format: None,
            filename: "photo.png".to_owned(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(unsupported.code(), Code::InvalidArgument);

    let empty = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: Vec::new(),
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(empty.code(), Code::InvalidArgument);

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn parse_and_archive_size_limits_return_resource_exhausted() {
    let config = WorkerConfig {
        max_input_bytes: 1024,
        max_message_size: 64 * 1024,
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;

    let too_large = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: vec![b'a'; 2048],
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(too_large.code(), Code::ResourceExhausted);
    assert!(too_large.message().contains("max_input_bytes"));

    // Per-request parse max_bytes cap is enforced by lobe-parse.
    let request_cap = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: vec![b'a'; 200],
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: Some(pb::DocumentParseOptions {
                max_bytes: Some(10),
                zip_limits: None,
            }),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(request_cap.code(), Code::ResourceExhausted);

    // Zip entry budget: DOCX has 3 entries, cap at 1.
    let zip_limit = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: docx_fixture(),
            format: Some(pb::DocumentFormat::Docx as i32),
            filename: String::new(),
            parse_options: Some(pb::DocumentParseOptions {
                max_bytes: None,
                zip_limits: Some(pb::ZipLimits {
                    max_entries: Some(1),
                    max_entry_bytes: None,
                    max_total_bytes: None,
                }),
            }),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(zip_limit.code(), Code::ResourceExhausted);

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn token_limits_return_resource_exhausted() {
    let config = WorkerConfig {
        max_token_batch: 2,
        max_token_text_bytes: 8,
        max_token_total_bytes: 12,
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;

    let batch = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_owned(),
            texts: vec!["a".to_owned(), "b".to_owned(), "c".to_owned()],
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(batch.code(), Code::ResourceExhausted);
    assert!(batch.message().contains("max_token_batch"));

    let item = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_owned(),
            texts: vec!["123456789".to_owned()],
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(item.code(), Code::ResourceExhausted);
    assert!(item.message().contains("max_token_text_bytes"));

    let total = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_owned(),
            texts: vec!["123456789".to_owned(), "1".to_owned()],
            request_options: None,
        }))
        .await
        .unwrap_err();
    // First text already exceeds the per-item cap; use two 6-byte texts to hit
    // the total-byte cap instead.
    assert_eq!(total.code(), Code::ResourceExhausted);

    let total_config = WorkerConfig {
        max_token_batch: 4,
        max_token_text_bytes: 64,
        max_token_total_bytes: 10,
        ..test_config()
    };
    drop(client);
    server.shutdown().await.expect("shutdown should succeed");
    let (server, mut client) = start_worker(total_config).await;
    let total_error = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_owned(),
            texts: vec!["123456".to_owned(), "123456".to_owned()],
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(total_error.code(), Code::ResourceExhausted);
    assert!(total_error.message().contains("max_token_total_bytes"));
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn image_bytes_pixels_and_dimension_limits_return_resource_exhausted() {
    let png = png_fixture(64, 40);

    let byte_config = WorkerConfig {
        max_image_bytes: 32,
        ..test_config()
    };
    let (server, mut client) = start_worker(byte_config).await;
    let status = client
        .probe_image(Request::new(pb::ProbeImageRequest {
            content: png.clone(),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_image_bytes"));
    server.shutdown().await.expect("shutdown should succeed");

    let pixel_config = WorkerConfig {
        max_image_pixels: 1000,
        ..test_config()
    };
    let (server, mut client) = start_worker(pixel_config).await;
    let status = client
        .probe_image(Request::new(pb::ProbeImageRequest {
            content: png.clone(),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_image_pixels"));
    server.shutdown().await.expect("shutdown should succeed");

    let dimension_config = WorkerConfig {
        max_image_dimension: 32,
        ..test_config()
    };
    let (server, mut client) = start_worker(dimension_config).await;
    let status = client
        .probe_image(Request::new(pb::ProbeImageRequest {
            content: png,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_image_dimension"));
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn max_message_size_rejects_oversized_requests() {
    let config = WorkerConfig {
        max_message_size: 1024,
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;
    let status = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: vec![b'a'; 4096],
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert!(
        matches!(
            status.code(),
            Code::ResourceExhausted | Code::InvalidArgument | Code::OutOfRange
        ),
        "unexpected code for oversized message: {:?} ({})",
        status.code(),
        status.message()
    );
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn frame_and_output_limits_return_resource_exhausted() {
    let config = WorkerConfig {
        max_frames: 2,
        max_output_bytes: 64,
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;

    let frames = client
        .extract_frames(Request::new(pb::ExtractFramesRequest {
            content: b"placeholder".to_vec(),
            request_options: None,
            selection: Some(pb::extract_frames_request::Selection::FrameCount(3)),
        }))
        .await
        .unwrap_err();
    assert_eq!(frames.code(), Code::ResourceExhausted);
    assert!(frames.message().contains("max_frames"));

    let timestamps = client
        .extract_frames(Request::new(pb::ExtractFramesRequest {
            content: b"placeholder".to_vec(),
            request_options: None,
            selection: Some(pb::extract_frames_request::Selection::Timestamps(
                pb::FrameTimestamps {
                    timestamps_ms: vec![0, 100, 200],
                },
            )),
        }))
        .await
        .unwrap_err();
    assert_eq!(timestamps.code(), Code::ResourceExhausted);

    let video = webm_fixture().await;
    let output = client
        .transcode_media(Request::new(pb::TranscodeMediaRequest {
            content: video,
            container: pb::ContainerFormat::Mp4 as i32,
            video_codec: None,
            audio_codec: None,
            max_width: None,
            video_bitrate: None,
            audio_bitrate: None,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(output.code(), Code::ResourceExhausted);
    assert!(output.message().contains("max_output_bytes"));

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn concurrency_semaphore_bounds_in_flight_requests() {
    let config = WorkerConfig {
        max_concurrency: 2,
        ..test_config()
    };
    let (server, client) = start_worker(config).await;
    let video = webm_fixture().await;

    let mut handles = Vec::new();
    for _ in 0..6 {
        let mut client = client.clone();
        let video = video.clone();
        handles.push(tokio::spawn(async move {
            client
                .transcode_media(Request::new(pb::TranscodeMediaRequest {
                    content: video,
                    container: pb::ContainerFormat::Mp4 as i32,
                    video_codec: None,
                    audio_codec: None,
                    max_width: None,
                    video_bitrate: None,
                    audio_bitrate: None,
                    request_options: None,
                }))
                .await
        }));
    }
    for handle in handles {
        let result = handle.await.expect("task should not panic");
        assert!(result.is_ok(), "request should succeed: {result:?}");
    }
    let stats = server.stats();
    assert_eq!(
        stats.max_in_flight_observed, 2,
        "semaphore should allow exactly 2 in-flight requests, stats={stats:?}"
    );
    assert!(stats.in_flight == 0);
    assert!(stats.completed >= 6);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn reject_overload_policy_refuses_when_saturated() {
    let config = WorkerConfig {
        max_concurrency: 1,
        overload_policy: OverloadPolicy::Reject,
        ..test_config()
    };
    let (server, client) = start_worker(config).await;
    let video = webm_fixture().await;

    let mut slow_client = client.clone();
    let slow_video = video.clone();
    let slow = tokio::spawn(async move {
        slow_client
            .extract_frames(Request::new(pb::ExtractFramesRequest {
                content: slow_video,
                request_options: None,
                selection: Some(pb::extract_frames_request::Selection::FrameCount(8)),
            }))
            .await
    });
    wait_for_in_flight(&server, 1).await;

    let mut fast_client = client.clone();
    let rejected = fast_client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_owned(),
            texts: vec!["hello".to_owned()],
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(rejected.code(), Code::ResourceExhausted);
    assert!(rejected.message().contains("concurrency limit"));

    let result = slow.await.expect("slow task should not panic");
    assert!(result.is_ok(), "first request should still succeed");
    let stats = server.stats();
    assert!(stats.rejected_overload >= 1);
    assert_eq!(stats.max_in_flight_observed, 1);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn queue_policy_times_out_waiting_for_a_permit() {
    let config = WorkerConfig {
        max_concurrency: 1,
        overload_policy: OverloadPolicy::Queue,
        ..test_config()
    };
    let (server, client) = start_worker(config).await;
    let video = webm_fixture().await;

    let mut slow_client = client.clone();
    let slow = tokio::spawn(async move {
        slow_client
            .extract_frames(Request::new(pb::ExtractFramesRequest {
                content: video,
                request_options: None,
                selection: Some(pb::extract_frames_request::Selection::FrameCount(8)),
            }))
            .await
    });
    wait_for_in_flight(&server, 1).await;

    let mut queued_client = client.clone();
    let queued = queued_client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_owned(),
            texts: vec!["hello".to_owned()],
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(20),
            }),
        }))
        .await
        .unwrap_err();
    assert_eq!(queued.code(), Code::ResourceExhausted);

    let result = slow.await.expect("slow task should not panic");
    assert!(result.is_ok(), "first request should still succeed");
    server.shutdown().await.expect("shutdown should succeed");
}

async fn wait_for_in_flight(server: &lobe_worker::RunningServer, expected: usize) {
    for _ in 0..400 {
        if server.stats().in_flight >= expected {
            return;
        }
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    panic!(
        "timed out waiting for in_flight >= {expected}, stats={:?}",
        server.stats()
    );
}
