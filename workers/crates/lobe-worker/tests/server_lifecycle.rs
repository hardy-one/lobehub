mod common;

use std::net::SocketAddr;
use std::process::Stdio;
use std::time::Duration;

use common::{connect, start_worker, test_config};
use lobe_proto::internal::v1 as pb;
use tokio::io::{AsyncBufReadExt, BufReader};
use tokio::process::Command;
use tonic::{Code, Request};

#[tokio::test]
async fn graceful_shutdown_drains_in_flight_and_stops_listening() {
    let (server, client) = start_worker(test_config()).await;
    let addr = server.addr();
    let video = common::webm_fixture().await;

    let mut slow_client = client.clone();
    let slow = tokio::spawn(async move {
        slow_client
            .extract_frames(Request::new(pb::ExtractFramesRequest {
                content: video,
                request_options: None,
                selection: Some(pb::extract_frames_request::Selection::FrameCount(4)),
            }))
            .await
    });
    for _ in 0..400 {
        if server.stats().in_flight >= 1 {
            break;
        }
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    assert!(server.stats().in_flight >= 1, "slow request did not start");

    let shutdown = server.shutdown();
    let (request_result, shutdown_result) = tokio::join!(slow, shutdown);
    let response = request_result
        .expect("request task should not panic")
        .expect("in-flight request should drain successfully");
    assert_eq!(response.into_inner().frames.len(), 4);
    shutdown_result.expect("graceful shutdown should succeed");

    // The listener is closed after shutdown.
    let endpoint = tonic::transport::Endpoint::from_shared(format!("http://{addr}")).unwrap();
    let connect_result = tokio::time::timeout(Duration::from_millis(500), endpoint.connect()).await;
    assert!(
        connect_result.is_err() || connect_result.unwrap().is_err(),
        "listener should be closed after shutdown"
    );
}

#[tokio::test]
async fn binary_exits_gracefully_on_sigterm_and_sigint() {
    for signal in ["TERM", "INT"] {
        verify_binary_signal(signal).await;
    }
}

async fn verify_binary_signal(signal: &str) {
    let mut child = Command::new(env!("CARGO_BIN_EXE_lobe-worker"))
        .args(["--listen-addr", "127.0.0.1:0"])
        .stdout(Stdio::null())
        .stderr(Stdio::piped())
        .kill_on_drop(true)
        .spawn()
        .expect("lobe-worker binary should spawn");
    let pid = child.id().expect("child pid");
    let stderr = child.stderr.take().expect("piped stderr");
    let mut reader = BufReader::new(stderr).lines();

    let addr = tokio::time::timeout(Duration::from_secs(5), async {
        while let Some(line) = reader.next_line().await.expect("read stderr") {
            if let Some(rest) = line.strip_prefix("lobe-worker: listening on ") {
                return rest.parse::<SocketAddr>().expect("valid listen address");
            }
        }
        panic!("worker exited before printing listen address");
    })
    .await
    .expect("worker should print listen address");

    let mut client = connect(addr).await;
    let response = client
        .count_tokens(Request::new(pb::CountTokensRequest {
            model: "gpt-4o".to_owned(),
            texts: vec!["hello".to_owned()],
            request_options: None,
        }))
        .await
        .expect("worker binary should serve CountTokens");
    assert_eq!(response.into_inner().items.len(), 1);

    let kill_status = tokio::process::Command::new("kill")
        .arg(format!("-{signal}"))
        .arg(pid.to_string())
        .status()
        .await
        .expect("kill command should run");
    assert!(kill_status.success());

    let exit = tokio::time::timeout(Duration::from_secs(5), child.wait())
        .await
        .unwrap_or_else(|_| panic!("worker did not exit after SIG{signal}"))
        .expect("worker wait should succeed");
    assert!(
        exit.success(),
        "worker should exit cleanly on SIG{signal}, got {exit:?}"
    );

    let mut remaining = String::new();
    while let Some(line) = reader.next_line().await.expect("read stderr") {
        remaining.push_str(&line);
        remaining.push('\n');
    }
    assert!(
        remaining.contains("shutdown signal received") && remaining.contains("stopped"),
        "missing graceful shutdown logs for SIG{signal}: {remaining}"
    );
    assert_eq!(
        client
            .count_tokens(Request::new(pb::CountTokensRequest {
                model: "gpt-4o".to_owned(),
                texts: vec!["hello".to_owned()],
                request_options: None,
            }))
            .await
            .unwrap_err()
            .code(),
        Code::Unavailable,
        "stopped worker should not serve new requests"
    );
}
