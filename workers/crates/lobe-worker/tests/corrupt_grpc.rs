//! Deterministic corrupted inputs sent through the real Tonic worker gRPC
//! surface. Every request must return the expected typed status without
//! hanging, and the worker must keep serving valid requests afterwards.

mod common;

use std::io::{Cursor, Write as _};
use std::time::Duration;

use common::{docx_fixture, start_worker, test_config};
use lobe_proto::internal::v1 as pb;
use lobe_worker::WorkerConfig;
use tonic::{Code, Request};
use zip::write::SimpleFileOptions;
use zip::{CompressionMethod, ZipWriter};

const RPC_TIMEOUT: Duration = Duration::from_secs(10);

struct CorruptCase {
    name: &'static str,
    format: Option<i32>,
    filename: &'static str,
    content: Vec<u8>,
    expected: Code,
}

fn zip_bytes(entries: &[(&str, &[u8])]) -> Vec<u8> {
    let mut cursor = Cursor::new(Vec::new());
    {
        let mut writer = ZipWriter::new(&mut cursor);
        let options = SimpleFileOptions::default().compression_method(CompressionMethod::Deflated);
        for (name, content) in entries {
            writer.start_file(*name, options).expect("start zip entry");
            writer.write_all(content).expect("write zip entry");
        }
        writer.finish().expect("finish zip");
    }
    cursor.into_inner()
}

fn corrupt_docx() -> Vec<u8> {
    let mut bytes = docx_fixture();
    let start = bytes.len() / 2;
    bytes.truncate(start.max(1));
    bytes
}

fn corrupt_docx_eocd() -> Vec<u8> {
    let mut bytes = docx_fixture();
    let start = bytes.len().saturating_sub(22);
    bytes[start..].fill(0);
    bytes
}

fn corrupt_cases() -> Vec<CorruptCase> {
    vec![
        CorruptCase {
            name: "pdf_truncated_object",
            format: Some(pb::DocumentFormat::Pdf as i32),
            filename: "",
            content: b"%PDF-1.4\n1 0 obj\n<< /Length 100 >>\nstream\nshort".to_vec(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "pdf_zero_garbage",
            format: Some(pb::DocumentFormat::Pdf as i32),
            filename: "",
            content: vec![0u8; 512],
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "empty_pdf_payload",
            format: Some(pb::DocumentFormat::Pdf as i32),
            filename: "",
            content: Vec::new(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "docx_truncated",
            format: Some(pb::DocumentFormat::Docx as i32),
            filename: "",
            content: corrupt_docx(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "docx_zero_eocd",
            format: Some(pb::DocumentFormat::Docx as i32),
            filename: "",
            content: corrupt_docx_eocd(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "docx_missing_document",
            format: Some(pb::DocumentFormat::Docx as i32),
            filename: "",
            content: zip_bytes(&[("[Content_Types].xml", b"<Types/>")]),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "xlsx_invalid_zip",
            format: Some(pb::DocumentFormat::Xlsx as i32),
            filename: "",
            content: b"PK\x03\x04not a real zip".to_vec(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "xlsx_missing_workbook",
            format: Some(pb::DocumentFormat::Xlsx as i32),
            filename: "",
            content: zip_bytes(&[("foo.txt", b"bar")]),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "pptx_invalid_zip",
            format: Some(pb::DocumentFormat::Pptx as i32),
            filename: "",
            content: vec![0xFF; 256],
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "pptx_no_slides",
            format: Some(pb::DocumentFormat::Pptx as i32),
            filename: "",
            content: zip_bytes(&[("ppt/presentation.xml", b"<p/>")]),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "epub_invalid_zip",
            format: Some(pb::DocumentFormat::Epub as i32),
            filename: "",
            content: b"PK\x03\x04broken epub".to_vec(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "epub_missing_container",
            format: Some(pb::DocumentFormat::Epub as i32),
            filename: "",
            content: zip_bytes(&[("mimetype", b"application/epub+zip")]),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "html_whitespace_only",
            format: Some(pb::DocumentFormat::Html as i32),
            filename: "",
            content: b"<html><body>   \n\t</body></html>".to_vec(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "markdown_whitespace_only",
            format: Some(pb::DocumentFormat::Markdown as i32),
            filename: "",
            content: b" \n\t\n ".to_vec(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "text_whitespace_only",
            format: Some(pb::DocumentFormat::Text as i32),
            filename: "",
            content: b"\n\t  \r\n".to_vec(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "text_empty",
            format: Some(pb::DocumentFormat::Text as i32),
            filename: "",
            content: Vec::new(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "unsupported_filename",
            format: None,
            filename: "photo.png",
            content: b"data".to_vec(),
            expected: Code::InvalidArgument,
        },
        CorruptCase {
            name: "unknown_format_enum",
            format: Some(99),
            filename: "",
            content: b"data".to_vec(),
            expected: Code::InvalidArgument,
        },
    ]
}

async fn request_with_timeout<T>(
    name: &str,
    future: impl std::future::Future<Output = Result<tonic::Response<T>, tonic::Status>>,
) -> Result<T, tonic::Status> {
    match tokio::time::timeout(RPC_TIMEOUT, future).await {
        Ok(result) => result.map(tonic::Response::into_inner),
        Err(_) => panic!("corrupt gRPC case `{name}` hung past {RPC_TIMEOUT:?}"),
    }
}

async fn assert_worker_alive(client: &mut common::WorkerClient, case_name: &str) {
    let response = request_with_timeout(
        &format!("{case_name}/followup"),
        client.parse_document(Request::new(pb::ParseDocumentRequest {
            content: b"alive-check".to_vec(),
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(5_000),
            }),
        })),
    )
    .await
    .unwrap_or_else(|status| {
        panic!("worker did not stay alive after `{case_name}`: {status:?}");
    });
    let document = response.document.expect("follow-up document present");
    assert_eq!(document.blocks.len(), 1);
    assert_eq!(document.blocks[0].text, "alive-check");
}

#[tokio::test]
async fn corrupt_grpc_requests_return_expected_status_and_worker_stays_alive() {
    let (server, mut client) = start_worker(test_config()).await;
    let cases = corrupt_cases();
    let mut invalid_argument = 0usize;

    for case in &cases {
        let parse_request = pb::ParseDocumentRequest {
            content: case.content.clone(),
            format: case.format,
            filename: case.filename.to_owned(),
            parse_options: None,
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(5_000),
            }),
        };
        let parse_status = match request_with_timeout(
            &format!("{}/parse", case.name),
            client.parse_document(Request::new(parse_request)),
        )
        .await
        {
            Ok(response) => panic!(
                "expected error for corrupt case `{}` on ParseDocument, got {:?}",
                case.name, response.document
            ),
            Err(status) => status,
        };
        assert_eq!(
            parse_status.code(),
            case.expected,
            "parse case `{}` code mismatch: {parse_status:?}",
            case.name
        );
        assert!(
            !parse_status.message().contains("/tmp") && !parse_status.message().contains("/proc"),
            "status for `{}` leaked an internal path: {parse_status:?}",
            case.name
        );
        if parse_status.code() == Code::InvalidArgument {
            invalid_argument += 1;
        }

        let chunk_request = pb::ChunkDocumentRequest {
            content: case.content.clone(),
            format: case.format,
            filename: case.filename.to_owned(),
            parse_options: None,
            chunk_options: None,
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(5_000),
            }),
        };
        let chunk_status = match request_with_timeout(
            &format!("{}/chunk", case.name),
            client.chunk_document(Request::new(chunk_request)),
        )
        .await
        {
            Ok(response) => panic!(
                "expected error for corrupt case `{}` on ChunkDocument, got {} chunks",
                case.name,
                response.chunks.len()
            ),
            Err(status) => status,
        };
        assert_eq!(
            chunk_status.code(),
            case.expected,
            "chunk case `{}` code mismatch: {chunk_status:?}",
            case.name
        );
        if chunk_status.code() == Code::InvalidArgument {
            invalid_argument += 1;
        }

        assert_worker_alive(&mut client, case.name).await;
    }

    let stats = server.stats();
    assert_eq!(
        stats.in_flight, 0,
        "worker leaked in-flight permits: {stats:?}"
    );
    assert!(
        stats.completed >= (cases.len() * 3) as u64,
        "unexpected completed count: {stats:?}"
    );
    println!(
        "[fuzz/worker-grpc] cases={} rpc_calls={} invalid_argument={} followups={} completed={} max_in_flight={} leaked_permits={}",
        cases.len(),
        cases.len() * 2,
        invalid_argument,
        cases.len(),
        stats.completed,
        stats.max_in_flight_observed,
        stats.in_flight,
    );

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn resource_exhausted_guards_keep_worker_alive() {
    let config = WorkerConfig {
        max_input_bytes: 64 * 1024,
        max_zip_entries: 1,
        ..test_config()
    };
    let (server, mut client) = start_worker(config).await;

    let oversized = request_with_timeout(
        "oversized input",
        client.parse_document(Request::new(pb::ParseDocumentRequest {
            content: vec![b'a'; 64 * 1024 + 1],
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(5_000),
            }),
        })),
    )
    .await
    .expect_err("oversized input should be rejected");
    assert_eq!(oversized.code(), Code::ResourceExhausted);
    assert!(oversized.message().contains("max_input_bytes"));
    assert_worker_alive(&mut client, "oversized input").await;

    let archive_limit = request_with_timeout(
        "archive entry limit",
        client.parse_document(Request::new(pb::ParseDocumentRequest {
            content: docx_fixture(),
            format: Some(pb::DocumentFormat::Docx as i32),
            filename: String::new(),
            parse_options: None,
            request_options: Some(pb::RequestOptions {
                timeout_ms: Some(5_000),
            }),
        })),
    )
    .await
    .expect_err("archive entry limit should be rejected");
    assert_eq!(archive_limit.code(), Code::ResourceExhausted);
    assert!(archive_limit.message().contains("archive entries limit"));
    assert_worker_alive(&mut client, "archive entry limit").await;

    let stats = server.stats();
    assert_eq!(stats.in_flight, 0);
    println!(
        "[fuzz/worker-grpc] resource_cases=2 resource_exhausted=2 followups=2 completed={} leaked_permits={}",
        stats.completed, stats.in_flight
    );

    server.shutdown().await.expect("shutdown should succeed");
}
