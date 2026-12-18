mod common;

use std::time::{Duration, Instant};

use common::{start_worker, test_config, webm_fixture, WorkerClient};
use lobe_collab::CollabDoc;
use lobe_proto::internal::v1 as pb;
use pb::create_collab_document_request::Source;
use pb::edit_collab_document_request::Edit;
use tonic::{Code, Request, Status};

use lobe_worker::{OverloadPolicy, WorkerConfig};

fn assert_safe(status: &Status) {
    let message = status.message();
    assert!(
        !message.is_empty(),
        "status message should explain the failure"
    );
    assert!(
        !message.contains('/'),
        "status leaked a path or slash: {message}"
    );
    assert!(
        !message.contains("panicked"),
        "status leaked a panic: {message}"
    );
    assert!(
        !message.contains("src/"),
        "status leaked source path: {message}"
    );
}

async fn create_markdown(
    client: &mut WorkerClient,
    markdown: &[u8],
) -> Result<pb::CreateCollabDocumentResponse, Status> {
    client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::Markdown(markdown.to_vec())),
            client_id: Some(1),
            request_options: None,
        }))
        .await
        .map(|response| response.into_inner())
}

async fn apply(
    client: &mut WorkerClient,
    snapshot: Vec<u8>,
    state_update: Vec<u8>,
    updates: Vec<Vec<u8>>,
) -> Result<pb::ApplyCollabUpdatesResponse, Status> {
    client
        .apply_collab_updates(Request::new(pb::ApplyCollabUpdatesRequest {
            snapshot,
            state_update,
            updates,
            request_options: None,
        }))
        .await
        .map(|response| response.into_inner())
}

async fn compress(
    client: &mut WorkerClient,
    updates: Vec<Vec<u8>>,
) -> Result<pb::CompressCollabUpdatesResponse, Status> {
    client
        .compress_collab_updates(Request::new(pb::CompressCollabUpdatesRequest {
            updates,
            request_options: None,
        }))
        .await
        .map(|response| response.into_inner())
}

async fn project(
    client: &mut WorkerClient,
    snapshot: Vec<u8>,
) -> Result<pb::ProjectCollabDocumentResponse, Status> {
    client
        .project_collab_document(Request::new(pb::ProjectCollabDocumentRequest {
            snapshot,
            state_update: Vec::new(),
            request_options: None,
        }))
        .await
        .map(|response| response.into_inner())
}

#[tokio::test]
async fn collab_error_mapping_is_specific_and_leaks_no_internals() {
    let (server, mut client) = start_worker(test_config()).await;
    let valid = create_markdown(&mut client, b"Hello world\n")
        .await
        .expect("fixture create should succeed");
    let valid_snapshot = valid.snapshot.clone();

    let status = client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: None,
            client_id: None,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::Markdown(b"x".to_vec())),
            client_id: Some(1u64 << 53),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = create_markdown(&mut client, b"![alt](image.png)")
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert!(status.message().contains("unsupported"));
    assert_safe(&status);

    let status = create_markdown(&mut client, &[0xff, 0xfe])
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::BlockJson(b"{not-json}".to_vec())),
            client_id: Some(1),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::BlockJson(br#"{"version":2,"blocks":[]}"#.to_vec())),
            client_id: Some(1),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = apply(
        &mut client,
        valid_snapshot.clone(),
        Vec::new(),
        vec![Vec::new()],
    )
    .await
    .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = apply(
        &mut client,
        valid_snapshot.clone(),
        Vec::new(),
        vec![vec![0xff]],
    )
    .await
    .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let client_doc = CollabDoc::with_client_id(9);
    client_doc.insert_text(0, "Hi").unwrap();
    let valid_update = client_doc.state_update_v1().unwrap();
    let status = apply(
        &mut client,
        valid_snapshot.clone(),
        Vec::new(),
        vec![valid_update[..valid_update.len() / 2].to_vec()],
    )
    .await
    .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let truncated = valid_snapshot[..valid_snapshot.len() / 2].to_vec();
    let mut wrong_version = valid_snapshot.clone();
    wrong_version[4] = 99;
    for corrupt in [b"not a snapshot".to_vec(), truncated, wrong_version] {
        let status = apply(&mut client, corrupt, Vec::new(), Vec::new())
            .await
            .unwrap_err();
        assert_eq!(status.code(), Code::DataLoss);
        assert_safe(&status);
    }

    let status = apply(&mut client, Vec::new(), vec![0xff], Vec::new())
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = apply(
        &mut client,
        valid_snapshot.clone(),
        valid.state_update.clone(),
        Vec::new(),
    )
    .await
    .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = apply(&mut client, Vec::new(), Vec::new(), Vec::new())
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = client
        .sync_collab_document(Request::new(pb::SyncCollabDocumentRequest {
            snapshot: valid_snapshot.clone(),
            state_update: Vec::new(),
            remote_state_vector: vec![0xff],
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = client
        .sync_collab_document(Request::new(pb::SyncCollabDocumentRequest {
            snapshot: valid_snapshot.clone(),
            state_update: Vec::new(),
            remote_state_vector: Vec::new(),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = compress(&mut client, vec![Vec::new()]).await.unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: valid_snapshot.clone(),
            state_update: Vec::new(),
            edit: None,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: valid_snapshot.clone(),
            state_update: Vec::new(),
            edit: Some(Edit::Insert(pb::CollabInsertText {
                offset: 999,
                text: "x".to_owned(),
            })),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert!(status.message().contains("out of bounds"));
    assert_safe(&status);

    let status = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: valid_snapshot.clone(),
            state_update: Vec::new(),
            edit: Some(Edit::Delete(pb::CollabDeleteText {
                offset: 11,
                length: 10,
            })),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let status = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: valid_snapshot.clone(),
            state_update: Vec::new(),
            edit: Some(Edit::Insert(pb::CollabInsertText {
                offset: 0,
                text: "<div>".to_owned(),
            })),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert_safe(&status);

    let emoji = create_markdown(&mut client, "😀".as_bytes())
        .await
        .expect("emoji create should succeed");
    let status = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: emoji.snapshot,
            state_update: Vec::new(),
            edit: Some(Edit::Insert(pb::CollabInsertText {
                offset: 1,
                text: "x".to_owned(),
            })),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);
    assert!(status.message().contains("out of bounds"));
    assert_safe(&status);

    let status = project(&mut client, b"LCS1\x01garbage".to_vec())
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::DataLoss);
    assert_safe(&status);

    let follow_up = create_markdown(&mut client, b"still alive\n")
        .await
        .expect("worker should remain healthy after error requests");
    assert!(!follow_up.snapshot.is_empty());
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn collab_input_limits_return_resource_exhausted() {
    let config = WorkerConfig {
        max_collab_markdown_bytes: 16,
        max_collab_block_json_bytes: 24,
        max_collab_update_bytes: 128,
        max_collab_snapshot_bytes: 4096,
        max_collab_updates: 2,
        max_collab_state_vector_bytes: 16,
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;
    let empty_snapshot = CollabDoc::with_client_id(1).snapshot().unwrap();

    let status = create_markdown(&mut client, &[b'a'; 17]).await.unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_markdown_bytes"));

    let status = client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::BlockJson(vec![b'{'; 25])),
            client_id: Some(1),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_block_json_bytes"));

    let status = apply(
        &mut client,
        empty_snapshot.clone(),
        Vec::new(),
        vec![vec![0, 0]; 3],
    )
    .await
    .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_updates"));

    let status = apply(
        &mut client,
        empty_snapshot.clone(),
        Vec::new(),
        vec![vec![0u8; 129]],
    )
    .await
    .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_update_bytes"));

    let status = apply(&mut client, Vec::new(), vec![0u8; 129], Vec::new())
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_update_bytes"));

    let status = apply(&mut client, vec![0u8; 4097], Vec::new(), Vec::new())
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_snapshot_bytes"));

    let status = compress(&mut client, vec![vec![0, 0]; 3])
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_updates"));

    let status = compress(&mut client, vec![vec![0u8; 129]])
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_update_bytes"));

    let status = client
        .sync_collab_document(Request::new(pb::SyncCollabDocumentRequest {
            snapshot: empty_snapshot.clone(),
            state_update: Vec::new(),
            remote_state_vector: vec![0u8; 17],
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_state_vector_bytes"));

    let status = project(&mut client, vec![0u8; 4097]).await.unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_snapshot_bytes"));

    let status = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: empty_snapshot,
            state_update: Vec::new(),
            edit: Some(Edit::Insert(pb::CollabInsertText {
                offset: 0,
                text: "a".repeat(17),
            })),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_markdown_bytes"));

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn collab_output_limits_return_resource_exhausted() {
    let snapshot = CollabDoc::from_markdown_with_client_id(1, "Hello world")
        .unwrap()
        .snapshot()
        .unwrap();

    let markdown_cap = WorkerConfig {
        max_collab_markdown_bytes: 4,
        max_collab_block_json_bytes: 4096,
        max_collab_snapshot_bytes: 4096,
        ..test_config()
    };
    let (server, mut client) = start_worker(markdown_cap).await;
    let status = project(&mut client, snapshot.clone()).await.unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_markdown_bytes"));
    server.shutdown().await.expect("shutdown should succeed");

    let block_json_cap = WorkerConfig {
        max_collab_markdown_bytes: 4096,
        max_collab_block_json_bytes: 8,
        max_collab_snapshot_bytes: 4096,
        ..test_config()
    };
    let (server, mut client) = start_worker(block_json_cap).await;
    let status = project(&mut client, snapshot).await.unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_block_json_bytes"));
    server.shutdown().await.expect("shutdown should succeed");

    let snapshot_cap = WorkerConfig {
        max_collab_snapshot_bytes: 50,
        max_collab_update_bytes: 1024,
        ..test_config()
    };
    let (server, mut client) = start_worker(snapshot_cap).await;
    let client_doc = CollabDoc::with_client_id(2);
    client_doc.insert_text(0, &"x".repeat(200)).unwrap();
    let update = client_doc.state_update_v1().unwrap();
    let status = apply(&mut client, Vec::new(), vec![0, 0], vec![update])
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_snapshot_bytes"));
    server.shutdown().await.expect("shutdown should succeed");

    let update_cap = WorkerConfig {
        max_collab_update_bytes: 4,
        max_collab_snapshot_bytes: 4096,
        ..test_config()
    };
    let (server, mut client) = start_worker(update_cap).await;
    let status = create_markdown(&mut client, b"hello").await.unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_update_bytes"));
    server.shutdown().await.expect("shutdown should succeed");

    let state_vector_cap = WorkerConfig {
        max_collab_state_vector_bytes: 2,
        ..test_config()
    };
    let (server, mut client) = start_worker(state_vector_cap).await;
    let status = create_markdown(&mut client, b"hello").await.unwrap_err();
    assert_eq!(status.code(), Code::ResourceExhausted);
    assert!(status.message().contains("max_collab_state_vector_bytes"));
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn collab_shares_concurrency_semaphore_with_other_rpcs() {
    let config = WorkerConfig {
        max_concurrency: 1,
        overload_policy: OverloadPolicy::Reject,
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

    let mut collab_client = client.clone();
    let rejected = collab_client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::Markdown(b"blocked".to_vec())),
            client_id: Some(1),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(rejected.code(), Code::ResourceExhausted);
    assert!(rejected.message().contains("concurrency limit"));
    assert_safe(&rejected);

    let slow_result = slow.await.expect("slow task should not panic");
    assert!(slow_result.is_ok(), "first request should still succeed");
    let stats = server.stats();
    assert!(stats.rejected_overload >= 1);
    assert_eq!(stats.max_in_flight_observed, 1);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn collab_queue_policy_times_out_waiting_for_permit() {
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

    let mut collab_client = client.clone();
    let queued = collab_client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::Markdown(b"queued".to_vec())),
            client_id: Some(1),
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(20),
            }),
        }))
        .await
        .unwrap_err();
    assert_eq!(queued.code(), Code::ResourceExhausted);
    assert_safe(&queued);

    let slow_result = slow.await.expect("slow task should not panic");
    assert!(slow_result.is_ok(), "first request should still succeed");
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn concurrent_collab_requests_respect_semaphore() {
    let config = WorkerConfig {
        max_concurrency: 2,
        ..test_config()
    };
    let (server, client) = start_worker(config).await;
    let markdown = "paragraph text for concurrency\n\n".repeat(2000);

    let mut handles = Vec::new();
    for index in 0..8u64 {
        let mut client = client.clone();
        let content = format!("{markdown}{index}\n").into_bytes();
        handles.push(tokio::spawn(async move {
            client
                .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
                    source: Some(Source::Markdown(content)),
                    client_id: Some(index + 1),
                    request_options: None,
                }))
                .await
        }));
    }
    for handle in handles {
        let result = handle.await.expect("task should not panic");
        assert!(result.is_ok(), "collab request should succeed: {result:?}");
    }
    let stats = server.stats();
    assert!(stats.max_in_flight_observed >= 1);
    assert!(stats.max_in_flight_observed <= 2);
    assert_eq!(stats.in_flight, 0);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn collab_timeout_and_client_cancellation_keep_worker_healthy() {
    let (server, client) = start_worker(test_config()).await;
    let big_markdown = "# H\n\nparagraph text\n\n".repeat(100_000);

    let mut timeout_client = client.clone();
    let started = Instant::now();
    let status = timeout_client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::Markdown(big_markdown.as_bytes().to_vec())),
            client_id: Some(1),
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(1),
            }),
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::DeadlineExceeded);
    assert_safe(&status);
    assert!(started.elapsed() < Duration::from_secs(3));
    wait_for_drain(&server).await;
    assert_eq!(server.stats().in_flight, 0);
    assert!(server.stats().timed_out >= 1);

    let mut cancel_client = client.clone();
    let cancel_markdown = big_markdown.into_bytes();
    let task = tokio::spawn(async move {
        cancel_client
            .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
                source: Some(Source::Markdown(cancel_markdown)),
                client_id: Some(2),
                request_options: Some(pb::RequestOptions {
                    timeout_ms: Some(30_000),
                }),
            }))
            .await
    });
    wait_for_in_flight(&server, 1).await;
    task.abort();
    let joined = task.await;
    assert!(joined.is_err() && joined.unwrap_err().is_cancelled());
    wait_for_drain(&server).await;
    assert_eq!(server.stats().in_flight, 0);

    let mut follow_up_client = client.clone();
    let follow_up = follow_up_client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(Source::Markdown(b"after cancel".to_vec())),
            client_id: Some(3),
            request_options: None,
        }))
        .await
        .expect("worker should still serve collab requests after cancellation");
    assert!(!follow_up.into_inner().snapshot.is_empty());
    server.shutdown().await.expect("shutdown should succeed");
}

async fn wait_for_in_flight(server: &lobe_worker::RunningServer, expected: usize) {
    for _ in 0..500 {
        if server.stats().in_flight >= expected {
            return;
        }
        tokio::time::sleep(Duration::from_millis(2)).await;
    }
    panic!(
        "timed out waiting for in_flight >= {expected}, stats={:?}",
        server.stats()
    );
}

async fn wait_for_drain(server: &lobe_worker::RunningServer) {
    for _ in 0..1000 {
        if server.stats().in_flight == 0 {
            return;
        }
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    panic!(
        "timed out waiting for in_flight to drain, stats={:?}",
        server.stats()
    );
}
