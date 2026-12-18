use lobe_worker::{parse_config, CliOutcome, RunningServer};

#[tokio::main]
async fn main() {
    if let Err(error) = run().await {
        eprintln!("lobe-worker: {error}");
        std::process::exit(1);
    }
}

async fn run() -> Result<(), String> {
    let config = match parse_config(std::env::args().skip(1))? {
        CliOutcome::Help(text) => {
            println!("{text}");
            return Ok(());
        }
        CliOutcome::Run(config) => *config,
    };
    let server = RunningServer::start(config).await?;
    eprintln!("lobe-worker: listening on {}", server.addr());
    shutdown_signal().await;
    eprintln!("lobe-worker: shutdown signal received, draining");
    server.shutdown().await?;
    eprintln!("lobe-worker: stopped");
    Ok(())
}

async fn shutdown_signal() {
    let ctrl_c = async {
        if let Err(error) = tokio::signal::ctrl_c().await {
            eprintln!("lobe-worker: failed to listen for Ctrl-C: {error}");
            std::future::pending::<()>().await;
        }
    };

    #[cfg(unix)]
    let terminate = async {
        match tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate()) {
            Ok(mut signal) => {
                signal.recv().await;
            }
            Err(error) => {
                eprintln!("lobe-worker: failed to listen for SIGTERM: {error}");
                std::future::pending::<()>().await;
            }
        }
    };

    #[cfg(not(unix))]
    let terminate = std::future::pending::<()>();

    tokio::select! {
        _ = ctrl_c => {},
        _ = terminate => {},
    }
}
