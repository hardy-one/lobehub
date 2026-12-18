mod common;

use common::{start_worker, test_config, WorkerClient};
use lobe_collab::{BlockDoc, CollabDoc};
use lobe_proto::internal::v1 as pb;
use pb::create_collab_document_request::Source;
use pb::edit_collab_document_request::Edit;
use tonic::Request;

async fn create(
    client: &mut WorkerClient,
    markdown: Option<Vec<u8>>,
    block_json: Option<Vec<u8>>,
    client_id: Option<u64>,
) -> pb::CreateCollabDocumentResponse {
    let source = match (markdown, block_json) {
        (Some(markdown), None) => Source::Markdown(markdown),
        (None, Some(block_json)) => Source::BlockJson(block_json),
        _ => unreachable!("exactly one create source must be provided"),
    };
    client
        .create_collab_document(Request::new(pb::CreateCollabDocumentRequest {
            source: Some(source),
            client_id,
            request_options: None,
        }))
        .await
        .expect("create should succeed")
        .into_inner()
}

async fn apply(
    client: &mut WorkerClient,
    snapshot: Vec<u8>,
    updates: Vec<Vec<u8>>,
) -> pb::ApplyCollabUpdatesResponse {
    client
        .apply_collab_updates(Request::new(pb::ApplyCollabUpdatesRequest {
            snapshot,
            state_update: Vec::new(),
            updates,
            request_options: None,
        }))
        .await
        .expect("apply should succeed")
        .into_inner()
}

async fn project(
    client: &mut WorkerClient,
    snapshot: Vec<u8>,
) -> pb::ProjectCollabDocumentResponse {
    client
        .project_collab_document(Request::new(pb::ProjectCollabDocumentRequest {
            snapshot,
            state_update: Vec::new(),
            request_options: None,
        }))
        .await
        .expect("projection should succeed")
        .into_inner()
}

async fn compress(
    client: &mut WorkerClient,
    updates: Vec<Vec<u8>>,
) -> pb::CompressCollabUpdatesResponse {
    client
        .compress_collab_updates(Request::new(pb::CompressCollabUpdatesRequest {
            updates,
            request_options: None,
        }))
        .await
        .expect("compress should succeed")
        .into_inner()
}

#[tokio::test]
async fn create_from_markdown_and_block_json_matches_collab_projection() {
    let (server, mut client) = start_worker(test_config()).await;
    let markdown = "# Board\n\nHello **world**\n";
    let from_markdown = create(
        &mut client,
        Some(markdown.as_bytes().to_vec()),
        None,
        Some(42),
    )
    .await;
    assert_eq!(from_markdown.client_id, 42);

    let expected_block = BlockDoc::from_markdown(markdown).unwrap();
    let expected_json = expected_block.to_json_bytes().unwrap();
    let expected_markdown = expected_block.to_markdown().unwrap();

    let projected = project(&mut client, from_markdown.snapshot.clone()).await;
    assert_eq!(projected.block_json, expected_json);
    assert_eq!(projected.markdown, expected_markdown.as_bytes());
    assert_eq!(projected.state_vector, from_markdown.state_vector);

    let projected_from_update = client
        .project_collab_document(Request::new(pb::ProjectCollabDocumentRequest {
            snapshot: Vec::new(),
            state_update: from_markdown.state_update.clone(),
            request_options: None,
        }))
        .await
        .expect("projection from state update should succeed")
        .into_inner();
    assert_eq!(projected_from_update.block_json, expected_json);
    assert_eq!(projected_from_update.markdown, expected_markdown.as_bytes());
    assert_eq!(
        projected_from_update.state_vector,
        from_markdown.state_vector
    );

    let from_block_json = create(&mut client, None, Some(expected_json), Some(42)).await;
    assert_eq!(from_block_json.client_id, 42);
    assert_eq!(from_block_json.snapshot, from_markdown.snapshot);
    assert_eq!(from_block_json.state_update, from_markdown.state_update);
    assert_eq!(from_block_json.state_vector, from_markdown.state_vector);

    let restored = CollabDoc::from_snapshot(&from_markdown.snapshot).unwrap();
    assert_eq!(restored.to_block_doc().unwrap(), expected_block);
    assert_eq!(restored.state_vector().unwrap(), from_markdown.state_vector);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn create_without_client_id_is_nondeterministic_but_projects_identically() {
    let (server, mut client) = start_worker(test_config()).await;
    let markdown = b"# Random\n\nsame body\n";

    let first = create(&mut client, Some(markdown.to_vec()), None, None).await;
    let second = create(&mut client, Some(markdown.to_vec()), None, None).await;
    assert_ne!(first.client_id, second.client_id);
    assert_ne!(
        first.snapshot, second.snapshot,
        "independent materialization without a shared client id changes CRDT history"
    );
    assert_ne!(first.state_update, second.state_update);

    let first_projection = project(&mut client, first.snapshot).await;
    let second_projection = project(&mut client, second.snapshot).await;
    assert_eq!(first_projection.block_json, second_projection.block_json);
    assert_eq!(first_projection.markdown, second_projection.markdown);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn multi_client_concurrent_updates_converge_in_any_order() {
    let (server, mut client) = start_worker(test_config()).await;
    let base = CollabDoc::from_markdown_with_client_id(1, "Hello world\n").unwrap();
    let base_update = base.state_update_v1().unwrap();
    let base_snapshot = base.snapshot().unwrap();

    let alice = CollabDoc::with_client_id(2);
    let bob = CollabDoc::with_client_id(3);
    alice.apply_update(&base_update).unwrap();
    bob.apply_update(&base_update).unwrap();

    let sv = alice.state_vector().unwrap();
    alice.insert_text(5, " brave").unwrap();
    let alice_update = alice.diff_update_v1(&sv).unwrap();

    let sv = bob.state_vector().unwrap();
    bob.delete_text(6, 5).unwrap();
    bob.insert_text(6, "there").unwrap();
    let bob_update = bob.diff_update_v1(&sv).unwrap();

    let forward = apply(
        &mut client,
        base_snapshot.clone(),
        vec![alice_update.clone(), bob_update.clone()],
    )
    .await;
    let reverse = apply(&mut client, base_snapshot, vec![bob_update, alice_update]).await;
    assert_eq!(forward.state_vector, reverse.state_vector);
    assert_eq!(forward.snapshot, reverse.snapshot);
    assert_eq!(forward.state_update, reverse.state_update);
    assert!(forward.changed);
    assert!(reverse.changed);

    let projected = project(&mut client, forward.snapshot).await;
    assert_eq!(projected.markdown, b"Hello brave there\n");
    let expected_block = BlockDoc::from_markdown("Hello brave there\n").unwrap();
    assert_eq!(
        projected.block_json,
        expected_block.to_json_bytes().unwrap()
    );
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn out_of_order_and_duplicate_updates_are_idempotent() {
    let (server, mut client) = start_worker(test_config()).await;
    let base_snapshot = CollabDoc::with_client_id(1).snapshot().unwrap();

    let alice = CollabDoc::with_client_id(10);
    let sv = alice.state_vector().unwrap();
    alice.insert_text(0, "Hello").unwrap();
    let update1 = alice.diff_update_v1(&sv).unwrap();
    let sv = alice.state_vector().unwrap();
    alice.insert_text(5, " brave").unwrap();
    let update2 = alice.diff_update_v1(&sv).unwrap();
    let sv = alice.state_vector().unwrap();
    alice.insert_text(11, " world").unwrap();
    let update3 = alice.diff_update_v1(&sv).unwrap();

    let reversed = apply(
        &mut client,
        base_snapshot.clone(),
        vec![update3.clone(), update2.clone(), update1.clone()],
    )
    .await;
    let ordered = apply(
        &mut client,
        base_snapshot,
        vec![update1.clone(), update2.clone(), update3.clone()],
    )
    .await;
    assert_eq!(reversed.snapshot, ordered.snapshot);
    assert_eq!(reversed.state_update, ordered.state_update);
    assert_eq!(reversed.state_vector, ordered.state_vector);
    assert!(ordered.changed);

    let projected = project(&mut client, ordered.snapshot.clone()).await;
    assert_eq!(projected.markdown, b"Hello brave world\n");

    let noop = apply(&mut client, ordered.snapshot.clone(), Vec::new()).await;
    assert!(!noop.changed);
    assert_eq!(noop.snapshot, ordered.snapshot);
    assert_eq!(noop.state_vector, ordered.state_vector);

    let duplicate = apply(&mut client, ordered.snapshot.clone(), vec![update3.clone()]).await;
    assert!(!duplicate.changed);
    assert_eq!(duplicate.snapshot, ordered.snapshot);
    assert_eq!(duplicate.state_update, ordered.state_update);
    assert_eq!(duplicate.state_vector, ordered.state_vector);

    let duplicate_all = apply(
        &mut client,
        ordered.snapshot,
        vec![update3, update2, update1],
    )
    .await;
    assert!(!duplicate_all.changed);
    assert_eq!(duplicate_all.state_vector, ordered.state_vector);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn two_step_sync_returns_missing_diff_and_state_vector() {
    let (server, mut client) = start_worker(test_config()).await;
    let base = CollabDoc::from_markdown_with_client_id(1, "Hello world\n").unwrap();
    let base_update = base.state_update_v1().unwrap();
    let base_snapshot = base.snapshot().unwrap();
    let peer = CollabDoc::from_update(&base_update).unwrap();

    let alice = CollabDoc::with_client_id(2);
    alice.apply_update(&base_update).unwrap();
    let sv = alice.state_vector().unwrap();
    alice.insert_text(5, " brave").unwrap();
    let alice_update = alice.diff_update_v1(&sv).unwrap();
    let server_doc = apply(&mut client, base_snapshot, vec![alice_update]).await;

    let synced = client
        .sync_collab_document(Request::new(pb::SyncCollabDocumentRequest {
            snapshot: server_doc.snapshot.clone(),
            state_update: Vec::new(),
            remote_state_vector: peer.state_vector().unwrap(),
            request_options: None,
        }))
        .await
        .expect("sync should succeed")
        .into_inner();
    assert_eq!(synced.state_vector, server_doc.state_vector);
    assert!(peer.apply_update(&synced.diff_update).unwrap().changed);
    assert_eq!(peer.raw_markdown().unwrap(), "Hello brave world\n");
    assert_eq!(peer.state_vector().unwrap(), server_doc.state_vector);

    let noop = client
        .sync_collab_document(Request::new(pb::SyncCollabDocumentRequest {
            snapshot: Vec::new(),
            state_update: server_doc.state_update.clone(),
            remote_state_vector: peer.state_vector().unwrap(),
            request_options: None,
        }))
        .await
        .expect("up-to-date sync should succeed")
        .into_inner();
    assert_eq!(noop.state_vector, server_doc.state_vector);
    assert!(!peer.apply_update(&noop.diff_update).unwrap().changed);

    let from_update = client
        .sync_collab_document(Request::new(pb::SyncCollabDocumentRequest {
            snapshot: Vec::new(),
            state_update: server_doc.state_update,
            remote_state_vector: base.state_vector().unwrap(),
            request_options: None,
        }))
        .await
        .expect("sync from state update should succeed")
        .into_inner();
    let catch_up = CollabDoc::from_update(&base_update).unwrap();
    assert!(
        catch_up
            .apply_update(&from_update.diff_update)
            .unwrap()
            .changed
    );
    assert_eq!(catch_up.raw_markdown().unwrap(), "Hello brave world\n");
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn compress_updates_matches_sequential_apply_and_empty_document() {
    let (server, mut client) = start_worker(test_config()).await;
    let empty_snapshot = CollabDoc::with_client_id(1).snapshot().unwrap();

    let alice = CollabDoc::with_client_id(7);
    let sv = alice.state_vector().unwrap();
    alice.insert_text(0, "Hello").unwrap();
    let update1 = alice.diff_update_v1(&sv).unwrap();
    let sv = alice.state_vector().unwrap();
    alice.insert_text(5, " brave").unwrap();
    let update2 = alice.diff_update_v1(&sv).unwrap();
    let sv = alice.state_vector().unwrap();
    alice.insert_text(11, " world").unwrap();
    let update3 = alice.diff_update_v1(&sv).unwrap();

    let compressed_reversed = compress(
        &mut client,
        vec![update3.clone(), update2.clone(), update1.clone()],
    )
    .await;
    let compressed_ordered = compress(
        &mut client,
        vec![update1.clone(), update2.clone(), update3.clone()],
    )
    .await;
    let sequential = apply(
        &mut client,
        empty_snapshot.clone(),
        vec![update1, update2, update3],
    )
    .await;
    assert_eq!(compressed_reversed.snapshot, sequential.snapshot);
    assert_eq!(compressed_ordered.snapshot, sequential.snapshot);
    assert_eq!(compressed_ordered.state_vector, sequential.state_vector);

    let restored = CollabDoc::from_snapshot(&compressed_ordered.snapshot).unwrap();
    assert_eq!(restored.raw_markdown().unwrap(), "Hello brave world");
    assert_eq!(restored.to_markdown().unwrap(), "Hello brave world\n");

    let empty = compress(&mut client, Vec::new()).await;
    assert_eq!(empty.snapshot, empty_snapshot);
    assert_eq!(empty.state_vector, vec![0]);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn edit_inserts_deletes_and_reports_changed() {
    let (server, mut client) = start_worker(test_config()).await;
    let created = create(&mut client, Some(b"Hello".to_vec()), None, Some(5)).await;

    let inserted = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: created.snapshot.clone(),
            state_update: Vec::new(),
            edit: Some(Edit::Insert(pb::CollabInsertText {
                offset: 5,
                text: " world".to_owned(),
            })),
            request_options: None,
        }))
        .await
        .expect("insert should succeed")
        .into_inner();
    assert!(inserted.changed);
    let projected = project(&mut client, inserted.snapshot.clone()).await;
    assert_eq!(projected.markdown, b"Hello world\n");

    let deleted = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: Vec::new(),
            state_update: inserted.state_update.clone(),
            edit: Some(Edit::Delete(pb::CollabDeleteText {
                offset: 5,
                length: 6,
            })),
            request_options: None,
        }))
        .await
        .expect("delete should succeed")
        .into_inner();
    assert!(deleted.changed);
    let projected = project(&mut client, deleted.snapshot.clone()).await;
    assert_eq!(projected.markdown, b"Hello\n");

    let noop = client
        .edit_collab_document(Request::new(pb::EditCollabDocumentRequest {
            snapshot: deleted.snapshot.clone(),
            state_update: Vec::new(),
            edit: Some(Edit::Delete(pb::CollabDeleteText {
                offset: 0,
                length: 0,
            })),
            request_options: None,
        }))
        .await
        .expect("zero-length delete should be a no-op")
        .into_inner();
    assert!(!noop.changed);
    assert_eq!(noop.snapshot, deleted.snapshot);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn empty_document_round_trip_and_noop_apply() {
    let (server, mut client) = start_worker(test_config()).await;
    let created = create(&mut client, Some(Vec::new()), None, Some(77)).await;
    assert_eq!(created.client_id, 77);
    assert_eq!(created.state_vector, vec![0]);
    assert_eq!(created.state_update, vec![0, 0]);

    let projected = project(&mut client, created.snapshot.clone()).await;
    assert!(projected.markdown.is_empty());
    assert_eq!(
        projected.block_json,
        BlockDoc::empty().to_json_bytes().unwrap()
    );
    assert_eq!(projected.state_vector, vec![0]);

    let applied = apply(&mut client, created.snapshot.clone(), Vec::new()).await;
    assert!(!applied.changed);
    assert_eq!(applied.snapshot, created.snapshot);
    assert_eq!(applied.state_update, created.state_update);
    assert_eq!(applied.state_vector, created.state_vector);
    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn delete_only_update_reports_changed_and_is_idempotent() {
    let (server, mut client) = start_worker(test_config()).await;
    let base = CollabDoc::from_markdown_with_client_id(1, "Hello world\n").unwrap();
    let base_snapshot = base.snapshot().unwrap();

    let editor = CollabDoc::from_update(&base.state_update_v1().unwrap()).unwrap();
    editor.delete_text(6, 5).unwrap();
    let delete_update = editor.state_update_v1().unwrap();

    let applied = apply(&mut client, base_snapshot, vec![delete_update.clone()]).await;
    assert!(applied.changed, "delete-only update must report changed");
    let projected = project(&mut client, applied.snapshot.clone()).await;
    assert_eq!(projected.markdown, b"Hello\n");

    let duplicate = apply(&mut client, applied.snapshot, vec![delete_update]).await;
    assert!(!duplicate.changed);
    assert_eq!(duplicate.state_vector, applied.state_vector);
    server.shutdown().await.expect("shutdown should succeed");
}
