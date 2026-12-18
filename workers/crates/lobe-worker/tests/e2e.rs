mod common;

use lobe_proto::internal::v1 as pb;
use tonic::Code;
use tonic::Request;

use common::{docx_fixture, png_fixture, start_worker, test_config, webm_fixture};

#[tokio::test]
async fn parse_document_text_docx_and_html() {
    let (server, mut client) = start_worker(test_config()).await;

    let text_response = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: b"Hello worker\nSecond line".to_vec(),
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .expect("text parse should succeed")
        .into_inner();
    let document = text_response.document.expect("document present");
    assert_eq!(document.format, pb::DocumentFormat::Text as i32);
    assert_eq!(document.blocks.len(), 1);
    assert_eq!(document.blocks[0].text, "Hello worker\nSecond line");
    assert_eq!(document.blocks[0].start_line, Some(1));
    let metadata = document.metadata.expect("metadata present");
    assert_eq!(metadata.block_count, 1);
    assert_eq!(
        metadata.byte_count,
        "Hello worker\nSecond line".len() as u64
    );
    assert!(metadata.char_count > 0);

    // DOCX binary fixture, format inferred from filename.
    let docx_response = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: docx_fixture(),
            format: None,
            filename: "report.docx".to_owned(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .expect("docx parse should succeed")
        .into_inner();
    let document = docx_response.document.expect("document present");
    assert_eq!(document.format, pb::DocumentFormat::Docx as i32);
    assert_eq!(document.blocks.len(), 2);
    assert_eq!(document.blocks[0].heading_path, vec!["Project Plan"]);
    assert!(document.blocks[0].text.contains("Intro paragraph with"));
    assert_eq!(
        document.blocks[1].heading_path,
        vec!["Project Plan", "Tasks"]
    );
    assert!(document.blocks[1].text.contains("Parse | Rust"));
    assert!(document.blocks[0].location.is_none());

    // HTML fixture via explicit format.
    let html = b"<html><body><h1>Title</h1><p>Hello <b>world</b></p></body></html>".to_vec();
    let html_response = client
        .parse_document(Request::new(pb::ParseDocumentRequest {
            content: html,
            format: Some(pb::DocumentFormat::Html as i32),
            filename: String::new(),
            parse_options: None,
            request_options: None,
        }))
        .await
        .expect("html parse should succeed")
        .into_inner();
    let document = html_response.document.expect("document present");
    assert_eq!(document.format, pb::DocumentFormat::Html as i32);
    assert!(!document.blocks.is_empty());
    let combined: String = document
        .blocks
        .iter()
        .map(|block| block.text.as_str())
        .collect::<Vec<_>>()
        .join("\n");
    assert!(combined.contains("Hello"));
    assert!(combined.contains("world"));

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn chunk_document_returns_provenance_and_sizes() {
    let (server, mut client) = start_worker(test_config()).await;
    let response = client
        .chunk_document(Request::new(pb::ChunkDocumentRequest {
            content: docx_fixture(),
            format: Some(pb::DocumentFormat::Docx as i32),
            filename: String::new(),
            parse_options: None,
            chunk_options: Some(pb::ChunkOptions {
                max_chars: Some(20),
                overlap_chars: Some(5),
                min_chars: Some(0),
            }),
            request_options: None,
        }))
        .await
        .expect("chunk should succeed")
        .into_inner();
    assert!(response.chunks.len() >= 2);
    for (expected_index, chunk) in response.chunks.iter().enumerate() {
        assert_eq!(chunk.index as usize, expected_index);
        assert_eq!(chunk.char_count as usize, chunk.text.chars().count());
        assert_eq!(chunk.byte_count as usize, chunk.text.len());
        assert!(!chunk.text.is_empty());
    }
    assert!(response
        .chunks
        .iter()
        .any(|chunk| chunk.heading_path == vec!["Project Plan", "Tasks"]));
    let metadata = response.metadata.expect("metadata present");
    assert_eq!(metadata.format, pb::DocumentFormat::Docx as i32);
    assert_eq!(metadata.chunk_count as usize, response.chunks.len());
    let total_chars: u64 = response.chunks.iter().map(|chunk| chunk.char_count).sum();
    let total_bytes: u64 = response.chunks.iter().map(|chunk| chunk.byte_count).sum();
    assert_eq!(metadata.total_char_count, total_chars);
    assert_eq!(metadata.total_byte_count, total_bytes);

    // Plain text carries source line spans through chunking.
    let text_chunks = client
        .chunk_document(Request::new(pb::ChunkDocumentRequest {
            content: b"alpha beta gamma\ndelta epsilon\nzeta eta theta".to_vec(),
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            chunk_options: Some(pb::ChunkOptions {
                max_chars: Some(12),
                overlap_chars: Some(2),
                min_chars: Some(0),
            }),
            request_options: None,
        }))
        .await
        .expect("text chunk should succeed")
        .into_inner();
    assert!(!text_chunks.chunks.is_empty());
    assert!(text_chunks
        .chunks
        .iter()
        .any(|chunk| chunk.line_start.is_some()));

    // Chunk options validation is mapped to INVALID_ARGUMENT.
    let status = client
        .chunk_document(Request::new(pb::ChunkDocumentRequest {
            content: b"hello world".to_vec(),
            format: Some(pb::DocumentFormat::Text as i32),
            filename: String::new(),
            parse_options: None,
            chunk_options: Some(pb::ChunkOptions {
                max_chars: Some(10),
                overlap_chars: Some(10),
                min_chars: None,
            }),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(status.code(), Code::InvalidArgument);

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn count_tokens_exact_estimated_and_unknown_model() {
    let (server, mut client) = start_worker(test_config()).await;

    let exact = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_owned(),
            texts: vec!["hello world".to_owned(), "second text".to_owned()],
            request_options: None,
        }))
        .await
        .expect("exact count should succeed")
        .into_inner();
    assert_eq!(exact.items.len(), 2);
    for item in &exact.items {
        assert_eq!(item.accuracy, pb::TokenAccuracy::Exact as i32);
        assert_eq!(item.encoding, pb::TokenEncoding::O200kBase as i32);
        assert_eq!(item.tokens, item.base_tokens);
        assert!((item.calibration_ratio - 1.0).abs() < f64::EPSILON);
        assert!(item.tokens > 0);
    }
    let expected_total: u64 = exact.items.iter().map(|item| item.tokens).sum();
    assert_eq!(exact.total_tokens, expected_total);
    assert_eq!(exact.total_base_tokens, expected_total);

    let estimated = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "claude-sonnet-4-5".to_owned(),
            texts: vec!["hello world from claude".to_owned()],
            request_options: None,
        }))
        .await
        .expect("estimated count should succeed")
        .into_inner();
    let item = &estimated.items[0];
    assert_eq!(item.accuracy, pb::TokenAccuracy::Estimated as i32);
    assert_eq!(item.encoding, pb::TokenEncoding::O200kBase as i32);
    assert!((item.calibration_ratio - 1.35).abs() < 1e-9);
    assert_eq!(
        item.tokens,
        (item.base_tokens as f64 * item.calibration_ratio).round() as u64
    );

    let cl100k = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4".to_owned(),
            texts: vec!["hello".to_owned()],
            request_options: None,
        }))
        .await
        .expect("cl100k count should succeed")
        .into_inner();
    assert_eq!(
        cl100k.items[0].encoding,
        pb::TokenEncoding::Cl100kBase as i32
    );
    assert_eq!(cl100k.items[0].accuracy, pb::TokenAccuracy::Exact as i32);

    let unknown = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "totally-unknown-model".to_owned(),
            texts: vec!["hello".to_owned()],
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(unknown.code(), Code::InvalidArgument);
    assert!(!unknown.message().contains('/'));

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn media_image_probe_resize_thumbnail_convert_and_blurhash() {
    let (server, mut client) = start_worker(test_config()).await;
    let png = png_fixture(64, 40);

    let probe = client
        .probe_image(Request::new(pb::ProbeImageRequest {
            content: png.clone(),
            request_options: None,
        }))
        .await
        .expect("probe should succeed")
        .into_inner();
    assert_eq!((probe.width, probe.height), (64, 40));
    assert_eq!(probe.format, pb::ImageFormat::Png as i32);
    assert_eq!(probe.mime_type, "image/png");
    assert_eq!(probe.byte_size as usize, png.len());

    let resized = client
        .resize_image(Request::new(pb::ResizeImageRequest {
            content: png.clone(),
            max_width: 32,
            max_height: 32,
            request_options: None,
        }))
        .await
        .expect("resize should succeed")
        .into_inner();
    assert_eq!((resized.width, resized.height), (32, 20));
    assert_eq!(resized.format, pb::ImageFormat::Png as i32);
    let resized_meta = lobe_media::image::probe_image(&resized.content).unwrap();
    assert_eq!((resized_meta.width, resized_meta.height), (32, 20));

    let thumbnail = client
        .thumbnail_image(Request::new(pb::ThumbnailImageRequest {
            content: png.clone(),
            max_edge: 16,
            request_options: None,
        }))
        .await
        .expect("thumbnail should succeed")
        .into_inner();
    assert_eq!((thumbnail.width, thumbnail.height), (16, 10));
    assert_eq!(thumbnail.mime_type, "image/png");

    let converted = client
        .convert_image(Request::new(pb::ConvertImageRequest {
            content: png.clone(),
            target_format: pb::ImageFormat::Jpeg as i32,
            request_options: None,
        }))
        .await
        .expect("convert should succeed")
        .into_inner();
    assert_eq!((converted.width, converted.height), (64, 40));
    assert_eq!(converted.format, pb::ImageFormat::Jpeg as i32);
    assert_eq!(converted.mime_type, "image/jpeg");
    let jpeg_meta = lobe_media::image::probe_image(&converted.content).unwrap();
    assert_eq!(jpeg_meta.format, lobe_media::image::ImageFormat::Jpeg);

    let blurhash = client
        .blur_hash_image(Request::new(pb::BlurHashImageRequest {
            content: png.clone(),
            components_x: None,
            components_y: None,
            request_options: None,
        }))
        .await
        .expect("blurhash should succeed")
        .into_inner();
    assert!(blurhash.blurhash.len() > 10);
    assert_eq!((blurhash.components_x, blurhash.components_y), (4, 3));

    let custom_blurhash = client
        .blur_hash_image(Request::new(pb::BlurHashImageRequest {
            content: png.clone(),
            components_x: Some(3),
            components_y: Some(2),
            request_options: None,
        }))
        .await
        .expect("custom blurhash should succeed")
        .into_inner();
    assert_eq!(
        (custom_blurhash.components_x, custom_blurhash.components_y),
        (3, 2)
    );

    // Malformed image and invalid arguments map to INVALID_ARGUMENT.
    let malformed = client
        .probe_image(Request::new(pb::ProbeImageRequest {
            content: b"not an image".to_vec(),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(malformed.code(), Code::InvalidArgument);
    let zero_dimension = client
        .resize_image(Request::new(pb::ResizeImageRequest {
            content: png.clone(),
            max_width: 0,
            max_height: 10,
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(zero_dimension.code(), Code::InvalidArgument);
    let bad_blurhash = client
        .blur_hash_image(Request::new(pb::BlurHashImageRequest {
            content: png,
            components_x: Some(10),
            components_y: Some(3),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(bad_blurhash.code(), Code::InvalidArgument);

    server.shutdown().await.expect("shutdown should succeed");
}

#[tokio::test]
async fn media_ffmpeg_probe_extract_frames_and_transcode() {
    let (server, mut client) = start_worker(test_config()).await;
    let video = webm_fixture().await;

    let probe = client
        .probe_media(Request::new(pb::ProbeMediaRequest {
            content: video.clone(),
            request_options: None,
        }))
        .await
        .expect("probe media should succeed")
        .into_inner();
    assert!(
        (500..=1500).contains(&(probe.duration_ms as i64)),
        "expected ~1000ms duration, got {}ms",
        probe.duration_ms
    );
    assert!(probe.duration_seconds > 0.5 && probe.duration_seconds < 1.5);

    let frames = client
        .extract_frames(Request::new(pb::ExtractFramesRequest {
            content: video.clone(),
            request_options: None,
            selection: Some(pb::extract_frames_request::Selection::Timestamps(
                pb::FrameTimestamps {
                    timestamps_ms: vec![0, 500],
                },
            )),
        }))
        .await
        .expect("timestamp frame extraction should succeed")
        .into_inner();
    assert_eq!(frames.frames.len(), 2);
    assert_eq!(frames.frames[0].timestamp_ms, 0);
    assert_eq!(frames.frames[1].timestamp_ms, 500);
    assert_ne!(frames.frames[0].content, frames.frames[1].content);
    for frame in &frames.frames {
        assert_eq!(frame.mime_type, "image/png");
        assert_eq!((frame.width, frame.height), (64, 48));
        let meta = lobe_media::image::probe_image(&frame.content).unwrap();
        assert_eq!(meta.format, lobe_media::image::ImageFormat::Png);
        assert_eq!((meta.width, meta.height), (64, 48));
    }

    let counted = client
        .extract_frames(Request::new(pb::ExtractFramesRequest {
            content: video.clone(),
            request_options: None,
            selection: Some(pb::extract_frames_request::Selection::FrameCount(3)),
        }))
        .await
        .expect("count frame extraction should succeed")
        .into_inner();
    assert_eq!(counted.frames.len(), 3);
    for frame in &counted.frames {
        assert_eq!((frame.width, frame.height), (64, 48));
    }

    let transcoded = client
        .transcode_media(Request::new(pb::TranscodeMediaRequest {
            content: video.clone(),
            container: pb::ContainerFormat::Mp4 as i32,
            video_codec: None,
            audio_codec: None,
            max_width: Some(32),
            video_bitrate: None,
            audio_bitrate: None,
            request_options: None,
        }))
        .await
        .expect("transcode should succeed")
        .into_inner();
    assert!(!transcoded.content.is_empty());
    assert_eq!(transcoded.container, pb::ContainerFormat::Mp4 as i32);
    assert_eq!(transcoded.mime_type, "video/mp4");
    let transcoded_probe = client
        .probe_media(Request::new(pb::ProbeMediaRequest {
            content: transcoded.content,
            request_options: None,
        }))
        .await
        .expect("transcoded output should probe as valid media")
        .into_inner();
    assert!((500..=1500).contains(&(transcoded_probe.duration_ms as i64)));

    // Malformed media and invalid selections map to INVALID_ARGUMENT.
    let malformed = client
        .probe_media(Request::new(pb::ProbeMediaRequest {
            content: b"not a media file".to_vec(),
            request_options: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(malformed.code(), Code::InvalidArgument);
    let message = malformed.message();
    assert!(!message.contains("/tmp"), "status leaked a path: {message}");

    let missing_selection = client
        .extract_frames(Request::new(pb::ExtractFramesRequest {
            content: video.clone(),
            request_options: None,
            selection: None,
        }))
        .await
        .unwrap_err();
    assert_eq!(missing_selection.code(), Code::InvalidArgument);

    let zero_frames = client
        .extract_frames(Request::new(pb::ExtractFramesRequest {
            content: video,
            request_options: None,
            selection: Some(pb::extract_frames_request::Selection::FrameCount(0)),
        }))
        .await
        .unwrap_err();
    assert_eq!(zero_frames.code(), Code::InvalidArgument);

    server.shutdown().await.expect("shutdown should succeed");
}
