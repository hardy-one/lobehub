//! Tonic server lifecycle and graceful shutdown.

use std::future::Future;
use std::net::SocketAddr;

use lobe_proto::internal::v1::worker_service_server::WorkerServiceServer;
use tokio::net::TcpListener;
use tokio::sync::oneshot;
use tokio::task::JoinHandle;
use tokio_stream::wrappers::TcpListenerStream;
use tonic::transport::Server;

use crate::config::WorkerConfig;
use crate::service::{WorkerServiceImpl, WorkerStats};

/// A running worker server with a handle for graceful shutdown.
pub struct RunningServer {
    addr: SocketAddr,
    service: WorkerServiceImpl,
    shutdown_tx: Option<oneshot::Sender<()>>,
    handle: JoinHandle<Result<(), String>>,
}

impl RunningServer {
    /// Binds the configured address and starts serving in a background task.
    ///
    /// Passing port `0` in `listen_addr` binds an ephemeral port; the actual
    /// address is available from [`RunningServer::addr`].
    pub async fn start(config: WorkerConfig) -> Result<Self, String> {
        config.validate()?;
        let listener = TcpListener::bind(config.listen_addr)
            .await
            .map_err(|error| format!("failed to bind {}: {error}", config.listen_addr))?;
        let addr = listener
            .local_addr()
            .map_err(|error| format!("failed to read listener address: {error}"))?;
        let service = WorkerServiceImpl::new(config.clone());
        let service_for_server = service.clone();
        let (shutdown_tx, shutdown_rx) = oneshot::channel();
        let handle = tokio::spawn(async move {
            serve_with_listener(config, service_for_server, listener, async move {
                let _ = shutdown_rx.await;
            })
            .await
        });
        Ok(Self {
            addr,
            service,
            shutdown_tx: Some(shutdown_tx),
            handle,
        })
    }

    /// Actual bound address.
    pub fn addr(&self) -> SocketAddr {
        self.addr
    }

    /// Clone of the service implementation (for stats or embedding tests).
    pub fn service(&self) -> WorkerServiceImpl {
        self.service.clone()
    }

    /// Current worker execution counters.
    pub fn stats(&self) -> WorkerStats {
        self.service.stats()
    }

    /// Signals shutdown, stops accepting new connections, and waits for the
    /// server to drain in-flight requests and exit.
    pub async fn shutdown(mut self) -> Result<(), String> {
        if let Some(shutdown_tx) = self.shutdown_tx.take() {
            let _ = shutdown_tx.send(());
        }
        let result = match self.handle.await {
            Ok(result) => result,
            Err(error) => Err(format!("server task failed: {error}")),
        };
        self.service.close_fts().await;
        result
    }
}

/// Serves the worker service on an already-bound listener until `shutdown`
/// resolves.
pub async fn serve_with_listener(
    config: WorkerConfig,
    service: WorkerServiceImpl,
    listener: TcpListener,
    shutdown: impl Future<Output = ()> + Send + 'static,
) -> Result<(), String> {
    let server = WorkerServiceServer::new(service)
        .max_decoding_message_size(config.max_message_size)
        .max_encoding_message_size(config.max_message_size);
    Server::builder()
        .add_service(server)
        .serve_with_incoming_shutdown(TcpListenerStream::new(listener), shutdown)
        .await
        .map_err(|error| format!("gRPC server failed: {error}"))
}
