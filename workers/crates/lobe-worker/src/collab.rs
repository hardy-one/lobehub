//! Pure-compute lobe-collab RPC helpers.
//!
//! Every entry point validates admission limits before entering a blocking
//! task and maps typed `CollabError` values to generic gRPC statuses without
//! exposing internal decoder details or paths.

use lobe_collab::{BlockDoc, CollabDoc, CollabError};
use lobe_proto::internal::v1 as pb;
use lobe_proto::internal::v1::create_collab_document_request::Source;
use lobe_proto::internal::v1::edit_collab_document_request::Edit;
use tonic::Status;

use crate::config::WorkerConfig;

const MAX_YJS_CLIENT_ID: u64 = (1u64 << 53) - 1;

pub(crate) fn map_collab_error(error: CollabError) -> Status {
    match error {
        CollabError::EmptyUpdate => Status::invalid_argument("collab update payload is empty"),
        CollabError::DecodeUpdate(_) => {
            Status::invalid_argument("collab update payload could not be decoded")
        }
        CollabError::ApplyUpdate(_) => {
            Status::invalid_argument("collab update could not be applied")
        }
        CollabError::DecodeStateVector(_) => {
            Status::invalid_argument("collab state vector could not be decoded")
        }
        CollabError::InvalidSnapshot(_) => {
            Status::data_loss("collab snapshot is corrupt or unsupported")
        }
        CollabError::InvalidBlockJson(_) => {
            Status::invalid_argument("collab block JSON is invalid")
        }
        CollabError::InvalidDocument(_) => {
            Status::invalid_argument("collab document model is invalid")
        }
        CollabError::UnsupportedMarkdown(_) => {
            Status::invalid_argument("collab markdown uses an unsupported construct")
        }
        CollabError::InvalidMarkdown(_) => Status::invalid_argument("collab markdown is invalid"),
        CollabError::Transaction(_) => Status::internal("collab document transaction unavailable"),
        CollabError::OutOfBounds { .. } => Status::invalid_argument(
            "collab text edit is out of bounds or splits a UTF-16 code point",
        ),
    }
}

pub(crate) fn validate_create_request(
    config: &WorkerConfig,
    request: &pb::CreateCollabDocumentRequest,
) -> Result<(), Status> {
    let Some(source) = &request.source else {
        return Err(Status::invalid_argument(
            "create source is required (markdown or block_json)",
        ));
    };
    match source {
        Source::Markdown(bytes) => check_markdown(config, bytes.len(), "markdown input")?,
        Source::BlockJson(bytes) => {
            check_block_json(config, bytes.len(), "block JSON input")?;
        }
    }
    validate_client_id(request.client_id)?;
    Ok(())
}

pub(crate) fn validate_apply_request(
    config: &WorkerConfig,
    request: &pb::ApplyCollabUpdatesRequest,
) -> Result<(), Status> {
    validate_base(config, &request.snapshot, &request.state_update)?;
    validate_update_list(config, &request.updates)
}

pub(crate) fn validate_sync_request(
    config: &WorkerConfig,
    request: &pb::SyncCollabDocumentRequest,
) -> Result<(), Status> {
    validate_base(config, &request.snapshot, &request.state_update)?;
    check_state_vector(
        config,
        request.remote_state_vector.len(),
        "remote state vector",
    )
}

pub(crate) fn validate_compress_request(
    config: &WorkerConfig,
    request: &pb::CompressCollabUpdatesRequest,
) -> Result<(), Status> {
    validate_update_list(config, &request.updates)
}

pub(crate) fn validate_project_request(
    config: &WorkerConfig,
    request: &pb::ProjectCollabDocumentRequest,
) -> Result<(), Status> {
    validate_base(config, &request.snapshot, &request.state_update)
}

pub(crate) fn validate_edit_request(
    config: &WorkerConfig,
    request: &pb::EditCollabDocumentRequest,
) -> Result<(), Status> {
    validate_base(config, &request.snapshot, &request.state_update)?;
    match &request.edit {
        Some(Edit::Insert(insert)) => {
            check_markdown(config, insert.text.len(), "insert text")?;
        }
        Some(Edit::Delete(_)) => {}
        None => {
            return Err(Status::invalid_argument(
                "edit operation is required (insert or delete)",
            ));
        }
    }
    Ok(())
}

pub(crate) fn create_document(
    config: &WorkerConfig,
    request: pb::CreateCollabDocumentRequest,
) -> Result<pb::CreateCollabDocumentResponse, Status> {
    let client_id = validate_client_id(request.client_id)?;
    let source = request
        .source
        .ok_or_else(|| Status::invalid_argument("create source is required"))?;
    let doc = match source {
        Source::Markdown(bytes) => {
            let markdown = std::str::from_utf8(&bytes)
                .map_err(|_| Status::invalid_argument("collab markdown is not valid UTF-8"))?;
            match client_id {
                Some(id) => CollabDoc::from_markdown_with_client_id(id, markdown),
                None => CollabDoc::from_markdown(markdown),
            }
        }
        Source::BlockJson(bytes) => {
            let block_doc = BlockDoc::from_json_bytes(&bytes).map_err(map_collab_error)?;
            match client_id {
                Some(id) => CollabDoc::from_block_doc_with_client_id(id, &block_doc),
                None => CollabDoc::from_block_doc(&block_doc),
            }
        }
    }
    .map_err(map_collab_error)?;

    let snapshot = doc.snapshot().map_err(map_collab_error)?;
    let state_update = doc.state_update_v1().map_err(map_collab_error)?;
    let state_vector = doc.state_vector().map_err(map_collab_error)?;
    check_snapshot(config, snapshot.len(), "snapshot output")?;
    check_update(config, state_update.len(), "state update output")?;
    check_state_vector(config, state_vector.len(), "state vector output")?;

    Ok(pb::CreateCollabDocumentResponse {
        snapshot,
        state_update,
        state_vector,
        client_id: doc.client_id(),
    })
}

pub(crate) fn apply_updates(
    config: &WorkerConfig,
    request: pb::ApplyCollabUpdatesRequest,
) -> Result<pb::ApplyCollabUpdatesResponse, Status> {
    let doc = load_base(&request.snapshot, &request.state_update)?;
    let mut changed = false;
    for update in &request.updates {
        let outcome = doc.apply_update(update).map_err(map_collab_error)?;
        changed |= outcome.changed;
    }
    let snapshot = doc.snapshot().map_err(map_collab_error)?;
    let state_update = doc.state_update_v1().map_err(map_collab_error)?;
    let state_vector = doc.state_vector().map_err(map_collab_error)?;
    check_snapshot(config, snapshot.len(), "snapshot output")?;
    check_update(config, state_update.len(), "state update output")?;
    check_state_vector(config, state_vector.len(), "state vector output")?;
    Ok(pb::ApplyCollabUpdatesResponse {
        snapshot,
        state_update,
        state_vector,
        changed,
    })
}

pub(crate) fn sync_document(
    config: &WorkerConfig,
    request: pb::SyncCollabDocumentRequest,
) -> Result<pb::SyncCollabDocumentResponse, Status> {
    let doc = load_base(&request.snapshot, &request.state_update)?;
    let diff_update = doc
        .diff_update_v1(&request.remote_state_vector)
        .map_err(map_collab_error)?;
    let state_vector = doc.state_vector().map_err(map_collab_error)?;
    check_update(config, diff_update.len(), "diff update output")?;
    check_state_vector(config, state_vector.len(), "state vector output")?;
    Ok(pb::SyncCollabDocumentResponse {
        diff_update,
        state_vector,
    })
}

pub(crate) fn compress_updates(
    config: &WorkerConfig,
    request: pb::CompressCollabUpdatesRequest,
) -> Result<pb::CompressCollabUpdatesResponse, Status> {
    let snapshot = lobe_collab::compress_updates(&request.updates).map_err(map_collab_error)?;
    let state_vector = CollabDoc::from_snapshot(&snapshot)
        .map_err(map_collab_error)?
        .state_vector()
        .map_err(map_collab_error)?;
    check_snapshot(config, snapshot.len(), "snapshot output")?;
    check_state_vector(config, state_vector.len(), "state vector output")?;
    Ok(pb::CompressCollabUpdatesResponse {
        snapshot,
        state_vector,
    })
}

pub(crate) fn project_document(
    config: &WorkerConfig,
    request: pb::ProjectCollabDocumentRequest,
) -> Result<pb::ProjectCollabDocumentResponse, Status> {
    let doc = load_base(&request.snapshot, &request.state_update)?;
    let block_doc = doc.to_block_doc().map_err(map_collab_error)?;
    let block_json = block_doc.to_json_bytes().map_err(map_collab_error)?;
    let markdown = block_doc
        .to_markdown()
        .map_err(map_collab_error)?
        .into_bytes();
    let state_vector = doc.state_vector().map_err(map_collab_error)?;
    check_block_json(config, block_json.len(), "projected Block JSON")?;
    check_markdown(config, markdown.len(), "projected Markdown")?;
    check_state_vector(config, state_vector.len(), "state vector output")?;
    Ok(pb::ProjectCollabDocumentResponse {
        block_json,
        markdown,
        state_vector,
    })
}

pub(crate) fn edit_document(
    config: &WorkerConfig,
    request: pb::EditCollabDocumentRequest,
) -> Result<pb::EditCollabDocumentResponse, Status> {
    let doc = load_base(&request.snapshot, &request.state_update)?;
    let before_markdown = doc.raw_markdown().map_err(map_collab_error)?;
    match request.edit {
        Some(Edit::Insert(insert)) => doc
            .insert_text(insert.offset, &insert.text)
            .map_err(map_collab_error)?,
        Some(Edit::Delete(delete)) => doc
            .delete_text(delete.offset, delete.length)
            .map_err(map_collab_error)?,
        None => {
            return Err(Status::invalid_argument(
                "edit operation is required (insert or delete)",
            ));
        }
    }
    let after = doc.state_vector().map_err(map_collab_error)?;
    let changed = before_markdown != doc.raw_markdown().map_err(map_collab_error)?;
    let snapshot = doc.snapshot().map_err(map_collab_error)?;
    let state_update = doc.state_update_v1().map_err(map_collab_error)?;
    check_snapshot(config, snapshot.len(), "snapshot output")?;
    check_update(config, state_update.len(), "state update output")?;
    check_state_vector(config, after.len(), "state vector output")?;
    Ok(pb::EditCollabDocumentResponse {
        snapshot,
        state_update,
        state_vector: after,
        changed,
    })
}

fn validate_base(
    config: &WorkerConfig,
    snapshot: &[u8],
    state_update: &[u8],
) -> Result<(), Status> {
    match (snapshot.is_empty(), state_update.is_empty()) {
        (false, true) => check_snapshot(config, snapshot.len(), "snapshot input"),
        (true, false) => check_update(config, state_update.len(), "state update input"),
        (false, false) => Err(Status::invalid_argument(
            "provide exactly one of snapshot or state_update",
        )),
        (true, true) => Err(Status::invalid_argument(
            "snapshot or state_update is required",
        )),
    }
}

fn load_base(snapshot: &[u8], state_update: &[u8]) -> Result<CollabDoc, Status> {
    match (snapshot.is_empty(), state_update.is_empty()) {
        (false, true) => CollabDoc::from_snapshot(snapshot).map_err(map_collab_error),
        (true, false) => CollabDoc::from_update(state_update).map_err(map_collab_error),
        (false, false) => Err(Status::invalid_argument(
            "provide exactly one of snapshot or state_update",
        )),
        (true, true) => Err(Status::invalid_argument(
            "snapshot or state_update is required",
        )),
    }
}

fn validate_update_list(config: &WorkerConfig, updates: &[Vec<u8>]) -> Result<(), Status> {
    if updates.len() > config.max_collab_updates {
        return Err(Status::resource_exhausted(format!(
            "updates count exceeds max_collab_updates limit ({} > {})",
            updates.len(),
            config.max_collab_updates
        )));
    }
    let total = updates
        .iter()
        .map(Vec::len)
        .fold(0usize, usize::saturating_add);
    check_update(config, total, "updates")
}

fn validate_client_id(client_id: Option<u64>) -> Result<Option<u64>, Status> {
    match client_id {
        Some(id) if id > MAX_YJS_CLIENT_ID => Err(Status::invalid_argument(
            "client_id exceeds the 53-bit Yjs range",
        )),
        other => Ok(other),
    }
}

fn check_markdown(config: &WorkerConfig, len: usize, kind: &str) -> Result<(), Status> {
    check_limit(
        kind,
        "max_collab_markdown_bytes",
        len,
        config.max_collab_markdown_bytes,
    )
}

fn check_block_json(config: &WorkerConfig, len: usize, kind: &str) -> Result<(), Status> {
    check_limit(
        kind,
        "max_collab_block_json_bytes",
        len,
        config.max_collab_block_json_bytes,
    )
}

fn check_update(config: &WorkerConfig, len: usize, kind: &str) -> Result<(), Status> {
    check_limit(
        kind,
        "max_collab_update_bytes",
        len,
        config.max_collab_update_bytes,
    )
}

fn check_snapshot(config: &WorkerConfig, len: usize, kind: &str) -> Result<(), Status> {
    check_limit(
        kind,
        "max_collab_snapshot_bytes",
        len,
        config.max_collab_snapshot_bytes,
    )
}

fn check_state_vector(config: &WorkerConfig, len: usize, kind: &str) -> Result<(), Status> {
    check_limit(
        kind,
        "max_collab_state_vector_bytes",
        len,
        config.max_collab_state_vector_bytes,
    )
}

fn check_limit(kind: &str, field: &str, len: usize, cap: usize) -> Result<(), Status> {
    if len > cap {
        return Err(Status::resource_exhausted(format!(
            "{kind} exceeds {field} limit ({len} > {cap})"
        )));
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use tonic::Code;

    use super::*;

    #[test]
    fn maps_every_collab_error_variant_without_leaking_details() {
        let cases = [
            (CollabError::EmptyUpdate, Code::InvalidArgument),
            (
                CollabError::DecodeUpdate("internal detail".to_owned()),
                Code::InvalidArgument,
            ),
            (
                CollabError::ApplyUpdate("internal detail".to_owned()),
                Code::InvalidArgument,
            ),
            (
                CollabError::DecodeStateVector("internal detail".to_owned()),
                Code::InvalidArgument,
            ),
            (
                CollabError::InvalidSnapshot("internal detail".to_owned()),
                Code::DataLoss,
            ),
            (
                CollabError::InvalidBlockJson("internal detail".to_owned()),
                Code::InvalidArgument,
            ),
            (
                CollabError::InvalidDocument("internal detail".to_owned()),
                Code::InvalidArgument,
            ),
            (
                CollabError::UnsupportedMarkdown("internal detail".to_owned()),
                Code::InvalidArgument,
            ),
            (
                CollabError::InvalidMarkdown("internal detail".to_owned()),
                Code::InvalidArgument,
            ),
            (
                CollabError::Transaction("internal detail".to_owned()),
                Code::Internal,
            ),
            (
                CollabError::OutOfBounds {
                    start: 1,
                    end: 2,
                    len: 3,
                },
                Code::InvalidArgument,
            ),
        ];

        for (error, expected) in cases {
            let status = map_collab_error(error);
            assert_eq!(status.code(), expected);
            let message = status.message();
            assert!(!message.is_empty());
            assert!(!message.contains("internal detail"));
            assert!(!message.contains('/'));
        }
    }
}
